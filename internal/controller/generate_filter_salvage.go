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
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/harness/redact"
	"github.com/jsquirrelz/tide/internal/owner"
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
//
// mergeProvenance (Phase 61 FAN-05 D-07/D-08) is the tournament branch:
// non-nil ONLY for a tournament round (buildTournamentMergeProvenance,
// below) — it is copied onto the record's own MergeProvenance field, and
// its non-nil-ness ALSO gates whether each candidate's D-03 BlockerCount tie-
// break key is populated (a generate-and-filter round has no bracket
// ranking, so BlockerCount stays zero there). nil for every existing
// generate-and-filter caller (D-08 is purely additive — the generate-and-
// filter shape is byte-for-byte unaffected apart from the new omitempty
// fields serializing as absent).
func buildSalvageRecord(
	round, rung string,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	childCRDsBySibling map[string][]pkgdispatch.ChildCRDSpec,
	recoverable map[string]bool,
	winner *tideprojectv1alpha3.Task,
	mergeProvenance *MergeProvenance,
) SalvageRecord {
	rec := SalvageRecord{
		APIVersion:      salvageRecordAPIVersion,
		Kind:            salvageRecordKind,
		Round:           round,
		Rung:            rung,
		GeneratedAt:     time.Now().UTC(),
		Candidates:      make([]SalvageCandidate, 0, len(siblings)),
		MergeProvenance: mergeProvenance,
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
		candidate := SalvageCandidate{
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
		}
		if mergeProvenance != nil {
			// Tournament branch (D-08): the D-03 tie-break key the record's
			// own Score/Index fields don't already carry — see
			// SalvageCandidate.BlockerCount's own doc comment.
			candidate.BlockerCount = blockerCount(d)
		}
		rec.Candidates = append(rec.Candidates, candidate)
	}
	sort.Slice(rec.Candidates, func(i, j int) bool { return rec.Candidates[i].Index < rec.Candidates[j].Index })
	return rec
}

