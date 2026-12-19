/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// approve.go — `tide approve` cobra command + testable seam. Writes the
// canonical approve annotation (tideproject.k8s/approve-<level>=true) on the
// AwaitingApproval level discovered from Project.Status, or
// tideproject.k8s/approve-wave-<N>=true on the named Plan when --wave is
// passed. All writes use client.Patch + client.MergeFrom for one-shot
// annotation semantics that mirror the reconciler-side reads in plan 04-04.
//
// D-07 guard (Plan 12-02, narrowed in Plan 17-03 / DEBT-03 — Option A):
// approveLevel discovers the AwaitingApproval target FIRST via the
// findAwaiting* chain, then refuses only if THAT specific target is itself
// Failed. An unrelated Failed sibling elsewhere on the same project does NOT
// block approval of a healthy AwaitingApproval level, honoring the
// strict-failure-profile contract (siblings are independent; only dependents
// halt). When no AwaitingApproval level exists and a Failed level is present,
// the "retry-failed" hint is surfaced as an actionable fallback.
//
// --wave path (Option A): a --wave approve targets a specific Plan/wave and
// is NOT subject to the level-path guard; both paths are now coherent under
// Option A.

package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/spf13/cobra"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/validation"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
)

// approveWaveRE validates the --wave flag SHAPE — non-empty plan name +
// slash + non-negative integer. WR-07 fix: the loose character class
// `[a-z0-9.-]+` accepted invalid plan names like `..-..` that the apiserver
// would then reject on Get with a confusing apiserver-side error. After
// matching this regex, the plan-name component is additionally validated
// against k8s.io/apimachinery/pkg/util/validation.IsDNS1123Label so the
// CLI produces a friendly local error instead of a 422 from the apiserver.
var approveWaveRE = regexp.MustCompile(`^[^/]+/\d+$`)

// approveRun is the testable seam. Resolves the target object (Project for
// level discovery; Plan for --wave; SystemExperiment for --system) and
// writes the canonical approve annotation via client.MergeFrom + client.Patch.
//
// The out parameter is reserved for future stderr-style operator feedback
// (e.g., "approved milestone ms-alpha on project my-project"). The level and
// wave paths currently exit silently on success; the --system path already
// prints a confirmation line since it was the first explicit-target path to
// need one.
func approveRun(
	ctx context.Context, c client.Client, ns, projectName, waveFlag, systemFlag string, out io.Writer,
) error {
	// --wave and --system are both explicit-target surfaces; requiring
	// exactly one (or neither, for discovery) keeps "which thing am I
	// approving" unambiguous rather than silently picking one.
	if waveFlag != "" && systemFlag != "" {
		return fmt.Errorf("tide: --wave and --system are mutually exclusive; pass only one explicit target")
	}
	// Branch A: --system <experiment-name> — write approve-system=true on the
	// named SystemExperiment. Explicit-target only (T-55-07): never inserted
	// into the findAwaiting* discovery chain below, so an operator approving
	// an experiment can never accidentally approve a Milestone (or vice
	// versa) by accident of ordering.
	if systemFlag != "" {
		return approveSystem(ctx, c, ns, projectName, systemFlag, out)
	}
	// Branch B: --wave plan/N — write approve-wave-N on the named Plan.
	// Option A (DEBT-03): --wave targets a specific Plan/wave, not a
	// project-wide gate; it is not subject to the level-path failed-level
	// guard. This is intentional — the operator is approving a precise wave
	// on a named Plan, which is a different authorization surface from
	// approving the next AwaitingApproval level in the hierarchy.
	if waveFlag != "" {
		return approveWave(ctx, c, ns, projectName, waveFlag)
	}
	// Branch C: discover the AwaitingApproval level on the Project's child
	// chain and write approve-<level>=true on that child.
	return approveLevel(ctx, c, ns, projectName)
}

