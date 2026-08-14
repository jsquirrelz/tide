---
phase: 64
slug: address-tech-debt-usage-population-integration-seams-d-1-f1-
status: verified
threats_open: 0
asvs_level: 1
created: 2026-08-13
---

# Phase 64 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.
> Register authored at plan time across all 7 plan `<threat_model>` blocks (64-01..64-07);
> this audit verifies each declared disposition against current HEAD. No blind scan performed.

---

## Trust Boundaries

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| verifier seat Pod → manager | Seat pod writes an arbitrary 4KB termination message the manager turns into a gate decision; pod runs untrusted LLM-driven code | Gate verdicts (authorization-adjacent) |
| CRD schema → operator | Shipped CRD description text rendered by `kubectl explain` | Public documentation |
| operator → controller | `tide cull` sets Spec.Culled; controller stamps Status.Phase=Culled and must not wedge | Cull markers, phase state |
| tidepool group → wave scheduler | Sibling phases drive reduce readiness and shared wave-capacity accounting across groups | Occupancy / capacity counts |
| in-process ReservationStore → dispatch gates | Reserved totals gate dispatch against the project-wide cap and per-node envelopes | Reserved cents |
| operator config → dispatch pod | TIDE_PRICING_OVERRIDES_JSON crosses Helm values → manager → pod env; validated both sides | Pricing override JSON |
| pod-computed cost → manager budget accounting | Cents value the pod writes drives budget rollups, cap enforcement, SystemExperiment CostCents | usage block (tokens, cents, model ID) |
| LLM provider response → pod | usage_metadata may be absent, null, or unexpectedly typed per vendor/model | Provider token counts |
| pod termination message → manager | Stub hard-capped at 4096 bytes by the kubelet; over-cap truncation corrupts the read | TerminationStub JSON |
| local operator key → cluster | ~/.tide/anthropic.key mounted as a cluster Secret for the live lap; credproxy mints short-lived tokens | API key material |
| live provider API → billed account | Plan 64-07 spends real money against the operator's account | Billable dispatches |

---

## Threat Register

