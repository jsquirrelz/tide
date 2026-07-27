---
phase: 57
slug: write-capable-langgraph-authoring-image-planner-rung-migrati
status: planned
nyquist_compliant: true
wave_0_complete: true
created: 2026-07-24
updated: 2026-07-27
---

# Phase 57 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.
> Derived from `57-RESEARCH.md` §Validation Architecture (grep-verified 2026-07-24).
> Revision 2 (2026-07-27): extended for gap-closure plans 57-16/57-17/57-18, which did not
> exist when revision 1 was signed off.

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
| MIG-02 / root fix | The planner termination stub carries the **tidepool-expanded** `childCount`, so an `envReadOK=false` fallback cannot mis-gate succession (P51 verdict-relay twin) | Python unit | `pytest verifier/tests/test_envelope.py -k child_count` · `pytest verifier/tests/test_planner_dispatch.py -q` | ✅ `test_envelope.py` (extend, plan 57-06 Task 3) · ❌ W0 `test_planner_dispatch.py` (plan 57-08 Task 3) | ⬜ pending |
| MIG-01 / D-G1 | `EnvelopeIn.Rung` is on the wire in Go and Python and its JSON key parity is pinned by ONE shared Go-emitted golden, not two independently-typed literals | Go unit + Python unit | `go test ./pkg/dispatch/... -run 'Rung\|Envelope\|WriteCapable' -count=1` · `make test-langgraph-verifier` (reads `pkg/dispatch/testdata/envelope_in_golden.json` via a new `conftest.py` constant) | ❌ W0 `pkg/dispatch/testdata/envelope_in_golden.json` (new; mirror `gate_decision_golden.json`'s shared-golden pattern) — **plan 57-16 Task 1** | ⬜ pending |
| MIG-01 / D-G1 | `EnsureWorktree` materializes a worktree for a rung sibling and still refuses an ordinary hierarchy planner (the D-A4 non-regression) | Go unit | `go test ./internal/harness/... -run EnsureWorktree -v` | ✅ `internal/harness/worktree_test.go` — extend the existing table, do not fork — **plan 57-16 Task 2** | ⬜ pending |
| MIG-04 / D-G2 | Two distinct `tide/wt-<uid>` branches exist live, one per sibling, each with a commit; the baseline ref is derivable and non-vacuous | kind live lap (manual tier) | `python3 .../57-18-branch-isolation-proof/check_branches.py` | ❌ W0 (authored during the run) — **plan 57-18 Task 1** | ⬜ pending |
| MIG-04 / D-02 | The applied `SystemExperiment.spec.baseline.ref` is sibling 0's own `tide/wt-<uid>` branch — never the placeholder, never the run branch | kind live lap (manual tier) | folded into plan 57-15 Task 1's `<automated>` (asserts `baseline-ref-applied.txt` line 3 == `"tide/wt-" + ` line 2 == line 4) | ❌ W0 (authored during the run) — **plan 57-15 Task 1** | ⬜ pending |
| MIG-04 / SC2 | The promotion flip and the exact-`PreviousValue` rollback are machine-verified, not asserted in prose | kind live lap (manual tier) | `python3 .../57-15-rung1-billable-proof/check_promotion.py` | ❌ W0 (authored during the run) — **plan 57-15 Task 3** | ⬜ pending |
| SYS-02 / SC3 | The shadow-pair rung is declared ONCE on `TidepoolSpec.Rung` and stamped uniformly onto every sibling — a cross-rung pair is unrepresentable, with no CEL uniformity rule | Go unit + envtest | `go test ./internal/reporter/... -run TestExpandTidepool` · `go test ./internal/controller/... -run TestDispatchLevelForTask` | ✅ `materialize_test.go` (extend) · ❌ W0 resolver table (plan 57-07 Task 3) | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

**Checked = the item has an owning plan and task, with an `<automated>` verify and
acceptance criteria.** The artifacts themselves are authored during execution; this is a
planning-completeness flag, which is what `wave_0_complete` records.

- [x] `cmd/tide-langgraph-verifier/verifier/tests/test_childcrd.py` — MIG-02 structured-output round-trip + Kind allowlist enforcement — **plan 57-02 Task 3**
- [x] `cmd/tide-langgraph-verifier/verifier/tests/test_commit.py` — MIG-01 deterministic post-loop commit (identity resolution, empty-diff no-op) — **plan 57-01 Task 3**
- [x] Go test for D-13 bounded re-emit on structured-output miss (level=`plan` first, per D-06 bottom-up order) — **plan 57-11 Task 3** (`TestPlanEmissionMiss|TestPlanReEmit` in `internal/controller/plan_controller_test.go`)
- [x] `test/integration/kind/egress_policy_test.go` — the **only** genuinely new kind-integration file this phase needs — **plan 57-12 Task 1**
- [x] Go template-render test for the floor-semantics judge variant, mirroring `internal/systemloop/evaluator_prompt_test.go` — **plan 57-04 Task 1** (`TestRenderShadowFloorPrompt`)
- [x] Wire `make lint` into CI or this phase's verification loop (see below) — **plan 57-12 Task 2**
- [x] `pkg/dispatch/testdata/envelope_in_golden.json` — the shared Go-emitted golden pinning the `rung` JSON key across Go and Python, plus its `conftest.py` path constant — **plan 57-16 Task 1**
- [x] `.../57-18-branch-isolation-proof/check_branches.py` — the D-G2 branch-isolation + baseline-ref checker — **plan 57-18 Task 1**
- [x] `.../57-15-rung1-billable-proof/check_promotion.py` — the promotion-flip + exact-`PreviousValue`-rollback checker — **plan 57-15 Task 3**

**Ordering rule applied across the phase (revision 1):** where a plan's intermediate task
would otherwise name a test file its own Task 3 creates, its `<automated>` verify is scoped
to the directory (`pytest verifier/tests/ -x -q`) instead. `pytest` hard-errors on a
missing target, unlike Go's `-run` filter which silently no-ops, so a file-scoped command
would fail every per-commit run for a reason unrelated to code correctness. Affects
57-01 Task 2, 57-02 Task 2, and 57-08 Tasks 1-2; each carries an inline note recording why.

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

- [x] All tasks have `<automated>` verify or Wave 0 dependencies — every task in all 15 plans carries an `<automated>` block
- [x] Sampling continuity: no 3 consecutive tasks without automated verify — continuity is total; there is no gap of any length
- [x] Wave 0 covers all ❌ MISSING references above — each has a named owning plan and task
- [x] No watch-mode flags — no `--watch`, `-w`, or `--watchAll` appears in any automated command
- [ ] Feedback latency < 90s at the per-commit tier
      *Not met, by design, at six documented points — everything else is inside budget.*
      *57-12 Task 1 runs `make test-int` (~10-20 min): the phase's only genuinely-new*
      *Layer B infrastructure, where a live cluster is the only honest proof of a*
      *network-policy boundary. 57-05 Task 1-2 and 57-08 Task 3 run docker image builds.*
      *57-14 Task 2, 57-18 Task 1 and 57-15 Task 1 are live-cluster runs (cheap tier,*
      *cheap tier again for the branch-isolation proof, then billable). 57-16 carries a*
      *plan-level (not task-level) `make test-int` gate at its close, deliberately kept off*
      *the per-commit tier for the same reason: it edits `task_controller.go` and*
      *`worktree.go`, so the full suite must run, but once per plan rather than per task.*
      *Each is annotated in its own plan; do not read them as oversights.*
- [x] `make test-int` verified by `MAKE_EXIT` + `^--- FAIL|^FAIL\s` grep, not by the Ginkgo summary line — 57-12, 57-14, 57-16 and 57-18 all assert this way, and none cites the Ginkgo summary as evidence
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** planner sign-off 2026-07-24 (revision 1, post plan-check: 0 blockers, 7 warnings addressed)
**Revision 2:** planner sign-off 2026-07-27 — extended for gap-closure plans 57-16/57-17/57-18
(post plan-check: 1 blocker, 5 warnings addressed). Adds five per-task rows, the
`envelope_in_golden.json` Wave 0 item, 57-18 Task 1 and 57-16's plan-level gate to the
latency exception list.
