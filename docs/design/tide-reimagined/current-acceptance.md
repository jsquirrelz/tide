# Current adoption acceptance

Updated 2026-10-04. This is the short current view; [adoption-record.md](adoption-record.md)
retains the chronological evidence, failures and source/image identities. The
[verification map](acceptance-verification.md) defines the complete procedures.
PASS applies only to the stated scope. Development runtime passes do not qualify
the current repository build or production deployment. The full goal remains open.

| ID | Current result | Evidence / remaining acceptance |
| --- | --- | --- |
| A01 | PASS, scoped development | Direct Stage with two accepted Tasks, accepted dependency release, 6 executions / 6 cents / 120 tokens. The live development manager retains six source overlays. See [A01](evidence/stage-a01-direct-two-task.json). Repeat using the newly built zero-overlay images. |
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

Current development-configuration source: 1,642-entry manifest SHA256
`90f5d477d2b03479180b167c296a81ddf992f9e56159ea04fdb47681abad4b6f`. [Configuration evidence](evidence/stage-development-configuration.json):
focused namespace/identity/recovery checks, lint (zero issues), unit
(2,116 top-level / 2,355 subtests, 45 packages, zero skips) and Helm render/read-only
RBAC pass. Unit wall time 209.723s satisfies the unchanged 300s CI bound.

The complete Stage group remains FAIL at its unchanged 20-minute watchdog on the
preceding snapshot (227 top-level / 705 subtests passed; 57 did not complete).
Financial passed 9 top-level / 33 subtests at that snapshot. Frontend passed 441
tests in 52 files; frontend source is unchanged. These are separate scopes, not
a summed end-to-end acceptance claim.

The chart reproducibility commit hook previously FAILED. Supported regeneration
now restores missing retained-charge fields and Stage role templates without
changing operator values. The normal reproducibility commit hook now PASSES
on `014c27b3`, with no hook skip.
[Development configuration](development-qualification.md) now replaces the six
source overlays with explicit namespace opt-in and existing image configuration.
The initial clean manager image build FAILED from Docker filesystem exhaustion.
After an 8 GiB capacity increase, all seven repository image builds and the clean
host CLI PASS on `014c27b3`, with zero overlays. Kind resolves each loaded manifest
digest to the matching image. The restart exposed a workbench-cluster etcd WAL CRC
failure; its original data is retained, and staged recovery passed pre/post TIDE
identity, spec, financial and native-reference checks, plus all 127 Job UIDs.
See [build and recovery evidence](evidence/stage-repository-build-qualification.json).
Fresh concurrent acceptance remains unqualified; the existing deployments retain
their original images. Byte-identical rebuilds are not demonstrated.
Production Stage creation/dispatch remain gated. F-93's missing terminal helper
capture and the original default-parallel etcd timeout still need resolution or
formal disposition. Release/Helm, deprecation and rollback are unfinished.

See [checkpoint limits and next deliveries](checkpoint-and-next-deliveries.md).
