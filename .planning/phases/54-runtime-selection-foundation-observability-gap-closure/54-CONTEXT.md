# Phase 54: Runtime Selection Foundation + Observability Gap Closure - Context

**Gathered:** 2026-07-21
**Status:** Ready for planning

<domain>
## Phase Boundary

Two closures on the dispatch seam (MIG-03 + OBS-05), first phase of v1.0.10 King Tide:

1. **Runtime selection foundation (MIG-03):** Per-level LLM-vendor selection resolves through the existing config chain. `ResolveProvider` (`internal/controller/dispatch_helpers.go:337`) stops hardcoding `Vendor: "anthropic"`, and the three hand-rolled inline `Vendor: "langgraph"` sites (`task_controller.go:2401`, `plan_controller.go:1271`, `level_verify.go:410`) are replaced by generalized resolution. Unsupported vendors fail fast at resolution time, never silently at dispatch.
2. **Observability gap closure (OBS-05):** The shipped `SelfInstruments("langgraph")` zero-spans gap is closed — the LangGraph verifier image gains OpenInference LangChain instrumentation + OTLP export, spans verified live parenting correctly under the W3C traceparent contract in Phoenix. The instrumentation is a shared module the forthcoming (Phase 58) authoring image inherits.

Not in scope: the write-capable authoring image (Phase 58), multi-provider dispatch/credproxy provider-awareness (Phase 65), MCP tool servers (Phase 58+ arc), fan-out (Phase 57).

</domain>

<decisions>
## Implementation Decisions

### Vendor semantics & config surface
- **D-01: Vendor = LLM provider entity ONLY** (anthropic, openai, amazon, google, xai, …). **LangGraph is a framework, not a vendor** — it must never occupy the Vendor field. The three inline `Vendor: "langgraph"` sites carry wrong data today; their real vendor is Anthropic (whose model the verifier calls through credproxy). Everything keyed on `"langgraph"`-as-vendor (`SelfInstruments` in `pkg/dispatch/vendor_capabilities.go`, image-side envelope sentinel checks) is keyed on what is actually a *framework/runtime* property and must be re-keyed (see D-03).
- **D-02: Vendor gets the full three-tier mirror of Model:** `Levels.<level>.Vendor` (new `LevelConfig` field) → `Spec.Subagent.Vendor` (new `SubagentConfig` field) → chart per-level/default vendor. Compiled fallback `"anthropic"` so existing Projects resolve byte-identically.
- **D-03: NO new Runtime/Framework field — the image IS the framework choice.** The existing, already-live image chain (`Levels.<level>.Image` → `Spec.Subagent.Image` → chart default, `resolveImage` at `dispatch_helpers.go:681`) is the framework selector. Note: the `LevelConfig.Image` doc comment claiming "schema-present-but-not-enforced" is stale — v1.0.1 Phase 13 activated it; fix the comment. Mechanisms that need framework-ness (`SelfInstruments`, sentinel checks) derive it from the resolved image, staying default-safe: an unknown image fails toward visibility (synthesize), never silence.
- **D-04: One generic LangGraph image, vendor/model as init arguments.** Target end-state: a single LangGraph image regardless of LLM provider — vendor + model are arguments the image receives to initialize its chat model (the `init_chat_model` posture as architecture, even though multi-provider dispatch itself is Phase 65). No per-vendor image variants, no vendor→image map. Image stays configurable so users can build custom images against the envelope contract.

### Unsupported-vendor fail-fast
- **D-05: Validation at every tier that sees the value:**
  - CRD admission: CEL enum of recognized provider entities on the Vendor fields (typos rejected at `kubectl apply`).
  - Manager startup: exits on an unrecognized vendor in chart-supplied defaults (Phase-53 fail-closed config-parsing precedent).
  - Resolution time: a compiled **enabled-vendor registry** gates dispatch — **anthropic-only until Phase 65's conformance suite (PROV-03) enables openai**. Recognized ≠ enabled.
- **D-06: Recognized-but-not-enabled vendor at resolution → benign park + explicit condition.** No Job dispatches; the dispatching CR gets a loud config-error condition (reason `UnsupportedVendor`) + event, and re-resolves when the Project is edited. Operator-recoverable without resume machinery; never silent, never sticky-Failed.

