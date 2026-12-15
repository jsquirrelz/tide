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

func (v *TaskAcknowledgedCosts) checkChargeCoverage() (map[string]*taskChargeCoverage, error) {
	byTask := make(map[string]*taskChargeCoverage)
	if v.checkProjection == nil {
		return byTask, nil
	}
	for _, record := range v.checkProjection.entries {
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
			return nil, fmt.Errorf("invalid or conflicting Task check charge coverage")
		}
		entry.attempts[e.Attempt] = true
		entry.last = max(entry.last, e.Attempt)
		entry.cost += *e.SettledCostCents
	}
	for _, entry := range byTask {
		if int64(entry.last) != int64(len(entry.attempts)) {
			return nil, fmt.Errorf("task acknowledged check attempt history has gaps")
		}
	}
	return byTask, nil
}

func checkCurrentChargeCoverage(e *tidev1.StageTaskCheckExecution, entry *taskChargeCoverage) error {
	if e == nil {
		if entry.last != 0 {
			return fmt.Errorf("task with acknowledged check charges lacks current check")
		}
		return nil
	}
	want := e.Attempt
	if !e.Settled {
		want--
	}
	if e.Attempt < 1 || entry.last != want {
		return fmt.Errorf("task current check differs from acknowledged history")
	}
	return nil
}
