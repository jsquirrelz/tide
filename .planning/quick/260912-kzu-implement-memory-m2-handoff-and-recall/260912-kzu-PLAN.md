---
quick: 260912-kzu
title: Implement memory M2 handoff and recall
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Implement the independent scoped project-memory service and deterministic
handoff from docs/mcp-memory-design.md (§Memory contract, §Storage, §M2), and
qualify the M2 gate list on an owned cluster. Memory is optional, private and
fail-closed; it never becomes an MCP server, never self-approves policy, and
never weakens deterministic correctness gates. Production stays BLOCKED; M3
and deployment gates remain. No paid calls or cloud/account operations.
</objective>

<context>
Read docs/mcp-memory-design.md in full (the spec is load-bearing), plus
docs/mcp-grants.md, docs/mcp-client.md and the 260910-hvk records. Combined
M0–M1 evidence is complete; the memory service is independent of the
gateway/ledger path and must not depend on it. Design decisions pinned for
execution:

- Go service `cmd/tide-memory` + `internal/memory/`: one writer over a
  private PVC. Scope key is (namespace, projectUID, stableRepoID), derived
  from trusted claims only. Layout: per-scope record files (immutable,
  fsync-before-publish) + atomic generation manifest + tombstones; the
  lexical index is a rebuildable cache. Generation preconditions on every
  mutation; crash recovery = highest complete manifest wins, orphans ignored.
- Records: schemaVersion 1 shape from the design (kind/claim/keys/source/
  status/createdAt/expiresAt/supersedes). Service stamps id, timestamps and
  scope; client-supplied identity/acceptance/scope fields are rejected, not
  corrected. Bounded: claim ≤ 2048 bytes, ≤ 16 records per proposal, record
  file ≤ 8 KiB, per-scope quota (records and bytes). Opaque IDs; scope-keyed
  digest for deduplication.
- Five operations over authenticated HTTPS: search(query, keys, limit),
  get(ids), propose(records), trusted ingest(receipt), operator
  forget(scope, ids). Promotion/supersession is trusted maintenance only.
  Search filters authorization before ranking and again on get; accepted
  ranks above proposed; expired/tombstoned are invisible immediately.
- AuthN mirrors the proven issuer pattern with a SEPARATE key and audience
  ("tide-memory"): short-lived JWTs carrying namespace/project/stableRepoID/
  dispatch/role claims; roles recall (search/get/propose), ingest (trusted
  receipts), operator (forget). Never the LLM-proxy or MCP token. Fail
  closed on any parse/verify/scope mismatch.
- Ingest idempotency key = dispatch UID + artifact digest; identical repeat
  is a no-op, conflicting repeat is rejected. Handoff records are written by
  a bounded post-completion ingest Job (reporter-writes-the-file precedent;
  no remote calls inside Reconcile), derived deterministically from the
  envelope/completion evidence — no model call, no transcript.
- Project.spec.memory {mode: project|off, recall: optional, maxPromptTokens}
  becomes an accepted API field via the repository generation targets.
  Runtime recall tools (memory_search/memory_get/memory_propose) attach to
  the executor role only when resolved; reducer stays tool-free; verifier
  gets none in M2. Optional-recall outage degrades with a visible receipt;
  chart values stay fixed — deployment remains a qualification fixture, and
  chart integration is a separate reviewed change.
</context>

<tasks>
<task type="auto">
  <name>1. Memory store and service core</name>
  <files>internal/memory/ (store, records, index, issuer/verify, http service); cmd/tide-memory/; images/tide-memory/Dockerfile</files>
  <action>
    RED-first: crash-interrupted publish recovers the exact previous accepted
    generation; duplicate ingest is a no-op and conflicting ingest rejects;
    client-set acceptance/scope/id rejects; cross-scope search/get returns
    nothing and denies; expiration hides immediately and deletion survives
    index rebuild; tombstoned content cannot be resurrected by an old ingest;
    quota and size bounds enforce; concurrent generation preconditions refuse
    lost updates. Then implement the store engine, five operations,
    role-scoped token verification and the single-writer HTTPS service.
    make lint-fix and make test green.
  </action>
  <verify>Focused Go tests fail before and pass after; full unit tier passes.</verify>
</task>

<task type="auto">
  <name>2. Deterministic handoff and runtime recall</name>
  <files>api/v1alpha3/project_types.go (memory fields, generated via make); internal/controller/ (memory resolution + post-completion ingest Job dispatch); internal/dispatch/podjob/ (memory credential/destination); cmd/tide-langgraph-verifier/verifier/ (bounded recall tools + tests)</files>
  <action>
    Accept spec.memory through the normal generation targets. Resolve one
    immutable memory grant per dispatch (parallel to provider resolution;
    unknown mode/missing service is an error for required, a degraded receipt
    for optional). Executor Jobs receive the memory token and destination —
    never a store mount. After verified completion, dispatch the bounded
    ingest Job that writes the deterministic handoff record (attempt- and
    revision-scoped, size-capped, idempotent). Python: memory client +
    executor-only tools with the 4-record/1500-token starting caps; proposals
    carry evidence refs only; results render provenance and proposed/stale
    status; injected instructions in recalled content remain untrusted
    context. Go and Python suites green; generation produces no drift
    outside intended API files.
  </action>
  <verify>RED-first coverage for resolution, Job env, ingest idempotency and tool bounds; make manifests generate + full tiers pass.</verify>
</task>

<task type="auto">
  <name>3. M2 qualification on an owned cluster and records</name>
  <files>hack/probe-mcp-combined/ (--memory mode + offline tests); docs/mcp-memory-design.md; docs/mcp-qualification.md; .planning/STATE.md; this task's artifacts</files>
  <action>
    Extend the runner with a --memory lap: deploy the service fixture with
    its private PVC; drive a real dispatch whose executor recalls and
    proposes; kill/restart both the executor Job and the service and recover
    the exact accepted record generation; deduplicate a replayed ingest;
    reject a poisoned proposal (self-accepted/foreign-scope/forged evidence)
    and sibling-artifact tampering; prove namespace isolation from a second
    scope; prove expiration and deletion after an index rebuild. Follow the
    post-run protocol (cluster absence, source diff, report SHA256). Record
    evidence; keep production BLOCKED; identify M3 as next.
  </action>
  <verify>All lap records pass with exit 0; offline runner suite green; artifacts and docs committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS for execution. The plan implements exactly the reviewed
M2 design (no new framework, no vector index, no chart enablement), keeps the
service independent and fail-closed, pins bounded limits up front, and routes
every schema/manifest change through repository targets. RED evidence is
required per task; the qualification lap maps one-to-one onto the M2 gate
list plus the design's adversarial cases. No cloud resources, account access
or paid calls are authorized.
</plan_validation>