// buildTournamentMergeProvenance assembles the D-07 MergeProvenance record:
// the bracket winner + merge member references, and every floor-clearing
// runner-up's own offered graft material (name/branch/score/findings/
// summary — the SAME reference data renderTournamentMergePrompt,
// tournament_merge.go, built the merge prompt from, so the salvage record's
// provenance and the merge Job's own prompt can never independently drift).
// Every free-text field routes through salvageBoundText (redact-then-bound,
// T-61-03) — a chokepoint SEPARATE from the merge prompt's own
// redact.String call; neither write path inherits the other's coverage for
// free. nil bracketWinner (defensive — dispatchTournamentReduce never calls
// the merge seam without a ranked winner) yields a nil record, matching
// buildSalvageRecord's own mergeProvenance==nil "not a tournament round"
// convention.
func buildTournamentMergeProvenance(bracketWinner, mergeMember *tideprojectv1alpha3.Task, graftMaterial []*tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) *MergeProvenance {
	if bracketWinner == nil {
		return nil
	}
	prov := &MergeProvenance{WinnerSibling: bracketWinner.Name}
	if mergeMember != nil {
		prov.MergeMember = mergeMember.Name
	}
	for _, g := range graftMaterial {
		d := decisions[g.Name]
		prov.GraftedFrom = append(prov.GraftedFrom, MergeGraftSource{
			Sibling:  g.Name,
			Branch:   pkggit.TaskBranchName(string(g.UID)),
			Score:    filterCandidateScore(d),
			Findings: len(d.Findings),
			Summary:  salvageBoundText(d.Summary),
		})
	}
	return prov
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

// ============================================================
// Task 2: stage-then-prune round-close orchestration
// ============================================================

// Phase 59 FAN-04 D-09..D-11 once-only durable marker. Package-local
// Condition Type/Reason — this plan's file scope does not touch
// api/v1alpha3/shared_types.go, mirroring 59-07's own
// GenerateFilterRoundParked precedent (hosting_chain.go). Stamped True on
// the filter reduce CR once the round's salvage record has staged AND the
// non-winner branch prune has been attempted (success or failure — see
// stageAndPruneGenerateFilterRound's own doc comment), so a re-reconcile
// after round close never re-stages or re-prunes (T-59-10-04).
const (
	conditionGenerateFilterSalvagePruned = "GenerateFilterSalvagePruned"
	reasonGenerateFilterSalvageComplete  = "GenerateFilterSalvageComplete"
)

// generateFilterStageJobName/generateFilterPruneJobName are deterministic,
// keyed on the reduce CR's own UID — unique per round dispatch, mirroring
// WinnerCarryReporterJobNameFor's own uniqueness argument (reporter_jobspec.go):
// never collides with the project-singleton tide-push-<project.UID> Job
// (artifact_push.go/boundary_push.go) or any other round's own Jobs.
func generateFilterStageJobName(reduceUID string) string {
	return fmt.Sprintf("tide-push-genfilter-stage-%s", reduceUID)
}

func generateFilterPruneJobName(reduceUID string) string {
	return fmt.Sprintf("tide-push-genfilter-prune-%s", reduceUID)
}

// nonWinnerBranches returns the D-11 deletion set: every sibling's own
// tide/wt-<uid> branch EXCEPT the winner's — never a broader scan. siblings
// is already scoped to this round's own LabelTidepoolGroup by the caller's
// upstream listTidepoolSiblings call (T-59-10-02: the deletion set can never
// include a branch outside the round because this function only ever sees
// the round's own group).
func nonWinnerBranches(siblings []tideprojectv1alpha3.Task, winner *tideprojectv1alpha3.Task) []string {
	branches := make([]string, 0, len(siblings))
	for i := range siblings {
		s := &siblings[i]
		if winner != nil && s.UID == winner.UID {
			continue
		}
		branches = append(branches, pkggit.TaskBranchName(string(s.UID)))
	}
	return branches
}

// buildGenerateFilterPushJob constructs a round-scoped tide-push Job by
// reusing buildPushJob (push_helpers.go) and overriding Name + OwnerRef —
// mirrors triggerWaveIntegrationJob's own established override shape
// (boundary_push.go), never a hand-rolled duplicate Job spec. Owned by the
// reduce Task (not the Project) so Task-deletion cascade cleanup applies
// exactly like every other Job this reduce CR's own round dispatches
// (filter-verifier Jobs, the winner-carry reporter). job.OwnerReferences is
// cleared before re-stamping: controllerutil.SetControllerReference errors
// on a second, different controller owner, and buildPushJob already stamped
// Project. The re-stamp's error is PROPAGATED (Phase 59 code review WR-07,
// closing the class of bug triggerWaveIntegrationJob's own
// `_ = owner.EnsureOwnerRef` return-ignore exemplifies): a Job created with
// no controller owner would never be garbage-collected on reduce deletion.
func (r *TaskReconciler) buildGenerateFilterPushJob(
	project *tideprojectv1alpha3.Project,
	reduce *tideprojectv1alpha3.Task,
	jobName, commitMessage string,
	stageEnvelopes, deleteBranches []string,
) (*batchv1.Job, error) {
	agentName, agentEmail := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	pushOpts := PushOptions{
		TidePushImage:  r.Deps.TidePushImage,
		Branch:         project.Status.Git.BranchName,
		LastPushedSHA:  project.Status.Git.LastPushedSHA,
		CommitMessage:  commitMessage,
		LeaksConfigMap: project.Spec.Git.LeaksConfigRef,
		StageEnvelopes: stageEnvelopes,
		DeleteBranches: deleteBranches,
		AgentName:      agentName,
		AgentEmail:     agentEmail,
	}
	job := buildPushJob(project, r.sharedPVCName(), pushOpts, r.Scheme)
	job.Name = jobName
	job.OwnerReferences = nil
	if oErr := owner.EnsureOwnerRef(job, reduce, r.Scheme); oErr != nil {
		return nil, fmt.Errorf("buildGenerateFilterPushJob: own push Job %q under reduce %q: %w", jobName, reduce.Name, oErr)
	}
	return job, nil
}

// collectCandidateChildCRDs reads each sibling's OWN EnvelopeOut.ChildCRDs
// (never the filter-verifier's own envelope, which carries a Verdict but
// never a candidate's real product) — the SAME "read the real product from
// its channel" precedent 57-22's siblingChildEvidence established for
// shadow-floor evidence. Best-effort: an unreadable envelope yields an
// empty slice for that candidate — the salvage record still records its
// verdict/branch/score; one unreadable envelope never blocks the whole
// record.
func (r *TaskReconciler) collectCandidateChildCRDs(ctx context.Context, projectUID string, siblings []tideprojectv1alpha3.Task) map[string][]pkgdispatch.ChildCRDSpec {
	out := make(map[string][]pkgdispatch.ChildCRDSpec, len(siblings))
	if r.Deps.EnvReader == nil {
		return out
	}
	for i := range siblings {
		s := &siblings[i]
		reader := completionAPIReader(r.Deps.CompletionReader, r.Client)
		job := &batchv1.Job{}
		if _, bound := r.Deps.EnvReader.(podjob.CompletedEnvelopeReader); bound {
			if err := reader.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: podjob.JobName(s.UID, s.Status.Attempt)}, job); err != nil {
				continue
			}
		}
		envOut, err := readCompletedReceipt(ctx, reader, r.Deps.EnvReader, projectUID, s, job)
		if err != nil {
			continue
		}
		out[s.Name] = envOut.ChildCRDs
	}
	return out
}

