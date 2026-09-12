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

package podjob

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// ErrParentUnresolved signals that PodJobBackend.Run could not locate the
// owning Project for the dispatched Task via the label fast-path or the
// bounded owner-ref chain walk. Callers (the calling controller) surface this
// as a ConditionParentUnresolved status patch + 30s requeue. Phase 04.1 P1.4.
var ErrParentUnresolved = errors.New("no parent Project found via label or owner-ref chain")

// defaultSharedPVCName is the chart-provisioned shared PVC used when
// PodJobBackend.PVCName is unset (name mirrors the controller-side default).
const defaultSharedPVCName = "tide-projects"

// EnvelopeReader is the interface for reading an EnvelopeOut from the per-Project PVC.
// Injected into PodJobBackend for testability — production wiring uses
// FilesystemEnvelopeReader.
type EnvelopeReader interface {
	// ReadOut reads /workspaces/{projectUID}/workspace/envelopes/{taskUID}/out.json.
	// Returns a wrapped error if the file does not exist or cannot be parsed.
	ReadOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error)
}

// PromptReader reads a per-Task executor prompt artifact from the per-Project PVC.
// Defect #10b: the prompt is a first-class PVC artifact (the children/<name>.json
// the Task was materialized from), not an inline CRD field. Kept separate from
// EnvelopeReader because reading the prompt requires the Manager's PVC mount,
// whereas EnvelopeOut is read from the completed pod's termination message —
// PodStatusEnvelopeReader cannot serve ReadPrompt.
type PromptReader interface {
	// ReadPrompt resolves promptPath (workspace-relative, e.g.
	// "envelopes/<plannerUID>/children/task-01.json") under the per-Project
	// workspace and returns the executor instruction (the .spec.prompt field of
	// that children JSON). Read FRESH on every dispatch so an edit to the file
	// re-applies on re-dispatch with nothing to clobber.
	ReadPrompt(ctx context.Context, projectUID, promptPath string) (string, error)
}

// childPromptFile is the minimal shape ReadPrompt extracts the prompt from.
// It mirrors ChildCRDSpec's {kind,name,spec} but only decodes spec.prompt.
type childPromptFile struct {
	Spec struct {
		Prompt string `json:"prompt"`
	} `json:"spec"`
}

// FilesystemEnvelopeReader reads the EnvelopeOut JSON from the local filesystem.
// Used when the Manager pod has the shared tide-projects PVC mounted at WorkspaceRoot.
//
// Manager mounts the PVC at /workspaces (no subPath); Task pods mount the PVC with
// subPath {project-uid}/workspace at /workspace. The Manager reads:
// /workspaces/{project-uid}/workspace/envelopes/{taskUID}/out.json
type FilesystemEnvelopeReader struct {
	// WorkspaceRoot is the local path where the PVC is mounted (typically "/workspaces"
	// for the Manager pod, or "/workspace" for a test environment).
	WorkspaceRoot string
}

// ReadOut reads the EnvelopeOut from
// WorkspaceRoot/{projectUID}/workspace/envelopes/{taskUID}/out.json.
func (r *FilesystemEnvelopeReader) ReadOut(_ context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	path := filepath.Join(r.WorkspaceRoot, projectUID, "workspace", "envelopes", taskUID, "out.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("read envelope out %q: %w", path, err)
	}
	var out pkgdispatch.EnvelopeOut
	if err := json.Unmarshal(data, &out); err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("unmarshal envelope out %q: %w", path, err)
	}
	return out, nil
}

// ReadPrompt resolves a workspace-relative promptPath under
// WorkspaceRoot/{projectUID}/workspace/ and returns the .spec.prompt field of the
// referenced children JSON. Path-traversal-defended: promptPath is cleaned and
// must stay within the project workspace; absolute paths and "../" escapes are
// rejected so a poisoned PromptPath cannot read arbitrary host files.
func (r *FilesystemEnvelopeReader) ReadPrompt(_ context.Context, projectUID, promptPath string) (string, error) {
	if promptPath == "" {
		return "", fmt.Errorf("read prompt: empty promptPath for project %s", projectUID)
	}
	if filepath.IsAbs(promptPath) {
		return "", fmt.Errorf("read prompt: promptPath %q must be workspace-relative, not absolute", promptPath)
	}
	clean := filepath.Clean(promptPath)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("read prompt: promptPath %q escapes the project workspace (rejected: traversal defense)", promptPath)
	}
	base := filepath.Join(r.WorkspaceRoot, projectUID, "workspace")
	full := filepath.Join(base, clean)
	// Second-line defense: the resolved path must remain under base.
	if full != base && !strings.HasPrefix(full, base+string(os.PathSeparator)) {
		return "", fmt.Errorf("read prompt: promptPath %q resolves outside the project workspace (rejected)", promptPath)
	}
	data, err := os.ReadFile(full)
	if err != nil {
		return "", fmt.Errorf("read prompt artifact %q: %w", full, err)
	}
	var pf childPromptFile
	if err := json.Unmarshal(data, &pf); err != nil {
		return "", fmt.Errorf("unmarshal prompt artifact %q: %w", full, err)
	}
	if pf.Spec.Prompt == "" {
		return "", fmt.Errorf("prompt artifact %q has empty .spec.prompt", full)
	}
	return pf.Spec.Prompt, nil
}

