---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1
verified: 2026-08-13T16:04:11Z
status: passed
score: 16/16 must-haves verified
overrides_applied: 0
verified_at_head: b3dbe19c
requirements_verified: [D-1, F1, F2, F3]
gates_run:
  - "go build ./... — exit 0"
  - "make lint (golangci-lint v2.11.4 + tide-lint + DAG-05/SUB-01 import guards) — 0 issues"
  - "unit tier (go test -short, envtest assets, e2e + test/integration excluded) — exit 0, 0 FAIL"
  - "cmd/tide-langgraph-verifier pytest — 438 passed"
  - "make manifests — zero CRD/chart drift"
falsification_tests_run:
  - "Mutated internal/pricing/testdata/pricing_table_golden.json in place: Go TestPricingTableGolden_MatchesCompiledTables FAILED and pytest test_pricing_table_matches_go_golden FAILED, both naming the drifted row. Golden restored, tree clean. The cross-language ratchet is real and bidirectional, not decorative."
  - "Independent reproduction of the live proof's cost value at HEAD: pricing.build_usage('anthropic','claude-haiku-4-5',{'input_tokens':19057,'output_tokens':711,'iterations':5}) → estimatedCostCents 3, exactly the create-salute-function out.json value recorded in 64-usage-live-proof.md."
info_observations:
  - "SC4 literal-vs-refined wording: pre-model failure paths (build_model failure, envelope-missing/invalid, unsupported-vendor, unknown-role, worktree-setup-failed, prompt-unresolved, reduce-context-missing) deliberately write NO usage key rather than a fabricated zero. This is the planned refinement in 64-06 must-have #4, documented at each site and pinned by test_main_build_model_failure_writes_no_usage_key. Every path that actually reached the model carries usage. Concept satisfied; letter of 'including the failure paths' narrowed on purpose."
  - "The live proof (64-usage-live-proof.md) ran at be30eec4, before the two post-review fixes landed. Diff be30eec4..HEAD over image-bearing files is exactly agent._safe_int's `>= 0` clamp and pricing._as_count, plus their tests — both are non-negative/type coercions that are byte-identical no-ops on the valid-int values the live run produced. Independently corroborated by reproducing the live 3-cent value at HEAD (above). The proof remains representative."
  - "Which usage-capture path fired live (get_usage_metadata_callback vs the AIMessage-sum fallback) is still unobserved, as disclosed in 64-05-SUMMARY and the proof doc. The live iteration counts (4/5/7) with proportionate token totals are inconsistent with a last-message-only under-count, and both paths are unit-covered; end-to-end result is proven regardless."
  - "internal/controller/verify_panel.go (+24) was modified outside any plan's declared files_modified. It is the code-review-driven F1 defense-in-depth (canonicalize at the fold entry, closing dominanceVerdict AND worstVerdict at the source). Scope addition is coherent with the phase goal, not scope creep."
  - "5 Info findings from 64-REVIEW.md (IN-01..IN-05) are documented-not-fixed by design. None intersects a success criterion: IN-01/IN-02 are override-path edge cases (cost stays conservative), IN-03 is a comment-only maximality invariant, IN-04 is a pre-existing terminalReason inconsistency, IN-05 is a pre-existing cull-refund optimistic-lock window."
follow_ups:
  - "Phase 64.1 (triggerArtifactPush/triggerBoundaryPush single-flight Job-name collision) is operator-directed in 64-usage-live-proof.md's sign-off but does not yet exist in ROADMAP.md — orchestrator action after this phase closes, per that record. Verified untouched by phase 64: git log over 12753941..HEAD returns zero commits against internal/controller/{artifact_push,boundary_push}.go."
  - "Manager-side budget.RollUpUsage still accumulates pod-authored EstimatedCostCents with no sign guard (noted in 64-REVIEW WR-01). Pod side is now clamped at two layers; the manager-side guard is unclaimed by any phase."
---

# Phase 64: Address tech debt: usage population + integration seams (D-1, F1, F2, F3) — Verification Report

