---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 15
subsystem: infra
tags: [kubernetes, controller-runtime, oversight, rescope, cull-cascade, reporter, kind-integration]

# Dependency graph
requires:
  - phase: 62-oversight-command-surface-full-loop-observability-provenance
    provides: OVR-02 rescope/supersede-on-approval composition (62-08), OVR-01 cull cascade (62-04), the 62-14 live proof that found this defect (RESULT.md §2c)
provides:
  - Roll-up evidence exclusion for rescope-superseded seeds (cullCascadeOpts.SupersedeSeeds) — a supersede cascade can no longer cull the anchor node it just approved
  - A permanent Layer B spec (TestOversightRescopeSupersedeSparesAnchor) covering the full rescope narrative end-to-end for the first time
  - A second root-fix (internal/reporter/materialize.go's ChildrenAlreadyMaterialized) excluding rescope-superseded children from the reporter's own materialization idempotency guard
affects: [oversight-command-surface, cull-cascade, rescope-supersede, reporter-materialization]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Roll-up/materialization idempotency guards must exclude LabelSupersededByRescope children explicitly — both the reconciler-side dispatch guard AND the reporter-side materialization guard need the SAME exclusion; fixing one without the other leaves the rescope-approve flow silently broken"
    - "Layer B kind fixtures must apply leaf-to-root (Task -> Plan -> Phase -> Milestone -> Project) to avoid a parent's first reconcile racing a not-yet-created child and dispatching a spurious extra planner (62-14 RESULT.md §0 lesson, re-confirmed live here)"

key-files:
  created:
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-15-rescope-supersede-relap/RESULT.md
    - .planning/phases/62-oversight-command-surface-full-loop-observability-provenance/62-15-rescope-supersede-relap/run.log
  modified:
    - internal/controller/cull_cascade.go
    - internal/controller/rescope_supersede.go
    - internal/controller/cull_cascade_test.go
    - internal/controller/rescope_supersede_test.go
    - test/integration/kind/oversight_verbs_test.go
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go

key-decisions:
  - "D-62-15a: roll-up evidence exclusion (cullCascadeOpts.SupersedeSeeds), not a timing wait — deterministic and timing-independent, per the plan's own decision"
  - "The reporter-side twin defect (ChildrenAlreadyMaterialized) was root-fixed in-plan (Rule 1/Rule 3) rather than deferred — it directly blocked Task 2's own success criterion (fresh children dispatch) with no test-side workaround possible"

patterns-established:
  - "SupersedeSeeds is a distinct cullCascadeOpts field from ExtraSeeds — carries an additional roll-up-evidence exclusion ExtraSeeds does not; do not conflate the two seams"

requirements-completed: [OVR-02, OVR-05]

# Metrics
duration: 81min
completed: 2026-08-07
---

# Phase 62 Plan 15: Rescope-Supersede Roll-Up Race Summary

**Root-fixed the 62-14 live-incident defect where approving a rescoped node's re-plan could cull the anchor node itself, then discovered and root-fixed a second, independent defect in the reporter's own materialization idempotency guard that the live re-lap needed to prove the fix end-to-end.**

## Performance

- **Duration:** ~81 min
- **Started:** 2026-08-07T09:03:21Z (worktree base commit)
- **Completed:** 2026-08-07T10:24:31Z
- **Tasks:** 2
- **Files modified:** 7 (5 controller/reporter source+test files, 2 new evidence artifacts)

## Accomplishments

- `cullCascadeOpts` gained `SupersedeSeeds`, a seam distinct from `ExtraSeeds` that excludes rescope-superseded seeds' own member Tasks from `applyCullRollUp`'s roll-up evidence — a supersede cascade can no longer cull the anchor it just approved, regardless of reporter timing.
- Four new unit tests pin the fix and its preserved half (ordinary roll-up unchanged); `rescope_supersede.go`'s single `runCullCascade` call site now passes `SupersedeSeeds` instead of `ExtraSeeds`.
- `TestOversightRescopeSupersedeSparesAnchor` (Layer B, kind) proves the FULL rescope narrative — hold → re-plan → park despite `auto` → approve via the real `tide` binary → old subtree culled → anchor + Milestone survive → fresh children dispatch — live on a fresh cluster for the first time; the three pre-existing oversight specs still pass in the same cluster.
- Found and root-fixed a second, independent defect live during the re-lap: `internal/reporter/materialize.go`'s `ChildrenAlreadyMaterialized` counted an old, rescope-superseded child as "already materialized" evidence (missing the same `LabelSupersededByRescope` exclusion the reconciler-side dispatch guard already has), which silently starved every rescope-triggered re-plan of its own children — independent of the Task 1 fix, and a hard blocker for this plan's own live-proof success criterion.

## Task Commits

Each task was committed atomically:

1. **Task 1: RED-first regressions, then exclude rescope-superseded members from roll-up evidence** - `d743f13d` (fix)
2. **Task 2: Layer B full rescope-supersede narrative spec, proven live on a fresh kind cluster** - `3b9a65b4` (test — includes the second root-fix)

## Files Created/Modified

- `internal/controller/cull_cascade.go` - `cullCascadeOpts.SupersedeSeeds` field + roll-up evidence exclusion in `applyCullRollUp`
- `internal/controller/rescope_supersede.go` - single call site now passes `SupersedeSeeds` instead of `ExtraSeeds`
- `internal/controller/cull_cascade_test.go` - 3 new unit tests (exclusion, preservation, ordinary-baseline)
- `internal/controller/rescope_supersede_test.go` - 1 new unit test (unmaterialized re-plan spares the anchor)
- `test/integration/kind/oversight_verbs_test.go` - `TestOversightRescopeSupersedeSparesAnchor` + RBAC/read helpers
- `internal/reporter/materialize.go` - `rescopeSupersededChild` exclusion in `ChildrenAlreadyMaterialized` (deviation, see below)
- `internal/reporter/materialize_test.go` - 2 new unit tests for the reporter-side fix
- `.planning/phases/62-.../62-15-rescope-supersede-relap/RESULT.md` - live re-lap evidence
- `.planning/phases/62-.../62-15-rescope-supersede-relap/run.log` - command-by-command transcript

## Decisions Made

- **D-62-15a** (from the plan): roll-up evidence exclusion, not a timing wait — deterministic, timing-independent, matches the plan's own rejected-alternatives analysis.
- **D-62-15b/c** (from the plan): `SupersedeSeeds` is a new field distinct from `ExtraSeeds`; the exclusion applies to pass 4 only, never suppressing a genuine transitive-dependent cull.
- Root-fixed the reporter-side twin defect in-plan rather than deferring it: it directly blocked Task 2's own explicit success criterion ("fresh children dispatch" proven live) with no test-side workaround — Rule 1 (broken behavior) / Rule 3 (blocking) both apply, and it is the same D-01 contract class Task 1 fixes, just in a different file.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Reordered the new Layer B fixture to leaf-to-root apply order**
- **Found during:** Task 2 (first live run of `TestOversightRescopeSupersedeSparesAnchor`)
- **Issue:** The spec's fixture was first authored root-to-leaf (Project → Milestone → Phase → Plan → Task), matching the file's three older specs. This raced `PhaseReconciler`'s "already materialized" idempotency guard exactly as 62-14 RESULT.md §0 documents — the anchor Phase's first reconcile fired before the old Plan fixture existed and dispatched a spurious extra planner, confirmed live via manager logs.
- **Fix:** Re-authored the fixture leaf-to-root (Task → Plan → Phase → Milestone → Project), per the plan's own read-list citation of the 62-14 lesson.
- **Files modified:** `test/integration/kind/oversight_verbs_test.go`
- **Verification:** Re-run confirmed no spurious planner dispatch for the anchor; assertions proceeded to the next failure mode (the reporter-side defect below), then all green after that fix.
- **Committed in:** `3b9a65b4` (Task 2 commit)

**2. [Rule 1 - Bug / Rule 3 - Blocking] `internal/reporter/materialize.go`'s `ChildrenAlreadyMaterialized` missing the rescope-supersede exclusion**
- **Found during:** Task 2 (second live-run failure, after the leaf-to-root fix)
- **Issue:** `ChildrenAlreadyMaterialized` (consulted by `cmd/tide-reporter`'s reader Job before materializing a planner's emitted children) counted ANY Plan matching the parent Phase's specRef as "already materialized," with no exclusion for `owner.LabelSupersededByRescope`. The rescope-triggered planner Job ran to completion and emitted a fresh Plan child, but the reporter refused to create it because the OLD, still-visible superseded Plan already satisfied the specRef match — permanently starving every rescope-triggered re-plan of its own children, independent of the Task 1 roll-up fix.
- **Fix:** Added `rescopeSupersededChild` (checks `owner.LabelSupersededByRescope`, duplicated rather than imported from `internal/controller` per this package's own "no internal/controller back-edge" doc comment), consulted in all four `ChildrenAlreadyMaterialized` switch cases before the specRef/ownerRef match.
- **Files modified:** `internal/reporter/materialize.go`, `internal/reporter/materialize_test.go` (RED-first: `TestChildrenAlreadyMaterialized_RescopeSupersededChildExcluded` confirmed RED before the fix; `TestChildrenAlreadyMaterialized_OrdinaryChildStillGuards` pins the preserved half)
- **Verification:** `go test ./internal/reporter/... -count=1` green; `tide-reporter:test` image rebuilt and kind-loaded; the full live re-lap then passed end-to-end (§3 of RESULT.md documents this narrative in full).
- **Committed in:** `3b9a65b4` (Task 2 commit)

---

**Total deviations:** 2 auto-fixed (1 test-fixture-ordering bug, 1 blocking product defect outside the plan's originally declared file scope)
**Impact on plan:** Both fixes were necessary for Task 2's own explicit success criteria to be achievable at all. No scope creep beyond what the live re-lap itself required to prove Task 1's fix end-to-end — this mirrors 62-14's own precedent of finding a second defect via the live proof exercising a previously-never-run path.

## Issues Encountered

- Worktree was initially on a stale base commit (an earlier point in the branch's history before phase 62's gap-closure commits existed) — corrected via the sanctioned `worktree_branch_check` reset before any work began; documented for the record, not a plan-execution issue.
- Two unrelated, pre-existing envtest flakes (`project_boundary_push_test.go` boundary-push retry stamp test; a Task-loop verifier-dispatch spec) were observed in `internal/controller`'s full-package run — confirmed pre-existing via a clean re-run on unmodified HEAD (both failed identically with zero Task 1 changes applied), not caused by this plan.
- One stray, harmless observation recorded honestly in RESULT.md §2f: the live re-lap's fixture also triggers a spurious Project-level initial planner dispatch (same first-reconcile-races-a-not-yet-visible-child class, one level up, at Project→Milestone). It never touches any object this plan's spec asserts on and was left alone — flagged for visibility, not silently hidden, and out of this plan's scope to fix.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The rescope-supersede narrative is now permanently CI-locked (`TestOversightRescopeSupersedeSparesAnchor`) alongside the unit-level regression suite — any future regression on either the roll-up exclusion or the reporter materialization guard will fail fast.
- Both 62-14 RESULT.md operator-verdict gaps this plan targeted (defect #2, the `applyCullRollUp` race) are closed; defect #3 (`tide resume` emitting no oversight span) and the deferred dashboard visual checks remain open per 62-14's own operator verdict — out of this plan's scope (gap plan 62-16 and/or HUMAN-UAT, per the phase's own gap-closure split).
- No blockers for phase 62 verification from this plan's own work; `/gsd-secure-phase 62` remains outstanding project-wide (unrelated to this plan).

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

- All 7 modified source/test files confirmed present on disk.
- Both new evidence artifacts (`RESULT.md`, `run.log`) confirmed present on disk.
- Both task commit hashes (`d743f13d`, `3b9a65b4`) confirmed present in `git log --oneline --all`.
