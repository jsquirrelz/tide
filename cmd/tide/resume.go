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

// resume.go — `tide resume` cobra command + testable seam.
//
// Base mode (no flags): clears the tideproject.k8s/reject annotation via
// gates.ConsumeReject + client.Patch, allowing the reconcilers to re-enter
// the normal advance path. Mirrors the reconciler's annotation-consume
// pattern (e.g. milestone_controller.go:291-296).
//
// --retry-failed mode: additionally resets Status.Phase on every Failed
// level (Milestone/Phase/Plan/Task) of the project via the status subresource
// and stamps a ResumedByUser condition. This is the sanctioned CLI replacement
// for the run-1 kubectl recovery recipe:
//
//	kubectl patch <kind> <name> --subresource=status --type=merge \
//	    -p '{"status":{"phase":"","conditions":[]}}'
//
// The flag is deliberate friction (D-06) — legitimately dead work is not
// accidentally resurrected. Running levels are never touched (Pitfall 3 —
// no double-dispatch). Phase 13's HALT-01 will point its recovery story at
// this verb.

package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// resumeRun is the testable seam. With systemFlag empty, resolves the
// Project-wide recovery path exactly as before: fetches the Project, calls
// gates.ConsumeReject to get a new annotation map with the reject key
// removed, then Patches via MergeFrom.
//
// When retryFailed is true, also walks all four level kinds (Milestone, Phase,
// Plan, Task) labelled with the project name and resets any Failed items via
// the status subresource, stamping a ResumedByUser condition. Only
// Status.Phase=="Failed" items are touched — Running/Succeeded/empty levels
// are never modified (Pitfall 3).
//
// out receives one line per reset level; if retryFailed is true and no Failed
// levels were found, prints "tide: no Failed levels found". out may be nil
// when the caller does not need feedback (e.g. tests checking annotation-only
// behaviour).
//
// With systemFlag set (55-08 hazard-fix), dispatches to resumeSystem instead
// — an explicit-target write of AnnotationSystemResume on the named
// SystemExperiment, mirroring approveRun's --system branch (T-55-07: never
// discovered, always named). --retry-failed has no Failed-levels concept on
// a SystemExperiment, so combining it with --system is rejected up front.
func resumeRun(
	ctx context.Context, c client.Client, ns, projectName string, retryFailed bool, systemFlag string, out io.Writer,
) error {
	if systemFlag != "" {
		return resumeSystemDispatch(ctx, c, ns, projectName, retryFailed, systemFlag, out)
	}
	// Phase 62 OVR-03 (Task 3): route to the node-scoped `tide resume
	// <kind>/<name>` path when projectName is shaped like an address.
	// Extracted purely to keep resumeRun's own cyclomatic complexity down
	// (gocyclo) — no behavior change from an inline branch.
	if handled, err := maybeResumeNodeScoped(ctx, c, ns, projectName, out); handled {
		return err
	}

	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: project %q not found in namespace %q", projectName, ns)
		}
		return fmt.Errorf("get project: %w", err)
	}

	if proj.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		return fmt.Errorf("stage recovery requires the exact verification target shown by tide watch %s", projectName)
	}
	patch := client.MergeFrom(proj.DeepCopy())
	newAnnotations := gates.ConsumeReject(&proj)

	// Phase 34 D-13: if the Project shows boundary-push retry state (a sticky
	// IntegrationIncomplete condition, or a non-zero attempts tally even
	// without the sticky condition yet), stamp the reset-boundary-push
	// annotation so the controller resets Attempts/LastError and clears the
	// condition on its next reconcile (consumeResetBoundaryPushAnnotation).
	imCond := meta.FindStatusCondition(proj.Status.Conditions, tidev1alpha3.ConditionIntegrationIncomplete)
	needsBoundaryPushReset := (imCond != nil && imCond.Status == metav1.ConditionTrue) ||
		proj.Status.BoundaryPush.Attempts > 0
	if needsBoundaryPushReset {
		if newAnnotations == nil {
			newAnnotations = make(map[string]string)
		}
		newAnnotations[gates.AnnotationResetBoundaryPush] = "true"
	}
	proj.SetAnnotations(newAnnotations)
	if err := c.Patch(ctx, &proj, patch); err != nil {
		return fmt.Errorf("patch project: %w", err)
	}
	if needsBoundaryPushReset && out != nil {
		fmt.Fprintln(out, "tide: reset boundary-push retry state (tideproject.k8s/reset-boundary-push); "+
			"the controller will clear Attempts/LastError and any sticky IntegrationIncomplete condition on its next reconcile")
	}

	// Phase 13 D-06: clear BillingHalt unconditionally (operator chose recovery
	// by invoking resume; no auto-probe of provider balance). Extracted purely
	// to keep resumeRun's own cyclomatic complexity down (gocyclo) — mirrors
	// clearVerifyHaltIfPresent's identical re-Get-based shape; no behavior
	// change from the prior inline block.
	if err := clearBillingHaltIfPresent(ctx, c, ns, projectName, out); err != nil {
		return err
	}

	// Phase 51 ESC-03 (HI-01): VerifyHalt recovery is UNCONDITIONAL on plain
	// `tide resume` — a DISTINCT halt class from the conservative FailureHalt
	// that --retry-failed clears (setVerifyHaltIfNeeded's own operator message
	// points at plain `tide resume`). No-op when no VerifyHalt condition exists.
	if err := clearVerifyHaltIfPresent(ctx, c, ns, projectName, out); err != nil {
		return err
	}

	if !retryFailed {
		return nil
	}

	// Phase 25 CR-01: reset the Failed levels FIRST, then clear FailureHalt LAST.
	// Ordering matters: while any Task still has Status.Phase=="Failed", the
	// TaskReconciler terminal short-circuit (task_controller.go gateChecks) and
	// handleJobCompletion re-stamp ConditionFailureHalt via setFailureHaltIfNeeded.
	// Clearing the halt before resetting the tasks opened a re-stamp race that
	// re-froze the project after a "successful" resume (the run-1 failure mode this
	// verb replaces). Resetting first means no task can re-stamp once it leaves
	// "Failed"; clearing last + the AnnotationFailureResumedAt fence (read by
	// setFailureHaltIfNeeded) closes the residual informer-lag window.
	if err := retryFailedLevels(ctx, c, ns, projectName, out); err != nil {
		return err
	}

	// Phase 25 D-04 / CR-02: clear FailureHalt (conservative halt recovery) and stamp
	// AnnotationFailureResumedAt so the reconciler backstop refuses to re-stamp a halt
	// for any pre-resume straggler failure (mirrors the BillingHalt resume fence above).
	// Re-fetch for a fresh resourceVersion after the Task phase-reset status patches.
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return fmt.Errorf("re-get project for FailureHalt clear: %w", err)
	}
	fhCond := meta.FindStatusCondition(proj.Status.Conditions, tidev1alpha3.ConditionFailureHalt)
	if fhCond != nil && fhCond.Status == metav1.ConditionTrue {
		patch3 := client.MergeFrom(proj.DeepCopy())
		meta.RemoveStatusCondition(&proj.Status.Conditions, tidev1alpha3.ConditionFailureHalt)
		if err := c.Status().Patch(ctx, &proj, patch3); err != nil {
			return fmt.Errorf("patch status (clear FailureHalt): %w", err)
		}

		// CR-02 fence stamp: AnnotationFailureResumedAt is metadata (not status) —
		// separate metadata patch from the condition removal above. Re-fetch first
		// for a fresh resourceVersion after the status patch.
		if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
			return fmt.Errorf("re-get project for failure-resumed-at stamp: %w", err)
		}
		metaPatch := client.MergeFrom(proj.DeepCopy())
		ann := proj.GetAnnotations()
		if ann == nil {
			ann = make(map[string]string)
		}
		ann[tidev1alpha3.AnnotationFailureResumedAt] = time.Now().UTC().Format(time.RFC3339)
		proj.SetAnnotations(ann)
		if err := c.Patch(ctx, &proj, metaPatch); err != nil {
			return fmt.Errorf("patch metadata (failure-resumed-at stamp): %w", err)
		}

		if out != nil {
			fmt.Fprintln(out, "tide: cleared FailureHalt; pre-resume Failed-task stragglers can no longer re-trip the halt")
		}
	}

	return nil
}

