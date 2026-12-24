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

func TestStageReservationRecoveryWithoutJobs(t *testing.T) {
	for _, scenario := range []string{"reserved", "unknown", "settled", "prepared", "wrong project", "missing protection", "duplicate identity", "deleting", "read failure", "scan bound"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
			scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid", Finalizers: []string{"tideproject.k8s/stage-accounting"}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: "execution-id", OwnerUID: "stage-uid", State: stageRequestedState, RequestedAt: metav1.NewTime(time.Unix(1000, 0)), Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}}}
			want := int64(250)
			wantError := false
			switch scenario {
			case "unknown", "settled":
				scope.Status.PlannerExecution.State = "Unknown"
				scope.Status.PlannerExecution.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
				if scenario == "settled" {
					scope.Status.PlannerExecution.Settled = true
					want = 0
				}
			case "prepared":
				scope.Status.PlannerExecution.Reservation = nil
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
				duplicate.Status.PlannerExecution.OwnerUID = "other-uid"
				builder = builder.WithObjects(duplicate)
			}
			if scenario == "read failure" || scenario == "scan bound" {
				builder = builder.WithInterceptorFuncs(interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if stages, ok := list.(*tidev1.StageList); ok {
						if scenario == "read failure" {
							return errors.New("Stage list unavailable")
						}
						stages.Items = make([]tidev1.Stage, 4097)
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
			if !wantError && want > 0 && !store.nonExecutor["execution-id"] {
				t.Fatal("planner reservation classified as executor envelope spend")
			}
		})
	}
}