// PodStatusEnvelopeReader reads EnvelopeOut JSON from the completed subagent
// container's termination message. This avoids assuming the manager can mount
// the namespace-local PVC used by a Task Job.
type PodStatusEnvelopeReader struct {
	Client   client.Reader
	Fallback EnvelopeReader
}

// ErrEnvelopeReadUnavailable distinguishes an unavailable Pod API from an
// absent or malformed receipt. Callers must retry without settling usage.
var ErrEnvelopeReadUnavailable = errors.New("termination envelope API unavailable")

// ErrCompletionJobGone marks AUTHORITATIVE absence of the original completion
// Job: the caller never observed one (TTL-GC'd before completion handling,
// stub hierarchy, adopted/imported level) or the uncached completion reader
// answered NotFound. Unlike ErrEnvelopeReadUnavailable, retrying can never
// re-bind the receipt — callers must fall through to their designed
// no-receipt path (children-based succession at planner levels, synthesized
// missing-usage settlement at task/verifier) instead of requeueing forever.
var ErrCompletionJobGone = errors.New("original completion Job gone")

func (r *PodStatusEnvelopeReader) ReadOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	var pods corev1.PodList
	if r.Client != nil {
		if err := r.Client.List(ctx, &pods, client.MatchingLabels{"tideproject.k8s/task-uid": taskUID}); err != nil {
			return pkgdispatch.EnvelopeOut{}, fmt.Errorf("%w: list pods for task %s: %w", ErrEnvelopeReadUnavailable, taskUID, err)
		}
		// Phase 58-06: a retried Task leaves one terminated executor pod PER
		// attempt coexisting under the same task-uid label for up to the
		// Job's ttlSecondsAfterFinished GC window (10 minutes, not a rare
		// race) — so "first match in pods.Items" is cache-order roulette
		// between a stale prior-attempt envelope and the current attempt's.
		// Select the HIGHEST tideproject.k8s/attempt label among terminated,
		// non-verifier pods, exactly mirroring ReadVerifierOut's own
		// already-solved "highest attempt wins" selection (found live
		// 2026-08-01: a genuinely successful attempt 2 was clobbered by
		// attempt 1's stale Failed envelope).
		bestAttempt := -1
		var bestMsg, bestPod string
		for _, pod := range pods.Items {
			// Phase 51: a contract-bearing Task's verifier pod shares the
			// task-uid label with its executor pod. This method serves
			// executor/planner completion — a verifier pod's message here
			// would be the wrong role's envelope (and cache order made it a
			// coin flip which one listed first). Verifier verdicts are read
			// by ReadVerifierOut.
			if pod.Labels["tideproject.k8s/role"] == string(JobKindVerifier) {
				continue
			}
			for _, status := range pod.Status.ContainerStatuses {
				if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
					continue
				}
				msg, err := terminationMessageWithUsage(&pod, status.State.Terminated, 1)
				if err != nil {
					return pkgdispatch.EnvelopeOut{}, fmt.Errorf("invalid termination usage metadata: %w", err)
				}
				if msg == "" {
					continue
				}
				attempt := 0
				if a, err := strconv.Atoi(pod.Labels[owner.LabelAttempt]); err == nil {
					attempt = a
				}
				if attempt > bestAttempt {
					bestAttempt = attempt
					bestMsg = msg
					bestPod = pod.Namespace + "/" + pod.Name
				}
			}
		}
		if bestAttempt >= 0 {
			var out pkgdispatch.EnvelopeOut
			if err := json.Unmarshal([]byte(bestMsg), &out); err != nil {
				return pkgdispatch.EnvelopeOut{}, fmt.Errorf("unmarshal termination envelope for pod %s: %w", bestPod, err)
			}
			// Phase 56 FAN-01 D-06: the cross-namespace message is the tiny
			// TerminationStub, whose winner rides on the "reduceWinner" key —
			// NOT the "reduce" object EnvelopeOut.Reduce unmarshals from. So a
			// real judge's winner is silently dropped here unless grafted back,
			// exactly as ReadVerifierOut grafts stub.GateDecision -> Verdict
			// (the P51 nil-verdict-relay lesson). Without this, every judge
			// reduce fail-closes on an empty winner even though the subagent
			// wrote reduce.json + out.json.reduce.winner correctly (surfaced
			// live by the D-14.2 billable proof).
			if out.Reduce == nil {
				var stub pkgdispatch.TerminationStub
				if err := json.Unmarshal([]byte(bestMsg), &stub); err == nil && stub.ReduceWinner != "" {
					out.Reduce = &pkgdispatch.ReduceOutcome{Winner: stub.ReduceWinner}
				}
			}
			return out, nil
		}
	}
	if r.Fallback != nil {
		return r.Fallback.ReadOut(ctx, projectUID, taskUID)
	}
	return pkgdispatch.EnvelopeOut{}, fmt.Errorf("no termination envelope found for task %s", taskUID)
}

