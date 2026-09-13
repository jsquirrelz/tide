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

// tidepool.go — the Phase 56 FAN-01 tidepool convergence semantics:
//
//  1. computeTidepoolReadiness — the D-08 all-terminal + minSuccess readiness
//     check, a resolver STRUCTURALLY SEPARATE from computeGlobalIndegree
//     (task_controller.go) and never folded into it. computeGlobalIndegree's
//     satisfaction rule is Succeeded-only and PERMANENT on failure — reusing
//     it for the reduce edge would make a Failed-but-tolerated sibling
//     permanently block the reduce even when reduce.minSuccess is met by the
//     others (the deadlock signature Pitfall 1 warns about). The Wave 0
//     envtest below pins the Failed-but-tolerated dispatch case so a future
//     refactor folding tidepool readiness into computeGlobalIndegree fails
//     the test instead of regressing silently.
//  2. dispatchTidepoolReduce — the in-controller quorum reduce execution
//     (D-04's deterministic class: the reduce CR completes with NO billable
//     Job) and the judge-strategy park (D-04's LLM class, dispatched by
//     Phase 56 Plan 07).
//  3. failTidepoolGroup — group-failure handling that rides the EXISTING
//     gates.BoundaryDetected succession denial (OQ-1): stamping the reduce
//     CR Status.Phase=Failed is the ONLY code this needs — every parent
//     reconciler's boundary check already denies succession while any child
//     (now including the reduce CR) is non-Succeeded, so no new
//     failure-propagation path exists or is needed.
//
// D-09's conservative-profile absorption of tolerated sibling deaths is
// wired in failure_halt.go (setFailureHaltIfNeeded), not here — this file
// only produces the reduce CR's OWN terminal phase.
//
// Log-line vocabulary (D-15): "tidepool <group> <terminal>/<n> siblings
// terminal".
package controller

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// listTidepoolSiblings lists every sibling-role Task belonging to reduce's
// own tidepool group. reduce IS the group's reduce CR — its own name is the
// group ID (D-15: reporter.ExpandTidepool and expandConfigDeclaredTidepool
// both label LabelTidepoolGroup=<reduce's name> on every sibling). Scoped
// additionally by owner.LabelProject when present on reduce, mirroring
// tidepoolWaveCapCheck's cross-project safety (tidepool_rails.go).
func listTidepoolSiblings(ctx context.Context, c client.Client, reduce *tideprojectv1alpha3.Task) ([]tideprojectv1alpha3.Task, error) {
	listLabels := client.MatchingLabels{
		owner.LabelTidepoolGroup: reduce.Name,
		owner.LabelTidepoolRole:  tidepoolRoleSibling,
	}
	if pn := reduce.Labels[owner.LabelProject]; pn != "" {
		listLabels[owner.LabelProject] = pn
	}

	var siblings tideprojectv1alpha3.TaskList
	if err := c.List(ctx, &siblings, client.InNamespace(reduce.Namespace), listLabels); err != nil {
		return nil, fmt.Errorf("listTidepoolSiblings: list sibling tasks for group %q: %w", reduce.Name, err)
	}
	return siblings.Items, nil
}

// tidepoolTerminalCount returns how many of siblings have reached a terminal
// phase (Succeeded, Failed, or Culled) — used only for the D-15 log-line
// vocabulary; computeTidepoolReadiness recomputes its own terminal/succeeded
// counts independently so the two never share mutable state (do not refactor
// one to call the other).
func tidepoolTerminalCount(siblings []tideprojectv1alpha3.Task) int {
	n := 0
	for i := range siblings {
		switch siblings[i].Status.Phase {
		case tideprojectv1alpha3.LevelPhaseSucceeded, tideprojectv1alpha3.LevelPhaseFailed, tideprojectv1alpha3.LevelPhaseCulled:
			n++
		}
	}
	return n
}

// computeTidepoolReadiness returns whether a tidepool's reduce CR is ready to
// converge (ready) and, when every sibling has reached a terminal phase but
// the group did not clear reduce.minSuccess, that the group has failed
// (groupFailed).
//
// D-08's edge class: ALL siblings terminal (Succeeded, Failed, or Culled) AND
// succeeded >= minSuccess. This is why the function is structurally separate
// from computeGlobalIndegree (task_controller.go:2155) — see this file's
// header comment for the deadlock signature reusing that resolver would
// reintroduce.
//
// Childless contract: an empty sibling set returns (false, false) — never a
// failure, never a false-ready. Mirrors gates.BoundaryDetected's matched>0
// discipline (internal/gates/boundary.go): a vacuous group (e.g. a
// transient pre-materialization race) is not a real group, so the caller
// keeps requeuing rather than either dispatching or failing on nothing.
func (r *TaskReconciler) computeTidepoolReadiness(siblings []tideprojectv1alpha3.Task, minSuccess int) (ready, groupFailed bool) {
	if len(siblings) == 0 {
		return false, false
	}

	terminal, succeeded := 0, 0
	for i := range siblings {
		switch siblings[i].Status.Phase {
		case tideprojectv1alpha3.LevelPhaseSucceeded:
			terminal++
			succeeded++
		case tideprojectv1alpha3.LevelPhaseFailed:
			terminal++
		case tideprojectv1alpha3.LevelPhaseCulled:
			// F2: a culled sibling is a human-decided terminal (OVR-01) —
			// it is deliberately kept as its own case rather than merged
			// into LevelPhaseFailed's arm so a reader sees Culled is
			// explicitly recognized. It counts toward terminal so the
			// group's reduce can reach a decision instead of requeueing
			// forever, but never toward succeeded — a culled candidate
			// must never satisfy reduce.minSuccess.
			terminal++
		}
	}
	if terminal < len(siblings) {
		return false, false // not all terminal yet — ordinary requeue
	}
	return succeeded >= minSuccess, succeeded < minSuccess
}

// checkTidepoolReduceReadiness is the sibling branch checkReadinessGates
// consults INSTEAD OF computeGlobalIndegree when task is a tidepool's reduce
// CR (task.Spec.Tidepool.Reduce != nil). Not-ready parks Pending with the
// same AwaitingDispatch condition + bounded requeue shape the ordinary
// indegree>0 branch uses; groupFailed stamps the reduce Failed
// (failTidepoolGroup); ready hands off to the reduce's execution class
// (dispatchTidepoolReduce, Phase 56 Plan 06 Task 2).
func (r *TaskReconciler) checkTidepoolReduceReadiness(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (taskGateResult, error) {
	siblings, err := listTidepoolSiblings(ctx, r.Client, task)
	if err != nil {
		return taskGateResult{}, err
	}

	minSuccess := int(task.Spec.Tidepool.Reduce.MinSuccess)
	ready, groupFailed := r.computeTidepoolReadiness(siblings, minSuccess)

	logf.FromContext(ctx).V(1).Info(
		fmt.Sprintf("tidepool %s %d/%d siblings terminal", task.Name, tidepoolTerminalCount(siblings), len(siblings)),
		"task", task.Name, "ready", ready, "groupFailed", groupFailed)

	switch {
	case groupFailed:
		// Phase 59 D-07/RESULT.md "Root cause #2": a hard-failed
		// generate-and-filter round (regen OR original — 0/N succeeded,
		// never reaching a floor-clearer verdict at all) has a seam to
		// escalate, unlike an ordinary quorum/judge group failure. Route it
		// through the SAME onExhaustion terminal a zero-clear exhaustion
		// already uses instead of the bare failTidepoolGroup, which patches
		// only this reduce CR and leaves the seam permanently parked.
		//
		// Phase 61 61-12 CR-02: a hard-failed TOURNAMENT round (0/N
		// succeeded — every candidate died before any K-seat panel Job ever
		// dispatched) has the identical seam-to-escalate shape as a
		// hard-failed filter round — exhaustFilterHardFail is already
		// rung/strategy-generic (it resolves the seam from
		// siblings[0].Spec.Rung, never a strategy-specific field), so the
		// gate generalizes to either strategy rather than needing a second,
		// tournament-only escalation function.
		strategy := task.Spec.Tidepool.Reduce.Strategy
		if (strategy == reduceStrategyFilter || strategy == reduceStrategyTournament) && task.Spec.Tidepool.Rung != "" {
			return r.exhaustFilterHardFail(ctx, task, project, siblings)
		}
		if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
			return taskGateResult{}, fErr
		}
		return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil

	case !ready:
		patch := client.MergeFrom(task.DeepCopy())
		task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
		meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
			Type:               tideprojectv1alpha3.ConditionReconciling,
			Status:             metav1.ConditionTrue,
			Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
			Message:            fmt.Sprintf("tidepool %s: waiting for all %d sibling(s) to reach a terminal phase", task.Name, len(siblings)),
			LastTransitionTime: metav1.Now(),
		})
		if pErr := r.Status().Patch(ctx, task, patch); pErr != nil {
			return taskGateResult{}, pErr
		}
		// Bounded requeue, same 10s cadence as the ordinary indegree>0 park
		// (checkReadinessGates) — re-derives readiness until siblings converge.
		return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil

	default:
		return r.dispatchTidepoolReduce(ctx, task, project, siblings)
	}
}

// dispatchTidepoolReduce executes the reduce CR's convergence strategy once
// checkTidepoolReduceReadiness has determined ready=true (D-04/D-05).
// "quorum" completes synchronously in-controller — no billable Job, D-04's
// deterministic class. "judge" dispatches ONE normal subagent Job through the
// existing envelope seam (Phase 56 Plan 07's dispatchTidepoolJudge,
// task_controller.go) — it must NEVER fall through to the ordinary executor
// dispatch below with an unsynthesized prompt.
func (r *TaskReconciler) dispatchTidepoolReduce(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task) (taskGateResult, error) {
	reduce := task.Spec.Tidepool.Reduce

	switch reduce.Strategy {
	case reduceStrategyQuorum:
		approvals := countQuorumApprovals(siblings)
		if approvals < int(reduce.MinSuccess) {
			if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
				return taskGateResult{}, fErr
			}
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		}
		carry, winner, sErr := r.succeedTidepoolQuorum(ctx, task, project, siblings)
		if sErr != nil {
			return taskGateResult{}, sErr
		}
		switch carry {
		case carryPending:
			// Plan 57-19: the winner's rung-planner product is still
			// materializing — park exactly like checkTidepoolReduceReadiness's
			// own not-ready branch (bounded 10s requeue), never guess success.
			return r.parkTidepoolReduceCarryPending(ctx, task)
		case carryFailedEmpty:
			if fErr := r.failTidepoolWinnerCarriedNothing(ctx, task, winner); fErr != nil {
				return taskGateResult{}, fErr
			}
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		default: // carryViaBranch (executor winner, D-A4) or carryDone
			if fErr := r.finalizeTidepoolQuorumSucceeded(ctx, task); fErr != nil {
				return taskGateResult{}, fErr
			}
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		}

	case reduceStrategyJudge:
		// Phase 56 Plan 07 D-04: dispatch the judge's LLM Job through the
		// SAME Job/envelope path an ordinary Task uses — no new dispatch
		// machinery (task_controller.go's dispatchTidepoolJudge).
		return r.dispatchTidepoolJudge(ctx, task, project, siblings)

	case reduceStrategyFilter:
		// Phase 59 FAN-04 D-05/D-06: N independent per-candidate K=1
		// filter-verifier reads, folded by a deterministic severity-weighted
		// pick — zero judge Job (D-06: zero judge spend), reusing the SAME
		// stampTidepoolWinner/ensureRungWinnerCarried tail quorum/judge both
		// use (task_controller.go's dispatchTidepoolFilter).
		return r.dispatchTidepoolFilter(ctx, task, project, siblings)

	case reduceStrategyTournament:
		// Phase 61 FAN-05: N candidates each judged by an independent K-seat
		// panel (N*K verifier Jobs, zero head-to-head), folded to a
		// deterministic rank, then grafted by a merge stage — the pure
		// delegate shape every other strategy case above uses (tournament.go).
		return r.dispatchTournamentReduce(ctx, task, project, siblings)

	default:
		// CRD enum validation (ReduceSpec.Strategy) makes this unreachable in
		// a real cluster; guarded defensively rather than panicking.
		return taskGateResult{}, fmt.Errorf("dispatchTidepoolReduce: unknown reduce strategy %q on task %q", reduce.Strategy, task.Name)
	}
}

