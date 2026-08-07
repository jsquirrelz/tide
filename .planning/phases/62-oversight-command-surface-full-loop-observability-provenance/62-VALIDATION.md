---
phase: 62
slug: oversight-command-surface-full-loop-observability-provenance
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-08-06
---

# Phase 62 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (envtest via Ginkgo v2 + gomega); pytest for the Python verifier mirror; kind for Layer B integration |
| **Config file** | Makefile targets (`test`, `test-int`, `test-langgraph-verifier`, `lint`) |
| **Quick run command** | `go test ./internal/controller/ ./internal/budget/ ./pkg/dag/ ./pkg/otelai/ -count=1` (scope to touched packages per task) |
| **Full suite command** | `make test-int` (cite MAKE_EXIT + `grep -nE '^--- FAIL|^FAIL\s'`, never Ginkgo-SUCCESS-only) |
| **Estimated runtime** | quick ~60s; full test-int ~15-25 min (kind Layer B) |
| **CI-only gates** | `make lint`, `make verify-dashboard-freshness`, kind image-pin tests — wired into phase verification per v1.0.10 binding constraint |

---

## Sampling Rate

- **After every task commit:** Run the touched-package `go test` scope (or `make test-langgraph-verifier` for Python-side golden co-bump tasks)
- **After every plan wave:** Run `make test` (Layer A) + `make lint`
- **Before `/gsd:verify-work`:** Full `make test-int` must be green in MAKE_EXIT + zero-FAIL form
- **Max feedback latency:** 120 seconds (quick scope)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| (filled by planner — one row per task) | | | OVR-01..05, OBS-06 | | | | | ❌ W0 | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] RED-first regression tests accompany each defect-class guard (settlement-once markers, optimistic-lock patches) per house convention — no separate Wave 0 needed; existing infrastructure (envtest suites, kind harness, pytest parity suite, golden fixtures) covers all phase requirements.

*Existing infrastructure covers all phase requirements.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live stub-subagent proof: mid-flight cull (kills+refunds), rescope re-plan parks, envelope breach parks subtree | OVR-05 | Requires a live kind cluster run with in-flight pods (D-14: stub subagents, live kind) | Fresh single-node kind cluster per constrained-VM recipe; apply fixture project; exercise the three verbs; assert conditions/refunds/parks; tear down after |
| Phoenix query recipe renders the three provenance shapes | OBS-06 | Phoenix UI queryability needs a live Phoenix instance (D-15: fed by the same proof cluster) | Deploy Phoenix per docs/observability.md recipe; run documented queries; capture evidence |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 120s
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
