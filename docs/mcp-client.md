# Bounded MCP runtime client

The Python runtime consumes the [resolved MCP grant](mcp-grants.md), discovers the selected tools through the shared gateway, and exposes them to the existing LangGraph role. Reducers remain tool-free. This is implemented and fixture-tested; **production image qualification and M0–M3 remain open**. The separate policy service and finite ledger are now implemented; their complete deployment path still needs qualification.

## Runtime behavior

One dispatch owns one official MCP SDK connection and one event-loop thread. The synchronous agent calls the SDK through an AnyIO blocking portal; the connection and thread close when the agent returns or fails. Tool calls serialize within that dispatch. Waiting for another call is included in the operation deadline. This does not introduce a cross-Job pool or shared principal cache.

The bridge pins `mcp==2.2.0`, `httpx2==2.12.0`, `httpcore2==2.12.0` and `jsonschema==4.26.0` in the hashed runtime lock. Existing inference HTTP/model pins remain unchanged. The official SDK supports both the selected legacy `2025-06-18`/`2025-11-25` handshake and current `2026-07-28` mode; the bridge checks the negotiated result. See the [official SDK](https://github.com/modelcontextprotocol/python-sdk/tree/v2.2.0).

The SDK performs protocol operations. A small transport using public httpcore interfaces enforces:

- The exact granted HTTPS URL for every request. No redirects, ambient proxies, OAuth discovery or alternative endpoints. MCP uses direct private Service egress; an installation must explicitly permit it in CNI policy.
- Connection-time DNS resolution with numeric dialing and the original TLS hostname/SNI. Every returned address must be private and must not be loopback, link-local, multicast, unspecified, reserved or IPv4-mapped IPv6. Mixed allowed/denied answers fail. Cluster DNS and CNI remain responsible for binding that private address to the approved Service; this is not certificate-free Service identity or DNSSEC.
- A dedicated CA bundle, TLS verification, no HTTP compression, no transport retries and no connection reuse. Failed connection attempts do not silently try a different destination.
- Raw finite response bounds before SDK JSON/SSE parsing: discovery/control responses at most 1 MiB, `tools/call` responses at most the grant's `maxResultBytes`. The latter includes JSON/SSE framing, not just displayed text. Oversize and non-success HTTP responses fail; no truncated success.
- An absolute connection/discovery deadline and per-call deadline, plus a finite HTTP request budget. Background GET streams, resumption GETs and unsolicited server streams are unsupported. A server that keeps a response stream open after its result is not compatible with this finite-response slice; it times out.

Discovery is uncached and revalidated before each invocation. At most eight pages, 32 selected tools and 16 KiB per schema are allowed; repeated/oversized cursors, missing/extra/renamed tools and schema changes fail. Discovered descriptions never enter the system prompt or grant additional tools. Tool names must not collide with the role's existing tools.

The current schema subset accepts object schemas under JSON Schema 2020-12. It rejects references, alternate dialects, header-mapping annotations and backtracking regular-expression keywords (`pattern`, `patternProperties`). Regex rejection prevents an argument from trapping synchronous validation outside an async deadline. Input and optional output schemas share these restrictions in manager admission and the client. An output schema and its digest must be supplied together; discovery must preserve both presence and structure.

Go-issued grant/schema digests are carried as opaque identities. The client does not claim a Python reserialization reproduces Go's numeric spelling or raw-schema ordering. Live schemas compare sorted JSON structures to the pinned schema; their digest alone never authorizes a request. Authority remains the manager-issued signature and gateway policy.

Arguments are checked locally and limited to 16 KiB before a call. The bridge uses `client.session.call_tool` with input-required and extension continuations disabled; it does not run the SDK's automatic multi-round driver. For tools without an output schema, nonempty text is returned and unpinned structured data fails. For tools with an output schema, `structuredContent` must be an object conforming to that pinned schema; the model receives its JSON serialization. Companion text is ignored so contradictory unvalidated text cannot substitute for the validated result. Empty companion text is permitted; text-to-JSON fallback is not. Errors, images/resource links and oversize results fail. Embedded URLs are never fetched. Returned text is untrusted context. A failed call poisons the dispatch so an agent cannot turn an ignored tool failure into successful completion. No call retries or token refresh are added; remote cancellation does not prove the upstream action stopped.

## Evidence and confidentiality

`mcp-receipts.json` is written next to the dispatch envelope on both success and agent failure. It contains at most the grant's call count: dispatch/grant identity, approved tool/input-schema identity, optional output-schema identity, outcome and duration. No bearer, raw arguments, result text or result-content hash is written there. Existing role result handling, deterministic commits and protected command/evidence boundaries remain in place.

The model necessarily sees approved results, and existing private inference/tracing paths may carry tool messages. Metadata-only receipts do not imply that model context or the private telemetry store contains no tool data. Keep ordinary environment/Job dumps disabled. The sandbox clears the MCP bearer from command children; the Kubernetes Job/Pod specification remains a credential-access boundary.

## Qualification and known blockers

Run the local experiment with:

```sh
TIDE_MCP_QUALIFY=1 bash hack/probe-mcp-gateway/run.sh
```

It builds the actual runtime, creates an isolated Kind/Cilium cluster, uses the production Go issuer with disposable keys, runs a deterministic executor through the gateway, and removes its cluster. Receipts and credentials stay in a private temporary directory. The executor uses its real entrypoint, LangGraph tools, official SDK, TLS transport, declared-output check, deterministic commit and Bubblewrap. The model is a local deterministic test double; this proves integration, not model quality. The test Job is rendered by the qualification harness; shared production admission has separate Go coverage and is not exercised against a live manager by this experiment.

The initial client qualification, before the policy service was implemented, produced **84 records: 81 passing checks and three failed enabling-gate observations**. The actual executor read the fixture result, wrote `result.txt`, committed it and passed command-token/evidence/Git isolation probes. Production claim denials passed with two replicas; direct upstream TCP and forward-proxy bypass were denied. Revision revocation after rollout took 2.51 seconds; old signing-key rejection after trust replacement took 2.54 seconds. These are single local observations, not SLOs or a full overlapping-key rotation proof. All owned clusters were removed.

An experiment may exit successfully while recording failed enabling gates. Read `gate_decision`, not merely the runner exit code. The production gateway remains **BLOCKED**:

1. agentgateway v1.5.0 alone forwards an authorized tool's invalid arguments. Its MCP authorization context is constructed from a resource identity; `mcp.tool.arguments` in the schema documentation is not evidence of argument availability in that context. The implemented ExtMCP policy service now validates the registered schema before forwarding; complete route qualification remains required.
2. Native gateway rate limits do not establish a shared dispatch ledger across replicas/restarts. The implemented Kubernetes ledger commits a conditional finite debit before each Pass. Qualify it together with CNI, the actual manager/Job path and recovery fencing before enablement.
3. A real approved third-party server, full manager-to-Job admission integration, upstream cancellation/restart behavior for the bounded client and representative workload evidence remain required. The public [Microsoft Learn MCP server](https://learn.microsoft.com/en-us/training/support/mcp) has now been [assessed with a bounded live call and offline replay](mcp-qualification.md): it returns protocol `2025-06-18` and an output schema. Pinned output schemas and the explicit legacy version are now supported. An actual TLS gateway/production-bridge probe passed filtered discovery, one public search and structured-result validation; full TIDE integration remains unqualified. The gateway propagates the older version rather than translating it.

The [external enforcement evaluation](mcp-enforcement-spike.md) found no complete off-the-shelf fit among the evaluated candidates. The [adversarial review](mcp-enforcement-review.md) retains a narrow ExtMCP adapter and trusted finite ledger, with explicit forwarding boundaries and store selection based on evidence. The [follow-up qualification](mcp-qualification.md) records compatibility and enforcement results. The source now includes a separate authenticated Go policy service, Kubernetes ledger, trusted registration before signing, and expired-entry collector. See [deployment inputs](../config/mcp/README.md); default installations do not enable the service. Memory remains a separate service and lifecycle.
