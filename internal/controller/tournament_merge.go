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

// tournament_merge.go — Phase 61 FAN-05 D-05/D-06 merge stage: the one
// genuinely-new load-bearing piece of the tournament reduce, the "+1" in
// N*(1+K)+1. After 61-03's dispatchTournamentReduce ranks the bracket and
// resolves a winner + floor-clearing graft material, this file synthesizes a
// SYNTHETIC (N+1)th tidepool member — a lone Task carrying Spec.Rung=<level>
// with NO Spec.Tidepool block at all (RESEARCH.md Pattern 3's "plain
// Rung-carrying Task outside the tidepool group labels" design, VERIFIED
// against resolveRungWinnerParent's/ensureRungWinnerCarried's own caller
// assumptions below — RESEARCH Assumption A1). Its prompt is STAGED to the
// project PVC via the reused Phase 59-14 prompt-writer Job
// (ensureRoundPromptWritten) before it may ever dispatch (T-61-11), it
// dispatches on the UNMODIFIED rung-planner path (Role="planner" via D-G1's
// Rung != "" predicate — task_controller.go's buildEnvelopeIn already stamps
// this for ANY Rung-carrying, non-reduce Task, zero new dispatch code), and
// once it Succeeds it is re-stamped LabelTidepoolWinner and carried via the
// UNMODIFIED ensureRungWinnerCarried (tidepool.go) — the exact same
// materialization tail every other rung winner already uses. The merged
// artifact then re-enters the seam's ordinary verify loop with zero new code
// (D-06), because stampFilterWinnerLoopStatus is never called for a
// tournament reduce.
//
// Assumption A1 VERIFIED (read ensureRungWinnerCarried/resolveRungWinnerParent
// in full before writing this file): both operate PURELY on
// winnerSibling.Spec.Rung + winnerSibling.Spec.PlanRef (walking the
// Plan->Phase->Milestone->Project chain from there) and on
// winnerSibling.UID (for the reporter Job name, Pitfall 5) — neither
// function reads any tidepool-group label (LabelTidepoolGroup/
// LabelTidepoolRole/LabelTidepoolIndex). A synthetic merge member that
// carries the SAME Spec.PlanRef the round's own siblings carry (copied from
// the winner, itself inherited from the round's seed via
// reporter.ExpandTidepool's base.DeepCopy()) resolves to the IDENTICAL
// materialization parent a real tidepool-labeled winner would have. No
// adaptation to ensureRungWinnerCarried was needed.
package controller

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/harness/redact"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/internal/subagent/common"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// tournamentMergeMemberName is the merge member's deterministic name,
// derived from the reduce Task's own name (itself UID-derived — mirrors
// generateFilterRoundName's own "stable across reconciles, idempotent by
// construction" discipline) — never a counter, so a re-Create after a
// partial reconcile is always idempotent-via-name.
func tournamentMergeMemberName(reduce *tideprojectv1alpha3.Task) string {
	return reduce.Name + "-merge"
}

// isTournamentMergeMemberTask reports whether task IS the Phase 61 D-05
// merge member — a lone Rung-carrying Task with NO Tidepool block whose
// PromptPath is the merge member's own unique tournament/<round>/merge/
// prompt.md path (createTournamentMergeMember). Distinguishes the merge
// member from an ordinary round SEED (which carries Spec.Tidepool.Rung,
// never Spec.Rung directly), from a plain executor/hierarchy-planner Task
// (Rung == "" or no tournament/ PromptPath), AND — Plan 61-14 CR-04 — from
// every candidate SIBLING in its own bracket: ExpandTidepool builds each
// candidate as base.DeepCopy() with Spec.Tidepool=nil, Spec.Rung=<group
// rung>, and the seed's tournament/-prefixed PromptPath inherited
// UNCHANGED (no /merge/ segment), so a bare tournament/ prefix check alone
// matches all N siblings too. Since Plan 61-11 the merge member is ALSO
// stamped LabelTidepoolRole=="sibling" (Defect A/WR-03), so the role label
// can no longer discriminate it either — the PromptPath's /merge/prompt.md
// suffix is the ONLY correct, unique signal. Called from gateChecks
// (task_controller.go) to gate dispatch on T-61-11 (never dispatch to an
// unwritten prompt).
func isTournamentMergeMemberTask(task *tideprojectv1alpha3.Task) bool {
	return task.Spec.Rung != "" &&
		task.Spec.Tidepool == nil &&
		strings.HasPrefix(task.Spec.PromptPath, tournamentPromptPathPrefix) &&
		strings.HasSuffix(task.Spec.PromptPath, "/merge/prompt.md")
}