// resumeSystemDispatch validates the --system/--retry-failed mutual
// exclusion and delegates to resumeSystem. Split out of resumeRun purely to
// keep resumeRun's own cyclomatic complexity down (gocyclo) — this is a
// dispatch decision, not part of the base recovery pipeline.
func resumeSystemDispatch(
	ctx context.Context, c client.Client, ns, projectName string, retryFailed bool, systemFlag string, out io.Writer,
) error {
	if retryFailed {
		return fmt.Errorf("tide: --retry-failed and --system are mutually exclusive; pass only one")
	}
	return resumeSystem(ctx, c, ns, projectName, systemFlag, out)
}

// resumeSystem validates the named SystemExperiment and writes
// tideproject.k8s/resume-system=true (AnnotationSystemResume), mirroring
// approveSystem's explicit-target shape (approve.go). Explicit-target only
// (T-55-07 precedent, generalized to the 55-08 sticky-halt resume path):
// never inserted into any discovery chain — an operator resuming an
// experiment can never accidentally touch an unrelated Project-wide halt,
// and vice versa.
//
// Refuses when the experiment does not currently carry
// ConditionEvalBudgetHalt=True — resume has nothing to do on a
// never-halted or already-dispatched experiment, and writing the
// annotation anyway would just leave a stray no-op annotation behind.
func resumeSystem(ctx context.Context, c client.Client, ns, projectName, experimentName string, out io.Writer) error {
	var exp tidev1alpha3.SystemExperiment
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: experimentName}, &exp); err != nil {
		if apierrors.IsNotFound(err) {
			return fmt.Errorf("tide: system experiment %q not found in namespace %q", experimentName, ns)
		}
		return fmt.Errorf("get system experiment: %w", err)
	}

	// Spec.ProjectRef is the authoritative project binding (mirrors
	// approveSystem's identical check) — not the tideproject.k8s/project
	// label, which is a discovery convenience elsewhere and not guaranteed
	// present/correct on every write path.
	if exp.Spec.ProjectRef != projectName {
		return fmt.Errorf(
			"tide: system experiment %q belongs to project %q, not %q",
			experimentName, exp.Spec.ProjectRef, projectName,
		)
	}

	if !meta.IsStatusConditionTrue(exp.Status.Conditions, tidev1alpha3.ConditionEvalBudgetHalt) {
		return fmt.Errorf(
			"tide: system experiment %q is not halted on eval budget (phase: %q); resume has nothing to do",
			experimentName, exp.Status.Phase,
		)
	}

	patch := client.MergeFrom(exp.DeepCopy())
	anno := exp.GetAnnotations()
	if anno == nil {
		anno = map[string]string{}
	}
	anno[tidev1alpha3.AnnotationSystemResume] = "true"
	exp.SetAnnotations(anno)
	if err := c.Patch(ctx, &exp, patch); err != nil {
		return fmt.Errorf("patch system experiment %s: %w", experimentName, err)
	}
	if out != nil {
		fmt.Fprintf(out,
			"tide: resumed system experiment %q on project %q — the controller will "+
				"re-derive the eval-budget gate on its next reconcile\n",
			experimentName, projectName)
	}
	return nil
}

