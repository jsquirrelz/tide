---
phase: 57
slug: write-capable-langgraph-authoring-image-planner-rung-migrati
status: draft
nyquist_compliant: false
wave_0_complete: false
created: 2026-07-24
---

# Phase 57 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.
> Derived from `57-RESEARCH.md` §Validation Architecture (grep-verified 2026-07-24).

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | Go: Ginkgo v2.28 + Gomega (envtest, Layer A) + plain `testing` (Layer B, kind). Python: pytest 9.1.1 (pinned, `requirements-dev.in`), `testpaths = ["verifier/tests"]` |
| **Config file** | `internal/systemloop/suite_test.go` (envtest bootstrap, existing); `cmd/tide-langgraph-verifier/pyproject.toml` (existing) |
| **Quick run command** | `cd cmd/tide-langgraph-verifier && python -m pytest verifier/tests/ -x` (Python) · `go test ./internal/reporter/... ./internal/systemloop/... ./internal/controller/...` (Go) |
| **Full suite command** | `make test` (Layer A envtest) then `make test-int` (Layer B kind) |
| **Estimated runtime** | Python ~15s · Go targeted ~90s · `make test` ~6 min · `make test-int` ~10-20 min (needs a live kind cluster) |

---

## Sampling Rate

- **After every task commit:** Python — `pytest verifier/tests/ -x`. Go — `go test ./internal/reporter/... ./internal/systemloop/... -run <targeted>`
- **After every plan wave:** `make test` (Layer A envtest, full)
- **Before `/gsd:verify-work`:** `make test-int` full green — **read the echoed `MAKE_EXIT` AND `grep -nE '^--- FAIL|^FAIL\s'` the log.** Ginkgo printing `SUCCESS!` does NOT mean `make test-int` exited 0; the `kind_integration` package bundles plain go-tests (e.g. `examples_image_pin_test.go`) alongside the Ginkgo specs.
- **Max feedback latency:** 90 seconds for the per-commit tier

---

## Per-Task Verification Map

Task-level rows are populated by the planner — each task's `<acceptance_criteria>` must name one of the automated commands below. The requirement-level map the plans must satisfy:

| Req / Decision | Behavior | Test Type | Automated Command | File Exists | Status |
|----------------|----------|-----------|-------------------|-------------|--------|
| MIG-01 / SC1 | Write-capable image commits deterministically post-loop with fixed agent identity | Python unit | `pytest verifier/tests/test_commit.py -x` | ❌ W0 (new; mirror `test_envelope.py` conventions) | ⬜ pending |
| MIG-01 / SC1 | Unified role-gated image dispatches through the **unchanged** `pkg/dispatch.Subagent` seam | Go envtest | `go test ./internal/controller/... -run TestPlannerDispatch` | ✅ extend existing planner dispatch tests | ⬜ pending |
| MIG-02 / SC1 | `ChildCRDEmission` structured output round-trips a valid `ChildCRDSpec` list matching `ChildKindAllowlist` | Python unit | `pytest verifier/tests/test_childcrd.py -x` | ❌ W0 (new) | ⬜ pending |
| MIG-02 / SC1 | CLI-authored reporter path stays **byte-identical**; LangGraph-sourced children materialize identically | Go envtest | `go test ./internal/reporter/... -run TestMaterializeChildCRDs` | ✅ `internal/reporter/materialize_test.go` — extend, do not fork | ⬜ pending |
| MIG-02 / D-13 | Structured-output miss routes through bounded re-emit; `Failed` on exhaustion | Go envtest + Python unit | `go test ./internal/controller/... -run TestPlannerReEmit` · `pytest verifier/tests/test_agent.py -k structured_response_unset` | ❌ W0 both sides | ⬜ pending |
| D-11 | **A verify-role dispatch cannot instantiate a write tool** (fail-closed registry; D-11 requires this test to ship) | Python unit | `pytest verifier/tests/test_agent.py -k fail_closed_registry` | ❌ W0 | ⬜ pending |
| D-01 / SC3 | `ExpandTidepool` applies the per-sibling image override (divergent N=2) | Go envtest | `go test ./internal/reporter/... -run TestExpandTidepool` | ✅ `internal/reporter/materialize_test.go:657` — extend | ⬜ pending |
| MIG-04 / SC2 | Floor-verdict judge template yields `GateDecision` with **floor**, not comparative, semantics | Python unit + Go template test | `pytest verifier/tests/test_verdict.py -k floor_semantics` · Go render test mirroring `internal/systemloop/evaluator_prompt_test.go` | ❌ W0 both sides | ⬜ pending |
| MIG-04 / SC2 | Per-rung promotion applies `PromotionTarget{Level, Field:"image"}` and rolls back to the exact `PreviousValue` | Go envtest | `go test ./internal/systemloop/... -run TestApplyPromotion` and `-run TestApplyRollback` | ✅ `internal/systemloop/promotion_test.go` (Phase 55) — confirms **zero schema change** needed | ⬜ pending |
| D-10 | Egress deny-all + proxy allowlist blocks an unlisted host and permits a listed one | kind integration (Layer B) | `test/integration/kind/egress_policy_test.go` | ❌ W0 (genuinely new infra) | ⬜ pending |
| SYS-02 / SC3 | Shadow-pair dispatches as a real N=2 consumer of the Phase-56 fan-out primitive (no bespoke mechanism) | Go envtest | `go test ./internal/controller/... -run TestTidepool` (extend) | ✅ extend existing tidepool expansion coverage | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_childcrd.py` — MIG-02 structured-output round-trip + Kind allowlist enforcement
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_commit.py` — MIG-01 deterministic post-loop commit (identity resolution, empty-diff no-op)
- [ ] Go test for D-13 bounded re-emit on structured-output miss (level=`plan` first, per D-06 bottom-up order)
- [ ] `test/integration/kind/egress_policy_test.go` — the **only** genuinely new kind-integration file this phase needs
- [ ] Go template-render test for the floor-semantics judge variant, mirroring `internal/systemloop/evaluator_prompt_test.go`
- [ ] Wire `make lint` into CI or this phase's verification loop (see below)

