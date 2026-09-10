---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
plan: 02
subsystem: verification
tags: [go-templates, k8s-pod-labels, envelope-schema, verifier, judge-panel, fan-03]

# Dependency graph
requires:
  - phase: 58-01
    provides: phase-start context + pattern map (58-PATTERNS.md) this plan builds against
provides:
  - "pkg/dispatch.VerifyContext.Lens — per-seat adversarial focus string, empty = byte-identical single-verifier prompt"
  - "task_verifier.tmpl {{if .Verify.Lens}} block — ONE template renders K per-seat prompts (Fork F)"
  - "internal/owner.LabelVerifySeat — the pod label a judge panel's dispatch/consume code stamps and reads"
  - "PodStatusEnvelopeReader.ReadVerifierPanelOut — seat-aware K-envelope reader, fail-closed on incomplete/duplicate/no-verdict seats"
affects: [58-03-dispatch-panel-seats, 58-04-consume-panel-reduce]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Single-template diversity via an optional {{if}} block driven by a per-render field, not K template files"
    - "Seat-aware K-envelope pod-label reader mirroring the existing highest-attempt single-envelope reader, additive not replacing"

key-files:
  created: []
  modified:
    - pkg/dispatch/envelope.go
    - internal/subagent/common/templates/task_verifier.tmpl
    - internal/subagent/common/prompt_templates_test.go
    - internal/owner/label.go
    - internal/dispatch/podjob/backend.go
    - internal/dispatch/podjob/backend_test.go

key-decisions:
  - "VerifyContext.Lens is a plain string field (not a struct), matching the existing GateCommand/EvidencePacketPath field shapes on the same type"
  - "ReadVerifierPanelOut is an ADDITIVE sibling method beside ReadVerifierOut, never a replacement — K==1 callers keep using the untouched single-verifier reader"
  - "A terminal seat pod with no readable verdict/stub synthesizes VerdictBlocked for that seat rather than being dropped — a crashed judge is a BLOCKED vote, never silently excluded from quorum/dominance math"

patterns-established:
  - "Pattern: per-seat prompt diversity via ONE Go template + a per-render focus field, never K parallel .tmpl files"
  - "Pattern: fail-closed panel-seat reader — incomplete seats is an ordinary requeue signal (distinct sentinel error), duplicate seat labels and unreadable verdicts both fail closed rather than silently under-counting"

requirements-completed: [FAN-03]

# Metrics
duration: ~12min
completed: 2026-08-01
---

# Phase 58 Plan 02: Per-Seat Lens Template + Seat-Aware Panel Envelope Reader Summary

**One template renders K adversarial-lens verifier prompts via `VerifyContext.Lens`, and a new `ReadVerifierPanelOut` reads all K seat verdicts by pod label instead of the old "highest attempt wins" selection that would have silently discarded K-1 votes.**

## Performance

- **Duration:** ~12 min
- **Started:** 2026-08-01T16:18:08Z (approx, from STATE.md phase-start timestamp)
- **Completed:** 2026-08-01T16:29:55Z
- **Tasks:** 2 (Task 2 ran TDD: RED test commit → GREEN implementation commit → one test-fixture tightening commit)
- **Files modified:** 6

