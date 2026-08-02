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

// tidepool_filter_test.go — Phase 59 Plan 05 (FAN-04 D-05/D-06) coverage:
//
//	Task 1: pickFilterWinner — pure, deterministic severity-weighted
//	selection (no client, no I/O).
//	Task 2: dispatchTidepoolReduce's "filter" case — N per-candidate K=1
//	ReadOnly filter-verifier Jobs, concurrency-capped, zero judge Jobs.
//	Task 3: handleTidepoolFilterCompletion — fold N landed verdicts into one
//	stamped winner (or a distinguishable zero-clear), settling exactly once.
package controller

import (
	"strconv"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ============================================================
// Task 1: pickFilterWinner (pure function, no client)
// ============================================================

// filterSibling builds a minimal Succeeded/Failed sibling Task carrying
// LabelTidepoolIndex — the D-06 tiebreak key pickFilterWinner reads.
func filterSibling(name string, index int, phase string) tideprojectv1alpha3.Task {
	return tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			Labels: map[string]string{owner.LabelTidepoolIndex: strconv.Itoa(index)},
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: phase},
	}
}

func blockerFindings(n int) []pkgdispatch.Finding {
	findings := make([]pkgdispatch.Finding, n)
	for i := range findings {
		findings[i] = pkgdispatch.Finding{Severity: gateCommandFindingSeverity}
	}
	return findings
}

func otherFindings(n int) []pkgdispatch.Finding {
	findings := make([]pkgdispatch.Finding, n)
	for i := range findings {
		findings[i] = pkgdispatch.Finding{Severity: "advisory"}
	}
	return findings
}

func TestPickFilterWinner_SingleFloorClearer_Wins(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0}, decisions)
	if got == nil || got.Name != "s0" {
		t.Fatalf("pickFilterWinner: got %+v, want s0", got)
	}
}

func TestPickFilterWinner_TwoClearers_FewerBlockersWins(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictRepairable, Findings: blockerFindings(2)},
		"s1": {Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(1)},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (1 other-finding beats 2 blockers)", got)
	}
}

// TestPickFilterWinner_TieBreak_LowerIndexWins_NotName proves the D-06
// tiebreak reads LabelTidepoolIndex, NOT sibling.Name (Pitfall 3): the
// lower-index sibling's NAME sorts LEXICOGRAPHICALLY AFTER the higher-index
// sibling's name, so a name-based tiebreak (pickQuorumWinner's own,
// deliberately wrong precedent for this strategy) would pick the WRONG one.
func TestPickFilterWinner_TieBreak_LowerIndexWins_NotName(t *testing.T) {
	sLowIndexHighName := filterSibling("z-candidate", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	sHighIndexLowName := filterSibling("a-candidate", 2, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"z-candidate": {Verdict: pkgdispatch.VerdictApproved},
		"a-candidate": {Verdict: pkgdispatch.VerdictApproved},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{sHighIndexLowName, sLowIndexHighName}, decisions)
	if got == nil || got.Name != "z-candidate" {
		t.Fatalf("pickFilterWinner: got %+v, want z-candidate (index 1, proves index tiebreak not name)", got)
	}
}

// TestPickFilterWinner_EqualScoreTie_S1BeatsS2 mirrors the plan's own AC
// literally: equal score between index-2 "s2" and index-1 "s1" picks s1.
func TestPickFilterWinner_EqualScoreTie_S1BeatsS2(t *testing.T) {
	s2 := filterSibling("s2", 2, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s2": {Verdict: pkgdispatch.VerdictApproved},
		"s1": {Verdict: pkgdispatch.VerdictApproved},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s2, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (lower index)", got)
	}
}

func TestPickFilterWinner_BlockedCandidate_ExcludedEvenWithFewerFindings(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseSucceeded)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictBlocked}, // zero findings, but BLOCKED never floor-clears
		"s1": {Verdict: pkgdispatch.VerdictRepairable, Findings: otherFindings(5)},
	}
	got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions)
	if got == nil || got.Name != "s1" {
		t.Fatalf("pickFilterWinner: got %+v, want s1 (BLOCKED s0 excluded despite fewer findings)", got)
	}
}

func TestPickFilterWinner_ZeroClearers_ReturnsNil(t *testing.T) {
	s0 := filterSibling("s0", 0, tideprojectv1alpha3.LevelPhaseSucceeded)
	s1 := filterSibling("s1", 1, tideprojectv1alpha3.LevelPhaseFailed)
	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictBlocked},
		// s1 never verified (Failed) — no decision entry at all.
	}
	if got := pickFilterWinner([]tideprojectv1alpha3.Task{s0, s1}, decisions); got != nil {
		t.Errorf("pickFilterWinner: got %+v, want nil (zero floor-clearers)", got)
	}
}