// ensureTournamentMerge is the Phase 61 D-05 merge-seam implementation
// (replaces the 61-03 stub). Steps: (1) synthesize + idempotently Create the
// merge member if it does not yet exist; (2) STAGE its prompt via the reused
// ensureRoundPromptWritten BEFORE ever treating it as dispatched — a
// promptWritePending/promptWriteFailed result never lets the caller believe
// the merge Job may dispatch; (3) once staged, branch on the merge member's
// OWN terminal phase: Succeeded re-stamps LabelTidepoolWinner, carries via
// the UNMODIFIED ensureRungWinnerCarried, and (Phase 61 Plan 06 D-07/D-11)
// stages the round's salvage record + prunes every bracket candidate's own
// branch via stageAndPruneTournamentRound BEFORE finalizing — mirroring
// handleTidepoolFilterCompletion's own proceed/gateResult call shape
// (task_controller.go) exactly; Failed routes through the bounded
// merge-only retry (retryOrExhaustTournamentMerge); anything else parks
// Pending with a bounded requeue.
//
// siblings is the full N-candidate bracket (D-10: the salvage record needs
// ALL N, not just winner+graftMaterial) — passed through unmodified from
// dispatchTournamentReduce's own siblings parameter.
func (r *TaskReconciler) ensureTournamentMerge(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, winner *tideprojectv1alpha3.Task, graftMaterial []*tideprojectv1alpha3.Task, siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) (taskGateResult, error) {
	mergeName := tournamentMergeMemberName(task)

	var mergeMember tideprojectv1alpha3.Task
	getErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: mergeName}, &mergeMember)
	switch {
	case apierrors.IsNotFound(getErr):
		created, cErr := r.createTournamentMergeMember(ctx, task, project, winner, graftMaterial, decisions, mergeName)
		if cErr != nil {
			return taskGateResult{}, cErr
		}
		mergeMember = *created
	case getErr != nil:
		return taskGateResult{}, fmt.Errorf("ensureTournamentMerge: get merge member %q: %w", mergeName, getErr)
	}

	// T-61-11: the merge member's PromptPath must be confirmed staged to the
	// project PVC BEFORE it is ever treated as dispatched — reused UNMODIFIED,
	// the SAME structural precondition round siblings get via
	// expandConfigDeclaredTidepool's own isRoundSeedTask gate. The merge
	// member itself ALSO re-checks this on its own reconcile
	// (isTournamentMergeMemberTask, gateChecks) — this call here keeps the
	// REDUCE's own perception of readiness in sync with that gate.
	//
	// 61-19 (61-VERIFICATION.md gap 3): skipped entirely once the merge
	// member has reached a TERMINAL phase (Succeeded/Failed) — its prompt
	// was already consumed by that dispatch, so re-staging it is pure
	// hazard, never a real precondition. Reporter Jobs carry
	// TTLSecondsAfterFinished: 300 (reporter_jobspec.go) and the
	// merge/salvage stage routinely outlives that window; without this
	// guard, a TTL-GC'd prompt-writer Job re-opens ensureRoundPromptWritten's
	// NotFound branch on EVERY reduce reconcile — the benign case re-Creates
	// the writer and re-parks promptWritePending mid-salvage; the hazardous
	// case is the re-created writer transiently FAILING, which used to route
	// into retryOrExhaustTournamentMerge and delete the merge member
	// regardless of its live phase (task 61-19 leg 2 closes that half).
	if mergeMember.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded && mergeMember.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		res, prResult, prErr := r.ensureRoundPromptWritten(ctx, &mergeMember, project)
		if prErr != nil {
			return taskGateResult{}, fmt.Errorf("ensureTournamentMerge: ensure merge prompt written: %w", prErr)
		}
		switch prResult {
		case promptWritePending:
			return r.parkTournamentMergeStaging(ctx, task, res)
		case promptWriteFailed:
			return r.retryOrExhaustTournamentMerge(ctx, task, project, winner, graftMaterial, mergeName)
		}
	}

	switch mergeMember.Status.Phase {
	case tideprojectv1alpha3.LevelPhaseSucceeded:
		// Re-stamp LabelTidepoolWinner onto the merge member — supersedes the
		// bracket winner's own stamp (succeededTaskBranches, git_writer.go,
		// consults ONLY the winner-labeled sibling's branch; the bracket
		// winner's branch is graft material now, never the final product).
		if wErr := stampTidepoolWinner(ctx, r.Client, &mergeMember); wErr != nil {
			return taskGateResult{}, fmt.Errorf("ensureTournamentMerge: stamp merge winner: %w", wErr)
		}
		// ensureRungWinnerCarried, UNMODIFIED (RESEARCH Assumption A1
		// verified above) — its reporter Job name keys on the merge member's
		// OWN UID (Pitfall 5), so it cannot collide with any ancestor
		// planner's own reporter Job.
		carry, cErr := r.ensureRungWinnerCarried(ctx, &mergeMember, task, project)
		if cErr != nil {
			return taskGateResult{}, fmt.Errorf("ensureTournamentMerge: ensure winner carried: %w", cErr)
		}
		switch carry {
		case carryPending:
			return r.parkTidepoolReduceCarryPending(ctx, task)
		case carryFailedEmpty:
			if fErr := r.failTidepoolWinnerCarriedNothing(ctx, task, &mergeMember); fErr != nil {
				return taskGateResult{}, fErr
			}
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		default: // carryDone — a merge member always carries Rung != "" (never carryViaBranch).
			// Phase 61 Plan 06 D-07/D-11: round close — stage the round's
			// salvage record (all N bracket candidates + bracket scores +
			// merge provenance) FIRST, then (only on a confirmed
			// successful stage) prune EVERY bracket candidate's own
			// branch — the surviving artifact lives on the merge member's
			// own branch, outside siblings entirely. Gated by its own
			// durable once-only marker; parks/requeues until its own
			// orchestration reaches a terminal state, deferring this
			// reduce CR's own Succeeded stamp until round close is truly
			// complete (mirrors handleTidepoolFilterCompletion's identical
			// call shape, task_controller.go).
			proceed, salvageResult, sErr := r.stageAndPruneTournamentRound(ctx, task, winner, &mergeMember, graftMaterial, siblings, decisions, project)
			if sErr != nil {
				return taskGateResult{}, sErr
			}
			if !proceed {
				return salvageResult, nil
			}
			// Plan 61-11 Defect B / Plan 61-20 WR-05: a plan-rung tournament
			// winner's carried artifact must re-enter the standing
			// plan-check verify tier (D-06) — the tidepool/reduce Task
			// status machinery otherwise never touches the host Plan's
			// Status.Phase, leaving dispatchPlanVerifier structurally
			// unreachable (live-confirmed on both 61-10 legs, both host
			// Plans stayed empty throughout). The drive is RE-ENTRANT and
			// BOUNDED (61-16 live miss): a not-yet-Validated host Plan
			// parks this reduce on a retry rather than finalizing past it —
			// never a one-shot silent skip — and gives up loudly (never
			// wedging the round) once its own budget elapses.
			driveResult, dErr := r.driveTournamentPlanSeamVerifyReachable(ctx, winner, task)
			if dErr != nil {
				return taskGateResult{}, dErr
			}
			if driveResult == planSeamVerifyDrivePending {
				return r.parkTournamentMergeStaging(ctx, task, ctrl.Result{RequeueAfter: 10 * time.Second})
			}
			if fErr := r.finalizeTidepoolQuorumSucceeded(ctx, task); fErr != nil {
				return taskGateResult{}, fErr
			}
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		}
	case tideprojectv1alpha3.LevelPhaseFailed:
		// A merge Job outright failure (Job Failed/crash) — bounded retry of
		// ONLY the merge stage, never a fresh N-candidate round (T-61-04).
		return r.retryOrExhaustTournamentMerge(ctx, task, project, winner, graftMaterial, mergeName)
	default:
		// Pending/Running/Verifying/etc: the merge member's own dispatch is
		// still in flight (or its OWN gateChecks staging gate is still
		// parking it) — keep the reduce parked, never guess a terminal.
		return r.parkTournamentMergeStaging(ctx, task, ctrl.Result{RequeueAfter: 10 * time.Second})
	}
}

