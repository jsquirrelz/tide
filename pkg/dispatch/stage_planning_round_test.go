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

import (
	"math"
	"testing"
)

func TestStagePlanningRound(t *testing.T) {
	filter := GenerateFilterLevelDefault{N: 3, Enabled: true}
	panel := &VerifyPanel{K: 2, Seats: []VerifyPanelSeat{{Model: "one"}, {Model: "two"}},
		Reduce: VerifyPanelReduce{Strategy: ReducePanelStrategyDominance, MinSuccess: 1}}
	tournament := TournamentLevelDefault{N: 3, Enabled: true, Panel: panel}
	for _, tc := range []struct {
		strategy   string
		candidates *int32
		jobs       int64
	}{
		{"generateAndFilter", nil, 6},
		{"generateAndFilter", new(int32(2)), 4},
		{"tournament", nil, 10},
		{"tournament", new(int32(2)), 7},
		{"tournament", new(int32(6)), 0},
		{"generateAndFilter", new(int32(1)), 0},
		{"other", nil, 0},
	} {
		round, err := ResolveStagePlanningRound(tc.strategy, tc.candidates, filter, tournament, 5)
		if tc.jobs == 0 {
			if err == nil {
				t.Fatal("accepted an invalid round", tc.strategy)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		cost, err := round.EstimateCents(25)
		if err != nil || cost != tc.jobs*25 {
			t.Fatal("wrong full round estimate", tc.strategy, cost, err)
		}
		if _, err := round.EstimateCents(math.MaxInt64); err == nil {
			t.Fatal("overflow admitted")
		}
		if tc.strategy == "tournament" {
			round.Panel.Seats[0].Model = "changed"
			if panel.Seats[0].Model != "one" {
				t.Fatal("round aliased operator settings")
			}
		} else if round.Panel != nil {
			t.Fatal("filter inherited a tournament panel")
		}
	}
	filter.Enabled = false
	if _, err := ResolveStagePlanningRound("generateAndFilter", new(int32(2)), filter, tournament, 5); err == nil {
		t.Fatal("candidate count enabled a disabled strategy")
	}
	tournament.Panel = nil
	if _, err := ResolveStagePlanningRound("tournament", nil, filter, tournament, 5); err == nil {
		t.Fatal("tournament without operator seats")
	}
}
