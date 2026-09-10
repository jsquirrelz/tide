---
phase: 63-multi-provider-endgame-cli-deprecation-decision
verified: 2026-08-12T23:23:59Z
status: passed
score: 51/51 must-haves verified
overrides_applied: 2
overrides:
  - must_have: "A new provider's pricing rows are empirically probed and covered by the drift-check mechanism before that provider dispatches billable work."
    reason: "CONTEXT.md D-15 — the 'empirically probed' clause is waived; OpenAI rows are transcribed from the published pricing page and extended into the weekly drift check. The satisfied concept is rows-exist-and-are-drift-watched before billable dispatch. Annotation carried verbatim in REQUIREMENTS.md under PROV-04."
    accepted_by: "operator (Phase 63 discussion)"
    accepted_at: "2026-08-08T00:00:00Z"
  - must_have: "A recorded decision doc (parity table per role, cost deltas, incident list) resolves deprecate/retain-as-fallback/retain for the CLI runtime, wired into chart defaults."
    reason: "CONTEXT.md D-01/D-02 — posture pre-decided at the phase discussion (DEPRECATE with immediate code removal). The criterion is satisfied by the recorded decision doc + executed removal + flipped chart defaults, not by a parity-table deliberation held during this phase."
    accepted_by: "operator (Phase 63 discussion)"
    accepted_at: "2026-08-08T00:00:00Z"
---

# Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision — Verification Report

**Phase Goal:** The authoring/executor image dispatches through `init_chat_model` across providers, credproxy is provider-aware, and the accumulated rung evidence resolves the CLI-deprecation decision — the milestone's closing move.
**Verified:** 2026-08-12T23:23:59Z
**Status:** passed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths — ROADMAP Success Criteria (the contract)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| SC1 | Authoring image resolves its model via `init_chat_model`, dispatching the same envelope through both Anthropic and OpenAI | ✓ VERIFIED | `verifier/__main__.py:566` — ONE `init_chat_model(f"{vendor}:{model}", ...)` call, no vendor-conditional construction branch (only the key-env-var *name* is conditional at :561). `langchain-openai==1.3.5` patch-exact pin present. Both vendors' 3-leg conformance records are live all-PASS through the same envelope shape. |
| SC2 | credproxy classifies billing-exhaustion and routes upstream per-provider — no longer a singular hardcoded Anthropic matcher/URL | ✓ VERIFIED | `internal/credproxy/providers.go` — `providerRoute` table with `anthropicRoute` (`/anthropic` → api.anthropic.com, `ANTHROPIC_API_KEY`) and `openaiRoute` (`/openai` → api.openai.com, `OPENAI_API_KEY`), each carrying its own `Allowlist` + `IsBillingExhaustion`. `lookupRoute` has 3 cases incl. fail-closed on an unrecognized provider-looking prefix (never falls through to anthropic). `internal/credproxy` tests green. |
| SC3 | Each enabled provider passes a conformance suite before it can be selected anywhere, failing closed on nonconformance | ✓ VERIFIED | `hack/scripts/conformance-provider.sh` (3-leg live driver) + `TestEnabledVendorsHaveConformanceRecord` mechanically reads one `test/conformance/records/<vendor>.md` per `enabledVendors` entry and requires `RESULT: PASS` on all 3 `conformanceLegs`. Both enabled vendors (anthropic, openai) have genuine all-PASS records. `ValidateVendor` fails closed with distinct recognized-but-not-enabled vs not-recognized errors. |
| SC4 | A new provider's pricing rows are drift-watched before that provider dispatches billable work *(D-15 override applied)* | ✓ PASSED (override) | Override: D-15 waives "empirically probed". Concept satisfied: `internal/pricing/pricing.go` carries 8 OpenAI rows + `openaiTable`, `conservativeTiers[VendorOpenAI]` = `gpt-5.5-pro` (most-expensive fallback, never silent zero — `setPricingFallbackIfNeeded` raises a metric + `PricingFallbackActive` condition). `.github/workflows/pricing-drift.yaml` runs BOTH `check-pricing-drift.sh` and `check-pricing-drift-openai.sh` weekly with distinct drift(1)/fetch-failure(2) exits. PROV-04 D-15 annotation present verbatim in REQUIREMENTS.md. |
| SC5 | A recorded decision doc resolves the CLI-runtime posture, wired into chart defaults *(D-01/D-02 override applied)* | ✓ PASSED (override) | Override: posture pre-decided; criterion satisfied by doc + executed removal + flipped defaults. `.planning/notes/cli-deprecation-decision-2026-08.md` carries `## Parity Table` (5 rungs, each citing a real `RESULT.md`), `## Cost Deltas` (recorded, none projected), `## Incident List`, `## Removal Scope`, `## Survivor Set`. Removal executed and audited (below). `charts/tide/values.yaml` `subagent.defaults.image: ghcr.io/jsquirrelz/tide-langgraph-verifier`; rendered chart contains ZERO CLI-image references. |

