---
phase: quick
plan: 261012-o6q
source-commit: 63741d1dc6eee5b1f6c8fc5e28288d629431aadc
status: complete
duration: 130min
completed: 2026-10-12
subsystem: controller
tags: [conditions, admission, envtest, source-proof]
requires:
  - l54 original Job expiry/window recovery retained
provides:
  - Public Stage and Task held-condition RED/GREEN and discriminating mutation
  - Current-generation safely FALSE held observations survive exact plain LeaseBusy
  - Complete source, ignored fixture, tool and process provenance
requirements-completed: []
requirements-contributions: [A02, A07, A09, A10, A14, A16]
key-decisions:
  - Edit only four owners independently proven by executed public-path RED
  - Required controller race failures remain FAIL after exact baseline reproduction
  - Parent completed Task 3 review, exact integration, public delivery, scoped STATE and cleanup
---

# Quick 261012-o6q source correction delivery SUMMARY

Repeated unchanged held Stage and Task reconciliation now preserves proven operation observations and status/resourceVersion after initial publication. Exact plain cooperative LeaseBusy preserves a meaningful current-generation FALSE hold only behind safely current-generation FALSE readiness, fresh identity/generation/deletion checks and unchanged native observation and optimistic fences. Focused source and API GREEN pass; two required controller race selections remain FAIL. This is source evidence, with no deployed performance, runtime acceptance or adoption completion claim.

Source verification references: `internal/controller/stage_task_admission.go` and `docs/design/tide-reimagined/evidence/stage-condition-churn-source-20261012.json`.

## Isolation and commits

- Worktree: `/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor`.
- Branch: `worktree-agent-261012-o6q-executor`; manifested agent `/root/gsd_o6q_executor`.
- Clean initial base: `93fe41d2289f59bef2f88757377114e49fbb3659`; prior production baseline `1fbbc4167a68336e8b29200260902cee7f2267c6`.
- Task 1 atomic test-only RED: `fc039d54240efd8f0cdd21049bcd3b6f7abda6e2` — `test(quick261012-o6q): prove held Stage and Task condition churn`.
- Task 2 atomic source/test GREEN: `63741d1dc6eee5b1f6c8fc5e28288d629431aadc` — `fix(quick261012-o6q): stabilize held Stage and Task conditions`.
- Normal installed commit hooks ran; no bypass, broad staging, reset, clean, stash or source reversion. Four test files in RED; seven explicitly staged paths in GREEN; total four production owners and four test files. Exact scope is in `final-commit-scope.json`.
- Parent completed Task 3. The exact original executor SUMMARY is privately rescued with SHA256 `29f684cffa9995bcf4cbcfe1a8ee5bdadeb54648f0223e938b90808cd59eeb99`. This final SUMMARY replaces that uncommitted handoff after independent review.

## Observed defects, correction and limits

`TestStageHeldConditionChurn` calls public Stage Reconcile with real native Root admission. Planned no-early-recovery Stage with outcomes disabled produced six Ready writes across three calls at baseline; enabled outcome configuration hold and real competing Lease produced eight writes. The generic writer and outcome writer alternated truthful FALSE observations with different messages. The corrected generic observation uses the same fail-closed message as the executed outcome owner. A small message helper keeps the existing controller complexity bound. Fresh containing and native checks continue to execute.

`TestStageTaskHeldConditionChurn` calls public Task reconciliation for executor and true independent-check owners. After a genuine held observation, a real competing Project Lease produced two writes per lane at baseline. The corrected shared observation helper preserves the meaningful hold only for the exact unwrapped ErrAdmissionLeaseBusy sentinel, a meaningful current-generation FALSE held operation with its appropriate reason, and safely current-generation FALSE overall readiness. Fresh Task reads now also fence expected generation in both owners. Existing native acceptance reads, invalidation logic, Acquire/Check/cleanup, DeepEqual guards and optimistic publication stay in place. First missing Busy observations still publish explicit FALSE. Stage outcome uses equivalent fenced preservation. A separately executed public Stage joined-error RED proved nil error plus 30-second requeue; the corrected outcome route returns wrapped/joined independent failure after truthful status publication. Plain Busy remains cooperative retry. No stage_planning.go error sweep occurred.