// countQuorumApprovals implements D-05's quorum vote: among Succeeded
// siblings, one with NO recorded verdict counts as an approval (stub-image
// compatibility — the D-14.1 ceiling prong runs verdict-less stubs); one
// WITH a recorded verdict counts as an approval only when that verdict is
// APPROVED. An operator override that Succeeded a REPAIRABLE/BLOCKED-
// verdicted sibling does not retroactively count as a quorum approval.
func countQuorumApprovals(siblings []tideprojectv1alpha3.Task) int {
	approvals := 0
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		le := s.Status.LoopStatus.LastEvaluation
		if le == nil || le.Decision == "" || le.Decision == string(pkgdispatch.VerdictApproved) {
			approvals++
		}
	}
	return approvals
}

// pickQuorumWinner deterministically selects the D-07 winner-only
// integration ref for a quorum group: the lexicographically-first Succeeded
// sibling counted as an approval by countQuorumApprovals (no verdict, or an
// APPROVED verdict). Returns nil when no sibling approves — unreachable from
// succeedTidepoolQuorum's own call site (it only runs once approvals >=
// minSuccess >= 1, so at least one candidate always exists), but guarded
// defensively rather than assumed. The deterministic class needs no LLM
// judgment to pick this ref — the quorum vote already decided WHICH siblings
// approve; this only breaks the tie among them deterministically so a
// re-reconcile of the same terminal siblings always picks the same winner.
func pickQuorumWinner(siblings []tideprojectv1alpha3.Task) *tideprojectv1alpha3.Task {
	var winner *tideprojectv1alpha3.Task
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		le := s.Status.LoopStatus.LastEvaluation
		approves := le == nil || le.Decision == "" || le.Decision == string(pkgdispatch.VerdictApproved)
		if !approves {
			continue
		}
		if winner == nil || s.Name < winner.Name {
			winner = s
		}
	}
	return winner
}

// filterScoreBlockerWeight/filterScoreOtherWeight give a "blocker"-severity
// Finding (gateCommandFindingSeverity, task_controller.go:3167) an
// overwhelming weight versus every other Finding on the same candidate
// (D-06: "blocker weight >> other-findings count") — this EXTENDS
// severityScore's family (plan_controller.go:1785) rather than inventing an
// incompatible second formula (RESEARCH Assumption A2: only "blocker" is an
// enforced severity token today; every other Severity string is unweighted
// free text, counted equally as "other").
const (
	filterScoreBlockerWeight = 1000
	filterScoreOtherWeight   = 1
)

// filterCandidateScore scores one candidate's landed GateDecision: every
// "blocker"-severity Finding counts at filterScoreBlockerWeight, every
// remaining Finding counts at filterScoreOtherWeight. Lower is better —
// pickFilterWinner picks the MINIMUM among floor-clearing candidates.
func filterCandidateScore(d pkgdispatch.GateDecision) int {
	var blockers, other int
	for _, f := range d.Findings {
		if f.Severity == gateCommandFindingSeverity {
			blockers++
		} else {
			other++
		}
	}
	return blockers*filterScoreBlockerWeight + other*filterScoreOtherWeight
}

// filterTidepoolIndex parses owner.LabelTidepoolIndex off sibling's own
// labels — the D-06 tiebreak key, stamped "0".."N-1" by ExpandTidepool
// (internal/reporter/materialize.go:482), previously unused for tiebreaking.
// A missing or unparsable label sorts LAST (math.MaxInt): fail-closed, a
// garbled index label can never win a tie against a well-formed one.
func filterTidepoolIndex(sibling *tideprojectv1alpha3.Task) int {
	raw, ok := sibling.GetLabels()[owner.LabelTidepoolIndex]
	if !ok {
		return math.MaxInt
	}
	idx, err := strconv.Atoi(raw)
	if err != nil {
		return math.MaxInt
	}
	return idx
}

// pickFilterWinner selects the D-06 deterministic severity-weighted winner
// among decisions' floor-clearing candidates (Phase 59 FAN-04). Only a
// Succeeded sibling carrying a landed decision is eligible (an unlanded or
// non-Succeeded sibling is simply not a candidate). Floor-clearing means an
// APPROVED verdict and nothing else (Phase 59 code review WR-01):
// system_filter.tmpl defines the floor as ALL FOUR criteria passing
// (APPROVED) and REPAIRABLE as "the candidate falls short of the floor" —
// so REPAIRABLE is excluded exactly like BLOCKED (which additionally
// mirrors dominanceVerdict's BLOCKED-dominates rule, verify_panel.go), and
// an all-REPAIRABLE round routes through the D-07 zero-clear
// regeneration/exhaustion path rather than materializing a below-floor
// winner. Among floor-clearers the LOWEST filterCandidateScore wins; ties
// break to the LOWEST LabelTidepoolIndex — NEVER sibling.Name (Pitfall 3:
// pickQuorumWinner's lexicographic tiebreak, above, is the WRONG precedent
// for this reduce strategy). Zero floor-clearers returns nil — the caller
// (task_controller.go's handleTidepoolFilterCompletion) routes that through
// the D-07 zero-clear path, never a guessed default winner.
func pickFilterWinner(siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) *tideprojectv1alpha3.Task {
	var winner *tideprojectv1alpha3.Task
	var winnerScore, winnerIndex int
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		d, ok := decisions[s.Name]
		if !ok || d.Verdict != pkgdispatch.VerdictApproved {
			continue // no landed decision, or not floor-clearing (only APPROVED clears)
		}
		score := filterCandidateScore(d)
		index := filterTidepoolIndex(s)
		if winner == nil || score < winnerScore || (score == winnerScore && index < winnerIndex) {
			winner = s
			winnerScore = score
			winnerIndex = index
		}
	}
	return winner
}

// stampTidepoolWinner idempotently stamps LabelTidepoolWinner="true" on
// sibling — the D-07 branch-per-sibling integration marker
// succeededTaskBranches (git_writer.go) consults: only a winner-labeled
// sibling's `tide/wt-<uid>` branch integrates into the run branch, uniformly
// across BOTH reduce execution classes (Assumption A2 — "the integration
// rule stays uniform").
func stampTidepoolWinner(ctx context.Context, c client.Client, sibling *tideprojectv1alpha3.Task) error {
	patch := client.MergeFrom(sibling.DeepCopy())
	labels := sibling.GetLabels()
	if labels == nil {
		labels = make(map[string]string, 1)
	}
	labels[owner.LabelTidepoolWinner] = "true"
	sibling.SetLabels(labels)
	if err := c.Patch(ctx, sibling, patch); err != nil {
		return fmt.Errorf("stampTidepoolWinner: patch winner label on %q: %w", sibling.Name, err)
	}
	return nil
}

// succeedTidepoolQuorum stamps pickQuorumWinner's deterministic selection
// with LabelTidepoolWinner FIRST (Phase 56 Plan 07 D-07: the winner-only
// succeededTaskBranches filter applies uniformly to both reduce classes —
// without this stamp a quorum group's Succeeded siblings would ALL be
// excluded from the run branch, since none carry the label otherwise), then
// evaluates Plan 57-19's winner-carrier leg (ensureRungWinnerCarried) and
// returns the resulting winnerCarryResult (plus the winner itself, needed by
// the carryFailedEmpty caller) so its caller (dispatchTidepoolReduce) can
// translate it into the right taskGateResult: carryViaBranch/carryDone keep
// today's synchronous Succeed (finalizeTidepoolQuorumSucceeded); carryPending
// parks Pending + bounded requeue (parkTidepoolReduceCarryPending, mirroring
// checkTidepoolReduceReadiness's own not-ready shape); carryFailedEmpty fails
// the reduce with ReasonWinnerCarriedNothing
// (failTidepoolWinnerCarriedNothing). No siblings / a nil winner (defensive;
// unreachable from this function's own call site, which only runs once
// approvals >= minSuccess >= 1) short-circuits to carryViaBranch — there is
// no rung product to evaluate a carry for.
func (r *TaskReconciler) succeedTidepoolQuorum(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task) (winnerCarryResult, *tideprojectv1alpha3.Task, error) {
	winner := pickQuorumWinner(siblings)
	if winner == nil {
		return carryViaBranch, nil, nil
	}
	if wErr := stampTidepoolWinner(ctx, r.Client, winner); wErr != nil {
		return 0, nil, fmt.Errorf("succeedTidepoolQuorum: %w", wErr)
	}
	carry, cErr := r.ensureRungWinnerCarried(ctx, winner, task, project)
	if cErr != nil {
		return 0, nil, fmt.Errorf("succeedTidepoolQuorum: %w", cErr)
	}
	return carry, winner, nil
}

// finalizeTidepoolQuorumSucceeded stamps the reduce CR Succeeded directly —
// D-04's deterministic execution class completes with NO Job/pod ever
// created. Called once succeedTidepoolQuorum's carry evaluation resolves to
// carryViaBranch (an executor winner, D-A4) or carryDone (a rung winner
// whose materializing reporter Succeeded). Releases the reduce's own
// reservation slot (D-13 close-out): a quorum reduce reserved 0 at admission
// (56-05's ensureTidepoolGroupReservation), so this Release is a ledger
// no-op, but keeps every group member's close-out symmetric — siblings
// settle individually through their own existing task-completion path,
// untouched by this function.
func (r *TaskReconciler) finalizeTidepoolQuorumSucceeded(ctx context.Context, task *tideprojectv1alpha3.Task) error {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
	completedAt := metav1.Now()
	task.Status.CompletedAt = &completedAt
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionSucceeded,
		Status:             metav1.ConditionTrue,
		Reason:             "TidepoolQuorumApproved",
		Message:            "tidepool quorum reduce reached reduce.minSuccess approvals; group converged with no billable Job dispatched",
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return fmt.Errorf("finalizeTidepoolQuorumSucceeded: patch reduce succeeded: %w", err)
	}
	r.Deps.Reservations.Release(string(task.UID))
	return nil
}

// parkTidepoolReduceCarryPending parks the quorum reduce CR Pending with a
// bounded 10s requeue while a Rung!="" winner's materializing reporter Job
// (Plan 57-19) has not yet reached a terminal phase — mirrors
// checkTidepoolReduceReadiness's own not-ready branch shape (tidepool.go)
// exactly, so the reduce re-derives readiness (and, transitively, the carry
// outcome) on every subsequent reconcile until the reporter Job resolves.
func (r *TaskReconciler) parkTidepoolReduceCarryPending(ctx context.Context, task *tideprojectv1alpha3.Task) (taskGateResult, error) {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReconciling,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message:            fmt.Sprintf("tidepool %s: waiting for the winner's plan decomposition to materialize under its target Plan", task.Name),
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return taskGateResult{}, fmt.Errorf("parkTidepoolReduceCarryPending: patch reduce pending: %w", err)
	}
	return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil
}