// markGenerateFilterSalvageComplete stamps the once-only marker True —
// terminal for THIS orchestration regardless of whether staging/pruning
// actually succeeded (see stageAndPruneGenerateFilterRound's arms): the
// marker's job is to prevent re-firing, not to record success.
func (r *TaskReconciler) markGenerateFilterSalvageComplete(ctx context.Context, task *tideprojectv1alpha3.Task, message string) error {
	base := task.DeepCopy()
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               conditionGenerateFilterSalvagePruned,
		Status:             metav1.ConditionTrue,
		Reason:             reasonGenerateFilterSalvageComplete,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, client.MergeFrom(base)); err != nil {
		return fmt.Errorf("markGenerateFilterSalvageComplete: patch reduce condition: %w", err)
	}
	return nil
}

// parkGenerateFilterSalvagePending parks the reduce CR Pending with a
// bounded 10s requeue while the stage or prune Job has not yet reached a
// terminal phase — mirrors parkTidepoolReduceCarryPending's exact shape
// (tidepool.go).
func (r *TaskReconciler) parkGenerateFilterSalvagePending(ctx context.Context, task *tideprojectv1alpha3.Task, message string) (taskGateResult, error) {
	base := task.DeepCopy()
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReconciling,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, client.MergeFrom(base)); err != nil {
		return taskGateResult{}, fmt.Errorf("parkGenerateFilterSalvagePending: patch reduce pending: %w", err)
	}
	return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil
}

