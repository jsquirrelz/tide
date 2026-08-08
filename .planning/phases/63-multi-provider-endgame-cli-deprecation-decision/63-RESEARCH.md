# Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision - Research

**Researched:** 2026-08-08
**Domain:** Multi-provider LLM dispatch (LangChain `init_chat_model`), credential-proxy provider routing, CLI-runtime removal, pricing/conformance gates
**Confidence:** HIGH (code-path findings are grep/read-verified against the actual tree; package-version findings are `pip`/PyPI-verified; OpenAI pricing/error-code findings are WebFetch-verified against current official docs but should be treated as MEDIUM until re-confirmed at implementation time — see Assumptions Log)

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**CLI-deprecation (MIG-06)**
- **D-01: Posture = DEPRECATE, decided now — no mid-phase checkpoint.** All five rungs promoted on floor-cleared billable evidence; structural disqualifiers: the `cch` billing nonce killing cross-pod caching, dead `Provider.Params`, Anthropic-only lock-in incompatible with PROV-01. The phase authors the recorded decision doc documenting this decision + evidence; it does NOT park for a posture decision.
- **D-02: Immediate code removal, this phase.** `internal/subagent/anthropic/` and the `tide-claude-subagent` image are deleted from the tree; chart defaults flip to the LangGraph image at every level.
- **D-03: Removal scope caveats (binding on planning):**
  - The tidepool/shadow-pair + SystemExperiment machinery is runtime-agnostic and STAYS.
  - The stub-subagent image and its test harness usage STAY.
  - Any compiled-in templates or eval-harness fixtures still consumed by the LangGraph path or `internal/eval` must survive the removal — research must map the exact consumer set before deletion.
  - Published CLI images remain pullable from GHCR (historical `PreviousValue` refs still resolve).
  - The `Subagent` interface itself stays — LangGraph becomes the sole real impl beside the stub.
- **D-04: Decision doc lives in `.planning/notes/` (internal).** Contents: parity table per role, cost deltas, incident list, structural disqualifiers, CACHE-F1 cited as now-reachable. Public docs/README updates happen as part of removal work; the decision artifact itself is internal.

**Provider config surface (PROV-01)**
- **D-05: Vendor joins the per-level precedence chain**: `Levels.<level>.provider` → project-level default → helm default (anthropic). Mixed fleets deliberately possible.
- **D-06: Explicit model required on vendor override — fail-closed at admission.** No baked OpenAI model defaults in the chart; chart ships a commented example only.
- **D-07: The verify tier gets its OWN provider knob** — independent of the checked level's vendor. Cross-provider verification deliberately enabled.
- **D-08: `Provider.Params` get wired through `init_chat_model` this phase.** Closes a documented dead-config surface.

**credproxy + billing halt (PROV-02)**
- **D-09: Single credproxy instance, provider-prefixed routes** (e.g. `/anthropic/v1/...`, `/openai/v1/...`). HMAC/minted-token flow preserved verbatim.
- **D-10: Per-provider secretRef on each `ProviderConfig` entry.** Existing anthropic-only Projects keep working unchanged.
- **D-11: BillingHalt stays PROJECT-WIDE.** Any provider's billing dry-out halts the whole Project. The credproxy latch may key per-provider internally, but the halt condition semantics stay project-wide.
- **D-12: OpenAI exhaustion matcher = documented codes + captured fixtures.** Ambiguous shapes classify as NOT billing. Rate-limit 429s must NEVER classify as billing exhaustion.

**Conformance + pricing gates (PROV-03/04)**
- **D-13: The conformance gate = CEL enum + committed conformance record.** A provider's enum entry lands in the SAME COMMIT as its passing conformance-suite record. Zero runtime gate machinery.
- **D-14: Conformance suite covers verifier + planner + executor smoke.** The Phase-49 golden verdict fixture; the MIG-02 child-CRD emission round-trip; PLUS a small executor leg.
- **D-15: Pricing = docs-sourced rows + drift watch — RECORDED OPERATOR OVERRIDE of PROV-04's letter.** NO console-verified live replay required before OpenAI dispatches billable work. REQUIREMENTS.md PROV-04 should be annotated accordingly when the phase closes.
- **D-16: The conformance laps ARE the phase's live billable proof.** No separate proof run, no in-phase end-to-end OpenAI project. Funded OpenAI key at cheap tiers (a few dollars); constrained-VM recipe.

### Claude's Discretion
- Pricing table's new provider-neutral home and the drift-check script's multi-provider structure.
- Exact credproxy route-prefix scheme, per-provider allowlist contents, and latch internals.
- CRD field names/shapes for per-level vendor + per-provider secretRef (v1alpha3 additive); CEL expressions; whether `ProviderSpec` needs new envelope fields beyond vendor/model/params.
- `init_chat_model` integration mechanics (provider-conditional structured-output strategy selection; `langchain-openai` pin); SSL_CERT_FILE/CA-trust for the OpenAI path through credproxy.
- Conformance suite harness shape (make target, fixture layout, where the committed record lives) and OpenAI model-tier choices for the laps.
- Removal sequencing inside the phase (multi-provider-first vs removal-first vs interleaved) — subject to D-03's consumer-mapping prerequisite.
- Release-surface mechanics: goreleaser/image-manifest updates, chart appVersion discipline, README/docs updates.
- Eval-harness baseline handling post-removal (CLI-era token baselines become historical reference).

### Deferred Ideas (OUT OF SCOPE)
- **CACHE-F1 direct-SDK cross-pod caching** — cited as evidence only in the MIG-06 decision doc; the actual `cache_control` work stays a deferred todo.
- **Gemini provider** — locked out this milestone; needs its own dual-CA-trust build spike.
- **Dogfood run #2 on OpenAI** — the post-phase retarget; explicitly NOT in-phase scope.
- **Per-provider-scoped BillingHalt** — rejected for v1 (D-11).
- **Provider-agnostic model-tier abstraction** (fast/standard/deep) — rejected for this phase (D-06).
- **Console-verified OpenAI pricing replay** — waived by D-15.
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| PROV-01 | Authoring image resolves model via `init_chat_model`; Anthropic + OpenAI dispatchable through the same envelope | §Standard Stack (verified pin set), §Architecture Patterns Pattern 1 (single construction site, `_build_default_model`), §Common Pitfalls (langchain-core version cascade, ToolStrategy vs ProviderStrategy) |
| PROV-02 | credproxy provider-aware — per-provider upstream base URLs + billing-exhaustion classification | §Architecture Patterns Pattern 2 (provider-prefixed route table), §Common Pitfalls (429 ambiguity), §Code Examples (OpenAI error shape) |
| PROV-03 | Per-provider conformance suite gates fail-closed before a provider is selectable | §Architecture Patterns Pattern 3 (the `enabledVendors` gate already exists), §Don't Hand-Roll |
| PROV-04 | Provider pricing rows covered by drift-check before billable dispatch | §Code Examples (OpenAI pricing table snapshot), §Common Pitfalls (pricing page moved once already) |
| MIG-06 | CLI-deprecation decision recorded + wired into chart defaults | §Runtime State Inventory (the full consumer map), §Common Pitfalls (the reduce/task_reduce.tmpl gap — HIGH severity) |
</phase_requirements>

## Project Constraints (from CLAUDE.md)

