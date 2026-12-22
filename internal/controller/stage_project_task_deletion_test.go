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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func stageProjectTaskDeletionFixture(t *testing.T) (*runtime.Scheme, *tidev1.Project, *tidev1.Task) {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid", Finalizers: []string{projectFinalizer}, DeletionTimestamp: &metav1.Time{Time: time.Now()}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: project.Namespace, UID: "task-uid", Finalizers: []string{budget.StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "removed-parent", UID: "old-stage-uid", Revision: 1, PlanDigest: "digest", ChildKey: "work"}}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{ID: "execution", OwnerUID: "task-uid", State: "Unknown", Reservation: &tidev1.StagePlannerReservation{Cents: 250}}}}
	return scheme, project, task
}

func TestStageProjectDeletionWaitsForTasksAfterParentRemoval(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scheme, project, task := stageProjectTaskDeletionFixture(t)
	other := task.DeepCopy()
	other.Name = "other-run"
	other.UID = "other-task-uid"
	other.Spec.ProjectRef.UID = "other-project-uid"
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task, other).Build()
	r := &ProjectReconciler{Client: c, SettlementReader: c}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
	for range 3 {
		result, err := r.Reconcile(ctx, req)
		if err != nil || result.RequeueAfter == 0 {
			t.Fatalf("Project did not wait for Task: %v", err)
		}
		if err := c.Get(ctx, req.NamespacedName, project); err != nil {
			t.Fatal("Project accounting disappeared", err)
		}
		if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
		if task.DeletionTimestamp.IsZero() {
			t.Fatal("Task cleanup not requested")
		}
	}
	// Emulate the future Task cleanup controller completing settlement and
	// releasing its protection; this test does not qualify Task settlement.
	task.Finalizers = nil
	if err := c.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Reconcile(ctx, req); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, req.NamespacedName, project); !apierrors.IsNotFound(err) {
		t.Fatal("Project cleanup did not finish", err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(other), other); err != nil || !other.DeletionTimestamp.IsZero() {
		t.Fatal("cleanup affected another Project UID", err)
	}
}

func TestStageProjectTaskDeletionPreflight(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"read failure", "partial list", "oversized list", "wrong name", "wrong kind", "legacy ownership", "missing protection"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			scheme, project, task := stageProjectTaskDeletionFixture(t)
			switch fault {
			case "wrong name":
				task.Spec.ProjectRef.Name = "other"
			case "wrong kind":
				task.Spec.ProjectRef.Kind = stageAccountingKind
			case "legacy ownership":
				task.Spec.PlanRef = "legacy"
			case "missing protection":
				task.Finalizers = nil
			}
			scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: project.Namespace, UID: "stage-uid"}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task, scope).WithInterceptorFuncs(interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if tasks, ok := list.(*tidev1.TaskList); ok {
					switch fault {
					case "read failure":
						return errors.New("Task list unavailable")
					case "partial list":
						tasks.Continue = "next"
						return nil
					case "oversized list":
						tasks.Items = make([]tidev1.Task, 4097)
						return nil
					}
				}
				return c.List(ctx, list, opts...)
			}}).Build()
			writer := &stageDeleteCountClient{Client: c}
			r := &ProjectReconciler{Client: writer, SettlementReader: c}
			if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}); err == nil {
				t.Fatal("unsafe cleanup succeeded")
			}
			if writer.deletes != 0 {
				t.Fatal("cleanup mutated children before complete validation")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal("Project lost protection", err)
			}
		})
	}
}

func TestStageProjectTaskDeletionRecoversLostResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scheme, project, task := stageProjectTaskDeletionFixture(t)
	lost := errors.New("lost Task delete response")
	deletes := 0
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).WithInterceptorFuncs(interceptor.Funcs{Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
		deletes++
		options := &client.DeleteOptions{}
		options.ApplyOptions(opts)
		if options.Preconditions == nil || options.Preconditions.UID == nil || *options.Preconditions.UID != obj.GetUID() || options.Preconditions.ResourceVersion == nil || *options.Preconditions.ResourceVersion != obj.GetResourceVersion() {
			t.Fatal("deletion lacked observed identity/version preconditions")
		}
		if err := c.Delete(ctx, obj, opts...); err != nil {
			return err
		}
		return lost
	}}).Build()
	r := &ProjectReconciler{Client: c, SettlementReader: c}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
	if _, err := r.Reconcile(ctx, req); !errors.Is(err, lost) {
		t.Fatal("lost delete response was hidden", err)
	}
	for range 2 {
		if result, err := r.Reconcile(ctx, req); err != nil || result.RequeueAfter == 0 {
			t.Fatal("retry did not wait for Task cleanup", err)
		}
	}
	if deletes != 1 {
		t.Fatalf("repeated Task deletion %d times", deletes)
	}
	if err := c.Get(ctx, req.NamespacedName, project); err != nil {
		t.Fatal("lost Project during delete recovery", err)
	}
}