## Accomplishments
- `VerifyContext.Lens` field lands on the shared Go↔Python `EnvelopeIn` wire type (empty = byte-identical to today's single-verifier prompt)
- `task_verifier.tmpl` gained an optional `{{if .Verify.Lens}}` block immediately before "Gate command:" that states the seat's focus without weakening the existing coverage-not-conservatism directive
- `internal/owner.LabelVerifySeat` constant added alongside the existing `LabelAttempt`/`LabelTidepoolIndex` naming convention
- `PodStatusEnvelopeReader.ReadVerifierPanelOut` reads K seat pods keyed by `LabelVerifySeat`, returning `[]pkgdispatch.GateDecision` — fixes RESEARCH Pitfall 2 (the old highest-attempt selection would silently discard K-1 verdicts under same-attempt panel seats)

## Task Commits

Each task was committed atomically:

1. **Task 1: VerifyContext.Lens + single-template per-seat lens block + render test** - `ba7f6f7a` (feat)
2. **Task 2: LabelVerifySeat + seat-aware ReadVerifierPanelOut reader** — TDD triad:
   - RED: `a96088b3` (test) — 4 failing scenarios against a stub `ReadVerifierPanelOut`
   - GREEN: `032f7172` (feat) — real implementation, all 4 tests pass, `ReadVerifierOut` untouched
   - Fixture tightening: `3de47f5a` (test) — aligned the incomplete-seats fixture to the plan's literal "2-pod/expectedSeats=3" acceptance wording

**Plan metadata:** committed as part of this SUMMARY commit.

_Note: TDD Task 2 has 3 commits (test → feat → test-refinement); no refactor commit was needed — the GREEN implementation required no cleanup pass._

## Files Created/Modified
- `pkg/dispatch/envelope.go` - Added `VerifyContext.Lens string` field (FAN-03 per-seat focus, empty = single-verifier byte-identical)
- `internal/subagent/common/templates/task_verifier.tmpl` - Added the optional lens focus block before "Gate command:"; coverage-not-conservatism directive left unchanged
- `internal/subagent/common/prompt_templates_test.go` - Added `TestLoadPromptTemplate_Verifier_Lens` render-test pin (non-empty lens renders the lens text + "does not relax" guard; empty lens omits the guard)
- `internal/owner/label.go` - Added `LabelVerifySeat = "tideproject.k8s/verify-seat"` const with doc-comment
- `internal/dispatch/podjob/backend.go` - Added `ReadVerifierPanelOut`, `ErrPanelSeatsIncomplete`, `ErrPanelSeatLabelDuplicated`
- `internal/dispatch/podjob/backend_test.go` - Added `TestReadVerifierPanelOut_AllKSeatsPresent_ReturnsKDecisions`, `_FewerThanKSeatsTerminal_ReturnsIncomplete`, `_DuplicateSeatLabel_FailsClosed`, `_SeatWithNoVerdict_CountsAsBlocked`

## Decisions Made
- `ReadVerifierPanelOut` groups by `owner.LabelVerifySeat` and requires exactly `expectedSeats` distinct terminal seat labels before returning — mirrors `computeTidepoolReadiness`'s "not all terminal yet" park discipline (an ordinary requeue, never a hard failure)
- A duplicate seat label among terminal pods returns `ErrPanelSeatLabelDuplicated` rather than silently deduping to one vote (T-58-05 mitigation)
- A terminal seat pod with no readable verdict/stub (crashed judge) synthesizes `GateDecision{Verdict: BLOCKED}` for that seat rather than being excluded from the tally (T-58-01 mitigation)
- The stub-graft logic (`TerminationStub.GateDecision` → `GateDecision`) is copied verbatim from `ReadVerifierOut` per seat, since it is role/attempt-agnostic already

## Deviations from Plan

None - plan executed exactly as written. Both tasks matched their `must_haves` and `acceptance_criteria` exactly; the one adjustment (tightening the `FewerThanKSeatsTerminal` fixture from 1-pod to 2-pod/expectedSeats=3) was a same-task test-precision refinement, not a scope or behavior change, and is recorded as its own commit per the TDD-triad discipline rather than silently folded into GREEN.

## Issues Encountered

None. `go build`/`go vet`/`golangci-lint run` were clean on every touched package; `go test ./pkg/dispatch/... ./internal/subagent/common/... ./internal/dispatch/podjob/...` passed on every run including the final one. Note: the worktree's own `bin/` directory does not carry a locally-built `golangci-lint`; the main repo's pinned `bin/golangci-lint` (same `v2.11.4` version per Makefile) was used directly since worktrees don't share untracked build artifacts.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `VerifyContext.Lens` and `LabelVerifySeat` are the two contract surfaces plan 58-03 (dispatch) needs to stamp K seat pods with distinct lenses
- `ReadVerifierPanelOut` is the contract surface plan 58-04 (consume/reduce) needs to read all K verdicts before collapsing to one `GateDecision` via `reduceGateDecisions`
- No blockers. Both mechanisms are independently tested and additive — the existing single-verifier dispatch/consume path (`ReadVerifierOut`, empty-`Lens` template render) is byte-unchanged and still green.

---
*Phase: 58-adversarial-verification-judge-panel-at-verify-seams*
*Completed: 2026-08-01*
