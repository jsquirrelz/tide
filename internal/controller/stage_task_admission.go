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

package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *TaskReconciler) reconcileStageTaskAdmission(ctx context.Context, expected *tidev1.Task) (ctrl.Result, error) {
	ctx = withStageTaskProjectObservation(ctx)
	reader := r.Deps.CompletionReader
	if reader == nil {
		reader = r.Client
	} // Only for recording the unavailable observation.
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return ctrl.Result{}, err
	}
	if current.UID != expected.UID || !current.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, fmt.Errorf("task changed before Stage admission observation")
	}
	// A deterministic reducer has no paid execution. Never bypass
	// completion or accounting recovery for an existing receipt.
	if current.Spec.Tidepool != nil && current.Status.StageExecution == nil && current.Status.StageCheckExecution == nil {
		return r.observeStageTidepool(ctx, &current)
	}
	if handled, result, err := r.reconcileStageTaskCheckHistoryCleanup(ctx, &current); handled {
		return result, err
	}
	if handled, result, err := r.reconcileExpiredUnstartedStageTaskCheck(ctx, &current); handled {
		return result, errors.Join(err, r.recordStageTaskCheckCondition(ctx, &current, err))
	}
	if handled, result, err := r.reconcileStageTaskDispatch(ctx, &current); handled {
		// A declared hold returns as itself; the reconcile exit polls it and a
		// failed condition write joined to it stays an error.
		return result, errors.Join(prerequisiteOutcome(err), r.recordStageTaskDispatchCondition(ctx, &current, err))
	}
	if handled, result, err := r.reconcileStageTaskCompletion(ctx, &current); handled {
		if r.StageTaskDispatchEnabled {
			return result, errors.Join(err, r.recordStageTaskDispatchCondition(ctx, &current, err))
		}
		return result, err
	}
	if handled, result, err := r.reconcileStageTaskCheckDispatch(ctx, &current); handled {
		return result, errors.Join(prerequisiteOutcome(err), r.recordStageTaskCheckCondition(ctx, &current, err))
	}
	if handled, result, err := r.reconcileStageTaskCheckCompletion(ctx, &current); handled {
		return result, errors.Join(err, r.recordStageTaskCheckCondition(ctx, &current, err))
	}
	if handled, result, err := r.reconcileStageTaskRepair(ctx, &current); handled {
		if errors.Is(err, stageadmission.ErrRepairEvidence) || errors.Is(err, stageadmission.ErrRepairStalled) {
			return result, r.recordStageTaskCheckCondition(ctx, &current, err)
		}
		return result, errors.Join(prerequisiteOutcome(err), r.recordStageTaskDispatchCondition(ctx, &current, err))
	}
	if e := stageadmission.CurrentTaskCheck(&current); checkTransportProof(&current) || e != nil && e.State == stageExecutionFailed && e.Settled && e.Output != nil {
		result, err := r.reconcileStageTaskCheckFailure(ctx, &current)
		if err != nil {
			return result, errors.Join(err, r.recordStageTaskCheckCondition(ctx, &current, err))
		}
		return result, nil
	}
	if handled, result, err := r.reconcileStageTaskAcceptance(ctx, &current); handled {
		if err != nil {
			return result, errors.Join(err, r.recordStageTaskCheckCondition(ctx, &current, err))
		}
		return result, nil
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, r.observeStageTaskAdmission(ctx, &current, "", "")
}

