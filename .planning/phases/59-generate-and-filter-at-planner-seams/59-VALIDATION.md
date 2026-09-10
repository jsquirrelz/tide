---
phase: 59
slug: generate-and-filter-at-planner-seams
status: draft
nyquist_compliant: true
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

- **After every task commit:** Run the package-scoped `go test` for the touched packages (or `make test-langgraph-verifier` for the Python task in 59-03)
- **After every plan wave:** Run Layer A envtest (`make test` / envtest suite)
- **Before `/gsd:verify-work`:** Full `make test-int` must be green in MAKE_EXIT + zero-FAIL form, PLUS the ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) — wired into 59-11 as phase acceptance
- **Max feedback latency:** 120 seconds (quick path)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 59-01-T1 | 59-01 | 1 | FAN-04 | T-59-01-01/02 | CEL floor N>=2 + enum reject | unit (build) | `go build ./api/... && go vet ./api/...` | ✅ api types | ⬜ pending |
| 59-01-T2 | 59-01 | 1 | FAN-04 | T-59-01-01 | additive rails override | unit (build) | `go build ./api/...` | ✅ project_types | ⬜ pending |
| 59-01-T3 | 59-01 | 1 | FAN-04 | — | deterministic CRD regen | unit (build) | `make generate && make manifests && go build ./...` | ✅ Makefile | ⬜ pending |
| 59-02-T1 | 59-02 | 1 | FAN-04 | T-59-02-01 | fail-closed level parse | unit | `go test ./pkg/dispatch/... -run TestParseGenerateFilterLevelDefaults` | ❌ Wave 0 (new) | ⬜ pending |
| 59-02-T2 | 59-02 | 1 | FAN-04 | T-59-02-03 | fail-closed {n} probe | unit | `go test ./pkg/dispatch/... -run TestHasGenerateFilterRequest` | ❌ Wave 0 (extend envelope_test) | ⬜ pending |
| 59-02-T3 | 59-02 | 1 | FAN-04 | T-59-02-01/02 | OFF-by-default + os.Exit(1) | unit + helm | `go build ./cmd/manager/... && helm template ./charts/tide` | ✅ chart/manager | ⬜ pending |
| 59-03-T1 | 59-03 | 1 | FAN-04 | T-59-03-01 | one env, empty=off | unit | `go test ./internal/dispatch/podjob/... -run TestBuildFilterEnv` | ❌ Wave 0 (extend jobspec_test) | ⬜ pending |
| 59-03-T2 | 59-03 | 1 | FAN-04 | T-59-03-01/02 | PVC-scoped, fail-visible read | unit (pytest) | `python -m pytest cmd/tide-langgraph-verifier/verifier/tests/test_filter_evidence.py -q` | ❌ Wave 0 (new) | ⬜ pending |
| 59-03-T3 | 59-03 | 1 | FAN-04 | T-59-03-03 | single-token verifier prompt | unit (render) | `go test ./internal/subagent/common/... -run TestSystemFilterTemplate` | ❌ Wave 0 (render test) | ⬜ pending |
| 59-04-T1 | 59-04 | 1 | FAN-04 | T-59-04-01/03 | delete via existing PAT surface | unit (scratch remote) | `go test ./pkg/git/... -run TestDeleteBranch` | ❌ Wave 0 (new) | ⬜ pending |
| 59-04-T2 | 59-04 | 1 | FAN-04 | T-59-04-02 | delete only after stage | unit | `go test ./cmd/tide-push/... -run 'TestParseDeleteBranches|TestDeleteBranchesFlag'` | ❌ Wave 0 (extend main_test) | ⬜ pending |
| 59-05-T1 | 59-05 | 2 | FAN-04 | T-59-05-02 | index tiebreak, floor-clear | unit (pure Go) | `go test ./internal/controller/... -run TestPickFilterWinner` | ❌ Wave 0 (new tidepool_filter_test) | ⬜ pending |
| 59-05-T2 | 59-05 | 2 | FAN-04 | T-59-05-03/05 | ReadOnly, concurrency-capped, zero judge | unit | `go test ./internal/controller/... -run 'TestDispatchTidepoolReduce_Filter|TestFilterVerifierConcurrency'` | ❌ Wave 0 | ⬜ pending |
| 59-05-T3 | 59-05 | 2 | FAN-04 | T-59-05-02/04 | fail-closed classify, once-only settle | unit | `go test ./internal/controller/... -run TestHandleTidepoolFilterCompletion` | ❌ Wave 0 | ⬜ pending |
| 59-06-T1 | 59-06 | 3 | FAN-04 | T-59-06-01/02 | extend formula, no double-count | unit | `go test ./internal/controller/... -run TestEnsureTidepoolGroupReservation` | ✅ extend tidepool_rails_test | ⬜ pending |
| 59-06-T2 | 59-06 | 3 | FAN-04 | T-59-06-03 | ceiling per level, no clamp | unit | `go test ./internal/controller/... -run 'TestResolveTidepoolRails|TestResolveGenerateFilter'` | ✅ extend dispatch_helpers_test | ⬜ pending |
| 59-07-T1 | 59-07 | 4 | FAN-04 | T-59-07-01/02 | idempotent, cascaded, not self-dispatched | unit (envtest) | `go test ./internal/controller/... -run TestEnsureRungHostingChain` | ❌ Wave 0 (new hosting_chain_test) | ⬜ pending |
| 59-07-T2 | 59-07 | 4 | FAN-04 | T-59-07-01/04 | dark=unchanged, over-shape PARK | unit (envtest) | `go test ./internal/controller/... -run 'TestGenerateFilterTrigger|TestReconcilePlannerDispatch'` | ❌ Wave 0 | ⬜ pending |
| 59-08-T1 | 59-08 | 5 | FAN-04 | T-59-08-02 | winner verdict self-skips 2nd dispatch | unit | `go test ./internal/controller/... -run 'TestApplyLevelLoopStatus|TestFilterWinnerLoopSubstitution'` | ✅ extend level_verify_unit_test | ⬜ pending |
| 59-08-T2 | 59-08 | 5 | FAN-04 | T-59-08-01/03 | zero-clear escalates, never APPROVED | unit | `go test ./internal/controller/... -run TestGenerateFilterZeroClear` | ❌ Wave 0 (tidepool_filter_test) | ⬜ pending |
| 59-09-T1 | 59-09 | 5 | FAN-04 | T-59-09-01/02 | dark envelope, gate-gated ceiling | unit | `go build ./... && go test ./internal/controller/... -run TestGenerateFilterEmitterEnvelope` | ❌ Wave 0 | ⬜ pending |
| 59-09-T2 | 59-09 | 5 | FAN-04 | T-59-09-03 | correct emitter templates + ratchets | unit (ratchet) | `go test ./internal/subagent/common/... -run 'PlannerTemplate|ByteRatchet'` | ✅ prompt_templates_test | ⬜ pending |
| 59-10-T1 | 59-10 | 6 | FAN-04 | T-59-10-03 | all-N record, bounded, redacted | unit | `go test ./internal/controller/... -run 'TestGenerateFilterSalvage|TestEnsureRoundEntries'` | ❌ Wave 0 (new salvage_test) | ⬜ pending |
| 59-10-T2 | 59-10 | 6 | FAN-04 | T-59-10-01/02/04 | stage-before-prune, siblings-minus-winner, once | unit | `go test ./internal/controller/... -run TestSalvageStageThenPrune` | ❌ Wave 0 | ⬜ pending |
| 59-11-T1 | 59-11 | 7 | FAN-04 | T-59-11-01 | rails-bounded, no OOM, winner-only | integration (kind, zero-spend) | `go vet ./test/integration/kind/...` (live run in T2) | ❌ Wave 0 (new kind spec) | ⬜ pending |
| 59-11-T2 | 59-11 | 7 | FAN-04 | T-59-11-02/03 | MAKE_EXIT+zero-FAIL + ci gates | integration + ci gates | `make lint && make test-int; echo "MAKE_EXIT=$?"` | ✅ Makefile | ⬜ pending |
| 59-12-T1 | 59-12 | 8 | FAN-04 | T-59-12-01 | budget-capped both-legs fixture | fixture | `ls test/integration/kind/testdata/generate-filter-fixture/` | ❌ Wave 0 (new fixture) | ⬜ pending |
| 59-12-T2 | 59-12 | 8 | FAN-04 | T-59-12-01..04 | live winner-only + salvage + prune within cap | manual + kind (billable) | `make lint && make test-int` (+ operator sign-off) | ✅ Makefile | ⬜ pending |
| 59-13-T1 | 59-13 | 9 | FAN-04 | T-59-13-01/02/03 | hard-fail escalates seam via onExhaustion, never APPROVED | unit | `go test ./internal/controller/... -run TestGenerateFilterRegenHardFail` | ✅ extend tidepool_filter_test | ⬜ pending |
| 59-13-T2 | 59-13 | 9 | FAN-04 | T-59-13-04 | inline prompt written at expand time, no staging race | unit | `go test ./internal/reporter/... -run TestExpandTidepool` | ✅ extend materialize_test | ⬜ pending |
| 59-14-T1 | 59-14 | 10 | FAN-04 | T-59-14-02/03 | round siblings gate on in-namespace prompt-writer Job; writer failure escalates seam fail-closed | unit | `go test ./internal/controller/... -run TestRoundPromptWriterGate` | ✅ extend tidepool_filter_test | ✅ green |
| 59-14-T2 | 59-14 | 10 | FAN-04 | T-59-14-01 | reporter --write-round-prompt mode writes the seed's prompt, fail-closed on missing flag/Task | unit | `go test ./cmd/tide-reporter/... -run TestRunWriteRoundPrompt` | ✅ extend main_test | ✅ green |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

