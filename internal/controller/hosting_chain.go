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

// hosting_chain.go — Phase 59 FAN-04 D-01/D-02/D-03/D-17: the genuinely-new
// piece of the generate-and-filter round — a hosting-chain synthesizer that
// creates the MINIMUM scratch Plan/Phase anchor a phase/milestone/project-
// rung round needs to hand the EXISTING expandConfigDeclaredTidepool
// (task_controller.go) a valid PlanRef, consumed UNMODIFIED (RESEARCH.md
// Pitfall 4) — plus the shared round-trigger check the four seam
// reconcilers (plan/phase/milestone/project _controller.go) call
// immediately before their existing single-planner dispatch tail.
package controller

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// ensureRungHostingChain creates the MINIMUM scratch Plan/Phase anchor
// chain a generate-and-filter round at rung needs, so the round's seed
// Task (a config/controller-authored tidepool, exactly like Phase 56's
// FAN-02 D-01 second leg) can materialize its siblings through
// expandConfigDeclaredTidepool with a valid PlanRef. Mirrors
// resolveRungWinnerParent's authoritative shape spec (tidepool.go:660-728)
// in the CREATE direction:
//
//	"plan"      -> targetObj IS the Plan; no synthesis, returns its own name.
//	"phase"     -> one scratch Plan (PhaseRef = targetObj's name), cascaded
//	               under targetObj (the real target Phase).
//	"milestone" -> a scratch Phase (MilestoneRef = targetObj's name) + a
//	               scratch Plan (PhaseRef = that scratch Phase's name),
//	               BOTH cascaded under targetObj (the real target
//	               Milestone) — never a scratch-under-scratch cascade.
//	"project"   -> a scratch Plan only, its PhaseRef a well-formed
//	               placeholder (schema requires MinLength=1;
//	               resolveRungWinnerParent's "project" case never Gets a
//	               Plan at all, so the value is never read), cascaded
//	               under targetObj (the real target Project).
//
// Every create is Create + apierrors.IsAlreadyExists-as-success, mirroring
// expandConfigDeclaredTidepool's own idiom (task_controller.go:438-443);
// scratch CR names are DETERMINISTIC off roundName, so a re-reconcile
// creates nothing new. Every scratch CR carries
// owner.LabelGenerateFilterHost="true" (checked by PlanReconciler's and
// PhaseReconciler's own reconcilePlannerDispatch, which short-circuit
// before ever building a planner envelope for it — T-59-07-02) and the
// project label (StampProjectLabel) for dashboard visibility as an
// ordinary tidepool hull node.
//
// Fails closed on an unknown rung — never a silent empty chain.
func ensureRungHostingChain(ctx context.Context, c client.Client, scheme *runtime.Scheme, rung string, targetObj client.Object, projectName, projectUID, roundName string) (planRef string, err error) {
	switch rung {
	case "plan":
		// The round's real target IS the Plan — no synthesis needed
		// (resolveRungWinnerParent's identical "plan" case).
		return targetObj.GetName(), nil

	case "phase":
		scratchPlan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: roundName + "-host-plan", Namespace: targetObj.GetNamespace()},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: targetObj.GetName()},
		}
		if cErr := createHostingScratchCR(ctx, c, scheme, "Plan", scratchPlan, targetObj, projectName, projectUID); cErr != nil {
			return "", cErr
		}
		return scratchPlan.Name, nil

	case "milestone":
		scratchPhase := &tideprojectv1alpha3.Phase{
			ObjectMeta: metav1.ObjectMeta{Name: roundName + "-host-phase", Namespace: targetObj.GetNamespace()},
			Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: targetObj.GetName()},
		}
		if cErr := createHostingScratchCR(ctx, c, scheme, "Phase", scratchPhase, targetObj, projectName, projectUID); cErr != nil {
			return "", cErr
		}
		scratchPlan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: roundName + "-host-plan", Namespace: targetObj.GetNamespace()},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: scratchPhase.Name},
		}
		if cErr := createHostingScratchCR(ctx, c, scheme, "Plan", scratchPlan, targetObj, projectName, projectUID); cErr != nil {
			return "", cErr
		}
		return scratchPlan.Name, nil

	case "project":
		scratchPlan := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: roundName + "-host-plan", Namespace: targetObj.GetNamespace()},
			Spec: tideprojectv1alpha3.PlanSpec{
				// PhaseRef is a schema-required (MinLength=1) placeholder never
				// read by resolveRungWinnerParent's "project" case, which
				// returns the Project directly with no Get at all.
				PhaseRef: roundName + "-host-plan-placeholder-phase",
			},
		}
		if cErr := createHostingScratchCR(ctx, c, scheme, "Plan", scratchPlan, targetObj, projectName, projectUID); cErr != nil {
			return "", cErr
		}
		return scratchPlan.Name, nil

	default:
		return "", fmt.Errorf("ensureRungHostingChain: rung %q has no hosting-chain synthesizer", rung)
	}
}

