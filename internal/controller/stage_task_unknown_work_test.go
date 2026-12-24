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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func unknownTaskWorkFixture(t *testing.T) (client.WithWatch, *tidev1.Task, *batchv1.Job) {
	t.Helper()
	_, c, task, job := stageTaskStartFixture(t)
	e := task.Status.StageExecution
	e.State, e.JobUID, e.Settled, e.SettledCostCents = stageExecutionUnknown, "", true, new(int64(250))
	now := metav1.Now()
	e.FinishedAt = &now
	if err := c.Status().Update(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	return c, task, job
}

func TestStageTaskUnknownWorkIdentity(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"active", "absent", "terminal", "terminal active Pod", "terminal stopped Pod", "orphan Pod", "conflicting Pod", "wrong Job UID", "wrong owner", "wrong estimate", "wrong role", "wrong attempt", "wrong Project", "stale Task", "missing protection", "truncated", "Job changed during scan"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			c, task, job := unknownTaskWorkFixture(t)
			switch scenario {
			case "absent":
				if err := c.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "wrong owner":
				job.OwnerReferences[0].UID = "other"
			case "wrong estimate":
				job.Labels["tideproject.k8s/estimated-cost"] = "1"
			case "wrong role":
				job.Labels["tideproject.k8s/role"] = "planner"
			case "wrong attempt":
				job.Labels["tideproject.k8s/attempt"] = "2"
			case "wrong Project":
				job.Labels["tideproject.k8s/project-uid"] = "other"
			case "wrong Job UID":
				task.Status.StageExecution.JobUID = "other"
				if err := c.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "stale Task":
				task.ResourceVersion = "stale"
			case "missing protection":
				task.Finalizers = nil
				if err := c.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if scenario != "absent" {
				if err := c.Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "terminal" || scenario == "terminal active Pod" || scenario == "terminal stopped Pod" {
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				if err := c.Status().Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "terminal active Pod" || scenario == "terminal stopped Pod" || scenario == "orphan Pod" || scenario == "conflicting Pod" {
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "late", Namespace: task.Namespace, UID: "pod-uid", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if scenario == "terminal stopped Pod" {
					pod.Status.Phase = corev1.PodSucceeded
				}
				if scenario == "orphan Pod" {
					pod.OwnerReferences = nil
					pod.Labels = map[string]string{"job-name": job.Name}
				}
				if scenario == "conflicting Pod" {
					pod.OwnerReferences[0].Name = "other"
					pod.Labels = map[string]string{"job-name": job.Name}
				}
				if err := c.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			reader := interceptor.NewClient(c, interceptor.Funcs{List: func(ctx context.Context, actual client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if err := actual.List(ctx, list, opts...); err != nil {
					return err
				}
				if pods, ok := list.(*corev1.PodList); ok {
					if scenario == "truncated" {
						pods.Continue = "more"
					}
					if scenario == "Job changed during scan" {
						job.Annotations = map[string]string{"changed": "true"}
						return actual.Update(ctx, job)
					}
				}
				return nil
			}})
			r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: reader}}
			work, err := r.stageTaskUnknownWork(ctx, task)
			valid := scenario == "active" || scenario == "absent" || scenario == "terminal" || scenario == "terminal active Pod" || scenario == "terminal stopped Pod"
			if valid != (err == nil) {
				t.Fatalf("identity %s: %v", scenario, err)
			}
			if valid {
				want := 0
				if scenario == "active" || scenario == "terminal active Pod" {
					want = 1
				}
				if len(work) != want {
					t.Fatalf("work %s: got %d want %d", scenario, len(work), want)
				}
			}
		})
	}
}

func TestStageTaskUnknownWorkDeleteRecovery(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"Job", "Pod"} {
		for _, after := range []bool{false, true} {
			t.Run(kind+map[bool]string{false: " before commit", true: " after commit"}[after], func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				c, task, job := unknownTaskWorkFixture(t)
				original := task.Status.StageExecution.DeepCopy()
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "late", Namespace: task.Namespace, UID: "pod-uid", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if err := c.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
				lost := errors.New("interrupted original work delete")
				fired := false
				writer := interceptor.NewClient(c, interceptor.Funcs{Delete: func(ctx context.Context, actual client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
					_, isJob := obj.(*batchv1.Job)
					_, isPod := obj.(*corev1.Pod)
					if !fired && (kind == "Job" && isJob || kind == "Pod" && isPod) {
						fired = true
						if after {
							if err := actual.Delete(ctx, obj, opts...); err != nil {
								return err
							}
						}
						return lost
					}
					return actual.Delete(ctx, obj, opts...)
				}})
				r := &TaskReconciler{Client: writer, Deps: TaskReconcilerDeps{CompletionReader: c}}
				check := func(context.Context) error { return nil }
				if err := r.stopStageTaskUnknownWork(ctx, task, check); !errors.Is(err, lost) {
					t.Fatalf("did not interrupt %s: %v", kind, err)
				}
				for range 3 {
					if err := r.stopStageTaskUnknownWork(ctx, task, check); err != nil && !errors.Is(err, errStageTaskExecutionActive) {
						t.Fatal(err)
					}
				}
				if !apierrors.IsNotFound(c.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{})) || !apierrors.IsNotFound(c.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{})) {
					t.Fatal("original work still exists")
				}
				var current tidev1.Task
				if err := c.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(original, current.Status.StageExecution) {
					t.Fatal("immutable Unknown receipt changed")
				}
			})
		}
	}
}

func TestStageTaskUnknownWorkRequiresCleanupAuthority(t *testing.T) {
	t.Parallel()
	for _, absent := range []bool{false, true} {
		t.Run(map[bool]string{false: "lost Lease", true: "missing authority"}[absent], func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			c, task, job := unknownTaskWorkFixture(t)
			r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: c}}
			check := func(context.Context) error { return errors.New("original Lease lost") }
			if absent {
				check = nil
			}
			if err := r.stopStageTaskUnknownWork(ctx, task, check); err == nil {
				t.Fatal("cleanup proceeded without authority")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}); err != nil {
				t.Fatal("unauthorized cleanup changed Job", err)
			}
		})
	}
}

func TestStageTaskMissingExactChargeHoldsRecovery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, task, _ := unknownTaskWorkFixture(t)
	task.Status.StageExecution.SettledCostCents = nil
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	store := budget.NewReservationStore()
	store.Reserve(task.Status.StageExecution.ID, 250)
	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: c, Reservations: store}}
	handled, _, err := r.reconcileStageTaskCompletion(ctx, task)
	if !handled || err == nil || store.ReservedFor(task.Status.StageExecution.ID) != 250 {
		t.Fatal("missing exact charge released protected recovery", handled, err, store.TotalReserved())
	}
}

func TestStageTaskUnknownWorkDeletingOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	c, task, job := unknownTaskWorkFixture(t)
	if err := c.Delete(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	before := task.Status.StageExecution.DeepCopy()
	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: c}}
	if _, err := r.stageTaskDispatchedIdentity(ctx, task); err == nil {
		t.Fatal("deleting owner gained normal dispatch authority")
	}
	if err := r.stopStageTaskUnknownWork(ctx, task, func(context.Context) error { return nil }); !errors.Is(err, errStageTaskExecutionActive) {
		t.Fatal("deleting owner could not stop original work", err)
	}
	if !apierrors.IsNotFound(c.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{})) {
		t.Fatal("original Job still exists")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before, task.Status.StageExecution) {
		t.Fatal("deleting owner rewrote terminal binding or charge")
	}
}
