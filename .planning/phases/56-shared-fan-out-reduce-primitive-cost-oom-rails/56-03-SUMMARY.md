---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 03
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, fan-out, reduce, reservation, budget, envelope]

# Dependency graph
requires:
  - phase: 56-01
    provides: "TaskSpec.Tidepool/ReduceSpec + FanoutConfig CRD surface, LabelTidepoolGroup/Role/Index/Winner label constants, ConditionTidepoolShapeParked/WaveCapHeld conditions"
provides:
  - "internal/reporter.MaterializeChildCRDs: tidepool pre-flight validation (Kind==Task, Reduce!=nil, n<=maxShape ceiling) + expansion of one logical Task child into N sibling Task CRs + 1 reduce Task CR"
  - "internal/reporter.ErrTidepoolShapeRejected / TidepoolShapeRejectedError — errors.Is/As-matchable D-10 leg-1 rejection carrying child/requestedN/ceiling"
  - "internal/reporter.MaxShapeCeilingTask / DefaultMaxShapeCeilingTask — package-level tidepool fan-out ceiling, overridden by cmd/tide-reporter from TIDE_FANOUT_MAXSHAPE_TASK"
  - "cmd/tide-reporter: relays a tidepool shape rejection onto the parent CR via the tideproject.k8s/tidepool-shape-rejected annotation before exiting exitInvariant"
  - "pkg/dispatch.NewTerminationStub: tidepool-expansion-aware ChildCount (SC2) — the manager's succession-gate projection generalizes to fanned groups with zero controller changes"
  - "internal/budget.ReservationStore.ReserveGroup — whole-shape atomic reservation helper for 56-05's admission wiring"
