---
id: 260909-srx
mode: quick
status: complete
depends_on: 260909-sd1
---

# Inference endpoint preparation

Release cleanup is verified and committed. Continue the authorized sequence with anonymous, portable configuration and local tests. No cloud control-plane calls or resources; no customer identifiers in any repository artifact. Production vendor gates remain tied to live conformance evidence.

## Task 1 — Endpoint contract and fail-closed proxy configuration

- Document independent endpoint identity, protocol, model, credential binding, network policy, usage provenance, and capacity requirements. Describe the full dispatch integration sequence before widening API selection gates.
- Fix malformed upstream overrides falling back to public defaults. Validate unknown route names, URL shape, empty overrides, credentials/query/fragment in URLs and unsupported schemes before constructing any proxy, including routes without keys. Never include raw endpoint configuration in errors.
- Verify with adversarial parsing and routing tests; lint and unit gates.

## Task 2 — Local protocol probe and network path

- Add a bounded opt-in probe using the installed LangChain runtime to measure tool-call round trips and streaming. Require explicit endpoint/model; never default to a public API; keep credentials and raw responses out of reports. Distinguish protocol checks from full TIDE conformance and workload quality.
- Correct the credential sidecar's forward-proxy wiring and misleading egress comments. Add a transport-level proof of the upstream leg, plus pod/template checks. Do not claim enforcing-CNI proof from a localhost-only fixture.
- Validate locally using controlled fake servers before any live inference calls. Preserve existing production provider defaults and chart values.

## Task 3 — Evaluation and deployment preparation

- Write an anonymous local/OpenRouter/AWS runbook and staged acceptance matrix: protocol → actual planner/executor/verifier Jobs → representative coding quality → cost/concurrency → human promotion.
- Local: native Apple Silicon runtime, small quantized model and bounded context/parallelism. Cloud: AWS GPU serving evaluated as an isolated future deployment; no infrastructure actions. OpenRouter: explicit model/provider selection, credential isolation and actual usage accounting.
- Identify exact missing inputs for live calls and deployment privately; do not fill missing costs or results with estimates labelled as measurements. Leave live-only gates pending if their inputs are unavailable.

Definition of done for this preparation slice: tested fail-closed routing, runnable bounded protocol probe, documented endpoint integration and network gaps, anonymous deployment/evaluation guidance. Full dispatch endpoint support and live comparisons stay explicitly incomplete until the subsequent conformance-gated integration is implemented and exercised.

User-added research task: read the Cursor swarm economics and Bun Rust rewrite articles and inspect the local self-improvement lab. Produce source-grounded, anonymized recommendations mapped to current TIDE mechanisms, distinguish measured evidence from hypotheses, and incorporate applicable lessons into the evaluation contract. No edits to the lab or host agent configuration.

User-added design task: research MCP and memory as prerequisites for an eventual deployment. Produce an implementation-ready, portable design grounded in current protocol/SDK documentation, current TIDE seams, adopted memory patterns and experimental evidence. Keep the initial scope small; explicitly compare adapters, managed backends and storage options. Verify dependency/bridge feasibility in a temporary environment without modifying production lockfiles. Define isolation, provenance, deletion, recovery, cost and live acceptance gates. This addition authorizes research/design, not implementation or cloud provisioning of those capabilities.
