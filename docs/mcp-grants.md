# MCP dispatch grants

The manager resolves operator-approved MCP bindings, registers an immutable finite grant in Kubernetes, and then issues short-lived dispatch credentials through the shared Job admission path. The [bounded Python client](mcp-client.md) consumes these envelopes. A separate authenticated ExtMCP policy service validates arguments and commits each admission against that ledger. **Production image qualification and M0–M3 remain open**; see the [qualification evidence](mcp-qualification.md).

## Request and authority

A Project can request names, roles and tools only:

```yaml
spec:
  mcp:
    gatewayRef: shared-tools
    servers:
      - server: documentation
        roles: [executor]
        allow: [read]
```

The Project cannot introduce a URL, credential, signing key, schema, image qualification or operator permission. An absent request disables MCP. A valid request that omits the current role gives that role no tools or credential. Reducer dispatches cannot receive MCP tools. Invalid requests fail even on roles with no selected tools; authorization errors are not optional outages.

The operator catalog is a JSON array of bindings. Each binding requires:

| Field | Contract |
| --- | --- |
| `name`, `revision` | Binding identity and policy revision. |
| `url` | Exact HTTPS route at `<service>.<namespace>.svc.cluster.local`, port 443 or 8443. No userinfo, query, fragment, escaped path or traversal. Custom cluster DNS suffixes are not supported in this slice. |
| `protocol` | Exactly `2025-06-18`, `2025-11-25` or `2026-07-28`; the client verifies the exact negotiated version. |
| `caSecretName` | Namespace-local Secret containing `ca.crt`; only that key is mounted in the worker. |
| `runtimeImages` | Explicitly qualified image references pinned by SHA-256 digest. A tag is insufficient. |
| `tools` | Entries containing `server`, `name`, `readOnly: true`, `inputSchema`, and `schemaDigest`, with an optional paired `outputSchema` and `outputSchemaDigest`. Read-only is an operator attestation, not a server annotation. |
| `permissions` | Exact `namespace`, `projectUID`, `role`, and gateway-visible `tools` such as `documentation_read`. No wildcard identities. |
| `limits` | `maxCalls` (1–64), `maxResultBytes` (1–1,048,576), `timeoutSeconds` (1–60). The client enforces all three; the ledger independently bounds total admissions. Gateway route byte/deadline/active-request caps require separate configuration and qualification. |

Use one route/catalog per intended permission and failure domain. Combining unrelated upstreams in one gateway catalog still couples discovery availability; naming two TIDE bindings does not change the gateway's actual routing configuration.

Catalog size is limited to 1 MiB, 16 bindings, 32 tools per binding, 128 permission entries per binding and 16 runtime images. Requests allow eight servers, three roles and sixteen tools per server, with at most 32 tools selected per dispatch. Server aliases cannot contain underscores; tool names preserve their approved spelling and the gateway-visible name is `server + "_" + name`. Duplicates and ambiguous JSON keys fail.

Schemas are at most 16 KiB, with bounded nesting. They must be object schemas valid under JSON Schema 2020-12. Reference-bearing schemas, custom dialects, regex keywords and `x-mcp-header` annotations are unsupported; external schema loading is explicitly disabled. `internal/mcp.SchemaDigest` computes SHA-256 over the decoded schema serialized by Go's JSON encoder (sorted object keys, original numeric representations). Use that function to produce catalog digests; this is not an RFC 8785 canonicalization claim. Admission checks both schemas for validity and digest equality. Output schema bytes participate in the immutable grant digest; absence remains compatible with existing text-only tools. It does not validate future tool invocation arguments or live server schema drift.

## Manager configuration

All five variables are required together; absent configuration leaves MCP disabled:

- `TIDE_MCP_CATALOG_FILE`: read-only operator catalog file.
- `TIDE_MCP_SIGNING_KEY_FILE`: dedicated RSA private key PEM, 2048–4096 bits; manager only.
- `TIDE_MCP_ISSUER`: exact HTTPS issuer identifier configured at the gateway.
- `TIDE_MCP_KEY_ID`: key ID configured in the gateway's public JWKS.
- `TIDE_MCP_LEDGER_NAMESPACE`: dedicated namespace holding MCPGrant registrations, with the manager bound to the registrar role.