// A settled, authenticated check supersedes transient status write errors.
// Releasing a halt never converts its verdict into acceptance.
// unstated is what the check found the work to have guessed, if that ended it.
func (r *TaskReconciler) observeStageTaskAdmission(ctx context.Context, current *tidev1.Task, verdict dispatch.Verdict, unstated string) error {
	before := current.DeepCopy()
	condition := metav1.Condition{Type: "ContainingAdmissionReady", Status: metav1.ConditionFalse, Reason: "ContainingAdmissionUnverified", ObservedGeneration: current.Generation}
	if err := r.verifyStageTaskAdmission(ctx, current); err != nil {
		condition.Message = err.Error()
	} else {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "ContainingAdmissionVerified"
		condition.Message = "Containing revisions and the complete Task batch match their pinned content and UID seals"
	}
	meta.SetStatusCondition(&current.Status.Conditions, condition)
	meta.SetStatusCondition(&current.Status.Conditions, r.stageTaskApprovalCondition(ctx, current))
	meta.SetStatusCondition(&current.Status.Conditions, r.stageTaskCapacityCondition(ctx, current))
	meta.SetStatusCondition(&current.Status.Conditions, r.stageTaskHoldsCondition(ctx, current))
	ready := metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "StageRuntimeUnavailable", Message: "Stage Task dispatch is disabled in this manager pending runtime qualification", ObservedGeneration: current.Generation}
	if current.Status.StageExecution != nil {
		ready.Reason, ready.Message = "TaskAcceptancePending", "Executor dispatch and exit status do not establish accepted Task work"
		if reason, message := r.stageTaskExecutorStopped(ctx, current); reason != "" {
			ready.Reason, ready.Message = reason, message
		} else if reason, message := stageTaskCheckStopped(current); reason != "" {
			ready.Reason, ready.Message = reason, message
		} else if !r.StageTaskDispatchEnabled && stageTaskAwaitsDispatch(current) {
			ready.Reason, ready.Message = "StageDispatchDisabled", "Retained Task work is waiting. New Stage Job dispatch is disabled in this manager"
		}
	}
	if verdict != "" {
		markStageTaskCheckObserved(current, verdict)
		if verdict == dispatch.VerdictRepairable {
			ready.Reason, ready.Message = taskCheckRepairable, fmt.Sprintf("Check %s asks for changes to executor attempt %d, and no further attempt started. %s", current.Status.StageCheckExecution.ID, current.Status.StageExecution.Attempt, stageTaskReplacement(current.Status.StageCheckExecution.Parent))
			if unstated != "" {
				ready.Message = fmt.Sprintf("Check %s: %s No further attempt starts: it could only guess again. State the value in the plan. %s", current.Status.StageCheckExecution.ID, failureText(unstated), stageTaskReplacement(current.Status.StageCheckExecution.Parent))
			}
		} else if halt := meta.FindStatusCondition(current.Status.Conditions, tidev1.ConditionVerifyHalt); halt != nil && halt.Status == metav1.ConditionFalse && halt.Reason == stageadmission.VerificationResolved && halt.ObservedGeneration == current.Generation {
			ready.Reason, ready.Message = halt.Reason, halt.Message
		}
	}
	ready, race := r.stageTaskReadyObservation(ctx, current, ready)
	meta.SetStatusCondition(&current.Status.Conditions, ready)
	if reflect.DeepEqual(before.Status, current.Status) {
		return race
	}
	return errors.Join(r.Status().Patch(ctx, current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})), race)
}

const (
	taskCheckRepairable = stageadmission.TaskCheckRepairableReason
	taskCheckUnknown    = stageadmission.TaskCheckUnknownReason
)

// stoppedTaskCheck returns the published explanation of a check that ended
// without acceptance and that nothing in this revision will repeat.
func stoppedTaskCheck(task *tidev1.Task) string {
	ready := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	if ready == nil || ready.ObservedGeneration != task.Generation || ready.Reason != taskCheckRepairable && ready.Reason != taskCheckUnknown {
		return ""
	}
	return ready.Message
}

// Once a revision starts no further attempt, only a reviewed replacement of the
// containing Stage can supersede the last one.
func stageTaskReplacement(parent tidev1.TaskStageRef) string {
	return fmt.Sprintf("Review the retained evidence, then replace revision %d with tide rescope stage/%s", parent.Revision, parent.Name)
}

