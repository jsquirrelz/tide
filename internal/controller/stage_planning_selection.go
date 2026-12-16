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
	"cmp"
	"fmt"
	"slices"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// rankStageProposals folds validated decisions in dispatch slot order. The
// first approved candidate wins. The remaining approved candidates may supply
// tournament merge material. An empty result means no proposal met the floor.
func rankStageProposals(
	round *pkgdispatch.StagePlanningRound, votes []pkgdispatch.GateDecision,
) ([]int32, error) {
	if _, err := round.JobCount(); err != nil {
		return nil, err
	}
	seats := 1
	if round.Panel != nil {
		seats = round.Panel.K
	}
	if int64(len(votes)) != int64(seats)*int64(round.Candidates) {
		return nil, fmt.Errorf("expected %d checks per candidate for %d proposals", seats, round.Candidates)
	}
	decisions := make([]pkgdispatch.GateDecision, round.Candidates)
	var approved []int32
	for i := range decisions {
		d := votes[i*seats]
		if round.Panel != nil {
			reduce := round.Panel.Reduce
			d = reduceGateDecisions(votes[i*seats:(i+1)*seats], reduce.Strategy, reduce.MinSuccess)
		}
		decisions[i] = d
		if d.Verdict == pkgdispatch.VerdictApproved {
			approved = append(approved, int32(i)+1)
		}
	}
	slices.SortFunc(approved, func(i, j int32) int {
		a, b := decisions[i-1], decisions[j-1]
		if round.Panel != nil {
			return compareTournamentDecisions(a, b, int(i), int(j))
		}
		return cmp.Or(cmp.Compare(filterCandidateScore(a), filterCandidateScore(b)), cmp.Compare(i, j))
	})
	return approved, nil
}
