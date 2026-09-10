---
phase: 59-generate-and-filter-at-planner-seams
plan: 05
subsystem: dispatch
tags: [go, kubernetes, controller-runtime, tidepool, verifier, generate-and-filter]

# Dependency graph
requires:
  - phase: 59
    provides: "59-01 (filter reduce strategy enum + GenerateFilter request field on TaskSpec/ReduceSpec) and 59-03 (BuildOptions.FilterCandidateUID → TIDE_FILTER_CANDIDATE_UID, filter_evidence.py pod-side substitution, system_filter.tmpl)"
provides:
  - "reduceStrategyFilter='filter' case in dispatchTidepoolReduce dispatching N K=1 ReadOnly filter-verifier Jobs, one per succeeded sibling, zero judge Job"
  - "pickFilterWinner — deterministic severity-weighted pick (blocker weight >> other-findings count) with LabelTidepoolIndex tiebreak"
  - "handleTidepoolFilterCompletion — folds N landed per-candidate verdicts into one stamped winner (or a distinguishable zero-clear), settling budget/metrics exactly once via the existing TidepoolWinnerSettledUID marker"
affects: [59-07 (round trigger + hosting — will supply the real seam spec text this plan placeholders), 59-08 (loop routing — will replace this plan's zero-clear placeholder terminal), 59-10 (salvage/prune)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Per-candidate K=1 verifier dispatch keyed on the CANDIDATE's own UID (task-uid label + envelope path), not the reduce CR's UID — mirrors dispatchLevelVerifier's shape but fans out per sibling instead of per level"
    - "EnvelopeSeatSuffix repurposed (Phase 58 K-panel field) to keep a filter-verifier's own out.json out of its candidate's real-product envelope directory"
    - "Envelope Role='verifier'/Level='system'/Verify=nil for a pure-judgment dispatch — the tide-langgraph-verifier image's env.level=='system' branch is the ONLY path that writes a verdict with no gate command (mirrors RenderShadowFloorPrompt's documented contract)"
    - "Filter-verifier Jobs owned by the reduce CR (not the candidate sibling) so the existing Owns(&batchv1.Job{}) watch re-enqueues the reduce, driving re-derivation of readiness every reconcile — no cached dispatch counter"

key-files:
  created:
    - internal/controller/tidepool_filter_test.go
  modified:
    - internal/controller/tidepool.go
    - internal/controller/task_controller.go

key-decisions:
  - "Task 2 (dispatch) and Task 3 (completion) landed in one combined commit, not two — dispatchTidepoolFilter's happy path calls handleTidepoolFilterCompletion directly once every candidate lands, so they are not independently compilable; the plan's own Task 2 action text already anticipated this coupling ('the completion handler in Task 3 detects that')"
  - "No fresh per-candidate budget reservation at filter-verifier dispatch time — mirrors dispatchTidepoolJudge's identical posture; RESEARCH.md Pattern 2 explicitly names ensureTidepoolGroupReservation (tidepool_rails.go, out of this plan's file scope) as the single intended reservation site to extend, not a second call site here"
  - "Zero-floor-clearers reuses failTidepoolGroup's below-minSuccess Failed shape as an explicitly-commented 59-08 handoff placeholder, rather than inventing new terminal vocabulary this plan doesn't own"
  - "SeamSpec (the 'what was this candidate asked to produce' template field) is a deterministic placeholder naming the round/rung/candidate — the real seam spec text is 59-07's (round trigger + hosting) responsibility to thread through"

requirements-completed: [FAN-04]

# Metrics
duration: ~50min
completed: 2026-08-02
---

# Phase 59 Plan 05: Filter-Then-Pick Reduce Mechanics Summary

**A `filter` tidepool reduce strategy that dispatches N independent K=1 ReadOnly filter-verifier Jobs (one per candidate, zero judge spend), folds their landed verdicts through a deterministic severity-weighted `pickFilterWinner`, and carries the winner through the existing quorum/judge winner-integration tail.**

## Performance

- **Duration:** ~50 min
- **Started:** 2026-08-02T01:58:00Z
- **Completed:** 2026-08-02T02:53:43Z
- **Tasks:** 3 (Task 2+3 committed together — see Decisions)
- **Files modified:** 3 (1 created, 2 modified)

## Accomplishments
- `pickFilterWinner` (tidepool.go): pure, total, explainable selector — floor-clear (BLOCKED excluded), severity-weighted minimum score (`filterCandidateScore`: blocker weight 1000 vs. other-finding weight 1, extending `severityScore`'s family), tie-break on the lowest `LabelTidepoolIndex` (never `sibling.Name`)
- `dispatchTidepoolFilter` + `dispatchOneFilterVerifier` (task_controller.go): per-succeeded-sibling K=1 ReadOnly verifier dispatch, capped by the existing `verifierInFlightCount`/`defaultVerifierConcurrencyCap` chokepoint (D-16), idempotent (`AlreadyExists`-as-success), zero judge Job ever created
- `buildFilterVerifierEnvelopeIn` renders `system_filter.tmpl` via `LoadPromptTemplate("filter","system")` with `Role="verifier"`, `Level="system"`, `Verify=nil` — the pure-judgment shape the verifier image's `env.level=="system"` branch requires to emit a verdict with no gate command
- `handleTidepoolFilterCompletion` + `collectFilterDecisions`: reads every landed candidate's verdict via the same role-aware `readVerifierEnvelope` seam every other verifier consumes, re-derives through `ClassifyVerdict` (fail-closed BLOCKED on unreadable/unparseable), picks the winner, stamps `LabelTidepoolWinner`, carries through the unchanged `ensureRungWinnerCarried` tail, and settles budget/metrics exactly once via the existing `TidepoolWinnerSettledUID` marker

## Task Commits

Each task was committed atomically (Task 2 and Task 3 combined — see Decisions Made):

1. **Task 1: pickFilterWinner — deterministic severity-weighted selection** - `5162216e` (feat)
2. **Task 2+3: filter reduce dispatch + N-verdict completion fold** - `f6a7afc6` (feat)

## Files Created/Modified
- `internal/controller/tidepool.go` - `pickFilterWinner`/`filterCandidateScore`/`filterTidepoolIndex` + the `case reduceStrategyFilter:` switch arm in `dispatchTidepoolReduce`
- `internal/controller/task_controller.go` - `reduceStrategyFilter` const, `dispatchTidepoolFilter`, `dispatchOneFilterVerifier`, `buildFilterVerifierEnvelopeIn` + `filterVerifierRenderData`, `parkTidepoolFilterPending`, `collectFilterDecisions`, `handleTidepoolFilterCompletion`
- `internal/controller/tidepool_filter_test.go` (new) - 12 tests across pure-function (`pickFilterWinner`), fake-client dispatch (`dispatchTidepoolReduce`'s filter case, concurrency cap), and fake-client completion (`handleTidepoolFilterCompletion`) coverage

## Decisions Made
- **Task 2+3 committed together.** `dispatchTidepoolFilter`'s own happy path calls `handleTidepoolFilterCompletion` directly once every candidate's Job lands terminal — the two functions are not independently compilable or independently testable as separate commits without an artificial stub. The plan's own Task 2 action text already named this coupling explicitly ("the completion handler in Task 3 detects that"). Verified: I split `tidepool.go`'s diff at the hunk level and confirmed via `git stash --keep-index` that Task 1's `pickFilterWinner` commit compiles and its tests pass in isolation (before Task 2/3 code exists); Task 2/3 genuinely cannot be split the same way.
- **No fresh reservation at filter-verifier dispatch time.** Mirrors `dispatchTidepoolJudge`'s existing posture exactly. RESEARCH.md Pattern 2 explicitly names `ensureTidepoolGroupReservation` (tidepool_rails.go) as the one reservation call site a future plan should extend to include N filter-verifier dispatches in its total — `tidepool_rails.go` is outside this plan's declared file scope (`internal/controller/tidepool.go`, `task_controller.go`, `tidepool_filter_test.go`), so I documented the gap at the call site rather than expanding scope.
- **Filter-verifier Job naming/labels use `Level="filter"`** (a job-naming-only value, distinct from the *envelope's* `Level="system"`) so a filter-verifier Job's deterministic name/labels can never collide with an ordinary task/level-verify Job dispatched for the same candidate UID.
- **`EnvelopeSeatSuffix="-filter"`** (the Phase 58 K-panel field) keeps each filter-verifier's own `in.json`/`out.json` out of `/workspace/envelopes/<sibling-uid>/` — the candidate's real product directory that `FilterCandidateUID`'s pod-side evidence read (`filter_evidence.py`, 59-03) targets. Without this the verifier's own envelope-writer init container would silently clobber the candidate's product.
- **`SeamSpec` is a deterministic placeholder** naming the round/rung/candidate (`fmt.Sprintf("generate-and-filter round %q for the %q rung seam (candidate %s)", ...)`) rather than the round's real authored spec text — 59-07 (round trigger + hosting) owns threading the actual seam prompt/goal through to this dispatch; 59-03's own SUMMARY explicitly deferred this exact decision to this plan, and this plan defers the *content* one step further to 59-07 since the round-hosting mechanism doesn't exist yet.

## Deviations from Plan

None beyond the Task 2+3 commit-grouping decision documented above (not a Rule 1-4 deviation — no code behavior differs from the plan's action text, only commit granularity).

## Known Gaps (forward-referenced, not fixed here)

- **Budget reservation total under-counts N filter-verifier dispatches.** `ensureTidepoolGroupReservation` (tidepool_rails.go, Phase 56) currently reserves `N*reserveEstimateCents [+ reserveEstimateCents if judge]` — it does not yet add a term for N filter-verifier Jobs. These are real billable K=1 Jobs; their actual spend is rolled up correctly via `budget.RollUpUsage` in `handleTidepoolFilterCompletion`, but the round's *up-front reservation* under-estimates real cost until a follow-up plan extends `ensureTidepoolGroupReservation`'s total computation (RESEARCH.md Pattern 2's own explicit "how to avoid" guidance). Not a correctness bug (spend is never lost or double-counted), but a headroom-accuracy gap.
- **`SeamSpec`/round-hosting is a placeholder** until 59-07 lands (see Decisions Made).

## Issues Encountered

- The N=3 concurrency test initially expected all 3 filter-verifier Jobs to dispatch in a single reconcile pass; `defaultVerifierConcurrencyCap=2` makes this structurally impossible in one pass (by design, D-16). Fixed by restructuring the test into two reconcile passes with an intermediate `markJobComplete` step, matching how the real controller progressively dispatches across reconciles — not a product bug, a test-design correction.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `reduceStrategyFilter`'s mechanics (dispatch, pick, completion, settlement) are complete and unit-tested; 59-07 can now build the round TRIGGER + hosting layer that materializes a tidepool with `Reduce.Strategy="filter"` and N Rung-carrying siblings, confident the reduce side already works.
- 59-08 (loop routing) has a clearly-marked handoff point: `handleTidepoolFilterCompletion`'s zero-winner branch is commented explicitly as the placeholder to replace with real re-generation-lap routing.
- A follow-up should extend `ensureTidepoolGroupReservation`'s total (tidepool_rails.go) to include N filter-verifier dispatches — tracked above under Known Gaps, not a blocker for 59-07/59-08.
- No blockers.

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*

## Self-Check: PASSED

- FOUND: internal/controller/tidepool.go
- FOUND: internal/controller/task_controller.go
- FOUND: internal/controller/tidepool_filter_test.go
- FOUND: .planning/phases/59-generate-and-filter-at-planner-seams/59-05-SUMMARY.md
- FOUND commit: `5162216e` (Task 1)
- FOUND commit: `f6a7afc6` (Task 2+3)
- FOUND commit: `d2c10020` (SUMMARY)