// createHostingScratchCR stamps the project label + the host-marker label,
// cascades obj's owner ref under targetObj (the round's REAL target —
// D-17, never under another scratch object), and Creates it —
// AlreadyExists is idempotent success (mirrors
// expandConfigDeclaredTidepool's Create+IsAlreadyExists idiom exactly).
func createHostingScratchCR(ctx context.Context, c client.Client, scheme *runtime.Scheme, kind string, obj client.Object, targetObj client.Object, projectName, projectUID string) error {
	owner.StampProjectLabel(obj, projectName)
	owner.StampProjectUIDLabel(obj, projectUID)
	labels := obj.GetLabels()
	if labels == nil {
		labels = make(map[string]string, 1)
	}
	labels[owner.LabelGenerateFilterHost] = "true"
	obj.SetLabels(labels)
	if oErr := owner.EnsureOwnerRef(obj, targetObj, scheme); oErr != nil {
		return fmt.Errorf("ensureRungHostingChain: ensure owner ref on scratch %s %q: %w", kind, obj.GetName(), oErr)
	}
	if cErr := c.Create(ctx, obj); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return fmt.Errorf("ensureRungHostingChain: create scratch %s %q: %w", kind, obj.GetName(), cErr)
		}
		// AlreadyExists: idempotent success.
	}
	return nil
}

// generateFilterRoundName is the deterministic seed-Task/hosting-chain name
// for a level's round anchored on targetObj — stable across reconciles
// (UID-keyed, never a counter), so re-Gets/re-Creates are idempotent by
// construction.
func generateFilterRoundName(level string, targetObj client.Object) string {
	return fmt.Sprintf("tide-genfilter-%s-%s", level, targetObj.GetUID())
}

// generateFilterRoundParkedCondition / reasonGenerateFilterOverMaxShape are
// package-local (mirrors tidepool_rails.go's own reasonTidepoolShapeCleared
// precedent — this plan's file boundary does not touch
// api/v1alpha3/shared_types.go) condition vocabulary for the round-trigger's
// OWN shape-ceiling park (D-03) — distinct from ConditionTidepoolShapeParked,
// which is Task-scoped only (OQ-2) and cannot be reused on a Plan/Phase/
// Milestone/Project CR.
const (
	conditionGenerateFilterRoundParked = "GenerateFilterRoundParked"
	reasonGenerateFilterOverMaxShape   = "GenerateFilterOverMaxShape"
	reasonGenerateFilterRoundCleared   = "GenerateFilterRoundCleared"
)

func generateFilterParkedMessage(level string, n int32, maxShape int) string {
	return fmt.Sprintf(
		"generate-and-filter round at level %q requests n=%d, exceeding the resolved maxShape ceiling %d; edit the config N or raise Project.Spec.Fanout(.Levels.%s).MaxShape",
		level, n, maxShape, level,
	)
}

