---
id: 260910-hvk
status: complete
gate_decision: BLOCKED
production_gate: BLOCKED
---

# Verification checkpoint

The local combined path passed. The quick task is incomplete because its
combined negative/recovery/third-party matrix has not run. M0–M3 remain open.

| Requirement | Observed evidence | Result |
| --- | --- | --- |
| Shipped dispatch path | Four planner Jobs emitted children through the actual SDK; four reporter Jobs materialized them; executor and independent verifier Jobs succeeded | PASS, local fixture |
| Named endpoint and proxy | Actual HTTPS SDK requests passed the credential sidecar, Squid and Cilium; all six inference Job receipts retained the same endpoint name/digest | PASS, deterministic inference only |
| Manager-created MCP grant | One Kubernetes grant, one durable debit, one captured `alpha/read` forward with exact arguments | PASS, local fixture |
| Backend credential replacement | Both TLS fixtures observed only their own configured backend bearer | PASS, local fixture |
| Independent product receipt | Separate read-only Job compared the unpredictable upstream value with both `result.txt` and `HEAD:result.txt`; clean worktree; commit `f2ec957a856d51860a09ff1b4e33533d8f26be5a` | PASS |
| Usage reconciliation | Six inference-bearing Jobs reported 6 fixture cents and 80 tokens; final Project tally matched | PASS, happy path only; F-63 remains open |
| Cleanup | Runner exited 0 and deleted its unique owned cluster; subsequent Kind membership check confirmed absence | PASS |
| Required Go checks | Final `make lint-fix` reported zero issues; final `make test` exited 0 | PASS, unit/envtest tier; `test-int` not rerun |
| Runtime output enforcement | 15 executor tests, including undeclared and self-committed writes and unrelated shared artifacts | PASS |
| Probe regressions | 14 combined fixture tests, 9 configuration groups and 8 resource-evidence groups | PASS |
| Combined negative/recovery, public MCP, memory, M3 | Not yet executed in this runner | OPEN |

Manager image: `sha256:cfd0815a6a96841af7d6cda89fb899fe7dd08d8b1986040ba439715aed2514fa`.
Runtime image: `sha256:e89dbed8590f07a57b9a36999324d7265491836f905a4e412a48ea0556040135`.
The runner pins Kind 1.33.7, Cilium 1.20.1 and agentgateway 1.5.0 by digest/checksum.
These local image identities do not approve a production catalog or deployment.
The checked Python runner/fixture sources were compared byte-for-byte with the
successful run's saved source snapshot and matched.

## Diagnostic history and false-positive controls

- The root-planner stale-snapshot regression failed before the atomic tally
  correction. Failed-write and committed-write/lost-response cases passed after.
- Reporter group omission and missing explicit user each failed a regression;
  the combined run, not the initial Go suite, exposed containerd's UID/GID rule.
- The earlier combined run failed 17 shared-PVC output paths despite a correct
  executor commit. Removing the obsolete global scan allowed the actual
  verifier and independent artifact checker to complete.
- Strengthening the controller violation test exposed a swallowed Kubernetes
  422: its completed Job lacked required status fields. It now checks API
  errors, uses valid completion status and requires the Failed condition/cost.
- The first successful Task run stopped at the evidence comparator because the
  SDK sent `_meta: {}`. The final comparator accepts only absent/empty metadata;
  nonempty/null metadata, changed tools/arguments and duplicate forwards fail.

Full source snapshots, Kubernetes objects, logs and request captures remain in
private temporary evidence because they include disposable credentials. The
checked-in runner and regressions reproduce the public observations without
publishing those credentials. No model provider or cloud account was called.


## F-68 settled restart and receipt lifetime — 2026-09-12

A fresh owned Kind/Cilium run with rebuilt shipped images and runner checkpoint
`76f00af3` passed thirteen checks and exited 0. After actual planner/executor/
verifier completion, a new Ready manager Pod preserved six original Job/Pod
receipt identities and exact message hashes, with unchanged 6-cent/80-token
accounting. The same receipts survived beyond the latest Job completion plus
610 seconds. Independent Git/result and one-forward/one-debit checks passed.
All saved runner sources match; owned-cluster absence was independently checked.

This adds settled restart and new-Job TTL-controller retention evidence only.
The broader interrupted-settlement/negative/recovery/public-third-party matrix
is still open, as are memory/M3 and production. Detailed F-68 evidence is in
`260910-jvl-VERIFICATION.md`; private captures were not committed.


## Interrupted executor settlement — 2026-09-12

Fresh owned runtime run `8a31cf9e` / `--settlement-recovery`: 15 checks PASS,
exit 0, source snapshot matched, cleanup independently confirmed. A scoped
admission fault denied the executor acknowledgement after the real Project
charge reached 5 cents/70 tokens. Manager replacement recovered the pending
record and source ack; independent verification finished at 6 cents/80 tokens.
Another settled restart preserved all six original receipts and accounting.
One MCP forward/debit and the independent committed-result check passed.

