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
	"fmt"
	"math"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

type taskChargeCoverage struct {
	owner    tidev1.ScopeRef
	cost     int64
	last     int32
	attempts map[int32]bool
}

// VerifyCoverage requires contiguous acknowledged attempts and agreement with
// every retained Task's cumulative all-role tally. Zero-cost attempts still
// need receipts. This detects missing earlier evidence without inventing costs.
// Removed owners rely on the protected archive-before-deletion protocol; this
// cannot detect removal of a deleted Task's entire history or trailing
// receipts when no surviving source identifies its final attempt.
func (v *TaskAcknowledgedCosts) VerifyCoverage() error {
	if v == nil || v.projection == nil || v.observed == nil {
		return fmt.Errorf("uninitialized Task charge coverage")
	}
	byTask, err := v.executorChargeCoverage()
	if err != nil {
		return err
	}
	checks, err := v.checkChargeCoverage()
	if err != nil {
		return err
	}
	for _, task := range v.observed.Tasks {
		entry := byTask[string(task.UID)]
		if entry == nil {
			entry = &taskChargeCoverage{}
		}
		check := checks[string(task.UID)]
		if check == nil {
			check = &taskChargeCoverage{}
		}
		if check.cost > math.MaxInt64-entry.cost {
			return fmt.Errorf("task cumulative charge would overflow")
		}
		if task.Status.LoopStatus.CostCents != entry.cost+check.cost || entry.owner.UID != "" && entry.owner.Name != task.Name || check.owner.UID != "" && check.owner.Name != task.Name {
			return fmt.Errorf("task cumulative all-role tally differs from retained charges")
		}
		if err := checkCurrentChargeCoverage(task.Status.StageCheckExecution, check); err != nil {
			return err
		}
		e := task.Status.StageExecution
		if e == nil {
			if entry.last != 0 {
				return fmt.Errorf("task with acknowledged charges lacks current execution")
			}
			continue
		}
		want := e.Attempt
		if !e.Settled {
			want--
		}
		if e.Attempt < 1 || entry.last != want {
			return fmt.Errorf("task current attempt differs from acknowledged history")
		}
	}
	return nil
}

func (v *TaskAcknowledgedCosts) executorChargeCoverage() (map[string]*taskChargeCoverage, error) {
	byTask := make(map[string]*taskChargeCoverage)
	for _, record := range v.projection.entries {
		if len(record.Ancestry) == 0 {
			return nil, ErrTaskSettlementAncestryUnknown
		}
		entry := byTask[record.Task.UID]
		if entry == nil {
			entry = &taskChargeCoverage{owner: record.Task, attempts: make(map[int32]bool)}
			byTask[record.Task.UID] = entry
		}
		e := record.Execution
		if entry.owner != record.Task || e.Attempt < 1 || entry.attempts[e.Attempt] || e.SettledCostCents == nil || *e.SettledCostCents < 0 || *e.SettledCostCents > math.MaxInt64-entry.cost {
			return nil, fmt.Errorf("invalid or conflicting Task charge coverage")
		}
		entry.attempts[e.Attempt] = true
		entry.last = max(entry.last, e.Attempt)
		entry.cost += *e.SettledCostCents
	}
	for _, entry := range byTask {
		if int64(entry.last) != int64(len(entry.attempts)) {
			return nil, fmt.Errorf("task acknowledged attempt history has gaps")
		}
	}
	return byTask, nil
}
