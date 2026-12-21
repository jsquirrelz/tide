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
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

func (r *StageReconciler) prepareStageOutcomeIntent(ctx context.Context, scope *tidev1.Stage) (*tidev1.Stage, error) {
	if !r.OutcomeDispatchEnabled {
		return nil, fmt.Errorf("stage outcome dispatch remains disabled pending runtime qualification")
	}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return nil, err
	}
	lease, err := acquireStageWork(ctx, "outcome-preparation", r.APIReader, r.Client, ancestry.Project)
	if err != nil {
		return nil, err
	}
	var result *tidev1.Stage
	err = lease.Run(ctx, func(ctx context.Context) error {
		repo, err := r.stageRepository(scope)
		if err != nil {
			return err
		}
		result, err = r.prepareStageOutcomeWithLease(ctx, repo, scope, lease)
		return err
	})
	return result, err
}

func (r *StageReconciler) reconcileStageOutcomeIntent(ctx context.Context, scope *tidev1.Stage) (ctrl.Result, error) {
	condition := metav1.Condition{Type: "OutcomeIntentReady", Status: metav1.ConditionFalse, Reason: "OutcomeIntentHeld", ObservedGeneration: scope.Generation}
	observed := scope
	dispatchCondition := metav1.Condition{Type: "OutcomeDispatchReady", Status: metav1.ConditionFalse, Reason: outcomeDispatchDisabledReason, Message: "Independent Stage outcome dispatch is disabled in this manager", ObservedGeneration: scope.Generation}
	strictFence := true
	var workErr error
	if r.OutcomeDispatchEnabled {
		dispatchCondition.Reason = outcomeDispatchHeldReason
		dispatchCondition.Message = "Independent Stage outcome dispatch requires an eligible outcome intent"
	}
	if !r.OutcomeDispatchEnabled {
		condition.Reason = outcomeDispatchDisabledReason
		condition.Message = "Independent Stage outcome dispatch is disabled in this manager"
	} else if r.stageOutcomeDispatchConfigured() {
		prepared, bound, _, err := r.prepareAndDispatchStageOutcome(ctx, scope)
		workErr = err
		if prepared == nil {
			condition.Message = err.Error()
		} else {
			condition.Status = metav1.ConditionTrue
			condition.Reason = "OutcomeIntentRecorded"
			condition.Message = "Immutable accepted-child input and independent outcome attempt are recorded"
			observed = prepared
			if err != nil {
				dispatchCondition.Reason = outcomeDispatchHeldReason
				dispatchCondition.Message = err.Error()
				strictFence = false
			} else {
				observed = bound
				dispatchCondition.Status = metav1.ConditionTrue
				dispatchCondition.Reason = "OutcomeJobStarted"
				dispatchCondition.Message = "Independent read-only Stage outcome Job is bound and activated; acceptance remains pending"
			}
		}
	} else if prepared, err := r.prepareStageOutcomeIntent(ctx, scope); err != nil {
		workErr = err
		condition.Message = err.Error()
	} else {
		condition.Status = metav1.ConditionTrue
		condition.Reason = "OutcomeIntentRecorded"
		condition.Message = "Immutable accepted-child input and independent outcome attempt are recorded"
		observed, dispatchCondition, strictFence = r.observeStageOutcomeDispatch(ctx, prepared)
	}
	var fresh tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(scope), &fresh); err != nil {
		return ctrl.Result{}, err
	}
	if fresh.UID != scope.UID || !fresh.DeletionTimestamp.IsZero() {
		return ctrl.Result{}, fmt.Errorf("stage changed during outcome preparation")
	}
	if fresh.Generation != scope.Generation {
		return ctrl.Result{}, stageadmission.ObservationChanged("stage changed during outcome preparation")
	}
	if condition.Status == metav1.ConditionTrue && (fresh.Status.VerificationExecution == nil || fresh.Status.VerificationExecution.ID != observed.Status.VerificationExecution.ID || strictFence && fresh.ResourceVersion != observed.ResourceVersion) {
		return ctrl.Result{}, fmt.Errorf("stage changed after outcome preparation")
	}
	before := fresh.DeepCopy()
	ready := r.pendingStageReadiness(&fresh, metav1.Condition{Status: metav1.ConditionTrue})
	condition, _ = preserveHeldConditionOnContention(fresh.Status.Conditions, condition, "Ready", ready.Reason, workErr)
	meta.SetStatusCondition(&fresh.Status.Conditions, condition)
	meta.SetStatusCondition(&fresh.Status.Conditions, dispatchCondition)
	meta.SetStatusCondition(&fresh.Status.Conditions, ready)
	if !reflect.DeepEqual(before.Status, fresh.Status) {
		if err := r.Status().Update(ctx, &fresh); err != nil {
			return ctrl.Result{}, err
		}
	}
	return stageOutcomeIntentResult(workErr)
}

