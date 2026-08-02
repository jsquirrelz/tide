---
phase: 59
slug: generate-and-filter-at-planner-seams
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-08-01
---

# Phase 59 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (envtest Layer A + kind Layer B via Ginkgo) · pytest (LangGraph image) |
| **Config file** | Makefile (`test`, `test-int`, `test-langgraph-verifier` targets) |
| **Quick run command** | `go test ./internal/controller/... ./pkg/...` (package-scoped per task) |
| **Full suite command** | `make test-int` (read MAKE_EXIT + `grep -nE '^--- FAIL|^FAIL\s'`, never Ginkgo SUCCESS alone) |
| **Estimated runtime** | ~60s quick · ~20-40min full kind suite |
---

## Sampling Rate

- **After every task commit:** Run the package-scoped `go test` for the touched packages (or `make test-langgraph-verifier` for Python tasks)
- **After every plan wave:** Run Layer A envtest (`make test` / envtest suite)
- **Before `/gsd:verify-work`:** Full `make test-int` must be green in MAKE_EXIT + zero-FAIL form
- **Max feedback latency:** 120 seconds (quick path)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| (filled by planner) | — | — | FAN-04 | — | — | — | — | — | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] To be derived by the planner from RESEARCH.md §Validation Architecture (extend existing test tables/files — `tidepool_test.go`, `verify_panel_test.go`, `materialize_test.go` precedents; don't fork).

*Existing infrastructure (envtest + kind harness + pytest suite) covers the frameworks; new specs extend existing suites.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live billable proof laps (config-declared + planner-emitted legs, plan seam) | FAN-04 | Real API spend + operator evidence review per the live-billable-proof rule | Fresh kind cluster per constrained-VM recipe; caps set; evidence bundle committed |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 120s
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
