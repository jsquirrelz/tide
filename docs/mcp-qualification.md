# MCP forwarding qualification and ledger selection

2026-09-10. **Use a Kubernetes-backed finite grant ledger for the initial implementation. Keep agentgateway conditionally adopted.** Both counter primitives met the initial experimental envelope; Kubernetes avoids adding a database lifecycle at this scale. The adapter and production ledger are not implemented. Microsoft Learn exposes two compatibility gaps, so no real-server or production gate is approved.

This follows the [three-way review](mcp-enforcement-review.md). Reproducible local runners are in [the component probe](../hack/probe-mcp-enforcement/README.md). They add evidence to the proposal, not an installation surface.

## Forwarding evidence

Pinned agentgateway v1.5.0 ran against a real ExtMCP fixture and an HTTP upstream that captured anonymous requests. Fourteen expected observations passed; the fifteenth record explicitly marks production BLOCKED.

| Boundary | Observed result | Qualification limit |
| --- | --- | --- |
| Processor ordering | A later processor changed approved arguments and the upstream received the mutation. Moving the validating processor last denied that mutated call without forwarding. | Production config must reject later semantic mutators; no deployed exploit is claimed. |
| Header isolation | Filtering ExtMCP headers still allowed caller tenant and arbitrary scope headers upstream. Full backend header replacement retained trusted tenant/auth values and removed caller scope, cookies and Host authority. | The tested allowlist is for one stateless fixture. Per-server transport headers/session semantics need qualification. |
| Processor outage | An unavailable fail-closed processor produced no upstream call. | Fixture RPC is h2c; authenticated service identity remains an implementation gate. |
| Request bytes | An 8 KiB argument was rejected with HTTP 413 under a 4 KiB route cap. | Fixed route cap; not dynamic per-grant enforcement. |
| Response bytes | A 16 KiB text result under a 4 KiB response cap failed with HTTP 500. | Proves downstream rejection, not a bound on every earlier upstream parser/allocation. |
| Deadline and retries | A three-second upstream call failed in about one second with HTTP 504. One upstream 503 caused exactly one forward. | Cancellation does not stop remote work. |
| Request concurrency | `frontendPolicies.http.maxConcurrentRequests: 2` admitted two of eight concurrent HTTP/1 requests; six received HTTP 503. | Per bind/replica active-request bound. HTTP/2 and a complete replica ceiling still need runtime qualification. |
| Remote execution | A second batch after gateway timeouts overlapped the first batch's remote work, reaching four simultaneous upstream operations despite two gateway slots. | Gateway slots cannot promise a physical remote-work bound without an upstream lifetime/cancellation contract. |

