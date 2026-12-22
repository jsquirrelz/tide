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
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageUnboundTruncatedPods struct{ client.Reader }

func (r stageUnboundTruncatedPods) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := r.Reader.List(ctx, list, opts...); err != nil {
		return err
	}
	if pods, ok := list.(*corev1.PodList); ok {
		pods.Continue = "more"
	}
	return nil
}

func TestStageTaskUnboundAbsence(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"absent", stageAccountingJobKind, "owner", "modern label", "legacy label", "attempt label", "Task label only", "terminal Pod", "unrelated", "truncated", "stale"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			_, c, task, job := stageTaskStartFixture(t)
			task.Status.StageExecution.JobUID = ""
			task.Status.StageExecution.State = stageExecutionRequested
			if err := c.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if scenario != stageAccountingJobKind {
				if err := c.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "candidate", Namespace: task.Namespace}}
			switch scenario {
			case "owner", "terminal Pod":
				pod.OwnerReferences = []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: stageAccountingJobKind, Name: job.Name, UID: job.UID, Controller: new(true)}}
			case "modern label":
				pod.Labels = map[string]string{"batch.kubernetes.io/job-name": job.Name}
			case "legacy label":
				pod.Labels = map[string]string{"job-name": job.Name}
			case "attempt label":
				pod.Labels = map[string]string{"tideproject.k8s/task-uid": string(task.UID), "tideproject.k8s/attempt": "1"}
			case "Task label only":
				pod.Labels = map[string]string{"tideproject.k8s/task-uid": string(task.UID)}
			case "unrelated":
				pod.Labels = map[string]string{"tideproject.k8s/task-uid": string(task.UID), "tideproject.k8s/attempt": "2"}
			case "stale":
				task.ResourceVersion = "stale"
			}
			if scenario == "terminal Pod" {
				pod.Status.Phase = corev1.PodSucceeded
			}
			if err := c.Create(ctx, pod); err != nil {
				t.Fatal(err)
			}
			var reader client.Reader = c
			if scenario == "truncated" {
				reader = stageUnboundTruncatedPods{Reader: c}
			}
			r := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: reader}}
			err := r.checkUnboundStageTaskAbsent(ctx, task)
			valid := scenario == "absent" || scenario == "unrelated"
			if valid != (err == nil) {
				t.Fatal("unbound absence result", scenario, err)
			}
			var actual tidev1.Task
			if err := c.Get(ctx, client.ObjectKeyFromObject(task), &actual); err != nil {
				t.Fatal(err)
			}
			if actual.Status.StageExecution.JobUID != "" || actual.Status.StageExecution.State != stageExecutionRequested {
				t.Fatal("absence observation changed durable execution")
			}
		})
	}
}