**ROADMAP SC score: 5/5** (2 via recorded operator override)

### Observable Truths — Plan must-haves (merged, deduped against SCs)

| Plan | Truths | Status | Evidence |
|------|--------|--------|----------|
| 63-01 | 2 | ✓ VERIFIED | Decision doc explains the deprecation with cited evidence; names exact removal scope + survivor set (both audited against reality below). |
| 63-02 | 2 | ✓ VERIFIED | `~/.tide/openai.key` exists (mode 0600), matching the `anthropic.key` convention; `preflight.txt` records `HTTP-STATUS: 200` + 126 model ids, with no key material written. |
| 63-03 | 3 | ✓ VERIFIED | `provider_params` + `reduce` are typed fields on `EnvelopeIn` (`envelope.py:99,195`); ONE Go-emitted `envelope_in_golden.json` read by both `envelope_test.go` and `test_envelope.py` — a rename on either side fails a test. |
| 63-04 | 4 | ✓ VERIFIED | Per-prefix route table never crosses key/upstream; unprefixed path → anthropic (backcompat, `lookupRoute` case 2); `isOpenAIQuotaExhaustion` is 429-scoped on `insufficient_quota` + 4 documented codes (ordinary rate-limit 429 does NOT latch); `isAllowed` refuses before any upstream call. |
| 63-05 | 3 | ✓ VERIFIED | Price table relocated to `internal/pricing` (survives CLI removal), both vendors' rows; conservative-tier fallback + loud condition/metric; weekly job separates fetch-failure from real drift. |
| 63-06 | 3 | ✓ VERIFIED | Single provider-agnostic construction; provider-scoped allowlist raises named `ParamsError` BEFORE construction; `thinking_budget` present under anthropic, absent under openai. |
| 63-07 | 5 | ✓ VERIFIED | `buildCredproxyEnvFrom` merges `ProviderSecretRef` + every `Providers[].SecretRef` into the **credproxy sidecar only** — the sole `EnvFrom` assignment site in `jobspec.go`; the subagent container receives a signed token, never a real key. `OPENAI_BASE_URL`/`ANTHROPIC_BASE_URL` both plumbed. D-06 fail-closed park verified by 25 passing subtests. |
| 63-08 | 4 | ✓ VERIFIED | `render_reduce_system_prompt` renders the sibling table; winner reaches the wire as `out["reduce"]={"winner":...}` + stub `reduceWinner`, both omit-when-empty (fail-closed, never a guessed winner); reduce role registered with an empty tool list, confirmed inside the deployed image digest. |
| 63-09 | 3 | ✓ VERIFIED | `make conformance-provider` target wired; anthropic record all-PASS; coupling test green. |
| 63-10 | 3 | ✓ VERIFIED | `spike-openai-tls.sh` present (`TLS-SPIKE: PASS`, CA-mounted, no TLS verification disabled); openai record all 3 legs PASS; `enabledVendors["openai"]=true` landed in the same commit as its record (D-13). |
| 63-11 | 3 | ✓ VERIFIED | Live reduce proof reached `RESULT: PASS` on re-lap — real winner `reduce-langgraph-fixture-reduce-s0` consumed by the controller (`TidepoolJudgeApproved`). Chart default flipped; manager compiled fallback (`main.go:292`) now defaults to the LangGraph image. |
| 63-12 | 3 | ✓ VERIFIED | Removal + survivor audit below; `go build ./...` exit 0. |
| 63-13 | 3 | ✓ VERIFIED | 30-gate sweep recorded with `make test-int` in three-part MAKE_EXIT + FAIL-grep + Ginkgo form; `verify-chart-images-published` re-run live → 9/9. |
| 63-14 | 5 | ✓ VERIFIED | Inline child prompt on the wire (`childcrd.go` + `childcrd.py` + shared golden); `WithChildPromptDir` threaded reporter→`cmd/tide-reporter`; staged-writable-copy gate runner shared with `executor_evidence.py`; anthropic record is the genuine all-PASS re-lap. |

