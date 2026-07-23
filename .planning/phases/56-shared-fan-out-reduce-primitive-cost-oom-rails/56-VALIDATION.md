---
phase: 56
slug: shared-fan-out-reduce-primitive-cost-oom-rails
status: planned
nyquist_compliant: true
wave_0_complete: false
created: 2026-07-23
---

# Phase 56 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | Ginkgo v2.28 + Gomega (envtest, Layer A) + plain Go `testing` (Layer B kind, `test/integration/kind`) |
| **Config file** | `internal/controller/suite_test.go` (shared envtest `BeforeSuite`, single cold-start) |
| **Quick run command** | `go test ./internal/controller/... -run TestControllers -count=1` |
| **Full suite command** | `make test-int` (read `MAKE_EXIT` AND grep `^--- FAIL\|^FAIL\s` — Ginkgo-green ≠ package-green) |
| **Estimated runtime** | ~60s quick (envtest) / ~15–30 min full (kind Layer B) |

---

## Sampling Rate

- **After every task commit:** Run `go test ./internal/controller/... -run TestControllers -count=1`
- **After every plan wave:** Run `make test-int`
- **Before `/gsd:verify-work`:** Full suite green PLUS both D-14 live-proof prongs attached to VERIFICATION.md PLUS `make lint` + `make verify-dashboard-freshness` + relevant kind image-pin test
- **Max feedback latency:** ~60 seconds (quick envtest loop)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 56-01/T2 | 56-01 | 1 | FAN-01, FAN-02 | T-56-01-01/02 | CEL rejects invalid/mutated tidepool shapes | schema (envtest/CEL) | `go test ./api/v1alpha3/... -count=1` | ❌ W0 | ⬜ pending |
| 56-03/T1 | 56-03 | 2 | FAN-01, FAN-02 | T-56-03-01/02 | reject-before-create; 4-CR expansion; idempotent | unit | `go test ./internal/reporter/... ./cmd/tide-reporter/... -count=1` | ❌ W0 | ⬜ pending |
| 56-03/T2 | 56-03 | 2 | FAN-01, FAN-02 | T-56-03-03/04 | expansion-aware stub ChildCount; ReserveGroup idempotent | unit | `go test ./pkg/dispatch/... ./internal/budget/... -count=1` | ❌ W0 | ⬜ pending |
| 56-04/T2 | 56-04 | 3 | FAN-02 | T-56-04-01 | rejection → shared-counter re-plan; exhaustion backstop | unit (envtest) | `go test ./internal/controller/... -run TestControllers -count=1` | ❌ W0 | ⬜ pending |
| 56-05/T1 | 56-05 | 3 | FAN-02 | T-56-05-01..04 | park/hold/refuse lifecycles (`tidepool_rails_test.go`) | unit (envtest) | `go test ./internal/controller/... -run TestControllers -count=1` | ❌ W0 | ⬜ pending |
| 56-06/T1+T2 | 56-06 | 4 | FAN-01 | T-56-06-01..04 | readiness, group failure, quorum-no-Job, halt absorption (`tidepool_test.go`) | unit (envtest) | `go test ./internal/controller/... -run TestControllers -count=1` | ❌ W0 | ⬜ pending |
| 56-07/T2 | 56-07 | 5 | FAN-01 | T-56-07-01..03 | fail-closed winner; winner-only branch matrix (`git_writer_test.go`) | unit (envtest) | `go test ./internal/controller/... -run TestControllers -count=1` | ❌ W0 | ⬜ pending |
| 56-08/T2 | 56-08 | 2 | FAN-01 | T-56-08-02 | hulls/badges render; embed fresh | unit (vitest) + gate | `(cd dashboard/web && npx vitest run) && make verify-dashboard-freshness` | ❌ W0 | ⬜ pending |
| 56-09/T1 | 56-09 | 5 | FAN-02 | T-56-09-01 | cap-hold engage/clear on kind (`tidepool_ceiling_test.go`) | integration (kind) | `make test-int` (MAKE_EXIT + '^--- FAIL' grep) | ❌ W0 | ⬜ pending |
| 56-09/T2 | 56-09 | 5 | FAN-02 | T-56-09-01 | ceiling-load live proof, no OOM (manual, D-14.1) | manual-only | operator review of 56-09-ceiling-proof/ | — | ⬜ pending |
| 56-10/T2 | 56-10 | 6 | FAN-01 | T-56-10-02 | billable winner-only integration (manual, D-14.2) | manual-only | operator review of 56-10-billable-proof/ | — | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] `internal/controller/tidepool_test.go` — FAN-01 (materialization, all-terminal+minSuccess readiness, ChildCount generalization)
- [ ] `internal/controller/tidepool_rails_test.go` — FAN-02 (maxShape reject, config-park, aggregate-cap hold, whole-shape reservation)
- [ ] `internal/controller/git_writer_test.go` extension — D-07 winner-only branch integration filter
- [ ] `test/integration/kind/` new fixture(s) — D-14.1 ceiling-load scenario (stub subagent, deterministic reduce) + D-14.2 billable scenario
- [ ] `api/v1alpha3` schema test extension — CEL validation coverage for tidepool/reduce fields
- [ ] Dashboard test coverage for tidepool hull/badge rendering (verify existing test patterns at plan time)

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Ceiling-load live proof (SC4, no OOM) | FAN-02 | Requires observing real pod/etcd/manager resource behavior under load on kind | Live kind run per D-14.1 (stub image at configured aggregate cap); logs/screenshots attached to VERIFICATION.md |
| Billable live proof (LLM reduce + winner integration) | FAN-01 | Exercises real LLM reduce dispatch + branch integration end-to-end; live-billable-proof rule for new loop-closing paths | Live kind run per D-14.2 (N=3 committing generate shape); operator sign-off recorded |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or Wave 0 dependencies (both checkpoints are manual-only live proofs, justified in the map)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references (test files created within their owning plans' tasks)
- [x] No watch-mode flags
- [x] Feedback latency < 90s (quick envtest loop ~60s)
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
