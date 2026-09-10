---
phase: 60
slug: executor-rung-migration
status: planned
nyquist_compliant: true
wave_0_complete: false
created: 2026-08-03
updated: 2026-08-03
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
- **Before `/gsd:verify-work`:** Full suite green — `make test-int` cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form, never Ginkgo-SUCCESS-only; a real `docker build` of the LangGraph image (Pitfall 4); `make lint` + `make verify-dashboard-freshness` + the kind image-pin test (ci-only gates)
- **Max feedback latency:** 600 seconds

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 60-01-T1 | 60-01 | 1 | MIG-05 | T-60-01-03 | `task` legal on all three Rung fields; generated CRDs clean-diff | unit/build | `go build ./api/... && grep -c 'Enum=project;milestone;phase;plan;task' api/v1alpha3/task_types.go` | ❌ (enum) | ⬜ |
| 60-01-T2 | 60-01 | 1 | MIG-05 | T-60-01-01 | RED-first: EnvelopeIn.Rung stamped for task rung; Role/Level stay executor/task | unit | `go test ./internal/controller/... -run TestBuildEnvelopeIn_RungSibling -count=1` | ⚠️ extend | ⬜ |
| 60-01-T3 | 60-01 | 1 | MIG-05 | T-60-01-02 | RED-first: task-rung winner → carryViaBranch; unknown rung fails closed | unit | `go test ./internal/controller/... -run 'TestEnsureRungWinnerCarried|TestResolveRungWinnerParent' -count=1` | ⚠️ extend | ⬜ |
| 60-02-T1 | 60-02 | 1 | MIG-05 | T-60-02-01/02/03 | bounded command tool: worktree-cwd, timeout→124, no-worktree refusal, never-raises | unit | `pytest verifier/tests/test_tools.py -x -q` | ⚠️ extend | ⬜ |
| 60-02-T2 | 60-02 | 1 | MIG-05 | — | write_envelope_out git/artifacts omitempty parity; is_repo_write_capable truth table | unit | `pytest verifier/tests/test_envelope.py -x -q` | ⚠️ extend | ⬜ |
| 60-03-T1 | 60-03 | 1 | MIG-05 | T-60-03-02 | executor floor template: 4 dimensions, verbatim floor framing, no byte ratchet | build/grep | `go build ./internal/... && grep -qi 'tool-loop' internal/subagent/common/templates/system_shadow_executor.tmpl` | ❌ new | ⬜ |
| 60-03-T2 | 60-03 | 1 | MIG-05 | T-60-03-01 | RenderExecutorShadowFloorPrompt renders every field; transport-only omitted | unit | `go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt -count=1` | ❌ new | ⬜ |
| 60-04-T1 | 60-04 | 2 | MIG-05 | T-60-04-SC | executor_prompt drift-guard; Dockerfile COPY + import-guard | unit/build | `pytest verifier/tests/test_executor_prompt.py -x -q` + real docker build | ❌ new | ⬜ |
| 60-04-T2 | 60-04 | 2 | MIG-05 | — | ROLE_REGISTRY["executor"] fail-closed; run_agent executor system-prompt split | unit | `pytest verifier/tests/test_agent.py -k executor -x -q` | ⚠️ extend | ⬜ |
| 60-04-T3 | 60-04 | 2 | MIG-05 | T-60-04-01/02/03 | DeclaredOutputPaths commit chokepoint fail-closed; empty-diff→blocked; git/artifacts/RunEvidence | unit | `pytest verifier/tests/test_executor_dispatch.py -x -q` | ❌ new | ⬜ |
| 60-05-T1 | 60-05 | 3 | MIG-05 | T-60-05-04 | task-rung experiment selects executor floor renderer; planner rungs unchanged | unit | `go test ./internal/systemloop/... -count=1` | ⚠️ extend | ⬜ |
| 60-05-T2 | 60-05 | 3 | MIG-05 | T-60-05-01/02/03 | pod-side worktree-diff read: realpath-confined, redact-before-truncate, never-raises | unit/build | `pytest verifier/tests/test_executor_evidence.py -x -q` + real docker build | ❌ new | ⬜ |
| 60-06-T1 | 60-06 | 4 | MIG-05 | T-60-06-01 | task-rung fixture: rung:task, quorum reduce, real gate-driven coding task | contract | `grep -q 'rung: task' .../shadow-pair-task-rung/tidepool-task.yaml` + image-pin test | ❌ new | ⬜ |
| 60-06-T2 | 60-06 | 4 | MIG-05 | T-60-06-02/03 | cheap-tier lap: two committing siblings, converged quorum, executor floor verdict, no spend | kind (Layer B, live) | mechanics-lap RESULT record (kubectl-evidenced) | ❌ new | ⬜ |
| 60-07-T1 | 60-07 | 5 | MIG-05 | T-60-07-03 | billable floor lap on production tier; evidence-backed verdict; pre-spend image check | manual (billable) | RESULT record + check_promotion.py present | ❌ new | ⬜ |
| 60-07-T2 | 60-07 | 5 | MIG-05 | T-60-07-01 | SYS-01 human approval park — no self-approval, no floor relaxation | checkpoint | blocking-human gate (operator "approved") | — | ⬜ |
| 60-07-T3 | 60-07 | 5 | MIG-05 | T-60-07-02/04 | live Levels.task.image flip; post-promotion dispatch; exact-previousValue rollback | manual + checker | `python check_promotion.py` exits 0 | ❌ new | ⬜ |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] Regression tests for the two rung-seam hazards (buildEnvelopeIn rung-stamping skip; ensureRungWinnerCarried task-rung fail-closed) land RED-first alongside their fixes — extend `internal/controller` test tables, don't fork (60-01-T2, 60-01-T3)
- [ ] `verifier/tests/` gains executor-role registry + command tool + envelope + dispatch + evidence tests (extend existing pytest suites; new test_executor_prompt.py / test_executor_dispatch.py / test_executor_evidence.py) (60-02, 60-04, 60-05)
- [ ] Executor floor template render test pins the new template (TestRenderExecutorShadowFloorPrompt — the systemloop render-test pattern, NOT a byte ratchet) (60-03-T2)

*Existing infrastructure (envtest, kind Layer B harness, pytest suite, shared Go↔Python goldens) covers all phase requirements — no new framework install.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Billable shadow-pair floor lap + SYS-01 approval + live promotion/rollback | MIG-05 | Live-billable-proof rule; evidence informs, the human decides (SYS-01 park is a human gate) | 57.1-08 proof shape: fresh kind cluster → billable N=2 task-rung lap → floor verdict → operator `tide approve --system` → post-promotion dispatch → exact rollback (60-07) |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or Wave 0 dependencies (60-07-T2 is the sole checkpoint; 60-07-T1/T3 are the live-billable-proof manual gate per the live-proof rule)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references
- [x] No watch-mode flags
- [x] Feedback latency < 600s
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** planned
