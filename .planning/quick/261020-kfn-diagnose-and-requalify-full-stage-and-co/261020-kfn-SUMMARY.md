---
phase: quick-261020-kfn
plan: "01"
subsystem: testing
tags: [race, provenance, watchdog, outcome-admission, macos]
requires:
  - phase: quick-261020-jo7
    provides: Verified staff-group Go temporary-directory environment and normal-target PASS
provides:
  - Exact uncached complete Stage and controller Stage/Native race outcomes
  - Full runtime inventories, timeout tails, assertion diagnostics and preserved source-bound handoff
affects: [race-qualification, outcome-admission, runtime-performance]
tech-stack:
  added: []
  patterns: [Single cumulative finite guard with direct process waits and exact inventory reconciliation]
key-files:
  created:
    - .planning/quick/261020-kfn-diagnose-and-requalify-full-stage-and-co/261020-kfn-SUMMARY.md
  modified: []
key-decisions:
  - Preserve original watchdogs and report incomplete coverage rather than rerunning or narrowing
  - Separate assertion failures, aggregate deadline exhaustion and race detector findings
  - Retain actual real-clock admission evidence without expanding caps or freezing test clocks
patterns-established:
  - Runtime test inventories and terminal JSON events distinguish assertions from unexecuted scenarios
requirements-completed: [QUICK-FULL-STAGE-RACE-REQUALIFICATION]
duration: 48.5min
completed: 2026-10-20
---

# Quick 261020-kfn: Complete Stage race requalification

Both exact full-group commands ran once under the verified Go temporary-directory environment. Neither group qualifies: Stage exhausted its original aggregate package deadline; controller recorded assertion failures and exhausted its original deadline before completing its inventory. No DATA RACE report occurred in either retained stream.

## Source and controls

Tested commit: 7d83fa3bd173c80421cac82bb8fe71bf5269c678 on attached worktree-agent-gsd-kfn. It descends from planning source 7d52325231ec631d6e6f32b03e98ba52319449ef with only this PLAN added. The immutable manifest retains this exact expected_base. Application source remains unchanged from fc6f4f2a; these host gate receipts identify the actual tested commit rather than the deployed image revision.

The authenticated prior guard SHA-256 is 2d1eee4b73b8bf3d6e19a73a9689b9d58be3024278a089a74d11544703b16d18. Execution used installed Go 1.26.3 darwin/amd64, native CGO enabled and the recorded installed compiler, EUID501/GID20, no inherited GORACE override, GOMAXPROCS2, GOFLAGS -p=1, offline installed caches and installed envtest assets. Both separately owned TMPDIR and GOTMPDIR reside under the real user temporary root, UID501/GID20/mode0700. The standalone real testing.T.TempDir/setgid control passed once, actual exit0 in 4.740s. It proved the actual TempDir selector and retained setgid; no Python-only probe substituted for it.

The two guarded inventory commands exited0 and discovered 308 Stage and 187 controller tests, with zero Fuzz/Example/Benchmark entries. Inventories are discovery, not assertion execution.

## Exact commands and outcomes

    go test -race -count=1 -v -json -timeout=20m ./internal/stage/...
    go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^Test(Stage|Native)'

The direct executable was /usr/local/bin/go. There was no -short, -skip, retry, source overlay, changed assertion or watchdog extension. The controller selector includes Outcome and Task; its separate TestControllers Ginkgo API group is outside this command.

| Group | Actual go wait exit | Total wall time | Top-level PASS/FAIL/SKIP | Subtest PASS/FAIL/SKIP | Inventory not started |
| --- | --- | --- | --- | --- | --- |
| Stage | 1 | 1411.525s | 281/0/1 | 1330/0/0 | 25 |
| Controller | 1 | 1433.684s | 30/16/0 | 129/25/0 | 140 |

Stage is INCOMPLETE: panic reported “test timed out after 20m0s”, package elapsed1201.383s. Its unfinished top-level test was TestTaskSettlementNativeDirectoryBound; it had run only8s when the aggregate watchdog fired. The active stack was bounded loose-reference scanning at task_settlement_reference_scan.go:134/167, called from task_settlement_reference_scan_test.go:265. This does not establish an individual hung test. All completed Stage assertions passed; the package failure is a distinct aggregate deadline outcome. The one existing optional skip is TestOutcomeOutputWorkerWireRoundTrip, outcome_output_test.go:402, “optional actual Python worker output round trip”; that behavior remains unqualified.

Controller is INCOMPLETE: completed assertion failures are retained independently of its unfinished tests and package timeout. Its unfinished tests are listed exactly in controller-census.json and diagnosis.json, including TestStageOutcomeCompletionWriteCuts, TestStageOutcomeCompletionWriteCuts/output_after=false, TestStageOutcomeCompletionWriteCuts/output_after=true, TestStageOutcomeCompletionWriteCuts/pending_after=false, TestStageOutcomeCompletionWriteCuts/pending_after=true, TestStageOutcomeCompletionWriteCuts/settlement_after=false. Terminal FAIL events and nonterminal diagnostics are separate. No detector warning or hidden skip substitutes for those assertion failures.

