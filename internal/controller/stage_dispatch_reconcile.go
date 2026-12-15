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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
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
		if e.State == stageExecutionRunning && job.Spec.Suspend != nil && !*job.Spec.Suspend {
			// A watch on an activated Job needs only the same read-only
			// receipt and obligation checks as activation recovery. Never
			// contend for a dispatch lease or reissue credentials here.
			binder := stagePlannerJobBinder{Reader: r.APIReader}
			current, project, err := binder.readScope(ctx, scope)
			if err != nil {
				return true, ctrl.Result{}, err
			}
			return true, ctrl.Result{RequeueAfter: 30 * time.Second}, binder.observeActivated(ctx, current, project, &job)
		}
	}
	pvc := r.SharedPVCName
	if pvc == "" {
		pvc = defaultSharedPVCName
	}
	_, _, err := r.dispatchStagePlanner(ctx, scope, pvc)
	if err == stageadmission.ErrAdmissionLeaseBusy { //nolint:errorlint // joined cleanup failures must remain errors
		return true, ctrl.Result{RequeueAfter: time.Second}, nil
	}
	return true, ctrl.Result{RequeueAfter: 30 * time.Second}, err
}
