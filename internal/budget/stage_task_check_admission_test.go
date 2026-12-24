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
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageTaskCheckAdmissionFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Task, string) {
	t.Helper()
	ctx := context.Background()
	c, project, task, id := stageTaskIndependentCheckFixture(t)
	if err := c.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	project.Finalizers = []string{ProjectAccountingFinalizer}
	project.Spec.Budget.AbsoluteCapCents = 1000
	if err := c.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	e := task.Status.StageCheckExecution
	e.State, e.JobUID = stageRequestedState, ""
	e.Reservation, e.DispatchStartedAt, e.FinishedAt, e.Output = nil, nil, nil, nil
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	return c, project, task, id
}

func TestStageTaskCheckFinancialAdmissionGates(t *testing.T) {
	for _, scenario := range []string{"strict boundary", "one cent below", "pending", "recovering", "executor changed", "missing Project protection", "missing Task protection", "stale Task", "rejected authority", "missing authority", "unscoped reservation", "bypass", "missing intent"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			c, project, task, id := stageTaskCheckAdmissionFixture(t)
			store := NewReservationStore()
			a := StageTaskCheckReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			wantError := scenario != "one cent below" && scenario != "bypass"
			project.Spec.Budget.AbsoluteCapCents = 137
			switch scenario {
			case "one cent below":
				project.Spec.Budget.AbsoluteCapCents++
			case "pending":
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
			case "recovering":
				a.Store = NewRecoveringReservationStore()
			case "executor changed":
				task.Status.StageExecution.JobUID = "replacement"
			case "missing Project protection":
				project.Finalizers = nil
			case "missing Task protection":
				task.Finalizers = nil
			case "rejected authority":
				a.Check = func(context.Context, *tidev1.Project, *tidev1.Task) error { return errors.New("held") }
			case "missing authority":
				a.Check = nil
			case "unscoped reservation":
				store.Reserve("ambiguous", 7)
			case "bypass":
				project.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
			case "missing intent":
				task.Status.StageCheckExecution = nil
			}
			budgetStatus := project.Status.DeepCopy()
			if err := c.Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			project.Status = *budgetStatus
			if err := c.Status().Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			taskStatus := task.Status.DeepCopy()
			if err := c.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			task.Status = *taskStatus
			if err := c.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if scenario == "stale Task" {
				task.ResourceVersion = "stale"
			}
			got, err := a.Reserve(ctx, task, 100)
			if (err != nil) != wantError {
				t.Fatal("check admitted through a held financial gate", scenario, err)
			}
			if wantError && store.ReservedFor(id) != 0 {
				t.Fatal("held check created a reservation")
			}
			if !wantError && (got.Status.StageCheckExecution.Reservation.Cents != 100 || !store.nonExecutor[id]) {
				t.Fatal("admitted check lacks independent financial protection")
			}
		})
	}
}

func TestStageTaskCheckReservationLostResponse(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before commit", true: "after commit"}[after], func(t *testing.T) {
			ctx := context.Background()
			c, project, task, id := stageTaskCheckAdmissionFixture(t)
			executor := task.Status.StageExecution.DeepCopy()
			lost := errors.New("lost check reservation response")
			fault := &lostStageReservationClient{Client: c, after: after, failure: lost}
			store := NewReservationStore()
			a := StageTaskCheckReservationAdmission{Reader: c, Client: fault, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			if _, err := a.Reserve(ctx, task, 100); !errors.Is(err, lost) {
				t.Fatal("reservation interruption not exercised", err)
			}
			a.Client = c
			got, err := a.Reserve(ctx, task, 100)
			if err != nil {
				t.Fatal(err)
			}
			stamp := got.Status.StageCheckExecution.Reservation.ReservedAt
			store.Release(id)
			got, err = a.Reserve(ctx, got, 900)
			if err != nil || got.Status.StageCheckExecution.Reservation.Cents != 100 || !got.Status.StageCheckExecution.Reservation.ReservedAt.Equal(&stamp) || store.ReservedFor(id) != 100 || !reflect.DeepEqual(executor, got.Status.StageExecution) {
				t.Fatal("reservation retry changed the receipt or executor", err)
			}
			if err := a.CheckProjectHeadroom(ctx, got, project, 0); err != nil {
				t.Fatal("reserved check cannot recover headroom", err)
			}
		})
	}
}