// stageAndPruneGenerateFilterRound is the Phase 59 FAN-04 D-09..D-11
// round-close orchestration: fires exactly once (gated by the
// conditionGenerateFilterSalvagePruned once-only marker, T-59-10-04),
// stages the round's salvage record + every candidate's own already-
// committed content FIRST (D-09/D-10), and ONLY on a confirmed successful
// stage computes the non-winner branch deletion set and invokes
// tide-push --delete-branches for exactly that set (D-11). A stage failure
// aborts before any prune (T-59-10-01 — no data loss, branches remain); a
// prune failure is surfaced (an Event) but the record is already durable.
//
// Two DEDICATED, sequentially-dispatched Jobs (never the project-singleton
// tide-push-<project.UID> Job) give the controller its own independently
// observable stage-then-prune gate — defense in depth on top of tide-push's
// own internal post-push-success sequencing (59-04's finishPushSuccess):
// this function's own state machine NEVER creates the prune Job until it
// has independently observed the stage Job's terminal Succeeded state.
//
// Returns proceed=true once the orchestration has reached its OWN terminal
// state (whether or not staging/pruning actually succeeded) so the caller
// (handleTidepoolFilterCompletion, task_controller.go) can finalize the
// reduce CR; proceed=false means the caller must return gateResult
// (a park/requeue) without finalizing.
func (r *TaskReconciler) stageAndPruneGenerateFilterRound(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	winner *tideprojectv1alpha3.Task,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	project *tideprojectv1alpha3.Project,
) (proceed bool, gateResult taskGateResult, err error) {
	logger := logf.FromContext(ctx)

	if meta.IsStatusConditionTrue(task.Status.Conditions, conditionGenerateFilterSalvagePruned) {
		return true, taskGateResult{}, nil // T-59-10-04: already done — never re-stage/re-prune
	}
	if project == nil || project.Spec.Git == nil || project.Spec.Git.RepoURL == "" || r.Deps.TidePushImage == "" {
		// Never pushable — mirrors triggerArtifactPush's own silent-skip
		// contract. Mark complete rather than parking forever on a config
		// state a requeue can never change (mirrors
		// maybeTriggerTaskFindingsPush's findingsPushIneligible posture).
		if mErr := r.markGenerateFilterSalvageComplete(ctx, task, "salvage skipped: project not push-configured"); mErr != nil {
			return false, taskGateResult{}, mErr
		}
		return true, taskGateResult{}, nil
	}

	stageJobName := generateFilterStageJobName(string(task.UID))
	var stageJob batchv1.Job
	getErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: stageJobName}, &stageJob)
	switch {
	case getErr == nil:
		if !isJobTerminal(&stageJob) {
			gr, pErr := r.parkGenerateFilterSalvagePending(ctx, task, "waiting for the round's salvage-record stage to complete")
			return false, gr, pErr
		}
		if isJobFailed(&stageJob) {
			// T-59-10-01: a stage failure aborts before any prune — never
			// dispatch the delete-branches Job. Surfaced (Event), not
			// retried forever: the winner's own product has already been
			// carried; only the salvage/prune step is degraded.
			if r.Deps.Recorder != nil {
				r.Deps.Recorder.Event(task, corev1.EventTypeWarning, "GenerateFilterSalvageStageFailed",
					"salvage-record stage failed: non-winner branches were NOT pruned (no data loss — branches remain on the remote)")
			}
			if mErr := r.markGenerateFilterSalvageComplete(ctx, task, "salvage stage failed; prune skipped (no data loss)"); mErr != nil {
				return false, taskGateResult{}, mErr
			}
			return true, taskGateResult{}, nil
		}
		// stage Job Succeeded — fall through to the prune leg below.
	case apierrors.IsNotFound(getErr):
		entries := ensureRoundEntries(string(project.UID), task.Name, siblings)
		recoverable := candidateRecoverabilityMap(string(project.UID), siblings)
		childCRDs := r.collectCandidateChildCRDs(ctx, string(project.UID), siblings)
		rec := buildSalvageRecord(task.Name, roundRung(siblings), siblings, decisions, childCRDs, recoverable, winner, nil)
		summaryPath, wErr := stageSalvageRecordMarkdown(string(project.UID), string(task.UID), rec)
		stageEnvelopes := entries
		if wErr != nil {
			// Fail-closed like ensureRoundEntries' own unrecoverable-candidate
			// guard: a write that got as far as MkdirAll but failed WriteFile
			// (e.g. disk full) would otherwise leave envelopes/<reduceUID>/
			// EXISTING but EMPTY — staging that entry anyway would hard-fail
			// tide-push's stageEnvelopeArtifacts glob for the WHOLE
			// cumulative push (the round-summary dir isn't the "task" kind
			// exemption). Never emit an entry the write didn't actually land
			// (non-fatal — the candidate entries + the loser-branch prune
			// still proceed; only the round-summary doc is missing this lap).
			logger.V(1).Info("stage salvage record markdown failed (non-fatal; workspace PVC likely not mounted, e.g. envtest); omitting the round-summary entry from this stage",
				"task", task.Name, "path", summaryPath, "error", wErr.Error())
		} else {
			summaryEntry := stageEntry("round", task.Name, string(task.UID))
			stageEnvelopes = append([]string{summaryEntry}, entries...)
		}

		job, bErr := r.buildGenerateFilterPushJob(project, task, stageJobName,
			fmt.Sprintf("tide: stage generate-and-filter salvage record (%s)", task.Name),
			stageEnvelopes, nil)
		if bErr != nil {
			return false, taskGateResult{}, bErr
		}
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) {
			return false, taskGateResult{}, fmt.Errorf("stageAndPruneGenerateFilterRound: create stage job: %w", cErr)
		}
		gr, pErr := r.parkGenerateFilterSalvagePending(ctx, task, "dispatched the round's salvage-record stage")
		return false, gr, pErr
	default:
		return false, taskGateResult{}, fmt.Errorf("stageAndPruneGenerateFilterRound: get stage job: %w", getErr)
	}

	deleteBranches := nonWinnerBranches(siblings, winner)
	if len(deleteBranches) == 0 {
		if mErr := r.markGenerateFilterSalvageComplete(ctx, task, "salvage staged; no non-winner branches to prune"); mErr != nil {
			return false, taskGateResult{}, mErr
		}
		return true, taskGateResult{}, nil
	}

	pruneJobName := generateFilterPruneJobName(string(task.UID))
	var pruneJob batchv1.Job
	getErr = r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: pruneJobName}, &pruneJob)
	switch {
	case getErr == nil:
		if !isJobTerminal(&pruneJob) {
			gr, pErr := r.parkGenerateFilterSalvagePending(ctx, task, "waiting for the non-winner branch prune to complete")
			return false, gr, pErr
		}
		if isJobFailed(&pruneJob) && r.Deps.Recorder != nil {
			r.Deps.Recorder.Event(task, corev1.EventTypeWarning, "GenerateFilterPruneFailed",
				"non-winner branch prune failed; the salvage record is already durable")
		}
		if mErr := r.markGenerateFilterSalvageComplete(ctx, task, "salvage staged; prune attempted"); mErr != nil {
			return false, taskGateResult{}, mErr
		}
		return true, taskGateResult{}, nil
	case apierrors.IsNotFound(getErr):
		// T-59-10-01: only reached after the stage Job was independently
		// observed Succeeded above — never before a confirmed stage.
		job, bErr := r.buildGenerateFilterPushJob(project, task, pruneJobName,
			fmt.Sprintf("tide: prune non-winner branches (%s)", task.Name),
			nil, deleteBranches)
		if bErr != nil {
			return false, taskGateResult{}, bErr
		}
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) {
			return false, taskGateResult{}, fmt.Errorf("stageAndPruneGenerateFilterRound: create prune job: %w", cErr)
		}
		gr, pErr := r.parkGenerateFilterSalvagePending(ctx, task, "dispatched the non-winner branch prune")
		return false, gr, pErr
	default:
		return false, taskGateResult{}, fmt.Errorf("stageAndPruneGenerateFilterRound: get prune job: %w", getErr)
	}
}