New test files/tables to create RED-first (extend existing tables where one exists — `tidepool_test.go`,
`tidepool_rails_test.go`, `verify_panel_test.go`, `envelope_test.go`, `jobspec_test.go`, `main_test.go`,
`prompt_templates_test.go` precedents; don't fork):

- [ ] `pkg/dispatch/generate_filter_defaults_test.go` (new) — fail-closed level-defaults parser (59-02)
- [ ] `pkg/dispatch/envelope_test.go` (extend) — generateFilter {n} probe (59-02)
- [ ] `internal/dispatch/podjob/jobspec_test.go` (extend) — FilterCandidateUID env (59-03)
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_filter_evidence.py` (new) — pod-side single-candidate substitution (59-03)
- [ ] `internal/subagent/common/prompt_templates_render_test.go` (extend) — system_filter.tmpl single-token render (59-03)
- [ ] `pkg/git/branch_delete_test.go` (new) — DeleteBranch spike + scratch-remote delete (59-04)
- [ ] `cmd/tide-push/main_test.go` (extend) — --delete-branches parse + sequencing (59-04)
- [ ] `internal/controller/tidepool_filter_test.go` (new) — pick + filter reduce + zero-clear routing (59-05, 59-08)
- [ ] `internal/controller/tidepool_rails_test.go` (extend) — 2N reservation formula (59-06)
- [ ] `internal/controller/dispatch_helpers_test.go` (extend) — phase/milestone/project maxShape resolution (59-06)
- [ ] `internal/controller/hosting_chain_test.go` (new) — per-Rung scratch chain synthesis + trigger (59-07)
- [ ] `internal/controller/level_verify_unit_test.go` (extend) — D-08 loop-status substitution (59-08)
- [ ] `internal/controller/generate_filter_salvage_test.go` (new) — salvage record + stage-then-prune (59-10)
- [ ] `test/integration/kind/generate_filter_ceiling_test.go` (new) — zero-spend mechanics prong (59-11)
- [ ] `test/integration/kind/testdata/generate-filter-ceiling-fixture/` (new) — stub-image ceiling fixture (59-11)
- [ ] `test/integration/kind/testdata/generate-filter-fixture/` (new) — real billable both-legs fixture (59-12)
- [ ] `internal/controller/tidepool_filter_test.go` (extend) — hard-fail seam escalation RED-first regression + non-filter/Rung-empty scope guard + re-reconcile idempotency (59-13)
- [ ] `internal/reporter/materialize_test.go` (extend) — ExpandTidepool inline-prompt write site + no-writer/scope-guard cases (59-13)
- [x] `internal/controller/tidepool_filter_test.go` (extend) — round prompt-writer Job structural gate RED-first incident + writer-failure escalation + re-reconcile idempotency + non-round scope guard (59-14)
- [x] `cmd/tide-reporter/main_test.go` (extend) — --write-round-prompt mode + parseFlags Args round-trip (59-14)

*Existing infrastructure (envtest + kind harness + pytest suite) covers the frameworks; every new spec extends
an existing analog suite from Phases 56/57/58.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Two live billable proofs (config-declared + planner-emitted legs, plan seam) | FAN-04 | Real API spend + operator evidence review per the live-billable-proof rule (D-18) | Fresh kind cluster per constrained-VM recipe; plan-seam gate ON; budget cap set; both legs run; evidence bundle committed; operator sign-off (59-12) |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or Wave 0 dependencies (59-12-T2 is the one checkpoint, `<human-check>` + automated ci gates)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references
- [x] No watch-mode flags
- [x] Feedback latency < 120s (quick path is package-scoped go test)
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** ready for execution
