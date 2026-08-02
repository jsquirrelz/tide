---
phase: 59-generate-and-filter-at-planner-seams
plan: 06
subsystem: infra
tags: [go, kubernetes, controller-runtime, tidepool, budget, fanout]

# Dependency graph
requires:
  - phase: 59
    provides: "59-01 (reduceStrategyFilter enum + FanoutLevelOverrides.Phase/Milestone/Project CRD fields) and 59-05 (dispatchOneFilterVerifier's per-candidate K=1 verifier dispatch, stamped with the candidate sibling's own UID as task-uid label)"
provides:
  - "ensureTidepoolGroupReservation's existing total formula extended with a reduceIsFilter branch: a filter round reserves 2N estimate slots (N planner + N verifier) up front, folded per-sibling into the SAME estimates-map UID key the filter-verifier Job's own task-uid label uses"
  - "ResolveTidepoolRails extended from a task-only levelCfg special case to a switch covering task/phase/milestone/project, reading the 59-01-added FanoutLevelOverrides.Phase/Milestone/Project per-Project overrides through the unchanged spec-default -> helm-default -> compiled(5) fallback chain"
affects: [59-07 (round trigger + hosting — consumes both the extended reservation total and the phase/milestone/project maxShape resolution as its admission rails)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "A filter-verifier Job's budget draw is folded into its CANDIDATE sibling's own estimates-map entry (not a new UID key) — mirrors dispatchOneFilterVerifier's own choice (ParentObj: sibling) to stamp the verifier Job's task-uid label with the candidate's UID, so groupAlreadyReserved's per-UID summation stays exactly equal to total and a re-reconcile of an already-reserved filter round charges zero incremental"
    - "ResolveTidepoolRails stays the ONE level-generic entry point for maxShape resolution (task/phase/milestone/project) — no second per-level resolver, no new wrapper function; a level with no CRD Levels entry (e.g. \"plan\") falls through the existing project-wide/helm/compiled tiers unchanged"

key-files:
  created: []
  modified:
    - internal/controller/tidepool_rails.go
    - internal/controller/tidepool_rails_test.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/dispatch_helpers_test.go

key-decisions:
  - "The extra N verifier slots for a filter round are folded into each sibling's OWN estimates-map entry (siblingCents doubles under reduceIsFilter) rather than a new per-verifier UID key. This is not an arbitrary modeling choice — dispatchOneFilterVerifier (59-05) already stamps the filter-verifier Job's task-uid label with the candidate sibling's own UID (ParentObj: sibling), so there is no distinct verifier UID to reserve against. Doubling the sibling's own slot is the only construction that keeps groupAlreadyReserved (summed per-UID over the SAME estimates-map keys) exactly equal to total, which is what the re-reconcile-charges-zero-incremental acceptance criterion requires."
  - "No new function was added for the generate-filter maxShape resolver — ResolveTidepoolRails' existing level-generic signature (project, level string, helmDefaults) already accepts any level, so extending its internal levelCfg switch from a single task==\"task\" check to task/phase/milestone/project covers all four levels through the one resolver. 59-07's round trigger calls it directly with \"phase\"/\"milestone\"/\"project\"; \"plan\" (which the CRD's FanoutLevelOverrides deliberately has no separate entry for) falls through to the project-wide/helm/compiled tiers exactly as it did before this plan."

requirements-completed: [FAN-04]

# Metrics
duration: ~25min
completed: 2026-08-02
---

# Phase 59 Plan 06: Rails Extension for Generate-and-Filter Reservation + maxShape Summary

**Extended the Phase-56 `ensureTidepoolGroupReservation` total formula with a filter-strategy branch (2N up-front reservation, folded per-candidate into the existing incremental-charge accounting) and `ResolveTidepoolRails`' per-level ceiling lookup to cover phase/milestone/project alongside task — no second reservation call site, no new resolver function.**

## Performance

- **Duration:** ~25 min
- **Started:** 2026-08-02T02:50:00Z (approx, worktree checkout + plan/context read)
- **Completed:** 2026-08-02T03:12:00Z
- **Tasks:** 2
- **Files modified:** 4

## Accomplishments
- `ensureTidepoolGroupReservation` (tidepool_rails.go) now reserves 2N slots for a filter-strategy round (N sibling planner Jobs + N per-candidate filter-verifier Jobs), added via the same `total +=` idiom the existing `reduceIsJudge` branch uses — closes the "Known Gap" 59-05's SUMMARY explicitly flagged (budget reservation total under-counting N filter-verifier dispatches)
- The extra verifier slot is folded into each sibling's own `estimates` map entry (not a new UID key), matching `dispatchOneFilterVerifier`'s existing choice to stamp the filter-verifier Job's `task-uid` label with the candidate sibling's own UID — this is what keeps the D-13 incremental-charge subtraction exact (a re-reconcile of an already-reserved filter round adds zero)
- `ResolveTidepoolRails` (dispatch_helpers.go) extended from a `level == "task"` special case to a `switch` covering task/phase/milestone/project, reading the 59-01-added `FanoutLevelOverrides.Phase/Milestone/Project` CRD fields through the unchanged spec-default -> helm-default -> compiled(5) chain — `resolveTaskFanoutMaxShape`'s task-only call path is byte-unchanged
- No parallel reservation function, no second `HasHeadroom`/`ReserveGroup` call site, no new maxShape resolver function — both extensions land inside the existing single functions the plan named

## Task Commits

Each task was committed atomically:

1. **Task 1: Extend ensureTidepoolGroupReservation for the filter strategy** - `5934c22b` (feat)
2. **Task 2: maxShape resolution for phase/milestone/project + rails resolver** - `affe10d7` (feat)

## Files Created/Modified
- `internal/controller/tidepool_rails.go` - `reduceIsFilter` detection + `total`/`estimates` extension inside `ensureTidepoolGroupReservation`
- `internal/controller/tidepool_rails_test.go` - 4 new filter-strategy reservation tests (2N slots, zero-incremental re-reconcile, over-headroom block, quorum/judge-unaffected regression)
- `internal/controller/dispatch_helpers.go` - `ResolveTidepoolRails`' `levelCfg` lookup switched from a single task check to task/phase/milestone/project
- `internal/controller/dispatch_helpers_test.go` - 8 new/updated `TestResolveTidepoolRails` subtests covering per-level override precedence, fallback, and nil-safety for phase/milestone/project

## Decisions Made
- See `key-decisions` in frontmatter — the estimates-map folding choice and the no-new-function resolver choice are both load-bearing and documented above with rationale.

## Deviations from Plan

None — plan executed exactly as written. Both tasks matched their `<action>` text; no Rule 1-4 auto-fixes were needed. The existing stale test comment ("Levels.Task is task-only this phase, OQ-2") on the pre-existing `TestResolveTidepoolRails` "plan level" subtest was reworded for accuracy now that Levels covers four levels — a doc-only touch-up, not a behavior change (that subtest's assertion and outcome are unchanged).

## Issues Encountered

None. Both tasks compiled and passed on the first implementation attempt; no debugging cycles were needed.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- 59-07 (round trigger + hosting) can now call `ensureTidepoolGroupReservation` for a filter-strategy group and get the real 2N whole-round reservation, and can call `ResolveTidepoolRails(project, "phase"/"milestone"/"project", helmDefaults).MaxShape` for the round's ceiling — both rails-consuming call sites 59-07 needs are ready.
- The 59-05 SUMMARY's "Known Gaps" reservation under-count item is now closed.
- No blockers.

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*

## Self-Check: PASSED

- FOUND: internal/controller/tidepool_rails.go
- FOUND: internal/controller/tidepool_rails_test.go
- FOUND: internal/controller/dispatch_helpers.go
- FOUND: internal/controller/dispatch_helpers_test.go
- FOUND: .planning/phases/59-generate-and-filter-at-planner-seams/59-06-SUMMARY.md
- FOUND commit: `5934c22b` (Task 1)
- FOUND commit: `affe10d7` (Task 2)
- FOUND commit: `bb175cf0` (SUMMARY)