// planSeamVerifyDriveResult is driveTournamentPlanSeamVerifyReachable's
// tri-state outcome (Plan 61-20 WR-05): "done" and "gave up" both let the
// caller proceed to finalize; only "pending" parks the reduce instead.
type planSeamVerifyDriveResult int

const (
	// planSeamVerifyDriveDone — positively inapplicable (non-plan-rung
	// winner), already driven (host Plan already carries a non-empty
	// Status.Phase), or the ""->Running patch just succeeded.
	planSeamVerifyDriveDone planSeamVerifyDriveResult = iota
	// planSeamVerifyDrivePending — retry-worthy: the host Plan is not yet
	// Validated/FileTouchMismatch, a Get failed, or a Patch failed. The
	// caller must park rather than finalize.
	planSeamVerifyDrivePending
	// planSeamVerifyDriveGaveUp — the drive's own bounded budget elapsed
	// with the host Plan still unresolved; the caller proceeds to finalize
	// (never wedged) but the standing plan-check tier will not run for this
	// round.
	planSeamVerifyDriveGaveUp
)

// tournamentPlanSeamVerifyDriveBudget bounds how long
// driveTournamentPlanSeamVerifyReachable will keep parking a plan-rung
// tournament round waiting for its host Plan's validation to land — long
// enough for a directly-authored Plan's validation to land, short enough to
// never hold a finished round open indefinitely (Plan 61-20 WR-05).
const tournamentPlanSeamVerifyDriveBudget = 2 * time.Minute