// approveSystem validates the named SystemExperiment and writes
// approve-system=true, mirroring approveWave's explicit-target shape.
//
// Explicit-target only (T-55-07, design deviation from RESEARCH.md's
// suggested discovery-chain insertion for system approval): system
// promotion approval is never part of the findAwaiting* chain in
// approveLevel. Discovery-chain insertion would let an operator intending
// to approve an experiment silently approve a parked Milestone instead (or
// vice versa) — a cross-level authority error. --system is a separate,
// named write path, same as --wave.
func approveSystem(ctx context.Context, c client.Client, ns, projectName, experimentName string, out io.Writer) error {
	var exp tidev1alpha3.SystemExperiment
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: experimentName}, &exp); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: system experiment %q not found in namespace %q", experimentName, ns)
		}
		return fmt.Errorf("get system experiment: %w", err)
	}

	// Spec.ProjectRef is the authoritative project binding (T-55-08) — not
	// the tideproject.k8s/project label, which is a discovery convenience
	// elsewhere and not guaranteed present/correct on every write path.
	if exp.Spec.ProjectRef != projectName {
		return fmt.Errorf(
			"tide: system experiment %q belongs to project %q, not %q",
			experimentName, exp.Spec.ProjectRef, projectName,
		)
	}

	if exp.Status.Phase != tidev1alpha3.LevelPhaseAwaitingApproval {
		return fmt.Errorf(
			"tide: system experiment %q is not awaiting approval (phase: %q)",
			experimentName, exp.Status.Phase,
		)
	}

	if err := patchApproveLevel(ctx, c, &exp, "system"); err != nil {
		return err
	}
	fmt.Fprintf(out,
		"tide: approved system experiment %q on project %q — promotion decision recorded for the controller to apply\n",
		experimentName, projectName)
	return nil
}

// approveWave validates the --wave flag, fetches the Plan, and writes
// approve-wave-<N>=true. Project existence is verified first so a missing
// Project surfaces the same friendly error as the level path.
func approveWave(ctx context.Context, c client.Client, ns, projectName, waveFlag string) error {
	if !approveWaveRE.MatchString(waveFlag) {
		return fmt.Errorf("--wave must be <plan-name>/<integer>; got %q", waveFlag)
	}
	parts := strings.SplitN(waveFlag, "/", 2)
	planName := parts[0]
	// WR-07 fix: validate plan-name as DNS-1123 BEFORE issuing the apiserver
	// Get so invalid names produce a friendly local error rather than an
	// apiserver-side 422 / "name is invalid" string.
	if errs := validation.IsDNS1123Label(planName); len(errs) > 0 {
		return fmt.Errorf("--wave: plan name %q is not a valid DNS-1123 label: %s", planName, strings.Join(errs, "; "))
	}
	waveN, err := strconv.Atoi(parts[1])
	if err != nil {
		return fmt.Errorf("--wave: parse wave integer: %w", err)
	}

	// Verify the Project exists so the operator gets a clear NotFound rather
	// than a "Plan not found" error when the plan name is correct but the
	// project name is wrong.
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: project %q not found in namespace %q", projectName, ns)
		}
		return fmt.Errorf("get project: %w", err)
	}

	var plan tidev1alpha3.Plan
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: planName}, &plan); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: plan %q not found in namespace %q", planName, ns)
		}
		return fmt.Errorf("get plan: %w", err)
	}

	patch := client.MergeFrom(plan.DeepCopy())
	anno := plan.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[gates.AnnotationApproveWavePrefix+strconv.Itoa(waveN)] = "true"
	plan.SetAnnotations(anno)
	if err := c.Patch(ctx, &plan, patch); err != nil {
		return fmt.Errorf("patch plan %s: %w", planName, err)
	}
	return nil
}

