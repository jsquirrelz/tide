# MCP gateway adoption record

2026-09-10. **Conditionally adopt agentgateway v1.5.0 as the cluster MCP data plane.** The isolated spike demonstrated the authentication, tool isolation and networking needed to proceed with TIDE client integration. It did not complete production M0 or M1. No production API, dependency lockfile, Helm values or dispatch behavior changed.

Use a separately operated, private Deployment with explicit configuration first. The spike uses standalone configuration on Kubernetes, requiring no gateway controller or new cluster CRDs. The agentgateway controller/chart remains an optional platform choice, with its own version/CRD/upgrade qualification; it was not installed or tested. TIDE should consume a binding to an existing gateway, not own a second routing control plane.

## Pinned experiment

| Component | Pin / scope |
| --- | --- |
| Gateway | `ghcr.io/agentgateway/agentgateway:v1.5.0@sha256:bf2f339ef326d32def2aaeb44b1b4549801293c19b89e764a4228667d97d9896` |
| Gateway build | Git `fe6732474a96a0363dfb9822859af4e9bab360fa`, release build, Linux ARM64 |
| Kubernetes | Kind, Kubernetes 1.33.7; node digest in the runner |
| Network enforcement | Cilium 1.20.1, checksummed Helm chart; standard NetworkPolicy |
| MCP client | Official Python SDK 2.2.0; isolated full hash lock |
| Upstreams | Two independent TLS wire fixtures with different service credentials and overlapping tool names |
| Protocols | Explicit legacy initialization at `2025-11-25`; SDK auto discovery at `2026-07-28` with compatible upstreams |
| Caller identity | Ephemeral RS256 JWTs with issuer, audience, expiry, namespace, Project, role, dispatch and grant revision |
| Transport | Verified TLS on both legs, SSE tool replies, direct ClusterIP and permitted Squid CONNECT |

[Run the experiment](../hack/probe-mcp-gateway/README.md). The runner creates its own cluster and kubeconfig, retains local receipts outside the repository, and removes the cluster on exit. The fixture client image is deliberately separate from the production LangGraph runtime. The test signer is an ephemeral fixture, not an implemented workload identity issuer.

