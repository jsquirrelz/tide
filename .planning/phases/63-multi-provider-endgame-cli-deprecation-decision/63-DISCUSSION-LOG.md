# Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-08-08
**Phase:** 63-multi-provider-endgame-cli-deprecation-decision
**Areas discussed:** CLI-deprecation decision flow, Provider config surface, credproxy + billing-halt scoping, Conformance + pricing gates

---

## Todo Cross-Reference (pre-discussion)

| Option | Description | Selected |
|--------|-------------|----------|
| None — keep all tracked | CACHE-F1 cited as deprecation evidence; GPG + test-flake stay in existing tracks | ✓ |
| Fold CACHE-F1 caching | Pull cache_control work onto init_chat_model path | |
| Fold GPG signed commits | Re-litigates locked SIGN-02/03/04 deferral | |
| Fold boundary-push flake fix | Test-infra cleanup ride-along | |

**User's choice:** None folded (recommended).

---

## CLI-deprecation decision flow

### Q1: When/how is the posture decision made?

| Option | Description | Selected |
|--------|-------------|----------|
| In-phase parked checkpoint | Evidence doc assembled, SYS-01-style park, operator decides mid-phase | |
| Doc this phase, decide at milestone close | Defers MIG-06's required chart wiring | |
| Decide now, before planning | Lock posture in this discussion; plans build only that posture | ✓ |

### Q2: Which posture?

| Option | Description | Selected |
|--------|-------------|----------|
| Retain-as-fallback (recommended) | LangGraph default, CLI keeps shipping as rollback target | |
| Deprecate | Formal deprecation, LangGraph defaults everywhere | ✓ |
| Retain (both first-class) | Weakest reading of the ladder evidence | |

**Notes:** Operator went stronger than the recommendation — the ladder evidence gets its full weight.

### Q3: Deprecation mechanics?

| Option | Description | Selected |
|--------|-------------|----------|
| Default-flip + named removal horizon (recommended) | Image ships deprecated one more cycle; deletion is a future milestone | |
| Default-flip + immediate code removal | internal/subagent/anthropic/ + claude-subagent image deleted this phase | ✓ |
| Default-flip only, horizon unstated | Drifts toward retain-as-fallback | |

**Notes:** Removal-scope caveats surfaced and accepted: tidepool/SystemExperiment machinery stays, stub image stays, LangGraph/eval-consumed templates survive, published GHCR images remain pullable for historical rollback refs.

### Q4: Decision doc home?

| Option | Description | Selected |
|--------|-------------|----------|
| docs/ ADR-style (recommended) | Public decision record | |
| .planning/notes/ internal | Internal planning note | ✓ |
| Both | Public + internal pair | |

---

## Provider config surface

### Q1: Selection granularity?

| Option | Description | Selected |
|--------|-------------|----------|
| Per-level override chain (recommended) | Vendor joins Levels.<level> → project → helm precedence | ✓ |
| Per-project single provider | One vendor per Project | |
| Per-project now, per-level later | Minimal enum expansion, retrofit later | |

### Q2: Model IDs on non-default provider?

| Option | Description | Selected |
|--------|-------------|----------|
| Explicit model required (recommended) | Fail-closed at admission; no baked OpenAI defaults | ✓ |
| Chart ships per-provider model defaults | Provider-keyed default table | |
| Provider-agnostic tier names | fast/standard/deep abstraction | |

### Q3: Verify-tier provider selection?

| Option | Description | Selected |
|--------|-------------|----------|
| Own provider knob (recommended) | Independent vendor; cross-provider verification enabled | ✓ |
| Follows the checked level's vendor | Couples judge to author | |
| Verify tier stays Anthropic this phase | Defers verifier vendor expansion | |

### Q4: Provider.Params plumbing?

| Option | Description | Selected |
|--------|-------------|----------|
| Wire them through (recommended) | init_chat_model kwargs; closes dead-config surface | ✓ |
| Leave dormant, tracked | Scope discipline, ships known dead config | |
| Remove the params allowlist too | Autonomy/EvaluatorRef precedent | |

