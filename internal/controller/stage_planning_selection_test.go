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

package controller

import (
	"reflect"
	"testing"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestStagePlanningSelection(t *testing.T) {
	t.Parallel()
	a := pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictApproved}
	b := pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictBlocked}
	c := pkgdispatch.GateDecision{Verdict: pkgdispatch.VerdictRepairable}
	issue := a
	issue.Findings = []pkgdispatch.Finding{{Severity: "note"}}
	panel := &pkgdispatch.VerifyPanel{K: 2, Seats: []pkgdispatch.VerifyPanelSeat{{Lens: "scope"}, {Lens: "risk"}}, Reduce: pkgdispatch.VerifyPanelReduce{Strategy: pkgdispatch.ReducePanelStrategyDominance, MinSuccess: 1}}
	for _, tc := range []struct {
		name  string
		panel *pkgdispatch.VerifyPanel
		votes []pkgdispatch.GateDecision
		want  []int32
	}{
		{"filter order", nil, []pkgdispatch.GateDecision{a, a}, []int32{1, 2}},
		{"filter score", nil, []pkgdispatch.GateDecision{issue, a}, []int32{2, 1}},
		{"below floor", nil, []pkgdispatch.GateDecision{c, b}, nil},
		{"panel veto", panel, []pkgdispatch.GateDecision{a, b, issue, a}, []int32{2}},
		{"panel score", panel, []pkgdispatch.GateDecision{a, issue, a, a}, []int32{2, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := pkgdispatch.StagePlanningRound{Candidates: 2, Strategy: "generateAndFilter"}
			if tc.panel != nil {
				config.Panel = tc.panel
				config.Strategy = "tournament"
			}
			got, err := rankStageProposals(&config, tc.votes)
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatal(got, err)
			}
			if _, err := rankStageProposals(&config, tc.votes[:len(tc.votes)-1]); err == nil {
				t.Fatal("accepted incomplete panel")
			}
			if _, err := rankStageProposals(&config, append(tc.votes, b)); err == nil {
				t.Fatal("accepted extra seat")
			}
		})
	}
	panel.Reduce.Strategy = pkgdispatch.ReducePanelStrategyQuorum
	config := pkgdispatch.StagePlanningRound{Candidates: 2, Strategy: "tournament", Panel: panel}
	got, err := rankStageProposals(&config, []pkgdispatch.GateDecision{a, c, c, c})
	if err != nil || !reflect.DeepEqual(got, []int32{1}) {
		t.Fatal(got, err)
	}
}