// setGenerateFilterRoundParkedCondition stamps
// conditionGenerateFilterRoundParked=True. Idempotent — mirrors
// setTidepoolShapeParkedCondition's exact shape (tidepool_rails.go).
func setGenerateFilterRoundParkedCondition(conditions *[]metav1.Condition, level string, n int32, maxShape int) bool {
	existing := meta.FindStatusCondition(*conditions, conditionGenerateFilterRoundParked)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               conditionGenerateFilterRoundParked,
		Status:             metav1.ConditionTrue,
		Reason:             reasonGenerateFilterOverMaxShape,
		Message:            generateFilterParkedMessage(level, n, maxShape),
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// clearGenerateFilterRoundParkedCondition flips
// conditionGenerateFilterRoundParked to False ONLY when currently True —
// mirrors clearTidepoolShapeParkedCondition's exact idempotent shape
// (tidepool_rails.go).
func clearGenerateFilterRoundParkedCondition(conditions *[]metav1.Condition) bool {
	existing := meta.FindStatusCondition(*conditions, conditionGenerateFilterRoundParked)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return false
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               conditionGenerateFilterRoundParked,
		Status:             metav1.ConditionFalse,
		Reason:             reasonGenerateFilterRoundCleared,
		Message:            "generate-and-filter round n is within the resolved maxShape ceiling; the round may proceed.",
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// triggerGenerateFilterRound is the shared Phase 59 FAN-04 round-trigger
// check every seam's reconcilePlannerDispatch calls immediately BEFORE its
// existing single-planner dispatch tail (D-01/D-02/D-03) — after every
// terminal/approval/idempotency guard already returned control, so this
// only ever runs when the seam has not yet dispatched anything (ordinary
// OR round; must_have "dark = unchanged").
//
// Config gate CLOSED at level -> (false, ctrl.Result{}, nil): the caller's
// existing single-planner path runs byte-identical.
//
// Config gate OPEN -> resolves N (the CR's own authored
// GenerateFilterRequest.N when present, else the config default N — D-02's
// "config gate is the authority, a request fires only where the gate is
// open"), checks it against THIS level's own rails ceiling
// (ResolveTidepoolRails) and PARKS (never clamps, never falls back to the
// single-planner path) when over-ceiling, synthesizes the rung's hosting
// chain (ensureRungHostingChain), creates the seed Task
// (Tidepool{N, Reduce.Strategy=filter, Rung=level}, consumed by the
// UNMODIFIED expandConfigDeclaredTidepool — Pitfall 4), and returns
// triggered=true so the caller returns immediately.
//
// Idempotent via a deterministic seed-Task-name marker
// (generateFilterRoundName) checked FIRST — a re-reconcile after the round
// is materialized Gets the existing seed Task and returns triggered=true
// without re-running the gate/rails/hosting-chain sequence.
//
// The round's per-sibling budget reservation and wave-cap admission are
// NOT re-implemented here: once the seed Task expands into real sibling
// Tasks (expandConfigDeclaredTidepool), each sibling's OWN dispatch already
// runs through the EXISTING tidepoolWaveCapCheck/ensureTidepoolGroupReservation
// chokepoint (task_controller.go gateChecks, extended for the filter
// strategy by 59-06) — the SAME rails the config-declared Task-level
// tidepool path uses, never a second/weaker admission chain (D-03).
func triggerGenerateFilterRound(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	recorder record.EventRecorder,
	deps PlannerReconcilerDeps,
	targetObj client.Object,
	conditions *[]metav1.Condition,
	project *tideprojectv1alpha3.Project,
	level string,
	request *tideprojectv1alpha3.GenerateFilterRequest,
) (triggered bool, res ctrl.Result, err error) {
	defaults, gateOpen := deps.GenerateFilterDefaults[level]
	if !gateOpen || !defaults.Enabled {
		return false, ctrl.Result{}, nil
	}

	roundName := generateFilterRoundName(level, targetObj)

	// D-15/must_have "the trigger is idempotent": check the seed-Task marker
	// FIRST — a re-reconcile after materialization never re-runs the
	// gate/rails/hosting-chain sequence below.
	var existingSeed tideprojectv1alpha3.Task
	getErr := c.Get(ctx, client.ObjectKey{Namespace: targetObj.GetNamespace(), Name: roundName}, &existingSeed)
	if getErr == nil {
		return true, ctrl.Result{}, nil
	}
	if !apierrors.IsNotFound(getErr) {
		return false, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: get seed task %q: %w", roundName, getErr)
	}

	n := defaults.N
	if request != nil && request.N > 0 {
		n = request.N
	}

	// D-03: reject/park/hold — NEVER clamp. The ceiling is THIS level's own
	// rails (never the Task-level rails expandConfigDeclaredTidepool checks
	// internally, which would let an over-ceiling phase/milestone/project
	// round slip through under a larger task-level maxShape).
	rails := ResolveTidepoolRails(project, level, deps.FanoutDefaults)
	if int(n) > rails.MaxShape {
		before, ok := targetObj.DeepCopyObject().(client.Object)
		if !ok {
			return true, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: %T does not implement client.Object", targetObj)
		}
		patch := client.MergeFrom(before)
		if setGenerateFilterRoundParkedCondition(conditions, level, n, rails.MaxShape) {
			if pErr := c.Status().Patch(ctx, targetObj, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: patch parked condition: %w", pErr)
			}
			if recorder != nil {
				recorder.Event(targetObj, corev1.EventTypeWarning, reasonGenerateFilterOverMaxShape, generateFilterParkedMessage(level, n, rails.MaxShape))
			}
		}
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	// Recover path: a previously-parked round whose ceiling was raised (or
	// N lowered) clears the condition before proceeding — mirrors
	// clearTidepoolShapeParkedCondition's exact idempotent shape.
	if before, ok := targetObj.DeepCopyObject().(client.Object); ok {
		patch := client.MergeFrom(before)
		if clearGenerateFilterRoundParkedCondition(conditions) {
			if pErr := c.Status().Patch(ctx, targetObj, patch); pErr != nil {
				return false, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: clear parked condition: %w", pErr)
			}
		}
	}

	planRef, hErr := ensureRungHostingChain(ctx, c, scheme, level, targetObj, project.GetName(), string(project.GetUID()), roundName)
	if hErr != nil {
		return false, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: ensure hosting chain: %w", hErr)
	}

	// The seed Task doubles as the group's reduce CR once expanded
	// (expandConfigDeclaredTidepool patches it in place — reporter.ExpandTidepool's
	// own contract, materialize.go:488-507). FilesTouched/DeclaredOutputPaths are
	// schema-required (MinItems=1) placeholders. PromptPath is no longer a bare
	// placeholder (Phase 59 Plan 13 closes that documented gap): the request's
	// own inline Prompt (carried the way an ordinary planner-authored Task
	// carries its instruction inline in children/*.json's .spec.prompt field —
	// never a separately-staged file) rides SharedContext, and ExpandTidepool
	// (internal/reporter/materialize.go) is the write site that turns it into
	// the generate-filter/<round>/prompt.md file every candidate reads in-pod.
	seed := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: roundName, Namespace: targetObj.GetNamespace()},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{roundName},
			DeclaredOutputPaths: []string{roundName},
			PromptPath:          fmt.Sprintf("generate-filter/%s/prompt.md", roundName),
			SharedContext:       rungSeamGenerateFilterPrompt(targetObj),
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:    n,
				Rung: level,
				Reduce: &tideprojectv1alpha3.ReduceSpec{
					Strategy:   reduceStrategyFilter,
					MinSuccess: 1,
				},
			},
		},
	}
	owner.StampProjectLabel(seed, project.GetName())
	owner.StampProjectUIDLabel(seed, string(project.GetUID()))
	if oErr := owner.EnsureOwnerRef(seed, targetObj, scheme); oErr != nil {
		return false, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: ensure owner ref on seed task %q: %w", roundName, oErr)
	}
	if cErr := c.Create(ctx, seed); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return false, ctrl.Result{}, fmt.Errorf("triggerGenerateFilterRound: create seed task %q: %w", roundName, cErr)
		}
		// AlreadyExists: idempotent success (a concurrent reconcile won the race).
	}

	return true, ctrl.Result{}, nil
}

