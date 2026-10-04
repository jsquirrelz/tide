package controller

import (
	"context"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Route only live attempts to dispatch. Terminal, missing and already captured
// work must reach cleanup/accounting even when new dispatch is unavailable.
func (r *StageReconciler) reconcileStagePlannerDispatch(ctx context.Context, scope *tidev1.Stage) (bool, ctrl.Result, error) {
	e := scope.Status.PlannerExecution
	if !r.PlannerDispatchEnabled || e == nil || e.Output != nil || e.State != stageExecutionRequested && e.State != stageExecutionRunning {
		return false, ctrl.Result{}, nil
	}
	if e.DispatchStartedAt != nil {
		var job batchv1.Job
		err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)
		if apierrors.IsNotFound(err) {
			return false, ctrl.Result{}, nil
		}
		if err != nil {
			return true, ctrl.Result{}, err
		}
		if isJobSucceeded(&job) || isJobFailed(&job) || !job.DeletionTimestamp.IsZero() {
			return false, ctrl.Result{}, nil
		}
	}
	pvc := r.SharedPVCName
	if pvc == "" {
		pvc = defaultSharedPVCName
	}
	_, _, err := r.dispatchStagePlanner(ctx, scope, pvc)
	return true, ctrl.Result{RequeueAfter: 30 * time.Second}, err
}