### Verifier-tier routing
- **D-07: The three inline sites route through generalized resolution carrying the real provider entity.** The verify tier keeps its own model chain (`resolveVerifierModel` / `TIDE_VERIFIER_MODEL`) as today.
- **D-08: The verify tier gets its OWN vendor knob** (chart verify block alongside `TIDE_VERIFIER_MODEL` → e.g. `TIDE_VERIFIER_VENDOR`; optionally per-level in `spec.verification`) — verification can deliberately run on a different provider than authoring. This extends the evaluator-independence doctrine with cross-provider diversity as a first-class lever. Precedence details (authored per-level → chart verify default → fallback) are planner's discretion, mirroring `resolveVerifierModel`'s shape.
- **D-09: Image end-state direction (binding on Phase 58, shapes Phase 54): one generic LangGraph image serving both roles, role as config** — the Anthropic Managed Agents pattern (one sandbox image; role/privilege expressed declaratively via envelope `Role`, tool enablement, ReadOnly mounts, credential omission, egress policy — least privilege enforced by pod/config layers TIDE already has). Phase 58 supersedes the separate verifier image. Phase 54 therefore builds OBS-05 instrumentation as a **shared module** (package/layer) the unified image inherits — nothing image-specific that dies at unification. MIG-01's "verifier pin set reused" wording is superseded by this direction.

### Native-span content posture + export wiring (OBS-05)
- **D-10: Full redaction/size-guard parity on native spans.** The OpenInference LangChain instrumentation emits full LLM message arrays by default, bypassing the reporter-path guards. The image gets a span processor applying **redact-before-truncate chokepoint semantics + the D-O5 size caps** (32 KiB/message head+tail elision, joint span budget, batch-size cap) before export — a Go↔Python mirror with a **shared golden fixture**, the exact house pattern `verdict.py` and `RunEvidence` already follow. Message arrays stay queryable in Phoenix with the same leak guarantees as reporter-synthesized spans.
- **D-11: Export wiring mirrors the reporter-Job pattern** (`reporter_jobspec.go`): manager forwards `OTEL_EXPORTER_OTLP_ENDPOINT` + headers-secret ref + BSP batch cap onto verifier Job env; unset endpoint = tracing-dark no-op (otelinit precedent). Pins are patch-exact per `make verify-langgraph-pins`.

### Claude's Discretion
- Exact CEL enum membership (recognized entity list — seed from `ProviderSpec.Vendor` docs + user's entity list: anthropic, openai, amazon, google, xai; enum should be broad enough that Phase 65 enabling openai needs no schema bump).
- Where the enabled-vendor registry lives (`pkg/dispatch` vs `internal/controller`) and the image→framework derivation mechanism (D-03), as long as default-safe.
- Verify-tier vendor precedence chain details (D-08) and whether the verify vendor knob gets a CRD field this phase or chart-only.
- Double-emission guard reuse (ADAPT-01 stub-runtime contract test, Phase 45) and the shared-instrumentation module layout.
- SC3's live proof is roadmap-locked: a live billable LangGraph dispatch on kind with Phoenix, spans visible + correctly parented ("wired but never ran the shipped path" is this project's recurring defect class — the proof attaches to the verification record).

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` — Phase 54 goal + success criteria (SC2 fail-fast wording; SC3 live-Phoenix proof).
- `.planning/REQUIREMENTS.md` — MIG-03, OBS-05 (and PROV-03's "conformance before selectable anywhere" constraint that shapes the enabled-registry).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (SelfInstruments zero-spans gap; never-retrofit-rails; live-proof rule).
- `notes/langgraph-successor-runtime-strategy.md` — the migration-ladder framing Phase 54 founds.
- `notes/five-loop-model.md` — loop vocabulary referenced by later phases.

### Code touchpoints (MIG-03)
- `internal/controller/dispatch_helpers.go` — `ResolveProvider` (:337, the anthropic hardcode), `levelOverrideKey` (:306), `resolveImage` (:681), `resolveVerifierModel` (:491), `VerifyDefaults` (:180).
- `internal/controller/task_controller.go:2401`, `internal/controller/plan_controller.go:1271`, `internal/controller/level_verify.go:410` — the three inline `Vendor: "langgraph"` sites.
- `api/v1alpha3/project_types.go` — `SubagentConfig`/`LevelOverrides`/`LevelConfig` (:180–239; stale Image comment to fix).
- `pkg/dispatch/provider.go` — `ProviderSpec.Vendor` canonical-values doc (needs the langgraph-is-not-a-vendor correction).
- `pkg/dispatch/vendor_capabilities.go` — `SelfInstruments` (re-key off image/framework, D-03).
- `charts/tide/values.yaml` — subagent defaults/levels block (~:233–260), `tideLanggraphVerifier` image block (~:221).

### Code touchpoints (OBS-05)
- `cmd/tide-langgraph-verifier/requirements.in` — pinned deps; the comment documenting the deferred instrumentation (Pitfall E) that Phase 54 now closes.
- `cmd/tide-langgraph-verifier/verifier/` — agent.py/envelope.py/verdict.py (verdict.py is the Go↔Python golden-fixture precedent D-10 follows).
- `internal/controller/reporter_jobspec.go` — the OTLP endpoint/headers/BSP-cap forwarding pattern D-11 mirrors (:364–380).
- `internal/dispatch/podjob/jobspec.go` — subagent Job env construction; TRACEPARENT stamp (:534–543); verifier RO-mount variant (:460–570).
- `internal/otelinit/doc.go` — env-var contract incl. tracing-dark no-op.
- `internal/reporter/tracesynth.go` — the synthesis path SelfInstruments skips; redactTruncate chokepoint semantics to mirror in Python.

### External prior art (user-directed)
- Anthropic Managed Agents docs (`https://platform.claude.com/docs/en/managed-agents/*` — overview, environments, vaults, sessions) — the agent/environment/session/vault separation, one-sandbox-image role-as-config pattern (D-09), declarative networking + package-manager policy (deferred idea), egress credential substitution (validates credproxy design).
- `https://github.com/modelcontextprotocol/servers` — reference MCP servers to evaluate for default tool-call efficiency (deferred to the Phase 58+ arc).

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `ResolveProvider`/`resolveImage`/`resolveVerifierModel` precedence-chain shapes — the vendor axis copies these exactly (nil-safe, pure, chart-tier via env).
- Reporter-Job OTLP wiring (`reporter_jobspec.go`) — endpoint, headers secretKeyRef, `OTEL_BSP_MAX_EXPORT_BATCH_SIZE=6`; proven cross-namespace export path.
- `verdict.py`/`RunEvidence` Go↔Python shared-golden-fixture pattern — reuse for the redaction/size-guard parity processor.
- Phase 45 ADAPT-01 stub-runtime contract test — extend/reuse to prove no double-emission once native spans are real.
- Phase 53 fail-closed config parsing (manager exits on malformed defaults JSON) — the D-05 chart-tier precedent.