// ReadVerifierOut reads the verifier verdict for a Task from the verifier
// pod's termination message (Phase 51). The verifier image writes the tiny
// TerminationStub there (D-05a size×locality rule: the full GateDecision
// with findings stays on the namespace-local PVC out.json, which the Manager
// cannot mount) — so the verdict enum travels as TerminationStub.GateDecision
// (EVAL-05), and this method grafts it into EnvelopeOut.Verdict for the
// controller's ClassifyVerdict three-tier decision. Findings stay behind on
// the PVC: the stub's verdict is post-dominance (the in-pod harness already
// forced a red gate command down to REPAIRABLE/BLOCKED before stamping it),
// so the tier alone is sufficient and safe for the controller's decision.
//
// Selection: pods labeled with the task-uid AND role=verifier; among them the
// HIGHEST attempt label wins (repair loops leave one terminated verifier pod
// per attempt). A pod carrying owner.LabelFilterVerifier is EXCLUDED (Phase
// 59 code review WR-02): a generate-and-filter round's K=1 filter-verifier
// is built with the candidate's own UID + role=verifier + attempt=1 — the
// exact triple the candidate's own task-verify pod carries — and this
// method serves the candidate's OWN verify loop, never the round's blind
// seam judgment (that is ReadFilterVerifierOut's job below). No filesystem
// fallback — a missing verifier message is a read error, which the caller
// fail-closes (VerifierEnvelopeUnreadable), never an empty envelope.
func (r *PodStatusEnvelopeReader) ReadVerifierOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	_ = projectUID // selection is label-driven; kept for interface symmetry with ReadOut
	return r.readVerifierTermination(ctx, taskUID, false)
}

// ReadFilterVerifierOut reads the generate-and-filter round's K=1
// filter-verifier verdict for candidate taskUID (Phase 59 code review
// WR-02) — the exact mirror of ReadVerifierOut restricted to pods stamped
// owner.LabelFilterVerifier="true", so a candidate's own task-verify pod
// (same task-uid/role/attempt triple) can never be mistaken for its
// filter-verify pod. Same fail-closed contract: no filter-verifier message
// is a read error, which collectFilterDecisions collapses to a BLOCKED
// vote, never a silent drop.
func (r *PodStatusEnvelopeReader) ReadFilterVerifierOut(ctx context.Context, projectUID, taskUID string) (pkgdispatch.EnvelopeOut, error) {
	_ = projectUID // selection is label-driven; kept for interface symmetry with ReadVerifierOut
	return r.readVerifierTermination(ctx, taskUID, true)
}

// readVerifierTermination is the shared ReadVerifierOut/ReadFilterVerifierOut
// body: list {task-uid, role=verifier} pods, partition on the
// owner.LabelFilterVerifier stamp (filterVerifier selects WHICH partition
// this read serves), pick the highest attempt among terminated messages, and
// graft a TerminationStub verdict into EnvelopeOut.Verdict.
func (r *PodStatusEnvelopeReader) readVerifierTermination(ctx context.Context, taskUID string, filterVerifier bool) (pkgdispatch.EnvelopeOut, error) {
	kind := string(JobKindVerifier)
	if filterVerifier {
		kind = "filter-" + string(JobKindVerifier)
	}
	if r.Client == nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("%w: no client configured to read %s termination envelope for task %s", ErrEnvelopeReadUnavailable, kind, taskUID)
	}
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.MatchingLabels{
		"tideproject.k8s/task-uid": taskUID,
		"tideproject.k8s/role":     string(JobKindVerifier),
	}); err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("%w: list %s pods for task %s: %w", ErrEnvelopeReadUnavailable, kind, taskUID, err)
	}

	bestAttempt := -1
	var bestMsg, bestPod string
	for _, pod := range pods.Items {
		if (pod.Labels[owner.LabelFilterVerifier] == "true") != filterVerifier {
			continue // WR-02: the other partition's pod — never this read's verdict
		}
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
				continue
			}
			msg, err := terminationMessageWithUsage(&pod, status.State.Terminated, 1)
			if err != nil {
				return pkgdispatch.EnvelopeOut{}, fmt.Errorf("invalid termination usage metadata: %w", err)
			}
			if msg == "" {
				continue
			}
			attempt := 0
			if a, err := strconv.Atoi(pod.Labels[owner.LabelAttempt]); err == nil {
				attempt = a
			}
			if attempt > bestAttempt {
				bestAttempt = attempt
				bestMsg = msg
				bestPod = pod.Namespace + "/" + pod.Name
			}
		}
	}
	if bestAttempt < 0 {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("no %s termination envelope found for task %s", kind, taskUID)
	}

	// The message may be a full EnvelopeOut (future-proof) or — the shipped
	// verifier image's actual shape — a TerminationStub. ExitCode/Reason/Usage
	// share JSON keys across both types, so the EnvelopeOut unmarshal captures
	// them either way; the verdict graft below covers the stub shape.
	var out pkgdispatch.EnvelopeOut
	if err := json.Unmarshal([]byte(bestMsg), &out); err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("unmarshal verifier termination envelope for pod %s: %w", bestPod, err)
	}
	if out.Verdict == nil {
		var stub pkgdispatch.TerminationStub
		if err := json.Unmarshal([]byte(bestMsg), &stub); err == nil && stub.GateDecision != "" {
			out.Verdict = &pkgdispatch.GateDecision{
				Verdict: pkgdispatch.Verdict(stub.GateDecision),
				Summary: fmt.Sprintf("verdict relayed via termination stub (%d findings, %d high-severity; full GateDecision on the namespace-local PVC)",
					stub.FindingsCount, stub.HighSeverityCount),
			}
		}
	}
	return out, nil
}

