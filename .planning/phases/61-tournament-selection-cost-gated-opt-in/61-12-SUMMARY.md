---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 12
subsystem: infra
tags: [budget, reservation-store, tidepool, tournament, controller-runtime]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "dispatchTournamentReduce / tournament_merge.go / tidepool_rails.go's N*(1+K)+1 up-front reservation (plans 61-01..61-10)"
provides:
  - "Tournament round settlement: dispatchTournamentReduce rolls up real N*K panel spend into Project.Status.Budget.CostSpentCents and releases every seat reservation exactly once, on both the winner and zero-clear paths"
  - "releaseTournamentVerifierReservations — the tournament analog of releaseFilterVerifierReservations (WR-06)"
  - "Generalized hard-fail escalation gate: a 0/N tournament round routes through exhaustFilterHardFail instead of the bare failTidepoolGroup permanent park"
  - "failTidepoolGroup releases a hard-failed tournament round's never-dispatched seat slots"
affects: [61-13, 61-14, 61-15, 61-16]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Settlement block gated by the SAME TidepoolWinnerSettledUID attempt-key marker handleTidepoolFilterCompletion uses, applied to a second reduce strategy (tournament) without a second marker type"
    - "K resolved from the SAME source (Deps.TournamentDefaults[level].Panel.K, fallback 1) at both the reservation site (ensureTidepoolGroupReservation) and every release site (settlement, hard-fail) — never re-derived independently"

key-files:
  created: []
  modified:
    - internal/controller/tournament.go
    - internal/controller/tidepool_rails.go
    - internal/controller/tidepool.go
    - internal/controller/tournament_test.go
    - internal/controller/tidepool_rails_test.go
    - internal/controller/tidepool_filter_test.go

key-decisions:
  - "Reused the already-computed `seats` slice (from resolveTournamentPanelSeats, called once at the top of dispatchTournamentReduce) as the settlement-side K source via len(seats), rather than a second TournamentDefaults lookup — one resolution point per reconcile, not two independently-derived K values"
  - "The reduce's own merge-stage '+1' reservation slot (keyed on the bare reduce UID) is deliberately left held by the winner-path settlement — it is still owed to the graft-merge stage (61-14) and releases at that stage's own close-out, never here"
  - "exhaustFilterHardFail needed no tournament-specific branch — it was already rung/strategy-generic (resolves the seam from siblings[0].Spec.Rung); only the caller's strategy gate needed generalizing"

patterns-established:
  - "Settlement/release-at-terminal for a fan-out reduce strategy: roll up real Usage + release every reservation slot exactly once, gated by an attempt-keyed once-only marker, mirrored across BOTH the round's success path and its terminal failure path (zero-clear AND hard-fail)"

requirements-completed: [FAN-05]

# Metrics
duration: 16min
completed: 2026-08-05
---

# Phase 61 Plan 12: Tournament Settlement + Hard-Fail Escalation Summary

**Closed CR-01 (tournament panel spend was never settled/released, leaking N*K reservations forever and leaving real spend budget-invisible) and CR-02 (a hard-failed tournament round permanently parked the seam instead of escalating), both RED-first.**

## Performance

- **Duration:** 16 min
- **Started:** 2026-08-05T05:35:43Z
- **Completed:** 2026-08-05T05:51:30Z
- **Tasks:** 2
- **Files modified:** 6

## Accomplishments

- `dispatchTournamentReduce` now settles a round's real N*K panel spend into `Project.Status.Budget.CostSpentCents` via `budget.RollUpUsage` and releases every seat reservation slot exactly once, on BOTH the winner and zero-clear (ranked==0) paths — mirroring `handleTidepoolFilterCompletion`'s settlement block byte-for-byte (same `TidepoolWinnerSettledUID` attempt-key marker, same `setPricingFallbackIfNeeded`/`emitTaskMetrics`/`setBudgetBlockedIfNeeded` sequence).
- New `releaseTournamentVerifierReservations` (tidepool_rails.go) — the tournament analog of `releaseFilterVerifierReservations` (WR-06), releasing every `filterVerifierReservationKey(uid)+"-seat"+i` slot for seats 0..K-1 across all siblings.
- `checkTidepoolReduceReadiness`'s `groupFailed` gate now routes a hard-failed tournament round (0/N succeeded, `Rung != ""`) through the existing `exhaustFilterHardFail` seam escalation instead of the bare `failTidepoolGroup` permanent park — required zero new escalation logic, since `exhaustFilterHardFail` was already rung/strategy-generic.
- `failTidepoolGroup` now releases a hard-failed tournament round's never-dispatched K seat slots too, resolving K from the same `Deps.TournamentDefaults[level].Panel.K` source the reservation side uses.

## Task Commits

Each task was committed atomically (RED then GREEN, TDD):

