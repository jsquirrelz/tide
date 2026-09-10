---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 05
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, fan-out, rails, budget, dispatch-admission]

# Dependency graph
requires:
  - phase: 56-02
    provides: "ResolveTidepoolRails precedence resolver + FanoutDefaults threaded into TaskReconcilerDeps"
  - phase: 56-03
    provides: "reporter.MaterializeChildCRDs tidepool pre-flight + expansion (expandTidepool), budget.ReservationStore.ReserveGroup, expansion-aware ChildCount"
provides:
  - "internal/controller/tidepool_rails.go: tidepoolShapeGateCheck (D-10 leg 2 benign park), tidepoolWaveCapCheck (D-10 leg 3 / D-12 whole-group hold), ensureTidepoolGroupReservation (D-13 whole-shape reservation, routes refusal through the EXISTING ConditionBudgetBlocked)"
  - "internal/reporter.ExpandTidepool (exported from the former unexported expandTidepool) — one expansion implementation shared by both the reporter (planner path) and internal/controller (config-declared path)"
  - "TaskReconciler.expandConfigDeclaredTidepool — controller-initiated tidepool materialization for a directly-authored Spec.Tidepool Task (D-01's second shape source; Phase 57 shadow-pair entry point)"
  - "gateChecks wiring: LabelTidepoolRole=sibling Tasks run tidepoolWaveCapCheck + ensureTidepoolGroupReservation immediately after checkDispatchHolds, before the generic per-task BUDGET-03 recheck"
