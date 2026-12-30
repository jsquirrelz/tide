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
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Completion precedes current admission gates: changed approval, holds or parent
// content must not strand accounting for an already dispatched original attempt.
// It records executor termination only, never Task acceptance or integration.
func (r *TaskReconciler) reconcileStageTaskCompletion(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	e := task.Status.StageExecution
	if e == nil || e.Reservation == nil || e.DispatchStartedAt == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: time.Second}
	if r.Deps.CompletionReader == nil || r.Deps.Reservations == nil {
		return true, result, fmt.Errorf("task completion requires authoritative accounting dependencies")
	}
	project, err := r.observedStageTaskProject(ctx, task)
	if err != nil {
		return true, result, err
	}
	needed, err := r.stageTaskSettlementRecoveryNeeded(ctx, task, project)
	if err != nil {
		return true, result, err
	}
	if !needed {
		return false, ctrl.Result{}, nil
	}
	if stageAttemptAwaitsJob(ctx, r.Deps.CompletionReader, task, "Task", project, e.State, e.Settled, e.Output != nil || e.FinishedAt != nil, e.JobName, e.JobUID, stageTaskExecutorNeverActivated) {
		return true, ctrl.Result{RequeueAfter: stageBoundJobBackstop}, nil
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client, Site: "task-completion"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if err == stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // joined cleanup failures must remain errors
		return true, result, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		return r.runStageTaskCompletionSession(ctx, lease, project, task, e.ID)
	})
	if errors.Is(err, errStageTaskExecutionActive) {
		return true, result, nil
	}
	return true, result, err
}

// The Lease-held completion session re-reads the attempt and recovers,
// archives or completes it under the Project fence.
func (r *TaskReconciler) runStageTaskCompletionSession(ctx context.Context, lease *stageadmission.AdmissionLease, project *tidev1.Project, task *tidev1.Task, id string) error {
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	if err := budget.FinishPendingUsage(ctx, r.Client, r.Deps.CompletionReader, project); err != nil {
		return err
	}
	var current tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
		return err
	}
	if current.UID != task.UID || current.Spec.ProjectRef == nil || *current.Spec.ProjectRef != *task.Spec.ProjectRef || current.Status.StageExecution == nil || current.Status.StageExecution.ID != id || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("task changed before completion")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, current.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if current.Status.StageExecution.State == stageExecutionUnknown {
		if _, err := stageadmission.ReadTaskExecutionInput(ctx, repo, &current); err != nil {
			return err
		}
		if err := r.stopStageTaskUnknownWork(ctx, &current, func(ctx context.Context) error { return lease.CheckProject(ctx, project) }); err != nil {
			return err
		}
	}
	if current.Status.StageExecution.Settled {
		return r.archiveStageTaskSettlement(ctx, repo, &current, project, lease)
	}
	if found, err := r.recoverStageTaskJobIdentity(ctx, repo, &current, lease); found || err != nil {
		return err
	}
	if handled, err := r.expireStageTaskActivation(ctx, repo, &current, project, lease); handled || err != nil {
		return err
	}
	return r.completeStageTaskOutput(ctx, repo, &current, project, lease)
}

// stageBoundJobBackstop bounds a wait that the Job watch normally ends.
const stageBoundJobBackstop = 30 * time.Second

// An unsettled running attempt whose own activated Job has not terminated can
// only wait. Its terminal condition arrives through the owner's Owns(Job)
// watch, so the wait takes no Project Lease. Any other shape (pending usage, a
// deleting owner, a missing, foreign, deleting, suspended or terminal Job)
// takes the Lease-held completion session.
func stageAttemptAwaitsJob(ctx context.Context, reader client.Reader, attemptOwner client.Object, ownerKind string, project *tidev1.Project, state string, settled, finished bool, jobName, jobUID string, neverActivated func(*batchv1.Job) bool) bool {
	if state != stageExecutionRunning || settled || finished || jobUID == "" || project.Status.Budget.PendingUsage != nil || attemptOwner.GetDeletionTimestamp() != nil {
		return false
	}
	var job batchv1.Job
	if err := reader.Get(ctx, client.ObjectKey{Namespace: attemptOwner.GetNamespace(), Name: jobName}, &job); err != nil {
		return false
	}
	owner := metav1.GetControllerOf(&job)
	return string(job.UID) == jobUID && job.DeletionTimestamp.IsZero() && owner != nil && owner.APIVersion == tidev1.GroupVersion.String() && owner.Kind == ownerKind && owner.Name == attemptOwner.GetName() && owner.UID == attemptOwner.GetUID() && !neverActivated(&job) && !isJobSucceeded(&job) && !isJobFailed(&job)
}

type stageTaskProjectKey struct{}

