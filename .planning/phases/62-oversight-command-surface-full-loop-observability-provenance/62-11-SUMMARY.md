---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 11
subsystem: api
tags: [budget, oversight, dashboard, go, controller-runtime]

# Dependency graph
requires:
  - phase: 62-01
    provides: "ConditionRescopeHold, ConditionBudgetExhausted, LevelPhaseCulled, {Milestone,Phase}Spec.Budget *BudgetEnvelope"
  - phase: 62-07
    provides: "SubtreeSettledCents, SubtreeReservedFromJobs, DescendantTaskUIDs (internal/budget/subtree.go)"
provides:
  - "budget.SpendIndex / budget.SubtreeSpendIndex — one-pass per-node settled+reserved spend for a whole namespace"
  - "cmd/dashboard/api childRef.BlockingConditions + childRef.Envelope on the existing project-detail GET payload"
affects: [62-12]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Single index built once per request, queried per node in O(1) — the WR-10 hoisted-list idiom applied to a new derivation"
    - "Job-filter predicate factored into one shared unexported helper (eligibleReservedJob) so two derivation paths cannot drift"

key-files:
  created: []
  modified:
    - internal/budget/subtree.go
    - internal/budget/subtree_test.go
    - cmd/dashboard/api/projects.go
    - cmd/dashboard/api/projects_test.go

key-decisions:
  - "D-62-11a: one SubtreeSpendIndex built per request, not one derivation per node"
  - "D-62-11b: node-level condition whitelist is RescopeHold + BudgetExhausted only"
  - "D-62-11c: absent envelope means an absent JSON key, never a zeroed {0,0,0} object"

patterns-established:
  - "Shared Job-eligibility predicate (eligibleReservedJob) — any future reserved-cost derivation must call it rather than re-deriving the Active/system-level/malformed-label filter"

requirements-completed: [OVR-01, OVR-02, OVR-03]

# Metrics
duration: ~25min
completed: 2026-08-07
---

# Phase 62 Plan 11: Server-Side Oversight Data Summary

**`budget.SubtreeSpendIndex` batches per-node spend derivation into one bounded List set, and the dashboard's project-detail payload now carries node-scoped blocking conditions + budget-envelope figures on Milestone/Phase/Plan children — additively, with zero new routes.**

## Performance

- **Duration:** ~25 min
- **Tasks:** 2 completed
- **Files modified:** 4 (2 production, 2 test)

## Accomplishments
- `internal/budget.SubtreeSpendIndex` answers settled+reserved cents for every Milestone/Phase/Plan/Task in a namespace from one bounded batch of Lists (Phases, Plans, Tasks, reserved-cost Jobs), proven equivalent to the existing per-node `SubtreeSettledCents`/`SubtreeReservedFromJobs` functions for the same fixture
- `cmd/dashboard/api/projects.go`'s `childRef` gained `blockingConditions` (whitelisted to `RescopeHold`/`BudgetExhausted`, Milestone/Phase/Plan) and `envelope` (Milestone/Phase only, derived from the new index) — both `omitempty`, both absent when unset
- `cmd/dashboard/router_test.go` (the DASH-05 GET-only executable invariant) is byte-unchanged — verified via `git diff`

## Task Commits

Each task was committed atomically:

1. **Task 1: SubtreeSpendIndex — one-pass per-node spend for a whole namespace** - `72d9147b` (feat)
2. **Task 1 gofmt fixup** - `17d49524` (style) — comment-alignment whitespace caught by `golangci-lint`'s gofmt check after the task commit
3. **Task 2: Extend the project detail payload with node conditions and envelope figures** - `202984ab` (feat)

_No plan-metadata commit issued by this agent — worktree mode; the orchestrator handles STATE.md/ROADMAP.md after merge._

## Files Created/Modified
- `internal/budget/subtree.go` - Adds `SpendIndex` interface + `SubtreeSpendIndex` constructor; factors `eligibleReservedJob` out of `SubtreeReservedFromJobs` as the single shared Job-eligibility predicate
- `internal/budget/subtree_test.go` - Equivalence test (index vs per-node functions), Milestone-sums-Phases / Phase-sums-Plan-Tasks tests, orphan-Plan attribution test, unknown-name-returns-zeros test, List-error-propagates test
- `cmd/dashboard/api/projects.go` - Adds `envelopeSummary` type; `childRef` gains `BlockingConditions`/`Envelope`; `buildDetail` builds one `budget.SubtreeSpendIndex` per request and populates both new fields for Milestone/Phase/Plan children via the new `nodeBlockingConditions` helper
- `cmd/dashboard/api/projects_test.go` - Whitelist-include/exclude/false-status tests, envelope-set/unset/Plan-never-carries tests, no-oversight-state byte-identity test, no-refund-key test; `newHandler`'s fake-client scheme gained `clientgoscheme.AddToScheme` (batchv1 registration, required by `SubtreeSpendIndex`'s Job List)

## Decisions Made
- Followed the plan's D-62-11a/b/c decisions as specified: one index per request; whitelist limited to RescopeHold+BudgetExhausted; absent envelope is an absent key.
- Reworded one doc comment in `projects.go` to avoid a literal second occurrence of the string "SubtreeSpendIndex" — the plan's own acceptance criterion (`grep -c 'SubtreeSpendIndex' cmd/dashboard/api/projects.go` returns 1) required the identifier to appear exactly once (the actual call site), so the explanatory comment now says "budget spend index" instead of repeating the exported name.

## Deviations from Plan

None — plan executed exactly as written. The doc-comment wording adjustment above was a same-task self-correction to satisfy the plan's own acceptance criterion, not a deviation from scope.

## Issues Encountered
- `newHandler` in `projects_test.go` only registered the `tidev1alpha3` scheme; `SubtreeSpendIndex`'s Job List requires `batchv1` to be registered too. Fixed by adding `clientgoscheme.AddToScheme` (the same pattern already used in `settings_test.go` and `internal/budget/subtree_test.go`) — resolved before any test ran green, not a runtime defect.
- `golangci-lint`'s gofmt check flagged a comment-alignment whitespace issue in a Task 1 test file I introduced; fixed and committed as a small `style` commit before proceeding to Task 2 (rather than amending the already-made Task 1 commit, per the no-amend policy).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Plan 62-12 (dashboard UI rendering of these fields, per 62-UI-SPEC Component Contracts 1-4) can consume `blockingConditions`/`envelope` on `childRef` directly — the wire shape matches 62-UI-SPEC's Server-Side Data Notes verbatim.
- `budget.SpendIndex` is available for any other whole-namespace per-node spend consumer without a new derivation.
- No blockers.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

- FOUND: `internal/budget/subtree.go`
- FOUND: `cmd/dashboard/api/projects.go`
- FOUND: `.planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-11-SUMMARY.md`
- FOUND commit `72d9147b` (Task 1)
- FOUND commit `17d49524` (Task 1 gofmt fixup)
- FOUND commit `202984ab` (Task 2)