// maybeResumeNodeScoped is resumeRun's discriminator for the node-scoped
// `tide resume <kind>/<name>` path (Phase 62 OVR-03 Task 3). D-09's
// kindNameRE grammar covers all five CRD kinds, and a bare project name can
// never contain "/" (DNS-1123), so a shape match here is unambiguously an
// addressing attempt, never a project name — that match is what routes here
// instead of falling through to the project-scoped path. ParseKindName's
// own allowed-kind check (scoped to budgetEnvelopeKinds, the same
// Milestone/Phase allow-list `tide budget` already uses) then refuses a
// task/plan/project target with a message naming the two valid kinds.
//
// Returns handled=true when the node-scoped branch was taken — the caller
// returns err immediately, whether nil (success) or a refusal/patch error.
// handled=false means projectName did not match the <kind>/<name> shape at
// all; the caller falls through to the unchanged project-scoped path.
func maybeResumeNodeScoped(
	ctx context.Context, c client.Client, ns, projectName string, out io.Writer,
) (handled bool, err error) {
	if !kindNameRE.MatchString(projectName) {
		return false, nil
	}
	kn, err := ParseKindName(projectName, budgetEnvelopeKinds...)
	if err != nil {
		return true, err
	}
	return true, resumeNodeScoped(ctx, c, ns, kn, out)
}

