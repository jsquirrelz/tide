---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 18
subsystem: ui
tags: [react, sse, dashboard, vitest, gap-closure]

# Dependency graph
requires:
  - phase: 62-oversight-command-surface-full-loop-observability-provenance
    provides: the PlanningDAGView SSE-debounced refetch + App's namespace-qualified projectDetail fetch this plan extends
provides:
  - PlanningDAGView.onPlanningRefresh — ref-held callback fired from the existing 250ms SSE debounce
  - App's projectDetail effect now re-runs on detailRefreshKey, refreshing the open node panel on planning SSE events
affects: [62-HUMAN-UAT, dashboard freshness gate]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Ref-held report-up callback (mirrors lib/sse.ts's onMessageRef/onTerminalRef): a child fires an ancestor's callback from inside its own debounce timeout via a ref, never via a dep-array entry, so an unstable parent closure can't turn a mount effect into a fetch loop."
    - "A child's own unqualified fetch and an ancestor's namespace-qualified fetch of the same endpoint stay two independent GETs rather than sharing one payload, to preserve namespace-scoped correctness under same-named cross-namespace objects."

key-files:
  created: []
  modified:
    - dashboard/web/src/components/PlanningDAGView.tsx
    - dashboard/web/src/components/__tests__/dag-views.test.tsx
    - dashboard/web/src/App.tsx
    - dashboard/web/src/App.test.tsx
    - cmd/dashboard/embed/dist (regenerated, generated output)

key-decisions:
  - "D-62-18a — App's own namespace-qualified fetch stays authoritative; PlanningDAGView's unqualified payload is never lifted up."
  - "D-62-18b — no second EventSource; App refreshes via a callback from PlanningDAGView's existing subscriber."
  - "D-62-18c — the callback is ref-held on the child, mirroring lib/sse.ts's onMessageRef/onTerminalRef idiom."
  - "D-62-18d — fires from the debounce timeout, not from runFetch, so the initial projectName-change fetch produces zero extra calls."
  - "D-62-18e — no new SSE event-kind filter; PLANNING_KINDS already admits Milestone/Phase/Plan."

patterns-established:
  - "SSE-driven ancestor refresh via ref-held callback fired from an existing debounce timeout — reusable anywhere else a parent holds its own copy of data a child's SSE subscription already knows changed."

requirements-completed: [OVR-03, OVR-04]

# Metrics
duration: ~25min
completed: 2026-08-07
---

# Phase 62 Plan 18: SSE-Driven Open-Panel Refresh Summary

**PlanningDAGView's existing 250ms SSE debounce now also fires App's own namespace-qualified projectDetail refetch, so an open node panel's envelope figures and blocking-condition badges track the cluster without a reload or re-click.**

## Performance

- **Duration:** ~25 min
- **Completed:** 2026-08-07T15:44:50Z
- **Tasks:** 2
- **Files modified:** 4 source/test files + regenerated embed bundle

## Accomplishments

- Closed the Phase 62 UAT MINOR gap: a `phase-d-sib` node panel open during a `tide budget set` spec change or a controller-set `BudgetExhausted` condition previously showed stale figures until a full page reload plus a node re-click.
- `PlanningDAGView` gained `onPlanningRefresh?: () => void`, ref-held (mirrors `lib/sse.ts`'s `onMessageRef` idiom), fired from inside the existing 250ms debounce timeout right after `runFetch` — one call per settled planning-event burst, zero on mount.
- `App` added a `detailRefreshKey` nonce bumped by a stable (`useCallback`, empty deps) `onPlanningRefresh`, wired into the `projectDetail` effect's dep array — its own namespace-qualified GET now refreshes on the same debounced SSE bursts `PlanningDAGView` already reacts to.
- Regenerated `cmd/dashboard/embed/dist` via `make dashboard-frontend`; `make verify-dashboard-freshness` confirms the committed bundle matches a fresh build and still carries the `panel-cache-efficiency` telemetry marker.

## Task Commits

Each task was committed atomically:

1. **Task 1: Debounced planning-refresh callback, consumed by App's projectDetail effect** - `34e75b5f` (feat, TDD RED→GREEN in one commit)
2. **Task 2: Regenerate the embedded SPA bundle and hold the freshness gate** - `3e32d665` (chore)

_Note: Task 1 was executed TDD-style (RED tests written and confirmed failing before the implementation edit); both the test and implementation code landed together in a single `feat` commit per the plan's file grouping — no separate `test(...)` commit was requested by the plan._

## Files Created/Modified

- `dashboard/web/src/components/PlanningDAGView.tsx` — added `onPlanningRefresh` prop + ref-held invocation from the SSE debounce timeout
- `dashboard/web/src/components/__tests__/dag-views.test.tsx` — 4 new cases: single event fires once, burst collapses to once, Task events never fire it, not fired on initial mount
- `dashboard/web/src/App.tsx` — `detailRefreshKey` state, stable `onPlanningRefresh` callback, wired into the `projectDetail` effect's deps and the `<PlanningDAGView>` call site
- `dashboard/web/src/App.test.tsx` — added `stubFetchSequence` helper + 2 new cases: exactly one `namespace=default` call on mount, a second after a `phase.update` SSE event settles its debounce
- `cmd/dashboard/embed/dist` — regenerated via `make dashboard-frontend`, no hand-edits

## Decisions Made

See `key-decisions` in frontmatter (D-62-18a through D-62-18e, carried verbatim from the plan). No new decisions were made during execution — the plan's root-cause analysis and fix shape were followed exactly.

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered

None. `npm ci` was required before the frontend test suite could run (fresh worktree, `dashboard/web/node_modules` was absent) — this is standard fresh-checkout setup, not a plan deviation, and both `make dashboard-frontend` and `make verify-dashboard-freshness` run `npm ci` themselves as their first step.

## Verification Evidence

- `npm run test` (dag-views.test.tsx + App.test.tsx targeted run): RED confirmed first (3 failing assertions: `onPlanningRefresh` called 0 times instead of 1 in two PlanningDAGView cases, `namespace=default` call count 1 instead of 2 in the App case), then GREEN after implementation — `VITEST_EXIT=0`, no `FAIL` lines.
- Full frontend suite (`npm run test`, 38 files): 394/394 passing.
- `npm run lint` (`tsc -b`): exit 0, clean.
- `onPlanningRefresh` confirmed absent from `runFetch`'s `useCallback` dep array (grep-verified); `PLANNING_KINDS` and `REFETCH_DEBOUNCE_MS = 250` confirmed unchanged.
- `make dashboard-frontend`: exit 0, all 394 frontend tests pass inside the build, bundle copied to `cmd/dashboard/embed/dist`.
- `make verify-dashboard-freshness`: exit 0. Both PASS lines present — `PASS: cmd/dashboard/embed/dist/ matches a fresh SPA build` and `PASS: embedded bundle contains telemetry marker (panel-cache-efficiency)`.
- Shipped-artifact marker check: `grep -rc 'namespace=' cmd/dashboard/embed/dist/assets/*.js` → `cmd/dashboard/embed/dist/assets/index-DzhVeENt.js:3` (3 matches — the built bundle carries the namespace-qualified detail-fetch path the minifier cannot rename).
- `git status --porcelain -- cmd/dashboard/embed/dist` empty after the Task 2 commit — no uncommitted generated drift.

## Human Leg (Deferred, D-62-18f)

This plan stands up no cluster and spends nothing. The rendered-pixel verification against a live budget breach is the next UAT re-lap of Test 1, per the plan's explicit decision D-62-18f — a unit test cannot prove the browser paints the updated envelope meter, only that the data path refetches.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

The open-panel staleness gap (Phase 62 UAT MINOR finding) is closed at the data-path layer and the fix is confirmed present in the published embed bundle. Next: the operator's UAT re-lap of Test 1 against a live cluster + real budget breach re-checks the rendered panel (D-62-18f), and plan 62-17 (the UAT SHIP-BLOCKER) remains the other outstanding gap-closure plan for this wave.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

- FOUND: `.planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-18-SUMMARY.md`
- FOUND: commit `34e75b5f` (Task 1)
- FOUND: commit `3e32d665` (Task 2)
- FOUND: commit `bd051ef9` (this SUMMARY)