| Threat ID | Category | Component | Disposition | Mitigation | Status |
|-----------|----------|-----------|-------------|------------|--------|
| T-64-01 | Tampering | internal/dispatch/podjob ReadVerifierPanelOut | mitigate | Every seat verdict re-derived through `pkgdispatch.ClassifyVerdict` before the results append — `internal/dispatch/podjob/backend.go:511-523`; pinned by `TestReadVerifierPanelOut_NonCanonicalGateDecision_ClassifiesBlocked` (backend_test.go:972) | closed |
| T-64-02 | Elevation of Privilege | internal/controller reduceGateDecisions | mitigate | Fold-entry re-derivation via `ClassifyVerdict` (`internal/controller/verify_panel.go:91-104`); `TestReduceGateDecisions_NonCanonicalVerdict_NeverApproved` (verify_panel_test.go:182) covers dominance AND quorum's below-threshold worstVerdict branch | closed |
| T-64-03 | Spoofing | verify-panel seat labels | accept | Existing controls verified at HEAD: IN-03 seat-index bounds check `seatIdx < 0 || seatIdx >= expectedSeats` (backend.go:447) + `ErrPanelSeatLabelDuplicated` (backend.go:367); plan changed neither. See Accepted Risks R-64-01 | closed |
| T-64-04 | Information Disclosure | CRD description text | accept | Corrected example is a public, anonymously-pullable image reference (`api/v1alpha3/project_types.go:209` — `ghcr.io/jsquirrelz/tide-langgraph-verifier:v1.0.9`); no secret/host/tenant data in schema. See Accepted Risks R-64-02 | closed |
| T-64-05 | Denial of Service | internal/controller computeTidepoolReadiness | mitigate | `LevelPhaseCulled` recognized as terminal (`internal/controller/tidepool.go:138`, folds into the Failed arm — terminal, never succeeded); `TestComputeTidepoolReadiness_Culled_CountsAsTerminal_NeverSucceeded` (tidepool_test.go:129) | closed |
| T-64-06 | Denial of Service | internal/controller tidepoolWaveCapCheck | mitigate | Culled counts as occupancy-terminal AND reservation-drop (`internal/controller/tidepool_rails.go:229-247`); `TestTidepoolWaveCapCheck_OtherGroupCulledSibling_DoesNotHoldCapacity` (tidepool_rails_test.go:286) + `TestTidepoolWaveCapCheck_GroupLessCulledMember_TerminalNeverConsumesCapacity` (:401) | closed |
| T-64-07 | Elevation of Privilege | reduce.minSuccess accounting | mitigate | Culled increments terminal only, never succeeded; `TestComputeTidepoolReadiness_CulledBelowMinSuccess_GroupFailed` (tidepool_test.go:152) exists and pins it | closed |
| T-64-08 | Spoofing | Task Status.Phase | accept | Existing control verified: status subresource RBAC marker `tasks/status` (`internal/controller/task_controller.go:350`); controllers are the sole writers. See Accepted Risks R-64-03 | closed |
| T-64-09 | Denial of Service | internal/budget ReservationStore | mitigate | `ReleaseDerived` sweeps the culled task's own key namespace (`internal/budget/reservation.go:246-263`), wired into the cull path at `internal/controller/cull_refund.go:534` (T-64-09 cited in-code at :526); `TestReservationStore_ReleaseDerived{,_NoDerivedKeysIsNoOp,_NilReceiver}` (reservation_test.go:349,382,401) | closed |
| T-64-10 | Tampering | internal/controller buildCullRefundPlan | mitigate | Committed measured with `budget.SubtreeCommittedCentsIncludingDerived` before release (`internal/controller/cull_refund.go:601`, helper at `internal/budget/subtree.go:264`); `TestCullRefund_MeasureBeforeRelease` (cull_refund_test.go:96) | closed |
| T-64-11 | Elevation of Privilege | ReleaseDerived prefix sweep | mitigate | Sweep bounded to `taskUID + "-"` prefix (`internal/budget/reservation.go:250`); `TestCullRefund_NonCulledSiblingDerivedKeysSurvive` (cull_refund_test.go:543) asserts a non-culled sibling's bare AND derived keys survive; sibling-survival also asserted in `TestReservationStore_ReleaseDerived` | closed |
| T-64-12 | Denial of Service (cap bypass, inverted) | ReservationStore.TotalReserved | accept | Locking test present as declared: `TestReservationStore_TotalReserved_IncludesDerivedKeys` (reservation_test.go:465) pins that stranded derived keys still count against the cap (conservative, never toward overspend). See Accepted Risks R-64-04 | closed |
| T-64-13 | Tampering | verifier/pricing.py price rows | mitigate | Bidirectional golden pin: `test_pricing_table_matches_go_golden` (cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py:21) + `TestPricingTableGolden_MatchesCompiledTables` (internal/pricing/pricing_test.go:97) | closed |
| T-64-14 | Denial of Service (budget exhaustion) | unknown-model pricing | mitigate | `lookup` does exact hit + single date-suffix strip only — deliberately NO prefix/family matching; miss returns `conservative_tier(vendor)` (never zero) and `build_usage` reports `pricingFallbackModel` (verifier/pricing.py:136-155, 260-261) | closed |
| T-64-15 | Tampering | TIDE_PRICING_OVERRIDES_JSON parsing | mitigate | Pod-side re-validation mirrors `ParsePricingOverrides` rules (`_merge_overrides`, verifier/pricing.py:272-336: input/output > 0, cache ≥ 0, object-of-objects, int-not-bool/float); `effective_table` (:337-365) rejects the WHOLE document on any violation, falls back to compiled rates, names the offending model on stderr | closed |
| T-64-16 | Information Disclosure | price table contents | accept | Prices are public list rates; golden adds no new data class (T-14-03 disposition unchanged). See Accepted Risks R-64-05 | closed |
| T-64-17 | Denial of Service | verifier/agent.py usage aggregation | mitigate | Summation is total: `_safe_int` / `_add_usage_entry` / `_aggregate_usage` contribute 0 for missing/None/non-int/negative, never raise (agent.py:205-286, T-64-17 cited in-code); sink populated under try/finally around the invoke (agent.py:366-386) so a raised agent loop still yields a populated sink | closed |
| T-64-18 | Tampering | termination-stub size invariant | mitigate | usage joined BEFORE the reason-truncation loop; only reason shrinks; strictly-under-4096 preserved (verifier/envelope.py:533-598); `test_write_termination_stub_with_usage_and_oversized_reason_stays_small` (tests/test_envelope.py:473) pins full usage block + 10KB reason | closed |
| T-64-19 | Information Disclosure | usage block contents | accept | `build_usage` emits only numeric counters/cents plus the model ID (pricing.py:242-262) — no prompt text, secret, or repo content; redaction boundary unchanged. See Accepted Risks R-64-06 | closed |
| T-64-20 | Tampering | provider-reported token counts | accept | Spend bounded controller-side by ReserveEstimateCents reservations, concurrency caps, and the project-wide cap — none derived from the pod-reported value (usage is display/rollup only; "no cap or gate reads it", agent.py:353). See Accepted Risks R-64-07 | closed |
| T-64-21 | Repudiation | failure-path usage reporting | mitigate | `usage` kwarg threaded through `_fail` (verifier/__main__.py:1221-1227), `_fail_emission_miss` (:193-194), and `_empty_diff_blocked` (:367-368), written onto BOTH terminal documents at every post-model failure site | closed |
| T-64-22 | Tampering | fabricated zero usage on pre-model failures | mitigate | Pre-model `_fail` sites pass no usage (in-code T-64-22 comment, __main__.py:857-861); strict key-absence test `test_main_build_model_failure_writes_no_usage_key` (tests/test_agent.py:705) asserts `"usage" not in` out.json AND stub | closed |
| T-64-23 | Denial of Service | assembly inside the terminal write path | mitigate | `_as_count`/`build_usage` total over inputs (pricing.py:210-262); `_assemble_usage` never raises (__main__.py:826-836); best-effort `except OSError: pass` around envelope writes preserved (__main__.py:242, :395) | closed |
| T-64-24 | Tampering | TIDE_PRICING_OVERRIDES_JSON at the assembly site | mitigate | Single assembly site `_assemble_usage` reads the env var and routes ONLY through `pricing.effective_table` (__main__.py:834-835); no other cost path reads the env or bypasses validation (sole call site verified) | closed |
| T-64-25 | Denial of Service (financial) | live conformance lap | mitigate | Driver refuses to run without an explicit cap: `hack/scripts/conformance-provider.sh:134-137` (fixture `hierarchy.yaml:91` carries `absoluteCapCents: 500`); cheap tier claude-haiku-4-5 both attempts, exactly one retry taken, $0.40 total observed spend (64-usage-live-proof.md) | closed |
| T-64-26 | Information Disclosure | API key handling | mitigate | Key stays in the harness-created cluster Secret, never echoed/logged/written by the driver (conformance-provider.sh:71-74); evidence file inspected in full — digests, cent totals, token counts, UIDs, SHAs only; no key material, signed token, or prompt text (64-usage-live-proof.md) | closed |
| T-64-27 | Repudiation | evidence integrity | mitigate | Provenance section records HEAD commit `be30eec4` and every loaded image digest, with digest identity across both attempts confirmed via `docker inspect` (64-usage-live-proof.md:16-28) | closed |
| T-64-28 | Tampering | soft-passing the proof | mitigate | Fixed-in-advance interpretation rules applied verbatim (64-usage-live-proof.md:345-370): LEG 3 recorded as a distinct pre-existing defect (routed to inserted Phase 64.1 by operator decision), assertions/caps/fixtures explicitly not weakened; blocking human checkpoint recorded — "Decision: approved" operator sign-off (:379-402) | closed |
| T-64-29 | Denial of Service | internal/controller ensureTidepoolGroupReservation | mitigate | Culled recognized in the terminal computation and BOTH derived-slot guards (tidepool_rails.go:468-487); regression tests `TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfBareOrDerivedKeys` (tidepool_rails_test.go:861) + `..._NoReinflationOfTournamentSeats` (:917) drive a culled sibling through a co-sibling's admission and assert nothing returns | closed |

