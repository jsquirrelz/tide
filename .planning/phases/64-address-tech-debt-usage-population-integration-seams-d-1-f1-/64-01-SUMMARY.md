---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1
plan: 01
subsystem: dispatch
tags: [go, verdict-classification, judge-panel, crd, fail-closed]

# Dependency graph
requires:
  - phase: 58-adversarial-verification-judge-panel-at-verify-seams
    provides: ReadVerifierPanelOut, reduceGateDecisions, dominance/quorum fold strategies
  - phase: 51-the-task-loop
    provides: pkgdispatch.ClassifyVerdict, the fail-closed verdict-classification contract
provides:
  - ReadVerifierPanelOut re-derives every seat's verdict through ClassifyVerdict before it reaches PanelSeatResult
  - reduceGateDecisions re-derives every incoming decision's verdict through ClassifyVerdict before folding (dominance and quorum, including quorum's below-threshold worstVerdict branch)
  - SubagentConfig.Image doc-comment example points at the current tide-langgraph-verifier image instead of the Phase-63-deleted tide-claude-subagent
affects: [judge-panel fold, generate-and-filter fold, tournament fold, CRD-facing docs]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Fail-closed verdict re-derivation at every fold entry point: json.Marshal the wire value, ClassifyVerdict(raw), never trust a raw-cast Verdict string — this is now the 3rd site to carry the pattern (collectFilterDecisions, ReadVerifierPanelOut, reduceGateDecisions)."

key-files:
  created: []
  modified:
    - internal/dispatch/podjob/backend.go
    - internal/dispatch/podjob/backend_test.go
    - internal/controller/verify_panel.go
    - internal/controller/verify_panel_test.go
    - api/v1alpha3/project_types.go
    - config/crd/bases/tideproject.k8s_projects.yaml
    - charts/tide-crds/templates/project-crd.yaml

key-decisions:
  - "Task 2's fold-invariant test surfaced a SECOND live F1 instance in reduceGateDecisions (dominance always folds a non-canonical value to APPROVED when no seat is literally ==BLOCKED/==REPAIRABLE; quorum's below-threshold worstVerdict branch does the same). Root-fixed per the plan's own anticipated contingency: re-derive every decision's Verdict through ClassifyVerdict once, at the fold's entry, before dispatching to either strategy."
  - "F3's `make manifests` alone does not resync charts/tide-crds/templates/ (a helmify-generated subchart) — ran `make helm-crds` as well to regenerate both shipped CRD YAMLs; diff came back scoped to exactly the one changed line in each declared file, no unrelated churn."

requirements-completed: [F1, F3]

# Metrics
duration: ~25min
completed: 2026-08-13
---

# Phase 64 Plan 01: Panel-Seat Verdict Chokepoint + Stale CRD Image Example Summary

**Closed audit items F1 (the last raw-cast verdict chokepoint in ReadVerifierPanelOut, plus a second live instance discovered in reduceGateDecisions' fold) and F3 (both shipped CRD YAMLs' SubagentConfig.Image example pointed at a Phase-63-deleted image).**

## Performance

- **Duration:** ~25 min (first commit 09:50:19-04:00, last commit 09:55:50-04:00, plus context-gathering)
- **Started:** 2026-08-13T13:45:00Z (approx.)
- **Completed:** 2026-08-13T13:56:36Z
- **Tasks:** 3
- **Files modified:** 7 (+ this SUMMARY.md and a new deferred-items.md)

## Accomplishments

- `ReadVerifierPanelOut` (internal/dispatch/podjob/backend.go) now re-derives every judge-panel seat's verdict through `pkgdispatch.ClassifyVerdict` immediately before the results append, closing the last raw-cast call site — a seat pod writing a non-canonical `gateDecision` string (crashed, corrupted, or adversarial) now classifies BLOCKED instead of laundering through the fold as an implicit approved-equivalent value.
- Authoring the defense-in-depth fold test surfaced a **second, previously-unknown live instance of the same defect** inside `reduceGateDecisions` itself: both the dominance strategy and quorum's below-threshold `worstVerdict` branch silently folded a non-canonical verdict to APPROVED (neither `dominanceVerdict` nor `worstVerdict` ever compared against anything but `==VerdictBlocked`/`==VerdictRepairable`, so an unrecognized string fell through as a default approve). Root-fixed in the same plan by re-deriving every decision's verdict through `ClassifyVerdict` once, at the fold's entry, before dispatching to either strategy.
- `SubagentConfig.Image`'s doc-comment example (api/v1alpha3/project_types.go) now names `ghcr.io/jsquirrelz/tide-langgraph-verifier:v1.0.9` — an image that actually exists and is anonymously pullable — instead of `tide-claude-subagent`, deleted in Phase 63. Regenerated (not hand-edited) both shipped CRD YAMLs via `make manifests` + `make helm-crds`.