// failTidepoolWinnerCarriedNothing stamps the reduce CR Failed with
// ReasonWinnerCarriedNothing (Plan 57-19 winner-integration guardrail) — a
// VALID winner (a real group member, itself Succeeded) whose materializing
// reporter Job Failed (most commonly --require-children tripped on a
// zero-ChildCRDs envelope, or a materialization error): the winner carried
// neither a non-empty branch nor materialized children, so the promotion
// halts here rather than reporting a green integration of nothing. Distinct
// from failTidepoolGroup's ReasonTidepoolGroupFailed (that Reason means
// "below reduce.minSuccess votes"; this one means "a valid winner carried no
// product"). Shared by BOTH the quorum path (dispatchTidepoolReduce) and the
// async judge path (handleTidepoolJudgeCompletion, task_controller.go).
func (r *TaskReconciler) failTidepoolWinnerCarriedNothing(ctx context.Context, task *tideprojectv1alpha3.Task, winner *tideprojectv1alpha3.Task) error {
	msg := fmt.Sprintf(
		"tidepool winner %q carried no product — neither branch commits nor child CRDs (Plan 57-19 winner-carrier guardrail)",
		winner.Name)
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
	completedAt := metav1.Now()
	task.Status.CompletedAt = &completedAt
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionFailed,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonWinnerCarriedNothing,
		Message:            msg,
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return fmt.Errorf("failTidepoolWinnerCarriedNothing: patch reduce failed: %w", err)
	}
	if r.Deps.Recorder != nil {
		r.Deps.Recorder.Event(task, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonWinnerCarriedNothing, msg)
	}
	r.Deps.Reservations.Release(string(task.UID))
	return nil
}

// winnerCarryResult classifies ensureRungWinnerCarried's determination of
// how — or whether yet — a tidepool winner's real product has been carried
// forward onto the run (Plan 57-19 winner-integration guardrail; closes the
// 57-18 false-green: a rung-planner winner's empty worktree branch silently
// merged "Already up to date" with no envelope/child-CRD carrier in the
// winner path).
type winnerCarryResult int

const (
	// carryViaBranch: winnerSibling.Spec.Rung == "" — an ordinary executor
	// winner. Its non-empty tide/wt-<uid> branch is the carrier
	// (succeededTaskBranches, git_writer.go) exactly as before this plan; no
	// materializing reporter is spawned. D-A4: the Rung=="" read-only/
	// executor path is untouched.
	carryViaBranch winnerCarryResult = iota
	// carryPending: a Rung != "" winner's materializing reporter Job has
	// been spawned (or already exists) but has not yet reached a terminal
	// phase — the caller must park/requeue, never guess success or failure.
	carryPending
	// carryDone: the materializing reporter Job Succeeded — the winner's
	// EnvelopeOut.ChildCRDs are now real CRDs under the rung's target
	// parent. The reduce may now reach its own Succeeded terminal phase.
	carryDone
	// carryFailedEmpty: the materializing reporter Job Failed (most
	// commonly --require-children tripped on a zero-ChildCRDs envelope, or a
	// materialization error) — the winner carried neither a non-empty branch
	// nor materialized children. The reduce must fail, never report a green
	// integration of nothing.
	carryFailedEmpty
)

// ensureRungWinnerCarried is the Plan 57-19 winner-integration guardrail:
// for a write-capable rung-planner winner (Spec.Rung != ""), the winner's
// real product is its EnvelopeOut.ChildCRDs, not its (deliberately empty —
// 57-06/57-08's airtight child-CRD channel) worktree branch. This spawns a
// materializing (--require-children) reporter Job against the rung's target
// parent and reports back whether that carrier has resolved yet.
//
// The rung's target parent is resolved by resolveRungWinnerParent (Plan
// 57.1-01 MIG-04/SYS-02 generalization) — every rung ("plan", "phase",
// "milestone", "project") walks the zero-new-schema Plan->Phase->
// Milestone->Project hierarchy. Any other Rung value fails closed rather
// than silently guessing a parent.
//
// A Rung=="" winner (D-A4: the executor/read-only path) is untouched —
// returns carryViaBranch immediately, before touching project or the API,
// so an ordinary tidepool group (Phase 56's original shape) never spawns a
// reporter it did not need before this plan.
//
// reduce carries the Plan 61-19 (61-VERIFICATION.md gap 3) durable
// TidepoolWinnerCarriedUID marker, keyed on winnerSibling's own UID: once
// the materializing carrier reporter Job has been observed Succeeded for
// THIS winner, the marker short-circuits every later call straight to
// carryDone, so the reporter Job's own 300s TTL-GC (reporter_jobspec.go
// TTLSecondsAfterFinished) can never re-open the name-only spawn gate and
// let a re-created carrier's transient failure flip an already-carried
// round to carryFailedEmpty.
func (r *TaskReconciler) ensureRungWinnerCarried(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, reduce *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (winnerCarryResult, error) {
	// Phase 60 D-02/Pattern 2: an ordinary (non-rung) winner AND a
	// task-rung winner both carry their product via their own branch —
	// carryViaBranch is semantically correct for a task-rung winner (SC2):
	// it is a genuine executor dispatch that commits real work, so its
	// product IS its branch, exactly like an ordinary winner's. This is
	// deliberately NOT routed through resolveRungWinnerParent below —
	// that resolver's switch has no (and must never gain a) "task" case;
	// its fail-closed default stays reserved for genuinely unrecognized
	// rung values.
	if winnerSibling.Spec.Rung == "" || winnerSibling.Spec.Rung == "task" {
		return carryViaBranch, nil
	}

	// 61-19 (61-VERIFICATION.md gap 3): the durable marker is keyed on the
	// WINNER's own UID (never a bare boolean) so a genuinely different
	// winner on a fresh attempt still carries — only an exact-UID match
	// short-circuits to carryDone, before the name-only Job Get.
	if reduce != nil && reduce.Status.TidepoolWinnerCarriedUID == string(winnerSibling.UID) {
		return carryDone, nil
	}

	parentKind, _, parentObj, carry, err := r.resolveRungWinnerParent(ctx, winnerSibling, project)
	if err != nil {
		return carry, err
	}

	// reporterJobName is keyed on the WINNER SIBLING's own UID (Plan 57-22
	// DEFECT 2 fix), never ReporterJobNameFor(parentPlan.UID, attempt) — that
	// name collides with an ordinary ancestor-planner's own reporter Job for
	// the SAME parent Plan (attempt<=1 collapses to the identical bare
	// name), which silently short-circuited winner-carry to a false
	// carryDone the moment any prior reporter for this Plan happened to
	// still be Succeeded and un-TTL'd
	// (.planning/debug/tidepool-winner-reporter-jobname-collision-57-15-lap3.md).
	// A winner sibling's UID is unique per dispatch, so this name can never
	// collide with any other reporter Job in the system.
	reporterJobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	var existing batchv1.Job
	getErr := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: reporterJobName}, &existing)
	switch {
	case getErr == nil:
		if isJobSucceeded(&existing) {
			if reduce != nil {
				if sErr := r.stampTidepoolWinnerCarriedUID(ctx, reduce, string(winnerSibling.UID)); sErr != nil {
					return carryPending, fmt.Errorf("ensureRungWinnerCarried: stamp TidepoolWinnerCarriedUID: %w", sErr)
				}
			}
			return carryDone, nil
		}
		if isJobFailed(&existing) {
			return carryFailedEmpty, nil
		}
		return carryPending, nil
	case apierrors.IsNotFound(getErr):
		if r.Deps.ReporterImage == "" {
			// No reporter image configured (stub/test posture) — cannot
			// materialize the winner's product at all; park rather than
			// silently declaring either outcome.
			return carryPending, nil
		}
		skipMessageSpans := pkgdispatch.SelfInstruments(resolveTaskImage(project, winnerSibling, r.Deps.HelmProviderDefaults))
		job := BuildReporterJob(parentObj, project, r.sharedPVCName(), string(winnerSibling.UID), parentKind,
			ReporterOptions{
				ReporterImage:         r.Deps.ReporterImage,
				OTLPEndpoint:          r.Deps.OTLPEndpoint,
				OTLPHeadersSecret:     r.Deps.OTLPHeadersSecret,
				SkipMessageSpans:      skipMessageSpans,
				RequireChildren:       true,
				WinnerCarrySiblingUID: string(winnerSibling.UID),
			}, r.Scheme)
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) {
			return carryPending, fmt.Errorf("ensureRungWinnerCarried: create winner-carrier reporter Job %s: %w", reporterJobName, cErr)
		}
		return carryPending, nil
	default:
		return carryPending, fmt.Errorf("ensureRungWinnerCarried: get winner-carrier reporter Job %s: %w", reporterJobName, getErr)
	}
}

// stampTidepoolWinnerCarriedUID durably records on reduce that
// winnerUID's materializing carrier reporter Job has been observed
// Succeeded — the 61-19 (61-VERIFICATION.md gap 3) cure closing
// ensureRungWinnerCarried's name-only spawn gate against the carrier Job's
// own TTL-GC. Mirrors stampTidepoolWinnerSettledUID's RetryOnConflict +
// re-Get + compare-and-skip + optimistic-locked status patch idiom
// (task_controller.go) exactly, and — matching that marker's posture —
// RETURNS the patch error to its caller: an unpersisted marker must never
// let the caller believe the winner durably carried (fail-closed — the
// next reconcile simply re-observes the Job, or re-Creates it if the TTL
// already fired, which is the pre-fix behavior, never a worse one).
func (r *TaskReconciler) stampTidepoolWinnerCarriedUID(ctx context.Context, reduce *tideprojectv1alpha3.Task, winnerUID string) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tideprojectv1alpha3.Task{}
		if err := r.Get(ctx, client.ObjectKeyFromObject(reduce), latest); err != nil {
			return err
		}
		if latest.Status.TidepoolWinnerCarriedUID == winnerUID {
			return nil // already set by a concurrent reconcile — idempotent
		}
		patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
		latest.Status.TidepoolWinnerCarriedUID = winnerUID
		return r.Status().Patch(ctx, latest, patch)
	})
}

