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

import "testing"

func TestStagePlanningSlotOrder(t *testing.T) {
	panel := &VerifyPanel{K: 2, Seats: []VerifyPanelSeat{{Lens: "scope"}, {Lens: "risk"}}, Reduce: VerifyPanelReduce{Strategy: ReducePanelStrategyDominance, MinSuccess: 1}}
	for _, tc := range []struct {
		config StagePlanningRound
		slots  []StagePlanningSlot
	}{
		{StagePlanningRound{Strategy: stageGenerateAndFilter, Candidates: 2}, []StagePlanningSlot{
			{"planner", 1, 0}, {"planner", 2, 0}, {"verifier", 1, 1}, {"verifier", 2, 1},
		}},
		{StagePlanningRound{Strategy: stageTournament, Candidates: 2, Panel: panel}, []StagePlanningSlot{
			{"planner", 1, 0}, {"planner", 2, 0}, {"verifier", 1, 1}, {"verifier", 1, 2}, {"verifier", 2, 1}, {"verifier", 2, 2}, {"reducer", 0, 0},
		}},
	} {
		cost, err := tc.config.EstimateCents(7)
		if err != nil || cost != int64(len(tc.slots))*7 {
			t.Fatal(cost, err)
		}
		for i, want := range tc.slots {
			got, err := tc.config.Slot(int64(i))
			if err != nil || got != want {
				t.Fatal(i, got, want, err)
			}
		}
		for _, i := range []int64{-1, int64(len(tc.slots))} {
			if _, err := tc.config.Slot(i); err == nil {
				t.Fatalf("accepted out-of-range job %d", i)
			}
		}
	}
	panel.K = 1
	if _, err := (&StagePlanningRound{Strategy: stageTournament, Candidates: 2, Panel: panel}).Slot(0); err == nil {
		t.Fatal("accepted changed panel")
	}
}
