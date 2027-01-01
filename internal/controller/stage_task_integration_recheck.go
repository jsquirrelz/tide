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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// This writes only a replacement check intent. The ordinary dispatch path must
// independently recover admission, reserve, bind and activate its new Job.
func (r *TaskReconciler) prepareStageTaskRecheck(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*tidev1.Task, error) {
	if !r.StageTaskDispatchEnabled || !r.stageTaskCheckDispatchConfigured() || task.Status.StageCheckExecution == nil {
		return nil, fmt.Errorf("task integration recheck requires configured development admission")
	}
	previous := task.Status.StageCheckExecution.DeepCopy()
	if (previous.State != stageExecutionCompleted && previous.State != stageExecutionFailed && !checkTransportProof(task)) || !previous.Settled || previous.FinishedAt == nil {
		return nil, fmt.Errorf("task integration recheck requires a settled terminal predecessor")
	}
	requested := metav1.NewTime(r.stageTaskCheckNow().UTC().Truncate(time.Second))
	if requested.Before(previous.FinishedAt) {
		return nil, fmt.Errorf("task integration recheck clock precedes completed predecessor")
	}
	type prepared struct {
		input   *stageadmission.TaskCheckInput
		project *tidev1.Project
	}
	initial, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (prepared, error) {
		input, project, err := r.stageTaskCheckPreparationInputForBase(ctx, observed, task, lease, true, requested.Time)
		return prepared{input, project}, err
	})
	if err != nil {
		return nil, err
	}
	input, project := initial.input, initial.project
	// The guard repeats before every write while the Project Lease is held.
	// One pass shares a single fenced native observation instead of observing
	// the retained history once per artifact it reads.
	check := func(ctx context.Context, current *tidev1.Task, expected *stageadmission.TaskCheckInput) error {
		_, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (struct{}, error) {
			return struct{}{}, r.checkStageTaskRecheck(ctx, observed, current, expected, previous, lease, requested.Time)
		})
		return err
	}
	if err := check(ctx, task, input); err != nil {
		return nil, err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	return (stageadmission.TaskCheckIntentWriter{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email, Check: check}).Ensure(ctx, task, input, previous.Attempt+1, requested)
}

// checkStageTaskRecheck is the retry guard: the paid predecessor, its retry
// evidence, the current preparation input, the shared window and the Project
// fence, all read from one repository observation.
func (r *TaskReconciler) checkStageTaskRecheck(ctx context.Context, repo *gogit.Repository, current *tidev1.Task, expected *stageadmission.TaskCheckInput, previous *tidev1.StageTaskCheckExecution, lease *stageadmission.AdmissionLease, requested time.Time) error {
	e := current.Status.StageCheckExecution
	if e == nil || e.Attempt != previous.Attempt && e.Attempt != previous.Attempt+1 {
		return fmt.Errorf("task integration recheck predecessor changed")
	}
	replacing := e.Attempt == previous.Attempt
	if replacing && !reflect.DeepEqual(e, previous) {
		return fmt.Errorf("task integration recheck paid predecessor changed")
	}
	if replacing && previous.State == stageExecutionUnknown {
		if !checkTransportProof(current) {
			return fmt.Errorf("missing unstarted independent check proof")
		}
		if err := r.absentTaskTransport(ctx, current, true); err != nil {
			return err
		}
		if _, _, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, current); !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
			if err != nil {
				return err
			}
			return fmt.Errorf("retired independent check has output")
		}
		retained, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, current)
		if err != nil {
			return err
		}
		if retained.CandidateCommit != expected.CandidateCommit || retained.BaseCommit != expected.BaseCommit || !reflect.DeepEqual(retained.Executor, expected.Executor) || !reflect.DeepEqual(retained.Subject, expected.Subject) || retained.Image != expected.Image || !reflect.DeepEqual(retained.Provider, expected.Provider) {
			return fmt.Errorf("independent check subject or authority changed")
		}
	}
	if replacing && previous.State == stageExecutionFailed {
		if err := r.verifyStageTaskCheckRetry(ctx, repo, current); err != nil {
			return err
		}
	}
	actual, owner, err := r.stageTaskCheckPreparationInputForBase(ctx, repo, current, lease, replacing, requested)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(actual, expected) {
		return fmt.Errorf("task integration recheck base or authority changed")
	}
	window, err := readStageTaskCheckWindow(ctx, repo, current)
	if err != nil {
		return err
	}
	estimate := r.Deps.ReserveEstimateCents
	if endpoint := expected.Provider.Endpoint; endpoint != nil {
		estimate = max(estimate, endpoint.ReserveCents)
	}
	if window.settled > owner.Status.Budget.CostSpentCents {
		return fmt.Errorf("task integration recheck charges exceed acknowledged Project usage")
	}
	if err := window.checkAdmission(r.stageTaskCheckNow(), expected.Caps, estimate, replacing); err != nil {
		return err
	}
	return lease.CheckProject(ctx, owner)
}

func (r *TaskReconciler) verifyStageTaskCheckRetry(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	if err := stageadmission.VerifyTaskCheckRetry(ctx, repo, task); err != nil {
		return err
	}
	if err := r.checkStageTaskCheckOutputStopped(ctx, task); err != nil {
		return err
	}
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	return r.checkStageTaskTerminalTransport(ctx, task, input, false)
}

// stoppedTaskCheckAttempts bounds the checks of one executor attempt that end
// themselves. A second one that also stops would most likely stop again.
const stoppedTaskCheckAttempts = 2