Each Task owner has 15 meaningful controls: first observation, stale operation, stale readiness, unsafe FALSE, previously TRUE readiness, native invalidation, empty hold, changed error, wrapped Busy, joined failure, success, generation fence, UID fence, deletion fence and status-write failure. The checker's prior TRUE control has genuine fresh retained native accepted proof and remains TRUE after verification; a separate corrupted output hash proves native invalidation becomes FALSE. The existing native first-Busy recorded-hold test remains PASS. Its publication-fault fixture now uses a genuinely stale observed generation to require a write, rather than forcing a redundant write.

The actual Ginkgo group `Stage and Task held condition stability` (labels `envtest`, `stage-condition-churn`) has three executed specs. A schema-only test label adapter permits authentic Stage Root admission without changing production webhooks. Task checker fixtures use supported staged CEL transitions, immutable native output and settlement with explicit synthetic 37-cent provenance. These are test authority fixtures, not runtime acceptance or actual Pod/inference execution. Both Update and Patch are captured, including intermediate statuses, identities, generations and resourceVersions. After initial publication, three unchanged held/BUSY calls have zero status calls and stable API RV on each selected route; release/recovery also exercises native fresh reads. The recovery-first fake Stage control preserves conditions but the historical planner receipt-store redundant Patch remains outside scope; no universal Stage RV claim is made. Jobs/reservation/spend remain unchanged in the held API scenarios.

Only `stage_controller.go`, `stage_outcome_reconcile.go`, `stage_task_admission.go` and `stage_task_check_condition.go` changed in production. Test changes are `stage_controller_test.go`, `stage_task_contention_test.go`, `stage_task_dependents_test.go` and new `stage_condition_churn_api_test.go`. Dashboard read fences, native/financial/execution/expiry implementations, timers, grace windows, caps, flags and retries were not changed. l54 expiry correction remains intact.

## RED, final GREEN and mutation

| Gate | Exit | Actual execution |
| --- | ---: | --- |
| red-unit-final | 1 | 4 top PASS, 2 FAIL; 30 sub PASS, 7 intended FAIL |
| red-api-final | 1 | 3/463 specs execute; 0 PASS, 3 intended RV-churn FAIL, 460 focused skips |
| red-outcome-joined | 1 | 1 top/1 sub FAIL: public joined admission error hidden as nil/30s |
| green-final-qualified-unit | 0 | 6 top PASS; 40 sub PASS |
| green-final-qualified-api | 0 | 3/463 PASS; 460 focused skips |
| mutation-final-unit | 1 | 4 top PASS, 2 FAIL; 33 sub PASS, 7 intended FAIL |
| mutation-final-api | 1 | 3/463 execute; all 3 intended RV-churn FAIL; 460 focused skips |

The initial valid unchanged-source RED preceded all production edits; `unchanged-red-production-inputs.json` authenticates baseline production bytes. The joined Stage outcome error assertion was additionally observed before its production error-routing correction and independently fails in final mutation.

The private read-only mutation overlay restores COMPLETE baseline versions of the four edited production files from base93fe41d, retaining all final tests, fixture bytes and test helpers. Whole-file restoration removes both final production preservation/message helpers; the helper checks explicitly reject retention of the fix. Unit mutation reproduces Stage six/eight writes, joined nil/30s, Task two writes each and generation-fence failures. API mutation reproduces all three intended intermediate RV assertions. No compile, fixture, timeout or zero-match failure is counted as mutation proof. `mutation-overlay/restored-wiring.json`, overlay.json and per-invocation inputs record all original blobs and hashes. The final worktree remains unchanged throughout.

## Required gates on final frozen bytes

Plain Go top tests and subtests are counted separately. Ginkgo specs are separate from its single Go wrapper. All complete raw logs and actual per-gate exits are private in `/tmp/tide-condition-churn-20261012`; `gate-counts.json` is derived from completed PASS/FAIL/SKIP records, not inventory. Nonrace and race groups ran serially to avoid shared envtest interference. Direct gates use `-count=1 -v -timeout=20m`; Make uses its inspected existing bounds (unit split 360 seconds). No watchdog or timeout extension occurred.

