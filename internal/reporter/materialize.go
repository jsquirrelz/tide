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

// Package reporter contains the child-CRD materialization machinery used by
// the in-namespace reader Job (cmd/tide-reporter). It is intentionally
// import-safe from cmd binaries: the only dependencies are api/v1alpha3,
// pkg/dispatch, internal/owner, and the standard K8s client libraries —
// no internal/controller back-edge.
//
// MaterializeChildCRDs, ChildrenAlreadyMaterialized, and ChildKindAllowlist
// are lifted verbatim from internal/controller/dispatch_helpers.go (plan
// 09-04) to position the spec-parent-ref idempotency guard (cascade-9/10/11
// Pitfall 3) at the create-site — the reader Job IS the create-site under
// Option C. A runner-side mirror of ChildKindAllowlist stays as
// defense-in-depth wherever a runtime reads its own child-CRD handoff files —
// today that is cmd/tide-langgraph-verifier/verifier/childcrd.py (the
// anthropic-CLI runtime's own Go-side mirror was removed in Phase 63 D-02).
package reporter

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ErrStageAdmissionRequired prevents a legacy envelope from bypassing Stage
// manifest validation and revision sealing, including a misleading empty batch.
var ErrStageAdmissionRequired = errors.New("stage topology requires revision-sealed manifest admission")

// maxSharedContextBytes is the etcd DoS guard for LLM-authored SharedContext
// blobs (T-20-03-01). etcd imposes a hard ~1.5 MiB per-object limit; curated
// wave-scoped summaries are expected to be ~300–700 tokens (~300–700 bytes),
// well within this cap. 64 KiB is a conservative ceiling that provides a large
// operational headroom above realistic use while remaining far below the etcd
// limit even when the blob is stamped onto N sibling child CRDs. Fail-closed:
// oversized input returns an error before any child CRD Create is attempted.
// See CONTEXT.md D-04 and RESEARCH.md Security Domain for rationale.
const maxSharedContextBytes = 64 * 1024

// DefaultMaxShapeCeilingTask is the compiled-in tidepool fan-out ceiling
// MaterializeChildCRDs falls back to when nothing overrides
// MaxShapeCeilingTask (D-10: the gate must never silently disable). 56-04
// wires the manager to resolve+stamp TIDE_FANOUT_MAXSHAPE_TASK onto the
// reporter container from ResolveTidepoolRails; cmd/tide-reporter/main.go
// reads that env var back at process start and overrides MaxShapeCeilingTask
// before calling MaterializeChildCRDs.
const DefaultMaxShapeCeilingTask int32 = 5

// MaxShapeCeilingTask is the tidepool fan-out ceiling MaterializeChildCRDs
// enforces for Task-scoped tidepool blocks (D-10 leg 1: a planner-emitted
// shape over this ceiling is REJECTED before any Create, never clamped).
//
// Package-level rather than a MaterializeChildCRDs parameter: the function's
// two other callers — internal/controller/dispatch_helpers.go's thin
// delegate and test/integration/envtest's reporter suite — sit outside this
// plan's file boundary and must keep their existing 5-argument call
// signature unchanged. cmd/tide-reporter/main.go is the one caller that
// overrides this at process start; every other caller inherits
// DefaultMaxShapeCeilingTask.
var MaxShapeCeilingTask = DefaultMaxShapeCeilingTask

// ErrTidepoolShapeRejected is the errors.Is sentinel a caller (cmd/tide-
// reporter/main.go) matches to distinguish a D-10 leg-1 tidepool shape
// rejection from a generic materialization failure. Never returned bare —
// always wrapped by *TidepoolShapeRejectedError via Unwrap, which carries the
// structured child/requestedN/ceiling detail the reporter relays onto the
// parent CR's rejection annotation (56-04 turns it into a synthetic re-plan
// finding).
var ErrTidepoolShapeRejected = errors.New("materialize: tidepool shape rejected")

// ErrSupersededNameCollision is the CR-04 sentinel: a fresh re-plan child's
// name is already occupied by an old, rescope-superseded child that D-01
// deliberately keeps alive ("visible, inert"). errors.Is matches it through
// the wrapped error rejectChildNameCollision returns, so a caller can
// distinguish this poisoned-batch class from a generic create failure.
var ErrSupersededNameCollision = errors.New("materialize: fresh child name collides with a rescope-superseded child")

// ErrChildOwnershipCollision means a retained name belongs to a different or unknown parent.
var ErrChildOwnershipCollision = errors.New("materialize: child name has incompatible ownership")