// approveLevel walks the child CRDs of the Project (and the Project itself)
// looking for one in Status.Phase=AwaitingApproval. Order: Project →
// Milestone → Phase → Plan → Task. The first matching level receives the
// approve-<level>=true annotation.
//
// D-07 guard (Option A, DEBT-03): the guard is narrowed to the approval target.
// The AwaitingApproval target is discovered FIRST; refusal fires only if THAT
// specific target has Status.Phase=="Failed". Unrelated Failed siblings do NOT
// block approval of a healthy AwaitingApproval level — honoring the
// strict-failure-profile contract (T-17-08: siblings are independent).
//
// When no AwaitingApproval level exists at all, findFailedLevel is consulted
// as a UX fallback: if a Failed level is present, the operator sees the
// actionable "retry-failed" hint instead of a bare "no level awaiting" message.
// This preserves D-07's "approval never doubles as a spend-retry" intent for
// the case where the operator has no valid target to approve (T-17-07).
//
// Per the plan: discovers level from child CRDs (not from Project.Status
// conditions directly, since the AwaitingApproval state lives on the child
// itself per plan 04-05's patchMilestoneAwaitingApproval / etc.) — except
// Project itself, which has no parent to walk and is checked directly via
// findAwaitingProject.
func approveLevel(ctx context.Context, c client.Client, ns, projectName string) error {
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: project %q not found in namespace %q", projectName, ns)
		}
		return fmt.Errorf("get project: %w", err)
	}

	if proj.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		return stageApprovalCandidates(ctx, c, &proj)
	}

	// Option A (DEBT-03), extended Phase 52 (RESEARCH Security row 3): discover
	// the AwaitingApproval target FIRST in dependency-order, root to leaf —
	// Project → Milestone → Phase → Plan → Task. The first matching level is
	// the one the operator is gating on. Project is checked first: it is the
	// hierarchy root, so a confused-deputy approve can never target a
	// downstream level while an upstream Project-level park is outstanding.
	if obj, level, err := findAwaitingProject(ctx, c, ns, projectName); err != nil {
		return err
	} else if obj != nil {
		return approveLevelTarget(ctx, c, obj, level, projectName)
	}
	if obj, level, err := findAwaitingMilestone(ctx, c, ns, projectName); err != nil {
		return err
	} else if obj != nil {
		return approveLevelTarget(ctx, c, obj, level, projectName)
	}
	if obj, level, err := findAwaitingPhase(ctx, c, ns, projectName); err != nil {
		return err
	} else if obj != nil {
		return approveLevelTarget(ctx, c, obj, level, projectName)
	}
	if obj, level, err := findAwaitingPlan(ctx, c, ns, projectName); err != nil {
		return err
	} else if obj != nil {
		return approveLevelTarget(ctx, c, obj, level, projectName)
	}
	if obj, level, err := findAwaitingTask(ctx, c, ns, projectName); err != nil {
		return err
	} else if obj != nil {
		return approveLevelTarget(ctx, c, obj, level, projectName)
	}

	// No AwaitingApproval level found. Check for Failed levels as a UX hint:
	// if a Failed level exists, guide the operator to `tide resume --retry-failed`
	// rather than surfacing a confusing "no level awaiting approval" message.
	if obj, kind, err := findFailedLevel(ctx, c, ns, projectName); err != nil {
		return err
	} else if obj != nil {
		detail := buildFailureDetail(obj)
		return fmt.Errorf(
			"tide: level %q (%s) has failed%s; approval never retries failed work — "+
				"use 'tide resume %s --retry-failed' to recover",
			obj.GetName(), kind, detail, projectName,
		)
	}

	return fmt.Errorf("tide: no level awaiting approval on project %s", projectName)
}

// approveLevelTarget applies the D-07 targeted check to the discovered
// AwaitingApproval object and, if it passes, writes the approve annotation.
//
// D-07 (Option A, DEBT-03): approval is refused only if the TARGET itself
// has Status.Phase=="Failed" — not because of any unrelated sibling failure.
// Reuses buildFailureDetail for the actionable "retry-failed" error message
// (T-17-07: prevents approval from doubling as a spend-retry for the target).
func approveLevelTarget(ctx context.Context, c client.Client, obj client.Object, level, projectName string) error {
	// Belt-and-suspenders: refuse if the discovered AwaitingApproval target
	// is itself in a Failed phase (e.g., the level transitioned to Failed
	// after the list but before the approval check — or the controller sets
	// both AwaitingApproval status and a Failed condition simultaneously).
	var targetPhase string
	switch v := obj.(type) {
	case *tidev1alpha3.Project:
		targetPhase = v.Status.Phase
	case *tidev1alpha3.Milestone:
		targetPhase = v.Status.Phase
	case *tidev1alpha3.Phase:
		targetPhase = v.Status.Phase
	case *tidev1alpha3.Plan:
		targetPhase = v.Status.Phase
	case *tidev1alpha3.Task:
		targetPhase = v.Status.Phase
	}
	if targetPhase == tidev1alpha3.LevelPhaseFailed {
		detail := buildFailureDetail(obj)
		return fmt.Errorf(
			"tide: level %q (%s) has failed%s; approval never retries failed work — "+
				"use 'tide resume %s --retry-failed' to recover",
			obj.GetName(), level, detail, projectName,
		)
	}
	return patchApproveLevel(ctx, c, obj, level)
}

