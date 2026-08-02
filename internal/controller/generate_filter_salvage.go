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

// generate_filter_salvage.go — Phase 59 FAN-04 SC2/D-09/D-10: the
// generate-and-filter round's salvage record — a single, documented,
// versioned, RAG-ingestable record of ALL N candidates (winner included),
// size-bounded and redacted. The stage-then-prune round-close orchestration
// (D-11) lands in this same file in a follow-up task.
package controller

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/harness/redact"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// ============================================================
// Task 1: the salvage record (pure data model + builder)
// ============================================================

const (
	// salvageRecordAPIVersion/salvageRecordKind self-describe the record's
	// versioned schema (D-09: "a documented schema/versioned shape, not free
	// prose") so a future RAG layer can identify + version the corpus
	// without a side-channel spec.
	salvageRecordAPIVersion = "dispatch.tideproject.k8s/v1alpha1"
	salvageRecordKind       = "GenerateFilterSalvageRecord"

	// salvageMaxFindingsPerCandidate mirrors stageEvidencePacketMaxFindings'
	// established bound (task_controller.go) for the same class of content
	// (a verifier's Findings slice).
	salvageMaxFindingsPerCandidate = stageEvidencePacketMaxFindings

	// salvageMaxChildCRDsPerCandidate/salvageMaxTextLen are new D-09
	// size-discipline bounds this record introduces (per-candidate content,
	// never the whole record).
	salvageMaxChildCRDsPerCandidate = 50
	salvageMaxTextLen               = 2000
)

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

// salvageBoundText redacts s BEFORE bounding it (mirrors
// internal/harness/redact.String's own locked D-09 doctrine: truncating
// first can split a secret across the cut so the pattern no longer
// matches) then caps it to salvageMaxTextLen bytes.
func salvageBoundText(s string) string {
	s = redact.String(s)
	if len(s) <= salvageMaxTextLen {
		return s
	}
	return s[:salvageMaxTextLen] + "...[truncated]"
}

// boundSalvageFindings caps the Findings slice at
// salvageMaxFindingsPerCandidate and redact-bounds every free-text field.
func boundSalvageFindings(findings []pkgdispatch.Finding) []pkgdispatch.Finding {
	if len(findings) > salvageMaxFindingsPerCandidate {
		findings = findings[:salvageMaxFindingsPerCandidate]
	}
	bounded := make([]pkgdispatch.Finding, len(findings))
	for i, f := range findings {
		bounded[i] = pkgdispatch.Finding{
			Dimension:    f.Dimension,
			Severity:     f.Severity,
			Confidence:   f.Confidence,
			Evidence:     salvageBoundText(f.Evidence),
			SuggestedFix: salvageBoundText(f.SuggestedFix),
		}
	}
	return bounded
}

// boundSalvageChildCRDs caps the ChildCRDs slice at
// salvageMaxChildCRDsPerCandidate and redact-bounds each raw Spec's JSON.
func boundSalvageChildCRDs(children []pkgdispatch.ChildCRDSpec) []salvageChildCRD {
	if len(children) > salvageMaxChildCRDsPerCandidate {
		children = children[:salvageMaxChildCRDsPerCandidate]
	}
	bounded := make([]salvageChildCRD, len(children))
	for i, c := range children {
		bounded[i] = salvageChildCRD{
			Kind:       c.Kind,
			Name:       c.Name,
			SourcePath: c.SourcePath,
			SpecJSON:   salvageBoundText(string(c.Spec.Raw)),
		}
	}
	return bounded
}

// buildSalvageRecord assembles the round's salvage record (Task 1) from the
// N siblings' recorded verdicts (decisions, from 59-05's filter-verifier
// fold), branch refs, emitted ChildCRDSpecs (childCRDsBySibling, read from
// each candidate's OWN EnvelopeOut — the 57-22 "read the real product from
// its channel" precedent), and pick scores. Pure (no I/O): recoverable
// carries the caller's own candidateArtifactProvenMissing determination per
// candidate (Task 1's fail-closed staging doctrine) so this function stays
// a plain data transform, independently testable from any PVC/filesystem
// state.
//
// A sibling with no landed decision (never verified — e.g. Failed before
// its filter-verifier ran) is still recorded (D-10: ALL N, never a
// winner-only summary) with the fail-closed VerdictBlocked default,
// mirroring collectFilterDecisions' own unreadable-envelope fallback.
// Candidates are sorted by index for a deterministic, byte-stable record.
func buildSalvageRecord(
	round, rung string,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	childCRDsBySibling map[string][]pkgdispatch.ChildCRDSpec,
	recoverable map[string]bool,
	winner *tideprojectv1alpha3.Task,
) SalvageRecord {
	rec := SalvageRecord{
		APIVersion:  salvageRecordAPIVersion,
		Kind:        salvageRecordKind,
		Round:       round,
		Rung:        rung,
		GeneratedAt: time.Now().UTC(),
		Candidates:  make([]SalvageCandidate, 0, len(siblings)),
	}
	for i := range siblings {
		s := &siblings[i]
		d, hasDecision := decisions[s.Name]
		if !hasDecision {
			d = pkgdispatch.GateDecision{
				Verdict: pkgdispatch.VerdictBlocked,
				Summary: "candidate never landed a filter-verifier decision",
			}
		}
		rec.Candidates = append(rec.Candidates, SalvageCandidate{
			Index:       filterTidepoolIndex(s),
			Sibling:     s.Name,
			Branch:      pkggit.TaskBranchName(string(s.UID)),
			Winner:      winner != nil && s.UID == winner.UID,
			Verdict:     d.Verdict,
			Summary:     salvageBoundText(d.Summary),
			Findings:    boundSalvageFindings(d.Findings),
			ChildCRDs:   boundSalvageChildCRDs(childCRDsBySibling[s.Name]),
			Score:       filterCandidateScore(d),
			Recoverable: recoverable[s.Name],
		})
	}
	sort.Slice(rec.Candidates, func(i, j int) bool { return rec.Candidates[i].Index < rec.Candidates[j].Index })
	return rec
}