// driveTournamentPlanSeamVerifyReachable is the Phase 61 Plan 61-11 Defect B
// fix, made RE-ENTRANT and BOUNDED by Plan 61-20 WR-05 (61-VERIFICATION.md
// gap 5, the 61-16 live miss). dispatchPlanVerifier (plan_controller.go) is
// reachable ONLY via checkPlanVerifyingState, which requires
// Plan.Status.Phase==Verifying — and the two sites that ever set that phase
// both require the Plan to already be Phase==""/Running first. A plan-seam
// tournament round never touches Plan.Status.Phase at all (it is driven
// entirely by the tidepool/reduce Task status machinery), so the standing
// plan-check verify tier had NO reachable trigger for a plan-rung
// tournament winner's carried artifact — live-confirmed on both 61-10 legs
// (both host Plans' status.phase stayed empty throughout).
//
// For a plan-rung winner (winner.Spec.Rung=="plan") ONLY, patches the host
// Plan's Status.Phase from "" to LevelPhaseRunning — idempotent, NEVER
// downgrading a Plan already Running/Verifying/Succeeded/Failed. This
// drives the host Plan into the EXACT state the STANDING
// reconcileWaveMaterialization seam (plan_controller.go:2530) already
// consumes for an ordinary planner dispatch — that seam is UNCHANGED and
// stays fully AND-gated on verificationEnabledForLevel(project,"plan",...)
// and ValidationState=="Validated"/"FileTouchMismatch": a plan-check-disabled
// level still never dispatches a verifier through this path, and an
// unvalidated Plan is left untouched. No new verify trigger, no bypass of
// the enablement gate (T-61-11-03).
//
// Scoped to the plan rung ONLY — T-61-11's live-proven defect (61-10).
// Phase/milestone/project-rung tournament winner-carry's own level-verify
// (maybeRunLevelVerify) reachability is a SEPARATE, not-yet-confirmed
// question, carried forward rather than expanding this plan's scope (D-09:
// live proof is plan-seam; other rungs get kind coverage in a later plan —
// see the 61-11-SUMMARY carried-forward note).
//
// RE-ENTRANT (61-16 live miss): a Get error, a not-yet-Validated Plan, or a
// Status().Patch failure no longer permanently gives up on the FIRST
// reconcile — they return planSeamVerifyDrivePending, and the caller parks
// the reduce on a bounded requeue instead of finalizing past it, so the
// NEXT reconcile re-observes the host Plan and can still drive it once
// validation lands (the 61-16 lap's exact miss: validation landed one
// reconcile after carryDone, and the pre-fix one-shot drive had already
// moved on). BOUNDED toward NEVER wedging the round: reduce.Status carries
// ConditionTournamentPlanVerifyDrivePending as the durable "first parked
// at" clock (meta.SetStatusCondition only refreshes LastTransitionTime when
// Status changes); once tournamentPlanSeamVerifyDriveBudget elapses the
// drive gives up LOUDLY — flips the condition to False with the missed
// reason and records a Warning Event on the reduce (and, best-effort, the
// host Plan) — and the caller proceeds to finalize. No path returns without
// either driving the Plan, parking with a visible condition, or giving up
// with a Warning Event — the pre-fix silent V(0)-only skip is gone.
func (r *TaskReconciler) driveTournamentPlanSeamVerifyReachable(ctx context.Context, winner, reduce *tideprojectv1alpha3.Task) (planSeamVerifyDriveResult, error) {
	if winner.Spec.Rung != "plan" {
		return planSeamVerifyDriveDone, nil
	}
	logger := logf.FromContext(ctx)

	var hostPlan tideprojectv1alpha3.Plan
	gErr := r.Get(ctx, client.ObjectKey{Namespace: winner.Namespace, Name: winner.Spec.PlanRef}, &hostPlan)
	switch {
	case gErr != nil:
		logger.Info("driveTournamentPlanSeamVerifyReachable: could not resolve the host Plan; parking on the bounded drive",
			"planRef", winner.Spec.PlanRef, "error", gErr.Error())
	case hostPlan.Status.Phase != "":
		return planSeamVerifyDriveDone, nil // idempotent: never downgrade a Plan already Running/Verifying/Succeeded/Failed.
	case hostPlan.Status.ValidationState != "Validated" && hostPlan.Status.ValidationState != "FileTouchMismatch":
		logger.V(1).Info("driveTournamentPlanSeamVerifyReachable: host Plan not yet Validated; parking on the bounded drive",
			"plan", hostPlan.Name, "validationState", hostPlan.Status.ValidationState)
	default:
		patch := client.MergeFrom(hostPlan.DeepCopy())
		hostPlan.Status.Phase = tideprojectv1alpha3.LevelPhaseRunning
		if pErr := r.Status().Patch(ctx, &hostPlan, patch); pErr != nil {
			logger.Error(pErr, "driveTournamentPlanSeamVerifyReachable: patch host Plan Phase->Running failed; parking on the bounded drive", "plan", hostPlan.Name)
			break
		}
		return planSeamVerifyDriveDone, nil
	}

	return r.parkOrGiveUpTournamentPlanSeamVerifyDrive(ctx, reduce, winner, &hostPlan)
}