// resumeNodeScoped lifts a scoped ConditionBudgetExhausted park on the
// Milestone/Phase kn addresses (Phase 62 OVR-03 Task 3). Mirrors
// resumeSystem's explicit-target shape (Get, validate, act) and the
// existing clear-condition-then-stamp-annotation two-step every other
// AwaitingApproval/halt recovery path in this file uses: a status patch
// clearing the condition, then a SEPARATE metadata patch (re-fetched first
// for a fresh resourceVersion — different subresource, different
// resourceVersion window, the existing precedent, not an optimization to
// collapse) stamping AnnotationBudgetEnvelopeResumedAt so
// setBudgetExhaustedIfNeeded's resume time-fence (budget_envelope.go)
// refuses to re-stamp for a pre-resume straggler evaluation.
//
// A node carrying no scoped park (condition absent or already False) prints
// a plain "nothing to resume" line and exits zero without patching — the
// fence annotation is stamped ONLY when the condition was actually present.
//
// WR-08: the status patch is OPTIMISTIC-LOCKED and retried on Conflict. A
// JSON merge patch replaces the ENTIRE status.conditions array with the
// CLI's copy, and Milestone/Phase conditions are actively written by four
// Phase-62 writers (markCulled, reconcileRescope, setBudgetExhaustedIfNeeded,
// the resume-span marker) on top of the pre-existing Ready machinery — a
// manager write landing between this Get and this Patch (a ConditionCulled
// from a concurrent cull, say, or a fresh rescope hold) was silently erased.
// Every controller-side writer in this phase honors the optimistic lock; this
// CLI path is on the busiest objects and must too. retry.RetryOnConflict
// re-reads and re-applies, matching emitBudgetResumeSpanIfNeeded's idiom.
func resumeNodeScoped(ctx context.Context, c client.Client, ns string, kn KindName, out io.Writer) error {
	obj, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return err
	}

	conditionsOf := func(o client.Object) (*[]metav1.Condition, error) {
		switch v := o.(type) {
		case *tidev1alpha3.Milestone:
			return &v.Status.Conditions, nil
		case *tidev1alpha3.Phase:
			return &v.Status.Conditions, nil
		default:
			// Unreachable: budgetEnvelopeKinds restricts kn.Kind to
			// milestone/phase, and GetNode's own type switch returns exactly
			// one of those two concrete types for those kinds.
			return nil, fmt.Errorf("tide: internal error: unexpected type %T for %s/%s", o, kn.Kind, kn.Name)
		}
	}

	conditions, err := conditionsOf(obj)
	if err != nil {
		return err
	}
	cond := meta.FindStatusCondition(*conditions, tidev1alpha3.ConditionBudgetExhausted)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		if out != nil {
			fmt.Fprintf(out, "tide: %s/%s carries no scoped budget park; nothing to resume\n", kn.Kind, kn.Name)
		}
		return nil
	}

	// Step 1: clear the condition via an OPTIMISTIC-LOCKED status patch,
	// re-reading on Conflict so a concurrently-written condition is preserved
	// rather than clobbered by this CLI's stale copy.
	if rErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		fresh, gErr := GetNode(ctx, c, ns, kn)
		if gErr != nil {
			return gErr
		}
		freshConditions, cErr := conditionsOf(fresh)
		if cErr != nil {
			return cErr
		}
		if !meta.IsStatusConditionTrue(*freshConditions, tidev1alpha3.ConditionBudgetExhausted) {
			return nil // cleared by someone else in the meantime — nothing to do
		}
		origStatus, ok := fresh.DeepCopyObject().(client.Object)
		if !ok {
			return fmt.Errorf("tide: internal error: unexpected DeepCopyObject type %T", fresh)
		}
		statusPatch := client.MergeFromWithOptions(origStatus, client.MergeFromWithOptimisticLock{})
		meta.RemoveStatusCondition(freshConditions, tidev1alpha3.ConditionBudgetExhausted)
		return c.Status().Patch(ctx, fresh, statusPatch)
	}); rErr != nil {
		return fmt.Errorf("patch status (clear BudgetExhausted) for %s/%s: %w", kn.Kind, kn.Name, rErr)
	}

	// Step 2: re-fetch (fresh resourceVersion, separate subresource window)
	// and stamp the resume fence as its own metadata patch.
	fresh, err := GetNode(ctx, c, ns, kn)
	if err != nil {
		return fmt.Errorf("re-get %s/%s for budget-envelope-resumed-at stamp: %w", kn.Kind, kn.Name, err)
	}
	origMeta, ok := fresh.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("tide: internal error: unexpected DeepCopyObject type %T", fresh)
	}
	metaPatch := client.MergeFrom(origMeta)
	ann := fresh.GetAnnotations()
	if ann == nil {
		ann = map[string]string{}
	}
	ann[tidev1alpha3.AnnotationBudgetEnvelopeResumedAt] = time.Now().UTC().Format(time.RFC3339)
	fresh.SetAnnotations(ann)
	if err := c.Patch(ctx, fresh, metaPatch); err != nil {
		return fmt.Errorf("patch metadata (budget-envelope-resumed-at stamp) for %s/%s: %w", kn.Kind, kn.Name, err)
	}

	if out != nil {
		fmt.Fprintf(out, "tide: cleared BudgetExhausted on %s/%s; dispatch under this subtree will resume "+
			"on the next reconcile\n", kn.Kind, kn.Name)
	}
	return nil
}

