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
	"fmt"
	"math"
	"reflect"
	"slices"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func isStageTaskSettlement(task *tidev1.Task) bool {
	return task.Spec.StageRef != nil || task.Status.StageExecution != nil || task.Status.StageCheckExecution != nil
}

func stageTaskSettlementSource(task *tidev1.Task, lane string) (string, *string, string, error) {
	e := stageTaskLaneExecution(task, lane)
	if task.Spec.StageRef == nil || task.Spec.PlanRef != "" || e == nil || e.Parent != *task.Spec.StageRef || e.ID == "" || e.OwnerUID != string(task.UID) || e.Reservation == nil || e.Reservation.Cents < 1 || e.FinishedAt == nil || (e.State != stageCompletedState && e.State != stageFailedState && e.State != stageUnknownState) || !slices.Contains(task.Finalizers, StageTaskAccountingFinalizer) {
		return "", nil, "", fmt.Errorf("budget: Stage Task settlement requires a protected terminal %s receipt", lane)
	}
	if lane == "verifier" {
		if err := validateStageTaskCheckExecutor(task); err != nil {
			return "", nil, "", err
		}
	}
	marker := ""
	if e.Settled {
		marker = e.ID
	}
	return "Task", &marker, e.ID, nil
}

// Called only after settlementSource validated the current receipt.
func stageSettlementReceipt(source client.Object, lane string) (state string, cents int64, ok bool) {
	switch v := source.(type) {
	case *tidev1.Stage:
		e := stageLaneExecution(v, lane)
		return e.State, e.Reservation.Cents, true
	case *tidev1.Task:
		if isStageTaskSettlement(v) {
			e := stageTaskLaneExecution(v, lane)
			return e.State, e.Reservation.Cents, true
		}
	}
	return "", 0, false
}

func validatePendingStageExecution(source client.Object, id, lane string) error {
	switch v := source.(type) {
	case *tidev1.Stage:
		e := stageLaneExecution(v, lane)
		if e == nil || e.ID != id {
			return fmt.Errorf("budget: pending Stage execution changed")
		}
	case *tidev1.Task:
		if isStageTaskSettlement(v) || strings.HasPrefix(id, stageTaskJobPrefix) || strings.HasPrefix(id, stageTaskCheckJobPrefix) {
			e := stageTaskLaneExecution(v, lane)
			if e == nil || e.ID != id {
				return fmt.Errorf("budget: pending Stage Task execution changed")
			}
		}
	}
	return nil
}

// Projection shares receipt validation without replacing the executor ledger.
func stageTaskLaneExecution(task *tidev1.Task, lane string) *tidev1.StageTaskExecution {
	if lane == "executor" {
		return task.Status.StageExecution
	}
	if lane != "verifier" || task.Status.StageCheckExecution == nil {
		return nil
	}
	e := task.Status.StageCheckExecution
	return &tidev1.StageTaskExecution{ID: e.ID, OwnerUID: e.OwnerUID, Parent: e.Parent, Input: e.Input, Attempt: e.Attempt, JobName: e.JobName, JobUID: e.JobUID, State: e.State, RequestedAt: e.RequestedAt, Reservation: e.Reservation, DispatchStartedAt: e.DispatchStartedAt, FinishedAt: e.FinishedAt, Output: e.Output, Settled: e.Settled, SettledCostCents: e.SettledCostCents}
}

func validateStageTaskCheckExecutor(task *tidev1.Task) error {
	e, check := task.Status.StageExecution, task.Status.StageCheckExecution
	if e == nil || check == nil || e.State != stageCompletedState || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents < 0 || e.JobUID == "" || check.ExecutorID != e.ID || check.ExecutorJobUID != e.JobUID || !reflect.DeepEqual(check.ExecutorInput, e.Input) || check.Parent != e.Parent || e.FinishedAt == nil || check.RequestedAt.Before(e.FinishedAt) || check.JobUID != "" && check.JobUID == e.JobUID {
		return fmt.Errorf("budget: independent check requires its exact settled executor")
	}
	return nil
}

func stageTaskChargedCost(task *tidev1.Task, lane string) *int64 {
	e := stageTaskLaneExecution(task, lane)
	if e == nil {
		return nil
	}
	return e.SettledCostCents
}

func acknowledgeStageTaskCharge(task *tidev1.Task, lane string, cents int64) {
	if lane == "verifier" {
		task.Status.StageCheckExecution.Settled = true
		task.Status.StageCheckExecution.SettledCostCents = new(cents)
	} else {
		task.Status.StageExecution.Settled = true
		task.Status.StageExecution.SettledCostCents = new(cents)
	}
}

func validateStageTaskCost(task *tidev1.Task, cents int64) error {
	if isStageTaskSettlement(task) && (cents < 0 || task.Status.LoopStatus.CostCents < 0 || cents > math.MaxInt64-task.Status.LoopStatus.CostCents) {
		return fmt.Errorf("budget: Stage Task settlement cost would overflow")
	}
	return nil
}
