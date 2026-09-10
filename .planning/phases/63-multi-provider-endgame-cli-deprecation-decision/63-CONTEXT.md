# Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision - Context

**Gathered:** 2026-08-08
**Status:** Ready for planning

<domain>
## Phase Boundary

The milestone's closing move. The LangGraph authoring/executor image resolves its model through `init_chat_model` so provider selection becomes config, not code — Anthropic + OpenAI, same envelope (PROV-01); credproxy goes provider-aware — per-provider upstream base URLs and billing-exhaustion classification, HMAC/token flow preserved (PROV-02); a per-provider conformance suite gates fail-closed before a provider can be selected anywhere (PROV-03); OpenAI pricing rows land with drift-check coverage before billable dispatch (PROV-04); and the accumulated rung evidence resolves the CLI-deprecation decision as a recorded artifact wired into chart defaults (MIG-06).

**The headline decision is already made (this discussion, 2026-08-08): the CLI runtime is DEPRECATED with immediate code removal.** The phase both executes that removal and ships multi-provider — two coupled surgeries on the same dispatch surface.

Not in scope: Gemini (locked out this milestone — dual CA-trust spike needed), dogfood run #2 (the post-phase retarget), CACHE-F1 caching work (cited as evidence only), any new fan-out/loop machinery.

</domain>

<decisions>
## Implementation Decisions

### CLI-deprecation (MIG-06)
- **D-01: Posture = DEPRECATE, decided now — no mid-phase checkpoint.** The operator locked the posture in discussion (all five rungs promoted on floor-cleared billable evidence; structural disqualifiers: the `cch` billing nonce killing cross-pod caching, dead `Provider.Params`, Anthropic-only lock-in incompatible with PROV-01). The phase authors the recorded decision doc documenting this decision + evidence; it does NOT park for a posture decision. REJECTED: in-phase parked checkpoint (unnecessary — decision made), doc-then-decide-later (defers MIG-06's required wiring).
- **D-02: Immediate code removal, this phase.** `internal/subagent/anthropic/` and the `tide-claude-subagent` image are deleted from the tree; chart defaults flip to the LangGraph image at every level. REJECTED: named-removal-horizon (ships a zombie runtime), default-flip-only (drifts to retain-as-fallback).
- **D-03: Removal scope caveats (surfaced in discussion, binding on planning):**
  - The tidepool/shadow-pair + SystemExperiment machinery is runtime-agnostic and STAYS (future experiments compare LangGraph-vs-LangGraph variants).
  - The stub-subagent image and its test harness usage STAY.
  - Any compiled-in templates or eval-harness fixtures still consumed by the LangGraph path or `internal/eval` must survive the removal — research must map the exact consumer set before deletion (the 13 templates in `internal/subagent/common/` are NOT all CLI-only).
  - Published CLI images remain pullable from GHCR, so historical promotion `PreviousValue` refs still resolve to runnable images; the image simply stops building from source and leaves the release manifest.
  - The `Subagent` interface itself stays — pluggable-runtime is a project constraint; LangGraph becomes the sole real impl beside the stub.
- **D-04: Decision doc lives in `.planning/notes/` (internal).** Not a public docs/ ADR. Contents per MIG-06: parity table per role (from 57/57.1/60 rung records), cost deltas, incident list (the 57-15 six-defect cascade etc.), structural disqualifiers, and CACHE-F1 cited as now-reachable on the direct-SDK path. Public-facing docs/README updates happen as part of the removal work, but the decision artifact is internal.

### Provider config surface (PROV-01)
- **D-05: Vendor joins the per-level precedence chain**: `Levels.<level>.provider` → project-level default → helm default (anthropic). Mixed fleets (planner on Anthropic, executor on OpenAI) are deliberately possible. Mirrors the model/image chain; `ResolveProvider` already takes a level. REJECTED: per-project single provider (blocks mixed fleets), minimal-now-widen-later (retrofit touches every dispatch site again).
- **D-06: Explicit model required on vendor override — fail-closed at admission.** Selecting a non-default vendor at any level REQUIRES an explicit model ID at that level; no baked OpenAI model defaults in the chart (staleness + pricing-sync hazard). Chart ships a commented example only. A Claude model ID silently reaching an OpenAI dispatch is the misconfig class to reject.
- **D-07: The verify tier gets its OWN provider knob** — vendor alongside the existing `TIDE_VERIFIER_MODEL`/`TIDE_VERIFIER_IMAGE` config surface, independent of the checked level's vendor. Cross-provider verification (OpenAI judge on Anthropic-authored work) is deliberately enabled — it strengthens evaluator independence. REJECTED: verifier-follows-level (couples judge to author), verifier-stays-Anthropic (PROV-03's golden-verdict clause implies verifier-on-OpenAI must be proven anyway).
- **D-08: `Provider.Params` (temperature/thinking_budget/top_p/top_k) get wired through `init_chat_model` this phase.** The CLI dead-end was the only reason they were unplumbable; the allowlist + validation already exist. Closes a documented dead-config surface in the same phase that removes its cause. REJECTED: leave-dormant (ships known dead config past its fix), remove-allowlist (has an imminent consumer: per-provider tuning).

