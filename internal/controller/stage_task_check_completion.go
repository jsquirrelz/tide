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
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Completion precedes current admission gates: changed approval, holds or parent
// content must not strand accounting for an already dispatched original attempt.
// It records independent verifier termination only, never Task acceptance or integration.
func (r *TaskReconciler) reconcileStageTaskCheckCompletion(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	e := stageadmission.CurrentTaskCheck(task)
	if e == nil || e.Reservation == nil || e.DispatchStartedAt == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: time.Second}
	if r.Deps.CompletionReader == nil || r.Deps.Reservations == nil {
		return true, result, fmt.Errorf("task check completion requires authoritative accounting dependencies")
	}
	project, err := r.observedStageTaskProject(ctx, task)
	if err != nil {
		return true, result, err
	}
	needed, err := r.stageTaskCheckSettlementRecoveryNeeded(ctx, task, project)
	if err != nil {
		return true, result, err
	}
	if !needed {
		return false, ctrl.Result{}, nil
	}
	if stageAttemptAwaitsJob(ctx, r.Deps.CompletionReader, task, "Task", project, e.State, e.Settled, e.Output != nil || e.FinishedAt != nil, e.JobName, e.JobUID, stageTaskCheckNeverActivated) {
		return true, ctrl.Result{RequeueAfter: stageBoundJobBackstop}, nil
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client, Site: "task-check-completion"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, result, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		return r.runStageTaskCheckCompletionSession(ctx, lease, project, task, e.ID)
	})
	if errors.Is(err, errStageTaskCheckExecutionActive) {
		return true, result, nil
	}
	return true, result, err
}

// The Lease-held check completion session re-reads the attempt and recovers,
// archives or completes it under the Project fence.
func (r *TaskReconciler) runStageTaskCheckCompletionSession(ctx context.Context, lease *stageadmission.AdmissionLease, project *tidev1.Project, task *tidev1.Task, id string) error {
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
	if current.UID != task.UID || current.Spec.ProjectRef == nil || *current.Spec.ProjectRef != *task.Spec.ProjectRef || current.Status.StageCheckExecution == nil || current.Status.StageCheckExecution.ID != id || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("task changed before completion")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, current.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if current.Status.StageCheckExecution.State == stageExecutionUnknown {
		if _, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, &current); err != nil {
			return err
		}
		if err := r.stopStageTaskCheckUnknownWork(ctx, &current, func(ctx context.Context) error { return lease.CheckProject(ctx, project) }); err != nil {
			return err
		}
	}
	if current.Status.StageCheckExecution.Settled {
		return r.archiveStageTaskCheckSettlement(ctx, repo, &current, project, lease)
	}
	if found, err := r.recoverStageTaskCheckJobIdentity(ctx, repo, &current, lease); found || err != nil {
		return err
	}
	if expired, err := r.expireStageTaskCheckActivation(ctx, repo, &current, project, lease); expired || err != nil {
		return err
	}
	return r.completeStageTaskCheckOutput(ctx, repo, &current, project, lease)
}

func (r *TaskReconciler) completeStageTaskCheckOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	if task.Status.StageCheckExecution.JobUID == "" || task.Status.StageCheckExecution.State == stageExecutionUnknown && task.Status.StageCheckExecution.Output == nil {
		return r.settleMissingStageTaskCheckOutput(ctx, repo, task, project, lease)
	}
	check := func(ctx context.Context, current *tidev1.Task, _ dispatch.EnvelopeOut) error {
		owner, err := r.stageTaskCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		_, err = stageadmission.ReadTaskCheckExecutionInput(ctx, repo, current)
		if err != nil {
			return err
		}
		return r.checkStageTaskCheckOutputStopped(ctx, current)
	}
	_, _, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, task)
	if errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) && task.Status.StageCheckExecution.Output == nil {
		out, readErr := r.readStageTaskCheckCompletionOutput(ctx, repo, task)
		if errors.Is(readErr, errStageTaskCheckOutputJobMissing) {
			return r.settleMissingStageTaskCheckOutput(ctx, repo, task, project, lease)
		}
		if readErr != nil {
			return readErr
		}
		name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
		_, err = (stageadmission.TaskCheckOutputWriter{Repository: repo, Task: task, AuthorName: name, AuthorEmail: email, CheckCurrent: func(ctx context.Context) error { return check(ctx, task, out) }}).Persist(ctx, out)
	}
	if err != nil {
		return err
	}
	terminal, out, err := (stageadmission.TaskCheckOutputPublisher{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, Check: check}).Ensure(ctx, task)
	if err != nil {
		return err
	}
	if err := check(ctx, terminal, out); err != nil {
		return err
	}
	e := terminal.Status.StageCheckExecution
	if err := haltProjectOnBillingExhaustion(ctx, r.Deps.CompletionReader, r.Status(), terminal.Namespace, *terminal.Spec.ProjectRef, e.ID, e.DispatchStartedAt, out); err != nil {
		return err
	}
	if err := budget.RollUpTaskVerifierUsage(ctx, r.Client, project, terminal, out.Usage, terminal.Status.StageCheckExecution.ID); err != nil {
		return err
	}
	return r.archiveStageTaskCheckSettlement(ctx, repo, terminal, project, lease)
}

// Acknowledgement can precede clearing PendingUsage and archive publication.
// Settled Unknown attempts additionally retain cleanup authority for late work.
func (r *TaskReconciler) stageTaskCheckSettlementRecoveryNeeded(ctx context.Context, task *tidev1.Task, project *tidev1.Project) (bool, error) {
	e := task.Status.StageCheckExecution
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
	err = readStageTaskCheckSettlement(ctx, repo, task)
	if errors.Is(err, stageadmission.ErrTaskCheckSettlementMissing) {
		return true, nil
	}
	if err != nil {
		return true, err
	}
	if e.State == stageExecutionUnknown {
		work, err := r.stageTaskCheckUnknownWork(ctx, task)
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