// ============================================================
// Phase 61 FAN-05: the tournament-shape sibling of Task 2 above
// ============================================================

// conditionTournamentSalvagePruned/reasonTournamentSalvageComplete mirror
// conditionGenerateFilterSalvagePruned/reasonGenerateFilterSalvageComplete
// with the tournament round's OWN once-only marker — a distinct Condition
// Type so the two round kinds' close orchestrations never share state, even
// though a tournament reduce and a generate-and-filter reduce are always
// separate Task CRs in practice.
const (
	conditionTournamentSalvagePruned = "TournamentSalvagePruned"
	reasonTournamentSalvageComplete  = "TournamentSalvageComplete"
)

// tournamentStageJobName/tournamentPruneJobName mirror
// generateFilterStageJobName/generateFilterPruneJobName's own
// keyed-on-the-reduce-CR's-own-UID uniqueness argument — never collides with
// the project-singleton tide-push Job, a generate-and-filter round's own
// stage/prune Jobs, or any other tournament round's own Jobs.
func tournamentStageJobName(reduceUID string) string {
	return fmt.Sprintf("tide-push-tournament-stage-%s", reduceUID)
}

func tournamentPruneJobName(reduceUID string) string {
	return fmt.Sprintf("tide-push-tournament-prune-%s", reduceUID)
}

// markTournamentSalvageComplete/parkTournamentSalvagePending mirror
// markGenerateFilterSalvageComplete/parkGenerateFilterSalvagePending exactly
// (same once-only-marker-regardless-of-outcome and bounded-requeue-park
// doctrine), worded for the tournament round and stamping the tournament's
// own Condition Type.
func (r *TaskReconciler) markTournamentSalvageComplete(ctx context.Context, task *tideprojectv1alpha3.Task, message string) error {
	base := task.DeepCopy()
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               conditionTournamentSalvagePruned,
		Status:             metav1.ConditionTrue,
		Reason:             reasonTournamentSalvageComplete,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, client.MergeFrom(base)); err != nil {
		return fmt.Errorf("markTournamentSalvageComplete: patch reduce condition: %w", err)
	}
	return nil
}

func (r *TaskReconciler) parkTournamentSalvagePending(ctx context.Context, task *tideprojectv1alpha3.Task, message string) (taskGateResult, error) {
	base := task.DeepCopy()
	task.Status.Phase = tideprojectv1alpha3.LevelPhasePending
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionReconciling,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonAwaitingDispatch,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	if err := r.Status().Patch(ctx, task, client.MergeFrom(base)); err != nil {
		return taskGateResult{}, fmt.Errorf("parkTournamentSalvagePending: patch reduce pending: %w", err)
	}
	return taskGateResult{shouldHalt: true, result: ctrl.Result{RequeueAfter: 10 * time.Second}}, nil
}