// findFailedLevel scans all four level kinds (Milestone → Phase → Plan →
// Task) for the first item with Status.Phase=="Failed" belonging to the
// project. Returns the object and its kind string ("milestone", "phase",
// "plan", "task"), or (nil, "", nil) when none is found.
func findFailedLevel(ctx context.Context, c client.Client, ns, projectName string) (client.Object, string, error) {
	var msList tidev1alpha3.MilestoneList
	if err := c.List(ctx, &msList, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list milestones: %w", err)
	}
	for i := range msList.Items {
		m := &msList.Items[i]
		if m.Labels[owner.LabelProject] != projectName {
			continue
		}
		if m.Status.Phase == tidev1alpha3.LevelPhaseFailed {
			return m, "milestone", nil
		}
	}

	var phList tidev1alpha3.PhaseList
	if err := c.List(ctx, &phList, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list phases: %w", err)
	}
	for i := range phList.Items {
		p := &phList.Items[i]
		if p.Labels[owner.LabelProject] != projectName {
			continue
		}
		if p.Status.Phase == tidev1alpha3.LevelPhaseFailed {
			return p, "phase", nil
		}
	}

	var plList tidev1alpha3.PlanList
	if err := c.List(ctx, &plList, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list plans: %w", err)
	}
	for i := range plList.Items {
		p := &plList.Items[i]
		if p.Labels[owner.LabelProject] != projectName {
			continue
		}
		if p.Status.Phase == tidev1alpha3.LevelPhaseFailed {
			return p, "plan", nil
		}
	}

	var tkList tidev1alpha3.TaskList
	if err := c.List(ctx, &tkList, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list tasks: %w", err)
	}
	for i := range tkList.Items {
		t := &tkList.Items[i]
		if t.Labels[owner.LabelProject] != projectName {
			continue
		}
		if t.Status.Phase == tidev1alpha3.LevelPhaseFailed {
			return t, "task", nil
		}
	}

	return nil, "", nil
}

// buildFailureDetail extracts a human-readable failure detail fragment from
// the level's conditions. Looks for ConditionWaveOrLevelPaused first; falls
// back to the first condition in the slice. Returns " (reason: <R>: <M>)"
// when a condition with Reason and Message is found, or "" otherwise.
func buildFailureDetail(obj client.Object) string {
	var reason, message string
	switch v := obj.(type) {
	case *tidev1alpha3.Project:
		c := meta.FindStatusCondition(v.Status.Conditions, tidev1alpha3.ConditionWaveOrLevelPaused)
		if c == nil && len(v.Status.Conditions) > 0 {
			c = &v.Status.Conditions[0]
		}
		if c != nil {
			reason, message = c.Reason, c.Message
		}
	case *tidev1alpha3.Milestone:
		c := meta.FindStatusCondition(v.Status.Conditions, tidev1alpha3.ConditionWaveOrLevelPaused)
		if c == nil && len(v.Status.Conditions) > 0 {
			c = &v.Status.Conditions[0]
		}
		if c != nil {
			reason, message = c.Reason, c.Message
		}
	case *tidev1alpha3.Phase:
		c := meta.FindStatusCondition(v.Status.Conditions, tidev1alpha3.ConditionWaveOrLevelPaused)
		if c == nil && len(v.Status.Conditions) > 0 {
			c = &v.Status.Conditions[0]
		}
		if c != nil {
			reason, message = c.Reason, c.Message
		}
	case *tidev1alpha3.Plan:
		c := meta.FindStatusCondition(v.Status.Conditions, tidev1alpha3.ConditionWaveOrLevelPaused)
		if c == nil && len(v.Status.Conditions) > 0 {
			c = &v.Status.Conditions[0]
		}
		if c != nil {
			reason, message = c.Reason, c.Message
		}
	case *tidev1alpha3.Task:
		c := meta.FindStatusCondition(v.Status.Conditions, tidev1alpha3.ConditionWaveOrLevelPaused)
		if c == nil && len(v.Status.Conditions) > 0 {
			c = &v.Status.Conditions[0]
		}
		if c != nil {
			reason, message = c.Reason, c.Message
		}
	}
	if reason == "" && message == "" {
		return ""
	}
	return fmt.Sprintf(" (reason: %s: %s)", reason, message)
}

