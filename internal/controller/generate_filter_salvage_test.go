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

// generate_filter_salvage_test.go — Phase 59 Plan 10 (FAN-04 D-09/D-10)
// coverage:
//
//	Task 1: buildSalvageRecord — pure, deterministic, size-bounded record
//	assembly (no client, no I/O).
package controller

import (
	"strconv"
	"strings"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// ============================================================
// Task 1: buildSalvageRecord (pure function, no client)
// ============================================================

// salvageSibling builds a Succeeded generate-and-filter candidate carrying
// owner.LabelTidepoolIndex, mirroring tidepool_filter_test.go's filterSibling
// but with a UID (buildSalvageRecord derives the branch ref from it).
func salvageSibling(name, uid string, index int) tideprojectv1alpha3.Task {
	return tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:   name,
			UID:    types.UID(uid),
			Labels: map[string]string{owner.LabelTidepoolIndex: strconv.Itoa(index)},
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
}

// TestGenerateFilterSalvage_BuildRecord_AllNCandidates_WinnerFlagged pins
// the plan's own literal acceptance criterion: an N=3 round's record has 3
// candidate entries, exactly one flagged winner, each carrying branch +
// verdict + children + score.
func TestGenerateFilterSalvage_BuildRecord_AllNCandidates_WinnerFlagged(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	s1 := salvageSibling("s1", "uid-s1", 1)
	s2 := salvageSibling("s2", "uid-s2", 2)
	siblings := []tideprojectv1alpha3.Task{s0, s1, s2}

	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictRepairable, Summary: "close but no cigar", Findings: otherFindings(2)},
		"s1": {Verdict: pkgdispatch.VerdictApproved, Summary: "clean"},
		"s2": {Verdict: pkgdispatch.VerdictBlocked, Summary: "broken"},
	}
	childCRDs := map[string][]pkgdispatch.ChildCRDSpec{
		"s0": {{Kind: "Task", Name: "t1"}},
		"s1": {{Kind: "Task", Name: "t1"}, {Kind: "Task", Name: "t2"}},
	}
	recoverable := map[string]bool{"s0": true, "s1": true, "s2": true}

	rec := buildSalvageRecord("my-round", "plan", siblings, decisions, childCRDs, recoverable, &s1)

	if rec.APIVersion == "" || rec.Kind == "" {
		t.Fatalf("record missing apiVersion/kind: %+v", rec)
	}
	if len(rec.Candidates) != 3 {
		t.Fatalf("candidate count = %d, want 3", len(rec.Candidates))
	}

	winners := 0
	bySibling := make(map[string]SalvageCandidate, 3)
	for _, c := range rec.Candidates {
		bySibling[c.Sibling] = c
		if c.Winner {
			winners++
		}
	}
	if winners != 1 {
		t.Fatalf("winner-flagged candidates = %d, want exactly 1 (got=%+v)", winners, rec.Candidates)
	}
	if !bySibling["s1"].Winner {
		t.Errorf("s1 (the winner) not flagged: %+v", bySibling["s1"])
	}

	for _, name := range []string{"s0", "s1", "s2"} {
		c, ok := bySibling[name]
		if !ok {
			t.Fatalf("candidate %q missing from record", name)
		}
		wantBranch := pkggit.TaskBranchName("uid-" + name)
		if c.Branch != wantBranch {
			t.Errorf("candidate %q branch = %q, want %q", name, c.Branch, wantBranch)
		}
		if c.Verdict == "" {
			t.Errorf("candidate %q verdict is empty", name)
		}
	}
	if len(bySibling["s1"].ChildCRDs) != 2 {
		t.Errorf("s1 childCRDs = %d, want 2", len(bySibling["s1"].ChildCRDs))
	}
	if bySibling["s0"].Score <= bySibling["s1"].Score {
		t.Errorf("s0 (2 findings) score=%d should exceed s1 (clean) score=%d", bySibling["s0"].Score, bySibling["s1"].Score)
	}

	// Deterministic ordering: sorted by index.
	for i, c := range rec.Candidates {
		if c.Index != i {
			t.Errorf("Candidates[%d].Index = %d, want %d (must sort by index)", i, c.Index, i)
		}
	}
}

// TestGenerateFilterSalvage_BuildRecord_MissingDecision_FailClosedBlocked
// proves a sibling that never landed a filter-verifier decision (e.g. it
// Failed before verification) is still recorded (D-10: ALL N, never a
// winner-only summary) with the fail-closed VerdictBlocked default.
func TestGenerateFilterSalvage_BuildRecord_MissingDecision_FailClosedBlocked(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	siblings := []tideprojectv1alpha3.Task{s0}

	rec := buildSalvageRecord("my-round", "plan", siblings, map[string]pkgdispatch.GateDecision{},
		map[string][]pkgdispatch.ChildCRDSpec{}, map[string]bool{"s0": true}, nil)

	if len(rec.Candidates) != 1 {
		t.Fatalf("candidate count = %d, want 1", len(rec.Candidates))
	}
	if rec.Candidates[0].Verdict != pkgdispatch.VerdictBlocked {
		t.Errorf("Verdict = %q, want %q (fail-closed default for a never-landed decision)", rec.Candidates[0].Verdict, pkgdispatch.VerdictBlocked)
	}
}

// TestGenerateFilterSalvage_BuildRecord_SizeBounded proves per-candidate
// content is size-bounded: an oversized Findings slice is capped, and an
// oversized Summary string is truncated.
func TestGenerateFilterSalvage_BuildRecord_SizeBounded(t *testing.T) {
	s0 := salvageSibling("s0", "uid-s0", 0)
	siblings := []tideprojectv1alpha3.Task{s0}

	longSummary := strings.Repeat("x", salvageMaxTextLen*2)
	manyFindings := otherFindings(salvageMaxFindingsPerCandidate * 2)
	manyChildren := make([]pkgdispatch.ChildCRDSpec, salvageMaxChildCRDsPerCandidate*2)
	for i := range manyChildren {
		manyChildren[i] = pkgdispatch.ChildCRDSpec{Kind: "Task", Name: "t"}
	}

	decisions := map[string]pkgdispatch.GateDecision{
		"s0": {Verdict: pkgdispatch.VerdictApproved, Summary: longSummary, Findings: manyFindings},
	}
	childCRDs := map[string][]pkgdispatch.ChildCRDSpec{"s0": manyChildren}

	rec := buildSalvageRecord("my-round", "plan", siblings, decisions, childCRDs, map[string]bool{"s0": true}, nil)

	c := rec.Candidates[0]
	if len(c.Summary) > salvageMaxTextLen+len("...[truncated]") {
		t.Errorf("Summary length = %d, want bounded near %d", len(c.Summary), salvageMaxTextLen)
	}
	if len(c.Findings) != salvageMaxFindingsPerCandidate {
		t.Errorf("Findings count = %d, want capped at %d", len(c.Findings), salvageMaxFindingsPerCandidate)
	}
	if len(c.ChildCRDs) != salvageMaxChildCRDsPerCandidate {
		t.Errorf("ChildCRDs count = %d, want capped at %d", len(c.ChildCRDs), salvageMaxChildCRDsPerCandidate)
	}
}
