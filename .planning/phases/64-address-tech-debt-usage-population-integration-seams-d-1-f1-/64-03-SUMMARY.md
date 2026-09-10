---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-
plan: 03
subsystem: infra
tags: [budget, reservation-store, tidepool, cull-cascade, controller-runtime]

# Dependency graph
requires:
  - phase: 62 (Oversight Command Surface)
    provides: the cull cascade + cullRefund seam (cull_cascade.go, cull_refund.go)
  - phase: 61 (Tournament pattern)
    provides: tournament-seat derived reservation keys (filterVerifierReservationKey + "-seat<i>")
  - phase: 59 (Judge panel / generate-filter)
    provides: filter-verifier derived reservation keys (filterVerifierReservationKey)
provides:
  - "ReservationStore.ReleaseDerived — sweeps a task's own derived-key namespace (<uid>-<suffix>)"
  - "ReservationStore.TotalReservedForIncludingDerived — derived-key-aware sum, cull-path only"
  - "budget.SubtreeCommittedCentsIncludingDerived — cull-scoped committed measurement"
  - "cull_refund.go wired to release + measure a culled tidepool sibling's derived reservations"
affects: [64-04, 64-05, 64-06, 64-07, budget, cull-cascade]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Prefix-sweep over a task's own key namespace (<uid>-<suffix>) rather than re-deriving the suffix formula — key derivation stays sole-sourced in tidepool_rails.go"
    - "Cull-path-only derived-key-aware variant functions (ReleaseDerived/TotalReservedForIncludingDerived/SubtreeCommittedCentsIncludingDerived) sit alongside unchanged exact-match originals so general subtree accounting (OVR-03 envelopes, describe-budget, dashboard) keeps its existing headroom semantics"

key-files:
  created: []
  modified:
    - internal/budget/reservation.go
    - internal/budget/reservation_test.go
    - internal/budget/subtree.go
    - internal/budget/subtree_test.go
    - internal/controller/cull_refund.go
    - internal/controller/cull_refund_test.go

key-decisions:
  - "Scope locked at plan time (RESEARCH Open Question 2): fix only the cull-path measurement and release. General-purpose SubtreeCommittedCents/TotalReservedFor keep exact-match semantics for every non-cull consumer (OVR-03 envelopes, describe-budget, dashboard)."
  - "ReleaseDerived deliberately does NOT delete the bare taskUID key — the caller's existing Release(uid) owns that, preserving refundSeed's existing two-call-site readability."

patterns-established:
  - "Derived reservation key contract documented once on ReservationStore's type comment (<taskUID>-<suffix>, suffixes owned by internal/controller, K8s UUID never a prefix of another UUID) and referenced by every derived-key-aware method rather than restated"

requirements-completed: [F2]

# Metrics
duration: ~20min
completed: 2026-08-13
---

# Phase 64 Plan 03: Cull-Path Derived-Reservation Sweep + Measurement (F2) Summary

**Culling a tidepool sibling mid-round now releases its filter/tournament-seat reservations immediately (`ReleaseDerived`) and the cull refund measures those same derived reservations as committed before releasing them (`SubtreeCommittedCentsIncludingDerived`), closing the audit item F2 stranded-headroom bug without touching general-purpose subtree budget accounting.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-08-13T13:51:07Z (first RED commit)
- **Completed:** 2026-08-13T13:56:52Z (last GREEN commit)
- **Tasks:** 3
- **Files modified:** 6

## Accomplishments
- `ReservationStore.ReleaseDerived(taskUID)` sweeps every `<taskUID>-<suffix>` key without touching the bare key, nil-receiver safe, idempotent
- `ReservationStore.TotalReservedForIncludingDerived(taskUIDs)` sums bare + derived reservations with UID dedup
- `budget.SubtreeCommittedCentsIncludingDerived` — the cull-path-only committed measurement, sharing `DescendantTaskUIDs` + `settledCentsForUIDs` traversal with the unchanged `SubtreeCommittedCents` via an extracted `subtreeSettledAndUIDs` helper
- `refundSeed` now sweeps derived keys via `ReleaseDerived` alongside the existing bare-key `Release`, ordered after the measure-before-release marker stamp (T-62-07-02 preserved)
- `buildCullRefundPlan` now measures committed via `SubtreeCommittedCentsIncludingDerived`, so a live filter/tournament round's held headroom is never refunded away
- First regression test in the repo intersecting the cull cascade with tidepool reservation keys (`TestCullRefund_TidepoolDerivedKeys_ReleasedAndMeasured`), plus the T-64-11 non-culled-sibling isolation proof

## Task Commits

Each task was committed atomically as a RED/GREEN TDD pair:

1. **Task 1: Derived-key aware release and sum on ReservationStore (F2)**
   - `aeb45d6d` test(64-03): add failing tests for ReleaseDerived and TotalReservedForIncludingDerived
   - `72c4297e` feat(64-03): add ReleaseDerived and TotalReservedForIncludingDerived (F2)
