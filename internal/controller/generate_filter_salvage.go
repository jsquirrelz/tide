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

// generate_filter_salvage.go — Phase 59 FAN-04 SC2/D-09..D-12: the
// generate-and-filter round's salvage record + the stage-then-prune
// round-close orchestration. Phase 61 FAN-05 D-07/D-08 grows this SAME
// record + orchestration for the tournament-selection shape (bracket
// scores/tie-break keys, merge provenance, prune-ALL-bracket-branches) —
// see the "Phase 61" sections below.
//
//  1. SalvageRecord/SalvageCandidate + buildSalvageRecord — a single,
//     documented, versioned, RAG-ingestable record of ALL N candidates
//     (winner included, D-10), size-bounded and redacted (D-09).
//  2. stageAndPruneGenerateFilterRound — fires exactly once at round close
//     (a durable once-only marker), stages the record + every candidate's
//     own already-committed content FIRST, and ONLY on a confirmed
//     successful stage computes the non-winner branch set and prunes it
//     (D-11) — never before a confirmed stage (T-59-10-01).
//  3. stageAndPruneTournamentRound (Phase 61) — the tournament-shape
//     sibling of (2): same stage-then-prune ordering/once-only-marker
//     discipline, generalized so the record carries D-07 merge provenance
//     and the prune set is EVERY bracket candidate's branch (the surviving
//     artifact lives on the separate merge member's own branch, D-05).
package controller

import (
	"time"

	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ============================================================
// Task 1: the salvage record (pure data model + builder)
// ============================================================

// SalvageRecord is the Phase 59 FAN-04 D-09/D-10 documented, versioned,
// RAG-ingestable record of ONE generate-and-filter round: every candidate
// (winner included), comparable side-by-side. Staged on the run branch via
// the existing tide-push --stage-envelopes git-as-artifact-store path under
// a round/<round-name> destPrefix (D-09). Retrieval/indexing over the
// corpus this quietly accumulates is a deferred future capability — this
// phase ships only the durable raw record.
type SalvageRecord struct {
	APIVersion  string             `json:"apiVersion"`
	Kind        string             `json:"kind"`
	Round       string             `json:"round"`
	Rung        string             `json:"rung"`
	GeneratedAt time.Time          `json:"generatedAt"`
	Candidates  []SalvageCandidate `json:"candidates"`

	// MergeProvenance (Phase 61 FAN-05 D-07) is set ONLY for a tournament
	// round: the bracket winner + merge member references, and what the
	// merge stage grafted from which floor-clearing runner-up. nil for a
	// generate-and-filter round — no merge stage exists there.
	MergeProvenance *MergeProvenance `json:"mergeProvenance,omitempty"`
}

// MergeProvenance is the Phase 61 FAN-05 D-07 record of a tournament
// round's merge stage: which bracket candidate the merge grafted onto (the
// bracket winner, recorded by name — its own SalvageCandidate entry above
// also carries Winner=true), the resulting merge member's own Task name,
// and every floor-clearing runner-up's own offered graft material.
type MergeProvenance struct {
	WinnerSibling string             `json:"winnerSibling"`
	MergeMember   string             `json:"mergeMember,omitempty"`
	GraftedFrom   []MergeGraftSource `json:"graftedFrom,omitempty"`
}

// MergeGraftSource is one runner-up's own offered graft material — mirrors
// tournament_merge.go's mergeRunnerUpRenderData (the SAME reference data the
// merge prompt itself was built from), so the salvage record's provenance
// and the merge Job's own prompt can never independently drift. Summary is
// redact-then-bound (salvageBoundText) — a SEPARATE chokepoint from the
// merge prompt's own redact.String call (tournament_merge.go); neither
// write path is assumed to inherit the other's coverage (T-61-03).
type MergeGraftSource struct {
	Sibling  string `json:"sibling"`
	Branch   string `json:"branch"`
	Score    int    `json:"score"`
	Findings int    `json:"findings"`
	Summary  string `json:"summary,omitempty"`
}

// SalvageCandidate is one round member's comparable record (D-10: winner
// included, never a winner-only summary). Findings/ChildCRDs/Summary are
// size-bounded (salvageMax* consts) and redacted-before-truncated
// (internal/harness/redact.String — D-09's "if raw envelope content flows
// through, the existing redaction chokepoint applies").
type SalvageCandidate struct {
	Index       int                   `json:"index"`
	Sibling     string                `json:"sibling"`
	Branch      string                `json:"branch"`
	Winner      bool                  `json:"winner"`
	Verdict     pkgdispatch.Verdict   `json:"verdict"`
	Summary     string                `json:"summary,omitempty"`
	Findings    []pkgdispatch.Finding `json:"findings,omitempty"`
	ChildCRDs   []salvageChildCRD     `json:"childCRDs,omitempty"`
	Score       int                   `json:"score"`
	Recoverable bool                  `json:"recoverable"`

	// BlockerCount (Phase 61 FAN-05 D-08) is the D-03 tie-break key 2
	// (rankTournamentCandidates, tournament.go: blockerCount) applied to
	// this candidate at tournament bracket-ranking time — the one D-03 key
	// NOT already derivable from this struct's own fields: Score (key 1)
	// and Index (key 4) are already present above, and the raw (pre-
	// truncation) findings count (key 3) the ranker used can differ from
	// len(Findings) once the salvageMaxFindingsPerCandidate cap truncates
	// it, so BlockerCount is recorded directly rather than re-derived.
	// Populated only for a tournament round (mergeProvenance != nil to
	// buildSalvageRecord); zero for a generate-and-filter round, where no
	// bracket ranking ever applies.
	BlockerCount int `json:"blockerCount,omitempty"`
}

// salvageChildCRD is a bounded, redacted projection of a
// pkgdispatch.ChildCRDSpec — the raw Spec RawExtension is LLM-authored JSON
// and routes through the same redact-then-bound treatment as
// Summary/Finding text (D-09).
type salvageChildCRD struct {
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	SourcePath string `json:"sourcePath,omitempty"`
	SpecJSON   string `json:"specJSON,omitempty"`
}

// ============================================================
// Task 2: stage-then-prune round-close orchestration
// ============================================================

// ============================================================
// Phase 61 FAN-05: the tournament-shape sibling of Task 2 above
// ============================================================
