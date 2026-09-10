---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 03
subsystem: infra
tags: [tidepool, fan-out, reduce, tournament, budget, k8s-jobs, verify-panel]

# Dependency graph
requires:
  - phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
    provides: TidepoolSpec/ReduceSpec fan-out+reduce primitive, ensureTidepoolGroupReservation's estimates-map formula
  - phase: 58-judge-panel-at-verify-seams
    provides: reduceGateDecisions/VerifyPanelSeat/ReadVerifierPanelOut K-seat panel machinery, reused UNMODIFIED
  - phase: 59-generate-and-filter-at-planner-seams
    provides: dispatchTidepoolFilter/filterCandidateScore/filterTidepoolIndex/routeFilterZeroClear/ensureRoundPromptWritten, reused UNMODIFIED
  - phase: 61-tournament-selection-cost-gated-opt-in (plan 01)
    provides: ReduceSpec.Strategy="tournament" enum value, TournamentRequest{N,Prompt} CRD schema
  - phase: 61-tournament-selection-cost-gated-opt-in (plan 02)
    provides: pkgdispatch.TournamentLevelDefault/ParseTournamentLevelDefaults chart config, PlannerReconcilerDeps.TournamentDefaults
provides:
  - "dispatchTournamentReduce: the tournament reduce orchestration (panel -> collect -> rank -> merge-seam park), reachable via dispatchTidepoolReduce's case reduceStrategyTournament"
  - "Whole-shape N*(1+K)+1 reservation: ensureTidepoolGroupReservation extended with K seat-slots per candidate + one merge-stage slot, gated on a new tournamentDefaults config parameter"
  - "dispatchTournamentPanel: N*K panel dispatch as ONE whole-shape atomic admission, zero head-to-head Jobs, owned by the reduce Task"
  - "rankTournamentCandidates/collectTournamentDecisions: the D-03 deterministic rank chain and fail-closed per-candidate K-seat verdict fold"
  - "The Phase 59-14 round prompt-staging gate (isRoundSeedTask/WriteRoundPrompt) generalized to recognize the tournament strategy and the tournament/ PromptPath prefix"
  - "TaskReconcilerDeps.TournamentDefaults (new field + main.go wiring) — the tournament chart config is now resolvable from the Task-dispatch tier, not just the planner tier"
