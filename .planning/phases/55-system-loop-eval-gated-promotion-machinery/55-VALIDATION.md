---
phase: 55
slug: system-loop-eval-gated-promotion-machinery
status: ready
nyquist_compliant: true
wave_0_complete: false
created: 2026-07-22
---

# Phase 55 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | Ginkgo v2.28 + Gomega (Layer A envtest) for reconcile logic; plain `go test` for pure functions (manifest intersection, eval-pool math, prompt rendering) |
| **Config file** | none new — reuses the standard envtest bootstrap (new `internal/systemloop/suite_test.go` mirrors `internal/controller/suite_test.go`, created in 55-04 Task 1) and `test/integration/kind` (Layer B) |
| **Quick run command** | `go test ./internal/systemloop/... ./api/v1alpha3/...` |
| **Full suite command** | `make test` (Layer A, `-short` envtest) · `make test-int` (Layer A full + Layer B kind) at phase gate |
| **Estimated runtime** | quick tier ~20 seconds · `make test` ~3–5 minutes |

---

## Sampling Rate

- **After every task commit:** Run `go test ./internal/systemloop/... ./api/v1alpha3/...`
- **After every plan wave:** Run `make test` (Layer A)
- **Before `/gsd:verify-work`:** `make test-int` full suite must be green (read `MAKE_EXIT`, not just the Ginkgo summary), PLUS the live billable proof this milestone's binding constraint requires (55-08 — every new loop-closing path needs a live proof attached to verification, not deferred)
- **Max feedback latency:** ~30 seconds (quick tier)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 55-01-01 | 01 | 1 | SYS-01, SYS-03, SYS-04 | T-55-01 / T-55-02 | CEL requires promotion target for config/runtime kinds; ChangedPaths bounded MinItems=1/MaxItems=100 | build + grep | `go build ./api/... && grep -c "SchemeBuilder.Register(&SystemCandidate{}" api/v1alpha3/system_candidate_types.go && grep -c "SchemeBuilder.Register(&SystemExperiment{}" api/v1alpha3/system_experiment_types.go` | ❌ W0 (new type files) | ⬜ pending |
| 55-01-02 | 01 | 1 | SYS-01 | T-55-03 | status carries no aggregates (verify-no-aggregates gate) | unit + generation gate | `make manifests generate && make verify-no-aggregates && go test ./api/v1alpha3/... && ls config/crd/bases/ \| grep -c "systemcandidates\|systemexperiments"` | ✅ (extends `api/v1alpha3/schema_test.go`) | ⬜ pending |
| 55-02-01 | 02 | 2 | SYS-03 | T-55-04 | structural pre-dispatch manifest intersection — never LLM-judged | unit | `go test ./internal/systemloop/ -run TestManifestIntersection -v && go test ./internal/systemloop/ -run TestProtectedPaths -v` | ❌ W0 (new package; tests land with the code) | ⬜ pending |
| 55-02-02 | 02 | 2 | SYS-04 | T-55-05 / T-55-06 | halt typed to SystemExperiment only; unset/zero cap fail-closes | unit | `go test ./internal/systemloop/ -run TestEvalHeadroom -v && go test ./internal/systemloop/ -run TestEvalBudgetHalt -v && go test ./internal/systemloop/ -run TestSumSettledEvalSpend -v` | ❌ W0 (same new package) | ⬜ pending |
| 55-03-01 | 03 | 2 | SYS-01 | T-55-07 / T-55-08 / T-55-09 | explicit-target system approval; ProjectRef equality check before annotation write | unit | `go test ./cmd/tide/ -run TestApprove -v` | ✅ (extends `cmd/tide/approve_test.go`) | ⬜ pending |
| 55-04-01 | 04 | 3 | SYS-01 | T-55-13 | evaluator template has no gate-command semantics (Phase-51 trap absent); coverage-not-conservatism findings guidance | unit + envtest | `go test ./internal/systemloop/ -run TestEvaluatorPrompt -v && go test ./internal/systemloop/ -run TestSuite -v 2>/dev/null \|\| go test ./internal/systemloop/ -v` | ❌ W0 (`suite_test.go` envtest bootstrap created here) | ⬜ pending |
| 55-04-02 | 04 | 3 | SYS-01, SYS-03, SYS-04 | T-55-10 / T-55-11 / T-55-12 | block/halt/park paths precede any Job creation; never touches checkDispatchHolds | envtest | `go test ./internal/systemloop/ -v && go build ./...` | ❌ W0 (experiment tests land with the controller) | ⬜ pending |
| 55-05-01 | 05 | 4 | SYS-01 | T-55-14 / T-55-15 / T-55-16 | fail-closed verdict classification; evidence packet recorded on status for every terminal path | unit | `go build ./internal/systemloop/ && go test ./internal/systemloop/ -run TestExperimentCompletion -v` | ✅ (suite from 55-04) | ⬜ pending |
| 55-05-02 | 05 | 4 | SYS-01 | T-55-15 | park/settle paths proven via stub verdict reader | envtest | `go test ./internal/systemloop/ -v` | ✅ (suite from 55-04) | ⬜ pending |
| 55-06-01 | 06 | 5 | SYS-01 | T-55-19 / T-55-20 | record-before-apply promotion; rollback reads recorded Level/Field/PreviousValue, never re-derives | unit | `go test ./internal/systemloop/ -run TestPromotion -v && go test ./internal/systemloop/ -run TestRollback -v` | ✅ (suite from 55-04) | ⬜ pending |
| 55-06-02 | 06 | 5 | SYS-01 | T-55-17 / T-55-18 | promotion only inside the CheckApprove branch; one-shot annotation consume | envtest + Layer A | `go test ./internal/systemloop/ -v && make test` | ✅ (suite from 55-04) | ⬜ pending |
| 55-07-01 | 07 | 5 | SYS-01, SYS-04 | T-55-21 / T-55-22 | second reservation-store instance (never the production store); provider resolution via injected chokepoint | build + grep | `go build ./cmd/manager/ && grep -c "systemloop" cmd/manager/main.go` | ✅ (wiring — build/grep gates, no new test file) | ⬜ pending |
| 55-07-02 | 07 | 5 | SYS-04 | T-55-23 | isolation greps: zero ConditionEvalBudgetHalt in production chokepoint; zero internal/eval imports in systemloop; "system" never enters GatePolicy | lint + suite + grep gates | `make lint && make test && bash -c 'test "$(grep -c ConditionEvalBudgetHalt internal/controller/dispatch_helpers.go)" = 0' && bash -c 'test "$(grep -rc "jsquirrelz/tide/internal/eval\"" internal/systemloop/ \| awk -F: "{s+=\$2} END {print s}")" = 0'` | ✅ (guard gates over existing tree) | ⬜ pending |
| 55-08-01 | 08 | 6 | SYS-01, SYS-03, SYS-04 | T-55-24 / T-55-25 | zero-billable pre-flight: full static suite + free-path live checks before any spend | suite + live free-path | `make test && make lint && test -d .planning/phases/55-system-loop-eval-gated-promotion-machinery/55-LIVE-evidence` | ✅ (existing suites + evidence dir check) | ⬜ pending |
| 55-08-02 | 08 | 6 | SYS-01, SYS-03, SYS-04 | T-55-24 / T-55-26 | single-dispatch billable proof; raw timestamped captures indexed in EVIDENCE.md | live + artifact grep | `test -f .planning/phases/55-system-loop-eval-gated-promotion-machinery/55-LIVE-evidence/EVIDENCE.md && grep -c "approve-system\|--system" .planning/phases/55-system-loop-eval-gated-promotion-machinery/55-LIVE-evidence/EVIDENCE.md` | ✅ (artifact gate) | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

