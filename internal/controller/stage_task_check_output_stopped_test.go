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

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageTaskCheckOutputRequiresStoppedExecution(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"complete", "failed", "active Job", "terminal active count", "active Pod", "succeeded Pod", "failed Pod", "missing Job active Pod", "missing Job", "replacement Job", "wrong owner", "ambiguous Pod", "orphan Pod", "Job changed during scan", "truncated Pod scan", "stale Task"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			_, c, task, job := stageTaskCheckStartFixture(t)
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
			if scenario == "failed" {
				job.Status.Conditions[0].Type = batchv1.JobFailed
			}
			if scenario == "active Job" {
				job.Status.Conditions = nil
			}
			if scenario == "terminal active count" {
				job.Status.Active = 1
			}
			if scenario == "wrong owner" {
				job.OwnerReferences[0].UID = "other"
			}
			active := job.Status.Active
			conditions := append([]batchv1.JobCondition(nil), job.Status.Conditions...)
			if err := c.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			job.Status.Conditions, job.Status.Active = conditions, active
			if err := c.Status().Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			if scenario == "active Pod" || scenario == "succeeded Pod" || scenario == "failed Pod" || scenario == "missing Job active Pod" || scenario == "ambiguous Pod" || scenario == "orphan Pod" {
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "executor", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if scenario == "succeeded Pod" {
					pod.Status.Phase = corev1.PodSucceeded
				}
				if scenario == "failed Pod" {
					pod.Status.Phase = corev1.PodFailed
				}
				if scenario == "ambiguous Pod" {
					pod.OwnerReferences[0].UID = "other"
				}
				if scenario == "orphan Pod" {
					pod.OwnerReferences = nil
					pod.Labels = map[string]string{"batch.kubernetes.io/controller-uid": string(job.UID)}
				}
				if err := c.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing Job" || scenario == "missing Job active Pod" || scenario == "replacement Job" {
				if err := c.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
				if scenario == "replacement Job" {
					job.UID, job.ResourceVersion = "replacement", ""
					if err := c.Create(ctx, job); err != nil {
						t.Fatal(err)
					}
				}
			}
			if scenario == "stale Task" {
				task.ResourceVersion = "outdated"
			}
			reader := interceptor.NewClient(c, interceptor.Funcs{List: func(ctx context.Context, actual client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if err := actual.List(ctx, list, opts...); err != nil {
					return err
				}
				pods, ok := list.(*corev1.PodList)
				if !ok {
					return nil
				}
				if scenario == "truncated Pod scan" {
					pods.Continue = "more"
				}
				if scenario == "Job changed during scan" {
					job.Annotations = map[string]string{"changed": "true"}
					return actual.Update(ctx, job)
				}
				return nil
			}})
			r := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: reader}}
			err := r.checkStageTaskCheckOutputStopped(ctx, task)
			want := scenario == "complete" || scenario == "failed" || scenario == "missing Job" || scenario == "succeeded Pod" || scenario == "failed Pod"
			if (err == nil) != want {
				t.Fatalf("stopped proof %s: %v", scenario, err)
			}
		})
	}
}
