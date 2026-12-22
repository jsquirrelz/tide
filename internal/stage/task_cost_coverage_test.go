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

package stage

import (
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestTaskAcknowledgedCoverage(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"complete", "deleted", "missing attempt", "duplicate attempt", "missing charge", "extra charge", "missing ancestry", "no receipt", "settled", "future receipt"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			record := TaskSettlement{Task: tidev1.ScopeRef{Kind: "Task", Name: "task", UID: "uid"}, Ancestry: []TaskInputAncestor{{Stage: tidev1.ScopeRef{Kind: "Stage", Name: "stage", UID: "stage"}}}, Execution: tidev1.StageTaskExecution{Attempt: 1, SettledCostCents: new(int64(37))}}
			task := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", UID: "uid"}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{Attempt: 2}}}
			task.Status.LoopStatus.CostCents = 37
			view := &TaskAcknowledgedCosts{projection: &TaskSettlementInventory{entries: []TaskSettlement{record}}, observed: &ProjectInventory{Tasks: []tidev1.Task{task}}}
			switch scenario {
			case "deleted":
				view.observed.Tasks = nil
			case "missing attempt":
				view.projection.entries[0].Execution.Attempt = 2
			case "duplicate attempt":
				view.projection.entries = append(view.projection.entries, record)
			case "missing charge":
				view.observed.Tasks[0].Status.LoopStatus.CostCents = 38
			case "extra charge":
				view.observed.Tasks[0].Status.LoopStatus.CostCents = 36
			case "missing ancestry":
				view.projection.entries[0].Ancestry = nil
			case "no receipt":
				view.observed.Tasks[0].Status.StageExecution = nil
			case "settled":
				view.observed.Tasks[0].Status.StageExecution.Attempt = 1
				view.observed.Tasks[0].Status.StageExecution.Settled = true
			case "future receipt":
				view.observed.Tasks[0].Status.StageExecution.Attempt = 1
			}
			err := view.VerifyCoverage()
			valid := scenario == "complete" || scenario == "deleted" || scenario == "settled"
			if (err == nil) != valid {
				t.Fatalf("coverage error = %v, valid = %v", err, valid)
			}
		})
	}
}

// A check acknowledgement must not disappear merely because executor receipts
// happen to equal the live tally. Historical check evidence is mandatory.
func TestTaskAcknowledgedCoverageRequiresCheckHistory(t *testing.T) {
	t.Parallel()
	record := TaskSettlement{Task: tidev1.ScopeRef{Kind: "Task", Name: "task", UID: "uid"}, Ancestry: []TaskInputAncestor{{Stage: tidev1.ScopeRef{Kind: "Stage", Name: "stage", UID: "stage"}}}, Execution: tidev1.StageTaskExecution{Attempt: 1, SettledCostCents: new(int64(37))}}
	task := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", UID: "uid"}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{Attempt: 1, Settled: true}, StageCheckExecution: &tidev1.StageTaskCheckExecution{Attempt: 1, Settled: true, SettledCostCents: new(int64(13))}}}
	task.Status.LoopStatus.CostCents = 37
	view := &TaskAcknowledgedCosts{projection: &TaskSettlementInventory{entries: []TaskSettlement{record}}, observed: &ProjectInventory{Tasks: []tidev1.Task{task}}}
	if err := view.VerifyCoverage(); err == nil {
		t.Fatal("acknowledged independent check disappeared from historical coverage")
	}
}

func TestTaskAcknowledgedCoverageSeparatesIndependentCharges(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"all-role", "zero check charge", "unsettled next check", "executor repair", "deleted", "missing check attempt", "duplicate check attempt", "missing check cost", "negative check cost", "overflow", "missing check ancestry", "missing live check", "unrecorded check", "different check owner", "wrong all-role tally"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			owner := tidev1.ScopeRef{Kind: "Task", Name: "task", UID: "uid"}
			ancestry := []TaskInputAncestor{{Stage: tidev1.ScopeRef{Kind: "Stage", Name: "stage", UID: "stage"}}}
			executor := TaskSettlement{Task: owner, Ancestry: ancestry, Execution: tidev1.StageTaskExecution{Attempt: 1, SettledCostCents: new(int64(37))}}
			check := TaskCheckSettlement{Task: owner, Ancestry: ancestry, Execution: tidev1.StageTaskCheckExecution{Attempt: 1, SettledCostCents: new(int64(13))}}
			task := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: owner.Name, UID: "uid"}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{Attempt: 1, Settled: true}, StageCheckExecution: &tidev1.StageTaskCheckExecution{Attempt: 1, Settled: true}}}
			task.Status.LoopStatus.CostCents = 50
			view := &TaskAcknowledgedCosts{projection: &TaskSettlementInventory{entries: []TaskSettlement{executor}}, checkProjection: &TaskCheckSettlementInventory{entries: []TaskCheckSettlement{check}}, observed: &ProjectInventory{Tasks: []tidev1.Task{task}}}
			switch scenario {
			case "zero check charge":
				view.checkProjection.entries[0].Execution.SettledCostCents = new(int64(0))
				view.observed.Tasks[0].Status.LoopStatus.CostCents = 37
			case "unsettled next check":
				view.observed.Tasks[0].Status.StageCheckExecution.Attempt = 2
				view.observed.Tasks[0].Status.StageCheckExecution.Settled = false
			case "executor repair":
				view.observed.Tasks[0].Status.StageExecution.Attempt = 2
				view.observed.Tasks[0].Status.StageExecution.Settled = false
			case "deleted":
				view.observed.Tasks = nil
			case "missing check attempt":
				view.checkProjection.entries[0].Execution.Attempt = 2
			case "duplicate check attempt":
				view.checkProjection.entries = append(view.checkProjection.entries, check)
			case "missing check cost":
				view.checkProjection.entries[0].Execution.SettledCostCents = nil
			case "negative check cost":
				view.checkProjection.entries[0].Execution.SettledCostCents = new(int64(-1))
			case "overflow":
				view.checkProjection.entries[0].Execution.SettledCostCents = new(int64(1<<63 - 1))
			case "missing check ancestry":
				view.checkProjection.entries[0].Ancestry = nil
			case "missing live check":
				view.observed.Tasks[0].Status.StageCheckExecution = nil
			case "unrecorded check":
				view.observed.Tasks[0].Status.StageCheckExecution.Attempt = 2
			case "different check owner":
				view.checkProjection.entries[0].Task.Name = "replacement"
			case "wrong all-role tally":
				view.observed.Tasks[0].Status.LoopStatus.CostCents = 37
			}
			valid := scenario == "all-role" || scenario == "zero check charge" || scenario == "unsettled next check" || scenario == "executor repair" || scenario == "deleted"
			if err := view.VerifyCoverage(); (err == nil) != valid {
				t.Fatal("all-role coverage", scenario, err)
			}
		})
	}
}