### credproxy + billing halt (PROV-02)
- **D-09: Single credproxy instance, provider-prefixed routes.** Pods point `ANTHROPIC_BASE_URL`/`OPENAI_BASE_URL` at provider-prefixed credproxy paths (e.g. `/anthropic/v1/...`, `/openai/v1/...`); the prefix selects upstream base URL, key injection, per-provider route allowlist, and billing matcher. HMAC/minted-token flow preserved verbatim. REJECTED: per-provider instances (doubles deploy/cert/token surface), provider-claim-in-token (couples minting to provider selection).
- **D-10: Per-provider secretRef on each `ProviderConfig` entry.** Each provider in the Project's providers[] list carries its own secret reference — independent rotation, per-secret RBAC. Existing anthropic-only Projects keep working unchanged.
- **D-11: BillingHalt stays PROJECT-WIDE.** Any provider's billing dry-out halts the whole Project — a stop-and-look event for the one operator paying both bills. The per-provider-scoped alternative (Phase 62 scoped-halt pattern) was considered and REJECTED by the operator: simplicity over granularity here. The credproxy latch may key per-provider internally (a prefix-scoped 400 shouldn't misattribute), but the halt condition semantics stay project-wide.
- **D-12: OpenAI exhaustion matcher = documented codes + captured fixtures.** Match on documented signals (429 + `error.type=insufficient_quota` and kin); ambiguous shapes classify as NOT billing (a false halt stops all work under D-11 — halt only on high confidence); unit fixtures pin real captured error bodies where obtainable. The decision doc records the matcher as documentation-sourced pending a first live incident (how the Anthropic matcher earned its string). Rate-limit 429s are routine on OpenAI and must NEVER classify as billing exhaustion.