// retryFailedLevels walks all four level kinds (Milestone → Phase → Plan →
// Task) in the namespace, resetting any item whose Status.Phase=="Failed" via
// the status subresource. Prints one line per reset to out.
func retryFailedLevels(ctx context.Context, c client.Client, ns, projectName string, out io.Writer) error {
	resetCount := 0
	resumedByUser := metav1.Condition{
		Type:               tidev1alpha3.ConditionWaveOrLevelPaused,
		Status:             metav1.ConditionFalse,
		Reason:             tidev1alpha3.ReasonResumedByUser,
		Message:            "Level reset by tide resume --retry-failed; reconciler will re-dispatch",
		LastTransitionTime: metav1.Now(),
	}

	// Milestone
	var msList tidev1alpha3.MilestoneList
	if err := c.List(ctx, &msList,
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	); err != nil {
		return fmt.Errorf("list milestones: %w", err)
	}
	for i := range msList.Items {
		item := &msList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseFailed {
			continue
		}
		orig := item.DeepCopy()
		patch := client.MergeFrom(orig)
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset milestone %s: %w", item.Name, err)
		}
		printReset(out, "Milestone", item.Name)
		resetCount++
	}

	// Phase
	var phList tidev1alpha3.PhaseList
	if err := c.List(ctx, &phList,
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	); err != nil {
		return fmt.Errorf("list phases: %w", err)
	}
	for i := range phList.Items {
		item := &phList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseFailed {
			continue
		}
		orig := item.DeepCopy()
		patch := client.MergeFrom(orig)
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset phase %s: %w", item.Name, err)
		}
		printReset(out, "Phase", item.Name)
		resetCount++
	}

	// Plan
	var plList tidev1alpha3.PlanList
	if err := c.List(ctx, &plList,
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	); err != nil {
		return fmt.Errorf("list plans: %w", err)
	}
	for i := range plList.Items {
		item := &plList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseFailed {
			continue
		}
		orig := item.DeepCopy()
		patch := client.MergeFrom(orig)
		item.Status.Phase = ""
		item.Status.Conditions = nil
		// Phase 34: a wave-integration failure parks retry state on the Plan
		// (Wave/Attempts/LastError). Without zeroing it, a plan that failed
		// at the Attempts cap re-fails terminally after ONE fresh attempt —
		// the same-wave reset arm in handleWaveIntegrationFailure only zeroes
		// the counter when the blocking wave CHANGES.
		item.Status.WaveIntegration = tidev1alpha3.WaveIntegrationStatus{}
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset plan %s: %w", item.Name, err)
		}
		// Delete any stale terminal wave-integration Job for this Plan: its
		// deterministic name (tide-push-wave-<plan.UID>-<N>) survives up to
		// TTLSecondsAfterFinished, and the resumed Plan's next reconcile
		// would re-read the stale failure envelope and instantly re-fail.
		if err := deleteStaleWaveJobs(ctx, c, ns, string(item.UID), out); err != nil {
			return fmt.Errorf("delete stale wave-integration jobs for plan %s: %w", item.Name, err)
		}
		printReset(out, "Plan", item.Name)
		resetCount++
	}

	// Task
	var tkList tidev1alpha3.TaskList
	if err := c.List(ctx, &tkList,
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	); err != nil {
		return fmt.Errorf("list tasks: %w", err)
	}
	for i := range tkList.Items {
		item := &tkList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseFailed {
			continue
		}
		orig := item.DeepCopy()
		patch := client.MergeFrom(orig)
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset task %s: %w", item.Name, err)
		}
		printReset(out, "Task", item.Name)
		resetCount++
	}

	if resetCount == 0 {
		if out != nil {
			fmt.Fprintln(out, "tide: no Failed levels found")
		}
	}
	return nil
}

// clearBillingHaltIfPresent recovers a project-wide BillingHalt (Phase 13
// D-06/WR-03): a no-op unless ConditionBillingHalt is present. Skips the
// status patch entirely when the condition is absent — avoids a spurious
// no-op patch on clients that don't register Project as a status subresource
// (e.g. legacy fake-client tests). When the condition was True, stamps
// AnnotationBillingResumedAt as a SEPARATE metadata patch (re-fetched first
// for a fresh resourceVersion — different subresource, different
// resourceVersion window) so the reconciler backstop
// (setBillingHaltIfNeeded) can distinguish pre-resume stragglers from fresh
// post-resume failures. Extracted from resumeRun to keep its cyclomatic
// complexity in check — mirrors clearVerifyHaltIfPresent's identical shape.
func clearBillingHaltIfPresent(ctx context.Context, c client.Client, ns, projectName string, out io.Writer) error {
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return fmt.Errorf("re-get project for BillingHalt clear: %w", err)
	}
	haltCond := meta.FindStatusCondition(proj.Status.Conditions, tidev1alpha3.ConditionBillingHalt)
	if haltCond == nil {
		return nil
	}
	hadBillingHalt := haltCond.Status == metav1.ConditionTrue
	patch := client.MergeFrom(proj.DeepCopy())
	meta.RemoveStatusCondition(&proj.Status.Conditions, tidev1alpha3.ConditionBillingHalt)
	if err := c.Status().Patch(ctx, &proj, patch); err != nil {
		return fmt.Errorf("patch status (clear BillingHalt): %w", err)
	}
	if !hadBillingHalt {
		return nil
	}
	// WR-03 (Plan 13-05): stamp billing-resumed-at so the reconciler backstop
	// can distinguish pre-resume stragglers from fresh post-resume failures.
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return fmt.Errorf("re-get project for billing-resumed-at stamp: %w", err)
	}
	metaPatch := client.MergeFrom(proj.DeepCopy())
	ann := proj.GetAnnotations()
	if ann == nil {
		ann = make(map[string]string)
	}
	ann[tidev1alpha3.AnnotationBillingResumedAt] = time.Now().UTC().Format(time.RFC3339)
	proj.SetAnnotations(ann)
	if err := c.Patch(ctx, &proj, metaPatch); err != nil {
		return fmt.Errorf("patch metadata (billing-resumed-at stamp): %w", err)
	}
	if out != nil {
		fmt.Fprintln(out, "tide: cleared BillingHalt (billing recovery); "+
			"pre-resume in-flight sessions can no longer re-trip the halt")
	}
	return nil
}