// resolveRungWinnerParent walks the Plan->Phase->Milestone->Project
// hierarchy — zero new CRD schema (Plan 57.1-01 MIG-04/SYS-02): every Task
// already carries Spec.PlanRef, every Plan carries Spec.PhaseRef, every
// Phase carries Spec.MilestoneRef, every Milestone carries
// Spec.ProjectRef, and project is already a function parameter — to
// resolve a rung-planner winner's materialization parent. Returns the
// literal Kind string, the resolved name, and the fetched parent object
// itself (fed directly into BuildReporterJob's metav1.Object parameter).
// Mirrors levelOverrideKey/resolveVendor's switch idiom
// (dispatch_helpers.go): one case per rung, an explicit Kind literal —
// never a capitalization/derivation helper applied to rung, since Kind and
// rung name already diverge for "project" ("Project" vs
// winnerSibling.Spec.Rung=="project").
//
// Fails closed on every broken hop, never guessing or defaulting a
// parent: an empty intermediate ref (a structural break — no amount of
// retrying recovers an un-set ref) returns carryFailedEmpty; a mid-walk
// Get error (transient — the caller requeues and the walk re-runs)
// returns carryPending, matching the pre-existing plan-rung convention;
// an unknown Rung value returns carryFailedEmpty. The returned
// winnerCarryResult is meaningful ONLY when err is non-nil — callers must
// ignore it on the nil-error path.
//
// parentName duplicates parentObj.GetName() at today's 3 call sites (all
// discard it via `_`), but it is part of this resolver's documented
// contract above — kept for API clarity and any future consumer that
// wants the resolved name without also needing the fetched object, not
// dead code.
//
//nolint:unparam // see comment above
func (r *TaskReconciler) resolveRungWinnerParent(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (parentKind, parentName string, parentObj metav1.Object, carry winnerCarryResult, err error) {
	switch winnerSibling.Spec.Rung {
	case "plan":
		parentName = winnerSibling.Spec.PlanRef
		if parentName == "" {
			return "", "", nil, carryFailedEmpty, fmt.Errorf(
				"ensureRungWinnerCarried: winner %q has rung %q but no target parent ref", winnerSibling.Name, winnerSibling.Spec.Rung)
		}
		var parent tideprojectv1alpha3.Plan
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: winnerSibling.Namespace, Name: parentName}, &parent); gErr != nil {
			return "", "", nil, carryPending, fmt.Errorf("ensureRungWinnerCarried: get target Plan %q: %w", parentName, gErr)
		}
		return "Plan", parentName, &parent, carryPending, nil

	case "phase":
		if winnerSibling.Spec.PlanRef == "" {
			return "", "", nil, carryFailedEmpty, fmt.Errorf(
				"ensureRungWinnerCarried: winner %q has rung %q but no hosting Plan ref", winnerSibling.Name, winnerSibling.Spec.Rung)
		}
		var hostPlan tideprojectv1alpha3.Plan
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: winnerSibling.Namespace, Name: winnerSibling.Spec.PlanRef}, &hostPlan); gErr != nil {
			return "", "", nil, carryPending, fmt.Errorf("ensureRungWinnerCarried: get hosting Plan %q: %w", winnerSibling.Spec.PlanRef, gErr)
		}
		if hostPlan.Spec.PhaseRef == "" {
			return "", "", nil, carryFailedEmpty, fmt.Errorf(
				"ensureRungWinnerCarried: hosting Plan %q has empty phaseRef — winner %q cannot resolve its Phase target", hostPlan.Name, winnerSibling.Name)
		}
		var parent tideprojectv1alpha3.Phase
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: winnerSibling.Namespace, Name: hostPlan.Spec.PhaseRef}, &parent); gErr != nil {
			return "", "", nil, carryPending, fmt.Errorf("ensureRungWinnerCarried: get target Phase %q: %w", hostPlan.Spec.PhaseRef, gErr)
		}
		return "Phase", hostPlan.Spec.PhaseRef, &parent, carryPending, nil

	case "milestone":
		if winnerSibling.Spec.PlanRef == "" {
			return "", "", nil, carryFailedEmpty, fmt.Errorf(
				"ensureRungWinnerCarried: winner %q has rung %q but no hosting Plan ref", winnerSibling.Name, winnerSibling.Spec.Rung)
		}
		var hostPlan tideprojectv1alpha3.Plan
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: winnerSibling.Namespace, Name: winnerSibling.Spec.PlanRef}, &hostPlan); gErr != nil {
			return "", "", nil, carryPending, fmt.Errorf("ensureRungWinnerCarried: get hosting Plan %q: %w", winnerSibling.Spec.PlanRef, gErr)
		}
		if hostPlan.Spec.PhaseRef == "" {
			return "", "", nil, carryFailedEmpty, fmt.Errorf(
				"ensureRungWinnerCarried: hosting Plan %q has empty phaseRef — winner %q cannot resolve its Milestone target", hostPlan.Name, winnerSibling.Name)
		}
		var hostPhase tideprojectv1alpha3.Phase
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: winnerSibling.Namespace, Name: hostPlan.Spec.PhaseRef}, &hostPhase); gErr != nil {
			return "", "", nil, carryPending, fmt.Errorf("ensureRungWinnerCarried: get hosting Phase %q: %w", hostPlan.Spec.PhaseRef, gErr)
		}
		if hostPhase.Spec.MilestoneRef == "" {
			return "", "", nil, carryFailedEmpty, fmt.Errorf(
				"ensureRungWinnerCarried: hosting Phase %q has empty milestoneRef — winner %q cannot resolve its Milestone target", hostPhase.Name, winnerSibling.Name)
		}
		var parent tideprojectv1alpha3.Milestone
		if gErr := r.Get(ctx, client.ObjectKey{Namespace: winnerSibling.Namespace, Name: hostPhase.Spec.MilestoneRef}, &parent); gErr != nil {
			return "", "", nil, carryPending, fmt.Errorf("ensureRungWinnerCarried: get target Milestone %q: %w", hostPhase.Spec.MilestoneRef, gErr)
		}
		return "Milestone", hostPhase.Spec.MilestoneRef, &parent, carryPending, nil

	case "project":
		// project is already the function parameter — no client.Get at all.
		return "Project", project.Name, project, carryPending, nil

	default:
		return "", "", nil, carryFailedEmpty, fmt.Errorf(
			"ensureRungWinnerCarried: rung %q on winner %q has no materialization parent resolver", winnerSibling.Spec.Rung, winnerSibling.Name)
	}
}

// promptWriteResult is ensureRoundPromptWritten's own tri-state result
// (Plan 59-14), mirroring winnerCarryResult's shape for the SAME reason: the
// caller must be able to distinguish "still working" from a genuine
// terminal outcome without ever guessing.
type promptWriteResult int

const (
	// promptWritePending: the round's in-namespace prompt-writer Job has
	// been spawned (or already exists) but has not yet reached a terminal
	// phase — the caller must park/requeue with ZERO siblings created,
	// never guess success or failure.
	promptWritePending promptWriteResult = iota
	// promptWriteDone: the prompt-writer Job Succeeded — the round's
	// generate-filter/<round>/prompt.md now exists on the project PVC. The
	// caller may proceed to create the round's siblings.
	promptWriteDone
	// promptWriteFailed: the prompt-writer Job Failed — no candidate could
	// ever read a prompt that was never written. The caller must escalate
	// the seam, never create siblings that would dispatch to a missing file.
	promptWriteFailed
)

// ensureRoundPromptWritten is the Plan 59-14 structural sibling-creation
// gate (FAN-04, RESULT.md "Root cause #1"): mirrors ensureRungWinnerCarried's
// own spawn-and-park shape — Get the round's own in-namespace prompt-writer
// Job by RoundPromptWriterJobNameFor(seed.UID); a terminal Job resolves
// promptWriteDone/promptWriteFailed, anything else (missing, still running)
// parks promptWritePending so the caller (expandConfigDeclaredTidepool)
// creates ZERO siblings until the prompt genuinely exists on the project
// PVC — a candidate cannot dispatch and read a not-yet-written prompt
// because the candidate itself does not exist yet either (T-59-14-02: a
// structural precondition on object existence, never a re-timed
// sleep/settle window).
//
// 61-19 (61-VERIFICATION.md gap 3): consults seed.Status.RoundPromptStagedUID
// BEFORE the name-only Job Get — once a Task's prompt has been observed
// staged, the durable marker short-circuits straight to promptWriteDone, so
// the writer Job's own 300s TTL-GC (reporter_jobspec.go
// TTLSecondsAfterFinished) can never re-open this gate. This is the SHARED
// chokepoint the tournament merge member (tournament_merge.go) and the
// generate-and-filter round SEED (expandConfigDeclaredTidepool) both call —
// fixing it here closes the gap for both callers with zero caller-side
// changes.
func (r *TaskReconciler) ensureRoundPromptWritten(ctx context.Context, seed *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (ctrl.Result, promptWriteResult, error) {
	if seed.Status.RoundPromptStagedUID != "" {
		return ctrl.Result{}, promptWriteDone, nil
	}
	jobName := RoundPromptWriterJobNameFor(seed.UID)
	var existing batchv1.Job
	getErr := r.Get(ctx, client.ObjectKey{Namespace: project.Namespace, Name: jobName}, &existing)
	switch {
	case getErr == nil:
		if isJobSucceeded(&existing) {
			if sErr := r.stampRoundPromptStagedUID(ctx, seed, string(existing.UID)); sErr != nil {
				return ctrl.Result{}, promptWritePending, fmt.Errorf("ensureRoundPromptWritten: stamp RoundPromptStagedUID: %w", sErr)
			}
			return ctrl.Result{}, promptWriteDone, nil
		}
		if isJobFailed(&existing) {
			return ctrl.Result{}, promptWriteFailed, nil
		}
		return ctrl.Result{RequeueAfter: 10 * time.Second}, promptWritePending, nil
	case apierrors.IsNotFound(getErr):
		if r.Deps.ReporterImage == "" {
			// No reporter image configured (stub/test posture) — cannot
			// write the prompt at all; park rather than silently declaring
			// either outcome (mirrors ensureRungWinnerCarried's identical
			// posture). The park is fail-safe (zero siblings, zero cost) but
			// must be operationally VISIBLE (Phase 59 code review WR-04):
			// with the seam's ordinary single-planner path already suppressed
			// by the round trigger, an empty reporter image would otherwise
			// wedge the seam with no Event, no condition, and no log above
			// V(0) — surface it every gated lap (the recorder aggregates
			// repeats into one Event with a bumped count).
			msg := fmt.Sprintf(
				"generate-and-filter round %q is gated: no reporter image configured (manager --reporter-image/TIDE_REPORTER_IMAGE is empty), so the round's prompt-writer Job cannot be created and no candidate will ever dispatch",
				seed.Name,
			)
			logf.FromContext(ctx).Info("round prompt-writer gated on missing reporter image", "task", seed.Name)
			if r.Deps.Recorder != nil {
				r.Deps.Recorder.Event(seed, corev1.EventTypeWarning, "GenerateFilterReporterImageMissing", msg)
			}
			return ctrl.Result{RequeueAfter: 10 * time.Second}, promptWritePending, nil
		}
		job := BuildReporterJob(seed, project, r.sharedPVCName(), string(seed.UID), "", ReporterOptions{
			ReporterImage:    r.Deps.ReporterImage,
			WriteRoundPrompt: true,
			RoundTaskName:    seed.Name,
		}, r.Scheme)
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) {
			return ctrl.Result{}, promptWritePending, fmt.Errorf("ensureRoundPromptWritten: create prompt-writer Job %s: %w", jobName, cErr)
		}
		return ctrl.Result{RequeueAfter: 10 * time.Second}, promptWritePending, nil
	default:
		return ctrl.Result{}, promptWritePending, fmt.Errorf("ensureRoundPromptWritten: get prompt-writer Job %s: %w", jobName, getErr)
	}
}

// stampRoundPromptStagedUID durably records that seed's prompt-writer Job
// (jobUID) has been observed Succeeded — the 61-19 (61-VERIFICATION.md gap
// 3) cure closing ensureRoundPromptWritten's name-only spawn gate against
// the writer Job's own TTL-GC. Mirrors stampTidepoolWinnerSettledUID's
// RetryOnConflict + re-Get + compare-and-skip + optimistic-locked status
// patch idiom (task_controller.go) exactly, and — matching that marker's
// posture, not TaskTraceReporterSpawnedUID's non-fatal one — RETURNS the
// patch error to its caller: an unpersisted marker must never let the
// caller believe the prompt is durably staged (fail-closed — the next
// reconcile simply re-observes the Job, or re-Creates it if the TTL already
// fired, which is the pre-fix behavior, never a worse one).
func (r *TaskReconciler) stampRoundPromptStagedUID(ctx context.Context, seed *tideprojectv1alpha3.Task, jobUID string) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		latest := &tideprojectv1alpha3.Task{}
		if err := r.Get(ctx, client.ObjectKeyFromObject(seed), latest); err != nil {
			return err
		}
		if latest.Status.RoundPromptStagedUID == jobUID {
			return nil // already set by a concurrent reconcile — idempotent
		}
		patch := client.MergeFromWithOptions(latest.DeepCopy(), client.MergeFromWithOptimisticLock{})
		latest.Status.RoundPromptStagedUID = jobUID
		return r.Status().Patch(ctx, latest, patch)
	})
}

