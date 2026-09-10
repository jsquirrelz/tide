---
created: 2026-08-07T17:10:00Z
source: phase-62 gap-closure execution (post-merge test gate)
severity: test-flake
area: internal/controller/project_boundary_push_test.go
---

# Debug-#13b boundary-push Test 9 is load-sensitive and flakes the full controller suite

**Symptom:** `ProjectReconciler — boundary-push bounded auto-retry (debug #13b) Test 9 — "goes terminal with no extra Job churn when the stamp already covers the current full map"` (`project_boundary_push_test.go:685`) fails `make test` with `Eventually` timing out after 5s: `ConditionBoundaryPushed` stays `False`. Passes in isolation; fails in full-suite runs under machine load.

**Proven pre-existing / code-independent:** fails identically (same spec, same assertion) at pre-Phase-62-gap-wave base `c8ae5fd9` with pinned seed `1786121480`, and at HEAD with a different seed `1786122164`. Passed a full-suite run earlier the same day on the same HEAD-equivalent tree — load-sensitive, not seed- or code-dependent.

**Mechanism:** the spec calls `reconcileN(r, name, 3)` (exactly 3 reconcile passes) and then `Eventually` only *polls* `getProject` for 5s — nothing reconciles during the poll window. If the fake-pod-success/Job-succeeded writes aren't observed within those 3 passes (slow apiserver under 351-spec load), the condition can never flip and the timeout is guaranteed.

**Fix shape:** move the reconcile inside the `Eventually` loop (reconcile-then-assert per poll), matching the robust pattern used elsewhere in the envtest suites; alternatively `reconcileN` inside the poll. Test-only change. Route via `/gsd-quick`.

## Resolution — 2026-09-10

Completed in quick task 260909-sd1: drive reconciliation inside Eventually and assert its error. Five focused envtest runs, the full unit tier, and Layer A integration/heavy-controller gates passed. The old implementation also passed three isolated baseline runs; this session did not freshly reproduce its load-sensitive failure.
