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
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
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
// phase (Succeeded or Failed) — used only for the D-15 log-line vocabulary;
// computeTidepoolReadiness recomputes its own terminal/succeeded counts
// independently so the two never share mutable state.
func tidepoolTerminalCount(siblings []tideprojectv1alpha3.Task) int {
	n := 0
	for i := range siblings {
		switch siblings[i].Status.Phase {
		case tideprojectv1alpha3.LevelPhaseSucceeded, tideprojectv1alpha3.LevelPhaseFailed:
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
// D-08's edge class: ALL siblings terminal (Succeeded or Failed) AND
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
		if sErr := r.succeedTidepoolQuorum(ctx, task, siblings); sErr != nil {
			return taskGateResult{}, sErr
		}
		return taskGateResult{shouldHalt: true, result: ctrl.Result{}}, nil

	case reduceStrategyJudge:
		// Phase 56 Plan 07 D-04: dispatch the judge's LLM Job through the
		// SAME Job/envelope path an ordinary Task uses — no new dispatch
		// machinery (task_controller.go's dispatchTidepoolJudge).
		return r.dispatchTidepoolJudge(ctx, task, project, siblings)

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

// succeedTidepoolQuorum stamps the reduce CR Succeeded directly — D-04's
// deterministic execution class completes with NO Job/pod ever created.
// Stamps pickQuorumWinner's deterministic selection with LabelTidepoolWinner
// FIRST (Phase 56 Plan 07 D-07: the winner-only succeededTaskBranches filter
// applies uniformly to both reduce classes — without this stamp a quorum
// group's Succeeded siblings would ALL be excluded from the run branch,
// since none carry the label otherwise). Releases the reduce's own
// reservation slot (D-13 close-out): a quorum reduce reserved 0 at admission
// (56-05's ensureTidepoolGroupReservation), so this Release is a ledger
// no-op, but keeps every group member's close-out symmetric — siblings
// settle individually through their own existing task-completion path,
// untouched by this function.
func (r *TaskReconciler) succeedTidepoolQuorum(ctx context.Context, task *tideprojectv1alpha3.Task, siblings []tideprojectv1alpha3.Task) error {
	if winner := pickQuorumWinner(siblings); winner != nil {
		if wErr := stampTidepoolWinner(ctx, r.Client, winner); wErr != nil {
			return fmt.Errorf("succeedTidepoolQuorum: %w", wErr)
		}
	}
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
		return fmt.Errorf("succeedTidepoolQuorum: patch reduce succeeded: %w", err)
	}
	r.Deps.Reservations.Release(string(task.UID))
	return nil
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
	return nil
}