// ErrPanelSeatsUnreadable signals a CONFIG/TRANSPORT-class failure at the
// panel-read boundary — no client configured, or the pod List call itself
// erroring — never evidence about any candidate's quality (WR-04,
// 61-VERIFICATION.md gap 4, Phase 61 Plan 61-20). Pre-Phase-61-13 a hiccup
// here was self-healing (the next reconcile simply re-collected); post-61-13
// the caller (collectTournamentDecisions) persists its fold via
// persistTournamentPanelDecisions, so conflating this class with a genuine
// per-candidate integrity failure durably converts a network blip into a
// permanent BLOCKED verdict for a candidate that may carry a real APPROVED
// verdict. The caller must propagate this as an ORDINARY retryable error
// (mirrors ErrPanelSeatsIncomplete's own requeue framing below), never fold
// it into a fail-closed decision.
var ErrPanelSeatsUnreadable = errors.New("verify-panel pods could not be read (transport/config failure)")

// ErrPanelSeatsIncomplete signals that fewer than expectedSeats distinct
// verify-seat labels are present among terminated verifier pods yet — the
// caller treats this as an ordinary requeue (mirrors
// computeTidepoolReadiness's "not all terminal yet" park), never a hard
// failure and never a partial reduce (Phase 58 FAN-03, RESEARCH Pitfall 2).
var ErrPanelSeatsIncomplete = errors.New("not all verify-panel seats are terminal yet")

// ErrPanelSeatLabelDuplicated signals that two or more terminated verifier
// pods carry the SAME verify-seat label value — a spoofed/ambiguous seat
// that fails closed rather than silently deduping to one vote (T-58-05).
var ErrPanelSeatLabelDuplicated = errors.New("duplicate verify-panel seat label among terminated verifier pods")

// PanelSeatResult pairs one verify-panel seat's GateDecision with its own
// Usage (Phase 58 code review WR-02). The k<=1 verifier path captures the
// verifier's real Usage from its termination envelope ("ExitCode/Reason/
// Usage share JSON keys across both types", ReadVerifierOut's doc comment
// above) — a K>1 panel's K seats each spend real tokens too and must not
// be budget-invisible to the caller's roll-up.
type PanelSeatResult struct {
	Decision pkgdispatch.GateDecision
	Usage    pkgdispatch.Usage
	// ReceiptUnavailable fences a missing/malformed outcome separately from a
	// valid BLOCKED vote. A quorum cannot approve an incomplete evidence set.
	ReceiptUnavailable bool
}

