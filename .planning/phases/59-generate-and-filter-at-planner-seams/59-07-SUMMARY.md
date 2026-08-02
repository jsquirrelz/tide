---
phase: 59-generate-and-filter-at-planner-seams
plan: 07
subsystem: infra
tags: [go, kubernetes, controller-runtime, tidepool, generate-and-filter, fan-out]

# Dependency graph
requires:
  - phase: 59
    provides: "59-01 (ReduceSpec.Strategy=filter enum + GenerateFilterRequest/FanoutLevelOverrides CRD fields), 59-05 (reduceStrategyFilter dispatch/pick/completion mechanics), 59-06 (ensureTidepoolGroupReservation's filter-aware 2N reservation + ResolveTidepoolRails' phase/milestone/project maxShape resolution)"
provides:
  - "ensureRungHostingChain — per-rung scratch Plan/Phase anchor synthesis (plan: none; phase: 1 scratch Plan; milestone: scratch Phase + scratch Plan; project: 1 scratch Plan), idempotent, cascaded under the round's real target, host-marker labeled"
  - "triggerGenerateFilterRound — the shared round-trigger check wired into all four seams' reconcilePlannerDispatch, immediately before the existing single-planner dispatch tail: config gate CLOSED = byte-identical; OPEN = rails-bounded round or park"
  - "owner.LabelGenerateFilterHost + a scratch-host self-guard at the top of PlanReconciler/PhaseReconciler.reconcilePlannerDispatch — a synthesized scratch CR is never itself dispatched as a planner"