// escalateRoundPromptWriteFailure routes a FAILED prompt-writer Job through
// 59-13's SAME escalateFilterSeamExhausted onExhaustion body
// (exhaustFilterHardFail's own precedent) — fail-closed: never ExitApproved,
// never Succeeded. resolveRungWinnerParent reads its argument's TOP-LEVEL
// Spec.Rung/Spec.PlanRef, which the round's own seed Task does not carry
// (only its future siblings would — the round's Rung lives one level down,
// on Spec.Tidepool.Rung); a synthetic Task carrying {Namespace, Spec.Rung:
// seed's Tidepool.Rung, Spec.PlanRef: seed's own PlanRef} feeds the SAME
// resolver without duplicating its Plan->Phase->Milestone->Project walk.
func (r *TaskReconciler) escalateRoundPromptWriteFailure(ctx context.Context, seed *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (ctrl.Result, error) {
	rung := seed.Spec.Tidepool.Rung
	synthetic := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Namespace: seed.Namespace},
		Spec: tideprojectv1alpha3.TaskSpec{
			Rung:    rung,
			PlanRef: seed.Spec.PlanRef,
		},
	}
	_, _, parentObj, _, rErr := r.resolveRungWinnerParent(ctx, synthetic, project)
	if rErr != nil {
		return ctrl.Result{}, fmt.Errorf("escalateRoundPromptWriteFailure: resolve seam: %w", rErr)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return ctrl.Result{}, fmt.Errorf("escalateRoundPromptWriteFailure: resolved seam for rung %q is not a client.Object", rung)
	}
	conditions, phasePtr, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return ctrl.Result{}, fmt.Errorf("escalateRoundPromptWriteFailure: rung %q has no seam LoopStatus shape", rung)
	}

	policy := ResolveLoopPolicy(project, nil, nil, rung, r.Deps.VerifyDefaults)
	message := fmt.Sprintf(
		"generate-and-filter round at rung %q could not stage its candidate prompt (in-namespace prompt-writer Job failed); no candidate can dispatch, routing straight to onExhaustion",
		rung,
	)
	gate, gErr := r.escalateFilterSeamExhausted(ctx, seed, project, obj, conditions, phasePtr, loopStatus, nil, rung, policy, message)
	if gErr != nil {
		return ctrl.Result{}, gErr
	}
	return gate.result, nil
}

// failTidepoolGroup stamps the reduce CR Failed with ReasonTidepoolGroupFailed
// (OQ-1 resolution — see this file's header comment: riding the EXISTING
// gates.BoundaryDetected succession denial needs no new failure-propagation
// code). Fires for BOTH the D-08 raw terminal-succeeded-below-minSuccess
// case (checkTidepoolReduceReadiness's groupFailed) and the D-05
// quorum-approvals-below-minSuccess case (dispatchTidepoolReduce). The next
// reconcile's gateChecks Step 1 (task.Status.Phase==Failed) routes through
// handleFailedTerminal exactly like any ordinary Task failure — including
// the conservative-profile FailureHalt raise (D-09: this reduce CR carries
// LabelTidepoolRole="reduce", never "sibling", so failure_halt.go's
// tolerance guard never suppresses it — a group failure halts the project
// exactly like an ordinary task failure would).
func (r *TaskReconciler) failTidepoolGroup(ctx context.Context, task *tideprojectv1alpha3.Task, siblings []tideprojectv1alpha3.Task) error {
	succeeded := 0
	for i := range siblings {
		if siblings[i].Status.Phase == tideprojectv1alpha3.LevelPhaseSucceeded {
			succeeded++
		}
	}
	msg := fmt.Sprintf(
		"tidepool group failed: %d/%d sibling(s) succeeded, below reduce.minSuccess=%d",
		succeeded, len(siblings), task.Spec.Tidepool.Reduce.MinSuccess,
	)

	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
	completedAt := metav1.Now()
	task.Status.CompletedAt = &completedAt
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionFailed,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonTidepoolGroupFailed,
		Message:            msg,
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return fmt.Errorf("failTidepoolGroup: patch reduce failed: %w", err)
	}
	if r.Deps.Recorder != nil {
		r.Deps.Recorder.Event(task, corev1.EventTypeWarning, tideprojectv1alpha3.ReasonTidepoolGroupFailed, msg)
	}
	r.Deps.Reservations.Release(string(task.UID))
	r.releaseRoundVerifierSlots(task, siblings)
	return nil
}

// releaseRoundVerifierSlots releases a tidepool round's per-candidate
// verifier reservation slots — the "-filter"-suffixed filter-verifier keys
// or the "-filter-seat<i>"-suffixed tournament panel seat keys, whichever
// the round's reduce strategy holds (Phase 61 61-18 WR-01). Extracted
// verbatim from failTidepoolGroup's own strategy switch (pure refactor, no
// behavior change) so the round's OTHER terminal —
// parkTidepoolFilterAwaitingSeamApproval, the requireApproval exhaustion
// leg — can release the same slots. failTidepoolGroup is the escalate leg's
// terminal (or the group's own bare terminal for a non-seam group failure);
// the park is the requireApproval leg's terminal. Both mark the round over:
// the panel/verifiers on that round never dispatched, and nothing else will
// ever settle those keys. Releasing an absent key is a documented no-op
// (filterVerifierReservationKey / releaseFilterVerifierReservations /
// releaseTournamentVerifierReservations), so calling this from both legs —
// or from a call site that only ever holds a subset of the keys
// (escalateRoundPromptWriteFailure passes nil siblings;
// retryOrExhaustTournamentMerge passes winner+graft only, whose keys are
// already released at settlement) — is always safe.
//
// WR-06: a filter round's per-candidate verifier slots (distinct "-filter"
// keys) are released at the group terminal too — a hard-failed round's
// verifiers never dispatched, and nothing else ever settles them.
//
// Phase 61 61-12 CR-01/CR-02: a hard-failed TOURNAMENT round's K
// per-candidate seat slots (distinct "-filter-seat<i>" keys) leak
// identically — every candidate died before any panel Job dispatched, so
// nothing else ever settles them either. K resolves from the SAME source
// ensureTidepoolGroupReservation used to reserve them
// (Deps.TournamentDefaults[level].Panel.K, fallback 1) — never hard-coded.
func (r *TaskReconciler) releaseRoundVerifierSlots(task *tideprojectv1alpha3.Task, siblings []tideprojectv1alpha3.Task) {
	if task.Spec.Tidepool == nil || task.Spec.Tidepool.Reduce == nil {
		return
	}
	switch task.Spec.Tidepool.Reduce.Strategy {
	case reduceStrategyFilter:
		releaseFilterVerifierReservations(r.Deps.Reservations, siblings)
	case reduceStrategyTournament:
		resolvedK := 1
		if d, ok := r.Deps.TournamentDefaults[task.Spec.Tidepool.Rung]; ok && d.Panel != nil && d.Panel.K > 0 {
			resolvedK = d.Panel.K
		}
		releaseTournamentVerifierReservations(r.Deps.Reservations, siblings, resolvedK)
	}
}

// rungSeamPointers returns obj's own Status.Conditions/Status.Phase/
// Status.LoopStatus pointers for the four rung-hosting CRD kinds (Plan/
// Phase/Milestone/Project) — the SAME triple levelVerifyTarget threads
// through maybeRunLevelVerify (phase_controller.go/milestone_controller.go/
// project_controller.go's own buildLevelVerifyTarget helpers), generalized
// here off the CONCRETE type resolveRungWinnerParent already resolved
// rather than re-deriving from the rung string a second time. ok=false for
// any other client.Object kind — defensive; unreachable given
// resolveRungWinnerParent's own exhaustive rung switch already fails closed
// on an unknown rung before this is ever called.
func rungSeamPointers(obj client.Object) (conditions *[]metav1.Condition, phasePtr *string, loopStatus *tideprojectv1alpha3.LoopStatus, ok bool) {
	switch o := obj.(type) {
	case *tideprojectv1alpha3.Plan:
		return &o.Status.Conditions, &o.Status.Phase, &o.Status.LoopStatus, true
	case *tideprojectv1alpha3.Phase:
		return &o.Status.Conditions, &o.Status.Phase, &o.Status.LoopStatus, true
	case *tideprojectv1alpha3.Milestone:
		return &o.Status.Conditions, &o.Status.Phase, &o.Status.LoopStatus, true
	case *tideprojectv1alpha3.Project:
		return &o.Status.Conditions, &o.Status.Phase, &o.Status.LoopStatus, true
	default:
		return nil, nil, nil, false
	}
}

// rungSeamGenerateFilterPrompt resolves obj's inline candidate prompt (Phase
// 59 Plan 13): obj's own Spec.GenerateFilter.Prompt when the applicant
// explicitly set one (LEG A — config-declared, "the applied Plan/Phase/
// Milestone's generateFilter request"), falling back to obj's own
// Spec.SharedContext (LEG B — planner-emitted: a real planner's emitted
// child ALREADY carries SharedContext byte-identically onto the
// materialized Plan/Phase/Milestone via reporter.MaterializeChildCRDs'
// existing D-05/D-07 stamp, so a real phase-planner needs no template
// change to use this channel). Mirrors rungSeamPointers' exact type-switch
// idiom. Project carries NEITHER field (project_controller.go always passes
// a nil request into triggerGenerateFilterRound, and ProjectSpec has no
// SharedContext — a project-rung round is chart-default-only, never
// per-request), so the "project" case (and any other/nil obj) returns "" —
// nil-safe, never a panic. A regen round re-derives this SAME value from
// the SAME seam object every time it fires, which is what "re-derives its
// own prompt identically" means: the SAME source read again, not a cached
// copy.
func rungSeamGenerateFilterPrompt(obj client.Object) string {
	switch o := obj.(type) {
	case *tideprojectv1alpha3.Plan:
		if o.Spec.GenerateFilter != nil && o.Spec.GenerateFilter.Prompt != "" {
			return o.Spec.GenerateFilter.Prompt
		}
		return o.Spec.SharedContext
	case *tideprojectv1alpha3.Phase:
		if o.Spec.GenerateFilter != nil && o.Spec.GenerateFilter.Prompt != "" {
			return o.Spec.GenerateFilter.Prompt
		}
		return o.Spec.SharedContext
	case *tideprojectv1alpha3.Milestone:
		if o.Spec.GenerateFilter != nil && o.Spec.GenerateFilter.Prompt != "" {
			return o.Spec.GenerateFilter.Prompt
		}
		return o.Spec.SharedContext
	}
	return ""
}