func TestStageTaskCheckBypassClaimAndTurnover(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before commit", true: "after commit"}[after], func(t *testing.T) {
			ctx := context.Background()
			c, project, task, id := stageTaskCheckAdmissionFixture(t)
			project.Spec.Budget.AbsoluteCapCents = 1
			project.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true", "preserved": "value"}
			if err := c.Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			a := StageTaskCheckReservationAdmission{Reader: c, Client: c, Store: NewReservationStore(), Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			reserved, err := a.Reserve(ctx, task, 100)
			if err != nil {
				t.Fatal(err)
			}
			lost := errors.New("lost check bypass claim response")
			fault := &stageBypassFaultClient{Client: c, after: after, failure: lost}
			a.Client = fault
			if _, err := a.ClaimBypass(ctx, reserved); !errors.Is(err, lost) {
				t.Fatal("check grant interruption not exercised", err)
			}
			fault.failure = nil
			claimed, err := a.ClaimBypass(ctx, reserved)
			if err != nil || claimed.Annotations[StageBypassClaimAnnotation] != string(project.UID)+"/"+string(task.UID)+"/"+id || claimed.Annotations["tideproject.k8s/bypass-budget"] != "" || claimed.Annotations["preserved"] != "value" || !IsStageTaskCheckBudgetBypassed(claimed, reserved, time.Now()) || IsStageTaskBudgetBypassed(claimed, reserved, time.Now()) {
				t.Fatal("check claim escaped the independent active attempt", err)
			}
			if err := a.CheckProjectHeadroom(ctx, reserved, claimed, 0); err != nil {
				t.Fatal("exact consumed check grant lost at dispatch recheck", err)
			}
			claimed.Annotations["tideproject.k8s/bypass-budget"] = "true"
			if err := c.Update(ctx, claimed); err != nil {
				t.Fatal(err)
			}
			if _, err := releasePreviousStageBypass(ctx, c, c, claimed); err == nil {
				t.Fatal("turnover revoked an outstanding check grant")
			}
			reserved.Status.StageCheckExecution.State = stageUnknownState
			reserved.Status.StageCheckExecution.FinishedAt = &reserved.Status.StageCheckExecution.RequestedAt
			reserved.Status.StageCheckExecution.Settled = true
			reserved.Status.StageCheckExecution.SettledCostCents = new(int64(100))
			if err := c.Status().Update(ctx, reserved); err != nil {
				t.Fatal(err)
			}
			// The fixture supplies settlement; the controller must archive the
			// charge before invoking the shared grant-release operation.
			fresh, err := releasePreviousStageBypass(ctx, c, c, claimed)
			if err != nil || fresh.Annotations[StageBypassClaimAnnotation] != "" || fresh.Annotations["tideproject.k8s/bypass-budget"] != "true" || fresh.Annotations["preserved"] != "value" {
				t.Fatal("settled check did not release only its consumed grant", err)
			}
		})
	}
}

func TestStageTaskCheckFinancialAdmissionUsesIndependentLane(t *testing.T) {
	ctx := context.Background()
	c, project, task, id := stageTaskCheckAdmissionFixture(t)
	store := NewReservationStore()
	a := StageTaskCheckReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
	got, err := a.Reserve(ctx, task, 100)
	if err != nil || got.Status.StageCheckExecution.Reservation == nil || got.Status.StageCheckExecution.Reservation.Cents != 100 || store.ReservedFor(id) != 100 || !store.nonExecutor[id] {
		t.Fatal("check admission used the executor's settled reservation", err)
	}
	if project.Status.Budget.CostSpentCents != 37 || !got.Status.StageExecution.Settled || *got.Status.StageExecution.SettledCostCents != 37 {
		t.Fatal("check admission changed original executor accounting")
	}
}