affects: [56-04-tidepool-rails-controller, 56-05-tidepool-admission-wiring, 56-dashboard-tidepool-badge, 57-planner-rung-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Package-level override var (MaxShapeCeilingTask) instead of a new function parameter — keeps internal/controller/dispatch_helpers.go's thin delegate and test/integration/envtest's reporter suite (both outside this plan's file boundary) on their unchanged 5-argument call signature; only cmd/tide-reporter/main.go, the one caller inside this plan, overrides it"
    - "Generic json.RawMessage probe (tidepoolProbe / tidepoolNProbe) to detect a 'tidepool' key on raw spec JSON regardless of the child's typed Go struct — used both in internal/reporter (Kind-agnostic pre-flight rejection) and pkg/dispatch (import-firewall-safe expansion counting)"
    - "Expansion lives ONLY in the stub (NewTerminationStub), never in EnvelopeOut.ChildCount/IsEnvelopeComplete — keeps the producer/reporter-side invariant (len(ChildCRDs)==ChildCount) intact while the manager's stub-consuming succession gate generalizes for free"
    - "errors.Is via Unwrap(), not a type-embedded Is() method — TidepoolShapeRejectedError.Unwrap() returns the ErrTidepoolShapeRejected sentinel so callers can either errors.Is-match generically or errors.As-extract the structured fields"

key-files:
  created: []
  modified:
    - internal/reporter/materialize.go
    - internal/reporter/materialize_test.go
    - cmd/tide-reporter/main.go
    - cmd/tide-reporter/main_test.go
    - pkg/dispatch/envelope.go
    - pkg/dispatch/envelope_test.go
    - internal/budget/reservation.go
    - internal/budget/reservation_test.go

key-decisions:
  - "Ceiling threading uses a package-level var (reporter.MaxShapeCeilingTask), not a new MaterializeChildCRDs parameter, because the function has two callers outside this plan's file boundary (internal/controller/dispatch_helpers.go's delegate, test/integration/envtest's reporter suite) that must keep compiling unchanged — the plan text explicitly offered 'a new parameter or package-level configuration' as alternatives."
  - "Tidepool detection for non-Task Kinds uses a generic json.RawMessage probe rather than typed decode, because Milestone/Phase/Plan/Wave Spec structs have no Tidepool Go field — a typed json.Unmarshal would silently swallow a planner-authored tidepool block on the wrong Kind instead of rejecting it."
  - "buildChildMembers/expandTidepool restructure the create loop to return []client.Object per child (usually length 1, N+1 for a tidepool Task) rather than forking a parallel materialization path — every member still flows through the same stampParentRef/StampProjectLabel/EnsureOwnerRef/Create(AlreadyExists-ok) sequence."

requirements-completed: [FAN-01, FAN-02]

# Metrics
duration: 50min
completed: 2026-07-23
---

# Phase 56 Plan 03: Tidepool Materialization + Expansion-Aware ChildCount + ReserveGroup Summary

**MaterializeChildCRDs now expands one planner-emitted tidepool Task child into N sibling Task CRs + 1 reduce Task CR with reject-before-create maxShape enforcement, NewTerminationStub's ChildCount is expansion-aware so the existing plan_controller succession gate generalizes with zero controller changes, and ReservationStore gained a whole-shape ReserveGroup helper for 56-05's admission wiring.**

## Performance

- **Duration:** ~50 min
- **Started:** 2026-07-23T16:20:00Z (approx)
- **Completed:** 2026-07-23T17:06:00Z
- **Tasks:** 2
- **Files modified:** 8 (0 created, 8 modified)

## Accomplishments
- `internal/reporter.MaterializeChildCRDs` pre-flight-validates every child for a tidepool block (Kind must be Task, Reduce must be non-nil, N must be <= the configured maxShape ceiling) BEFORE any K8s Create call, aborting the whole batch on violation (D-10 leg 1: reject, never clamp)
- A valid tidepool Task child expands into `<name>-s0`..`<name>-s<N-1>` sibling Task CRs (Tidepool stripped, group/role/index labels) plus one `<name>` reduce Task CR (full Tidepool spec retained, `dependsOn` extended with every sibling, group/role labels) — the reduce keeps the logical name so downstream `dependsOn` references resolve with zero rewriting
- `cmd/tide-reporter` resolves the maxShape ceiling from `TIDE_FANOUT_MAXSHAPE_TASK` (compiled default 5 on unset/garbage) and, on rejection, patches the parent CR with a `tideproject.k8s/tidepool-shape-rejected` annotation carrying `{child, requestedN, ceiling}` before exiting `exitInvariant` — the rejection is never swallowed into a silent success
- `pkg/dispatch.NewTerminationStub`'s `ChildCount` now counts a tidepool Task child as `n+1` (siblings + reduce) instead of 1, so the existing `plan_controller.go` `ChildCount`-gated succession check (`internal/controller/plan_controller.go:933-961`) generalizes to fanned groups with **zero controller code changes** — confirmed live by re-running the full envtest controller suite
- `internal/budget.ReservationStore.ReserveGroup(estimates map[string]int64)` reserves an entire tidepool group's cost estimates in one atomic call (one `Reserve` per member inside a single function body — no new locking needed since `sync.Map` is process-local); documented that `RederiveReservations` needs zero new logic because dispatched siblings/reduce are ordinary task Jobs with their own `task-uid` label

## Task Commits

Each task was committed atomically:

1. **Task 1: Tidepool pre-flight + expansion in MaterializeChildCRDs, reporter rejection relay** - `055fef51` (feat)
2. **Task 2: Expansion-aware stub ChildCount + ReserveGroup helper** - `eee0b692` (feat)

## Files Created/Modified
- `internal/reporter/materialize.go` - tidepool pre-flight validation (`ErrTidepoolShapeRejected`/`TidepoolShapeRejectedError`, `MaxShapeCeilingTask`/`DefaultMaxShapeCeilingTask`, `tidepoolProbe`), `buildChildMembers`/`expandTidepool` expansion helpers
- `internal/reporter/materialize_test.go` - 5 new tidepool tests: 4-CR expansion shape + labels + dependsOn, over-ceiling reject-before-create, non-Task-Kind reject, nil-reduce reject, idempotent re-run
- `cmd/tide-reporter/main.go` - `resolveFanoutMaxShapeTask` (env → ceiling resolution), `annotateTidepoolShapeRejection` (parent-CR annotation patch), wired into the materialize call site
- `cmd/tide-reporter/main_test.go` - annotation-relay test + 4-case env-var ceiling resolution table test
- `pkg/dispatch/envelope.go` - `childExpansionCount`/`expandedChildCount`/`tidepoolNProbe` helpers, `NewTerminationStub` now calls `expandedChildCount` instead of `len(out.ChildCRDs)`, updated `TerminationStub.ChildCount` doc comment
- `pkg/dispatch/envelope_test.go` - 3 new ChildCount tests: 6-count expansion (2 plain + 1 tidepool n=3), no-tidepool regression guard, malformed-tidepool (n<2) fallback-to-1
- `internal/budget/reservation.go` - `ReserveGroup` method + `RederiveReservations` doc update documenting the tidepool self-healing rederivation path
- `internal/budget/reservation_test.go` - `ReserveGroup` basic/idempotent/nil-receiver tests + a tidepool-sibling-Job rederivation regression test

## Decisions Made
- Package-level `MaxShapeCeilingTask` var (not a new `MaterializeChildCRDs` parameter) so the function's two other callers — `internal/controller/dispatch_helpers.go`'s thin delegate and `test/integration/envtest`'s reporter suite, both outside this plan's file boundary and outside the parallel-executor's stay-in-scope constraint — keep their unchanged 5-argument call signature. Only `cmd/tide-reporter/main.go` overrides it.
- Non-Task-Kind tidepool detection uses a generic `json.RawMessage` probe (`tidepoolProbe` in materialize.go, `tidepoolNProbe` in envelope.go) rather than typed decode, because Milestone/Phase/Plan/Wave spec structs have no `Tidepool` Go field — a typed unmarshal would silently drop a misplaced tidepool block instead of rejecting it.
- `errors.Is` support implemented via `TidepoolShapeRejectedError.Unwrap() → ErrTidepoolShapeRejected`, not a type-embedded `Is()` method — lets callers either generically match the sentinel or `errors.As`-extract the structured `ChildName`/`RequestedN`/`Ceiling` fields from the same returned error value.

## Deviations from Plan

None - plan executed exactly as written. The plan explicitly offered "a new parameter or package-level configuration" for the maxShape ceiling threading (materialize.go's `<action>`); package-level configuration was chosen for the reason above, which is squarely inside the plan's stated discretion, not a deviation.

## Issues Encountered
- `cmd/tide-demo-init` failed `go build ./...` on a gitignored `//go:embed all:fixture` directory not yet materialized in this fresh worktree — pre-existing, unrelated to this plan; resolved by running `make demo-fixture` (the documented prerequisite), matching 56-01's identical note.
- `setup-envtest`/`golangci-lint` binaries were not pre-installed in this worktree; `make setup-envtest` and `make lint`'s custom golangci-lint build both downloaded cleanly (network access confirmed available), mirroring 56-01's tooling note.
- Two rounds of `make lint` line-length (`lll`, 120-char limit) + one `gofmt` fix were needed on the newly-added `annotateTidepoolShapeRejection` function and a test file; both fixed inline, final `make lint` run is clean (0 issues).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- `TidepoolShapeRejectedError`/`ErrTidepoolShapeRejected` and the `tideproject.k8s/tidepool-shape-rejected` annotation are ready for 56-04's manager-side controller to consume and turn into a synthetic re-plan finding.
- `ReserveGroup` is ready for 56-05's admission-time wiring (whole-shape reservation at tidepool group materialization).
- The expansion-aware `NewTerminationStub` and the untouched `plan_controller.go` `ChildCount` gate together prove SC2 (the succession gate generalizes with zero controller changes) — no further controller work needed for basic tidepool succession.
- `MaxShapeCeilingTask` currently only reads from `TIDE_FANOUT_MAXSHAPE_TASK` via `cmd/tide-reporter`; 56-04 is expected to wire the manager to stamp this env var onto the reporter container from `ResolveTidepoolRails` (noted in materialize.go's doc comments).
- No blockers. `go build ./...`, `go vet`, `make lint` (0 issues), the four plan-scoped packages (`internal/reporter`, `cmd/tide-reporter`, `pkg/dispatch`, `internal/budget`), the full `internal/controller` envtest suite (`TestControllers`, confirming zero regression in the ChildCount gate), and `test/integration/envtest` are all green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 8 modified files verified present on disk; all 3 commit hashes (`055fef51`, `eee0b692`, `b1806b78`) verified present in `git log --oneline --all`. No missing items.
