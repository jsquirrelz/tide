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
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const taskActivationUncertain = "TaskActivationUncertain"

// stageTaskRepairSource names the settled attempt that another one may repair:
// an executor that never activated, failed with a result, or had its own check settle. Only
// its archived evidence decides whether a repair is due.
func stageTaskRepairSource(task *tidev1.Task) *stageadmission.TaskRepairSource {
	e := task.Status.StageExecution
	if e == nil || !e.Settled || e.Output == nil && !e.ActivationExpired || task.Spec.Tidepool != nil || task.Spec.Culled != nil || currentTaskAcceptedCondition(task) != nil {
		return nil
	}
	source := &stageadmission.TaskRepairSource{ExecutorID: e.ID, Attempt: e.Attempt}
	if e.State == stageExecutionFailed || e.State == stageExecutionUnknown && e.ActivationExpired && !meta.IsStatusConditionTrue(task.Status.Conditions, taskActivationUncertain) {
		return source
	}
	check := stageadmission.CurrentTaskCheck(task)
	if e.State != stageExecutionCompleted || check == nil || check.State != stageExecutionCompleted || !check.Settled || check.Output == nil {
		return nil
	}
	source.CheckID = check.ID
	return source
}

// reconcileStageTaskRepair requests the next executor attempt of a Task whose
// last one failed or was sent back by its check. It writes only that intent:
// ordinary dispatch admits, reserves and starts it, and a new independent check
// judges it. The plan, prompt, paths and criteria stay the approved ones.
func (r *TaskReconciler) reconcileStageTaskRepair(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	source := stageTaskRepairSource(task)
	if source == nil || !r.StageTaskDispatchEnabled || !r.stageTaskDispatchConfigured() {
		return false, ctrl.Result{}, nil
	}
	project, err := r.observedStageTaskProject(ctx, task)
	if err != nil {
		return true, ctrl.Result{}, err
	}
	limit := stageadmission.TaskAttemptLimit(project)
	if requestedActivationRecovery(project, task) {
		ctx = context.WithValue(ctx, recoveryStarted{}, time.Now())
		defer func() { traceRecovery(ctx, "return", err) }()
		traceRecovery(ctx, "requested", nil)
	}
	if source.Attempt >= limit && !requestedActivationRecovery(project, task) && !meta.IsStatusConditionTrue(task.Status.Conditions, "TaskTransportReplaced") {
		return false, ctrl.Result{}, nil
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return true, ctrl.Result{}, err
	}
	_, err = stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*stageadmission.TaskRepair, error) {
		if source.Attempt >= limit {
			if err := r.transportAllowance(ctx, observed, project, task, limit); err != nil {
				return nil, err
			}
		}
		return stageadmission.ReadTaskRepair(ctx, observed, task, *source)
	})
	if errors.Is(err, stageadmission.ErrRepairEvidence) || errors.Is(err, stageadmission.ErrRepairStalled) {
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, err
	}
	if errors.Is(err, stageadmission.ErrTaskNotRepairable) {
		return false, ctrl.Result{}, nil
	}
	if err != nil {
		return true, ctrl.Result{}, err
	}
	allowed, err := r.stageTaskRevisionRepairs(ctx, repo, task)
	if !allowed || err != nil {
		traceRecovery(ctx, "revision-held", err)
		return err != nil, ctrl.Result{}, err
	}
	lease, err := acquireStageWork(ctx, "task-repair", r.Deps.CompletionReader, r.Client, project)
	if err != nil {
		return true, ctrl.Result{RequeueAfter: time.Second}, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		traceRecovery(ctx, "leased", nil)
		return r.prepareStageTaskRepair(ctx, repo, task, lease, *source, limit)
	})
	return true, ctrl.Result{RequeueAfter: time.Second}, err
}

