# Third-party MCP integration and memory for TIDE

Status: implemented through M2, updated 2026-09-12 UTC. The [MCP grant foundation](mcp-grants.md), the [bounded runtime client](mcp-client.md) and the independent scoped memory service (`cmd/tide-memory`, `internal/memory/`) are implemented. Combined M0–M1 evidence and the M2 gate list are qualified on owned clusters ([qualification](mcp-qualification.md), 260910-hvk and 260912-kzu records); M3 workload/live evidence and the deployment gates remain open and production remains BLOCKED. All deployment examples and requirements are anonymous.

## Recommendation

**TIDE is an MCP client. Its Jobs consume third-party MCP servers through a shared, private gateway for the cluster.** Adopt an existing MCP gateway, with agentgateway conditionally selected by the isolated compatibility spike. TIDE owns Project/role grants and its LangChain client bridge; the gateway owns upstream routing, authentication and enforcement. Exposing TIDE's orchestration APIs as MCP tools is outside this design.

**Spike update (2026-09-10):** [agentgateway v1.5.0 data-plane evaluation](mcp-gateway-spike.md) passed 361 scoped authentication, protocol, network and lifecycle checks in isolated Kind/Cilium. Conditional adoption is recommended with strict JWT mode, explicit token time checks and separate catalog failure domains. Gateway authorization did not enforce tool argument schemas by itself. TIDE grant issuance/resolution now has a [production admission implementation](mcp-grants.md); the bounded runtime bridge and deterministic executor Job now have integration evidence. Those earlier gateway-only tests exposed missing argument validation and dispatch quotas; the later ExtMCP/ledger component probe now verifies both controls independently. Combined qualification remains open. Real third-party integration and M0–M3 remain open.

**Enforcement update:** the [adopted-component evaluation](mcp-enforcement-spike.md) and [adversarial review](mcp-enforcement-review.md) led to a narrow authenticated ExtMCP service, existing Go schema validation and a Kubernetes finite dispatch ledger. Manager registration before signing, conditional debit, revocation and expiry collection are implemented. Pinned output schemas and explicit `2025-06-18` support passed an actual TLS gateway/SDK public-server probe. The [qualification report](mcp-qualification.md) distinguishes these component results from the remaining combined manager/Job/CNI/recovery gates. Production remains blocked. This optional MCP policy store does not move orchestration state out of Kubernetes or change memory's independent initial backend below.

Keep memory as a separate optional capability with its own private store and lifecycle. It does not need to be an MCP server, and gateway availability must not depend on a single memory writer or its PVC. Retain the existing controllers, Jobs, role registry, envelopes, verification loops and approval gates. Start with explicitly granted remote tools and bounded, evidence-linked recall.

```mermaid
flowchart LR
    P[Operator catalog and Project grants] --> C[TIDE controllers]
    C -->|resolved capabilities and digests| J[LangGraph dispatch Job]
    J -->|MCP client over Streamable HTTP| G[Shared cluster MCP gateway]
    G -->|server-specific credentials| M[Third-party remote MCP servers]
    G --> L[Third-party servers hosted in separate cluster pods]
    J -->|scoped recall and proposals| S[Independent project memory service]
    S --> D[Private memory PVC]
    V[Trusted completion and verification evidence] -->|bounded ingest| S
    S -->|candidate evidence| E[Existing System experiment and approval]
```

The LLM credential proxy continues to handle inference separately. MCP credentials must not travel through its provider routes. This revision replaces the earlier combined context-service recommendation following the user's scope clarification.

### Gateway selection and cluster ownership