// stageAndPruneTournamentRound is the tournament-shape sibling of
// stageAndPruneGenerateFilterRound: the SAME stage-then-prune ordering and
// once-only-marker discipline (T-59-10-01/T-59-10-04 apply identically
// here — "never prune before a confirmed stage", "a re-reconcile after
// close never re-fires"), generalized for the tournament shape's two
// structural differences:
//
//  1. The record's MergeProvenance carries what the merge grafted from
//     which runner-up (D-07), built via buildTournamentMergeProvenance.
//  2. The prune deletion set is EVERY bracket candidate's own branch —
//     including the bracket winner's, per the phase's "non-winner branches
//     (including the non-merge candidates) are pruned" truth — never
//     siblings-minus-one. The surviving artifact lives on the merge
//     member's OWN branch, a Task entirely outside the siblings slice, so
//     nonWinnerBranches(siblings, nil) (no sibling UID ever matches a nil
//     winner) is reused UNMODIFIED to compute "all N" rather than "N-1".
//
// Called from ensureTournamentMerge (tournament_merge.go) once the merge
// member has been observed Succeeded and carried — mirrors
// handleTidepoolFilterCompletion's own proceed/gateResult call shape
// (task_controller.go) exactly, so the caller's park-vs-finalize decision is
// identical in shape to the generate-and-filter completion path.
func (r *TaskReconciler) stageAndPruneTournamentRound(
	ctx context.Context,
	task *tideprojectv1alpha3.Task,
	bracketWinner *tideprojectv1alpha3.Task,
	mergeMember *tideprojectv1alpha3.Task,
	graftMaterial []*tideprojectv1alpha3.Task,
	siblings []tideprojectv1alpha3.Task,
	decisions map[string]pkgdispatch.GateDecision,
	project *tideprojectv1alpha3.Project,
) (proceed bool, gateResult taskGateResult, err error) {
	logger := logf.FromContext(ctx)

	if meta.IsStatusConditionTrue(task.Status.Conditions, conditionTournamentSalvagePruned) {
		return true, taskGateResult{}, nil // T-59-10-04 precedent: already done — never re-stage/re-prune
	}
	if project == nil || project.Spec.Git == nil || project.Spec.Git.RepoURL == "" || r.Deps.TidePushImage == "" {
		if mErr := r.markTournamentSalvageComplete(ctx, task, "salvage skipped: project not push-configured"); mErr != nil {
			return false, taskGateResult{}, mErr
		}
		return true, taskGateResult{}, nil
	}

	stageJobName := tournamentStageJobName(string(task.UID))
	var stageJob batchv1.Job
	getErr := r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: stageJobName}, &stageJob)
	switch {
	case getErr == nil:
		if !isJobTerminal(&stageJob) {
			gr, pErr := r.parkTournamentSalvagePending(ctx, task, "waiting for the tournament round's salvage-record stage to complete")
			return false, gr, pErr
		}
		if isJobFailed(&stageJob) {
			// T-59-10-01: a stage failure aborts before any prune — the
			// merge member's own product has already been carried; only the
			// salvage/prune step is degraded (no data loss — the bracket
			// candidates' branches remain on the remote).
			if r.Deps.Recorder != nil {
				r.Deps.Recorder.Event(task, corev1.EventTypeWarning, "TournamentSalvageStageFailed",
					"salvage-record stage failed: bracket candidate branches were NOT pruned (no data loss — branches remain on the remote)")
			}
			if mErr := r.markTournamentSalvageComplete(ctx, task, "salvage stage failed; prune skipped (no data loss)"); mErr != nil {
				return false, taskGateResult{}, mErr
			}
			return true, taskGateResult{}, nil
		}
		// stage Job Succeeded — fall through to the prune leg below.
	case apierrors.IsNotFound(getErr):
		entries := ensureRoundEntries(string(project.UID), task.Name, siblings)
		recoverable := candidateRecoverabilityMap(string(project.UID), siblings)
		childCRDs := r.collectCandidateChildCRDs(ctx, string(project.UID), siblings)
		mergeProvenance := buildTournamentMergeProvenance(bracketWinner, mergeMember, graftMaterial, decisions)
		rec := buildSalvageRecord(task.Name, roundRung(siblings), siblings, decisions, childCRDs, recoverable, bracketWinner, mergeProvenance)
		summaryPath, wErr := stageSalvageRecordMarkdown(string(project.UID), string(task.UID), rec)
		stageEnvelopes := entries
		if wErr != nil {
			// Fail-closed like stageAndPruneGenerateFilterRound's own
			// unrecoverable-write guard — never emit a round-summary entry
			// the write didn't actually land (non-fatal; the per-candidate
			// entries + the bracket-branch prune still proceed).
			logger.V(1).Info("stage tournament salvage record markdown failed (non-fatal; workspace PVC likely not mounted, e.g. envtest); omitting the round-summary entry from this stage",
				"task", task.Name, "path", summaryPath, "error", wErr.Error())
		} else {
			summaryEntry := stageEntry("round", task.Name, string(task.UID))
			stageEnvelopes = append([]string{summaryEntry}, entries...)
		}

		job, bErr := r.buildGenerateFilterPushJob(project, task, stageJobName,
			fmt.Sprintf("tide: stage tournament salvage record (%s)", task.Name),
			stageEnvelopes, nil)
		if bErr != nil {
			return false, taskGateResult{}, bErr
		}
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) {
			return false, taskGateResult{}, fmt.Errorf("stageAndPruneTournamentRound: create stage job: %w", cErr)
		}
		gr, pErr := r.parkTournamentSalvagePending(ctx, task, "dispatched the tournament round's salvage-record stage")
		return false, gr, pErr
	default:
		return false, taskGateResult{}, fmt.Errorf("stageAndPruneTournamentRound: get stage job: %w", getErr)
	}

	// D-11 (tournament shape): prune EVERY bracket candidate's own branch —
	// the merge member's own branch (outside siblings entirely) is the
	// surviving winner, so nonWinnerBranches(siblings, nil) correctly
	// returns all N (no sibling UID ever matches a nil winner).
	deleteBranches := nonWinnerBranches(siblings, nil)
	if len(deleteBranches) == 0 {
		if mErr := r.markTournamentSalvageComplete(ctx, task, "salvage staged; no bracket candidate branches to prune"); mErr != nil {
			return false, taskGateResult{}, mErr
		}
		return true, taskGateResult{}, nil
	}

	pruneJobName := tournamentPruneJobName(string(task.UID))
	var pruneJob batchv1.Job
	getErr = r.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: pruneJobName}, &pruneJob)
	switch {
	case getErr == nil:
		if !isJobTerminal(&pruneJob) {
			gr, pErr := r.parkTournamentSalvagePending(ctx, task, "waiting for the bracket candidate branch prune to complete")
			return false, gr, pErr
		}
		if isJobFailed(&pruneJob) && r.Deps.Recorder != nil {
			r.Deps.Recorder.Event(task, corev1.EventTypeWarning, "TournamentPruneFailed",
				"bracket candidate branch prune failed; the salvage record is already durable")
		}
		if mErr := r.markTournamentSalvageComplete(ctx, task, "salvage staged; prune attempted"); mErr != nil {
			return false, taskGateResult{}, mErr
		}
		return true, taskGateResult{}, nil
	case apierrors.IsNotFound(getErr):
		// T-59-10-01: only reached after the stage Job was independently
		// observed Succeeded above — never before a confirmed stage.
		job, bErr := r.buildGenerateFilterPushJob(project, task, pruneJobName,
			fmt.Sprintf("tide: prune bracket candidate branches (%s)", task.Name),
			nil, deleteBranches)
		if bErr != nil {
			return false, taskGateResult{}, bErr
		}
		if cErr := r.Create(ctx, job); cErr != nil && !apierrors.IsAlreadyExists(cErr) {
			return false, taskGateResult{}, fmt.Errorf("stageAndPruneTournamentRound: create prune job: %w", cErr)
		}
		gr, pErr := r.parkTournamentSalvagePending(ctx, task, "dispatched the bracket candidate branch prune")
		return false, gr, pErr
	default:
		return false, taskGateResult{}, fmt.Errorf("stageAndPruneTournamentRound: get prune job: %w", getErr)
	}
}
