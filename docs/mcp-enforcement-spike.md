# MCP enforcement adoption decision

2026-09-10. **Retain agentgateway as the conditional data plane. None of the evaluated off-the-shelf combinations meets TIDE's complete enforcement contract.** Proceed with a narrow external ExtMCP adapter and a pre-registered durable dispatch ledger. Reuse the existing Go JSON Schema validator and PostgreSQL transaction machinery. This is a proposed implementation slice, not a shipped service or M0/M1 approval.

The missing work is specific: authorize the immutable grant, validate arguments against its approved schema, and atomically consume one admission before forwarding. It does not require another MCP gateway, a TIDE MCP server, a general policy language, or a new memory architecture.

## What the gateway interface supplies

The pinned agentgateway v1.5.0 ExtMCP API supplies method, native backend names, raw JSON `params`, selected headers and configured CEL metadata. It supports pass, deny and mutation. It is a different gRPC service from Envoy `ext_authz`; protocol-compatible processors must implement `agentgateway.dev.ext_mcp.ExtMcp`. [Wire contract](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/protos/proto/ext_mcp.proto).

Use request-phase `tools/call` processing with explicit `failClosed`. Unknown methods bypass an unmatched processor, so the surrounding gateway policy must independently deny unsupported capabilities. Supply identity through validated JWT metadata and an authenticated gateway-to-processor connection. Forward no bearer or ambient headers unless a defined verification contract needs them: an empty header allowlist currently forwards all headers. [Processor configuration](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/mcp/guardrails/mod.rs).

The proposed processor returns only pass or deny. Mutation can change an already-authorized tool identifier or arguments without repeating gateway RBAC. Avoiding mutation makes the approved-schema/identity boundary much easier to verify. Native tool name and backend alias must be checked together. Never authorize by a caller-supplied flattened name alone. [Processor implementation](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/mcp/guardrails/client.rs).

## Candidates and evidence

| Candidate | Useful capability | Decision for this contract |
| --- | --- | --- |
| OPA Envoy plugin 1.20.2 | Adopted Rego authorization service; simple required/type/additional-property schema cases passed locally. | Not a drop-in ExtMCP service: actual gRPC call returned `UNIMPLEMENTED`. The schema builtin accepted an extra property forbidden by `unevaluatedProperties`, even with an explicit 2020-12 dialect. Do not substitute it for TIDE's validator or strip the dialect to make it pass. |
| Kyverno Authz, source `ea97bef…` | CEL policies, HTTP/Envoy authorization and MCP argument helpers. | Inspected server registers Envoy Authorization, not ExtMCP. Argument accessors are not complete approved-schema validation or a durable dispatch counter. No live Kyverno qualification performed. |
| AxonFlow 9.8 documentation | Documents a native ExtMCP adapter and centralized governance. | Adapter requires the Enterprise source/build. Not selected as an OSS default; no license, hosted trial or credentials were requested. Its advertised governance is not evidence of TIDE's exact dispatch-budget semantics. |
| Envoy rate-limit service `8fe6ea42` + Valkey | Two real limiter processes shared a counter; 16 concurrent calls admitted exactly two. Limiter restart retained exhaustion. | A window boundary admitted another call for the same dispatch. An unknown descriptor was allowed. Losing the disposable store and reconnecting the limiter reopened an exhausted dispatch within the same window. Useful for traffic smoothing, insufficient as the hard ledger. |
| Limitador 2.3.1 | Envoy RLS with shared Redis storage; counter TTL starts on first increment. | A TTL longer than token validity could avoid the wall-clock rollover problem, unlike Envoy's fixed calendar buckets. Missing counters are still created by invocation; state-loss recovery and authenticated grant registration remain unresolved. Source review only, not a runtime rejection of every possible configuration. |
| ContextForge / CPEX plugins | Alternative gateway and plugin framework, including shared rate limiting. | Changing gateways would introduce another catalog/authentication lifecycle without establishing the required ledger. The inspected limiter replenishes counters; its outer Python exception handler returns an allowing result even if the core was configured to fail closed. No deployed TIDE exploit or full ContextForge runtime test is claimed. |