// TidepoolShapeRejectedError carries the structured detail behind
// ErrTidepoolShapeRejected. errors.Is(err, ErrTidepoolShapeRejected) matches
// via Unwrap; errors.As unpacks this type for the Child/RequestedN/Ceiling
// fields the reporter marshals into the rejection annotation.
type TidepoolShapeRejectedError struct {
	// ChildName is the planner-authored name of the rejected tidepool child.
	ChildName string
	// RequestedN is the planner-requested tidepool width.
	RequestedN int32
	// Ceiling is the maxShape ceiling that was exceeded.
	Ceiling int32
}

// generateFilterPromptPathPrefix is the SAME PromptPath convention
// hosting_chain.go's triggerGenerateFilterRound and tidepool.go's
// triggerFilterRegeneration both stamp on a round's seed — the
// discriminator ExpandTidepool uses to recognize "this Task IS a
// generate-and-filter round" and never fires the inline-prompt write for an
// unrelated Rung-carrying group (e.g. a Phase 57 shadow-pair, which has its
// own real PromptPath and needs no synthesized prompt file).
const generateFilterPromptPathPrefix = "generate-filter/"

// tournamentPromptPathPrefix mirrors internal/controller's own unexported
// tournamentPromptPathPrefix (package-local here — this package cannot
// import that unexported const, the SAME rationale generateFilterPromptPathPrefix's
// own doc comment already records) — the SAME PromptPath convention 61-05's
// triggerTournamentRound stamps on a tournament round's seed, and 61-04's
// merge member stamps on itself.
const tournamentPromptPathPrefix = "tournament/"

// isRoundPromptPath reports whether path carries either round-that-needs-a-
// staged-prompt convention (Phase 61 FAN-05 generalizes Phase 59-14's single
// generate-filter/ prefix to also recognize tournament/).
func isRoundPromptPath(path string) bool {
	return strings.HasPrefix(path, generateFilterPromptPathPrefix) || strings.HasPrefix(path, tournamentPromptPathPrefix)
}

// promptArtifactSpec/promptArtifactFile mirror the promptArtifact shape a
// runtime's own in-pod readPromptArtifact decodes ({"spec":{"prompt":"..."}}) —
// today cmd/tide-langgraph-verifier/verifier/__main__.py's readPromptArtifact
// (the anthropic-CLI runtime's own decoder was removed in Phase 63 D-02) —
// the SAME shape an ordinary planner-authored children/<name>.json carries, so a generate-and-filter candidate's in-pod
// prompt read is byte-identical to any other Task's, regardless of who
// produced the file. Phase 63 plan 63-14 renamed this from the original
// generateFilterPromptSpec/generateFilterPromptFile names (Plan 59-13) to a
// neutral promptArtifact-family name once it grew a SECOND write site
// (buildChildMembers' Task branch, for a planner-authored inline
// ChildCRDSpec.Prompt) beyond WriteRoundPrompt's generate-filter/tournament
// round seeds — the generate-filter name would mislead readers of the newer
// call site.
type promptArtifactSpec struct {
	Prompt string `json:"prompt"`
}

type promptArtifactFile struct {
	Spec promptArtifactSpec `json:"spec"`
}

