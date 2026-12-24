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

// stageKind is the API kind of a Stage in owner and scope references.
const stageKind = "Stage"
const stageAccountingJobKind = "Job"
const stageExecutionRequested = "Requested"
const stageExecutionCompleted = "Completed"

const stageExecutionUnknown = "Unknown"
const stageExecutionFailed = "Failed"
const stageExecutionRunning = "Running"

func (r *StageReconciler) reconcileStageDeletion(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(scope, budget.StageAccountingFinalizer) || scope.Status.PlannerExecution == nil || scope.Status.PlannerExecution.Reservation == nil {
		return r.cleanupStageAccounting(ctx, scope)
	}
	var project tidev1.Project
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return ctrl.Result{}, err
	}
	if string(project.UID) != scope.Spec.ProjectRef.UID {
		return ctrl.Result{}, fmt.Errorf("stage cleanup Project identity changed")
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "stage-deletion"}).AcquireForCleanup(ctx, &project, string(uuid.NewUUID()))
	if err != nil {
		return ctrl.Result{}, err
	}
	var result ctrl.Result
	err = lease.Run(ctx, func(workCtx context.Context) error {
		var fresh tidev1.Stage
		if err := r.APIReader.Get(workCtx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
			return client.IgnoreNotFound(err)
		}
		if fresh.UID != scope.UID || fresh.Spec.ProjectRef != scope.Spec.ProjectRef || fresh.DeletionTimestamp.IsZero() {
			return fmt.Errorf("stage changed before coordinated cleanup")
		}
		if err := lease.Check(workCtx); err != nil {
			return err
		}
		var cleanupErr error
		result, cleanupErr = r.cleanupStageAccounting(workCtx, &fresh)
		return cleanupErr
	})
	return result, err
}

func (r *StageReconciler) cleanupStageAccounting(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	if !controllerutil.ContainsFinalizer(scope, budget.StageAccountingFinalizer) {
		return ctrl.Result{}, nil
	}
	jobs, err := r.stageOwnedJobs(ctx, scope)
	if err != nil {
		return ctrl.Result{}, err
	}
	e := scope.Status.PlannerExecution
	if len(jobs) == 0 && (e == nil || e.Reservation == nil) {
		return ctrl.Result{}, r.removeStageAccountingProtection(ctx, scope)
	}
	var project tidev1.Project
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return ctrl.Result{}, err
	}
	if string(project.UID) != scope.Spec.ProjectRef.UID || project.Spec.TopologyMode != tidev1.TopologyModeStages {
		return ctrl.Result{}, fmt.Errorf("stage deletion Project identity changed")
	}
	obligations, err := budget.OutstandingObligations(ctx, r.APIReader, jobs)
	if err != nil {
		return ctrl.Result{}, err
	}
	if (e == nil || e.Reservation == nil) && len(obligations) > 0 {
		return ctrl.Result{}, fmt.Errorf("stage deletion found an unreserved Job")
	}
	if waiting, err := r.stopStagePlanner(ctx, scope, jobs); err != nil || waiting {
		return ctrl.Result{RequeueAfter: time.Second}, err
	}
	if err := budget.FinishPendingUsage(ctx, r.Client, r.APIReader, &project); err != nil {
		return ctrl.Result{}, err
	}
	if e != nil && e.Reservation != nil {
		if err := r.finishDeletedStageAttempt(ctx, scope); err != nil {
			return ctrl.Result{}, err
		}
		usage := pkgdispatch.Usage{CostUnknown: scope.Status.PlannerExecution.DispatchStartedAt != nil || scope.Status.PlannerExecution.State != stageExecutionFailed}
		if err := budget.RollUpPlannerUsage(ctx, r.Client, &project, scope, usage, scope.Status.PlannerExecution.ID); err != nil {
			return ctrl.Result{}, err
		}
		if err := budget.ReleaseStageBypassClaim(ctx, r.APIReader, r.Client, scope); err != nil {
			return ctrl.Result{}, err
		}
		r.Deps.Reservations.Release(scope.Status.PlannerExecution.ID)
	}
	return ctrl.Result{}, r.removeStageAccountingProtection(ctx, scope)
}

func (r *StageReconciler) stageOwnedJobs(ctx context.Context, scope *tidev1.Stage) ([]batchv1.Job, error) {
	var list batchv1.JobList
	if err := r.APIReader.List(ctx, &list, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(list.Items) > 4096 || list.Continue != "" {
		return nil, fmt.Errorf("stage deletion Job scan exceeds bound")
	}
	var result []batchv1.Job
	for _, job := range list.Items {
		owner := metav1.GetControllerOf(&job)
		if owner != nil && owner.UID == scope.UID && owner.Kind == stageKind {
			result = append(result, job)
		}
	}
	return result, nil
}

func (r *StageReconciler) stopStagePlanner(ctx context.Context, scope *tidev1.Stage, jobs []batchv1.Job) (bool, error) {
	e := scope.Status.PlannerExecution
	for i := range jobs {
		job := &jobs[i]
		if e == nil || job.Name != e.JobName {
			continue
		}
		if e.JobUID == "" {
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
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return false, err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return false, fmt.Errorf("stage deletion Pod scan exceeds bound")
	}
	for _, pod := range pods.Items {
		owner := metav1.GetControllerOf(&pod)
		if owner == nil || owner.Kind != stageAccountingJobKind || owner.Name != e.JobName || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if e.JobUID == "" {
			return false, fmt.Errorf("stage deletion cannot identify remaining planner Pod")
		}
		if string(owner.UID) == e.JobUID {
			return true, nil
		}
	}
	return false, nil
}

func (r *StageReconciler) finishDeletedStageAttempt(ctx context.Context, scope *tidev1.Stage) error {
	e := scope.Status.PlannerExecution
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

func (r *StageReconciler) removeStageAccountingProtection(ctx context.Context, scope *tidev1.Stage) error {
	var fresh tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
		return client.IgnoreNotFound(err)
	}
	if fresh.UID != scope.UID || fresh.ResourceVersion != scope.ResourceVersion || fresh.DeletionTimestamp.IsZero() {
		return fmt.Errorf("stage changed before accounting finalizer removal")
	}
	e := fresh.Status.PlannerExecution
	if e != nil && e.Reservation != nil && !e.Settled {
		return fmt.Errorf("stage reservation remains unsettled")
	}
	if outcome := fresh.Status.VerificationExecution; outcome != nil && outcome.Reservation != nil {
		if !outcome.Settled {
			return fmt.Errorf("stage outcome reservation remains unsettled")
		}
		repo, err := r.stageRepository(&fresh)
		if err != nil {
			return err
		}
		if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, &fresh); err != nil {
			return err
		}
		if err := r.checkStageOutcomeSettlementStopped(ctx, &fresh); err != nil {
			return err
		}
	}
	patch := client.MergeFromWithOptions(fresh.DeepCopy(), client.MergeFromWithOptimisticLock{})
	controllerutil.RemoveFinalizer(&fresh, budget.StageAccountingFinalizer)
	return r.Patch(ctx, &fresh, patch)
}