**Plan-truth score: 46/46**

**Total score: 51/51**

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| All 27 declared artifacts across 14 plans | exist + substantive (`contains`/`min_lines`) | ✓ VERIFIED | `gsd-sdk query verify.artifacts` — 27/27 passed, zero issues. Each spot-read for substance, not just existence. |

### Key Link Verification

| From | To | Via | Status | Details |
|------|----|-----|--------|---------|
| 26 of 29 declared key links | — | — | ✓ WIRED | `gsd-sdk query verify.key-links` verified mechanically. |
| `cli-deprecation-decision-2026-08.md` | `57.1-08-project-rung-billable-proof/RESULT.md` | cited rung-evidence path | ✓ WIRED (manual) | SDK false negative — double-escaped regex `57\\.1-08`. Citation IS present verbatim at line 44 of the decision doc. |
| `~/.tide/openai.key` | `api.openai.com/v1/models` | Bearer pre-flight | ✓ WIRED (manual) | SDK cannot resolve a `~` path outside the repo. Key exists at 0600; `preflight.txt` records `HTTP-STATUS: 200`. |
| `envelope.py` | `pkg/dispatch.EnvelopeOut.Reduce` | out.json reduce.winner + stub reduceWinner | ✓ WIRED (manual) | SDK looked for a literal path string; source cites `pkg/dispatch/envelope.go:504/512-519` and implements both `out["reduce"]={"winner":...}` (:323) and `stub["reduceWinner"]` (:551). |

**Key-link score: 29/29** (26 mechanical, 3 manually confirmed SDK false negatives)

### Removal + Survivor Audit (SC5 / MIG-06)

| Decision-doc claim | Reality | Status |
|---|---|---|
| Delete `internal/subagent/anthropic/` | absent | ✓ |
| Delete `cmd/claude-subagent/` | absent | ✓ |
| Delete `cmd/tide-spike/` | absent | ✓ |
| Delete `images/claude-subagent/` | absent | ✓ |
| Delete `internal/eval/cost_replay_test.go` | absent | ✓ |
| Delete `images.claudeSubagent` chart key | key gone (only explanatory comments remain) | ✓ |
| Delete Makefile buildx line | zero `tide-claude-subagent` hits in Makefile | ✓ |
| Release matrix 10 → 9 components | exactly 9 `- component:` entries, `tide-claude-subagent` absent | ✓ |
| Survivor: stub-subagent image | present | ✓ |
| Survivor: `internal/subagent/common/` + templates | present (16 `.tmpl`) | ✓ |
| Survivor: tidepool/SystemExperiment machinery | `internal/systemloop` present | ✓ |
| Survivor: `Subagent` interface | `pkg/dispatch/subagent.go:33` | ✓ |
| Survivors still build | `go build ./...` exit 0 | ✓ |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Whole tree compiles post-removal | `go build ./...` | exit 0 | ✓ PASS |
| Core Go packages green | `go test ./pkg/dispatch/... ./internal/credproxy/... ./internal/pricing/... ./internal/reporter/... ./internal/dispatch/...` | all ok | ✓ PASS |
| Controller (post-review-fix surface) green | `go test ./internal/controller/... -count=1` | ok 142.010s | ✓ PASS |
| D-06 / vendor-gate / reduce-prompt regressions | `go test ./internal/controller/ -run 'TestBuildReduceEnvelopeInNonEmptyPrompt\|VendorOverrideRequiresModel\|Verifier.*Vendor\|UnsupportedVendor'` | 25 PASS subtests | ✓ PASS |
| Python verifier suite | `make test-langgraph-verifier` | 389 passed | ✓ PASS |
| Unit tier | `make test` | exit 0, zero FAIL-grep hits | ✓ PASS |
| Chart image coverage | `make verify-chart-images-published` | "all 9 chart-referenced images are built by the release matrix" | ✓ PASS |
| Python pin discipline | `make verify-langgraph-pins` | "all direct pins are patch-exact" | ✓ PASS |
| Rendered chart names the LangGraph image | `helm template ci-test charts/tide \| grep CLAUDE_SUBAGENT_IMAGE` | `ghcr.io/jsquirrelz/tide-langgraph-verifier:1.0.9` | ✓ PASS |
| Rendered chart free of removed image | `helm template ci-test charts/tide \| grep -c tide-claude-subagent` | 0 | ✓ PASS |
| Drift/conformance scripts valid + executable | `bash -n` on 4 scripts | syntax OK, all exec | ✓ PASS |