// ReadVerifierPanelOut is the legacy label-selected reader retained for
// compatibility callers. Task and reduce production use
// ReadCompletedVerifierPanelOut with the current completed Job cohort instead:
// highest-available-attempt selection can mix old and current seat evidence.
// This method reads K parallel verdicts from termination messages. It
// mirrors ReadVerifierOut's List + per-pod TerminationStub-graft loop, but —
// RESEARCH Pitfall 2, mandatory not optional — groups by the
// owner.LabelVerifySeat pod label instead of collapsing to a single
// EnvelopeOut, and returns one GateDecision PER seat. ReadVerifierOut itself
// is untouched; this is an additive sibling method for the K>1 panel path
// (K==1 callers keep using ReadVerifierOut, byte-identical to today).
//
// Selection is highest-attempt PER SEAT (Phase 58 code review CR-01): a
// repair cycle dispatches a fresh panel at attempt N+1 while attempt N's K
// seat pods linger for up to the Job's ttlSecondsAfterFinished GC window (10
// minutes, not a rare race) — the exact "not a rare race" class
// ReadOut/ReadVerifierOut already solve via their own "highest attempt
// wins" selection (backend.go:166-172, 244-248). Grouping by seat label
// alone (ignoring attempt) would hard-fail every re-verify after a repair
// round on ErrPanelSeatLabelDuplicated; the correct rule generalizes
// "highest attempt wins" ACROSS the K seats independently, never collapsing
// them into one winner (that would silently discard K-1 verdicts — the
// distinct failure mode ErrPanelSeatLabelDuplicated still guards below).
//
// Fail-closed dispositions (T-58-01 / T-58-05):
//   - Fewer than expectedSeats distinct terminal seat labels present ->
//     ErrPanelSeatsIncomplete, an ORDINARY requeue signal (mirrors
//     computeTidepoolReadiness's "not all terminal yet" park) — never a hard
//     failure and never a partial reduce.
//   - Two terminated pods sharing the SAME seat label AND the SAME attempt ->
//     ErrPanelSeatLabelDuplicated (a spoofed/ambiguous seat can never
//     silently dedupe to one vote, T-58-05) — reserved for genuine
//     same-attempt ambiguity, never cross-attempt coexistence.
//   - A terminal seat pod with no readable verdict/stub -> that seat's
//     GateDecision is synthesized as VerdictBlocked (a crashed judge is a
//     BLOCKED vote, never dropped from the tally — a dropped seat would
//     silently shift quorum/dominance math).
//   - A seat label outside [0, expectedSeats) is ignored entirely (IN-03):
//     bounds the electorate to the current panel config so a stale seat
//     from a pre-shrink, larger-K chart config (or a malformed/non-numeric
//     label) can never vote.
//   - Every seat's verdict is re-derived through pkgdispatch.ClassifyVerdict
//     before it reaches the results (audit item F1): a non-canonical wire
//     string (e.g. a corrupted, crashed, or adversarial seat's lowercase
//     "approved") is a BLOCKED vote, never an approved-equivalent one that
//     could launder past the fold's == VerdictBlocked / == VerdictRepairable
//     comparisons.
func (r *PodStatusEnvelopeReader) ReadVerifierPanelOut(ctx context.Context, projectUID, taskUID string, expectedSeats int) ([]PanelSeatResult, error) {
	_ = projectUID // selection is label-driven; kept for interface symmetry with ReadVerifierOut
	if r.Client == nil {
		return nil, fmt.Errorf("%w: no client configured to read verify-panel termination envelopes for task %s", ErrPanelSeatsUnreadable, taskUID)
	}
	var pods corev1.PodList
	if err := r.Client.List(ctx, &pods, client.MatchingLabels{
		"tideproject.k8s/task-uid": taskUID,
		"tideproject.k8s/role":     string(JobKindVerifier),
	}); err != nil {
		return nil, fmt.Errorf("%w: list verify-panel pods for task %s: %w", ErrPanelSeatsUnreadable, taskUID, err)
	}

	type seatMsgEntry struct {
		attempt int
		msg     string
	}
	best := make(map[string]seatMsgEntry, expectedSeats)
	for _, pod := range pods.Items {
		seat, ok := pod.Labels[owner.LabelVerifySeat]
		if !ok {
			continue
		}
		if seatIdx, convErr := strconv.Atoi(seat); convErr != nil || seatIdx < 0 || seatIdx >= expectedSeats {
			// IN-03: out-of-range (or non-numeric) seat label — never votes.
			continue
		}
		for _, status := range pod.Status.ContainerStatuses {
			if status.Name != ContainerNameSubagent || status.State.Terminated == nil {
				continue
			}
			msg, err := terminationMessageWithUsage(&pod, status.State.Terminated, expectedSeats)
			if err != nil {
				return nil, fmt.Errorf("invalid termination usage metadata: %w", err)
			}
			if msg == "" {
				continue
			}
			attempt := 0
			if a, err := strconv.Atoi(pod.Labels[owner.LabelAttempt]); err == nil {
				attempt = a
			}
			prev, seen := best[seat]
			switch {
			case seen && prev.attempt == attempt:
				return nil, fmt.Errorf("%w: seat %q attempt %d for task %s", ErrPanelSeatLabelDuplicated, seat, attempt, taskUID)
			case !seen || attempt > prev.attempt:
				best[seat] = seatMsgEntry{attempt: attempt, msg: msg}
			}
		}
	}

	if len(best) < expectedSeats {
		return nil, fmt.Errorf("%w: task %s has %d/%d seats terminal", ErrPanelSeatsIncomplete, taskUID, len(best), expectedSeats)
	}

	results := make([]PanelSeatResult, 0, len(best))
	for seat, entry := range best {
		// The message may be a full EnvelopeOut (future-proof) or — the
		// shipped verifier image's actual shape — a TerminationStub. Copied
		// verbatim per seat from ReadVerifierOut: it is role/attempt-agnostic
		// already. Usage shares the "usage" JSON key across both shapes
		// (mirrors ReadVerifierOut's own "ExitCode/Reason/Usage share JSON
		// keys" comment above), so out.Usage is already correctly populated
		// by this one Unmarshal regardless of which shape the message was
		// (WR-02, Phase 58 code review).
		var out pkgdispatch.EnvelopeOut
		if err := json.Unmarshal([]byte(entry.msg), &out); err != nil {
			return nil, fmt.Errorf("unmarshal verify-panel termination envelope for seat %q, task %s: %w", seat, taskUID, err)
		}
		if out.Verdict == nil {
			var stub pkgdispatch.TerminationStub
			if err := json.Unmarshal([]byte(entry.msg), &stub); err == nil && stub.GateDecision != "" {
				out.Verdict = &pkgdispatch.GateDecision{
					Verdict: pkgdispatch.Verdict(stub.GateDecision),
					Summary: fmt.Sprintf("verdict relayed via termination stub (%d findings, %d high-severity; full GateDecision on the namespace-local PVC)",
						stub.FindingsCount, stub.HighSeverityCount),
				}
			}
		}
		if out.Verdict == nil {
			// A terminal seat pod with no readable verdict/stub (a crashed
			// judge) is a BLOCKED vote, never dropped from the tally.
			out.Verdict = &pkgdispatch.GateDecision{
				Verdict: pkgdispatch.VerdictBlocked,
				Summary: fmt.Sprintf("verify-panel seat %q carried no readable verdict (fail-closed BLOCKED)", seat),
			}
		}

		// F1: re-derive this seat's verdict through the canonical fail-closed
		// ClassifyVerdict rather than trusting the raw cast above — mirrors
		// collectFilterDecisions (task_controller.go) and
		// handleVerifierCompletion's own identical re-derivation. A
		// non-canonical wire string never reaches the fold as an
		// approved-equivalent value.
		raw, mErr := json.Marshal(out.Verdict)
		if mErr != nil {
			out.Verdict = &pkgdispatch.GateDecision{
				Verdict: pkgdispatch.VerdictBlocked,
				Summary: fmt.Sprintf("verify-panel seat %q verdict marshal failed (fail-closed BLOCKED)", seat),
			}
		} else {
			out.Verdict.Verdict = pkgdispatch.ClassifyVerdict(raw)
		}
		results = append(results, PanelSeatResult{Decision: *out.Verdict, Usage: out.Usage})
	}
	return results, nil
}