// clearVerifyHaltIfPresent recovers a project-wide VerifyHalt (Phase 51
// ESC-03/HI-01): a no-op unless ConditionVerifyHalt=True. Mirrors the Phase 25
// CR-01 ordering — reset the VerifyHalted Tasks FIRST, then clear the
// project-wide condition LAST and stamp AnnotationVerifyResumedAt, so a
// pre-resume straggler verifier completion cannot re-stamp the halt after the
// clear (setVerifyHaltIfNeeded reads that fence). Extracted from resumeRun to
// keep its cyclomatic complexity in check.
func clearVerifyHaltIfPresent(ctx context.Context, c client.Client, ns, projectName string, out io.Writer) error {
	var proj tidev1alpha3.Project
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return fmt.Errorf("re-get project for VerifyHalt clear: %w", err)
	}
	vhCond := meta.FindStatusCondition(proj.Status.Conditions, tidev1alpha3.ConditionVerifyHalt)
	if proj.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		return fmt.Errorf("stage verification requires a revision-bound resume")
	}
	if vhCond == nil || vhCond.Status != metav1.ConditionTrue {
		return nil
	}
	if err := resetVerifyHaltedTasks(ctx, c, ns, projectName, out); err != nil {
		return err
	}
	if err := resetVerifyHaltedLevels(ctx, c, ns, projectName, out); err != nil {
		return err
	}
	// Re-fetch for a fresh resourceVersion after the Task phase-reset patches.
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return fmt.Errorf("re-get project for VerifyHalt clear: %w", err)
	}
	if proj.Spec.TopologyMode.Effective() == tidev1alpha3.TopologyModeStages {
		return fmt.Errorf("stage verification requires a revision-bound resume")
	}
	patchVH := client.MergeFromWithOptions(proj.DeepCopy(), client.MergeFromWithOptimisticLock{})
	meta.RemoveStatusCondition(&proj.Status.Conditions, tidev1alpha3.ConditionVerifyHalt)
	if err := c.Status().Patch(ctx, &proj, patchVH); err != nil {
		return fmt.Errorf("patch status (clear VerifyHalt): %w", err)
	}
	// CR-02 fence stamp: AnnotationVerifyResumedAt is metadata (not status) —
	// separate metadata patch from the condition removal above. Re-fetch first
	// for a fresh resourceVersion after the status patch.
	if err := c.Get(ctx, types.NamespacedName{Namespace: ns, Name: projectName}, &proj); err != nil {
		return fmt.Errorf("re-get project for verify-resumed-at stamp: %w", err)
	}
	metaPatch := client.MergeFrom(proj.DeepCopy())
	ann := proj.GetAnnotations()
	if ann == nil {
		ann = make(map[string]string)
	}
	ann[tidev1alpha3.AnnotationVerifyResumedAt] = time.Now().UTC().Format(time.RFC3339)
	proj.SetAnnotations(ann)
	if err := c.Patch(ctx, &proj, metaPatch); err != nil {
		return fmt.Errorf("patch metadata (verify-resumed-at stamp): %w", err)
	}
	if out != nil {
		fmt.Fprintln(out, "tide: cleared VerifyHalt; pre-resume verifier stragglers can no longer re-trip the halt")
	}
	return nil
}

// resetVerifyHaltedTasks resets any Task whose Status.Phase=="VerifyHalted"
// (Phase 51 ESC-03/HI-01) to the empty phase via the status subresource so
// the TaskReconciler re-dispatches a fresh executor attempt once
// ConditionVerifyHalt clears. VerifyHalted is a DISTINCT halt class from
// Failed — retryFailedLevels never touches these (they are not
// LevelPhaseFailed), so plain `tide resume` owns their recovery. Only
// Status.Phase=="VerifyHalted" items are touched; Running/Succeeded/Failed/
// empty tasks are never modified. Prints one line per reset to out.
func resetVerifyHaltedTasks(ctx context.Context, c client.Client, ns, projectName string, out io.Writer) error {
	var tkList tidev1alpha3.TaskList
	if err := c.List(ctx, &tkList,
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	); err != nil {
		return fmt.Errorf("list tasks for verify-halt reset: %w", err)
	}
	resumedByUser := metav1.Condition{
		Type:               tidev1alpha3.ConditionWaveOrLevelPaused,
		Status:             metav1.ConditionFalse,
		Reason:             tidev1alpha3.ReasonResumedByUser,
		Message:            "VerifyHalted task reset by tide resume; reconciler will re-dispatch",
		LastTransitionTime: metav1.Now(),
	}
	for i := range tkList.Items {
		item := &tkList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseVerifyHalted {
			continue
		}
		orig := item.DeepCopy()
		patch := client.MergeFrom(orig)
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset verify-halted task %s: %w", item.Name, err)
		}
		printReset(out, "Task", item.Name)
	}
	return nil
}

