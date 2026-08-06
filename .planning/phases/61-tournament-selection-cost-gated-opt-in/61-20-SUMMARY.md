---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 20
subsystem: infra
tags: [kubernetes, controller-runtime, tournament, verify-loop, fail-closed, errors.Is, condition-vocabulary]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: dispatchTournamentReduce, collectTournamentDecisions, ensureTournamentMerge, driveTournamentPlanSeamVerifyReachable (plans 61-03/61-04/61-11 through 61-19)
provides:
  - "ErrPanelSeatsUnreadable transport/config sentinel at the panel-read boundary (internal/dispatch/podjob)"
  - "collectTournamentDecisions 3-value signature that aborts-and-retries on transport-class errors instead of folding them fail-closed"
  - "Re-entrant, bounded driveTournamentPlanSeamVerifyReachable (tri-state done/pending/gave-up) gating the tournament reduce's finalize"
  - "ConditionTournamentPlanVerifyDrivePending condition + Waiting/Missed reason vocabulary"
  - "Closed 61-VERIFICATION.md gap 4 (transient transport error durably converts to BLOCKED) and gap 5 (Defect-B plan-verify drive durability, the 61-16 live miss)"
affects: [61-verification, phase-61-closeout]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Transport/config-class errors get a dedicated sentinel (errors.New + %w wrap) distinct from semantic-integrity sentinels, so the caller can errors.Is-branch retry-vs-fail-closed"
    - "A durable per-round clock via meta.SetStatusCondition's LastTransitionTime-only-refreshes-on-Status-change semantics, bounding a re-entrant park/retry loop without a new CRD field"

key-files:
  created: []
  modified:
    - internal/dispatch/podjob/backend.go
    - internal/dispatch/podjob/backend_test.go
    - internal/controller/tournament.go
    - internal/controller/tournament_test.go
    - internal/controller/tournament_merge.go
    - internal/controller/tournament_merge_test.go
    - api/v1alpha3/shared_types.go
    - test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml

key-decisions:
  - "Two failure classes at the panel-read boundary: TRANSPORT/LAG (ErrPanelSeatsUnreadable, ErrPanelSeatsIncomplete) abort-and-retry the whole collect; every other error (unparseable envelope, duplicated seat, zero-seat read) keeps folding fail-closed per-candidate — never conflate infrastructure noise with a quality verdict"
  - "driveTournamentPlanSeamVerifyReachable returns a tri-state result (done/pending/gave-up) instead of void; only 'pending' parks the reduce, both 'done' and 'gave-up' proceed to finalize — a genuine miss is bounded and loud (Warning Event + condition), never silent and never wedges the round"
  - "tournamentPlanSeamVerifyDriveBudget = 2 minutes, using the existing ConditionTournamentPlanVerifyDrivePending's LastTransitionTime as the durable clock (no new CRD field) — long enough for a directly-authored Plan's validation to land, short enough to never hold a finished round open indefinitely"

requirements-completed: [FAN-05]

# Metrics
duration: 69min
completed: 2026-08-06
---

# Phase 61 Plan 20: Panel-Read Retry Classification + Re-Entrant Plan-Verify Drive Summary

**Transport-class panel-read errors now retry via a dedicated `ErrPanelSeatsUnreadable` sentinel instead of durably folding to BLOCKED, and the plan-verify drive is re-entrant/bounded (parks on a `ConditionTournamentPlanVerifyDrivePending` clock, gives up loudly after 2 minutes) instead of a silent one-shot skip.**

## Performance

- **Duration:** 69 min
- **Started:** 2026-08-06T18:21:33Z
- **Completed:** 2026-08-06T19:30:10Z
- **Tasks:** 2 (both TDD, RED-then-GREEN)
- **Files modified:** 8

## Accomplishments

