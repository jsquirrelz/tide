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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (r *TaskReconciler) reconcileStageTaskDeletion(ctx context.Context, scope *tidev1.Task) (ctrl.Result, error) {
	if r.Deps.CompletionReader == nil || scope.Spec.ProjectRef == nil || scope.Spec.ProjectRef.Kind != "Project" || scope.Spec.StageRef == nil || scope.Spec.PlanRef != "" {
		return ctrl.Result{}, fmt.Errorf("stage Task cleanup requires authoritative reads and original ownership")
	}
	if stageTaskHasDeletionReservation(scope) && !controllerutil.ContainsFinalizer(scope, budget.StageTaskAccountingFinalizer) {
		return ctrl.Result{}, fmt.Errorf("stage Task cleanup lacks accounting protection")
	}
	if !controllerutil.ContainsFinalizer(scope, budget.StageTaskAccountingFinalizer) || !stageTaskHasDeletionReservation(scope) && !stageTaskNeedsCheckHistoryCleanup(scope) {
		return r.cleanupStageTaskAccounting(ctx, scope, nil)
	}
	var project tidev1.Project
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return ctrl.Result{}, err
	}
	if string(project.UID) != scope.Spec.ProjectRef.UID {
		return ctrl.Result{}, fmt.Errorf("stage Task cleanup Project identity changed")
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client, Site: "task-deletion"}).AcquireForCleanup(ctx, &project, string(uuid.NewUUID()))
	if err != nil {
		return ctrl.Result{}, err
	}
	var result ctrl.Result
	err = lease.Run(ctx, func(workCtx context.Context) error {
		var fresh tidev1.Task
		if err := r.Deps.CompletionReader.Get(workCtx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
			return client.IgnoreNotFound(err)
		}
		if fresh.UID != scope.UID || fresh.Spec.ProjectRef == nil || *fresh.Spec.ProjectRef != *scope.Spec.ProjectRef || fresh.DeletionTimestamp.IsZero() {
			return fmt.Errorf("stage Task changed before coordinated cleanup")
		}
		if err := lease.Check(workCtx); err != nil {
			return err
		}
		var cleanupErr error
		result, cleanupErr = r.cleanupStageTaskAccounting(workCtx, &fresh, lease)
		return cleanupErr
	})
	return result, err
}

