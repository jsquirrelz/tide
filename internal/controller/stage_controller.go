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
	"path/filepath"
	"reflect"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	"sigs.k8s.io/controller-runtime/pkg/handler"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"
)

const stageProjectUIDIndex = "stage.controller.projectUID"
const stageParentUIDIndex = "stage.controller.parentUID"

// StageReconciler observes containing admission. Planning and execution remain
// disabled until their independent runtime gates have been qualified.
type StageReconciler struct {
	client.Client
	Scheme        *runtime.Scheme
	APIReader     client.Reader
	WorkspaceRoot string
	SharedPVCName string
	// PlannerDispatchEnabled remains false in production until runtime qualification.
	PlannerDispatchEnabled bool
	// OutcomeDispatchEnabled remains false in production until runtime qualification.
	OutcomeDispatchEnabled bool
	// OutcomeNow supplies the clock for original intent and loop admission.
	// Production uses time.Now when unset.
	OutcomeNow func() time.Time
	Deps       PlannerReconcilerDeps
}

// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=tideproject.k8s,resources=stages/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=projects,verbs=get;list;watch
// +kubebuilder:rbac:groups=tideproject.k8s,resources=tasks,verbs=get;list;watch;create;update;patch

func (r *StageReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	if r.APIReader == nil {
		return ctrl.Result{}, fmt.Errorf("stage controller requires an authoritative API reader")
	}
	var scope tidev1.Stage
	if err := r.APIReader.Get(ctx, req.NamespacedName, &scope); err != nil {
		return ctrl.Result{}, client.IgnoreNotFound(err)
	}
	if handled, result, err := r.reconcileStageOutcomeCompletion(ctx, &scope); handled || err != nil {
		if err != nil {
			err = errors.Join(err, r.invalidateUnverifiedStageAcceptance(ctx, &scope))
		}
		return result, err
	}
	if !scope.DeletionTimestamp.IsZero() {
		return r.reconcileStageDeletion(ctx, &scope)
	}
	if !controllerutil.ContainsFinalizer(&scope, budget.StageAccountingFinalizer) {
		patch := client.MergeFromWithOptions(scope.DeepCopy(), client.MergeFromWithOptimisticLock{})
		controllerutil.AddFinalizer(&scope, budget.StageAccountingFinalizer)
		if err := r.Patch(ctx, &scope, patch); err != nil {
			return ctrl.Result{}, err
		}
	}
	if handled, result, err := r.reconcileStagePlannerDispatch(ctx, &scope); handled || err != nil {
		return result, err
	}
	if handled, result, err := r.reconcileStagePlannerRecovery(ctx, &scope); handled || err != nil {
		return result, err
	}
	if handled, err := r.recoverMissingStageJob(ctx, &scope); handled || err != nil {
		return ctrl.Result{}, err
	}
	original := scope.DeepCopy()
	condition := metav1.Condition{Type: "ContainingAdmissionReady", Status: metav1.ConditionFalse, Reason: "ContainingAdmissionUnverified", ObservedGeneration: scope.Generation}
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, &scope)
	if err == nil && ancestry.Project.Status.StageRootAdmission == nil {
		condition.Reason = "AwaitingContainingAdmission"
		condition.Message = "The Project root revision is not sealed"
	} else {
		if err == nil {
			err = r.verifyContainingAdmission(ctx, &scope)
		}
		if err == nil {
			condition.Status = metav1.ConditionTrue
			condition.Reason = "ContainingAdmissionVerified"
			condition.Message = "Current containing revisions match their committed manifests and complete child UID seals"
		} else {
			condition.Message = err.Error()
		}
	}
	meta.SetStatusCondition(&scope.Status.Conditions, condition)
	if condition.Status != metav1.ConditionTrue {
		meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "PlannerIntentReady", Status: metav1.ConditionFalse, Reason: "ContainingAdmissionUnverified", Message: "Planning preparation waits for containing admission", ObservedGeneration: scope.Generation})
	}
	runtimeMessage := "Stage planning and execution are not enabled"
	if r.PlannerDispatchEnabled {
		runtimeMessage = "Stage execution and acceptance are not enabled"
	}
	runtimeMessage = stageRuntimeReadinessMessage(&scope, condition, runtimeMessage)
	meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageRuntimeUnavailable", Message: runtimeMessage, ObservedGeneration: scope.Generation})
	scope.Status.ObservedGeneration = scope.Generation
	if !reflect.DeepEqual(original.Status, scope.Status) {
		var fresh tidev1.Stage
		if err := r.APIReader.Get(ctx, req.NamespacedName, &fresh); err != nil {
			return ctrl.Result{}, err
		}
		if fresh.UID != original.UID || fresh.ResourceVersion != original.ResourceVersion || !fresh.DeletionTimestamp.IsZero() {
			return ctrl.Result{}, fmt.Errorf("stage changed before admission observation")
		}
		fresh.Status = scope.Status
		if err := r.Status().Update(ctx, &fresh); err != nil {
			return ctrl.Result{}, err
		}
		scope = fresh
	}
	if condition.Status == metav1.ConditionTrue {
		if scope.Spec.Plan != nil {
			return r.reconcileStageOutcomeIntent(ctx, &scope)
		}
		return r.reconcileStagePlannerIntent(ctx, &scope)
	}
	// Watches promptly invalidate observations; bounded polling recovers missed
	// notifications and newly available Git objects. Conditions never authorize Jobs.
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}

