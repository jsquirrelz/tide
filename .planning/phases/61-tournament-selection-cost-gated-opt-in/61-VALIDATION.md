---
phase: 61
slug: tournament-selection-cost-gated-opt-in
status: final
nyquist_compliant: true
wave_0_complete: false
created: 2026-08-04
finalized: 2026-08-04
---

# Phase 61 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (Ginkgo v2.28 + Gomega, envtest Layer A, kind Layer B) |
| **Config file** | Makefile (`test`, `test-int` targets) |
| **Quick run command** | `go test ./internal/controller/... ./internal/reporter/... ./pkg/dispatch/... ./internal/subagent/common/...` |
| **Full suite command** | `make test-int` (read MAKE_EXIT + grep `^--- FAIL\|^FAIL\s`, never Ginkgo-SUCCESS-only) |
| **Estimated runtime** | ~60s quick / ~20min full (kind Layer B) |

---

## Sampling Rate

- **After every task commit:** Run the quick command scoped to touched packages
- **After every plan wave:** Run `make test-int` in MAKE_EXIT + FAIL-grep form
- **Before `/gsd:verify-work`:** Full suite must be green
- **Max feedback latency:** 120 seconds (quick tier)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| 61-01·T1 | 61-01 | 1 | FAN-05 | T-61-02 | schema regen zero-diff; no hand-edited CRD YAML | envtest/regen | `make generate manifests && git diff --exit-code config/crd/bases api/v1alpha3/zz_generated.deepcopy.go` | ⬜ | ⬜ pending |
| 61-01·T2 | 61-01 | 1 | FAN-05 | T-61-01 | CEL floor N>=2, NO ceiling (rail governs) | envtest | `go test ./internal/controller/... -run TestTidepoolSchema -count=1` | ⬜ | ⬜ pending |
| 61-02·T1 | 61-02 | 1 | FAN-05 | — | fail-closed defaults parse (reuse VerifyPanel) | unit | `go test ./pkg/dispatch/... -run TestParseTournamentLevelDefaults -count=1` | ⬜ | ⬜ pending |
| 61-02·T2 | 61-02 | 1 | FAN-05 | — | chart OFF by default everywhere | build/helm | `go build ./cmd/manager/... ./internal/controller/... && helm template charts/tide >/dev/null; grep -c 'tournament' charts/tide/values.yaml` | ⬜ | ⬜ pending |
| 61-03·T1 | 61-03 | 2 | FAN-05 | T-61-03a | whole-shape N*(1+K)+1 reservation; incremental-charge untouched; all call sites updated | envtest | `go build ./internal/controller/... && go test ./internal/controller/... -run TestEnsureTidepoolGroupReservation -count=1` | ⬜ | ⬜ pending |
| 61-03·T2 | 61-03 | 2 | FAN-05 | T-61-06 | fail-closed per-candidate fold (BLOCKED on read gap); zero-clear routes to regen/exhaustion (never Succeeded) | unit/envtest | `go test ./internal/controller/... -run 'TestRankTournamentCandidates\|TestCollectTournamentDecisions\|TestTournamentZeroClearRouting' -count=1` | ⬜ | ⬜ pending |
| 61-03·T3 | 61-03 | 2 | FAN-05 | T-61-01b | N*K atomic admission, no head-to-head Job, no partial panel | envtest | `go test ./internal/controller/... -run TestDispatchTournamentPanel -count=1` | ⬜ | ⬜ pending |
| 61-03·T4 | 61-03 | 2 | FAN-05 | T-61-10 | round-staging gate covers tournament (candidates wait for staged PromptPath); non-round groups no-op | unit | `go build ./internal/controller/... ./internal/reporter/... ./cmd/tide-reporter/... && go test ./internal/reporter/... -run 'TestWriteRoundPrompt\|TestExpandTidepool' -count=1` | ⬜ | ⬜ pending |
| 61-04·T1 | 61-04 | 3 | FAN-05 | T-61-08 | merge prompt per-runner-up scope + no-rewrite; render-test pinned, NOT ratcheted | render test | `go test ./internal/subagent/common/... -run 'TestRenderTournamentMergePrompt\|TestRender' -count=1` | ⬜ | ⬜ pending |
| 61-04·T2 | 61-04 | 3 | FAN-05 | T-61-03/04/11 | redacted graft prompt; PromptPath staged before dispatch; Role="planner" (no new role); reservation-gated retry; stub deleted | envtest | `go build ./internal/controller/... && go test ./internal/controller/... -run 'TestTournamentMerge\|TestEnsureTournamentMerge' -count=1` | ⬜ | ⬜ pending |
| 61-04·T3 | 61-04 | 3 | FAN-05 | T-61-07/11 | prompt-staging gate; winner-carry keyed on merge member UID (Pitfall 5); D-06 re-entry; narrow retry | envtest | `go test ./internal/controller/... -run 'TestTournamentMerge\|TestEnsureTournamentMerge' -count=1` | ⬜ | ⬜ pending |
| 61-05·T1 | 61-05 | 3 | FAN-05 | T-61-05/12 | seed carries tournament/-prefixed PromptPath + SharedContext (stageable); D-12 conflict consts; generate-filter untouched | build/vet | `go build ./internal/controller/... ./api/... && go vet ./internal/controller/...` | ⬜ | ⬜ pending |
| 61-05·T2 | 61-05 | 3 | FAN-05 | T-61-09 | both trigger legs; TournamentN dark-when-zero; D-12 park at call site (not CEL) | build/vet | `go build ./internal/controller/... ./pkg/dispatch/... && go vet ./internal/controller/...` | ⬜ | ⬜ pending |
| 61-05·T3 | 61-05 | 3 | FAN-05 | T-61-01/12 | closed gate zero Tasks; seed prefix asserted; over-maxShape parks (rail not OOM); D-12 both-gates parks | envtest | `go test ./internal/controller/... -run 'TestTriggerTournamentRound\|TestTournamentGenerateFilterMutualExclusion' -count=1` | ⬜ | ⬜ pending |
| 61-06·T1 | 61-06 | 4 | FAN-05 | — | additive salvage fields; tournament record redacted | build/vet | `go build ./internal/controller/... && go vet ./internal/controller/...` | ⬜ | ⬜ pending |
| 61-06·T2 | 61-06 | 4 | FAN-05 | — | stage-then-prune ordering; salvage record persisted before prune | envtest | `go test ./internal/controller/... -run 'TestSalvage\|TestStageAndPrune\|TestTournamentSalvage' -count=1` | ⬜ | ⬜ pending |
| 61-06·T3 | 61-06 | 4 | FAN-05 | — | planner emission directive; ratchet co-bump same commit (STRICT) | unit/ratchet | `go test ./internal/eval/... ./internal/subagent/common/... -count=1` | ⬜ | ⬜ pending |
| 61-07·T1 | 61-07 | 5 | FAN-05 | — | fixture: both legs, rails leg, D-12, budget cap, stub verdicts | fixture presence | `test -d test/integration/kind/testdata/tournament-fixture && ls test/integration/kind/testdata/tournament-fixture/` | ⬜ | ⬜ pending |
| 61-07·T2 | 61-07 | 5 | FAN-05 | — | cheap-tier kind mechanics spec (MAKE_EXIT + FAIL-grep) | kind Layer B | `make test-int > /tmp/61-07-clean-run.log 2>&1; echo "MAKE_EXIT=$?"; grep -nE '^--- FAIL\|^FAIL\s' /tmp/61-07-clean-run.log` | ⬜ | ⬜ pending |
| 61-07·T3 | 61-07 | 5 | FAN-05 | — | ci.yaml-only gates wired into phase verification | lint/gate | `make lint; make verify-dashboard-freshness` | ⬜ | ⬜ pending |
| 61-08·T1 | 61-08 | 6 | FAN-05 | all | live billable proof: reservation==component sum before first Job, peak pods ≤ ceiling, settled ≤ reserved, record staged, winner-carry materialized | live billable | `grep -nE 'reservation\|peak pods\|settled\|graft provenance\|winner-carry\|SPEND' .planning/phases/61-tournament-selection-cost-gated-opt-in/61-08-billable-proof/RESULT.md` | ⬜ | ⬜ pending |
| 61-08·T2 | 61-08 | 6 | FAN-05 | all | operator sign-off on the live proof (checkpoint:human-verify) | human-verify | (blocking checkpoint — operator confirms RESULT.md assertions) | ⬜ | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [ ] `internal/controller/tidepool_schema_test.go:110-122` — currently asserts `Strategy: "tournament"` is REJECTED; must flip to ACCEPT in the SAME commit that grows the `ReduceSpec.Strategy` enum (61-01 Task 2, RESEARCH.md landmine). This is the phase's only Wave 0 item and it is performed in-plan (61-01), not as a separate scaffold plan.

*No `<automated>` MISSING markers exist across the 8 plans — every task carries a concrete automated command, so no separate Wave 0 test-scaffold plan is required. Existing infrastructure (envtest tables, kind Layer B harness, `shadow_winner_carry_test.go` / `tidepool_filter_test.go` precedents, reporter `materialize_test.go` round-write cases) covers the rest.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| SC4 live billable proof (both trigger legs, plan seam) | FAN-05 | Real spend + real cluster; live-billable-proof rule | Cheap-tier laps → billable lap per 61-CONTEXT.md D-15; assert reservation==component sum before first Job, peak pods ≤ ceiling, settled ≤ reserved, record staged, winner-carry materialized (61-08) |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or Wave 0 dependencies (every task carries a concrete automated command; 61-08·T2 is the operator checkpoint on 61-08·T1's live proof)
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references (none — the sole Wave 0 item is the in-plan 61-01 schema flip)
- [x] No watch-mode flags
- [x] Feedback latency < 120s (quick tier)
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** final
</content>