// parkOrGiveUpTournamentPlanSeamVerifyDrive implements the bounded half of
// driveTournamentPlanSeamVerifyReachable: on the first pending observation
// it stamps ConditionTournamentPlanVerifyDrivePending=True on reduce as the
// durable "first parked at" clock; on each subsequent pending observation it
// compares elapsed time against tournamentPlanSeamVerifyDriveBudget and, once
// exceeded, gives up loudly (condition flips False + Warning Events) rather
// than parking forever.
func (r *TaskReconciler) parkOrGiveUpTournamentPlanSeamVerifyDrive(ctx context.Context, reduce, winner *tideprojectv1alpha3.Task, hostPlan *tideprojectv1alpha3.Plan) (planSeamVerifyDriveResult, error) {
	existing := meta.FindStatusCondition(reduce.Status.Conditions, tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending)

	// Round-3 review WR-01: a prior Missed record is TERMINAL. The give-up
	// branch below flips the condition False/Missed — if the drive is then
	// RE-ENTERED (the concrete path: planSeamVerifyDriveGaveUp ->
	// finalizeTidepoolQuorumSucceeded fails transiently -> the retry re-runs
	// the whole Succeeded branch -> drive, host Plan still unvalidated),
	// falling through to the stamp-True branch would reset
	// LastTransitionTime (a False->True status change), re-park up to
	// another full drive budget, clobber the durable Missed record with
	// Waiting, and re-emit both Warning Events every cycle — an indefinite
	// park/give-up oscillation against a persistently failing finalize. The
	// loud, durable miss already fired once; never restart the clock.
	if existing != nil && existing.Status == metav1.ConditionFalse &&
		existing.Reason == tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed {
		return planSeamVerifyDriveGaveUp, nil
	}

	if existing != nil && existing.Status == metav1.ConditionTrue && time.Since(existing.LastTransitionTime.Time) > tournamentPlanSeamVerifyDriveBudget {
		patch := client.MergeFrom(reduce.DeepCopy())
		meta.SetStatusCondition(&reduce.Status.Conditions, metav1.Condition{
			Type:   tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending,
			Status: metav1.ConditionFalse,
			Reason: tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed,
			Message: fmt.Sprintf("host Plan %q never reached Validated/FileTouchMismatch within the %s drive budget; the standing plan-check verify tier will NOT run for this round",
				winner.Spec.PlanRef, tournamentPlanSeamVerifyDriveBudget),
		})
		if pErr := r.Status().Patch(ctx, reduce, patch); pErr != nil {
			return planSeamVerifyDrivePending, fmt.Errorf("parkOrGiveUpTournamentPlanSeamVerifyDrive: patch gave-up condition: %w", pErr)
		}
		if r.Deps.Recorder != nil {
			r.Deps.Recorder.Event(reduce, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed,
				fmt.Sprintf("the standing plan-check verify tier will NOT run: host Plan %q did not validate within the drive's bounded budget", winner.Spec.PlanRef))
			if hostPlan != nil && hostPlan.Name != "" {
				r.Deps.Recorder.Event(hostPlan, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveMissed,
					"a tournament winner carried into this Plan, but its validation did not land in time for the standing plan-check verify tier to run")
			}
		}
		return planSeamVerifyDriveGaveUp, nil
	}

	// First pending observation (or still within budget): stamp/refresh the
	// waiting condition. meta.SetStatusCondition only refreshes
	// LastTransitionTime when Status actually changes, so re-stamping the
	// SAME True status on every subsequent pending reconcile preserves the
	// ORIGINAL "first parked at" instant — the durable clock the budget
	// check above compares against.
	patch := client.MergeFrom(reduce.DeepCopy())
	meta.SetStatusCondition(&reduce.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionTournamentPlanVerifyDrivePending,
		Status:  metav1.ConditionTrue,
		Reason:  tideprojectv1alpha3.ReasonTournamentPlanVerifyDriveWaiting,
		Message: fmt.Sprintf("waiting for host Plan %q to validate before the standing plan-check verify tier can be driven", winner.Spec.PlanRef),
	})
	if pErr := r.Status().Patch(ctx, reduce, patch); pErr != nil {
		return planSeamVerifyDrivePending, fmt.Errorf("parkOrGiveUpTournamentPlanSeamVerifyDrive: patch pending condition: %w", pErr)
	}
	return planSeamVerifyDrivePending, nil
}

// parkTournamentMergeStaging parks the tournament reduce CR Pending with a
// bounded requeue while the merge member's prompt is staging or its own
// dispatch is still in flight — mirrors parkTournamentReducePending's
// (tournament.go) identical not-ready shape, worded for the merge stage
// specifically.
func (r *TaskReconciler) parkTournamentMergeStaging(ctx context.Context, task *tideprojectv1alpha3.Task, res ctrl.Result) (taskGateResult, error) {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReconciling,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message:            fmt.Sprintf("tidepool %s: bracket ranked, awaiting the graft-merge stage to stage its prompt and complete", task.Name),
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return taskGateResult{}, fmt.Errorf("parkTournamentMergeStaging: patch reduce pending: %w", err)
	}
	if res.RequeueAfter == 0 {
		res = ctrl.Result{RequeueAfter: 10 * time.Second}
	}
	return taskGateResult{shouldHalt: true, result: res}, nil
}

