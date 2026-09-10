---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 12
subsystem: ui
tags: [dashboard, react, oversight, budget, lucide-react, clipboard-copy]

# Dependency graph
requires:
  - phase: 62-01
    provides: "LevelPhaseCulled, ConditionRescopeHold, ConditionBudgetExhausted wire consts"
  - phase: 62-06
    provides: "tide cull --force (required flag)"
  - phase: 62-09
    provides: "tide rescope --goal-file (required flag)"
  - phase: 62-10
    provides: "tide budget set / tide resume CLI grammar"
  - phase: 62-11
    provides: "childRef.blockingConditions / childRef.envelope on the project-detail GET payload"
provides:
  - "Culled STATUS_TABLE row + RescopeHold/BudgetExhausted CONDITION_TABLE rows (locked vocabulary)"
  - "TideNodeShell third glance treatment: culled-subtree dimming, precedence over failed/blocked borders"
  - "BudgetEnvelopeSection — token-only two-segment envelope meter with breach row"
  - "OversightSection — per-node copy-command affordances (Resume/Rescope/Set budget/Cull)"
  - "ApproveStrip rescope-park copy variant"
  - "TaskDetailDrawer Culled arm + Cull button on 7 eligible statuses"
  - "Regenerated cmd/dashboard/embed/dist matching the SPA source"
affects: [62-13, 62-14]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Eligibility owned by the section, not the mount point — BudgetEnvelopeSection/OversightSection self-gate on kind+envelope/status so App.tsx mounts unconditionally within the non-project branch"
    - "actionsForStatus split into an outer terminal-arm switch (Culled) wrapping an inner non-terminal switch, with a Cull-eligible Set applied as a cross-cutting append — avoids duplicating the Cull button literal across 7 case arms"
    - "CSS percentage rounding helper (pct()) to avoid IEEE-754 drift surfacing as ugly fractional widths"

key-files:
  created:
    - dashboard/web/src/components/BudgetEnvelopeSection.tsx
    - dashboard/web/src/components/BudgetEnvelopeSection.test.tsx
    - dashboard/web/src/components/OversightSection.tsx
    - dashboard/web/src/components/OversightSection.test.tsx
  modified:
    - dashboard/web/src/components/StatusBadge.tsx
    - dashboard/web/src/components/ConditionBadge.tsx
    - dashboard/web/src/components/TideNodeShell.tsx
    - dashboard/web/src/lib/api.ts
    - dashboard/web/src/components/PlanningDAGView.tsx
    - dashboard/web/src/components/MilestoneNode.tsx
    - dashboard/web/src/components/PhaseNode.tsx
    - dashboard/web/src/components/PlanNode.tsx
    - dashboard/web/src/App.tsx
    - dashboard/web/src/components/ApproveStrip.tsx
    - dashboard/web/src/components/TaskDetailDrawer.tsx
    - cmd/dashboard/embed/dist

key-decisions:
  - "D-62-12a applied AND extended: Cull copies --force, every tide rescope invocation (including the Culled-node parent-rescope replacement, not just the primary Rescope button) copies --goal-file <edited.md> — both are the same required-flag CLI verb"
  - "Threading blockingConditions through MilestoneNode/PhaseNode/PlanNode (not just PlanningDAGView) was necessary to fulfil the plan's own 'thread through PlanningDAGView's node-data mapping' instruction, even though those three node files weren't in the plan's declared file list"

patterns-established:
  - "Section eligibility is a component-owned gate (kind check + data-presence check inside the component), never a conditional wrapper at the call site"

requirements-completed: [OVR-01, OVR-02, OVR-03]

# Metrics
duration: ~35min
completed: 2026-08-07
---

# Phase 62 Plan 12: Oversight Command Surface Summary

**The dashboard now renders the Culled terminal badge with a dimmed-subtree glance treatment, a token-only budget-envelope meter, and per-node copy-the-exact-CLI-command affordances for Resume/Rescope/Set-budget/Cull — all read-only, zero fetch handlers, verified against the shipped CLI so a pasted command never errors.**

## Performance

- **Duration:** ~35 min
- **Tasks:** 3 completed
- **Files modified:** 27 (11 production components, 6 test files, 2 embed-bundle assets + index.html, 8 supporting node/wiring files)