// printReset writes one line of per-level feedback to out (nil-safe).
func printReset(out io.Writer, kind, name string) {
	if out == nil {
		return
	}
	fmt.Fprintf(out, "tide: reset %s/%s for re-dispatch\n", kind, name)
}

// deleteStaleWaveJobs removes terminal wave-integration Jobs named
// tide-push-wave-<planUID>-<N> (Phase 34). Their deterministic names live up
// to TTLSecondsAfterFinished past failure, and a resumed Plan's reconcile
// Gets the name first — a lingering failed Job re-fails the Plan from its
// stale envelope before a fresh attempt can dispatch. Background propagation
// mirrors the controller's own retry-path deletion.
func deleteStaleWaveJobs(ctx context.Context, c client.Client, ns, planUID string, out io.Writer) error {
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs, client.InNamespace(ns)); err != nil {
		return fmt.Errorf("list jobs: %w", err)
	}
	prefix := fmt.Sprintf("tide-push-wave-%s-", planUID)
	policy := metav1.DeletePropagationBackground
	for i := range jobs.Items {
		job := &jobs.Items[i]
		if !strings.HasPrefix(job.Name, prefix) {
			continue
		}
		err := c.Delete(ctx, job, &client.DeleteOptions{PropagationPolicy: &policy})
		if err != nil && !apierrors.IsNotFound(err) {
			return fmt.Errorf("delete job %s: %w", job.Name, err)
		}
		if out != nil {
			fmt.Fprintf(out, "tide: deleted stale wave-integration job %s\n", job.Name)
		}
	}
	return nil
}

// newResumeCmd constructs the cobra command for `tide resume`.
func newResumeCmd() *cobra.Command {
	var retryFailed bool
	var systemFlag string
	var target stageadmission.VerificationTarget
	c := &cobra.Command{
		Use:   "resume <project|kind/name>",
		Short: "Release an exact Stage verification hold, resume a legacy Project or resume a halted SystemExperiment",
		Long: "For stage/<name> or task/<name>, review the retained verdict and use the exact flags " +
			"from tide watch. Releasing the hold leaves independent acceptance pending.\n\n" +
			"With a milestone or phase target, " +
			"tide resume clears a scoped ConditionBudgetExhausted park and stamps a " +
			"budget-envelope-resumed-at fence so a pre-resume straggler evaluation " +
			"cannot immediately re-park the node. A node carrying no scoped park is " +
			"reported plainly and the command exits zero without patching.\n\n" +
			"With a bare project name, tide resume clears the tideproject.k8s/reject annotation via " +
			"gates.ConsumeReject + client.Patch. The reconcilers re-enter the " +
			"normal advance path. It also unconditionally resets any boundary-push " +
			"bounded-retry state (Phase 34 D-13): a Project with a sticky " +
			"IntegrationIncomplete condition or a non-zero BoundaryPush.Attempts " +
			"tally is stamped with tideproject.k8s/reset-boundary-push=true, which " +
			"the controller consumes to zero Attempts/LastError and clear the " +
			"condition. It also clears a project-wide VerifyHalt (Phase 51 " +
			"ESC-03) — resetting any VerifyHalted Task for re-dispatch and " +
			"stamping a verify-resumed-at fence — a DISTINCT halt class from the " +
			"conservative FailureHalt that --retry-failed clears.\n\n" +
			"With --retry-failed, also resets Status.Phase on every Failed level " +
			"(Milestone/Phase/Plan/Task) of the project via the status subresource " +
			"and stamps a ResumedByUser condition. This is the sanctioned replacement " +
			"for the manual kubectl status-patch recipe from run-1 finding 9a. " +
			"Running levels are never touched.\n\n" +
			"With --system <experiment-name>, writes tideproject.k8s/resume-system=true " +
			"on the named SystemExperiment instead — an explicit target, never discovered " +
			"(55-08 hazard-fix). ConditionEvalBudgetHalt is STICKY: once a SystemExperiment " +
			"has halted on the eval budget, headroom reappearing on its own is never " +
			"sufficient to resume it — only this explicit, one-shot annotation does, " +
			"which the controller re-derives the gate against fresh (clearing the halt " +
			"if headroom now exists, or re-halting if it still doesn't). Mutually " +
			"exclusive with --retry-failed.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			cl, err := K8sClient()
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
			if strings.HasPrefix(args[0], "stage/") || strings.HasPrefix(args[0], "task/") ||
				target != (stageadmission.VerificationTarget{}) {
				if retryFailed || systemFlag != "" {
					return fmt.Errorf("stage resume cannot be combined with --retry-failed or --system")
				}
				return resumeStage(cmd.Context(), cl, ns, args[0], target, cmd.OutOrStdout())
			}
			return resumeRun(cmd.Context(), cl, ns, args[0], retryFailed, systemFlag, cmd.OutOrStdout())
		},
	}
	c.Flags().BoolVar(&retryFailed, "retry-failed", false,
		"Also reset Status.Phase on Failed levels so reconcilers re-dispatch them")
	c.Flags().StringVar(&systemFlag, "system", "",
		"Explicitly resume a halted SystemExperiment promotion by name (explicit target; never discovered)")
	c.Flags().StringVar(&target.ProjectUID, "project-uid", "", "Original Stage Project UID")
	c.Flags().StringVar(&target.UID, "expected-uid", "", "Blocked verification owner UID")
	c.Flags().StringVar(&target.StageUID, "stage-uid", "", "Stage UID for the admitted revision")
	c.Flags().Int64Var(&target.Revision, "revision", 0, "Admitted Stage revision")
	c.Flags().StringVar(&target.Digest, "digest", "", "Admitted Stage plan digest")
	c.Flags().StringVar(&target.ExecutionID, "execution-id", "", "Blocked verifier execution ID")
	return c
}

