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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageBypassCrossRoleArbitration(t *testing.T) {
	for _, taskFirst := range []bool{false, true} {
		name := "planner then Task"
		if taskFirst {
			name = "Task then planner"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, p, task := newStageTaskAdmissionFixture(t)
			_, _, planner := newStageAdmissionFixture(t)
			planner.Name, planner.UID, planner.ResourceVersion = "planner", "planner-uid", ""
			planner.Status.PlannerExecution.ID = "planner-attempt"
			planner.Status.PlannerExecution.OwnerUID = string(planner.UID)
			if err := c.Create(ctx, planner); err != nil {
				t.Fatal(err)
			}
			store := NewReservationStore()
			ta := StageTaskReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			pa := StageReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
			var err error
			task, err = ta.Reserve(ctx, task, 250)
			if err != nil {
				t.Fatal(err)
			}
			planner, err = pa.Reserve(ctx, planner, 250)
			if err != nil {
				t.Fatal(err)
			}
			claim := func(taskRole bool) (*tidev1.Project, error) {
				if taskRole {
					return ta.ClaimBypass(ctx, task)
				}
				return pa.ClaimBypass(ctx, planner)
			}
			p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			p, err = claim(taskFirst)
			if err != nil {
				t.Fatal(err)
			}
			originalClaim := p.Annotations[StageBypassClaimAnnotation]
			// Read-only checks and recovery for another role cannot inherit this grant.
			if IsStageTaskBudgetBypassed(p, task, time.Now()) != taskFirst || IsStageBudgetBypassed(p, planner, time.Now()) == taskFirst {
				t.Fatal("consumed grant authorized both roles")
			}
			p.Annotations["tideproject.k8s/bypass-budget"] = "true"
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			if _, err := claim(!taskFirst); err == nil {
				t.Fatal("new grant revoked another role's unsettled claim")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if p.Annotations[StageBypassClaimAnnotation] != originalClaim || p.Annotations["tideproject.k8s/bypass-budget"] != "true" {
				t.Fatal("failed turnover altered either grant")
			}
			// Acknowledged settlement permits the other role to claim a fresh grant.
			stamp := metav1.Now()
			if taskFirst {
				e := task.Status.StageExecution
				e.State, e.Settled, e.FinishedAt, e.SettledCostCents = stageUnknownState, true, &stamp, new(int64(250))
				err = c.Status().Update(ctx, task)
			} else {
				e := planner.Status.PlannerExecution
				e.State, e.Settled, e.FinishedAt = stageUnknownState, true, &stamp
				err = c.Status().Update(ctx, planner)
			}
			if err != nil {
				t.Fatal(err)
			}
			p, err = claim(!taskFirst)
			if err != nil {
				t.Fatal(err)
			}
			if p.Annotations[StageBypassClaimAnnotation] == originalClaim || p.Annotations["tideproject.k8s/bypass-budget"] != "" {
				t.Fatal("cross-role turnover did not bind a fresh grant")
			}
		})
	}
}