## Accomplishments
- `Culled` joins `STATUS_TABLE` (CircleOff, pending-gray, distinct from Failed on all 3 axes and from Pending by glyph); `RescopeHold`/`BudgetExhausted` join `CONDITION_TABLE` (Anchor/CircleDollarSign, blocked-purple)
- `TideNodeShell` gains its third glance treatment: a culled node dims to `opacity-60` with `data-culled="true"` and suppresses BOTH existing border-left treatments, even when stale blocking conditions co-arrive — the cull cascade's blast radius reads as a dimmed region at DAG zoom with zero label-reading required
- `BudgetEnvelopeSection` — a two-segment meter (settled solid / reserved 50%-alpha via `color-mix`), `role="meter"` with the full aria contract, fill token flips success→warning→blocked at the 0.8/1.0 commitment thresholds (blocked also forced by a live `BudgetExhausted` condition), never error red
- `OversightSection` — every oversight verb is one `ClipboardCopyAction` away (Resume when breached, Rescope, Set budget on milestone/phase only, Cull always last); a Culled node collapses to a single `Rescope parent` button targeting the correct parent kind (milestone→project, phase→milestone, plan→phase)
- `ApproveStrip` gained the rescope-park copy variant (D-01 supersede warning); `TaskDetailDrawer`'s `actionsForStatus` gained the Culled arm plus a Cull button on exactly the 7 spec-listed statuses (not just Running), excluded from the 5 failure-family terminals
- `cmd/dashboard/embed/dist` regenerated via `make dashboard-frontend`; `make verify-dashboard-freshness` PASSED (bundle matches source, telemetry marker present)

## Task Commits

Each task was committed atomically:

1. **Task 1: Vocabulary tables and the culled-subtree glance treatment** - `d86c2727` (feat)
2. **Task 2: Budget envelope meter and the Oversight command section** - `1247562c` (feat)
3. **Task 3: ApproveStrip rescope-park variant, Task drawer Cull arms, and the embed rebuild** - `2aa5d28c` (feat)

_No plan-metadata commit issued by this agent — worktree mode; the orchestrator handles STATE.md/ROADMAP.md after merge._

## Files Created/Modified
- `dashboard/web/src/components/StatusBadge.tsx` - Adds `Culled` to `StatusValue` + `STATUS_TABLE`
- `dashboard/web/src/components/ConditionBadge.tsx` - Adds `RescopeHold`/`BudgetExhausted` to `CONDITION_TABLE`
- `dashboard/web/src/components/TideNodeShell.tsx` - Culled precedence: `opacity-60` + `data-culled`, suppresses both border-left treatments
- `dashboard/web/src/lib/api.ts` - `ChildRef` gains optional `blockingConditions`/`envelope`; new `EnvelopeSummary` type
- `dashboard/web/src/components/PlanningDAGView.tsx`, `MilestoneNode.tsx`, `PhaseNode.tsx`, `PlanNode.tsx` - Thread `blockingConditions` from `ChildRef` into node data, mirroring the existing project-level pattern
- `dashboard/web/src/components/BudgetEnvelopeSection.tsx` (new) - The envelope meter, self-gated on kind (milestone/phase only) + envelope presence
- `dashboard/web/src/components/OversightSection.tsx` (new) - The per-node copy-command section
- `dashboard/web/src/App.tsx` - Mounts both new sections in `nodePanelContent`'s non-project branch
- `dashboard/web/src/components/ApproveStrip.tsx` - Optional `rescopePark` boolean prop
- `dashboard/web/src/components/TaskDetailDrawer.tsx` - `actionsForStatus` Culled arm + Cull-eligible append
- `dashboard/web/src/components/__tests__/drawer.test.tsx` - Fixed a pre-existing test that collided on a shared `data-testid` once a second destructive button appeared
- `cmd/dashboard/embed/dist` - Regenerated bundle (2 new-hash asset files, `index.html` updated, 2 old-hash asset files removed)