// Settled work without a completed result can never be accepted. When no repair
// follows it, name the attempt and the reviewed replacement that recovers it
// instead of reporting acceptance as pending.
func (r *TaskReconciler) stageTaskExecutorStopped(ctx context.Context, task *tidev1.Task) (reason, message string) {
	e := task.Status.StageExecution
	if !e.Settled {
		return "", ""
	}
	recovery := stageTaskReplacement(e.Parent)
	switch e.State {
	case stageExecutionFailed:
		outcome, why, kept := r.stageTaskExecutorFailure(ctx, task)
		return stageadmission.TaskExecutorFailedReason, fmt.Sprintf("Executor %s attempt %d failed %s, and no further attempt started%s. %s%s", e.ID, e.Attempt, outcome, why, kept, recovery)
	case stageExecutionUnknown:
		if e.ActivationExpired && !meta.IsStatusConditionTrue(task.Status.Conditions, taskActivationUncertain) {
			return stageadmission.TaskExecutorUnknownReason, fmt.Sprintf("Dispatch %d expired before activation. No work is accepted. %s", e.Attempt, recovery)
		}
		return stageadmission.TaskExecutorUnknownReason, fmt.Sprintf("Executor %s stopped without a result with accounting retained. %s", e.ID, recovery)
	}
	return "", ""
}

// stageTaskExecutorFailure explains a failed attempt that nothing follows: how it
// ended, what stands against another attempt, and where its unfinished work is.
func (r *TaskReconciler) stageTaskExecutorFailure(ctx context.Context, task *tidev1.Task) (outcome, why, kept string) {
	e, outcome := task.Status.StageExecution, "without a readable result"
	if e.Output == nil || task.Spec.ProjectRef == nil {
		return outcome, "", ""
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return outcome, "", ""
	}
	out, err := stageadmission.ReadTaskOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return outcome, "", ""
	}
	outcome = "with " + string(out.TerminalReason)
	if cause := failureText(out.Reason); cause != "" {
		outcome += ": " + cause
	}
	var progress *stageadmission.TaskProgress
	if input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task); err == nil {
		if progress, err = stageadmission.ReadTaskProgress(ctx, repo, input, e); err == nil && progress != nil {
			kept = fmt.Sprintf("Its unfinished work is kept as commit %s, which changes %d files and which no check has seen. ", progress.Commit, progress.Files)
		}
	}
	if project, err := r.observedStageTaskProject(ctx, task); err == nil {
		if reason := stageadmission.NoFurtherTaskAttempt(out, progress, e.Attempt, stageadmission.TaskAttemptLimit(project)); reason != "" {
			why = ", because " + reason
		}
	}
	return outcome, why, kept
}

// An Unknown check has no result, and its attempt never redispatches, so the
// Task can never be accepted at this revision. Name the attempt and the
// reviewed replacement instead of reporting acceptance as pending.
func stageTaskCheckStopped(task *tidev1.Task) (reason, message string) {
	e := stageadmission.CurrentTaskCheck(task)
	if e == nil || !e.Settled || e.State != stageExecutionUnknown {
		return "", ""
	}
	return taskCheckUnknown, fmt.Sprintf("Check %s stopped without a result with accounting retained. %s", e.ID, stageTaskReplacement(e.Parent))
}

// stageTaskAwaitsDispatch reports that the latest execution is either settled
// successfully or was never started, so only new dispatch can advance the Task.
func stageTaskAwaitsDispatch(task *tidev1.Task) bool {
	if e := stageadmission.CurrentTaskCheck(task); e != nil {
		return e.DispatchStartedAt == nil || e.State == stageExecutionCompleted && e.Settled
	}
	e := task.Status.StageExecution
	return e != nil && (e.DispatchStartedAt == nil || e.State == stageExecutionCompleted && e.Settled)
}