func (r *TaskReconciler) cleanupStageTaskAccounting(ctx context.Context, scope *tidev1.Task, lease *stageadmission.AdmissionLease) (ctrl.Result, error) {
	if err := r.stopDeletedStageTaskCheckHistoryWork(ctx, scope, lease); err != nil {
		if errors.Is(err, errStageTaskCheckExecutionActive) {
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
	jobs, err := r.stageTaskOwnedJobs(ctx, scope)
	if err != nil {
		return ctrl.Result{}, err
	}
	e := scope.Status.StageExecution
	if len(jobs) == 0 && !stageTaskHasDeletionReservation(scope) {
		return ctrl.Result{}, r.removeStageTaskAccountingProtection(ctx, scope, lease)
	}
	var project tidev1.Project
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return ctrl.Result{}, err
	}
	if string(project.UID) != scope.Spec.ProjectRef.UID || project.Spec.TopologyMode != tidev1.TopologyModeStages {
		return ctrl.Result{}, fmt.Errorf("stage Task deletion Project identity changed")
	}
	if err := r.stopDeletedStageTaskUnknownWork(ctx, scope, &project, lease); err != nil {
		if errors.Is(err, errStageTaskExecutionActive) {
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
	if err := r.stopDeletedStageTaskCheckUnknownWork(ctx, scope, &project, lease); err != nil {
		if errors.Is(err, errStageTaskCheckExecutionActive) {
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
	obligations, err := budget.OutstandingObligations(ctx, r.Deps.CompletionReader, jobs)
	if err != nil {
		return ctrl.Result{}, err
	}
	if !stageTaskHasDeletionReservation(scope) && len(obligations) > 0 {
		return ctrl.Result{}, fmt.Errorf("stage Task deletion found an unreserved Job")
	}
	if waiting, err := r.stopStageTaskExecutor(ctx, scope, jobs); err != nil || waiting {
		return ctrl.Result{RequeueAfter: time.Second}, err
	}
	if err := budget.FinishPendingUsage(ctx, r.Client, r.Deps.CompletionReader, &project); err != nil {
		return ctrl.Result{}, err
	}
	if e != nil && e.Reservation != nil {
		if err := r.finishDeletedStageTaskAttempt(ctx, scope); err != nil {
			return ctrl.Result{}, err
		}
		usage := pkgdispatch.Usage{CostUnknown: scope.Status.StageExecution.DispatchStartedAt != nil || scope.Status.StageExecution.State != stageExecutionFailed}
		if err := budget.RollUpExecutorUsage(ctx, r.Client, &project, scope, usage, scope.Status.StageExecution.ID); err != nil {
			return ctrl.Result{}, err
		}
		if lease == nil {
			return ctrl.Result{}, fmt.Errorf("task archive cleanup requires Project lease")
		}
		repo, err := openStageRepository(r.StageWorkspaceRoot, scope.Spec.ProjectRef.UID)
		if err != nil {
			return ctrl.Result{}, err
		}
		if err := r.archiveStageTaskSettlement(ctx, repo, scope, &project, lease); err != nil {
			return ctrl.Result{}, err
		}

	}
	if err := r.cleanupDeletedStageTaskCheck(ctx, scope, &project, lease); err != nil {
		if errors.Is(err, errStageTaskCheckExecutionActive) {
			return ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return ctrl.Result{}, err
	}
	return ctrl.Result{}, r.removeStageTaskAccountingProtection(ctx, scope, lease)
}

func (r *TaskReconciler) stageTaskOwnedJobs(ctx context.Context, scope *tidev1.Task) ([]batchv1.Job, error) {
	var list batchv1.JobList
	if err := r.Deps.CompletionReader.List(ctx, &list, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(list.Items) > 4096 || list.Continue != "" {
		return nil, fmt.Errorf("stage Task deletion Job scan exceeds bound")
	}
	var result []batchv1.Job
	for _, job := range list.Items {
		owner := metav1.GetControllerOf(&job)
		if owner != nil && owner.UID == scope.UID && owner.Kind == "Task" {
			result = append(result, job)
		}
	}
	return result, nil
}

func (r *TaskReconciler) stopStageTaskExecutor(ctx context.Context, scope *tidev1.Task, jobs []batchv1.Job) (bool, error) {
	e := scope.Status.StageExecution
	for i := range jobs {
		job := &jobs[i]
		if e == nil || job.Name != e.JobName {
			continue
		}
		if e.JobUID == "" && e.State != stageExecutionUnknown {
			patch := client.MergeFromWithOptions(scope.DeepCopy(), client.MergeFromWithOptimisticLock{})
			e.JobUID = string(job.UID)
			if e.State == stageExecutionRequested {
				e.State = stageExecutionRunning
			}
			if err := r.Status().Patch(ctx, scope, patch); err != nil {
				return false, err
			}
		}
		terminal := false
		for _, c := range job.Status.Conditions {
			if (c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed) && c.Status == corev1.ConditionTrue {
				terminal = true
			}
		}
		if !terminal {
			if !job.DeletionTimestamp.IsZero() {
				return true, nil
			}
			if err := r.Delete(ctx, job, client.Preconditions{UID: &job.UID, ResourceVersion: &job.ResourceVersion}, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
				return false, err
			}
			return true, nil
		}
	}
	if e == nil {
		return false, nil
	}
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return false, err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return false, fmt.Errorf("stage Task deletion Pod scan exceeds bound")
	}
	for _, pod := range pods.Items {
		owner := metav1.GetControllerOf(&pod)
		if owner == nil || owner.Kind != stageAccountingJobKind || owner.Name != e.JobName || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if e.JobUID == "" {
			return false, fmt.Errorf("stage Task deletion cannot identify remaining executor Pod")
		}
		if string(owner.UID) == e.JobUID {
			return true, nil
		}
	}
	return false, nil
}

func (r *TaskReconciler) finishDeletedStageTaskAttempt(ctx context.Context, scope *tidev1.Task) error {
	e := scope.Status.StageExecution
	if e.State == stageExecutionCompleted || e.State == stageExecutionFailed || e.State == stageExecutionUnknown {
		return nil
	}
	patch := client.MergeFromWithOptions(scope.DeepCopy(), client.MergeFromWithOptimisticLock{})
	e.State = stageExecutionUnknown
	if e.DispatchStartedAt == nil {
		e.State = stageExecutionFailed
	}
	now := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	for _, stamp := range []*metav1.Time{&e.RequestedAt, &e.Reservation.ReservedAt, e.DispatchStartedAt} {
		if stamp != nil && now.Before(stamp) {
			now = *stamp
		}
	}
	e.FinishedAt = &now
	return r.Status().Patch(ctx, scope, patch)
}

func (r *TaskReconciler) removeStageTaskAccountingProtection(ctx context.Context, scope *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	var fresh tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
		return client.IgnoreNotFound(err)
	}
	if fresh.UID != scope.UID || fresh.ResourceVersion != scope.ResourceVersion || fresh.DeletionTimestamp.IsZero() {
		return fmt.Errorf("stage Task changed before accounting finalizer removal")
	}
	if stageTaskNeedsCheckHistoryCleanup(&fresh) {
		project, err := r.stageTaskCompletionProject(ctx, &fresh)
		if err != nil {
			return err
		}
		if err := r.stopStageTaskCheckHistoryWork(ctx, &fresh, project, lease); err != nil {
			return err
		}
	}
	if fresh.Status.StageCheckExecution != nil {
		if err := r.verifyDeletedStageTaskCheck(ctx, &fresh, lease); err != nil {
			return err
		}
	}
	e := fresh.Status.StageExecution
	if e != nil && e.Reservation != nil && !e.Settled {
		return fmt.Errorf("stage Task reservation remains unsettled")
	}
	if e != nil && e.Reservation != nil {
		if lease == nil {
			return fmt.Errorf("task finalizer removal requires Project lease")
		}
		repo, err := openStageRepository(r.StageWorkspaceRoot, fresh.Spec.ProjectRef.UID)
		if err != nil {
			return err
		}
		if err := readStageTaskSettlement(ctx, repo, &fresh); err != nil {
			return err
		}
		project, err := r.stageTaskCompletionProject(ctx, &fresh)
		if err != nil {
			return err
		}
		if project.Status.Budget.PendingUsage != nil {
			return fmt.Errorf("task finalizer removal requires cleared Project transaction")
		}
		if err := lease.CheckProject(ctx, project); err != nil {
			return err
		}
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	controllerutil.RemoveFinalizer(&fresh, budget.StageTaskAccountingFinalizer)
	controllerutil.RemoveFinalizer(&fresh, taskFinalizer)
	return r.Patch(ctx, &fresh, patch)
}

func (r *TaskReconciler) stopDeletedStageTaskUnknownWork(ctx context.Context, scope *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	e := scope.Status.StageExecution
	if e == nil || e.State != stageExecutionUnknown || e.Reservation == nil || e.DispatchStartedAt == nil {
		return nil
	}
	if lease == nil {
		return fmt.Errorf("late Task deletion cleanup requires Project lease")
	}
	work, err := r.stageTaskUnknownWork(ctx, scope)
	if err != nil {
		return err
	}
	if len(work) == 0 {
		return nil
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, scope.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if _, err := stageadmission.ReadTaskExecutionInput(ctx, repo, scope); err != nil {
		return err
	}
	return r.stopStageTaskUnknownWork(ctx, scope, func(ctx context.Context) error { return lease.CheckProject(ctx, project) })
}
