---
phase: 62-oversight-command-surface-full-loop-observability-provenance
plan: 02
subsystem: infra
tags: [dag, budget, otel, opentelemetry, oversight, tidepool]

# Dependency graph
requires:
  - phase: 62 (this phase, prior context plans)
    provides: 62-CONTEXT.md / 62-RESEARCH.md / 62-PATTERNS.md design decisions (D-62-02a/b/c)
provides:
  - pkg/dag.ForwardReachable — transitive forward-dependent walk over the global execution DAG
  - (*budget.ReservationStore).TotalReservedFor — subtree-scoped reservation read
  - pkg/otelai.OversightEvent — oversight-command span attribute builder
  - pkg/otelai.TidepoolGroup — tidepool sibling-group span correlator
affects: [62-04, 62-05, 62-07, 62-10]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Pure leaf primitives land once, ahead of consumers, to prevent independently-maintained duplicate walks"
    - "Subtree-scoped reads are read-only narrowings of an existing single-ledger accessor, never a second store"

key-files:
  created:
    - pkg/dag/reachability.go
    - pkg/dag/reachability_test.go
  modified:
    - internal/budget/reservation.go
    - internal/budget/reservation_test.go
    - pkg/otelai/attrs.go
    - pkg/otelai/attrs_test.go

key-decisions:
  - "D-62-02a: ForwardReachable answers 'who depends on this node' (DAG walk); subtree spend is a separate ownership-hierarchy walk owned by 62-07 — not conflated"
  - "D-62-02b: sibling-group correlation is a first-class tide.tidepool.* attribute family, never an overload of loop.parent_run_id"
  - "D-62-02c: TotalReservedFor reads the existing sync.Map-backed ReservationStore via ReservedFor; no second ledger"

patterns-established:
  - "ForwardReachable mirrors ComputeWaves' doc-comment conventions (edge direction, O(V+E), derived-not-cached) for a second pkg/dag algorithm"
  - "OversightEvent/TidepoolGroup extend the existing tide.* const block and FailureDetail/LoopAttributes omit-when-empty shape rather than introducing a new attribute-builder style"

requirements-completed: [OVR-01, OVR-03, OBS-06]

# Metrics
duration: ~10min
completed: 2026-08-07
---

# Phase 62 Plan 02: Oversight/Provenance Leaf Primitives Summary

**Landed `dag.ForwardReachable` (BFS transitive-dependent walk), `ReservationStore.TotalReservedFor` (deduplicated subtree-scoped reservation read), and the `otelai.OversightEvent`/`otelai.TidepoolGroup` span-attribute builders — the three pure, dependency-free primitives every later Oversight/provenance plan (62-04/05/07/10) consumes.**

## Performance

- **Duration:** ~10 min
- **Started:** 2026-08-06T21:30Z (base commit `1aaa5bd3`)
- **Completed:** 2026-08-07T01:37Z
- **Tasks:** 3 (each RED→GREEN, 6 commits total)
- **Files modified:** 6 (2 created, 4 modified)

## Accomplishments
- `pkg/dag.ForwardReachable(edges, seeds) []NodeID` — deterministic, cycle-safe, multi-hop BFS forward closure; zero imports beyond `sort`, `make verify-dag-imports` confirms the DAG-05 firewall holds
- `(*budget.ReservationStore).TotalReservedFor(taskUIDs) int64` — dedup-before-sum subtree read against the SAME `sync.Map` ledger every dispatch path uses; guards the exact Phase-56 D-13 double-count class by construction
- `pkg/otelai.OversightEvent(node, verb, refundCents)` and `pkg/otelai.TidepoolGroup(group, role, index)` — six new `tide.*` const keys plus two builders following `FailureDetail`/`LoopAttributes`' omit-when-empty shape

## Task Commits

Each task followed the plan's `tdd="true"` RED→GREEN cycle, committed atomically:

1. **Task 1: ForwardReachable**
   - `e5977c64` (test) — RED: failing table test, `ForwardReachable` undefined
   - `69fc0f80` (feat) — GREEN: BFS implementation, all acceptance criteria pass
2. **Task 2: TotalReservedFor**
   - `3af4d9c7` (test) — RED: failing table tests, `TotalReservedFor` undefined
   - `00915a4d` (feat) — GREEN: dedup-then-sum implementation
3. **Task 3: OversightEvent / TidepoolGroup**
   - `7988f345` (test) — RED: failing tests, both builders undefined
   - `56672ad4` (feat) — GREEN: const keys + builders

_No plan-metadata commit yet — SUMMARY.md commit follows this one (worktree mode; orchestrator owns STATE.md/ROADMAP.md)._

## Files Created/Modified
- `pkg/dag/reachability.go` - `ForwardReachable`, the transitive forward-dependent BFS primitive
- `pkg/dag/reachability_test.go` - black-box table tests (empty seeds, seed exclusion, multi-hop, diamond dedup, cycle termination, absent seed, deterministic sort)
- `internal/budget/reservation.go` - added `TotalReservedFor`, placed immediately after `TotalReserved`
- `internal/budget/reservation_test.go` - extended existing table with `TotalReservedFor` cases (nil store, empty/nil UIDs, dedup, unreserved-UID zero, arithmetic-sum parity, equivalence with `TotalReserved()`)
- `pkg/otelai/attrs.go` - six new `tide.*` const keys + `OversightEvent`/`TidepoolGroup` builders
- `pkg/otelai/attrs_test.go` - `TestOversightEvent` (positive/zero/negative refund) and `TestTidepoolGroup` (full/partial/all-empty) subtests

## Decisions Made
None beyond the plan's own D-62-02a/b/c, which were followed as specified (see `key-decisions` above). No new decisions required during execution.

## Deviations from Plan

None — plan executed exactly as written. All acceptance criteria in the plan's three tasks were verified via the exact commands specified (`grep -c`, `go test -run <name>`, `make verify-dag-imports`) before each GREEN commit.

## Issues Encountered

- Worktree branch's base commit was not directly on the branch when the agent started (branch HEAD pointed at a stale point); corrected via the mandated `git reset --hard 1aaa5bd3f615b4f1853ef8e6c7d3d534f31c99a8` in the setup step, per the worktree-branch-check protocol. No impact on task work.
- `go vet ./...` fails at `cmd/tide-demo-init/main.go:112` (`pattern all:fixture: no matching files found`) — confirmed pre-existing via `git log` (last touched by unrelated commits `25fce55c`/`91d801e3`/`2ad1130f`, none in this plan's diff) and structurally impossible to have been caused by this plan's three files. Logged to `deferred-items.md`, not fixed (scope boundary). `go vet ./pkg/dag/... ./internal/budget/... ./pkg/otelai/...` — this plan's actual verification scope — is clean.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

`dag.ForwardReachable`, `(*budget.ReservationStore).TotalReservedFor`, `otelai.OversightEvent`, and `otelai.TidepoolGroup` exist with the exact signatures specified in the plan's `<interfaces>` block, each covered by table tests including its omission/dedup/cycle edge case. Plans 62-04 (cull cascade), 62-05 (span threading), 62-07 (subtree budget), and 62-10 (budget-envelope headroom) can call them directly without further design work.

## Self-Check: PASSED

All 8 claimed files confirmed present (`ls`) and all 7 claimed commit hashes confirmed present (`git log --oneline --all | grep`): `e5977c64`, `69fc0f80`, `3af4d9c7`, `00915a4d`, `7988f345`, `56672ad4`, `48458a52`.

---
*Phase: 62-oversight-command-surface-full-loop-observability-provenance*
*Plan: 02*
*Completed: 2026-08-07*