// tournamentRoundName is the deterministic seed-Task/hosting-chain name for
// a level's tournament round anchored on targetObj — mirrors
// generateFilterRoundName's exact UID-keyed idempotency, with a DISTINCT
// prefix so a tournament round's seed Task can never collide with a
// generate-filter round's own seed at the same targetObj.
func tournamentRoundName(level string, targetObj client.Object) string {
	return fmt.Sprintf("tide-tournament-%s-%s", level, targetObj.GetUID())
}

// conditionTournamentRoundParked / reasonTournamentOverMaxShape /
// reasonTournamentRoundCleared are package-local (mirrors
// generateFilterRoundParkedCondition's own package-local precedent above)
// condition vocabulary for the tournament round-trigger's OWN
// shape-ceiling park (D-03) — distinct from ConditionTidepoolShapeParked
// (Task-scoped only, OQ-2) and from conditionGenerateFilterRoundParked (the
// sibling round class), so the two round classes' own parks never collide
// or clobber each other's condition.
const (
	conditionTournamentRoundParked = "TournamentRoundParked"
	reasonTournamentOverMaxShape   = "TournamentOverMaxShape"
	reasonTournamentRoundCleared   = "TournamentRoundCleared"
)

func tournamentParkedMessage(level string, n int32, maxShape int) string {
	return fmt.Sprintf(
		"tournament round at level %q requests n=%d, exceeding the resolved maxShape ceiling %d; edit the config N or raise Project.Spec.Fanout(.Levels.%s).MaxShape",
		level, n, maxShape, level,
	)
}