// resetVerifyHaltedLevels does for Milestone/Phase/Plan what
// resetVerifyHaltedTasks does for Tasks (260913-vhl). Before this, only Tasks
// were reset, so a VerifyHalted planner level had no CLI recovery at all —
// and the controller's pre-Succeeded seam papered over that by treating ANY
// concluded loop as converged, which stamped Succeeded/Complete over a
// BLOCKED verdict. Now that the seam correctly holds such a level, this is
// the path that releases it: without both halves, the fix would trade a bad
// publish for a permanent stall.
//
// Mirrors the Task reset exactly — clear Status.Phase, drop stale conditions
// and stamp WaveOrLevelPaused=False/ResumedByUser, which is precisely the
// signal levelVerifyResolvedByOperator reads. LoopStatus.ExitReason is
// deliberately left intact: it is the record of what happened, and the
// resolution is expressed by the condition, not by erasing history.
func resetVerifyHaltedLevels(ctx context.Context, c client.Client, ns, projectName string, out io.Writer) error {
	resumedByUser := metav1.Condition{
		Type:               tidev1alpha3.ConditionWaveOrLevelPaused,
		Status:             metav1.ConditionFalse,
		Reason:             tidev1alpha3.ReasonResumedByUser,
		Message:            "VerifyHalted level reset by tide resume; reconciler will re-evaluate",
		LastTransitionTime: metav1.Now(),
	}
	inProject := []client.ListOption{
		client.InNamespace(ns),
		client.MatchingLabels{owner.LabelProject: projectName},
	}

	var msList tidev1alpha3.MilestoneList
	if err := c.List(ctx, &msList, inProject...); err != nil {
		return fmt.Errorf("list milestones for verify-halt reset: %w", err)
	}
	for i := range msList.Items {
		item := &msList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseVerifyHalted {
			continue
		}
		patch := client.MergeFrom(item.DeepCopy())
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset verify-halted milestone %s: %w", item.Name, err)
		}
		printReset(out, "Milestone", item.Name)
	}

	var phList tidev1alpha3.PhaseList
	if err := c.List(ctx, &phList, inProject...); err != nil {
		return fmt.Errorf("list phases for verify-halt reset: %w", err)
	}
	for i := range phList.Items {
		item := &phList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseVerifyHalted {
			continue
		}
		patch := client.MergeFrom(item.DeepCopy())
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset verify-halted phase %s: %w", item.Name, err)
		}
		printReset(out, "Phase", item.Name)
	}

	var planList tidev1alpha3.PlanList
	if err := c.List(ctx, &planList, inProject...); err != nil {
		return fmt.Errorf("list plans for verify-halt reset: %w", err)
	}
	for i := range planList.Items {
		item := &planList.Items[i]
		if item.Status.Phase != tidev1alpha3.LevelPhaseVerifyHalted {
			continue
		}
		patch := client.MergeFrom(item.DeepCopy())
		item.Status.Phase = ""
		item.Status.Conditions = nil
		meta.SetStatusCondition(&item.Status.Conditions, resumedByUser)
		if err := c.Status().Patch(ctx, item, patch); err != nil {
			return fmt.Errorf("reset verify-halted plan %s: %w", item.Name, err)
		}
		printReset(out, "Plan", item.Name)
	}
	return nil
}
