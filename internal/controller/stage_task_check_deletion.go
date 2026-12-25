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
	"io/fs"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageTaskHasDeletionReservation(task *tidev1.Task) bool {
	return task.Status.StageExecution != nil && task.Status.StageExecution.Reservation != nil || task.Status.StageCheckExecution != nil && task.Status.StageCheckExecution.Reservation != nil
}

// A late Unknown Job conflicts with ordinary settlement admission until it is
// stopped. Preserve the immutable charge and stop it before obligation scanning.
func (r *TaskReconciler) stopDeletedStageTaskCheckUnknownWork(ctx context.Context, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	e := task.Status.StageCheckExecution
	if e == nil || e.State != stageExecutionUnknown || e.Reservation == nil || e.DispatchStartedAt == nil || supersededStageTaskCheck(task) {
		return nil // Historical cleanup stops an earlier attempt's check.
	}
	if lease == nil {
		return fmt.Errorf("late Task check deletion requires original Project Lease")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if _, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task); err != nil {
		return err
	}
	return r.stopStageTaskCheckUnknownWork(ctx, task, func(ctx context.Context) error { return lease.CheckProject(ctx, project) })
}

// Deleting owners retain accounting authority, never admission or activation.
// Exact published output keeps its original charge; absent output is uncertain.
func (r *TaskReconciler) cleanupDeletedStageTaskCheck(ctx context.Context, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	e := task.Status.StageCheckExecution
	if e == nil {
		return nil
	}
	if lease == nil || r.Deps.Reservations == nil {
		return fmt.Errorf("task check deletion requires Project Lease and accounting dependencies")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if supersededStageTaskCheck(task) {
		return readStageTaskCheckSettlement(ctx, repo, task)
	}
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	if err := r.bindDeletedStageTaskCheckJob(ctx, task, project, lease); err != nil {
		return err
	}
	e = task.Status.StageCheckExecution
	work, err := r.deletedStageTaskCheckWork(ctx, task)
	if err != nil {
		return err
	}
	if len(work) != 0 {
		return r.deleteStageTaskCheckWork(ctx, task, func(ctx context.Context) error { return lease.CheckProject(ctx, project) }, work)
	}
	if e.Reservation == nil {
		return r.verifyDeletedStageTaskCheck(ctx, task, lease)
	}
	if err := r.retainDeletedStageTaskCheckOutput(ctx, repo, task, lease); err != nil {
		return err
	}
	if err := r.finishDeletedStageTaskCheck(ctx, repo, task, func(ctx context.Context) error {
		return r.checkDeletedStageTaskCheckAuthority(ctx, repo, task, lease)
	}); err != nil {
		return err
	}
	usage := dispatch.Usage{CostUnknown: e.DispatchStartedAt != nil}
	if task.Status.StageCheckExecution.Output != nil {
		out, err := stageadmission.ReadTaskCheckOutput(ctx, repo, task, *task.Status.StageCheckExecution.Output)
		if err != nil {
			return err
		}
		usage = out.Usage
	} else if endpoint := input.Provider.Endpoint; endpoint != nil {
		usage.EndpointName, usage.EndpointDigest = endpoint.Name, endpoint.Digest
		if usage.CostUnknown {
			usage.EstimatedCostCents = max(e.Reservation.Cents, endpoint.ReserveCents)
		}
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	if err := budget.RollUpTaskVerifierUsage(ctx, r.Client, project, task, usage, e.ID); err != nil {
		return err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err = (stageadmission.TaskCheckSettlementWriter{Reader: r.Deps.CompletionReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Task) error {
		return r.checkDeletedStageTaskCheckAuthority(ctx, repo, current, lease)
	}}).Persist(ctx, task)
	if err != nil {
		return err
	}
	if err := r.verifyDeletedStageTaskCheck(ctx, task, lease); err != nil {
		return err
	}
	if err := budget.ReleaseStageTaskCheckBypassClaim(ctx, r.Deps.CompletionReader, r.Client, task); err != nil {
		return err
	}
	r.Deps.Reservations.Release(e.ID)
	return nil
}

// Identity recovery grants cleanup authority only. Unknown or acknowledged
// receipts remain immutable, including an intentionally absent original UID.
func (r *TaskReconciler) bindDeletedStageTaskCheckJob(ctx context.Context, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	e := task.Status.StageCheckExecution
	if e.JobUID != "" || e.State != stageExecutionRequested || e.DispatchStartedAt == nil || e.Settled {
		return nil
	}
	var job batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job); err != nil {
		return client.IgnoreNotFound(err)
	}
	if _, err := r.stageTaskCheckAccountingIdentity(ctx, task); err != nil {
		return err
	}
	if err := checkStageTaskCheckAccountingJobIdentity(task, &job); err != nil {
		return err
	}
	if err := r.fenceStageTaskRecoveryJob(ctx, &job); err != nil {
		return err
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	patch := client.MergeFromWithOptions(task.DeepCopy(), client.MergeFromWithOptimisticLock{})
	e.JobUID, e.State = string(job.UID), stageExecutionRunning
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return err
	}
	return lease.CheckProject(ctx, project)
}

func (r *TaskReconciler) retainDeletedStageTaskCheckOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	e := task.Status.StageCheckExecution
	if e.Output != nil || e.JobUID == "" || e.Settled || e.State != stageExecutionRequested && e.State != stageExecutionRunning {
		return nil
	}
	_, _, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, task)
	if err == nil {
		return nil
	}
	if !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
		return err
	}
	out, err := stageadmission.ReadRuntimeTaskCheckOutput(ctx, r.StageWorkspaceRoot, repo, task)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err = (stageadmission.TaskCheckOutputWriter{Repository: repo, Task: task, AuthorName: name, AuthorEmail: email, AllowDeleting: true, CheckCurrent: func(ctx context.Context) error {
		return r.checkDeletedStageTaskCheckAuthority(ctx, repo, task, lease)
	}}).Persist(ctx, out)
	return err
}