// setTournamentRoundParkedCondition stamps conditionTournamentRoundParked=
// True. Idempotent — mirrors setGenerateFilterRoundParkedCondition's exact
// shape.
func setTournamentRoundParkedCondition(conditions *[]metav1.Condition, level string, n int32, maxShape int) bool {
	existing := meta.FindStatusCondition(*conditions, conditionTournamentRoundParked)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               conditionTournamentRoundParked,
		Status:             metav1.ConditionTrue,
		Reason:             reasonTournamentOverMaxShape,
		Message:            tournamentParkedMessage(level, n, maxShape),
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// clearTournamentRoundParkedCondition flips conditionTournamentRoundParked
// to False ONLY when currently True — mirrors
// clearGenerateFilterRoundParkedCondition's exact idempotent shape.
func clearTournamentRoundParkedCondition(conditions *[]metav1.Condition) bool {
	existing := meta.FindStatusCondition(*conditions, conditionTournamentRoundParked)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return false
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               conditionTournamentRoundParked,
		Status:             metav1.ConditionFalse,
		Reason:             reasonTournamentRoundCleared,
		Message:            "tournament round n is within the resolved maxShape ceiling; the round may proceed.",
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// triggerTournamentRound is triggerGenerateFilterRound's Phase 61 FAN-05
// sibling: structurally identical control flow (config gate -> idempotency
// -> rails-ceiling park -> hosting chain -> seed a Task) — see
// triggerGenerateFilterRound's doc comment above for the full
// control-flow rationale (idempotent seed-marker check, D-03
// reject/park/never-clamp rails, hosting-chain synthesis,
// AlreadyExists-idempotent Create); every point there applies here
// unchanged, substituting "tournament" for "generate-and-filter"
// throughout.
//
// The produced seed carries Reduce{Strategy: reduceStrategyTournament}
// (instead of reduceStrategyFilter), its own tournament/-prefixed
// PromptPath — the staging precondition 61-03's generalized round-staging
// gate and isRoundSeedTask (task_controller.go) both key on via
// tournamentPromptPathPrefix — and its own seed-name prefix
// (tournamentRoundName), so a tournament round's seed Task can never
// collide with a generate-filter round's own seed anchored on the same
// targetObj. K (the per-candidate panel seat count) is NOT stored on the
// seed — the reduce path re-derives it from Deps.TournamentDefaults[level]
// at reduce time (61-CONTEXT D-02), mirroring how this trigger never stores
// N's own defaulted-vs-requested provenance either.
func triggerTournamentRound(
	ctx context.Context,
	c client.Client,
	scheme *runtime.Scheme,
	recorder record.EventRecorder,
	deps PlannerReconcilerDeps,
	targetObj client.Object,
	conditions *[]metav1.Condition,
	project *tideprojectv1alpha3.Project,
	level string,
	request *tideprojectv1alpha3.TournamentRequest,
) (triggered bool, res ctrl.Result, err error) {
	defaults, gateOpen := deps.TournamentDefaults[level]
	if !gateOpen || !defaults.Enabled {
		return false, ctrl.Result{}, nil
	}

	roundName := tournamentRoundName(level, targetObj)

	// D-15/must_have "the trigger is idempotent": check the seed-Task marker
	// FIRST — a re-reconcile after materialization never re-runs the
	// gate/rails/hosting-chain sequence below.
	var existingSeed tideprojectv1alpha3.Task
	getErr := c.Get(ctx, client.ObjectKey{Namespace: targetObj.GetNamespace(), Name: roundName}, &existingSeed)
	if getErr == nil {
		return true, ctrl.Result{}, nil
	}
	if !apierrors.IsNotFound(getErr) {
		return false, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: get seed task %q: %w", roundName, getErr)
	}

	n := defaults.N
	if request != nil && request.N > 0 {
		n = request.N
	}

	// D-03: reject/park/hold — NEVER clamp. The ceiling is THIS level's own
	// rails (never the Task-level rails expandConfigDeclaredTidepool checks
	// internally, which would let an over-ceiling phase/milestone/project
	// round slip through under a larger task-level maxShape).
	rails := ResolveTidepoolRails(project, level, deps.FanoutDefaults)
	if int(n) > rails.MaxShape {
		before, ok := targetObj.DeepCopyObject().(client.Object)
		if !ok {
			return true, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: %T does not implement client.Object", targetObj)
		}
		patch := client.MergeFrom(before)
		if setTournamentRoundParkedCondition(conditions, level, n, rails.MaxShape) {
			if pErr := c.Status().Patch(ctx, targetObj, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: patch parked condition: %w", pErr)
			}
			if recorder != nil {
				recorder.Event(targetObj, corev1.EventTypeWarning, reasonTournamentOverMaxShape, tournamentParkedMessage(level, n, rails.MaxShape))
			}
		}
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	// Recover path: a previously-parked round whose ceiling was raised (or
	// N lowered) clears the condition before proceeding — mirrors
	// clearTournamentRoundParkedCondition's exact idempotent shape.
	if before, ok := targetObj.DeepCopyObject().(client.Object); ok {
		patch := client.MergeFrom(before)
		if clearTournamentRoundParkedCondition(conditions) {
			if pErr := c.Status().Patch(ctx, targetObj, patch); pErr != nil {
				return false, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: clear parked condition: %w", pErr)
			}
		}
	}

	planRef, hErr := ensureRungHostingChain(ctx, c, scheme, level, targetObj, project.GetName(), string(project.GetUID()), roundName)
	if hErr != nil {
		return false, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: ensure hosting chain: %w", hErr)
	}

	// The seed Task doubles as the group's reduce CR once expanded
	// (expandConfigDeclaredTidepool patches it in place, exactly like the
	// generate-filter seed above). FilesTouched/DeclaredOutputPaths are
	// schema-required (MinItems=1) placeholders. PromptPath carries the
	// tournament/ prefix REQUIRED by 61-03's generalized round-staging gate
	// (WriteRoundPrompt) — without it the round's candidates would dispatch
	// to an unwritten file. SharedContext carries the round's own inline
	// decomposition prompt (rungSeamTournamentPrompt: the request's own
	// Prompt when present, else the seam object's own SharedContext).
	seed := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: roundName, Namespace: targetObj.GetNamespace()},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{roundName},
			DeclaredOutputPaths: []string{roundName},
			PromptPath:          fmt.Sprintf("tournament/%s/prompt.md", roundName),
			SharedContext:       rungSeamTournamentPrompt(targetObj),
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:    n,
				Rung: level,
				Reduce: &tideprojectv1alpha3.ReduceSpec{
					Strategy:   reduceStrategyTournament,
					MinSuccess: 1,
				},
			},
		},
	}
	owner.StampProjectLabel(seed, project.GetName())
	owner.StampProjectUIDLabel(seed, string(project.GetUID()))
	if oErr := owner.EnsureOwnerRef(seed, targetObj, scheme); oErr != nil {
		return false, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: ensure owner ref on seed task %q: %w", roundName, oErr)
	}
	if cErr := c.Create(ctx, seed); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return false, ctrl.Result{}, fmt.Errorf("triggerTournamentRound: create seed task %q: %w", roundName, cErr)
		}
		// AlreadyExists: idempotent success (a concurrent reconcile won the race).
	}

	return true, ctrl.Result{}, nil
}