**Phase Goal:** The four v1.0.10 milestone-audit tech-debt items are closed at the root: real token usage and cost settle on the wire from every dispatch (D-1), the last raw-cast verdict chokepoint fails closed (F1), the cull cascade and tidepool machinery agree on what "terminal" and "released" mean (F2), and no shipped CRD artifact names a removed image (F3).

**Verified:** 2026-08-13T16:04:11Z at HEAD `b3dbe19c`
**Status:** passed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths

ROADMAP Success Criteria (SC1–SC6) merged with the distinct plan-frontmatter must-haves (T7–T16); duplicates collapsed into the roadmap wording.

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| SC1 | A verify-panel seat's non-canonical `gateDecision` classifies BLOCKED, never approved-equivalent, inside the dominance/quorum/worst fold (F1) | VERIFIED | `internal/dispatch/podjob/backend.go:510-524` marshals each seat's `GateDecision` and re-derives through `pkgdispatch.ClassifyVerdict` after BOTH resolution branches; marshal failure itself falls to `VerdictBlocked`. `ClassifyVerdict` (`pkg/dispatch/verdict.go:102-118`) is a closed 3-value enum defaulting to BLOCKED. Second chokepoint added at the fold entry (`internal/controller/verify_panel.go:90-113`) so `dominanceVerdict`/`worstVerdict` can no longer receive a non-canonical string at all. `TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked` (lowercase `"approved"` seat, identified by distinguishing Usage) and `TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved` both PASS. |
| SC2 | A culled tidepool sibling counts as terminal for reduce readiness and wave capacity, and never counts toward `reduce.minSuccess` (F2) | VERIFIED | `computeTidepoolReadiness` (`internal/controller/tidepool.go:138-147`) gives `LevelPhaseCulled` its own arm: `terminal++`, never `succeeded++`. `tidepoolTerminalCount:102` includes it. Wave capacity: `isTerminalSiblingPhase` (`tidepool_rails.go:233-237`) includes Culled and is consulted at both `tidepoolWaveCapCheck` sites (`:304`, `:310`). A Culled sibling can neither vote nor win a quorum — `countQuorumApprovals:303` and `pickQuorumWinner:328` both gate on `== LevelPhaseSucceeded`. 4 regression tests PASS. |
| SC3 | Culling a sibling mid-round releases its derived `<uid>-filter` / `<uid>-filter-seat<i>` reservations, and the cull refund measures those same reservations before releasing them (F2) | VERIFIED | `ReservationStore.ReleaseDerived` (`internal/budget/reservation.go:246-263`) prefix-sweeps `<uid>-` without touching the bare key; called per culled UID in `refundSeed` (`cull_refund.go:532-535`) alongside the existing `Release`. Measurement precedes release: `buildCullRefundPlan` runs at `cull_refund.go:504`, the release loop at `:532`, and it uses `budget.SubtreeCommittedCentsIncludingDerived` (`subtree.go:264`) → `TotalReservedForIncludingDerived` (`reservation.go:305-320`), so measured set == released set. `TestCullRefund_TidepoolDerivedKeys_ReleasedAndMeasured` PASSES. |
| SC4 | Every dispatch through the LangGraph image writes a populated `usage` block — summed across the agent loop, priced in-pod against a golden-pinned table honoring `TIDE_PRICING_OVERRIDES_JSON` — on both `out.json` and the termination stub, including the failure paths (D-1) | VERIFIED | Enumerated all 39 terminal-write/`_fail` sites in `__main__.py`: every site downstream of a `run_agent_fn` call passes `usage=_assemble_usage(env, raw_usage)` (`:1019, 1023, 1026, 1045, 1048, 1098, 1101, 1108, 1200-1216`), including all four `except` arms. The 10 sites that omit usage are all pre-model (see Info note). Single assembly site `_assemble_usage:815-836` → `pricing.effective_table` + `pricing.build_usage`. Both writers accept and join `usage` (`envelope.py:344-345, 587-588`). 438 pytest PASS. |
| SC5 | A live cheap-tier billable lap shows non-zero `Task.status.loopStatus.costCents` and non-zero `Project.status.budget.costSpentCents`, operator-approved (D-1) | VERIFIED | `64-usage-live-proof.md` records two laps on `make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5` with pinned image digests: attempt 1 Task `costCents: 4` / Project `costSpentCents: 22`; attempt 2 (3/3 legs PASS) Task `costCents: 6`, child Task `costCents: 3`, Project `costSpentCents: 18`, `tokensSpent: 130668`. Three raw wire `usage` blocks quoted with non-zero `inputTokens`/`outputTokens`/`estimatedCostCents`. `PricingFallbackActive` absent both attempts. Operator sign-off recorded (commit `2937ca94`). Independently corroborated at HEAD: I recomputed the exact 3-cent value from the recorded 19057/711 tokens. |
| SC6 | Neither shipped CRD YAML references `tide-claude-subagent` (F3) | VERIFIED | `grep -c` returns 0 in both `config/crd/bases/tideproject.k8s_projects.yaml` and `charts/tide-crds/templates/project-crd.yaml`; `grep -rl` over all of `config/` and `charts/` returns nothing. Source doc comment now reads `ghcr.io/jsquirrelz/tide-langgraph-verifier:v1.0.9` (`api/v1alpha3/project_types.go:209`), mirrored at `:501` / `:503` of the two YAMLs. `make manifests` produces zero drift — generation is genuinely in sync, not hand-patched. |
| T7 | A co-sibling's dispatch-admission reconcile never re-adds a culled sibling's bare or derived reservation keys | VERIFIED | `ensureTidepoolGroupReservation` builds `estimates` behind two distinct predicates (`tidepool_rails.go:476-495`): `!isTerminalSiblingPhase` gates the bare key, `!isNeverVerifiedSiblingPhase` gates the `-filter` and `-filter-seat<i>` keys. Culled is in BOTH, so neither key class is re-added — the exact regression that would have silently reversed `refundSeed`'s release on the next reconcile. `TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfBareOrDerivedKeys` + `..._NoReinflationOfTournamentSeats` PASS. |
| T8 | A non-culled sibling's derived reservations survive another sibling's cull | VERIFIED | `ReleaseDerived` is scoped to `taskUID + "-"`, and the predicate split keeps a Succeeded candidate's verifier slot held (documented `tidepool_rails.go:462-475`). `TestCullRefund_NonCulledSiblingDerivedKeysSurvive` PASSES. |
| T9 | A stranded derived reservation still counts against the project-wide cap (no cap bypass) | VERIFIED | `TestReservationStore_TotalReserved_IncludesDerivedKeys` (`internal/budget/reservation_test.go:465`) PASSES — `TotalReserved()` (what `HasHeadroom` sums) has always ranged the whole map, so a derived key never bypasses the cap even before release. |
| T10 | A model missing from the price table bills at the vendor's conservative tier and reports the unmatched model ID, never zero | VERIFIED | `lookup` (`pricing.py:143-155`) returns `(conservative_tier(vendor), False)` with deliberately no prefix/family matching; `build_usage` sets `pricingFallbackModel` when `not ok`. Live spot-check at HEAD: unknown model on 100k/1k tokens → `estimatedCostCents: 105` + `pricingFallbackModel` set (never 0). |
| T11 | Operator pricing overrides delivered via `TIDE_PRICING_OVERRIDES_JSON` are honored in-pod | VERIFIED | Pod side: `PRICING_OVERRIDES_ENV = "TIDE_PRICING_OVERRIDES_JSON"` (`__main__.py:41`) read in `_assemble_usage:834` → `pricing.effective_table` → `_merge_overrides` re-validating the same rules as Go's `ParsePricingOverrides` (whole-document validation, never partial merge). Transport side is genuinely wired and pre-existing: `jobspec.go:664-672` stamps the env var on the subagent container when `PricingOverridesJSON != ""`, pinned by `jobspec_test.go:927-1094` (both the set and the absent case). Not an inert code path. |
| T12 | A price-row edit on either side of the language boundary turns the other side red | VERIFIED (falsification-tested) | Not accepted on test-existence. I mutated one rate in `internal/pricing/testdata/pricing_table_golden.json` and re-ran both suites: Go `TestPricingTableGolden_MatchesCompiledTables` FAILED naming `anthropic/claude-fable-5` with the `-update` remediation, and pytest `test_pricing_table_matches_go_golden` FAILED at the row assertion. Golden restored; `git status` clean. Python parity is bidirectional (both key-set equality and per-row equality, `test_pricing.py:21-47`). |
| T13 | The agent loop's token usage is aggregated across every model invocation, not just the final message | VERIFIED | `_aggregate_usage` (`agent.py:238-280`) sums over `get_usage_metadata_callback()`'s `.values()`, and falls back to summing `usage_metadata` across ALL `AIMessage` entries — explicitly never last-message-only. `iterations` counts `AIMessage` instances. `test_run_agent_sums_usage_across_rounds` PASSES. |
| T14 | `write_termination_stub` can carry usage and still serializes strictly under the 4096-byte K8s termination-message cap | VERIFIED | usage is joined at `envelope.py:587-588` BEFORE the truncation loop at `:597`, so the loop's size accounting includes it; only `reason` shrinks. `test_write_termination_stub_with_usage_and_oversized_reason_stays_small` and `test_main_agent_error_with_oversized_reason_and_usage_stays_under_stub_cap` PASS. |
| T15 | Aggregation never raises inside the terminal write path | VERIFIED | `run_agent` populates the sink in a `finally` (`agent.py:384-386`), so an exception mid-loop still reports burned tokens. `_safe_int` and `_as_count` are total over any input (post-review WR-01/WR-02 fixes, landed RED-first: `53e6f2a8`/`aa127245`, `eae5a01f`/`c416f8cb`). Live spot-check: `build_usage` with `input_tokens=-1000000, output_tokens=None` returns all-zeros without raising. |
| T16 | A dispatch that never reached the model writes no usage rather than a fabricated zero | VERIFIED | All 10 pre-model `_fail` sites omit `usage=` and are annotated as such (`__main__.py:856-860, 987-991, 1074-1082`). `test_main_build_model_failure_writes_no_usage_key` PASSES. |