---

## credproxy + billing-halt scoping

### Q1: Topology?

| Option | Description | Selected |
|--------|-------------|----------|
| Single instance, provider-prefixed routes (recommended) | Prefix selects upstream/key/allowlist/matcher; HMAC flow preserved | ✓ |
| Per-provider credproxy instances | Strongest isolation, doubled surface | |
| Provider claim in the minted token | Routes on token claim | |

### Q2: Key storage?

| Option | Description | Selected |
|--------|-------------|----------|
| Per-provider secretRef on ProviderConfig (recommended) | Independent rotation, per-secret RBAC | ✓ |
| One Secret, provider-named keys | Single shared object | |

### Q3: BillingHalt scoping?

| Option | Description | Selected |
|--------|-------------|----------|
| Per-provider scoped halt (recommended) | Anthropic dry-out parks only anthropic dispatches | |
| Keep project-wide | Any dry-out halts the Project — stop-and-look | ✓ |
| Project-wide default, per-provider opt-in | Config knob | |

**Notes:** Operator chose simplicity over granularity — one operator pays both bills; a dry-out is a stop-everything event.

### Q4: OpenAI exhaustion matcher sourcing?

| Option | Description | Selected |
|--------|-------------|----------|
| Documented codes + captured fixtures (recommended) | 429 + insufficient_quota kin; ambiguous → NOT billing | ✓ |
| Live-probe a drained account | Empirically capture the real error body first | |
| Conservative broad match | Any 429/402-class halts — false-halts on routine throttling | |

---

## Conformance + pricing gates

### Q1: Gate home?

| Option | Description | Selected |
|--------|-------------|----------|
| CEL enum + committed conformance record (recommended) | Enum widens in the same commit as the passing record | ✓ |
| In-cluster pre-flight conformance Job | Per-install guarantee, operator money | |
| CI replay gate | Can't prove live structured-output behavior | |

### Q2: Suite role coverage?

| Option | Description | Selected |
|--------|-------------|----------|
| Verifier + planner + executor smoke (recommended) | Adds a tool-loop/commit-chokepoint leg | ✓ |
| Verifier + planner only (the letter) | Exactly what PROV-03 names | |

### Q3: Pricing probe assertion?

| Option | Description | Selected |
|--------|-------------|----------|
| Console-verified replay (recommended) | Live call + recompute vs console actuals, recorded | |
| Docs-sourced rows + drift watch only | Transcribed rows + weekly drift extension | ✓ |

**Notes:** Recorded as an explicit operator override of PROV-04's "empirically probed" letter (Phase 62 D-03 concept-over-letter precedent). Concept holds: rows exist + drift-watched before billable dispatch.

### Q4: Live proof shape?

| Option | Description | Selected |
|--------|-------------|----------|
| Conformance laps ARE the proof (recommended) | Live suite on fresh kind through prefixed credproxy doubles as SC1 proof | ✓ |
| Conformance + mini end-to-end OpenAI project | Overlaps dogfood run #2's job | |
| Anthropic-live, OpenAI-mocked | Violates SC1 + live-billable-proof rule | |

---

## Claude's Discretion

- Pricing table's provider-neutral relocation + drift-script structure
- credproxy prefix scheme, per-provider allowlists, latch internals
- CRD field names/shapes, CEL expressions, envelope schema details
- init_chat_model integration mechanics, langchain-openai pin, CA-trust verification for the OpenAI client
- Conformance harness shape + OpenAI model-tier choices for the laps
- Removal sequencing inside the phase (after consumer-mapping)
- Release-surface mechanics, eval-baseline handling post-removal

## Deferred Ideas

- CACHE-F1 caching work (evidence-cited only)
- Gemini provider (locked out; needs dual-CA spike)
- Dogfood run #2 on OpenAI (post-phase retarget)
- Per-provider-scoped BillingHalt (rejected for v1)
- Provider-agnostic model tiers (future ergonomics)
- Console-verified OpenAI pricing replay (waived; revisit on drift symptoms)