- **GSD Workflow Enforcement**: no direct repo edits outside a GSD command; this phase must route through the standard plan → execute chain.
- **Chart is a FIXED contract**: `charts/tide/values.yaml` — binary catches up to chart, never reverse. Any new provider/vendor chart key is additive; existing keys are never removed, only supplemented (e.g. `images.claudeSubagent` may need to stay present-but-unused for one release rather than deleted, matching the `tideLanggraphVerifier` back-compat-alias precedent already in the chart).
- **Vocabulary**: API group `tideproject.k8s`, never `tide.io`; water/tide metaphor in names.
- **CEL CRD validation** (`x-kubernetes-validations`), not admission webhooks, is the house style for schema-level invariants — D-06's "explicit model required on vendor override" should be attempted as a CEL rule first (see Open Questions for the one case CEL cannot express).
- **Defect fixes / removals land RED-first** with a regression test; goldens/ratchets co-bump Go↔Python in the same commit.
- **`make test-int` verification**: cite MAKE_EXIT + `^--- FAIL|^FAIL\s` grep, never bare Ginkgo "SUCCESS!" — the project has shipped on a false-green Ginkgo summary before (dropped chart-template block, Phase 7).
- **ci-only gates** (`make lint`, `verify-dashboard-freshness`, kind `examples_image_pin_test`-class checks) must be wired into this phase's own verification, not deferred to release pre-flight — confirmed carried-forward binding constraint in STATE.md.
- **Every new loop-closing path gets ONE live billable proof** on a fresh kind cluster (D-16 satisfies this for PROV-01..03; the removal itself needs no separate proof, it's a subtractive change verified by `make test-int` + the conformance record).
- **Provider firewall**: `tools/analyzers/providerfirewall` blocks LLM SDK imports outside `internal/subagent/anthropic/` and now, post-removal, will need `internal/credproxy` (already exempted — it does pure string ops, no SDK import) — verify the analyzer's allowlist doesn't need updating once the anthropic package is deleted (it should shrink, not grow).

## Summary

Phase 63 lands on a foundation that is **far more built than the phase description implies**. Phase 54 (MIG-03) already shipped the entire per-level vendor precedence chain, the CRD CEL enum (`anthropic;openai;amazon;google;xai`), the `recognizedVendors`/`enabledVendors` split registry (`pkg/dispatch/vendor_registry.go`), the `UnsupportedVendor` park-not-fail condition wired at all five dispatch chokepoints, and even a dedicated verify-tier vendor knob (`resolveVerifierVendor`, `TIDE_VERIFIER_VENDOR`). **D-13's entire conformance gate mechanism already exists** — `enabledVendors["openai"] = true` is a one-line, one-commit flip; the "gate" is that flip landing alongside a passing conformance record, exactly as D-13 specifies. This means PROV-03's novel work is authoring the conformance suite itself, not building gate machinery.

What is genuinely new: (1) swapping the LangGraph image's single `_build_default_model` call site (`cmd/tide-langgraph-verifier/verifier/__main__.py:403-414`, currently a bare `ChatAnthropic(...)`) for `init_chat_model`, plus threading `Params` (currently vendor+model only) through the Python `EnvelopeIn` dataclass and the Go↔Python golden; (2) rewriting `internal/credproxy/server.go`'s single-upstream, single-key, Anthropic-only-classifier design into provider-prefixed tables (D-09); (3) adding per-`ProviderConfig` `SecretRef` and merging multiple `envFrom` sources into the credproxy sidecar container spec in `internal/dispatch/podjob/jobspec.go`; (4) writing the conformance suite itself and the pricing table's new provider-neutral home; (5) deleting `internal/subagent/anthropic/` and its 5 CLI-only templates.

**The single highest-severity finding this research surfaces:** `task_reduce.tmpl` — the prompt every tidepool judge/reduce dispatch (shadow-pair comparison, judge panel, generate-and-filter, tournament) uses — is rendered **exclusively in-pod by the CLI subagent** (`common.LoadPromptTemplate(in.Role, in.Level)` inside `internal/subagent/anthropic/subagent.go`'s `Run()`). The LangGraph image has **no equivalent renderer**: its `role=="reduce"` path in `__main__.py`/`agent.py` falls through to the generic `system_prompt = prompt` branch, and nothing populates `env.Prompt` with the sibling table for a reduce dispatch today. Every live billable judge/reduce proof to date (Phase 56, 58, 59, 61) ran with the reduce Task's image **explicitly pinned to `tide-claude-subagent`** in the kind fixtures (verified: `billable-judge-fixture/hierarchy.yaml`, `tournament-billable-fixture/namespace.yaml`), and the chart's compiled default (`subagent.defaults.image`) is *still* `tide-claude-subagent` today — Phase 60's "executor rung promoted" was a per-Project `Levels.task.image` override on one proof project, not a chart-default flip. **Deleting `internal/subagent/anthropic/` without first porting a Python-side reduce-prompt renderer will silently break every judge/reduce dispatch project-wide the moment the chart default flips to LangGraph** — a "wired but never ran the shipped path" defect exactly matching this project's own named recurring failure class. This must be sequenced before or alongside the removal, not discovered after.

**Primary recommendation:** Sequence the phase as (1) consumer-map + Python reduce-prompt port (closes the finding above) → (2) `init_chat_model` + `langchain-openai==1.3.5` pin (matches the existing `langchain-core==1.4.9` pin with zero cascading bumps) → (3) credproxy provider-prefixed rewrite + per-provider secretRef → (4) conformance suite authored and run live (which is also the D-16 billable proof) → (5) `enabledVendors["openai"]=true` + pricing table relocation + drift-check extension, landed in the SAME commit as the passing conformance record → (6) CLI removal + chart default flip, gated on step 1's port being proven, not just written.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Model resolution (`init_chat_model`, structured-output strategy) | Subagent Pod (LangGraph image) | — | The one process that constructs the `BaseChatModel`; envelope only carries the resolved vendor/model/params triple, never chooses the strategy |
| Vendor/model/params precedence chain, `enabledVendors` gate | Controller/API (manager reconcilers) | CRD (admission) | `ResolveProvider`/`resolveVendor` already live in `internal/controller/dispatch_helpers.go`; CRD CEL enum is the admission-time half of the same D-13 gate |
| credproxy provider routing + billing classification | Sidecar (credproxy, in-pod but its own process) | Controller (BillingHalt condition, project-wide) | credproxy owns per-request upstream selection and the FIRST classification; the controller owns the project-wide halt condition derived from the envelope-level `Reason` string |
| Per-provider secretRef → credproxy env | Controller/API (jobspec builder) | K8s Secret (storage) | `internal/dispatch/podjob/jobspec.go` assembles the credproxy container's `envFrom`; the Secret itself is the storage tier |
| Conformance suite (golden verdict + child-CRD round-trip + executor smoke) | CI/Dev-time (not a runtime tier) | Subagent Pod (the dispatches it proves) | D-13: the suite runs live at development time; its evidence is a committed artifact, not a runtime gate — no new runtime machinery |
| Pricing table + drift-check | Controller/API (`pricing_fallback.go` consumer) | CI (`.github/workflows/pricing-drift.yaml`) | Cost estimation happens subagent-side today (`estimatedCostCents` in the CLI) but the fallback/observability path is controller-side; the new provider-neutral home should be importable from both without reintroducing the provider firewall violation |
| CLI removal (`internal/subagent/anthropic/`, `tide-claude-subagent` image) | Subagent Pod (image) + Build/Release | Controller (dispatch resolution defaults) | Spans three tiers: the image itself, the chart defaults that select it, and the `internal/eval`/`internal/reporter` test surfaces that reference it |

## Standard Stack

### Core (Python image — `cmd/tide-langgraph-verifier/`)

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| `langchain` | `1.3.14` [VERIFIED: PyPI registry, currently pinned in `requirements.in`] | `init_chat_model`, `create_agent`, `ToolStrategy`/`ProviderStrategy` | Already the pinned agent framework; `init_chat_model` ships in `langchain.chat_models` at this version [VERIFIED: Context7 `/langchain-ai/docs`] |
| `langchain-core` | `1.4.9` [VERIFIED: PyPI registry, currently pinned] | Shared LangChain primitives | Floor dependency of `langchain==1.3.14` (`Requires-Dist: langchain-core<2.0.0,>=1.4.9`) [VERIFIED: PyPI METADATA, `pip download` inspection] |
| `langchain-anthropic` | `1.4.8` [VERIFIED: PyPI registry, currently pinned] | Anthropic model construction, still needed since Anthropic stays enabled | Requires `langchain-core<2.0.0,>=1.4.7` [VERIFIED: PyPI METADATA] — compatible with the current `1.4.9` pin, no change needed |
| `langchain-openai` | **`1.3.5`** [VERIFIED: PyPI registry; NOT yet in requirements.in] | OpenAI model construction via `init_chat_model("openai:...")` | Requires `langchain-core<2.0.0,>=1.4.9` [VERIFIED: PyPI METADATA] — the LAST `1.3.x` release, and the only version line compatible with the currently-pinned `langchain-core==1.4.9` without a cascading bump. **Do not take the newest `langchain-openai==1.4.2`** — it requires `langchain-core>=1.5.3`, which `langchain==1.3.14` does not yet support as a floor (still `>=1.4.9,<2.0.0` at the latest available `langchain` release). See Common Pitfalls. |
| `openai` | `>=2.45.0,<3.0.0` [VERIFIED: PyPI METADATA, `langchain-openai==1.3.5`'s own floor] | Transitive dependency of `langchain-openai`; the raw OpenAI Python SDK | Pull whatever `uv pip compile` resolves against the `langchain-openai==1.3.5` pin; do not pin a separate line unless a compile conflict forces it |

### Supporting

| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `slopcheck` | latest (dev tool, not shipped) | Package-legitimacy gate before adding `langchain-openai` to `requirements.in` | Run once at plan-authoring time; not a runtime dependency |

### Alternatives Considered

| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| `langchain-openai==1.3.5` | `langchain-openai==1.4.2` (latest) | Forces `langchain-core>=1.5.3`, which cascades to needing a newer `langchain` release too (none currently published against `langchain-core>=1.5` per the PyPI version list checked). Only take this path if the team wants to bump the WHOLE `langchain`/`langchain-core`/`langchain-anthropic` trio together as a deliberate, separately-reviewed upgrade — not as a side effect of adding OpenAI support. |
| `ToolStrategy(ChildCRDEmission)` uniformly (current code) | `ProviderStrategy` for OpenAI, `ToolStrategy` for Anthropic (provider-conditional) | `ToolStrategy` is LangChain's model-agnostic structured-output mechanism (forces via tool-calling on any tool-calling-capable model) [VERIFIED: Context7 `/langchain-ai/docs`, "ToolStrategy... used when the underlying model does not support native structured output"] and is what TIDE's `agent.py` `ROLE_REGISTRY` already uses for EVERY role today, including the existing Anthropic-only path. `ProviderStrategy` uses provider-native structured output (OpenAI's native JSON-schema tool-choice) when available, and REQUIREMENTS.md's own PROV-01 wording anticipates it ("native `ProviderStrategy` structured output"). **This is a genuine open decision, not a settled fact** — see Open Questions. |

**Installation (Python image):**
```bash
# Add to cmd/tide-langgraph-verifier/requirements.in:
# langchain-openai==1.3.5
cd cmd/tide-langgraph-verifier
uv pip compile requirements.in --generate-hashes --python-platform linux --python-version 3.13 --output-file requirements.txt
make verify-langgraph-pins   # asserts patch-exact pin, EVAL-02 gate
```

No new Go module dependencies are required — `pkg/dispatch.IsRecognizedVendor("openai")` already returns `true` today; only `pkg/dispatch.enabledVendors["openai"]` needs to flip (see Don't Hand-Roll).

**Version verification:** confirmed live via `pip index versions langchain-openai` (PyPI registry query) and `pip download <pkg>==<ver> --no-deps` + METADATA inspection for every version cited above, cross-checked against Context7's official LangChain docs for `init_chat_model`/`ToolStrategy`/`ProviderStrategy` semantics. Re-verify at plan-execution time — `langchain`/`langchain-core`/`langchain-openai` rev-bump roughly weekly per this repo's own pin-discipline comments.

## Package Legitimacy Audit

| Package | Registry | Age | Downloads | Source Repo | slopcheck | Disposition |
|---------|----------|-----|-----------|-------------|-----------|-------------|
| `langchain-openai` | PyPI | multi-year (first release predates `1.0.0` line; `0.0.2` through current `1.4.2`) | very high (official `langchain-ai` org package) | `github.com/langchain-ai/langchain` (monorepo) | `[OK]` — ran live: `slopcheck install langchain-openai --ecosystem pypi` → "Installing... [OK] langchain-openai (pypi) — Name looks like LLM bait but package is established." | Approved |

**Packages removed due to slopcheck [SLOP] verdict:** none.
**Packages flagged as suspicious [SUS]:** none.

Note: `langchain-openai` discovered via Context7's official LangChain documentation (not WebSearch), so per the provenance rule it qualifies for `[VERIFIED: PyPI registry]` rather than `[ASSUMED]` — both the authoritative-source and slopcheck conditions are satisfied.

## Architecture Patterns

### System Architecture Diagram

```
                         ┌─────────────────────────────┐
                         │  Project CRD (operator-authored) │
                         │  Levels.<level>.vendor/model/     │
                         │  params, providers[].secretRef     │
                         └───────────────┬─────────────┘
                                          │ (1) admission: CEL enum
                                          │     anthropic|openai|...
                                          ▼
                    ┌─────────────────────────────────────────┐
                    │ Controller (manager)                     │
                    │  ResolveProvider(project, level, helm)   │──(2) IsEnabledVendor?──▶ NO: stamp
                    │   → resolveVendor (3-tier chain)         │                          UnsupportedVendor,
                    │   → pkgdispatch.ProviderSpec{Vendor,      │                          park 30s, no Job
                    │      Model, Params}                       │
                    └───────────────┬───────────────────────────┘
                                     │ (3) YES: build EnvelopeIn,
                                     │     BuildJobSpec (podjob)
                                     ▼
                    ┌─────────────────────────────────────────┐
                    │ K8s Job Pod                               │
                    │  ┌────────────────────────────────────┐  │
                    │  │ credproxy sidecar (:8443)           │  │
                    │  │  route table: /anthropic/*, /openai/*│  │──(5)──▶ api.anthropic.com
                    │  │  per-prefix: upstream, real key,     │  │         api.openai.com
                    │  │  allowlist, billing matcher           │  │
                    │  └────────────────┬───────────────────┘  │
                    │                   │ (4) HMAC-verified,    │
                    │                   │     key-injected      │
                    │  ┌────────────────▼───────────────────┐  │
                    │  │ tide-langgraph-verifier (unified)    │  │
                    │  │  __main__.py: read envelope,         │  │
                    │  │  SUPPORTED_VENDORS gate,              │  │
                    │  │  _build_default_model(env)            │  │
                    │  │   → init_chat_model(                  │  │
                    │  │       f"{vendor}:{model}", **params)  │  │
                    │  │  build_agent_for_role(role) → invoke │  │
                    │  └────────────────────────────────────┘  │
                    └─────────────────────────────────────────┘
                                     │ (6) EnvelopeOut / TerminationStub
                                     ▼
                    ┌─────────────────────────────────────────┐
                    │ Controller: reads out.json, materializes │
                    │  child CRDs (MaterializeChildCRDs) —     │
                    │  runtime-agnostic, same path for both     │
                    │  ChildCRDs (envelope) and git-diff (CLI)  │
                    └─────────────────────────────────────────┘
```

### Recommended Project Structure

```
internal/
├── credproxy/
│   ├── server.go          # rewritten: provider-prefixed route table (D-09)
│   ├── providers.go       # NEW: per-provider {prefix, upstream, apiKeyEnv, allowlist, matcher}
│   └── billing_openai.go  # NEW: isOpenAIQuotaExhaustion (documented-codes matcher, D-12)
internal/pricing/           # NEW: provider-neutral home (was internal/subagent/anthropic/pricing.go)
├── pricing.go              # per-vendor price tables + lookupPrice/estimatedCostCents
└── pricing_test.go
cmd/tide-langgraph-verifier/
├── verifier/
│   ├── __main__.py         # _build_default_model → init_chat_model swap
│   ├── envelope.py         # EnvelopeIn gains provider_params: dict[str,str]
│   ├── reduce_prompt.py    # NEW: Python port of task_reduce.tmpl (closes the HIGH-severity gap)
│   └── agent.py            # ROLE_REGISTRY: possibly provider-conditional response_format
hack/
├── check-pricing-drift.sh       # extended: --provider anthropic|openai
└── check-pricing-drift-openai.sh # OR: parallel script per Claude's Discretion
.planning/notes/
└── cli-deprecation-decision-2026-08.md   # MIG-06 D-04 decision doc
```

### Pattern 1: Single model-construction chokepoint swap (PROV-01)
**What:** Replace the one `ChatAnthropic(model=env.provider_model, api_key=api_key)` call with `init_chat_model`.
**When to use:** `_build_default_model(env)` in `cmd/tide-langgraph-verifier/verifier/__main__.py:403-414` is the ONLY construction site — `run_agent(model, prompt, role, level)` already takes a pre-built `BaseChatModel`, so nothing downstream needs to change.
**Example:**
```python
# Source: Context7 /langchain-ai/docs (init_chat_model provider-prefix form)
# and the existing call site's own doc comment (D-07 REVISED posture: no
# defensive factory, no pre-flight probe — base_url/CA trust come from pod env)
from langchain.chat_models import init_chat_model

def _build_default_model(env: EnvelopeIn) -> Any:
    api_key = env.raw.get("signedToken") or os.environ.get(
        "ANTHROPIC_API_KEY" if env.provider_vendor == "anthropic" else "OPENAI_API_KEY"
    )
    return init_chat_model(
        f"{env.provider_vendor}:{env.provider_model}",
        api_key=api_key,
        **env.provider_params,  # NEW field — see Pattern 4
    )
```
Note: `init_chat_model`'s provider-prefix string form (`"openai:gpt-5.4"`, `"anthropic:claude-sonnet-5"`) is the documented mechanism [VERIFIED: Context7] — `env.provider_vendor` already carries exactly the string `init_chat_model` expects (`"anthropic"`, `"openai"`), so no vendor-name translation table is needed.

### Pattern 2: credproxy provider-prefixed routing (PROV-02, D-09)
**What:** Replace the single `UpstreamBaseURL`/`RealAPIKey`/`allowedRoutes`/`isCreditExhaustion` fields with a per-prefix table.
**When to use:** `internal/credproxy/server.go` — the `Proxy` struct and `Handler()` closure.
**Example (illustrative shape, not literal code to paste):**
```go
// Source: pattern derived from the existing internal/credproxy/server.go structure
type providerRoute struct {
    prefix       string          // "/anthropic", "/openai"
    upstreamBase string          // "https://api.anthropic.com", "https://api.openai.com"
    apiKeyEnv    string          // env var name this route's real key comes from
    allowlist    []struct{ method, pathPrefix string }
    isBillingExhaustion func(statusCode int, body []byte) bool
}

// Handler: strip the matched prefix before forwarding (upstream sees the
// bare Anthropic/OpenAI path); route lookup replaces the single
// UpstreamBaseURL/isAllowedRoute/isCreditExhaustion call sites.
```
The existing HMAC token-verification step (`Verify(p.SigningKey, token, p.ExpectedTaskUID)`) stays byte-identical — it runs BEFORE route dispatch, matching D-09's "HMAC/token flow preserved verbatim."

### Pattern 3: The conformance gate already exists — D-13 is a flip, not a build
**What:** `pkg/dispatch/vendor_registry.go`'s `recognizedVendors`/`enabledVendors` split IS the fail-closed gate D-13 describes, verbatim down to the doc comments already anticipating this phase:
```go
// Source: pkg/dispatch/vendor_registry.go (existing code, Phase 54)
var recognizedVendors = map[string]bool{
    "anthropic": true, "openai": true, "amazon": true, "google": true, "xai": true,
}
var enabledVendors = map[string]bool{
    "anthropic": true,
    // "openai" flips here, in the SAME COMMIT as its passing conformance record (D-13)
}
```
**When to use:** PROV-03's ENTIRE runtime-gate obligation is satisfied by adding one line, `"openai": true,`, to `enabledVendors`. Do this in the same commit that adds the conformance suite's passing evidence file — that commit boundary IS the gate D-13 asks for. No new CRD field, no new controller logic, no new admission webhook.
**Also already built:** `vendorGateCheck` (`internal/controller/unsupported_vendor.go`) is wired at all five dispatch chokepoints (milestone/phase/plan/project/task controllers) — an operator who sets `vendor: openai` before this flip already parks safely with `ConditionUnsupportedVendor=True`, never dispatches, never hard-fails.

### Pattern 4: Threading `Params` through the envelope (PROV-01, D-08)
**What:** `pkgdispatch.ProviderSpec.Params map[string]string` already exists on the wire (Go side) and is already resolved by `ResolveProvider`/`resolveVendor`'s sibling logic — but the Python `EnvelopeIn` dataclass has no `params` field today (only `provider_vendor`/`provider_model`).
**Example:**
```python
# Source: cmd/tide-langgraph-verifier/verifier/envelope.py (existing shape to extend)
@dataclass
class EnvelopeIn:
    # ... existing fields ...
    provider_params: dict[str, str] = field(default_factory=dict)  # NEW

# in read_envelope_in():
provider_params=provider.get("params") or {},
```
Co-bump `pkg/dispatch/testdata/envelope_in_golden.json` (add a `"params": {...}` block under `"provider"`) so both the Go test and the Python test read the same fixture — the established Phase 49/62 golden co-bump discipline.

### Anti-Patterns to Avoid
- **Don't add a new vendor-name translation layer.** `env.provider_vendor` already contains exactly `"anthropic"`/`"openai"` — the same tokens `init_chat_model`'s provider-prefix form expects. A mapping table here is unnecessary indirection.
- **Don't gate `OPENAI_BASE_URL`/`ANTHROPIC_BASE_URL` env-var injection on the resolved vendor in `jobspec.go`.** Set BOTH unconditionally whenever credproxy is enabled (mirroring the existing unconditional `ANTHROPIC_BASE_URL`/`SSL_CERT_FILE` block at `internal/dispatch/podjob/jobspec.go:717-719`) — each SDK only reads its own env var, so setting both is harmless and avoids threading a new `Vendor` field through `BuildOptions` just for this.
- **Don't build a new per-vendor image variant.** D-09/D-11 (already-shipped Phase 54 doc comments) are explicit: the image tag is the FRAMEWORK axis (LangGraph vs CLI vs stub), vendor is an orthogonal envelope field. One LangGraph image serves every vendor.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Recognized-vs-enabled provider gate | A new CRD field, webhook, or runtime Job that checks "is this provider allowed" | `pkg/dispatch.IsEnabledVendor` / `enabledVendors` map (already exists) | This is the exact mechanism D-13 describes; it shipped in Phase 54, a phase before this one even in the roadmap. Re-inventing it duplicates the fail-closed logic and risks the two disagreeing. |
| Per-level vendor override, admission enum, park-not-fail condition | New precedence-chain code, new CEL enum, new Condition type | `ResolveProvider`/`resolveVendor` (`internal/controller/dispatch_helpers.go`), `LevelConfig.Vendor` CEL enum (`api/v1alpha3/project_types.go:270`), `ConditionUnsupportedVendor`/`vendorGateCheck` (`internal/controller/unsupported_vendor.go`) | All three already exist and are wired at all five dispatch chokepoints. |
| Structured-output enforcement | A hand-rolled JSON-schema retry loop for OpenAI | `langchain.agents.structured_output.ToolStrategy` (already used, model-agnostic) or `ProviderStrategy` (native, OpenAI-only) | LangChain 1.x's structured-output strategies already handle retry/validation/error-message shaping; TIDE's own `ChildCRDEmission`/`GateDecision` Pydantic models plug directly into either strategy with zero hand-rolled parsing. |
| OpenAI billing-exhaustion detection | Regex/substring matching invented ad hoc | `error.type == "insufficient_quota"` + `error.code` (documented OpenAI error shape) [CITED: developers.openai.com/api/docs/guides/error-codes] | Matches this project's own existing discipline (Anthropic's `isCreditExhaustion` is a documented-substring matcher, not invented) — the equivalent OpenAI signal is a structured field, which is actually MORE reliable than Anthropic's substring approach. |
| Token counting for cost estimation (OpenAI) | A hand-rolled BPE tokenizer or API round-trip pre-flight | `tiktoken` (transitive dep of `langchain-openai`, already resolved by `pip`) | OpenAI has no server-side count-tokens endpoint (unlike Anthropic's `/v1/messages/count_tokens`) — `langchain-openai` already bundles the client-side tokenizer, so the credproxy allowlist doesn't need a token-counting route for OpenAI at all. |

**Key insight:** This phase's biggest risk is NOT "the mechanism doesn't exist" — it's "the mechanism exists in a form that only the CLI subagent satisfies today" (the `task_reduce.tmpl` finding). Before building anything new, exhaustively verify what's already reachable from the LangGraph image vs what's silently CLI-only.

## Runtime State Inventory

> This phase is a rename/removal-adjacent phase (deleting `internal/subagent/anthropic/` and the `tide-claude-subagent` image). The following answers the canonical question: *after every file in the repo is updated, what runtime systems still have the old runtime cached, stored, or registered?*

| Category | Items Found | Action Required |
|----------|-------------|------------------|
| Stored data | None — TIDE's persistence model is CRD `.status` only (no external DB/SQLite per project constraint); no datastore keys the CLI runtime by name. | None. |
| Live service config | **credproxy sidecar hardcodes `--upstream-url` flag default `https://api.anthropic.com` and requires `ANTHROPIC_API_KEY`** (`cmd/credproxy/main.go:74,111`) — this is CODE, not out-of-git config, but it's a single-provider assumption baked into the binary's flag defaults/required-env-var list that the D-09 rewrite must change. | Code edit (this phase's core PROV-02 work), not a data migration. |
| OS-registered state | None — no host-level task scheduler entries, no pm2/launchd/systemd units reference the CLI runtime. | None. |
| Secrets/env vars | `ProviderSecretRef` (singular, `Project.Spec.ProviderSecretRef`) expects a Secret with literal key `ANTHROPIC_API_KEY` (`cmd/credproxy/main.go:35`, `requireEnv`). Existing Projects' Secrets keep this key working (D-10: "existing anthropic-only Projects keep working unchanged"). | Code edit only for the NEW per-`ProviderConfig.SecretRef` path; the existing single-secret path must remain byte-compatible — do not rename the `ANTHROPIC_API_KEY` key. |
| Build artifacts / installed packages | `charts/tide/values.yaml`'s `images.claudeSubagent` block, `subagent.defaults.image: ghcr.io/jsquirrelz/tide-claude-subagent`; `test/integration/kind/projects_pvc_test.go` asserts the `CLAUDE_SUBAGENT_IMAGE` env var is present in the rendered chart template; `examples/projects/{medium,large}/project.yaml` hardcode `image: ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`; `.github/workflows/release.yaml`'s `build-images` matrix builds `tide-claude-subagent` from `images/claude-subagent/Dockerfile`; `Makefile`'s `docker-buildx-snapshot` target builds it too. Published images ALREADY on GHCR remain pullable (D-03) — no registry cleanup needed. | Chart edit (flip default, decide whether to delete or retain-but-unused the `images.claudeSubagent` key — chart is additive-only per project constraint, favor "commented out with migration note" over hard deletion of a documented key), test edit (`projects_pvc_test.go` must assert the NEW default image env, not `CLAUDE_SUBAGENT_IMAGE=...claude-subagent`), examples edit (repoint to LangGraph image), release.yaml matrix edit (remove the `tide-claude-subagent` build entry — image count drops from current count by 1), Makefile edit (remove from `docker-buildx-snapshot`). |

**Also found, not in the standard five categories — flagged because it is HIGH severity:** `internal/eval/cost_replay_test.go` directly imports `internal/subagent/anthropic` (`subagentanthropic.ParseStream`) to replay a captured `stream_real.jsonl` fixture (the Claude Code CLI's own `--output-format stream-json` wire format) for cost-accuracy testing. This test has NO other home once the package is deleted — it must be deleted or its assertion re-homed against a frozen historical fixture (matches CONTEXT.md's "Eval-harness baseline handling post-removal" discretion item). Confirm before deleting the package that no other `internal/eval` file has a similar hidden import (checked: `render_test.go` only calls `common.LoadPromptTemplate`, which survives; `cost_replay_test.go` is the one hit).

## Common Pitfalls

### Pitfall 1: The `task_reduce.tmpl` reduce-prompt gap (SEVERE — read before sequencing this phase)
**What goes wrong:** Every tidepool judge/reduce dispatch (shadow-pair comparison, adversarial judge panel, generate-and-filter, tournament selection — Phases 56/58/59/61, all shipped) renders its system prompt from `task_reduce.tmpl` via `common.LoadPromptTemplate("reduce", "task")`, called **only** from `internal/subagent/anthropic/subagent.go`'s `Run()` — the CLI subagent's generic role/level-driven render step. The LangGraph image's `role=="reduce"` path has no equivalent: `run_agent()`'s prompt-selection logic only special-cases `"planner"` and `"executor"`; every other role (`"verifier"`, `"reduce"`) falls through to `system_prompt = prompt`, and nothing in `envelope.py`/`__main__.py` renders the `Reduce` sibling-table context into that `prompt` string for a reduce dispatch.
**Why it happens:** The chart's compiled default image for every level — including `task`, which is what a reduce Task CR resolves against (`resolveTaskImage`, byte-identical to the ordinary executor path) — is STILL `tide-claude-subagent` today (`charts/tide/values.yaml:299`, verified current). Every live billable judge/reduce proof to date pinned the fixture's image explicitly to the CLI subagent (`billable-judge-fixture/hierarchy.yaml:84`, `tournament-billable-fixture/namespace.yaml`), so this gap has never been exercised live.
**How to avoid:** Port `task_reduce.tmpl`'s content to a Python renderer (mirroring the existing `planner_prompt.py`/`executor_prompt.py` "compiled-in Python string, not a Go-template render" pattern) BEFORE or IN THE SAME sequencing step as the chart default flip. Add a regression test that dispatches a `role="reduce"` envelope through the LangGraph image's `__main__.py` and asserts the resulting prompt is non-empty and contains the sibling table content — this is the RED-first test this defect needs.
**Warning signs:** A reduce/judge Task dispatched to the LangGraph image whose `structured_response` (the `GateDecision`) reads as if the model had no context about what it's choosing between — the model will either refuse, hallucinate a rationale, or (worst case) still emit a syntactically valid but semantically meaningless winner selection that passes schema validation and silently corrupts every downstream fan-out feature.

### Pitfall 2: `langchain-openai`'s latest release silently forces a `langchain-core` bump
**What goes wrong:** `pip install langchain-openai` (no version pin, or the newest `1.4.2`) pulls `langchain-core==1.5.3`, uninstalling the currently-pinned `1.4.9` — verified live in a scratch install. `langchain==1.3.14` (the current latest release on PyPI) still floors at `langchain-core>=1.4.9,<2.0.0`, so a naive `langchain-core` bump to satisfy `langchain-openai==1.4.2` is not obviously safe against the rest of the pinned stack without separately verifying `langchain`/`langchain-anthropic`/`langgraph` all still resolve.
**Why it happens:** `langchain-openai` releases independently of the `langchain` umbrella package and bumped its `langchain-core` floor in its `1.4.0` release; `langchain-openai==1.3.5` (the last `1.3.x`) still targets the older floor.
**How to avoid:** Pin `langchain-openai==1.3.5` explicitly in `requirements.in`. This satisfies `langchain-core<2.0.0,>=1.4.9` — the EXACT range the currently-pinned `1.4.9` already sits in — so no other pin in the file needs to move.
**Warning signs:** `uv pip compile` reports a `langchain-core` version change in the generated `requirements.txt` diff when only `langchain-openai` was added to `requirements.in` — that diff is the signal something cascaded further than intended.

### Pitfall 3: Rate-limit 429s and quota-exhaustion 429s look identical at the HTTP-status layer
**What goes wrong:** Unlike Anthropic (which returns HTTP 400 for credit exhaustion, distinguishable by status code alone from a 429 rate limit), OpenAI returns **HTTP 429 for both** routine rate-limiting AND genuine billing/quota exhaustion [CITED: developers.openai.com/api/docs/guides/error-codes; cross-verified against the `openai` Python SDK's `RateLimitError.status_code: Literal[429]`]. A credproxy classifier that triggers `BillingHalt` on "any 429 from the OpenAI upstream" will false-halt the entire project on ordinary rate-limiting — exactly the class of bug D-12 explicitly warns against ("Rate-limit 429s are routine on OpenAI and must NEVER classify as billing exhaustion").
**Why it happens:** OpenAI multiplexes several distinct failure classes onto one status code, distinguished only by the response body's `error.type`/`error.code` fields.
**How to avoid:** Classify on `error.type == "insufficient_quota"` (and/or the more specific `error.code` values `credit_balance_exhausted`, `organization_spend_limit_exceeded`, `project_spend_limit_exceeded`, `organization_usage_limit_exceeded` [CITED: developers.openai.com/api/docs/guides/error-codes, MEDIUM confidence — cross-verify these exact code strings against a captured real error body per D-12's "unit fixtures pin real captured error bodies where obtainable" before shipping]), never on status code alone. A generic `rate_limit_exceeded` type (also 429) must classify as NOT billing.
**Warning signs:** A drift in OpenAI's error-code wording (this has happened to Anthropic's own "credit balance" string before, per this project's `isCreditExhaustion` comment) — keep the matcher on `error.type`/`error.code` (structured fields), not free-text `error.message` substring matching, since OpenAI's messages are documented as more likely to reword than their type/code enums.

### Pitfall 4: Pricing pages move — this has already happened once in this project
**What goes wrong:** `hack/check-pricing-drift.sh`'s `PRICING_URL` had to be repointed once already (STATE.md: "pricing page MOVED (drift URL repointed)"). During this research, `https://platform.openai.com/docs/pricing` redirected (301) to `https://developers.openai.com/api/docs/pricing` — a full domain change, not just a path change.
**Why it happens:** Vendor docs sites get restructured; a hardcoded URL in a drift script is a single point of staleness.
**How to avoid:** Use `https://developers.openai.com/api/docs/pricing` as the OpenAI drift-check target (verified live via `curl`-equivalent WebFetch, 2026-08-08), and consider having the drift script follow redirects (`curl -fsSL` already does, per the existing Anthropic script) rather than failing hard on a moved URL — the existing script already handles this gracefully for one hop.
**Warning signs:** `check-pricing-drift.sh`'s exit code 2 ("fetch failed") should be distinguished from exit code 1 ("drift detected") in the OpenAI variant too — a 404 after a site restructure must not be silently swallowed as "no drift."

### Pitfall 5: `ToolStrategy` vs `ProviderStrategy` is a real decision, not a detail
**What goes wrong:** Assuming the current `ToolStrategy(ChildCRDEmission)`/`ToolStrategy(GateDecision)` calls in `agent.py`'s `ROLE_REGISTRY` "just work" for OpenAI without considering whether `ProviderStrategy` (OpenAI's native structured-output mode) should be used instead, when REQUIREMENTS.md's own PROV-01 wording explicitly names `ProviderStrategy` as the intended mechanism.
**Why it happens:** `ToolStrategy` genuinely IS provider-agnostic and will function against OpenAI without code changes — so a superficial reading of "does it work" says yes, obscuring the deeper question of whether it's the RIGHT mechanism (reliability, cost, latency) for OpenAI specifically.
**How to avoid:** Surface this explicitly as a plan-time decision (see Open Questions) rather than silently keeping `ToolStrategy` because it's the path of least resistance, or silently switching to `ProviderStrategy` because the requirement wording implies it. The conformance suite (PROV-03) is exactly the mechanism to prove whichever choice is made.

## Code Examples

### `init_chat_model` provider-prefix construction
```python
# Source: Context7 /langchain-ai/docs (src/oss/langchain/quickstart.mdx,
# src/oss/concepts/providers-and-models.mdx)
from langchain.chat_models import init_chat_model

model = init_chat_model("openai:gpt-5.4-mini", temperature=0.5, timeout=300)
model = init_chat_model("claude-sonnet-5")  # provider inferred from model-name prefix when unambiguous
model = init_chat_model("claude-sonnet-5", model_provider="anthropic")  # explicit form
```

### `ProviderStrategy` (OpenAI native structured output)
```python
# Source: Context7 /langchain-ai/docs (src/oss/python/integrations/chat/openai.mdx)
from langchain.agents import create_agent
from langchain.agents.structured_output import ProviderStrategy
from pydantic import BaseModel

class Weather(BaseModel):
    temperature: float
    condition: str

agent = create_agent(
    model="openai:gpt-5.5",
    tools=[weather_tool],
    response_format=ProviderStrategy(Weather),
)
result = agent.invoke({"messages": [{"role": "user", "content": "..."}]})
result["structured_response"]
```

### OpenAI-compatible `ChatOpenAI` with a custom `base_url` (credproxy routing)
```python
# Source: Context7 /langchain-ai/docs (src/oss/concepts/providers-and-models.mdx)
from langchain_openai import ChatOpenAI

model = ChatOpenAI(
    base_url="https://your-provider.com/v1",  # → credproxy's /openai-prefixed route
    api_key="your-api-key",                    # → the HMAC-signed token, per D-C1
    model="gpt-5.4-mini",
)
```
Note: `init_chat_model` passes unrecognized kwargs straight through to the underlying provider class constructor, so `base_url=` works identically whether called via `init_chat_model("openai:...", base_url=..., api_key=...)` or the raw `ChatOpenAI(...)` — no separate code path needed for the credproxy-routed case.

### OpenAI quota-exhaustion error body shape
```json
// Source: cross-verified against openai Python SDK's APIError field extraction
// (error.type, error.code, error.param from the JSON body) + community-documented
// captures [MEDIUM confidence — verify against a real captured body per D-12]
{
    "error": {
        "message": "You exceeded your current quota, please check your plan and billing details.",
        "type": "insufficient_quota",
        "param": null,
        "code": "insufficient_quota"
    }
}
```
HTTP status: `429`. The `openai` Python SDK (`openai._exceptions.RateLimitError`) maps EVERY 429 to the same exception class regardless of billing-vs-rate-limit cause — the distinguishing signal is entirely in the body, never the exception class or status code alone.

### Current OpenAI pricing snapshot (for PROV-04 row authoring)
```
// Source: WebFetch of https://developers.openai.com/api/docs/pricing (redirected
// from platform.openai.com/docs/pricing), 2026-08-08. [CITED, MEDIUM confidence —
// no visible last-updated date on the page; re-verify at implementation time
// per D-15's drift-watch requirement, which is exactly the mechanism that
// makes this snapshot's staleness self-correcting]
Model            Input $/1M   Cached Input $/1M   Output $/1M
gpt-5.6-sol      5.00         0.50                30.00
gpt-5.6-terra    2.00         0.20                12.00
gpt-5.6-luna     0.20         0.02                1.20
gpt-5.5          5.00         0.50                30.00
gpt-5.5-pro      30.00        —                   180.00
gpt-5.4          2.50         0.25                15.00
gpt-5.4-mini     0.75         0.075               4.50
gpt-5.4-nano     0.20         0.02                1.25
```
Recommend picking the CHEAPEST viable tier (`gpt-5.4-nano` or `gpt-5.4-mini`) for the D-16 conformance-suite live laps — mirrors this project's own established "cheap-tier lap first" discipline for Anthropic (`claude-haiku-4-5` for exactly this reason).

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|---------------|--------|
| Direct `ChatAnthropic(model=..., api_key=...)` construction | `init_chat_model(f"{vendor}:{model}", ...)` | This phase (PROV-01) | Provider selection becomes config (envelope field), not a code branch — the entire point of the requirement |
| Single `internal/subagent/anthropic/pricing.go` compiled table | Provider-neutral `internal/pricing/` (or similar) home with per-vendor tables | This phase (PROV-04, Claude's Discretion on exact package name) | Both the CLI-era table and drift-check script needed a new owner regardless of removal timing, since the CLI package dies |
| `internal/subagent/anthropic/subagent.go`'s generic `common.LoadPromptTemplate(in.Role, in.Level)` render-anything-by-role/level | LangGraph's per-role, hand-ported Python renderers (`planner_prompt.py`, `executor_prompt.py`, and the NEW `reduce_prompt.py` this phase must add) | Ongoing since Phase 57 (planner), Phase 60 (executor); THIS PHASE closes the reduce gap | The CLI's generic renderer covered every role "for free"; LangGraph requires an explicit port per role — the reduce role was never ported because it was never the rung under active migration |

**Deprecated/outdated:**
- `internal/subagent/anthropic/` (the whole package) — deprecated by this phase's own D-01/D-02 decision; deletion happens THIS phase.
- `tide-claude-subagent` image build/release surface — same.
- `examples/projects/{medium,large}/project.yaml`'s hardcoded `image: ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` — needs repointing regardless of whether the file is otherwise touched this phase.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | OpenAI's documented billing-exhaustion `error.code` values are exactly `credit_balance_exhausted`, `organization_spend_limit_exceeded`, `project_spend_limit_exceeded`, `organization_usage_limit_exceeded` | Pitfall 3, Code Examples | If OpenAI's actual codes differ, the credproxy matcher either never fires (billing exhaustion goes undetected, work keeps dispatching against a dead key) or the matcher is written against the wrong strings and needs a follow-up fix — D-12 already anticipates this by requiring "unit fixtures pin real captured error bodies where obtainable," which is the correct mitigation regardless |
| A2 | The `openai`/`langchain-openai` Python HTTP client (built on `httpx`, same as `anthropic`) honors `SSL_CERT_FILE` alone for CA trust through the credproxy's self-signed cert, the same way Phase 48's A1 spike proved for `ChatAnthropic` | §Standard Stack discretion note, Architecture Patterns | If it does NOT hold (e.g. `openai`'s SDK constructs its own default `httpx.Client` differently), the OpenAI path silently fails TLS verification against credproxy — needs its own live spike, structurally identical to `hack/scripts/spike-langgraph-tls.sh`, before the conformance suite's OpenAI lap is trusted |
| A3 | Current OpenAI pricing snapshot (gpt-5.4/5.5/5.6 family rows) reflects the live page as of 2026-08-08 | Code Examples | Table is stale by the time of implementation; mitigated structurally by D-15's drift-watch requirement — the table only needs to be roughly right at authoring time, not exactly right, since the drift check catches divergence going forward |
| A4 | `ChatOpenAI`'s default (`use_responses_api=None`) routes through `/v1/chat/completions`, not `/v1/responses`, for TIDE's custom `@tool`-based tool set | Don't Hand-Roll, Architecture Patterns | Verified by reading the installed `langchain_openai` package's `_use_responses_api()` source directly (not just docs) — HIGH confidence, but re-verify against whichever `langchain-openai` version is actually pinned (`1.3.5`, not the `1.4.2` inspected) since this heuristic function could differ between minor versions |
| A5 | `internal/eval/cost_replay_test.go` is the ONLY hidden non-obvious consumer of `internal/subagent/anthropic` beyond the documented ones (CLI dispatch site, pricing, `providerfirewall` testdata) | Runtime State Inventory | A broader `grep -rln "subagent/anthropic"` was run and is reproduced in this document's tool-call history; re-run it immediately before executing the removal task, since new consumers could land between research and execution |

**If this table is empty:** N/A — see rows above.

## Open Questions

1. **`ToolStrategy` vs `ProviderStrategy` for OpenAI structured output**
   - What we know: `ToolStrategy` already works uniformly today (model-agnostic, zero code change needed for OpenAI to "just function" through the existing `ROLE_REGISTRY`). `ProviderStrategy` is OpenAI's native mode and is what REQUIREMENTS.md's PROV-01 wording explicitly names.
   - What's unclear: Whether the conformance suite should prove `ToolStrategy` (current code, zero risk of behavior change to the Anthropic path) or switch to a provider-conditional `ProviderStrategy`-for-OpenAI / `ToolStrategy`-for-Anthropic split (matches the requirement's letter, adds a branch).
   - Recommendation: Start the conformance suite against `ToolStrategy` unchanged (lowest-risk, proves the requirement's SPIRIT — "same envelope, either provider" — immediately). If the executor/planner legs show `ToolStrategy` reliability problems specific to OpenAI during the live laps, that's the evidence-based trigger to add `ProviderStrategy` — don't add the branch speculatively.

2. **D-06's "explicit model required on vendor override" — CEL rule or controller-side check?**
   - What we know: The project's house style prefers CEL (`x-kubernetes-validations`) over admission webhooks. `LevelConfig` already has both `Model` and `Vendor` as sibling optional string fields.
   - What's unclear: CEL on `LevelConfig` alone can express "if vendor is set and non-default, model must be set" as a single-object rule (`!has(self.vendor) || self.vendor == '' || has(self.model)`) — but the FULL precedence chain resolves vendor from THREE tiers (`Levels.<level>.Vendor` → `Spec.Subagent.Vendor` → chart default) while model resolves from its own three-tier chain, and a CEL rule scoped to `LevelConfig` cannot see whether a Project-level `Spec.Subagent.Model` default exists to satisfy the "model must be set" requirement when the LEVEL itself doesn't set one.
   - Recommendation: Scope the CEL rule to the case CEL CAN express cleanly (a `LevelConfig` that sets `vendor` to a non-anthropic value but leaves `model` empty AND no Project-level `Spec.Subagent.Model` default exists) — this likely needs a `Project`-object-scoped CEL rule (not `LevelConfig`-scoped) or a resolution-time check in `resolveVendor`/`ResolveProvider` (mirroring the existing `vendorGateCheck` park-not-fail pattern) rather than pure admission-time CEL. Confirm which is feasible with a quick CEL spike before committing to the shape in the plan.

3. **Should `Provider.Params` validation move from a hand-rolled allowlist (dying with the CLI package) to letting `init_chat_model`'s own kwarg validation do the work?**
   - What we know: The CLI's `paramsAllowList` (temperature/thinking_budget/top_p/top_k) is deleted along with the package. `init_chat_model` forwards unrecognized kwargs to the underlying provider class constructor, which will raise its own `TypeError` on a genuinely bogus kwarg.
   - What's unclear: Whether TIDE wants FAIL-FAST-BEFORE-DISPATCH validation (current CLI behavior: reject unknown params before even starting the process) or is content with FAIL-AT-CONSTRUCTION (the Python SDK's own error, still fail-closed, but the failure mode/error string is different and provider-specific — `thinking_budget` is Anthropic-only and would be a hard `TypeError` if forwarded to `ChatOpenAI`).
   - Recommendation: Keep an explicit, provider-scoped allowlist in the Python image (mirrors the deleted Go one) rather than relying on incidental SDK constructor errors — this preserves the existing fail-fast contract and gives a controlled, testable error message. `thinking_budget` should be allowlisted ONLY under `vendor=="anthropic"`.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Python 3.13 + `uv` | `make test-langgraph-verifier`, pin verification | ✓ | confirmed on this host (`python3.13`, `uv`) | — |
| `pip` / PyPI access | Package-legitimacy verification, pin research | ✓ | pip 24.2 (upgradeable, non-blocking) | — |
| `slopcheck` | Package Legitimacy Gate | ✓ | installed live this session | — |
| Docker + `kind` | D-16 live conformance laps, `make test-int` | Not verified this session (research is code/docs only — no cluster stood up) | — | Confirm before the plan's execution phase; STATE.md's "constrained-VM recipe" already documents the fresh-cluster-per-heavy-run discipline this phase must follow |
| A funded OpenAI API key (org-level, cheap-tier budget) | D-16's conformance laps, PROV-03/04 live proof | Not verified this session — operator-supplied, out of research's reach | — | This is a hard blocker for the plan's execution phase if no key exists yet; flag explicitly as a pre-flight checklist item, mirroring how the Anthropic credit-balance blocker was called out and resolved in Phase 57.1 |
| `langchain-openai==1.3.5` on PyPI | PROV-01 | ✓ (verified reachable, downloadable, hash-pinnable) | 1.3.5 confirmed present | — |

**Missing dependencies with no fallback:**
- A funded OpenAI API key with a cheap-tier budget — must be confirmed available before the plan schedules the D-16 live billable laps.

**Missing dependencies with fallback:**
- Docker/kind cluster state — not currently up (per git status / no in-progress cluster referenced in STATE.md's latest entries beyond Phase 62 close), but this project has a well-proven fresh-cluster recipe; not a blocker, just a pre-flight step.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework (Go) | `go test` / Ginkgo v2.28 + Gomega (envtest = Layer A, kind = Layer B) |
| Framework (Python) | `pytest`, run via `make test-langgraph-verifier` |
| Config file (Go) | `Makefile` targets `test`, `test-int-fast`, `test-int`, `test-int-kind` |
| Config file (Python) | `cmd/tide-langgraph-verifier/requirements-dev.txt` (test deps), `verifier/tests/conftest.py` (fixtures) |
| Quick run command (Go) | `go test ./internal/credproxy/... ./pkg/dispatch/... ./internal/controller/... -run TestVendor` (scope to touched packages) |
| Quick run command (Python) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_agent.py verifier/tests/test_envelope.py -x -q` |
| Full suite command (Go) | `make test-int` (cite MAKE_EXIT + `grep -nE '^--- FAIL|^FAIL\s'`, not bare Ginkgo SUCCESS — project convention) |
| Full suite command (Python) | `make test-langgraph-verifier` |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| PROV-01 | `init_chat_model` resolves both vendors, same envelope shape | unit (Python) | `pytest verifier/tests/test_agent.py -k model_construction -x` | ❌ Wave 0 — new test needed |
| PROV-01 | Envelope `params` field threads Go↔Python without golden drift | unit (Go+Python paired) | `go test ./pkg/dispatch/... -run TestEnvelopeGolden` + `pytest verifier/tests/test_envelope.py -k params` | ❌ Wave 0 — extend `envelope_in_golden.json` + both test files |
| PROV-02 | credproxy routes `/openai/*` to `api.openai.com` with correct key injection | unit (Go) | `go test ./internal/credproxy/... -run TestProviderRouting` | ❌ Wave 0 — `server_test.go` needs new table-driven cases |
| PROV-02 | 429 rate-limit vs 429 quota-exhaustion correctly discriminated | unit (Go) | `go test ./internal/credproxy/... -run TestOpenAIBillingClassifier` | ❌ Wave 0 — new file, fixture bodies per D-12 |
| PROV-02 | BillingHalt stays project-wide across providers | unit (Go, existing pattern) | `go test ./internal/controller/... -run TestBillingHalt` | ✓ existing `billing_halt.go` tests extend, not new |
| PROV-03 | Golden verdict fixture passes on OpenAI | integration (live, D-16) | conformance suite make target (Claude's Discretion on exact name) | ❌ Wave 0 — the suite itself is this phase's deliverable |
| PROV-03 | Child-CRD emission round-trip passes on OpenAI | integration (live, D-16) | same suite | ❌ Wave 0 |
| PROV-03 | Executor smoke leg passes on OpenAI | integration (live, D-16) | same suite | ❌ Wave 0 |
| PROV-04 | Pricing drift-check covers OpenAI rows | CI (weekly + on-demand) | `hack/check-pricing-drift-openai.sh` (or extended shared script) | ❌ Wave 0 |
| MIG-06 | `internal/subagent/anthropic` fully removed, `go build ./...` + `make lint` clean | build/lint gate | `go build ./... && make lint` | ✓ existing gate, no new file needed |
| MIG-06 | Reduce-role dispatch through LangGraph produces a non-empty, sibling-table-aware prompt | unit (Python, NEW — closes Pitfall 1) | `pytest verifier/tests/test_reduce_prompt.py -x` | ❌ Wave 0 — this is the RED-first regression test for the severe finding above |

### Sampling Rate
- **Per task commit:** scoped `go test`/`pytest` on touched packages (see Quick run commands)
- **Per wave merge:** `make test-langgraph-verifier` (Python) + `make test-int-fast` (Go Layer A)
- **Phase gate:** `make test-int` full suite (Layer A + Layer B kind) GREEN in MAKE_EXIT + zero-FAIL-grep form, PLUS the D-16 live conformance laps, PLUS `make lint` + `verify-dashboard-freshness` + any kind image-pin-class test — before `/gsd:verify-work`

### Wave 0 Gaps
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_reduce_prompt.py` — RED-first regression for the Pitfall-1 finding (reduce role prompt content)
- [ ] `internal/credproxy/providers_test.go` (or extend `server_test.go`) — provider-prefixed routing table-driven tests
- [ ] `internal/credproxy/billing_openai_test.go` — documented-codes matcher with captured/synthesized fixture bodies
- [ ] `pkg/dispatch/testdata/envelope_in_golden.json` extension — add `params` under `provider`, paired Go+Python assertion
- [ ] Conformance suite scaffold itself (make target + fixture layout + committed record location) — PROV-03's core deliverable, not pre-existing
- [ ] `hack/check-pricing-drift-openai.sh` (or extended shared script) + `.github/workflows/pricing-drift.yaml` matrix extension

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | yes | HMAC-signed short-lived dispatch tokens (existing `Verify(SigningKey, token, ExpectedTaskUID)`) — unchanged by this phase, preserved verbatim per D-09 |
| V3 Session Management | no | No session concept; per-dispatch tokens are single-use/short-TTL, not sessions |
| V4 Access Control | yes | Per-provider route allowlist (credproxy `isAllowedRoute` equivalent, extended per-prefix); `enabledVendors` gate is itself an access-control primitive (D-13) |
| V5 Input Validation | yes | `Params` allowlist (provider-scoped, per Open Question 3); CEL enum on `Vendor` fields; fail-closed envelope parsing (existing `EnvelopeError`/`EnvelopeMissingError` discipline, unchanged) |
| V6 Cryptography | yes | Self-signed TLS cert minting for the credproxy sidecar (`MintSelfSignedCert`) — unchanged by this phase; never hand-roll new crypto for the multi-provider work |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Real API key leakage into subagent-visible logs/env | Information Disclosure | Preserved existing pattern: subagent containers only ever see the HMAC-signed token, never the real key; the real key lives ONLY in the credproxy sidecar's env, injected via `envFrom: secretRef`. The per-provider secretRef extension (D-10) must preserve this — do NOT pass real per-provider keys to the subagent container's env under any circumstance. |
| Cross-provider route confusion (a request intended for OpenAI reaching the Anthropic upstream with the Anthropic key, or vice versa) | Tampering / Spoofing | Provider-prefixed route table (D-09) — prefix match determines BOTH upstream AND key injection in the same lookup, so there is no code path where the wrong key can attach to the wrong upstream by construction (this is a stronger invariant than parallel-but-separate `if vendor == "openai"` branches scattered through the handler). |
| False billing-halt from an OpenAI rate-limit misclassified as quota exhaustion → project-wide denial of service to a paying operator | Denial of Service (self-inflicted) | Documented-codes-only matcher (D-12); ambiguous → NOT billing; captured fixture bodies in the regression test. This is explicitly the threat D-12 was authored to prevent — treat it as a security control, not just a UX nicety. |
| A recognized-but-unproven vendor (e.g. `google`, `xai` — already in the CEL enum from Phase 54) accidentally becoming dispatchable without ever passing a conformance suite | Elevation of Privilege (of a config value into runtime capability) | The `recognizedVendors`/`enabledVendors` split IS the mitigation (Pattern 3) — never add a vendor to `enabledVendors` outside the D-13 same-commit-as-conformance-record discipline, and never write code that bypasses `IsEnabledVendor`/`vendorGateCheck` for convenience. |
| CA-trust bypass (disabling TLS verification globally to work around an OpenAI SDK CA-trust issue, if Assumption A2 turns out false) | Tampering (MITM) | If the `SSL_CERT_FILE`-alone approach does NOT hold for the `openai` SDK client, the correct fix is the SAME pattern Phase 48 used for Anthropic (`http_client=`/explicit `httpx.Client(verify=...)` construction pointed at the credproxy CA) — never `verify=False` or an equivalent global TLS-disable, even temporarily. |

## Sources

### Primary (HIGH confidence)
- Context7 `/langchain-ai/docs` — `init_chat_model` signature/usage, `ToolStrategy`/`ProviderStrategy` semantics, `ChatOpenAI` `base_url`/`api_key`/`use_responses_api` parameters
- PyPI registry (`pip index versions`, `pip download` + METADATA inspection) — exact version/dependency-floor verification for `langchain`, `langchain-core`, `langchain-anthropic`, `langchain-openai` (1.3.0/1.3.5/1.4.0/1.4.2), `openai`
- Direct codebase reads (grep + Read, this session) — every file/line cited in Architecture Patterns, Runtime State Inventory, and the Pitfall 1 finding; reproducible via the exact commands used in this research session
- `slopcheck install langchain-openai --ecosystem pypi` — live run, `[OK]` verdict

### Secondary (MEDIUM confidence)
- WebFetch of `https://developers.openai.com/api/docs/pricing` (redirected from `platform.openai.com/docs/pricing`) — current OpenAI model pricing table, no visible last-updated date
- WebFetch of `https://developers.openai.com/api/docs/guides/error-codes` — billing/quota error type and code documentation
- `openai` Python SDK source inspection (`openai._exceptions`) — confirms `RateLimitError.status_code == 429` and the generic `error.type`/`error.code`/`error.param` extraction pattern, cross-verifying the WebFetch summary

### Tertiary (LOW confidence)
- WebSearch results on OpenAI `insufficient_quota` vs `rate_limit_exceeded` JSON body examples (community blog posts, Zapier help docs) — used only to CORROBORATE the CITED official-docs finding, not as a standalone source; the exact `error.code` enum values (A1 in Assumptions Log) should be re-verified against a captured real body before the D-12 matcher ships

## Metadata

**Confidence breakdown:**
- Standard stack (Python pins): HIGH — every version claim verified against live PyPI queries and package METADATA, not training-data recall
- Architecture (existing-code findings): HIGH — every claim is a direct grep/read against the current tree, reproducible
- Architecture (new-code recommendations): MEDIUM — patterns follow established project conventions but are not yet implemented/tested
- Pitfalls: HIGH for Pitfalls 1-2, 4-5 (code-verified or install-verified); MEDIUM for Pitfall 3's exact OpenAI error-code strings (CITED docs + SDK cross-check, not a captured live error body)
- Security: HIGH — mitigations map directly to already-shipped, already-proven mechanisms; the phase's job is extending them, not inventing new ones

**Research date:** 2026-08-08
**Valid until:** ~14 days for the LangChain/OpenAI package-version findings (this ecosystem revs weekly per this repo's own pin-discipline comments); ~30 days for the codebase-architecture findings (stable unless another phase lands first); the OpenAI pricing snapshot is valid only as a STARTING point — it is explicitly superseded by whatever the D-15 drift-check mechanism reports at implementation time.