| Candidate | Evidence and fit | Decision |
| --- | --- | --- |
| agentgateway | Open-source MCP federation and transports with Kubernetes deployment support; Kubernetes policies can authorize by validated JWT claims and MCP tool names. [Project](https://github.com/agentgateway/agentgateway), [authorization](https://agentgateway.dev/docs/kubernetes/latest/documentation/security/authorization/). | Conditionally selected for the in-cluster data plane after the [v1.5.0 spike](mcp-gateway-spike.md). Production-issued claim qualification, bounded schema/result handling and actual TIDE Job integration remain gates. |
| ContextForge | Its Kubernetes chart documents a gateway stack with PostgreSQL and Redis. [Chart](https://github.com/IBM/mcp-context-forge/blob/main/charts/README.md). | Consider if a persistent registry/admin workflow becomes necessary; greater operational footprint for the initial routing requirement. |
| Docker MCP Gateway | Manages server lifecycle, credentials and routing around Docker containers and profiles. [Gateway](https://docs.docker.com/ai/mcp-catalog-and-toolkit/mcp-gateway/). | Useful local-development option; avoid introducing a Docker daemon dependency into the cluster solely for MCP. |
| AWS AgentCore Gateway | Supports third-party MCP server targets. [MCP targets](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/gateway-target-MCPservers.html). | Managed alternative behind the same client contract if later chosen; not a prerequisite for a portable cluster gateway. No account inspection or provisioning. |

Platform operators install and upgrade the gateway independently of the TIDE chart, in a dedicated namespace behind a private ClusterIP service. Start by connecting TIDE to an existing operator-managed gateway binding. TIDE must not silently install cluster-wide Gateway API CRDs, own unrelated routes or embed a new gateway control plane in its reconcilers. Pin the selected gateway image, chart and API versions together; validate any new cluster CRDs during the isolated spike.

The platform catalog registers external HTTPS MCP endpoints and, where necessary, separately deployed third-party server containers. A namespace-local TIDE grant references an approved gateway route and upstream aliases. Operators provision upstream credentials in the gateway's trust boundary; a Project cannot name arbitrary Secrets in that namespace. A shared endpoint must produce an authorization-filtered catalog for each caller and enforce the same grants on calls, resource reads and prompt retrieval. Trusted identity claims or an authenticated authorization service determine scope; worker-supplied Project headers do not.

Gateway replicas scale independently of memory. Separate routes or virtual catalogs by permission and failure domain so an unrelated upstream outage does not invalidate every Project's tool list. Prove connection draining, rate limits across replicas and legacy session affinity before claiming HA. agentgateway's API documents stateful session routing and a fail-closed target failure mode by default; configure these deliberately for the selected protocol/server rather than assuming stateless behavior. [Backend API](https://agentgateway.dev/docs/kubernetes/latest/reference/api/).

The gateway spike must verify both client→gateway and gateway→third-party authentication. A successful client login says nothing about whether upstream OAuth/service credentials work. Choose upstreams that support unattended credentials for the first release; interactive consent and refresh need a separate brokered lifecycle where required.

## Fit with the current repository

| Existing mechanism | Reuse / extension |
| --- | --- |
| `pkg/dispatch/envelope.go`: input/output envelopes and wave-scoped `SharedContext` | Add versioned context references, snapshot digests and bounded handoff/proposal references; retain `SharedContext` compatibility. Do not put a transcript in CRD status. |
| `verifier/agent.py`: `ROLE_REGISTRY`, fail-closed role tool selection | Construct the base role once, then attach only the resolved intersection of approved context capabilities. Reducer stays tool-free; verifier starts without external tools. |
| `internal/dispatch/podjob/jobspec.go`: per-dispatch Job, Project workspace mounts | Add a narrowly scoped context credential and service destination. Do not mount the memory store or MCP upstream Secrets here. |
| `internal/systemloop/`: candidates, experiments, human promotion | Evaluate changes to retrieval policy, prompts and procedural lessons through the existing experiment contract. Memory must not self-approve policy changes. |
| Go controllers and Kubernetes status | Remain authoritative for execution state. MCP discovery/routing runs through the gateway; memory retrieval/consolidation runs in its service or Jobs. No remote calls inside `Reconcile`. |

Paths under `verifier/` above are relative to `cmd/tide-langgraph-verifier/`.

The [June harness/memory proposal](superpowers/specs/2026-06-28-harness-and-memory-model-design.md) is explicitly deferred after a complexity review. Retain its principle of persisting irreducible observations and matching structural keys. This design does not revive its recursive harness grammar. Its historical claims about missing verification and CLI runtimes are not descriptions of today's implementation. Memory content belongs on a separate PVC, with small current references in status; a per-record size below etcd's limit does not make an accumulating status history safe.

The initial [F-12](development-findings.md) review found that a worktree `cwd`
did not prevent command writes to sibling artifacts. The prerequisite is now
hardened with a filesystem/PID sandbox and safe file-writing tools, verified in
a dedicated Kind pod; see [command isolation](command-isolation.md). Accepted
memory must still live in a separate store, and test receipts require independent
verification. Command write isolation does not implement gateway grants,
within-Project confidentiality or the memory service's authorization boundary.

## Research and build-versus-adopt choices

| Option / evidence | Decision for TIDE |
| --- | --- |
| Official MCP Python SDK | Use as TIDE's client to the gateway, with a small LangChain tool bridge. The selected gateway supplies its own server and upstream-client implementation. TIDE does not build that data plane. |
| LangChain MCP adapter | Revisit on a planned runtime upgrade. Current documentation requires `langchain[mcp]>=1.4.0` and labels the namespace beta; TIDE pins 1.3.14. Copying current examples into this release would fail. [Adapter documentation](https://docs.langchain.com/oss/python/langchain/mcp). |
| Direct MCP clients in every worker | Fewest deployment objects, but repeats discovery/auth and exposes server credentials to coding processes. Suitable only for public, read-only prototypes; not the default production boundary. |
| AWS AgentCore Gateway / Memory | Optional future backends when managed identity integration, operations or scale justify them. Gateway offers MCP routing/auth; Memory offers managed event and long-term memory functions. Preserve a portable core and compare service cost, retention, tenancy and protocol compatibility before adopting. [Gateway](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/gateway.html), [Memory](https://docs.aws.amazon.com/bedrock-agentcore/latest/devguide/memory.html). |
| LangGraph checkpointer + Store | A checkpointer resumes thread execution; a Store supports cross-thread knowledge. TIDE currently deliberately has no checkpointer. Add project memory independently; resume-inside-an-agent is a separate side-effect/replay design. [Persistence](https://docs.langchain.com/oss/python/langgraph/persistence). |
| LangMem extraction / reflection | Adopt the separation of extraction, storage and later consolidation. Any background work must survive a short-lived Job: schedule a bounded Job, not an in-process background thread at shutdown. [Concepts](https://langchain-ai.github.io/langmem/concepts/conceptual_guide/). |
| Mem0 / A-MEM research | Candidate extraction and linked notes are useful hypotheses. Dialogue benchmark gains do not establish coding-task gains; dynamic graphs add write amplification and deletion complexity. Evaluate later against deterministic retrieval. [Mem0 paper](https://arxiv.org/abs/2504.19413), [A-MEM paper](https://arxiv.org/abs/2502.12110). |
| Progressive context / tool discovery | Keep a small index and fetch only relevant details; do not put every server schema or every memory in every prompt. Code execution over MCP is optional research, not required for the first release. [Context engineering](https://www.anthropic.com/engineering/effective-context-engineering-for-ai-agents), [Code execution with MCP](https://www.anthropic.com/engineering/code-execution-with-mcp). |

### Protocol compatibility is an explicit contract

The current specification is **2026-07-28**, not 2025-11-25. Its core is stateless, with per-request metadata and `server/discover`; the old initialization/session model is removed from that revision. Request-scoped streaming remains. Older servers need an explicit compatibility path; long-running tasks and other extensions are opt-in. A dropped request is not proof that a remote operation did not execute. [Specification changes](https://modelcontextprotocol.io/specification/2026-07-28/changelog), [transports](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports).

Use Streamable HTTP first. The implemented catalog pins one exact tested protocol version per binding. The client checks negotiation equality and revalidates discovery before each invocation without caching. Any future discovery cache must include server, protocol and authorization scope and preserve revocation/drift checks. Do not build a new `Mcp-Session-Id` dependency for current servers. If a legacy server needs session affinity, isolate that connection per dispatch and terminate it when the dispatch ends. Do not share it across principals.

The official SDK documents v2 as stable and supporting previous revisions. A temporary environment resolved **mcp 2.2.0** alongside the existing direct pins **langchain 1.3.14, langchain-core 1.4.9, langgraph 1.2.9, pydantic 2.13.4**. An in-process MCP server's `add` tool was discovered, converted to `StructuredTool` using its input schema, and invoked through the SDK; the result was checked. [SDK](https://github.com/modelcontextprotocol/python-sdk).

That server is only a client test fixture, not a proposed TIDE product server. The experiment proves a small bridge can work without upgrading those direct pins. It does **not** prove the existing transitive lockfile remains unchanged, a gateway round trip, HTTP transport, OAuth, older protocol revisions, cancellation, container compatibility, or the full agent loop. The later bounded-client implementation added MCP and its transport/validation dependencies to the hashed production lockfiles. The full dependency set is now pinned and hashed; the normal runtime suite, transport fixtures and later actual TLS gateway/SDK compatibility probe passed. Full manager/Job/ledger/CNI/third-party qualification remains open; the original in-process experiment alone establishes none of those later guarantees.

The [in-process probe](../cmd/tide-langgraph-verifier/spike/mcp_bridge_probe.py) preserves the experiment. To repeat in an isolated temporary environment from the repository root:

```sh
uv run --no-project --python 3.13 \
  --with-requirements cmd/tide-langgraph-verifier/requirements.in \
  --with mcp==2.2.0 \
  cmd/tide-langgraph-verifier/spike/mcp_bridge_probe.py
```

This resolves transient dependencies afresh and makes no model or remote MCP calls; it is not a replacement for a reviewed production lockfile.

## MCP configuration and execution

### Two configuration owners, one resolver

Use a platform-owned gateway/catalog and a namespace-local approved gateway binding, plus independent Project MCP and memory settings. The MCP request fields are now accepted; the memory fields below remain proposed and must be omitted from applied YAML:

```yaml
# The memory fields below are accepted as of M2 (260912-kzu).
spec:
  mcp:
    gatewayRef: shared-tools
    servers:
      - server: documentation
        roles: [executor]
        allow: [search, read]
  memory:
    mode: project
    recall: optional
    maxPromptTokens: 1500
```

The [implemented grant contract](mcp-grants.md) accepts the `mcp` request shape above, and `spec.memory` is accepted as of M2 (mode/recall/maxPromptTokens; executor-only recall, deterministic handoff ingest). The catalog owns canonical HTTPS origins, protocol ranges, authentication bindings, allowed tools/resources, schema digests, server concurrency and timeouts. Project authors can narrow grants, not introduce arbitrary URLs or Secrets. Resolve once into an immutable dispatch snapshot. Catalog updates apply to new dispatches; revocation overrides snapshots immediately within the documented revocation bound.

Use one resolver, parallel to provider resolution, rather than adding fallback chains at each controller dispatch site. The resulting grant is the intersection of operator policy, Project permission, role permission and dispatch budget. Unknown role/server/tool, stale schema digest or missing required binding is an error. Distinguish an optional server outage from invalid authorization.

### Runtime tool contract

1. Discover and validate outside the prompt. Bound pagination, schema depth/bytes, reference resolution and tool count; disable remote JSON Schema reference fetching. Build stable tool names from a validated server alias plus tool name, rejecting collisions after normalization.
2. Begin with a small explicit tool allowlist. If a Project later needs a large catalog, expose scoped `search_tools` / `call_tool` tools with a bounded schema response; the gateway revalidates every invocation. Never let discovery expand authority.
3. The TIDE client validates arguments against its approved schema and calls the gateway with a deadline. The gateway independently authorizes the call, validates the upstream schema and enforces concurrency before forwarding. Treat server tool annotations as hints, not proof that a tool is read-only.
4. Normalize tool results into content plus an artifact reference and receipt. Enforce response byte limits before parsing; permit bounded text/JSON first. Do not fetch arbitrary embedded links or load binaries into the prompt automatically. `isError`, malformed content and unsupported continuation requests remain failures, not successful empty results.
5. Record server alias, tool/schema digest, duration, result class and usage—not credentials or raw private arguments in ordinary logs. Keep detailed receipts in the scoped private artifact store. Model-visible descriptions, prompts and returned text are untrusted context and never override operator policy.

MCP resources can follow the same read path with explicit URI prefixes and maximum size. Server prompts are opt-in, versioned content, not system instructions. Sampling, elicitation/interactive authorization, subscriptions and task extensions are initially disabled; unsupported `input_required` results park or fail explicitly instead of silently looping. Current tool definitions and output schemas need validation at the bridge boundary. [MCP tools](https://modelcontextprotocol.io/specification/2026-07-28/server/tools).

For stdio-only integrations, later add an operator-pinned server image behind a Streamable HTTP adapter in a separate pod. Pin image digest and command, constrain mounts, process count, memory, CPU and ephemeral storage. Do not import a developer's home-directory MCP configuration or execute a Project-supplied `npx`/`uvx` command. A repo-local filesystem server requires a separately designed worktree sandbox; it is not a generic remote catalog entry.

### Authentication, network access and side effects

Use a short-lived gateway credential whose trusted identity maps to namespace, Project UID, dispatch UID, role and approved operations/configuration. Prefer the gateway's supported JWT/workload-identity mechanism; prove how TIDE-specific grants are enforced rather than inventing a parallel token protocol. A Kubernetes service-account token does not automatically contain these Project/role claims: bind its authenticated workload identity to an operator-controlled grant. Obtain credentials outside the writable repository, validate signature/expiry/audience on every request, and check revocation. The credential is accessible to the worker process: safety depends on its narrow authority, not hiding it from the agent. Never reuse the LLM proxy token as an upstream MCP token. Memory uses its own audience/grants.

The gateway holds per-server credentials and exchanges them only for the server's intended resource/audience. Initial private servers may use operator-provisioned service credentials; headless OAuth client credentials require server support. Interactive user delegation is a later brokered flow. Issuer/resource checks and least privilege are mandatory; no token passthrough and no automatic scope expansion after a 403. [MCP authorization](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization).

Catalog validation and outbound transport must reject unexpected redirects and destinations, including metadata endpoints, loopback and link-local addresses. A deliberate internal service allowlist is separate from public hosts. Validate resolved destinations at connection time, including DNS changes; validate OAuth discovery URLs too. NetworkPolicy is an additional boundary, not an SSRF validator. Dispatch pods reach MCP servers only through the gateway; memory has a separate permitted destination when enabled. Block direct upstream access through both raw egress and the existing forward proxy. The gateway has its own upstream policy. Prove both allow and deny behavior on an enforcing CNI.

A hostname allowlist cannot distinguish MCP paths from other HTTPS APIs on the same host. Where that host is also needed for ordinary work, use separate destinations or an application-aware policy boundary and test the exact bypass case; do not claim path isolation from NetworkPolicy or CONNECT host filtering. Upstream credential omission remains an independent boundary.

External mutations are a later capability. Before enabling one, require an approved operation class, argument restrictions, durable intent/result receipt and server-supported idempotency where available. Retries of safe reads may be bounded. A write timeout produces **unknown outcome** until reconciled; never blindly retry it or advertise exactly-once execution. Cancellation means a request to stop, not evidence a remote action was undone. Operators can disable a server or revoke a Project without waiting for running Jobs to exit.

## Memory contract

### Three kinds of state

| Kind | Content and authority | Initial treatment |
| --- | --- | --- |
| Handoff / working context | Verified artifacts, attempted actions, outstanding blockers and next action | Deterministic envelope at Task/verification boundaries; scoped to attempt and repository revision. No hidden reasoning transcript. |
| Project knowledge | Atomic facts, prior outcomes and candidate lessons, each with evidence and applicability | Private durable records; retrieve by scope and structural keys. Agent-authored claims remain proposals until checked. |
| Policy / accepted procedures | Operator instructions and promoted, versioned procedures | Pinned trusted inputs. Changes require the existing experiment/approval path; ordinary memory cannot overwrite them. |

Short-term execution persistence and long-term semantic, episodic and procedural memory solve different problems. This design borrows that distinction without introducing a new agent framework. [LangChain memory concepts](https://docs.langchain.com/oss/python/concepts/memory).

The authoritative namespace key is `(namespace, ProjectUID, stableRepoID)`, derived by trusted configuration, never supplied by the model. Record branch/base SHA and path applicability separately. A working directory or worktree name is not repository identity. Sharing across Projects, even for the same repository, requires an explicit export/import grant. Deleting and recreating a Project must not silently inherit the previous UID's memory.

### Minimal durable record

```json
{
  "schemaVersion": 1,
  "id": "opaque-record-id",
  "kind": "observation",
  "claim": "The integration test requires a running API fixture.",
  "keys": {"paths": ["test/integration"], "signature": "missing-api-fixture"},
  "source": {"dispatchRef": "opaque-dispatch-ref", "revision": "git-sha", "evidenceRefs": ["opaque-receipt-ref"]},
  "status": "proposed",
  "createdAt": "2026-09-10T00:00:00Z",
  "expiresAt": "2026-10-10T00:00:00Z",
  "supersedes": null
}
```

The service stamps identity, timestamps and scope. A client cannot set `accepted`, move the record to another Project or manufacture trusted evidence by naming a path. Record IDs are opaque; use a scope-keyed digest for deduplication if hashes might reveal private low-entropy content. Confidence is evidence quality, not an LLM's self-reported probability. Limit claim length, record size and records per proposal. References point to private artifacts through the same authorization checks.

Provide five operations: `search(query, keys, limit)`, `get(ids)`, `propose(records)`, trusted `ingest(receipt)`, and operator `forget(scope, ids)`. Promotion/supersession is a trusted maintenance operation, never an unrestricted model tool. Return explicit provenance and stale/proposed status. Idempotent ingest keys include dispatch UID and artifact digest; conflicting repeats are rejected.

### Write, retrieve and improve

At a structural boundary, persist a small handoff from the envelope and trusted completion data. Record failed attempts as failed attempts, not validated advice. For memory proposals, verify scope, evidence existence, revision and integrity before acceptance. Tests executed inside an untrusted writable workspace are observations until independently reproduced or tied to a protected test artifact. A proposed instruction to disable tests cannot become policy through retrieval.

Begin recall with scope filtering, path/signature/tag matches and a lexical index; rank applicable accepted records ahead of stale or proposed observations. Filter authorization **before** ranking and again when fetching. Retrieve a small stable index and details on demand. Suggested experimental defaults are four records and 1,500 prompt tokens, further capped by the model context budget; these are starting limits, not measured optima. Freeze the selected IDs/digests per attempt for reproducibility, except that revocation or deletion wins over replay.

Do not summarize every successful Task with another model call. Mechanically retain exceptions, changed decisions and evidence that is expensive to reconstruct. If recall misses a measured class of useful facts, experiment with background extraction or hybrid lexical/vector retrieval. Consolidation uses a bounded Kubernetes Job and the normal inference budget. Adding embeddings also adds provider usage, indexing, deletion and model-version migration costs.

[turbovec](https://github.com/ryancodrai/turbovec) is a candidate for that later experiment: a compressed local Rust/Python index with search-time filtering. Keep records, provenance, acceptance and tombstones authoritative outside the index. Its [API](https://github.com/RyanCodrai/turbovec/blob/main/docs/api.md) supports stable-ID allowlists; positional masks become invalid after mutations, empty allowlists raise errors, and concurrent writers to one file are unsupported. A TIDE adapter would return no results for an empty authorized set and never remove a filter on retry. Pin a revision and compare lexical-only, ordinary vector and compressed retrieval on held-out Tasks, including deletion/restart, scope isolation, resource use and embedding cost. This is an unqualified option, not an M2 prerequisite or an adoption decision.

Procedural improvement follows: hypothesis → baseline → one change class → held-out replay → KEEP / REVERT / EXTEND / INCONCLUSIVE → human promotion. Keep the baseline immutable. A high memory-hit rate alone does not justify retention; useful outcomes and reduced repeat failures do. This incorporates the [article and local-audit learnings](agent-learning-review.md).

### Storage, scaling and deletion

First memory backend: a separate private PVC, accessed only by one memory-service writer, with immutable record files, an atomic generation manifest and a rebuildable lexical index. Write and fsync content before publishing its manifest; use generation preconditions, safe path handling and crash recovery tests. Use a single replica and a `Recreate` rollout for this writer only; the gateway has its own deployment and scaling. This memory backend does not claim multi-writer HA. Backups include records, tombstones and manifest. An index is a cache and can be rebuilt.

This preserves TIDE's PVC-based memory footprint and avoids a mandatory memory database. More writers pointed at the same directory are **not** a scaling strategy. When measured queue time, recovery objectives or corpus size require it, keep the memory API and move to a transactional backend. A PostgreSQL adapter is a candidate for concurrent writers; an object-store adapter needs conditional manifest updates, not just object uploads. These decisions do not constrain gateway replicas.

Use per-Project storage/record quotas, expiration and tombstones. Expired or superseded records disappear from normal retrieval immediately; deletion invalidates indexes and caches and prevents old ingest jobs from resurrecting content. Define physical purge and backup-retention deadlines. Already-issued context snapshots need revocation checks or Job termination for urgent erasure; do not promise immediate deletion from running model contexts or external providers.

Memory is private by default and is never automatically committed to the target repository, salvage export or public planning notes. An optional public lesson export requires explicit review and sanitization. Ordinary store failure can omit optional recall with a visible degraded receipt; required context, bad signatures, unauthorized access and corrupted snapshots fail closed. A memory outage must not silently fabricate a successful recall.

## Delivery sequence and release gates

| Slice | Deliverable | Acceptance required before enabling |
| --- | --- | --- |
| M0: gateway and boundaries | Select/pin an existing gateway; resolve Project grants; verify both authentication legs, service networking and evidence isolation | Two upstream fixtures with overlapping tool names and different credentials; cross-Project/namespace/role denial; deny direct calls through raw egress and forward proxy; restart/replica policy tests. |
| M1: third-party MCP | Official SDK client bridge; one real approved third-party HTTP MCP server through the gateway; deterministic schemas and bounded results | Actual executor Job discovers and calls a permitted third-party tool and uses the result. Test filtered discovery, denied calls/resources/prompts, malformed schema, tool rename, timeout, 401/403, upstream/gateway restart and oversized output. In-process fixture alone cannot pass this gate. |
| M2: handoff and recall | Deterministic handoff, private file backend, scoped search/get/propose/ingest/forget | Kill/restart Job and service; recover exact accepted record generation; deduplicate ingest; reject poisoning and sibling-artifact tampering; isolate namespaces; prove expiration and deletion after index rebuild. |
| M3: workload evidence | Read-only MCP plus memory on representative coding work, through actual inference and egress paths | Baseline/no-memory comparison at fixed model/repo/prompt versions; independent test receipts; quality and cost gates below; bounded live proof before production promotion. |
| Later: richer integrations | OAuth delegation, side-effect tools, stdio adapters, checkpoint resume, embeddings, managed backends | Each feature earns its own compatibility, tenancy, cost and failure evidence; none is implied by passing M1. |

Run protocol tests for current 2026-07-28 and at least the selected legacy 2025-11-25 server mode. HTTP tests must include real request streaming, cancellation, proxy/TLS, auth and server restarts; the in-process bridge experiment cannot substitute. Memory adversarial cases include injected instructions, contradictory facts, renamed paths, stale revisions, forged evidence, cross-scope search, malicious IDs, delete-versus-consolidate races and cache isolation.

Evaluate on held-out coding fixtures that require specific prior facts and fixtures where prior memory is misleading. Report independently verified completion, false-success rate, recurrent-defect rate, retrieval precision/recall, stale-memory incidents, total tokens, p50/p95 wall time, MCP latency/errors, queue time, peak resources and full cost per verified Task. Include memory extraction, embedding, MCP fees, idle serving and review/repair costs. Require zero unauthorized cross-scope accesses and no weakening of deterministic correctness gates; use repeated paired trials and disclose uncertainty for quality/cost comparisons.

The minimum useful initial AWS deployment target is **M0–M3 with one read-only server and project memory**, alongside [inference conformance](inference-endpoints.md). It does not require a universal tool marketplace, a vector database or autonomous self-modification. Implementation, live model evidence and AWS resources remain outstanding; this document is a design, not a deployment sign-off.
