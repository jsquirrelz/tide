# Current adoption acceptance

## Qualification checklist · December 24

**All 18 procedures passed on the `d01db1c5` images; A18 is retired.**
Every procedure ran live on the dedicated kind node (4 CPUs, 6 GiB, node
UID `9a7540b2-4f31-443a-b214-591ce1d551ec`) with [images pinned by digest](evidence/stage-a01-d01db1c5/images.json).
The admission pass needed a second run: the first failed on a driver
rule that rejected a legitimate stale-base recheck, fixed in `219b7d21`,
which changes only that driver. TIDE accepted and delivered the
representative coding workflow on the same images; a human has not yet
reviewed its diff, so the fresh-checkout verification has not run. CI
passed on `d01db1c5`, the kind tier included. Live inference runs on the
local DGX Spark; no gate requires paid provider calls. The checklist
counts each procedure once. The evidence sections that follow distinguish
completed substeps from outstanding work.

- [x] **A01** [Two Tasks, root and Project accepted](evidence/stage-a01-d01db1c5/run.json) on the `d01db1c5` images in 101 seconds. All eight Jobs reconciled.
- [x] **A02** [Different-depth](evidence/stage-a02-d01db1c5/terminal-result.json) and [nested same-depth](evidence/stage-a02-nested-d01db1c5/terminal-result.json) concurrency passed on the `d01db1c5` images, with every ancestor, root and Project accepted in the original window.
- [x] **A03** [Pending and concurrent admission negatives](evidence/stage-admission-d01db1c5/evidence.json) passed against the deployed controller.
- [x] **A04** Creation and sealing faults recovered across three manager restarts; a squatted child parks as `PendingChildCollision`.
- [x] **A05** Stale, ambiguous and exact approvals passed on one material plan revision.
- [x] **A06** [Failure holds, sibling progress, restart and exact resume](evidence/stage-failure-d01db1c5/evidence.json) passed.
- [x] **A07** Tournament repair, relay retry, merge conflict, stale base and interrupted acceptance passed with restarts.
- [x] **A08** [Live drain, cull and join recovery](evidence/stage-flow-d01db1c5/evidence.json) passed with running workers.
- [x] **A09** Role limits and ancestor contention held through restart; both Projects reconciled exactly.
- [x] **A10** Reservation, bind, completion and TTL interruptions each settled once.
- [x] **A11** Inspect running and accepted layouts at desktop and mobile widths.
- [x] **A12** Verify persistent panel changes and selection across reloads.
- [x] **A13** [Selection, identity and history navigation](evidence/stage-workbench-d01db1c5/a13-report.json) passed 103 checks.
- [x] **A14** [Late responses, disconnects, missing Pods and scroll retention](evidence/stage-workbench-d01db1c5/a14-report.json) passed 40 checks together.
- [x] **A15** [Live inventory and every stream](evidence/stage-workbench-d01db1c5/a15-report.json) passed 39 checks with the new handler.
- [x] **A16** [Accounting, attribution and artifact handoff](evidence/stage-workbench-d01db1c5/a16-report.json) passed 49 checks.
- [x] **A17** Verify keyboard navigation and Chrome accessibility semantics.
- **A18** Retired 2026-12-22. It existed only to prove legacy and Stage coexistence, and the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)).
- [x] **A19** [Reviewed import and the operator pause](evidence/stage-rollback-d01db1c5/evidence.json) passed: the manager restarted under each paused configuration and admitted Stage work settled and was accepted.

**Remaining release gates**

- [x] Pass both uncached race suites at `b7213899`.
- [x] [Pass both uncached race suites in the Linux builder container](evidence/stage-race-95bba873/summary.txt) at `95bba873`: Stage 386 passed, 0 failed, 549.6 s; controller 234 passed, 0 failed, 527.1 s.
- [x] [Pass the full repository gates on `d3beb3ec`](evidence/stage-gates-d3beb3ec/summary.txt): `make test-fast` (398 s), `make test-drivers`, both race groups in Linux (Stage 386/0, controller 234/0), `make test-int-fast`, lint with a fresh cache (0 issues), the import firewall, the test tiers and the verifier suite.
- [x] [Pass the kind integration tier](evidence/stage-gates-d3beb3ec/summary.txt) (`make test-int-kind`) on `d3beb3ec`: `MAKE_EXIT=0`, no failed test.
- [x] [Pass `make test-prelive`](evidence/stage-gates-d3beb3ec/summary.txt) on `d3beb3ec` in 342 seconds.
- [x] Rebuild and repeat affected workflows with all fixes together: every procedure on `3ea65744`.
- [x] Repeat the full live sweep on the final images: every procedure and the representative coding workflow on `95bba873`.
- [x] Repeat the full live sweep on `d01db1c5`, the last commit that changes a shipped image: every procedure and the representative coding workflow.
- [ ] Review the [`d01db1c5` coding diff](evidence/stage-coding-d01db1c5/candidate.diff), then verify it in a fresh checkout.
- [x] [Obtain root and Project acceptance for the representative code change](evidence/stage-coding-95bba873/record.json) on `95bba873`.

### Source and build

- [x] Pass lint and 47 unit package checks on `2c155335`.
- [x] Refresh the embedded dashboard, pass 527 tests and [verify Helm renders](evidence/stage-shipping-20261216.json).
- [x] Verify the dedicated Kind node by container ID, cluster label and Kubernetes UID.
- [x] Pass the [join regression and 25 focused Stage tests](evidence/stage-qualification-progress-20261216.json).
- [x] Build the [candidate CLI and seven Linux images](evidence/stage-candidate-20261216.json). Verify image digests, the three embedded dashboard assets and 34 worker files.
- [x] Pass 26 focused Stage tests. Repeat the containing-admission suite with all 59 retention paths after sharing fixture setup.
- [x] Verify [4,440 files against Git at `4e2be41c`](evidence/stage-source-4e2be41c.json). Pass both lint gates and 47 Go package checks with the prior embedded dashboard. Pass 530 frontend tests twice and verify the new bundle separately.
- [x] Pass eleven repository checks and lint both Helm charts at `4e2be41c`. Verify the 2,229 shipping build inputs and restore their Git file modes.
- [x] [Rebuild the CLI and seven images](evidence/stage-shipping-4e2be41c.json) from the verified `4e2be41c` inputs. Match each image to the dedicated node and bind the live audit reader to the source revision and manager digest.
- [x] [Verify the integrated revision at `b3212dca`](evidence/stage-source-b3212dca.json). Both lint gates, 47 Go package checks, 531 frontend tests twice, generated files, eleven repository checks and both Helm lints passed.
- [x] Pass the uncached native audit tests and 101 collector and archive tests. Both the canonical and manager-bound readers accepted the positive replay and rejected stale acceptance.
- [x] [Load seven rebuilt images](evidence/stage-shipping-b3212dca.json) into the dedicated node, verify their config IDs and digests, and render all four Helm flag combinations with stable RBAC.
- [x] Pass [16 archived cleanup cases under the race detector](evidence/stage-archived-cleanup-20261216.json). Repeat lint and unit tests after the test-only change. Verify that all 2,791 tests have exactly one assigned tier.
- [x] [Pass full integration without the kind tier at `214f4bea`](evidence/stage-integration-214f4bea.json). All 83 API and 481 controller specs passed in 1,691 seconds. Generated files were unchanged.
- [x] [Pass the kind integration tier](evidence/stage-gates-d3beb3ec/summary.txt) at `d3beb3ec`.
- [x] [Pass the uncached Stage race suite at `4e2be41c`](evidence/stage-source-4e2be41c.json) in 924.7 seconds with 331 top-level passes and two existing optional skips.
- [x] Pass [331 uncached Stage race tests](evidence/stage-race-b4896fd0.json) with two optional skips. Repeat both lint checks and 47 Go package checks after the dashboard change. Verify all 2,792 tests have exactly one assigned tier.
- [x] [Pass both uncached race suites at `b7213899`](evidence/stage-race-b7213899.json). The controller group passed 212 tests in 765 seconds on macOS. The Stage group passed 335 tests with no races in a `linux/amd64` Go 1.26.3 container with the gate's flags. Two macOS Stage runs failed one and two tests when a forked `git` child crashed inside the race runtime before `exec`; no assertion or data race failed. Earlier history: at `b4896fd0`, 154 top-level tests passed and 37 failed before timeout. At `4e2be41c`, 98 top-level tests passed and six failed before the 20-minute timeout. Three focused recovery failures reproduced with zero Job creates. At `214f4bea`, [210 passed in 764 seconds and one failed](evidence/stage-race-214f4bea.json) when macOS crashed a forked test process before Git started.

### Runtime and concurrency

- [x] **A01** Accept two Tasks, their root and the Project with six settlements on the [October build](evidence/stage-clean-a01-direct-two.json).
- [x] **A01** [Apply through the candidate CLI and reconcile all eight Jobs](evidence/stage-a01-candidate-20261216/run.json). Both Tasks, the root and the Project accepted. No legacy resources or planners appeared.
- [x] **A01** [Verify the integrated CLI and eight Jobs](evidence/stage-a01-b3212dca/run.json) in 458.1 seconds. Two setup Jobs and six settled dispatches were accounted for separately.
- [x] **A01** [Accept both Tasks, the root and the Project on the `3ea65744` images](evidence/stage-a01-3ea65744/run.json) 124 seconds after `tide apply`. The collector replayed all eight Jobs; six paid dispatches settled 6 fixture cents and 120 tokens at fixed rates, with no provider spend.
- [x] **A01** [Accept both Tasks, the root and the Project on the `95bba873` images](evidence/stage-a01-95bba873/run.json) 176 seconds after `tide apply`. The collector replayed all eight Jobs; six paid dispatches settled 6 fixture cents and 120 tokens at fixed rates, with no provider spend.
- [x] **A01** [Accept both Tasks, the root and the Project on the `d01db1c5` images](evidence/stage-a01-d01db1c5/run.json) 101 seconds after `tide apply`. The collector replayed all eight Jobs; six paid dispatches settled 6 fixture cents and 120 tokens at fixed rates, with no provider spend.
- [x] **A02** Demonstrate same-depth overlap and [35 seconds of depth-two and depth-four overlap](evidence/stage-a02-primary-20261215/run.json) with an accepted join.
- [x] **A02** Pass the candidate's [native audit controls and canonical collector replay](evidence/stage-candidate-20261216.json), including unrelated overlap, missing prerequisites and sidecar-only overlap.
- [x] **A02** Pass 21 native and 100 Python checks at `4e2be41c`. Both audit binaries accepted the recorded positive case and rejected stale acceptance.
- [x] **A02** Verify [43 seconds of independent executor overlap](evidence/stage-a02-4e2be41c/overlap.json) at depths two and four on the rebuilt images. Match both sealed paths and the join's two required Stage identities before dispatch.
- [x] **A02** Verify all four branch Stages accepted [before the join request](evidence/stage-a02-4e2be41c/join-dispatch.json). Match both [Git receipts](evidence/stage-a02-4e2be41c/prerequisites.json) to the accepted prerequisites and verify the two input files.
- [x] **A02** Verify [all three accepted Tasks](evidence/stage-a02-4e2be41c/join-accepted.json) including the join. The native timing, history and finance checks passed with 16 settlements at snapshot 48.
- [x] **A02** Verify acceptance of all three Tasks and five non-root Stages together at sequence 51. Inspect the [nine resolved policies](evidence/stage-a02-4e2be41c/policies.json).
- [x] **A02** Match the [38-second overlap on the integrated images](evidence/stage-a02-b3212dca/overlap.json) to the two actual executor containers, the approved revisions and the sealed paths at depths two and four. The join was still undispatched when both executors completed.
- [x] **A02** Reconcile [all 18 settlements](evidence/stage-a02-4e2be41c/settlement.json) at sequence 58. The timing, history and finance checks passed with 18 fixture cents and 420 tokens.
- [x] **A02** Verify [post-window recovery](evidence/stage-a02-4e2be41c/post-window-recovery.json) of all ten objects on the same identities and charges. Reproduce transient reference drift and pass the controller regression.
- [x] **A02** Verify [all ten current acceptances](evidence/stage-a02-b3212dca/run.json) after 1,982.8 seconds of the original 2,400-second window. All 18 charges reconciled. The [four branch Stages were accepted before join intent](evidence/stage-a02-b3212dca/join-dispatch.json).
- [x] **A02** Retain the previous failure separately. The [observer failed](evidence/stage-a02-4e2be41c/timeline.json) at the work cutoff. Join Stage acceptance was unverified, root acceptance was pending and Project acceptance was unverified.
- [x] **A02** Verify [127 seconds of nested overlap](evidence/stage-a02-nested-b3212dca/root-unknown.json), [identical resolved policies](evidence/stage-a02-nested-b3212dca/policies.json) and [both accepted inputs before dispatch](evidence/stage-a02-nested-b3212dca/join-dispatch.json).
- [x] **A02** Verify [134 seconds of overlap](evidence/stage-a02-nested2-b3212dca/record.json) in a second namespace. [Both branches accepted before join intent](evidence/stage-a02-nested2-b3212dca/join-dispatch.json). The original observer failed and its separate diagnostic could not verify ancestor acceptance.
- [x] **A02** [Cut the nested intent step from 2,671 to 347 API reads](evidence/stage-nested-admission-reads-20261217.json) in a replay of the captured run, with every shared read fenced before success. Resample a capture whose producer loses its exit status. Both fixes still need the rebuilt images.
- [x] **A02** [Accept the nested root and Project in one window on the `b7213899` images](evidence/stage-a02-nested-b7213899/run.json), 946 seconds into the original 2,400. The two executors [overlapped for 130 seconds](evidence/stage-a02-nested-b7213899/overlap.json) at depth four on distinct Jobs. All four Stages, three Tasks and the Project were accepted, and 15 receipts reconciled exactly to 15 fixture cents and 420 tokens. The earlier run's suspended root expired and settled as Unknown.
- [x] **A02** [Accept all ten scopes of the different-depth run on the `b7213899` images](evidence/stage-a02-b7213899/run.json) 883 seconds into the original 2,400. Executors at depths two and four [overlapped for 28 seconds](evidence/stage-a02-b7213899/overlap.json) before the join. 18 receipts reconciled to 18 fixture cents and 420 tokens. Five browser checks recorded no errors, exceptions or mutations, and the mobile budget matched the receipts.
- [x] **A02** [Accept all ten scopes of the different-depth run on the `3ea65744` images](evidence/stage-a02-3ea65744/terminal-result.json). Executors at depths two and four [overlapped for 28 seconds](evidence/stage-a02-3ea65744/overlap.json) before the join. The authority, history, finance and timing audits passed with 18 fixture cents and 420 tokens, and [five browser checks](evidence/stage-a02-3ea65744/browser-reconciled.json) recorded no errors, exceptions or mutations.
- [x] **A02** [Accept the nested root and Project on the `3ea65744` images](evidence/stage-a02-nested-3ea65744/terminal-result.json). Both depth-four executors ran together in six consecutive monitor cuts, about 135 seconds. The audits passed with 15 fixture cents and 420 tokens.
- [x] **A02** [Accept the different-depth run on the `95bba873` images](evidence/stage-a02-95bba873/terminal-result.json). Executors at depths two and four [overlapped for 27 seconds](evidence/stage-a02-95bba873/overlap.json) before the join. The audits passed with 18 fixture cents and 420 tokens, and five browser checks recorded no errors, exceptions or mutations.
- [x] **A02** [Accept the nested root and Project on the `95bba873` images](evidence/stage-a02-nested-95bba873/terminal-result.json). Both depth-four executors ran together across [six consecutive monitor cuts](evidence/stage-a02-nested-95bba873/monitor.txt), about 134 seconds. The audits passed with 15 fixture cents and 420 tokens.
- [x] **A02** [Accept the different-depth run on the `d01db1c5` images](evidence/stage-a02-d01db1c5/terminal-result.json). Executors at depths two and four [overlapped for 25 seconds](evidence/stage-a02-d01db1c5/overlap.json) before the join. The audits passed with 18 fixture cents and 420 tokens, and five browser checks recorded no errors, exceptions or mutations.
- [x] **A02** [Accept the nested root and Project on the `d01db1c5` images](evidence/stage-a02-nested-d01db1c5/terminal-result.json). Both depth-four executors ran together across [six consecutive monitor cuts](evidence/stage-a02-nested-d01db1c5/monitor.txt), about 131 seconds. The audits passed with 15 fixture cents and 420 tokens.
- [x] **A02** Account for the repeated check in the nested run. The `first` Task's check passed on base `ac537a1`, then `third` was integrated as `befdba7`, so a second check covered `first` merged onto `befdba7`. Both attempts settled at one cent and are retained.
- [ ] **A06** Stop returning holds as reconcile errors. A held Task reached the maximum controller backoff, so its deletion retry ran about 17 minutes late.
- [ ] **A07** Decide whether a stale-base recheck should count against `MaxInfrastructureAttempts`. The Task check window counts every paid check of one executor, so repeated sibling integrations could exhaust the infrastructure retry budget without an infrastructure failure.
- [x] **A03** Reject invalid identities and cycles and enforce limits under competing admissions in API tests.
- [x] **A03** [Verify 11 sealed API controls](evidence/stage-a01-b3212dca/sealed.json) with unchanged membership, seal and charges.
- [x] **A03** [Pass 10 selected envtest specs](evidence/stage-source-followup-20261216.json), including three admission races, replaced identity, expanded cycles, approval and import.
- [x] **A03** [Run 17 negative and concurrent admission checks against the deployed controller](evidence/stage-admission-3ea65744/evidence.json) on the `3ea65744` images. Six invalid root manifests were refused as `RootManifestRefused`; racing batches at the Stage, Task and edge limits admitted exactly to the bound; five webhook mutations of sealed or foreign objects were refused with the admitted objects unchanged.
- [x] **A03**–**A05** [Pass all 32 admission checks on the `95bba873` images](evidence/stage-admission-95bba873/evidence.json), the first live run of the driver that writes every fixture manifest commit with one `git fast-import`.
- [x] **A03**–**A05** [Pass all 32 admission checks on the `d01db1c5` images](evidence/stage-admission-d01db1c5/evidence.json) with driver `219b7d21`. The [first run](evidence/stage-admission-d01db1c5/first-run-evidence.json) failed `A04.restart-after-seal`, because the driver allowed one check Job per child, and left `A04.foreign-child-refused` unobserved. One Task's sibling was accepted while its first check ran, so the Task was checked again on the new base. The driver now accepts a second check Job only when a sibling's acceptance explains it. The passing run met the same recheck.
- [x] **A04** Recover both Task UIDs and the same seal after six interrupted writes.
- [x] **A04** Restart the manager after the first child, before the seal with Stage status writes denied, and after the seal. The same child UIDs, one seal and one planner Job survived. An unowned same-name Task was never adopted or dispatched and the Stage parked as `PendingChildCollision` naming its UID (`1df3eb36`).
- [x] **A05** Hold revision two after stale approvals and demonstrate exact approval in a live run.
- [x] **A05** Reject the wrong digest and record both [exact revision approvals](evidence/stage-a02-4e2be41c/overlap.json) through the rebuilt CLI.
- [x] **A05** Repeat stale revision, stale digest, stale snapshot, ambiguous and exact CLI approvals in one shipping run. Revision two created no child or Job until its exact approval.
- [x] **A06** Recover a halt after restart, reject stale resume and accept the sibling in a live diagnostic.
- [x] **A06** [Refuse a stale Task resume and release the exact binding](evidence/stage-coding-blocked-b3212dca/record.json). The blocked verdict stayed unaccepted.
- [x] **A06** [Verify terminal executor failure, Unknown settlement of a deleted Job, a denied status write across a restart, stale resume refusal and exact resume](evidence/stage-failure-3ea65744/evidence.json) on the `3ea65744` images. The sibling progressed and was accepted; the dependent of the failed Task never dispatched; the blocked Task gained no acceptance.
- [x] **A06**–**A07** [Pass all 43 failure checks on the `95bba873` images](evidence/stage-failure-95bba873/evidence.json), each fault with a manager restart.
- [x] **A06**–**A07** [Pass all 54 failure checks on the `d01db1c5` images](evidence/stage-failure-d01db1c5/evidence.json), including 11 for the provider billing halt against an out-of-credit fixture.
- [x] **A07** Exercise bounded repair, infrastructure retries and [filter repair acceptance for 328 fixture cents](evidence/stage-qualification-progress-20261216.json).
- [x] **A07** Inject a relay reset, a REPAIRABLE outcome, a merge conflict, a stale base and a denied acceptance write, each with a manager restart. The tournament Stage was accepted on revision two; zero allowed repairs ended in `StageRepairExhausted`; all 43 checks passed and every receipt settled exactly once.
- [x] **A08** Cull one branch, preserve its sibling, block the stale join and revalidate it through the CLI and test API.
- [x] **A08** [Drain a running branch, cull its replacement and re-pin the join through the CLI](evidence/stage-flow-3ea65744/evidence.json). The sibling never lost a Job; root and Project were accepted with 20 receipts reconciling to 29 fixture cents and one expected Unknown.
- [x] **A08**–**A10** [Pass all 24 flow checks on the `95bba873` images](evidence/stage-flow-95bba873/evidence.json): drain, cull and join re-pin with running workers, role limits through restart and four manager interruptions.
- [x] **A08**–**A10** [Pass all 24 flow checks on the `d01db1c5` images](evidence/stage-flow-d01db1c5/evidence.json).
- [x] **A09** Verify ancestor concurrency, budget boundaries and single settlement of lost Jobs in API tests.
- [x] **A09** Hold a second planner, executor, Task check and Stage outcome at their ancestor limits, with no snapshot over a limit. A lost executor settled Unknown once, and held work started after a restart only once its holder finished.
- [x] **A10** Recover one suspended Job after losing its create response and retain exact spend after expiry.
- [x] **A10** [Expire six dispatch Jobs and restart the manager](evidence/stage-a01-b3212dca/ttl.json) after observing both setup Jobs expire. Acceptance, references, charges and outputs stayed unchanged.
- [x] **A10** Kill the manager with a receipt reserved but undispatched and with a Job bound; complete a Job while no manager runs; remove a completed Job before any manager observes it. Each settled once with no second Job or changed charge. Status-write interruption at acceptance is covered by A07 and A04.