// PodJobBackend satisfies internal/dispatch.Dispatcher. It creates one K8s Job per
// Task dispatch attempt, monitors the Job to terminal state, and reads the result
// EnvelopeOut from the per-Project PVC via EnvReader.
//
// Phase 2 executor path note: The TaskReconciler (Plan 09) does NOT call Run —
// it calls BuildJobSpec + client.Create directly, then receives Owns-watch events on
// Job terminal state. Run is exposed for:
//  1. Unit/integration test fixtures that need a single call to drive a Job end-to-end.
//  2. Phase 3+ planner-dispatch callers running in a goroutine outside Reconcile.
//
// Calling Run from inside Reconcile() is forbidden (Pitfall 1 — blocks the
// reconciler goroutine on long-running I/O).
type PodJobBackend struct {
	// CompletionReader is uncached in the manager so a stale Job snapshot
	// cannot authorize collection from a replaced dispatch.
	CompletionReader  client.Reader
	EndpointAdmission *EndpointAdmission

	Client         client.Client
	Scheme         *runtime.Scheme
	SubagentImage  string
	CredproxyImage string
	SigningKey     []byte
	EnvReader      EnvelopeReader
	// PVCName is the name of the chart-provisioned shared PVC (default "tide-projects").
	PVCName string

	// PricingOverridesJSON is the validated D-02 override JSON forwarded
	// opaquely to executor Jobs as TIDE_PRICING_OVERRIDES_JSON. Wired in Plan 14-05.
	// Empty string means no overrides (manager default "").
	PricingOverridesJSON string

	// AgentName / AgentEmail are the chart-tier committer/author identity for the
	// in-Job commit sites (SIGN-01 / D-03). Empty means "no chart default" and
	// falls through to the compiled default at resolve time. Mirrors the
	// ProviderDefaults.AgentName/AgentEmail chart tier the controller carries.
	AgentName  string
	AgentEmail string
}

