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

F-63's child-planner correction is committed as `4f7680ea`. Nine handler cases
reproduced a ten-cent dispatch charged twice across Milestone/Phase/Plan. They
now commit the Project tally with one bounded pending record, acknowledge the
source and clear the record. Conditional API writes validate cached source and
Project snapshots. Project reconciliation uses an API reader for deleted-source
recovery, and a pending-record watch triggers recovery without a spec change.

Tests pass for all six write boundaries before/after commit, stale source and
Project cache reads, source deletion/replacement, prior attempts, spec changes,
concurrent duplicate/distinct completions and rolling-window reset. Go's race
detector, the real API fencing/deletion cases, the three existing child-planner
envtest cases, required lint and the full Go unit/envtest tier passed. API types,
CRDs, deepcopy and Helm CRD output are synchronized; the chart reproducibility
hook passed.

Ten additive rollup sites remain in executor, verifier and reduce paths. They
still need handler-level fault injection and migration. See
[settlement notes](260910-jvl-SETTLEMENT-NOTES.md), including an unconfirmed
attribution risk when mutable ancestor references change after dispatch.
The bounded protocol does not reconstruct ambiguous historical billing.

The requested turbovec assessment is recorded in the memory design. It is an
optional future compressed retrieval index behind the independent memory
service. Stable-ID filtering, empty-set behavior and single-writer limits need
adapter tests. No dependency was installed and the memory/deployment gates were
not expanded.

## Remaining work

1. Expand Task 1's fault injection to executor, verifier and reduce families.
2. Extend the bounded protocol to those ten remaining sites, accounting for
   terminal transitions, leaf cost, reservations, stable Project attribution
   and recovery after every write boundary. The initial source kinds/markers
   deliberately cover only the three child planners.
3. Rebuild the manager and rerun affected combined accounting/recovery cases in
   an owned Kind/Cilium cluster (Task 3); continue 260910-hvk's negative/recovery,
   trust, resource and approved third-party matrix afterward.

M2 memory and M3 representative/live inference remain subsequent requirements.
No paid calls or cloud/account operations occurred. No cluster was created or
modified in this slice. User-owned `.playwright-mcp/` remains untouched.
