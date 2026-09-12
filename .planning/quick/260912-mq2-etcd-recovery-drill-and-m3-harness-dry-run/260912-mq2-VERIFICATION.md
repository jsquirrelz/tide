---
id: 260912-mq2
status: complete
gate_decision: BLOCKED
production_gate: BLOCKED
---

# Physical etcd recovery drill — 2026-09-12

Runner (through the fresh-identity fix committed after lap 4) /
`--etcd-recovery` lap 5 passed all 27 records and exited 0. Evidence dir per
lap-5 log `/tmp/tide-mq2-etcd-lap5.log`, report SHA256
`8ec670f76c9a65bc9ac59e8ad212f6e1e405bbf736889492db748c08d9ffba12`; sources
match the working tree and owned-cluster absence was confirmed.

Observed against docs/mcp-recovery.md steps 1–5 on an owned kind
control-plane: after the settled baseline dispatch, an etcd snapshot was
taken inside the node, one more real ledger debit landed past the snapshot
(spent 0→1), all five authority consumers were fenced and confirmed gone,
and the snapshot was restored by static-pod manifest removal, data-dir swap
and kubelet restart. The restored ledger showed the debit reverted (spent
1→0) — the restored-spent-capacity hazard demonstrated physically. The
external coordinator then re-fenced the RESTORED state (the restore
resurrects pre-fence replicas and stale Ready pod status — live proof of
the contract's "restoring the snapshot can undo it" clause), replaced the
registrar ServiceAccount and signing trust under the closed fence, and
reopened: a freshly minted old-key credential with valid claims denied 401
at both gateways; the restored grant stayed unspendable; and a
fresh-identity registration under new trust succeeded with exactly one
debit — re-registering the RESTORED dispatch name was itself denied by the
ledger, confirming the fresh-identities requirement.

Lap history (all REDs were contract-predicted behaviors the drill turned
into executable evidence): lap 1 harness grants-file read; lap 2/3 the
in-snapshot fence insufficiency and ghost-pod resurrection (external
re-fence + force removal added); lap 4 the restored-name registration
denial (recovered- identity mode added).

Scope: single-node kind etcd; multi-node quorum restore, watch-cache and
partition behavior remain deployment-environment work.


# M3 comparison harness dry run — 2026-09-12

Every combined lap now emits a workload-metrics record and
`workload_compare.py` pairs a memory-off baseline against a memory-on run
(commit `a51b95b3`). The deterministic dry run completed both laps on owned
clusters at byte-identical fixed inputs: baseline (verified, 6 cents / 80
tokens / 8 inference calls / 239.6s, memory-on lap report SHA256
`e6f47c38e494d80c0c1a7725cd07fea07227ef1fa3d5fb869b612056b634da9e`, all 31
M2 records green again) versus with-memory (verified, 6 cents / 100 tokens
/ 10 inference calls / 400.3s — the deltas are exactly the fixture's one
recall search plus one proposal iteration and the M2 fault-drill overhead).
The paired report (`/tmp/tide-mq2-compare.json`) records completion parity,
the deltas, recall activity, gate BLOCKED, and the live-only metrics
(retrieval precision/recall, recurrent-defect and false-success rates) as
unmeasured. The authorized live M3 lap reuses this harness unchanged with a
real endpoint at fixed model/repo/prompt versions.

Production remains BLOCKED behind the live M3 lap (explicit paid-call
authorization required) and the deployment-environment gates.
