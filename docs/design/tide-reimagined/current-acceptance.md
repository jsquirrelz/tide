# Current adoption acceptance

Updated 2026-10-04. This is the short current view; [adoption-record.md](adoption-record.md)
retains the chronological evidence, failures and source/image identities. The
[verification map](acceptance-verification.md) defines the complete procedures.
PASS applies only to the stated scope. Development runtime passes do not qualify
the current repository build or production deployment. The full goal remains open.

| ID | Current result | Evidence / remaining acceptance |
| --- | --- | --- |
| A01 | PASS, scoped clean native runtime; complete browser NOT RUN | [Clean A01](evidence/stage-clean-a01-direct-two.json) accepts both Tasks, root Stage and Project on `1b11959f`: six settled roles / 6 fixture cents / 120 tokens, no Unknown or pending usage. Dependent intent and reservation follow accepted first Task. Elapsed 1,427s includes a 1,002s parent contention retry delay. Fresh workbench/log-source correlation remains. Initial clean [failure](evidence/stage-clean-runtime-qualification.json) and earlier overlaid [pass](evidence/stage-a01-direct-two-task.json) remain separate. |
| A02 | FAIL, fresh clean runtime | [Clean A02](evidence/stage-clean-a02-concurrency.json) on `a0fbf612`: executors have a 5s gap; first Task accepted, the other independent Task requires a new independent check after integration-head advancement. Eight roles settled / 8 fixture cents / 160 tokens, zero Unknown/pending usage; dependent Task remains unrequested. Owned evidence observer stopped after confirmed failure; runtime records/clocks retained. [Prior failure](evidence/stage-a02-concurrency-retry.json) remains separate. **Next milestone.** |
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

Current deployed qualification remains scoped to clean native A01 on `1b11959f`
and failed A02 on `a0fbf612`. All seven images and the CLI built from the latter
clean Git archive with zero overlays and verified Kind CRI identities.
[Build/runtime evidence](evidence/stage-planner-contention.json) records its
focused, lint and unit passes; these do not qualify concurrent acceptance.

Subsequent source checkpoints correct [suspended-Job contention](evidence/stage-task-contention-and-read-cost.json)
and compose [bounded Task rechecking](evidence/stage-task-check-window.json):
53 Task-controller tests / 244 subtests, six of 457 API specs, native acceptance,
lint and unit PASS (2,117 / 2,358, zero skips/failures; unit 196.907s within 300s).
The original check window, cumulative budget and attempt limit remain binding.
This source is not image-built or deployed; A02 remains FAIL. Fresh changed-source
runtime overlap, complete acceptance and browser correlation are the next proof.
Admission read amplification remains a measured cost target, not a proven cause.

The complete Stage tier remains FAIL at its unchanged 20-minute watchdog on the
recorded preceding snapshot. Frontend checks passed 441 tests in 52 files at the
unchanged frontend source. Current Task roster ownership still fails in-browser.
The normal chart reproducibility hook passed on `014c27b3`; capacity/etcd recovery
preserved the recorded TIDE identities and accounting but does not resolve F-93
or the original default-parallel etcd finding. Production Stage creation and
dispatch remain gated; release, coexistence and rollback are unfinished.

Detailed source hashes, executed counts, commands, historical qualifications and
limits belong in [adoption-record.md](adoption-record.md) and its linked evidence.
See [checkpoint limits and next deliveries](checkpoint-and-next-deliveries.md).