| Gate | Exit | Completed counts |
| --- | ---: | --- |
| lint-fix-final | 0 | 0 issues |
| make test | 0 | 45 successful packages, 2 no-test packages, 0 cached; individual test counts not exposed |
| test-controller-task-protocol | 0 | 65 top PASS, 1 SKIP; 313 sub PASS |
| test-controller-stage-protocol | 0 | 62 top PASS; 180 sub PASS |
| test-controller-outcome-protocol | 0 | 28 top PASS; 90 sub PASS |
| test-controller-outcome-completion | 0 | 27 top PASS; 92 sub PASS |
| test-stage-protocol | 0 | 299 top PASS, 1 SKIP; 1453 sub PASS |
| test-native-git-protocol | 0 | 76 top PASS; 97 sub PASS |
| test-financial-protocol | 0 | 9 top PASS; 33 sub PASS |
| verify-no-aggregates | 0 | required assertion OK |
| authority-full | 0 | full budget/credproxy/podjob: 381 top PASS; 1034 sub PASS |
| test-controller-api | 0 | 463/463 specs PASS; 0 FAIL/pending/skipped |
| race-task | 0 | 65 top PASS, 1 SKIP; 313 sub PASS |
| race-stage-outcome | 1 | 12 top PASS, 3 FAIL; 40 sub PASS, 5 FAIL |
| race-api | 0 | 8/463 specs PASS; 455 focused skips; includes churn, original expiry, native Job binding and Task acceptance through Project |
| race-native-lease | 0 | 62 top PASS; 592 sub PASS |
| race-authority | 0 | full budget/credproxy/podjob: 381 top PASS; 1034 sub PASS |
| race-stage-full | 1 | 54 top PASS, 8 FAIL; 172 sub PASS, 8 FAIL |

Required race-stage-outcome remains FAIL at TestStageOutcomeReconcileStartsOwnJob, TestStageOutcomeReconcileUsesOneProjectLease and TestStageOutcomeReconcileSingleLease (requested, reservation, creation_intent, create, activation subcases). New held and joined-error controls pass. Required race-stage-full remains FAIL at TestStageAcceptanceObservationDoesNotAcquireWriterLease, TestStageAcceptanceControllerPublishesAfterOriginalLoopExpiry, TestStageAcceptanceControllerInvalidatesChangedChildEvidence, TestStageAcceptanceControllerHoldsNewPublication, TestStageAcceptanceControllerRecoversAcceptedConditionResponse, TestStageProjectObservesAcceptedRootAfterRollback, TestStageProjectAcceptanceRecoversConditionWriteCuts and TestStageProjectAcceptanceInvalidatesChangedChildren (eight failed subcases). These are original synthetic dispatch setup failures around worker/Job grace fences under real race timing; no DATA RACE report appears. No fixture clock/grace change or retry-to-GREEN occurred.

Each current required failure was actually reproduced at the exact baseline, not inferred from historical status. The separate complete baseline overlay restores all seven changed original source/test files and removes the added API file using Go's supported overlay deletion. All4141 baseline tracked blobs are authenticated through one cat-file batch; same six ignored fixture selections and tool inputs apply. Baseline fingerprint is `2301623ca81d5b1248b44fea738cd0c5a4c362c799170375d331d83bd1b01c86`. baseline-owner-race exits1 with exactly the same three top/five sub failures (one sub PASS); baseline-stage-race exits1 with exactly the same eight top/eight sub failures and thirteen identical worker/grace fence errors. Failure-comparison JSON records zero additional/missing names. Baseline matches explain provenance; they do not turn required FAIL into PASS. Historical six broader Outcome race failures remain open; these exact current comparisons do not claim all historical six reproduced or resolved.

Optional Python worker output round trip `TestOutcomeOutputWorkerWireRoundTrip` remains SKIP. Private capture diagnostic `TestStageTaskExecutorAdmissionCapturedDiagnostic` remains opt-in SKIP in normal/race Task selections. No capture/profile flag was enabled. Full API actually has463 specs; historical460 was not used as a promised count.

## Initial failures and reassessment

All original logs/exits remain private. Initial unit RED exited1 with a recorder incorrectly casting Project status as Stage; the wrapper was corrected to delegate Project writes. Prototype unit RED exited1 with an initially terminal fake checker bypass and recovery-store Patch expectation; the genuine independent-check fixture and route boundary were corrected. Initial API RED exited1 with Stage webhook fixture label omission and unsupported/stale checker CEL transition; prototype API RED exited1 after the stale object still needed rebinding. Final unchanged-source API RED proves all three intended churn assertions. These earlier invocations are not counted as the final complete RED.