Upstream references: [v1.5.0 release](https://github.com/agentgateway/agentgateway/releases/tag/v1.5.0), [pinned configuration schema](https://github.com/agentgateway/agentgateway/blob/v1.5.0/schema/config.json), [JWT implementation](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/http/jwt.rs), [MCP federation implementation](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/mcp/handler.rs). Release source and running-image evidence take precedence over moving `latest` documentation.

## Observed acceptance

The complete lifecycle matrix passed **361 checks**: 44 checks per Project, repeated at baseline, with two gateway replicas, after gateway/upstream restarts, and after restoring grants and credentials; nine lifecycle/mount assertions. The one-command runner then passed all 361 again in a fresh cluster and removed it automatically. Repetition here exercises lifecycle states, not statistical confidence or model quality.

| Boundary | Observed outcome |
| --- | --- |
| Authentication | Missing/invalid signature, expired/missing-expiry, wrong issuer and audience denied. Future `nbf` denied after the explicit time policy described below. |
| Trusted scope | Wrong Project, namespace, role, dispatch or grant revision denied with 403. Caller-supplied Project/role headers could not override signed scope. |
| Catalog and calls | Project A discovered only `alpha_read`/`alpha_slow`; Project B only `beta_read`/`beta_slow`. Guessed cross-server and forbidden tool names denied independently of discovery. |
| Resources and prompts | Lists filtered to empty; direct requests for actual prefixed resource/prompt identities denied. |
| Both authentication legs | Valid caller JWT plus correct target-specific service credential succeeded. Replacing the alpha backend credential with an invalid value failed closed; restoration recovered. |
| Network bypass | From both client namespaces, direct upstream TCP connections timed out. Direct upstream CONNECT received Squid 403. Gateway requests succeeded directly and through Squid. |
| Protocol and timeout | Official SDK discovery/calls succeeded in both protocol modes. A slow call timed out and the client remained usable. This does not prove cancellation stopped upstream work. |
| Replicas/recovery | The full two-Project matrix passed with two stateless gateway replicas and after gateway plus upstream restarts. No stateful affinity or in-flight draining claim. |
| Revocation | After replacing the allowed grant revision and rolling gateway replicas, existing JWTs were denied for both Projects. Local runs observed 5.24 and 6.67 seconds including rollout; these are not a revocation SLO or a hot-reload bound. |
| Trust mounts | Gateway/upstream credentials were absent from client mounts; clients had no Kubernetes service-account token or evidence PVC. Actual TIDE workspace/evidence integration remains required. |

The tests deliberately use private TLS and no cloud resources or model calls. A read-only real third-party server and a real executor Job consuming its result are still required for M1.

## Confirmed findings and design consequences

**JWT claim presence is not sufficient.** With `requiredClaims` containing `nbf`, the unmodified v1.5.0 JWT policy accepted a token valid only an hour in the future (HTTP 200). The implementation constructs the JWT validator without enabling `validate_nbf`. The tested scope policy compensates using:

```cel
timestamp(int(jwt.nbf)) <= request.startTime &&
timestamp(int(jwt.exp)) > request.startTime
```

Combine that allow condition with the complete scope predicate. Missing fields, type errors and evaluation errors must deny. The corrected policy passed both permitted and denied cases. Preserve it until a newly pinned release passes the same regression. Built-in JWT mode also defaults to optional; set it to strict explicitly. This is an upstream integration footgun, not a deployed TIDE vulnerability.

**Federation couples availability and protocol versions.** Taking alpha offline caused Project B's shared catalog discovery to fail, despite B only having beta tool grants. The configured `failClosed` behavior is expected, but is unsuitable when unrelated integrations need independent availability. Use explicit routes/catalogs by permission and failure domain. Do not silently replace it with `failOpen`: an incomplete catalog must be distinguishable from a fully resolved required binding. Upstream discovery merges the intersection of protocol versions; mixed modern/legacy servers can cause SDK auto mode to choose legacy. Assert the negotiated version required by the binding and record it in receipts.

**Authorization does not imply schema enforcement.** A direct authorized `alpha_read` call with integer `key: 42` succeeded even though its advertised schema requires a string. The fixture deliberately accepts malformed arguments to test the gateway independently. The selected JWT/MCP authorization policies do not enforce that schema. Before enabling TIDE calls, validate against the approved schema in the client and qualify gateway-side schema/guardrail enforcement for direct callers. Result byte bounds must apply before SDK parsing; a discovery schema or a model prompt is not that boundary.

**SDK transport flags need verification.** The installed MCP SDK documents its own same-origin redirect handling; the HTTP client's `follow_redirects=False` does not disable that behavior. A production bridge must enforce its intended redirect policy at the actual transport boundary. The spike uses exact routes and tests no redirecting server; rejection of redirects and connection-time destination checks remain open acceptance work.

Malformed/unprefixed tool guesses returned HTTP 500, while valid but unauthorized tool/resource/prompt identities returned HTTP 400/MCP errors. No forbidden result was returned. The bridge must classify denial and malformed-input failures without treating every non-401 response as a retryable outage.

## Smallest next implementation slice

Follow-up: the [grant and credential foundation](mcp-grants.md) now implements operator catalog resolution, Project/role/tool narrowing, an immutable envelope snapshot, and dedicated RS256 issuance in shared Job admission. The [bounded client and production-claim qualification](mcp-client.md) now exercise a real deterministic executor Job. Independent argument validation and dispatch quotas failed qualification, so adoption remains conditional. The original spike claims below are historical fixture claims, not the production claim contract.

The [subsequent enforcement evaluation](mcp-enforcement-spike.md) retains agentgateway conditionally and recommends a narrow external ExtMCP adapter with trusted grant registration and a durable finite ledger. Evaluated OPA/Envoy/Kyverno/ContextForge/Limitador/AxonFlow options did not establish a complete drop-in solution. Component evidence is separate from the gateway enabling gates.

1. Resolve an operator-approved gateway binding and the intersection of Project/role/tool grants once into the dispatch envelope. Pin server aliases, expected protocol and schemas. Unknown or inconsistent configuration fails before dispatch.
2. Bind trusted workload identity to that immutable grant with a separate MCP audience and supported JWT mechanism. Implement issuance, short lifetime and revocation propagation; never accept self-asserted worker headers or reuse an inference token. The fixture proves custom-claim enforcement, not this identity lifecycle.
3. Qualify the implemented official SDK/LangChain bridge against a real third-party server. Bound discovery, pagination, schemas, responses and deadlines; disable unsolicited sampling, prompts/resources and mutation capabilities. Validate schemas at both required enforcement points and qualify redirects/SSRF.
4. Extend the existing Job/network configuration with only the approved gateway destination. Run a real executor Job against one approved read-only third-party HTTP server, preserving mandatory sandbox and protected Git/evidence boundaries. Include outage, result overflow and denied-call fixtures.

M0 remains open for production-issued claim qualification, measured revocation bounds and actual evidence integration. M1 remains open for the bounded bridge and real third-party executor proof. Distributed quotas, workload/performance/HA tests, stateful sessions and gateway-controller upgrades have not been qualified. Memory retains its own lifecycle and follows M1; live inference and M2–M3 remain deployment gates.