### Read-only workbench

- [x] **A11** Verify desktop and mobile layouts on running and accepted workflows, including 18 reachable sources.
- [x] **A11** [Reproduce and fix clipped Tasks](evidence/stage-a01-candidate-20261216/browser.json) when shrinking the live A01 graph. Retain manual zoom and restore automatic sizing with Fit in a local preview.
- [x] **A11** Inspect the running workflow at [1440](evidence/stage-a02-4e2be41c/active-desktop.png), [1280](evidence/stage-a02-4e2be41c/active-compact.png) and [390](evidence/stage-a02-4e2be41c/active-mobile.png) pixels. All ten scopes were present without horizontal page overflow.
- [x] **A11** Inspect the shipping dashboard [during execution](evidence/stage-a02-b3212dca/active.json) at all three viewport sizes and [after acceptance](evidence/stage-a02-b3212dca/reconciled.json).
- [x] **A11** Reach [all eight dispatch controls at each size](evidence/stage-a02-b3212dca/eight.json). Inspect six panes at [1440](evidence/stage-a02-b3212dca/eight-1440.png) and [1280](evidence/stage-a02-b3212dca/eight-1280.png), and one selected pane at [390](evidence/stage-a02-b3212dca/eight-390.png).
- [x] **A12** Verify resizing, presets, pins, persisted layouts and recovery from malformed storage.
- [x] **A12** Repeat [22 layout checks](evidence/stage-a02-4e2be41c/running-interactions.json) on the running Project. One HTTP 409 occurred in the first run. Every recorded API response on repeat was 200.
- [x] **A12** Complete the [running layout sequence](evidence/stage-a02-b3212dca/running-refresh.json) with one Project UID through resizing, focus, move, type changes, hide and restore, presets, persistence, invalid layouts and all six mobile panes. All 41 API responses were HTTP 200.
- [x] **A12** Repeat all 22 steps [later in the run](evidence/stage-a02-b3212dca/running-late.json) and [after acceptance](evidence/stage-a02-b3212dca/layout.json). The Project UID, pinned selection and named layout survived reload. Neither repeat recorded errors or writes.
- [x] **A13** Verify Task and join selection, pinned evidence, deep links and history navigation.
- [x] **A13** [Cover deep links, roles, 48 event checks, title changes, a replaced Project UID and Back navigation together](evidence/stage-workbench-3ea65744/a13-report.json) on the `3ea65744` images. 103 checks passed with no HTTP errors, exceptions or writes.
- [x] **A14** Observe a growing executor stream and 18 terminal sources. Verify reconnect in a separate run.
- [x] **A14** Capture a [live stream growing from three to five frames](evidence/stage-a02-4e2be41c/running.json) during the overlap and replay 16 lines from the same Pod after exit.
- [x] **A14** Pause, resume and reconnect to the [running join](evidence/stage-a02-4e2be41c/join-reconnect.json). Keep Follow enabled through a new frame and the Ended state.
- [x] **A14** Observe [one to three live frames](evidence/stage-a02-b3212dca/overlap.json) and [reconnect with nine matching lines](evidence/stage-a02-b3212dca/reconnect.json) on the integrated executor. The browser recorded no writes.
- [x] **A14** [Include late cross-Project responses, aborted reads, SSE reconnect, a missing Pod and scroll retention in one live procedure](evidence/stage-workbench-3ea65744/a14-report.json). 40 checks passed.
- [x] **A15** Match 18 sources to Kubernetes Jobs and Pods. Test independent Job and Pod events with fixtures.
- [x] **A15** [Match all 18 dispatches](evidence/stage-a02-b3212dca/inventory-again-3.json) to their owners, Jobs and Pods. Observe 326 independent events and 17 matching terminal streams.
- [x] **A15** [Recover all 18 charges twice in a handler replay](evidence/stage-dispatch-replay-20261216.json) after the original handler timed out twice. The updated handler still needs an image run.
- [x] **A15** [Match the live inventory to the cluster with no conflict](evidence/stage-workbench-3ea65744/a15-report.json), including roles, retries and expired archived dispatches, and verify every executor, planner and verifier stream at three widths. 39 checks passed. The reporter role no longer exists.
- [x] **A16** Reconcile role totals and verify exact artifact commits and digests.
- [x] **A16** [Match recorded, reserved, unknown and capped amounts in the DOM and API, per-role attribution, artifacts and read-only handoffs](evidence/stage-workbench-3ea65744/a16-report.json). 49 checks passed.
- [x] **A17** Navigate the tree, dependencies and named separators by keyboard.
- [x] **A17** Verify reduced motion, announcement toggles, ten accessible tree items, both dependency edges and three named separators in the [running browser](evidence/stage-a02-4e2be41c/running-activity-walk.json). The first separator required 410 Tabs from the Activity announcement checkbox.
- [x] **A17** Verify the Chrome accessibility tree, keyboard traversal, both dependency descriptions, reduced motion, focus and announcement controls [while running](evidence/stage-a02-b3212dca/running-access.json) and [after acceptance](evidence/stage-a02-b3212dca/access.json).
- [x] **A11**, **A12**, **A17** Repeat the [reconciled](evidence/stage-a02-3ea65744/browser-reconciled.json), [inventory](evidence/stage-a02-3ea65744/browser-inventory.json), [join](evidence/stage-a02-3ea65744/browser-join.json), [accessibility](evidence/stage-a02-3ea65744/browser-access.json) and [layout](evidence/stage-a02-3ea65744/browser-layout.json) browser checks on the `3ea65744` images. Desktop, accounting and mobile budgets matched the 18 receipts; none recorded errors, exceptions or writes.
- [x] **A13**–**A16** [Pass 103, 40, 39 and 49 workbench checks on the `95bba873` images](evidence/stage-workbench-95bba873/) with no HTTP errors, exceptions or writes, against the Projects the A19 run held. A13 again replaced a Project UID.
- [x] **A11**, **A12**, **A17** Repeat the [reconciled](evidence/stage-a02-95bba873/browser-reconciled.json), [inventory](evidence/stage-a02-95bba873/browser-inventory.json), [join](evidence/stage-a02-95bba873/browser-join.json), [accessibility](evidence/stage-a02-95bba873/browser-access.json) and [layout](evidence/stage-a02-95bba873/browser-layout.json) browser checks on the `95bba873` images, and accessibility and layout on the nested run. None recorded errors, exceptions or writes.
- [x] **A13**–**A16** [Pass 103, 40, 39 and 49 workbench checks on the `d01db1c5` images](evidence/stage-workbench-d01db1c5/) with no HTTP errors, exceptions or writes, against the Projects the A19 run held.
- [x] **A11**, **A12**, **A17** Repeat the [reconciled](evidence/stage-a02-d01db1c5/browser-reconciled.json), [inventory](evidence/stage-a02-d01db1c5/browser-inventory.json), [join](evidence/stage-a02-d01db1c5/browser-join.json), [accessibility](evidence/stage-a02-d01db1c5/browser-access.json) and [layout](evidence/stage-a02-d01db1c5/browser-layout.json) browser checks on the `d01db1c5` images.

### Import and operator pause

Note 2026-12-22: the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). The switches are an operator pause for Stage work, not a rollback. A18 and the legacy parts of A19 are retired; the completed items below are retained as history.

- [x] **A18** Verify legacy links and simultaneous legacy and Stage Jobs in scoped tests.
- **A18** Retired: live coexistence, browser continuity and independent settlement of legacy work under shipping Helm permissions. No legacy work runs.
- [x] **A19** Import into a distinct Project with retained provenance and zero inherited spend. Exercise all three disabled configurations in process.
- [x] **A19** Exercise review, explicit creation, duplicate refusal and seven unsafe inputs with committed Git evidence and a fake API client. Render all four Helm switch combinations with the candidate image digests.
- [x] **A19** Repeat all four [shipping Helm renders](evidence/stage-shipping-4e2be41c.json) with the rebuilt images. Each produced 57 resources with matching RBAC.
- [x] **A19** [Verify all four live Helm settings](evidence/stage-helm-5ebced79.json), stable RBAC, gate conditions, Stage admission and legacy server dry-runs on the corrected chart. The second Task settled as Unknown.
- [x] **A19** [Import a reviewed Project with zero inherited spend, then restart the manager with admission off, dispatch off and both off](evidence/stage-rollback-3ea65744/evidence.json) on the `3ea65744` images. In each case an executor was running at the switch; capability conditions and `tide watch` reported the pause, new dispatch held whenever dispatch was off, the running work settled exactly, and the Project was accepted at 4 fixture cents and 140 tokens after re-enabling. Continued legacy execution is retired with A18.
- [x] **A19** [Repeat reviewed import and all three paused restarts on the `95bba873` images](evidence/stage-rollback-95bba873/evidence.json). The source Project was accepted at 4 fixture cents and 140 tokens after re-enabling.
- [x] **A19** [Repeat reviewed import and all three paused restarts on the `d01db1c5` images](evidence/stage-rollback-d01db1c5/evidence.json).

### Representative coding

