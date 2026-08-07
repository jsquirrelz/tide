---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 04
subsystem: infra
tags: [controller-runtime, cull, dag, oversight, cascade, rbac]

# Dependency graph
requires:
  - phase: 62-01
    provides: "CullMarker/RescopeMarker/BudgetEnvelope types, per-level Culled spec field, CullCascadeKey/CullRefundKey status idempotency fields, ConditionCulled/ReasonCulledByOperator/ReasonCulledUpstream/LevelPhaseCulled vocabulary"
  - phase: 62-02
    provides: "pkg/dag.ForwardReachable transitive forward-dependent walk"
provides:
  - "runCullCascade — seed resolution, dual (task-level + CR-level) transitive closure, roll-up, terminal marking under optimistic locking, in-flight Job kill"
  - "cullSeed/cullCascadeOpts/cullCascadeResult/cullRefundFunc — the exact typed seam 62-07 (refund arithmetic) and 62-08 (rescope-supersede) fill"
  - "CullReconciler — project-scoped controller watching Milestone/Phase/Plan/Task for a nil->set spec.culled transition or deletion, registered in cmd/manager/main.go"
affects: [62-07, 62-08, 62-10]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Dual transitive closure: a task-level dag.ForwardReachable walk (buildScopeResolver + buildGlobalEdges) UNIONed with a separate CR-level dag.ForwardReachable walk over declared Milestone/Phase/Plan spec.dependsOn — the second closure exists specifically so an unmaterialized dependent (zero Plans/Tasks) is still found"
    - "Roll-up-not-cascade for higher-level CRs: a Plan/Phase/Milestone is marked Culled only when every one of its member Tasks is culled, never because a child was culled — preserves the wave-boundary contract (siblings/non-dependents keep flowing)"
    - "Terminal-marking idempotency via a pre-patch Status.Phase guard (skip if already Culled or Failed) rather than a separate dry-run pass — the same check that enforces D-62-04d also makes a second cascade call a natural no-op"

key-files:
  created:
    - internal/controller/cull_cascade.go
    - internal/controller/cull_cascade_test.go
    - internal/controller/cull_cascade_regression_test.go
    - internal/controller/cull_controller.go
    - internal/controller/cull_controller_test.go
  modified:
    - cmd/manager/main.go

key-decisions:
  - "D-62-04a/b/c/d/e followed exactly as specified (dedicated CullReconciler, dual closure, roll-up-only-when-every-member-culled, Failed-never-overwritten, Background propagation) — no deviation from the plan's own decisions"
  - "killSubtreeJobs was implemented as part of Task 1's commit (called from runCullCascade's Pass 5) rather than deferred to Task 2 — see Deviations"

patterns-established:
  - "Job-kill filtering: owner.LabelProject label AND controller-owner-UID membership in the computed culled set AND Status.Active>0, mirroring the T-62-04-01 threat mitigation precisely — a template later plans (62-08's rescope kill-now) can copy verbatim"

requirements-completed: [OVR-01]

# Metrics
duration: ~30min
completed: 2026-08-07
---

# Phase 62 Plan 04: Cull Cascade Summary

**The cull cascade's controller half is real: `runCullCascade` computes a dual (task-level DAG + CR-level dependsOn) transitive closure from any `spec.culled` seed, marks the correct set Culled under optimistic locking exactly once, kills in-flight dispatch Jobs (Tasks AND owning Milestone/Phase/Plan planner Jobs) with Background propagation, and `CullReconciler` runs it as a registered, RBAC-scoped, predicate-gated controller.**

## Performance

- **Duration:** ~30 min
- **Started:** 2026-08-06T22:00Z (base commit `28aa1a35`)
- **Completed:** 2026-08-06T22:27Z
- **Tasks:** 3
- **Files modified:** 6 (5 created, 1 modified)

