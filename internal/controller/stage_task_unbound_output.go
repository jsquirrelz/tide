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
	"strconv"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Without a recorded Job UID, neither a remaining Job nor any candidate Pod
// proves absence. Even a terminal candidate Pod requires separate identification
// or cleanup. This path never adopts a Job, fabricates a UID or creates work.
func (r *TaskReconciler) checkUnboundStageTaskAbsent(ctx context.Context, expected *tidev1.Task) error {
	task, err := r.stageTaskDispatchedIdentity(ctx, expected)
	if err != nil {
		return err
	}
	e := task.Status.StageExecution
	if e.JobUID != "" || e.Output != nil || e.State != stageExecutionRequested && e.State != stageExecutionUnknown {
		return fmt.Errorf("unbound Task recovery requires uncertain creation identity")
	}
	return r.checkStageTaskWorkAbsent(ctx, task)
}

// The caller authenticates either a creation intent without a bound UID or
// an interrupted preparation. In both cases even a terminal Pod needs review.
func (r *TaskReconciler) checkStageTaskWorkAbsent(ctx context.Context, task *tidev1.Task) error {
	e := task.Status.StageExecution
	absent := func() error {
		var job batchv1.Job
		err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("unbound Task Job requires identification before accounting recovery")
	}
	if err := absent(); err != nil {
		return err
	}
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(task.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return fmt.Errorf("unbound Task Pod scan exceeds bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		named := owner != nil && owner.Name == e.JobName || pod.Labels["batch.kubernetes.io/job-name"] == e.JobName || pod.Labels["job-name"] == e.JobName
		attempt := pod.Labels["tideproject.k8s/task-uid"] == string(task.UID) && (pod.Labels["tideproject.k8s/attempt"] == "" || pod.Labels["tideproject.k8s/attempt"] == strconv.FormatInt(int64(e.Attempt), 10))
		if named || attempt {
			return fmt.Errorf("%w: unbound Task Pod requires identification or cleanup", errStageTaskExecutionActive)
		}
	}
	if err := (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, task); err != nil {
		return err
	}
	return absent()
}