// Run satisfies internal/dispatch.Dispatcher.
//
// Run is NOT for the Phase 2 executor path (TaskReconciler handles that via Owns-watch).
// Run is for test fixtures and Phase 3 planner-dispatch callers.
//
// Run:
//  1. Fetches the Task + owning Project to build the full BuildOptions.
//  2. Calls BuildJobSpec to construct the Job spec.
//  3. Calls client.Create (treats AlreadyExists as success — Pitfall F idempotency).
//  4. Sets owner reference (Task → Job) via internal/owner.EnsureOwnerRef.
//  5. Polls the Job status until terminal state (Succeeded or Failed).
//  6. Reads EnvelopeOut via b.EnvReader.ReadOut.
//  7. Returns EnvelopeOut.
func (b *PodJobBackend) Run(ctx context.Context, in pkgdispatch.EnvelopeIn) (pkgdispatch.EnvelopeOut, error) {
	// 1. Resolve Task. We use label-selector to find the Task by UID.
	//    For Phase 2 / test usage, callers pre-populate the fake client with the Task object;
	//    in production the Task is always the reconciler's own object.
	var taskList tidev1alpha3.TaskList
	if err := b.Client.List(ctx, &taskList); err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("list tasks: %w", err)
	}
	var task *tidev1alpha3.Task
	for i := range taskList.Items {
		if string(taskList.Items[i].UID) == in.TaskUID {
			task = &taskList.Items[i]
			break
		}
	}
	if task == nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("task with UID %q not found", in.TaskUID)
	}

	// 2. Resolve Project via label fast-path then owner-ref chain walk.
	// Phase 04.1 P1.4: the prior `projectList.Items[0]` fallback silently
	// mis-routed Tasks in multi-Project namespaces — replaced with
	// ErrParentUnresolved so the calling controller sets the condition.
	project, err := b.resolveProject(ctx, task)
	if err != nil {
		return pkgdispatch.EnvelopeOut{}, err
	}

	// 3. Determine attempt number. For Run callers (test fixtures and Phase 3 planners),
	//    we use attempt=1 unless the Task.Status.Attempt is already set.
	attempt := task.Status.Attempt
	if attempt == 0 {
		attempt = 1
	}

	// 4. Encode EnvelopeIn for the envelope-writer init container.
	envInJSON, err := json.Marshal(in)
	if err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("marshal envelope in: %w", err)
	}

	pvcName := b.PVCName
	if pvcName == "" {
		pvcName = defaultSharedPVCName
	}

	// Inline image precedence walk — mirrors controller.resolveImage for the
	// task level. PodJobBackend is fixture-only but must stay consistent with
	// the chain: Levels.Task.Image → Spec.Subagent.Image → b.SubagentImage.
	resolvedImage := b.SubagentImage
	if project.Spec.Subagent.Image != "" {
		resolvedImage = project.Spec.Subagent.Image
	}
	if project.Spec.Subagent.Levels.Task != nil && project.Spec.Subagent.Levels.Task.Image != "" {
		resolvedImage = project.Spec.Subagent.Levels.Task.Image
	}

	// Inline agent-identity precedence walk — mirrors controller.resolveAgentIdentity
	// (SIGN-01 / D-03). PodJobBackend is fixture-only but must stay consistent with
	// the chain: project.Spec.Git.Agent* → b.Agent* (chart tier) → pkggit.DefaultAgent*.
	// podjob must NOT import the controller package (cycle) — hence the inline mirror.
	resolvedAgentName := pkggit.DefaultAgentName
	resolvedAgentEmail := pkggit.DefaultAgentEmail
	if b.AgentName != "" {
		resolvedAgentName = b.AgentName
	}
	if b.AgentEmail != "" {
		resolvedAgentEmail = b.AgentEmail
	}
	if project.Spec.Git != nil {
		if project.Spec.Git.AgentName != "" {
			resolvedAgentName = project.Spec.Git.AgentName
		}
		if project.Spec.Git.AgentEmail != "" {
			resolvedAgentEmail = project.Spec.Git.AgentEmail
		}
	}

	opts := BuildOptions{
		Task:                 task,
		Project:              project,
		Attempt:              attempt,
		SignedToken:          string(b.SigningKey), // simplified for Run; TaskReconciler uses HMAC in Plan 09
		EnvelopeInJSON:       envInJSON,
		SubagentImage:        resolvedImage,
		CredproxyImage:       b.CredproxyImage,
		SecretUID:            string(project.UID),
		PVCName:              pvcName,
		ProjectUID:           string(project.UID),
		PricingOverridesJSON: b.PricingOverridesJSON,
		AgentName:            resolvedAgentName,
		AgentEmail:           resolvedAgentEmail,
	}

	// 5. Build the Job spec.
	job, buildErr := BuildJobSpecChecked(opts)
	if buildErr != nil {
		return pkgdispatch.EnvelopeOut{}, buildErr
	}

	// 6. Set owner reference (Task → Job) — cascade on Task deletion.
	if err := owner.EnsureOwnerRef(job, task, b.Scheme); err != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("ensure owner ref: %w", err)
	}

	// 7. Create the Job. AlreadyExists is treated as success (Pitfall F — SUB-03 idempotency).
	if err := b.EndpointAdmission.Create(ctx, b.Client, job); err != nil {
		if !apierrors.IsAlreadyExists(err) {
			return pkgdispatch.EnvelopeOut{}, fmt.Errorf("create job: %w", err)
		}
		// AlreadyExists: the Job was already created (watch-lag race). Proceed to watch.
	}

	// 8. Poll Job to terminal state.
	// For Phase 2 test fixtures: the goroutine in tests updates Job status to Succeeded.
	// For Phase 3 production callers: the goroutine runs a planner in the background;
	// polling every 2s is acceptable since this is NOT in the reconcile hot path.
	jobName := client.ObjectKey{Namespace: task.Namespace, Name: JobName(task.UID, attempt)}
	pollErr := wait.PollUntilContextTimeout(ctx, 2*time.Second, 5*time.Minute, true,
		func(ctx context.Context) (done bool, err error) {
			var j batchv1.Job
			if err := b.Client.Get(ctx, jobName, &j); err != nil {
				if apierrors.IsNotFound(err) {
					return false, nil // not yet visible in the cache
				}
				return false, fmt.Errorf("get job: %w", err)
			}
			return isJobTerminal(&j), nil
		},
	)
	if pollErr != nil {
		return pkgdispatch.EnvelopeOut{}, fmt.Errorf("wait for job terminal state: %w", pollErr)
	}

	// 9. Bind production receipts to the original dispatched Job.
	return b.readRunReceipt(ctx, project, task, job, attempt)
}