// createTournamentMergeMember synthesizes the merge member's Spec (Rung,
// PlanRef, PromptPath under the tournament/.../merge/ prefix, redacted
// graft-material SharedContext) and idempotently Creates it — mirrors
// triggerGenerateFilterRound's seed-Task Create idiom (hosting_chain.go):
// owner ref set BEFORE Create, apierrors.IsAlreadyExists treated as
// idempotent success (re-Get the existing object on that race).
//
// PlanRef/Rung are copied from winner, never re-derived via
// ensureRungHostingChain: the round's hosting chain already exists (it was
// synthesized once, when the round was originally triggered), and every
// round sibling — including the winner — already carries the identical
// Spec.PlanRef (reporter.ExpandTidepool's base.DeepCopy() shape). Copying
// avoids re-deriving already-known state and avoids needing this function's
// own targetObj (the round's original trigger-time seam object, not
// otherwise available here).
//
// The owner ref is set to PlanRef's own Plan object (fetched here) — the
// SAME object task_controller.go's Reconcile step 4 would otherwise ALSO try
// to set as owner for any Rung-carrying, non-Tidepool Task with a non-empty
// PlanRef (its own Tidepool==nil exemption only covers a Tidepool-shaped
// seed). Setting the SAME ref here up front makes step 4's own attempt a
// harmless idempotent no-op instead of a "already owned by another
// controller" conflict — mirrors expandConfigDeclaredTidepool's own sibling
// owner-ref convention (owner.EnsureOwnerRef(obj, &plan, r.Scheme)) exactly.
func (r *TaskReconciler) createTournamentMergeMember(ctx context.Context, reduce *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, winner *tideprojectv1alpha3.Task, graftMaterial []*tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision, mergeName string) (*tideprojectv1alpha3.Task, error) {
	prompt, pErr := renderTournamentMergePrompt(winner, graftMaterial, decisions)
	if pErr != nil {
		return nil, fmt.Errorf("createTournamentMergeMember: render merge prompt: %w", pErr)
	}

	var hostPlan tideprojectv1alpha3.Plan
	if gErr := r.Get(ctx, client.ObjectKey{Namespace: reduce.Namespace, Name: winner.Spec.PlanRef}, &hostPlan); gErr != nil {
		return nil, fmt.Errorf("createTournamentMergeMember: get hosting plan %q: %w", winner.Spec.PlanRef, gErr)
	}

	member := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: mergeName, Namespace: reduce.Namespace},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             winner.Spec.PlanRef,
			Rung:                winner.Spec.Rung,
			FilesTouched:        []string{mergeName},
			DeclaredOutputPaths: []string{mergeName},
			PromptPath:          fmt.Sprintf("%s%s/merge/prompt.md", tournamentPromptPathPrefix, reduce.Name),
			SharedContext:       prompt,
		},
	}
	owner.StampProjectLabel(member, project.GetName())
	owner.StampProjectUIDLabel(member, string(project.GetUID()))
	// Plan 61-11 T-61-11-01/T-61-11-02 (Defect A / WR-03): stamp the merge
	// member a sibling-role tidepool member so it is routed through the
	// EXISTING winner/rung exclusion in succeededTaskBranches
	// (git_writer.go:134) — its throwaway branch (the merge dispatch's only
	// real output is child CRDs, never a worktree commit) can never be
	// treated as something --integrate-task-branches can merge — AND
	// through the EXISTING sibling tolerance guard in setFailureHaltIfNeeded
	// (failure_halt.go:100) — its Failed terminal is handled entirely by
	// retryOrExhaustTournamentMerge's bounded seam-scoped retry, never a
	// project-wide conservative-profile halt. Deliberately reuses the
	// sibling role rather than introducing a new "merge" role value: the
	// merge member carries NO LabelTidepoolGroup, so it is invisible to
	// every group-scoped sibling enumeration (the round-candidate lists at
	// tidepool_rails.go:241/360 key on LabelTidepoolGroup, which this
	// member never carries).
	//
	// This same LabelTidepoolRole=sibling stamp reaches a THIRD consumer:
	// task_controller.go's dispatch-admission branch at gateChecks:856,
	// which routes into gateChecksTidepoolSibling. Unlike the two wanted
	// exclusions above, this one is NOT wanted — tidepoolWaveCapCheck lists
	// by ROLE, not by group (tidepool_rails.go:241), and had no
	// groupID=="" guard, so a group-less merge member was counted into the
	// aggregate wave-cap partition forever once Succeeded (merge members
	// are never deleted on success). 61-VERIFICATION.md gap 1 / truth 10
	// caught this live: the AggregateCap-th completed tournament round
	// permanently wedged every later round's merge stage. Plan 61-17 severs
	// this third link at its source — gateChecksTidepoolSibling now returns
	// the group-less merge member straight to checkReadinessGates before
	// tidepoolWaveCapCheck/ensureTidepoolGroupReservation are ever
	// consulted — the merge stage's own budget slot is already reserved via
	// the round's own N*(1+K)+1 up-front reservation, so no second group
	// admission is needed. git_writer.go and failure_halt.go are UNCHANGED
	// — both wanted exclusions already existed and only needed this label
	// to reach the merge member.
	member.Labels[owner.LabelTidepoolRole] = tidepoolRoleSibling
	if oErr := owner.EnsureOwnerRef(member, &hostPlan, r.Scheme); oErr != nil {
		return nil, fmt.Errorf("createTournamentMergeMember: ensure owner ref: %w", oErr)
	}
	if cErr := r.Create(ctx, member); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return nil, fmt.Errorf("createTournamentMergeMember: create merge member %q: %w", mergeName, cErr)
		}
		// AlreadyExists: idempotent success — re-Get the existing object (a
		// concurrent reconcile won the race, or this is a re-drive).
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: reduce.Namespace, Name: mergeName}, member); gErr != nil {
			return nil, fmt.Errorf("createTournamentMergeMember: get already-existing merge member %q: %w", mergeName, gErr)
		}
	}
	return member, nil
}

// mergePromptRenderData is system_merge.tmpl's production render-data shape
// — embeds EnvelopeIn (for .Level, naming which rung's child-CRD emission
// shape applies) plus the winner + every runner-up's own reference fields.
// A test-only mirror (mergePromptFixture) lives in
// internal/subagent/common/prompt_templates_test.go — that package cannot
// import this one (the import firewall), so the two types are independently
// declared, matching systemFilterFixture's own precedent.
type mergePromptRenderData struct {
	pkgdispatch.EnvelopeIn
	WinnerName   string
	WinnerBranch string
	// WinnerChildrenPath (Plan 61-14 WR-04) is the winner's workspace-relative
	// REAL product channel (envelopes/<uid>/children/) — tournament rounds
	// run at a planner rung where WinnerBranch carries no commits
	// (ensureRungWinnerCarried's own doc, tidepool.go), so the branch name
	// alone names nothing the merge LLM can read. Mirrors
	// collectCandidateChildCRDs'/podjob's "read the real product from its
	// channel" convention (jobspec.go's /workspace/envelopes/<uid> mount).
	WinnerChildrenPath string
	RunnerUps          []mergeRunnerUpRenderData
}

type mergeRunnerUpRenderData struct {
	Name   string
	Branch string
	// ChildrenPath mirrors mergePromptRenderData.WinnerChildrenPath for this
	// runner-up's own real product channel (Plan 61-14 WR-04).
	ChildrenPath string
	Score        int
	Findings     int
	Summary      string
}

