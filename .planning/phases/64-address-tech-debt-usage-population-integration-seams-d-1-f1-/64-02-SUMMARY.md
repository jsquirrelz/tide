---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-
plan: 02
subsystem: infra
tags: [go, controller-runtime, tidepool, budget, reservation, cull, dynamic-workflows]

# Dependency graph
requires: []
provides:
  - computeTidepoolReadiness and tidepoolTerminalCount recognize LevelPhaseCulled as terminal (never succeeded)
  - tidepoolWaveCapCheck's two terminal-phase sites recognize Culled via a shared isTerminalSiblingPhase predicate
  - ensureTidepoolGroupReservation stops re-creating a culled sibling's bare and derived (filter/tournament-seat) reservation keys via isTerminalSiblingPhase + a new isNeverVerifiedSiblingPhase predicate
affects: [64-03-cull-refund-derived-key-release, oversight-command-surface, tidepool-fan-out]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Two file-scoped sibling-phase predicates in tidepool_rails.go answering deliberately different questions: isTerminalSiblingPhase (occupancy) vs isNeverVerifiedSiblingPhase (drop-the-derived-slot) — Succeeded is the phase that separates them"
    - "A culled tidepool sibling (OVR-01 human-decided terminal) is recognized as terminal for readiness/occupancy but never counts toward reduce.minSuccess, and is treated as never-verified for derived-slot release, mirroring Failed"

key-files:
  created: []
  modified:
    - internal/controller/tidepool.go
    - internal/controller/tidepool_test.go
    - internal/controller/tidepool_rails.go
    - internal/controller/tidepool_rails_test.go

key-decisions:
  - "isTerminalSiblingPhase and isNeverVerifiedSiblingPhase are two distinct file-scoped predicates, not one collapsed function — Succeeded is terminal-for-occupancy but IS verified, so a single predicate would break the existing VerifierSlotSurvivesCandidateSettle contract"
  - "computeTidepoolReadiness keeps its own independent terminal/succeeded counting loop rather than delegating to a shared helper, per the function's existing doc comment discipline (D-08 anti-deadlock separation from computeGlobalIndegree)"

patterns-established:
  - "Culled joins Succeeded/Failed as a third case in every tidepool sibling-phase switch/predicate; new terminal phases should extend isTerminalSiblingPhase/isNeverVerifiedSiblingPhase rather than adding a fourth inline comparison"

requirements-completed: [F2]

# Metrics
duration: 20min
completed: 2026-08-13
---

# Phase 64 Plan 02: Cull × Tidepool Readiness Blind Spot Summary

**Culled tidepool siblings now count as terminal for readiness, wave capacity, and dispatch-admission reservation accounting, closing all four F2 consequences (infinite reduce stall, wrong log-line count, wave-capacity starvation, and live reservation re-creation) through two shared file-scoped predicates.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-08-13T13:40:00Z (approx.)
- **Completed:** 2026-08-13T13:56:10Z
- **Tasks:** 3
- **Files modified:** 4

## Accomplishments
- `computeTidepoolReadiness` and `tidepoolTerminalCount` recognize `LevelPhaseCulled` as terminal (never `succeeded`), so a tidepool group with a culled sibling reaches a reduce decision instead of requeueing on the ordinary 10s park forever
- `tidepoolWaveCapCheck`'s two terminal-phase sites (the group-less bucket skip and the other-group skip) now share one extracted `isTerminalSiblingPhase(phase string) bool` helper, and culled siblings no longer starve unrelated groups' wave capacity
- `ensureTidepoolGroupReservation` no longer re-creates a culled sibling's bare or derived (`<uid>-filter`, `<uid>-filter-seat<i>`) reservation keys on every co-sibling's admission reconcile — closing the live reservation-recreation loop (T-64-29) that would otherwise silently undo plan 64-03's cull-refund release

## Task Commits

Each task was committed atomically:

1. **Task 1: Culled counts as terminal in tidepool readiness and terminal-count (F2)** - `fc5e0e5d` (fix)
2. **Task 2: Culled siblings stop occupying tidepool wave capacity (F2)** - `7ea5c564` (fix)
3. **Task 3: Dispatch admission stops re-creating a culled sibling's reservations (F2)** - `651b9f04` (fix)

_All three tasks followed the plan's `tdd="true"` RED-first sequencing: new test(s) written and confirmed failing against the pre-fix code, then the minimal fix applied, then confirmed green._

