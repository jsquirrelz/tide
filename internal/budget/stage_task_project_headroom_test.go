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
	"math"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageTaskPreparedProjectHeadroom(t *testing.T) {
	for _, scenario := range []string{"prepared", "boundary", "nonexecutor", "same candidate", "missing estimate", "negative", "dispatched", "running", "pending", "protection", "bypass", "bypass overflow", "memory race"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			api, project, task := newStageTaskAdmissionFixture(t)
			store := NewReservationStore()
			estimate := int64(600)
			wantError := scenario != "prepared" && scenario != "bypass"
			switch scenario {
			case "boundary":
				estimate = 1000
			case "nonexecutor", "bypass":
				store.ReserveNonExecutorForProject(project, "planner", 400)
			case "same candidate":
				store.ReserveForProject(project, task.Status.StageExecution.ID, 1)
			case "missing estimate":
				estimate = 0
			case "negative":
				estimate = -1
			case "dispatched":
				task.Status.StageExecution.DispatchStartedAt = &task.Status.StageExecution.RequestedAt
			case "running":
				task.Status.StageExecution.State = "Running"
			case "pending":
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			case "protection":
				task.Finalizers = nil
			case "bypass overflow":
				store.ReserveForProject(project, "other", math.MaxInt64)
			}
			if scenario == "bypass" || scenario == "bypass overflow" {
				project.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			}
			taskStatus := task.DeepCopy().Status
			projectStatus := project.DeepCopy().Status
			if err := api.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			task.Status = taskStatus
			if err := api.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := api.Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			project.Status = projectStatus
			if err := api.Status().Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			reader := client.Reader(api)
			if scenario == "memory race" {
				calls := 0
				reader = interceptor.NewClient(api, interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if _, ok := list.(*batchv1.JobList); ok {
						calls++
						if calls == 2 {
							store.ReserveNonExecutorForProject(project, "new-planner", 1)
						}
					}
					return c.List(ctx, list, opts...)
				}})
			}
			version := task.ResourceVersion
			projectVersion := project.ResourceVersion
			err := (StageTaskReservationAdmission{Reader: reader, Store: store}).CheckProjectHeadroom(ctx, task, project, estimate)
			if (err != nil) != wantError {
				t.Fatalf("Project headroom error = %v, want error %v", err, wantError)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if task.ResourceVersion != version || project.ResourceVersion != projectVersion || task.Status.StageExecution.Reservation != nil {
				t.Fatal("read-only headroom mutated accounting")
			}
			if scenario == "bypass" && project.Annotations["tideproject.k8s/bypass-budget"] != "true" {
				t.Fatal("read-only check consumed bypass")
			}
		})
	}
}
