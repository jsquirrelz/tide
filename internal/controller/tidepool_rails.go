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

// tidepool_rails.go — FAN-02 dispatch-admission rails for the Phase 56
// tidepool fan-out/reduce primitive: three distinct, independently-
// diagnosable gates (Pitfall 8 discipline — never one combined condition):
//
//  1. tidepoolShapeGateCheck — a config-declared tidepool shape over the
//     resolved maxShape ceiling PARKS benignly (D-10 leg 2), mirroring
//     unsupported_vendor.go's vendorGateCheck shape verbatim in structure.
//  2. tidepoolWaveCapCheck — dispatching a group whose siblings would push
//     the project's in-flight fanned-sibling count past the resolved
//     aggregate cap HOLDS the WHOLE group (D-10 leg 3 / D-12), one more
//     entry in the dispatch-admission hold chain alongside
//     checkDispatchHolds.
//  3. ensureTidepoolGroupReservation — the whole-shape budget reservation is
//     ensured before the first group member's Job is created (D-13); an
//     insufficient-headroom refusal routes through the EXISTING
//     ConditionBudgetBlocked condition (never a new "tidepool budget"
//     condition — Pitfall 8), before any group member spends a cent.
//
// D-10: NO CLAMPING, ANYWHERE. Every gate here either parks/holds/refuses —
// none of them ever rewrites a shape's declared N.
package controller

