---
phase: 58
slug: adversarial-verification-judge-panel-at-verify-seams
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-08-01
---

# Phase 58 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (Ginkgo v2.28 + Gomega, envtest) · pytest (LangGraph verifier image) |
| **Config file** | Makefile targets (`make test`, `make test-int`) · `cmd/tide-langgraph-verifier/verifier/tests/` |
| **Quick run command** | `go test ./internal/controller/... ./pkg/dispatch/...` |
| **Full suite command** | `make test` (envtest Layer A) · `make test-int` (kind Layer B, heavy) |
| **Estimated runtime** | ~120 seconds (quick) · ~15+ min (full kind suite) |

---

## Sampling Rate

- **After every task commit:** Run `go test ./internal/controller/... ./pkg/dispatch/...`
- **After every plan wave:** Run `make test`
- **Before `/gsd:verify-work`:** Full suite must be green
- **Max feedback latency:** 180 seconds

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| (filled by planner) | — | — | FAN-03 | — | Fail-closed reduce: unparseable/missing seat verdict never resolves to approval | unit/envtest | `go test ./internal/controller/...` | ✅ | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

Existing infrastructure covers all phase requirements — envtest suites in `internal/controller/`, wire-parity goldens in `pkg/dispatch/testdata/`, and the verifier pytest suite already exist; new tests extend existing tables/files per convention.

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live billable judge-panel proof (K seats, real verdicts, reduce convergence) | FAN-03 | Project convention: every new loop-closing path gets ONE live billable proof on a fresh kind cluster; requires real API key + operator approval | Fresh kind cluster → deploy with K-seat panel config → run a task through the verify seam → confirm K distinct verifier Jobs, one reduced verdict, Plan proceeds per reduce rule |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 180s
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