// setTournamentGenerateFilterConflictCondition stamps
// ConditionDynamicWorkflowConflict=True (D-12) — mirrors
// setTidepoolShapeParkedCondition's exact idempotent shape (drafted
// verbatim in 61-RESEARCH.md).
func setTournamentGenerateFilterConflictCondition(conditions *[]metav1.Condition, level string) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionDynamicWorkflowConflict)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionDynamicWorkflowConflict,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled,
		Message:            tournamentGenerateFilterConflictMessage(level),
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// clearTournamentGenerateFilterConflictCondition flips
// ConditionDynamicWorkflowConflict to False ONLY when currently True — the
// recover path once the operator disables one of the two conflicting config
// gates, or a re-materialized child no longer authors both request fields.
func clearTournamentGenerateFilterConflictCondition(conditions *[]metav1.Condition) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionDynamicWorkflowConflict)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return false
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionDynamicWorkflowConflict,
		Status:             metav1.ConditionFalse,
		Reason:             "DynamicWorkflowConflictCleared",
		Message:            "at most one dynamic-workflow gate/request is active; round dispatch resumed.",
		LastTransitionTime: metav1.Now(),
	})
	return true
}

func tournamentGenerateFilterConflictMessage(level string) string {
	return fmt.Sprintf(
		"both tournament and generateFilter config gates are enabled at level %q, or a single child authored both request fields; exactly one dynamic-workflow shape must be active at a time — this is a config error, not a request-level choice",
		level,
	)
}

