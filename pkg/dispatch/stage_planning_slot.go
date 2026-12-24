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

package dispatch

import "fmt"

// StagePlanningReducer uses the planner transport to merge approved proposals.
const StagePlanningReducer = "reducer"

// StagePlanningSlot identifies a paid step within a revision's round. Ordinals
// start at one, with zero reserved for a role that has no candidate or seat.
type StagePlanningSlot struct {
	Role      string `json:"role"`
	Candidate int32  `json:"candidate,omitempty"`
	Seat      int    `json:"seat,omitempty"`
}

// Slot maps a zero-based position to a stable dispatch identity. Generation
// precedes independent checks. Only tournament has a final merge slot.
func (r *StagePlanningRound) Slot(index int64) (StagePlanningSlot, error) {
	count, err := r.JobCount()
	if err != nil {
		return StagePlanningSlot{}, err
	}
	if index < 0 || index >= count {
		return StagePlanningSlot{}, fmt.Errorf("planning position %d outside round of %d Jobs", index, count)
	}
	if index < int64(r.Candidates) {
		return StagePlanningSlot{Role: "planner", Candidate: int32(index) + 1}, nil
	}
	seats := int64(1)
	if r.Panel != nil {
		if index == count-1 {
			return StagePlanningSlot{Role: StagePlanningReducer}, nil
		}
		seats = int64(r.Panel.K)
	}
	offset := index - int64(r.Candidates)
	return StagePlanningSlot{Role: "verifier", Candidate: int32(offset/seats) + 1, Seat: int(offset%seats) + 1}, nil
}
