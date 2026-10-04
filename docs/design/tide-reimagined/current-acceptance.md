# Current adoption acceptance

Updated 2026-10-04. This is the short current view; [adoption-record.md](adoption-record.md)
retains the chronological evidence, failures and source/image identities. The
[verification map](acceptance-verification.md) defines the complete procedures.
PASS applies only to the stated scope. Development runtime passes do not qualify
the current repository build or production deployment. The full goal remains open.

| ID | Current result | Evidence / remaining acceptance |
| --- | --- | --- |
| A01 | PASS, scoped development | Direct Stage with two accepted Tasks, accepted dependency release, 6 executions / 6 cents / 120 tokens. Six manager source overlays remain. See [A01](evidence/stage-a01-direct-two-task.json). Repeat from the reconciled repository build. |
| A02 | FAIL | Nested acceptance has scoped evidence; parallel workers did not overlap. Latest first checker settled Unknown; third Task accepted. Old deadlines and failures remain binding. See [retry](evidence/stage-a02-concurrency-retry.json). **Next milestone.** |
| A03 | NOT RUN, complete runtime | Schema/protocol negatives exist; complete API rejection/race/no-partial-dispatch qualification remains. |
| A04 | NOT RUN, complete runtime | Materialization recovery tests exist; interrupted reporting/restart fixture remains. |
| A05 | NOT RUN, complete runtime | Revision-bound approvals and CLI tests exist; live stale/ambiguous/current approval sequence remains. |
| A06 | NOT RUN, complete runtime | Holds/recovery have scoped coverage; complete failure, halt-write interruption and resume sequence remains. |
| A07 | NOT RUN, complete runtime | Unknown/expired activation recovery is scoped; bounded infrastructure retry, quality repair, integration and acceptance/restart sequence remains. |
| A08 | NOT RUN, complete runtime | Live rescope with independent work and pinned dependency remains. |
| A09 | NOT RUN, complete runtime | Accounting protocols pass at recorded snapshots; simultaneous ancestor/Project limits and restart/Unknown qualification remains. |
| A10 | NOT RUN, complete runtime | Write-boundary tests exist; full runtime interruption/TTL uniqueness evidence remains. |
| A11 | NOT RUN, complete browser | Real desktop panes observed; full viewport/eight-agent/narrow acceptance remains. |
| A12 | NOT RUN, complete browser | [Pins](evidence/workbench-pin-persistence.json) pass reload, named restore, movement and reset on real desktop data; entire layout procedure remains. |
| A13 | FAIL, scoped browser | Pin persistence passes; selected Task roster still shows Project-wide dispatches (7 observed, 2 owned). Complete selection/deep-link/Back qualification remains. |
| A14 | NOT RUN, complete browser | Identity/cancellation tests exist; complete delayed switch/disconnect/pause/end-workload browser sequence remains. |
| A15 | FAIL, scoped browser | Task roster ownership filtering fails; all supported role/container streams and independent Events require full qualification. |
| A16 | NOT RUN, complete browser | Real accounting snapshots and artifact/check distinctions observed; full coverage/attribution/gate/command procedure remains. |
| A17 | NOT RUN, complete browser | Keyboard layout interaction has scoped evidence; full accessibility/graph alternative/announcement procedure remains. |
| A18 | NOT RUN | Full continuing legacy/Stage coexistence and retained evidence qualification remains. |
| A19 | NOT RUN | Distinct-run import lineage and rollback with admitted settlement/continuing legacy work remain. |

Current source: 1,622-input manifest SHA256
`ee2844f329947ab037e61b6bee1790aa5388277dd90c0204a8303789d5d95673`.
Lint passed with zero issues; unit passed 2,114 top-level tests / 2,352 subtests
in 45 packages. Frontend passed 441 tests in 52 files, TypeScript and production
bundle build. The complete Stage protocol run FAILED at its unchanged 20-minute watchdog
after 227 top-level / 705 subtest passes (57 selected top-level tests did not
complete). Financial requalification passed 9 top-level / 33 subtests. Earlier Stage timeout remains
recorded.
These counts are separate tiers, not a summed end-to-end acceptance claim.

The chart reproducibility commit hook FAILED on five generated chart files;
the original bytes were restored and preserved. Release packaging is not
qualified. Production Stage creation/dispatch remain gated. F-93's missing terminal helper
capture and the original default-parallel etcd timeout still need resolution or
formal disposition. Release/Helm, deprecation and rollback are unfinished.

See [checkpoint limits and next deliveries](checkpoint-and-next-deliveries.md).