Use the existing [frontend concurrency setting](https://github.com/agentgateway/agentgateway/blob/v1.5.0/schema/config.md) rather than adding a distributed semaphore. `backend.poolMaxSize` controls retained idle connections, not active work. Qualify a bounded maximum replica count and distinguish active gateway requests from remote operations. Upstream work that ignores cancellation remains under the upstream service's resource/lifetime controls and the finite admission budget.

The tested backend transformation replaces all headers from trusted configuration. It is distinct from the processor's header allowlist. Production routes must retain exact approved tool/backend identity, prohibit later body/authority mutation and retries, and prove the actual upstream request. These HTTP/h2c component tests do not replace the earlier TLS/JWT/Kind/Cilium evidence or full combined-path tests.

## One real server assessed

The public [Microsoft Learn MCP server](https://learn.microsoft.com/en-us/training/support/mcp) documents free, unauthenticated access to documentation search/fetch tools. The probe made one initialization, one initialized notification, one discovery and one fixed anonymous documentation search. No model API, account credentials or private query was used. Live metadata and result content remain in private temporary evidence, outside the repository.

Observed on this date:

- The server negotiated `2025-06-18` after a `2025-11-25` request. TIDE currently grants only `2025-11-25` and `2026-07-28` for the gateway leg. Direct replay correctly failed grant validation. The upstream and gateway protocol legs must be qualified separately; this does not by itself prove a gateway translation failure.
- Discovery exposed three tools; the selected documentation search tool had an input object schema and an output schema. One live call returned finite SSE with text content, about 40 KiB including framing.
- Offline replay with a synthetic supported gateway handshake reached the actual SDK discovery path and failed with `mcp unpinned output schema`. No tool call escaped that failure. Output schemas remain deliberately unsupported by the current grant/client contract.

**This server is not yet a qualified TIDE integration.** Preserve the schema and add an explicit pinned output-schema contract, with structured-result validation and cross-language parity, before enabling it. Prove the actual gateway's protocol negotiation and filtered discovery against this server, then run the full manager/Job path. Do not strip output schemas or silently broaden protocol acceptance to make the probe pass. The current fixed fixture's 4 KiB response ceiling also needs an explicitly approved larger route class for this server.

## Bounded store comparison

The initial experimental envelope is 32 active dispatches, 20 calls per dispatch, five-minute validity, a 32-call burst and 10 sustained admissions/second. The sustained p95 selection target is 250 ms. Each store handled 320 measured calls over 32 seconds, with a concurrent ConfigMap read/update loop. This is a modest selection workload, not a production capacity claim.

The first isolated timing pass produced:

| Primitive | Sustained admission p95 | Concurrent API-loop p95 | Contended admissions |
| --- | ---: | ---: | ---: |
| Kubernetes `resourceVersion`-conditional status update | 37.72 ms | 25.04 ms | Exactly 2 of 32 |
| PostgreSQL committed conditional debit | 11.75 ms | 18.78 ms | Exactly 2 of 32 |
| API loop without ledger traffic | — | 19.05 ms | — |

PostgreSQL was faster in the sustained sample; both met the stated selection target. Timings include client/network effects: Kubernetes uses TLS, PostgreSQL loopback TCP; burst figures include connection establishment. The control probe is not the real TIDE reconcilers. A subsequent correctness run added status-removal, irreversible-revocation and separate registrar/policy RBAC checks; its timing samples are not used for the table because another local fixture overlapped part of that run.

**Choose Kubernetes for this initial envelope.** It supplies adequate measured latency and existing persistence operations without a separate database, password rotation or migration/backup service. Implement one backend. Reconsider PostgreSQL if representative controller workloads, higher admitted traffic, contention or availability requirements invalidate this choice; do not build a storage abstraction for hypothetical migration.

The experimental CRD was CLI-scaffolded outside the production API. Its immutable spec holds digest, finite limit and absolute expiry. Status holds monotonically increasing `spent` and irreversible revocation. Conditional writes prevent lost debits; CEL rejects refill, registration changes, status removal and reversal of revocation. RBAC permits the policy principal to read/debit, denies registration/deletion, and denies the registrar status writes. Missing, wrong, expired and revoked grants deny. Production still needs the authoritative snapshot/schema identity, authenticated manager registration, size/retention bounds and generated API integration.

The service must use bounded retries, connection pools, request deadlines and conservative clock handling; an uncertain write consumes capacity without a free pass. Check absolute validity again after persistence before returning pass. Preserve fresh Job admission candidates and idempotent retries of the same registration. Retention must outlast every usable credential. Restoring etcd can restore spent capacity, so the [reviewed recovery fence](mcp-enforcement-spike.md) must stop issuance, registration and forwarding and invalidate or wait out old authority before reopening. Kubernetes storage is not a recovery exemption.

## Next implementation slice

1. Add the smallest pinned output-schema contract and qualify both protocol legs for the selected read-only server. Preserve mandatory client transport, sandbox and evidence boundaries.
2. Scaffold the production grant ledger and implement the narrow authenticated ExtMCP adapter plus trusted manager registration. Use the existing Go validator and fresh-candidate admission seam.
3. Qualify the combined route with TLS/identity/CNI, parser/resource bounds, HTTP/2 and multiple replicas; capture upstream request contents and counts. Cover registration/Job retries, expiry/revocation and restart/restore fencing.
4. Complete real manager → executor Job → gateway → third-party M0–M1 evidence. Memory M2 and workload/live inference M3 follow independently.

No cloud resources or account operations occurred. All owned local containers, networks, data volumes and Kind clusters were removed. Application code and generated production manifests remain unchanged; 46 existing MCP-client regression tests passed. Live-model and deployment authorization remain separate.

## Output-schema and actual protocol follow-up

Pinned output schemas are implemented in the Go catalog/grant and Python bridge (`83bfa1be`). The schema/digest pair is optional, included in the grant identity, and checked at every discovery. Pinned tools require valid `structuredContent`; the model receives only its validated JSON representation. Companion text cannot substitute for it. Existing text-only tools retain their contract. Both languages reject regex and header-mapping schema keywords (F-51). This implements the [MCP structured-result contract](https://modelcontextprotocol.io/specification/2025-11-25/server/tools#output-schema) within TIDE's narrower bounded subset.

A subsequent disposable Docker experiment used pinned agentgateway v1.5.0, dedicated verified TLS, the actual production `GatewayTransport`/`MCPBridge` and the locked official SDK against the same public documentation server. The gateway returned **`2025-06-18`**, as did the earlier direct upstream assessment. There is no protocol translation. That exact version is now explicitly accepted in Go/Python; negotiation must still equal the granted version. Other older/unknown versions remain denied.

The final run passed four observations: actual gateway initialization, filtered single-tool discovery with both schemas, a public documentation search producing ten validated results (19,522 JSON bytes), and denial of a known ungranted tool. The gateway hides that tool as unknown with HTTP 400. A fixed 128 KiB response route class was used, with request bytes/deadline/retry and active-request caps. An intermediate harness assertion expected HTTP 403 and was corrected after reading gateway logs; the denial was effective. Initial local certificate fixtures failed strict TLS until their authority identifiers were corrected. No TLS verification was relaxed.

This is compatibility evidence, **not production enablement**. Schemas were selected from live metadata solely for this fixed anonymous probe, with opaque fixture digests; no operator catalog/image was promoted. Gateway authentication, ledger enforcement, CNI, real manager admission and a Job were outside this run. Public content and ephemeral certificates remain outside Git. All owned Docker containers/networks were removed. The prior Go suite and 545 Python tests passed for the output contract; the protocol extension additionally has focused Go/SDK regression coverage. Use `hack/probe-mcp-enforcement/protocol.py` to reproduce; inspect `compatibilityPassed` separately from the always-blocked production gate.