// tournamentGraftChildrenPath returns a candidate's workspace-relative real
// product channel (Plan 61-14 WR-04) — mirrors the /workspace/envelopes/<uid>
// mount convention podjob's jobspec.go and collectCandidateChildCRDs both
// already rely on to read a candidate's real EnvelopeOut.ChildCRDs, minus
// the /workspace prefix (the merge Job's own dispatch mounts the SAME
// per-project PVC at /workspace, so a workspace-relative reference is all
// the prompt needs to name).
func tournamentGraftChildrenPath(uid string) string {
	return fmt.Sprintf("envelopes/%s/children/", uid)
}

// renderTournamentMergePrompt renders system_merge.tmpl against winner +
// every floor-clearing graft-material candidate, reading each candidate's
// real bracket verdict (score/findings/summary) from decisions — the SAME
// map dispatchTournamentReduce already built via collectTournamentDecisions,
// never a second read of the panel envelopes. The candidate's own
// tide/wt-<uid> branch is still named for the record, but Plan 61-14 WR-04:
// tournament rounds run at a planner rung where that branch carries no
// commits (ensureRungWinnerCarried's own doc, tidepool.go) — the REAL graft
// material is each candidate's real product channel, named via
// tournamentGraftChildrenPath.
//
// T-61-03 (Security Domain): the ENTIRE assembled prompt — a NEW
// content-assembly path distinct from the salvage-record write path, which
// has its own separate redact.String coverage — is redacted at this ONE
// chokepoint, after every runner-up's free-text Summary has been
// interpolated in, before the result ever reaches Spec.SharedContext.
func renderTournamentMergePrompt(winner *tideprojectv1alpha3.Task, graftMaterial []*tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) (string, error) {
	tmpl, tErr := common.LoadPromptTemplate("merge", "system")
	if tErr != nil {
		return "", fmt.Errorf("load tournament merge prompt template: %w", tErr)
	}

	runnerUps := make([]mergeRunnerUpRenderData, len(graftMaterial))
	for i, g := range graftMaterial {
		d := decisions[g.Name]
		runnerUps[i] = mergeRunnerUpRenderData{
			Name:         g.Name,
			Branch:       pkggit.TaskBranchName(string(g.UID)),
			ChildrenPath: tournamentGraftChildrenPath(string(g.UID)),
			Score:        filterCandidateScore(d),
			Findings:     len(d.Findings),
			Summary:      d.Summary,
		}
	}
	data := mergePromptRenderData{
		EnvelopeIn:         pkgdispatch.EnvelopeIn{Level: winner.Spec.Rung},
		WinnerName:         winner.Name,
		WinnerBranch:       pkggit.TaskBranchName(string(winner.UID)),
		WinnerChildrenPath: tournamentGraftChildrenPath(string(winner.UID)),
		RunnerUps:          runnerUps,
	}

	var buf bytes.Buffer
	if xErr := tmpl.Execute(&buf, data); xErr != nil {
		return "", fmt.Errorf("render tournament merge prompt template: %w", xErr)
	}
	return redact.String(buf.String()), nil
}