- [x] [Freeze the duplicate-node regression](evidence/stage-coding-20261214.json) and prepare the combined $20 spending limit.
- [x] Run the integrated worker with OpenAI `gpt-5.4-mini`. Independently verify the [blocked candidate](evidence/stage-coding-blocked-b3212dca/record.json) and [accepted Task](evidence/stage-coding-recheck-b3212dca/record.json) in fresh checkouts.
- [x] Reconcile all 23 provider calls across both runs. Metered token usage cost $0.04751175. TIDE recorded $0.12 after fixed pricing and per-execution rounding.
- [x] Obtain independent root and Project acceptance. On `b3212dca` the root returned invalid output on a nonempty Stage; [all 76 outcome tests](evidence/stage-source-followup-20261216.json) passed after clarifying the prompt.
- [x] [Refuse a changed criterion ID fail-closed on `3ea65744`](evidence/stage-coding-3ea65744/record.json). The Task was accepted, but the Stage outcome check rejected the model's decision as `invalid_output` and the Project stayed unaccepted after 2,400 seconds. 25 local model calls, 0 cents.
- [x] [Accept Project `duplicate-dag` on `88faf355`](evidence/stage-coding-88faf355/record.json) with the DGX Spark local model `coder-next-abliterated`. The executor, independent Task check and Stage outcome completed in 646 seconds over 28 model calls with 0 cents debited; prior recorded spend stayed at 62 of 2,000 cents. The [reviewed diff](evidence/stage-coding-88faf355/candidate.diff) passed the regression, package tests, imports and firewall [in a fresh checkout](evidence/stage-coding-88faf355/independent.json).
- [x] [Accept Project `duplicate-dag` on `95bba873`](evidence/stage-coding-95bba873/record.json) with the same local model. The executor, independent Task check and Stage outcome completed in 1,034 seconds over 47 model calls with 0 cents debited; prior recorded spend stayed at 62 of 2,000 cents. The [reviewed diff](evidence/stage-coding-95bba873/candidate.diff) (SHA-256 `e5e5c7a3…6a3af5`) makes `pkg/dag/kahn.go` reject a duplicate node declaration and passed the regression, package tests, imports and firewall [in a fresh checkout](evidence/stage-coding-95bba873/independent.json).
- [x] [Accept and deliver Project `duplicate-dag` on `b33d01ed`](evidence/stage-coding-delivery-b33d01ed/record.json) with the same local model, 0 cents debited. Four seconds after acceptance the delivery Job pushed the accepted commit `dc1a22bb` to `refs/heads/tide/run-duplicate-dag-1798055729` on the in-cluster remote without force; the Project recorded `status.delivery` and `Delivered=True`, and the Job was deleted. The kit read the served bare repository independently: the run branch names the accepted commit and `main` stayed at the base ([delivery.json](evidence/stage-coding-delivery-b33d01ed/delivery.json)). The [reviewed diff](evidence/stage-coding-delivery-b33d01ed/candidate.diff) (SHA-256 `6ec8ffa1…e22e54e`) passed regression, package tests, imports and the firewall in a fresh checkout.
- [x] [Prove the provider billing halt live on the `b33d01ed` images](evidence/stage-billing-halt-b33d01ed/evidence.json) with driver `854b1e54`. A fixture endpoint returned OpenAI's out-of-credit response (HTTP 429, `insufficient_quota`) to one of three independent Tasks; no provider account was used. The real credproxy classified it, the worker reported it and the Project set `BillingHalt`. The running Task settled its own charge, and no Job or execution started in a 40-second window while a check and an executor were held by the halt. Resume with another UID was refused. The command from the condition message released the halt, both independent Tasks were then accepted, and the refused attempt was neither retried nor accepted.
- [x] [Accept and deliver Project `duplicate-dag` on `d01db1c5`](evidence/stage-coding-d01db1c5/record.json) with the same local model: 824 seconds, 47 model calls, 0 cents debited. The Task check and the Stage outcome each approved it. The delivery Job pushed the accepted commit `e8308016` to [its run branch](evidence/stage-coding-d01db1c5/delivery.json).
- [ ] Review that run's [diff](evidence/stage-coding-d01db1c5/candidate.diff) (SHA-256 `3d15f91a…8eaa54`) and verify it in a fresh checkout. The kit runs model-written code on the host only after a human has reviewed it.

Production rollout remains a separate decision. The legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)); deleting its retained CRDs is a separate, irreversible operator step.

## 2026-12-24 — Live sweep on `d01db1c5`

Every run used the dedicated kind node, node UID `9a7540b2-4f31-443a-b214-591ce1d551ec`, and the `d01db1c5` images
[pinned by digest](evidence/stage-a01-d01db1c5/images.json). The manager and worker were built from `d01db1c5`; the
other five images were reused because their inputs are unchanged. Fixture
charges are fixed-rate accounting, not money.

| Procedure | Driver | Result on `d01db1c5` | Finished (UTC) |
| --- | --- | --- | --- |
| Coding | [Spark local model](evidence/stage-coding-d01db1c5/record.json) | Accepted and delivered, 824 s, 47 calls, 0 cents; diff review pending | Dec 24 04:30 |
| A02 | [different-depth](evidence/stage-a02-d01db1c5/terminal-result.json) | PASS, 25 s of overlap | 04:47 |
| A02 | [nested](evidence/stage-a02-nested-d01db1c5/terminal-result.json) | PASS, about 131 s of overlap | 04:57 |
| A11, A12, A17 | A02 browser checks | PASS, no errors or writes | 04:57 |
| A06–A07 | [failure](evidence/stage-failure-d01db1c5/evidence.json) | PASS, 54 checks | 05:48 |
| A08–A10 | [flow](evidence/stage-flow-d01db1c5/evidence.json) | PASS, 24 checks | 20:16 |
| A03–A05 | [admission](evidence/stage-admission-d01db1c5/evidence.json) | PASS, 32 checks, second run | 20:44 |
| A13–A16 | [workbench](evidence/stage-workbench-d01db1c5/) | PASS, 231 checks | 20:55 |
| A19 | [import and operator pause](evidence/stage-rollback-d01db1c5/evidence.json) | PASS | 20:56 |
| A01 | [host A01](evidence/stage-a01-d01db1c5/run.json) | PASS, 101 s, 8 Jobs, 6 fixture cents | 20:58 |

An earlier flow run on these images was interrupted and discarded; the
recorded one is complete. Prior real provider spend remains 62 of 2,000
cents.

## 2026-12-23 — Final live sweep on `95bba873`

Every run used the dedicated kind node, node UID `9a7540b2-4f31-443a-b214-591ce1d551ec`, and the `95bba873` images
pinned by digest. The build reused all seven images byte for byte: the
manager and dashboard built from `3ea65744`, the worker from `88faf355`,
credproxy and stub from `c885b618`, push and git-http from `66da4702`.
Each driver removed its namespace and cluster objects afterwards. Fixture
charges are fixed-rate accounting, not money.

| Procedure | Driver | Result on `95bba873` | Finished (UTC) |
| --- | --- | --- | --- |
| A06–A07 | [failure](evidence/stage-failure-95bba873/evidence.json) | PASS, 43 checks | 09:32 |
| A08–A10 | [flow](evidence/stage-flow-95bba873/evidence.json) | PASS, 24 checks | 10:09 |
| A03–A05 | [admission](evidence/stage-admission-95bba873/evidence.json) | PASS, 32 checks | 10:30 |
| A19 | [import and operator pause](evidence/stage-rollback-95bba873/evidence.json) | PASS | 10:46 |
| A13–A16 | [workbench](evidence/stage-workbench-95bba873/) | PASS, 231 checks | 10:46 |
| A01 | [host A01](evidence/stage-a01-95bba873/run.json) | PASS, 176 s, 8 Jobs, 6 fixture cents | 10:51 |
| Coding | [Spark local model](evidence/stage-coding-95bba873/record.json) | Accepted, 1,034 s, 47 calls, 0 cents | 11:13 |
| A02 | [different-depth](evidence/stage-a02-95bba873/terminal-result.json) | PASS, 27 s of overlap | 11:24 |
| A02 | [nested](evidence/stage-a02-nested-95bba873/terminal-result.json) | PASS, about 134 s of overlap | 11:35 |
| A11, A12, A17 | A02 browser checks | PASS, no errors or writes | 11:35 |

Both uncached race groups now run in the pinned Linux builder container
(`95bba873`) and [passed](evidence/stage-race-95bba873/summary.txt): Stage
386 and controller 234 top-level tests, no failures. Prior real provider
spend remains 62 of 2,000 cents.

The [full repository gates, the kind tier and `make test-prelive`](evidence/stage-gates-d3beb3ec/summary.txt)
passed on `d3beb3ec`. Every release gate has passed. Paid provider
conformance is dropped as a gate: live inference runs on the local DGX
Spark to avoid provider charges.

## 2026-12-23 — Every procedure passes on `3ea65744`; representative coding accepted on `88faf355`

All live runs used the dedicated kind node, node UID `9a7540b2-4f31-443a-b214-591ce1d551ec`, and images built from a
`git archive` of the commit and pinned by digest. Each driver removed its
namespace and cluster objects afterwards.

| Procedure | Driver | Result on `3ea65744` |
| --- | --- | --- |
| A01 | [host A01](evidence/stage-a01-3ea65744/run.json) | PASS, 124 s, 8 Jobs, 6 fixture cents |
| A02 | [different-depth](evidence/stage-a02-3ea65744/terminal-result.json), [nested](evidence/stage-a02-nested-3ea65744/terminal-result.json) | PASS, 28 s and about 135 s of overlap |
| A03–A05 | [admission](evidence/stage-admission-3ea65744/evidence.json) | PASS, 32 checks |
| A06–A07 | [failure](evidence/stage-failure-3ea65744/evidence.json) | PASS, 43 checks |
| A08–A10 | [flow](evidence/stage-flow-3ea65744/evidence.json) | PASS, 24 checks |
| A11, A12, A17 | A02 browser checks | PASS, no errors or writes |
| A13–A16 | [workbench](evidence/stage-workbench-3ea65744/) | PASS, 231 checks |
| A19 | [import and operator pause](evidence/stage-rollback-3ea65744/evidence.json) | PASS |