Initial unit GREEN exited1 because a genuine freshly accepted checker should remain TRUE; the expectation was corrected and a separate native invalidation control retained. Initial API GREEN had all three stability assertions pass with zero status calls but exited1 on duplicate Task fixture cleanup Lease release; test-owned released tracking corrected cleanup. Initial lint-fix exited2 after reporting Stage complexity31 and an unnecessary ErrAdmissionLeaseBusy error conversion; helper extraction and removing that conversion resolved final lint. All final frozen bytes reran focused GREEN, mutation and required gates. No prototype failure or later diagnostics overwrite the original failure receipts.

The initial default-sandbox fixture Make attempt failed access to Go cache. Outer setup session96924 returned0; a separate inner failure exit was not persisted, so that invocation is not claimed as a successful gate. Authorized cache-capable repeat setup succeeded. Initial commands and outputs are preserved where captured; the joined RED raw log confirms its single named subtest. Final exact command receipt JSON and raw Make recipe logs are the authoritative reproducible argv records.

## Tools, tested inputs and proof

Before any Make, paths, prerequisites, scripts, versions, symlinks and mtimes were inspected. Installed Go1.26.3 darwin/amd64 and envtest1.36.2 assets were reused. Existing parent controller-gen/setup-envtest targets and custom lint binary were copied byte-for-byte with mtimes to owned version targets; owned symlinks and explicit LOCALBIN/CONTROLLER_GEN/ENVTEST/GOLANGCI_LINT overrides prevent parent installs. Copy-only demo-fixture generation selects six ignored embed files. No global install, dependency/environment maintenance or parent tool mutation occurred. Qualified tool manifests include installed Go and all three Kubernetes binaries. Parent tool bytes/mtimes match final checks.

Final tracked+embed fingerprint: `a77c762591d85bc2431379f939ab60a02a7d9f10fc97603a532b6adc9c8c83d6`. All4142 tracked files and six ignored embed files equal prequalification, postqualification, committed GREEN and final current bytes. `final-commit-source-equality.json` verifies every tracked GREEN blob through one git cat-file batch, the base→RED→GREEN chain, and selected ignored bytes. No after-test source drift exists. `tested-inputs-before-qualification.json`, `tested-inputs-final.json`, `inputs-before-green-commit.json`, `inputs-after-make-test-comparison.json` and `qualified-tool-inputs.json` preserve complete input evidence.

The final packet manifest `executor-proof-manifest.json` hashes every private artifact except itself and its detached digest; it includes raw logs, gate exits/counts, commands, source/tool/overlay manifests, original SUMMARY copy and process receipts. Packet directories are0700 and files0600. Private bodies and credentials are not published. Parent must independently rescue/review/authenticate before integration or cleanup.

## Process disposition

`executor-owned-processes-final.json` records all22 continuing tool sessions as terminal and38 PID receipts. Full API captured make37930/Go37932/test37997/etcd38002/API38008; all absent after successful exit0 and suite cleanup, documented in owned-full-api-processes/terminal JSON. Individual short-lived child exit codes were not separately exposed; do not invent them. No owned envtest executable remains. The only abort was idle baseline waiter PID43053/session19522, terminated143 before any test began to split new Stage comparisons into independent20-minute groups. No test process was aborted. Orchestration exits0 retain inner candidate/baseline race exits1 explicitly. Parent owns worktree/tools/overlays/fixture cleanup.

## Evidence and unfinished goal

Original audit/watch evidence was authenticated. The retained Task watch directly proves meaningful FALSE/gen1 held versus exact LeaseBusy alternating on join(six events) and first(three), while overall StageReady FALSE/gen1 is stable. The selected parent Stage has only one event; live generic/outcome Ready collision remains a hypothesis from that watch and is independently established only by source RED. Equal endpoint snapshots do not prove no-op writes. Four retained managers each own their watch namespace and leader Lease; a cross-namespace hypothesis is unsupported. Later nine-GET diagnostic(two409/seven200) does not rewrite original failed browser delivery. `watch-stream-authentication.json` carries source hashes and stream boundaries.

