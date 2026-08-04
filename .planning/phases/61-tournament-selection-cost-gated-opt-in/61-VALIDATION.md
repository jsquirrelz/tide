---
phase: 61
slug: tournament-selection-cost-gated-opt-in
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-08-04
---

# Phase 61 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (Ginkgo v2.28 + Gomega, envtest Layer A, kind Layer B) |
| **Config file** | Makefile (`test`, `test-int` targets) |
| **Quick run command** | `go test ./internal/controller/... ./internal/budget/... ./pkg/dispatch/...` |
| **Full suite command** | `make test-int` (read MAKE_EXIT + grep `^--- FAIL\|^FAIL\s`, never Ginkgo-SUCCESS-only) |
| **Estimated runtime** | ~60s quick / ~20min full (kind Layer B) |

---

## Sampling Rate

- **After every task commit:** Run the quick command scoped to touched packages
- **After every plan wave:** Run `make test-int` in MAKE_EXIT + FAIL-grep form
- **Before `/gsd:verify-work`:** Full suite must be green
- **Max feedback latency:** 120 seconds (quick tier)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| (filled by planner) | — | — | FAN-05 | — | fail-closed verdicts, no clamping | unit/envtest/kind | see PLAN.md | ⬜ | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] Update `internal/controller/tidepool_schema_test.go:110-122` — currently asserts `Strategy: "tournament"` is REJECTED; must flip in the same commit that grows the `ReduceSpec.Strategy` enum (RESEARCH.md landmine)

*Existing infrastructure (envtest tables, kind Layer B harness, `shadow_winner_carry_test.go` precedent) covers the rest.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| SC4 live billable proof (both trigger legs, plan seam) | FAN-05 | Real spend + real cluster; live-billable-proof rule | Cheap-tier laps → billable lap per 61-CONTEXT.md D-15; assert reservation==component sum before first Job, peak pods ≤ ceiling, settled ≤ reserved, record staged, winner-carry materialized |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 120s
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