// findAwaitingProject Gets the single named Project and returns it with
// level "project" when Status.Phase is "AwaitingApproval". Unlike its four
// siblings (findAwaitingMilestone/Phase/Plan/Task), Project is the hierarchy
// root — there is no parent CRD to walk, so this Gets the Project directly
// by name rather than List+filter by owner.LabelProject.
func findAwaitingProject(ctx context.Context, c client.Client, ns, projectName string) (client.Object, string, error) {
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, "", nil
		}
		return nil, "", fmt.Errorf("get project: %w", err)
	}
	if proj.Status.Phase == tidev1alpha3.LevelPhaseAwaitingApproval {
		return &proj, "project", nil
	}
	return nil, "", nil
}

// findAwaitingMilestone lists Milestones in the namespace, filtered to the
// Project by the canonical tideproject.k8s/project label (per
// internal/controller/plan_controller.go vocabulary). Returns the first
// Milestone whose Status.Phase is "AwaitingApproval".
func findAwaitingMilestone(
	ctx context.Context, c client.Client, ns, projectName string,
) (client.Object, string, error) {
	var list tidev1alpha3.MilestoneList
	if err := c.List(ctx, &list, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list milestones: %w", err)
	}
	for i := range list.Items {
		m := &list.Items[i]
		if m.Labels[owner.LabelProject] != projectName {
			continue
		}
		if m.Status.Phase == tidev1alpha3.LevelPhaseAwaitingApproval {
			return m, "milestone", nil
		}
	}
	return nil, "", nil
}

func findAwaitingPhase(ctx context.Context, c client.Client, ns, projectName string) (client.Object, string, error) {
	var list tidev1alpha3.PhaseList
	if err := c.List(ctx, &list, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list phases: %w", err)
	}
	for i := range list.Items {
		p := &list.Items[i]
		if p.Labels[owner.LabelProject] != projectName {
			continue
		}
		if p.Status.Phase == tidev1alpha3.LevelPhaseAwaitingApproval {
			return p, "phase", nil
		}
	}
	return nil, "", nil
}

func findAwaitingPlan(ctx context.Context, c client.Client, ns, projectName string) (client.Object, string, error) {
	var list tidev1alpha3.PlanList
	if err := c.List(ctx, &list, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list plans: %w", err)
	}
	for i := range list.Items {
		p := &list.Items[i]
		if p.Labels[owner.LabelProject] != projectName {
			continue
		}
		if p.Status.Phase == tidev1alpha3.LevelPhaseAwaitingApproval {
			return p, "plan", nil
		}
	}
	return nil, "", nil
}

func findAwaitingTask(ctx context.Context, c client.Client, ns, projectName string) (client.Object, string, error) {
	var list tidev1alpha3.TaskList
	if err := c.List(ctx, &list, client.InNamespace(ns)); err != nil {
		return nil, "", fmt.Errorf("list tasks: %w", err)
	}
	for i := range list.Items {
		t := &list.Items[i]
		if t.Labels[owner.LabelProject] != projectName {
			continue
		}
		if t.Status.Phase == tidev1alpha3.LevelPhaseAwaitingApproval {
			return t, "task", nil
		}
	}
	return nil, "", nil
}

// patchApproveLevel writes approve-<level>=true on obj via client.MergeFrom +
// client.Patch. Mirrors the reconciler's annotation-write pattern in plan
// 04-05 (e.g. milestone_controller.go:289-296) — DeepCopy original, mutate
// annotations on the live obj, Patch with MergeFrom(original).
func patchApproveLevel(ctx context.Context, c client.Client, obj client.Object, level string) error {
	original := obj.DeepCopyObject().(client.Object)
	patch := client.MergeFrom(original)

	anno := obj.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[gates.AnnotationApprovePrefix+level] = "true"
	obj.SetAnnotations(anno)

	if err := c.Patch(ctx, obj, patch); err != nil {
		return fmt.Errorf("patch %s/%s: %w", level, obj.GetName(), err)
	}
	return nil
}