No cluster workload, browser, runtime admission, image/build/import/deploy, Secret/settings/storage action or old workload cleanup was performed. Original ie2/root-Project acceptance and browser FAILs remain unchanged. A01–A19 full goal, different-depth independent concurrency, genuine Root/Project acceptance with exact finances/history, accepted browser/live-stream reliability and representative coding remain required and unfinished. Source observations contribute only to A02/A07/A09/A10/A14/A16. No acceptance ID is complete.

## Exact final command receipts

All commands below executed from the manifested owned worktree. No secret arguments occur. `nonrace-command-receipt.json` and `qualification-tail.commands.json` retain full argv and asset paths; race-stage-full.command.json and both baseline command JSON retain their exact selected names and20-minute bounds. Initial/final RED used the same six-top public selector and three-spec Ginkgo group as final GREEN; the independent joined RED selected only `TestStageHeldConditionChurn/outcome_joined_contention_failure`. The raw logs preserve actual executed names.

```json
[
  {
    "gate": "test",
    "argv": [
      "make",
      "test",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-controller-task-protocol",
    "argv": [
      "make",
      "test-controller-task-protocol",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-controller-stage-protocol",
    "argv": [
      "make",
      "test-controller-stage-protocol",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-controller-outcome-protocol",
    "argv": [
      "make",
      "test-controller-outcome-protocol",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-controller-outcome-completion",
    "argv": [
      "make",
      "test-controller-outcome-completion",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-stage-protocol",
    "argv": [
      "make",
      "test-stage-protocol",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-native-git-protocol",
    "argv": [
      "make",
      "test-native-git-protocol",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "test-financial-protocol",
    "argv": [
      "make",
      "test-financial-protocol",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "verify-no-aggregates",
    "argv": [
      "make",
      "verify-no-aggregates",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "green-final-qualified-unit",
    "argv": [
      "go",
      "test",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^Test(StageHeldConditionChurn|StageTaskHeldConditionChurn|StageTaskAdmissionRetriesSuspendedLeaseContention|StagePlannerRecoveryRetriesLeaseContention|StagePlannerRecoveryPreservesJoinedContentionFailure|NativeTaskLeaseContentionIsARecordedHold)$"
    ]
  },
  {
    "gate": "green-final-qualified-api",
    "argv": [
      "go",
      "test",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^TestControllers$",
      "-ginkgo.v",
      "-ginkgo.focus=Stage and Task held condition stability"
    ]
  },
  {
    "gate": "mutation-final-unit",
    "argv": [
      "go",
      "test",
      "-overlay",
      "/tmp/tide-condition-churn-20261012/mutation-overlay/overlay.json",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^Test(StageHeldConditionChurn|StageTaskHeldConditionChurn|StageTaskAdmissionRetriesSuspendedLeaseContention|StagePlannerRecoveryRetriesLeaseContention|StagePlannerRecoveryPreservesJoinedContentionFailure|NativeTaskLeaseContentionIsARecordedHold)$"
    ]
  },
  {
    "gate": "mutation-final-api",
    "argv": [
      "go",
      "test",
      "-overlay",
      "/tmp/tide-condition-churn-20261012/mutation-overlay/overlay.json",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^TestControllers$",
      "-ginkgo.v",
      "-ginkgo.focus=Stage and Task held condition stability"
    ]
  },
  {
    "gate": "authority-full",
    "argv": [
      "go",
      "test",
      "./internal/budget/...",
      "./internal/credproxy/...",
      "./internal/dispatch/podjob/...",
      "-count=1",
      "-v",
      "-timeout=20m"
    ]
  },
  {
    "gate": "test-controller-api",
    "argv": [
      "make",
      "test-controller-api",
      "LOCALBIN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin",
      "CONTROLLER_GEN=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/controller-gen",
      "ENVTEST=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/setup-envtest",
      "GOLANGCI_LINT=/Users/justinsearles/Projects/tide/.worktrees/agent-261012-o6q-executor/bin/golangci-lint",
      "ENVTEST_K8S_VERSION=1.36.2"
    ]
  },
  {
    "gate": "race-task",
    "argv": [
      "go",
      "test",
      "-race",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^TestStageTask"
    ]
  },
  {
    "gate": "race-stage-outcome",
    "argv": [
      "go",
      "test",
      "-race",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^Test(StageHeldConditionChurn|StageController|StagePlannerRecovery|StageOutcomeReconcile|StageOutcomePreparation)"
    ]
  },
  {
    "gate": "race-api",
    "argv": [
      "go",
      "test",
      "-race",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^TestControllers$",
      "-ginkgo.v",
      "-ginkgo.focus=Stage and Task held condition stability|Stage Task executor activation expiry|Stage Task Job binding through the API|handles Task acceptance through Project reconciliation"
    ]
  },
  {
    "gate": "race-native-lease",
    "argv": [
      "go",
      "test",
      "-race",
      "./internal/stage/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^Test(Native|Task|AdmissionLease|CleanupLease)"
    ]
  },
  {
    "gate": "race-authority",
    "argv": [
      "go",
      "test",
      "-race",
      "./internal/budget/...",
      "./internal/credproxy/...",
      "./internal/dispatch/podjob/...",
      "-count=1",
      "-v",
      "-timeout=20m"
    ]
  },
  {
    "gate": "race-stage-full.command.json",
    "argv": [
      "go",
      "test",
      "-race",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^Test(Stage|Native)",
      "-skip",
      "^TestStage(Outcome|Task)"
    ]
  },
  {
    "gate": "baseline-owner-race.command.json",
    "argv": [
      "go",
      "test",
      "-race",
      "-overlay",
      "/tmp/tide-condition-churn-20261012/exact-baseline-overlay/overlay.json",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^(TestStageOutcomeReconcileSingleLease|TestStageOutcomeReconcileStartsOwnJob|TestStageOutcomeReconcileUsesOneProjectLease)$"
    ]
  },
  {
    "gate": "baseline-stage-race.command.json",
    "argv": [
      "go",
      "test",
      "-race",
      "-overlay",
      "/tmp/tide-condition-churn-20261012/exact-baseline-overlay/overlay.json",
      "./internal/controller/...",
      "-count=1",
      "-v",
      "-timeout=20m",
      "-run",
      "^(TestStageAcceptanceControllerHoldsNewPublication|TestStageAcceptanceControllerInvalidatesChangedChildEvidence|TestStageAcceptanceControllerPublishesAfterOriginalLoopExpiry|TestStageAcceptanceControllerRecoversAcceptedConditionResponse|TestStageAcceptanceObservationDoesNotAcquireWriterLease|TestStageProjectAcceptanceInvalidatesChangedChildren|TestStageProjectAcceptanceRecoversConditionWriteCuts|TestStageProjectObservesAcceptedRootAfterRollback)$"
    ]
  }
]
```