affects: [56-06-tidepool-readiness-quorum-reduce, 56-07-judge-reduce-git-writer, 57-planner-rung-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "tidepoolShapeGateCheck mirrors unsupported_vendor.go's vendorGateCheck shape verbatim (idempotent set/clear condition helpers + Status().Patch + nil-safe recorder event), specialized to *Task since tidepool is Task-scoped only"
    - "tidepoolWaveCapCheck does ONE List (LabelTidepoolRole=sibling, namespace + optional project-label scoped) and partitions results in-process into groupN (this task's own group, any status) vs otherNonTerminal (other groups, non-terminal only) rather than two separate List calls"
    - "ensureTidepoolGroupReservation's insufficient-headroom refusal reuses the EXISTING ConditionBudgetBlocked/ReasonBudgetCapReached (Pitfall 8 discipline) via a local setTidepoolGroupBudgetBlocked helper, never a new tidepool-specific budget condition"
    - "Sibling admission gate skips the generic single-task BUDGET-03 reservation-headroom recheck once the whole-group reservation succeeds, to avoid double-counting the sibling's own estimate against the cap"
    - "expandConfigDeclaredTidepool builds a clean ObjectMeta-stripped 'base' Task (Namespace + Spec DeepCopy only) before calling reporter.ExpandTidepool, so the live reconciled object's UID/ResourceVersion never leaks onto a DeepCopy'd sibling and breaks Create"

key-files:
  created:
    - internal/controller/tidepool_rails.go
    - internal/controller/tidepool_rails_test.go
  modified:
    - internal/controller/task_controller.go
    - internal/reporter/materialize.go

key-decisions:
  - "Exported internal/reporter's unexported expandTidepool to ExpandTidepool (Rule 3 blocking-issue auto-fix, file outside this plan's declared files_modified) so the config-declared controller path reuses the EXACT same sibling-naming/labeling implementation the planner path already uses — the plan's own action text required 'one expansion implementation, two callers,' which is unreachable without exporting it. Verified: 56-04 (the parallel sibling plan) does not touch internal/reporter/materialize.go — zero collision risk."
  - "tidepoolWaveCapCheck and ensureTidepoolGroupReservation each perform their own List/Get calls rather than threading a shared groupN/siblings-list parameter between them — simpler call sites, self-contained functions, negligible extra List cost against a Task CRD list."
  - "The sibling admission gate (gateChecks) short-circuits straight to checkReadinessGates on passing both tidepool rails, skipping the Task-only legacy BudgetExceeded fallback and BUDGET-03 headroom recheck below it — both of those already-committed reservation into the group's ReserveGroup call, so re-running the generic per-task HasHeadroom check would double-count the same estimate against the cap."
  - "Local unexported Reason string constants (reasonTidepoolShapeCleared, reasonTidepoolWaveCapCleared) live in tidepool_rails.go rather than api/v1alpha3/shared_types.go, since metav1.Condition.Reason is a free-form string (not CRD-enum constrained) and shared_types.go is outside this plan's declared file boundary."

requirements-completed: [FAN-02]

# Metrics
duration: ~70min
completed: 2026-07-23
---

# Phase 56 Plan 05: Tidepool Dispatch-Admission Rails Summary

**Three independently-diagnosable dispatch-admission gates (shape park, aggregate-cap hold, whole-group budget reservation) plus the controller-side config-declared expansion path that makes the second tidepool shape source (D-01) real — over-limit shapes now refuse/park/hold at dispatch time, never via OOM.**

## Performance

- **Duration:** ~70 min
- **Started:** 2026-07-23T17:35:00Z (approx)
- **Completed:** 2026-07-23T18:45:00Z (approx)
- **Tasks:** 2
- **Files modified:** 4 (2 created, 2 modified)

## Accomplishments
- `tidepoolShapeGateCheck`: config-declared tidepool shape over the resolved `maxShape` parks benignly (`ConditionTidepoolShapeParked`/`TidepoolOverMaxShape`) with zero sibling CRs ever created — re-resolves cleanly on ceiling raise, never sticky-Failed
- `tidepoolWaveCapCheck`: a group whose siblings would push the project's in-flight fanned-sibling count past the resolved aggregate cap holds the WHOLE group (`ConditionTidepoolWaveCapHeld`/`TidepoolWaveCapExceeded`) — never a partial admission, clears once other groups' siblings drain to terminal
- `ensureTidepoolGroupReservation`: whole-shape reservation (N siblings + reduce, judge-strategy reduce counted, quorum-strategy reduce zero-cost) completes before the first group member's Job exists; insufficient headroom routes through the EXISTING `ConditionBudgetBlocked`/`ReasonBudgetCapReached` — no new condition type
- `expandConfigDeclaredTidepool` (task_controller.go): a directly-authored `Spec.Tidepool` Task with no group label is expanded via the SAME `reporter.ExpandTidepool` helper the planner path uses — shape-gated first, then N sibling Tasks created and the authored Task patched into the group's reduce (labels + dependsOn)
- Sibling dispatch admission wired into `gateChecks` immediately after `checkDispatchHolds`: wave-cap check then group reservation, short-circuiting past the generic per-task budget recheck to avoid double-counting
- Wave 0 coverage: 14 plain Go unit tests (fake client, Set/Idempotent/Clear/NilSafe shape) for the three rails functions + 3 Ginkgo envtest specs (real Reconcile against a live envtest apiserver) proving expansion, shape-park-then-ceiling-raise, and wave-cap-hold-then-drain-then-Job-creation

## Task Commits

Each task was committed atomically:

1. **Task 1: tidepool_rails.go — shape park, aggregate-cap hold, ensure-group-reservation** - `f3191f63` (feat)
2. **Task 2: task_controller wiring — config-declared expansion + admission ordering** - `4feaaf81` (feat)

## Files Created/Modified
- `internal/controller/tidepool_rails.go` (new) - the three gate functions, their idempotent set/clear condition helpers, and message formatters
- `internal/controller/tidepool_rails_test.go` (new) - 14 plain Go unit tests (Task 1) + 2 Ginkgo `Describe` blocks with 3 `It` specs (Task 2)
- `internal/controller/task_controller.go` - `expandConfigDeclaredTidepool` method + its Reconcile-step-5 wiring; sibling-role rails wiring in `gateChecks`
- `internal/reporter/materialize.go` - exported `expandTidepool` → `ExpandTidepool` (one call-site update in `buildChildMembers`)

## Decisions Made
- Exported `reporter.ExpandTidepool` so the config-declared controller path reuses the planner path's exact sibling-naming/labeling logic — documented as a Rule 3 deviation below since `internal/reporter/materialize.go` sits outside this plan's declared `files_modified`.
- `tidepoolWaveCapCheck`/`ensureTidepoolGroupReservation` each self-contain their own List/Get calls rather than threading a shared members-list parameter — simpler, independently testable functions.
- Sibling admission short-circuits straight to `checkReadinessGates` after passing both tidepool gates, skipping the legacy BudgetExceeded fallback and the generic BUDGET-03 headroom recheck (both already covered by the group's atomic `ReserveGroup`).
- New Reason strings for the two "cleared" condition transitions (`TidepoolShapeCleared`, `TidepoolWaveCapCleared`) are local unexported constants in `tidepool_rails.go`, not added to `api/v1alpha3/shared_types.go` (outside this plan's file boundary; `metav1.Condition.Reason` is a free-form string with no CRD-schema enum constraint, so this is safe).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Exported `internal/reporter.expandTidepool` → `ExpandTidepool`, a file outside this plan's declared `files_modified`**
- **Found during:** Task 2
- **Issue:** Task 2's action text explicitly requires reusing "the shared expansion logic from 56-03 (export a helper from internal/reporter if needed rather than duplicating naming/label rules — one expansion implementation, two callers)". The plan's own frontmatter `files_modified` list, however, names only `internal/controller/tidepool_rails.go`, `internal/controller/tidepool_rails_test.go`, and `internal/controller/task_controller.go` — omitting `internal/reporter/materialize.go`, which is where the function to export actually lives. Duplicating the sibling-naming/label rules inline in `task_controller.go` instead would have directly violated the plan's own explicit instruction and created a second implementation that could silently drift from the planner path's behavior.
- **Fix:** Renamed the unexported `expandTidepool` to exported `ExpandTidepool` in `internal/reporter/materialize.go` (same body, expanded doc comment describing the two-caller contract and the ObjectMeta-cleanliness requirement), updated the one internal call site in `buildChildMembers`, and called it from a new `expandConfigDeclaredTidepool` method in `task_controller.go`.
- **Files modified:** `internal/reporter/materialize.go` (in addition to the plan-named files)
- **Verification:** Confirmed the parallel sibling plan (56-04, running concurrently in wave 3) does not list or touch `internal/reporter/materialize.go` in its own `files_modified` — zero merge-collision risk. `go build ./...`, `go vet ./...`, and the full `internal/reporter`/`cmd/tide-reporter` test suites pass unchanged.
- **Committed in:** `4feaaf81` (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (Rule 3 — blocking, required to fulfill the plan's own explicit "one implementation, two callers" instruction)
**Impact on plan:** Necessary to satisfy Task 2's stated intent without duplicating logic. No scope creep beyond the rename + one call-site update + doc-comment expansion; no new behavior in `internal/reporter`.

## Issues Encountered
- `cmd/tide-demo-init` fails a bare `go build ./...` on a gitignored `//go:embed all:fixture` directory not yet materialized in this fresh worktree — pre-existing, unrelated to this plan (same issue 56-01/56-02/56-03 documented); resolved via `make demo-fixture` before running full builds/lint.
- `setup-envtest`/`golangci-lint` binaries were not pre-installed in this worktree; both downloaded cleanly via `make setup-envtest` / `make golangci-lint`.
- A pre-existing `golangci-lint` `goconst` finding on `dispatch_helpers.go:431` (`"anthropic"` string repeated 8×) surfaced in one lint invocation scoped narrowly to `./internal/controller/...` — confirmed pre-existing and unrelated to this plan's changes (present with or without my diff; `dispatch_helpers.go` is untouched by this plan) via a controlled comparison. Left unfixed per the scope-boundary rule (do not fix issues outside the current task's files). A subsequent full `./internal/controller/... ./internal/reporter/... ./cmd/tide-reporter/...` lint run reported 0 issues.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Both tidepool shape sources (planner-materialized via `reporter.MaterializeChildCRDs`, and config/controller-declared via `expandConfigDeclaredTidepool`) now converge on identical labeled groups (`LabelTidepoolGroup`/`LabelTidepoolRole`/`LabelTidepoolIndex`), and every sibling's dispatch is gated by the same rails regardless of source.
- 56-06 (tidepool readiness + quorum reduce, wave 4) can build `computeTidepoolReadiness` directly on top of the group labels this plan establishes — no readiness/reduce-dispatch logic was implemented here (explicitly out of scope, confirmed against 56-06-PLAN.md's own file boundary).
- `ExpandTidepool`'s ObjectMeta-cleanliness contract (documented in its doc comment) is the one thing Phase 57's shadow-pair controller-initiated N=2 caller must also honor — never pass a live, already-persisted Task as `base`.
- No blockers. `go build ./...`, `go vet ./...`, `make verify-dag-imports`, `make verify-dispatch-imports`, the full `internal/controller` envtest suite (`TestControllers`, 297 specs, 198s, all green including the 3 new tidepool-rails specs), `internal/reporter`/`cmd/tide-reporter`/`pkg/dispatch`/`internal/budget` unit suites, and `golangci-lint run ./internal/controller/... ./internal/reporter/... ./cmd/tide-reporter/...` (0 issues) are all green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 4 created/modified files verified present on disk (`internal/controller/tidepool_rails.go`, `internal/controller/tidepool_rails_test.go`, `internal/controller/task_controller.go`, `internal/reporter/materialize.go`); both commit hashes (`f3191f63`, `4feaaf81`) verified present in `git log --oneline --all`. No missing items.