## Decisions Made
- Followed 62-UI-SPEC verbatim per D-62-12a/b/c as specified.
- **Extended D-62-12a's correction to the Culled-node "Rescope parent" replacement command** (both in `OversightSection` and `TaskDetailDrawer`'s Culled arm): the spec table shows this row as a bare `tide rescope {parentKind}/{parentName}` with no flag, but `cmd/tide/rescope.go` requires `--goal-file` unconditionally for every invocation of the verb, not just the primary Rescope button. Copying the bare form would violate T-62-12-02 ("a pasted command never errors"). Recorded here since D-62-12a's own text names only the primary button explicitly.
- Threaded `blockingConditions` through `MilestoneNode`/`PhaseNode`/`PlanNode` (not listed in this plan's declared `files_modified`) because Task 1's own action text explicitly instructs "Thread `blockingConditions` through `PlanningDAGView`'s node-data mapping the same way it already threads the project-level array" — doing so requires the three node components to accept and forward the prop, mirroring `ProjectNode`'s existing contract.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Fixed floating-point drift in the envelope meter's segment widths**
- **Found during:** Task 2 (BudgetEnvelopeSection test run)
- **Issue:** `(1 - 0.9) * 100` evaluates to `9.999999999999998` in IEEE-754, so the reserved segment's capped width rendered as `9.999999999999998%` instead of `10%`
- **Fix:** Added a `pct()` helper rounding to 2 decimal places before formatting the CSS percentage string
- **Files modified:** `dashboard/web/src/components/BudgetEnvelopeSection.tsx`
- **Committed in:** `1247562c` (Task 2 commit)

**2. [Rule 1 - Bug] Fixed a pre-existing test broken by this task's own change (shared ClipboardCopyAction testid collision)**
- **Found during:** Task 3 (full-suite regression run before commit)
- **Issue:** `ClipboardCopyAction`'s `data-testid` is scoped only to `variant` (`clipboard-copy-destructive`), not to the button's label. Appending a Cull button (also `destructive`) to the `AwaitingApproval` arms gave that status TWO destructive buttons, so `__tests__/drawer.test.tsx`'s `screen.getByTestId("clipboard-copy-destructive")` started throwing "multiple elements found"
- **Fix:** Disambiguated the assertion by accessible name (`getByRole("button", { name: /^reject$/i })`) instead of the shared variant-testid, matching the pattern the existing "Failed" arm test in the same file already uses for its own two-secondary-button case
- **Files modified:** `dashboard/web/src/components/__tests__/drawer.test.tsx`
- **Committed in:** `2aa5d28c` (Task 3 commit)

---

**Total deviations:** 2 auto-fixed (2 Rule 1 bugs, both directly caused by this task's own changes)
**Impact on plan:** Both fixes were required for the SPA test suite to stay green — no scope creep, no behavior beyond what the plan specified.

## Issues Encountered
- `dashboard/web/node_modules` was not present at plan start (fresh worktree) — ran `npm install` to verify the three new lucide-react icons (`CircleOff`, `Anchor`, `CircleDollarSign`) before writing any code; confirmed present at `lucide-react@1.16.0` as the UI-SPEC asserted. `package.json`/`package-lock.json` are byte-unchanged (`git diff --exit-code` clean).

## User Setup Required

None - no external service configuration required.

## Verification

- `cd dashboard/web && npm run test` — 38 test files, 386 tests, all green (run twice: once standalone, once inside `make dashboard-frontend`/`make verify-dashboard-freshness`).
- `cd dashboard/web && npm run build` — succeeds, no type errors (`tsc -b && vite build`).
- `make verify-dashboard-freshness` — **PASS**: `cmd/dashboard/embed/dist/` matches a fresh SPA build (added/removed/changed files all checked); **PASS**: embedded bundle contains the telemetry marker (`panel-cache-efficiency`).
- `git diff --exit-code dashboard/web/package.json dashboard/web/package-lock.json` — clean (zero new packages, per D-62-12b/T-62-12-SC).
- `git diff cmd/dashboard/router_test.go` — empty (DASH-05 GET-only invariant untouched).
- `npx tsc --noEmit` — clean across all three task commits.

## Next Phase Readiness
- Every 62-UI-SPEC Component Contract (1–4) is implemented, wired end-to-end from the 62-11 wire payload through to the rendered DAG glance treatment, panel sections, and drawer arms.
- The embedded SPA bundle is provably fresh — `make verify-dashboard-freshness` runs and passes inside this phase, not deferred to release pre-flight.
- No blockers for downstream 62-phase plans.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

- FOUND: `dashboard/web/src/components/BudgetEnvelopeSection.tsx`
- FOUND: `dashboard/web/src/components/BudgetEnvelopeSection.test.tsx`
- FOUND: `dashboard/web/src/components/OversightSection.tsx`
- FOUND: `dashboard/web/src/components/OversightSection.test.tsx`
- FOUND: `dashboard/web/src/components/StatusBadge.tsx`
- FOUND: `dashboard/web/src/components/ConditionBadge.tsx`
- FOUND: `dashboard/web/src/components/TideNodeShell.tsx`
- FOUND: `dashboard/web/src/lib/api.ts`
- FOUND: `dashboard/web/src/App.tsx`
- FOUND: `dashboard/web/src/components/ApproveStrip.tsx`
- FOUND: `dashboard/web/src/components/TaskDetailDrawer.tsx`
- FOUND: `cmd/dashboard/embed/dist/index.html`
- FOUND commit `d86c2727` (Task 1)
- FOUND commit `1247562c` (Task 2)
- FOUND commit `2aa5d28c` (Task 3)
