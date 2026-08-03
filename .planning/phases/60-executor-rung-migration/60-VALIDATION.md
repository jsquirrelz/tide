---
phase: 60
slug: executor-rung-migration
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-08-03
---

# Phase 60 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (envtest via Ginkgo/Gomega, Layer A/B) + pytest (LangGraph image) |
| **Config file** | Makefile targets (`test`, `test-int`, `test-langgraph-verifier`), `cmd/tide-langgraph-verifier/verifier/tests/` |
| **Quick run command** | `go test ./internal/controller/... ./internal/systemloop/...` (scoped to touched packages) |
| **Full suite command** | `make test && make test-langgraph-verifier` (Layer B kind via `make test-int` at plan gates) |
| **Estimated runtime** | quick ~60s · full ~10min (test-int ~30min on kind) |

---

## Sampling Rate

- **After every task commit:** Run the touched package's `go test ./<pkg>/...` or `make test-langgraph-verifier`
- **After every plan wave:** Run `make test && make test-langgraph-verifier`
- **Before `/gsd:verify-work`:** Full suite green — `make test-int` cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form, never Ginkgo-SUCCESS-only
- **Max feedback latency:** 600 seconds

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| (filled by planner — one row per task, RED-first where a defect/hazard is being closed) | | | MIG-05 | | | | | | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] Regression tests for the two rung-seam hazards (buildEnvelopeIn rung-stamping skip; ensureRungWinnerCarried task-rung fail-closed) land RED-first alongside their fixes — extend `internal/controller` test tables, don't fork
- [ ] `verifier/tests/` gains executor-role registry + commit + envelope tests (extend existing pytest suites)
- [ ] Executor floor template render test pins the new template (`internal/eval` render-test pattern)

*Existing infrastructure (envtest, kind Layer B harness, pytest suite, shared Go↔Python goldens) covers all phase requirements — no new framework install.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Billable shadow-pair floor lap + SYS-01 approval + live promotion/rollback | MIG-05 | Live-billable-proof rule; evidence informs, the human decides (SYS-01 park is a human gate) | 57.1-08 proof shape: fresh kind cluster → billable N=2 task-rung lap → floor verdict → operator `tide approve --system` → post-promotion dispatch → exact rollback |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 600s
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