`88faf355` changes only the worker image (`cc083666`, `88faf355`).
The [representative coding workflow](evidence/stage-coding-88faf355/record.json)
passed on it with the DGX Spark local model. The same workflow on
`3ea65744` [failed closed](evidence/stage-coding-3ea65744/record.json)
when the Stage outcome check refused a changed criterion ID; the
[adoption record](adoption-record.md#december-23-representative-coding-on-the-spark-local-model)
gives the history and the fix.

Defects found and fixed during this qualification:

- **Read races reported as lost membership.** A status write between the
  parent Stage read and the inventory list made an accepted Task flip to
  pending for two seconds; the same comparison took error backoff at every
  other membership site. A member at a newer version is now an
  `ObservationChanged` race everywhere (`dd120996`, `3270091f`).
- **Squatted pending child.** An unowned same-name Task put every graph
  reader in the Project into error backoff. It now parks as
  `PendingChildCollision` (`1df3eb36`; driver `67f35408`).
- **Duplicate CRD validation rule.** The Stage CRD repeated one CEL rule,
  which server-side apply rejects (`7c5c8e00`).
- **Outcome criterion diagnostics.** The outcome check now names the
  exact criterion IDs and allows one repair (`cc083666`); proposal
  membership errors name the differing keys (`88faf355`).
- **Drivers:** the audit fixture decoded leniently (`96faf347`,
  `b547c92d`), the workbench driver still imported the removed A18 probe
  (`fa6d8b13`), the CPU comparison pinned the removed reporter image
  (`52a0543a`), the failure driver read a derived step limit
  (`982f14cf`) and flow tests shared one evidence path (`fe07db75`).
  Driver offline tests now run in `make test-fast` and CI (`e676d628`).

Pending: the full repository gates on `88faf355` (running),
`make test-int-kind`, `make test-prelive`, paid provider conformance
for `anthropic` and `openai`, and a final live sweep on the final
commit.

## 2026-12-18 — A06–A07 pass on shipping images

The [A06–A07 driver](evidence/stage-failure-425900b6/run-1.json) passed all 43
checks on the `425900b6` images, and cleanup removed the namespace and all 33
cluster objects. Four earlier runs that day exposed two product defects and
five driver defects:

- **Tournament planning never admitted a revision.** A tournament round accepts
  a planning slot only when its output names the Stage UID as its loop run, but
  the worker echoed `loopRunID` only for Stage checks, so every tournament Stage
  stalled in `StagePlanPending` (`61e22062`).
- **`tide resume` lost races with the manager.** It failed with "project
  admission lease is held by another worker" whenever a reconcile held the
  Project Lease, so an exact resume passed or failed by timing. It now waits
  briefly like cull and rescope (`8420d48e`).
- **Driver:** absent optional status fields, an empty denial time, absent
  objects during polling, unlocated procedure errors, and failure evidence lost
  to later manager restarts (`3f194247`, `e3760ff8`, `03b37a46`). The repair
  fixture renamed its acceptance criterion, which the manager correctly refuses
  (`425900b6`).

A passing run took about 59 minutes. Measurement showed the Stage controller
ran a single worker at about 1.7 s per reconcile, and planning waited the full
30 s polling interval after losing the Project Lease. Stage now reconciles
distinct Stages in parallel (`1b19bf6e`) and retries contention after one
second (`aea959a9`). Both follow the run, so A06–A07 is rerun on the final
images.

## 2026-12-17 — First shipping runs of the failure, rollback and rescope procedures

The first [A06–A07 driver run](evidence/stage-failure-b7213899/run-1.json) on
the `b7213899` images failed both procedures it reached, for two different
reasons. A06 failed in the driver: `kubectl auth can-i patch projects/status`
reviews an object named `status`, which the plain `projects` grant allows, so
a correct denial read as `yes`. The review now uses `--subresource`
(`ae853162`). A07's relay reset exposed a product defect: the credential relay
turned every failed upstream round trip into an empty 502, so a Stage check
could never retry after a real network failure in a deployed pod and settled
`TaskCheckFailed`. The relay now aborts the worker connection on a network
error or truncated exchange, the worker counts the resulting disconnect as
transport, and a refused egress CONNECT stays a 502 (`80ad3f8d`). Cleanup then
waited about 17 minutes on one Task: while the Project verification halt held
it, every reconcile returned the hold as an error, which pushed
controller-runtime's per-item backoff to its cap, so the deletion retry came
late. Cleanup removed the namespace and all 33 cluster objects. Returning a
hold as an error remains an open finding.

The first [A18–A19 rollback run](evidence/stage-rollback-b7213899/run-1.json) held the imported root at `OutcomeIntentHeld`:
the outcome subject applied its inside-the-subject source rule to the sealed
context that a reviewed import maps from the prior Project. Context is now
admitted input with byte and inventory checks; acceptance evidence still
must come from the subject (`bc5ca452`). The run's cleanup crashed on an
empty Project list and was fixed in `84202076`. (Note 2026-12-22: the legacy coexistence and rollback parts of this driver are retired with the hierarchy, [legacy-hierarchy-removal.md](legacy-hierarchy-removal.md); its import and operator-pause procedures remain.)

Writing the A03–A10 drivers showed that live Stage rescope is unreachable.
The replacement must be on the Project integration branch, which Stage mode
never publishes, and the webhook validates synchronously, so no client can
supply one. Five independent designs were compared. The chosen fix fetches an
operator-pushed named ref through a fetch-only push Job into a retained
Project-owned ref, without moving the integration branch. Merging into the
branch was rejected because moving the tip forces paid sibling rechecks;
ConfigMap transport and a manager-built bundle were rejected for etcd blobs,
an in-memory overlay store and byte-identical CLI coupling. A05 rescope and
A08 join recovery wait on this fix.

## 2026-12-16 — Join and interrupted import

[Source checks and interruption evidence](evidence/stage-join-recovery-20261216.json)
at `2c155335` cover both prerequisite orders, the real CLI join flow and
the lost Job create response. Both lint targets and 47 unit package results
passed. The previous full API suite timed out after a join failure. The
revised source still needs the full integration and uncached race gates.

## 2026-12-16 — Tournament and retained accounting checks

[Two focused API scenarios](evidence/stage-tournament-20261216/run.json)
passed through the installed webhooks. The tournament retained all seven
Job receipts through dispatch holds and expiry. The 259 fixture cents
cover two authors, four reviews and one merge. These results cover
in-process controller behavior. Live shipping images, operator restart
and multi-candidate repair remain open.

## 2026-12-16 — Planning round checks

[Selection, retained receipts and worker tests](evidence/stage-planning-round-20261216.json)
passed on focused paths. The 19 planner checks include exact settlement
for the final vote and rejection of mixed authoring and review results.
The generate-and-filter API test admitted the second candidate with
four retained settlements and 148 fixture cents. Its workers were simulated.
Live dispatch and multi-candidate repair remain open. The earlier full integration attempt failed
during CLI linking when the host filled. The isolated node recovered with
its original identity. This diagnostic advances no full acceptance row.

## 2026-12-16 — Executor admission and cross-branch limits

The [focused API replay](evidence/stage-admission-reads-20261216.json)
passed six cases. The pending graph rejected a self-reference before
sealing. All four ancestor contention cases passed after sharing the
executor inventory within each verification. Late sibling changes still
blocked admission. The Helm render check passed. This replay used an
isolated API server without a scheduler.

At `91481be1`, both lint targets reported zero issues and `make test`
passed with 47 package results. These checks precede the planning round
selection work.

## 2026-12-16 — Scoped quorum evidence

[Go and Python checks](evidence/stage-tidepool-20261216.json) agreed on
the elected output, accepted dependent, and exclusion of the losing
verifier from the parent check. The archive uses synthetic Jobs.
An isolated Kubernetes API test created both candidate Jobs with the
requested overrides. No reducer or dependent Job started. Deployed
concurrency and financial qualification remain open.

## 2026-12-16 — Join revalidation and supplied evidence

The [CLI and API checks](evidence/stage-revalidation-20261216.json) rejected
unpublished and stale replacements. After explicit review, the join pinned
left revision two and right revision one and continued waiting for independent
acceptance. A nested drain preserved the parent's original seal. A supplied
no-work proposal exposed its pinned evidence without accepting itself.
Running these cases through independent workers on the shipping images
remains open.

## 2026-12-16 — Stage cull and rescope

Both [rescope modes](evidence/stage-rescope-20261216.json) reached
revision two through the CLI and API controllers. The old Task, revision
seal and artifact remained available. The sibling kept its Job and the
join reported `PrerequisiteRevisionChanged`. These cases exercise native
Job writes in envtest. A later API run revalidated the join. Live execution and
acceptance on the shipping images remain open.

## 2026-12-16 — Live gated repair and Job expiry

The [isolated Kind run](evidence/stage-gated-repair-20261216/run.json)
reached Task, root Stage and Project acceptance after a manager correction.
The CLI refused two stale bindings and the browser showed the
[unapproved replacement](evidence/stage-gated-repair-20261216/heldreview.png).
Six synthetic cents and 180 tokens remained settled after all six Jobs
expired and the manager restarted. The Stage temporarily lost verified
status during expiry. See the [run history](adoption-record.md#december-16-live-gated-repair-and-job-expiry)
for the failure, corrected replay and limits of this diagnostic.

## 2026-12-16 — Bounded Stage quality repair

[Five API cases](evidence/stage-quality-20261216/qualification.json)
passed on `118532f6`. Revision two reached independent Stage acceptance
through revised evidence and through a Task that integrated a new commit.
The original loop accounted for 49 and 103 fixture cents respectively.
Two exhaustion paths and the approval hold preserved the failed verdict.
The [adoption record](adoption-record.md#december-16-bounded-stage-quality-repair)
includes exact charges, the initial macOS timeout and crash, and the
unchanged passing race rerun. Shipping-image interruption tests remain open.

## 2026-12-16 — Independent Task check retries

[Worker and controller checks](evidence/stage-task-infrastructure-20261216/qualification.json)
passed for `5854c386`. A retry on the same head reached Task acceptance.
Two failures with incomplete usage exhausted the two-check limit and
charged both full reservations. Replaying either terminal result refreshed
billing holds without changing spend or launching a third Job.

Both lint targets, 682 Python tests, 47 uncached Go unit packages and
all nine fast integration groups passed. The inventory covered 2,759
tests. The uncached race suites passed 317 Stage and 201 controller tests
with five existing skips. These checks used the Kubernetes test API and
synthetic Job outcomes. See the [adoption record](adoption-record.md#december-16-task-verifier-infrastructure-retries)
for the remaining live A07 procedures.

## 2026-12-16 — Status replay source checks

Both uncached race suites passed for `aaa6a286` with 317 Stage and 201
controller passes and five existing skips. All nine fast integration
groups passed, including 72 envtest and 467 controller API cases.
The [replay evidence](evidence/stage-halt-live-20261215/replay.json)
records the selected tests, watchdogs, skips, timings and log hashes.
Shipping-image qualification remains open.

## 2026-12-15 — Verification status replay

At `aaa6a286`, [the retained A06 replay](evidence/stage-halt-live-20261215/replay.json)
confirmed three corrected Task views, the same 13 Jobs and Git outputs,
13 fixture cents and 320 tokens. The [adoption record](adoption-record.md#december-15-verification-status-replay)
retains the transient Stage readiness failure during restart. Both lint
targets, 47 Go unit packages, the 2,759-test inventory, three focused
controller API cases and the dashboard freshness check passed.

## 2026-12-15 — Live verification interruption

The [A06 diagnostic](evidence/stage-halt-live-20261215/run.json) retained
a blocked Task through a denied Project status write and manager restart.
After exact resume, the approved sibling completed. A separate child
failed two checks. The root and Project stayed unaccepted.
The [adoption record](adoption-record.md#december-15-live-verification-interruption)
describes the controls, read-only views, status defects and remaining scope.

## 2026-12-15 — Verification recovery

At `a1bf80cf`, [Stage and Task recovery checks](evidence/stage-halt-20261215.json)
passed on the matched source. The CLI released an exact verification
hold without granting acceptance. The independent sibling recorded a
planner intent. Both lint targets, all 47 uncached unit packages and
the inventory of 2,758 tests passed. Both uncached race groups passed
with 317 Stage and 200 controller passes and five existing skips.
All nine fast integration groups passed, including 72 envtest and
467 controller API cases. A06 remains open for live recovery.

## 2026-12-15 — Stage admission and recovery

[API and CLI evidence](evidence/stage-admission-20261215.json) covers
an expanded cycle, three contested Project limits, interrupted Task and
root materialization, ambiguous approval and import provenance. The
[adoption record](adoption-record.md#december-15-admission-contention-and-operator-checks)
separates controller replay from process restart and shipping qualification.
[Read-only CLI comparison](evidence/stage-a02-primary-20261215/watch.json)
shows the accepted A02 Project at an unchanged resource version.

At `c0c328cd`, both uncached race groups passed in one invocation
with 317 Stage passes, 198 controller passes and five existing skips.
Both lint targets, 47 uncached unit packages and nine uncached fast
integration groups passed, including 71 envtest and 466 controller API
specs. The [source record](evidence/stage-admission-20261215.json)
includes the earlier child-process crash and controller timing failure.

## 2026-12-15 — uninterrupted primary A02 diagnostic passed

The [primary recorder](evidence/stage-a02-primary-20261215/run.json) passed in 1,124.67 seconds with
35 seconds of [independent executor overlap](evidence/stage-a02-primary-20261215/overlap.json), an
[accepted join](evidence/stage-a02-primary-20261215/prerequisites.json), all ancestor and Project
conditions current, a growing live stream and 18 settled executions.
The [record](adoption-record.md#december-15-uninterrupted-different-depth-qualification)
keeps the earlier failed collectors, dry-run admission findings and shipping
requirements separate.

## 2026-12-15 — accepted different-depth diagnostic

The [independent audit](evidence/stage-a02-integrated-20261215/run.json) on `11c058ca`
recorded 31 seconds of executor overlap at depths two and four, the
[accepted prerequisite chain](evidence/stage-a02-integrated-20261215/prerequisites.json),
and simultaneous current acceptance of all three Tasks, all six Stages and
the Project inside the original window. All 18 executions settled at 18
fixture cents and 420 tokens. The [primary failure and API lag](adoption-record.md#december-15-accepted-different-depth-diagnostic)
remain recorded separately. Shipping-image qualification is open.

## 2026-12-15 — source requalification

The [two full race groups](evidence/stage-source-qualification-20261215.json)
passed separately on matching `11c058ca` inputs. Stage passed 317 tests on
Linux. The controller passed 196 on macOS. Both lint targets, the tier
inventory, unit tests and all nine uncached fast integration groups passed.
The [source record](adoption-record.md#december-15-source-requalification)
retains the preceding timeouts, unresolved Git subprocess crashes and
platform differences. These checks do not advance a deployed acceptance row.

## 2026-12-15 — independent overlap demonstrated, A02 failed

The [gated run](evidence/stage-a02-gated-20261215/run.json) recorded
[75 seconds of executor overlap](evidence/stage-a02-gated-20261215/overlap.json) at depths
two and four. One Task and its leaf Stage were accepted. One check settled
Unknown and one outcome remained unsettled at the last audited cut. The
join never ran. The original stream visit failed. [Adoption notes](adoption-record.md#december-15-gated-different-depth-qualification)
distinguish that result from separate live and accepted-Task visits.

## 2026-12-15 — different-depth run failed

The [run record](evidence/stage-a02-20261215/run.json) and
[adoption notes](adoption-record.md#december-15-different-depth-qualification)
separate the 2,400-second diagnostic from subsequent recovery. Both branch
Tasks were accepted. Their execution intervals were 925 seconds apart.
An Unknown Stage outcome prevented join and Project acceptance.
[Three manager restarts](evidence/stage-a02-20261215/restart.json) preserved
11 Job UIDs and settled an unstarted reservation for zero cents with both
switches disabled. Full A02, the shipping
image gates, A01–A19 as a group and representative coding remain open.

## 2026-12-14 — source and browser fixture qualification

[Source checks and limitations](evidence/stage-source-qualification-20261214.json)
and the [adoption record](adoption-record.md#december-14-source-qualification)
distinguish local results from deployed acceptance. The different-depth fixture
and read-only browser observer are available. Neither has qualified a live
different-depth run. The [coding regression](evidence/stage-coding-20261214.json)
reproduces on the pinned base. No provider run or accepted coding commit exists.
Stage admission and dispatch remain separate opt-ins.

On December 15 the final controller race run passed in 938.729 seconds.
The Stage race run passed in 822.423 seconds. Both kept the original
watchdogs. Uncached unit tests, all nine fast integration groups and the
affected reruns passed. The Docker verifier probe failed to create a user
namespace. The cluster, shipping images, live browser and coding gates
remain open. No full A01–A19 row is promoted on local test results alone.

<!-- quick261020-ssx:begin -->
## 2026-10-20 — bounded Task proof reuse reduces measured admission

[Source evidence](evidence/outcome-admission-optimization-20261020.json) and [integration checks](evidence/outcome-admission-integration-20261020.json) record the change at `be544f8e`, merged as `aa18d510`. Within one synchronous native observation, canonical immutable Task receipt proofs share a bounded inventory and return independently owned inputs. Fresh API/resourceVersion, Git object/reference, approval, branch/policy, writer, Lease and financial checks remain. Regressions cover mutations, cancellation, inventory conflicts, forwarding wrappers and observation closure. The original acceptance test is unchanged.

One comparable race-enabled pair measures admission **26.818 → 18.237 seconds (32.0%)**, with fourteen independent input-verification calls taking **19.016 → 10.931 inclusive seconds**. Activation completes 26.858/18.311 seconds after stored RequestedAt; its second-precision rounding is disclosed. Fixture restoration is measured separately. The warm baseline already passed; overlapping inclusive durations are not additive, and a single pair does not establish repeatable performance or erase historical failures. The original 120-second loop, 30-second worker, 60-second grace and assertions remain unchanged.

Required `make lint-fix` passes with zero issues. Required `make test` exits 0 with 47 uncached package successes and its existing heavy exclusions. Focused native, mutation and controller checks pass; the unchanged acceptance regression also passes in the complete controller attempt. Final production inputs match the measurements and focused checks.

Both complete race groups ran serially with the original 20-minute watchdog and 1,500-second outer bound. **Both remain INCOMPLETE**. Stage exits 1 on its watchdog with 292 top-level and 1,341 subtest passes, one existing optional Python-worker skip, one unfinished top-level test and 21 unstarted tests. Controller exits 1 on its watchdog with 47 top-level and 154 subtest passes, one unfinished top-level test and 140 unstarted tests. Neither reports assertion failures or DATA RACE findings; incomplete coverage does not establish race cleanliness. Complete raw logs, skips and exact coverage omissions are retained.

Both owned process groups are closed. All 604 controller/Stage Go inputs match the tested source; nine protected records, installed tool identities and three unrelated heads match their recorded state. Only the original manifested executor worktree was removed after exact SUMMARY rescue. No runtime image or Docker/Kind change was made; current cluster internals were not reaudited. No A01–A19 criterion advances. Complete source qualification, different-depth accepted concurrency, accepted browser sessions, growing streams, accessibility and representative coding remain open.
<!-- quick261020-ssx:end -->

<!-- quick261020-m9s:begin -->
## 2026-10-20 — Linux reproduces the admission timing failure

[Linux reference evidence](evidence/linux-stage-race-reference-20261020.json) records one unchanged race-enabled acceptance test at `8288821f`, using Go1.26.3 on a dedicated2CPU/3GiB Linux/ext4 worker. The real nonroot TempDir/setgid control **passes**. `TestStageAcceptanceObservationDoesNotAcquireWriterLease` then **fails** with the original worker/Job-grace admission rejection: test31.09seconds, package31.23seconds, launcher536.545seconds including cold compilation. Docker and inside-Go both exit1; no resource guard, OOM or DATA RACE report occurs. Inventories and both full race groups are **NOT RUN** after that prerequisite failure.

The same assertion now occurs on both platforms. A Darwin filesystem explanation alone is insufficient, but this does not isolate CPU, filesystem or post-RequestedAt cost. The120-second retained loop must cover its30-second worker and60-second Job grace. The exact elapsed admission interval remains unmeasured; no clock, budget, freshness check or assertion changed. Initial detached-launcher capture and the later incorrect TMPDIR probe remain separately preserved; the corrected probe uses the actual GOTMPDIR.

Parent authenticates71 artifacts and the exact SUMMARY, then rescues it before manifest-scoped cleanup. Only the new worker/filesystem/loop are closed; the accepted node, nine protected files and three unrelated heads remain unchanged. The ordinary normal gate remains PASS. Full race/native qualification and all uncompleted different-depth/browser/session/streams/accessibility/coding/adoption requirements remain open.
<!-- quick261020-m9s:end -->

<!-- quick261020-ls3:begin -->
## 2026-10-20 — focused native admission profile captured

[Profile evidence](evidence/outcome-admission-profile-20261020.json) records one unchanged, uncached race-enabled acceptance test at `199bb40e`. It **passes** in42.27seconds; the Go launcher exits0 after109.238seconds. Root/owned inputs match, allowing the existing parent-path cache; all outputs stay private. This isolated PASS does not reproduce or supersede the earlier full-group assertion failures and timeouts. No repeated attempt, source edit, clock injection or budget increase occurred.

CPU/block and runtime-trace syscall/sync/scheduler views parse. Whole-test application hotspots include dispatch14.01 cumulative CPU-seconds, input verification9.97, outcome artifact reading9.40 and Task acceptance8.33; these overlap. Native reference scanning accounts for5.63 cumulative CPU-seconds and1.35 aggregate syscall-seconds. Goroutine blocking totals are not critical-path wall. The trace lacks an explicit RequestedAt boundary, so whole-test timing cannot locate the earlier post-request failure or justify removing an authority check. Further work must preserve that uncertainty.

Parent independently verifies58 artifact/summary witnesses and the exact one-test PASS event. Nine protected paths, three unrelated heads and runtime state remain unchanged. The ordinary normal gate remains PASS; broader race/native, different-depth, browser/session/streams/accessibility and complete adoption remain open.
<!-- quick261020-ls3:end -->

<!-- quick261020-kfn:begin -->
## 2026-10-20 — broader race qualification remains incomplete

[Full Stage race evidence](evidence/full-stage-race-20261020.json) records two uncached groups at `7d83fa3b`, using the verified staff-group Go temporary directories. Both exit **1** at their unchanged **20-minute package watchdog**; neither resource guard fires. Stage completes **281 top-level / 1,330 subtest passes**, with one disclosed optional Python-wire skip, one unfinished test and25 unstarted tests. Controller completes **30 top-level /129 subtest passes** and **16 top-level /25 subtest assertion failures**, with one unfinished top-level test and140 unstarted tests, including69 Task tests. Neither emits a DATA RACE report; incomplete execution does not establish race cleanliness.

The repeated controller setup assertion rejects remaining time that cannot contain the original worker and Job grace. Its120-second loop,30-second worker and60-second grace leave30seconds for admission; observed leaves take about31–32seconds before rejecting, before their intended acceptance/expiry scenarios. Source proves the original clock starts after fixture restoration, so a simple stale pre-fixture clock explanation is refuted. Individual phase costs are unmeasured. Next work is a bounded focused profile of admission with original clocks, caps and authority checks preserved. Stage's active test had run only8seconds when the aggregate deadline fired; no individual hang is established.

Parent independently authenticates46 input/evidence/summary witnesses and reconciles every raw event, missing inventory and actual process exit. Source, tools, nine protected paths, three unrelated worktree heads and runtime state are unchanged. The ordinary normal target remains **PASS** in its separate receipt. Broader race gates and full runtime/browser/different-depth/adoption qualification remain open; no complete acceptance ID advances.
<!-- quick261020-kfn:end -->

<!-- quick261020-jo7:begin -->
## 2026-10-20 — ordinary normal test gate passes

[Normal-gate evidence](evidence/normal-gate-environment-20261020.json) records the complete installed-only `make test` target at source `1d19e64d`: exit **0** in **722.384 seconds**, both test invocations and the final coverage merge completed. All **47** package results pass (**24 newly executed, 23 cached**); no failing package or resource-guard stop occurred. Both previously failing permission tests also pass uncached under the same environment.

Installed Go 1.26.3 implements `testing.T.TempDir` beneath `GOTMPDIR`. Earlier private build directories inherited wheel group 0, outside this user's groups; setting only `TMPDIR` left the actual test directories there. The corrected attempt uses an owned `GOTMPDIR` in the user's staff group 20, with a real TempDir/setgid control before the full run. No source change, assertion change, new skip or installed-tool replacement was needed. The first outside-sandbox attempt still fails exactly those two tests and remains preserved, along with the earlier failures.

Parent independently verifies logs, both recipe invocations, exact merged coverage suffix, all 20 handoff witnesses, nine protected paths and three unrelated worktree heads. This supersedes the current ordinary-target FAIL disposition below. The target's existing exclusions remain; broader Stage/native/race gates, different-depth concurrency, browser/session/growing streams/accessibility, representative coding and complete A01–A19 adoption remain open. Runtime images and cluster state are unchanged.
<!-- quick261020-jo7:end -->

<!-- quick261019-uix:begin -->
## 2026-10-20 — isolated admission diagnostic passes

[Isolated admission evidence](evidence/stage-isolated-admission-20261020.json) records two fresh same-depth four-Stage/three-Task runs on a dedicated Kind node with verified **4 CPU/6 GiB** cgroup limits. Both original finite windows pass canonical authority, complete history, finance and temporal checks, including dependent join, root and Project acceptance. They finish in839.472/936.133seconds; independent executor containers overlap25/9seconds. Each run accounts for15 settled attempts,15 simulated cents and300tokens, including one check retry. Setup300seconds, observer2400seconds, pools, prices, reserves and worker rules remain unchanged; no Project is readmitted.

The first run's timing collector remains **INCOMPLETE** because it rejected the deployed logger's ISO timestamps. A tested parser correction is validated by the distinct second run:4,314 safe records across all24operations and all four roles. Original native PASS, failed timing capture, supplemental observations and earlier failed experiments remain separate. Parent independently verifies all74 retained phase archives and reproduces both accepted native results through the ordinary CLI after reconstruction.

Independent claim→Pod creation measures11/21seconds in the first run and5/7seconds in validation; the prior shared-node diagnostic measured231–233seconds. This is an observed resource-bundle improvement, not controlled CPU-only attribution. Inclusive timing scopes are non-additive wall durations. Validation still shows expensive outcome admission: maximum90.856seconds total,43.919seconds in binding and30.994seconds in preparation. No semantic performance optimization or authority bypass is introduced.

Default-inert timing source is integrated and the manager image is source-bound to`fc6f4f2a`; a build-bound reader retains all seven canonical file hashes and rejects wrong source/image/file identities. Lint,91 Python/backend tests with zero skips, four parser controls,23 API tests and focused43-top/64-subcase race checks pass. The normal target remains **FAIL**:44 packages pass; dashboard API and import CLI shared-permission/setgid checks fail. Historical full-race and other unwaived gates remain open.

All five original Docker containers stay stopped with images/mounts/volumes preserved. The first accepted fixture's four support deployments are scaled to zero after canonical quiet; its data remains. The validated namespace stays available on`tide-isolated-uix-20261020-r1` through its private kubeconfig. Nine protected paths and three unrelated worktree heads verify; default configuration is unchanged. Different-depth concurrency, complete A01–A19, browser/session/growing streams/accessibility and representative coding remain unqualified. **No complete acceptance ID advances.**
<!-- quick261019-uix:end -->

<!-- ovw-runtime-start -->
## Approved CPU diagnostic — 2026-10-19

[Runtime evidence](evidence/stage-approved-cpu-comparison-20261019.json) records the
approved shared-node2→4→2CPU/unchanged3GiB experiment. The original baseline is
**FAIL**. Setup rejected generated registry input; a bounded correction admitted
one baseline Project, whose collector then probed Git before initialization.
Missing Job ServiceAccounts were corrected. The resumed observer kept its
original deadline and collection gap, then stopped when refs changed across
export44. Its last complete audit failed authority, history, finance and temporal
checks. No baseline readmission or deadline extension occurred.

The4CPU comparison was not admitted because canonical stopped/settled baseline work was not verified. Separate bounded read-only settlement history and any late
native audit are outside the original window and cannot promote its result.
The final late native audit also failed all four domains and terminal disposition:
four planner roles, two executor roles, one check role and no Stage outcomes.
The two independent executor Pods ran sequentially. Logs show Project admission
lease contention; a resource sample shows substantial CPU use by retained older
managers/API server, plus memory pressure near3GiB. These observations do not
establish a sole cause or an end-to-end CPU-only performance improvement.

Collector fixes preserve changing-ref samples without acceptance, reserve closing
time inside the original budget, and retire only verified duplicate working bytes
while retaining exact CAS evidence. All84 Python/backend tests pass with zero
skips; three archives reconstruct exactly and ordinary native CLI replay reproduces
the positive synthetic result. These fixes were not loaded by the original
observer. Application Go/images and business budgets are unchanged. Final node
CPU/memory/identity verification is in the receipt. Full adoption, different-depth
acceptance, browser/session/streams, coding and unwaived source/race/normal gates
remain open. Earlier7q1 preparation approval-pending statements are historical,
superseded by this approved execution; no accepted requirement ID advances here.
<!-- ovw-runtime-end -->

The following October 20 snapshot preserves the source, runtime and browser results for that revision. PASS applies only to the stated scope.
[History](adoption-record.md) retains full results and failures;
[procedures](acceptance-verification.md) define acceptance.
Full adoption and production deployment remain **unqualified**.

The [2026-10-19 guarded runtime preparation](evidence/stage-guarded-runtime-preparation-20261019.json)
delivers a built canonical native audit and executable, default-inert CPU comparison
tools. Parent review qualifies a bounded diagnostic experiment pending fresh CPU
approval. Setup, admission, quota changes and both runtime windows are **NOT RUN**;
no acceptance ID advances. This same-depth three-Task/four-Stage fixture remains
separate from genuine different-depth concurrency and full adoption.

Focused Go qualification records 54 pass events, one export-only skip and no
failures; scoped lint reports zero issues and Python/backend qualification passes
75 tests. Three native archives reconstruct exactly; the accumulated-artifact
quiet capture takes 19.987 seconds within its original 60-second limit. The full
unfiltered lint and normal test gates have **not passed**. The installed-only
normal test run stopped at the 4 GiB preparation allowance reserve and retains
real host shared-permission/setgid failures. Required historical race, native,
runtime and browser failures remain unwaived.

All 568 existing application Go files match the original preparation base; no
application image was rebuilt. Seven current resident image pins and 56 content
blobs match, and none of 25 relevant retained webhooks matches the two fresh
namespaces. Preservation has one recorded failure: an executor Make invocation
removed the original custom linter. Functionality is repaired with an existing
compatible custom binary; the original bytes remain unrecovered. The other eight
protected files and three unrelated worktree heads match.

The latest [canonical dependent Task-check candidate](evidence/stage-dependent-task-check-candidate-runtime-20261012.json) ends its sole original window with one accepted Task, a suspended first executor, 10 reserved cents and an unaccepted root/Project. Current layout/accessibility procedures and terminal artifact reads retain HTTP 409 failures; the terminal main browser observer reaches its watchdog.

<a id="acceptance-matrix-updated-december-14"></a>

## Acceptance matrix updated December 15

The [source and browser fixtures](evidence/stage-source-qualification-20261214.json),
[live diagnostic](evidence/stage-a02-primary-20261215/run.json) and
[API follow-up](evidence/stage-admission-20261215.json) used different builds.
Scoped results below leave the shipping procedures open.

| ID | Current result | Proven scope / remaining acceptance |
| --- | --- | --- |
| A01 | Integrated PASS | [Integrated run](evidence/stage-a01-b3212dca/run.json) verified current acceptance, all eight Jobs and six settled charges. Earlier evidence follows. [December CLI and inventory](evidence/stage-a01-candidate-20261216/run.json) reconciled all eight Jobs across 81 snapshots after the original paid-count assertion failed. [Tournament API](evidence/stage-tournament-20261216/run.json) verified a panel veto, merge and seal. [Generate-and-filter API test](evidence/stage-planning-round-20261216.json) admitted the approved candidate under installed webhooks, with four simulated charges. [`1b11959f` two-Task run](evidence/stage-clean-a01-direct-two.json): Tasks/root/Project accepted, six settlements, 6 fixture cents / 120 tokens, no Unknown/pending usage. [Retained-run browser checks](evidence/stage-resume-clean-build-20261007.json) pass six panes/dispatches, accounting, second artifact and exact checkout logs; full procedure remains. |
| A02 | Different-depth PASS, nested open | [Second nested diagnostic](evidence/stage-a02-nested2-b3212dca/record.json) confirmed temporal and financial checks with 12 settlements. Authority and history remain incomplete. [Nested root expired](evidence/stage-a02-nested-b3212dca/root-unknown.json) after both branches and their join accepted. [b3212dca](evidence/stage-a02-b3212dca/run.json) passed all four native gates, current API acceptance and growing stream in one window. Earlier evidence follows. [Final audit](evidence/stage-a02-4e2be41c/settlement.json) passed timing, history and finance for all 18 executions. Authority failed. The [observer](evidence/stage-a02-4e2be41c/timeline.json) stopped at the work cutoff. [Rebuilt images](evidence/stage-a02-4e2be41c/overlap.json) demonstrated 43 seconds of independent executor overlap. [Native temporal checks passed with the accepted join Task](evidence/stage-a02-4e2be41c/join-accepted.json). [Uninterrupted primary run](evidence/stage-a02-primary-20261215/run.json) passed with 35 seconds of verified overlap. Earlier interrupted run had [31 seconds of overlap](evidence/stage-a02-integrated-20261215/overlap.json), [both prerequisite receipts](evidence/stage-a02-integrated-20261215/prerequisites.json), all ancestors, join and Project [accepted and settled](evidence/stage-a02-integrated-20261215/run.json). Shipping run remains open. [Gated run](evidence/stage-a02-gated-20261215/overlap.json) proved 75 seconds of independent overlap. The join, Project and exact settlement [failed](evidence/stage-a02-gated-20261215/run.json). [December 15](evidence/stage-a02-20261215/run.json) recorded two accepted Tasks, no executor overlap, one Unknown and no join execution. [October20 isolated evidence](evidence/stage-isolated-admission-20261020.json): three Tasks, four Stages, root/Project and complete native history/finance accept in two finite runs; independent overlap25/9seconds. The depth-two and depth-four fixture and join controls pass offline. The [October12 candidate](evidence/stage-dependent-task-check-candidate-runtime-20261012.json) retains its original FAIL. |
| A03 | Scoped API and contention PASS | [Eleven sealed controls](evidence/stage-a01-b3212dca/sealed.json) passed. Sealed mutations were rejected before graph validation. [Self-reference and expanded cycle](evidence/stage-admission-reads-20261216.json) left the root unsealed with no Jobs. [API checks](evidence/stage-admission-20261215.json) rejected a replaced UID at the same name, a foreign Project and an expanded cycle. A correct replacement UID passed a dry run. Three overlapping controller pairs enforced Stage, Task and expanded edge limits. The deployed negative family remains open. |
| A04 | Scoped materialization recovery PASS | [Reconciler replay](evidence/stage-admission-20261215.json) retained both Task UIDs and the seal across six write interruptions. A foreign same-name child stayed unchanged and prevented a seal. Reporter replay and manager process restart remain open. Note 2026-12-22: the live driver's `foreign-child-refused` check pre-created a legacy-shaped Task, which admission now rejects; that form of the check is retired ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). |
| A05 | Live revision change demonstrated, shipping replay open | [Revision 2](evidence/stage-gated-repair-20261216/run.json) stayed held after both stale CLI attempts. The [inspector](evidence/stage-gated-repair-20261216/accepted.png) showed the matching replacement. Earlier [CLI and API checks](evidence/stage-admission-20261215.json) cover ambiguity and stale identity. Repeat ambiguous discovery in the same shipping run. |
| A06 | Shipping driver PASS on `425900b6`; final-image rerun open | [API and CLI checks](evidence/stage-halt-20261215.json), [unknown holds](evidence/stage-admission-20261215.json), [live restart](evidence/stage-halt-live-20261215/run.json) and [status replay](evidence/stage-halt-live-20261215/replay.json) demonstrate repair, stale refusal, exact resume and sibling acceptance. Open controls include terminal executor failure, independently eligible executor and verifier holds and the shipping rerun. |
| A07 | Shipping driver PASS on `425900b6`; final-image rerun open | [Activation expiry](evidence/stage-outcome-activation-expiry.json), [Task transport retries](evidence/stage-task-infrastructure-20261216/qualification.json) and [bounded Stage repairs](evidence/stage-quality-20261216/qualification.json) passed scoped checks. The [live repair](evidence/stage-gated-repair-20261216/run.json) survived a planner restart and required an endpoint fix. Independent infrastructure, integration and acceptance faults with restarts remain open on shipping images. |
| A08 | Scoped API and CLI checks PASS | [Cull and drain](evidence/stage-rescope-20261216.json) preserved the sibling and held the stale join. [Explicit join revalidation](evidence/stage-revalidation-20261216.json) passed in envtest. The [order regression](evidence/stage-join-recovery-20261216.json) now checks a stale sibling on either side of a pending pin. Live workers and shipping replay remain open. |
| A09 | Scoped API contention and recovery PASS | [Four nested cases](evidence/stage-ancestor-limits-20261216.json) interleaved two Task controllers, enforced the ancestor slot, executor envelope and Project headroom, and admitted both with capacity. Three lost-Job cases recovered a full reservation, settled Unknown once and rechecked the sibling after another restart. Live execution, all-role reconciliation and shipping controls remain open. |
| A10 | Partial | [Integrated recovery](evidence/stage-a01-b3212dca/ttl.json) preserved six dispatch settlements through expiry and restart. [Job expiry and restart](evidence/stage-gated-repair-20261216/readyttl.png) retained accepted identities, exact spend and zero reservations. The [lost create response](evidence/stage-join-recovery-20261216.json) recovered one suspended Job, its original reservation and an unchanged settlement digest on replay. The full write, acknowledgement and refund interruption matrix remains open. |
| A11 | PASS on b3212dca | [Eight-source fixture](evidence/stage-a02-b3212dca/eight.json) and [real Project](evidence/stage-a02-b3212dca/active.json) passed on the same shipped bundle. [Embedded bundle](evidence/stage-shipping-20261216.json) matches a fresh build at `fc571467`. [1440](evidence/stage-a02-integrated-20261215/inventory-1440.png), [1280](evidence/stage-a02-integrated-20261215/inventory-1280.png) and [390](evidence/stage-a02-integrated-20261215/inventory-390.png) showed 18 reachable sources with no page overflow. [Live desktop and mobile](evidence/stage-a02-gated-20261215/first-live.json) covered a running Task and nine scopes. [1440×960](evidence/workbench-fixture-20261214-1440.png), [1280×800](evidence/workbench-fixture-20261214-1280.png) and [390×844](evidence/workbench-fixture-20261214-390.png) passed viewport checks. Keyboard navigation reached all eight sources. The shipping-image procedure remains open. |
| A12 | PASS on b3212dca | [Three layout passes](evidence/stage-a02-b3212dca/browser.json) covered running and accepted state with one Project UID and no browser errors in those checks. [Accepted run layout checks](evidence/stage-a02-integrated-20261215/layout2.json) cover presets, pointer and keyboard bounds, reload, malformed and old storage. [December 15](evidence/stage-a02-20261215/live-layout2.json) covered 22 layout steps with zero HTTP errors. [October candidate](evidence/stage-dependent-task-check-candidate-runtime-20261012.json): all 37 layout interactions complete, including pointer/keyboard bounds, movement, presets, pins, save/reload/reset and malformed storage recovery; five inspector/artifact HTTP 409 responses make the overall procedure exit 1. [Earlier 37-step PASS on `2ff3fa12`](evidence/workbench-layout-acceptance-20261007.json) remains historical evidence. |
| A13 | Selection and history partially demonstrated | [Join selection](evidence/stage-a02-integrated-20261215/join.json) covered a pinned source and Back/Forward while switching Tasks. [Accepted Task](evidence/stage-a02-gated-20261215/accepted-third.json) retained selection and pinning through history navigation. [Accepted Task and pending join](evidence/stage-a02-20261215/verify-artifacts.json) retained pinned Task evidence through Back and Forward. [Project-link correction on `2ff3fa12`](evidence/workbench-project-link-resolution-20261007.json): canonical/name-only links, stale/partial rejection, exact Stage/Task/dispatch and Back/Forward with pins/layout; full selection procedure remains. [Earlier roster scope](evidence/workbench-roster-scope.json). |
| A14 | Scoped primary growth and reconnect PASS | [Rebuilt dashboard](evidence/stage-a02-4e2be41c/running.json) showed live growth and replay after exit. The [primary executor stream](evidence/stage-a02-primary-20261215/overlap.json) grew from three to five frames during overlap. [All 18 terminal sources](evidence/stage-a02-primary-20261215/inventory.json) ended. [Reconnect](evidence/stage-a02-integrated-20261215/reconnect.json) passed on a different run. The [earlier gated visit](evidence/stage-a02-gated-20261215/overlap.json) failed with HTTP 503. Delayed responses across Projects, omitted Pods and the full live control sequence remain open. |
| A15 | Scoped inventory PASS | [Primary Project](evidence/stage-a02-primary-20261215/inventory.json) repeated all 18 terminal stream checks. [18 distinct sources](evidence/stage-a02-integrated-20261215/inventory.json) matched native Job, owner and Pod identities. Activity paused independently. No retained Event was available. [Exact stream checks](evidence/workbench-roster-scope.json) and [retained Job tests](evidence/stage-roster-20261216/run.json) passed. [Job and Pod event fixtures](evidence/stage-activity-20261216/run.json) passed. Live expiry across roles and independent Events remain open. |
| A16 | Scoped artifact PASS, full procedure open | [Role accounting](evidence/stage-tournament-20261216/run.json) counts retained votes and the current merge exactly once. [Four-role totals](evidence/stage-a02-integrated-20261215/reconciled.json) matched the terminal Project. [Join artifact](evidence/stage-a02-integrated-20261215/join-provenance.png) matched its UID and check attempt. [Accepted Task](evidence/stage-a02-gated-20261215/accepted-third-provenance.png) loaded the focused artifact with its exact commit and digest. [Review](evidence/stage-a02-gated-20261215/accepted-third.json) reported no HTTP failures. [Recorded spend and Unknown](evidence/stage-a02-20261215/outcome-unknown-desktop.png) matched the Project. [Accepted artifact provenance](evidence/stage-a02-20261215/verify-artifacts.json) was visible before a focused fetch returned HTTP 503. [October candidate](evidence/stage-dependent-task-check-candidate-runtime-20261012.json) renders partial native accounting; terminal artifact probe exits 1 after two receipt checks on a direct accepted-Task artifact HTTP 409. Complete artifacts/checks/gates, role attribution and command handoffs remain open. |
| A17 | PASS on b3212dca | [Running](evidence/stage-a02-b3212dca/running-access.json) and [accepted](evidence/stage-a02-b3212dca/access.json) keyboard and accessibility tree checks passed. [Keyboard exercise](evidence/stage-a02-integrated-20261215/access.json) reached sealed dependencies and the named separators. [December 15 keyboard checks](evidence/stage-a02-20261215/keyboard.json) covered tree selection, prerequisite navigation and announcements. [October candidate](evidence/stage-dependent-task-check-candidate-runtime-20261012.json): 35 remaining keyboard/AX checks complete, but eleven workflow HTTP 409 responses make the overall procedure exit 1. [Earlier 52-check PASS](evidence/workbench-accessibility-acceptance-20261007.json) remains scoped evidence. The December fixture exposes separator percentages and a growing stream. Audible assistive technology and the live procedure remain unqualified. |
| A18 | Retired 2026-12-22 | Existed only to prove legacy and Stage coexistence; the legacy hierarchy is removed ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). Its scoped evidence is retained as history: [legacy links](evidence/workbench-project-link-resolution-20261007.json) and [simultaneous Jobs](evidence/stage-coexistence-20261216.json) passed in separate checks. |
| A19 | Live switches PASS, import and operator pause open | [Corrected chart](evidence/stage-helm-5ebced79.json) matched all four configurations. The in-flight trial timed out and a later upgrade saw an Unknown charge. [Helm renders](evidence/stage-shipping-20261216.json) passed with scoped switches and manager RBAC. Historical: [legacy Job continuity](evidence/stage-coexistence-20261216.json) survived all three disabled configurations in process; that check is retired with A18. The [CLI import](evidence/stage-admission-20261215.json) has a distinct Project UID and zero inherited spend. A second Lease holder recovered the same seal and one root with the exact source artifact as context. [Independent switches and expiry settlement](evidence/stage-a02-20261215/restart.json) ran on a separate diagnostic Project. The [imported intent](evidence/stage-import-switches-20261216.json) dispatched with admission off and settled a missing Job once with both switches off in envtest. Live imported execution, independent verification, and restart and settlement under each paused configuration on the shipping chart remain open. Continued legacy operation is retired ([legacy-hierarchy-removal.md](legacy-hierarchy-removal.md)). |

Previous parser-only deployment used the correction in a clean `b214e39b` archive,
with [October 12 build/runtime/native/preservation evidence](evidence/stage-parser-candidate-runtime-20261012.json).
The approved Docker allocation is now 73,323 MiB; recovery preserved all three
clusters, old accepted evidence and native Git hashes. Canonical manager/dashboard
builds, 519 frontend tests, freshness, seven image identities, current host-binary
input authentication and isolated installation/preflight pass. The original
observer exits1 at2,400.013s after827 snapshots. The dependent check Job was created
suspended and never observed unsuspended or with a Pod. Manager logs identify
original-window admission exhaustion; exact call latency remains uninstrumented.
Two leaf acceptance observations temporarily became unverified and recovered.

All three separately bounded terminal native audits exit1: dependent-check
output/acceptance and dependent/root outcome intents are absent. Production
reservation rederivation recovers0cents, but whole-loop accounting does not pass.
The terminal catalog retains13 attempts:12 completed cents/240tokens and10 Unknown
cents. No accepted-root authority positive has been manufactured. The deployed
browser passes43 sequential main checks and16 earlier keyboard/layout checks;
22 terminal artifact checks pass across16files, including explicit root outcome absence. A transientHTTP503, live leaf artifact
failure, absent-attempt probe correction and owned Chrome debugger hang are retained.
Accepted-root/browser session reliability, growing log payloads and fullA11–A17
remain unqualified. Old seed init retries continue; strictzeroRestart still fails.
The [dependent Task-check source correction](evidence/stage-dependent-task-check-admission-source-20261012.json), integrated by `5b1cab3f`, now reduces repeated native reads within each synchronous callback and retains final uncached object/catalog checks before independent financial/Lease fences. Complete reconstructed count3 requested/reserved host medians fall18.103→12.316s and15.729→10.762s; fullAPI458/458 and affected race pass. This source-only diagnostic is not deployed causation or acceptance. One optional Stage wire test skips; six historical outcome-race failures remain unqualified. The canonical dependent-check build and failed original runtime above now supersede that next-step build status.

Earlier Stage payload source correction `1e39a5ab`, integrated by `fe5d047b`, has the
[complete admission source receipt](evidence/stage-full-outcome-admission-source-20261008.json). It combines duplicate-key and exact-field
inspection of each fresh Stage payload while preserving typed/error/canonical
semantics and every independent API/native/lease/financial/Job fence. The complete
requested host path keeps 5,221 native reads, 124 objects and 44 fresh catalogs;
median time falls 72.47s → 58.95s (18.65%). This private replay fixes time at the
original phase timestamp and infers the pre-cutoff catalog from immutable evidence;
it does not prove passage within a moving worker window or deployed causation.

Required lint/unit and affected Stage/native/financial/controller protocol gates
pass; the real API suite passes 458/458. Stage/native/lease race passes 41 tests.
Affected controller real-clock race **FAILS** six top-level tests; only the expiry
failure is independently reproduced on exact baseline. Other failures remain
coverage limits. One optional actual Python wire test skips. All 1,175 tested
inputs match committed/integrated bytes. At the October 8 checkpoint this correction was **not yet deployed**; the October 12 canonical deployment and failed original runtime below supersede that build status.
Manager, dashboard, CLI and native auditors require fresh builds/source authority;
support image reuse requires full closure authentication. That earlier next step is superseded by the current canonical deployment and failed original runtime. **A02 remains FAIL**.


Historical October 8 parser candidate quick task261008-8ld was **capacity-blocked**:
[host/build/capacity receipt](evidence/stage-parser-candidate-runtime-20261008.json).
Clean archive/all1175 inputs, fresh CLI/three auditors and five support Linux/OCI
closure proofs pass. Shared VM free616079360 is9150464 bytes below the unchanged
625229824 floor before new operation footprints. Host and node reserves pass;
Docker allocation69227MiB/settings hash remain exact. Builder never resumes;
manager/dashboard/freshness/import/install/preflight/original2400s runtime/browser
are NOT RUN. No namespace/Project/clock/charge is created. At that October 8 checkpoint, the proposed4GiB disk expansion
and required Docker restart were unapproved; no settings change had occurred.
Historical preservation checks pass with no fresh complete before/after runtime
qualification. Full adoption remains active and A02 remains FAIL.

The preceding October 8 deployed candidate is `cfb97890` with preparation source `4e5185dd`:
[build/runtime/browser/preservation receipt](evidence/stage-preparation-candidate-runtime-20261008.json).
Fresh canonical manager/dashboard builds pass in 95.44/94.20s, with 519 frontend
tests and exact served assets. Five support images, CLI and 115 authority inputs
authenticate unchanged; all seven current CRI identities pass. Executor returns
ready infrastructure before parent starts the sole 2,400s observer and admits
Project UID `19fae7a0-6cd7-4697-b5fa-0062d1caa663` once. Original runtime exits 1
at 2,400.010s: two independent subagents overlap by one second; join intent follows
accepted dependencies; three Tasks and three non-root Stages accept. Root requests
05:29:32, reserves 05:31:16, marks dispatch 05:31:50, then settles Unknown at
05:32:46 UTC after the original 05:32:32 full-worker cutoff. No root Job or worker
is observed or bound. Exact rejecting call/error is not captured; whole-path
admission work needs measurement. Final 24 fixture cents / 280 tokens retain 14
authenticated completed cents and 10 Unknown cents across 15 distinct attempts,
including one replacement check. Derived reservations/pending/active work are zero;
root/Project/native full authority remains failed. Seven missing initial-role loop
echoes remain diagnostics under the production role-specific contracts.

Actual deployed browser passes pre-admission assets/empty inventory, live collapse
and independent announcements, then 43 main / 24 artifact records covering exact
four-role sources, receipts, 18 artifact files, accounting and compact access. Two
private live probe failures remain; raw streams retain zero payload lines. Native
Chrome display-link warnings and port-forward disposal resets are separate from
the zero scoped DOM/console/API failures. Broader browser reliability, accepted-run
presentation, growing streams and full A11–A17 remain unqualified. All old 94 specs
and non-condition statuses, 39 accepted conditions, qdh history/Pod identities,
Docker/default kubeconfig and unrelated edits/worktrees remain exact. Original seed
retries advance 329→338; strict zero-restart remains failed. Owned browser/forwarder
are retired; candidate namespace/PVCs/node/loop1/cache/archives remain preserved.

The preceding deployed candidate is retained on `tide-host-backed-20261007`:
[canonical build/runtime/browser receipt](evidence/stage-host-backed-candidate-runtime-20261007.json).
Six fresh dashboard/support builds and authenticated unchanged-manager reuse,
seven guarded imports/CRI identities, clean CLI and 519 frontend tests **PASS**.
The original 2,400s run **FAILS**: three Tasks and three non-root Stages accept,
independent executors have a 13s gap, and a suspended root Job never activates
before original-window/activation expiry. Root settles Unknown; root/Project remain
unaccepted. 24 fixture cents / 280 tokens include 10 Unknown cents; final derived
reservations/pending usage and active runtime Jobs/Pods are zero. Parent's 67 real
browser records verify current deployed bytes, exact scopes/role sources, receipts,
artifacts, accounting and compact access. This is scoped failed-run presentation,
not accepted-fixture or complete A11–A17 acceptance. All 94 retained specs/non-condition
status fields and 39 accepted conditions remain exact; known seed-init retries
continue. Docker/default kubeconfig and unrelated work remain preserved.

The dated earlier qualification below remains historical.

Installed isolated runtime: [`fd50bfe2`](evidence/stage-outcome-pod-inventory-fence.json).
Six required source gates, canonical clean-source manager/dashboard builds,
CLI, OCI identity audits and scoped preservation PASS; zero development overlays.
Five support components have unchanged-input audits, rather than fresh builds.
Complete A02 FAIL: independent executors have a 55s gap; two Tasks and one Stage
accept, containing outcome settles Unknown, join/root/Project remain unaccepted.
Eleven settlements reconcile to 20 fixture cents / 200 tokens, including 10
conservative Unknown cents; no pending usage, unsettled reservations or active
owned work remains. Full accepted-fixture browser NOT RUN.

Manager candidate `c1415df8`: all nine previously recorded source gates **PASS**,
including 458 / 458 controller API specs. The clean `fd024333` archive had identical
application source and **zero development overlays**. [New build receipt](evidence/stage-resume-clean-build-20261007.json):
canonical manager **PASS** in 531.945s and dashboard **PASS** in 173.595s, both
within original 1,800s bounds; OCI audits and clean CLI **PASS**. Both images
remain host OCI archives. Candidate import/rollout and fresh A02 **NOT RUN**.
Five support components retain earlier qualification; no fresh support builds.
Original canonical host-capacity and source timeout failures remain in history.

[Isolated host-backed Kind storage](evidence/stage-host-backed-kind-storage-20261007.json)
now **PASS** for one new development node: actual containerd overlay/import,
API/etcd/PVC/DNS/Service checks and one restart with exact persistent identities.
Bootstrap takes 116.55 / 600s; post-restart gates 231.25 / 300s, including DNS
recovery at 227.07s after cached Ready proved insufficient. Original host/import
margins and shared Docker settings remain unchanged. This supplies a receiving
filesystem for the next guarded candidate import; candidate deployment and fresh
A02 remain **NOT RUN**. Existing financial/spec/accepted fields, manager/dashboard
UIDs/pins/restarts and default kubeconfig remain exact. Full retained Pod statuses
are not exact: the already failing repository seed init-container keeps retrying.

Fresh scoped preservation **PASS**: 94 financial scopes, 39 accepted conditions,
13 repositories / 608 references exact in the current manager namespace. This
is narrower than the prior 35-repository audit. Docker was stopped and old `/tmp`
packets were absent; existing Docker/Kind recovered without cluster deletion.
Manager/dashboard remain Ready with original UIDs/pins and observed restarts 4/2;
strict historical zero-restart preservation remains **FAIL**. Dashboard previous
container logs are unavailable; restart cause is unproven.

Retained A01 browser checks **PASS** at 1440/1280/390 pixels: six panes and six
dispatches, no observed overflow/exceptions/HTTP errors, exact accepted second
artifact, 6 fixture cents / 120 tokens, zero reservations/Unknown, exact checkout
Pod/container stream with accepted predecessor commit. Full A01/A11–A17
procedures retain their individual qualifications; A12 and scoped A17 are documented separately. Browser
uses installed `fd50bfe2`, not candidate.

Project-link frontend `2ff3fa12` corrects blank Project-only links using authoritative
inventory and immutable UID normalization. [Scoped source/browser PASS](evidence/workbench-project-link-resolution-20261007.json):
61 focused / 502 full frontend tests, TypeScript checks and production bundle;
nine real-backend link cases, responsive selected/error views and Back/Forward
with preserved pins/search/geometry. Changed production bundle is served through
Vite preview against installed `fd50bfe2`. The updated canonical dashboard image
now [**builds cleanly**](evidence/workbench-canonical-dashboard-build-20261007.json)
from `73b027ab` in 123.381s; all 16 OCI blobs authenticate,
and its binary embeds the exact browser-tested HTML/JS/CSS bytes. Import/rollout
remain **NOT RUN**. Earlier dashboard OCI archive is retained separately.
Full A13/A18 and adoption remain unqualified.

The tracked embedded bundle is regenerated through `make dashboard-frontend`
on `843a1ce8`. The actual freshness gate first failed on stale index/JS, then
passed with 502 tests and the telemetry marker. Direct Go dashboard compilation
passes on Go1.26.3 and embeds the same three assets. Canonical OCI uses Go1.26.4.
Neither that image nor the direct binary has been started against the cluster.

[A12 desktop procedure PASS](evidence/workbench-layout-acceptance-20261007.json) on
that same production bundle: 37 steps using actual Chrome pointer/keyboard
events against the real Project, exact Task/Job/Pod/container binding throughout,
both divider limits, last-pane guard, all presets and persisted schema recovery.
No API response substitution, new runtime objects or model spend. A11 and
the other browser procedures remain open; full adoption is unqualified.

Latest frontend `f65f1f9b` adds stable keyboard tree collapse and independent
polite/off scope, log-state and activity-state announcements. [Scoped A17
browser PASS](evidence/workbench-accessibility-acceptance-20261007.json): 52 checks
against the retained accepted Project, real two-Task dependency/wave alternatives,
Chrome named-region/live/atomic inspection, independent pause controls, reduced
motion, keyboard separator limits and all panes reachable at 390 pixels. No
application exceptions or API HTTP errors; screenshots visually inspected.
All 519 frontend tests, 37 focused tests, TypeScript and supported production
regeneration/freshness pass under Node22.22.1/npm10.9.4. Tracked embed matches the
served production bytes. Prior canonical image/direct binary contain earlier
assets; fresh A17 container build/import/rollout are **NOT RUN**.

A17 remains scoped: separators expose numeric values but lack explicit percentage
value text; the current fixtures have no nonempty planning prerequisite; growing
live log/event behavior and transport errors are unit coverage on this completed
run. DOM/AX inspection does not establish audible screen-reader behavior across
products. Task-owned headless Chrome became unresponsive; only that private
browser restarted, final groups passed sequentially with bounded commands.
Root cause is unproven. Native financial/acceptance fields remain exact for
94 scopes / 39 accepted conditions. Installed backend UIDs/pins and 4/2 restart
counts are unchanged; no new workload, spend or Docker settings change.

Only completed task-owned builders, their new anonymous volume and restored
builder image were retired; host cache, image backup, recipes and logs remain.
Shared VM has 651,608,064 free bytes after the updated dashboard build.
Loading candidate images with the original import margin needs
capacity. An 8GiB Docker disk increase is awaiting the asynchronously requested
user decision; settings, runtime images and fixture remain unchanged.

[Next bounded delivery](checkpoint-and-next-deliveries.md): positive executor
overlap, accepted join/Stages/root/Project, exact all-role accounting without
Unknown, and real browser correlation from a clean repository build. Follow
with one representative coding workflow measuring accepted output, human
intervention, elapsed time and complete cost. Coding **NOT RUN**; fixture cents
do not establish economics. Remaining A01–A19, durable Git seed-init recovery,
F-93/default-parallel etcd, dependency/bundle findings, coexistence/import/rollback
and release qualification remain open. Production admission stays gated.

<!-- quick261012-ie2:begin -->
## 2026-10-12 — canonical dependent Task-check candidate: original runtime FAIL

[Canonical runtime and browser receipt](evidence/stage-dependent-task-check-candidate-runtime-20261012.json) authenticates the clean `fd0924aa` archive, 4,130 Git blobs, 1,175 qualified inputs, fresh manager/dashboard builds, 519 frontend tests, seven OCI/CRI identities and four host tools. Manager/dashboard builds pass in 107.461/82.321 seconds; loaded binaries match the canonical images. Project UID `fd9505b7-cd78-4fc4-8657-9ffd80cac718` in namespace `stage-check-candidate-ie2-20261012` is admitted once. The original observer runs from 18:03:06.980 to its 18:43:06.980 UTC deadline, exits 1 at 2,400.007 seconds and records 754 snapshots. Its immutable result SHA is `bffb6ee01b2b80e88553ad68ecde819c38660bd6768a28304109c1606fe7c0ae`.

Only the third Task accepts. First executor Job `43e938b1-4683-4b3f-8a5b-fc6200ef5ea0` remains suspended without a controlling Pod; the dependent Task never requests execution. All four Stages and the Project remain unaccepted. Seven attempts retain six completed fixture cents, 120 tokens and one outstanding 10-cent reservation. No Unknown or pending usage is observed, but complete accounting, overlap and progression fail. The first token cannot cover the full 1,260-second Job after 18:19:47 UTC; its decoded expiry is 18:40:47 UTC. This is the observed rejecting gate. Callback latency has not been measured. Verification maximum 480+60/540 seconds and executor floor 1200+60/1260 seconds are unchanged; the earlier first check's 461 seconds is a derived shorter duration.

Separate terminal audits have a 600-second bound and finish in 16.231 seconds with authority/history/accounting exits 1/1/1. History identifies the first execution's missing acknowledgement/output; accounting rederives 10 reserved cents and four missing outcome intents. Live and late native exports retain stable reference fingerprints. Neither proves stability of every orphan object or original acceptance.

Live scoped keyboard/layout checks pass 22 assertions. Full layout and remaining accessibility groups complete 37/35 interactions, but both procedures exit 1 on five inspector/artifact HTTP 409 and eleven workflow HTTP 409 responses. Native subagent stdout is empty; growing payloads remain unqualified. Terminal main records 39 checks before its 900-second watchdog terminates it without a final result or complete error census. Terminal artifacts exits 1 after two native-receipt checks when its direct accepted-Task artifact fetch returns HTTP 409; no artifact files receive complete equality/provenance checks. The screenshot shows the UI's separately fetched accepted artifact. Successful follow-up reads do not erase failures. [Terminal observer source](evidence/stage-dependent-task-check-candidate-browser-20261012.mjs) preserves native identities and accepted-attempt assertions. Failed-state presentation does not establish accepted-root reliability.

Retained identities, specs, non-condition financial histories, Git hashes, settings, default configs and unrelated work remain preserved. Three existing seed retry counts advance 1611→1623, 68→81 and 68→80; four condition records change, so strict zero-restart preservation is false. Every recorded owned PID and captured Chrome descendant is absent after closure; user Chrome remains. The launcher omits its final Chrome exit receipt, which stays unknown. Only the manifested executor worktree/branch is removed after exact SUMMARY rescue. Full A01–A19, different-depth concurrency and representative coding remain incomplete. Next: diagnose complete Task executor admission/activation and bounded recovery, preserving original caps, token validity and clocks; investigate browser read reliability separately.

<!-- quick261012-ie2:end -->

<!-- quick261012-s7o:begin -->
## 2026-10-13 — expiry/condition canonical candidate: original runtime FAIL

[Canonical candidate receipt](evidence/stage-expiry-condition-candidate-runtime-20261013.json) authenticates clean revision `5b972c98`, all 4,145 archived Git blobs, fresh canonical manager/dashboard builds (118.830/50.633 seconds), 519 frontend tests, seven OCI/CRI images, four reused authenticated host tools and actual served assets. Support images are reused with current complete source/recipe/OCI/runtime closures; old support build logs are unavailable. Linux support package comparisons used host Go1.26.3, with separate full Go1.26.4 image compiler/stdlib and actual binary evidence. No source change or repeated source qualification occurs in this delivery.

Project `c7af4aa1-7a99-40f2-a5ee-84387c4c1a9a` is admitted once into `stage-condition-candidate-s7o-20261013`. The original 01:10:39.633→01:50:39.633 UTC observation exits 1 at 2,400.011725 seconds, with 731 original snapshots and immutable result SHA `39df0b76dce16599237b227b8f8abd3e37bf90e1f2c493d4fb9cf5f66590d96b`. All four planners complete; the first executor runs genuinely for 112 seconds and settles one cent/20 tokens. The third executor never gets a Pod and settles Unknown at ten cents; the first independent check also settles Unknown at ten cents. Seven actual executions account diagnostically for 25 recorded cents/100 tokens, zero outstanding reservations/pending usage or active work. No Task, Stage, root or Project accepts; independent overlap is zero and the join never requests execution. Recovery completion does not qualify accepted authority or full role finance.

Twenty-seven genuine native phase exports and every original snapshot hash verify. Strict authority/history/accounting exit 1/1/1 in a 25.029-second audit entirely inside the original window; a separate 600-second-bound late read-only audit finishes in 9.145 seconds with the same exits and unchanged original result. Four missing outcome intents and incomplete/Unknown role histories remain FAIL. The one upfront-enabled profile samples 19.99 seconds/1.06 CPU seconds; its native inventory stack is context only, with no per-callback timings, bottleneck causation or speed claim.

Live controls pass 22 checks; a genuine first-Task source passes 37 layout checks. Accessibility completes 17 checks then fails on CDP full-AX timeout; one workflow HTTP409 body is captured exactly as `native workflow changed during read`. Its failure screenshot/final AX are absent because Chrome became unresponsive. Meaningful/growing live payload remains FAIL. The [original strict terminal procedure](evidence/stage-expiry-condition-candidate-browser-20261013.mjs) fails before CDP because the third executor has no Pod. A fresh supplemental test browser passes seven selection/Back/Forward/delayed-switch checks and one first-Task JSON artifact's content/provenance checks. Original offscreen-click and single-file-tab assumptions fail and remain retained; focused probe corrections follow actual screen/source inspection. The full artifact procedure fails on the third Task's native absence. These supplements do not establish accepted-session, complete artifact, audible assistive-technology or growing-stream reliability.

All retained object/spec/image identities, noncondition financial histories, native Git hashes, settings/default configs, tools and unrelated edits/worktrees remain exact. Three old seed retries advance 1688→1705,145→162,144→161; twelve condition records change, so strict zero-restart preservation is false. Original test Chrome exit is -15; supplementary Chrome exit is 0. All 36 recorded owned PIDs are absent; user Chrome574/Crashpad644 remain. The forward's child exit is unknown because its launcher missed the final child status; absence is independently proven. Only the original manifested executor worktree/branch is SDK integrated/removed (`ok:true`, one `merged_removed`, no pending), after exact SUMMARY rescue. The mounted cache builder remains Running+Paused with guest PID108572, explicitly retained rather than terminated.

The original ie2/8ld failures and required outcome/full-Stage source race FAILs remain unchanged. Full A01–A19, different-depth concurrency, accepted root/Project/native history, workbench live/session reliability and representative coding remain incomplete. Next: a separate GSD source diagnosis of complete Task executor/check admission and activation latency under unchanged caps, token validity and clocks; browser read reliability remains independent work.
<!-- quick261012-s7o:end -->

<!-- quick261012-ux8:begin -->
## 2026-10-13 — complete Task admission diagnostics; production unchanged

[Admission source receipt](evidence/stage-complete-task-admission-source-20261013.json) records test-only `749a4af1`, integrated by `f4385185`. All 568 production Go files and 4,148 unselected Git blobs remain exact. Three public executor/check recovery controls per role preserve expired authority and exact conservative native charges; two real-API controls reject changed role identity before native/financial work. Historical captured-token replay proves expiry rejection before MAC checking, without authenticating the original MAC. No measured material redundancy justified a production optimization; no speed or deployed latency claim follows.

Private synthetic real-API/native controls qualify 38 executor/check phase cells across three independently recreated count and three matched timer-only runs. All 53 selected production bodies, two already-activated public observation wrappers and 67 filesystem storage declarations have witnesses; 30 filesystem functions execute, with 14,881/14,876/14,872 total entry calls. Parent independently matches selected outcomes and summary values to raw events. Counts use inclusive interval/captured-stack attribution without goroutine IDs; exact native bytes, syscalls, iterator items and isolated CPU remain unobserved. Process CPU includes concurrent manager work and excludes separate API/native children. Timer/stack/rusage overhead remains. Complete happy composition disables lost-response injections only privately; separately executed canonical tests retain the original recovery/fault/worker-refusal controls. Already-activated public routing observes completion and does not imply starter validation. Older observed per-invocation API counts are unavailable, rather than zero.

Fourteen corrected affected checks exit 0, including lint/unit/protocol/native/finance/authority, full API465/465 and four affected race groups. Original required StageOutcome3top/5sub and full Stage8top/8sub race failures remain unresolved. Early qualification environment fields are unavailable for eleven rows; authenticated launcher removal and canonical command/module receipts support the scope, with nested child environments unread. Helper/fixture/lint/sandbox and parent reader failures remain retained. The parent changed review approach after three schema-reader failures. Two model-capacity errors interrupted executor closure; the parent independently authenticates all 3,931 proof entries, full source/compiler/dependency/overlay/embed inputs and exact original SUMMARY.

SDK integration/cleanup runs once with the original four-field manifest/base, reports actual `ok:true`, one `merged_removed` and no pending entry, and removes only that worktree/branch. Parent confirms the merged tree, three unrelated heads and nine protected byte hashes; named node/namespace/Project/PVC UIDs and the 2CPU/3GiB node/paused mounted builder remain exact. All 101 recorded direct roots are terminal; 1,950 known descendant identities are absent. Their nonwaitable exits remain unknown, 24 early runs lack a descendant census, and the final proof helper's wait result is unavailable. No broader process or historical packet preservation is inferred.

The immutable original s7o2400-second runtime remains FAIL with zero accepted scopes, no executor overlap and two settled Unknown attempts. Native/browser/session/live failures, A01–A19, accepted root/Project/complete native finance and representative coding remain incomplete. Next: separately measure shared-cluster API/resource behavior before another unchanged runtime trial, retaining original authorization, caps, clocks and worker rules. This source delivery does not grant runtime adoption.
<!-- quick261012-ux8:end -->

<!-- quick261013-3cm:begin -->
## 2026-10-13 — current cluster reads and resource diagnosis

[Read diagnosis receipt](evidence/stage-cluster-read-diagnosis-20261013.json) records three serial rounds in 83.176 seconds. All 30 direct round probes exit 0 without timeouts. Actual Docker/cgroup limits are 2 CPU/3 GiB, despite Kubernetes advertising 12 CPU/8,026,120 KiB. CPU usage is 1.991/2.004/1.999 equivalents; 99.24%/100%/100% of periods throttle and CPU some-pressure occupies 53.34%/53.19%/49.08% of sampled intervals. These aggregate current observations include concurrent cluster and probe work; they do not establish original s7o causation or per-controller CPU.

Small API reads take 0.150–0.227 seconds, including startup/transport; fixed native filesystem reads take 0.225–0.241 seconds, including Docker exec. Three selected files retain identical metadata/hashes. No Git binary exists in the node, so decode, iterator and full native authority remain unmeasured. Controls cannot be subtracted as exact server latency. Memory ends at 93.2–93.8% of limit with no new max/OOM events or memory-pressure increase; IO some-pressure stays below 0.3%. Aggregate API metrics do not isolate individual probes.

Parent independently authenticates 116 proof files, seven handoff artifacts, 4,154 tracked source files against working bytes/Git, seven host tools and 65 loaded closure-helper modules; raw CPU/memory/pressure/IO/API delta arithmetic and all 66 direct wait receipts match. Three pre-existing dirty documents are preserved separately. Initial helper/sandbox/import/suffix errors and two parent review assertions remain recorded. The executed measurement helper lacks a contemporaneous launch hash: reconstructed prior bytes and current bytes are separately authenticated. Guest binaries/system libraries, earlier per-invocation module closures and descendant census are unavailable; guest/tool-shell/transient child exits remain UNKNOWN. No browser/proxy/forward or source tests ran.

Exact original executor SUMMARY SHA `203b4a8b82300ea37be939b4922016cb089ee92089e5ff7e07b4e4b9ea55d831` is rescued before cleanup. Original-manifest SDK reports actual exit 0, `ok:true`, one `merged_removed`, no pending entry; only the owned path/branch/registration disappears. Parent HEAD stays `b3f0c7c5`: there is no source merge commit. Nine protected byte/mode/symlink records and four tool mtimes, original result and three unrelated heads remain exact. Retained four object UIDs and paused builder match recorded closure; loop UUIDs were checked only at capability discovery. No whole native financial or unsupplied historical/browser preservation claim follows.

Next: prepare two fresh serial namespace/run fixtures at 2 CPU versus separately approved 4 CPU, memory held at 3 GiB, exact canonical source/compiler/images and unchanged original 2400-second clocks, caps, token minima, pool/worker rules and full 14-role assertions. Proposed node update is `docker update --cpus 4 tide-host-backed-20261007-control-plane`, followed by verified rollback to `--cpus 2`; no restart. This affects every workload on the retained node and requires separate explicit quota approval. Namespace isolation is not full cluster isolation. Compare measured dispatch phases and CPU pressure while independently requiring accepted overlap/join/root/Project/history/finance. Fast reads oppose a general transport/fixed-read stall; lower pressure alone will not qualify acceptance.

Original s7o runtime, required StageOutcome/full-Stage race failures and browser/session/live failures remain unresolved. Full A01–A19, different-depth concurrency, complete native finance/history and representative coding remain incomplete. No requirement completes in this diagnostic delivery.
<!-- quick261013-3cm:end -->

<!-- quick261013-4gw:begin -->
## 2026-10-13 — CPU comparison preflight: preparation gates remain

[CPU preparation receipt](evidence/stage-cpu-comparison-preparation-20261013.json) records read-only preflight for two fresh serial 2CPU/3GiB and proposed 4CPU/3GiB windows. Both exact namespace/Project identities return genuine NotFound. All seven existing OCI archives/configs/layers/diffIDs authenticate, selected manager/dashboard binaries match, and 56 resident containerd manifest/config/layer blob hashes match. Parent independently verifies archive closure, seven config vectors and both binaries. No build/import/deploy/admit/quota/runtime/browser/profile occurs. Canonical compiler/dependency closure receipt bytes authenticate; full installed file sets and absent original support build logs are not newly recovered.

Measured host/VM/node availability is 14,158,217,216/4,524,376,064/7,646,478,336 bytes. After unchanged floors and an explicit 625,229,824-byte margin, headroom is 6,016,794,624/3,273,916,416/6,396,018,688 bytes. Node `/var` and PVC storage share loop0 and are counted once. Cache free is unavailable because the paused builder process is outside the node PID namespace; its failed exact read is retained and the builder is not executed or unpaused. Resident image reuse adds no import bytes, but future writable layers, metadata, native growth, logs, snapshots and retained exports still lack a proven finite full footprint.

The existing exporter permits 128 archives at 2 GiB each per original window and checks size after writing. Its permissive two-window allowance is 549,755,813,888 bytes, excluding extraction/other evidence; this is not a proven fixture-generative bound or a justified disk request. The observed 1,355,776-byte native tree is not a future guarantee. Current receiving headroom therefore does not qualify the prepared experiment. No floors, caps, clocks or assertions are lowered to bypass that gate.

Two private Project review variants preserve the source spec except `/git/repoURL`, `/subagent/image` and `/targetRepo`. Five deliberately inert helper stubs refuse execution; complete setup, operational helper equivalence and effective inherited pool/window/reserve/token configuration remain unproven. They are explicitly not launch-ready. The original observer retains fourteen acceptance predicates and a minimum fourteen roles, while its fixed fixture leaves different-depth concurrency unproven. Draft setup900 seconds is corrected offline to the actual existing300-second contract, with the initial artifact retained. An initial inspection SyntaxError exits1 before probes; the cache read exits1 with valid partial capacity output.

Parent authenticates 82 proof files, eleven handoff artifacts, twenty original inputs, six tools, seven prepared artifacts and 4,157 working/Git tracked bytes; all 26 direct preflight waits match raw receipts. Guest/transient/tool-shell exits remain UNKNOWN and no descendant census exists. Exact executor SUMMARY SHA `18733d8eb9d274b000c6fc78494c5c8637bd789437c324af455aa1f3afcb219b` is rescued before original-manifest SDK cleanup. Actual exit0/ok:true reports one merged_removed/no pending, only the owned path/branch/registration disappears, and parent HEAD remains the PLAN base `38a073cd`; no source merge commit exists. Protected bytes/modes/symlinks/tool mtimes, original result and three unrelated heads verify.

The quota proposal remains unapproved and unexecuted. No approval request is ready while these gates remain. Next authorized work: a focused GSD correction for pre-write export capacity and lossless retained phase evidence, followed by operational helper/effective-invariant preparation; different-depth qualification remains independent. Original runtime/race/native/browser failures persist. Full A01–A19 adoption and representative coding remain incomplete; this delivery completes no acceptance requirement.
<!-- quick261013-4gw:end -->

<!-- quick261013-582:begin -->
## 2026-10-19 — guarded phase receiving: offline proof delivered, historical scope partial

[Receiver evidence](evidence/stage-phase-evidence-capacity-20261013.json) preserves credential-free helper/tests and raw qualification logs durably. The private helper checks archive allowance, a 64 MiB packet budget and actual host availability before data/metadata allocations; immutable raw chunks and separate atomic phase manifests preserve byte order, whole archive/member hashes and phase identities. Unchanged defaults remain 2 GiB archives, 128 captures, 100,000 members and 2 GiB expanded bytes. Original 2400-second/full≥14-role requirements remain external and unqualified by this helper.

Actual unsafe-emulation RED exits1 after writing2,048 bytes against an offline1,024-byte allowance. Final GREEN passes34 tests, including short I/O, dropping capacity, boundary/oversize, corruption/order, path/link safety, atomic publication and partial failure. Restoring unsafe write order still exits1 and writes1,025 bytes. Parent review found blocking publication-lock acquisition bypassed receiver deadline/cancellation: two regressions fail with a bounded0.4-second watchdog; nonblocking acquisition passes both and preserves the independent lock owner. Final34-test GREEN and synthetic byte proof rerun after this correction. Prior32-test/source/proof receipts remain archived under their hashes.

Independent parent review authenticates140 proof files, seven handoff artifacts, fifteen inputs, three tools,55 loaded closure modules and four superseded proof/SUMMARY records. A new synthetic10,240-byte native-like tar reconstructs byte-for-byte with all four regular-member hashes exact; a second phase retains a distinct manifest with no new chunks. This is not historical or accepted native evidence. The helper assumes a private single-owner/cooperatively locked store; free-space checks are not atomic reservations against unrelated writers, manifest visibility is not power-loss durability, and generic streams require bounded callbacks. Disk reconstruction must use its guarded adapter. Future growth and dedup remain unproven.

After the six-day gap, historical private helpers, raw runtime result, phase archives, original manifest and baseline files are missing while tracked public receipts survive. Task1 remains PARTIAL because original-archive rehydration and historical predicate equivalence cannot be performed. Nothing is fabricated or reauthenticated from missing bytes. Current nine protected file records/tool stats and three unrelated heads verify. Exact revised executor SUMMARY SHA `b31c393f394c7d050e05e4c4b8f35163260b5158cb8b3d60882d64669100288c` is rescued before one SDK cleanup using reconstructed original four-field ownership values verified against current Git. Actual exit0/ok:true, one merged_removed/no pending removes only the owned path/branch/registration; HEAD stays the PLAN base1d845900 and no source merge commit exists. Original manifest bytes remain unproven.

No production edit, source suite, runtime/quota/cluster/browser/build/import/profile action occurs. CPU approval readiness, complete storage/effective configuration/operational helper integration and original runtime/race/native/browser failures remain open. Next: read-only revalidation/recovery of current authoritative retained-cluster fixture/config/native evidence, then operational observer integration with original invariants. Fresh evidence must not substitute for missing historical snapshots. Full A01–A19, different-depth accepted concurrency/root/Project/native finance/history and representative coding remain incomplete; no requirement completes.
<!-- quick261013-582:end -->

<!-- quick261019-754:begin -->
## 2026-10-19 — current retained cluster and fixture inputs recovered read-only

[Current recovery evidence](evidence/stage-current-cluster-recovery-20261019.json) authenticates the retained node/namespace/Project/PVC UIDs through a new private kubeconfig; default contexts/configs remain unchanged. Docker29.5.2/desktop-linux and all three clusters are present. Node remains2CPU/3GiB, with the same container start identity; builder remains Running+Paused/PID108572. All30 direct read/projection processes actually exit0 without timeouts. No source suite, build/import/deploy/admit/quota/restart/runtime/browser/profile or old helper execution occurs.

Current canonical Project spec SHA `4ae1184f53c03db8583c0c8ea73ada1f01dab7d9a7b09fe970adbc2884906d6d` matches the prior prepared-spec witness; unadapted sourceb15174d9 is a different fixture identity. In-memory inference SHA f8714592 matches its prior witness. Raw authorization literals are excluded. Parent review corrects four conservative redactions of harmless childKey first/result values using exact literal hashes, while grouping three equal authorization-literal occurrences into one fresh-runtime placeholder. Reviewed credential-free normalized templates and safe Project/config fields are embedded durably. They are unexecuted review inputs requiring fresh credential binding and operational qualification.

Deployed-definition witnesses recover planner1/executor2, endpoint maxConcurrent3/reserve10c, dispatch reserve10c, Project200c and verification20c/12m/maxRepairAttempts0. Source fallback caps/defaults are recorded separately; active process application, historical worker480 cap, exact authored token caps and role-clock composition remain unproven. Source900-second verifier fallback is not evidence that original480 changed. Current manager/dashboard full CRI manifest/config/rootfs metadata match their public pins; current compressed blobs, loaded compiler/binaries and full seven-image closure are not rehashed in this scope.

Observed host/VM/node free bytes are28,932,530,176/4,505,042,944/7,616,057,344. After unchanged floors and625,229,824-byte margin, headroom is20,791,107,584/3,254,583,296/6,365,597,696. Node/PVC share device1792 and are counted once. Cache is unavailable through verified paths and the builder is not executed. Fixed native HEAD/main metadata/hashes match current reads; no archive or native semantic audit occurs. Bare floor satisfaction does not qualify a complete future footprint.

Parent independently authenticates73 proof refs, six handoff artifacts,19 inputs, six tools, four additional redaction/closure inputs, ten source-default witnesses and all30 direct waits. Exact executor SUMMARY SHA `b54fb08c5768f1f589626da2e64eb19f8a32e67b91e73c97bec20439ddadb605` is rescued before original-manifest SDK cleanup. Actual exit0/ok:true reports one merged_removed/no pending, removes only its owned path/branch/registration and leaves HEAD at PLAN base6e7698a8; no source merge commit exists. Current protected nine/tool stats and three unrelated heads verify. Kubeconfig payload, unfiltered arguments/environment and authorization values are never embedded.

Current evidence does not recover missing historical raw results/helpers/archives or establish six-day historical preservation. Original runtime/native/browser and required race FAILs remain unwaived. Next: concrete guarded setup/observer integration using these safe inputs, with focused role-cap provenance and producer/storage checks before separate shared-quota approval. Full A01–A19, different-depth accepted concurrency/root/Project/native finance/history, accepted session/growing streams and representative coding remain incomplete; no requirement completes.
<!-- quick261019-754:end -->