// renderMarkdown formats rec as a Markdown document — a human-readable
// table PLUS a fenced, versioned JSON block (the machine-ingestable shape a
// future RAG layer consumes, D-09) — satisfying tide-push's
// stageEnvelopeArtifacts *.md glob requirement (cmd/tide-push/main.go) with
// zero changes to that binary.
func (rec SalvageRecord) renderMarkdown() (string, error) {
	data, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return "", fmt.Errorf("renderMarkdown: marshal record: %w", err)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Generate-and-Filter Salvage Record: %s\n\n", rec.Round)
	fmt.Fprintf(&b, "- Rung: `%s`\n- Generated: %s\n- Candidates: %d\n\n", rec.Rung, rec.GeneratedAt.Format(time.RFC3339), len(rec.Candidates))
	b.WriteString("| Index | Sibling | Winner | Verdict | Score | Branch |\n")
	b.WriteString("|---|---|---|---|---|---|\n")
	for _, c := range rec.Candidates {
		fmt.Fprintf(&b, "| %d | %s | %v | %s | %d | `%s` |\n", c.Index, c.Sibling, c.Winner, c.Verdict, c.Score, c.Branch)
	}
	b.WriteString("\n## Structured Record (versioned JSON — RAG-ingestable)\n\n```json\n")
	b.Write(data)
	b.WriteString("\n```\n")
	return b.String(), nil
}

// stageSalvageRecordMarkdown writes rec's rendered Markdown to the round's
// reduce-CR-keyed envelope dir on the shared PVC (mirrors
// stageEvidencePacket's tolerant-write shape, task_controller.go) so the
// EXISTING tide-push --stage-envelopes *.md glob picks it up with zero
// changes to that binary. A write failure (no PVC mount — always true under
// envtest) is returned to the caller, which treats it as a non-fatal,
// best-effort miss (mirrors stageEvidencePacket) — the round-close
// orchestration still dispatches the stage Job with the deterministic
// candidate entries either way.
func stageSalvageRecordMarkdown(projectUID, reduceUID string, rec SalvageRecord) (string, error) {
	relPath := path.Join("envelopes", reduceUID, "SALVAGE.md")
	md, err := rec.renderMarkdown()
	if err != nil {
		return relPath, err
	}
	fullPath := filepath.Join(workspacesRoot, projectUID, "workspace", relPath)
	if mkErr := os.MkdirAll(filepath.Dir(fullPath), 0o755); mkErr != nil {
		return relPath, fmt.Errorf("stageSalvageRecordMarkdown: mkdir: %w", mkErr)
	}
	if wErr := os.WriteFile(fullPath, []byte(md), 0o644); wErr != nil {
		return relPath, fmt.Errorf("stageSalvageRecordMarkdown: write: %w", wErr)
	}
	return relPath, nil
}

// candidateRecoverabilityMap computes buildSalvageRecord's recoverable input
// from candidateArtifactProvenMissing (artifact_push.go) — kept separate
// from ensureRoundEntries (which SKIPS unrecoverable candidates from
// staging) because the RECORD must still list every candidate (D-10), only
// flagged Recoverable=false.
func candidateRecoverabilityMap(projectUID string, siblings []tideprojectv1alpha3.Task) map[string]bool {
	m := make(map[string]bool, len(siblings))
	for i := range siblings {
		s := &siblings[i]
		m[s.Name] = !candidateArtifactProvenMissing(projectUID, s)
	}
	return m
}

// roundRung returns the round's shared rung — every sibling in a
// generate-and-filter round targets the SAME rung/seam (one Rung per round,
// mirrors routeFilterZeroClear's identical derivation, tidepool.go).
func roundRung(siblings []tideprojectv1alpha3.Task) string {
	if len(siblings) == 0 {
		return ""
	}
	return siblings[0].Spec.Rung
}