// rungSeamTournamentPrompt resolves obj's inline candidate decomposition
// prompt for a tournament round (Phase 61 FAN-05), mirroring
// rungSeamGenerateFilterPrompt's exact LEG A/LEG B precedence: obj's own
// Spec.Tournament.Prompt when the applicant explicitly set one (LEG A —
// config-declared, "the applied Plan/Phase/Milestone's tournament
// request"), falling back to obj's own Spec.SharedContext (LEG B —
// planner-emitted: a real planner's emitted child already carries
// SharedContext byte-identically onto the materialized Plan/Phase/Milestone
// via reporter.MaterializeChildCRDs' existing D-05/D-07 stamp). Project
// carries neither field (project_controller.go always passes a nil request
// into triggerTournamentRound, and ProjectSpec has no SharedContext — a
// project-rung round is chart-default-only, never per-request), so the
// "project" case (and any other/nil obj) returns "" — nil-safe, never a
// panic.
func rungSeamTournamentPrompt(obj client.Object) string {
	switch o := obj.(type) {
	case *tideprojectv1alpha3.Plan:
		if o.Spec.Tournament != nil && o.Spec.Tournament.Prompt != "" {
			return o.Spec.Tournament.Prompt
		}
		return o.Spec.SharedContext
	case *tideprojectv1alpha3.Phase:
		if o.Spec.Tournament != nil && o.Spec.Tournament.Prompt != "" {
			return o.Spec.Tournament.Prompt
		}
		return o.Spec.SharedContext
	case *tideprojectv1alpha3.Milestone:
		if o.Spec.Tournament != nil && o.Spec.Tournament.Prompt != "" {
			return o.Spec.Tournament.Prompt
		}
		return o.Spec.SharedContext
	}
	return ""
}

// stampFilterWinnerLoopStatus is the Phase 59 D-08 winner-verdict LoopStatus
// substitution: the generate-and-filter round's own winning candidate's
// GateDecision records the SEAM's (Plan/Phase/Milestone/Project) own
// verification iteration — the SAME object resolveRungWinnerParent already
// resolves for the winner-carry tail — so the EXISTING maybeRunLevelVerify
// call site (level_verify.go) self-skips via levelVerifyConverged on its
// next reconcile: no second, duplicate verifier dispatch fires against the
// SAME artifact the round just produced, whether or not that level's verify
// tier is separately enabled. Idempotent: re-stamping the same winner's
// decision writes deterministic values, never a counter that could drift on
// a re-reconcile. A Rung=="" winner (the D-A4 ordinary executor path) has no
// seam CRD to stamp and is a deliberate no-op.
func (r *TaskReconciler) stampFilterWinnerLoopStatus(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, decision pkgdispatch.GateDecision, project *tideprojectv1alpha3.Project) error {
	if winnerSibling.Spec.Rung == "" {
		return nil
	}
	_, _, parentObj, _, err := r.resolveRungWinnerParent(ctx, winnerSibling, project)
	if err != nil {
		return fmt.Errorf("stampFilterWinnerLoopStatus: resolve seam parent: %w", err)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return fmt.Errorf("stampFilterWinnerLoopStatus: resolved parent for rung %q is not a client.Object", winnerSibling.Spec.Rung)
	}
	_, _, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return fmt.Errorf("stampFilterWinnerLoopStatus: rung %q has no seam LoopStatus shape", winnerSibling.Spec.Rung)
	}
	base, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("stampFilterWinnerLoopStatus: DeepCopyObject on resolved parent did not yield a client.Object")
	}
	applyGateDecisionLoopStatus(loopStatus, &decision, string(winnerSibling.UID), time.Now(), tideprojectv1alpha3.ExitApproved)
	if pErr := r.Status().Patch(ctx, obj, client.MergeFrom(base)); pErr != nil {
		return fmt.Errorf("stampFilterWinnerLoopStatus: patch seam LoopStatus: %w", pErr)
	}
	return nil
}

// routeFilterZeroClear is the Phase 59 D-07 zero-floor-clearers loop router:
// a zero-clear generate-and-filter round is a failed verification iteration
// of the candidates' own rung-level loop, routed through the EXISTING
// ResolveLoopPolicy resolver — NEVER a silent single-planner fallback and
// NEVER a false success (T-59-08-01). ResolveLoopPolicy itself stays
// UNCHANGED (RESEARCH Open Question 1, accepted): the plan seam's default
// maxIterations:1 makes exactly ONE bounded re-generation lap possible;
// phase/milestone/project's hardcoded maxIterations:0 clamp means those
// three ALWAYS route straight to onExhaustion on iteration 1.
//
// A Rung=="" sibling set (the D-A4 ordinary executor path — generate-and-
// filter has no rung seam to route a loop through) falls back to the
// pre-59-08 failTidepoolGroup shape, unchanged.
//
// usage is the round's summed filter-verifier spend (collectFilterDecisions'
// second return): the router owns the once-per-round task-metric emission
// (IN-02, Phase 59 code review) because only IT knows whether this lap
// reaches a genuine terminal — a regeneration lap parks the reduce Pending
// (never a completion), so its emit records spend/duration WITHOUT the
// completion counter, while the bare-fail and exhaustion branches count the
// failure exactly once at the real terminal.
func (r *TaskReconciler) routeFilterZeroClear(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision, usage pkgdispatch.Usage) (taskGateResult, error) {
	emitMetrics := func(countCompletion bool) {
		if emitErr := r.emitTaskMetrics(ctx, task, project, usage, time.Now(), metricReasonInternal, countCompletion); emitErr != nil {
			logf.FromContext(ctx).Error(emitErr, "failed to emit task metrics (non-fatal)", "task", task.Name)
		}
	}

	rung := ""
	if len(siblings) > 0 {
		rung = siblings[0].Spec.Rung
	}
	if rung == "" {
		emitMetrics(true)
		if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
			return taskGateResult{}, fErr
		}
		return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
	}

	// Every sibling in the group targets the SAME seam (one Rung/PlanRef per
	// round) — resolveRungWinnerParent's walk depends only on those two
	// fields, never on "winner" status, so reusing it here with an
	// arbitrary (possibly losing) sibling resolves the identical seam a real
	// winner would have.
	_, _, parentObj, _, rErr := r.resolveRungWinnerParent(ctx, &siblings[0], project)
	if rErr != nil {
		return taskGateResult{}, fmt.Errorf("routeFilterZeroClear: resolve seam: %w", rErr)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return taskGateResult{}, fmt.Errorf("routeFilterZeroClear: resolved seam for rung %q is not a client.Object", rung)
	}
	conditions, phasePtr, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return taskGateResult{}, fmt.Errorf("routeFilterZeroClear: rung %q has no seam LoopStatus shape", rung)
	}

	policy := ResolveLoopPolicy(project, nil, nil, rung, r.Deps.VerifyDefaults)
	iteration := loopStatus.Iteration

	if policy.MaxIterations >= 1 && iteration < policy.MaxIterations {
		// The lap is abandoned for a fresh regeneration round — spend is
		// recorded, but no completion is counted for a reduce that parks
		// rather than terminates (IN-02).
		emitMetrics(false)
		return r.triggerFilterRegeneration(ctx, task, project, obj, loopStatus, siblings, decisions, rung, iteration+1)
	}
	// F-70: the exhaust branch checkpoints too — an interruption between the
	// settled marker and the seam escalation replays the recorded exhaustion,
	// never a guessed branch and never a permanent hold.
	exhaustDecision := filterRegenDecision{
		SettleKey: fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt),
		Kind:      filterRegenDecisionExhaust,
		Rung:      rung,
	}
	if pErr := r.persistFilterRegenDecision(ctx, task, exhaustDecision); pErr != nil {
		return taskGateResult{}, fmt.Errorf("routeFilterZeroClear: persist exhaust decision: %w", pErr)
	}
	emitMetrics(true)
	return r.exhaustFilterZeroClear(ctx, task, project, obj, conditions, phasePtr, loopStatus, siblings, rung, policy)
}

// filterRegenDecisionAnnotation is the F-70 bounded zero-clear decision
// checkpoint: ONE durable record per settled attempt of WHICH branch the
// routed zero-clear took (a regeneration round, or exhaustion), written on
// the reduce CR BEFORE any downstream seam/hosting-chain/seed/park write.
// Recovery after an interruption replays the recorded decision idempotently
// instead of re-deriving from a seam iteration the crashed lap may already
// have advanced (which would silently exhaust the bounded lap) — and never
// holds a checkpointed round forever.
const filterRegenDecisionAnnotation = "tideproject.k8s/filter-regen-decision"
const maxFilterRegenDecisionBytes = 4096

const (
	filterRegenDecisionRegenerate = "regenerate"
	filterRegenDecisionExhaust    = "exhaust"
)

type filterRegenDecision struct {
	SettleKey string `json:"settleKey"`
	Kind      string `json:"kind"`
	Round     string `json:"round,omitempty"`
	Iteration int32  `json:"iteration,omitempty"`
	Rung      string `json:"rung"`
}

// readFilterRegenDecision parses the reduce CR's recorded zero-clear
// decision. Absent is nil (no decision was ever durable); a recorded
// decision that does not match the settled attempt, or an unparseable one,
// fails closed — never a guessed branch.
func readFilterRegenDecision(task *tideprojectv1alpha3.Task, settleKey string) (*filterRegenDecision, error) {
	raw := task.Annotations[filterRegenDecisionAnnotation]
	if raw == "" {
		return nil, nil
	}
	if len(raw) > maxFilterRegenDecisionBytes {
		return nil, fmt.Errorf("filter regeneration decision exceeds metadata limit")
	}
	var decision filterRegenDecision
	if err := json.Unmarshal([]byte(raw), &decision); err != nil {
		return nil, fmt.Errorf("filter regeneration decision unparseable: %w", err)
	}
	if decision.SettleKey != settleKey || decision.Rung == "" ||
		(decision.Kind != filterRegenDecisionRegenerate && decision.Kind != filterRegenDecisionExhaust) ||
		(decision.Kind == filterRegenDecisionRegenerate && (decision.Round == "" || decision.Iteration < 1)) {
		return nil, fmt.Errorf("filter regeneration decision does not match the settled attempt; reconciliation required")
	}
	return &decision, nil
}

// persistFilterRegenDecision durably records the routed zero-clear decision
// on the reduce CR — freshly read, identity-fenced against the settled
// attempt, optimistically locked (the pinTournamentCohort checkpoint idiom).
// A conflicting existing record fails closed; an identical one is a no-op.
func (r *TaskReconciler) persistFilterRegenDecision(ctx context.Context, task *tideprojectv1alpha3.Task, decision filterRegenDecision) error {
	encoded, err := json.Marshal(decision)
	if err != nil {
		return err
	}
	reader := completionAPIReader(r.Deps.CompletionReader, r.Client)
	fresh := &tideprojectv1alpha3.Task{}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), fresh); err != nil {
		return err
	}
	if fresh.UID == "" || fresh.UID != task.UID || fresh.Status.TidepoolWinnerSettledUID != decision.SettleKey {
		return fmt.Errorf("filter regeneration source identity changed")
	}
	if existing := fresh.Annotations[filterRegenDecisionAnnotation]; existing != "" {
		if existing != string(encoded) {
			return fmt.Errorf("conflicting filter regeneration decision already recorded; reconciliation required")
		}
		task.ObjectMeta = fresh.ObjectMeta
		return nil
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if fresh.Annotations == nil {
		fresh.Annotations = map[string]string{}
	}
	fresh.Annotations[filterRegenDecisionAnnotation] = string(encoded)
	if err := r.Patch(ctx, fresh, patch); err != nil {
		return err
	}
	task.ObjectMeta = fresh.ObjectMeta
	return nil
}