// retryOrExhaustTournamentMerge routes a merge-stage crash (a Failed merge
// Job, or its prompt-writer Job failing outright) through the SAME
// ResolveLoopPolicy-driven bounded retry every other rung-seam loop uses
// (RESEARCH Open Question 1/A4, resolved): a merge crash retries ONLY the
// merge stage against the SAME already-selected winner+graft material —
// never a fresh N-candidate round — bounded by the seam's OWN
// LoopStatus.Iteration counter, the SAME counter routeFilterZeroClear
// consumes for a zero-clear regeneration lap (tidepool.go). D-14's "fresh
// rounds are new reservations" language is scoped to a zero-floor-clearing
// D-04 round, never a post-bracket merge crash — so both retry classes share
// ONE seam-level loop budget, never a second/bespoke counter (T-61-04). On
// exhaustion, routes through the EXISTING escalateFilterSeamExhausted
// (tidepool.go, reused UNMODIFIED — it is rung/strategy-generic, parameterized
// entirely by rung/policy/message) — requireApproval park / escalate, exactly
// like the zero-clear path.
func (r *TaskReconciler) retryOrExhaustTournamentMerge(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, winner *tideprojectv1alpha3.Task, graftMaterial []*tideprojectv1alpha3.Task, failedMergeName string) (taskGateResult, error) {
	rung := winner.Spec.Rung
	_, _, parentObj, _, rErr := r.resolveRungWinnerParent(ctx, winner, project)
	if rErr != nil {
		return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: resolve seam: %w", rErr)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: resolved seam for rung %q is not a client.Object", rung)
	}
	conditions, phasePtr, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: rung %q has no seam LoopStatus shape", rung)
	}

	policy := ResolveLoopPolicy(project, nil, nil, rung, r.Deps.VerifyDefaults)
	iteration := loopStatus.Iteration

	if policy.MaxIterations >= 1 && iteration < policy.MaxIterations {
		// 61-19 (61-VERIFICATION.md gap 3, T-61-19-02): fetch the merge
		// member FIRST — BEFORE the iteration patch — and refuse the WHOLE
		// retry when it may carry a live or completed dispatch. A TTL-GC'd
		// prompt-writer Job's re-created writer can fail TRANSIENTLY
		// (promptWriteFailed) while the merge member itself is still
		// genuinely Running (its own Job in flight) or already Succeeded
		// (its children already materialized) — deleting it in either case
		// kills a live billable dispatch via the owner-ref cascade, or
		// destroys an already-materialized product and re-dispatches a
		// second billable merge + winner-carry. Neither the iteration patch
		// nor the Delete may run in that case; the seam's loop budget stays
		// untouched and the caller re-observes the live member on its next
		// reconcile. A NotFound member (already deleted) and a genuinely
		// Failed member both fall through unchanged below.
		//
		// Round-3 review CR-01: the refusal is scoped to members that have
		// (or may have) a dispatch — a NEVER-DISPATCHED member (phase
		// ""/Pending AND no RoundPromptStagedUID) is always safe to delete:
		// there is no billable Job to cascade-kill and no materialized
		// product. On the promptWriteFailed route the member can NEVER be
		// Failed (a never-staged prompt never dispatches; its own reconcile
		// parks via parkTournamentMergePromptWriteFailed, which stamps a
		// condition but never a phase), so refusing on "phase != Failed"
		// alone made this delete/iteration leg dead code and left a
		// persistently failing prompt-writer looping forever at 10s cadence
		// with the exhaustion terminal unreachable. RoundPromptStagedUID ==
		// "" is the load-bearing half of the discriminator: a staged prompt
		// means the member may dispatch between this reconcile and the
		// delete, so the phase check alone is not sufficient.
		var stale tideprojectv1alpha3.Task
		getErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: failedMergeName}, &stale)
		// Round-3 review WR-02: the member always exists at this call site
		// (created/fetched by ensureTournamentMerge moments earlier), so a
		// non-NotFound Get error is a transient API failure — return it so
		// controller-runtime retries with the state actually observed. It
		// must never bypass the refusal guard AND the delete while still
		// burning a seam loop iteration on partial information (repeated
		// transient errors could exhaust the whole bounded budget without a
		// single real retry lap ever happening — potentially while the
		// member is live). Only NotFound (already deleted) falls through.
		if getErr != nil && !apierrors.IsNotFound(getErr) {
			return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: get merge member %q: %w", failedMergeName, getErr)
		}
		neverDispatched := (stale.Status.Phase == "" || stale.Status.Phase == tideprojectv1alpha3.LevelPhasePending) &&
			stale.Status.RoundPromptStagedUID == ""
		if getErr == nil && stale.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed && !neverDispatched {
			logf.FromContext(ctx).Info(
				"retryOrExhaustTournamentMerge: refusing to delete a merge member that may carry a live/completed dispatch; the seam's loop budget was NOT consumed",
				"mergeMember", failedMergeName, "phase", stale.Status.Phase,
			)
			if r.Deps.Recorder != nil {
				r.Deps.Recorder.Event(task, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonTournamentMergePromptWriteFailed,
					fmt.Sprintf("tournament merge member %q is %s (not Failed) and may carry a live/completed dispatch; refusing the transient prompt-writer failure's delete — the seam's loop budget was deliberately NOT consumed", failedMergeName, stale.Status.Phase))
			}
			return r.parkTournamentMergeStaging(ctx, task, ctrl.Result{RequeueAfter: 10 * time.Second})
		}

		base, ok := obj.DeepCopyObject().(client.Object)
		if !ok {
			return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: %T does not implement client.Object", obj)
		}
		loopStatus.Iteration = iteration + 1
		loopStatus.ExitReason = ""
		if pErr := r.Status().Patch(ctx, obj, client.MergeFrom(base)); pErr != nil {
			return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: patch seam iteration: %w", pErr)
		}

		// Delete the stale merge member (getErr == nil here means the guard
		// above just confirmed it either genuinely Failed or never
		// dispatched at all; getErr != nil — including NotFound, already
		// deleted — is skipped, matching the pre-fix behavior exactly) so
		// tournamentMergeMemberName's SAME deterministic name can be
		// re-Created fresh on the reduce's next reconcile —
		// createTournamentMergeMember's idempotent-via-name Get would
		// otherwise find the stale object forever.
		if getErr == nil {
			if dErr := r.Delete(ctx, &stale); dErr != nil && !apierrors.IsNotFound(dErr) {
				return taskGateResult{}, fmt.Errorf("retryOrExhaustTournamentMerge: delete failed merge member %q: %w", failedMergeName, dErr)
			}
		}
		return r.parkTournamentMergeStaging(ctx, task, ctrl.Result{RequeueAfter: 10 * time.Second})
	}

	message := fmt.Sprintf(
		"tournament merge stage at rung %q failed; loop policy exhausted (maxIterations=%d) — the bracket winner+graft material is not retried further",
		rung, policy.MaxIterations,
	)
	siblingsForMessage := append([]tideprojectv1alpha3.Task{*winner}, dereferenceTournamentTasks(graftMaterial)...)
	return r.escalateFilterSeamExhausted(ctx, task, project, obj, conditions, phasePtr, loopStatus, siblingsForMessage, rung, policy, message)
}

// dereferenceTournamentTasks converts []*Task to []Task for
// escalateFilterSeamExhausted's/failTidepoolGroup's shared []Task parameter
// shape.
func dereferenceTournamentTasks(tasks []*tideprojectv1alpha3.Task) []tideprojectv1alpha3.Task {
	out := make([]tideprojectv1alpha3.Task, len(tasks))
	for i, t := range tasks {
		out[i] = *t
	}
	return out
}