**Note on one transient FAIL:** an early `make test` invocation returned non-zero while a second `make test` was running concurrently in the background (self-inflicted CPU contention — the exact condition the tracked boundary-push Test 9 load-flake fires under). Re-run serially: exit 0 with zero `^--- FAIL|^FAIL` matches. Not a phase regression.

### Probe Execution

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| `hack/scripts/test-verifier-readonly.sh` | recorded in sweep: `make test-verifier-readonly` | 7/7 D-09b adversarial probes PASS | ✓ PASS (sweep record, not re-run — requires a built image) |
| `hack/scripts/conformance-provider.sh` | 3-leg live driver | anthropic + openai records both all-PASS | ✓ PASS (live billable, committed records) |
| `hack/scripts/spike-openai-tls.sh` | `make spike-openai-tls` | `TLS-SPIKE: PASS` | ✓ PASS (recorded in openai.md) |

Heavy gates were spot-checked from `63-13-phase-gates/gates.txt` per instruction, not re-run. That record carries 30 gate invocations all exiting 0 on the final state, with `make test-int` in the required three-part form (`MAKE_EXIT=0`, zero FAIL-grep hits, Ginkgo `58/58` + `37/37` SUCCESS, 32 plain-go `--- PASS` / 0 `--- FAIL`), plus an honest disclosure of the one non-zero (`make lint` goconst) with git-archaeology and its root fix (`efbab7bd`).

### Requirements Coverage

| Requirement | Source Plans | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| PROV-01 | 63-03, 63-06, 63-07, 63-10, 63-13 | `init_chat_model` provider selection as config, both vendors through one envelope | ✓ SATISFIED | SC1 evidence; single construction site; both conformance records live all-PASS |
| PROV-02 | 63-04, 63-07, 63-13 | credproxy provider-aware: per-provider upstreams + billing classification, HMAC/token flow preserved | ✓ SATISFIED | SC2 evidence; `tide-signing-key` still first EnvFrom source (HMAC flow intact) |
| PROV-03 | 63-02, 63-09, 63-10, 63-13, 63-14 | Per-provider conformance suite gates enablement, fail-closed | ✓ SATISFIED | SC3 evidence; mechanical `TestEnabledVendorsHaveConformanceRecord` coupling |
| PROV-04 | 63-05, 63-10, 63-13 | New-provider pricing rows drift-covered before billable dispatch | ✓ SATISFIED (D-15 override) | SC4 evidence; annotation carried in REQUIREMENTS.md |
| MIG-06 | 63-01, 63-03, 63-08, 63-11, 63-12, 63-13, 63-14 | Recorded CLI-deprecation decision wired into chart defaults | ✓ SATISFIED (D-01/D-02 override) | SC5 evidence + full removal/survivor audit |