// triggerFilterRegeneration fires the Phase 59 D-07 bounded re-generation
// lap: a FRESH N-candidate round for the SAME rung/seam, reusing 59-07's
// hosting-chain synthesizer (ensureRungHostingChain, hosting_chain.go,
// UNMODIFIED) under a NEW deterministic name so it can never collide with
// the exhausted round's own seed Task (the reduce CR THIS reconcile is
// completing — 59-07's seed Task doubles as its group's reduce CR).
// Carries the prior round's losing candidates' findings as feedback
// evidence via TaskSpec.SharedContext — the EXISTING wave-scoped
// context-string channel (task_types.go's SharedContext doc) every
// sibling's own dispatch already reads into EnvelopeIn.SharedContext,
// rather than inventing a new CRD field.
//
// F-70: the regeneration decision is durable on the reduce CR BEFORE the
// seam iteration advances — an interruption anywhere downstream replays the
// SAME recorded round (driveFilterRegeneration is idempotent throughout)
// with exactly one iteration spent.
func (r *TaskReconciler) triggerFilterRegeneration(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	project *tideprojectv1alpha3.Project,
	seamObj client.Object,
	loopStatus *tideprojectv1alpha3.LoopStatus,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	rung string,
	nextIteration int32,
) (taskGateResult, error) {
	decision := filterRegenDecision{
		SettleKey: fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt),
		Kind:      filterRegenDecisionRegenerate,
		Round:     fmt.Sprintf("%s-regen%d", generateFilterRoundName(rung, seamObj), nextIteration),
		Iteration: nextIteration,
		Rung:      rung,
	}
	if pErr := r.persistFilterRegenDecision(ctx, task, decision); pErr != nil {
		return taskGateResult{}, fmt.Errorf("triggerFilterRegeneration: persist decision checkpoint: %w", pErr)
	}
	return r.driveFilterRegeneration(ctx, task, project, seamObj, loopStatus, siblings, decisions, decision)
}

// driveFilterRegeneration executes (or replays) a recorded regeneration
// decision. Every step is idempotent: the seam iteration advances only if
// still behind the recorded lap, the hosting chain and seed create are
// AlreadyExists-safe, and the park re-stamps the same condition.
func (r *TaskReconciler) driveFilterRegeneration(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	project *tideprojectv1alpha3.Project,
	seamObj client.Object,
	loopStatus *tideprojectv1alpha3.LoopStatus,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	decision filterRegenDecision,
) (taskGateResult, error) {
	rung := decision.Rung
	if loopStatus.Iteration < decision.Iteration {
		base, ok := seamObj.DeepCopyObject().(client.Object)
		if !ok {
			return taskGateResult{}, fmt.Errorf("driveFilterRegeneration: %T does not implement client.Object", seamObj)
		}
		// D-07: the loop continues — ExitReason stays empty (mirrors
		// dispatchPlanRepair's applyPlanLoopStatus(plan, out, "") + Iteration++
		// shape, plan_controller.go:2025-2026), never stamped as converged.
		loopStatus.Iteration = decision.Iteration
		loopStatus.ExitReason = ""
		if pErr := r.Status().Patch(ctx, seamObj, client.MergeFrom(base)); pErr != nil {
			return taskGateResult{}, fmt.Errorf("driveFilterRegeneration: patch seam iteration: %w", pErr)
		}
	}

	roundName := decision.Round
	planRef, hErr := ensureRungHostingChain(ctx, r.Client, r.Scheme, rung, seamObj, project.GetName(), string(project.GetUID()), roundName)
	if hErr != nil {
		return taskGateResult{}, fmt.Errorf("driveFilterRegeneration: ensure hosting chain: %w", hErr)
	}

	n := int32(len(siblings))
	if task.Spec.Tidepool != nil && task.Spec.Tidepool.N > 0 {
		n = task.Spec.Tidepool.N
	}
	if n < 1 {
		n = 1
	}

	seed := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: roundName, Namespace: seamObj.GetNamespace()},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{roundName},
			DeclaredOutputPaths: []string{roundName},
			PromptPath:          fmt.Sprintf("generate-filter/%s/prompt.md", roundName),
			// Phase 59 Plan 13: a regen round re-derives its own prompt
			// IDENTICALLY — the SAME rungSeamGenerateFilterPrompt read
			// against the SAME seam object every time this fires, never a
			// cached/staged copy — prefixed onto the SAME
			// filterRegenerationFeedback the pre-existing zero-clear path
			// already carries, so ExpandTidepool's write site (materialize.go)
			// has real content for both the original instruction and what
			// went wrong last round.
			SharedContext: buildRegenerationSharedContext(seamObj, siblings, decisions),
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:    n,
				Rung: rung,
				Reduce: &tideprojectv1alpha3.ReduceSpec{
					Strategy:   reduceStrategyFilter,
					MinSuccess: 1,
				},
			},
		},
	}
	owner.StampProjectLabel(seed, project.GetName())
	owner.StampProjectUIDLabel(seed, string(project.GetUID()))
	if oErr := owner.EnsureOwnerRef(seed, seamObj, r.Scheme); oErr != nil {
		return taskGateResult{}, fmt.Errorf("driveFilterRegeneration: ensure owner ref on seed task %q: %w", roundName, oErr)
	}
	if cErr := r.Create(ctx, seed); cErr != nil {
		if !apierrors.IsAlreadyExists(cErr) {
			return taskGateResult{}, fmt.Errorf("driveFilterRegeneration: create seed task %q: %w", roundName, cErr)
		}
		// AlreadyExists: idempotent success (a concurrent reconcile won the
		// race, or this is a recovery replay of the recorded round).
	}

	// The exhausted round's own reservation slot is done (its budget already
	// rolled up by the caller) — release it now; the regenerated round takes
	// its OWN fresh reservation when its siblings dispatch through the
	// existing ensureTidepoolGroupReservation chokepoint.
	r.Deps.Reservations.Release(string(task.UID))

	return r.parkTidepoolFilterRegenerating(ctx, task, roundName)
}

// recoverFilterZeroClearDecision resumes an interrupted zero-clear routing
// for an already-settled rung round (F-70). A recorded decision replays
// idempotently (regenerate → driveFilterRegeneration; exhaust →
// exhaustFilterZeroClear). With no recorded decision: an unadvanced seam
// proves nothing downstream ever ran, so the routing derives fresh; an
// advanced seam adopts a demonstrably-existing "-regen<iteration>" round or
// — when an interrupted legacy regeneration and an interrupted exhaustion
// are indistinguishable — holds closed rather than guessing.
func (r *TaskReconciler) recoverFilterZeroClearDecision(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	project *tideprojectv1alpha3.Project,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	usage pkgdispatch.Usage,
	settleKey string,
) (taskGateResult, error) {
	decision, dErr := readFilterRegenDecision(task, settleKey)
	if dErr != nil {
		return taskGateResult{}, fmt.Errorf("recoverFilterZeroClearDecision: %w", dErr)
	}
	rung := siblings[0].Spec.Rung
	_, _, parentObj, _, rErr := r.resolveRungWinnerParent(ctx, &siblings[0], project)
	if rErr != nil {
		return taskGateResult{}, fmt.Errorf("recoverFilterZeroClearDecision: resolve seam: %w", rErr)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return taskGateResult{}, fmt.Errorf("recoverFilterZeroClearDecision: resolved seam for rung %q is not a client.Object", rung)
	}
	conditions, phasePtr, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return taskGateResult{}, fmt.Errorf("recoverFilterZeroClearDecision: rung %q has no seam LoopStatus shape", rung)
	}

	if decision == nil {
		if loopStatus.Iteration == 0 {
			// Nothing was ever decided or advanced (the interruption fell
			// between the settled marker and the decision checkpoint) —
			// deriving fresh is safe and checkpoints this time.
			return r.routeFilterZeroClear(ctx, task, project, siblings, decisions, usage)
		}
		adopted, aErr := r.adoptLegacyFilterRegenRound(ctx, task, obj, loopStatus, rung, settleKey)
		if aErr != nil {
			return taskGateResult{}, fmt.Errorf("recoverFilterZeroClearDecision: %w", aErr)
		}
		if adopted == nil {
			return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
		}
		decision = adopted
	}

	if decision.Kind == filterRegenDecisionRegenerate {
		return r.driveFilterRegeneration(ctx, task, project, obj, loopStatus, siblings, decisions, *decision)
	}
	policy := ResolveLoopPolicy(project, nil, nil, rung, r.Deps.VerifyDefaults)
	return r.exhaustFilterZeroClear(ctx, task, project, obj, conditions, phasePtr, loopStatus, siblings, rung, policy)
}

// adoptLegacyFilterRegenRound reconstructs a pre-checkpoint regeneration
// decision when its round DEMONSTRABLY exists: the exact
// "-regen<iteration>" seed owned by this seam is unambiguous evidence the
// legacy lap took the regeneration branch. The exhausted second round's own
// reduce CR is ITSELF named "-regen<iteration>" — never adoptable as its
// own next round. Anything less than exact-match evidence returns nil (the
// caller holds closed).
func (r *TaskReconciler) adoptLegacyFilterRegenRound(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	seamObj client.Object,
	loopStatus *tideprojectv1alpha3.LoopStatus,
	rung string,
	settleKey string,
) (*filterRegenDecision, error) {
	iteration := loopStatus.Iteration
	seedName := fmt.Sprintf("%s-regen%d", generateFilterRoundName(rung, seamObj), iteration)
	if seedName == task.GetName() {
		return nil, nil
	}
	reader := completionAPIReader(r.Deps.CompletionReader, r.Client)
	seed := &tideprojectv1alpha3.Task{}
	if err := reader.Get(ctx, client.ObjectKey{Namespace: task.GetNamespace(), Name: seedName}, seed); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		}
		return nil, err
	}
	ref := metav1.GetControllerOf(seed)
	if ref == nil || ref.UID != seamObj.GetUID() || seed.Spec.Tidepool == nil || seed.Spec.Tidepool.Rung != rung ||
		seed.Spec.Tidepool.Reduce == nil || seed.Spec.Tidepool.Reduce.Strategy != reduceStrategyFilter {
		return nil, nil
	}
	decision := filterRegenDecision{
		SettleKey: settleKey,
		Kind:      filterRegenDecisionRegenerate,
		Round:     seedName,
		Iteration: iteration,
		Rung:      rung,
	}
	if err := r.persistFilterRegenDecision(ctx, task, decision); err != nil {
		return nil, err
	}
	return &decision, nil
}

// exhaustFilterZeroClear routes a zero-floor-clearing round whose rung has
// no iterations remaining (phase/milestone/project's hardcoded
// maxIterations:0 clamp, or the plan seam's own bounded lap already spent)
// through the EXISTING onExhaustion terminal — level_verify.go's
// exhaustVerifyLoop, the SAME requireApproval-park/escalate differentiation
// every other verification loop's exhaustion uses (D-07). Never APPROVED,
// never a silent single-planner fallback (T-59-08-01).
func (r *TaskReconciler) exhaustFilterZeroClear(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	project *tideprojectv1alpha3.Project,
	seamObj client.Object,
	conditions *[]metav1.Condition,
	phasePtr *string,
	loopStatus *tideprojectv1alpha3.LoopStatus,
	siblings []tideprojectv1alpha3.Task,
	rung string,
	policy tideprojectv1alpha3.LoopPolicy,
) (taskGateResult, error) {
	message := fmt.Sprintf(
		"generate-and-filter round at rung %q produced zero floor-clearing candidates (0 of %d); loop policy exhausted (maxIterations=%d)",
		rung, len(siblings), policy.MaxIterations,
	)
	return r.escalateFilterSeamExhausted(ctx, task, project, seamObj, conditions, phasePtr, loopStatus, siblings, rung, policy, message)
}