// newApproveCmd is the cobra command constructor for `tide approve`.
func newApproveCmd() *cobra.Command {
	var waveFlag string
	var systemFlag string
	var target, expectedUID, projectUID, expectedVersion string
	var stageOptions stageApprovalOptions
	c := &cobra.Command{
		Use:   "approve <project|stage/name>",
		Short: "Approve an exact Stage revision or a legacy checkpoint",
		Long: "tide approve writes the canonical approve annotation " +
			"(tideproject.k8s/approve-<level>=true) on the Project's current " +
			"AwaitingApproval level. With --wave <plan>/<N>, writes " +
			"tideproject.k8s/approve-wave-<N>=true on the named Plan instead. " +
			"With --system <experiment-name>, writes tideproject.k8s/approve-system=true " +
			"on the named SystemExperiment instead — an explicit target, never discovered. " +
			"For stage/name, records a revision-bound status approval with --revision, --digest, " +
			"--actor, --expected-uid, --project-uid and --generation. " +
			"Approval does not establish acceptance or bypass dispatch checks.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			stageTarget := strings.HasPrefix(args[0], "stage/")
			if stageTarget {
				stageOptions.UID, stageOptions.ProjectUID = expectedUID, projectUID
				if target != "" || waveFlag != "" || systemFlag != "" {
					return fmt.Errorf("tide: Stage approval cannot be combined with --target, --wave or --system")
				}
				if _, err := validateStageApproval(args[0], stageOptions); err != nil {
					return err
				}
				// Status writes move a running Stage's resourceVersion, so it never
				// fences a Stage approval. The flag stays accepted for existing scripts.
				if expectedVersion != "" {
					_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "Flag --resource-version is ignored for stage/name: "+
						"status writes move it; --generation fences the inspected spec")
				}
			} else if cmd.Flags().Changed("revision") || cmd.Flags().Changed("digest") || cmd.Flags().Changed("actor") ||
				cmd.Flags().Changed("generation") {
				return fmt.Errorf("tide: --revision, --digest, --actor and --generation require stage/name")
			}
			if !stageTarget && (target != "" || expectedUID != "" || projectUID != "" || expectedVersion != "") {
				if target == "" || expectedUID == "" || projectUID == "" || expectedVersion == "" ||
					waveFlag != "" || systemFlag != "" {
					return fmt.Errorf("tide: exact approval requires --target, --expected-uid, --project-uid and --resource-version " +
						"together, without --wave or --system")
				}
			}
			c, err := K8sClient()
			if err != nil {
				return err
			}
			ns, err := resolveNamespace()
			if err != nil {
				return err
			}
			if ns == "" {
				ns = "default"
			}
			if stageTarget {
				return approveStage(cmd.Context(), c, ns, args[0], stageOptions, cmd.OutOrStdout())
			}
			if target != "" {
				return approveExact(cmd.Context(), c, ns, args[0], target, expectedUID, projectUID, expectedVersion,
					cmd.OutOrStdout())
			}
			return approveRun(cmd.Context(), c, ns, args[0], waveFlag, systemFlag, cmd.OutOrStdout())
		},
	}
	c.Flags().StringVar(&waveFlag, "wave", "", "Approve a specific wave: <plan-name>/<integer>")
	c.Flags().StringVar(&systemFlag, "system", "",
		"Approve a parked SystemExperiment promotion by name (explicit target; never discovered)")
	c.Flags().StringVar(&target, "target", "",
		"Approve exactly project|milestone|phase|plan|task/name; requires all identity flags")
	c.Flags().StringVar(&expectedUID, "expected-uid", "", "Required immutable scope UID for --target")
	c.Flags().StringVar(&projectUID, "project-uid", "", "Required immutable Project UID for --target")
	c.Flags().StringVar(&expectedVersion, "resource-version", "",
		"Required observed resourceVersion for --target; changed snapshots must be inspected again. "+
			"Ignored for stage/name; use --generation")
	c.Flags().Int64Var(&stageOptions.Revision, "revision", 0, "Exact Stage plan revision being reviewed")
	c.Flags().StringVar(&stageOptions.Digest, "digest", "", "Exact Stage behavioral plan digest being reviewed")
	c.Flags().Int64Var(&stageOptions.Generation, "generation", 0, "Inspected Stage metadata.generation")
	c.Flags().StringVar(&stageOptions.Actor, "actor", "",
		"Operator-supplied Stage approval provenance; Kubernetes RBAC authorizes the write")
	return c
}
