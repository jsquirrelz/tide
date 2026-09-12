# MCP forwarding qualification and ledger selection

2026-09-10. **The Kubernetes finite grant ledger and authenticated ExtMCP adapter are implemented; agentgateway remains conditionally adopted. Production remains BLOCKED.** Pinned output schemas and explicit legacy protocol support passed an actual gateway/SDK call to Microsoft Learn. The historical experiments below explain the store and integration decisions; follow-up sections record implementation evidence. Complete manager/Job/CNI/recovery qualification and M0–M3 remain open.

This follows the [three-way review](mcp-enforcement-review.md). Reproducible local runners are in [the component probe](../hack/probe-mcp-enforcement/README.md). They add evidence to the proposal, not an installation surface.

The [combined manager runner](../hack/probe-mcp-combined/README.md) passed its
local deterministic path under Cilium: ten shipped TIDE Jobs, one MCP debit and
forward, and an independent exact committed-result receipt. Combined negative,
recovery and actual third-party qualification remain open; see the follow-up
below and [verification](../.planning/quick/260910-hvk-qualify-manager-dispatched-mcp-jobs-unde/260910-hvk-VERIFICATION.md).

## Receipt retention and settled restart

2026-09-12: a fresh owned Kind/Cilium run passed the combined shipped path and
then replaced the manager Pod. Six original dispatch Job/Pod receipt identities
and message hashes, plus the 6-cent/80-token fixture tally, remained unchanged
through restart and beyond the former 600-second TTL. The independent committed
result and single MCP forward/debit checks passed. The runner exited 0; its
source snapshot matched and owned-cluster removal was confirmed.

A subsequent owned run also passed interrupted executor settlement: a scoped
admission fault denied the Task acknowledgement after the Project charge, and
manager replacement recovered the real pending transaction. Verification
finished at 6 cents/80 tokens; another restart preserved receipts and accounting.

A missing-executor-receipt run also passed: after the real Job completed, its
Pod was removed while charging was held, a legacy TTL was added and the manager
endpoint reserve changed. Recovery removed the TTL and acknowledged the
original 100-cent estimate once as unknown usage. The Project held 104 cents /
40 tokens / one unknown dispatch; the Task failed without verifier approval.
Independent Git/MCP checks passed, and another restart preserved accounting.

This qualifies settled restart, new-Job retention, executor tally-to-ack
interruption, missing executor Pod fallback and legacy TTL migration. A Task-panel run also qualified authoritative Pod-list denial, unlabelled
ownership ambiguity and changed manager defaults against a pinned three-seat
quorum cohort. With one original receipt missing, known usage was retained,
only the missing seat was estimated, and the Task reached VerifyHalted instead
of approval. Its 107-cent/90-token tally remained unchanged after another
manager restart. Filter/tournament receipt and cohort runtime recovery remain
open. See the [F-68 verification record](../.planning/quick/260910-jvl-harden-cross-object-usage-settlement-and/260910-jvl-VERIFICATION.md).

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

Initial observations, before the output-schema/protocol follow-up below:

- The server negotiated `2025-06-18` after a `2025-11-25` request. TIDE then granted only `2025-11-25` and `2026-07-28` for the gateway leg. Direct replay correctly failed grant validation. The upstream and gateway protocol legs must be qualified separately; this does not by itself prove a gateway translation failure.
- Discovery exposed three tools; the selected documentation search tool had an input object schema and an output schema. One live call returned finite SSE with text content, about 40 KiB including framing.
- Offline replay with a synthetic supported gateway handshake reached the actual SDK discovery path and failed with `mcp unpinned output schema`. No tool call escaped that failure. Output schemas were unsupported by the grant/client contract at that point.

**This server is not yet a production-qualified TIDE integration.** The follow-up added pinned structured-result validation and actual gateway protocol evidence without stripping schemas or silently changing versions. The full manager/Job path remains required. This server uses an explicitly larger response route class than the original 4 KiB fixture.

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

The experimental CRD was CLI-scaffolded outside the production API. Its immutable spec holds digest, finite limit and absolute expiry. Status holds monotonically increasing `spent` and irreversible revocation. Conditional writes prevent lost debits; CEL rejects refill, registration changes, status removal and reversal of revocation. RBAC permits the policy principal to read/debit, denies registration/deletion, and denies the registrar status writes. Missing, wrong, expired and revoked grants deny. The subsequent production API adds the authoritative snapshot/schema identity, authenticated manager registration, size/retention bounds and generated API integration.