import (
	"context"
	"fmt"
	"strconv"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// reasonTidepoolShapeCleared / reasonTidepoolWaveCapCleared are the Reason
// strings stamped on the recover (clear) path of the two tidepool rails
// conditions. metav1.Condition.Reason is a free-form string (not CRD-enum
// constrained, unlike ReduceSpec.Strategy) — kept package-local here rather
// than added to api/v1alpha3/shared_types.go's ReasonTidepool* block, which
// this plan's file boundary does not touch (only ReasonTidepoolOverMaxShape/
// ReasonTidepoolWaveCapExceeded/ReasonTidepoolGroupFailed exist there today).
const (
	reasonTidepoolShapeCleared   = "TidepoolShapeCleared"
	reasonTidepoolWaveCapCleared = "TidepoolWaveCapCleared"
)

// ---------- tidepoolShapeGateCheck (D-10 leg 2) ----------

// tidepoolShapeParkedMessage names both the requested width and the
// resolved ceiling for operator remediation — mirrors
// unsupportedVendorMessage's naming-both-sides convention.
func tidepoolShapeParkedMessage(n int32, rails TidepoolRails) string {
	return fmt.Sprintf(
		"tidepool shape requests n=%d, exceeding the resolved maxShape ceiling %d; edit the Task's tidepool.n or raise Project.Spec.Fanout(.Levels.Task).MaxShape",
		n, rails.MaxShape,
	)
}

// setTidepoolShapeParkedCondition stamps ConditionTidepoolShapeParked=True
// when a config-declared tidepool shape exceeds rails.MaxShape. Idempotent —
// returns false (no caller-visible change) when already True; returns true
// when a NEW True transition occurred, signalling the caller should
// Status().Patch and emit a Warning event. Mirrors
// setUnsupportedVendorCondition's exact idempotent shape.
func setTidepoolShapeParkedCondition(conditions *[]metav1.Condition, n int32, rails TidepoolRails) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionTidepoolShapeParked,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonTidepoolOverMaxShape,
		Message:            tidepoolShapeParkedMessage(n, rails),
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// clearTidepoolShapeParkedCondition flips ConditionTidepoolShapeParked to
// False (Reason=TidepoolShapeCleared) ONLY when currently True — the
// recover path once the shape is edited down or the ceiling is raised.
// Returns true when a change occurred (caller should Status().Patch);
// returns false when absent or already False (no spurious patch on every
// green reconcile). Mirrors clearUnsupportedVendorCondition.
func clearTidepoolShapeParkedCondition(conditions *[]metav1.Condition) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return false
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionTidepoolShapeParked,
		Status:             metav1.ConditionFalse,
		Reason:             reasonTidepoolShapeCleared,
		Message:            "tidepool shape is within the resolved maxShape ceiling; expansion resumed.",
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// tidepoolShapeGateCheck is the uniform D-10-leg-2 gate the config-declared
// expansion path calls BEFORE creating any sibling CR. task is the
// dispatching CR whose Status.Conditions receives the condition; conditions
// is a pointer to task's own Status.Conditions slice (mirrors
// vendorGateCheck's obj/conditions split, specialized to *Task since
// tidepool is Task-scoped only — task_types.go's own OQ-2 resolution).
//
// parked=true means the caller must return (res, nil) immediately without
// creating any sibling CR or dispatching any Job — no error, no Failed
// transition, benign park (the Phase-54 UnsupportedVendor D-06 precedent).
// parked=false means expansion/dispatch may proceed; any stale True
// condition was already cleared as the recover path. recorder may be nil
// (nil-safe — every other reconciler's "every use guarded by
// r.Recorder != nil" convention) — a nil recorder skips the Warning event,
// never the condition patch itself, so "never silent" holds on the
// condition alone.
func tidepoolShapeGateCheck(
	ctx context.Context,
	c client.Client,
	recorder record.EventRecorder,
	task *tideprojectv1alpha3.Task,
	conditions *[]metav1.Condition,
	n int32,
	rails TidepoolRails,
) (parked bool, res ctrl.Result, err error) {
	if int(n) > rails.MaxShape {
		patch := client.MergeFrom(task.DeepCopy())
		if setTidepoolShapeParkedCondition(conditions, n, rails) {
			if pErr := c.Status().Patch(ctx, task, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("patch TidepoolShapeParked condition: %w", pErr)
			}
			if recorder != nil {
				recorder.Event(task, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonTidepoolOverMaxShape, tidepoolShapeParkedMessage(n, rails))
			}
		}
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	patch := client.MergeFrom(task.DeepCopy())
	if clearTidepoolShapeParkedCondition(conditions) {
		if pErr := c.Status().Patch(ctx, task, patch); pErr != nil {
			logf.FromContext(ctx).Error(pErr, "could not clear TidepoolShapeParked condition (non-fatal)")
		}
	}
	return false, ctrl.Result{}, nil
}

// ---------- tidepoolWaveCapCheck (D-10 leg 3 / D-12) ----------

// tidepoolWaveCapMessage names the group size, the resulting total, and the
// resolved cap for operator remediation.
func tidepoolWaveCapMessage(otherNonTerminal, groupN, cap int) string {
	return fmt.Sprintf(
		"tidepool group of %d sibling(s) would push the project's in-flight fanned-sibling count to %d, exceeding the resolved aggregate cap %d; holding the WHOLE group until capacity frees",
		groupN, otherNonTerminal+groupN, cap,
	)
}

// setTidepoolWaveCapHeldCondition stamps ConditionTidepoolWaveCapHeld=True.
// Idempotent — mirrors setTidepoolShapeParkedCondition's shape.
func setTidepoolWaveCapHeldCondition(conditions *[]metav1.Condition, otherNonTerminal, groupN, cap int) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionTidepoolWaveCapHeld,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonTidepoolWaveCapExceeded,
		Message:            tidepoolWaveCapMessage(otherNonTerminal, groupN, cap),
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// clearTidepoolWaveCapHeldCondition flips ConditionTidepoolWaveCapHeld to
// False (Reason=TidepoolWaveCapCleared) ONLY when currently True — the
// recover path once other groups' fanned siblings drain to terminal.
func clearTidepoolWaveCapHeldCondition(conditions *[]metav1.Condition) bool {
	existing := meta.FindStatusCondition(*conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return false
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionTidepoolWaveCapHeld,
		Status:             metav1.ConditionFalse,
		Reason:             reasonTidepoolWaveCapCleared,
		Message:            "wave capacity freed; tidepool group dispatch resumed.",
		LastTransitionTime: metav1.Now(),
	})
	return true
}

// isTerminalSiblingPhase and isNeverVerifiedSiblingPhase deliberately answer
// two DIFFERENT questions about a tidepool sibling's Status.Phase (a plain
// string), both file-scoped so every sibling-phase-check site in this file
// shares one definition each rather than repeating the comparisons.
// Succeeded is the phase that separates them: it is terminal (occupancy
// purposes) but IS verified (a Succeeded candidate's filter/tournament
// verifier slot legitimately stays held). Culled belongs in BOTH answers —
// a culled candidate (OVR-01, a human-decided terminal) is terminal AND
// will never be verified — see F2 (audit items, T-64-06/T-64-29).

// isTerminalSiblingPhase reports whether phase has reached a terminal state
// for OCCUPANCY purposes: Succeeded, Failed, or Culled. A culled sibling
// must not hold wave capacity for a group that will never run, and must not
// block a tidepool reduce's readiness decision — the same reason a
// Succeeded/Failed sibling already stops counting.
func isTerminalSiblingPhase(phase string) bool {
	return phase == tideprojectv1alpha3.LevelPhaseSucceeded ||
		phase == tideprojectv1alpha3.LevelPhaseFailed ||
		phase == tideprojectv1alpha3.LevelPhaseCulled
}

// isNeverVerifiedSiblingPhase reports whether phase means "this candidate
// will never be verified", so its derived filter-verifier/tournament-seat
// reservation slots must be dropped: Failed or Culled. A culled sibling's
// derived slots must never be re-added by a co-sibling's admission
// reconcile — that would silently undo the cull refund's release
// (refundSeed, plan 64-03) on the very next reconcile (T-64-29).
func isNeverVerifiedSiblingPhase(phase string) bool {
	return phase == tideprojectv1alpha3.LevelPhaseFailed ||
		phase == tideprojectv1alpha3.LevelPhaseCulled
}

// tidepoolWaveCapCheck is the D-12 whole-group hold gate: it lists every
// sibling-role Task in task's namespace (scoped additionally by
// owner.LabelProject when present on task, keeping distinct projects
// sharing a namespace from cross-counting), partitions them into "this
// task's own group" (groupN — the shape's fixed width; all N siblings are
// materialized atomically so a live count over the group label IS N) and
// "non-terminal siblings belonging to OTHER groups" (otherNonTerminal —
// D-12's project-wide in-flight count). Holds the WHOLE group iff
// otherNonTerminal+groupN > rails.AggregateCap — NEVER a partial admission,
// never clamped (D-10).
//
// held=true means the caller must return (res, nil) immediately without
// creating any Job for this sibling. held=false means the aggregate cap has
// headroom for this group; any stale True condition was already cleared.
//
// Plan 61-17 (61-VERIFICATION.md gap 1 / truth 10, defense in depth): the
// empty-group case (groupID == "") is NOT a real group — it is the shared
// bucket every group-less Task (today, only the tournament merge member,
// task_controller.go's gateChecksTidepoolSibling already routes it around
// this function entirely as the primary fix) falls into. A real group's
// groupN is deliberately a fixed-width count including terminal members
// (218-231 above: all N siblings materialize atomically, so counting them
// all is correct and intentional). The empty-group bucket has no such
// atomicity guarantee — group-less Tasks accumulate independently across a
// project's whole lifetime and are never deleted on success — so a terminal
// (Succeeded/Failed) member of THAT bucket must be skipped exactly like
// otherNonTerminal's cross-group terminal skip below, or it would be
// counted as live capacity forever. This guard fires ONLY when
// groupID == ""; a real group's fixed-width count at groupID != "" is
// untouched.
func tidepoolWaveCapCheck(
	ctx context.Context,
	c client.Client,
	task *tideprojectv1alpha3.Task,
	conditions *[]metav1.Condition,
	rails TidepoolRails,
) (held bool, res ctrl.Result, err error) {
	groupID := task.Labels[owner.LabelTidepoolGroup]

	listLabels := client.MatchingLabels{owner.LabelTidepoolRole: tidepoolRoleSibling}
	if pn := task.Labels[owner.LabelProject]; pn != "" {
		listLabels[owner.LabelProject] = pn
	}

	var siblings tideprojectv1alpha3.TaskList
	if lErr := c.List(ctx, &siblings, client.InNamespace(task.Namespace), listLabels); lErr != nil {
		return true, ctrl.Result{}, fmt.Errorf("tidepoolWaveCapCheck: list sibling tasks: %w", lErr)
	}

	groupN := 0
	otherNonTerminal := 0
	for i := range siblings.Items {
		s := &siblings.Items[i]
		if s.Labels[owner.LabelTidepoolGroup] == groupID {
			if groupID == "" && isTerminalSiblingPhase(s.Status.Phase) {
				continue // terminal group-less sibling — no longer occupies wave capacity (61-17)
			}
			groupN++
			continue
		}
		if isTerminalSiblingPhase(s.Status.Phase) {
			continue // terminal — no longer occupies wave capacity
		}
		otherNonTerminal++
	}

	if otherNonTerminal+groupN > rails.AggregateCap {
		patch := client.MergeFrom(task.DeepCopy())
		if setTidepoolWaveCapHeldCondition(conditions, otherNonTerminal, groupN, rails.AggregateCap) {
			if pErr := c.Status().Patch(ctx, task, patch); pErr != nil {
				return true, ctrl.Result{}, fmt.Errorf("patch TidepoolWaveCapHeld condition: %w", pErr)
			}
		}
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	patch := client.MergeFrom(task.DeepCopy())
	if clearTidepoolWaveCapHeldCondition(conditions) {
		if pErr := c.Status().Patch(ctx, task, patch); pErr != nil {
			logf.FromContext(ctx).Error(pErr, "could not clear TidepoolWaveCapHeld condition (non-fatal)")
		}
	}
	return false, ctrl.Result{}, nil
}

// ---------- ensureTidepoolGroupReservation (D-13) ----------

// setTidepoolGroupBudgetBlocked stamps the PROJECT-wide ConditionBudgetBlocked
// (the SAME condition/reason setBudgetBlockedIfNeeded uses — Pitfall 8: never
// a new "tidepool budget" condition) when reserving an entire group's
// whole-shape total would exceed the configured budget cap. Idempotent — a
// no-op when the condition is already True (setBudgetBlockedIfNeeded's own
// bidirectional set/clear, driven by the real committed-spend check, is
// still what clears it on cap-raise; this function only ever sets).
func setTidepoolGroupBudgetBlocked(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, total, reserved int64) error {
	existing := meta.FindStatusCondition(project.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return nil // idempotent
	}
	patch := client.MergeFrom(project.DeepCopy())
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:   tideprojectv1alpha3.ConditionBudgetBlocked,
		Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonBudgetCapReached,
		Message: fmt.Sprintf(
			"tidepool group reservation of %d cents (+ %d already reserved) would exceed the budget cap; refusing to reserve or dispatch any group member (D-13: refuse before any spend)",
			total, reserved,
		),
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, project, patch)
}

// ensureTidepoolGroupReservation implements D-13's whole-shape up-front
// reservation: it resolves task's group members (via LabelTidepoolGroup),
// fetches the group's reduce CR (named by the group ID — D-15) to determine
// its reduce.strategy execution class (D-04: "judge" dispatches a billable
// Job and needs its own reservation slot; "quorum" completes in-controller
// with a zero-cost reservation slot so the group's rederivation shape stays
// uniform across every member), computes the group TOTAL, and checks
// HasHeadroom with that TOTAL before reserving a single cent.
//
// blocked=true means the caller must halt dispatch for this sibling without
// creating any Job — insufficient headroom routes through the EXISTING
// ConditionBudgetBlocked condition (setTidepoolGroupBudgetBlocked), never a
// new condition type. blocked=false means the WHOLE group was reserved
// (ReserveGroup — idempotent on re-run, Store overwrite not accumulate) and
// dispatch may proceed for this sibling.
//
// task with no LabelTidepoolGroup label is not a tidepool member — a
// no-op (false, nil), so this function is safe to call unconditionally
// from any dispatch-admission site that already knows to gate the call on
// LabelTidepoolRole=sibling.
//
// tournamentDefaults resolves K for a tournament reduce (Phase 61 D-13):
// mirrors ResolveTidepoolRails' own (project, level, helmDefaults) house
// convention — a small, cheaply-passable chart-config map, rather than a
// broad Deps handle, so this stays a free function with no controller
// receiver. Every non-tournament caller (quorum/judge/filter, and every
// existing tidepool_rails_test.go call site) passes nil — a nil map read
// is the zero value, so K only matters under reduceIsTournament below.
func ensureTidepoolGroupReservation(
	ctx context.Context,
	c client.Client,
	reservations *budget.ReservationStore,
	project *tideprojectv1alpha3.Project,
	task *tideprojectv1alpha3.Task,
	reserveEstimateCents int64,
	tournamentDefaults map[string]pkgdispatch.TournamentLevelDefault,
) (blocked bool, err error) {
	groupID := task.Labels[owner.LabelTidepoolGroup]
	if groupID == "" {
		return false, nil
	}

	var reduce tideprojectv1alpha3.Task
	if gErr := c.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: groupID}, &reduce); gErr != nil {
		return false, fmt.Errorf("ensureTidepoolGroupReservation: get reduce task %q: %w", groupID, gErr)
	}

	var siblings tideprojectv1alpha3.TaskList
	listLabels := client.MatchingLabels{owner.LabelTidepoolRole: tidepoolRoleSibling, owner.LabelTidepoolGroup: groupID}
	if lErr := c.List(ctx, &siblings, client.InNamespace(task.Namespace), listLabels); lErr != nil {
		return false, fmt.Errorf("ensureTidepoolGroupReservation: list sibling tasks: %w", lErr)
	}

	reduceIsJudge := reduce.Spec.Tidepool != nil && reduce.Spec.Tidepool.Reduce != nil && reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyJudge
	// reduceIsFilter (Phase 59 FAN-04 D-16): a filter round dispatches ONE
	// K=1 filter-verifier Job per candidate sibling (dispatchOneFilterVerifier,
	// tidepool.go) IN ADDITION to that sibling's own planner Job — so the
	// round's whole-shape total needs N extra estimate slots, one per
	// candidate. The verifier slot lives on its OWN store key
	// (filterVerifierReservationKey, Phase 59 code review WR-06) — a
	// candidate's filter-verifier dispatches only AFTER the candidate reaches
	// Succeeded, and the candidate's own completion path settles its UID
	// entry, so folding the verifier estimate into the candidate's entry
	// would free the verifier's headroom before the verifier ever ran. The
	// distinct key holds until the round's verdict fold releases it
	// (releaseFilterVerifierReservations) or the group fails.
	reduceIsFilter := reduce.Spec.Tidepool != nil && reduce.Spec.Tidepool.Reduce != nil && reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyFilter

	// reduceIsTournament (Phase 61 FAN-05 D-13): a tournament round dispatches
	// K independent verifier Jobs PER candidate sibling (dispatchTournamentPanel,
	// tournament.go) — the round's whole-shape total needs N*K extra estimate
	// slots (one per candidate per seat), plus ONE more slot on the reduce's
	// own UID for the merge stage (the "+1" in N*(1+K)+1 — mirrors reduceIsJudge's
	// existing single-slot-on-reduce-UID pattern below). resolvedK reads the
	// reduce's own Rung against tournamentDefaults — never stored on
	// TidepoolSpec (61-CONTEXT D-02) — falling back to 1 when unconfigured
	// (defensive; a real tournament round is only ever triggered under an
	// open config gate that already validated a non-nil Panel).
	reduceIsTournament := reduce.Spec.Tidepool != nil && reduce.Spec.Tidepool.Reduce != nil && reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyTournament
	resolvedK := 1
	if reduceIsTournament {
		if d, ok := tournamentDefaults[reduce.Spec.Tidepool.Rung]; ok && d.Panel != nil && d.Panel.K > 0 {
			resolvedK = d.Panel.K
		}
	}

	// Per-slot lifecycle guards (WR-06's second half): a slot is included in
	// the estimates map ONLY while its dispatch is still owed. A terminal
	// sibling's planner slot was already settled/released by that sibling's
	// own completion path — re-reserving it here (the pre-fix `incremental =
	// total - groupAlreadyReserved` re-inflation) would leak headroom
	// permanently, since nothing ever settles a terminal sibling's slot a
	// second time. A Failed sibling's verifier slot is dropped too: a Failed
	// candidate is never verified. All sibling admissions happen while at
	// least one sibling is non-terminal and filter-verifier Jobs dispatch
	// only after ALL siblings are terminal (checkTidepoolReduceReadiness's
	// ready gate), so a still-owed verifier slot can never be dropped by a
	// racing admission.
	//
	// F2 (T-64-29): isTerminalSiblingPhase and isNeverVerifiedSiblingPhase
	// deliberately answer two DIFFERENT questions — terminal-for-occupancy
	// vs never-verified-so-drop-the-slot. Succeeded is the phase that
	// separates them: it is terminal (drops the bare planner slot once
	// settled) but IS verified (its filter/tournament slot legitimately
	// stays held — TestEnsureTidepoolGroupReservation_Filter_
	// VerifierSlotSurvivesCandidateSettle pins this). Culled belongs in
	// BOTH answers: a culled candidate is terminal AND never verified, so
	// it drops its planner slot AND its derived verifier slots. Before this
	// fix, a Culled sibling was !terminal (only Succeeded/Failed were
	// recognized) and its derived-slot guard only excluded Failed, so a
	// culled sibling's bare AND derived reservation keys were re-added by
	// EVERY co-sibling's admission reconcile — silently reversing the cull
	// refund's release (plan 64-03's refundSeed) on the very next reconcile.
	estimates := make(map[string]int64, 2*len(siblings.Items)+1)
	for i := range siblings.Items {
		s := &siblings.Items[i]
		phase := s.Status.Phase
		if !isTerminalSiblingPhase(phase) {
			estimates[string(s.UID)] = reserveEstimateCents
		}
		if reduceIsFilter && !isNeverVerifiedSiblingPhase(phase) {
			estimates[filterVerifierReservationKey(string(s.UID))] = reserveEstimateCents
		}
		// Phase 61 D-13: K slots per candidate instead of filter's single
		// slot — a Failed or Culled candidate drops its K verify slots
		// (never verified), same per-slot lifecycle discipline as the
		// filter slot above.
		if reduceIsTournament && !isNeverVerifiedSiblingPhase(phase) {
			for seat := 0; seat < resolvedK; seat++ {
				estimates[filterVerifierReservationKey(string(s.UID))+"-seat"+strconv.Itoa(seat)] = reserveEstimateCents
			}
		}
	}
	switch {
	case reduceIsJudge:
		estimates[string(reduce.UID)] = reserveEstimateCents
	case reduceIsTournament:
		// Phase 61 D-13: the "+1" merge-stage slot — ONE more Job, dispatched
		// BY the reduce CR itself (a synthetic tidepool member, 61-04), keyed
		// on the reduce CR's own UID exactly like reduceIsJudge's slot above.
		// Drops once the merge Job settles (61-04's own close-out concern).
		estimates[string(reduce.UID)] = reserveEstimateCents
	default:
		estimates[string(reduce.UID)] = 0
	}

	var total int64
	for _, cents := range estimates {
		total += cents
	}

	// D-13 idempotent admission (regression: the D-14.2 billable-proof deadlock).
	// The headroom gate must charge only the INCREMENTAL reservation this call
	// adds — not the full group total. HasHeadroom sums TotalReserved()
	// internally, which ALREADY includes any reservation a prior member's
	// admission made for this same group (ReserveGroup is a Store overwrite, so
	// re-running never grows the pool). Re-checking the full total against it
	// double-counts the group's own reservation, so once the cap is < ~2x the
	// group total every member after the first blocks permanently and the
	// tidepool deadlocks at one dispatched sibling (minSuccess unreachable).
	// Subtracting what the group already holds makes admission idempotent: the
	// first member pays the full total; re-reconciles and later siblings see a
	// zero delta and pass without re-gating.
	var groupAlreadyReserved int64
	for uid := range estimates {
		groupAlreadyReserved += reservations.ReservedFor(uid)
	}
	incremental := max(total-groupAlreadyReserved, 0)

	if incremental > 0 && !reservations.HasHeadroom(project, incremental) {
		if pErr := setTidepoolGroupBudgetBlocked(ctx, c, project, total, reservations.TotalReserved()); pErr != nil {
			return true, fmt.Errorf("ensureTidepoolGroupReservation: %w", pErr)
		}
		return true, nil
	}

	reservations.ReserveGroup(estimates)
	return false, nil
}

