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

Task executor/verifier settlement is committed as `31c15669`. Both use independent
finite markers and the same bounded Project pending slot. Source acknowledgement
commits the Task cumulative cost, including verifier spend, before terminal state
or repair admission. Failed settlement retains its reservation. Thirty actual
handler fault cases cover stale snapshots, failed/lost tally writes and
failed/lost terminal writes across success, failure, anti-gaming, verifier
approval, blocking and approval parking. A real handler handoff test proves
unsettled verification cannot admit a repair and stale completions cannot clear
a newer reservation.

Task halt phase, condition, loop summary and completion time now share an
optimistic patch. Two regressions reproduced a lost-response terminal without
its loop exit, and two more reproduced missing Project halt propagation.
Terminal reconciliation now recovers the Project halt and respects a subsequent
operator resume through the existing time fence. Prometheus delivery remains
independent of Kubernetes accounting.

Both Task lanes pass all six helper write boundaries before/after commit,
recovery without an envelope, independent attempts and stale leaf-cache rejection.
The focused planner/Task settlement race run passed. `make lint-fix` reported
zero issues; `make test` passed the full required unit/envtest tier (controller
86.431s); `make helm` and the commit's chart reproducibility hook passed. Chart
values were unchanged. The first full run exposed a new fixture that authored
OnExhaustion without GateCommand; it was corrected to use a real contract,
and focused plus full checks passed afterward.

Eight additive rollup sites remain in higher-level verifiers and reduce paths.
Startup reservation recovery (F-67) and missing-envelope cost (F-68) also remain
open: inactive Jobs are excluded from reconstruction, and a missing envelope
has no conservative usage debit. These findings are confirmed from source/test
behavior; complete startup/missing-envelope fault qualification still needs work.
See
[settlement notes](260910-jvl-SETTLEMENT-NOTES.md), including an unconfirmed
attribution risk when mutable ancestor references change after dispatch.
The bounded protocol does not reconstruct ambiguous historical billing.

The requested turbovec assessment is recorded in the memory design. It is an
optional future compressed retrieval index behind the independent memory
service. Stable-ID filtering, empty-set behavior and single-writer limits need
adapter tests. No dependency was installed and the memory/deployment gates were
not expanded.

## Remaining work

1. Reproduce and fix F-67/F-68's startup reservation and missing-envelope
   accounting, preserving dispatch/endpoint provenance and unknown cost.
2. Extend the bounded protocol to the eight higher-level verifier/reduce sites,
   with handler fault injection, terminal/leaf/reservation ordering, stable
   Project attribution and recovery after every write boundary. Plan/Phase/
   Milestone/Project verifiers and all reduce families remain unmigrated.
3. Rebuild the manager and rerun affected combined accounting/recovery cases in
   an owned Kind/Cilium cluster (Task 3); continue 260910-hvk's negative/recovery,
   trust, resource and approved third-party matrix afterward.

M2 memory and M3 representative/live inference remain subsequent requirements.
No paid calls or cloud/account operations occurred. No cluster was created or
modified in this slice. User-owned `.playwright-mcp/` remains untouched.
