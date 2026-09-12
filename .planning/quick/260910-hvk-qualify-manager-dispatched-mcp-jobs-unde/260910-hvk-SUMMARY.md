---
id: 260910-hvk
status: complete
production_gate: BLOCKED
---

# Combined manager qualification — complete; production BLOCKED

The reproducible local runner uses the shipped manager, reporters, LangGraph
runtime and credential sidecar with deterministic HTTPS inference, two TLS MCP
fixtures, agentgateway, the authenticated adapter and Kubernetes ledger under
Cilium. It seeds only anonymous Git input; actual planner Jobs and reporters
create the hierarchy, and the executor receives a manager-created grant.

## Findings and corrections

- F-61: a stale root-planner completion charged one dispatch twice. Deterministic
  stale-snapshot and uncertain-write regressions drove atomic Project tally and
  marker settlement (`03dfbb36`). Other levels' settlement remains open (F-63).
- F-62: a shortened Service hostname resolved through the host resolver but
  failed Squid CONNECT. The full Service hostname passed complete proxy/TLS
  readiness and actual SDK inference in fresh clusters. DNS search behavior is
  a hypothesis; no Cilium denial was established.
- F-64: reporters could not write the group-owned workspace. The initial
  group-only correction (`aa9a2eba`) failed containerd sandbox creation despite
  passing Go tests. Pinning the existing reporter UID with the shared group
  (`2e1589de`) passed: four hierarchy reporters created the Task in the next run.
- F-65: the actual executor then made one MCP call, consumed one durable debit
  and committed one declared file, but the controller rejected 17 unrelated
  shared-PVC paths. Retire the obsolete global mtime scan; retain the runtime's
  complete Git-delta scope check, sandbox and protected-evidence boundaries.
  The old violation test asserted only `phase != Pending`; its replacement
  requires a real failed condition and preserved cost.

## Evidence boundary

The final local run passed all nine positive checks plus the explicit
production-blocked record and exited 0. Ten shipped TIDE Jobs succeeded: four
planners, four reporters, an executor and an independent verifier. A separate
read-only checker proved exact upstream content in a clean committed worktree.
One durable debit matched one captured authorized forward. Final Project usage
matched six inference-bearing Jobs: 6 fixture cents / 80 tokens, with no paid
calls. The owned cluster was deleted and its absence independently checked.
The output correction is committed as `406163f2`.

Final required Go lint/unit-envtest, 15 executor tests, 14 combined fixture tests,
9 configuration groups and 8 resource-evidence groups passed. See
[verification](260910-hvk-VERIFICATION.md) for scope and diagnostic corrections.

Run 7 reached the executor using all four real planner/reporting levels. Its
captured inference sequence was four `ChildCRDEmission` calls followed by
`alpha_read`, `write_file` and completion. The ledger recorded one debit and
the upstream recorded one `tools/call`. The Task failed at F-65, so this is
diagnostic evidence, not a successful combined acceptance run.

Raw logs, manifests, source snapshots, request captures and disposable credentials
remain in private temporary directories outside the repository. Runners use
unique cluster names and private kubeconfigs, capturing evidence and deleting
only their own clusters. The unrelated existing cluster and user-owned
`.playwright-mcp/` are untouched.

## Completion — 2026-09-12

The full combined matrix is executed through production entry points. On top
of the happy path and the F-63/F-68 settlement/receipt fault matrices
(recorded under 260910-jvl): the negative/limit matrix (26 checks — scope/
alias/bypass/limit denials, exhaustion, upstream-error no-retry accounting,
manager Job-create retries with fresh candidate registrations, verifier
no-grant, settled-restart stability); stale-registrar fencing and cold trust
replacement with a second complete dispatch under only the new trust
(27 records); and the approved anonymous public documentation server driven
live through the shipped manager/executor/gateway path with per-run pinned
schemas and an independent structural receipt (19 records). Detailed
evidence, lap histories and report hashes are in
[verification](260910-hvk-VERIFICATION.md); all laps' product failures were
zero — every RED lap was harness machinery, and two product behaviors were
characterized (route-denied adapter debit after commit-before-pass; immediate
Project initialization under a live manager).

## Remaining beyond this task

Independent memory M2, M3 representative workload/live-inference evidence,
representative controller load and the deployment gates (physical etcd
recovery, external fence, clock skew, replica enforcement) remain open.
No paid calls or cloud/account operations were used. Production remains
BLOCKED until M0–M3 actually pass.