// Missing acceptance, a declared execution hold and a cleanly recorded Project
// verification halt are expected admission holds: the condition records them and the Task polls, so
// error backoff never delays a later resume or deletion. Native evidence
// errors, identity changes, transport failures, failed halt writes and joined
// cleanup failures still use error recovery. Dependency watches may wake the
// Task before bounded polling.
// prerequisiteOutcome re-declares a prerequisite that is pending at this site
// as a wait. An absent or pending acceptance receipt only means "not yet" for a
// dependent; elsewhere it remains a failure.
func prerequisiteOutcome(err error) error {
	if _, ok := stageadmission.OutcomeOf(err); ok || !stageTaskPrerequisitePending(err) {
		return err
	}
	reason := "PrerequisitePending"
	for _, pending := range []struct {
		err    error
		reason string
	}{
		{stageadmission.ErrStageAcceptanceMissing, "StageAcceptanceMissing"},
		{stageadmission.ErrStageAcceptancePending, "StageAcceptancePending"},
		{stageadmission.ErrTaskAcceptanceMissing, "TaskAcceptanceMissing"},
		{stageadmission.ErrTaskAcceptancePending, "TaskAcceptancePending"},
	} {
		if errors.Is(err, pending.err) {
			reason = pending.reason
			break
		}
	}
	return stageadmission.Wait(reason, 30*time.Second, err)
}

func stageTaskPrerequisitePending(err error) bool {
	for err != nil {
		if err == errProjectVerificationHeld { //nolint:errorlint // only the clean halt sentinel; failed halt writes stay errors
			return true
		}
		if joined, ok := err.(interface{ Unwrap() []error }); ok {
			causes := joined.Unwrap()
			if len(causes) != 1 {
				return false
			}
			err = causes[0]
			continue
		}
		switch err {
		case stageadmission.ErrPrerequisiteRevisionChanged, stageadmission.ErrBlockedByCulledScope, stageadmission.ErrStageAcceptanceMissing, stageadmission.ErrTaskAcceptanceMissing,
			stageadmission.ErrStageAcceptancePending, stageadmission.ErrTaskAcceptancePending, stageadmission.ErrExecutionHeld:
			return true
		}
		err = errors.Unwrap(err)
	}
	return false
}

func (r *TaskReconciler) recordStageTaskDispatchCondition(ctx context.Context, expected *tidev1.Task, workErr error) error {
	reader := r.Deps.CompletionReader
	if reader == nil {
		reader = r.Client
	}
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.Generation != expected.Generation || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("task changed before dispatch observation")
	}
	before := current.DeepCopy()
	condition := metav1.Condition{Type: "StageDispatchReady", Status: metav1.ConditionFalse, Reason: "StageDispatchHeld", ObservedGeneration: current.Generation}
	if workErr != nil {
		condition.Message = workErr.Error()
		if errors.Is(workErr, stageadmission.ErrPrerequisiteRevisionChanged) {
			condition.Reason = stageadmission.ErrPrerequisiteRevisionChanged.Error()
		} else if errors.Is(workErr, stageadmission.ErrBlockedByCulledScope) {
			condition.Reason = stageadmission.ErrBlockedByCulledScope.Error()
		}
	} else {
		condition.Status, condition.Reason = metav1.ConditionTrue, "StageExecutionObserved"
		condition.Message = "Executor dispatch or completion was observed; integration and acceptance remain independent"
	}
	if e := current.Status.StageExecution; e != nil && e.State == stageExecutionRunning {
		observeTaskActivation(ctx, reader, &current, e.JobName, e.JobUID, &condition)
	}
	condition, preserved := preserveHeldConditionOnContention(current.Status.Conditions, condition, "StageReady", "TaskAcceptancePending", workErr)
	meta.SetStatusCondition(&current.Status.Conditions, retainOnObservationRace(current.Status.Conditions, condition, workErr))
	ready := metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, Reason: "TaskAcceptancePending", Message: "Executor dispatch and exit status do not establish accepted Task work", ObservedGeneration: current.Generation}
	if preserved {
		ready = *meta.FindStatusCondition(before.Status.Conditions, "StageReady")
	}
	ready, race := r.stageTaskReadyObservation(ctx, &current, ready)
	meta.SetStatusCondition(&current.Status.Conditions, ready)
	if workErr != nil {
		race = nil // The caller returns workErr, which already reconciles again.
	}
	if reflect.DeepEqual(before.Status, current.Status) {
		return race
	}
	return errors.Join(r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})), race)
}

