# MCP enforcement adoption decision

2026-09-10. **Retain agentgateway as the conditional data plane. None of the evaluated off-the-shelf combinations meets TIDE's complete enforcement contract.** The [three-way adversarial review](mcp-enforcement-review.md) retains a narrow external ExtMCP adapter and pre-registered durable dispatch ledger, but withdraws the claim that PostgreSQL is the smallest solution. The subsequent [qualification](mcp-qualification.md) selected Kubernetes for the initial envelope. Pinned output schemas, actual gateway protocol compatibility, the Go policy service, finite ledger and trusted registration are now implemented. The design below remains the enforcement contract; implementation evidence and remaining gates are in that report. **Production and M0–M3 remain blocked.**

The service has one purpose: authorize the immutable grant, validate arguments against its approved schema, and atomically consume one admission before forwarding. It does not require another MCP gateway, a TIDE MCP server, a general policy language, or a new memory architecture.

## What the gateway interface supplies

The pinned agentgateway v1.5.0 ExtMCP API supplies method, native backend names, JSON `params` decoded and reserialized by the gateway, selected headers and configured CEL metadata. It supports pass, deny and mutation. It is a different gRPC service from Envoy `ext_authz`; protocol-compatible processors must implement `agentgateway.dev.ext_mcp.ExtMcp`. [Wire contract](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/protos/proto/ext_mcp.proto).

Use request-phase `tools/call` processing with explicit `failClosed`. Unknown methods bypass an unmatched processor, so the surrounding gateway policy must independently deny unsupported capabilities. The implemented adapter requires the signed worker bearer and an authenticated gateway mTLS identity; it rejects metadata context. Set `preserveToken: true` and the exact `authorization` header allowlist for this check, then replace all upstream headers before forwarding. An empty ExtMCP allowlist forwards all headers. [Processor configuration](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/mcp/guardrails/mod.rs).

The implemented processor returns only pass or deny, with no header mutation or dynamic metadata on pass. It must be the last semantic request processor. Prohibit subsequent tool/body/authority mutations, redirects, retries and hedging; trusted transport authentication and header sanitization belong to the qualified route configuration. Native tool name and backend alias must be checked together. A pass/deny-only adapter does not freeze later gateway filters. Capture the actual upstream request in qualification. [Processor implementation](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/mcp/guardrails/client.rs).

Upstream headers need a separate allowlist from ExtMCP processor headers. Strip caller-controlled identity, tenant and routing headers and set necessary values from trusted configuration. Replacing only `Authorization` is insufficient when an upstream interprets other scope headers. Verify authority/Host and an `X-Tenant` adversarial fixture at the final upstream request. The pinned gateway's incoming-context propagation makes this a real configuration concern; full header replacement passed local upstream-capture tests, while the combined manager/Job/CNI/third-party configuration remains unqualified. [Upstream context](https://github.com/agentgateway/agentgateway/blob/v1.5.0/crates/agentgateway/src/mcp/upstream/mod.rs).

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

## Revised implementation contract

```mermaid
flowchart LR
    A[Manager admission] -->|authenticated create before signing| D[(Kubernetes MCPGrant ledger)]
    A -->|issue token after registration| J[TIDE Job]
    J --> G[agentgateway]
    G -->|mTLS plus signed bearer| P[ExtMCP policy service]
    P -->|read snapshot and conditional status debit| D
    P -->|pass or deny| G
    G -->|only after pass| U[Third-party MCP server]
```

**Registration is a trusted control operation.** Current JWTs contain the grant digest and selected names, but not argument schemas or `maxCalls`. A digest alone cannot supply those values. Manager admission registers the immutable snapshot, absolute token expiry and finite limit directly through an uncached Kubernetes client before signing or creating the Job. A dedicated namespace registrar Role allows get/create only; the policy service has no registration endpoint. Workers and gateway callers cannot register, refill or extend grants. Retries of the same registration must preserve spent capacity; a conflicting snapshot must fail. The implementation captures one absolute validity interval before registration and uses that same interval when signing. Preserve the current fresh nonce per admission candidate and uncached existing-Job lookup. Job-create failure can leave an unused row that expires naturally; a manager restart may abandon it and prepare a new candidate. Only successful immutable Job creation publishes the token. A deleted/recreated Job deliberately gets a new incarnation. No durable pre-Job reservation is required merely to eliminate harmless orphan rows; bound registration traffic and retention instead. This extends the shared admission seam; it must not introduce a separate resolver in each controller.