2. **Task 2: Cull-scoped committed measurement that sees derived keys (F2)**
   - `ccd9595e` test(64-03): add failing tests for SubtreeCommittedCentsIncludingDerived
   - `10264248` feat(64-03): add SubtreeCommittedCentsIncludingDerived cull-path variant (F2)
3. **Task 3: Wire the cull refund to sweep and measure derived keys (F2)**
   - `99fbf460` test(64-03): add failing tests for cull-refund derived-key sweep and measurement (F2)
   - `a616a3c0` feat(64-03): sweep and measure derived reservations in the cull refund (F2)

_TDD RED/GREEN pairs — no REFACTOR commit needed for any task._

## Files Created/Modified
- `internal/budget/reservation.go` — added `ReleaseDerived`, `derivedReservedFor` (unexported), `TotalReservedForIncludingDerived`; documented the derived-key-shape contract on the `ReservationStore` type comment
- `internal/budget/reservation_test.go` — 8 new test functions covering release, no-op idempotence, nil receiver, derived-inclusive sum, dedup, and the T-64-12 no-cap-bypass property
- `internal/budget/subtree.go` — extracted `subtreeSettledAndUIDs` shared helper; added `SubtreeCommittedCentsIncludingDerived`; extended `SubtreeCommittedCents`'s doc comment to record the deliberate exact-match scope
- `internal/budget/subtree_test.go` — 2 new test functions proving the derived-inclusive reserved total and exact agreement when no derived keys exist
- `internal/controller/cull_refund.go` — `refundSeed` sweeps `ReleaseDerived` per culled UID; `buildCullRefundPlan` measures via `SubtreeCommittedCentsIncludingDerived`
- `internal/controller/cull_refund_test.go` — `newCullTidepoolSibling` fixture helper (owner.LabelTidepoolGroup/LabelTidepoolRole) + 2 new test functions (`TestCullRefund_TidepoolDerivedKeys_ReleasedAndMeasured`, `TestCullRefund_NonCulledSiblingDerivedKeysSurvive`)

## Decisions Made
- Followed the plan's locked scope decision exactly: only the cull-path measurement/release gained derived-key awareness; `SubtreeCommittedCents`/`TotalReservedFor` (the general OVR-03/describe-budget/dashboard path) are byte-for-byte unchanged in behavior, confirmed by `grep -c 'SubtreeCommittedCents(' internal/controller/cull_refund.go` returning 0 and its two remaining production call sites (`milestone_controller.go`, `phase_controller.go`) untouched.
- Test fixtures reserve derived keys with literal key strings (`t2UID+"-filter"`, `t2UID+"-filter-seat0"`) per the plan's instruction, pinning the wire-visible key shape rather than importing `filterVerifierReservationKey` — keeps the derivation sole-sourced in `tidepool_rails.go`.

## Deviations from Plan

None — plan executed exactly as written. `internal/controller/tidepool_rails.go` was not modified (confirmed via `git diff --stat` against the plan's base commit showing zero changes), matching the plan's explicit constraint that plan 64-02 owns that file this wave.

## Issues Encountered
- `go build ./...` / `go vet ./...` across the full module fail on a single pre-existing, unrelated package: `cmd/tide-demo-init/main.go:112` (`//go:embed all:fixture`) — the `fixture/` directory it expects at build time is not present in this worktree and is not created by any step this plan touches (confirmed: `cmd/tide-demo-init/` last modified in an unrelated commit, `25fce55c`). Re-ran `go build`/`go vet` scoped to every other top-level package (`api/...`, `internal/...`, `pkg/...`, and every `cmd/*` except `tide-demo-init`) — all clean.
- `go test ./internal/controller/...` (unfiltered) fails at `[BeforeSuite]` because the Ginkgo/envtest suite (`TestControllers`) needs `/usr/local/kubebuilder/bin/etcd`, which is not installed in this worktree (requires `make setup-envtest`). This is unrelated to this plan's diff — `suite_test.go` was last touched in Phase 40, and none of this plan's 3 tasks are Ginkgo specs. The plan's own `<verify>`/`<verification>` blocks specify targeted `-run` filters (`Derived|SubtreeCommitted|TestCullRefund`), which all pass green with no envtest dependency.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- F2's reservation half is closed: a culled tidepool sibling's derived headroom now returns immediately and the refund arithmetic can no longer over-refund an ancestor envelope while a live filter/tournament round still holds spend.
- No blockers for the remaining wave-1/wave-2 plans in this phase. `internal/controller/tidepool_rails.go` remains available for plan 64-02's edits this wave, untouched by this plan.

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-*
*Completed: 2026-08-13*

## Self-Check: PASSED

All 6 modified source/test files and this SUMMARY.md confirmed present via
`git show --stat` on their respective commits; all 7 commit hashes
(`aeb45d6d`, `72c4297e`, `ccd9595e`, `10264248`, `99fbf460`, `a616a3c0`,
`237290f4`) confirmed to exist as valid commit objects via `git cat-file -t`.
