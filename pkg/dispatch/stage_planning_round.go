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
	"cmp"
	"fmt"
	"math"
	"slices"
)

const (
	stageTournament        = "tournament"
	stageGenerateAndFilter = "generateAndFilter"
)

// StagePlanningRound pins the resolved candidate count and operator panel.
// The planner can request a count, but cannot enable a method or choose judges.
type StagePlanningRound struct {
	Strategy   string       `json:"strategy"`
	Candidates int32        `json:"candidates"`
	Panel      *VerifyPanel `json:"panel,omitempty"`
}

// ResolveStagePlanningRound only accepts the Stage entries from the installation.
// Single planning does not create a round.
func ResolveStagePlanningRound(
	strategy string, count *int32,
	filter GenerateFilterLevelDefault, tournament TournamentLevelDefault, maxShape int,
) (*StagePlanningRound, error) {
	round := &StagePlanningRound{Strategy: strategy}
	switch strategy {
	case stageGenerateAndFilter:
		if !filter.Enabled {
			return nil, fmt.Errorf("generate-and-filter is disabled for Stage planning")
		}
		round.Candidates = filter.N
	case stageTournament:
		if !tournament.Enabled || tournament.Panel == nil {
			return nil, fmt.Errorf("stage tournament requires an enabled operator panel")
		}
		if err := validateVerifyPanel("stage", tournament.Panel); err != nil {
			return nil, err
		}
		panel := *tournament.Panel
		panel.Seats = slices.Clone(panel.Seats)
		round.Panel = &panel
		round.Candidates = tournament.N
	default:
		return nil, fmt.Errorf("unsupported Stage round strategy %q", strategy)
	}
	if count != nil {
		round.Candidates = *count
	}
	if round.Candidates < 2 || int(round.Candidates) > maxShape {
		return nil, fmt.Errorf("stage planning requires 2 to %d candidates, got %d", maxShape, round.Candidates)
	}
	return round, nil
}

// EstimateCents covers every planner and independent check up front. Only
// tournament needs an additional merge Job. The filter fold runs locally.
func (r *StagePlanningRound) EstimateCents(perJob int64) (int64, error) {
	jobs, err := r.JobCount()
	if err != nil {
		return 0, err
	}
	if perJob <= 0 || perJob > math.MaxInt64/jobs {
		return 0, fmt.Errorf("invalid or overflowing Stage planning round estimate")
	}
	return jobs * perJob, nil
}

// JobCount validates the round before computing its bounded dispatch count.
func (r *StagePlanningRound) JobCount() (int64, error) {
	if r == nil || r.Candidates < 2 {
		return 0, fmt.Errorf("invalid Stage planning round")
	}
	n := int64(r.Candidates)
	var jobs int64
	switch {
	case r.Strategy == stageGenerateAndFilter && r.Panel == nil:
		jobs = n * 2
	case r.Strategy == stageTournament && r.Panel != nil:
		if err := validateVerifyPanel("stage", r.Panel); err != nil {
			return 0, err
		}
		jobs = n*(1+int64(r.Panel.K)) + 1
	default:
		return 0, fmt.Errorf("inconsistent Stage planning strategy and panel")
	}
	return jobs, nil
}

// FilterCandidateScore preserves the existing Tidepool weighting. Only a
// blocker has special severity. Lower scores win among approved proposals.
func FilterCandidateScore(d GateDecision) int {
	score := 0
	for _, finding := range d.Findings {
		if finding.Severity == "blocker" {
			score += 1000
		} else {
			score++
		}
	}
	return score
}

// RankFilteredProposals returns one-based candidate positions. Both the
// publisher and admission webhook recompute the same decision independently.
func RankFilteredProposals(round *StagePlanningRound, votes []GateDecision) ([]int32, error) {
	if _, err := round.JobCount(); err != nil {
		return nil, err
	}
	if round.Panel != nil || len(votes) != int(round.Candidates) {
		return nil, fmt.Errorf("filter requires one decision per candidate")
	}
	var approved []int32
	for i, v := range votes {
		if v.Verdict == VerdictApproved {
			approved = append(approved, int32(i+1))
		}
	}
	slices.SortFunc(approved, func(a, b int32) int {
		return cmp.Or(cmp.Compare(FilterCandidateScore(votes[a-1]), FilterCandidateScore(votes[b-1])), cmp.Compare(a, b))
	})
	return approved, nil
}

// TournamentBlockerCount counts the findings with blocker severity.
func TournamentBlockerCount(d GateDecision) int {
	n := 0
	for _, f := range d.Findings {
		if f.Severity == "blocker" {
			n++
		}
	}
	return n
}

// CompareTournamentDecisions ranks approved candidates. Legacy Task labels
// and Stage round ordinals supply the final tiebreak.
func CompareTournamentDecisions(a, b GateDecision, ai, bi int) int {
	if n := cmp.Compare(FilterCandidateScore(a), FilterCandidateScore(b)); n != 0 {
		return n
	}
	if n := cmp.Compare(TournamentBlockerCount(a), TournamentBlockerCount(b)); n != 0 {
		return n
	}
	return cmp.Or(cmp.Compare(len(a.Findings), len(b.Findings)), cmp.Compare(ai, bi))
}

// RankStageProposals folds validated decisions in dispatch slot order. The
// first approved candidate wins. The remaining approved candidates may supply
// tournament merge material. An empty result means no proposal met the floor.
func RankStageProposals(
	round *StagePlanningRound, votes []GateDecision,
) ([]int32, error) {
	if _, err := round.JobCount(); err != nil {
		return nil, err
	}
	if round.Panel == nil {
		return RankFilteredProposals(round, votes)
	}
	seats := round.Panel.K
	if int64(len(votes)) != int64(seats)*int64(round.Candidates) {
		return nil, fmt.Errorf("expected %d checks per candidate for %d proposals", seats, round.Candidates)
	}
	decisions := make([]GateDecision, round.Candidates)
	var approved []int32
	for i := range decisions {
		reduce := round.Panel.Reduce
		d := ReduceGateDecisions(votes[i*seats:(i+1)*seats], reduce.Strategy, reduce.MinSuccess)
		decisions[i] = d
		if d.Verdict == VerdictApproved {
			approved = append(approved, int32(i)+1)
		}
	}
	slices.SortFunc(approved, func(i, j int32) int {
		a, b := decisions[i-1], decisions[j-1]
		return CompareTournamentDecisions(a, b, int(i), int(j))
	})
	return approved, nil
}
