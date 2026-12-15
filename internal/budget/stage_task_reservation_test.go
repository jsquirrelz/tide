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

package budget

import (
	"context"
	"errors"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageTaskReservationRecoveryWithoutJobs(t *testing.T) {
	for _, scenario := range []string{"reserved", "auxiliary", "unknown", "settled", "active settled", "prepared", "legacy owner", "parent changed", "wrong project", "missing protection", "duplicate identity", "deleting", "read failure", "scan bound"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
			scope := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid", Finalizers: []string{"tideproject.k8s/stage-task-accounting"}}, Spec: tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: "digest", ChildKey: "work"}, ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{Parent: tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: "digest", ChildKey: "work"}, ID: "execution-id", OwnerUID: "stage-uid", State: stageRequestedState, RequestedAt: metav1.NewTime(time.Unix(1000, 0)), Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}}}
			want := int64(250)
			wantError := false
			switch scenario {
			case "unknown", "settled":
				scope.Status.StageExecution.State = "Unknown"
				scope.Status.StageExecution.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
				if scenario == "settled" {
					scope.Status.StageExecution.Settled = true
					want = 0
				}
			case "auxiliary":
				scope.Spec.Rung = "stage"
			case "active settled":
				scope.Status.StageExecution.Settled = true
				wantError = true
			case "legacy owner":
				scope.Spec.PlanRef = "legacy"
				wantError = true
			case "parent changed":
				scope.Status.StageExecution.Parent.Revision++
				wantError = true
			case "prepared":
				scope.Status.StageExecution.Reservation = nil
				want = 0
			case "wrong project":
				project.UID = "replacement"
				wantError = true
			case "missing protection":
				scope.Finalizers = nil
				wantError = true
			case "duplicate identity", "read failure", "scan bound":
				wantError = true
			case "deleting":
				scope.DeletionTimestamp = &metav1.Time{Time: time.Unix(1003, 0)}
			}
			builder := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, scope)
			if scenario == "duplicate identity" {
				duplicate := scope.DeepCopy()
				duplicate.Name = "other"
				duplicate.UID = "other-uid"
				duplicate.Status.StageExecution.OwnerUID = "other-uid"
				builder = builder.WithObjects(duplicate)
			}
			if scenario == "read failure" || scenario == "scan bound" {
				builder = builder.WithInterceptorFuncs(interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if stages, ok := list.(*tidev1.TaskList); ok {
						if scenario == "read failure" {
							return errors.New("Stage list unavailable")
						}
						stages.Items = make([]tidev1.Task, 4097)
						return nil
					}
					return c.List(ctx, list, opts...)
				}})
			}
			store := NewRecoveringReservationStore()
			store.Reserve("previous", 7)
			err := RederiveReservations(context.Background(), builder.Build(), store)
			if wantError {
				if err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
					t.Fatalf("unsafe recovery: err=%v ready=%v total=%d", err, store.RecoveryReady(), store.TotalReserved())
				}
			} else if err != nil || !store.RecoveryReady() || store.TotalReservedForProject(project) != want || store.ReservedFor("execution-id") != want {
				t.Fatalf("reservation recovery err=%v total=%d want=%d", err, store.TotalReservedForProject(project), want)
			}
			if !wantError && want > 0 && store.nonExecutor["execution-id"] != (scenario == "auxiliary") {
				t.Fatal("Task reservation has incorrect executor lane")
			}
		})
	}
}

// A live planner admission must see executor receipts committed by another
// controller even when its process-local store has not observed them yet.
func TestStagePlannerAdmissionCountsTaskReceipts(t *testing.T) {
	ctx := context.Background()
	c, project, scope := newStageAdmissionFixture(t)
	parent := tidev1.TaskStageRef{Name: "old-parent", UID: "old-parent-uid", Revision: 1, PlanDigest: "digest", ChildKey: "work"}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "executor", Namespace: project.Namespace, UID: "task-uid", Finalizers: []string{StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &parent}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{ID: "task-execution", OwnerUID: "task-uid", Parent: parent, State: "Unknown", RequestedAt: metav1.NewTime(time.Unix(1000, 0)), Reservation: &tidev1.StagePlannerReservation{Cents: 500, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}}}
	if err := c.Create(ctx, task); err != nil {
		t.Fatal(err)
	}
	store := NewReservationStore()
	admission := StageReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
	if _, err := admission.Reserve(ctx, scope, 600); err == nil {
		t.Fatal("planner ignored unsettled Task receipt")
	}
	if store.TotalReserved() != 0 {
		t.Fatal("rejected admission mutated memory")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if scope.Status.PlannerExecution.Reservation != nil {
		t.Fatal("rejected admission published reservation")
	}
	task.Status.StageExecution.Settled = true
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := admission.Reserve(ctx, scope, 600); err != nil {
		t.Fatal("settled Task still held headroom", err)
	}
}

func TestStageTaskReservationPagination(t *testing.T) {
	for _, scenario := range []string{"complete", "snapshot changed", "token repeated", "second page failed"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			calls := 0
			reader := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(interceptor.Funcs{List: func(_ context.Context, _ client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				calls++
				options := &client.ListOptions{}
				options.ApplyOptions(opts)
				if options.Limit != 128 || calls == 1 && options.Continue != "" || calls > 1 && options.Continue != "next" {
					t.Fatal("incorrect pagination options")
				}
				tasks := list.(*tidev1.TaskList)
				tasks.ResourceVersion = "snapshot"
				if calls == 1 {
					tasks.Continue = "next"
					return nil
				}
				switch scenario {
				case "snapshot changed":
					tasks.ResourceVersion = "changed"
				case "token repeated":
					tasks.Continue = "next"
				case "second page failed":
					return errors.New("unavailable")
				}
				return nil
			}}).Build()
			_, err := stageTaskReservations(context.Background(), reader, nil)
			if (err != nil) != (scenario != "complete") || calls != 2 {
				t.Fatalf("pagination err=%v calls=%d", err, calls)
			}
		})
	}
}