**Score:** 16/16 truths verified

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/dispatch/podjob/backend.go` | Per-seat verdict re-derivation through `ClassifyVerdict` | VERIFIED | +22 lines at `:510-524`; substantive, imported, exercised by 2 tests |
| `internal/controller/verify_panel.go` | Fold-entry canonicalization (review-driven addition) | VERIFIED | +24 lines; both `dominanceVerdict` and `quorumVerdict` now receive `canonicalDecisions` |
| `internal/dispatch/podjob/backend_test.go` | RED regression for non-canonical seat verdict | VERIFIED | `TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked`, non-vacuous (asserts the specific seat's verdict, located by distinguishing Usage) |
| `internal/controller/verify_panel_test.go` | Fold invariant test | VERIFIED | `TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved`, 2 subtests (dominance + quorum-below-threshold/worst) |
| `api/v1alpha3/project_types.go` | LangGraph image doc example | VERIFIED | `:209` |
| `config/crd/bases/tideproject.k8s_projects.yaml` + `charts/tide-crds/templates/project-crd.yaml` | Regenerated, no stale image | VERIFIED | 0 hits; `make manifests` drift-free |
| `internal/controller/tidepool.go` | Culled terminal in readiness + terminal-count | VERIFIED | `:102`, `:138-147` |
| `internal/controller/tidepool_rails.go` | Shared `isTerminalSiblingPhase` / `isNeverVerifiedSiblingPhase` predicates at all 5 sites | VERIFIED | `:233-248` definitions; consumed at `:304`, `:310`, `:480`, `:483`, `:490` |
| `internal/controller/tidepool_test.go` / `tidepool_rails_test.go` | Culled regressions | VERIFIED | 6 tests, all PASS |
| `internal/budget/reservation.go` | `ReleaseDerived` + `TotalReservedForIncludingDerived` | VERIFIED | `:246`, `:305`; nil-receiver safe, dedup discipline preserved |
| `internal/budget/subtree.go` | `SubtreeCommittedCentsIncludingDerived` (cull-path only) | VERIFIED | `:264`; general accounting deliberately unchanged |
| `internal/controller/cull_refund.go` | Derived sweep + derived-aware measurement | VERIFIED | `:504` measure, `:532-535` release — ordering preserved |
| `internal/controller/cull_refund_test.go` | First cull × tidepool intersection test in the repo | VERIFIED | 2 tests (`_TidepoolDerivedKeys_ReleasedAndMeasured`, `_NonCulledSiblingDerivedKeysSurvive`); closes the audit's "ZERO tests intersect cull with tidepool" |
| `internal/pricing/testdata/pricing_table_golden.json` + `README.md` | Go-emitted cross-language golden + co-bump rule | VERIFIED | Present; falsification-tested (T12) |
| `internal/pricing/pricing_test.go` | Golden emitter/verifier with `-update` | VERIFIED | `TestPricingTableGolden_MatchesCompiledTables` + `Vendors()`-driven vendor set (a third vendor cannot ship without appearing in the golden) |
| `cmd/tide-langgraph-verifier/verifier/pricing.py` | Ported tables + lookup/cost/cache_savings/effective_table/build_usage | VERIFIED | +364 lines; row-for-row parity proven |
| `cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py` | Parity + formula + override tests | VERIFIED | +392 lines |
| `cmd/tide-langgraph-verifier/Dockerfile` | `pricing.py` in per-file COPY + import guard | VERIFIED | `:113` in the COPY list — the module actually ships in the image |
| `cmd/tide-langgraph-verifier/verifier/agent.py` | `usage_sink` aggregation | VERIFIED | `:238-280`, `:366-386` |
| `cmd/tide-langgraph-verifier/verifier/envelope.py` | `usage` on both writers | VERIFIED | `:344-345`, `:587-588`; byte-identical to pre-D-1 when omitted (proven by test, not inspection) |
| `pkg/dispatch/terminal_reason_test.go` | Go-side golden usage decode | VERIFIED | `:120-147` asserts all 6 usage fields plus the two omitted-optional fields |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` | Single assembly site + threading | VERIFIED | `_assemble_usage:815-836`; +218 lines |
| `64-usage-live-proof.md` | Live evidence + operator sign-off | VERIFIED | 403 lines, digests pinned, both attempts recorded, sign-off section present |