## Task Commits

Each task was committed atomically (Tasks 1 and 2 are `tdd="true"`, RED then GREEN):

1. **Task 1: RED-then-fix ReadVerifierPanelOut per-seat verdict re-derivation (F1)**
   - `e4bee094` (test) — RED: `TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked`, confirmed failing on the raw cast.
   - `f5cd550d` (feat) — GREEN: re-derivation inserted after both `out.Verdict` resolution branches, immediately before the results append.
2. **Task 2: Defense-in-depth fold test, a non-canonical verdict never folds to APPROVED (F1)**
   - `fea7d986` (test) — RED: `TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved`, confirmed failing under BOTH dominance and quorum's below-threshold branch (the second F1 instance).
   - `ed8db1a7` (fix) — GREEN: root fix in `verify_panel.go`'s `reduceGateDecisions`.
3. **Task 3: Replace the stale CRD image example and regenerate both shipped manifests (F3)**
   - `ee75de7f` (docs) — doc-comment fix + `make manifests` + `make helm-crds` regeneration.

**Plan metadata:** (this SUMMARY commit, made immediately after this document)

## Files Created/Modified

- `internal/dispatch/podjob/backend.go` — `ReadVerifierPanelOut` re-derives each seat's verdict through `ClassifyVerdict` before the results append; doc comment extended.
- `internal/dispatch/podjob/backend_test.go` — new `TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked` (2 seats: lowercase "approved" vs canonical "APPROVED", distinguished by Usage.InputTokens so the test can identify the lowercase seat's result despite map-iteration-order non-determinism).
- `internal/controller/verify_panel.go` — `reduceGateDecisions` re-derives every incoming decision's Verdict through `ClassifyVerdict` before dispatching to the dominance/quorum strategies (NOT in the plan's declared `files_modified` list — added per Task 2's own explicit contingency instruction after the test proved the fold needed it; see Deviations).
- `internal/controller/verify_panel_test.go` — new `TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved` with `dominance` and `quorum below threshold exercises worstVerdict` subtests, referencing `pkgdispatch.ReducePanelStrategyDominance`/`ReducePanelStrategyQuorum` identifiers, no raw strategy string literal.
- `api/v1alpha3/project_types.go` — `SubagentConfig.Image` doc-comment example updated.
- `config/crd/bases/tideproject.k8s_projects.yaml` — regenerated via `make manifests`.
- `charts/tide-crds/templates/project-crd.yaml` — regenerated via `make helm-crds`.
- `.planning/phases/64-.../deferred-items.md` (new) — logs the pre-existing, out-of-scope `cmd/tide-demo-init` build failure encountered while running repo-wide `go build ./...`/`go vet ./...`.

## Decisions Made

- **F1's fix placement in ReadVerifierPanelOut:** inserted the re-derivation once, after both `if out.Verdict == nil` resolution branches (the TerminationStub graft and the no-verdict BLOCKED synthesis) and immediately before the results append — never inside either branch — so it applies uniformly regardless of which branch produced the decision. Verified by the acceptance criterion's line-number check: the `ClassifyVerdict` call site (line 523) is strictly after the raw-cast line inside the K>1 path (line 495).
- **F1's second instance root-fix location:** rather than special-casing the non-canonical string inside `dominanceVerdict`/`worstVerdict` (which would require two separate edits and risks missing a future third fold path), the re-derivation runs once at `reduceGateDecisions`'s entry, before the strategy switch — both `mergePanel` calls (and their `unionFindings`) now operate on already-canonicalized decisions. Canonical inputs round-trip unchanged (`ClassifyVerdict` is idempotent on exact matches), confirmed by all 7 pre-existing `TestReduceGateDecisions_*` cases staying green with no behavior change.
- **F3's regeneration command:** the plan's stated verify command was `make manifests` only, but `charts/tide-crds/templates/project-crd.yaml` is generated by a separate `helmify`-based pipeline (`make helm-crds`) that `make manifests` does not invoke. Ran both targets to satisfy the plan's own acceptance criteria (both shipped YAMLs must reference the new image, neither may reference the old one). The pre-commit `verify-chart-reproducible` hook (chart reproducibility: make helm + diff) independently confirmed the regenerated chart tree is reproducible.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Root-fixed a second live F1 instance in reduceGateDecisions's fold**
- **Found during:** Task 2 (writing the defense-in-depth fold test)
- **Issue:** `dominanceVerdict` and `worstVerdict` (reached via quorum's below-threshold branch) compare a decision's Verdict only against `==VerdictBlocked`/`==VerdictRepairable`; a non-canonical value (e.g. lowercase "approved") matches neither and silently falls through both functions' default path, returning `VerdictApproved`. `reduceGateDecisions([nonCanonical, canonicalApproved], dominance)` returned APPROVED; the same pair under quorum with `minSuccess` above the canonical-approval count also returned APPROVED via `worstVerdict`. This is precisely the plan's own anticipated contingency ("If any case DOES fold the lowercase value to APPROVED, that is a second live instance of F1: fix it at the root").
- **Fix:** `reduceGateDecisions` now re-derives every incoming decision's Verdict through `pkgdispatch.ClassifyVerdict` (via `json.Marshal(d)` then `ClassifyVerdict(raw)`) once, at the function's entry, before dispatching to either strategy — mirrors the same pattern just applied to `ReadVerifierPanelOut` and the pre-existing `collectFilterDecisions`.
- **Files modified:** `internal/controller/verify_panel.go` (not in the plan's declared `files_modified` list), `internal/controller/verify_panel_test.go`
- **Verification:** `TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved` (both `dominance` and `quorum below threshold` subtests) green; all 7 pre-existing `TestReduceGateDecisions_*` tests plus the broader panel test set (`TestSumPanelUsage_*`, `TestSynthesizePanelTerminalEnvelope_*`, `TestCollectFilterDecisions_*`, `TestHandleTidepoolFilterCompletion_*`) remain green — confirming no behavior change on canonical inputs.
- **Committed in:** `ed8db1a7` (Task 2 GREEN commit)

---

**Total deviations:** 1 auto-fixed (Rule 1 — bug, explicitly anticipated by the plan's own task instructions)
**Impact on plan:** Necessary for F1's actual security invariant (a non-canonical verdict must never launder to APPROVED under any fold) rather than just the single call site the audit named. No scope creep — the plan's Task 2 action text explicitly instructed this exact investigate-and-root-fix-if-needed step.

## Issues Encountered

- `go build ./...`/`go vet ./...` at the repo root fail on a pre-existing, unrelated issue: `cmd/tide-demo-init/main.go:112: pattern all:fixture: no matching files found`. Confirmed pre-existing (reproduces identically before any of this plan's changes) and structurally unrelated (`cmd/tide-demo-init/` is untouched by this plan's diff). Logged to `.planning/phases/64-.../deferred-items.md`; verification instead scoped `go build`/`go vet` to `./internal/... ./pkg/... ./api/...`, which are clean.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- F1 and F3 are both closed with regression coverage; the panel fold's fail-closed invariant now holds at both the per-seat read boundary (`ReadVerifierPanelOut`) and the fold boundary (`reduceGateDecisions`) — no known remaining raw-cast verdict chokepoint in the judge-panel/generate-filter/tournament paths.
- No blockers for the remaining 64-02..64-07 plans in this phase.

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1*
*Completed: 2026-08-13*

## Self-Check: PASSED

- All 9 claimed files verified present on disk (5 Go source/test files, 2 shipped CRD YAMLs, this SUMMARY.md, deferred-items.md).
- All 6 claimed commit hashes (`e4bee094`, `f5cd550d`, `fea7d986`, `ed8db1a7`, `ee75de7f`, `90599d9c`) verified present in `git log --oneline --all`.