This is executor tally-to-ack recovery evidence, not full negative/recovery
matrix completion. Missing receipts, legacy migration, panel/reduce runtime,
public third-party and memory/M3 remain open. Details and private evidence
fingerprint are in the active `260910-jvl` verification record.


## Missing executor Pod and legacy TTL migration — 2026-09-12

Runner `d0b07fe9` / `--missing-executor-receipt` passed 16 owned Kind/Cilium
checks, exited 0 and cleaned up; source snapshot and cluster absence were
independently verified. The real executor completed while its charge was
blocked. With the manager stopped, its controlling Pod was removed, a legacy
TTL was added, and the default endpoint reserve changed from the original
Job's 100-cent estimate to 1100 cents. Startup removed the TTL; the controller
acknowledged the original 100-cent unknown estimate once, leaving 104 cents /
40 tokens / one unknown dispatch and a Failed Task without verifier dispatch.
A second restart preserved the complete fallback accounting snapshot. The
independent committed-result and one-forward/one-debit checks also passed.

Missing/ambiguous panel/reduce and API-failure runtime cases remain open.
Detailed evidence and the initial missing-image preflight failure are recorded
in `260910-jvl-VERIFICATION.md`. Production remains BLOCKED.


## Pinned Task panel recovery — 2026-09-12

Fresh owned run `3951b210` passed 22 checks and exited 0. The real K=3 quorum
panel retained its original cohort after manager defaults changed to K=1.
Authoritative Pod-list denial and an unlabelled duplicate owner each blocked
collection without charging. After one original receipt was removed, the two
readable seats retained their usage, only the missing seat received its original
estimate, and unavailable quorum evidence produced VerifyHalted/VerifyBlocked.
Accounting was 107 cents / 90 tokens / one unknown aggregate; a further manager
restart preserved the full snapshot. Independent committed-result and one MCP
forward/debit checks passed. Source snapshots match and owned-cluster absence
was independently verified.

The 44 offline tests and failed-attempt diagnoses are recorded in the active
`260910-jvl` verification. Filter/tournament runtime, F-70, remaining combined
qualification, public third-party and memory/M3 stay open. Production BLOCKED.


## Combined negative/limit matrix — 2026-09-12

Runner `177d68a9` / `--negative-matrix` passed all 26 named checks (29 records)
and exited 0 on a fresh owned Kind/Cilium cluster. Evidence
`tide-mcp-combined-eyx7bg8g`, report SHA256
`c485d9cf42978d83078c5cb21b55163d86c4e3843eba3e6db35c9d698c4fecf6`, log
`/tmp/tide-hvk-negative-lap3.log`; saved runner sources match the commit and
owned-cluster absence was independently confirmed.

Observed on the combined path with the shipped manager (image config
`8536957b814b`): an owned admission fault denying the executor Job create drove
eight fresh unspent candidate registrations with no executor Job and no Task
failure; after release exactly one fresh grant was debited once (9 total
registrations) and the dispatch completed green through the independent
committed-result checker. Production-issued raw credentials then proved:
missing bearer 401; ungranted tool, unregistered signed grant, invalid-type,
extra-argument and schema-oversize all adapter-denied without debit;
transport-oversize 413 at the 24 KiB route buffer; expired grant 403 at the
gateway claim check; two-call exhaustion exact with hostile caller headers
never reaching the upstream; upstream 503 forwarded exactly once, never
retried, with its committed debit retained; direct-upstream and Squid CONNECT
bypasses blocked by Cilium/proxy boundaries; beta received zero calls in both
overlapping-alias directions; the verifier Job carried no MCP credential; and
a settled manager restart preserved the exact ledger, Job set and Project
accounting over a 20-second observation window.

Lap 1 (evidence `tide-mcp-combined-wzxcsp74`) failed only on a harness
expectation: the independent adapter debits a call that is valid against its
own grant snapshot before the route's authorization denies it (commit-before-
pass, zero forwards). The contract is now pinned as overlap spent == 1; trusted
catalog resolution never issues a grant outside route scope, so the pairing is
unreachable via the shipped manager. Lap 2 failed at Kind node readiness
before any product logic (environment transient) and cleaned up.

Remaining in this matrix: combined stale-registrar fencing/cold trust
replacement, the approved public third-party server, memory M2 and M3/live
evidence. Production remains BLOCKED.


## Combined stale-registrar fencing and cold trust replacement — 2026-09-12

