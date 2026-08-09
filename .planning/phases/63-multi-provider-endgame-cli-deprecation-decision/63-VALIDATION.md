---
phase: 63
slug: multi-provider-endgame-cli-deprecation-decision
status: ready
nyquist_compliant: true
wave_0_complete: true
created: 2026-08-08
---

# Phase 63 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (envtest Layer A + kind Layer B via Ginkgo) · pytest (LangGraph image) |
| **Config file** | Makefile targets (`test`, `test-int`, `test-langgraph-verifier`, `lint`) |
| **Quick run command** | `go test ./<changed-package>/...` or directory-scoped `pytest` |
| **Full suite command** | `make test-int` (cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form) + `make test-langgraph-verifier` + `make lint` |
| **Estimated runtime** | quick ~30–90s · full test-int ~15–30min (kind) |

---

## Sampling Rate

- **After every task commit:** Run the changed package's `go test` / directory-scoped `pytest`
- **After every plan wave:** Run `make test` (Layer A) + `make test-langgraph-verifier`; `make test-int` on waves touching dispatch/controller/kind surfaces
- **Before `/gsd:verify-work`:** Full suite green — `make test-int` MAKE_EXIT=0 AND zero `^--- FAIL|^FAIL\s` lines; `make lint` 0 issues; ci-only gates (verify-dashboard-freshness, kind image-pin tests) run
- **Max feedback latency:** 120 seconds (quick path)

---

## Per-Task Verification Map

**Superseded by the plans themselves.** Every task in plans 63-01..63-13 carries a concrete `<automated>` verify command in its PLAN.md (gsd-plan-checker re-derived Nyquist compliance directly from the 13 plans: all tasks automated, zero MISSING Wave-0 references, no watch-mode flags, sampling continuity satisfied). The per-task map is not duplicated here — the PLAN.md `<verify>` blocks are the source of truth; statuses land in each plan's SUMMARY.md during execution.

---

## Wave 0 Requirements

Existing infrastructure covers the phase's automated-verification needs (Go test tables, Ginkgo suites, pytest suite, golden fixtures, helm render tests). New tests extend existing tables/files per project convention — no new framework install.

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live per-provider conformance laps (verifier + planner + executor smoke) on fresh kind through prefixed credproxy | PROV-01/02/03 (SC1 live proof, D-16) | Real billable API calls on both providers; operator funds OpenAI key; constrained-VM one-heavy-run recipe | Fresh kind cluster → deploy HEAD images → run conformance make target per provider → record evidence → tear down |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all MISSING references
- [ ] No watch-mode flags
- [ ] Feedback latency < 120s
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