// The admission chain's pre-Lease completion, check-completion and acceptance
// steps each identify the same Project, and a step that writes ends the
// reconcile. Read it once per reconcile there. Lease-held checks still call
// stageTaskCompletionProject and read it afresh.
func withStageTaskProjectObservation(ctx context.Context) context.Context {
	return context.WithValue(ctx, stageTaskProjectKey{}, new(*tidev1.Project))
}

func (r *TaskReconciler) observedStageTaskProject(ctx context.Context, task *tidev1.Task) (*tidev1.Project, error) {
	memo, _ := ctx.Value(stageTaskProjectKey{}).(**tidev1.Project)
	if memo != nil && *memo != nil && task.Spec.ProjectRef != nil && (*memo).Namespace == task.Namespace && string((*memo).UID) == task.Spec.ProjectRef.UID {
		return (*memo).DeepCopy(), nil
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err == nil && memo != nil {
		*memo = project.DeepCopy()
	}
	return project, err
}

func (r *TaskReconciler) stageTaskCompletionProject(ctx context.Context, task *tidev1.Task) (*tidev1.Project, error) {
	if task.Spec.ProjectRef == nil || task.Spec.ProjectRef.Kind != "Project" {
		return nil, fmt.Errorf("task completion requires original Project")
	}
	var project tidev1.Project
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, err
	}
	if string(project.UID) != task.Spec.ProjectRef.UID || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return nil, fmt.Errorf("task completion Project identity or protection changed")
	}
	return &project, nil
}

func (r *TaskReconciler) completeStageTaskOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	if task.Status.StageExecution.JobUID == "" || task.Status.StageExecution.State == stageExecutionUnknown && task.Status.StageExecution.Output == nil {
		return r.settleMissingStageTaskOutput(ctx, repo, task, project, lease)
	}
	var pin *dispatch.InferenceEndpoint
	check := func(ctx context.Context, current *tidev1.Task, out dispatch.EnvelopeOut) error {
		owner, err := r.stageTaskCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, current)
		if err != nil {
			return err
		}
		if err := stageadmission.ValidateTaskOutputInput(input, current, out); err != nil {
			return err
		}
		pin = input.Provider.Endpoint
		return r.checkStageTaskOutputStopped(ctx, current)
	}
	_, _, err := stageadmission.RecoverTaskOutput(ctx, repo, task)
	if errors.Is(err, stageadmission.ErrTaskOutputMissing) && task.Status.StageExecution.Output == nil {
		out, readErr := r.readStageTaskBoundCompletionOutput(ctx, repo, task)
		if errors.Is(readErr, errStageTaskOutputJobMissing) {
			return r.settleMissingStageTaskOutput(ctx, repo, task, project, lease)
		}
		if readErr != nil {
			return readErr
		}
		name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
		_, err = (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: name, AuthorEmail: email, CheckCurrent: func(ctx context.Context) error { return check(ctx, task, out) }}).Persist(ctx, out)
	}
	if err != nil {
		return err
	}
	terminal, out, err := (stageadmission.TaskOutputPublisher{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, Check: check}).Ensure(ctx, task)
	if err != nil {
		return err
	}
	if err := check(ctx, terminal, out); err != nil {
		return err
	}
	e := terminal.Status.StageExecution
	if err := haltProjectOnBillingExhaustion(ctx, r.Deps.CompletionReader, r.Status(), terminal.Namespace, *terminal.Spec.ProjectRef, e.ID, e.DispatchStartedAt, out); err != nil {
		return err
	}
	if err := budget.RollUpStageUsage(ctx, r.Client, project, terminal, out.Usage, e.ID, "executor", pin); err != nil {
		return err
	}
	return r.archiveStageTaskSettlement(ctx, repo, terminal, project, lease)
}

// Acknowledgement can precede clearing PendingUsage and archive publication.
// Settled Unknown attempts additionally retain cleanup authority for late work.
func (r *TaskReconciler) stageTaskSettlementRecoveryNeeded(ctx context.Context, task *tidev1.Task, project *tidev1.Project) (bool, error) {
	e := task.Status.StageExecution
	claim := string(project.UID) + "/" + string(task.UID) + "/" + e.ID
	if !e.Settled || project.Status.Budget.PendingUsage != nil || project.Annotations[budget.StageBypassClaimAnnotation] == claim {
		return true, nil
	}
	if e.SettledCostCents == nil {
		return true, fmt.Errorf("settled Task lacks an exact charged amount")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return true, err
	}
	err = readStageTaskSettlement(ctx, repo, task)
	if errors.Is(err, stageadmission.ErrTaskSettlementMissing) {
		return true, nil
	}
	if err != nil {
		return true, err
	}
	if e.State == stageExecutionUnknown {
		work, err := r.stageTaskUnknownWork(ctx, task)
		if err != nil {
			return true, err
		}
		if len(work) != 0 {
			return true, nil
		}
	}
	r.Deps.Reservations.Release(e.ID)
	return false, nil
}