affects: [59-08 (loop routing — will replace the D-07 zero-clear placeholder this plan does not touch), 59-09 (planner-emitted GenerateFilterRequest emission — this plan already reads plan/phase/milestone's authored request field, ready to consume it), 59-11, 59-12 (kind/live proof — will thread real PromptPath content through the seed Task this plan placeholders)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Round-trigger insertion point: immediately after the existing per-seam vendor gate check and BEFORE the single-planner envelope build — the one place all four reconcilers already resolve a non-nil Project and have not yet spent a Job dispatch"
    - "Round-materialized idempotency via a deterministic seed-Task-name Get (tide-genfilter-<level>-<targetUID>), checked FIRST — cheaper and uniform across all four seams vs. relying on each seam's own native idempotency guard (which only incidentally catches phase/milestone's own scratch-CR shapes, not project's)"
    - "A NEW seam-level shape-ceiling gate (ResolveTidepoolRails at the seam's OWN level) is required because expandConfigDeclaredTidepool's own tidepoolShapeGateCheck is hardcoded to task-level rails (Pitfall 4 forbids touching it) — an over-ceiling phase/milestone/project round would otherwise slip through under a larger/different task-level maxShape"

key-files:
  created:
    - internal/controller/hosting_chain.go
    - internal/controller/hosting_chain_test.go
  modified:
    - internal/controller/plan_controller.go
    - internal/controller/phase_controller.go
    - internal/controller/milestone_controller.go
    - internal/controller/project_controller.go
    - internal/owner/label.go

key-decisions:
  - "triggerGenerateFilterRound lives in hosting_chain.go (not duplicated per-reconciler) — a single shared free function taking client.Client/Scheme/Recorder/PlannerReconcilerDeps explicitly, called with level-specific args from each of the four reconcilers; keeps the four call sites to ~10 lines each and the gate/rails/hosting-chain/idempotency logic in one place."
  - "Per-sibling budget reservation and wave-cap admission are deliberately NOT re-implemented at the round-trigger level. Once the seed Task expands into real sibling Tasks (via the UNMODIFIED expandConfigDeclaredTidepool), each sibling's OWN dispatch already runs through the EXISTING tidepoolWaveCapCheck/ensureTidepoolGroupReservation chokepoint — already filter-aware since 59-06. Only the shape ceiling needed a new, seam-level pre-check (see patterns above)."
  - "The seed Task's FilesTouched/DeclaredOutputPaths/PromptPath are schema-required (MinLength/MinItems=1) deterministic placeholders, not real dispatch content — this plan wires the trigger + hosting mechanism only. Real prompt content for a rung sibling's live dispatch is threaded by the live-proof plans (59-11/59-12), mirroring 59-05's own SeamSpec placeholder precedent (a documented, not silent, gap)."
  - "Reused the vendorGateCheck/tidepoolShapeGateCheck idiom (comma-ok DeepCopyObject().(client.Object) + client.MergeFrom Status().Patch) for the new GenerateFilterRoundParked condition rather than inventing a new mutation pattern — condition Type/Reason constants are package-local (mirrors tidepool_rails.go's own reasonTidepoolShapeCleared precedent) since this plan's file boundary does not touch api/v1alpha3/shared_types.go."

requirements-completed: [FAN-04]

# Metrics
duration: ~70min
completed: 2026-08-02
---

# Phase 59 Plan 07: Round Hosting + Four-Seam Trigger Summary

**A per-rung scratch Plan/Phase hosting-chain synthesizer (`ensureRungHostingChain`) plus a shared round-trigger (`triggerGenerateFilterRound`) wired into all four seams' `reconcilePlannerDispatch` — config gate closed leaves the single-planner path byte-identical; open resolves N, PARKS over-ceiling (never clamps), and hands the existing `expandConfigDeclaredTidepool` a valid `PlanRef` via a seed Task carrying `Tidepool{N, Reduce.Strategy=filter, Rung=<level>}`.**

## Performance

- **Duration:** ~70 min
- **Started:** 2026-08-02T02:56:00Z (approx, worktree checkout + plan/context read)
- **Completed:** 2026-08-02T03:54:00Z
- **Tasks:** 2
- **Files modified:** 7 (2 created, 5 modified)

## Accomplishments
- `ensureRungHostingChain` (new `internal/controller/hosting_chain.go`): synthesizes the minimum scratch chain per rung — plan needs nothing (target IS the Plan), phase gets one scratch Plan (`PhaseRef` = target Phase), milestone gets a scratch Phase (`MilestoneRef` = target) + a scratch Plan under it, project gets a scratch Plan with a schema-only placeholder `PhaseRef` never read by `resolveRungWinnerParent`'s "project" case. Every create is `Create` + `apierrors.IsAlreadyExists`-as-success, mirroring `expandConfigDeclaredTidepool`'s own idiom exactly; scratch CR names are deterministic off the round name so a re-reconcile creates nothing new.
- `owner.LabelGenerateFilterHost` (new label constant) marks every scratch CR; `PlanReconciler`/`PhaseReconciler.reconcilePlannerDispatch` check it FIRST and short-circuit, so a scratch anchor is never itself dispatched as a planner (T-59-07-02). Milestone/Project reconcilers need no equivalent guard — the "milestone"/"project" rungs never synthesize a scratch Milestone/Project.
- `triggerGenerateFilterRound` (also in `hosting_chain.go`): the shared config-gate + rails-ceiling + hosting-chain + seed-Task-create sequence, called from all four reconcilers immediately after their existing vendor gate check and before their single-planner envelope build. Closed gate is a true no-op (zero extra Gets beyond the map lookup); open gate resolves N (an authored `GenerateFilterRequest.N` on the seam's own Spec, when present, else the chart default), checks it against `ResolveTidepoolRails(project, level, ...)`'s ceiling for THIS level specifically (never the task-level rails `expandConfigDeclaredTidepool` checks internally), and either PARKS (stamps a new `GenerateFilterRoundParked` condition, requeues 30s, creates nothing) or proceeds to hosting-chain synthesis + seed Task creation.
- Idempotency: a deterministic seed-Task name (`tide-genfilter-<level>-<targetUID>`) is `Get`-checked FIRST, before any gate/rails/hosting-chain work — a re-reconcile after materialization is a single Get, not a re-run of the whole sequence.
- `internal/controller/hosting_chain_test.go` (new, 12 tests, plain `testing.T` + fake client, mirroring `tidepool_rails_test.go`'s Part A shape): per-rung scratch CR counts (0/1/2/1) with correct `PhaseRef`/`MilestoneRef` wiring and ownerRef target, host-marker label presence, idempotent re-run, fail-closed unknown rung, closed-gate no-op, open-gate materialization with correct `Rung`/`N`/`PlanRef`, over-maxShape park (zero Tasks created, condition stamped), re-reconcile non-doubling, and both reconcilers' scratch-host self-guard.

## Task Commits

Each task was committed atomically:

1. **Task 1: ensureRungHostingChain — per-Rung scratch chain synthesis** - `ebcfe0b1` (feat)
2. **Task 2: Four-seam round trigger at dispatch-admission (config-declared leg)** - `89d75811` (feat)

## Files Created/Modified
- `internal/controller/hosting_chain.go` (new) - `ensureRungHostingChain`, `createHostingScratchCR`, `generateFilterRoundName`, the `GenerateFilterRoundParked` condition helpers, and `triggerGenerateFilterRound`
- `internal/controller/hosting_chain_test.go` (new) - 12 tests covering both Task 1 and Task 2
- `internal/controller/plan_controller.go` - scratch-host self-guard at the top of `reconcilePlannerDispatch`; round-trigger call after the vendor gate check
- `internal/controller/phase_controller.go` - scratch-host self-guard; round-trigger call guarded on a possibly-nil `project` (this reconciler has no earlier nil-project guard)
- `internal/controller/milestone_controller.go` - round-trigger call (no self-guard needed; the milestone rung never synthesizes a scratch Milestone)
- `internal/controller/project_controller.go` - round-trigger call with `request=nil` (config-declared only, D-01: Project has no parent planner)
- `internal/owner/label.go` - new `LabelGenerateFilterHost` constant

## Decisions Made
See `key-decisions` in frontmatter. Summary: shared trigger function in `hosting_chain.go` rather than duplicated per-reconciler logic; no new reservation/wave-cap machinery at the trigger (the existing per-sibling chokepoint already covers it once the round expands); the seed Task's dispatch-content fields are documented placeholders (mirrors 59-05's own precedent) deferred to the live-proof plans; reused the codebase's established `vendorGateCheck`-shaped condition-mutation idiom rather than inventing a new one.

## Deviations from Plan

None — plan executed as written. Both tasks matched their `<action>` text. One naming adjustment made proactively (not a Rule 1-4 fix, a CLAUDE.md-mandated correction): the plan's own `<verify>` blocks cite `-run TestEnsureRungHostingChain` and `-run 'TestGenerateFilterTrigger|TestReconcilePlannerDispatch'` — test functions were named to literally match those patterns (`TestGenerateFilterTrigger_*`, `TestReconcilePlannerDispatch_*ScratchHost_*`) rather than the initially-drafted `TestTriggerGenerateFilterRound_*`/`Test*Reconciler_ScratchHost_*`, per CLAUDE.md's explicit "Go's `-run` filter silently no-ops on zero matches" convention — verified both cited verify commands actually exercise real tests before finalizing.

## Issues Encountered

- Initial test-file draft called a nonexistent `newTestScheme()` (that name is defined only in an external `package controller_test` file, invisible to this file's `package controller`); switched to the correct in-package `fakeSchemeWithAll(t)` helper (`task_controller_extracted_test.go`). Caught by `go vet` before any commit.
- `ProjectSpec.Fanout`'s type is `*FanoutConfig`, not `*FanoutSpec` as first drafted in a test fixture — corrected via a direct grep of `project_types.go` before the test ran.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- All four seams (plan/phase/milestone/project) now trigger a rails-bounded generate-and-filter round when their config gate is open, and are byte-identical to pre-Phase-59 behavior when closed — 59-08 (loop routing) can build on a real, materializing round instead of a hand-applied fixture.
- `expandConfigDeclaredTidepool` (task_controller.go) is confirmed untouched by this plan's diff (`git diff --stat` on that file is empty across both commits) — Pitfall 4 held.
- 59-09 (planner-emitted `generateFilter` request emission) can wire `phase_planner.tmpl`/`milestone_planner.tmpl`/`project_planner.tmpl` to populate `EnvelopeIn.GenerateFilterN`, which will flow into the already-authored `PlanSpec.GenerateFilter`/`PhaseSpec.GenerateFilter`/`MilestoneSpec.GenerateFilter` fields this plan already reads (`plan.Spec.GenerateFilter`, `ph.Spec.GenerateFilter`, `ms.Spec.GenerateFilter`) — no further wiring needed at the trigger.
- **Known gap (documented, not a blocker):** the seed Task's `FilesTouched`/`DeclaredOutputPaths`/`PromptPath` are schema-valid placeholders, not real dispatch content — a live rung-sibling dispatch (59-11's zero-spend kind proof, 59-12's billable proof) needs real prompt content threaded through before a candidate planner can meaningfully run. This mirrors 59-05's own `SeamSpec` placeholder precedent and is the natural next layer, not a defect in this plan's scope (unit-tested only, per phase 59's roadmap split between mechanism plans and live-proof plans).
- No blockers.

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*

## Self-Check: PASSED

- FOUND: internal/controller/hosting_chain.go
- FOUND: internal/controller/hosting_chain_test.go
- FOUND: internal/controller/plan_controller.go
- FOUND: internal/controller/phase_controller.go
- FOUND: internal/controller/milestone_controller.go
- FOUND: internal/controller/project_controller.go
- FOUND: internal/owner/label.go
- FOUND: .planning/phases/59-generate-and-filter-at-planner-seams/59-07-SUMMARY.md
- FOUND commit: `ebcfe0b1` (Task 1)
- FOUND commit: `89d75811` (Task 2)
- FOUND commit: `c03c132e` (SUMMARY)