### Key Link Verification

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| `podjob/backend.go` | `pkg/dispatch.ClassifyVerdict` | marshal-then-classify per seat | WIRED | `:516-524`, once per seat after both branches |
| `api/v1alpha3/project_types.go` | both shipped CRD YAMLs | `make manifests` | WIRED | zero drift on re-run |
| `tidepool.go` / `tidepool_rails.go` | `LevelPhaseCulled` | terminal-phase predicates | WIRED | one shared definition each, 5 consumers |
| `cull_refund.go refundSeed` | `budget.ReleaseDerived` | per culled UID, after bare `Release` | WIRED | `:534` |
| `cull_refund.go buildCullRefundPlan` | `budget.SubtreeCommittedCentsIncludingDerived` | measurement before any release | WIRED | `:601`, ordering preserved (T-62-07-02) |
| pytest `test_pricing.py` | `internal/pricing/testdata/pricing_table_golden.json` | `PRICING_TABLE_GOLDEN_FIXTURE` in conftest | WIRED | `conftest.py:65-67`; falsification-tested |
| `__main__.py` | `agent.run_agent usage_sink` | `usage_sink=raw_usage` at all four call sites | WIRED | `:1009, 1042, 1094, 1105` |
| `__main__.py` | `pricing.build_usage` | one assembly site | WIRED | `:836` |
| `__main__.py` | `write_envelope_out` / `write_termination_stub` | `usage=usage` on every post-model write | WIRED | 9 post-model sites |
| shipped image | `Project.Status.Budget.CostSpentCents` | `usage.estimatedCostCents` rolled up | WIRED | Go consumers at `task_controller.go:2168, 2211, 2351, 5159` + `tidemetrics.CostCentsTotal:2533`; proven live (SC5) |
| manager Job spec | pod `TIDE_PRICING_OVERRIDES_JSON` | `jobspec.go:667-672` subagent env | WIRED | pre-existing transport, pinned by set/absent tests |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `pricing.py build_usage` | `usage` dict | `raw_usage` sink populated by `run_agent`'s `finally` from `get_usage_metadata_callback()` / AIMessage sum | Yes — live blocks show 19057/711, 37260/486, 17139/1879 tokens; reproduced 3¢ at HEAD | FLOWING |
| `EnvelopeOut.usage` → `LoopStatus.CostCents` | `out.Usage.EstimatedCostCents` | envelope read → `task_controller.go` accumulators | Yes — Task 6¢/3¢, Project 18¢ live | FLOWING |
| `PanelSeatResult.Decision.Verdict` | per-seat verdict | termination stub → `ClassifyVerdict` | Yes — closed enum, no pass-through | FLOWING |
| `estimates` map in `ensureTidepoolGroupReservation` | reservation keys | live sibling phases | Yes — predicate-gated per phase, not static | FLOWING |
| `cullRefundPlan` | settled/reserved | `SubtreeCommittedCentsIncludingDerived` over the live store | Yes — measured pre-release | FLOWING |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Repo builds | `go build ./...` | exit 0 | PASS |
| Lint gate (the ci.yaml-only gate that has bitten past releases) | `make lint` | `0 issues.`, both import guards clean | PASS |
| Unit tier | `go test -short` over all non-e2e/non-integration packages with envtest assets | exit 0, 0 `FAIL` lines | PASS |
| LangGraph image suite | `.venv/bin/python -m pytest verifier/tests/ -q` | `438 passed in 29.20s` | PASS |
| CRD generation in sync | `make manifests` then `git status --porcelain config/ charts/ api/` | empty | PASS |
| F1/F2 regressions | `go test ./internal/controller/... -run '<6 F2 tests>|<F1 fold test>' -v` | 8 tests + 2 subtests, all PASS | PASS |
| In-pod pricing, valid model | `pricing.build_usage('anthropic','claude-haiku-4-5',{19057,711,5})` | `estimatedCostCents: 3` — matches the live `out.json` exactly | PASS |
| In-pod pricing, unmatched model | `build_usage(... 'totally-unknown-model-xyz' ...)` | `105` cents + `pricingFallbackModel` set, never 0 | PASS |
| In-pod pricing, anomalous input | `build_usage(... input_tokens=-1000000, output_tokens=None ...)` | all-zero dict, no raise | PASS |
| Cross-language ratchet is live | mutate golden → re-run both suites → restore | both FAILED naming the drifted row; tree restored clean | PASS |
| Live billable lap | `make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5` | not re-run — clusters torn down, real spend; evidence + operator sign-off in `64-usage-live-proof.md`, corroborated by the cost reproduction above | SKIP (already human-executed) |