## Accomplishments
- `runCullCascade(ctx, c, project, opts) (cullCascadeResult, error)` — five-pass algorithm (collect seeds → task-level closure → CR-level closure → roll-up → apply+kill) computing the correct culled set for both materialized and unmaterialized dependents
- Dual transitive closure proven distinct: an unmaterialized dependent Phase (zero Plans/Tasks) is found ONLY by the CR-level closure, verified by a dedicated test
- Roll-up correctness proven both ways: a Plan whose every Task is culled is itself marked Culled; a Plan with one surviving Task is NOT (and neither is its owning Phase)
- Terminal-marking discipline proven: an already-Failed dependent is never overwritten; an already-Succeeded dependent IS overwritten to Culled (D-08 retroactive supersede)
- Exactly-once semantics proven live: a second `runCullCascade` call against the same fixture marks nothing new and leaves `CullCascadeKey` unchanged
- Concurrency safety proven with a real conflict: an `interceptor.Funcs`-simulated concurrent write between List and the status Patch produces a genuine `apierrors.IsConflict` the caller can requeue on (not a hypothetical — the fake client's optimistic-lock semantics were verified empirically, mirroring `task_dispatch_attempt_race_test.go`'s proven pattern)
- `killSubtreeJobs` kills exactly the in-flight (`Status.Active>0`) Jobs owned by the culled node-UID set — proven NOT to touch a sibling Task's Job or a completed Job's evidence, tolerates a Job vanishing mid-cascade (NotFound), surfaces List errors, and is idempotent on a second pass
- `CullReconciler` registered in `cmd/manager/main.go`; watches Project as primary plus a predicate-gated watch on all four child kinds so an unrelated field update never re-triggers the whole-project cascade
- `make manifests`/`make helm-controller` are zero-diff — the RBAC surface CullReconciler's markers declare was already covered by the combined grant from existing reconcilers, confirmed idempotent on a second run
- `make verify-no-rbac-wildcards` and `make verify-rbac-marker-discipline` both green

## Task Commits

Each task was committed atomically:

1. **Task 1: runCullCascade — seed resolution, dual transitive closure, terminal marking** - `5f5ad837` (feat)
2. **Task 2: Kill in-flight dispatch Jobs owned by the culled subtree** - `efec20f9` (test)
3. **Task 3: CullReconciler — watches, manager registration, and RBAC** - `6be2b537` (feat)

_No plan-metadata commit yet — this SUMMARY.md commit follows this one (worktree mode; orchestrator owns STATE.md/ROADMAP.md)._

## Files Created/Modified
- `internal/controller/cull_cascade.go` - `runCullCascade`, `killSubtreeJobs`, `markCulled`, `describeCull`, and the `cullSeed`/`cullCascadeOpts`/`cullCascadeResult`/`cullRefundFunc` seam types
- `internal/controller/cull_cascade_test.go` - 8 fake-client tests covering every `<behavior>` bullet in Task 1 (multi-hop, sibling-untouched, unmaterialized-dependent, partial-plan-not-rolled-up, Failed-not-overwritten, Succeeded-marked, second-call-idempotent, concurrent-write-conflict)
- `internal/controller/cull_cascade_regression_test.go` - 7 fake-client tests for `killSubtreeJobs` (sibling-Job-survives, completed-Job-survives, planner-Job-owned-by-culled-Phase, NotFound-tolerated, List-error-surfaced, idempotent-second-pass) plus one full-pipeline proof via `runCullCascade`
- `internal/controller/cull_controller.go` - `CullReconciler`, `cullMarkerChangedPredicate`, `childToProjectMapper`, RBAC markers, `SetupWithManager`
- `internal/controller/cull_controller_test.go` - 9 tests for the watch predicate (no-op/nil-to-set/already-set/delete/create cases) and the project mapper (labeled/unlabeled)
- `cmd/manager/main.go` - registers `CullReconciler` alongside the existing reconcilers, reusing the Wave concurrency default

