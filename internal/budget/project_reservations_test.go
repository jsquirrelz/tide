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
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestProjectReservationProjectionPreservesExecutorCoverage(t *testing.T) {
	for _, scenario := range []string{"executor receipt", "executor receipt with stale auxiliary memory", "planner receipt", "auxiliary Task receipt", "local planner", "larger local planner", "durable planner with unclassified memory"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			c, project, task := newStageTaskAdmissionFixture(t)
			store := NewReservationStore()
			key := task.Status.StageExecution.ID
			wantExcluded := scenario != "executor receipt" && scenario != "executor receipt with stale auxiliary memory"
			switch scenario {
			case "local planner":
				store.ReserveNonExecutorForProject(project, key, 600)
			case "planner receipt", "larger local planner", "durable planner with unclassified memory":
				var scope *tidev1.Stage
				c, project, scope = newStageAdmissionFixture(t)
				a := StageReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
				observed, err := a.Reserve(ctx, scope, 600)
				if err != nil {
					t.Fatal(err)
				}
				key = observed.Status.PlannerExecution.ID
				if scenario == "larger local planner" {
					store.ReserveNonExecutorForProject(project, key, 700)
				}
				if scenario == "durable planner with unclassified memory" {
					store.ReserveForProject(project, key, 600)
				}
			default:
				if scenario == "auxiliary Task receipt" {
					task.Spec.Rung = "plan"
					if err := c.Update(ctx, task); err != nil {
						t.Fatal(err)
					}
				}
				a := StageTaskReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
				if _, err := a.Reserve(ctx, task, 600); err != nil {
					t.Fatal(err)
				}
				if scenario == "executor receipt with stale auxiliary memory" {
					store.ReserveNonExecutorForProject(project, key, 600)
				}
			}
			projected, err := projectReservations(ctx, c, store, project)
			if err != nil {
				t.Fatal(err)
			}
			wantCents := int64(600)
			if scenario == "larger local planner" {
				wantCents = 700
			}
			if got := projected.TotalReservedForProject(project); got != wantCents {
				t.Fatalf("Project reserved=%d, want %d", got, wantCents)
			}
			wantExecutor := wantCents
			if wantExcluded {
				wantExecutor = 0
			}
			if got := projected.TotalLeafExecutorReservedFor([]string{key}); got != wantExecutor {
				t.Fatalf("executor reserved=%d, want %d", got, wantExecutor)
			}
		})
	}
}