| Controller category | Inventory | RUN | PASS | FAIL | SKIP | Not started |
| --- | --- | --- | --- | --- | --- | --- |
| Native | 6 | 1 | 1 | 0 | 0 | 5 |
| StageOther | 56 | 35 | 27 | 8 | 0 | 21 |
| StageOutcome | 55 | 10 | 1 | 8 | 0 | 45 |
| StageTask | 70 | 1 | 1 | 0 | 0 | 69 |

Every exact unstarted Task name appears in controller-census.json and handoff.json under controllerSelectorBreakdown.StageTask.unstartedNames. Every failed top-level/subtest name, elapsed time, cited source line and full output appears in the census and diagnosis. These selected but unrun tests have no assertion coverage from this command.

## Observed assertion diagnosis and limits

The repeated leaf diagnostic is “verification loop remaining duration cannot contain original worker and Job grace”, emitted by internal/budget/stage_verification_loop.go:356-357. Acceptance and expiry fixtures fail during initial synthetic dispatch before their intended acceptance/expiry/fault scenarios. The first three acceptance failures took31.36–31.52s. The retained original policy is120s; its initial worker is30s and unchanged Job grace60s, leaving nominal30s admission headroom.

Read-only source tracing shows configuredOutcomePreparation restores Git/objects before constructing the reconciler, with OutcomeNow nil. stageOutcomeNow therefore uses real time. The original RequestedAt is captured later at prepareStageOutcomeWithLease:51, then Ensure performs current-input checks, artifact persistence and checked status publication. Thus the observed source does not support a simple clock started before expensive fixture extraction. expiredSyntheticOutcome dispatches at stage_outcome_activation_expiry_test.go:67 and fails at:69 before assigning its later synthetic expiry clock at:79. The inspected Lease session renews every10s and cancels/releases directly; it contains no unconditional30s wait. Specific operation costs and any production correction require a separate bounded timing proof. No clock, cap, worker window, timeout or test assertion was changed here.

Historical durable evidence retains StageOutcome exit1 with3 top-level/5 subtest failures and full Stage-controller exit1 with8 top-level/8 subtest failures. Its old private raw witness is unavailable. No exact old/new failure identity, old detector finding, baseline reproduction or single environmental cause is claimed.

## Guard, preservation and artifacts

All compile/test processes ran serially under one unchanged allocation baseline, including both inventories and the real TempDir control. The finite full-gate outer bound was1500s and each go watchdog remained20m. Neither outer guard stopped a process. Peak cumulative new allocated blocks were 2,324,004,864 bytes against the4GiB allowance with512MiB closure reserve. Minimum observed host free space was 28,542,935,040 bytes, above the8,275,640,320-byte floor including margins. Shared device/inode allocations were deduplicated. No manual cache pruning or temporary retirement occurred.

Direct processes were waited; their owned groups and sampled descendants were absent afterward. Individual nonwaitable descendant exits remain UNKNOWN. Complete raw JSON/non-JSON output, argv, source/manifest binding, selected environment, UTC/monotonic timing, PIDs, process/resource samples and artifact hashes are retained in /tmp/tide-full-stage-race-20261020-kfn. The final handoff binds the exact SUMMARY bytes and all private inputs/helpers/logs/receipts for parent authentication before SDK cleanup.

All nine protected file/tool records and three unrelated worktree heads were checked before and after every invocation. The three original user files retain exact bytes and mode0600. Source/generated files, installed tools, cluster, Docker resources/settings and default kubeconfig remain unchanged. No source commit was expected or made. Parent owns durable qualification documents, STATE, SUMMARY rescue and manifest-scoped cleanup; the exact SUMMARY remains uncommitted.

## Tasks and remaining work

Tasks1–3 delivered the verified environment, both actual gate observations and bounded read-only diagnosis. The first gate's aggregate timeout did not cancel the independent second gate after process-group/capacity/preservation checks. Neither command was repeated. No other plan deviation or additional agent occurred.

A01–A19, different-depth concurrency, remaining TEST-02/API/native groups, accepted browser/session/growing-stream/accessibility evidence, representative coding and full adoption remain open. Common fixture setup failure does not qualify the acceptance/expiry scenarios that never reached their intended assertions.

## Self-Check

PASS: exact source and manifest, real TempDir control, both complete command invocations, inventories, all observed terminal outcomes, unfinished coverage, complete output tails, clock/source witnesses, resource limits and protected-state evidence are retained for independent parent review.