---

## CI Gates Not Run by Standard GSD Phase Verification

Independently re-verified 2026-07-24, per the standing v1.0.8/v1.0.9 lesson:

- **`make lint`** (golangci-lint, `Makefile:291-292`) — **confirmed NOT invoked anywhere in `.github/workflows/`.** CI runs `make tide-lint` (`Makefile:572-574`), a different and narrower target, via the "verify import firewall" step. This is a genuine open gap, not merely unrun-by-GSD; a plan in this phase must close it.
- **`make verify-dashboard-freshness`** (`Makefile:335-336`) — present in `ci.yaml:120` and `release.yaml:115`, never implicitly run by `make test`/`make test-int`. No dashboard changes expected this phase; confirm as a no-op during verification.
- **`test/integration/kind/examples_image_pin_test.go`** — plain go-test in the `kind_integration` package, only reached via `make test-int`. **D-09's image-key collapse makes this directly load-bearing** — re-run it explicitly after any example/sample Project YAML touches a subagent image ref.

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live billable shadow-pair proof, **once per rung** (4×) | MIG-04, SC2, D-07 | The promotion decision is evidence-informed but **human-decided** at the SYS-01 approval park; a real billable run on the production tier is the standing live-proof rule for every new loop-closing path. Cheap-tier iteration laps shake out mechanics; only the promotion decision runs billable. | Stand up a fresh kind cluster per the constrained-VM recipe (delete → recreate → pre-warm; one heavy run at a time). Dispatch the rung's shadow-pair fixture. Attach both artifacts + the floor verdict to the phase verification record. Human approves via `tide approve --system`. |
| Per-rung rollback to the CLI runtime | SC2 | Requires an applied promotion to roll back from | After a rung promotion, run the rollback path and confirm `Levels.<key>.Image` returns to the exact recorded `PreviousValue`. |

---

## Validation Sign-Off

- [ ] All tasks have `<automated>` verify or Wave 0 dependencies
- [ ] Sampling continuity: no 3 consecutive tasks without automated verify
- [ ] Wave 0 covers all ❌ MISSING references above
- [ ] No watch-mode flags
- [ ] Feedback latency < 90s at the per-commit tier
- [ ] `make test-int` verified by `MAKE_EXIT` + `^--- FAIL|^FAIL\s` grep, not by the Ginkgo summary line
- [ ] `nyquist_compliant: true` set in frontmatter

**Approval:** pending
