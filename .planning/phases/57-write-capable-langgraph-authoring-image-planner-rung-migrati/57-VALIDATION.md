---
phase: 57
slug: write-capable-langgraph-authoring-image-planner-rung-migrati
status: validated
nyquist_compliant: true
wave_0_complete: true
created: 2026-07-24
updated: 2026-07-30
---

# Phase 57 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.
> Derived from `57-RESEARCH.md` §Validation Architecture (grep-verified 2026-07-24).
> Revision 2 (2026-07-27): extended for gap-closure plans 57-16/57-17/57-18, which did not
> exist when revision 1 was signed off.
> Revision 3 (2026-07-30): post-execution validation audit (`/gsd:validate-phase 57`). Every
> row re-run or re-verified against recorded evidence; five stale automated commands corrected
> in place (each noted inline); rows added for gap-closure plans 57-19..57-23, which post-date
> revision 2. No test gaps found — zero new tests needed.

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
| MIG-01 / SC1 | Write-capable image commits deterministically post-loop with fixed agent identity | Python unit | `pytest verifier/tests/test_commit.py -x` | ✅ `test_commit.py` | ✅ green |
| MIG-01 / SC1 | Unified role-gated image dispatches through the **unchanged** `pkg/dispatch.Subagent` seam | Go unit + envtest | `go test ./internal/controller/ -run 'TestDispatchLevelForTask\|TestBuildPlannerEnvelope' -count=1` *(rev-3 correction: `TestPlannerDispatch` was never a real func name — the old command silently no-opped)* | ✅ `dispatch_helpers_test.go` | ✅ green |
| MIG-02 / SC1 | `ChildCRDEmission` structured output round-trips a valid `ChildCRDSpec` list matching `ChildKindAllowlist` | Python unit | `pytest verifier/tests/test_childcrd.py -x` | ✅ `test_childcrd.py` | ✅ green |
| MIG-02 / SC1 | CLI-authored reporter path stays **byte-identical**; LangGraph-sourced children materialize identically | Go unit | `go test ./internal/reporter/... -run TestMaterializeChildCRDs` (matches 16 funcs) | ✅ `internal/reporter/materialize_test.go` | ✅ green |
| MIG-02 / D-13 | Structured-output miss routes through bounded re-emit; `Failed` on exhaustion | Go unit + Python unit | `go test ./internal/controller/ -run 'TestPlanEmissionMiss\|TestPlanReEmitExhaustion' -count=1` *(rev-3 correction: old `-run TestPlannerReEmit` matched neither func)* · `pytest verifier/tests/test_agent.py -k structured_response_unset` | ✅ `plan_controller_test.go:727,856` · `test_agent.py` | ✅ green |
| D-11 | **A verify-role dispatch cannot instantiate a write tool** (fail-closed registry; D-11 requires this test to ship) | Python unit | `pytest verifier/tests/test_agent.py -k fail_closed_registry` (collects 4 tests) | ✅ `test_agent.py:180-219` | ✅ green |
| D-01 / SC3 | `ExpandTidepool` applies the per-sibling image override (divergent N=2) | Go unit | `go test ./internal/reporter/... -run TestExpandTidepool` | ✅ `materialize_test.go:918` | ✅ green |
| MIG-04 / SC2 | Floor-verdict judge template yields `GateDecision` with **floor**, not comparative, semantics | Go template test | `go test ./internal/systemloop/ -run TestRenderShadowFloorPrompt -count=1` (4 subtests) *(rev-3 correction: the planned Python `-k floor_semantics` half never existed **by design** — 57-04 kept "shadow" a Go-side template-selection key; the image's generic verdict path is already pinned by `test_verdict.py`)* | ✅ `evaluator_prompt_test.go:110` | ✅ green |
| MIG-04 / SC2 | Per-rung promotion applies `PromotionTarget{Level, Field:"image"}` and rolls back to the exact `PreviousValue` | Go unit + envtest | `go test ./internal/systemloop/ -run 'TestPromotion_\|TestRollback_\|TestPromotionRollback_\|TestReapplyPromotion_' -count=1` *(rev-3 correction: old `-run TestApplyPromotion`/`TestApplyRollback` matched nothing — actual funcs are `TestPromotion_*`/`TestRollback_*`)* | ✅ `promotion_test.go` | ✅ green |
| D-10 | Egress deny-all + proxy allowlist blocks an unlisted host and permits a listed one | kind integration (Layer B) | `go test ./test/integration/kind/ -run TestEgressPolicyBoundary` (needs live kind cluster) | ✅ `egress_policy_test.go:97` | ✅ green (recorded — 57-12 live kind run; caught + root-fixed the egress-proxy selector bug) |
| SYS-02 / SC3 | Shadow-pair dispatches as a real N=2 consumer of the Phase-56 fan-out primitive (no bespoke mechanism) | Go unit + envtest | `go test ./internal/controller/ -run Tidepool -count=1` *(rev-3 correction: old `-run TestTidepool` matched nothing — funcs are `TestComputeTidepoolReadiness_*`, `TestSucceedTidepoolQuorum_*`, etc.)* | ✅ `tidepool_test.go` | ✅ green |
| MIG-02 / root fix | The planner termination stub carries the **tidepool-expanded** `childCount`, so an `envReadOK=false` fallback cannot mis-gate succession (P51 verdict-relay twin) | Python unit | `pytest verifier/tests/test_envelope.py -k child_count` (10 tests) · `pytest verifier/tests/test_planner_dispatch.py -q` (10 tests) | ✅ both | ✅ green |
| MIG-01 / D-G1 | `EnvelopeIn.Rung` is on the wire in Go and Python and its JSON key parity is pinned by ONE shared Go-emitted golden, not two independently-typed literals | Go unit + Python unit | `go test ./pkg/dispatch/... -run 'Rung\|Envelope\|WriteCapable' -count=1` · `make test-langgraph-verifier` (reads `pkg/dispatch/testdata/envelope_in_golden.json` via `conftest.py`) | ✅ golden + `conftest.py` reference | ✅ green |
| MIG-01 / D-G1 | `EnsureWorktree` materializes a worktree for a rung sibling and still refuses an ordinary hierarchy planner (the D-A4 non-regression) | Go unit | `go test ./internal/harness/... -run EnsureWorktree` (7 subtests incl. rung-sibling + D-A4 short-circuit) | ✅ `worktree_test.go:68-274` | ✅ green |
| MIG-04 / D-G2 | Two distinct `tide/wt-<uid>` branches exist live, one per sibling, each with a commit; the baseline ref is derivable and non-vacuous | kind live lap (manual tier) | `python3 .../57-18-branch-isolation-proof/check_branches.py` | ✅ authored | ✅ green (recorded — 57-18 live lap) |
| MIG-04 / D-02 | The applied `SystemExperiment.spec.baseline.ref` is sibling 0's own `tide/wt-<uid>` branch — never the placeholder, never the run branch | kind live lap (manual tier) | folded into plan 57-15 Task 1's `<automated>` (asserts `baseline-ref-applied.txt` line 3 == `"tide/wt-" + ` line 2 == line 4) | ✅ authored | ✅ green (recorded — 57-15 live lap) |
| MIG-04 / SC2 | The promotion flip and the exact-`PreviousValue` rollback are machine-verified, not asserted in prose | kind live lap (manual tier) | `python3 .../57-15-rung1-billable-proof/check_promotion.py` | ✅ authored | ✅ green (recorded — PASS (approval path), exit 0; cited in 57-VERIFICATION.md) |
| SYS-02 / SC3 | The shadow-pair rung is declared ONCE on `TidepoolSpec.Rung` and stamped uniformly onto every sibling — a cross-rung pair is unrepresentable, with no CEL uniformity rule | Go unit | `go test ./internal/reporter/... -run TestExpandTidepool` · `go test ./internal/controller/ -run TestDispatchLevelForTask -count=1` | ✅ `materialize_test.go` · `dispatch_helpers_test.go:910` (resolver table shipped, 57-07 Task 3) | ✅ green |

### Gap-closure plans 57-19..57-23 (added by revision 3 — post-dated revision 2)

| Plan | Req | Behavior | Test Type | Automated Command | Status |
|------|-----|----------|-----------|-------------------|--------|
| 57-19 | MIG-04 / SYS-02 | A `Rung!=""` tidepool winner's empty branch never integrates (`succeededTaskBranches` exclusion); zero-child materialization is a hard failure (`--require-children`); `ensureRungWinnerCarried` gates reduce succession | Go envtest + unit | `make test` (Ginkgo: `git_writer_test.go:234` rung-exclusion spec, `tidepool_test.go:1045` winner-carry happy path) · `go test ./cmd/tide-reporter/ -run RequireChildren -count=1` | ✅ green |
| 57-20 | MIG-01 / MIG-02 | Planner system-prompt emission contract (`render_planner_system_prompt`) + deterministic `EmissionExhaustedError` reclassification of planner-only `GraphRecursionError` | Python unit | `pytest verifier/tests/test_planner_prompt.py -q` (6 tests) | ✅ green |
| 57-21 | MIG-04 | Task-dispatch attempt derivation is idempotent about the current dispatch's own in-flight Job (relap2 race); genuine exhaustion still reaches `ExceededAttempts` | Go unit | `go test ./internal/controller/ -run 'TestPrepareDispatch_\|TestDispatch_PostJobCreationConflict' -count=1` (4 tests, RED-first) | ✅ green |
| 57-22 | MIG-04 / SYS-02 | Floor evidence reads a sibling's REAL `EnvelopeOut.ChildCRDs` (not a structurally-zero live-CRD scan); collision-free winner-carry reporter Job naming | Go unit + envtest + kind | `go test ./internal/controller/ -run TestEnsureRungWinnerCarried -count=1` · `make test` (systemloop shadow-evaluator specs) · kind: `shadow_winner_carry_test.go` (Ginkgo `Label("kind")`) | ✅ green (kind spec recorded — 57-22/57-23 live runs) |
| 57-23 | MIG-04 / SYS-02 | `--winner-carry` skips the `ChildrenAlreadyMaterialized` pre-check on the winner-carry dispatch only; every ordinary planner dispatch keeps the guard (flag-off pin) | Go unit | `go test ./cmd/tide-reporter/ -run WinnerCarry -count=1` · `go test ./internal/controller/ -run TestBuildReporterJob_WinnerCarryArg -count=1` | ✅ green |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky · "(recorded)" = live-lap/kind evidence recorded in the owning plan's SUMMARY or 57-VERIFICATION.md, not re-run by the revision-3 audit (no cluster up)*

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

- **`make lint`** (golangci-lint, `Makefile:291-292`) — ~~confirmed NOT invoked anywhere in `.github/workflows/`~~ **CLOSED by plan 57-12 Task 2**: now wired at `.github/workflows/lint.yml:29` and `ci.yaml:109` (re-verified by grep, 2026-07-30). The phase verifier also re-ran it locally: GREEN (0 issues) at HEAD `3525d0ef`.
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
**Revision 3:** validation audit sign-off 2026-07-30 (`/gsd:validate-phase 57`) — see audit below.

---

## Validation Audit 2026-07-30

| Metric | Count |
|--------|-------|
| Gaps found | 10 |
| Resolved | 10 |
| Escalated | 0 |

All 10 gaps were **documentation-level** — zero missing or red tests, so no
`gsd-nyquist-auditor` spawn and no new test files:

- **5 stale automated commands** in the Per-Task Map that would silently no-op
  (`-run TestPlannerDispatch`, `-run TestPlannerReEmit`, `-run TestApplyPromotion`/
  `TestApplyRollback`, `-run TestTidepool` — Go's `-run` filter no-ops on zero matches —
  plus `pytest -k floor_semantics`, which collects nothing). Each corrected in place with
  an inline *(rev-3 correction)* note; every replacement command was **executed green**
  during this audit. The floor-semantics case is a design shift, not a missed test:
  57-04 deliberately kept floor semantics Go-side (`system_shadow.tmpl` +
  `TestRenderShadowFloorPrompt`).
- **5 missing rows** for gap-closure plans 57-19..57-23, which post-date revision 2.
  All five suites already exist and run green; rows added.

**Evidence, all observed 2026-07-30:** `make test` (full Layer A envtest) exit 0, no FAIL
lines · `make test-langgraph-verifier` 185 passed · targeted Go reruns of every corrected
command: ok (11 + 6 named PASS in the 57-19..23 batch) · plain packages
(`internal/reporter`, `internal/harness`, `pkg/dispatch`, `cmd/tide-reporter`) ok.
**Not re-run:** Layer B kind (`make test-int`) and the live-lap checkers — no cluster up;
these rows are marked "(recorded)" and rest on the 57-12/57-18/57-15 (and 57-19/57-21/
57-22/57-23) recorded runs plus the APPROVED 57-VERIFICATION.md gate. This mirrors the
verifier's own disclosed coverage note.
