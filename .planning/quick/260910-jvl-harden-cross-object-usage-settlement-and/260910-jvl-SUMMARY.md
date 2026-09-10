---
id: 260910-jvl
status: incomplete
production_gate: BLOCKED
---

# Accounting recovery — active checkpoint

F-66 is fixed in `e1a8aa4f`. A stale rolling-window reset could erase a charge
already recorded in the new window. A failed reset also zeroed the caller's
in-memory tally and the controller continued evaluating its cap. Deterministic
tests reproduced both behaviors before the correction.

The reset now re-reads persisted state on each optimistic retry, checks Project
UID, and only refreshes the caller's budget after a successful no-op/read or
confirmed write. Failed/uncertain resets return an error from the controller
gate. Completion markers and the cumulative unknown-cost diagnostic survive
window expiration. Focused tests, `make lint-fix` and `make test` passed.

The F-63 source audit now covers all 13 production additive rollup sites, not
only the three child planners. Some paths charge before marking completion;
others mark before charging or release reservations after a swallowed write
failure. See [settlement notes](260910-jvl-SETTLEMENT-NOTES.md). Those source
observations still need handler-level fault injection. A bounded Project pending
transaction is a candidate, not an implemented or qualified protocol.

The requested turbovec assessment is recorded in the memory design. It is an
optional future compressed retrieval index behind the independent memory
service. Stable-ID filtering, empty-set behavior and single-writer limits need
adapter tests. No dependency was installed and the memory/deployment gates were
not expanded.

## Remaining work

1. Complete Task 1's child-planner stale/uncertain-write reproductions and expand
   fault injection to executor, verifier and reduce families.
2. Specify and implement bounded cross-object settlement (Task 2), accounting for
   authoritative reads, stale attempts, UID replacement, terminal transitions,
   leaf cost, reservations and recovery after every write boundary.
3. Rebuild the manager and rerun affected combined accounting/recovery cases in
   an owned Kind/Cilium cluster (Task 3); continue 260910-hvk's negative/recovery,
   trust, resource and approved third-party matrix afterward.

M2 memory and M3 representative/live inference remain subsequent requirements.
No paid calls or cloud/account operations occurred. No cluster was created or
modified in this slice. User-owned `.playwright-mcp/` remains untouched.