func (b *PodJobBackend) readRunReceipt(ctx context.Context, project *tidev1alpha3.Project, task *tidev1alpha3.Task, job *batchv1.Job, attempt int) (pkgdispatch.EnvelopeOut, error) {
	if bound, ok := b.EnvReader.(CompletedEnvelopeReader); ok {
		reader := b.CompletionReader
		if reader == nil {
			reader = b.Client
		}
		current := &batchv1.Job{}
		if err := reader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: JobName(task.UID, attempt)}, current); err != nil {
			return pkgdispatch.EnvelopeOut{}, err
		}
		ref := metav1.GetControllerOf(current)
		if (job.UID != "" && current.UID != job.UID) || ref == nil || ref.UID != task.UID || ref.Name != task.Name || ref.Kind != "Task" || ref.APIVersion != tidev1alpha3.GroupVersion.String() ||
			current.Labels["tideproject.k8s/project-uid"] != string(project.UID) || current.Labels["tideproject.k8s/task-uid"] != string(task.UID) || current.Labels[owner.LabelAttempt] != strconv.Itoa(attempt) {
			return pkgdispatch.EnvelopeOut{}, fmt.Errorf("original dispatch Job identity changed")
		}
		return bound.ReadCompletedOut(ctx, current)
	}
	return b.EnvReader.ReadOut(ctx, string(project.UID), string(task.UID))
}

// isJobTerminal returns true if the Job has a Complete or Failed condition with Status=True.
func isJobTerminal(job *batchv1.Job) bool {
	for _, c := range job.Status.Conditions {
		if c.Status == corev1.ConditionTrue {
			if c.Type == batchv1.JobComplete || c.Type == batchv1.JobFailed {
				return true
			}
		}
	}
	return false
}

// resolveProject locates the owning Project for a Task via:
//  1. label fast-path (tideproject.k8s/project)
//  2. owner-ref chain walk (Task→Plan→Phase→Milestone→Project, bounded depth 5)
//  3. ErrParentUnresolved on miss
//
// Phase 04.1 P1.4 — replaces the prior projectList.Items[0] fallback.
func (b *PodJobBackend) resolveProject(ctx context.Context, task *tidev1alpha3.Task) (*tidev1alpha3.Project, error) {
	if projectName, ok := task.Labels[owner.LabelProject]; ok && projectName != "" {
		var project tidev1alpha3.Project
		if err := b.Client.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: projectName}, &project); err == nil {
			return &project, nil
		}
	}
	if parent, err := b.walkOwnerChain(ctx, task, 5); err == nil && parent != nil {
		return parent, nil
	}
	return nil, ErrParentUnresolved
}

// walkOwnerChain walks the owner-ref chain looking for a Project, bounded to
// depth levels. Returns nil, nil on miss. Phase 04.1 P1.4.
//
//nolint:unparam // error return is part of the recursive owner-walk signature; kept for caller uniformity
func (b *PodJobBackend) walkOwnerChain(ctx context.Context, obj client.Object, depth int) (*tidev1alpha3.Project, error) {
	if depth <= 0 || obj == nil {
		return nil, nil
	}
	for _, ref := range obj.GetOwnerReferences() {
		if ref.Kind == "Project" && ref.APIVersion == tidev1alpha3.GroupVersion.String() {
			var p tidev1alpha3.Project
			if err := b.Client.Get(ctx, client.ObjectKey{Namespace: obj.GetNamespace(), Name: ref.Name}, &p); err == nil {
				return &p, nil
			}
			continue
		}
		parent, err := b.fetchBackendOwnerParent(ctx, obj.GetNamespace(), ref)
		if err != nil || parent == nil {
			continue
		}
		if p, err := b.walkOwnerChain(ctx, parent, depth-1); err == nil && p != nil {
			return p, nil
		}
	}
	return nil, nil
}

// fetchBackendOwnerParent returns the parent CRD identified by an OwnerReference,
// or nil if the Kind is unknown. Bounded to TIDE Kinds. Phase 04.1 P1.4.
func (b *PodJobBackend) fetchBackendOwnerParent(ctx context.Context, ns string, ref metav1.OwnerReference) (client.Object, error) {
	key := client.ObjectKey{Namespace: ns, Name: ref.Name}
	switch ref.Kind {
	case "Plan":
		var p tidev1alpha3.Plan
		if err := b.Client.Get(ctx, key, &p); err != nil {
			return nil, err
		}
		return &p, nil
	case "Phase":
		var p tidev1alpha3.Phase
		if err := b.Client.Get(ctx, key, &p); err != nil {
			return nil, err
		}
		return &p, nil
	case "Milestone":
		var p tidev1alpha3.Milestone
		if err := b.Client.Get(ctx, key, &p); err != nil {
			return nil, err
		}
		return &p, nil
	case "Wave":
		var p tidev1alpha3.Wave
		if err := b.Client.Get(ctx, key, &p); err != nil {
			return nil, err
		}
		return &p, nil
	case "Task":
		var p tidev1alpha3.Task
		if err := b.Client.Get(ctx, key, &p); err != nil {
			return nil, err
		}
		return &p, nil
	}
	return nil, nil
}