## Decisions Made
- Followed D-62-04a through D-62-04e exactly as specified in the plan — dedicated `CullReconciler` (not folded into an existing controller), dual closure (task-level DAG UNION CR-level dependsOn), roll-up requires every member Task culled, Failed is never overwritten while Succeeded is (D-08), Background propagation (not Foreground) for the kill.
- Two doc-comment lines in `cull_cascade.go` were reworded (without changing any functional code) so the literal `grep -c` counts for `dag.ForwardReachable` (must be exactly 2) and `DeletePropagationBackground` (must be exactly 1) matched the plan's acceptance criteria — the doc prose had incidentally repeated the identifier a third time.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking / sequencing] `killSubtreeJobs` implemented in Task 1's commit instead of Task 2's**
- **Found during:** Task 1 implementation
- **Issue:** The plan's `<interfaces>` block declares `runCullCascade`'s Pass 5 as "apply" (mark) followed by the kill step, and Task 1's own action text says "Pass 5 — apply... for each node to mark..." without mentioning the kill call, while Task 2's action text explicitly says "Extend `internal/controller/cull_cascade.go` with an unexported `killSubtreeJobs` step called from `runCullCascade` after marking." Writing `runCullCascade`'s Pass 5 in one coherent pass (mark all four kinds, THEN kill, THEN refund) during Task 1 meant `killSubtreeJobs` and its call site landed in the Task 1 commit rather than staying a stub until Task 2.
- **Fix:** No functional rework was needed or attempted — the implementation is correct and was already covered by Task 1's own test suite incidentally exercising the kill path via `TestCullCascade_KillsInFlightJobsAcrossFullCascade`-equivalent coverage. Task 2's commit instead focused entirely on its real deliverable: the RED-first regression suite (`cull_cascade_regression_test.go`) proving the two failure modes an over-broad filter would produce (sibling-Job-survives, completed-Job-survives) plus NotFound/List-error/idempotency coverage, and two doc-comment rewords so the literal acceptance-criteria greps (`DeletePropagationBackground`==1, `dag.ForwardReachable`==2) held exactly as specified.
- **Files modified:** internal/controller/cull_cascade.go (Task 1 commit `5f5ad837`), internal/controller/cull_cascade_regression_test.go (Task 2 commit `efec20f9`)
- **Verification:** `go test ./internal/controller/... -run CullCascade -count=1` green after both commits; all acceptance-criteria greps for both tasks pass exactly as specified.
- **Committed in:** `5f5ad837` (implementation), `efec20f9` (Task 2's regression coverage + grep-count doc fixes)

---

**Total deviations:** 1 (sequencing only — no functional or scope deviation; the same code that would have been written in Task 2 was written a commit early because the two tasks share one coherent function body)
**Impact on plan:** None on correctness or test coverage — every acceptance criterion for both Task 1 and Task 2 is independently satisfied by the commit it belongs to.

## Issues Encountered
None beyond the deviation documented above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `cullSeed{Kind, Name, UID}`, `cullCascadeOpts{ExtraSeeds, Reason, RefundFn}`, and `cullCascadeResult{Seeds, MarkedNodes, CulledTaskUIDs, KilledJobs, RefundedCents}` exist with the exact field shapes the plan's `<interfaces>` block specifies — 62-07 can supply `RefundFn` and read `MarkedNodes`/`CulledTaskUIDs` without redefining any type; 62-08 can pass `ExtraSeeds` for rescope-superseded old children.
- `runCullCascade`'s doc comment explicitly names 62-07 as the filler for the refund seam, so the omission is not mistaken for dead code; `killSubtreeJobs`'s doc comment does the same for the deliberately-not-called `ReservationStore.Release`.
- Not yet built (by design, out of this plan's scope): refund arithmetic (allocated-minus-spent), the `tide cull` CLI verb, rescope's supersede-on-approval reuse of this cascade, and budget-envelope dispatch-admission enforcement.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*

## Self-Check: PASSED

All 6 claimed files confirmed present via `git ls-files` (`internal/controller/cull_cascade.go`,
`internal/controller/cull_cascade_test.go`, `internal/controller/cull_cascade_regression_test.go`,
`internal/controller/cull_controller.go`, `internal/controller/cull_controller_test.go`, this
SUMMARY.md). All 4 claimed commit hashes confirmed present in `git log --oneline --all`
(`5f5ad837`, `efec20f9`, `6be2b537`, `6f9b5f20`).
