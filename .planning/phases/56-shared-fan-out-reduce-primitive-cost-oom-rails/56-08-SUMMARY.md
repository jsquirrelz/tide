---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 08
subsystem: ui
tags: [dashboard, react-flow, xyflow, tidepool, execution-dag, api]

requires:
  - phase: 56-01
    provides: TidepoolSpec/ReduceSpec CRD schema + LabelTidepoolGroup/Role/Winner label constants
provides:
  - "GET /api/v1/projects/{name}/execution-dag additively surfaces tidepool group/role/winner/reduce fields per task card (omitempty)"
  - "GlobalExecutionDAGView renders a bounding-box hull per tidepool group and a strategy/minSuccess/tally badge + winner marker on the affected nodes"
affects: [56-09, 56-10]

tech-stack:
  added: []
  patterns:
    - "Additive card-type extension via struct embedding (tidepoolCard embeds planTaskCard) to avoid touching a shared struct's home file"
    - "computeTidepoolHulls mirrors computeBands' bounding-box + PADDING geometry, keyed by group instead of waveIndex"
    - "TideNodeShell.extraBadges — a generic optional ReactNode slot in the shared node shell for future badge/marker consumers"

key-files:
  created:
    - cmd/dashboard/api/execution_dag_test.go
    - dashboard/web/src/components/GlobalExecutionDAGView.test.tsx
  modified:
    - cmd/dashboard/api/execution_dag.go
    - dashboard/web/src/components/GlobalExecutionDAGView.tsx
    - dashboard/web/src/components/TaskNode.tsx
    - dashboard/web/src/components/TideNodeShell.tsx
    - dashboard/web/src/App.tsx
    - cmd/dashboard/embed/dist/

key-decisions:
  - "Added a local tidepoolCard type (embedding planTaskCard) inside execution_dag.go instead of extending planTaskCard in plans.go, keeping the change fully inside this plan's declared files_modified"
  - "Sibling tally for the reduce badge (the 'N' in 'quorum 2/3') is derived client-side by counting sibling cards sharing a tidepoolGroup, rather than adding a new API field — Task 1's must_haves list only 5 fields, no N"
  - "Wired App.tsx's execution-dag fetch mapping to pass the 5 new fields through (outside files_modified) — without it the feature renders nothing on real data, a stub outcome the stub-tracking guidance flags"

requirements-completed: [FAN-01]

duration: 55min
completed: 2026-07-23
---

# Phase 56 Plan 08: Tidepool Dashboard Affordance (D-16) Summary

**Global execution DAG view gains additive tidepool group hulls + a reduce-node strategy/tally badge, driven entirely by GET-only API fields sourced from Task labels and `Spec.Tidepool.Reduce`.**

## Performance

- **Duration:** 55 min
- **Started:** 2026-07-23T16:15:00Z
- **Completed:** 2026-07-23T16:53:06Z
- **Tasks:** 2 completed
- **Files modified:** 9 (2 created, 7 modified, incl. the regenerated embed/dist tree)

## Accomplishments
- `GET /api/v1/projects/{name}/execution-dag` now emits `tidepoolGroup`/`tidepoolRole`/`tidepoolWinner`/`reduceStrategy`/`reduceMinSuccess` per task card, all `omitempty` — a plain Task's JSON carries none of these keys (proven by a mixed-fixture handler test)
- `computeTidepoolHulls(nodes, groupMap)` groups laid-out nodes by tidepool group and returns one bounding-box hull per group; hulls render through `ViewportPortal` beneath nodes, same layer strategy as `WaveBackground`
- Reduce nodes show a `"<strategy> <minSuccess>/<siblingTally>"` badge (e.g. `"quorum 2/3"`); the winning sibling gets a small Award-icon marker — both via a new generic `TideNodeShell.extraBadges` slot that every other node kind ignores by default
- SPA rebuilt and re-embedded; `make verify-dashboard-freshness` passes in-commit (the exact Phase-22/FIX-01 stale-embed gate)

## Task Commits

Each task was committed atomically:

1. **Task 1: Additive tidepool fields on the execution-DAG API** - `699664df` (feat)
2. **Task 2: Hull + badge rendering, embed rebuild, freshness gate** - `1271d8a0` (feat)

_Note: `make dashboard-frontend` regenerated `cmd/dashboard/embed/dist/` as part of Task 2's own commit (embed rebuild is an explicit acceptance criterion, not a separate task)._