**Validation reuses an adopted library already in TIDE.** The existing `github.com/santhosh-tekuri/jsonschema/v6 v6.0.3` supports 2020-12; manager catalog validation already disables external schema loading. The ledger reuses the bounded schema contract; shared Go-emitted fixtures qualify Python parity. The service must enforce the approved subset, input/depth/byte limits, native server/tool identity, issuer/audience/time/scope/revision and grant digest. Never load schema from the invoking worker, fetch remote references, trust a schema discovered during the call, or cache an allow decision. Bind approved catalog revision to the qualified gateway route/backend configuration; mapping changes require coordinated revocation and requalification. An unchanged schema cannot attest unchanged or read-only upstream behavior. For mutable third-party endpoints, state the operator trust assumption and detection/requalification interval. Gateway-decoded/reencoded parameters are not original HTTP bytes; duplicate-field and numeric handling need tests at ingress too. [Validator](https://github.com/santhosh-tekuri/jsonschema/tree/v6.0.3).

**Budget means a finite total, not a rate.** MCPGrant stores one entry per issuer/dispatch with immutable snapshot identity, finite limit, original expiry and monotone spent/revoked status. A resourceVersion-conditional status update increments spent only for an active matching entry with capacity. Return pass only after the Kubernetes write is acknowledged. Missing, expired, revoked, mismatched or exhausted rows deny. The invocation path cannot insert rows. No refund after pass: a timeout or lost reply can waste a slot, which is preferable to allowing extra upstream attempts. Reusing a JSON-RPC request ID must not produce a free second pass. Disable gateway/upstream retries and hedging so one admitted call cannot cause several forwards. Expiry and revocation stop new ledger admissions; a call admitted before the cutoff may forward or finish afterward within the bounded request lifetime. There is no guarantee of zero later upstream starts or that cancellation stops remote work. Test a revocation racing with a blocked debit and with a committed-but-delayed pass.

The historical [SQL fixture](../hack/probe-mcp-enforcement/ledger.sql) tested
committed conditional updates as an alternative. The selected implementation
uses Kubernetes only; it introduces no database driver or generic store layer.
See the [store comparison](mcp-qualification.md#bounded-store-comparison).

**Durability includes recovery policy.** Restarting policy replicas preserves
committed ledger state, as the actual gateway probe demonstrated. Restoring an
older etcd snapshot can restore spent capacity; missing-entry denial does not
solve rollback. Stop and fence registration, signing and forwarding, invalidate
old authority or wait out its maximum validity with bounded clock error, reject
expired queued registrations, then verify state/trust before reopening. This is
an operational contract: the [logical rollback and cold trust replacement](mcp-recovery.md)
now have component evidence, but there is no automatic rollback fence in the
policy service or physical etcd restore qualification. See [deployment inputs](../config/mcp/README.md).

**Keep operations bounded.** Scale stateless policy replicas independently; serialize only updates to the same dispatch row. Bound Kubernetes clients, RPC message sizes, concurrent checks and operation deadlines. The initial implementation has no schema or allow cache; a future optimization may cache immutable compiled schemas by trusted digest, never remaining counts or revocation. Retain registration state throughout token usability plus a defined skew/retention margin. Reject expired registration retries and never extend their original expiry. Ordinary retention does not require permanent tombstones; uncertain rollback/recovery must fence queued registrations and signing as well as worker tokens. Keep only metadata receipts, not arguments or results. The selected Kubernetes ledger belongs to the optional MCP policy service and adds a dedicated resource with per-call API traffic. Its collector has separate get/list/delete permissions and retains entries ten minutes past expiry; a 2,048-object quota bounds inventory. Controller orchestration state remains in Kubernetes in either case. Memory retains its separate API, lifecycle and documented initial backend.

## Ownership, limits and store selection

| Guarantee | Current / intended owner | Required evidence |
| --- | --- | --- |
| Exact scope, approved input schema, finite `maxCalls` | Client and independent ExtMCP/ledger enforcement are implemented and component-qualified. | Captured upstream requests and call counts through multiple gateway/policy replicas. |
| Per-grant `maxResultBytes` and `timeoutSeconds` | Implemented in the bounded client. The request-only adapter does not enforce response bytes or remote duration. | Qualify independent gateway body/stream/deadline ceilings; do not claim dynamic per-grant gateway enforcement unless the selected route mapping proves an equal or stricter cap. The `MCPLimits` source comment now distinguishes these owners. |
| Concurrent upstream work | Platform gateway/backend configuration, separate from concurrent policy checks. | State a total ceiling, including maximum replica count; a conservative per-replica allocation is a candidate. Prove raw-call behavior and bounded queueing before enablement. No distributed semaphore is assumed. |
| Registration/authentication/configuration lifecycle | TIDE maintains the adapter/admission implementation; platform operators install the separate service, trust/credentials, network boundaries and approved route catalog. | Worker cannot reach registration or state APIs; incompatible config/image revisions fail closed. |
| State schema, persistence and recovery | Platform operators own storage operation and upgrades; TIDE maintains the selected ledger schema/migrations. | Recovery must stop registration, signing and forwarding together, then reopen only when restored capacity cannot be used by old authority. |

The [bounded comparison](mcp-qualification.md) selects Kubernetes for initial implementation: immutable registration fields, monotonically increasing spent count and `resourceVersion` conditional updates. PostgreSQL remains a measured alternative if later workload or operational evidence invalidates this choice. The implementation has restricted registrar/policy/collector roles, bounded conflicts/retries, missing-state denial and pass only after acknowledged persistence. It also adds API-server load, CRD/admission rules and recovery coupling. Both primitives met the experimental sustained target. Full controller workload and recovery qualification remain open; implement one backend without a multi-backend framework. [Kubernetes conditional updates](https://kubernetes.io/docs/reference/using-api/api-concepts/#updates-to-existing-resources).

Initial recovery may deliberately favor safety over availability: close registration, signing and forwarding; fence stale issuers; restore or replace state; invalidate old authority, or wait out the maximum prior credential lifetime plus bounded clock margin while issuance stays stopped; reject expired queued registrations; verify trust/state consistency before reopening. This procedure applies to either store. A recovery epoch or synchronized failover may become appropriate later, but neither is mandatory merely to run the initial single-writer service. Already admitted work retains the limited semantics above.

## Experiment scope and next gate

The original `run.py` and `ledger.py` [component runners](../hack/probe-mcp-enforcement/README.md) pin image digests and use anonymous local fixtures. Those historical experiments demonstrate protocol/schema incompatibilities, shared rate-window behavior, and the conditional SQL debit. They do not run agentgateway, live manager admission, a policy service, third-party MCP calls or inference. Docker loopback access is not a substitute for the previous Kind/Cilium boundary tests.

Those original runs completed 27 component observations and 15 SQL checks with their expected outcomes. Several expected outcomes are failed adoption requirements, so these counts are not 42 production acceptance passes. All probe containers, networks and volumes were removed. Source/runtime documentation and fixture syntax checks passed; no production Go/Python implementation or dependency lock changed, so the full application suites were not rerun.

The [follow-up qualification](mcp-qualification.md) records implemented pinned
output schemas, actual TLS gateway/SDK public-server protocol compatibility, and
the authenticated Kubernetes ledger/adapter. Its two-policy raw-call probe passed
argument/missing-grant denial, exactly two admissions among 32 concurrent calls,
restart/revocation/outage checks and upstream header/count capture. These are
component results, separate from the earlier deterministic executor/Cilium proof.

The checked configuration and scheduled collector prerequisite is implemented.
The [cold recovery procedure](mcp-recovery.md) specifies the external fence and
trust replacement; the qualification report records its component evidence and
limitations. Next qualify the complete route and representative resources with
a running manager, actual executor Job and approved third-party server under Cilium.
Include registration/Job retries, parser edge cases and route/schema changes;
observe upstream requests and counts, not only policy responses. See the
[current findings priorities](development-findings.md#current-priorities).
M0–M3 remain open; memory is independent and production stays BLOCKED.