### Established Patterns
- TRACEPARENT already stamped on every subagent Job (`jobspec.go:540`, Phase 43 PROP-01) — the Python side only needs to consume the standard env var.
- `make verify-langgraph-pins` rejects unpinned specifiers — new OTel/OpenInference deps must be patch-exact pins.
- Empty image/model = "caller surfaces config error / benign park" (verifier empty-image skip) — D-06 follows this shape with an explicit condition.
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind pin tests) must be wired into this phase's verification, not left for release pre-flight (v1.0.8/v1.0.9 lesson).

### Integration Points
- CRD schema change (Vendor fields) → `make manifests` zero-diff discipline, CEL validation, conversion untouched (v1alpha3 sole version; additive optional fields, no version bump).
- Chart: `subagent.defaults`/`subagent.levels.<level>` gain `vendor`; verify block gains verifier vendor; manager Deployment env plumbs new `TIDE_DEFAULT_VENDOR_*`/`TIDE_VERIFIER_VENDOR` vars → `cmd/manager/env.go` → `ProviderDefaults`/`VerifyDefaults`.
- Dockerfile for `tide-langgraph-verifier` + requirements.in/txt regeneration (uv pip compile) for the instrumentation deps.

</code_context>

<specifics>
## Specific Ideas

- "There should only be one generic image and vendor/model are passed as arguments for LangGraph to initialize/setup" — the architecture statement behind D-04/D-09.
- "Vendors are entities like Anthropic, OpenAI, Amazon, Google, X, etc. LangGraph is a framework, not a pseudo-vendor" — the semantic correction behind D-01.
- The user directed review of Anthropic Managed Agents (vaults/environments/agents/sessions) as design prior art — its declarative environment config (which package managers to enable, what network access) is "enterprise and production critical"; adopted as the D-09 direction plus a named deferred idea.

</specifics>

<deferred>
## Deferred Ideas

- **Custom-image contract documentation** — what a custom subagent image must read/write (envelope in/out, mounts, env vars). "Eventually"; pairs with the existing "documented container image contract" constraint.
- **CMA-style declarative environment config** (Phase 58 arc) — per-dispatch-class egress policy + package-manager enablement (deny-by-default `allowed_hosts`, `allow_package_managers`) as chart/CRD config, likely via K8s NetworkPolicy. User: enterprise/production-critical for the prompt-injection-exposed write-capable image.
- **Default MCP servers for tool calls** (Phase 58+ arc) — seriously evaluate running reference MCP servers (`https://github.com/modelcontextprotocol/servers`) by default in the authoring image for token efficiency + execution efficacy; configurable for custom servers the way Managed Agents declares `mcp_servers` (declaration on config, creds via vault/credproxy analog, per-tool enablement).

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` — explicitly deferred in REQUIREMENTS.md Future Requirements (no v1.0.10 requirement touches it).
- `2026-07-03-signed-commits-verified-badge.md` — GPG scope (SIGN-02/03/04), explicitly deferred in REQUIREMENTS.md Future Requirements.

</deferred>

---

*Phase: 54-Runtime Selection Foundation + Observability Gap Closure*
*Context gathered: 2026-07-21*