// exhaustFilterHardFail routes a HARD-FAILED generate-and-filter round
// (regen OR original — 0/N siblings succeeded, none ever reached a
// floor-clearer verdict at all: an infra failure, a missing prompt, or a
// budget kill before dispatch) through the SAME seam onExhaustion
// escalation exhaustFilterZeroClear uses (Phase 59 Plan 13,
// RESULT.md "Root cause #2"). Unlike a zero-clear round — which has real
// landed verdicts to feed back as regeneration evidence and may have
// iterations remaining — a hard-fail has NOTHING to regenerate from, so it
// ALWAYS routes straight to onExhaustion, consuming no further bounded lap
// regardless of how many iterations the policy would otherwise allow.
//
// Mirrors routeFilterZeroClear's own seam resolution exactly: a
// Rung=="" sibling set (the D-A4 ordinary executor path, which has no seam
// CRD at all) falls back to the pre-existing bare failTidepoolGroup,
// unchanged — this belt-and-braces check is defensive, since the caller
// (checkTidepoolReduceReadiness) already gates on task.Spec.Tidepool.Rung
// != "" before ever invoking this function.
func (r *TaskReconciler) exhaustFilterHardFail(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task) (taskGateResult, error) {
	rung := ""
	if len(siblings) > 0 {
		rung = siblings[0].Spec.Rung
	}
	if rung == "" {
		if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
			return taskGateResult{}, fErr
		}
		return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
	}

	_, _, parentObj, _, rErr := r.resolveRungWinnerParent(ctx, &siblings[0], project)
	if rErr != nil {
		return taskGateResult{}, fmt.Errorf("exhaustFilterHardFail: resolve seam: %w", rErr)
	}
	obj, ok := parentObj.(client.Object)
	if !ok {
		return taskGateResult{}, fmt.Errorf("exhaustFilterHardFail: resolved seam for rung %q is not a client.Object", rung)
	}
	conditions, phasePtr, loopStatus, ok := rungSeamPointers(obj)
	if !ok || loopStatus == nil {
		return taskGateResult{}, fmt.Errorf("exhaustFilterHardFail: rung %q has no seam LoopStatus shape", rung)
	}

	policy := ResolveLoopPolicy(project, nil, nil, rung, r.Deps.VerifyDefaults)
	message := fmt.Sprintf(
		"generate-and-filter round at rung %q hard-failed (0 of %d succeeded — an infra failure, a missing prompt, or a budget kill before any verdict landed); no findings to regenerate from, routing straight to onExhaustion",
		rung, len(siblings),
	)
	return r.escalateFilterSeamExhausted(ctx, task, project, obj, conditions, phasePtr, loopStatus, siblings, rung, policy, message)
}

// escalateFilterSeamExhausted is the shared D-07 escalation body both
// exhaustFilterZeroClear (zero floor-clearers, iterations exhausted) and
// exhaustFilterHardFail (a hard-failed round, nothing to regenerate from)
// route through: the seam's own onExhaustion terminal — level_verify.go's
// exhaustVerifyLoop, the SAME requireApproval-park/escalate differentiation
// every other verification loop's exhaustion uses (D-07) — followed by the
// reduce CR's own terminal. Never APPROVED, never a silent single-planner
// fallback (T-59-08-01 / T-59-13-01).
//
// The reduce terminal differentiates on the SAME policy leg (Phase 59 code
// review WR-05): the escalate/default leg keeps the pre-59-08
// below-minSuccess Failed shape ("this round produced no usable candidate
// and will not retry"), but the requireApproval leg PARKS the reduce
// (parkTidepoolFilterAwaitingSeamApproval) — a Failed reduce carries
// LabelTidepoolRole="reduce", exempt from failure_halt.go's sibling
// tolerance, so it would raise a project-wide conservative-profile
// FailureHalt that freezes the very approval-driven recovery the seam's
// AwaitingApproval park exists to enable. The park's own
// ConditionWaveOrLevelPaused marker doubles as the re-entry guard: a later
// reconcile of the dormant parked reduce (checkTidepoolReduceReadiness's
// groupFailed branch re-fires on every reconcile of a non-terminal reduce)
// short-circuits here rather than re-parking a seam the operator has
// already resumed.
func (r *TaskReconciler) escalateFilterSeamExhausted(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	project *tideprojectv1alpha3.Project,
	seamObj client.Object,
	conditions *[]metav1.Condition,
	phasePtr *string,
	loopStatus *tideprojectv1alpha3.LoopStatus,
	siblings []tideprojectv1alpha3.Task,
	rung string,
	policy tideprojectv1alpha3.LoopPolicy,
	message string,
) (taskGateResult, error) {
	if policy.EscalationPolicy == tideprojectv1alpha3.EscalationRequireApproval &&
		meta.IsStatusConditionTrue(task.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused) {
		// Re-entry after the park below already fired: the seam was parked
		// AwaitingApproval once and the operator may since have resumed it —
		// never re-escalate (WR-05 re-entry guard).
		return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
	}

	result, err := exhaustVerifyLoop(ctx, r.Client, project, seamObj, conditions, phasePtr, rung, policy, time.Now(), message)
	if err != nil {
		return taskGateResult{}, fmt.Errorf("escalateFilterSeamExhausted: %w", err)
	}

	// exhaustVerifyLoop already captured its OWN patch base via
	// DeepCopyObject() before the call above — the LoopStatus stamp below
	// MUST land in a separate patch or it is silently dropped (mirrors
	// exhaustLevelVerify's own documented two-step shape, level_verify.go).
	base, ok := seamObj.DeepCopyObject().(client.Object)
	if !ok {
		return taskGateResult{}, fmt.Errorf("escalateFilterSeamExhausted: %T does not implement client.Object", seamObj)
	}
	loopStatus.ExitReason = tideprojectv1alpha3.ExitEscalated
	if pErr := r.Status().Patch(ctx, seamObj, client.MergeFrom(base)); pErr != nil {
		return taskGateResult{}, fmt.Errorf("escalateFilterSeamExhausted: patch seam LoopStatus: %w", pErr)
	}

	if policy.EscalationPolicy == tideprojectv1alpha3.EscalationRequireApproval {
		return r.parkTidepoolFilterAwaitingSeamApproval(ctx, task, rung, siblings)
	}

	// The reduce CR's own terminal: exhaustion is final here (no further lap
	// possible), so the pre-59-08 below-minSuccess Failed shape is still the
	// correct, existing vocabulary for "this round produced no usable
	// candidate and will not retry."
	if fErr := r.failTidepoolGroup(ctx, task, siblings); fErr != nil {
		return taskGateResult{}, fErr
	}
	return taskGateResult{shouldHalt: true, result: result}, nil
}

// parkTidepoolFilterAwaitingSeamApproval parks the exhausted round's reduce
// CR Pending on the requireApproval onExhaustion leg (Phase 59 code review
// WR-05) — the seam itself is what exhaustVerifyLoop parked at
// AwaitingApproval; the human resumes the SEAM via the existing `tide
// approve` machinery, and this reduce CR stays a dormant, non-halting record
// of the exhausted round (mirrors parkTidepoolFilterRegenerating's exact
// park shape — that leg's reduce is likewise superseded rather than failed).
// The ConditionWaveOrLevelPaused/ReasonVerifyExhausted marker is
// load-bearing: escalateFilterSeamExhausted's re-entry guard reads it to
// avoid re-parking a resumed seam.
//
// Phase 61 61-18 WR-01: releases the round's per-candidate verifier slots
// (the SAME releaseRoundVerifierSlots helper failTidepoolGroup calls on the
// escalate leg) in addition to the reduce's own "+1" slot — the round is
// over on THIS leg too (the human resumes the SEAM, never this reduce CR),
// the panel/verifiers never dispatched, so nothing else will ever settle
// those keys. Pre-fix this leg reached ONLY the bare reduce-slot release,
// leaking every "-filter-seat<i>" (or "-filter") key for the manager's
// lifetime — the same leak class failTidepoolGroup was already guarded
// against on the OTHER policy leg. Releasing an absent key is a documented
// no-op, so this overlaps safely with failTidepoolGroup's own release on
// the escalate leg.
func (r *TaskReconciler) parkTidepoolFilterAwaitingSeamApproval(ctx context.Context, task *tideprojectv1alpha3.Task, rung string, siblings []tideprojectv1alpha3.Task) (taskGateResult, error) {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionWaveOrLevelPaused,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonVerifyExhausted,
		Message:            fmt.Sprintf("tidepool %s: round exhausted; the %q seam is parked AwaitingApproval (onExhaustion=requireApproval) — reduce parks rather than failing, so no project-wide FailureHalt blocks the approval-driven recovery", task.Name, rung),
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return taskGateResult{}, fmt.Errorf("parkTidepoolFilterAwaitingSeamApproval: patch reduce pending: %w", err)
	}
	r.Deps.Reservations.Release(string(task.UID))
	r.releaseRoundVerifierSlots(task, siblings)
	return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil
}

// filterRegenerationFeedback builds a deterministic feedback payload from
// every terminal sibling's landed filter-verifier decision (Phase 59 D-07
// "carrying the losing candidates' findings as feedback evidence"), carried
// on the regenerated round's seed Task via SharedContext rather than
// inventing a new CRD field. Mirrors 59-05's SeamSpec / 59-07's placeholder
// PromptPath precedent: deterministic content naming what happened, not an
// LLM-authored summary — real feedback-prompt rendering for a rung
// sibling's live dispatch is a later layer's concern (a documented gap, not
// a silent stub — mirrors both prior plans' own documented placeholders).
func filterRegenerationFeedback(siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) string {
	var b strings.Builder
	b.WriteString("generate-and-filter regeneration: the prior round's candidates did not clear the floor:\n")
	for i := range siblings {
		s := &siblings[i]
		d, ok := decisions[s.Name]
		if !ok {
			continue
		}
		fmt.Fprintf(&b, "- candidate %s: verdict=%s findings=%d summary=%q\n", s.Name, d.Verdict, len(d.Findings), d.Summary)
	}
	return b.String()
}

// buildRegenerationSharedContext prefixes a regen round's own re-derived
// inline prompt (rungSeamGenerateFilterPrompt, Phase 59 Plan 13) onto the
// pre-existing filterRegenerationFeedback payload — so the regen seed's
// SharedContext (ExpandTidepool's write-site content, materialize.go)
// carries BOTH the original candidate instruction and what went wrong last
// round. A rung with no GenerateFilterRequest.Prompt (e.g. a chart-default-
// only round, or "project" — which carries no request at all) contributes
// no prefix — the feedback-only shape every pre-59-13 test already asserts
// via strings.Contains stays byte-identical in that case.
func buildRegenerationSharedContext(seamObj client.Object, siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) string {
	feedback := filterRegenerationFeedback(siblings, decisions)
	prompt := rungSeamGenerateFilterPrompt(seamObj)
	if prompt == "" {
		return feedback
	}
	return prompt + "\n\n" + feedback
}

// parkTidepoolFilterRegenerating parks the exhausted round's reduce CR
// Pending — its own group failed to clear the floor, but a FRESH,
// independently-tracked regeneration round (roundName) has already been
// triggered, so this reduce CR must NOT stamp itself Failed (that would
// raise a conservative-profile FailureHalt that would immediately block the
// regeneration round's own dispatch) and must NOT stamp itself Succeeded (a
// false success — this round itself produced nothing usable). Mirrors
// parkTidepoolReduceCarryPending's exact shape.
func (r *TaskReconciler) parkTidepoolFilterRegenerating(ctx context.Context, task *tideprojectv1alpha3.Task, roundName string) (taskGateResult, error) {
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReconciling,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message:            fmt.Sprintf("tidepool %s: zero floor-clearers; a bounded re-generation round %q triggered (Phase 59 D-07)", task.Name, roundName),
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return taskGateResult{}, fmt.Errorf("parkTidepoolFilterRegenerating: patch reduce pending: %w", err)
	}
	return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil
}
