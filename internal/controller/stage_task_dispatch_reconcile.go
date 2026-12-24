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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Route only new preparation and current-window suspended Jobs to admission. Activated,
// terminal, deleting and missing Jobs reach completion regardless of this gate.
func (r *TaskReconciler) reconcileStageTaskDispatch(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	e := task.Status.StageExecution
	if stageTaskActivationExpired(e, time.Now()) {
		return false, ctrl.Result{}, nil
	}
	if !r.StageTaskDispatchEnabled {
		return false, ctrl.Result{}, nil
	}
	if e != nil {
		if e.Output != nil || e.Settled || e.State != stageExecutionRequested && e.State != stageExecutionRunning {
			return false, ctrl.Result{}, nil
		}
		if e.DispatchStartedAt != nil {
			if r.Deps.CompletionReader == nil {
				return false, ctrl.Result{}, nil
			}
			var job batchv1.Job
			err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)
			if apierrors.IsNotFound(err) {
				return false, ctrl.Result{}, nil
			}
			if err != nil {
				return true, ctrl.Result{}, err
			}
			if isJobSucceeded(&job) || isJobFailed(&job) || !job.DeletionTimestamp.IsZero() || job.Spec.Suspend == nil || !*job.Spec.Suspend {
				return false, ctrl.Result{}, nil
			}
		}
	}
	_, _, err := r.dispatchStageTask(ctx, task)
	if err != nil && e != nil && e.DispatchStartedAt != nil {
		// A new-admission hold cannot strand the accounting identity of a
		// suspended Job whose creation response was lost.
		_, _, cleanupErr := r.reconcileStageTaskCompletion(withStageTaskProjectObservation(ctx), task)
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}
	return true, ctrl.Result{RequeueAfter: time.Second}, err
}
