---
phase: 64
slug: address-tech-debt-usage-population-integration-seams-d-1-f1
status: complete
nyquist_compliant: true
wave_0_complete: true
created: 2026-08-13
updated: 2026-08-13
---

# Phase 64 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.
> Derived from `64-RESEARCH.md` § Validation Architecture and the final 7-plan set.

---

## Test Infrastructure

Two suites run side by side this phase: the Go controller/budget/pricing tier and the
Python LangGraph-image tier. Both already exist — neither needs installing.

| Property | Value |
|----------|-------|
| **Framework (Go)** | Go stdlib `testing` (unit) + Ginkgo v2.28/Gomega (envtest & kind tiers) |
| **Framework (Python)** | pytest, in `cmd/tide-langgraph-verifier/.venv` (present; created by `make test-langgraph-verifier`) |
| **Config file** | `Makefile` — targets `test` (line 99), `test-int` (line 137), `test-langgraph-verifier` (line 913), `manifests` (line 63) |
| **Quick run command (Go)** | `go test ./<pkg>/... -run '<TestName>' -v` |
| **Quick run command (Python)** | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/<file>.py -v` |
| **Full suite command (Go)** | `make test` (unit + envtest tier) |
| **Full suite command (Python)** | `make test-langgraph-verifier` |
| **Phase-gate command** | `make test-int` (Layer A envtest + Layer B kind) |
| **Measured quick-run runtime** | Go scoped: **5.1s** wall (`-run TestComputeTidepoolReadiness`, cold `-count=1`, measured 2026-08-13). Python scoped: **2.9s** wall (`pytest verifier/tests/test_envelope.py -q`, 54 passed, measured 2026-08-13). |
| **Estimated full-suite runtime** | `make test` minutes (envtest-dominated); `make test-int` 10+ minutes (kind Layer B). Not measured this session — treated as a merge/gate cost, never a per-task cost. |

**`make test-int` reading discipline (CLAUDE.md, binding):** exit code ≠ "Ginkgo green". The
`test/integration/kind` package bundles plain go-tests alongside the Ginkgo specs. Always read
the echoed `MAKE_EXIT` **and** `grep -nE '^--- FAIL|^FAIL\s'` the log. A `Ran X of Y … SUCCESS!`
line alone does not clear the gate.

---

## Sampling Rate

- **After every task commit:** the task's own `<automated>` command from the map below
  (Go `-run '<TestName>'` or scoped pytest). Measured latency 3–6s — well inside the
  per-commit sampling budget.
- **After every plan completes:** the owning package's full suite —
  `go test ./internal/controller/...` (plans 64-01…64-03), `go test ./internal/pricing/...`
  (64-04 Task 1), or `make test-langgraph-verifier` (64-04 Tasks 2–3, 64-05, 64-06).
- **After every wave:** `make test` (Go) + `make test-langgraph-verifier` (Python).
  Wave 1 = plans 64-01…64-05; Wave 2 = 64-06; Wave 3 = 64-07.
- **Before `/gsd-verify-work`:** `make test-int` green under the `MAKE_EXIT` +
  `^--- FAIL|^FAIL\s` reading discipline above.
- **Max feedback latency:** 10 seconds per task commit.

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 64-01-01 | 01 | 1 | F1 | T-64-01 | A non-canonical seat `gateDecision` string classifies BLOCKED, never approved-equivalent | unit (Go) | `go test ./internal/dispatch/podjob/... -run 'TestReadVerifierPanelOut' -v` | ✅ `backend_test.go` | ⬜ pending |
| 64-01-02 | 01 | 1 | F1 | T-64-02 | Neither selectable fold (dominance, quorum incl. its below-threshold `worstVerdict` path) can launder a non-canonical verdict into APPROVED | unit (Go) | `go test ./internal/controller/... -run 'TestReduceGateDecisions' -v` | ✅ `verify_panel_test.go` | ⬜ pending |
| 64-01-03 | 01 | 1 | F3 | T-64-04 | N/A (doc-string accuracy; no secret or host data enters the CRD schema) | generated-artifact diff + grep gate | `make manifests; grep -rn "tide-claude-subagent" api/v1alpha3/project_types.go config/crd/bases/tideproject.k8s_projects.yaml charts/tide-crds/templates/project-crd.yaml; test $? -eq 1` | ✅ generated files tracked | ⬜ pending |
| 64-02-01 | 02 | 1 | F2 | T-64-05 / T-64-07 | A Culled sibling is terminal but never counts toward `reduce.minSuccess` — no success threshold can be satisfied by a culled candidate | unit (Go) | `go test ./internal/controller/... -run 'TestComputeTidepoolReadiness' -v` | ✅ `tidepool_test.go` | ⬜ pending |
| 64-02-02 | 02 | 1 | F2 | T-64-06 | A Culled sibling stops holding `TidepoolRails.AggregateCap` capacity, so a culled group cannot starve unrelated groups | unit (Go) | `go test ./internal/controller/... -run 'TidepoolWaveCap' -v` | ✅ `tidepool_rails_test.go` | ⬜ pending |
| 64-02-03 | 02 | 1 | F2 | T-64-29 | A co-sibling's dispatch-admission reconcile never re-adds a culled sibling's bare or derived reservation keys — plan 64-03's release cannot be silently reversed live | unit (Go) | `go test ./internal/controller/... -run 'TestEnsureTidepoolGroupReservation' -v` | ✅ `tidepool_rails_test.go` | ⬜ pending |
| 64-03-01 | 03 | 1 | F2 | T-64-09 / T-64-12 | `ReleaseDerived`'s prefix sweep is bounded to the culled task's own key namespace; `TotalReserved()` still counts derived keys, so no project-cap bypass exists | unit (Go) | `go test ./internal/budget/... -run 'TestReservationStore\|TestTotalReserved\|Derived' -v` | ✅ `reservation_test.go` | ⬜ pending |
| 64-03-02 | 03 | 1 | F2 | T-64-10 | Cull-path committed measurement sees derived reservations; general-purpose subtree accounting keeps exact-match semantics (no headroom change outside the cull path) | unit (Go) | `go test ./internal/budget/... -run 'SubtreeCommitted' -v` | ✅ `subtree_test.go` | ⬜ pending |
| 64-03-03 | 03 | 1 | F2 | T-64-10 / T-64-11 | Measure-before-release ordering (T-62-07-02) preserved, so the refund can never over-credit an ancestor envelope; a non-culled sibling's reservations survive | unit (Go) | `go test ./internal/controller/... -run 'TestCullRefund' -v` | ✅ `cull_refund_test.go` | ⬜ pending |
| 64-04-01 | 04 | 1 | D-1 | T-64-13 | The Go-emitted golden pins every rate in both directions — a drifted Go row fails its own test | unit (Go) | `go test ./internal/pricing/... -run 'TestPricingTableGolden\|TestVendors' -v` | ✅ `pricing_test.go` | ⬜ pending |
| 64-04-02 | 04 | 1 | D-1 | T-64-13 / T-64-14 | A drifted Python row fails golden parity; an unknown model bills at the conservative tier and reports `pricingFallbackModel`, never zero-cost | unit (pytest) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_pricing.py -v` | ✅ authored in-task (RED-first) | ⬜ pending |
| 64-04-03 | 04 | 1 | D-1 | T-64-15 | A malformed or hostile `TIDE_PRICING_OVERRIDES_JSON` falls back to compiled rates for the whole document — it can never zero or negate a price | unit (pytest) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_pricing.py -k override -v` | ✅ authored in 64-04-02 | ⬜ pending |
| 64-05-01 | 05 | 1 | D-1 | T-64-17 | Aggregation is total and runs under try/finally — a missing key, `None` metadata, or an agent-loop exception still yields a populated sink and a written terminal envelope | unit (pytest) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_agent.py -v` | ✅ `test_agent.py` | ⬜ pending |
| 64-05-02 | 05 | 1 | D-1 | T-64-18 / T-64-19 | `usage` joins the stub dict BEFORE truncation, so the strictly-under-4096 invariant holds; no prompt text or secret enters either document | unit (pytest) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_envelope.py -v` | ✅ `test_envelope.py` | ⬜ pending |
| 64-06-01 | 06 | 2 | D-1 | T-64-23 / T-64-24 | Cost assembly is total and cannot prevent a terminal document being written; overrides stay validated inside `pricing.effective_table` | unit (pytest, suite) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/ -q` | ✅ suite dir | ⬜ pending |
| 64-06-02 | 06 | 2 | D-1 | T-64-21 / T-64-22 | A dispatch that burned tokens then failed still reports its spend; pre-model failures emit NO usage key, keeping genuine zero-cost distinguishable from unreported | unit (pytest, suite) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/ -q` | ✅ suite dir | ⬜ pending |
| 64-07-01 | 07 | 3 | D-1 | T-64-25 / T-64-26 / T-64-27 | Cheap tier only, 3 dispatches, bounded by the fixture's 500-cent `absoluteCapCents` asserted present before dispatch; evidence records digests and totals only, never key material or prompt text | live integration (kind, billable) + evidence grep gate | `grep -qE 'costSpentCents' .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-usage-live-proof.md && grep -qE 'estimatedCostCents' .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-usage-live-proof.md` | ✅ evidence file authored in-task | ⬜ pending |
| 64-07-02 | 07 | 3 | D-1 | T-64-28 | Interpretation rules are fixed BEFORE the run: a zero rollup with non-zero wire usage is recorded as a different defect, never soft-passed; the blocking human checkpoint is the final control | `checkpoint:human-verify` (see Manual-Only below) | — (blocking operator gate; 64-07-01's grep gate must be green first) | ✅ evidence file from 64-07-01 | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

**Sampling continuity:** 17 of 18 tasks carry an `<automated>` command. The single exception
(64-07-02) is a blocking human checkpoint that reads 64-07-01's automated evidence gate — it
is preceded, not replaced, by automation. No 3 consecutive tasks lack automated verification.

---

## Wave 0 Requirements

**Existing infrastructure covers all phase requirements.** No framework install, no scaffold
plan, no test-harness bootstrap.

Every test file this phase touches already exists and is extended in place (the repo
convention: *extend existing test tables and files; don't fork them*):

- `internal/dispatch/podjob/backend_test.go`, `internal/controller/verify_panel_test.go`,
  `internal/controller/tidepool_test.go`, `internal/controller/tidepool_rails_test.go`,
  `internal/budget/reservation_test.go`, `internal/budget/subtree_test.go`,
  `internal/controller/cull_refund_test.go`, `internal/pricing/pricing_test.go` — all present.
- `cmd/tide-langgraph-verifier/verifier/tests/{test_agent,test_envelope}.py` — present;
  `.venv` present.

Two artifacts do not exist yet and are authored RED-first **inside the task whose
`<automated>` command names them**, so the command is valid at the moment it runs:

- `cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py` — created by 64-04 Task 2.
  (Go's `-run` filter silently no-ops on zero matches; `pytest` hard-errors on a missing file
  target — this is the case that convention guards, and it is satisfied because the file is
  written before the command runs.)
- `.planning/phases/64-.../64-usage-live-proof.md` — created by 64-07 Task 1.

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Operator sign-off on the live cost evidence (64-07 Task 2) | D-1 | Spend authority is a human-authority gate, not an evidence-decided one. Evidence informs; the operator decides whether the observed cent totals and token counts constitute a real end-to-end proof rather than a coincidentally-green run. | Read `64-usage-live-proof.md`: confirm the recorded image digest matches the image loaded into the kind cluster and the HEAD commit matches the phase's merged work (a stale-image lap cannot masquerade as proof); confirm non-zero `estimatedCostCents` on the wire AND a non-zero `costSpentCents` rollup on the CRD status; confirm the run used the cheap tier only. Approve, or reject with the specific number that does not reconcile. |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or a documented human-gate exception (64-07-02, gated behind 64-07-01's automated evidence check)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references — none missing; two files authored in-task before their command runs
- [x] No watch-mode flags (every command is single-shot; `-count=1` where cold-cache timing matters)
- [x] Feedback latency < 10s per task commit (measured: Go 5.1s, pytest 2.9s)
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** pending — awaiting plan-checker re-review (revision round 1, 2026-08-13)