The service must use bounded retries, connection pools, request deadlines and conservative clock handling; an uncertain write consumes capacity without a free pass. Check absolute validity again after persistence before returning pass. Preserve fresh Job admission candidates and idempotent retries of the same registration. Retention must outlast every usable credential. Restoring etcd can restore spent capacity, so the [reviewed recovery fence](mcp-enforcement-spike.md) must stop issuance, registration and forwarding and invalidate or wait out old authority before reopening. Kubernetes storage is not a recovery exemption.

## Remaining qualification sequence

The checked configuration and collector prerequisite is qualified below. Continue
with [the findings priorities](development-findings.md#current-priorities):

1. Qualify recovery fencing and signing/gateway-client trust rotation, plus parser/resource bounds, HTTP/2 and representative aggregate load. The fixed fixture's replica allocation is not a production capacity proof.
2. Complete real manager → executor Job → gateway → approved third-party M0–M1 evidence. Exercise live admission and Job retries together with the ledger, using deterministic inference first.
3. Memory M2 and workload/live inference M3 follow independently. No deployment promotion follows from component checks alone.

The original comparison changed no application code or generated production manifests; 46 existing MCP-client regression tests passed then. Later implementation and verification are recorded below. Live-model and deployment authorization remain separate.

## Output-schema and actual protocol follow-up

Pinned output schemas are implemented in the Go catalog/grant and Python bridge (`83bfa1be`). The schema/digest pair is optional, included in the grant identity, and checked at every discovery. Pinned tools require valid `structuredContent`; the model receives only its validated JSON representation. Companion text cannot substitute for it. Existing text-only tools retain their contract. Both languages reject regex and header-mapping schema keywords (F-51). This implements the [MCP structured-result contract](https://modelcontextprotocol.io/specification/2025-11-25/server/tools#output-schema) within TIDE's narrower bounded subset.

A subsequent disposable Docker experiment used pinned agentgateway v1.5.0, dedicated verified TLS, the actual production `GatewayTransport`/`MCPBridge` and the locked official SDK against the same public documentation server. The gateway returned **`2025-06-18`**, as did the earlier direct upstream assessment. There is no protocol translation. That exact version is now explicitly accepted in Go/Python; negotiation must still equal the granted version. Other older/unknown versions remain denied.

The final run passed four observations: actual gateway initialization, filtered single-tool discovery with both schemas, a public documentation search producing ten validated results (19,522 JSON bytes), and denial of a known ungranted tool. The gateway hides that tool as unknown with HTTP 400. A fixed 128 KiB response route class was used, with request bytes/deadline/retry and active-request caps. An intermediate harness assertion expected HTTP 403 and was corrected after reading gateway logs; the denial was effective. Initial local certificate fixtures failed strict TLS until their authority identifiers were corrected. No TLS verification was relaxed.

This is compatibility evidence, **not production enablement**. Schemas were selected from live metadata solely for this fixed anonymous probe, with opaque fixture digests; no operator catalog/image was promoted. Gateway authentication, ledger enforcement, CNI, real manager admission and a Job were outside this run. Public content and ephemeral certificates remain outside Git. All owned Docker containers/networks were removed. The prior Go suite and 545 Python tests passed for the output contract; the protocol extension additionally has focused Go/SDK regression coverage. Use `hack/probe-mcp-enforcement/protocol.py` to reproduce; inspect `compatibilityPassed` separately from the always-blocked production gate.

## Production ledger and authenticated adapter follow-up

The source now implements the reviewed Kubernetes design. `MCPGrant` was
CLI-scaffolded and its CRD, DeepCopy methods and chart templates generated with
the repository tools. Its immutable spec holds a bounded serialized grant
snapshot, digest, issuer, original validity interval and finite limit. CEL
requires monotone spent capacity and irreversible revocation, prohibits status
removal, and caps validity at five minutes. Serialized snapshot JSON preserves
approved schema keywords without Kubernetes pruning them.

The manager uses a direct authenticated Kubernetes client to register before
signing or creating a Job. Existing Jobs are not reissued credentials, and
failed admission/Create does not mutate the retry candidate. The policy service
uses separate read/status-update permissions, independently verifies the JWT
and exact gateway mTLS URI, validates arguments with the existing Go 2020-12
engine, and commits a conditional debit before returning a bare ExtMCP Pass.
There is no invocation-driven registration, refund, allow cache, generic store
interface or TIDE MCP server. Ambiguous writes consume capacity without a pass;
conflict retries and operation/client/resource bounds are finite. A separate
collector removes entries ten minutes after expiry under UID/resourceVersion
preconditions; grants have no Job/Project owner reference. The namespace quota
caps retained entries at 2,048.

The ExtMCP protocol and published Go stubs are exact, checksummed copies from
the pinned agentgateway revision, with its license and an update script. The
upstream API module also includes unrelated Istio types and attempted to resolve
a Go 1.27 dependency; importing only the published wire files avoided a
toolchain change. Existing gRPC/protobuf versions were retained. See
[deployment inputs and recovery fence](../config/mcp/README.md). Default
installations do not enable the service; chart values are unchanged.

`production.py` then tested the normal policy image and pinned gateway in one
fresh Kind cluster with a dedicated kubeconfig. Two gateway paths deliberately
targeted separate policy replicas sharing one real Kubernetes ledger. **Twenty-two
checks passed; a separate production-enablement record remains false.**

| Check | Observed result |
| --- | --- |
| Registrar/policy/collector RBAC | Nine positive/negative checks passed; policy could debit but could not register or delete. Worker account could not read grants. |
| Registration | Production `RegisterAndIssue` succeeded using only the registrar account before runtime creation. |
| Service identity | A client with no certificate failed TLS; a certificate from the same CA with the wrong service URI was denied by the actual gRPC service. |
| Raw invocation | Invalid type, extra arguments, a signed but unregistered grant and a route that stripped the policy bearer all denied. A permitted call succeeded. |
| Shared finite budget | Exactly two of 32 concurrent raw calls across both gateway/policy paths succeeded. Every request reused the same JSON-RPC ID. |
| Policy restart (corrected) | The calls passed, but the selector matched no Deployments: process replacement was not established. The recovery follow-up below fixes the selector and requires changed Pod UIDs. |
| Revocation and outage | Irreversible ledger revocation denied on both paths. Scaling one policy Deployment to zero denied its gateway path without forwarding. |
| Actual upstream | Exactly four calls arrived, with only the expected arguments. Full header replacement removed the worker bearer, cookies and caller-selected scope, and retained the fixed approved upstream headers. |
| Cleanup | The runner removed its owned cluster, including after failed diagnostic attempts. |

The first positive control exposed a configuration defect: gateway JWT
authentication strips the bearer by default before ExtMCP sees headers. Setting
`jwtAuth.preserveToken: true` is necessary for this adapter and must be paired
with full backend header replacement. The final normal-image run includes both
the stripped-token negative case and upstream credential-isolation capture.
Another observed footgun is that `requiredClaims` ignores custom names; explicit
authorization expressions and independent adapter verification cover them.
Fresh CRD quota accounting initially rejected registration until its usage
counter initialized. The fixture now shortens quota resync to ten seconds and
waits for both status fields; it never disables quota admission. A temporary
diagnostic image was used only to locate the header boundary and is not the
qualified image.

Final verification passed `make lint-fix`, the full `make test` Go suite
(including real API CEL/contention tests), all **550 Python tests**, generated
chart checks, exact ExtMCP file hashes and changed-file privacy checks. Regression
coverage includes post-commit expiry, uncertain acknowledgments, bounded
conflicts, missing/mismatched/revoked grants, expiry collection/replay, exact
large JSON numbers, 2020-12 composition and registration/Job failure boundaries.
The shared Go-emitted golden also reproduced and fixed Python's narrower opaque
identity syntax (F-52).

**These results do not pass M0–M3.** This enforcement run used raw anonymous
callers and a capturing fixture, without Cilium, a running manager, an executor
Job, public upstream access, etcd rollback/restore, full HTTP/2 resource stress or
representative controller load. The separate public-server protocol run lacks
ledger/manager/Job integration. Qualify those controls together, plus trust
rotation and recovery fencing, before enabling a catalog/runtime image. Memory
remains independently unimplemented. No cloud/account operations or paid model
calls occurred; private captures, disposable credentials and deployment values
were kept outside Git.

## Checked configuration and scheduled lifecycle follow-up

The [anonymous profile](../config/mcp/qualification/README.md) now supplies one
reusable gateway policy and policy/collector workload definition to the actual
Kind runner. Byte pins and exact rendering checks reject unexpected fields,
routes and processors; independent safety assertions and dangerous mutation
tests cover the known configuration failures. This narrow fixture check is not
a production configuration compiler or an admission policy for arbitrary
Deployments. The existing CI chart job runs the lightweight regression checks.

A fresh normal-image Kind run passed **27 checks**, with a separate false
production-enablement record. It reused the production policy image from the
previous qualification and the same pinned gateway/Kind images. The added
readiness check completed authenticated single-tool discovery through both
gateways before raw invocation assertions. The 32-call burst still admitted
exactly two; exhaustion, revocation, policy outage, mTLS identity and
the four-call upstream/header capture all passed.

**Restart evidence correction:** both this 27-record run and the earlier
22-record run used a Deployment selector whose labels existed only on Pod
templates. `rollout restart` returned successfully without replacing the policy
Pods. Their repeated exhaustion checks remain evidence, but their process-restart
claim is withdrawn (F-58). The recovery follow-up uses explicit Deployment names
and checks that both Pod UIDs change before testing exhaustion again.

The real scheduled collector Job ran under its restricted account and reported
one deletion. An entry twenty minutes past expiry was removed, an entry five
minutes past expiry was retained, and all existing grant specs/statuses were
unchanged. The CronJob has finite scheduling/run deadlines, no retries, bounded
history/TTL and explicit resource limits. Quota hard and used status initialized
before registration; the 2,048-object ceiling stayed in place.

The profile configures two gateway Pods with 16 active-request slots each and
two policy Pods, using `Recreate` to avoid rolling-update surge. This accepts
update downtime; it does not prove HA, HTTP/2 capacity, administrator-enforced
scaling limits or remote cancellation. CronJob `Forbid` does not serialize manual
Jobs. These lifecycle limits are documented as configuration constraints,
separately from the observed runtime checks.

The approved route has only `/mcp`; the historical `/stripped` diagnostic is no
longer installed. Offline mutations reject bearer stripping, while the live run
still rejects an unauthenticated caller. The earlier actual stripped-bearer
observation above remains historical evidence, not a new HTTP 404 assertion.

Nine offline configuration test groups, the existing acceptance-tool tests,
Python syntax/CI wiring and chart reproducibility passed. The runner removed its
owned cluster. No application Go or verifier implementation changed in this
slice; the prior full Go/550-test Python results above are not represented as
new runs. Production remains **BLOCKED** for the combined manager/Job/Cilium/
third-party path, recovery/trust rotation, representative load and M0–M3. Memory
is still independently unimplemented.

## Cold recovery, trust replacement and HTTP/2 follow-up

A fresh normal-policy-image Kind run passed **47 checks**, with the separate
production-enablement record still false. It used the unchanged pinned
gateway/Kind/profile inputs and a derived local diagnostic image with
`h2==4.3.0`, `hpack==4.1.0`, and `hyperframe==6.1.0`; no production dependency
changed. The full required Go suite and lint passed after extending the Go
registration helper. Nine configuration and eight evidence regression tests,
acceptance-tool checks and chart reproducibility passed. The prior 550 Python
application tests remain historical; no verifier application implementation
changed in this slice.

| Check | Observed result |
| --- | --- |
| Real policy restart | Explicit Deployment names replaced both Pod UIDs. Exhaustion remained on both paths and remaining capacity succeeded. This supersedes the incorrect historical restart claims above (F-58). |
| Policy readiness | Authenticated discovery plus a non-debiting invalid-argument denial through the actual adapter passed before raw assertions and after replacement. A preceding diagnostic run exposed connection refusal after Pods were Ready; discovery alone bypassed the processor (F-59). |
| Logical rollback | An entry was captured before use, spent twice, then recreated unspent with the original immutable spec while both forwarding paths were stopped. All gateway/policy Pods were confirmed absent. This was not a physical etcd restore. |
| Registrar fencing | The old TokenRequest credential received Unauthorized for direct Create while fenced, after the same account name was recreated/rebound, and after reopening the fixture. Fresh registration used production `RegisterAndIssue` with new dispatch identities. |
| Signing trust | The still-unexpired old JWT denied at both gateways and at the independently authenticated adapter after RSA material replacement. Fresh JWTs and calls succeeded. The restored old entry stayed unspent. |
| Gateway-client trust | The old certificate with the same service URI failed against replacement CA trust; the new certificate passed. All trust consumers were restarted. No overlapping-rotation or hot-reload claim. |
| Old connection | A previously authenticated HTTP/2 connection became unusable across Pod deletion. The pinned client reported PING after GOAWAY/CLOSED; the final independent capture confirmed zero old-connection forwards. |
| HTTP/2 request allocation | TLS ALPN required `h2`. Of 32 multiplexed requests on one connection, 16 reached processing and 16 received overload 503. Across four simultaneous connections (two per replica), 32 of 128 reached processing and 96 received overload 503: 16 per replica across its connections. |
| Forwarding and debit accounting | Unique attempt keys correlated 24 slow upstream forwards with 24 durable resource-grant debits. Twelve completed successfully and twelve returned gateway timeout after forwarding. Each forwarded once; no policy-denied or overload-rejected attempt forwarded. Total upstream capture contained exactly 36 approved calls including baseline/recovery/bounds controls. |
| Byte/deadline/error limits | Oversized input returned 413 with no forward; oversized output returned 502; a seven-second remote operation hit the five-second gateway deadline (5.048s observed); upstream 503 was not retried; the next positive call succeeded. |
| Resources and collector | Four gateway/policy Pod UIDs stayed stable with zero restarts during load. Thirty-three kubelet samples showed working-set peaks summing to 43.22 MiB, each below its 256 MiB limit. The scheduled collector deleted only the old sentinel and preserved all existing specs/statuses. |
| Cleanup | The owned Kind cluster was removed, including after diagnostic failures. Private credentials/captures stayed outside Git; no model, cloud/account or public-upstream calls occurred. |

These are **component bounds, not a production capacity result**. The synthetic
hot-grant burst produced conservative policy denials and timeouts; its exact
bottleneck was not profiled. Client successes are not an upstream-attempt count
(F-60), and a spent slot need not yield a response. The capturing fixture's slow
operations have a known three-second lifetime; the probe lets them drain between
independent bursts. Its observed slow-operation peak was ten, not evidence that
remote work is universally capped at 32. Sampled working sets are not hard RSS
high-watermarks, CPU throughput guarantees or representative controller load.

The [recovery contract](mcp-recovery.md) requires a fence outside restored state,
post-restore identity replacement and fresh dispatches. This logical rollback
does not qualify physical etcd recovery, watch caches, multi-node partitions,
clock-skew monitoring or stale-manager suppression. Combined manager → actual
executor Job → gateway → approved third-party qualification under Cilium must
exercise those application boundaries and representative controller load next.
Independent memory M2 follows; M3 workload/live inference and deployment recovery
remain open. Production remains **BLOCKED**.


## Combined manager and Job follow-up

The checked local runner now drives four actual planner SDK calls, four reporter
Jobs, an MCP-enabled executor and an independent verifier through the shipped
manager. It uses the named endpoint/credential sidecar/Squid path, verified TLS,
Cilium default-deny policies, agentgateway and the authenticated Kubernetes
ledger. Two upstream fixtures expose overlapping names and require different
credentials. No dispatch envelope, MCP grant or successful Task status is
manufactured by the fixture.

The final run passed nine positive checks plus an explicit production-blocked
record. One captured `alpha/read` call with exact arguments matched one durable
debit. A separate read-only Job verified the unpredictable upstream value in
both the worktree file and its Git commit, with no uncommitted changes. Six
inference-bearing Jobs' 6 fixture cents / 80 tokens matched Project accounting;
no paid model calls occurred. The owned cluster was removed, and a separate
membership check confirmed its absence.

Runtime qualification exposed and drove fixes for root usage duplication,
reporter UID/GID/workspace access, and an obsolete controller scan that attributed
recent writes across the entire Project PVC to one Task (F-61, F-64, F-65).
The shipped runtime still enforces declared paths against its complete Git delta,
and retains sandbox/Git/evidence isolation. Required Go lint/unit-envtest,
15 executor tests and 14 combined-fixture tests passed. The full integration
suite was not rerun by this quick task.

This is a local successful path. Combined cross-scope/proxy-bypass negatives,
errors/limits, registration and Job retries, recovery/trust rotation, actual
public third-party execution and representative resource load remain open.
Cross-object usage settlement (F-63) requires fault qualification and hardening.
Memory M2 and workload/live-inference M3 follow; **production remains BLOCKED**.

## Combined negative/limit matrix follow-up

2026-09-12: `--negative-matrix` passed 26 checks and exited 0 on a fresh owned
Kind/Cilium cluster with the shipped manager. A held executor Job create drove
eight fresh unspent candidate registrations and no Task failure; release
produced exactly one debited fresh grant and a green dispatch. Raw negatives
with production-issued credentials denied without debits (missing bearer,
ungranted tool, unregistered grant, invalid/extra/oversized arguments), the
24 KiB route buffer rejected an oversized body with 413, an expired grant
denied at the gateway claim check, a two-call grant exhausted exactly with
hostile caller headers never forwarded, an upstream 503 forwarded exactly once
without retry while keeping its committed debit, and direct/proxy bypasses
were blocked. Zero calls reached the overlapping-alias upstream in either
direction, the verifier Job carried no MCP credential, and a settled restart
preserved ledger/dispatch/accounting state over an observation window.

One layered-contract boundary is now pinned: the independent policy adapter
debits a call that is valid against its own grant snapshot even when the
route's authorization later denies it (commit-before-pass, no refunds, zero
forwards). Trusted catalog resolution never issues a grant outside route
scope, so only fixture-minted credentials can reach that pairing; operators
must keep catalog permissions and route authorization aligned.

Still open after this matrix: combined stale-registrar fencing and cold trust
replacement, the approved public third-party server on the manager path,
memory M2 and M3/live evidence. **Production remains BLOCKED**.

## Combined trust replacement follow-up

2026-09-12: `--trust-recovery` passed 27 records and exited 0. After a settled
first dispatch, the manager, gateways and policy replicas stopped together;
the registrar ServiceAccount, signing trust and the gateway-to-policy CA were
replaced; and a second complete shipped dispatch — including executor grant
registration under the new registrar identity — finished green through the
independent committed-result check. A pre-rotation registrar token received
the API's Unauthorized without creating a ledger entry, an unexpired old-key
JWT denied 401 at both gateways, the pre-rotation debit stayed exactly as
settled beside exactly one fresh debit, and each round forwarded exactly once.

Two product behaviors were characterized on the way: Project/Task cleanup
finalizers require the running manager for cascade removal, and a Project
created under a live manager is initialized and planned immediately — its
workspace/repository input must exist before the manager can observe it,
which the [combined runner](../hack/probe-mcp-combined/README.md) now
reproduces and deployment documentation must preserve. Adapter-level old-JWT
and old gateway-client certificate denials remain component drill evidence;
physical etcd restore remains a deployment gate. Remaining: the approved
public third-party server, memory M2, M3/live evidence. **Production remains
BLOCKED**.

## Combined third-party follow-up

2026-09-12: `--third-party` passed 19 records and exited 0. The shipped
manager → executor Job → gateway → Microsoft Learn path ran end to end in an
owned Kind/Cilium cluster: live schemas pinned per run through the production
digest engine (negotiated `2025-06-18`), one route class of 128 KiB/15 seconds
authorizing exactly the one search tool, bounded gateway-only public egress,
one anonymous fixed query, one durable ledger debit, the validated
`structuredContent` committed and proven independently by structure and
origin (10 results, 19,522 bytes — identical to the component assessment),
and zero calls to the local fixtures. Per-run schema pinning is probe input
only: production integration still requires an operator-approved catalog with
a reviewed schema/revision trust decision and the measured requalification
interval from R3.

This closes the combined M0–M1 evidence sequence: happy path, receipt/
settlement fault matrices, negative/limit matrix, registration/Job retries,
stale-registrar fencing, cold trust replacement and one actual approved
third-party tool, all through production entry points.

## Memory M2 follow-up

2026-09-12: the independent scoped memory service is implemented and
`--memory` passed all 31 records on an owned cluster: the real executor
recalled and proposed through its dedicated scoped credential, the
marker-gated bounded ingest Job delivered the deterministic handoff, and the
gate list held — exact accepted-generation recovery across service kills,
ingest deduplication and conflict rejection, poisoning/foreign-scope/
wrong-key denials, expiration after index rebuild, preconditioned deletion
blocking resurrection, tamper fail-closed behavior with scope isolation, and
no duplicate ingest across a manager restart. Two integration defects the
lap exposed (memory/MCP admission composition; the runtime image's per-file
copy list) were root-fixed RED-first. Evidence and hashes:
[260912-kzu verification](../.planning/quick/260912-kzu-implement-memory-m2-handoff-and-recall/260912-kzu-VERIFICATION.md). Still open for M0–M3:
M3 representative workload/live-inference evidence, representative
controller load, and the deployment gates (physical etcd recovery,
external fence, clock skew, replica enforcement); memory M2 is qualified
(see the follow-up below).
**Production remains BLOCKED**.
