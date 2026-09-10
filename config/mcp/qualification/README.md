# Anonymous MCP qualification profile

This is the fixed input to the [owned Kind component probe](../../../hack/probe-mcp-enforcement/README.md#production-ledger-and-authenticated-extmcp-integration).
**Production remains BLOCKED.** These files are not included in the default
Kustomize installation or Helm chart. They are not production deployment values
or a validator for arbitrary operator configurations.

`gateway.json` holds the reviewed, single-route gateway policy. `workloads.json`
holds separate policy/collector accounts and bindings, policy workload limits,
and the collector lifecycle. Both files are byte-pinned in
[`configuration.py`](../../../hack/probe-mcp-enforcement/configuration.py).
The renderer permits only two explicit policy targets and a local policy image
tag. It splits the policy template into two one-replica Deployments/Services so
the test deliberately exercises both processes against the same ledger.
The runner supplies ephemeral anonymous TLS/JWT material outside Git and applies
the shared [ledger roles and quota](../roles.yaml).

Run the offline regression checks without a cluster or extra Python packages:

```sh
python3 hack/probe-mcp-enforcement/test_configuration.py
python3 hack/probe-mcp-enforcement/configuration.py
```

The runner checks the same rendered documents before applying them. Duplicate
JSON keys, oversized/invalid input, unreviewed file changes and any extra or
changed rendered field fail closed. Known-dangerous mutation tests cover JWT
time/scope policy, bearer preservation, final request-only mTLS ExtMCP, exact
tool/target identity, complete backend header replacement, deadlines, bytes,
retries, replicas and collector identity/lifetime. The check deliberately does
not interpret arbitrary CEL or silently accept new configuration features.

The fixture configures two gateway Pods, each with 16 active-request slots, and
two policy Pods with bounded process resources. Deployments use `Recreate` so
normal rolling-update surge cannot add capacity; this permits update downtime.
No autoscaler is installed. These are fixture limits, not a proven HTTP/2 load
envelope or a bound on remote work that survives a gateway timeout. Administrative
scaling, terminating processes and production availability need separate review.

The collector runs every minute under its own service account, with no signing
key or TLS Secret. `Forbid`, a 30-second starting deadline, a 45-second Job
deadline, zero retries, finite Job history/TTL and CPU/memory limits bound this
lifecycle. `Forbid` covers Jobs created by that CronJob; it does not serialize
manually created Jobs. The probe tests the actual scheduled Job, deletion of an
entry more than ten minutes past expiry, retention inside the grace interval,
and unchanged existing grant state. It waits for initialized quota hard/used
status and positive authenticated discovery through each gateway before raw
admission assertions. Those assertions are not retried.

To change the contract, review the fixture diff and its independent safety
assertions, update its SHA-256 pin, and rerun both offline checks and the actual
Kind probe. A pin edit alone is not qualification. Record the image identity and
new evidence, including limitations; private captures stay outside Git. Recheck
processor ordering and upstream headers for every new route or third-party
transport. The [follow-up](../../../docs/mcp-qualification.md#cold-recovery-trust-replacement-and-http2-follow-up)
records the cold trust-replacement/logical-rollback and HTTP/2 component evidence.
Physical recovery and external fencing, combined manager/Job/Cilium tests,
representative controller load and M0–M3 remain required before production enablement.