// WriteRoundPrompt writes base's own inline candidate prompt
// (Spec.SharedContext) to base.Spec.PromptPath via w, when base is a round
// that needs a staged prompt — PromptPath carries a round prefix
// (isRoundPromptPath: generate-filter/ OR, Phase 61 FAN-05, tournament/) AND
// base carries a rung, via EITHER base.Spec.Tidepool.Rung != "" (a round
// seed — the original Phase 59-14 shape) OR base.Spec.Rung != "" (Phase 61
// D-05's merge member: a lone Rung-carrying Task with no Tidepool block at
// all, since 61-04 dispatches it as a synthetic tidepool member OUTSIDE the
// tidepool group labels — see tournament_merge.go) — the SAME write
// ExpandTidepool performs inline before building sibling members (Phase 59
// Plan 13). Extracted as its own exported function (Plan 59-14) so
// cmd/tide-reporter's --write-round-prompt mode can call it directly against
// a Task it Got by name, without needing to build sibling members it will
// never create — ExpandTidepool itself now just delegates here, so the
// write logic lives once for both callers.
//
// maxSharedContextBytes is enforced HERE (not just at MaterializeChildCRDs'
// planner-emitted-child pre-flight) so the SAME etcd-DoS ceiling (T-59-14-01)
// bounds a manager-triggered round's operator-authored
// GenerateFilterRequest.Prompt/SharedContext too — that content never passes
// through MaterializeChildCRDs at all (triggerGenerateFilterRound/
// triggerFilterRegeneration Create the seed Task directly), so without this
// check here the write-round-prompt path would be bounded only by etcd's
// ambient ~1.5 MiB object ceiling on the Task CRD itself, not the intended
// 64 KiB screen.
//
// w may be nil (a caller with no PVC access, mirroring ExpandTidepool's
// zero-opts no-op) — returns (false, nil). Returns wrote=true when the
// write-site predicate matched and the write succeeded; wrote=false when
// base is not a round that needs a staged prompt (a true no-op, not an
// error) or w is nil.
func WriteRoundPrompt(base *tideprojectv1alpha3.Task, w PromptWriter) (bool, error) {
	hasRung := (base.Spec.Tidepool != nil && base.Spec.Tidepool.Rung != "") || base.Spec.Rung != ""
	if w == nil || !hasRung || !isRoundPromptPath(base.Spec.PromptPath) {
		return false, nil
	}
	if len(base.Spec.SharedContext) > maxSharedContextBytes {
		return false, fmt.Errorf("WriteRoundPrompt: SharedContext size %d bytes exceeds maxSharedContextBytes (%d); refusing to write %q — T-59-14-01/T-20-03-01 etcd DoS guard",
			len(base.Spec.SharedContext), maxSharedContextBytes, base.Spec.PromptPath)
	}
	content, mErr := json.Marshal(promptArtifactFile{Spec: promptArtifactSpec{Prompt: base.Spec.SharedContext}})
	if mErr != nil {
		return false, fmt.Errorf("WriteRoundPrompt: marshal inline prompt for %q: %w", base.Spec.PromptPath, mErr)
	}
	if wErr := w(base.Spec.PromptPath, string(content)); wErr != nil {
		return false, fmt.Errorf("WriteRoundPrompt: write inline prompt %q: %w", base.Spec.PromptPath, wErr)
	}
	return true, nil
}

// ExpandTidepoolOption configures the optional inline-prompt-write
// capability MaterializeChildCRDs' Task branch and ExpandTidepool both share
// (Phase 59 Plan 13; widened Phase 63 plan 63-14 to cover a Task child's own
// planner-authored inline ChildCRDSpec.Prompt, not just a tidepool round
// seed). The option set now covers materialization-wide concerns, not
// tidepool expansion alone — the name is kept for backward compatibility
// with every existing call site. Functional-options so every pre-59-13 call
// site (internal/controller's manager-side expandConfigDeclaredTidepool
// included) compiles and behaves byte-identically with zero opts.
type ExpandTidepoolOption func(*expandTidepoolConfig)

type expandTidepoolConfig struct {
}

// PromptWriter writes content to a workspace-relative path. Implementations
// own their own path-safety and idempotency; ExpandTidepool calls it exactly
// once per expansion, unconditionally overwriting any prior content (the
// content is deterministic from base's own spec, so a re-expand — e.g. a
// concurrent reconcile losing the create race — writes the SAME bytes, never
// a partial or conflicting file).
type PromptWriter func(path, content string) error

// FilesystemPromptWriter returns a PromptWriter rooted at workspaceRoot —
// the reporter Job's own PVC mount point (cmd/tide-reporter's --workspace
// flag). Mirrors a runtime's own readPromptArtifact traversal defense
// exactly (today cmd/tide-langgraph-verifier/verifier/__main__.py's; the
// anthropic-CLI runtime's own decoder was removed in Phase 63 D-02), so a
// write and its later in-pod read agree on the same path-safety contract:
// empty/absolute paths and ".."-escapes are rejected before any OS call; the
// resolved path must stay under workspaceRoot.
func FilesystemPromptWriter(workspaceRoot string) PromptWriter {
	return func(path, content string) error {
		if path == "" {
			return fmt.Errorf("FilesystemPromptWriter: empty path")
		}
		if filepath.IsAbs(path) {
			return fmt.Errorf("FilesystemPromptWriter: path %q must be workspace-relative, not absolute", path)
		}
		clean := filepath.Clean(path)
		if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
			return fmt.Errorf("FilesystemPromptWriter: path %q escapes the workspace (rejected: traversal defense)", path)
		}
		full := filepath.Join(workspaceRoot, clean)
		if full != workspaceRoot && !strings.HasPrefix(full, workspaceRoot+string(os.PathSeparator)) {
			return fmt.Errorf("FilesystemPromptWriter: path %q resolves outside the workspace (rejected)", path)
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			return fmt.Errorf("FilesystemPromptWriter: mkdir %q: %w", filepath.Dir(full), err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			return fmt.Errorf("FilesystemPromptWriter: write %q: %w", full, err)
		}
		return nil
	}
}