### Probe Execution

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| — | `find scripts -path '*/tests/probe-*.sh'` | no matches; no PLAN declares a probe path | N/A — this project uses `make` gates + a live-proof checkpoint, not probe scripts |

### Requirements Coverage

Phase 64 maps to **no REQUIREMENTS.md IDs** — confirmed by inspection: the traceability table's last rows are `OBS-05`/`OBS-06` (Phases 54/62) and no row references Phase 64. The scope contract is the audit item set from `.planning/v1.0.10-MILESTONE-AUDIT.md` frontmatter `tech_debt` + §6. `F1`/`F2`/`F3`/`D-1` in plan frontmatter are audit item IDs, not REQ-IDs.

| Item | Source Plans | Description (from audit) | Status | Evidence |
|------|-------------|--------------------------|--------|----------|
| D-1 | 64-04, 64-05, 64-06, 64-07 | Verifier image never populates `EnvelopeOut.usage` → `CostCents` settles 0, SYS-04 real-dollar tally inert | SATISFIED | SC4 + SC5 + T10–T16 |
| F1 | 64-01 | `ReadVerifierPanelOut` raw-casts `stub.GateDecision` instead of re-deriving through `ClassifyVerdict` | SATISFIED | SC1 (closed at two chokepoints) |
| F2 | 64-02, 64-03 | Cull × tidepool blind spot: Culled not terminal, derived keys stranded, zero cull×tidepool tests | SATISFIED | SC2 + SC3 + T7–T9; the "zero tests" clause is specifically closed by `cull_refund_test.go` |
| F3 | 64-01 | Stale `tide-claude-subagent` example baked into both shipped CRD YAMLs | SATISFIED | SC6 |

