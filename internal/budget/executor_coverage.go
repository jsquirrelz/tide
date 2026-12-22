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
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// IsLeafExecutorTask identifies work covered by a leaf-executor envelope.
// Higher-rung planning candidates and reducers remain in Project accounting.
func IsLeafExecutorTask(task *tidev1.Task) bool {
	return task != nil && (task.Spec.Rung == "" || task.Spec.Rung == "task") &&
		(task.Spec.Tidepool == nil || task.Spec.Tidepool.Reduce == nil)
}

// ReserveNonExecutorForProject preserves lane information before a Job exists.
// It charges Project headroom normally while excluding the reservation from
// the leaf-executor view. Reconstruction uses the validated Job/source pair.
func (s *ReservationStore) ReserveNonExecutorForProject(project *tidev1.Project, key string, cents int64) {
	s.reserveScopedLane(reservationProjectScope(project), key, cents, true)
}

// TotalLeafExecutorReservedFor sums bare keys for eligible leaf Task UIDs.
// Callers supply only IsLeafExecutorTask members. Unclassified legacy entries
// remain conservative; known verifier/planner entries and derived keys do not
// consume leaf-executor headroom. Project totals still include every entry.
func (s *ReservationStore) TotalLeafExecutorReservedFor(uids []string) int64 {
	if s == nil {
		return 0
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	seen := map[string]bool{}
	var total int64
	for _, uid := range uids {
		if !seen[uid] && !s.nonExecutor[uid] {
			total = addReservationCents(total, s.m[uid])
		}
		seen[uid] = true
	}
	return total
}
