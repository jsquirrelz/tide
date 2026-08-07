---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 07
subsystem: budget
tags: [go, controller-runtime, kubernetes, cost-accounting, reservation-store, oversight, cull]

# Dependency graph
requires:
  - phase: 62-02
    provides: "ReservationStore.TotalReservedFor, {Milestone,Phase}Spec.Budget schema"
  - phase: 62-04
    provides: "runCullCascade five-pass cascade, cullCascadeResult, the RefundFn seam (nil)"
  - phase: 62-05
    provides: "synthesizeOversightSpan / oversightEvent (D-16 span emitter)"
provides:
  - "Task.Status.LoopStatus.CostCents wired at the executor's once-only terminal commit point"
  - "internal/budget.DescendantTaskUIDs / SubtreeSettledCents / SubtreeCommittedCents / SubtreeReservedFromJobs — per-node spend derived at read time, never cached"
  - "cullRefund — the RefundFn 62-04 left as a seam, closing OVR-01's refund leg"
affects: [62-10, 62-11, 62-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Never reuse a live field pointer into a fetched CR object across an intervening Status().Patch on the same object — the patch can replace the struct's pointer-typed sub-fields, staling the earlier pointer. Re-Get fresh immediately before each mutate-then-patch step instead."
    - "Ownership walk (Task.PlanRef -> Plan.PhaseRef -> Phase.MilestoneRef) is a distinct primitive from the dependency-closure walk (ForwardReachable) — never conflate who-owns-this with who-depends-on-this when computing spend/refund."

key-files:
  created:
    - internal/budget/subtree.go
    - internal/budget/subtree_test.go
    - internal/controller/cull_refund.go
    - internal/controller/cull_refund_test.go
  modified:
    - internal/controller/task_controller.go
    - internal/controller/task_controller_test.go
    - internal/controller/cull_cascade.go
    - internal/controller/cull_controller.go
    - cmd/manager/main.go

key-decisions:
  - "Wired LoopStatus.CostCents at exactly the 3 budget.RollUpUsage call sites inside handleJobCompletion's standard executor path (OutputValidationError, OutputPathsViolation, standard Failed/Verifying/Succeeded branch) — matching the plan's literal read_first scope and acceptance-criteria anchor (3), not the 5 additional pre-existing RollUpUsage call sites in handleTidepoolJudgeCompletion/handleTidepoolFilterCompletion/settleVerifierSpend, which are out of this plan's declared scope and remain unwired (documented as a gap below)."
  - "cullRefund is a factory function (store *budget.ReservationStore) -> cullRefundFunc, closed over the store via CullReconciler.ReservationStore — cullRefundFunc's plan-owned signature carries no store parameter of its own."
  - "Every cull_refund.go write (stampCullRefundKey, retireOwnEnvelope) re-Gets its object fresh immediately before mutating and patching rather than reusing an object/pointer captured earlier in refundSeed — a real bug during Task 3 development: reusing a field pointer captured before the CullRefundKey Status().Patch silently no-op'd the seed's own envelope retire, because the status patch replaces the struct's Spec.Budget pointer."

requirements-completed: [OVR-01, OVR-03]

duration: ~2h
completed: 2026-08-07
---

# Phase 62 Plan 07: Per-Node Spend Derivation + Cull Refund Summary

**Wired the declared-but-dead `LoopStatus.CostCents` leaf carrier, added a read-time (never-cached) subtree spend derivation over it in `internal/budget`, and used it to close cull's refund leg — culling an under-spent subtree now returns allocated-minus-spent to the nearest ancestor envelope exactly once.**

## Performance

- **Tasks:** 3 completed
- **Files modified/created:** 9 (4 new, 5 modified)

## Accomplishments

- `Task.Status.LoopStatus.CostCents` now has a real producer, closing one instance of the project's own "wired but never ran" defect class in the same phase that closes others.
- `internal/budget/subtree.go` gives per-node spend for any Milestone/Phase/Plan/Task, importable by both the manager (live `ReservationStore`) and out-of-process readers like the dashboard (`SubtreeReservedFromJobs`, mirroring `RederiveReservations`' exact Job-label scan) — with zero new cached aggregate (`make verify-no-aggregates` green).
- `cullRefund` fills the `RefundFn` seam 62-04 left nil: culling a subtree now releases every killed Task's reservation and credits allocated-minus-spent to the nearest ancestor envelope, exactly once, with a durable idempotency marker and an oversight span recording what actually moved.

## Task Commits

1. **Task 1: Wire the Task leaf settled cost** - `850cdae9` (feat)
2. **Task 2: Subtree spend derivation in internal/budget** - `15175a8a` (feat)
3. **Task 3: cullRefund — release reservations, return allocated-minus-spent, emit the span** - `22df17e5` (feat)

**Plan metadata:** (this commit) — docs: complete plan

## Files Created/Modified

- `internal/controller/task_controller.go` - Adds `task.Status.LoopStatus.CostCents += out.Usage.EstimatedCostCents` inside the same status patch that precedes each of `handleJobCompletion`'s 3 `budget.RollUpUsage` call sites (OutputValidationError, OutputPathsViolation, standard result).
- `internal/controller/task_controller_test.go` - Extends the existing envtest specs with a new `TestTaskReconciler_OnJobSucceeded_LoopStatusCostCentsAccumulates` spec (accumulate across two envelopes; no double-count on re-reconcile of a terminal Task).
- `internal/budget/subtree.go` - `DescendantTaskUIDs` (ownership walk), `SubtreeSettledCents`, `SubtreeCommittedCents` (manager-path, live `ReservationStore`), `SubtreeReservedFromJobs` (out-of-process path, mirrors `RederiveReservations`).
- `internal/budget/subtree_test.go` - 11 tests covering all four functions, including orphan-Plan exclusion and List-error propagation (fake-client interceptor).
- `internal/controller/cull_refund.go` - `cullRefund` (factory), `fetchRefundNode`/`stampCullRefundKey`/`retireOwnEnvelope`/`nearestAncestorEnvelope`/`refundSeed`.
- `internal/controller/cull_refund_test.go` - 7 tests: arithmetic + ancestor credit, measure-before-release, no-envelope-still-releases, no-ancestor-envelope-records-zero, negative-floored-to-zero, second-run-no-op, span attributes.
- `internal/controller/cull_cascade.go` - Updates `cullRefundFunc`'s type to the plan-owned signature (`res *cullCascadeResult` instead of `[]cullSeed`) and the `runCullCascade` call site to pass `&result`.
- `internal/controller/cull_controller.go` - Adds `CullReconciler.ReservationStore` field; wires `RefundFn: cullRefund(r.ReservationStore)` (was `cullCascadeOpts{}`).
- `cmd/manager/main.go` - Passes the manager's single production `reservationStore` into `CullReconciler` (same instance `TaskReconciler` receives, D-10 — no second ledger).

## Decisions Made

- **D-62-07a/b/c/d/e** (all from the plan) implemented as specified — see plan file for full rationale. No deviation from the plan's own decisions.
- **Task 1 scope**: `internal/controller/task_controller.go` contains 8 total `budget.RollUpUsage(ctx, ...)` call sites, not 3. The 3 inside `handleJobCompletion`'s standard executor path (lines matching the plan's `read_first` ranges) were wired, matching the plan's explicit acceptance-criteria anchor (`grep -c 'LoopStatus.CostCents +=' ... equals ... (currently 3)`). The other 5 — 2 in `handleTidepoolJudgeCompletion` (judge-reduce Task settlement), 2 in `handleTidepoolFilterCompletion` (generate-and-filter reduce settlement, using an aggregated multi-sibling `usage`, not a single `out.Usage`), and 1 in `settleVerifierSpend` (the level-verify loop's evaluator spend) — sit outside the plan's declared read_first scope and use materially different once-only-commit shapes (some settle via a durable marker with no adjacent Task status patch to piggyback on). Wiring them would need a new patch mechanism per site, which the plan's `<action>` text does not describe. **Documented as a known gap below**, not silently dropped.
- **cull_refund.go fresh-Get discipline**: chose to have every write step re-Get its own object rather than share a single fetched object across the stamp-then-retire sequence, after discovering (via the plan's own RED-first tests) that reusing a pointer into `Spec.Budget.AllocatedCents` captured before the `Status().Patch` call silently no-op'd the retire patch. This is the money-bug class T-62-07-01..03 exist to guard against, caught by the plan's own required tests exactly as intended.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Reused field pointer went stale across an intervening Status().Patch, silently no-op'ing the seed's own envelope retire**
- **Found during:** Task 3, first test run (`TestCullRefund_ArithmeticAndAncestorCredit` failed: `ph.Spec.Budget.AllocatedCents = 5000; want 1200`)
- **Issue:** The initial `cullRefund` design fetched the seed object once (`fetchRefundNode`), captured a `*int64` pointer into its `Spec.Budget.AllocatedCents`, used that same object for the `Status().Patch` CullRefundKey stamp, then reused the (now stale) pointer for the later Spec retire patch. `Status().Patch` replaces the object's `Spec.Budget` pointer field during its response merge, detaching the earlier-captured pointer from the object's live state — the retire mutation landed on an orphaned copy, and the resulting `client.MergeFrom` diff showed no change.
- **Fix:** Rewrote `cull_refund.go` so `fetchRefundNode` returns a plain-value snapshot (no live pointers), and `stampCullRefundKey`/`retireOwnEnvelope` each re-Get their own fresh copy of the object immediately before mutating and patching. The ancestor-credit path (`nearestAncestorEnvelope` + `patchAllocatedCents`) was already safe (single fresh Get immediately followed by its own single patch, no intervening patch on that object) and was left using the pointer-capture style.
- **Files modified:** internal/controller/cull_refund.go
- **Verification:** `TestCullRefund_ArithmeticAndAncestorCredit` and all 6 other `cull_refund_test.go` specs pass; `go test ./internal/controller/... -run 'CullRefund|CullCascade' -count=1` green.
- **Committed in:** `22df17e5` (Task 3 commit — the bug was caught and fixed before the task's commit, not as a separate follow-up)

---

**Total deviations:** 1 auto-fixed (1 bug, Rule 1)
**Impact on plan:** The fix was necessary for correctness — without it, cull would never actually retire or credit envelopes. No scope creep; the fix stayed within `cull_refund.go`.

## Issues Encountered

None beyond the deviation documented above.

## Known Gaps (documented, not silently dropped)

- **`LoopStatus.CostCents` under-counts subtree spend for tidepool judge/filter reduce Tasks and level-verify verifier dispatches.** `internal/budget.SubtreeSettledCents` sums `LoopStatus.CostCents` across every descendant Task, but 5 of the file's 8 `budget.RollUpUsage` call sites (the reduce-Task settlement in `handleTidepoolJudgeCompletion`/`handleTidepoolFilterCompletion`, and the verifier settlement in `settleVerifierSpend`) were not wired by this plan (see Decisions above). A subtree containing a tidepool round or a verified Task will under-report its true spend via `SubtreeSettledCents`/`SubtreeCommittedCents` by the amount those dispatches cost — the money is still correctly rolled up into `Project.Status.Budget.CostSpentCents` (unaffected), only the PER-NODE leaf attribution is incomplete. Flagged for a follow-up plan; not required by 62-07's literal scope or acceptance criteria.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `internal/budget.SubtreeCommittedCents`/`SubtreeReservedFromJobs` are ready for 62-10 (envelope enforcement) and 62-11 (dashboard gauge) to call without further design, per the plan's own success criteria.
- `cullRefund` is live and wired into the production `CullReconciler` — 62-08 (rescope-supersede) can extend `cullCascadeOpts.ExtraSeeds` without touching the refund seam.
- The known gap above (tidepool/verifier spend not yet in `LoopStatus.CostCents`) should be resolved before any UI/enforcement surface that claims per-node spend is exhaustive.

## Self-Check: PASSED

- All 9 created/modified files confirmed present on disk (`ls -la`).
- All 3 task commits (`850cdae9`, `15175a8a`, `22df17e5`) plus the SUMMARY doc commit (`8828a6a4`) confirmed present in `git log --oneline`.
- `go build ./...`, `go vet ./...` clean; `go test ./internal/budget/... ./internal/controller/... -count=1` green; `make verify-no-aggregates` green; `make lint` green (0 issues).

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Completed: 2026-08-07*