**Orphaned requirements:** none. No REQUIREMENTS.md ID maps to Phase 64, and every audit item in the scope contract is claimed by ≥1 plan and verified above.

**Out-of-scope note:** `tide-claude-subagent` still appears in `docs/INSTALL.md`, `docs/audit/helm-and-supply-chain.md`, `examples/projects/dogfood/*.yaml`, and several Go test fixtures. Audit item F3's text scopes the fix to `project_types.go` + "BOTH shipped CRD YAMLs", and SC6 scopes it to the CRD YAMLs. Those other references are documentation/example/fixture surfaces outside this phase's contract — flagged for visibility, not counted against the goal.

### Anti-Patterns Found

Scanned all 36 non-planning files in the phase diff (`12753941..HEAD`).

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| — | — | `TBD` / `FIXME` / `XXX` | — | **Zero matches.** Debt-marker gate passes. |
| — | — | `TODO` / `HACK` / `PLACEHOLDER` / "not yet implemented" / "coming soon" | — | **Zero matches.** |
| — | — | stub returns (`return null`/`{}`/`[]` with no query) | — | None. Every new function has a real implementation with tests. |

### Human Verification Required

**None pending.** The single human-gated criterion (SC5, live billable lap) was executed and signed off during the phase's wave-3 checkpoint plan (`64-07`, `autonomous: false`), with the decision recorded in `64-usage-live-proof.md` ("Decision: approved") and committed as `2937ca94`. I did not re-run it: the clusters were torn down and the lap costs real money. I did independently corroborate its central number at HEAD by recomputing `estimatedCostCents` from the recorded token counts — it matches exactly.