// Contention is not a new work observation. Keep a meaningful held operation
// only behind fresh identity/generation fences and safe current FALSE readiness.
// This never grants admission or acceptance and never absorbs an independent error.
func preserveHeldConditionOnContention(conditions []metav1.Condition, held metav1.Condition, readyType, readyReason string, workErr error) (metav1.Condition, bool) {
	if workErr != stageadmission.ErrAdmissionLeaseBusy || held.Status != metav1.ConditionFalse { //nolint:errorlint // wrapped and joined failures remain independent observations
		return held, false
	}
	previous := meta.FindStatusCondition(conditions, held.Type)
	ready := meta.FindStatusCondition(conditions, readyType)
	if previous == nil || previous.Status != metav1.ConditionFalse || previous.Reason != held.Reason || previous.ObservedGeneration != held.ObservedGeneration || previous.Message == "" || previous.Message == stageadmission.ErrAdmissionLeaseBusy.Error() || ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != readyReason || ready.ObservedGeneration != held.ObservedGeneration || ready.Message == "" {
		return held, false
	}
	return *previous, true
}

func (r *TaskReconciler) stageTaskApprovalCondition(ctx context.Context, task *tidev1.Task) metav1.Condition {
	condition := metav1.Condition{Type: "ContainingApprovalReady", Status: metav1.ConditionFalse, Reason: "ContainingApprovalUnverified", ObservedGeneration: task.Generation}
	if r.Deps.CompletionReader == nil {
		condition.Message = "Stage Task approval observation requires an authoritative reader"
		return condition
	}
	if err := stageadmission.VerifyTaskRequiredApprovals(ctx, r.Deps.CompletionReader, task); err != nil {
		condition.Message = err.Error()
		return condition
	}
	condition.Status = metav1.ConditionTrue
	condition.Reason = "ContainingApprovalVerified"
	condition.Message = "All required containing revision approvals match current plans and effective policies"
	return condition
}

func (r *TaskReconciler) verifyStageTaskAdmission(ctx context.Context, task *tidev1.Task) error {
	if r.Deps.CompletionReader == nil {
		return fmt.Errorf("stage Task admission requires an authoritative reader")
	}
	if task.Spec.ProjectRef == nil {
		return fmt.Errorf("stage Task has no Project identity")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	return stageadmission.VerifyTaskContainingAdmission(ctx, r.Deps.CompletionReader, repo, task)
}

func (r *TaskReconciler) stageTaskCapacityCondition(ctx context.Context, task *tidev1.Task) metav1.Condition {
	condition := metav1.Condition{Type: "ExecutorCapacityReady", Status: metav1.ConditionFalse, Reason: "ExecutorCapacityUnverified", ObservedGeneration: task.Generation}
	if r.Deps.CompletionReader == nil {
		condition.Message = "Stage Task capacity observation requires an authoritative reader"
		return condition
	}
	if err := stageadmission.VerifyTaskExecutorCapacity(ctx, r.Deps.CompletionReader, task); err != nil {
		condition.Message = err.Error()
		return condition
	}
	condition.Status = metav1.ConditionTrue
	condition.Reason = "ExecutorCapacityObserved"
	condition.Message = "Current executor occupancy fits all ancestor ceilings; dispatch must recheck under the Project Lease"
	return condition
}

func (r *TaskReconciler) stageTaskHoldsCondition(ctx context.Context, task *tidev1.Task) metav1.Condition {
	condition := metav1.Condition{Type: "ExecutionHoldsClear", Status: metav1.ConditionFalse, Reason: "ExecutionHoldsUnverified", ObservedGeneration: task.Generation}
	if r.Deps.CompletionReader == nil {
		condition.Message = "Stage Task holds require an authoritative reader"
		return condition
	}
	if err := stageadmission.VerifyTaskExecutionHolds(ctx, r.Deps.CompletionReader, task); err != nil {
		condition.Message = err.Error()
		return condition
	}
	condition.Status = metav1.ConditionTrue
	condition.Reason = "ExecutionHoldsObservedClear"
	condition.Message = "No billing, verification, rescope or cull hold was observed; dispatch must recheck under the Project Lease"
	return condition
}