affects: [61-04, 61-05, 61-06, 61-07, 61-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Compose, don't reinvent: rankTournamentCandidates/collectTournamentDecisions/dispatchTournamentPanel are pure compositions of Phase 58/59's existing primitives (reduceGateDecisions, filterCandidateScore, filterTidepoolIndex, readVerifierPanelEnvelopes/ReadVerifierPanelOut) — zero new judging/read mechanism"
    - "K-seat panel read-back reuses task_controller.go's EXISTING readVerifierPanelEnvelopes(ctx, reader, projectUID, taskUID, expectedSeats) called with the CANDIDATE's own UID as taskUID — no new podjob interface, no new reader; production readers (*podjob.PodStatusEnvelopeReader) already implement it from Phase 58"
    - "Reservation K-threading mirrors the house (project, level, chartDefaults) convention (ResolveTidepoolRails) rather than a broad Deps handle on a free function"
    - "Whole-shape atomic admission counts in-flight verifier Jobs by OWNERSHIP (OwnerReferences UID match), not by a single shared name prefix — generalizes panelAdmissionInFlight's single-Task assumption to a round spanning N distinct candidate UIDs"

key-files:
  created:
    - internal/controller/tournament.go
    - internal/controller/tournament_test.go
  modified:
    - internal/controller/task_controller.go
    - internal/controller/tidepool.go
    - internal/controller/tidepool_rails.go
    - internal/controller/tidepool_rails_test.go
    - internal/controller/tidepool_filter_test.go
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go
    - cmd/tide-reporter/main.go
    - cmd/manager/main.go

key-decisions:
  - "K-seat panel verdict read-back reuses readVerifierPanelEnvelopes/ReadVerifierPanelOut (Phase 58, UNMODIFIED) called with the candidate's own UID as taskUID, rather than adding a new podjob interface method — the plan's declared file scope excludes podjob/backend.go, and this composition already satisfies the read contract (task-uid + owner.LabelVerifySeat grouping) with zero production changes outside internal/controller"
  - "Added TaskReconcilerDeps.TournamentDefaults + cmd/manager/main.go wiring (outside the plan's declared file list) — 61-02 wired TournamentDefaults only onto PlannerReconcilerDeps, but dispatchTournamentReduce/dispatchTournamentPanel/ensureTidepoolGroupReservation all execute as TaskReconciler methods and need K at Task-dispatch time (61-CONTEXT D-02: K is never carried on the CRD). Without this, the TaskReconciler could never resolve K and every tournament reservation/panel would silently fall back to K=1."
  - "Production code for Tasks 1-3 landed together in the first commit (dispatchTournamentReduce's own orchestration calls dispatchTournamentPanel/collectTournamentDecisions/rankTournamentCandidates directly, and the plan's own Task 1 action text forward-references both as dependencies) — each task's own commit instead closes that task's declared test/verification surface"
  - "Reused routeFilterZeroClear (tidepool.go) UNMODIFIED for the tournament zero-clear path, per the plan's explicit instruction — this surfaced (but did NOT fix, see Known Gaps below) a latent strategy-hardcoding issue in the downstream triggerFilterRegeneration helper it can call"

requirements-completed: [FAN-05]

# Metrics
duration: ~18min (commit span; longer including upfront context-gathering across 61-RESEARCH.md/61-PATTERNS.md and ~15 source files read in full before any edit)
completed: 2026-08-04
---

# Phase 61 Plan 03: Tournament Reduce Core Summary

**Tournament reduce orchestration (N*K panel dispatch, deterministic rank/tie-break, whole-shape N*(1+K)+1 reservation) parked at the 61-04 merge seam, plus the generalized round prompt-staging gate that closes the "candidate dispatches to a missing prompt" blocker.**

## Performance

- **Duration:** ~18 min (commit span)
- **Started:** 2026-08-04T14:41:55-04:00 (first task commit)
- **Completed:** 2026-08-04T14:59:43-04:00 (last task commit)
- **Tasks:** 4 completed
- **Files modified:** 11 (2 created, 9 modified)

## Accomplishments

- `dispatchTidepoolReduce` now delegates `case reduceStrategyTournament` to the new `internal/controller/tournament.go` — a full orchestration (panel dispatch → K-seat verdict fold → deterministic rank → merge-seam park) that never falsely reports Succeeded before 61-04's real merge stage exists.
- `ensureTidepoolGroupReservation` (tidepool_rails.go) now expresses the exact `N*(1+K)+1` formula: K reservation slots per non-Failed candidate plus one merge-stage slot on the reduce's own UID — a ~15-line extension of the existing estimates-map loop, the incremental/`groupAlreadyReserved` subtraction untouched (Pitfall 4).
- `dispatchTournamentPanel` dispatches every Succeeded candidate's K-seat panel as ONE whole-`N*K` atomic admission — a tight concurrency cap defers the ENTIRE round, never a partial panel — zero Jobs ever compare two candidates (composes `dispatchOneFilterVerifier`'s candidate-scoping with `dispatchVerifyPanel`'s per-seat loop, both Phase 58/59, cited in the doc comments).
- `rankTournamentCandidates` generalizes `pickFilterWinner`'s single-winner selection into a ranked list (`clearers[0]`=winner, `clearers[1:]`=graft material) down the exact D-03 key chain: severity-weighted score → fewer blockers → fewer findings → lowest `LabelTidepoolIndex` — proven with a name-vs-index tiebreak test that would fail under the WRONG (lexicographic) precedent.
- `collectTournamentDecisions` folds each candidate's K seats via `reduceGateDecisions` (Phase 58, unmodified), fail-closed to `VerdictBlocked` on any read error/zero-seat/unparseable case (Pitfall 6) — reusing `readVerifierPanelEnvelopes`/`ReadVerifierPanelOut` (Phase 58, unmodified) called with the candidate's own UID, rather than adding new podjob plumbing.
- A zero-floor-clearing round routes through the EXISTING `routeFilterZeroClear` (tidepool.go, reused unmodified) — proven via the phase seam's `onExhaustion` terminal, never a false Succeeded, never invoking the 61-04 merge stub.
- The Phase 59-14 round prompt-staging gate is generalized end-to-end: `isRoundSeedTask` (renamed from `isGenerateFilterRoundTask`) recognizes BOTH `filter`+`generate-filter/` and `tournament`+`tournament/`; `WriteRoundPrompt` (internal/reporter) stages for either a round seed (`Tidepool.Rung != ""`) OR a lone `Spec.Rung`-only merge member (no `Tidepool` block at all — 61-04's synthetic tidepool member); the CLI's no-op message names both prefixes.

## Task Commits

1. **Task 1: Reduce entry, orchestration skeleton (parks at merge seam), and whole-shape reservation** - `3deba37b` (feat) — includes the production code for Tasks 2 and 3 (see Deviations)
2. **Task 2: Deterministic rank/tie-break + fail-closed verdict collection + zero-clear routing** - `f63f4b89` (test) — closes Task 2's own declared test/verification surface
3. **Task 3: Per-candidate K-seat panel dispatch (whole-N*K atomic admission)** - `4efacbe4` (test) — closes Task 3's own declared test/verification surface
4. **Task 4: Generalize the round prompt-staging gate to cover the tournament strategy** - `d0241478` (feat)

_Note: no separate plan-metadata commit in worktree mode — the orchestrator handles shared-file commits after merge._

## Files Created/Modified

- `internal/controller/tournament.go` - NEW: `dispatchTournamentReduce`, `ensureTournamentMerge` (61-04 stub), `resolveTournamentPanelSeats`, `tournamentPanelReduceConfig`, `parkTournamentReducePending`, `blockerCount`, `rankTournamentCandidates`, `collectTournamentDecisions`, `dispatchTournamentPanel`, `tournamentPanelAdmissionInFlight`, `dispatchOneTournamentPanelSeat`, `buildTournamentVerifierEnvelopeIn`
- `internal/controller/tournament_test.go` - NEW: `TestRankTournamentCandidates`, `TestCollectTournamentDecisions_FailClosed`, `TestTournamentZeroClearRouting`, `TestDispatchTournamentPanel_CreatesNTimesKReadOnlyVerifierJobs`, `TestDispatchTournamentPanel_TightCap_WholeShapeAtomicAdmission` + tournament-scoped test fixtures
- `internal/controller/task_controller.go` - `reduceStrategyTournament` const; `TaskReconcilerDeps.TournamentDefaults` field; `tournamentPromptPathPrefix` const; `isGenerateFilterRoundTask` generalized into `isRoundSeedTask`; `ensureTidepoolGroupReservation` call site threads `r.Deps.TournamentDefaults`
- `internal/controller/tidepool.go` - `dispatchTidepoolReduce` switch gains `case reduceStrategyTournament`
- `internal/controller/tidepool_rails.go` - `ensureTidepoolGroupReservation` extended with `reduceIsTournament`/`resolvedK` and the K-seat-slots-per-candidate + merge-slot estimates; new `tournamentDefaults` trailing parameter
- `internal/controller/tidepool_rails_test.go` - all 16 `ensureTidepoolGroupReservation` call sites updated with the new trailing `nil` parameter
- `internal/controller/tidepool_filter_test.go` - one stale comment fixed (referenced the renamed `isGenerateFilterRoundTask`)
- `internal/reporter/materialize.go` - `tournamentPromptPathPrefix` const (package-local mirror); `isRoundPromptPath` helper; `WriteRoundPrompt`'s gate generalized to accept either round prefix AND either rung field (`Tidepool.Rung` or `Spec.Rung`)
- `internal/reporter/materialize_test.go` - NEW `TestWriteRoundPrompt` (tournament round seed, lone merge-member Task, non-round no-op, nil-writer no-op)
- `cmd/tide-reporter/main.go` - `--write-round-prompt` no-op log message now names both prefixes
- `cmd/manager/main.go` - `TaskReconcilerDeps.TournamentDefaults: tournamentLevelDefaults` wired (deviation, see below)

## Decisions Made

- **K-seat read-back composes existing plumbing, not new plumbing.** `readVerifierPanelEnvelopes`/`ReadVerifierPanelOut` (Phase 58, `task_controller.go`/`podjob/backend.go`, both UNMODIFIED) already read K seats for a given `taskUID` grouped by `owner.LabelVerifySeat` — calling it with the CANDIDATE's own UID (since `dispatchTournamentPanel` stamps every seat Job with `task-uid=candidateUID`) satisfies "K seats for candidate X" with zero new interface methods. This keeps the plan's declared file scope intact (no `podjob/backend.go` edit) while reusing a battle-tested read path.
- **TaskReconcilerDeps needed its own TournamentDefaults field.** 61-02 wired `TournamentDefaults` only onto `PlannerReconcilerDeps` (its own SUMMARY explicitly states "planner-tier-only — no TaskReconcilerDeps twin"), reasoning by analogy to `GenerateFilterDefaults` (which genuinely has no Task-tier consumer, since K=1 needs no config lookup). Tournament breaks that analogy: K is a real per-level config value the `TaskReconciler` itself must resolve (61-CONTEXT D-02 forbids storing K on the CRD). Added the field to `TaskReconcilerDeps` + wired it in `cmd/manager/main.go` — both outside the plan's declared file list but required for the reservation formula and panel-seat resolution to work at all.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Added `TaskReconcilerDeps.TournamentDefaults` + `cmd/manager/main.go` wiring**
- **Found during:** Task 1 (reservation K-threading)
- **Issue:** The plan's own interfaces section says "`Deps.TournamentDefaults`" generically, but the ONLY place 61-02 actually wired it was `PlannerReconcilerDeps` (confirmed via `grep -n TournamentDefaults cmd/manager/main.go internal/controller/task_controller.go` — zero hits on `TaskReconcilerDeps`/`main.go`'s Task construction site before this fix). `dispatchTournamentReduce`, `dispatchTournamentPanel`, and `ensureTidepoolGroupReservation`'s new K-resolution all execute as `TaskReconciler` methods/free functions called from `TaskReconciler`, which only has `TaskReconcilerDeps` — without this field, K could never resolve above the K=1 defensive fallback, silently degrading every tournament round to a K=1 panel regardless of chart config.
- **Fix:** Added `TaskReconcilerDeps.TournamentDefaults map[string]pkgdispatch.TournamentLevelDefault` (task_controller.go) and wired `TournamentDefaults: tournamentLevelDefaults` onto the `TaskReconciler`'s `Deps` construction in `cmd/manager/main.go`, mirroring the existing `VerifyDefaults`/`FanoutDefaults` dual-wiring precedent (both already exist on BOTH Deps structs from earlier phases).
- **Files modified:** `internal/controller/task_controller.go`, `cmd/manager/main.go`
- **Verification:** `go build ./cmd/manager/... ./internal/controller/...` exits 0; `ensureTidepoolGroupReservation`'s K-threading test coverage (`TestEnsureTidepoolGroupReservation*`, still green) exercises the new parameter path (passed `nil` for non-tournament fixtures, matching the "nil is safe" doc comment).
- **Committed in:** `3deba37b` (Task 1 commit)

**2. [Rule 1 - Bug, wording only] Reworded a `tournament.go` comment that literally matched the plan's `HasHeadroom|ReserveGroup` acceptance grep**
- **Found during:** Task 3, self-review before commit
- **Issue:** A doc comment explaining "no HasHeadroom/ReserveGroup call here" inadvertently made `grep -c 'HasHeadroom\|ReserveGroup' internal/controller/tournament.go` return 1 instead of the plan's required 0 — a false-positive on the acceptance criterion's literal grep, not an actual reservation-store call.
- **Fix:** Reworded the comment to describe the same fact ("this function makes no reservation-store call of its own") without using either literal token.
- **Files modified:** `internal/controller/tournament.go`
- **Verification:** `grep -c 'HasHeadroom\|ReserveGroup' internal/controller/tournament.go` now returns `0`.
- **Committed in:** `4efacbe4` (Task 3 commit)

---

**Total deviations:** 2 auto-fixed (1 Rule 2 missing-critical, 1 Rule 1 cosmetic/acceptance-grep)
**Impact on plan:** Deviation 1 was necessary for the reservation formula and panel dispatch to function correctly at all (a silent K=1 degrade would have been a real correctness gap, not just a cosmetic one). Deviation 2 is a wording-only fix with no logic change. No scope creep beyond what both required.

## Known Gaps (documented, not fixed — out of this plan's declared scope)

- **`triggerFilterRegeneration` (tidepool.go) hardcodes `Strategy: reduceStrategyFilter` and the `generate-filter/` PromptPath prefix on its regen seed, regardless of the ORIGINAL round's strategy.** This plan reuses `routeFilterZeroClear` UNMODIFIED for tournament's zero-clear path per the plan's own explicit instruction ("reuse whatever `dispatchTidepoolFilter`'s zero-clear path calls"). For a level whose `ResolveLoopPolicy` allows a regeneration lap (the plan seam's `maxIterations:1`), a tournament round's zero-clear would currently spawn a FILTER regen round instead of a fresh TOURNAMENT round — a latent correctness bug in the reused helper, not something this plan's own new code introduces. `TestTournamentZeroClearRouting` deliberately exercises the PHASE seam (`maxIterations:0`, immediate exhaustion) to prove the zero-clear handoff itself is correct without depending on the buggy regen path. Flagging explicitly for 61-05 (trigger surface) or a gap-closure plan to fix by reading `task.Spec.Tidepool.Reduce.Strategy` inside `triggerFilterRegeneration` rather than hardcoding it.
- **`checkTidepoolReduceReadiness`'s `groupFailed` branch (tidepool.go) does not special-case `reduceStrategyTournament`** the way it does for `reduceStrategyFilter` (routing a hard-failed — 0/N succeeded — round through `exhaustFilterHardFail` to escalate the seam). A hard-failed tournament round currently falls through to the bare `failTidepoolGroup` (patches only the reduce CR, leaves the seam parked forever) — the SAME gap Phase 59's own "Root cause #2" fixed for filter in plan 59-13, not yet mirrored for tournament. Not in this plan's declared `must_haves`; flagging for a follow-on plan.

## Known Stubs

- **`ensureTournamentMerge` (tournament.go) is an intentional plan-declared stub.** It parks the reduce CR Pending (never Succeeded) with a message naming "61-04 fills the merge stage" — the plan's own instruction: "Plan 61-04 DELETES this stub method definition when it lands the real one in tournament_merge.go." A live tournament round cannot reach a terminal Succeeded state until 61-04 lands; this is the plan's designed handoff point, not an oversight.

## Issues Encountered

- envtest binaries (`make setup-envtest`, K8s 1.36) were not pre-provisioned in this worktree; ran it inline. `KUBEBUILDER_ASSETS` must be an ABSOLUTE path — `go test` executes the compiled test binary with its cwd set to the package source directory, so a relative `KUBEBUILDER_ASSETS` computed at the repo root silently resolves wrong from inside `internal/controller/` (a Go tooling gotcha, not a code defect). Used an absolute path for all envtest runs once diagnosed.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `dispatchTournamentReduce` is green through ranking and parks cleanly at the merge seam — plan 61-04 can implement `ensureTournamentMerge`/`tournament_merge.go` (deleting this plan's stub) without touching anything else in `tournament.go`.
- The whole-shape `N*(1+K)+1` reservation and the `N*K` panel dispatch are both live and tested; 61-04's merge Job slot (already reserved via `reduceIsTournament`'s merge-stage estimate) is ready for a real dispatch to consume.
- The round prompt-staging gate is generalized for BOTH a round seed AND a lone `Spec.Rung`-only merge member — 61-04 can dispatch its synthetic tidepool member with a `tournament/<round>/merge/prompt.md` PromptPath and it will stage correctly with zero further reporter/gate changes.
- Two known gaps (regen-strategy hardcoding, tournament hard-fail seam escalation) are documented above for 61-05 or a gap-closure plan — neither blocks 61-04's merge-stage work, since both are edge cases outside the zero-clear/ranking path this plan proved.
- `go build`/`go vet` clean across `internal/controller`, `internal/reporter`, `cmd/tide-reporter`, `cmd/manager`; the full `internal/controller` Ginkgo+Go suite (342+ specs) and `internal/reporter`/`cmd/tide-reporter` suites are green — no regressions from the discriminator rename or the reservation signature change.
- `make test-int` (kind cluster) was NOT run — the plan's own `<verification>` block frames it as a wave-level check ("after the wave"), and no kind cluster was provisioned in this worktree; deferred to the orchestrator's phase/wave-level verification pass.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-04*

## Self-Check: PASSED

All declared key-files (`internal/controller/tournament.go`,
`internal/controller/tournament_test.go`, `internal/reporter/materialize_test.go`)
confirmed present on disk; all 4 task commit hashes (`3deba37b`, `f63f4b89`,
`4efacbe4`, `d0241478`) confirmed present in `git log --oneline --all`.