### Conformance + pricing gates (PROV-03/04)
- **D-13: The conformance gate = CEL enum + committed conformance record.** The `ProviderConfig.Name` CEL enum (and the vendor allowlist behind `ResolveProvider`) IS the fail-closed gate: a provider's enum entry lands in the SAME COMMIT as its passing conformance-suite record, making an ungated widening structurally visible in review. The suite runs live at development time (cheap tier); evidence commits to the repo. Zero runtime gate machinery. REJECTED: in-cluster pre-flight Jobs (operator money for a code-property check), CI replay (can't prove live structured-output behavior).
- **D-14: Conformance suite covers verifier + planner + executor smoke.** The two PROV-03-named legs (Phase-49 golden verdict fixture; MIG-02 child-CRD emission round-trip) PLUS a small executor leg — a tiny fixture task proving the tool loop + deterministic commit chokepoint under the provider's tool-calling semantics. Post-removal every role rides this image; shipping OpenAI proven-for-planning-only would invite the "wired but never ran the shipped path" class. Structured-output mechanism differences (tool-forcing vs native `ProviderStrategy`/`json_schema`) are exactly what the suite exercises.
- **D-15: Pricing = docs-sourced rows + drift watch — RECORDED OPERATOR OVERRIDE of PROV-04's letter.** OpenAI pricing rows are transcribed from the published pricing page and the weekly `pricing-drift.yaml` mechanism extends to fetch/diff them; NO console-verified live replay is required before OpenAI dispatches billable work. The requirement's "empirically probed" letter is explicitly waived by the operator (Phase 62 D-03 concept-over-letter precedent); the concept that holds: pricing rows exist and are drift-watched before billable dispatch. REQUIREMENTS.md PROV-04 should be annotated accordingly when the phase closes.
- **D-16: The conformance laps ARE the phase's live billable proof.** The per-provider suite runs live on a fresh kind cluster through the new prefixed credproxy routing — those laps double as SC1's both-provider envelope proof. No separate proof run, no in-phase end-to-end OpenAI project (overlaps dogfood run #2's job). Funded OpenAI key at cheap tiers (a few dollars); constrained-VM recipe (one heavy run, fresh cluster, torn down after).

### Claude's Discretion
- Pricing table's new provider-neutral home (`internal/subagent/anthropic/pricing.go` dies with its package — e.g. `internal/pricing` with per-provider tables) and the drift-check script's multi-provider structure.
- Exact credproxy route-prefix scheme, per-provider allowlist contents (OpenAI: `/v1/chat/completions`, `/v1/responses`, token counting), and latch internals.
- CRD field names/shapes for per-level vendor + per-provider secretRef (v1alpha3 additive); CEL expressions; whether `ProviderSpec` needs new envelope fields beyond vendor/model/params.
- `init_chat_model` integration mechanics in the unified image (provider-conditional structured-output strategy selection; `langchain-openai` pin); SSL_CERT_FILE/CA-trust for the OpenAI path through credproxy (httpx honors `SSL_CERT_FILE` — the A1 correction should carry, verify for the OpenAI client).
- Conformance suite harness shape (make target, fixture layout, where the committed record lives) and OpenAI model-tier choices for the laps.
- Removal sequencing inside the phase (multi-provider-first vs removal-first vs interleaved) — subject to D-03's consumer-mapping prerequisite.
- Release-surface mechanics: goreleaser/image-manifest updates, chart appVersion discipline (bump as release step one), README/docs updates for the removed runtime.
- Eval-harness baseline handling post-removal (CLI-era token baselines become historical reference).

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` §Phase 63 — goal + SC1–SC5.
- `.planning/REQUIREMENTS.md` — PROV-01..04 + MIG-06 (note D-15's recorded override of PROV-04's letter).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints: Phase 63 gated on ladder evidence (satisfied — all rungs promoted), Gemini out of scope, ci-only gates wired into phase verification, live-billable-proof rule.

### Rung evidence (MIG-06 parity table + incident list sources)
- `.planning/phases/57-*/57-15-*/RESULT.md` + `57-15-SUMMARY.md` — plan-rung promotion + the six-defect cascade (incident list material).
- `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md` — ladder completion evidence.
- `.planning/phases/60-executor-rung-migration/` SUMMARYs — executor rung promotion, 6-lap arc (~$1.76), agent-loop eval dimensions.
- `.planning/todos/pending/cache-f1-direct-sdk-cross-pod-caching.md` — cited as deprecation evidence (direct-SDK path makes CACHE-F1 reachable; the CLI `cch` nonce made it impossible).
- PROJECT.md §CACHE-01 decision record — the `cch` nonce findings underpinning the caching disqualifier.

### Code touchpoints — dispatch & provider resolution
- `internal/controller/dispatch_helpers.go:509` — `ResolveProvider(project, level, helmDefaults)`, the per-level chokepoint D-05 extends.
- `pkg/dispatch/provider.go:36` — `ProviderSpec` (Vendor sentinel, Phase 54 D-05: vendor = LLM entity, framework = image axis, never conflate); `IsRecognizedVendor`.
- `api/v1alpha3/project_types.go:102` — `ProviderConfig` (Name CEL enum `anthropic` — the D-13 gate; RequestsPerMinute/TokensPerMinute/AllowedRoutes; gains per-provider secretRef per D-10).
- `internal/subagent/anthropic/` — the package D-02 DELETES (subagent.go CLI shell-out, `paramsAllowList`, pricing.go). Map its non-CLI consumers FIRST (D-03).
- `internal/subagent/common/templates/` — the 13 compiled-in templates; determine which survive (LangGraph/eval consumers) before removal.
- `charts/tide/values.yaml` — FIXED contract; `subagent.defaults.image` + `images.claudeSubagent` (the default-flip + removal surface); pricing overrides block.

### Code touchpoints — the LangGraph image (PROV-01)
- `cmd/tide-langgraph-verifier/verifier/__main__.py:404-414` — the plain `ChatAnthropic(model=env.provider_model, api_key=...)` construction site `init_chat_model` replaces.
- `cmd/tide-langgraph-verifier/verifier/envelope.py:172` — where the envelope's provider block reaches the image (`provider_model`; vendor + params join it).
- `cmd/tide-langgraph-verifier/verifier/models/task_spec.py` + `pkg/dispatch/testdata/envelope_in_golden.json` — the Go↔Python golden pair to co-bump for any envelope schema change (params/vendor threading).
- Phase 48 spike record — `SSL_CERT_FILE`-only CA trust through httpx (verify it carries to the `langchain-openai` client path).

### Code touchpoints — credproxy (PROV-02)
- `internal/credproxy/server.go` — `UpstreamBaseURL` (:64), the hardcoded allowlist, the Anthropic billing matcher + latch (:218-299) — everything D-09/D-12 generalize.
- `cmd/credproxy/main.go:147` — upstream wiring.
- `internal/controller/billing_halt.go` — the project-wide halt class D-11 keeps (with `AnnotationBillingResumedAt` time-fence).

### Code touchpoints — conformance & pricing (PROV-03/04)
- `pkg/dispatch/testdata/gate_decision_golden.json` — the Phase-49 golden verdict fixture (conformance leg 1).
- `pkg/dispatch/verdict.go` ↔ `cmd/tide-langgraph-verifier/verifier/verdict.py` — the verdict contract each provider must satisfy.
- `internal/subagent/anthropic/pricing.go` — compiled priceTable (relocates to a provider-neutral home; drift script points here today).
- `.github/workflows/pricing-drift.yaml` + `hack/check-pricing-drift.sh` — the weekly drift mechanism D-15 extends to OpenAI.
- `internal/controller/pricing_fallback.go` — the observable-fallback path for unknown models.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`ResolveProvider` precedence chain** — already per-level; vendor slots into the existing 3-step resolution exactly like model/image (D-05 is an extension, not a new mechanism).
- **The CEL-enum admission gate** — `ProviderConfig.Name`'s enum is already the fail-closed selection gate; D-13 makes widening it a evidence-coupled act.
- **credproxy HMAC/minted-token flow** — preserved verbatim; only upstream selection, key injection, allowlist, and matcher become prefix-keyed tables.
- **The Go↔Python golden co-bump pattern** (Phase 49/62 precedent) — any envelope change (vendor, params) rides the practiced discipline.
- **`pricing-drift.yaml` + `check-pricing-drift.sh`** — the drift mechanism generalizes to a second provider page + table.
- **The Phase 40 API-crank / Phase 62 schema-removal discipline** — the CLI code removal follows the practiced pattern (zero legacy refs, CI-gated).
- **SYS-01 promotion records + rollback machinery** — the parity-table evidence already exists as committed artifacts; no new evidence generation needed for MIG-06.

### Established Patterns
- Fail-closed everywhere: unknown vendor, missing model on override, nonconformant provider, unparseable billing signal — all reject/park loudly, never default.
- Chart is the FIXED contract; binary catches up to chart; `make manifests` zero-diff; chart appVersion bumps as release step one.
- Defect fixes and removals land RED-first with regression guards; goldens/ratchets co-bump in the same commit.
- Live proof on a fresh kind cluster, one heavy run at a time, torn down after (constrained-VM recipe).
- ci-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into phase verification; `make test-int` cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form.

### Integration Points
- CRD: per-level vendor field + per-provider secretRef on v1alpha3 (additive); CEL enum widening (anthropic|openai); admission rule for D-06 (vendor override requires model).
- Envelope: vendor + params threading EnvelopeIn→image (golden co-bump both sides).
- Image: `init_chat_model` at the single model-construction site; provider-conditional structured-output strategy; `langchain-openai` dependency pin.
- credproxy: prefix-routed upstream/key/allowlist/matcher tables; chart values for per-provider config.
- Chart: default subagent image flip to LangGraph at every level; claudeSubagent image block removal; deprecation notes.
- Release: image manifest shrinks by one; goreleaser + release.yaml updates.
- CI: conformance-record presence coupling; pricing-drift workflow extension.

</code_context>

<specifics>
## Specific Ideas

- **The deprecation decision is made — planning should treat "deprecate + immediate removal" as settled input, not a question to re-open.** The phase's MIG-06 artifact RECORDS the decision and its evidence; it does not produce the decision.
- **The operator overrode PROV-04's letter deliberately (D-15)** — docs-sourced pricing + drift watch, no console replay. Downstream agents must not "helpfully" re-add an empirical probe plan; annotate the requirement instead (Phase 62 D-03 concept-over-letter precedent).
- **Two coupled surgeries, one phase**: multi-provider lands on the same dispatch surface the removal clears. D-03's consumer-mapping (templates, eval fixtures, stub harness) is the prerequisite step that keeps the removal from breaking the survivors — sequence deliberately.
- The operator chose the recommended option at most forks but overrode on three: immediate code removal (vs named horizon), project-wide billing halt (vs per-provider scoping), and docs-sourced pricing (vs console replay) — a consistent preference for decisive simplification over hedged granularity this phase. Genuine conflicts should still surface at the plan checkpoint.

</specifics>

<deferred>
## Deferred Ideas

- **CACHE-F1 direct-SDK cross-pod caching** — cited as evidence in the MIG-06 decision doc (the direct-SDK path finally removes the `cch` nonce blocker); the actual `cache_control` work stays a deferred todo.
- **Gemini provider** — locked out this milestone; needs its own dual-CA-trust build spike (`SSL_CERT_FILE` + `REQUESTS_CA_BUNDLE`).
- **Dogfood run #2 on OpenAI** — the post-phase retarget this phase enables; explicitly NOT in-phase scope (D-16).
- **Per-provider-scoped BillingHalt** — considered and rejected for v1 (D-11); revisit only if multi-operator/multi-bill tenancy ever lands.
- **Provider-agnostic model-tier abstraction** (fast/standard/deep mapped per provider) — rejected for this phase (D-06); a future ergonomics layer if provider count grows.
- **Console-verified OpenAI pricing replay** — waived by D-15; becomes relevant again only if OpenAI billing math shows drift symptoms.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` (score 0.6) — evidence-cited, work deferred (see above).
- `2026-07-03-signed-commits-verified-badge.md` (score 0.6) — locked SIGN-02/03/04 Future Requirements deferral; keyword-only match.
- `2026-08-07-boundary-push-test9-flake.md` (score 0.6) — pre-existing test-infra flake with recorded fix shape; not provider domain.

</deferred>

---

*Phase: 63-Multi-Provider Endgame + CLI-Deprecation Decision*
*Context gathered: 2026-08-08*