### Gaps Summary

No gaps. Starting from the hypothesis that the tasks completed but the goal was missed, I could not falsify any of the four closures:

- **F1** is closed at *two* chokepoints, not one — the plan's per-seat re-derivation plus a code-review-driven canonicalization at the fold entry, so `dominanceVerdict`/`worstVerdict` cannot receive a non-canonical string even from a future third caller. The regression test is specific, not vacuous.
- **F2** is closed as a definitional fix (two shared predicates answering two different questions) rather than five scattered `== Culled` comparisons, and it closes the audit's literal complaint — "ZERO tests intersect cull with tidepool" — with the repo's first such tests. Cross-checked the quorum vote/winner paths independently: a Culled sibling can neither vote nor win.
- **D-1** is the load-bearing one, and it survived the hardest checks I could apply: the cross-language golden is a *real* bidirectional ratchet (I mutated it and watched both languages go red, then restored), the `TIDE_PRICING_OVERRIDES_JSON` transport is genuinely stamped on the subagent container rather than being an inert pod-side read, every post-model terminal write carries usage including all four `except` arms, and I reproduced the live proof's exact 3-cent settled value from its recorded token counts at current HEAD. The pre-model paths that write no usage are a deliberate, documented, tested refinement — writing a fabricated zero there would have been the worse outcome.
- **F3** is regeneration-clean, not hand-patched: `make manifests` produces zero drift.

All five gates are green at HEAD `b3dbe19c` (`go build`, `make lint` 0 issues, unit tier exit 0, pytest 438, `make manifests` no drift). The known leftovers are all correctly classified: 5 Info review findings documented-not-fixed (none touches a success criterion), and the LEG-3 boundary-push race verified as pre-existing (zero phase-64 commits touch `artifact_push.go`/`boundary_push.go`) and routed by operator decision to an inserted Phase 64.1 — that phase does not yet exist in ROADMAP.md and is the one open follow-up.

---

_Verified: 2026-08-13T16:04:11Z_
_Verifier: Claude (gsd-verifier)_