- Closed **61-VERIFICATION.md gap 4** (FAILED): a transient K8s API/transport error at the verify-panel read boundary (`ReadVerifierPanelOut`'s pod-List failure or a nil client) no longer durably persists as a fail-closed BLOCKED verdict for a candidate — it now aborts `collectTournamentDecisions` and propagates an ordinary retryable error, so `dispatchTournamentReduce` never calls `persistTournamentPanelDecisions` on that reconcile and the panel re-collects fresh on the next one.
- Closed **61-VERIFICATION.md gap 5 / Defect B** (PARTIAL): `driveTournamentPlanSeamVerifyReachable` is now re-entrant and bounded. The 61-16 live-lap miss (host Plan's `ValidationState` landing one reconcile after `carryDone`) can no longer silently lose the plan-check tier forever — the drive parks the reduce on a bounded retry instead of finalizing past it, and a genuine timeout (2 minutes) finalizes the round anyway (never wedged) while recording a Warning Event.
- Live-proven on a real kind cluster: the FAN-05 tournament Ginkgo spec (`test/integration/kind/tournament_test.go`) drove a real bracket + graft-merge round through `driveTournamentPlanSeamVerifyReachable`'s new tri-state path at both trigger legs (config-declared and planner-emitted) and converged Succeeded — the exact code path this plan changed, exercised live, zero regressions.
- Full phase regression gate green: `make lint` (0 issues), full Layer A (56/56 integration-envtest + 345/345 controller envtest via the `heavy` label filter, all clean, no flakes observed), and `make test-int` (37/37 Ginkgo kind specs + all plain go-test contract tests, `MAKE_EXIT=0`, zero `--- FAIL`/`FAIL` lines).

## Task Commits

Each task followed RED-then-GREEN TDD, two commits per task:

1. **Task 1: WR-04 — classify panel-read errors** - `429f1b8b` (test: RED) → `79d0f617` (fix: GREEN)
2. **Task 2: WR-05 — re-entrant bounded plan-verify drive** - `013b4d31` (test: RED) → `e61746ca` (fix: GREEN)

**Plan metadata:** (this commit, appended below)

## Files Created/Modified

- `internal/dispatch/podjob/backend.go` - Added `ErrPanelSeatsUnreadable` sentinel (transport/config class), wrapped into the nil-client and pod-List error sites with `%w`
- `internal/dispatch/podjob/backend_test.go` - `TestReadVerifierPanelOut_TransportFailure_WrapsErrPanelSeatsUnreadable` (4 sub-cases: nil client, List failure, duplicate-seat negative, unparseable-envelope negative)
- `internal/controller/tournament.go` - `collectTournamentDecisions` returns `(map, Usage, error)`; `errors.Is` against `ErrPanelSeatsUnreadable`/`ErrPanelSeatsIncomplete` aborts the collect; `dispatchTournamentReduce` propagates the error
- `internal/controller/tournament_test.go` - Updated both pre-existing call sites' destructuring to 3-value; added `TestCollectTournamentDecisions_TransientTransportError_NeverPersistsBlocked` and `TestCollectTournamentDecisions_GenuineIntegrityFailures_StillFoldBlocked`
- `internal/controller/tournament_merge.go` - `driveTournamentPlanSeamVerifyReachable` now takes the reduce Task and returns a tri-state `planSeamVerifyDriveResult`; new `parkOrGiveUpTournamentPlanSeamVerifyDrive` helper; new `tournamentPlanSeamVerifyDriveBudget` (2m) constant; the `:211` call site parks on "pending" instead of always finalizing
- `internal/controller/tournament_merge_test.go` - `TestDriveTournamentPlanSeamVerifyReachable_UnvalidatedPlan_ParksThenDrivesOnRetry` and `TestDriveTournamentPlanSeamVerifyReachable_BudgetElapsed_FinalizesWithWarning`, plus a shared `newMergeTestPlanSeamVerifyFixtures` helper reaching `carryDone` via real completed Jobs (mirrors the pre-existing envtest spec's own construction technique)
- `api/v1alpha3/shared_types.go` - `ConditionTournamentPlanVerifyDrivePending`, `ReasonTournamentPlanVerifyDriveWaiting`, `ReasonTournamentPlanVerifyDriveMissed` constants (plain strings, no CRD regen)
- `test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml` - Corrected the TIMING NOTE's stale "no retry / forever" claim; A2/B2 are now documented as an optimization, not a correctness requirement

## Decisions Made

- **Two distinct failure classes at the panel-read boundary, not one.** `ErrPanelSeatsUnreadable` (new) and `ErrPanelSeatsIncomplete` (pre-existing) are CLUSTER-evidence classes that abort-and-retry; everything else (unparseable envelope, duplicated seat label, zero-seat read) stays a per-candidate fail-closed fold. Conflating the two would either make transient blips durable (the bug this plan fixes) or make a genuine integrity failure retryable forever (a fail-open regression) — kept structurally apart via `errors.Is` branching rather than a single boolean flag.
- **Tri-state drive result, not a boolean.** "done" (positively inapplicable or newly driven) and "gave-up" (budget exceeded) both let the caller finalize; only "pending" parks. Modeling this as a 3-value enum rather than `(bool ok, error)` made the call site's park-vs-finalize branch a single equality check and kept the "never wedge" invariant explicit at the type level.
- **No new CRD field for the drive's clock.** `meta.SetStatusCondition` only refreshes `LastTransitionTime` when `Status` actually changes — re-stamping the same `True` status on every subsequent "pending" reconcile preserves the original "first parked at" instant, which the budget check compares against with `time.Since`. This reuses the existing `Status.Conditions` list rather than adding a `FirstParkedAt *metav1.Time` field.
- **Budget fixed at 2 minutes**, chosen as "long enough for a directly-authored Plan's validation to land, short enough to never hold a finished round open indefinitely" — documented in the constant's own comment for future tuning.

## Deviations from Plan

None — plan executed exactly as written. Both tasks' `<action>` sections were followed verbatim (sentinel names, signature shapes, condition/reason names, call-site behavior). The plan's own interfaces section correctly anticipated the exact call sites, fixture idioms, and doc-comment content needed; no Rule 1-4 auto-fixes were required.

## Issues Encountered

None. Both TDD legs went RED (confirmed via `go vet`/`go build` compile failures — a legitimate RED for a signature-change TDD cycle, matching the plan's own precedent) then GREEN on the first implementation pass, with no debugging iterations needed. The live kind run surfaced zero new defects.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- **Phase 61 (tournament-selection-cost-gated-opt-in) is ready for re-verification.** This was the phase's last gap-closure plan; its own `<verification>` section explicitly required the full phase regression gate (lint + Layer A + `make test-int` in MAKE_EXIT form + CRD sync in both trees) before re-verification, and all four are green:
  - `make lint`: 0 issues
  - Full Layer A (`internal/controller`, `internal/dispatch/podjob`, `internal/budget`, `internal/subagent/common`, `pkg/dispatch`, `test/integration/envtest`, and the `heavy`-labeled controller envtest tier): all green, zero failures. The documented `project_boundary_push_test.go:685` load-race family (a parallel-load-dependent flake, per `deferred-items.md`) did not trigger in this run.
  - `make test-int` MAKE_EXIT=0, `grep -cE '^--- FAIL|^FAIL\s'` returns 0 across the full log — Layer A (56/56) + Layer A2 heavy (345/345 via label filter) + Layer B kind (37/37 Ginkgo specs including the FAN-05 tournament spec at both trigger legs, plus all plain go-test contract tests).
  - CRD sync confirmed in both trees for the 61-18/61-19-added fields (`tournamentPanelLandedUID`, `persistedPanelDecisions`, `persistedPanelUsage`, `tidepoolWinnerCarriedUID`): `charts/tide-crds/templates/task-crd.yaml` and `config/crd/bases/tideproject.k8s_tasks.yaml` both carry all four.
- **No live billable lap was run**, per the plan's own judgment call: every gap closed here is code-level and statically confirmed by unit tests plus the live (zero-spend, stub-image) FAN-05 kind spec, and both repairs land on code paths the 61-16 live billable lap already proved end-to-end at the mechanism level.
- The pre-existing Ginkgo spec `internal/controller/tournament_plan_verify_reachability_test.go` (the regression guard named in this plan's `files_modified`) passed UNMODIFIED — `git diff --stat` against it prints nothing.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-06*

## Self-Check: PASSED

All modified files confirmed present (backend.go, backend_test.go, tournament.go,
tournament_test.go, tournament_merge.go, tournament_merge_test.go, shared_types.go,
namespace.yaml fixture, this SUMMARY.md). All 5 commits confirmed in `git log`
(429f1b8b, 79d0f617, 013b4d31, e61746ca, f3e4088e).
