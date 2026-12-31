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
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The existing development dispatch gate covers new independent check work.
// Completion remains reachable while that gate is disabled or admission holds.
func (r *TaskReconciler) reconcileStageTaskCheckDispatch(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	subject := task.Status.StageExecution
	if !r.StageTaskDispatchEnabled || subject == nil || subject.State != stageExecutionCompleted || !subject.Settled || subject.Output == nil {
		return false, ctrl.Result{}, nil
	}
	e := stageadmission.CurrentTaskCheck(task)
	// An expired clock never authorizes activation. Let completion own
	// active Jobs and prove suspension before retiring an unstarted one.
	if stageTaskCheckActivationExpired(e, r.stageTaskCheckNow()) {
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
	_, _, err := r.dispatchStageTaskCheck(ctx, task)
	if err != nil && e != nil && e.DispatchStartedAt != nil {
		_, _, cleanupErr := r.reconcileStageTaskCheckCompletion(withStageTaskProjectObservation(ctx), task)
		if cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
		}
	}
	return true, ctrl.Result{RequeueAfter: time.Second}, err
}