Startup rejects incomplete or invalid configuration without echoing private values. Keys are loaded at startup; key rotation requires manager restart and coordinated gateway trust. `Issuer.JWKS()` exports only the corresponding public key for platform provisioning; TIDE does not publish JWKS or edit gateway configuration automatically. Signing uses [golang-jwt v5.3.1](https://pkg.go.dev/github.com/golang-jwt/jwt/v5@v5.3.1). Schema validation uses [jsonschema v6.0.3](https://pkg.go.dev/github.com/santhosh-tekuri/jsonschema/v6@v6.0.3).

The catalog is reopened and validated at every admission. Replace files atomically. A normal ConfigMap volume has Kubernetes propagation latency; a `subPath` mount does not update. No catalog watcher or hot-reload SLO is claimed. A Project request change is read through the uncached API reader; stale controller inputs fail before Job creation. Project deletion/recreation changes its UID and cannot inherit the old permission.

The fixed chart values contract has not changed. The generated MCPGrant CRD is included in chart generation; the policy image, dedicated namespace/roles and deployment inputs are described in [config/mcp](../config/mcp/README.md). The service is not enabled by the default installation. Platform deployment wiring remains separate work. Keep all real catalogs, credentials, identities and deployment configuration outside the public repository.

## Envelope and credential lifecycle

Admission checks the Job/envelope role and parent identity, current Project UID/request, operator permissions, qualified runtime image, deadline and trust bundle. It resolves only selected tools into `EnvelopeIn.mcp`, carrying gateway route/revision, protocol, Project/role, a fresh dispatch nonce, limits, pinned schemas and a content digest. The nonce distinguishes deletion/recreation of a deterministic Job name. Existing Jobs return `AlreadyExists` without issuing replacement credentials. Failed admission or Create leaves the caller's retry object unchanged.

Before signing, the manager uses an uncached Kubernetes client with registrar permissions to create the immutable snapshot and its original validity interval. Registration is idempotent for that exact content/window; it never writes status or refills capacity. Registration failure prevents Job creation. Failed Job creation can leave an unused entry for later expiry collection; retry candidates receive fresh nonces. Existing Jobs never receive replacement credentials.

The manager signs RS256 JWTs with a separate `tide-mcp` audience. Claims include `iss`, `aud`, `sub`, `iat`, `nbf`, `exp`, `jti`, `namespace`, `project` (Project UID), `role`, `dispatch`, `gateway`, `revision`, `grant` (snapshot digest), and the selected `tools`. Caller-supplied headers do not establish identity. The issuer is an internal manager component with no workload-accessible issuance endpoint.

The policy service requires verified gateway mTLS with an exact configured URI SAN, independently verifies the JWT, retrieves the registered snapshot, validates the native tool arguments, and conditionally increments `status.spent` before returning a bare Pass. Missing, mismatched, exhausted, revoked or expired entries deny. Conflict retries are bounded; uncertain writes receive no pass or refund. Repeated RPC IDs consume separate admissions. The policy account cannot create or delete grants. A separate bounded collector removes entries only ten minutes after expiry; entries have no Job/Project owner reference. The 2,048-object quota bounds retained entries and blocks registration when full or uninitialized.

Only the worker receives `TIDE_MCP_TOKEN` and `TIDE_MCP_CA_FILE`. The bearer is not stored in the envelope, annotations, workspace/evidence PVC or another container's environment. Upstream service credentials and the MCP signing key never reach the worker. **Kubernetes readers of Job/Pod specifications can read the bearer**, and child processes may inherit it. The token is intentionally usable by the untrusted worker; gateway policy must enforce its narrow authority independently. Ordinary logs must never dump runtime environments or Job specifications containing credentials.

Job `activeDeadlineSeconds` must be positive and at most 300 seconds, including the existing wall-clock grace. Token lifetime equals that deadline from admission time; scheduling and initialization consume it. There is no refresh or lifetime extension. Longer Jobs fail admission until an independently designed renewal lifecycle exists. Expiry is an authorization failure, not permission to fall back to direct upstream access.

Removing catalog permissions stops new credentials once the manager observes the change; it does not automatically revoke existing ledger entries. A trusted operator can irreversibly set a grant's `status.revoked` to reject subsequent debits. Otherwise tokens expire at most 300 seconds after issuance, assuming gateway expiry enforcement and bounded clock error. Policy excludes the first and last second of validity conservatively. Revocation or expiry cannot undo an already committed admission or stop remote work. The five-minute lifetime is a credential bound, not a measured revocation SLO. Restore fencing and coordinated trust rotation remain required; see [deployment inputs](../config/mcp/README.md).

## Required gateway policy and remaining gates

The gateway must independently validate signature, exact issuer and `tide-mcp` audience, strict JWT mode, and the required claims. In v1.5.0, `requiredClaims` recognizes only `iss`, `aud`, `sub`, `exp` and `nbf`; use authorization expressions for custom claim presence/value checks. The adapter separately verifies every registered grant identity. Preserve the v1.5.0 time workaround:

```cel
timestamp(int(jwt.nbf)) <= request.startTime &&
timestamp(int(jwt.exp)) > request.startTime
```

Combine time validation with the approved namespace/Project UID/role, route-specific `gateway` and current `revision` policy. Authorize every tool invocation against the signed `tools` list using its full server alias and tool name; filtering discovery alone is insufficient. Do not accept inference tokens, forward the worker token upstream, or grant prompts/resources/sampling/elicitation implicitly. The `grant` claim is a snapshot digest, unlike the spike fixture's literal revision claim. Platform configuration must follow this production claim contract, not copy the fixture policy unchanged.

Set `jwtAuth.preserveToken: true` and allow only `authorization` into the authenticated ExtMCP request. Otherwise v1.5.0 strips the verified token before the adapter and every call denies. Full backend header replacement must then remove that worker bearer and install only the approved upstream headers/credential. Token preservation for the policy check is not permission to forward it upstream.

Still required before enabling the shipped runtime:

1. Qualify the [implemented bounded SDK client](mcp-client.md) against the approved third-party schema and deployment network. Its finite-response, bounded schema/result subset is narrower than the entire MCP specification.
2. Qualify the implemented ExtMCP service and ledger in the complete route: final processor ordering, authenticated service identity, full upstream header replacement, parser/resource bounds, HTTP/2, replica ceilings and fail-closed outages. Agentgateway alone still does not provide the argument-schema or finite dispatch-budget controls.
3. Actual executor Job evidence through the gateway, Cilium and forward-proxy allow/deny proof, and one approved real read-only third-party server.
4. Measured revocation/rotation and lifecycle behavior, then the independent memory M2 and workload M3 gates.

The foundation adds no new egress permissions. Neither a Service URL nor a read-only attestation establishes a network or side-effect boundary by itself. Existing mandatory sandbox and protected Git/evidence mounts remain in force.