1. **Task 1: CR-01 — settle tournament panel spend + release every seat slot exactly once**
   - `852d37f6` — `test(61-12): RED` — release-helper unit tests (compile-fail, function doesn't exist yet) + settlement tests for the winner and zero-clear paths (fail against unmodified source)
   - `62c452f9` — `fix(61-12): GREEN` — `releaseTournamentVerifierReservations` + the settlement block in `dispatchTournamentReduce`
2. **Task 2: CR-02 — route a hard-failed tournament round through `exhaustFilterHardFail` and release its seat slots**
   - `1b556f8e` — `test(61-12): RED` — tournament-strategy hard-fail escalation test (fails against unmodified source: gate is filter-only, seat-release is filter-only)
   - `fedcdc0c` — `fix(61-12): GREEN` — generalized the `groupFailed` gate + extended `failTidepoolGroup`'s seat-release

**Plan metadata:** this commit (docs: complete plan)

_Note: commit order is RED(T1) → RED(T2) → GREEN(T1) → GREEN(T2) — I confirmed Task 1's RED failure before implementing GREEN, but committed Task 1's GREEN slightly out of strict task-serial order (after starting Task 2's RED). Each task's own RED still strictly precedes its own GREEN; the two tasks touch disjoint concerns (settlement vs. hard-fail escalation) so this does not affect correctness or bisectability._

## Files Created/Modified

- `internal/controller/tournament.go` — `dispatchTournamentReduce` settlement block (budget roll-up + seat release + pricing fallback + metrics + budget-blocked, marker-gated, both paths)
- `internal/controller/tidepool_rails.go` — new `releaseTournamentVerifierReservations` helper
- `internal/controller/tidepool.go` — generalized `groupFailed` hard-fail gate; `failTidepoolGroup` releases tournament seat slots
- `internal/controller/tournament_test.go` — 2 new settlement tests (winner path, zero-clear path)
- `internal/controller/tidepool_rails_test.go` — 2 new `releaseTournamentVerifierReservations` unit tests
- `internal/controller/tidepool_filter_test.go` — 1 new tournament-strategy hard-fail escalation test extending the existing table

## Decisions Made

- Settlement reuses the `seats` slice already computed at the top of `dispatchTournamentReduce` (`len(seats)`) as the K source for seat release, rather than a second `TournamentDefaults` lookup — avoids two independently-derived K values drifting.
- The reduce's own merge-stage reservation slot (bare reduce UID) is explicitly NOT released by this plan's settlement or hard-fail-release code — it stays owed to the graft-merge stage, whose own close-out (a later gap plan) releases it. Proven by test assertion (`TestDispatchTournamentReduce_Winner_SettlesUsageAndReleasesSeatsOnce` asserts the reduce UID's 100-cent reservation survives settlement).
- No new escalation function was needed for CR-02 — `exhaustFilterHardFail` was already rung/strategy-generic; only the caller's strategy predicate needed widening.

## Deviations from Plan

None — plan executed exactly as written. Both fixes landed RED-first with regressions that failed against unmodified source (Task 1's release-helper test via compile failure per the plan's own acceptance of that RED shape; Task 1's settlement tests and Task 2's hard-fail test via real assertion failures, confirmed and captured before implementing GREEN).

## Issues Encountered

- Initially ran verification commands (`go build`, `go vet`, `go test`) against the main repository checkout instead of this worktree by prefixing `cd /Users/justinsearles/Projects/tide &&` — this silently validated against the WRONG tree (pre-fix source with none of this plan's edits) and produced a false-clean result. Caught immediately by re-checking `pwd`/`git rev-parse --show-toplevel` against the worktree path and re-running every verification step without the `cd`. No incorrect state was committed; all commits and test runs used in this SUMMARY are confirmed from the worktree. This is the documented cwd-drift hazard (#3097) — the tool's own default cwd is the worktree; introducing an explicit `cd` was the mistake.
- `golangci-lint` and the envtest `KUBEBUILDER_ASSETS` binaries (`/usr/local/kubebuilder/bin/etcd`) are not installed in this environment, so `golangci-lint run ./internal/controller/...` and the Ginkgo `TestControllers` envtest suite could not run locally. `go vet ./internal/controller/...` is clean (0 issues), and every non-Ginkgo `go test` in the package passes (verified via `-run '^Test[^C]|^TestC[^o]'`, which excludes only the single `TestControllers` Ginkgo entrypoint). This is a pre-existing environmental gap (consistent with CLAUDE.md's "GSD verification skips ci-only gates" note), not caused by this plan's diff — confirmed by the fact that `TestControllers` fails identically at `[BeforeSuite]` before any test-specific code runs.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- CR-01 and CR-02 are closed: a tournament round's real panel spend is now budget-visible and its reservation returns to baseline after every round (winner, zero-clear, or hard-fail terminal); a hard-failed round escalates instead of wedging the seam.
- The reduce's own merge-stage "+1" slot is deliberately still un-released by this plan — 61-13/61-14 (settlement/merge spine, per the phase's own gap-closure grouping) own that slot's close-out. `deferred-items.md` and `61-VERIFICATION.md`'s gap list already track this as a separate concern (not newly discovered here).
- CR-03 (TTL-driven panel re-billing) and CR-04 (merge-member discriminator over-match + silent prompt-writer wedge) remain open per `61-VERIFICATION.md` — out of this plan's declared scope (routed to other gap-closure plans in the same wave/round).
- `internal/controller/tournament_merge.go`, `plan_controller.go`, and the `git_writer.go` tests are owned by the concurrently-running 61-11 plan in this wave — untouched here, no file-boundary conflicts observed.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-05*

## Self-Check: PASSED

All 6 modified source/test files confirmed present on disk; all 5 task/plan
commit hashes (852d37f6, 62c452f9, 1b556f8e, fedcdc0c, 6a5edf1e) confirmed
in `git log`. `go build ./...`, `go vet ./internal/controller/...`, and the
full non-Ginkgo `internal/controller` test suite are clean after the final
commit.