## Files Created/Modified
- `cmd/dashboard/api/execution_dag.go` - `tidepoolCard` (embeds `planTaskCard`) + population from Task labels/`Spec.Tidepool.Reduce`
- `cmd/dashboard/api/execution_dag_test.go` - mixed-fixture handler test (plain/sibling/winner-sibling/reduce) + GET-only structural guard
- `dashboard/web/src/components/GlobalExecutionDAGView.tsx` - `GlobalExecutionTaskData`, `computeTidepoolHulls`, group-map plumbing, hull + badge-data wiring
- `dashboard/web/src/components/GlobalExecutionDAGView.test.tsx` - `computeTidepoolHulls` unit tests (grouping, multi-group sort, ungrouped-node exclusion, empty-input/empty-groupMap no-ops)
- `dashboard/web/src/components/TaskNode.tsx` - `tidepoolBadge`/`tidepoolWinner` optional fields + badge/marker rendering
- `dashboard/web/src/components/TideNodeShell.tsx` - new optional `extraBadges` slot in the shared summary row
- `dashboard/web/src/App.tsx` - execution-dag fetch mapping extended to pass the 5 tidepool fields through (deviation, see below)
- `cmd/dashboard/embed/dist/` - regenerated via `make dashboard-frontend`

## Decisions Made
- Kept `planTaskCard` itself untouched in `plans.go`; `tidepoolCard` in `execution_dag.go` embeds it and adds the 5 tidepool fields, so the plan-scoped `GET /api/v1/plans/{name}` endpoint is byte-identical to before this plan.
- The reduce badge's sibling tally is computed client-side from the task list's sibling count per group rather than a new `N` API field, matching Task 1's exact 5-field scope.
- `TideNodeShell.extraBadges` is a generic slot (not tidepool-specific naming) so a future badge consumer doesn't need another shell change.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical Functionality] Wired App.tsx's execution-dag fetch mapping to carry the 5 new tidepool fields**
- **Found during:** Task 2 (Hull + badge rendering)
- **Issue:** `App.tsx` (outside this plan's `files_modified`) builds the `ProjectExecutionDAGData` object from the raw fetch response via an explicit field-by-field map; without extending that map, the API's new tidepool fields would be silently dropped before reaching `GlobalExecutionDAGView` — the hull/badge feature would type-check and unit-test green but never render on real data, a stub outcome.
- **Fix:** Extended the inline response type and the `.map()` transform in `App.tsx` to pass `tidepoolGroup`/`tidepoolRole`/`tidepoolWinner`/`reduceStrategy`/`reduceMinSuccess` through verbatim.
- **Files modified:** `dashboard/web/src/App.tsx`
- **Verification:** `npx tsc -b` clean; full vitest suite green (36 files / 323 tests) after the change.
- **Committed in:** `1271d8a0` (Task 2 commit)

**2. [Rule 3 - Blocking constraint resolved without new files] `tidepoolCard` embeds `planTaskCard` locally in `execution_dag.go` instead of extending `planTaskCard` in `plans.go`**
- **Found during:** Task 1 (Additive tidepool fields on the execution-DAG API)
- **Issue:** The plan's action text says "Add omitempty JSON fields to `planTaskCard`", but `planTaskCard` is defined in `plans.go`, which is not in this plan's `files_modified` (only `execution_dag.go`/`execution_dag_test.go` are listed for Go).
- **Fix:** Defined `tidepoolCard` (embedding `planTaskCard`) inside `execution_dag.go`, changed `projectExecutionDAGResponse.Tasks` to `[]tidepoolCard`, and populated the new fields at the one call site — satisfying every acceptance criterion (`grep -c tidepoolGroup execution_dag.go` >= 1, omitempty proven, no mutation added) without touching `plans.go`.
- **Files modified:** `cmd/dashboard/api/execution_dag.go` only
- **Verification:** `go test ./cmd/dashboard/... -count=1` green; `plans.go` diff is empty.
- **Committed in:** `699664df` (Task 1 commit)

---

**Total deviations:** 2 auto-fixed (1 missing-critical, 1 structural/blocking)
**Impact on plan:** Both were necessary to make D-16 actually functional end-to-end and to honor this plan's declared file scope; no unrelated scope creep. The `plans.go`/`ExecutionDAGView.tsx` (plan-scoped view) surfaces remain byte-identical.

## Issues Encountered
None beyond the two deviations above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- The tidepool dashboard affordance (group hull + reduce badge + winner marker) is live and additive; 56-09/56-10's live kind proofs can screenshot the structure for VERIFICATION.md as planned.
- Depends on 56-01 (TidepoolSpec/ReduceSpec + labels) already landed; no new dependency introduced on 56-05/56-06/56-07 (the tidepool rails/reduce controller work) — this plan is purely the read-only dashboard surface and renders correctly regardless of controller-side completion order.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

- FOUND: cmd/dashboard/api/execution_dag_test.go
- FOUND: dashboard/web/src/components/GlobalExecutionDAGView.test.tsx
- FOUND: .planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-08-SUMMARY.md
- FOUND commit: 699664df (Task 1)
- FOUND commit: 1271d8a0 (Task 2)