// checkTournamentGenerateFilterConflict is the D-12 mutual-exclusion check
// every seam's reconcilePlannerDispatch calls ONCE per reconcile,
// immediately BEFORE either triggerGenerateFilterRound or
// triggerTournamentRound fires for level — at the call site, never inside
// either trigger function, so both stay independently reusable and neither
// grows a dependency on the other's config gate.
//
// conflicted=true means the caller MUST return immediately without firing
// either round: both level-wide config gates resolved open at once, OR the
// seam object itself authored both request fields
// (hasGenerateFilterRequest && hasTournamentRequest) — either shape is a
// silent-precedence-pick hazard (T-61-09), so this always parks loudly via
// ConditionDynamicWorkflowConflict + a Warning event rather than picking a
// winner. conflicted=false means at most one gate/request is active; any
// stale True condition was already cleared as the recover path.
func checkTournamentGenerateFilterConflict(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	deps PlannerReconcilerDeps,
	targetObj client.Object,
	conditions *[]metav1.Condition,
	level string,
	hasGenerateFilterRequest bool,
	hasTournamentRequest bool,
) (conflicted bool, res ctrl.Result, err error) {
	gfDefaults, gfGateOpen := deps.GenerateFilterDefaults[level]
	tDefaults, tGateOpen := deps.TournamentDefaults[level]
	bothGatesOpen := gfGateOpen && gfDefaults.Enabled && tGateOpen && tDefaults.Enabled
	bothRequestsAuthored := hasGenerateFilterRequest && hasTournamentRequest

	if !bothGatesOpen && !bothRequestsAuthored {
		if before, ok := targetObj.DeepCopyObject().(client.Object); ok {
			patch := client.MergeFrom(before)
			if clearTournamentGenerateFilterConflictCondition(conditions) {
				if pErr := c.Status().Patch(ctx, targetObj, patch); pErr != nil {
					return false, ctrl.Result{}, fmt.Errorf("checkTournamentGenerateFilterConflict: clear conflict condition: %w", pErr)
				}
			}
		}
		return false, ctrl.Result{}, nil
	}

	before, ok := targetObj.DeepCopyObject().(client.Object)
	if !ok {
		return true, ctrl.Result{}, fmt.Errorf("checkTournamentGenerateFilterConflict: %T does not implement client.Object", targetObj)
	}
	patch := client.MergeFrom(before)
	if setTournamentGenerateFilterConflictCondition(conditions, level) {
		if pErr := c.Status().Patch(ctx, targetObj, patch); pErr != nil {
			return true, ctrl.Result{}, fmt.Errorf("checkTournamentGenerateFilterConflict: patch conflict condition: %w", pErr)
		}
		if recorder != nil {
			recorder.Event(targetObj, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonTournamentGenerateFilterBothEnabled, tournamentGenerateFilterConflictMessage(level))
		}
	}
	return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}
