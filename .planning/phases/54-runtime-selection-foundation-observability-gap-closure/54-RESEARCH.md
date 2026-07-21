# Phase 54: Runtime Selection Foundation + Observability Gap Closure - Research

**Researched:** 2026-07-21
**Domain:** K8s controller config-resolution chains (Go) + OpenTelemetry/OpenInference instrumentation (Python, LangGraph verifier image)
**Confidence:** HIGH (Go-side — every touchpoint read and confirmed in this session) / MEDIUM-HIGH (Python-side — package versions/APIs verified via Context7 + PyPI + slopcheck; exact redaction-processor shape is a documented pattern, not yet proven against this codebase's runtime)

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**Vendor semantics & config surface**
- **D-01: Vendor = LLM provider entity ONLY** (anthropic, openai, amazon, google, xai, …). **LangGraph is a framework, not a vendor** — it must never occupy the Vendor field. The three inline `Vendor: "langgraph"` sites carry wrong data today; their real vendor is Anthropic (whose model the verifier calls through credproxy). Everything keyed on `"langgraph"`-as-vendor (`SelfInstruments` in `pkg/dispatch/vendor_capabilities.go`, image-side envelope sentinel checks) is keyed on what is actually a *framework/runtime* property and must be re-keyed (see D-03).
- **D-02: Vendor gets the full three-tier mirror of Model:** `Levels.<level>.Vendor` (new `LevelConfig` field) → `Spec.Subagent.Vendor` (new `SubagentConfig` field) → chart per-level/default vendor. Compiled fallback `"anthropic"` so existing Projects resolve byte-identically.
- **D-03: NO new Runtime/Framework field — the image IS the framework choice.** The existing, already-live image chain (`Levels.<level>.Image` → `Spec.Subagent.Image` → chart default, `resolveImage` at `dispatch_helpers.go:681`) is the framework selector. Note: the `LevelConfig.Image` doc comment claiming "schema-present-but-not-enforced" is stale — v1.0.1 Phase 13 activated it; fix the comment. Mechanisms that need framework-ness (`SelfInstruments`, sentinel checks) derive it from the resolved image, staying default-safe: an unknown image fails toward visibility (synthesize), never silence.
- **D-04: One generic LangGraph image, vendor/model as init arguments.** Target end-state: a single LangGraph image regardless of LLM provider — vendor + model are arguments the image receives to initialize its chat model (the `init_chat_model` posture as architecture, even though multi-provider dispatch itself is Phase 65). No per-vendor image variants, no vendor→image map. Image stays configurable so users can build custom images against the envelope contract.

**Unsupported-vendor fail-fast**
- **D-05: Validation at every tier that sees the value:**
  - CRD admission: CEL enum of recognized provider entities on the Vendor fields (typos rejected at `kubectl apply`).
  - Manager startup: exits on an unrecognized vendor in chart-supplied defaults (Phase-53 fail-closed config-parsing precedent).
  - Resolution time: a compiled **enabled-vendor registry** gates dispatch — **anthropic-only until Phase 65's conformance suite (PROV-03) enables openai**. Recognized ≠ enabled.
- **D-06: Recognized-but-not-enabled vendor at resolution → benign park + explicit condition.** No Job dispatches; the dispatching CR gets a loud config-error condition (reason `UnsupportedVendor`) + event, and re-resolves when the Project is edited. Operator-recoverable without resume machinery; never silent, never sticky-Failed.

**Verifier-tier routing**
- **D-07: The three inline sites route through generalized resolution carrying the real provider entity.** The verify tier keeps its own model chain (`resolveVerifierModel` / `TIDE_VERIFIER_MODEL`) as today.
- **D-08: The verify tier gets its OWN vendor knob** (chart verify block alongside `TIDE_VERIFIER_MODEL` → e.g. `TIDE_VERIFIER_VENDOR`; optionally per-level in `spec.verification`) — verification can deliberately run on a different provider than authoring. This extends the evaluator-independence doctrine with cross-provider diversity as a first-class lever. Precedence details (authored per-level → chart verify default → fallback) are planner's discretion, mirroring `resolveVerifierModel`'s shape.
- **D-09: Image end-state direction (binding on Phase 58, shapes Phase 54): one generic LangGraph image serving both roles, role as config** — the Anthropic Managed Agents pattern (one sandbox image; role/privilege expressed declaratively via envelope `Role`, tool enablement, ReadOnly mounts, credential omission, egress policy — least privilege enforced by pod/config layers TIDE already has). Phase 58 supersedes the separate verifier image. Phase 54 therefore builds OBS-05 instrumentation as a **shared module** (package/layer) the unified image inherits — nothing image-specific that dies at unification. MIG-01's "verifier pin set reused" wording is superseded by this direction.

**Native-span content posture + export wiring (OBS-05)**
- **D-10: Full redaction/size-guard parity on native spans.** The OpenInference LangChain instrumentation emits full LLM message arrays by default, bypassing the reporter-path guards. The image gets a span processor applying **redact-before-truncate chokepoint semantics + the D-O5 size caps** (32 KiB/message head+tail elision, joint span budget, batch-size cap) before export — a Go↔Python mirror with a **shared golden fixture**, the exact house pattern `verdict.py` and `RunEvidence` already follow. Message arrays stay queryable in Phoenix with the same leak guarantees as reporter-synthesized spans.
- **D-11: Export wiring mirrors the reporter-Job pattern** (`reporter_jobspec.go`): manager forwards `OTEL_EXPORTER_OTLP_ENDPOINT` + headers-secret ref + BSP batch cap onto verifier Job env; unset endpoint = tracing-dark no-op (otelinit precedent). Pins are patch-exact per `make verify-langgraph-pins`.

### Claude's Discretion
- Exact CEL enum membership (recognized entity list — seed from `ProviderSpec.Vendor` docs + user's entity list: anthropic, openai, amazon, google, xai; enum should be broad enough that Phase 65 enabling openai needs no schema bump).
- Where the enabled-vendor registry lives (`pkg/dispatch` vs `internal/controller`) and the image→framework derivation mechanism (D-03), as long as default-safe.
- Verify-tier vendor precedence chain details (D-08) and whether the verify vendor knob gets a CRD field this phase or chart-only.
- Double-emission guard reuse (ADAPT-01 stub-runtime contract test, Phase 45) and the shared-instrumentation module layout.
- SC3's live proof is roadmap-locked: a live billable LangGraph dispatch on kind with Phoenix, spans visible + correctly parented ("wired but never ran the shipped path" is this project's recurring defect class — the proof attaches to the verification record).

### Deferred Ideas (OUT OF SCOPE)
- **Custom-image contract documentation** — what a custom subagent image must read/write (envelope in/out, mounts, env vars). "Eventually"; pairs with the existing "documented container image contract" constraint.
- **CMA-style declarative environment config** (Phase 58 arc) — per-dispatch-class egress policy + package-manager enablement (deny-by-default `allowed_hosts`, `allow_package_managers`) as chart/CRD config, likely via K8s NetworkPolicy. User: enterprise/production-critical for the prompt-injection-exposed write-capable image.
- **Default MCP servers for tool calls** (Phase 58+ arc) — evaluate running reference MCP servers by default in the authoring image for token efficiency; configurable for custom servers.
- Not in scope for Phase 54 at all (per phase boundary): the write-capable authoring image (Phase 58), multi-provider dispatch/credproxy provider-awareness (Phase 65), MCP tool servers (Phase 58+ arc), fan-out (Phase 57).
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| MIG-03 | Per-rung runtime selection resolves through the existing config chain — `ResolveProvider` generalizes past hardcoded `"anthropic"` so `LevelConfig`/chart defaults can select vendor per level, replacing the three hand-rolled inline `Vendor: "langgraph"` sites | §Standard Stack (Go), §Architecture Patterns Pattern 1-3, §Code Examples, §Common Pitfalls 1-4, all Go code touchpoints confirmed by direct read this session |
| OBS-05 | The shipped `SelfInstruments("langgraph")` zero-spans gap is closed — OpenInference LangChain instrumentation + OTLP exporter added to both LangGraph images, spans verified live parenting correctly under the W3C traceparent contract | §Standard Stack (Python), §Architecture Patterns Pattern 4-6, §Code Examples, §Common Pitfalls 5-9, §Validation Architecture, live-proof recipe under §Architecture Patterns |

</phase_requirements>

## Summary

Phase 54 is two closures on the dispatch seam, both confirmed to be pure extensions of precedence-chain patterns TIDE already runs in production five times over (`ResolveProvider`, `resolveImage`, `resolveVerifierModel`, `resolveAgentIdentity`, `ResolveLoopPolicy`). MIG-03 adds a sixth: a `Vendor` axis that mirrors `resolveImage`'s exact three-tier shape (`Levels.<level>.Vendor` → `Spec.Subagent.Vendor` → chart env → compiled `"anthropic"` fallback), replacing one hardcoded literal in `ResolveProvider` and three hand-rolled inline `Vendor: "langgraph"` sites. The harder part is not the resolver — it is the fallout of D-01's semantic correction ("langgraph is a framework, not a vendor"): `pkg/dispatch.SelfInstruments`, its pinned test (`TestSelfInstruments_LangGraphTrue`), and the Python image's own `SUPPORTED_VENDOR = "langgraph"` fail-fast sentinel all currently key on the wrong thing and must be re-keyed off the resolved **image** (D-03), not vendor. This touches ~15 Python test fixtures that hardcode `"vendor": "langgraph"` and one Go test file.

OBS-05 closes a genuine zero-spans gap: `SelfInstruments("langgraph")` already returns `true`, so the reporter already skips synthesizing spans for LangGraph dispatches — but nothing has ever emitted the spans it is skipping in favor of. This session confirmed the fix is additive, not architectural: `openinference-instrumentation-langchain` (verified current: 0.1.67, requires langchain-core>=0.3.9 — compatible with the pinned langchain-core==1.4.9) auto-instruments the already-pinned `create_agent`/`ChatAnthropic` call in `agent.py`/`__main__.py` via LangChain's callback manager, with zero changes to the agent-building code itself. The two build items are (1) registering the instrumentor + an OTLP gRPC exporter at process start, extracting the already-stamped `TRACEPARENT` env var (Phase 43 PROP-01) via `TraceContextTextMapPropagator` so native spans parent correctly, and (2) a redact-before-truncate `SpanProcessor`/exporter-wrapper mirroring `internal/reporter/tracesynth.go`'s exact `redactTruncate` chokepoint (redact.String FIRST, truncate SECOND — D-09 locked ordering) plus its three size constants (32 KiB/message, 512 KiB/span, batch cap 6), proven against a **new** shared golden fixture in `pkg/dispatch/testdata/` (the `gate_decision_golden.json`/`envelope_out_golden.json` precedent). Export wiring (`OTEL_EXPORTER_OTLP_ENDPOINT`/headers-secret/`OTEL_BSP_MAX_EXPORT_BATCH_SIZE`) does not exist on the subagent Job path today — `podjob.BuildOptions` has zero OTLP fields — so this phase adds them there, mirroring `reporter_jobspec.go`'s existing pattern exactly (D-11).

**Primary recommendation:** Add the Vendor axis as a literal structural copy of `resolveImage` (not `ResolveProvider`, which conflates model+vendor+params into one struct return — Vendor should resolve with its own small helper, `resolveVendor`, called from inside `ResolveProvider`). Re-key `SelfInstruments` to take the resolved image string, not vendor, and update its one call site pattern (6 call sites today all read `ResolveProvider(...).Vendor` — after MIG-03 they must read `resolveImage(...)` instead, or `ResolveProvider` must independently return the image it resolved so callers don't need a second precedence walk). For OBS-05, build the instrumentation as a new module (`verifier/tracing.py`) explicitly added to the Dockerfile's per-file COPY list, register `LangChainInstrumentor` once at process start in `__main__.py`, wrap `OTLPSpanExporter` (not `SpanProcessor.on_end`) for the redaction last-mile per OpenInference's own documented pattern, and prove SC3 with a live kind + Phoenix run using the exact recipe Phase 47/51 already used and captured evidence for.

## Architectural Responsibility Map

> TIDE is a K8s operator, not a web app — the standard Browser/SSR/API/CDN/DB tiers don't map 1:1. This table uses the closest structural analogs: **Control Plane** (the manager's reconcile-loop process, equivalent to "API/Backend"), **Dispatched Pod** (the ephemeral subagent/verifier Job container, equivalent to a "Compute/Worker" tier), **etcd/CRD Status** (equivalent to "Database/Storage"), and **External Service** (Phoenix/OTel collector, outside the cluster's control-plane trust boundary).

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Vendor precedence resolution (`ResolveProvider`/new `resolveVendor`) | Control Plane (manager reconciler, pure Go function) | etcd/CRD Status (reads `Project.Spec.Subagent`) | Resolution is in-process logic in the reconcile loop; the CRD spec it reads is the persisted source of truth |
| CRD schema validation (CEL enum on Vendor fields) | Control Plane (K8s API server admission, NOT the manager) | — | CEL runs at `kubectl apply` time inside the apiserver, before the manager's controller ever observes the object — a distinct process/trust boundary from the reconciler |
| Enabled-vendor registry (recognized vs. enabled) | Control Plane (manager, compiled-in Go map/slice) | — | Pure in-process gate; anthropic-only until Phase 65, no external call |
| Benign-park config-error condition (`UnsupportedVendor`) | Control Plane (reconciler writes `Status().Patch`) | etcd/CRD Status (condition persisted) | Same shape as `checkBudgetBlocked`/`setBudgetBlockedIfNeeded` — a bidirectional condition set/cleared by the reconciler, persisted to the CRD's own status |
| Native OpenInference span emission (LangChain instrumentor) | Dispatched Pod (verifier Job, in-process during `create_agent`/`ChatAnthropic` calls) | External Service (Phoenix/OTel collector, receives exported spans) | Instrumentation runs entirely inside the ephemeral pod; only the exported OTLP bytes leave the pod |
| Redact-before-truncate `SpanProcessor`/exporter wrapper | Dispatched Pod (last-mile, pre-export) | External Service (Phoenix — never sees unredacted content) | This is the trust-boundary gate: everything before it is in-pod and disposable, everything after is durable and cross-namespace-visible in Phoenix |
| OTLP endpoint/headers-secret Job-env wiring | Control Plane (dispatch-time, `podjob.BuildOptions`) | etcd/CRD Status (K8s Secret holding headers) | Controller reads chart/manager env + a Secret ref and stamps both onto the Job spec before pod creation — same pattern `reporter_jobspec.go` already implements for the reporter Job |

## Project Constraints (from CLAUDE.md)

- **GSD Workflow Enforcement**: all file-changing work routes through `/gsd:execute-phase` (or `/gsd:quick`/`/gsd:debug`) — no direct edits outside the workflow.
- **Stack pins (binding, do not deviate without a phase amendment)**: Go 1.26, controller-runtime v0.24.x, kubebuilder v4.14.0, K8s ≥1.33, Anthropic Go SDK v1.42.x, Helm 3, Ginkgo v2.28+Gomega, envtest, kind v0.31, otel v1.43 (Go trace API — the Python image has its own independent OTel version train; do not conflate).
- **CEL CRD validation** (`x-kubernetes-validations`/`+kubebuilder:validation:Enum`), never admission webhooks — this is the mandated mechanism for the Vendor enum (D-05).
- **Never hardcode secrets** — the OTLP headers-secret wiring (D-11) must use a `secretKeyRef`, exactly mirroring `reporter_jobspec.go`'s `Optional: true` pattern (a missing per-namespace mirror degrades to unauthenticated export, never blocks dispatch).
- **Don't hard-code one LLM provider** in the controller — MIG-03 is directly this constraint's enforcement: `ResolveProvider`'s `Vendor: "anthropic"` hardcode is exactly the violation this phase fixes.
- **OpenInference attribute names on OTel spans**, not OTel GenAI semconv — the Python instrumentation package (`openinference-instrumentation-langchain`) already emits OpenInference-shaped attributes (`llm.input_messages.*`) natively; no manual attribute mapping needed.
- **Vocabulary conventions**: "LangGraph" is a framework name throughout code/docs, never referred to as a "vendor" post-D-01 — this is a documentation/comment correction obligation across every touched file (`pkg/dispatch/provider.go`'s doc comment, `SelfInstruments`'s doc comment, `__main__.py`'s `SUPPORTED_VENDOR` comment).
- **golangci-lint (gosec, errcheck, staticcheck on)** — new Go code (resolveVendor, condition helpers) must pass; `make manifests`/`make generate` zero-diff discipline applies to the new CRD fields (commit the regenerated `zz_generated.deepcopy.go` and CRD YAML in the same commit as the type change).
- **ci.yaml-only gates carried lesson (STATE.md)**: `make lint`, `verify-dashboard-freshness`, kind image-pin tests must be wired into THIS phase's verification, not deferred to release pre-flight — no dashboard changes this phase, but `make lint` and `make verify-langgraph-pins` are directly relevant to the new Python deps and must run in-phase.

## Standard Stack

### Core (Go — no new third-party packages)

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| *(none new)* | — | MIG-03 extends existing types (`api/v1alpha3`, `pkg/dispatch`, `internal/controller`, `internal/dispatch/podjob`) with new struct fields and one new resolver function | The vendor axis is additive schema + a pure-Go precedence-walk function — no new dependency surface, matching every prior resolver (`resolveImage`, `resolveVerifierModel`) |

### Core (Python — `cmd/tide-langgraph-verifier`)

| Library | Version | Purpose | Why Standard |
|---------|---------|---------|--------------|
| `openinference-instrumentation-langchain` | 0.1.67 [VERIFIED: PyPI + Context7 `/arize-ai/openinference`, slopcheck OK] | Auto-instruments LangChain/LangGraph calls with OpenInference-shaped spans via the LangChain callback-manager hook | The house-standard package the project already names in 3 places (`SelfInstruments` doc comment, `requirements.in` comment, CONTEXT.md D-10) — Arize's own OpenInference project, the same convention TIDE's Go-side reporter already targets |
| `opentelemetry-sdk` | 1.44.0 [VERIFIED: PyPI registry, slopcheck OK] | TracerProvider, BatchSpanProcessor, span export machinery | Standard Python OTel SDK; required by the instrumentor's own `requires_dist` |
| `opentelemetry-api` | 1.44.0 [VERIFIED: PyPI registry, slopcheck OK] | `TraceContextTextMapPropagator`, `context.attach`, `trace` API surface used to extract/seed the `TRACEPARENT` parent context | Needed to consume the already-stamped `TRACEPARENT` env var (Phase 43 PROP-01) — the standard OTel propagation API |
| `opentelemetry-exporter-otlp-proto-grpc` | 1.44.0 [VERIFIED: PyPI registry, slopcheck OK] | OTLP gRPC span exporter, matching Go's `otlptracegrpc` choice | The manager's own `internal/otelinit` constructs a gRPC exporter (`otlptracegrpc.New` + `WithInsecure`) against the SAME `OTEL_EXPORTER_OTLP_ENDPOINT` value (`host:port`, no scheme — e.g. `otel-collector:4317`); using the HTTP-proto variant would target the wrong port/path against the same collector |

### Supporting (Python — transitive, pulled in by `uv pip compile`, no direct `requirements.in` line needed)

| Library | Version | Purpose | When to Use |
|---------|---------|---------|-------------|
| `openinference-instrumentation` | 0.1.54 [VERIFIED: PyPI, slopcheck OK] | Base instrumentation utilities the LangChain instrumentor depends on | Pulled in transitively; do not hand-pin unless `make verify-langgraph-pins` requires a direct line for a symbol the new code imports directly |
| `openinference-semantic-conventions` | 0.1.30 [VERIFIED: PyPI, slopcheck OK] | OpenInference attribute-key constants (`llm.input_messages`, etc.) | Same — transitive; only add a direct `requirements.in` line if the redaction module imports its constants directly (recommended, to avoid hardcoding attribute-key strings — see Don't Hand-Roll) |
| `opentelemetry-instrumentation` | 0.65b0 [VERIFIED: PyPI, slopcheck OK] | Base instrumentor ABC | Transitive |
| `opentelemetry-semantic-conventions` | 0.65b0 [VERIFIED: PyPI, slopcheck OK] | OTel semconv constants | Transitive |
| `wrapt`, `grpcio`, `googleapis-common-protos`, `opentelemetry-proto`, `opentelemetry-exporter-otlp-proto-common` | latest compatible | gRPC/protobuf plumbing for the OTLP exporter | Transitive; `uv pip compile --generate-hashes` resolves and hash-pins these automatically into `requirements.txt` — do not hand-enumerate in `requirements.in` |

### Alternatives Considered

| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| `openinference-instrumentation-langchain` (callback-manager auto-instrumentation) | Hand-emit OpenInference spans manually around `agent.invoke()` | Rejected: reinvents exactly what the instrumentor already does correctly (per-node/per-tool-call span granularity, correct OpenInference attribute keys), and drifts from the attribute-key contract every time LangChain's internal call shape changes |
| `opentelemetry-exporter-otlp-proto-grpc` | `opentelemetry-exporter-otlp-proto-http` | Rejected: the manager's collector endpoint is gRPC-shaped (`host:port`, port 4317, no `/v1/traces` path) — the Go side never emits an HTTP-proto endpoint, so HTTP-proto would require a second endpoint convention just for this one image |
| Custom `SpanProcessor.on_end` mutation for redaction | Custom `Exporter.export()` wrapper | Recommended in this research is the exporter-wrapper (see Pitfall 6) — OpenInference's own JS package (`openinference-genai`) documents this exact "last-mile" pattern explicitly because `ReadableSpan` mutation via `on_end` is not guaranteed-safe across SDK versions |

**Installation:**
```bash
cd cmd/tide-langgraph-verifier
# Add direct deps to requirements.in (patch-exact only — make verify-langgraph-pins enforces this):
#   openinference-instrumentation-langchain==0.1.67
#   opentelemetry-sdk==1.44.0
#   opentelemetry-api==1.44.0
#   opentelemetry-exporter-otlp-proto-grpc==1.44.0
# Then regenerate the hash-locked lockfile exactly as requirements.txt's own header documents:
uv pip compile requirements.in --generate-hashes --python-platform linux --python-version 3.13 --output-file requirements.txt
```

**Version verification:** All four direct-add versions above were re-verified live against PyPI's JSON API and `pip index versions` in this research session (2026-07-21) — zero drift at time of writing. `openinference-instrumentation-langchain==0.1.67` declares `requires_python "<3.15,>=3.10"` (compatible with the pinned `python:3.13-slim-bookworm` base) and `langchain-core>=0.3.9` (compatible with the pinned `langchain-core==1.4.9` — no upper-bound conflict found in its `requires_dist`). Re-verify at actual implementation time per the existing `requirements.in` header's own discipline ("1.x moves ~weekly").

## Package Legitimacy Audit

| Package | Registry | Source Repo | slopcheck | Disposition |
|---------|----------|-------------|-----------|-------------|
| `openinference-instrumentation-langchain` | PyPI | github.com/Arize-ai/openinference | OK (1 info-only flag: none — clean) | Approved |
| `opentelemetry-sdk` | PyPI | github.com/open-telemetry/opentelemetry-python | OK (info: "-sdk suffix looks like LLM bait but package is established") | Approved |
| `opentelemetry-api` | PyPI | github.com/open-telemetry/opentelemetry-python | OK (info: "-api suffix looks like LLM bait but package is established") | Approved |
| `opentelemetry-exporter-otlp-proto-grpc` | PyPI | github.com/open-telemetry/opentelemetry-python | OK | Approved |
| `openinference-instrumentation` | PyPI | github.com/Arize-ai/openinference | OK | Approved (transitive) |
| `openinference-semantic-conventions` | PyPI | github.com/Arize-ai/openinference | OK | Approved (transitive) |
| `opentelemetry-instrumentation` | PyPI | github.com/open-telemetry/opentelemetry-python-contrib | OK | Approved (transitive) |
| `opentelemetry-semantic-conventions` | PyPI | github.com/open-telemetry/opentelemetry-python | OK | Approved (transitive) |
| `opentelemetry-exporter-otlp-proto-common` | PyPI | github.com/open-telemetry/opentelemetry-python | OK | Approved (transitive) |
| `opentelemetry-proto` | PyPI | github.com/open-telemetry/opentelemetry-python | OK | Approved (transitive) |
| `wrapt` | PyPI | github.com/GrahamDumpleton/wrapt | OK | Approved (transitive) |

`slopcheck` ran successfully this session (`pip install slopcheck` succeeded, `slopcheck scan requirements.txt --json` executed against all 11 candidate packages). **Packages removed due to `[SLOP]` verdict:** none. **Packages flagged `[SUS]`:** none — all 11 candidates returned `OK`, with only two benign `info`-severity naming-pattern flags (both explicitly noted by slopcheck itself as "established" packages, not risk signals). No `postinstall`-equivalent risk applies (pure Python wheels, no npm-style install scripts in this ecosystem). Per the package-name-provenance rule: these names were independently corroborated by (a) Context7's `/arize-ai/openinference` official docs returning live code snippets using the exact import paths, (b) PyPI's registry JSON metadata, and (c) this codebase's own pre-existing doc comments (`SelfInstruments`, `requirements.in`) already naming `openinference-instrumentation-langchain` as the intended package before this research began — meeting the `[VERIFIED]` bar (official-source discovery + slopcheck pass), not merely `[ASSUMED]`.

## Architecture Patterns

### System Architecture Diagram

```
                    kubectl apply (Project CR, Vendor field)
                              │
                              ▼
                  ┌─────────────────────────┐
                  │  K8s API Server          │  CEL enum admission (D-05 tier 1)
                  │  (CRD validation)        │  — rejects unrecognized vendor strings
                  └───────────┬──────────────┘  at write time, before etcd persists it
                              │ accepted
                              ▼
                  ┌─────────────────────────┐
                  │  Manager (Control Plane) │  cmd/manager/main.go startup:
                  │  reconcile loop          │  fail-closed parse of chart-supplied
                  │                          │  TIDE_DEFAULT_VENDOR_* / TIDE_VERIFIER_VENDOR
                  │  ┌────────────────────┐  │  (D-05 tier 2)
                  │  │ ResolveProvider /   │  │
                  │  │ resolveVendor       │──┼──► enabled-vendor registry gate (D-05 tier 3)
                  │  │ (per-level 3-tier   │  │      recognized-but-disabled → benign park +
                  │  │  precedence walk)   │  │      UnsupportedVendor condition (D-06)
                  │  └──────────┬──────────┘  │
                  │             │ resolved     │
                  │             ▼ ProviderSpec │
                  │  ┌────────────────────┐   │
                  │  │ podjob.BuildJobSpec │──┼──► stamps TRACEPARENT (existing, PROP-01)
                  │  │ (+ new: OTLP env    │   │    + OTEL_EXPORTER_OTLP_ENDPOINT/HEADERS/
                  │  │  wiring, D-11)      │   │    BSP_MAX_EXPORT_BATCH_SIZE (new, D-11)
                  │  └──────────┬──────────┘   │
                  └─────────────┼───────────────┘
                                │ creates Job
                                ▼
                  ┌──────────────────────────────┐
                  │  Dispatched Pod (verifier Job) │
                  │  python -m verifier            │
                  │  ┌──────────────────────────┐ │
                  │  │ __main__.py:                │
                  │  │  1. extract TRACEPARENT via │ │
                  │  │     TraceContextTextMapPropagator
                  │  │  2. LangChainInstrumentor() │ │
                  │  │     .instrument()            │ │
                  │  │  3. create_agent(...) runs   │ │  ← spans auto-emitted here,
                  │  │     (UNCHANGED from today)   │ │    parented under extracted ctx
                  │  └──────────────┬───────────────┘ │
                  │                 ▼                  │
                  │  ┌──────────────────────────────┐ │
                  │  │ Redact-before-truncate         │ │  D-10: mirrors
                  │  │ exporter wrapper (NEW)          │ │  internal/reporter/tracesynth.go
                  │  │ wraps OTLPSpanExporter(grpc)     │ │  redactTruncate chokepoint
                  │  └──────────────┬───────────────────┘ │
                  └─────────────────┼───────────────────────┘
                                    │ OTLP gRPC export
                                    ▼
                  ┌──────────────────────────────┐
                  │  Phoenix (External Service)    │  SC3: spans visible, correctly
                  │  self-hosted, OTLP :4317        │  parented under W3C traceparent
                  └──────────────────────────────┘
```

### Recommended Project Structure

```
api/v1alpha3/
├── project_types.go          # + Vendor field on SubagentConfig, LevelConfig; CEL enum
internal/controller/
├── dispatch_helpers.go       # + resolveVendor (mirrors resolveImage); ResolveProvider calls it
├── task_controller.go        # line 2401: Vendor: "langgraph" → generalized resolution
├── plan_controller.go        # line 1271: same
├── level_verify.go           # line 410: same
├── unsupported_vendor.go     # NEW — mirrors budget_blocked.go's bidirectional condition shape
pkg/dispatch/
├── provider.go                # doc-comment fix: langgraph removed from "canonical Vendor values"
├── vendor_capabilities.go     # SelfInstruments re-keyed to take image, not vendor
├── vendor_registry.go         # NEW — compiled enabled-vendor registry (D-05 tier 3)
internal/dispatch/podjob/
├── jobspec.go                 # + OTLPEndpoint/OTLPHeadersSecret fields on BuildOptions, env wiring (D-11)
charts/tide/
├── values.yaml                 # + subagent.defaults.vendor, subagent.levels.<level>.vendor,
│                                #   subagent.verify.vendor (TIDE_VERIFIER_VENDOR)
cmd/manager/
├── env.go                      # + resolvePerLevelVendors() mirroring resolvePerLevelModels()
├── main.go                     # + TIDE_VERIFIER_VENDOR wiring into VerifyDefaults

cmd/tide-langgraph-verifier/
├── requirements.in             # + 4 new direct pins (openinference-instrumentation-langchain,
│                                #   opentelemetry-sdk, opentelemetry-api, opentelemetry-exporter-otlp-proto-grpc)
├── Dockerfile                  # + explicit COPY line for the new tracing.py module
├── verifier/
│   ├── tracing.py              # NEW — instrumentor registration, TRACEPARENT extraction,
│   │                            #   redaction exporter wrapper (the shared module, D-09)
│   ├── __main__.py              # + call tracing.setup() before build_agent/run_agent;
│   │                            #   SUPPORTED_VENDOR sentinel re-keyed or removed (see Pitfall 1)
│   └── tests/
│       └── test_tracing.py     # NEW — proves redaction/truncation parity against the
│                                #   shared golden fixture
pkg/dispatch/testdata/
├── message_redaction_golden.json  # NEW — shared Go↔Python golden fixture (D-10)
internal/reporter/
├── tracesynth_test.go          # + test consuming the SAME golden fixture (Go side of parity)
```

### Pattern 1: Three-tier precedence resolver (the house pattern — copy exactly)
**What:** Every config axis TIDE resolves (`resolveImage`, `resolveVerifierModel`, `resolveAgentIdentity`, and now Vendor) walks the identical three tiers: authored per-level CRD override → Project-level default → chart/Helm default → compiled fallback.
**When to use:** Any new per-level config knob.
**Example:**
```go
// Source: internal/controller/dispatch_helpers.go:669-704 (resolveImage, read this session)
func resolveImage(project *tideprojectv1alpha3.Project, level string, helmDefaults ProviderDefaults) string {
	key := levelOverrideKey(level)
	var levelCfg *tideprojectv1alpha3.LevelConfig
	if project != nil {
		switch key {
		case "milestone":
			levelCfg = project.Spec.Subagent.Levels.Milestone
		// ... phase, plan, task
		}
	}
	switch {
	case levelCfg != nil && levelCfg.Image != "":
		return levelCfg.Image
	case project != nil && project.Spec.Subagent.Image != "":
		return project.Spec.Subagent.Image
	default:
		return helmDefaults.Image
	}
}
```
A new `resolveVendor` should be a byte-identical structural copy substituting `.Vendor` for `.Image`, with the compiled fallback `"anthropic"` applied when `helmDefaults.Vendor == ""` (D-02's "compiled fallback so existing Projects resolve byte-identically"). Call it from inside `ResolveProvider` so the six existing call sites (`ResolveProvider(...).Vendor`) get the real value automatically without their own code changing.

### Pattern 2: Bidirectional set/clear condition (the D-06 park pattern)
**What:** A condition that is set True when a hold applies and explicitly cleared False (never left stale) when the operator fixes the config — never transitions the object to `Failed`.
**When to use:** D-06's "recognized-but-not-enabled vendor" park.
**Example:**
```go
// Source: internal/controller/budget_blocked.go (read this session) — the closest existing
// precedent for "condition True = hold, condition False = resolved, re-evaluated every
// reconcile, never terminal"
func setBudgetBlockedIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, reservedCents int64) error {
	capExceeded := budget.IsCapExceeded(project)
	if capExceeded {
		existing := meta.FindStatusCondition(project.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
		if existing != nil && existing.Status == metav1.ConditionTrue {
			return nil // idempotent
		}
		// ... SetStatusCondition Type=ConditionBudgetBlocked, Status=True, Reason=ReasonBudgetCapReached
	}
	// ... else clear back to False if currently True
}
```
An `UnsupportedVendor` equivalent should follow this shape (not the terminal `ConditionFailed`/`"ExceededAttempts"` shape used for genuinely terminal errors) — set on the dispatching CR itself (Task/Plan/Phase/Milestone, whichever level's resolution failed), checked before Job dispatch, and cleared automatically the next reconcile once the Project's Vendor field is corrected.

### Pattern 3: Framework-derived-from-image (D-03's re-keying requirement)
**What:** `SelfInstruments` currently takes a vendor string; D-03 requires it take (or derive from) the resolved **image** instead, since framework-ness is an image property, not a vendor property.
**When to use:** Every call site that currently does `pkgdispatch.SelfInstruments(ResolveProvider(project, level, helmDefaults).Vendor)`.
**Example — the six existing call sites that must change:**
```go
// Source: internal/controller/{project,milestone,phase,plan,task}_controller.go (grepped this session)
skipMessageSpans := pkgdispatch.SelfInstruments(ResolveProvider(project, "task", r.Deps.HelmProviderDefaults).Vendor)
// becomes (shape TBD by planner — either SelfInstruments takes the image string directly,
// requiring callers to also call resolveImage(...), or ResolveProvider grows a sibling return):
skipMessageSpans := pkgdispatch.SelfInstruments(resolveImage(project, "task", r.Deps.HelmProviderDefaults))
```
The image-matching mechanism itself (substring match on a known langgraph-verifier image ref? An explicit compiled registry of "images that self-instrument"?) is Claude's Discretion per CONTEXT.md — but it MUST stay default-safe: an unrecognized image returns `false` (synthesize), never `true` (silence), exactly mirroring `SelfInstruments`'s existing D-03 doc comment.

### Pattern 4: OpenInference instrumentor registration (Python, standard pattern)
**What:** Register `LangChainInstrumentor` against a `TracerProvider` wired to an OTLP exporter, once, at process start.
**When to use:** `verifier/tracing.py`'s setup function, called from `__main__.py` before `build_agent`/`run_agent`.
**Example:**
```python
# Source: Context7 /arize-ai/openinference (query-docs, this session) + PyPI package docs
from openinference.instrumentation.langchain import LangChainInstrumentor
from opentelemetry import trace as trace_api
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter

provider = TracerProvider()
trace_api.set_tracer_provider(provider)
provider.add_span_processor(BatchSpanProcessor(OTLPSpanExporter(endpoint=endpoint, insecure=True)))
LangChainInstrumentor().instrument(tracer_provider=provider)
```
Note `insecure=True` is passed explicitly — the manager's own Go-side OTLP exporter (`internal/otelinit/provider.go`) hardcodes `otlptracegrpc.WithInsecure()` for the identical plaintext-collector reason (see Pitfall 6).

### Pattern 5: TRACEPARENT extraction (Python, standard OTel propagation API)
**What:** Consume the `TRACEPARENT` env var TIDE already stamps on every subagent Job (`podjob/jobspec.go:538`, Phase 43 PROP-01) so native spans parent correctly.
**When to use:** Once, at process start, before any span is created.
**Example:**
```python
# Source: WebSearch (opentelemetry-python docs), cross-referenced against the Go-side
# equivalent otelai.ExtractRemoteParent (used identically in cmd/tide-reporter's own
# adapter_seam_test.go, read this session)
import os
from opentelemetry import context as otel_context
from opentelemetry.trace.propagation.tracecontext import TraceContextTextMapPropagator

traceparent = os.environ.get("TRACEPARENT", "")
if traceparent:
    ctx = TraceContextTextMapPropagator().extract(carrier={"traceparent": traceparent})
    otel_context.attach(ctx)  # sets as the current context; subsequently-created spans
                              # (including the auto-instrumented LangChain ones) inherit it
```

### Pattern 6: Redact-then-truncate mirror (D-10, the exact Go semantics to port)
**What:** Port `internal/reporter/tracesynth.go`'s locked ordering and constants verbatim.
**When to use:** The new exporter wrapper in `verifier/tracing.py`.
**Example — the Go source of truth (read this session):**
```go
// Source: internal/reporter/tracesynth.go:62-75, 474-482 (read this session)
const maxMessageContentBytes = 32 * 1024   // per-message truncation floor
const maxSpanPayloadBytes = 512 * 1024     // whole-span secondary backstop
const truncationHalf = maxMessageContentBytes / 2

// D-09 locked ordering: redact FIRST, truncate SECOND. Truncating first can split
// a secret across the cut so the pattern no longer matches.
func redactTruncate(s string) string {
	redacted := redact.String(s)          // internal/harness/redact — 6 regex patterns
	return truncateHeadTail(redacted, maxMessageContentBytes)  // head+tail elision, explicit marker
}
```
The 6 secret regex patterns to port verbatim (from `internal/harness/redact/patterns.go`, read this session): Anthropic key (`sk-ant-api03-[A-Za-z0-9\-_]{20,}`), generic `sk-` key, GitHub PAT (`gh[ps]_[A-Za-z0-9]{36}`), Slack token (`xox[abp]-...`), AWS access key (`AKIA[A-Z0-9]{16}`), JWT (3-part base64). Do not re-derive these patterns from scratch — copy them character-for-character so the shared golden fixture proves byte-identical behavior across languages.

### Anti-Patterns to Avoid
- **Mutating `ReadableSpan.attributes` inside `SpanProcessor.on_end`:** not a guaranteed-safe operation across OTel SDK versions. Wrap the exporter's `export()` method instead (Pattern 6 + Pitfall 6) — this is OpenInference's own documented last-mile pattern for span-content transformation.
- **Truncating before redacting:** D-09 is locked precisely because this class of bug leaves a partial credential visible when the cut lands mid-secret. Always redact first.
- **Re-deriving the secret regex patterns instead of porting them:** any drift between the Go and Python pattern sets is a silent leak vector on whichever language's patterns are weaker. The shared golden fixture is what catches this — but only if both sides are tested against it from day one.
- **Keying `SelfInstruments` (or anything else) on the string `"langgraph"` post-D-01:** every such site is a landmine the moment `Vendor` starts carrying the real provider entity (`"anthropic"`) for langgraph dispatches — see Pitfall 1/2.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Parsing/generating W3C traceparent headers | Custom regex/string-split TRACEPARENT parser | `opentelemetry.trace.propagation.tracecontext.TraceContextTextMapPropagator` | Standard library, spec-correct, already what the Go side (`otelai.ExtractRemoteParent`) does conceptually — don't reinvent the wire format |
| Flattening LLM message arrays into OpenInference span attributes | Manual `llm.input_messages.<i>.message.role`/`.content` attribute construction around the agent call | `LangChainInstrumentor().instrument()` (auto-instruments via LangChain's callback manager) | The instrumentor already knows every LangChain/LangGraph internal call shape and keeps pace with LangChain's own API surface; hand-rolling drifts every LangChain minor bump |
| Secret-pattern detection in span content | New Python regex set "close enough" to the Go patterns | Port `internal/harness/redact/patterns.go`'s 6 patterns character-for-character | Divergence between the two languages' redaction coverage is a silent leak vector — the shared golden fixture (D-10) only catches drift if both implementations start from the identical source |
| CRD enum validation for the Vendor field | Custom admission webhook | `+kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai` (CEL, mirrors `ProviderConfig.Name`'s existing `+kubebuilder:validation:Enum=anthropic` at `project_types.go:104`) | CLAUDE.md explicitly mandates CEL over admission webhooks for this project; a working single-value precedent already exists in this exact file |
| Fail-closed startup config parsing | Ad-hoc `os.Getenv` + informal validation | Mirror `pkgdispatch.ParseVerifyLevelDefaults`'s shape (closed keyspace, explicit error strings, `os.Exit(1)` at manager startup) | Phase 53's own precedent, cited directly in CONTEXT.md D-05 |

**Key insight:** Every mechanism this phase needs already exists as a proven pattern somewhere in this codebase or in the OpenInference/OTel ecosystem's own documented conventions. The work is disciplined copying + one genuine re-keying correction (`SelfInstruments`), not new design.

## Runtime State Inventory

> Included because MIG-03 is a semantic string-value rename (`"langgraph"`-as-vendor → the real provider entity). Verified this session: no persisted runtime state carries the old semantic.

| Category | Items Found | Action Required |
|----------|-------------|------------------|
| Stored data | None — grepped `Vendor` usage across `api/v1alpha3/*.go` and `pkg/dispatch/run_evidence.go`: `Provider.Vendor` is never written to any CRD `.status` field (not in `RunEvidence`, not in `LoopStatus`, not in any condition). It is a transient per-dispatch value that exists only inside `EnvelopeIn` for the lifetime of one Job. | None — no data migration |
| Live service config | None — Phoenix/OTel collector config does not reference vendor strings; the `metadata['level']` DSL filter precedent (Phase 47 evidence) filters on dispatch level, not vendor | None |
| OS-registered state | None — no Task Scheduler/pm2/systemd-equivalent registrations key on vendor strings in this codebase | None |
| Secrets/env vars | None — `ANTHROPIC_API_KEY`/`ANTHROPIC_AUTH_TOKEN` env var names are unaffected by the vendor-string rename; they carry the signed token regardless of which provider entity is configured | None |
| Build artifacts | The Python image's `SUPPORTED_VENDOR = "langgraph"` sentinel (`__main__.py:40`) is a **code-level** artifact, not a data/build artifact, but it WILL start rejecting every dispatch once the Go side stops sending `Vendor: "langgraph"` (D-07) — this is a required code edit, not a runtime migration (see Pitfall 1) | Code edit, tracked as part of MIG-03/OBS-05 scope, not a separate migration |

**Nothing found requiring a data or live-service migration** — this is a pure source-code + test-fixture semantic correction (≈15 Python test fixtures + 1 Go test file + a handful of doc comments), confirmed by direct grep across the full `Vendor`/`"langgraph"` usage surface this session.

## Common Pitfalls

### Pitfall 1: The Python image's own fail-fast check breaks the moment MIG-03 ships
**What goes wrong:** `cmd/tide-langgraph-verifier/verifier/__main__.py:40` hardcodes `SUPPORTED_VENDOR = "langgraph"` and rejects any envelope where `env.provider_vendor != SUPPORTED_VENDOR` (line 188-193). Once the three Go call sites stop sending `Vendor: "langgraph"` and start sending the real resolved vendor (`"anthropic"`, per D-07), every live verifier dispatch will immediately `_fail()` with `"unsupported-vendor: expected 'langgraph', got 'anthropic'"`.
**Why it happens:** This check was originally a defense against config drift between image tag and envelope content (per `pkg/dispatch/provider.go`'s doc comment) — it was written when `Vendor: "langgraph"` was (incorrectly) the sentinel. D-01 removes that sentinel's validity but the Python-side check was not in scope for the Phase-51 commit that wrote it.
**How to avoid:** This is a REQUIRED code change in Phase 54, explicitly in scope (the Go and Python sides of the same wire contract must change together). Either (a) change `SUPPORTED_VENDOR` to the enabled-vendor set (`{"anthropic"}` this phase) and update all ~15 test fixtures that hardcode `"vendor": "langgraph"`, or (b) drop the vendor sentinel check entirely now that D-03 makes the image itself the framework selector (the envelope's `Role`/`Level` fields plus the image tag are already sufficient proof the right pod is running — a vendor check was always a proxy for "is this the langgraph image", which the image itself now answers directly).
**Warning signs:** Any live-proof run (SC3) that produces `TerminationStub{exitCode:1, reason:"unsupported-vendor..."}` instead of a real verdict.

### Pitfall 2: `SelfInstruments` re-keying breaks a pinned test and 6 call sites simultaneously
**What goes wrong:** `pkg/dispatch/vendor_capabilities_test.go`'s `TestSelfInstruments_LangGraphTrue` asserts `SelfInstruments("langgraph") == true` — this test's premise (vendor="langgraph" exists) is invalidated by D-01. All 6 call sites (`project_controller.go:1991`, `milestone_controller.go:700`, `phase_controller.go:651`, `plan_controller.go:749`, `task_controller.go:1299`, plus the doc reference in `span_emission.go:323`) currently compute `SelfInstruments(ResolveProvider(project, level, ...).Vendor)` — after MIG-03, `ResolveProvider(...).Vendor` for a langgraph-image dispatch returns `"anthropic"`, so `SelfInstruments("anthropic")` returns `false` (per the existing `TestSelfInstruments_KnownVendorsDefaultFalse` test) — silently flipping `skipMessageSpans` to `false` for langgraph dispatches, which would make the reporter attempt to synthesize spans from a nonexistent `events.jsonl` (harmless no-op, since Python never writes that format — but it defeats the entire point of Phase 51's D-02 self-instrumentation routing).
**Why it happens:** `SelfInstruments` was designed to key on vendor when vendor and framework were conflated (pre-D-01). D-03 requires re-keying it to image.
**How to avoid:** Change `SelfInstruments`'s signature to accept an image string (or a framework-derived value), rewrite `TestSelfInstruments_LangGraphTrue` to assert on the new key, and update all 6 call sites to pass `resolveImage(...)` (or equivalent) instead of `ResolveProvider(...).Vendor`. Note: 5 of the 6 call sites are for the LEVEL'S OWN executor dispatch (project/milestone/phase/plan/task), NOT the verifier's — these should very likely NEVER return `true` regardless of image (the Claude CLI runtime doesn't self-instrument); only a langgraph-image dispatch should route to `true`. Confirm this distinction explicitly when re-keying — don't accidentally make an executor-level Claude CLI dispatch skip synthesis just because some future image name partially matches.

### Pitfall 3: No double-emission risk exists at the verifier-completion path today — don't build an unneeded guard
**What goes wrong (avoided by this finding):** It would be easy to assume OBS-05 needs a new "skip the coarse evaluator span if native spans exist" guard, mirroring `SkipMessageSpans`.
**Why it doesn't apply:** Confirmed this session by reading `task_controller.go:2623`, `plan_controller.go:1371`, `level_verify.go:657` — verifier-Job completions call `synthesizeEvaluatorSpan` directly (a single coarse "verifier ran, verdict=X" span assembled in-process from `EnvelopeOut.Verdict`), NEVER the reporter-Job/events.jsonl synthesis path that `SkipMessageSpans` gates. The evaluator span is explicitly documented (`span_emission.go:317-322`) as a SIBLING of the checked level's AGENT span, not a competitor with the new fine-grained native LLM-call spans OBS-05 adds. These are two intentionally distinct spans (coarse verdict-summary vs. fine-grained per-LLM-call detail) sharing one parent.
**How to avoid:** Don't build a new guard. Do verify with the live proof (SC3) that Phoenix shows both the (existing) coarse evaluator span AND the (new) native LangChain spans as siblings under the same parent, not nested inside each other or duplicated.
**Warning signs:** If a live-proof capture shows two "verdict=X" spans, or native spans missing entirely, re-investigate — but the architecture as read this session gives no reason to expect a collision.

### Pitfall 4: `VerifyDefaults`/`ProviderDefaults` dual-wiring — a config that reaches only one Deps struct silently loses coverage
**What goes wrong:** `cmd/manager/main.go` constructs `verifyDefaults := controller.VerifyDefaults{...}` ONCE and assigns it to both `PlannerReconcilerDeps.VerifyDefaults` and `TaskReconcilerDeps.VerifyDefaults` from a single site — this is called out explicitly in the existing code as "RESEARCH Assumption A2: if only one Deps gets it, one dispatch tier silently loses chart enablement." The same risk applies to the new `TIDE_VERIFIER_VENDOR` value and the new `TIDE_DEFAULT_VENDOR_*` per-level map.
**Why it happens:** Six-plus config knobs assigned across two structs from one construction site is easy to partially wire during a fast implementation pass.
**How to avoid:** Add the new vendor fields to `ProviderDefaults`/`VerifyDefaults` and confirm both `PlannerReconcilerDeps` and `TaskReconcilerDeps` receive the SAME struct instance at the SAME `main.go` construction site — grep for every existing `HelmProviderDefaults`/`VerifyDefaults` field assignment and touch all of them.
**Warning signs:** A vendor override that works for Task-level dispatch but not for Plan/Phase/Milestone-level dispatch (or vice versa) is the signature of a partial wiring bug.

### Pitfall 5: `podjob.BuildOptions` has zero OTLP fields today — this is new plumbing, not a toggle
**What goes wrong:** Assuming the verifier Job already has some OTLP env forwarding that just needs "enabling." Confirmed this session by grepping `internal/dispatch/podjob/jobspec.go`: `BuildOptions` (the struct every dispatch site populates) has `TraceParent`, `ReadOnly`, `GateCommand`, `PricingOverridesJSON` — but no `OTLPEndpoint`/`OTLPHeadersSecret` field at all. The subagent container env block (lines ~522-545, read this session) never sets `OTEL_EXPORTER_OTLP_ENDPOINT`.
**Why it happens:** The reporter Job (a DIFFERENT, short-lived Job spawned AFTER a dispatch completes) already has this wiring (`reporter_jobspec.go`); the long-running subagent/verifier Job that actually runs the LangGraph agent never needed it before OBS-05, because nothing in that pod ever exported spans.
**How to avoid:** Add `OTLPEndpoint string` and `OTLPHeadersSecret string` fields to `podjob.BuildOptions`, wire them through from the caller (mirrors `reporter_jobspec.go`'s exact env-block shape: `OTEL_EXPORTER_OTLP_ENDPOINT`, `OTEL_BSP_MAX_EXPORT_BATCH_SIZE=6`, optional `secretKeyRef` for headers), and thread `deps.OTLPEndpoint`/`deps.OTLPHeadersSecret` (already present on `PlannerReconcilerDeps` for the reporter path) into the verifier-Job-building call sites (`dispatchVerifier` in `task_controller.go`, the plan-check verifier dispatch, `buildLevelVerifierEnvelopeIn`'s Job-building counterpart).
**Warning signs:** A live-proof run where the verifier pod runs successfully but zero spans reach Phoenix — check `kubectl exec` into the pod and confirm `OTEL_EXPORTER_OTLP_ENDPOINT` is actually set before debugging the Python code.

### Pitfall 6: Python OTLP gRPC exporter may default to a secure (TLS) channel against a plaintext collector
**What goes wrong:** The manager's own `otlptracegrpc.New(ctx, otlptracegrpc.WithEndpoint(endpoint), otlptracegrpc.WithInsecure())` hardcodes insecure/plaintext because the in-cluster collector runs without TLS (`internal/otelinit/provider.go`, read this session — "WithInsecure is the v1.0 default per RESEARCH §711"). The Python `OTLPSpanExporter` (grpc variant) documentation confirms an `insecure` constructor parameter exists and is also honorable via `OTEL_EXPORTER_OTLP_INSECURE`, but the manager does NOT currently forward that env var to any Job (grepped `reporter_jobspec.go` for it — absent). If the Python exporter defaults to a secure channel when neither is set, spans silently fail to export (connection refused / TLS handshake failure against a plaintext listener) with no visible error unless stderr is inspected.
**Why it happens:** Python's OTel SDK env-var auto-configuration is comprehensive but the manager's env-forwarding for the verifier Job doesn't include `OTEL_EXPORTER_OTLP_INSECURE` (confirmed absent this session).
**How to avoid:** Pass `insecure=True` explicitly in the Python `OTLPSpanExporter(...)` constructor (Pattern 4), mirroring the Go side's hardcoded choice — do not rely on env-var auto-detection for this one flag, since the manager doesn't forward it.
**Warning signs:** Verifier pod completes successfully, `TIDE_ENVELOPE_PATH`/verdict all correct, but Phoenix shows zero new spans and pod logs (if checked) show a gRPC connection error.

### Pitfall 7: The Dockerfile's explicit per-file `COPY` list will silently omit a new module
**What goes wrong:** `cmd/tide-langgraph-verifier/Dockerfile` copies EXACTLY these files by name: `__init__.py __main__.py envelope.py tools.py agent.py verdict.py` — a deliberate choice (documented in the Dockerfile's own comment) to keep the dev lockfile and test suite out of the shipped image, NOT a blanket `COPY verifier/`. A new `tracing.py` module added to `verifier/` will build successfully locally (tests import it from the source tree) but will `ImportError` at container runtime with no build-time signal.
**Why it happens:** The explicit-COPY pattern is intentional and correct for its stated purpose, but it is an easy miss when adding a new module.
**How to avoid:** Add `cmd/tide-langgraph-verifier/verifier/tracing.py` to the Dockerfile's `COPY` list in the same commit that adds the file. The existing build-time smoke-test precedent (`RUN cd / && python -c "import verifier, verifier.__main__"`, added after Phase 51's defect #1) should be extended to also `import verifier.tracing` so a future omission fails the build, not a live cluster run.
**Warning signs:** `docker build` succeeds, `make test-langgraph-verifier` (which runs from the source tree, not the built image) passes, but the live-proof pod crashes with `ModuleNotFoundError: No module named 'verifier.tracing'`.

### Pitfall 8: `make verify-langgraph-pins` rejects any non-patch-exact specifier, including ones added by habit
**What goes wrong:** A developer adds `opentelemetry-sdk>=1.44.0` or `opentelemetry-sdk` (no pin) to `requirements.in` out of habit — the gate greps for exactly `^[A-Za-z0-9_.-]+==[0-9][0-9A-Za-z.-]*$` and fails the build on any range/unpinned specifier.
**Why it happens:** Most Python projects don't enforce patch-exact pins this strictly; the reflex to write `>=` is common.
**How to avoid:** Every new line in `requirements.in` must be `package==X.Y.Z` exactly, verified against the actual current PyPI version (this session verified all four: `openinference-instrumentation-langchain==0.1.67`, `opentelemetry-sdk==1.44.0`, `opentelemetry-api==1.44.0`, `opentelemetry-exporter-otlp-proto-grpc==1.44.0`).
**Warning signs:** `make verify-langgraph-pins` failing in CI with a clear "range/unpinned specifiers detected" message naming the offending line.

### Pitfall 9: CRD Vendor field addition needs the standard zero-diff regen discipline
**What goes wrong:** Adding `Vendor string` to `LevelConfig`/`SubagentConfig` in `api/v1alpha3/project_types.go` without running `make manifests` (regenerates the CRD YAML with the new CEL enum) and `make generate` (regenerates `zz_generated.deepcopy.go`) leaves the Go types and the CRD's on-cluster schema out of sync — `kubectl apply` would accept a Vendor value the CEL enum never actually validates, because the shipped CRD YAML never got the new field.
**Why it happens:** Both commands are easy to forget when the actual behavior change is in Go code and it's tempting to hand-edit only the struct.
**How to avoid:** Run `make manifests generate` and commit the diff in the same commit as the type change — this is standard kubebuilder discipline already established project-wide, not new to this phase.
**Warning signs:** A CI diff-check on `config/crd/` / `charts/tide/crds/` catching an uncommitted regeneration (if such a gate exists — verify at implementation time; if it doesn't exist yet, this is exactly the kind of gap the STATE.md "ci.yaml-only gates" lesson warns about).

## Code Examples

### Registering the instrumentor + redaction-wrapped exporter (assembling Patterns 4-6)
```python
# Source: synthesized from Context7 /arize-ai/openinference (LangChainInstrumentor
# registration pattern) + this codebase's internal/reporter/tracesynth.go (redaction
# constants/ordering, read this session) — illustrative shape, not a drop-in final form.
# cmd/tide-langgraph-verifier/verifier/tracing.py (NEW FILE)

import os
from opentelemetry import context as otel_context, trace as trace_api
from opentelemetry.exporter.otlp.proto.grpc.trace_exporter import OTLPSpanExporter
from opentelemetry.sdk.trace import TracerProvider
from opentelemetry.sdk.trace.export import BatchSpanProcessor, SpanExportResult
from opentelemetry.trace.propagation.tracecontext import TraceContextTextMapPropagator
from openinference.instrumentation.langchain import LangChainInstrumentor

from verifier import redact  # NEW module porting internal/harness/redact/patterns.go verbatim

MAX_MESSAGE_CONTENT_BYTES = 32 * 1024   # mirrors tracesynth.go maxMessageContentBytes
MAX_SPAN_PAYLOAD_BYTES = 512 * 1024      # mirrors tracesynth.go maxSpanPayloadBytes


class RedactingOTLPSpanExporter(OTLPSpanExporter):
    """Last-mile redact-then-truncate wrapper (D-10). Overrides export(), not
    SpanProcessor.on_end — mirrors OpenInference's own documented last-mile
    pattern (ReadableSpan mutation via on_end is not guaranteed-safe)."""

    def export(self, spans):
        for span in spans:
            # D-09 locked ordering: redact FIRST, truncate SECOND.
            for key in list(span.attributes.keys()):
                if key.endswith(".message.content") or key.endswith(".arguments"):
                    value = redact.string(span.attributes[key])
                    span._attributes[key] = _truncate_head_tail(value, MAX_MESSAGE_CONTENT_BYTES)
            # whole-span joint-budget degrade (mirrors boundedSpanAttrs) omitted here for
            # brevity — planner must port the "larger side degrades to role-only first"
            # logic from tracesynth.go:520-560.
        return super().export(spans)


def setup(otlp_endpoint: str) -> None:
    if not otlp_endpoint:
        return  # tracing-dark no-op, mirrors otelinit's empty-endpoint fallback
    traceparent = os.environ.get("TRACEPARENT", "")
    if traceparent:
        ctx = TraceContextTextMapPropagator().extract(carrier={"traceparent": traceparent})
        otel_context.attach(ctx)
    provider = TracerProvider()
    trace_api.set_tracer_provider(provider)
    exporter = RedactingOTLPSpanExporter(endpoint=otlp_endpoint, insecure=True)
    provider.add_span_processor(BatchSpanProcessor(exporter))
    LangChainInstrumentor().instrument(tracer_provider=provider)
```

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|---------------|--------|
| `Provider.Vendor` hardcoded `"anthropic"` in `ResolveProvider`, with 3 separate call sites hand-coding `Vendor: "langgraph"` for verifier dispatch | Generalized `resolveVendor` mirroring `resolveImage`'s 3-tier precedence, `SUPPORTED_VENDOR`/`SelfInstruments` re-keyed off image not vendor | This phase (MIG-03) | Enables Phase 65's multi-provider work without another schema bump; closes the semantic bug where "langgraph" occupied a field documented as "the provider entity" |
| `SelfInstruments("langgraph") == true` with zero instrumentation behind it | Real `openinference-instrumentation-langchain` auto-instrumentation + OTLP export | This phase (OBS-05) | The gap has existed since Phase 51 shipped the verifier — every live LangGraph dispatch to date has produced zero LLM-call spans in Phoenix, only the coarse evaluator-verdict span |
| Reporter Job has OTLP env wiring; subagent/verifier Job does not | Both dispatch Job types carry OTLP endpoint/headers/batch-cap env | This phase (D-11) | Closes an asymmetry that made sense pre-OBS-05 (nothing in the subagent pod ever exported spans) but is now a real gap |

**Deprecated/outdated:**
- `pkg/dispatch/provider.go`'s doc comment listing `"langgraph"` among `ProviderSpec.Vendor`'s "canonical values" — stale per D-01, must be corrected in this phase.
- `LevelConfig.Image`'s doc comment claiming "schema-present-but-not-enforced" — stale since v1.0.1 Phase 13 activated it (noted explicitly in CONTEXT.md D-03); fix alongside the Vendor field addition since both touch the same struct.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | `SelfInstruments`'s re-keying mechanism (exact image-matching logic — substring match vs. compiled registry) is left to planner discretion per CONTEXT.md, and this research recommends a compiled registry mirroring the enabled-vendor registry's shape, but did not find an existing "image → capability" registry pattern in the codebase to copy verbatim | Pattern 3, Pitfall 2 | If the planner picks a fragile substring match (e.g. `strings.Contains(image, "langgraph")`) instead of an explicit registry, a custom image with "langgraph" in an unrelated path segment could false-positive; LOW risk since D-03 requires default-safe (false = synthesize) as the fallback regardless |
| A2 | The Python `RedactingOTLPSpanExporter.export()` override pattern (mutating `span._attributes` directly, a private/internal SDK attribute) is the correct mechanism — inferred from OpenInference's own JS-package documentation of the equivalent pattern (`openinference-genai`'s custom-exporter README), not verified against the Python SDK's actual internals in this session | Code Examples, Pattern 6, Alternatives Considered | MEDIUM risk: if `ReadableSpan.attributes` in the pinned `opentelemetry-sdk==1.44.0` is genuinely immutable (not just discouraged), this exact code will need adjustment (e.g., constructing new `Span`-like objects) — planner/implementer should write a small spike test against the pinned SDK version before committing to this shape |
| A3 | `TraceContextTextMapPropagator().extract()` + `otel_context.attach()` at process start is sufficient to make LangChainInstrumentor's auto-generated spans parent under the extracted context — inferred from standard OTel propagation semantics (current-context inheritance), not proven against `openinference-instrumentation-langchain`'s specific span-creation code path in this session | Pattern 5, Code Examples | MEDIUM risk: if the instrumentor's callback-manager hook creates spans via an explicit tracer call that bypasses "current context" inheritance (uncommon but possible), an additional explicit `context=ctx` pass-through may be needed — the live-proof (SC3) is the actual verification gate for this; if spans arrive un-parented, this is the first thing to check |
| A4 | The `Vendor` field's compiled fallback value is `"anthropic"` (per D-02, verbatim) and the enabled-vendor registry gates ONLY `"anthropic"` this phase (per D-05) — both explicitly stated in CONTEXT.md, restated here as load-bearing, not independently re-derived | Standard Stack, Architecture Patterns | LOW — this is a locked decision, not an assumption; listed here only because the registry's exact Go representation (map vs. slice vs. a `func(string) bool`) is unspecified and left to discretion |

## Open Questions (RESOLVED)

1. **RESOLVED: Does `resolveVendor` live inside `ResolveProvider` (returning the full triple) or does `ResolveProvider` call out to a separate exported `resolveVendor` function callers can invoke independently (needed by the `SelfInstruments` re-keying at 6 call sites)?** → Plans adopt the recommendation: private `resolveVendor` helper called inside `ResolveProvider` (54-01 Task 2); `SelfInstruments` re-key calls `resolveImage` directly.
   - What we know: `resolveImage` is already a separate function from `ResolveProvider`, called independently at 2+ sites (`dispatchVerifier`, planner dispatch). The same shape (a separate `resolveVendor`) is the more consistent choice, but `ResolveProvider`'s own doc comment says it "Returns a ProviderSpec with Vendor pinned to 'anthropic'" — implying Vendor was meant to live inside it.
   - What's unclear: Whether `SelfInstruments`'s call sites end up calling `resolveImage` (already exists, unrelated to vendor) or a new function — this affects whether `ResolveProvider` needs restructuring at all versus just having its one hardcoded line replaced.
   - Recommendation: Keep `ResolveProvider` returning the full `ProviderSpec{Vendor, Model, Params}` (its current contract), but implement vendor resolution as a small private helper `resolveVendor` it calls internally — mirrors `resolveImage`'s existing shape without requiring `ResolveProvider`'s public signature to change. `SelfInstruments`'s re-keying is orthogonal (Pitfall 2) and should call `resolveImage` directly, which already exists and needs no new function.

2. **RESOLVED: Where exactly does the `UnsupportedVendor` condition get set — on the Task/Plan/Phase/Milestone object being dispatched, or as a Project-wide hold like `BudgetBlocked`?** → Plans adopt the recommendation: per-object condition, not a `checkDispatchHolds` entry (54-03 Task 3 cites this explicitly).
   - What we know: D-06 says "the dispatching CR gets a loud config-error condition" (singular CR, not Project-wide) and "re-resolves when the Project is edited" (implying the CLEAR path re-checks on Project change, similar to `BudgetBlocked`'s bidirectional shape but scoped per-object rather than project-wide).
   - What's unclear: Whether this needs a NEW project-wide dispatch-hold (added to `checkDispatchHolds`'s existing Billing→Failure→Verify→Budget→Import chain) or a per-object condition checked ad-hoc before the vendor-specific dispatch build.
   - Recommendation: Per-object condition (Pattern 2), NOT a new `checkDispatchHolds` entry — an unsupported-vendor config error is specific to ONE level's resolved config, not a project-wide spend/safety hold, and `checkDispatchHolds`'s existing five holds are all project-wide-applicable by design (billing, budget, etc.). Confirm this against the planner's read of D-06's exact intent before implementing.

3. **RESOLVED: Does the `verifier/tracing.py` module need its own `SkipMessageSpans`-analogous flag, or does it simply no-op when `OTEL_EXPORTER_OTLP_ENDPOINT` is unset (mirroring `otelinit`'s tracing-dark posture)?** → Plans adopt the recommendation: no-op on empty endpoint only, no additional flag (54-02 Task 2).
   - What we know: D-11 explicitly says "unset endpoint = tracing-dark no-op (otelinit precedent)" — this answers the question directly for the endpoint-unset case.
   - What's unclear: Whether there's a scenario where the endpoint IS set but instrumentation should still be skipped (e.g., a future non-Anthropic vendor routed through the same image where `LangChainInstrumentor` doesn't apply) — likely out of scope for Phase 54 (anthropic-only per D-05) but worth a one-line confirmation in the plan.
   - Recommendation: Implement the simple no-op-on-empty-endpoint behavior only; no additional flag needed this phase.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| PyPI registry access | Package resolution/pin verification, `uv pip compile` | ✓ (confirmed this session — live `pip index`/PyPI JSON queries succeeded) | — | — |
| `slopcheck` CLI | Package Legitimacy Gate | ✓ (installed + ran successfully this session) | — | — |
| Self-hosted Phoenix (kind, `oci://registry-1.docker.io/arizephoenix/phoenix-helm`) | SC3 live proof | Not verified running in THIS session (no live cluster probed) — but confirmed via `.planning/milestones/v1.0.8-phases/47-.../47-HUMAN-UAT.md` that this exact chart + `otel.exporter.endpoint=<phoenix-svc>:4317` + `phoenix.baseURL` recipe was proven working live as of Phase 47 (2026-07-17) | OCI chart, port 4317 (OTLP gRPC) / 6006 (UI) | None needed — this is the established recipe, not a new dependency |
| kind cluster + real Anthropic key (`~/.tide/anthropic.key`) | SC3 live billable proof | Not verified in THIS session (would require spinning a cluster) — established recipe from Phase 51 (`kind-tide-test`, 2026-07-20 live proof) | kind v0.31 (pinned) | None — required for SC3, no simulated alternative per the "wired but never ran the shipped path" project-level lesson |

**Missing dependencies with no fallback:** None identified — every dependency this phase needs (PyPI, slopcheck, kind+Phoenix recipe) was either directly confirmed working this session or has a directly-cited prior live proof in this exact repository.

**Missing dependencies with fallback:** None.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework (Go) | Go stdlib `testing` + Ginkgo v2.28/Gomega for `test/integration/kind/` |
| Framework (Python) | pytest 9.1.1 (pinned in `requirements-dev.in`), config at `cmd/tide-langgraph-verifier/pyproject.toml` (`testpaths = ["verifier/tests"]`) |
| Config file (Go) | `internal/controller/dispatch_helpers_test.go` (existing table-test pattern: `TestResolveImage_LevelWins`, `TestResolveImage_ProjectDefaultWinsOverHelm`, etc. — copy this exact naming/table shape for `TestResolveVendor_*`) |
| Quick run command (Go) | `go test ./internal/controller/... ./pkg/dispatch/... -run TestResolveVendor` |
| Quick run command (Python) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_tracing.py -x -q` |
| Full suite command | `make test` (Go, envtest-backed) + `make test-langgraph-verifier` (Python) + `make verify-langgraph-pins` |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| MIG-03 | `resolveVendor`/`ResolveProvider` 3-tier precedence resolves correctly at every tier | unit | `go test ./internal/controller/... -run TestResolveVendor -v` | ❌ Wave 0 — new file, mirrors `TestResolveImage_*` in existing `dispatch_helpers_test.go` |
| MIG-03 | CEL enum rejects unrecognized Vendor string at admission | envtest | `go test ./internal/controller/... -run TestProject.*VendorCEL` (or equivalent envtest suite) | ❌ Wave 0 |
| MIG-03 | Manager exits fail-closed on unrecognized `TIDE_DEFAULT_VENDOR_*`/`TIDE_VERIFIER_VENDOR` chart value | unit | `go test ./cmd/manager/... -run TestParseVendorDefaults` | ❌ Wave 0 |
| MIG-03 | Recognized-but-not-enabled vendor parks benignly with `UnsupportedVendor` condition, never `Failed` | envtest | `go test ./internal/controller/... -run TestUnsupportedVendor` | ❌ Wave 0 |
| MIG-03 | `SelfInstruments` re-keyed correctly; existing `TestSelfInstruments_*` suite updated, not broken | unit | `go test ./pkg/dispatch/... -run TestSelfInstruments -v` | ✅ (existing file, needs edits not creation) |
| OBS-05 | Redact-then-truncate parity: Go and Python both produce byte-identical output against the shared golden fixture | unit (both languages) | `go test ./internal/reporter/... -run TestRedactTruncateGolden` + `pytest verifier/tests/test_tracing.py::test_redact_truncate_golden -x -q` | ❌ Wave 0 (both sides + the fixture itself) |
| OBS-05 | `LangChainInstrumentor` registered, TRACEPARENT extracted, spans emitted with correct parent | unit (mocked exporter) | `pytest verifier/tests/test_tracing.py::test_instrumentor_parents_under_traceparent -x -q` | ❌ Wave 0 |
| OBS-05 | No double-emission regression (existing ADAPT-01 seam stays green) | unit | `go test ./cmd/tide-reporter/... -run TestAdapterSeam_SelfInstrumentingRuntimeNoDuplicateSpans` | ✅ (existing, read this session — should require zero changes per Pitfall 3) |
| OBS-05 SC3 | Live billable LangGraph dispatch on kind produces Phoenix-visible, correctly-parented spans | manual/live-proof | Recipe: build+load instrumented `tide-langgraph-verifier` image into `kind-tide-test`, deploy self-hosted Phoenix (existing chart recipe from Phase 47), apply a `live-proof-fixture.yaml`-style Task, watch verifier dispatch, query Phoenix for spans under the dispatch's trace ID | N/A — checkpoint:human-verify, not automatable (mirrors Phase 51's `51-HUMAN-UAT.md` shape exactly) |

### Sampling Rate
- **Per task commit:** `go test ./internal/controller/... ./pkg/dispatch/...` (fast subset) + `pytest verifier/tests/ -x -q` (fast, no live cluster)
- **Per wave merge:** `make test` (full envtest) + `make test-langgraph-verifier` + `make verify-langgraph-pins` + `make lint`
- **Phase gate:** Full suite green + `make manifests generate` zero-diff + the SC3 live-proof checkpoint signed off before `/gsd:verify-work`

### Wave 0 Gaps
- [ ] `internal/controller/dispatch_helpers_test.go` additions — `TestResolveVendor_*` table tests mirroring `TestResolveImage_*`
- [ ] `internal/controller/unsupported_vendor_test.go` — new file, mirrors `budget_blocked_test.go`'s bidirectional set/clear coverage
- [ ] `pkg/dispatch/vendor_registry.go` + `vendor_registry_test.go` — new enabled-vendor registry
- [ ] `pkg/dispatch/testdata/message_redaction_golden.json` — new shared golden fixture (the D-10 cross-language proof), following `gate_decision_golden.json`'s existing shape/location
- [ ] `internal/reporter/tracesynth_test.go` additions — Go-side consumer of the new golden fixture
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py` — new file, Python-side consumer of the same golden fixture + instrumentor/propagation unit tests
- [ ] `cmd/manager/env_test.go` additions — `resolvePerLevelVendors` mirroring existing `resolvePerLevelModels` test coverage (if such tests exist — verify at implementation time)
- [ ] Framework install: none — pytest/Ginkgo/envtest all already present; only the 4 new Python runtime deps need adding via `uv pip compile`

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V1 Architecture | yes | CEL admission validation + fail-closed manager startup are the "reject invalid config before it can cause harm" architecture pattern this project already mandates (Phase 14 T-14-01 precedent, cited in existing code) |
| V5 Input Validation | yes | `+kubebuilder:validation:Enum` CEL on the new Vendor fields (mirrors `ProviderConfig.Name`'s existing single-value enum) — rejects typos/unrecognized vendor strings at `kubectl apply`, not at dispatch time |
| V6 Cryptography | no | No new cryptographic operations this phase — the OTLP headers-secret is opaque passthrough (existing `secretKeyRef` pattern), not a new crypto primitive |
| V8 Data Protection / Sensitive Data Exposure | yes | The redact-before-truncate SpanProcessor/exporter wrapper (D-10) IS the control — LLM message content routed to an external, cross-namespace-visible service (Phoenix) must never carry API keys/tokens/PATs that transit through tool-call arguments or model output |
| V9 Communication Security | yes | OTLP gRPC export uses `insecure=True` (plaintext, cluster-internal) — matches the existing Go-side manager's own posture (documented as "the v1.0 default"), not a regression; the headers-secret carries auth tokens for collector-side authentication, separate from transport encryption |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| Secret/credential leakage via LLM message content reaching an external observability backend | Information Disclosure | The D-10 redact-before-truncate chokepoint, proven against the shared golden fixture — the exact mitigation the Go-side reporter already implements for synthesized spans; this phase extends the SAME guarantee to natively-emitted spans |
| CRD admission accepting a typo'd or malicious vendor string that later causes unexpected dispatch behavior | Tampering / Elevation of Privilege (config-level) | CEL enum at admission (D-05 tier 1) rejects at write time; the enabled-vendor registry (D-05 tier 3) is a SECOND independent gate at resolution time — defense in depth, not reliance on CRD validation alone |
| A recognized-but-disabled vendor silently failing dispatch with no operator signal (availability/trust issue, not a classic security threat, but directly analogous to a fail-open bug class this project explicitly guards against elsewhere) | Denial of Service (self-inflicted, via silent misconfiguration) | D-06's benign-park + loud condition + event — never silent, mirrors the project's broader "fail-closed verdict handling" doctrine (STATE.md v1.0.9 binding constraint: "empty/partial/unparseable gate_decision routes to escalation, never collapses to APPROVED") |
| OTLP headers-secret missing in a given namespace causing an unauthenticated export attempt against an auth-enabled collector | Information Disclosure (partial — depends on collector's own access control) | Existing `Optional: true` pattern on the `secretKeyRef` (`reporter_jobspec.go`, confirmed this session) — a missing secret degrades to unauthenticated export rather than blocking dispatch; this is an accepted tradeoff already made for the reporter path and should carry unchanged to the verifier-Job path (D-11 "mirrors the reporter-Job pattern") |

## Sources

### Primary (HIGH confidence)
- Context7 `/arize-ai/openinference` — `LangChainInstrumentor` registration pattern (Python + JS variants), custom-exporter last-mile redaction pattern (`openinference-genai` README)
- PyPI JSON API (`pypi.org/pypi/<pkg>/<version>/json`) — live-queried this session for `openinference-instrumentation-langchain==0.1.67`'s `requires_python`/`requires_dist`, and `opentelemetry-exporter-otlp-proto-grpc==1.44.0`'s dependency graph
- `pip index versions` — live-queried this session for current versions of all 11 candidate packages
- Direct repository reads this session (all file paths cited inline throughout this document): `internal/controller/dispatch_helpers.go`, `task_controller.go`, `plan_controller.go`, `level_verify.go`, `pkg/dispatch/provider.go`, `vendor_capabilities.go`, `vendor_capabilities_test.go`, `api/v1alpha3/project_types.go`, `cmd/manager/main.go`, `cmd/manager/env.go`, `charts/tide/values.yaml`, `internal/dispatch/podjob/jobspec.go`, `internal/controller/reporter_jobspec.go`, `internal/controller/budget_blocked.go`, `internal/reporter/tracesynth.go`, `internal/harness/redact/{redact,patterns}.go`, `internal/otelinit/{doc,provider}.go`, `cmd/tide-langgraph-verifier/{requirements.in,Dockerfile,pyproject.toml,requirements-dev.in}`, `cmd/tide-langgraph-verifier/verifier/{agent,verdict,envelope,__main__}.py`, `cmd/tide-langgraph-verifier/verifier/tests/conftest.py`, `cmd/tide-reporter/{main,adapter_seam_test}.go`, `.planning/milestones/v1.0.9-phases/51-the-task-loop/51-HUMAN-UAT.md`, `.planning/milestones/v1.0.8-phases/47-.../47-HUMAN-UAT.md`

### Secondary (MEDIUM confidence)
- WebSearch cross-verification for `LangChainInstrumentor`/`TracerProvider` registration examples (multiple sources agreeing with Context7's own output)
- WebSearch for `TraceContextTextMapPropagator` extract/attach usage pattern (opentelemetry.io official docs referenced, not directly fetched)
- WebSearch for Python `OTLPSpanExporter` `insecure` parameter/env-var behavior — found the parameter exists and env-var support is documented, but default behavior when neither is set was not conclusively confirmed (see Pitfall 6 — recommendation is to set explicitly regardless, sidestepping the ambiguity)

### Tertiary (LOW confidence)
- None — every claim in this research traces to either a direct repository read, a live registry/Context7 query, or a WebSearch result cross-referenced against at least one of the above.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH (Go — no new deps, pure extension of read code) / HIGH (Python — all 4 direct-add package versions live-verified against PyPI this session, slopcheck-clean)
- Architecture: HIGH — every pattern cited traces to a specific file/line read in this session; the precedent-chain shape (resolveImage/resolveVerifierModel/resolveAgentIdentity) is directly reusable, confirmed by reading all three
- Pitfalls: HIGH for Go-side pitfalls 1-5, 7-9 (all confirmed by direct grep/read of the exact code that will break); MEDIUM for pitfall 6 (Python OTLP insecure-default behavior — documented parameter exists, exact default not conclusively pinned, mitigated by recommending explicit `insecure=True` regardless)

**Research date:** 2026-07-21
**Valid until:** 30 days for the Go-side findings (stable, internal codebase); 14 days for the Python package versions (OTel/OpenInference ecosystem moves ~weekly per this project's own `requirements.in` header discipline) — re-verify exact pins immediately before implementation if this research is consumed more than 2 weeks after 2026-07-21
