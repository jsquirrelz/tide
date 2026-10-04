# Current adoption acceptance

Updated 2026-10-04. This is the short current view; [adoption-record.md](adoption-record.md)
retains the chronological evidence, failures and source/image identities. The
[verification map](acceptance-verification.md) defines the complete procedures.
PASS applies only to the stated scope. Development runtime passes do not qualify
the current repository build or production deployment. The full goal remains open.

| ID | Current result | Evidence / remaining acceptance |
| --- | --- | --- |
| A01 | PASS, scoped clean native runtime; complete browser NOT RUN | [Clean A01](evidence/stage-clean-a01-direct-two.json) accepts both Tasks, root Stage and Project on `1b11959f`: six settled roles / 6 fixture cents / 120 tokens, no Unknown or pending usage. Dependent intent and reservation follow accepted first Task. Elapsed 1,427s includes a 1,002s parent contention retry delay. Fresh workbench/log-source correlation remains. Initial clean [failure](evidence/stage-clean-runtime-qualification.json) and earlier overlaid [pass](evidence/stage-a01-direct-two-task.json) remain separate. |
| A02 | FAIL, fresh clean runtime | [Clean A02](evidence/stage-clean-a02-concurrency.json) on `a0fbf612`: executors have a 5s gap; first Task accepted, second acceptance requires a new independent check after integration-head advancement. Eight roles settled / 8 fixture cents / 160 tokens, zero Unknown/pending usage; dependent Task remains unrequested. Owned evidence observer stopped after confirmed failure; runtime records/clocks retained. [Prior failure](evidence/stage-a02-concurrency-retry.json) remains separate. **Next milestone.** |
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

Accepted endpoint-correction runtime source: 1,642-entry manifest SHA256
`d1bdf770e08ff5f32aee6e00ccba522f413bd1348c9b175bfe00487640496820`.
[Runtime/fix evidence](evidence/stage-clean-runtime-qualification.json):
focused cross-role admission/recovery checks (5 top-level / 17 subtests), lint
(zero issues) and unit (2,117 top-level / 2,358 subtests, 45 packages, zero skips)
PASS. Unit wall time 202.165s satisfies the unchanged 300s CI bound. The corrected
manager and all six companion images now build from `1b11959f`; exact digests
resolve through Kind CRI. Fresh corrected A01 has both Tasks, root Stage and Project
accepted; [native evidence](evidence/stage-clean-a01-direct-two.json) retains all six
attempts, Job/Pod identities, immutable input/output refs and exact accounting.
Its long parent retry delay is a demonstrated defect. The focused
[contention correction](evidence/stage-planner-contention.json) passes 4 top-level
/ 5 subtests, lint and unit (2,117 top-level / 2,358 subtests, zero skips; unit
139.539s within 300s). Its 1,643-entry source manifest SHA256 is
`7ac51e1505ccce395c704a009ce900c329d2457d1e0ad7bfd545d0601ec9b3e5`.
All seven images and host CLI build from a clean `a0fbf612` Git archive and their
Kind CRI identities verify, with zero overlays. Fresh A02 FAILs executor overlap
and accepted integration progression; full runtime acceptance remains unqualified.
Prior namespace
configuration and Helm render/read-only RBAC checks remain scoped to `014c27b3`
([configuration evidence](evidence/stage-development-configuration.json)).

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
The new namespace uses the clean manager and worker image digests, a namespaced
RoleBinding and exact-namespace webhook selectors; original deployments retain
their images. Boundary probes pass. The first clean A01 runtime FAIL and endpoint
configuration correction are retained in [runtime evidence](evidence/stage-clean-runtime-qualification.json).
Fresh concurrent acceptance remains unqualified. Byte-identical rebuilds are not
demonstrated.
Production Stage creation/dispatch remain gated. F-93's missing terminal helper
capture and the original default-parallel etcd timeout still need resolution or
formal disposition. Release/Helm, deprecation and rollback are unfinished.

See [checkpoint limits and next deliveries](checkpoint-and-next-deliveries.md).