## Files Created/Modified
- `internal/controller/tidepool.go` - `computeTidepoolReadiness` and `tidepoolTerminalCount` gain a distinct `LevelPhaseCulled` case
- `internal/controller/tidepool_test.go` - `TestComputeTidepoolReadiness_Culled_CountsAsTerminal_NeverSucceeded`, `TestComputeTidepoolReadiness_CulledBelowMinSuccess_GroupFailed`
- `internal/controller/tidepool_rails.go` - new `isTerminalSiblingPhase`/`isNeverVerifiedSiblingPhase` file-scoped helpers; `tidepoolWaveCapCheck` and `ensureTidepoolGroupReservation` both call them instead of inline `Succeeded||Failed`/`!= Failed` comparisons
- `internal/controller/tidepool_rails_test.go` - `TestTidepoolWaveCapCheck_OtherGroupCulledSibling_DoesNotHoldCapacity`, `TestTidepoolWaveCapCheck_GroupLessCulledMember_TerminalNeverConsumesCapacity`, `TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfBareOrDerivedKeys`, `TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfTournamentSeats`

## Decisions Made
- Kept `computeTidepoolReadiness`'s Culled case structurally distinct from the `LevelPhaseFailed` case (not merged) per the plan's explicit instruction, so a reader sees Culled is deliberately recognized rather than silently folded into Failed's semantics.
- Introduced `isNeverVerifiedSiblingPhase` as a second, separate predicate from `isTerminalSiblingPhase` rather than reusing one function for both questions — Succeeded is terminal (occupancy) but is verified, and collapsing the two would have broken the existing `TestEnsureTidepoolGroupReservation_Filter_VerifierSlotSurvivesCandidateSettle` contract (confirmed still green after the change).
- For Task 3's tournament-seat test, set `Spec.Tidepool.Rung = "plan"` on the reduce fixture and passed a `tournamentDefaults` map resolving `Panel.K = 2`, asserting the pre-cull `TotalReserved` equals the `N*(1+K)+1` shape (700) to prove `resolvedK` genuinely resolved to 2 rather than the defensive fallback of 1.

## Deviations from Plan

None - plan executed exactly as written. All three tasks' RED tests were written first, confirmed failing with the exact symptom the plan predicted (stall/wrong count, wave-cap holding, key re-inflation), then the minimal fix applied and confirmed green.

## Issues Encountered

None. `go build ./...` at the whole-repo level fails on a pre-existing, unrelated condition (`cmd/tide-demo-init/main.go`'s `//go:embed all:fixture` directive references `cmd/tide-demo-init/fixture/`, a gitignored directory materialized by `make demo-fixture` — confirmed via `.gitignore:52-56` and `Makefile:91`, last touched by an unrelated Phase 15 commit `25fce55c`). This is out of this plan's scope (`files_modified` does not include anything under `cmd/tide-demo-init/`); `go build ./internal/... ./pkg/... ./api/...` and `go vet ./internal/... ./pkg/... ./api/...` (the packages this plan touches) both succeed cleanly.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Plan 64-02's readiness half of F2 is complete: a tidepool group with a culled sibling reaches a reduce decision, culled siblings free wave capacity, and a co-sibling's dispatch-admission reconcile can no longer re-create a culled sibling's reservations.
- Plan 64-03 (cull-refund derived-key release, `internal/budget` `ReleaseDerived`/`TotalReservedForIncludingDerived` + `refundSeed` sweep) is independent (`depends_on: []` on both sides) and closes the other half of F2 — the actual release-on-cull path. This plan's Task 3 fix is what makes that release *stick* across subsequent co-sibling reconciles.
- No blockers.

## Verification

- `go test ./internal/controller/... -run 'TestComputeTidepoolReadiness|TidepoolWaveCap|TestEnsureTidepoolGroupReservation' -v` — 27 test functions, all PASS.
- `grep -rn 'LevelPhaseCulled' internal/controller/tidepool.go internal/controller/tidepool_rails.go` shows recognition at readiness, terminal-count, wave-capacity (both helper definitions), and admission-terminal/derived-slot sites (via the helpers).
- `grep -nE 'LevelPhaseSucceeded|LevelPhaseFailed' internal/controller/tidepool_rails.go` shows matches only inside `isTerminalSiblingPhase` and `isNeverVerifiedSiblingPhase`.
- `go build ./internal/... ./pkg/... ./api/...` and `go vet ./internal/... ./pkg/... ./api/...` succeed.
- No change to dispatch behavior: culled Tasks remain held by `checkOversightHolds`; this plan only changes counting/predicate logic.

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-*
*Completed: 2026-08-13*

## Self-Check: PASSED

- FOUND: `.planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-02-SUMMARY.md`
- FOUND: commit `fc5e0e5d` (Task 1)
- FOUND: commit `7ea5c564` (Task 2)
- FOUND: commit `651b9f04` (Task 3)