// The condition precedes the intent, so a repair never starts unexplained. It
// stays true for the rest of the revision: the latest attempt is a repair.
func (r *TaskReconciler) recordStageTaskRepair(ctx context.Context, task *tidev1.Task, repair *stageadmission.TaskRepair, attempt, limit int32) error {
	condition := metav1.Condition{Type: "TaskRepair", Status: metav1.ConditionTrue, Reason: "ExecutorFailed", ObservedGeneration: task.Generation,
		Message: fmt.Sprintf("Attempt %d of %d repairs attempt %d and starts from commit %s. %s", attempt+1, limit, attempt, repair.StartCommit, repair.Findings[0].Summary)}
	if task.Status.StageExecution.ActivationExpired {
		condition.Reason = "ActivationExpired"
	}
	if attempt >= limit || task.Status.StageExecution.ActivationExpired {
		condition.Message = fmt.Sprintf("Dispatch %d follows dispatch %d at commit %s. The work limit remains %d. %s", attempt+1, attempt, repair.StartCommit, limit, repair.Findings[0].Summary)
	}
	if repair.CheckID != "" {
		condition.Reason = "CheckAskedForChanges"
		if repair.OperatorRequested() {
			condition.Reason = "OperatorRequestedRepair"
		}
	}
	before := task.DeepCopy()
	if !meta.SetStatusCondition(&task.Status.Conditions, condition) {
		return nil
	}
	return r.Status().Patch(ctx, task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

// Only the Stage's current revision is worth repairing. A revision that its own
// repair planned keeps one attempt for each Task: that Stage's verification
// loop records one executor for each member.
func (r *TaskReconciler) stageTaskRevisionRepairs(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (bool, error) {
	ref := task.Spec.StageRef
	var parent tidev1.Stage
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: ref.Name}, &parent); err != nil {
		return false, client.IgnoreNotFound(err)
	}
	plan, planner := parent.Spec.Plan, parent.Status.PlannerExecution
	if string(parent.UID) != ref.UID || plan == nil || plan.Revision != ref.Revision || plan.Digest != ref.PlanDigest {
		return false, nil
	}
	if plan.Revision < 2 || plan.Artifact.ExecutionID == "" {
		return true, nil
	}
	if planner == nil || planner.TargetRevision != plan.Revision {
		return false, nil // The Stage is planning the revision that replaces this one.
	}
	repair, err := stageadmission.PlanRepairInput(ctx, repo, &parent)
	return err == nil && repair == nil, err
}

func (r *TaskReconciler) prepareStageTaskRepair(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease, source stageadmission.TaskRepairSource, limit int32) error {
	requested := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	if finished := task.Status.StageExecution.FinishedAt; finished == nil || requested.Before(finished) {
		return fmt.Errorf("task repair clock precedes its settled predecessor")
	}
	build := func(ctx context.Context, task *tidev1.Task) (*stageadmission.TaskInput, *tidev1.Project, error) {
		if e := task.Status.StageExecution; e != nil && e.ID == source.ExecutorID && e.ActivationExpired {
			traceRecovery(ctx, "proof", nil)
			if err := r.checkExpiredTaskRetry(ctx, repo, task); err != nil {
				return nil, nil, err
			}
		}
		type prepared struct {
			input   *stageadmission.TaskInput
			project *tidev1.Project
		}
		v, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (prepared, error) {
			traceRecovery(ctx, "admission", nil)
			input, project, err := r.stageTaskPreparationInput(ctx, observed, task, lease, requested.Time, &source)
			if err != nil {
				return prepared{}, err
			}
			if e := task.Status.StageExecution; e != nil && e.ID == source.ExecutorID {
				if source.Attempt >= limit {
					traceRecovery(ctx, "history", nil)
					if err := r.transportAllowance(ctx, observed, project, task, limit); err != nil {
						return prepared{}, err
					}
				}
				if e.ActivationExpired {
					prior, err := stageadmission.ReadTaskExecutionInput(ctx, observed, task)
					if err != nil {
						return prepared{}, err
					}
					if input.StartCommit() != prior.StartCommit() || input.Image != prior.Image || !reflect.DeepEqual(input.Provider, prior.Provider) || !reflect.DeepEqual(input.Spec, prior.Spec) || !reflect.DeepEqual(input.Policy, prior.Policy) || input.BaseCommit != prior.BaseCommit || !reflect.DeepEqual(input.Admission, prior.Admission) {
						return prepared{}, fmt.Errorf("replacement would change approved Task work")
					}
				}
			}
			return prepared{input, project}, nil
		})
		return v.input, v.project, err
	}
	// The shared input builder also refuses held work and full capacity.
	input, project, err := build(ctx, task)
	if err != nil {
		return err
	}
	traceRecovery(ctx, "prepared", nil)
	if err := r.recordStageTaskRepair(ctx, task, input.Repair, source.Attempt, limit); err != nil {
		return err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	writer := stageadmission.TaskIntentWriter{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, current *tidev1.Task, expected *stageadmission.TaskInput) error {
			actual, _, err := build(ctx, current)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actual, expected) {
				return fmt.Errorf("task repair input changed")
			}
			return lease.Check(ctx)
		},
	}
	traceRecovery(ctx, "write", nil)
	_, err = writer.Ensure(ctx, task, input, source.Attempt+1, requested)
	return err
}

// Check again under the admission Lease, including at the intent write. A
// late result or any Pod of the original Job invalidates automatic recovery.
func (r *TaskReconciler) checkExpiredTaskRetry(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	if meta.IsStatusConditionTrue(task.Status.Conditions, taskActivationUncertain) {
		return fmt.Errorf("late activity prevents Task replacement")
	}
	if err := r.checkBoundStageTaskJobAbsent(ctx, task); err != nil {
		return err
	}
	if err := r.checkStageTaskActivationPodsAbsent(ctx, task); err != nil {
		return err
	}
	if _, _, err := stageadmission.RecoverTaskOutput(ctx, repo, task); !errors.Is(err, stageadmission.ErrTaskOutputMissing) {
		if err != nil {
			return err
		}
		return fmt.Errorf("task output appeared after activation expiry")
	}
	return nil
}

// Never log errors or execution inputs here. Recovery has to distinguish a
// transient observation race (which retains prior status) from a denied retry.
type recoveryStarted struct{}

func traceRecovery(ctx context.Context, step string, err error) {
	start, ok := ctx.Value(recoveryStarted{}).(time.Time)
	if !ok {
		return
	}
	reason := "ok"
	if err != nil {
		const recoveryHeld = "held"
		reason = recoveryHeld
		if o, ok := stageadmission.OutcomeOf(err); ok {
			reason = o.Reason
		}
		for _, label := range []string{"changed during inventory read", "accepted evidence changed", "ancestor changed", "current API evidence", "current Project graph", "current Stage changed", "native retained references", "project changed during containing", "stage changed during containing", "task containing admission", "task changed during", "task execution changed", "replacement would change", "task repair input changed", "admission lease", "not repairable", "capacity", "lease is held", "another holder", "context canceled", "deadline exceeded"} {
			if strings.Contains(err.Error(), label) {
				reason = label
				break
			}
		}
	}
	ctrl.LoggerFrom(ctx).Info("observed activation recovery", "step", step, "reason", reason, "millis", time.Since(start).Milliseconds())
}