Runner `10e2cd48` / `--trust-recovery` passed all 27 records and exited 0.
Evidence `tide-mcp-combined-lg3a89ka`, report SHA256
`8167edb48d2b2bd3f5643da1db693a8567442666277c8ae843a79b80acf216ae`, log
`/tmp/tide-hvk-trust-lap4.log`; sources match the commit and owned-cluster
absence was independently confirmed.

Observed: the first full dispatch settled one debit; the superseded Project's
cascade was removed under old trust (cleanup finalizers require the running
manager); the manager, both gateways and both policy replicas then stopped
together. The registrar ServiceAccount was recreated, the signing key/JWKS/
policy verification key replaced, and the gateway-to-policy authority rotated
to a new CA while the worker-facing gateway identity kept the original trust.
The second Project, its seeded repository and declared branch were created
under the fence before any manager could observe them, reproducing round-one
bootstrap ordering. Under only the new trust: a pre-rotation registrar token
received the API's canonical Unauthorized on create with no ledger object; an
unexpired old-key JWT received 401 at both gateways; a second full shipped
dispatch (planners, reporters, executor grant registered by the new registrar
identity, verifier) completed green through the independent committed-result
checker; the pre-rotation debit remained exactly as settled beside exactly one
fresh debit; and each round forwarded exactly once with nothing reaching the
overlapping upstream.

Scope: adapter-level old-JWT denial and old same-URI gateway-client
certificate denial remain component evidence (`hack/probe-mcp-enforcement`
47-check drill); physical etcd restore stays a deployment gate. Lap history:
lap 2 (RED) exposed the manager's init Job racing the runner seed and the root
planner dispatching before the repository existed when a Project is created
under a live manager — the branch now seeds before manager observation
(`fbcb5def`); lap 3 (RED) surfaced the fenced token denial as a client-side
openapi validation error — the create now records the API's own denial
(`10e2cd48`); lap 1 hit the Docker Desktop name-index desync, repaired by
re-tagging the identical image ID. Remaining: public third-party server,
memory M2, M3/live evidence. Production remains BLOCKED.


## Approved public third-party server on the combined path — 2026-09-12

Runner `552c4b8f` / `--third-party` passed all 19 records and exited 0.
Evidence `tide-mcp-combined-1i0drj9k`, report SHA256
`7c25d86a1159cc5d63d581a46272e2cb1b0da759b7c2bfca231551595c718532`, log
`/tmp/tide-hvk-learn-lap3.log`; sources match the commit and owned-cluster
absence was independently confirmed.

Observed end to end with the shipped manager: anonymous pre-cluster discovery
pinned the live Microsoft Learn search tool's input/output schemas through the
production digest engine (negotiated `2025-06-18`, input digest
`b1d7589b…`, output digest `83747c82…`) as per-run probe inputs; the catalog
and route authorized exactly that one tool on the deliberate 128 KiB/15-second
class with bounded gateway-only public 443 egress; the manager registered the
executor grant, the executor's bridge called the public server once through
the gateway with the fixed anonymous query, and the validated
`structuredContent` JSON was committed. The independent checker proved the
result structurally — 10 documentation results, 19,522 bytes, every URL on
the approved origin, clean committed worktree (bytes identical to the earlier
component assessment). Exactly one durable ledger debit; the local alpha/beta
fixtures received zero calls; live metadata acceptance approved no production
catalog.

Lap history: lap 1 (RED, evidence `tide-mcp-combined-6yc8h0nx`) completed the
live third-party call and its single debit but my fixture's result correlation
was still pinned to alpha_read and 422'd the loop — the product path was green
throughout (`832c89ce`); lap 2 (RED) proved full Task success and single
debit, failing only on the harness's assumption that untouched fixtures had
written a capture file (`552c4b8f`). Remaining for M0–M3: memory M2, M3/live
inference evidence, representative load. Production remains BLOCKED.


## Foreign-scope denial completion and required Go checks — 2026-09-12

Runner `be8eb591` / `--negative-matrix` lap 4 passed all 29 records and
exited 0 (evidence `tide-mcp-combined-94l1ll2x`, report SHA256
`2784166de621235af110ff0130c8f44cd52cb162835451cde94c38c3f89a8fbf`, log
`/tmp/tide-hvk-negative-lap4.log`; sources match, cluster absence confirmed).
Issue-only credentials carrying a foreign project UID and a foreign namespace
each denied 403 at the pinned route authorization with no ledger interaction,
completing the M0 cross-project/namespace/role denial line on the combined
path alongside every earlier lap-3 case (all reproduced).

Required checks after this task's Go additions (hack-only mains): final
`make lint-fix` reports zero issues (two long-line offenses in the register
helper were wrapped) and the full `make test` tier exited 0 with 44 packages
ok (`/tmp/tide-hvk-{lint,gotest}.log`). The 116 offline runner tests pass.