// filterVerifierReservationKey derives the DISTINCT ReservationStore key a
// candidate's K=1 filter-verifier slot is held under (Phase 59 code review
// WR-06) — the sibling's UID plus the same "-filter" suffix
// filterVerifierEnvelopeSuffix already uses to keep the verifier's envelope
// out of the candidate's own PVC directory. A distinct key means the
// candidate's own completion settle (keyed on the bare UID) can never free
// the verifier's headroom before the verifier dispatches.
func filterVerifierReservationKey(siblingUID string) string {
	return siblingUID + filterVerifierEnvelopeSuffix
}

// releaseFilterVerifierReservations releases every sibling's
// filter-verifier reservation slot at a filter round's close (WR-06): the
// once-only settlement in handleTidepoolFilterCompletion (the verifiers'
// real spend rolls up there) and the group's Failed terminal
// (failTidepoolGroup — verifiers that never dispatched must not leak held
// headroom). Releasing an absent key is a no-op, so the two sites may
// overlap safely.
func releaseFilterVerifierReservations(reservations *budget.ReservationStore, siblings []tideprojectv1alpha3.Task) {
	for i := range siblings {
		reservations.Release(filterVerifierReservationKey(string(siblings[i].UID)))
	}
}

// releaseTournamentVerifierReservations releases every sibling's tournament
// panel seat reservation slots (seats 0..k-1) at a tournament round's close
// (Phase 61 61-12 CR-01, the WR-06 tournament analog): the once-only
// settlement in dispatchTournamentReduce (tournament.go — BOTH the winner
// and zero-clear paths, where the panel's real spend rolls up) and the
// group's Failed terminal (failTidepoolGroup — seats that never dispatched,
// because every candidate died before any panel Job, must not leak held
// headroom). Releasing an absent key is a no-op, so the two call sites may
// overlap safely — mirrors releaseFilterVerifierReservations' exact
// contract, generalized from ONE "-filter" key per sibling to K distinct
// "-filter-seat<i>" keys per sibling (ensureTidepoolGroupReservation's own
// reservation shape above, lines 421-429). k is the SAME resolved seat count
// the caller used to reserve/collect the round's panel — never re-derived
// here, so this function stays a pure release, not a second resolution
// source.
func releaseTournamentVerifierReservations(reservations *budget.ReservationStore, siblings []tideprojectv1alpha3.Task, k int) {
	for i := range siblings {
		uid := string(siblings[i].UID)
		for seat := range k {
			reservations.Release(filterVerifierReservationKey(uid) + "-seat" + strconv.Itoa(seat))
		}
	}
}