Primary candidate references: [OPA adapter source](https://github.com/open-policy-agent/opa-envoy-plugin/tree/6090d6e08dad8557a348e8cab5c6a31414715fe6), [OPA schema builtin](https://github.com/open-policy-agent/opa/blob/v1.20.2/v1/topdown/jsonschema.go), [Kyverno server](https://github.com/kyverno/kyverno-authz/blob/ea97befa33fdac0a7138ab639f7e26c00e404321/pkg/authz/envoy/server.go), [AxonFlow integration](https://docs.getaxonflow.com/docs/integration/agentgateway/), [Envoy counter keys](https://github.com/envoyproxy/ratelimit/blob/8fe6ea421048bdb2a8873d5f676b3f6eac76a997/src/limiter/cache_key.go), [Limitador counter scripts](https://github.com/Kuadrant/limitador/blob/08d8e63cd70f1f3b104a06f5b7e6c9a24ebc4210/limitador/src/storage/redis/scripts.rs), [CPEX limiter wrapper](https://github.com/IBM/cpex-plugins/blob/868c658a76b71eefe612f216f23d64098c369bbd/plugins/rust/python-package/rate_limiter/cpex_rate_limiter/rate_limiter.py) and [limiter configuration](https://github.com/IBM/cpex-plugins/blob/868c658a76b71eefe612f216f23d64098c369bbd/plugins/rust/python-package/rate_limiter/README.md). These are bounded evaluations, not a claim that no suitable product exists anywhere.

An additional agentgateway footgun matters even with a better RLS: failed descriptor, cost or limit-override expressions are skipped. When none remain, the request proceeds without contacting the service; `failClosed` does not change that path. Validate all required identity/limit fields separately before rate limiting. [Pinned implementation](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/http/remoteratelimit.rs).

## Smallest implementation that closes the gaps

```mermaid
flowchart LR
    A[Manager admission] -->|register immutable grant| P[ExtMCP policy service]
    A -->|issue token after registration| J[TIDE Job]
    J --> G[agentgateway]
    G -->|check tool call| P
    P -->|validate and debit| D[(Dispatch ledger)]
    P -->|pass or deny| G
    G -->|only after pass| U[Third-party MCP server]
```

**Registration is a trusted control operation.** Current JWTs contain the grant digest and selected names, but not argument schemas or `maxCalls`. A digest alone cannot supply those values. Manager admission must register the immutable snapshot, absolute token expiry and initial budget before issuing a usable token or creating the Job. The registration endpoint accepts only the manager's authenticated identity. Workers and gateway callers cannot register, refill or extend grants. Re-registering the identical dispatch must preserve spent capacity; a conflicting snapshot must fail. Job-create failure can leave an unused row that expires naturally. This extends the shared admission seam; it must not introduce a separate resolver in each controller.

**Validation reuses an adopted library already in TIDE.** The existing `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3` supports 2020-12; manager catalog validation already disables external schema loading. Extract/reuse the bounded schema contract and qualify parity with Python. The service must enforce the approved subset, input/depth/byte limits, native server/tool identity, issuer/audience/time/scope/revision and grant digest. Never load schema from the invoking worker, fetch remote references, trust a schema discovered during the call, or cache an allow decision. [Validator](https://github.com/santhosh-tekuri/jsonschema/tree/v6.0.3).

**Budget means a finite total, not a rate.** Store one row per issuer/dispatch with immutable snapshot identity, remaining count, expiry and revocation. A conditional update decrements only an active matching row with capacity. Return pass only after its transaction commits durably. Missing, expired, revoked, mismatched or exhausted rows deny. The invocation path cannot insert rows. No refund after pass: a timeout or lost reply can waste a slot, which is preferable to allowing extra upstream attempts. Reusing a JSON-RPC request ID must not produce a free second pass. Disable gateway/upstream retries and hedging so one admitted call cannot cause several forwards.

This update is a narrow use of PostgreSQL's concurrency semantics: competing updates wait and re-evaluate their conditions against the updated row. The [local SQL fixture](../hack/probe-mcp-enforcement/ledger.sql) tests that primitive; it is not a production migration, complete grant schema or authenticated API. [PostgreSQL isolation](https://www.postgresql.org/docs/18/transaction-iso.html).

**Durability includes recovery policy.** Process restart can recover committed WAL; restoring an older database can resurrect capacity in an existing row. Missing-row denial alone does not solve rollback. Start with one durable writer and fail closed while it is unavailable. Before advertising HA, prove synchronized durable failover and fence stale primaries; after uncertain restore, invalidate old grants/trust before reopening traffic. Asynchronous replication alone does not establish this guarantee. [PostgreSQL replication](https://www.postgresql.org/docs/18/warm-standby.html#SYNCHRONOUS-REPLICATION).

**Keep operations bounded.** Scale stateless policy replicas independently; serialize only updates to the same dispatch row. Bound database pools, RPC message sizes, schema caches, concurrent checks and statement/RPC deadlines. Cache immutable compiled schemas by trusted digest, never remaining counts or revocation. Expire registration rows after token usability plus a defined skew/retention margin. Keep only metadata receipts, not arguments or results. The database belongs to the optional MCP policy service; controller orchestration state remains in Kubernetes. Memory retains its separate API, lifecycle and documented initial backend.

## Experiment scope and next gate

The [component runners](../hack/probe-mcp-enforcement/README.md) pin image digests and use anonymous local fixtures. They demonstrate protocol/schema incompatibilities, shared rate-window behavior, and the conditional SQL debit. They do not run agentgateway, live manager admission, a policy service, third-party MCP calls or inference. Docker loopback access is not a substitute for the previous Kind/Cilium boundary tests.

The final runs completed 27 component observations and 15 SQL checks with their expected outcomes. Several expected outcomes are failed adoption requirements, so these counts are not 42 production acceptance passes. All probe containers, networks and volumes were removed. Source/runtime documentation and fixture syntax checks passed; no production Go/Python implementation or dependency lock changed, so the full application suites were not rerun.

Implement the adapter plus idempotent trusted registration next. Require raw-caller tests through two actual gateway and policy replicas: allowed/invalid arguments, same-token concurrency, repeated request IDs, no upstream calls after exhaustion, processor/database outage, schema drift, registration/Job retries, expiry/revocation and restart. Observe upstream call counts, not only policy responses. Then prove full manager → Job → gateway → approved third-party integration. M0–M3 remain open; nothing here authorizes deployment or paid calls.