func stageRuntimeReadinessMessage(scope *tidev1.Stage, containing metav1.Condition, fallback string) string {
	if containing.Status == metav1.ConditionTrue && scope.Spec.Plan != nil {
		// Outcome observation owns this readiness message on the planned route.
		// Admission still publishes fail-closed readiness before preparation.
		return "Independent Stage outcome execution and acceptance await runtime qualification"
	}
	return fallback
}

func (r *StageReconciler) verifyContainingAdmission(ctx context.Context, scope *tidev1.Stage) error {
	repo, err := r.stageRepository(scope)
	if err != nil {
		return err
	}
	return stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, scope)
}

func (r *StageReconciler) stageRepository(scope *tidev1.Stage) (*gogit.Repository, error) {
	return openStageRepository(r.WorkspaceRoot, scope.Spec.ProjectRef.UID)
}

func openStageRepository(workspaceRoot, uid string) (*gogit.Repository, error) {
	if !filepath.IsAbs(workspaceRoot) || uid == "" || uid == "." || uid == ".." || strings.ContainsAny(uid, "/\\") {
		return nil, fmt.Errorf("stage workspace requires an absolute root and valid Project UID")
	}
	repo, err := gogit.PlainOpen(filepath.Join(workspaceRoot, uid, "workspace", "repo.git"))
	if err != nil {
		return nil, fmt.Errorf("open Stage workspace: %w", err)
	}
	return repo, nil
}

func (r *StageReconciler) relatedStages(ctx context.Context, object client.Object) []reconcile.Request {
	index := stageParentUIDIndex
	if _, ok := object.(*tidev1.Project); ok {
		index = stageProjectUIDIndex
	}
	var children tidev1.StageList
	if err := r.List(ctx, &children, client.InNamespace(object.GetNamespace()), client.MatchingFields{index: string(object.GetUID())}); err != nil {
		log.FromContext(ctx).Error(err, "could not list related Stages")
		return nil
	}
	requests := make([]reconcile.Request, 0, len(children.Items))
	for n := range children.Items {
		requests = append(requests, reconcile.Request{NamespacedName: client.ObjectKeyFromObject(&children.Items[n])})
	}
	return requests
}

func (r *StageReconciler) SetupWithManager(mgr ctrl.Manager) error {
	if r.APIReader == nil {
		r.APIReader = mgr.GetAPIReader()
	}
	for index, extract := range map[string]client.IndexerFunc{
		stageProjectUIDIndex: func(obj client.Object) []string { return []string{obj.(*tidev1.Stage).Spec.ProjectRef.UID} },
		stageParentUIDIndex:  func(obj client.Object) []string { return []string{obj.(*tidev1.Stage).Spec.ParentRef.UID} },
	} {
		if err := mgr.GetFieldIndexer().IndexField(context.Background(), &tidev1.Stage{}, index, extract); err != nil {
			return err
		}
	}
	return ctrl.NewControllerManagedBy(mgr).
		For(&tidev1.Stage{}).
		Owns(&batchv1.Job{}).
		Watches(&tidev1.Project{}, handler.EnqueueRequestsFromMapFunc(r.relatedStages)).
		Watches(&tidev1.Stage{}, handler.EnqueueRequestsFromMapFunc(r.relatedStages)).
		Watches(&tidev1.Task{}, handler.EnqueueRequestsFromMapFunc(r.taskContainingStage)).
		Named("stage").Complete(r)
}