**Orphaned requirements:** none. REQUIREMENTS.md maps exactly PROV-01..04 + MIG-06 to Phase 63; every ID is claimed by at least one plan and every ID is marked Complete with implementation evidence.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| — | — | `TBD`/`FIXME`/`XXX` across 135 phase-modified files | — | **None found.** Debt-marker gate clean. |
| — | — | `TODO`/`HACK`/`PLACEHOLDER` across phase-modified `.go`/`.py`/`.sh` | — | **None found.** |
| — | — | "not yet implemented"/"coming soon"/"placeholder" prose | — | **None found.** |
| `CLAUDE.md` | 109, 184, 216 | Describes `internal/subagent/anthropic/` as live architecture | ℹ️ Info | Stale agent-guidance drift post-removal. Out of every plan's `files_modified`; this project closes it in the separate post-phase "evolve PROJECT.md/CLAUDE.md" step (precedent: `1cf3e3dc docs(phase-62): evolve PROJECT.md after phase completion`), which has not yet run for Phase 63. Recommend it be run before Phase 64 so future agents aren't misled. |
| `api/v1alpha3/project_types.go` | 209 | CRD doc-comment example cites `tide-claude-subagent:v0.1.0` (rendered into both CRD YAMLs) | ℹ️ Info | Illustrative doc string only — the functional default (`subagent.defaults.image`) is correctly flipped and the rendered chart is clean. Explicitly recorded in `deferred-items.md` with rationale. |
| `examples/projects/dogfood/*` | various | Archived run manifests reference the removed image | ℹ️ Info | Point-in-time historical artifacts. **Adversarially checked:** the `dogfood` exclusion in `examples_image_pin_test.go` was introduced by pre-Phase-63 commit `47124374`, NOT widened this phase to dodge a failing gate; the regex was *widened* (added `langgraph-verifier`) which increases coverage. Recorded in `deferred-items.md`. |

### Human Verification Required

None.

No plan deferred a `<verify><human-check>` block to end-of-phase. The one non-autonomous plan (63-02, the operator-funded OpenAI key checkpoint) already completed with recorded evidence (`preflight.txt` HTTP-STATUS 200) and is corroborated downstream by OpenAI billable conformance laps that could not have run without a funded key. Every live/external-service surface in this phase (both providers' 3-leg conformance laps, the tidepool reduce proof, the TLS spike) was executed as a real billable run during the phase and its evidence committed. This phase changed no UI surface.

### Gaps Summary

None. All 5 ROADMAP Success Criteria and all 46 plan must-have truths are verified against the codebase.

The two recorded operator overrides (D-15 on SC4's "empirically probed", D-01/D-02 on SC5's decision provenance) were applied as directed and are counted toward the passing score; both are documented in-repo (CONTEXT.md, and D-15 verbatim in REQUIREMENTS.md under PROV-04) rather than asserted only in this report.

Evidence quality is notably high and — importantly — self-critical rather than self-congratulatory:

- `63-11-reduce-live-proof/RESULT.md` preserves its honest `RESULT: FAIL` first attempt (two real defects found, one a genuine product ship-blocker: the reduce dispatch's empty user-turn prompt) *above* the superseding `RESULT: PASS` re-lap. The gate it declared for itself — no chart flip without a real winner — was actually honored: the flip only landed after the re-lap produced `TidepoolJudgeApproved` with a real winner.
- `test/conformance/records/anthropic.md` documents that two prior laps stalled at 2/3 PASS and explains exactly why, rather than papering over them.
- `gates.txt` records the one non-zero gate (`make lint`) it hit, git-archaeologies it to the prior plan in the same phase, explicitly notes that 63-12's SUMMARY claim of "make lint (0 issues)" was *wrong rather than a later regression*, and root-fixes it.

Post-sweep, all 8 in-scope code-review findings (4 Warning, 5 Info; **zero Critical/Blocker**) were fixed RED-first across commits `0bf81150..d90eaedc`. I verified the WR-01 and WR-03 code exists and is substantive (not just claimed): `checkVerifierVendorOverrideRequiresModel`/`checkVerifierSeatVendorRequiresModel` + `verifierVendorDispatchGate`/`verifierSeatVendorGate` are wired into all six verifier-chain dispatch sites, and the D-06 chart-tier coherence check resolves through `internal/pricing` exact-or-dated-alias lookup with no prefix guessing. The +2 pytest delta between the sweep's recorded 387 and my observed 389 is exactly the WR-02 constructor-contract tests landing after the sweep — corroborating the fix report rather than contradicting it.

The three Info-tier drift items above are real but non-blocking: none affects a functional default, a dispatch path, or a shipped image, and all three are already recorded in `deferred-items.md` or are owned by the project's standing post-phase doc-evolution step.

---

_Verified: 2026-08-12T23:23:59Z_
_Verifier: Claude (gsd-verifier)_
