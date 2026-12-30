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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// recoverMissingStageJob settles uncertain execution without granting dispatch
// authority. It runs before current-plan/hold checks so old obligations recover
// even when the desired graph or credentials have changed.
func (r *StageReconciler) recoverMissingStageJob(ctx context.Context, expected *tidev1.Stage) (bool, error) {
	e := expected.Status.PlannerExecution
	if e == nil || e.Reservation == nil || e.DispatchStartedAt == nil || e.Output != nil || e.State != stageExecutionRequested && e.State != stageExecutionRunning && e.State != stageExecutionUnknown {
		return false, nil
	}
	if r.Deps.Reservations == nil {
		return true, fmt.Errorf("stage recovery requires reservation storage")
	}
	var project tidev1.Project
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: expected.Namespace, Name: expected.Spec.ProjectRef.Name}, &project); err != nil {
		return true, err
	}
	if expected.Spec.ProjectRef != (tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}) || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return true, fmt.Errorf("stage recovery Project identity or protection changed")
	}
	var job batchv1.Job
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: expected.Namespace, Name: e.JobName}, &job); err == nil {
		if e.State != stageExecutionUnknown {
			return false, nil
		}
	} else if !apierrors.IsNotFound(err) {
		return true, err
	}
	if err := r.stagePlannerWorkActive(ctx, expected); err != nil {
		return true, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "planner-missing-job"}).AcquireForCleanup(ctx, &project, string(uuid.NewUUID()))
	if err != nil {
		return true, err
	}
	err = lease.Run(ctx, func(workCtx context.Context) error {
		var current tidev1.Stage
		if err := r.APIReader.Get(workCtx, client.ObjectKeyFromObject(expected), &current); err != nil {
			return err
		}
		if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || current.Spec.ProjectRef != expected.Spec.ProjectRef || !current.DeletionTimestamp.IsZero() || !slices.Contains(current.Finalizers, budget.StageAccountingFinalizer) {
			return fmt.Errorf("stage changed before missing Job recovery")
		}
		check := func(ctx context.Context, scope *tidev1.Stage, _ *tidev1.StagePlannerExecution) error {
			if err := lease.Check(ctx); err != nil {
				return err
			}
			// Once Unknown is durable, preserve its terminal receipt even if the
			// original Job appears later. Accounting still waits for it to stop.
			if e.State == stageExecutionUnknown {
				return r.checkStageOutputStopped(ctx, scope)
			}
			return r.checkStageJobAbsent(ctx, scope)
		}
		next := missingStageExecution(current.Status.PlannerExecution)
		terminal, err := (stageadmission.PlannerExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(workCtx, &current, next)
		if err != nil {
			return err
		}
		if err := budget.FinishPendingUsage(workCtx, r.Client, r.APIReader, &project); err != nil {
			return err
		}
		if err := check(workCtx, terminal, next); err != nil {
			return err
		}
		return r.finishMissingStagePlannerSettlement(workCtx, terminal, &project, lease)
	})
	return true, err
}

// stagePlannerWorkActive returns the ExecutionActive wait when a lock-free read
// finds the original planner Job or Pod still running. Recovery can only wait
// for it, and the Stage's Owns(Job) watch reports the stop, so the wait takes
// no Project Lease. Every check repeats under the Lease before any write.
func (r *StageReconciler) stagePlannerWorkActive(ctx context.Context, scope *tidev1.Stage) error {
	stopped := r.checkStageJobAbsent
	if scope.Status.PlannerExecution.State == stageExecutionUnknown {
		stopped = r.checkStageOutputStopped
	}
	if err := stopped(ctx, scope); errors.Is(err, errStagePlannerExecutionActive) {
		return err
	}
	return nil
}

func (r *StageReconciler) finishMissingStagePlannerSettlement(ctx context.Context, terminal *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	// An unavailable archive must not strand accounting. Only a verified
	// input may lower the fallback. Archive publication below still requires
	// that input and keeps the reservation protected on failure.
	var pin *dispatch.InferenceEndpoint
	if repo, err := r.stageRepository(terminal); err == nil {
		if input, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, terminal); err == nil {
			pin = input.Provider.Endpoint
		}
	}
	if err := budget.RollUpStageUsage(ctx, r.Client, project, terminal, dispatch.Usage{CostUnknown: true}, terminal.Status.PlannerExecution.ID, "", pin); err != nil {
		return err
	}
	if err := r.archiveStagePlannerSettlement(ctx, terminal, project, lease); err != nil {
		return err
	}
	if err := lease.Check(ctx); err != nil {
		return err
	}
	if err := budget.ReleaseStageBypassClaim(ctx, r.APIReader, r.Client, terminal); err != nil {
		return err
	}
	r.Deps.Reservations.Release(terminal.Status.PlannerExecution.ID)
	return nil
}

func (r *StageReconciler) checkStageJobAbsent(ctx context.Context, scope *tidev1.Stage) error {
	e := scope.Status.PlannerExecution
	var job batchv1.Job
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job); err == nil {
		return fmt.Errorf("stage Job appeared during missing Job recovery")
	} else if !apierrors.IsNotFound(err) {
		return err
	}
	return r.checkStagePlannerPodsStopped(ctx, scope)
}

func (r *StageReconciler) checkStagePlannerPodsStopped(ctx context.Context, scope *tidev1.Stage) error {
	e := scope.Status.PlannerExecution
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return fmt.Errorf("stage recovery Pod scan exceeded bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		if owner == nil || owner.Name != e.JobName && (e.JobUID == "" || string(owner.UID) != e.JobUID) {
			continue
		}
		if owner.APIVersion != "batch/v1" || owner.Kind != stageAccountingJobKind || owner.Name != e.JobName || e.JobUID != "" && string(owner.UID) != e.JobUID {
			return fmt.Errorf("stage recovery Pod ownership is ambiguous")
		}
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			return fmt.Errorf("%w: stage recovery waits for remaining planner Pod", errStagePlannerExecutionActive)
		}
	}
	return nil
}

func missingStageExecution(execution *tidev1.StagePlannerExecution) *tidev1.StagePlannerExecution {
	next := execution.DeepCopy()
	if next.State != stageExecutionUnknown {
		next.State = stageExecutionUnknown
		now := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		for _, lower := range []*metav1.Time{&next.RequestedAt, &next.Reservation.ReservedAt, next.DispatchStartedAt} {
			if now.Before(lower) {
				now = *lower
			}
		}
		next.FinishedAt = &now
	}
	return next
}