*Status: open · closed*
*Disposition: mitigate (implementation required) · accept (documented risk) · transfer (third-party)*

---

## Accepted Risks Log

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| R-64-01 | T-64-03 | Seat-label spoofing already bounded by IN-03 index range check (backend.go:447) and ErrPanelSeatLabelDuplicated (backend.go:367); Phase 64 added no new label trust | Plan 64-01 threat model / secure-phase audit | 2026-08-13 |
| R-64-02 | T-64-04 | CRD description example is a public ghcr.io image reference; no secret, host, or tenant data enters the schema | Plan 64-01 threat model / secure-phase audit | 2026-08-13 |
| R-64-03 | T-64-08 | Status.Phase written only by controllers via the API server; status-subresource RBAC (task_controller.go:350) is the existing, unchanged control | Plan 64-02 threat model / secure-phase audit | 2026-08-13 |
| R-64-04 | T-64-12 | Pre-fix stranded derived keys erred conservative (counted AGAINST the cap, never toward overspend); property locked by TestReservationStore_TotalReserved_IncludesDerivedKeys (reservation_test.go:465) so a refactor cannot silently reopen a cap bypass | Plan 64-03 threat model / secure-phase audit | 2026-08-13 |
| R-64-05 | T-64-16 | Price table contents are public list rates (existing T-14-03 disposition); the golden adds no new data class | Plan 64-04 threat model / secure-phase audit | 2026-08-13 |
| R-64-06 | T-64-19 | usage block carries token counts, cent totals, and a model ID only — no prompt text, secret, or repository content; redaction boundary unchanged | Plan 64-05 threat model / secure-phase audit | 2026-08-13 |
| R-64-07 | T-64-20 | TIDE has no independent token oracle; provider-reported counts are relayed for accounting/display. Spend remains bounded by controller-side ReserveEstimateCents reservations, concurrency caps, and the project-wide cap, none of which derive from this value | Plan 64-05 threat model / secure-phase audit | 2026-08-13 |

*Accepted risks do not resurface in future audit runs.*

---

## Threat Flags (execution-time)

No `## Threat Flags` sections present in any of the seven plan SUMMARYs. One
implementation-time discovery is recorded here for the audit trail
(informational — it carries an explicit operator disposition, so it is NOT an
unregistered flag):

- **tide-push Job-name collision / boundary-push starvation** (surfaced by plan
  64-07's live proof, LEG 3 attempt 1): `triggerArtifactPush` and
  `triggerBoundaryPush` share the deterministic Job name
  `tide-push-<project.UID>`, letting the single-flight guard starve the
  task-integrating push (liveness/DoS class, pre-existing — predates Phase 64,
  confirmed via git history against the prior conformance record's commit).
  Operator disposition recorded in 64-usage-live-proof.md:392-402: routed to
  inserted **Phase 64.1** as a dedicated fix phase; root-cause record in this
  phase's deferred-items.md.

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-08-13 | 29 | 29 | 0 | gsd-security-auditor (/gsd-secure-phase 64, State-B) |

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer)
- [x] Accepted risks documented in Accepted Risks Log
- [x] `threats_open: 0` confirmed
- [x] `status: verified` set in frontmatter

**Approval:** verified 2026-08-13