*55-08 Task 3 is a blocking `checkpoint:human-verify` (operator sign-off) — exempt from the automated-command rule by design; see Manual-Only Verifications.*

---

## Wave 0 Requirements

- [ ] `api/v1alpha3/system_candidate_types.go` + `api/v1alpha3/system_experiment_types.go` — new CRD types, zero existing coverage (created in 55-01 Task 1; schema-test cases land same plan, Task 2)
- [ ] `internal/systemloop/` package — entirely new, no existing test scaffolding (unit tests land with the code in 55-02; `suite_test.go` envtest bootstrap created in 55-04 Task 1)
- [ ] `cmd/tide/approve_test.go` — existing file, new `findAwaitingSystem`/`--system` cases (55-03)
- [ ] `make manifests generate` (55-01 Task 2) must run before any envtest referencing the new kinds will pass — ordering enforced structurally by the wave graph (55-01 is Wave 1; all envtest consumers are Wave 3+)

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live billable proof: evaluate → park at AwaitingApproval → approve → promote → rollback on a real kind cluster | SYS-01, SYS-03, SYS-04 | Milestone binding constraint (STATE.md): every new loop-closing path requires a live billable proof attached to its verification record, not deferred — "wired but never ran the shipped path" is this project's recurring defect class; real spend + cluster behavior cannot be simulated | 55-08 Tasks 1–2: pre-flight free checks, then single billable dispatch; evidence captured with timestamps and indexed in `55-LIVE-evidence/EVIDENCE.md` |
| Operator sign-off on the System-loop live proof | SYS-01 | Human authority: evidence informs, the human decides; blocking `checkpoint:human-verify` regardless of `workflow.auto_advance` | 55-08 Task 3 presents how-to-verify steps verbatim; resume on "approved"; approval + evidence paths recorded in 55-08-SUMMARY.md frontmatter |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or Wave 0 dependencies (55-08 Task 3 is a blocking human checkpoint — exempt by design)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references (types + manifests land Wave 1; new-package test scaffolding lands with the code in Waves 2–3)
- [x] No watch-mode flags
- [x] Feedback latency < 30s (quick tier)
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** approved 2026-07-22 (revision pass — checker independently confirmed every task carries a concrete, fast automated command; this document transcribes the plan set + 55-RESEARCH.md Validation Architecture)