## Parent delivery review

Normal integration `2204bbced12a3ec1af986d1d9356c52873d2a1c7` preserves the exact tested GREEN tree. Parent independently recomputed 224 artifact hashes and permissions, all 4142 committed input hashes, six ignored embed hashes, complete raw gate top/sub counts, candidate/baseline failed names, 4141 exact original baseline blobs and complete restored mutation wiring. Source diff review found native callbacks, accepted-proof verification, accounting and optimistic identity fences preserved. A first parent baseline working-file comparison incorrectly included three protected user edits; the corrected comparison independently verifies original committed blobs and those protected hashes. This verification-script issue did not change source.

The SDK exact-manifest cleanup returned `ok: true`, one `merged_removed` entry and no pending entries. Parent rescued the exact SUMMARY before removing its duplicate and authenticated worktree cleanliness. The owned worktree/branch is absent; three other worktree HEADs and protected dirty files, settings, kubeconfig and installed tools remain unchanged. SDK integration supplied no hook execution output, so no merge-hook execution claim is made. Executor's 22 recorded sessions are terminal; no owned envtest executable remains. Private original proofs, overlays and receipts are retained.

Duration 130min is the private artifact-derived qualification/receipt span 2026-10-12T22:01:46+00:00 to 2026-10-13T00:11:17.421015+00:00, not independently timed entire parent work. Integration preserves tested source/test/embed bytes, so no redundant focused rerun was needed. Both required controller race gates remain FAIL despite exact-base reproduction; broader historical race and optional Python limitations remain open. Source delivery is complete; deployed performance/runtime and full adoption remain unqualified. No A01–A19 acceptance ID is complete.

## Self-check

PASS for source delivery integrity only: normal RED/GREEN/integration exist, authenticated tested inputs match integrated source, original evidence is rescued, scoped delivery artifacts exist, and exact owned cleanup succeeded.
