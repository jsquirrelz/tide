---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 02
subsystem: systemloop
tags: [anti-gaming, manifest-intersection, eval-budget, halt-condition, system-loop, tdd]

# Dependency graph
requires: [55-01]
provides:
  - "internal/systemloop package: ProtectedPaths + ComputeManifestIntersection (SYS-03 structural anti-gaming check)"
  - "internal/systemloop package: EvalHeadroom + SumSettledEvalSpend + Check/Set/ClearEvalBudgetHalt (SYS-04 eval-budget pool)"
  - "internal/systemloop/doc.go — inverse import-boundary declaration + checkDispatchHolds off-limits note"
affects: [55-03, 55-04, 55-05, 55-06, 55-07, 55-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "internal/systemloop is the runtime layer beside internal/eval — inverse import boundary (never imports internal/eval; internal/eval never imports it)"
    - "SYS-03 manifest intersection mirrors internal/webhook/v1alpha3.ComputeFileTouchMismatches's exact-equality/boundary-safe-prefix discipline over a compiled-in protected-path set"
    - "SYS-04 halt condition is a fourth BillingHalt->FailureHalt->VerifyHalt->EvalBudgetHalt generation, deliberately kept OFF internal/controller/dispatch_helpers.go's checkDispatchHolds chokepoint"
    - "EvalHeadroom fail-closes on cap<=0 — the deliberate inverse of budget.ReservationStore.HasHeadroom's permissive no-cap default"

key-files:
  created:
    - internal/systemloop/doc.go
    - internal/systemloop/manifest_intersection.go
    - internal/systemloop/manifest_intersection_test.go
    - internal/systemloop/eval_budget.go
    - internal/systemloop/eval_budget_test.go
  modified: []

key-decisions:
  - "reasonEvalBudgetHeadroomRestored is an unexported package-local Reason string (not a new api/v1alpha3 export) — mirrors internal/controller/budget_blocked.go's ReasonBudgetCapCleared precedent without adding a new api-package constant ahead of a real second consumer (D-06 grow-per-consumer)"
  - "ProtectedPaths returns a fresh slice copy per call (never the shared package-level var) so callers cannot mutate the compiled-in protected set across calls — verified by an explicit mutation-safety test"

requirements-completed: [SYS-03, SYS-04]

# Metrics
duration: ~20min
completed: 2026-07-22
---

# Phase 55 Plan 02: SYS-03 Manifest Intersection + SYS-04 Eval-Budget Pool Summary

**Pure, exhaustively-tested `internal/systemloop` functions: boundary-safe manifest-intersection anti-gaming (SYS-03) and fail-closed eval-budget pool math with SystemExperiment-scoped halt helpers (SYS-04) — both proven by RED-then-GREEN TDD commits before any controller consumes them.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-07-22 (session start)
- **Completed:** 2026-07-22
- **Tasks:** 2 completed
- **Files modified:** 5 (all new)

## Accomplishments
- `internal/systemloop/doc.go`: declares the package's INVERSE import boundary relative to `internal/eval` (this package freely imports `api/v1alpha3`/`internal/gates`/`internal/budget`/etc.; MUST NOT import `internal/eval`, and `internal/eval` must never import it) and names `checkDispatchHolds` as permanently off-limits for `ConditionEvalBudgetHalt`.
- `ProtectedPaths(kind)` + `ComputeManifestIntersection(changedPaths, protected)`: the SYS-03 structural anti-gaming check. Compiled-in 4-entry base protected set (`internal/systemloop/`, `internal/eval/`, `internal/gates/`, `internal/subagent/common/templates/`) plus a 5th entry (`docs/templates/minimal-loop-project/evals/`) for `template`/`prompt` candidate kinds. Matching is `path.Clean`-normalized and boundary-safe (`internal/eval/` never matches `internal/evalx/`), returning a sorted, de-duplicated hit list.
- `EvalHeadroom(cap, spent, reserved, estimate)`: strict-less-than pool-headroom check, fail-closed on `cap<=0` — the deliberate inverse of `budget.ReservationStore.HasHeadroom`'s permissive no-cap default.
- `SumSettledEvalSpend`: derives the eval pool's settled spend per reconcile by listing `SystemExperiment`s and summing `Status.CostCents` for those labeled to the project via `owner.LabelProject`, never cached as an aggregate.
- `CheckEvalBudgetHalt`/`SetEvalBudgetHalt`/`ClearEvalBudgetHalt`: the halt-condition idiom (mirroring `billing_halt.go`'s check/set shape) targeting the `SystemExperiment` object exclusively — `ConditionEvalBudgetHalt` has zero references in `internal/controller/dispatch_helpers.go`, keeping the eval-budget halt structurally isolated from production dispatch (SC4).
- Both mechanisms proven by genuine RED→GREEN TDD: each task's test file was committed first against a temporarily-absent implementation (confirmed compile-failure RED via `go test`), then the implementation was restored and committed once green.

## Task Commits

Each task followed RED→GREEN and was committed as two atomic commits:

1. **Task 1: doc.go + manifest_intersection.go (SYS-03)**
   - `62b620d6` (test) — failing `manifest_intersection_test.go` (RED: compile failure, functions undefined)
   - `a18e784d` (feat) — `doc.go` + `manifest_intersection.go` implementation (GREEN)
2. **Task 2: eval_budget.go (SYS-04)**
   - `c8e751aa` (test) — failing `eval_budget_test.go` (RED: compile failure, functions undefined)
   - `734fe469` (feat) — `eval_budget.go` implementation (GREEN)

## Files Created/Modified
- `internal/systemloop/doc.go` - package doc + inverse import-boundary declaration
- `internal/systemloop/manifest_intersection.go` - `ProtectedPaths`, `ComputeManifestIntersection`
- `internal/systemloop/manifest_intersection_test.go` - table-driven tests (13 intersection cases + 5 ProtectedPaths cases + mutation-safety case)
- `internal/systemloop/eval_budget.go` - `EvalHeadroom`, `SumSettledEvalSpend`, `CheckEvalBudgetHalt`, `SetEvalBudgetHalt`, `ClearEvalBudgetHalt`
- `internal/systemloop/eval_budget_test.go` - table-driven `EvalHeadroom` tests + fake-client `SumSettledEvalSpend`/halt round-trip tests

## Decisions Made
- Reason string for the halt-clear path (`reasonEvalBudgetHeadroomRestored`) stays an unexported package-local constant rather than a new `api/v1alpha3` export — `shared_types.go` (owned by plan 55-01) only defines `ReasonEvalBudgetExceeded`/`ReasonEvalBudgetNotConfigured`/`ReasonManifestIntersection`; adding a 4th exported reason ahead of any consumer needing cross-package visibility would violate this project's D-06 grow-per-consumer rule, and this plan's file list did not include `api/v1alpha3/shared_types.go`.
- `ClearEvalBudgetHalt` guards on `existing == nil || existing.Status != True` before patching (mirrors `budget_blocked.go`'s clear-path precedent) so a no-op clear never issues an unnecessary `Status().Patch` call.
- `ProtectedPaths` returns an independent slice copy per call (never the shared package-level `protectedBase` var) — verified explicitly by `TestProtectedPaths_MutationSafety` so a caller mutating the returned slice cannot corrupt the compiled-in set for subsequent calls.

## Deviations from Plan

None — plan executed exactly as written. Both tasks' `<behavior>`/`<action>`/`<verify>`/`<acceptance_criteria>` blocks were implemented and verified as specified; no Rule 1-4 fixes were needed.

## Issues Encountered

The pre-existing, unrelated `go build ./...` failure at `cmd/tide-demo-init/main.go:112` (`pattern all:fixture: no matching files found` — a gitignored fixture directory) was observed again during this plan's build verification, exactly as documented in 55-01's SUMMARY. Confirmed out of scope (git-blamed to a pre-Phase-55 commit `2ad1130f`/`25fce55c`, zero Phase-55 files touch `cmd/tide-demo-init/`) and left untouched per the scope-boundary rule; `go build ./internal/... ./api/... ./pkg/... ./cmd/tide/...` and `go test ./internal/systemloop/...` were used to verify this plan's own scope instead.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `internal/systemloop.ProtectedPaths`/`ComputeManifestIntersection` and `EvalHeadroom`/`SumSettledEvalSpend`/`Check`/`Set`/`ClearEvalBudgetHalt` are ready for plan 55-04's `SystemExperiment` controller to wire into the actual dispatch path (pre-dispatch manifest-intersection block, headroom check before candidate-vs-baseline dispatch).
- No controller code exists yet — this plan is pure-function/library code only, per its own stated scope ("both pure logic best proven by unit tests before any controller consumes them").
- The `internal/systemloop` package still has zero `+kubebuilder:rbac:` markers and zero reconcilers; both land in plan 55-04 per the phase's sequencing.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-22*

## Self-Check: PASSED

All created files verified present on disk; all task commits verified present in `git log --oneline --all`:
- `internal/systemloop/doc.go`, `manifest_intersection.go`, `manifest_intersection_test.go`, `eval_budget.go`, `eval_budget_test.go`
- `.planning/phases/55-system-loop-eval-gated-promotion-machinery/55-02-SUMMARY.md`
- Commits `62b620d6`, `a18e784d`, `c8e751aa`, `734fe469` all found
