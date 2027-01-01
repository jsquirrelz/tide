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

package podreceipt

import (
	"context"
	"strings"
	"testing"
	"time"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func fixture(t *testing.T) (*batchv1.Job, *corev1.Pod, *runtime.Scheme, *tide.Task) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{batchv1.AddToScheme, corev1.AddToScheme, tide.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	yes := true
	task := &tide.Task{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", UID: "task", Name: "source"}}
	task.Spec.StageRef = &tide.TaskStageRef{UID: "stage"}
	name := "tide-stage-task-" + strings.Repeat("b", 40)
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Namespace: "ns", Name: name, UID: "job", Labels: map[string]string{
		"tideproject.k8s/role": "executor", "tideproject.k8s/task-uid": "task", "tideproject.k8s/project-uid": "project", "tideproject.k8s/attempt": "1"},
		Annotations:     map[string]string{"tideproject.k8s/usage-acknowledgement": "job/project/task/" + name},
		OwnerReferences: []metav1.OwnerReference{{Kind: "Task", Name: "source", UID: "task", Controller: &yes, APIVersion: tide.GroupVersion.String()}}}}
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: metav1.NewTime(time.Now().Add(-2 * time.Hour))}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "worker", Namespace: "ns", UID: "pod",
		OwnerReferences: []metav1.OwnerReference{{Kind: "Job", APIVersion: "batch/v1", UID: "job", Name: name, Controller: &yes}},
		Labels:          map[string]string{"batch.kubernetes.io/controller-uid": "job", "tideproject.k8s/role": "executor"}}}
	pod.Spec.Containers = []corev1.Container{{Name: "subagent", Env: []corev1.EnvVar{{Name: "PRIVATE", Value: "never-copy"}}}}
	pod.Status.Phase = corev1.PodSucceeded
	pod.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "subagent", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Message: "evidence"}}}}
	return job, pod, scheme, task
}

func TestCompactReadback(t *testing.T) {
	job, pod, s, task := fixture(t)
	ctx := t.Context()
	blocked := true
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(job, pod, task).WithInterceptorFuncs(interceptor.Funcs{
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			o := (&client.DeleteOptions{}).ApplyOptions(opts)
			if o.Preconditions == nil || *o.Preconditions.UID != pod.UID || *o.Preconditions.ResourceVersion == "" {
				t.Fatal("missing identity fence")
			}
			if blocked {
				return context.Canceled
			}
			return c.Delete(ctx, obj, opts...)
		},
	}).Build()
	run := func(write bool) (Report, error) { return Sweep(ctx, c, c, "ns", time.Hour, write, 20) }
	if r, err := run(false); err != nil || r.Eligible != 1 || r.Removed != 0 {
		t.Fatal(r, err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.Annotations[Key] != "" {
		t.Fatal("preview wrote receipt")
	}
	if _, err := run(true); err == nil {
		t.Fatal("lost delete error")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
		t.Fatal(err)
	}
	raw := job.Annotations[Key]
	if raw == "" || strings.Contains(raw, "never-copy") {
		t.Fatal("missing or excessive archive")
	}
	saved, err := Read(job)
	if err != nil || saved.UID != pod.UID || saved.Status.ContainerStatuses[0].State.Terminated.Message != "evidence" || len(saved.Spec.Containers) > 0 {
		t.Fatal("incomplete or unsafe receipt")
	}
	blocked = false
	if r, err := run(true); err != nil || r.Removed != 1 {
		t.Fatal(r, err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(pod), pod); !apierrors.IsNotFound(err) {
		t.Fatal("worker survived")
	}
	if r, err := run(true); err != nil || r.Removed != 0 {
		t.Fatal(r, err)
	}
	job.UID = "another"
	if _, err := Read(job); err == nil {
		t.Fatal("foreign archive accepted")
	}
	job.UID = "job"
	job.Annotations[Key] = raw + "x"
	if _, err := Read(job); err == nil {
		t.Fatal("corrupt archive accepted")
	}
}

func TestCompactHolds(t *testing.T) {
	for _, tc := range []string{"running", "active", "fresh", "unacknowledged", "foreign", "mismatch", "corrupt", "owner", "ttl", "missing-output", "duplicate"} {
		t.Run(tc, func(t *testing.T) {
			j, p, s, src := fixture(t)
			objects := []client.Object{j, p, src}
			switch tc {
			case "running":
				p.Status.Phase = corev1.PodRunning
			case "active":
				j.Status.Active = 1
			case "fresh":
				j.Status.Conditions[0].LastTransitionTime = metav1.Now()
			case "unacknowledged":
				j.Annotations = nil
			case "foreign":
				p.OwnerReferences[0].UID = "other"
			case "mismatch":
				p.Labels["batch.kubernetes.io/controller-uid"] = "other"
			case "corrupt":
				j.Annotations[Key] = "bad"
			case "owner":
				src.UID = "replacement"
			case "missing-output":
				src.Status.StageExecution = &tide.StageTaskExecution{JobName: j.Name, JobUID: string(j.UID), Settled: true}
			case "ttl":
				j.Spec.TTLSecondsAfterFinished = new(int32)
			case "duplicate":
				q := p.DeepCopy()
				q.Name = "other"
				q.UID = "duplicate"
				objects = append(objects, q)
			}
			c := fake.NewClientBuilder().WithScheme(s).WithObjects(objects...).Build()
			r, _ := Sweep(t.Context(), c, c, "ns", time.Hour, true, 20)
			if err := c.Get(t.Context(), client.ObjectKeyFromObject(p), p); err != nil || r.Removed != 0 {
				t.Fatal("unsafe cleanup", tc)
			}
		})
	}
}

func TestCompactFailedReadback(t *testing.T) {
	j, p, s, task := fixture(t)
	j.Status.Succeeded = 0
	j.Status.Failed = 1
	j.Status.Conditions[0].Type = batchv1.JobFailed
	p.Status.Phase = corev1.PodFailed
	p.Status.ContainerStatuses[0].State.Terminated.ExitCode = 101
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(j, p, task).Build()
	reader := interceptor.NewClient(c, interceptor.Funcs{Get: func(ctx context.Context, original client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if err := original.Get(ctx, key, obj, opts...); err != nil {
			return err
		}
		if seen, ok := obj.(*batchv1.Job); ok {
			delete(seen.Annotations, Key)
		}
		return nil
	}})
	if r, err := Sweep(t.Context(), reader, c, "ns", time.Hour, true, 10); err == nil || r.Removed != 0 {
		t.Fatal("missing readback lost Pod")
	}
	if r, err := Sweep(t.Context(), c, c, "ns", time.Hour, true, 10); err != nil || r.Removed != 1 {
		t.Fatal(r, err)
	}
	if err := c.Get(t.Context(), client.ObjectKeyFromObject(j), j); err != nil {
		t.Fatal(err)
	}
	saved, err := Read(j)
	if err != nil || saved.Status.ContainerStatuses[0].State.Terminated.ExitCode != 101 {
		t.Fatal("failed exit missing")
	}
}