// A declared outcome returns to the reconcile exit, which polls it and names it
// in the Waiting condition. Other recorded holds keep the polling interval; a
// contended Lease joined with an independent failure remains an error.
func stageOutcomeIntentResult(workErr error) (ctrl.Result, error) {
	workErr = prerequisiteOutcome(workErr)
	if _, ok := stageadmission.OutcomeOf(workErr); ok || errors.Is(workErr, stageadmission.ErrAdmissionLeaseBusy) {
		// A declared outcome polls at the exit; contention joined with a failure stays one.
		return ctrl.Result{}, workErr
	}
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

// A failed dispatch may have durably protected money, creation intent or Job UID.
// Observe its current own attempt before publishing held status; never undo it.
func (r *StageReconciler) observeStageOutcomeDispatch(ctx context.Context, prepared *tidev1.Stage) (*tidev1.Stage, metav1.Condition, bool) {
	condition := metav1.Condition{Type: "OutcomeDispatchReady", Status: metav1.ConditionFalse, Reason: "OutcomeDispatchNotConfigured", Message: "Outcome worker admission and transport configuration are required", ObservedGeneration: prepared.Generation}
	if !r.stageOutcomeDispatchConfigured() {
		return prepared, condition, true
	}
	bound, _, err := r.dispatchStageOutcome(ctx, prepared)
	if err != nil {
		condition.Reason = outcomeDispatchHeldReason
		condition.Message = err.Error()
		return prepared, condition, false
	}
	condition.Status = metav1.ConditionTrue
	condition.Reason = "OutcomeJobStarted"
	condition.Message = "Independent read-only Stage outcome Job is bound and activated; acceptance remains pending"
	return bound, condition, true
}

// Task acceptance, settlement and replacement notifications wake the exact
// original containing Stage, matched in the informer cache. Current sealed
// input supplies authority later.
func (r *StageReconciler) taskContainingStage(ctx context.Context, object client.Object) []reconcile.Request {
	task, ok := object.(*tidev1.Task)
	if !ok || task.Spec.StageRef == nil || task.Spec.ProjectRef == nil || task.Spec.PlanRef != "" {
		return nil
	}
	var parent tidev1.Stage
	if err := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent); err != nil {
		return nil
	}
	if string(parent.UID) != task.Spec.StageRef.UID || parent.Spec.ProjectRef != *task.Spec.ProjectRef || parent.UID == "" {
		return nil
	}
	return []reconcile.Request{{NamespacedName: client.ObjectKeyFromObject(&parent)}}
}

// Historical settlement and publication run before new outcome admission.
func (r *StageReconciler) reconcileStagePlannerRecovery(ctx context.Context, scope *tidev1.Stage) (bool, ctrl.Result, error) {
	handled, err := r.recoverStagePlannerOutput(ctx, scope)
	if !handled && err == nil {
		return false, ctrl.Result{}, nil
	}
	// Expected Project Lease contention must not accumulate failure backoff
	// while Tasks settle. Joined recovery or cleanup failures remain errors.
	if err == stageadmission.ErrAdmissionLeaseBusy {
		return true, ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return true, ctrl.Result{}, err
	}
	if err := r.publishRecoveredStagePlan(ctx, scope); err != nil {
		if err == errProjectVerificationHeld { //nolint:errorlint // joined projection or lease release errors must propagate
			return true, ctrl.Result{RequeueAfter: 30 * time.Second}, nil
		}
		if err == stageadmission.ErrAdmissionLeaseBusy {
			return true, ctrl.Result{RequeueAfter: time.Second}, nil
		}
		return true, ctrl.Result{}, err
	}
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
		return true, ctrl.Result{}, err
	}
	if current.UID != scope.UID || !current.DeletionTimestamp.IsZero() {
		return true, ctrl.Result{}, fmt.Errorf("stage changed after planner recovery")
	}
	if current.Spec.Plan != nil && current.Status.AdmittedRevision != nil && current.Status.PlannerExecution != nil && current.Status.PlannerExecution.Settled {
		result, err := r.reconcileStageOutcomeIntent(ctx, &current)
		return true, result, err
	}
	return true, ctrl.Result{}, nil
}