func (r *TaskReconciler) checkDeletedStageTaskCheckAuthority(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	if task.DeletionTimestamp.IsZero() || !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) || lease == nil {
		return fmt.Errorf("task check deletion requires protected original ownership")
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return err
	}
	if project.Status.Budget.PendingUsage != nil {
		return fmt.Errorf("task check deletion waits for cleared Project accounting")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	if _, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task); err != nil {
		return err
	}
	work, err := r.deletedStageTaskCheckWork(ctx, task)
	if err != nil {
		return err
	}
	if len(work) != 0 {
		return errStageTaskCheckExecutionActive
	}
	return lease.CheckProject(ctx, project)
}

// An earlier attempt's check was archived before the next executor could
// replace its subject. Only that archive is left to confirm.
func supersededStageTaskCheck(task *tidev1.Task) bool {
	e := task.Status.StageCheckExecution
	return e != nil && e.Settled && stageadmission.CurrentTaskCheck(task) == nil
}

func (r *TaskReconciler) verifyDeletedStageTaskCheck(ctx context.Context, task *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if supersededStageTaskCheck(task) {
		return readStageTaskCheckSettlement(ctx, repo, task)
	}
	if err := r.checkDeletedStageTaskCheckAuthority(ctx, repo, task, lease); err != nil {
		return err
	}
	e := task.Status.StageCheckExecution
	if e.Reservation == nil {
		prepared := e.State == stageExecutionRequested && !e.Settled && e.SettledCostCents == nil && e.FinishedAt == nil
		withdrawn := e.State == stageExecutionFailed && e.Settled && e.SettledCostCents != nil && *e.SettledCostCents == 0 && e.FinishedAt != nil && !e.FinishedAt.Before(&e.RequestedAt)
		if !prepared && !withdrawn || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil {
			return fmt.Errorf("unreserved Task check has conflicting execution evidence")
		}
		return nil
	}
	if !e.Settled || e.SettledCostCents == nil {
		return fmt.Errorf("task check deletion retains an unsettled reservation")
	}
	return readStageTaskCheckSettlement(ctx, repo, task)
}

func (r *TaskReconciler) deletedStageTaskCheckWork(ctx context.Context, task *tidev1.Task) ([]client.Object, error) {
	e := task.Status.StageCheckExecution
	if e.DispatchStartedAt != nil {
		return r.stageTaskCheckAccountingWork(ctx, task)
	}
	// An unstarted receipt cannot explain any Job or Pod, even a terminal one.
	// Hold conflicting evidence instead of manufacturing a zero-cost outcome.
	var job batchv1.Job
	key := client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}
	if err := r.Deps.CompletionReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("unstarted Task check has a Job")
	}
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(task.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return nil, fmt.Errorf("task check deletion Pod scan exceeds bound")
	}
	for i := range pods.Items {
		_, candidate, err := stageTaskCheckUnknownPodIdentity(task, &pods.Items[i], "")
		if err != nil {
			return nil, fmt.Errorf("unstarted Task check has conflicting Pod evidence: %w", err)
		}
		if candidate {
			return nil, fmt.Errorf("unstarted Task check has a Pod")
		}
	}
	var fresh tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), &fresh); err != nil {
		return nil, err
	}
	if err := stageadmission.FenceVersion("task changed during check deletion observation", task, &fresh, fresh.DeletionTimestamp.Equal(task.DeletionTimestamp)); err != nil {
		return nil, err
	}
	if err := r.Deps.CompletionReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("task check Job appeared during deletion observation")
	}
	return nil, nil
}

func (r *TaskReconciler) finishDeletedStageTaskCheck(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, check func(context.Context) error) error {
	if check == nil {
		return fmt.Errorf("task check deletion terminal write requires Project authority")
	}
	if err := check(ctx); err != nil {
		return err
	}
	e := task.Status.StageCheckExecution
	if e.State == stageExecutionCompleted || e.State == stageExecutionFailed || e.State == stageExecutionUnknown {
		return nil
	}
	patch := client.MergeFromWithOptions(task.DeepCopy(), client.MergeFromWithOptimisticLock{})
	if e.JobUID != "" {
		ref, out, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, task)
		if err == nil {
			e.Output, e.State = ref, stageExecutionCompleted
			if out.ExitCode != 0 {
				e.State = stageExecutionFailed
			}
			e.FinishedAt = new(metav1.NewTime(out.CompletedAt.UTC().Truncate(time.Second)))
			if err := r.Status().Patch(ctx, task, patch); err != nil {
				return err
			}
			return check(ctx)
		}
		if !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
			return err
		}
	}
	e.State = stageExecutionUnknown
	if e.DispatchStartedAt == nil {
		e.State = stageExecutionFailed
	}
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	for _, lower := range []*metav1.Time{&e.RequestedAt, &e.Reservation.ReservedAt, e.DispatchStartedAt} {
		if lower != nil && finished.Before(lower) {
			finished = *lower
		}
	}
	e.FinishedAt = &finished
	if err := r.Status().Patch(ctx, task, patch); err != nil {
		return err
	}
	return check(ctx)
}
