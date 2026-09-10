# MCP policy deployment inputs

Production remains **BLOCKED**. This is a source integration and role definition,
not an enabled installation. Keep deployment-specific values and credentials out
of this repository. The fixed Helm values contract is unchanged.

The [checked anonymous profile](qualification/README.md) supplies the reusable
gateway policy, bounded policy workloads and scheduled collector for the owned
Kind probe. Its byte pins and mutation checks protect that fixed qualification
input; they do not validate arbitrary production configuration.

Install the generated MCPGrant CRD and apply `roles.yaml` **in a dedicated ledger
namespace**, with no worker/tenant RoleBindings there. Bind the manager service
account to `mcp-registrar`; bind separate policy and collector accounts to
`mcp-policy` and `mcp-collector`. Do not bind the generic scaffolded grant editor
or admin roles to workers or the policy service. Keep the 2,048-object quota;
exhaustion blocks new registrations. Run collection at least once a minute.
Wait for both quota hard and used status before treating registration as ready.
An unknown usage counter correctly denies new grants; do not bypass quota
admission during startup.

Build with `docker build -f images/mcp-policy/Dockerfile -t tide-mcp-policy:local .`.
The service accepts no HTTP registration: the manager's authenticated Kubernetes
client creates immutable registrations before signing. Required manager config
adds `TIDE_MCP_LEDGER_NAMESPACE` to the four existing issuer/catalog variables.

Policy process configuration (all paths are mounted operator-provided files):

- `TIDE_MCP_LEDGER_NAMESPACE`
- `TIDE_MCP_ISSUER`, `TIDE_MCP_KEY_ID`, `TIDE_MCP_VERIFY_KEY_FILE` (RSA public PEM)
- `TIDE_MCP_GATEWAY_URI` (exact `spiffe://...` URI SAN on the gateway client certificate)
- `TIDE_MCP_TLS_CERT_FILE`, `TIDE_MCP_TLS_KEY_FILE`, `TIDE_MCP_CLIENT_CA_FILE`
- Optional `TIDE_MCP_LISTEN_ADDR` (default `:9443`); local probes alone use an explicit `TIDE_MCP_KUBECONFIG`.

Use TLS 1.3 and a private ClusterIP. The gateway's ExtMCP remote backend uses
`policies.backendTLS` with `cert`, `key`, `root` and exact policy-service
`hostname`. Configure `requestHeaders.allowed: [authorization]`,
`methods: {tools/call: request}`, and `failureMode: failClosed`. Keep it last among
semantic request processors. It accepts no metadata context and returns a bare
Pass only. Set `jwtAuth.preserveToken: true` so the authenticated bearer reaches
ExtMCP: the gateway strips it by default. Pair this with full upstream header
replacement so the worker bearer cannot reach a third-party server. Exact JWT/time/revision/tool
policies, byte/deadline caps, no retries/hedging/redirects and bounded gateway
replicas remain independently required. No response hook is implemented.

Run `mcp-policy collect` as a separate bounded CronJob using only the collector
account, namespace and Kubernetes API access. It deletes only entries more than
ten minutes past their immutable expiry, at most 32 pages of 100 per run, with
UID/resourceVersion preconditions. It never creates or debits entries. Grant
objects deliberately have no owner reference: Project/Job garbage collection
must not remove a still-usable budget. Revocation uses a conditional status
update to `revoked: true`; it cannot be undone.
The qualification CronJob uses `Forbid`, finite start/run deadlines, no retries,
and bounded Job history/TTL. Manual Jobs are outside CronJob concurrency control.

Use a read-only root filesystem, non-root UID 1000, dropped capabilities,
no privilege escalation, seccomp, CPU/memory limits and a maximum of two initial
policy replicas. Only gateway Pods should reach port 9443; only policy/manager/
collector service accounts should reach their permitted ledger API operations.
The process admits at most 32 simultaneous checks, 16 connections, eight streams
per connection and 64 KiB protobuf messages. Kubernetes clients and operation
lifetimes are bounded. These settings are not a remote-execution cancellation
contract or production capacity proof.
Pod readiness alone does not prove client connectivity: require authenticated
discovery through each gateway before qualification assertions. Bound rollout
surge as well as desired replicas; the fixed fixture uses `Recreate` and accepts
update downtime. The fixed profile now has HTTP/2 multiplexing and sampled-memory
evidence; representative controller load and production resource enforcement
remain unqualified. See the [qualification results](../../docs/mcp-qualification.md#cold-recovery-trust-replacement-and-http2-follow-up).

Clock skew must be bounded by one second. The policy conservatively excludes the
first and last second of credential validity. Synchronize clocks and fail closed
on loss of that assumption. Restoring etcd can restore spent capacity: stop and
fence registration, signing and forwarding, invalidate old signing authority or
wait out all prior five-minute validity plus clock margin, reject expired queued
registrations, and verify state/trust before reopening. Merely restarting a
policy replica does not refill counters. Public-key or client trust changes
require coordinated process/gateway restarts; overlapping rotation is not yet a
qualified guarantee. The [recovery procedure](../../docs/mcp-recovery.md) specifies
the external fence, fresh dispatch identities, post-restore registrar replacement
and old-authority negative controls. A fence stored only in the restored cluster
cannot protect against restoration of its own prior state.
