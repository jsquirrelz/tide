# MCP recovery and trust replacement

Production remains **BLOCKED**. This is an operational recovery contract and an
owned-fixture qualification procedure, not an automatic rollback detector or an
enabled deployment. The policy process loads one RSA verification key and its
mTLS trust at startup. Use coordinated cold replacement, accepting downtime.
Overlapping key sets, hot reload and availability during rotation are unsupported.

## Fence before touching recovered state

Restoring an older ledger can restore already-spent capacity. A normal process
restart preserves the ledger; it does not exercise this failure mode. Neither a
monotone CRD status rule nor an allow-cache policy can detect restored storage.
The recovery coordinator must control a fence outside the state being restored.
A Deployment scale or RoleBinding deletion in that same snapshot is insufficient
as the durable disaster-recovery fence: restoring the snapshot can undo it.

1. Stop all issuers/managers and revoke their registration credentials. Close
   gateway ingress and forwarding, stop every gateway and policy replica, and
   verify old processes and connections are gone. Fence reconcilers and external
   automation that could restart them. A scale command returning successfully
   does not establish that its Pods stopped.
2. Restore or replace the ledger while that external fence remains closed.
   Recreate service identities **after** restoration, so old Kubernetes tokens
   cannot regain access when role bindings return. Keep new issuance stopped
   until storage and registration permissions are verified. Kubernetes documents
   service-account deletion/recreation as a way to invalidate its short-lived
   tokens. [Service-account token administration](https://kubernetes.io/docs/reference/access-authn-authz/service-accounts-admin/).
3. Replace signing authority and distribute its new verification material to
   every gateway and policy instance. Replace gateway-client trust and identity;
   drain old connections by stopping all consumers. Provision only the new
   trusted issuer with registration and signing access. Re-signing restored
   dispatches under new authority is forbidden: start fresh dispatch identities,
   do not revive old snapshots or queued work automatically.
4. Start policy and gateway consumers from the new material while public/job
   ingress remains fenced. Verify configuration identity, authenticated discovery,
   the actual gateway-to-policy path (discovery bypasses request-only ExtMCP),
   and fresh registered positive controls through each path. Prove an unexpired
   old JWT denies both at the gateway and at the independently authenticated
   adapter. Prove an old same-URI gateway-client certificate denies against the
   new CA while the new certificate works. Test old registration credentials
   after bindings have been restored, not only while the binding is absent.
5. Verify the restored old entry stays unspent despite replay attempts and that
   upstream captures contain only approved positive controls. Reopen ingress
   only after every check passes. Failure leaves the fence closed; do not roll
   back verification keys to regain availability.

This invalidation procedure avoids waiting out old worker JWTs. The alternative
five-minute lifetime plus bounded clock margin wait remains a documented design
option, not the selected drill. It must also stop stale issuance and reject
expired queued registrations. Rotation does not cancel already admitted remote
work; ingress shutdown and the documented forwarding/request lifetime determine
the drain interval, and remote completion needs an upstream contract.

## Physical restore drill (2026-09-12)

The since-removed combined runner's `--etcd-recovery` drill executed steps 1–5 against a
real etcd snapshot restore on an owned kind control-plane (27 records,
260912-mq2): restored spent capacity demonstrated, the in-snapshot fence
undone by the restore exactly as documented (requiring the external
coordinator to re-fence restored state and remove resurrected ghost pods),
identity and signing replaced under the closed fence, a still-valid old-key
credential denied at both gateways, the restored entry unspendable, and
fresh dispatch identities required for the only successful path back.
Multi-node quorum restore and partition behavior remain deployment work.

## What the fixture exercises

`hack/probe-mcp-enforcement/production.py` uses only its owned Kind cluster and
dedicated kubeconfig. It snapshots an unspent registration, consumes both slots,
stops gateway/policy Pods, deletes the registrar principal, and recreates the old
registration with no spent state. This is a **logical ledger rollback**, not a
physical etcd restore. The trusted test process outside that cluster controls
the sequence. It rotates signing key material and the anonymous CA, recreates
the registrar, registers new dispatch IDs through the production Go issuer, and
restarts every trust consumer. The fixture deliberately replaces RSA material
under the same test `kid`; cold restart and the independent adapter must reject
the previous key even then. No key cache or overlapping-rotation claim follows.

The anonymous diagnostic caller alone receives test gateway credentials to test
the adapter independently. Worker Jobs must never receive gateway-client keys.
All credentials and captures stay in a private temporary directory outside Git.
The existing gateway configuration pins and backend header replacement remain
unchanged. The held HTTP/2 connection crosses actual Pod deletion, and old JWTs
must still be unexpired at the negative checks.

A full etcd recovery also needs watch-cache invalidation and orchestration state
reconciliation. etcd recommends revision bumps and marking the restored revision
compacted for Kubernetes/watch consumers. That physical recovery, infrastructure
fencing, multi-node partitions, clock-skew monitoring, stale-manager dispatch
suppression and operator automation require a separate deployment recovery drill.
[etcd recovery guidance](https://etcd.io/docs/v3.6/op-guide/recovery/).

The [qualification report](mcp-qualification.md) records actual outcomes and
remaining limits. Combined manager → executor Job → gateway → third-party tests
under Cilium and representative controller load follow this component work;
independent memory remains the subsequent M2 gate.