// taskCheckRepeats says why a failed check judged nothing, if that is what it was.
// The work is not at fault then, and another check may look at it.
func taskCheckRepeats(out dispatch.EnvelopeOut) (string, bool) {
	if out.StageTaskCheck == nil {
		return "", false
	}
	switch out.StageTaskCheck.InfrastructureFailure {
	case dispatch.TaskCheckInferenceTransport:
		return "Inference transport failed", true
	case dispatch.TaskCheckStopped:
		return "The checker stopped before it reached a verdict", true
	}
	return "", false
}

// The completion path above has acknowledged the predecessor and recovered its
// archive. A retry changes only the verifier attempt. The executor, quality
// iteration, original window and integration attempt ceiling stay in force.
func (r *TaskReconciler) reconcileStageTaskCheckFailure(ctx context.Context, task *tidev1.Task) (ctrl.Result, error) {
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return result, err
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return result, err
	}
	e := task.Status.StageCheckExecution
	var out dispatch.EnvelopeOut
	cause, repeatable := "Independent check did not activate", checkTransportProof(task)
	if !repeatable {
		if e.Output == nil {
			return result, fmt.Errorf("independent check lacks retry evidence")
		}
		out, err = stageadmission.ReadTaskCheckOutput(ctx, repo, task, *e.Output)
		if err != nil {
			return result, err
		}
		cause, repeatable = taskCheckRepeats(out)
	}
	if !repeatable {
		integrated, err := stageadmission.TaskCheckIntegrated(ctx, repo, e.ID)
		if err != nil {
			return result, err
		}
		if !integrated {
			input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
			if err != nil {
				return result, err
			}
			return result, r.recordStageCheckFailure(ctx, task, stageadmission.TaskIntegrationIncompleteReason, fmt.Sprintf("Check %s stopped before it integrated candidate %s with base %s. %s", e.ID, input.CandidateCommit, input.BaseCommit, stageTaskReplacement(e.Parent)))
		}
		return result, r.recordStageCheckFailure(ctx, task, stageadmission.TaskCheckFailedReason, "Independent check failed without a retryable transport receipt. "+stageTaskReplacement(e.Parent))
	}
	retained, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return result, err
	}
	if retained.IsChallenge() {
		return result, r.recordStageCheckFailure(ctx, task, stageadmission.TaskCheckFailedReason, "Independent challenge stopped without a verdict. "+stageTaskReplacement(e.Parent))
	}
	if out.Usage.CostUnknown && project.Status.Budget.UnknownCostDispatches < 1 {
		return result, fmt.Errorf("task check retry lacks Project acknowledgement of unknown usage")
	}
	window, err := readStageTaskCheckWindow(ctx, repo, task)
	if err != nil {
		return result, err
	}
	limit := window.maximum
	// Expiry has a controller proof and no worker result. Only the worker
	// can report its own early stop and invoke the tighter stopped limit.
	if out.StageTaskCheck != nil && out.StageTaskCheck.InfrastructureFailure == dispatch.TaskCheckStopped {
		limit = min(limit, stoppedTaskCheckAttempts)
	}
	if window.attempts >= limit {
		return result, r.recordStageCheckFailure(ctx, task, stageadmission.TaskInfrastructureExhaustedReason, fmt.Sprintf("%s. All %d infrastructure attempts used. %s", cause, limit, stageTaskReplacement(e.Parent)))
	}
	if !r.StageTaskDispatchEnabled {
		return result, r.recordStageCheckFailure(ctx, task, "StageDispatchDisabled", cause+". Retry dispatch is disabled")
	}
	lease, err := acquireStageWork(ctx, "task-check-retry", r.Deps.CompletionReader, r.Client, project)
	if err == stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // joined cleanup failures must remain errors
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		next, err := r.prepareStageTaskRecheck(ctx, repo, task, lease)
		if err != nil {
			return err
		}
		return r.recordStageCheckFailure(ctx, next, "TaskInfrastructureRetry", fmt.Sprintf("%s in %s. Prepared check %d of %d", cause, e.ID, next.Status.StageCheckExecution.Attempt, limit))
	})
	return ctrl.Result{RequeueAfter: time.Second}, err
}

func (r *TaskReconciler) recordStageCheckFailure(ctx context.Context, task *tidev1.Task, reason, message string) error {
	before := task.DeepCopy()
	c := metav1.Condition{Type: "StageCheckReady", Status: metav1.ConditionFalse, Reason: reason, Message: message, ObservedGeneration: task.Generation}
	meta.SetStatusCondition(&task.Status.Conditions, r.stageTaskHoldsCondition(ctx, task))
	meta.SetStatusCondition(&task.Status.Conditions, c)
	c.Type = "StageReady"
	meta.SetStatusCondition(&task.Status.Conditions, blockedVerificationReadiness(task.Status.Conditions, c))
	if reflect.DeepEqual(before.Status, task.Status) {
		return nil
	}
	return r.Status().Patch(ctx, task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

// The expiry controller commits this evidence atomically with Unknown. An
// ordinary missing verdict, even with no Job left, cannot authorize a retry.
func checkTransportProof(task *tidev1.Task) bool {
	e := stageadmission.CurrentTaskCheck(task)
	proof := meta.FindStatusCondition(task.Status.Conditions, "CheckActivationExpired")
	return e != nil && e.State == stageExecutionUnknown && e.Settled && e.SettledCostCents != nil && e.Output == nil && e.FinishedAt != nil && e.DispatchStartedAt != nil && e.JobUID != "" && stageTaskCheckActivationExpired(e, e.FinishedAt.Time) && proof != nil && proof.ObservedGeneration == task.Generation && proof.Status == metav1.ConditionTrue && proof.Reason == "Unstarted" && proof.Message == e.ID+"/"+e.JobUID
}
