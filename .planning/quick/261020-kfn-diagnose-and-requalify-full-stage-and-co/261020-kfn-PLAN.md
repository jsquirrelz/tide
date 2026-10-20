---
phase: quick-261020-kfn
plan: "01"
type: execute
wave: 1
depends_on: []
files_modified:
  - .planning/quick/261020-kfn-diagnose-and-requalify-full-stage-and-co/261020-kfn-SUMMARY.md
autonomous: true
requirements:
  - QUICK-FULL-STAGE-RACE-REQUALIFICATION
must_haves:
  truths:
    - Both complete Stage protocol and complete controller TestStage/TestNative race groups have newly executed, uncached outcomes under the verified Go 1.26 temporary-directory environment.
    - Complete controller coverage includes StageOutcome and StageTask without a skip selector; assertion failures, detector reports, skips and incomplete runs remain distinguishable.
    - Historical failures remain intact and no source edits, waivers, installed-tool changes or cluster operations occur in this task.
  artifacts:
    - path: .planning/quick/261020-kfn-diagnose-and-requalify-full-stage-and-co/261020-kfn-SUMMARY.md
      provides: Exact two-gate outcomes, diagnostic limits and authenticated private handoff for parent review
  key_links:
    - from: /tmp/tide-full-stage-race-20261020-kfn/handoff.json
      to: /tmp/tide-full-stage-race-20261020-kfn/
      via: Source-bound process receipts, raw JSON event streams, test inventories and SHA-256 artifact witnesses
---

<objective>
Requalify the complete Stage protocol race group and complete Stage/native controller race group after the verified host temporary-directory correction, and characterize any remaining failures without changing application behavior or waiving tests.

The ordinary normal target now passes all 47 package results (24 newly executed, 23 cached). Installed Go 1.26.3 creates testing.T.TempDir beneath GOTMPDIR; the old group-0 GOTMPDIR caused shared-permission assertions to fail despite a group-20 TMPDIR. That observed cause does not establish broader race PASS. Historical evidence reports StageOutcome race exit 1 with 3 top-level/5 subtest failures and full Stage controller race exit 1 with 8 top-level/8 subtest failures. Obtain actual current results rather than assuming all historical failures share that cause.
</objective>

<context>
@CLAUDE.md
@.planning/STATE.md
@Makefile
@docs/design/tide-reimagined/development-qualification.md
@docs/design/tide-reimagined/evidence/normal-gate-environment-20261020.json
@docs/design/tide-reimagined/evidence/stage-complete-task-admission-source-20261013.json

Read-only guard pattern: /tmp/tide-normal-gate-20261020-jo7/corrected-gotmpdir/check-normal.py. Authenticate it against the durable normal-gate receipt before adapting it, and never execute or overwrite that historical helper. Protected baseline: /tmp/tide-isolated-admission-20261020/protected-before.json. The old private required-race-failures-retained.json is currently unavailable; the durable historical receipt supports only its stated counts and disposition, not reconstructed old test names or detector findings.

Planning source is 7d52325231ec631d6e6f32b03e98ba52319449ef. Parent commits this PLAN first, creates the executor's owned worktree at that actual HEAD, and supplies an immutable four-field worktree manifest. Verify and record actual worktree HEAD equals expected_base, descends from planning source, and differs from it only by this PLAN. Existing application source remains unchanged since fc6f4f2a; do not label a host gate with the deployed image's revision instead of the actual tested commit.

Only the mandatory executor runs; no additional agents. Parent owns integration, durable gate documentation, STATE changes and final independent review. Executor owns the new private packet and exact uncommitted SUMMARY, which parent rescues and hashes before SDK cleanup. The broader A01–A19, different-depth concurrency, browser/session/growing streams/accessibility and representative coding objective remains open.
</context>

<tasks>

<task type="auto">
  <name>Bind source, preservation and actual testing.TempDir environment before race qualification</name>
  <files>/tmp/tide-full-stage-race-20261020-kfn/preflight.json, /tmp/tide-full-stage-race-20261020-kfn/check-race.py, /tmp/tide-full-stage-race-20261020-kfn/tempdir-control_test.go, /tmp/tide-full-stage-race-20261020-kfn/tempdir-control.log, /tmp/tide-full-stage-race-20261020-kfn/tempdir-control-process.json</files>
  <action>
Work only in the supplied owned worktree. Create the new packet exclusively with mode 0700 and files 0600; fail rather than overwrite an existing packet or prior attempt. Inspect actual Makefile TEST-02 selectors and installed tools. Record exact worktree/branch/source, immutable manifest, tracked status, Go 1.26.3 darwin/amd64 executable identity, installed native compiler needed by -race, UID/effective GID/supplementary groups, umask and only whitelisted relevant environment fields. Record go.mod/go.sum and no overlay/modfile/workspace substitution; preserve the installed cache and module cache without downloads, installs, broad pruning or tool replacement. Authenticate all nine protected file/tool records and three unrelated worktree heads against the supplied baseline before work. Do not print credentials, unfiltered environment or unrelated process argument lists.

Adapt the authenticated prior guard into this packet with new path/base/manifest bindings. Through exec_command sandbox_permissions=require_escalated, create distinct owned TMPDIR and GOTMPDIR under the resolved real user temp root /var/folders/51/h7gq6p5x3592gvrbhrd985q80000gn/T, never under the group-0 /tmp evidence packet. Assert both dirs' UID equals this user and GID equals effective staff group 20; record modes, paths and filesystem devices. This execution remains the same user outside the filesystem sandbox, without sudo/root. Set GOCACHE=/Users/justinsearles/Library/Caches/go-build, GOTOOLCHAIN=local, GOPROXY=off, GOSUMDB=off, GOMAXPROCS=2, GOFLAGS=-p=1, ENVTEST_INSTALLED_ONLY=1, ENVTEST_USE_ENV=1 and KUBEBUILDER_ASSETS=/Users/justinsearles/Projects/tide/bin/k8s/1.36.2-darwin-amd64. Ensure no inherited GORACE override, record the native -race/CGO configuration, and do not disable CGO. No Make prerequisite or installed-tool target is needed for these direct unchanged-source Go commands.

Before any full gate, run an owned standalone Go test outside repository source with -count=1 that calls the real testing.T.TempDir, verifies its path is under this GOTMPDIR with GID20, and proves chmod 02770 retains setgid there. Retain the exact control source, full log, actual directly waited exit and selected environment. A simple Python chmod probe is insufficient. If the control or provenance/preservation checks fail, retain evidence and stop before heavy tests; no speculative source edits or automatic retries.

Use one heavy process at a time throughout. Guard every compile/test process, including inventory commands and the control. Reuse the 4 GiB allowance for total new allocated blocks across cache growth, both owned temporary directories and this packet, with a 512 MiB closure reserve. Measure shared devices once rather than double-counting aliases; record baseline allocations, peak growth and actual host free space. Maintain host floor 7,516,192,768 + margin 625,229,824 + closure 134,217,728 bytes. Do not reset the allocation baseline between gates to hide accumulated growth. After processes are terminal, only newly owned reproducible compiler/test temporary files may be retired with a receipt; preserve all logs, evidence and existing cache. For each full gate use a finite 1500-second outer wall bound, allowing 300 seconds compilation/launcher headroom beyond the unchanged 20-minute go-test watchdog. This does not lengthen the package's test deadline. Record any resource stop as incomplete, never PASS.
  </action>
  <verify><automated>Authenticate source/manifest and all protected records, run the guarded real Go testing.TempDir/setgid control once outside the sandbox, and verify its actual exit 0, GID20 paths and complete retained log.</automated></verify>
  <done>Actual Go TempDir behavior, source identity and preservation are proven under the exact environment that will launch both gates, or a specific retained preflight failure prevents test launch.</done>
</task>

<task type="auto">
  <name>Execute both complete race groups serially without narrowing or retries</name>
  <files>/tmp/tide-full-stage-race-20261020-kfn/stage-inventory.log, /tmp/tide-full-stage-race-20261020-kfn/controller-inventory.log, /tmp/tide-full-stage-race-20261020-kfn/stage-race.jsonl, /tmp/tide-full-stage-race-20261020-kfn/stage-race-process.json, /tmp/tide-full-stage-race-20261020-kfn/controller-race.jsonl, /tmp/tide-full-stage-race-20261020-kfn/controller-race-process.json, /tmp/tide-full-stage-race-20261020-kfn/result-summary.json</files>
  <action>
After task 1 passes, capture actual Go top-level test inventories using go test -list . ./internal/stage/... and go test -list '^Test(Stage|Native)' ./internal/controller/... under the same environment and finite guards. Inventory is discovery, not assertion execution. Preserve argv, actual exit and exact output; distinguish Test/Fuzz/Example entries and packages with no tests. Do not silently remove names or equate source-text counting with runtime inventory. If preparation requires the existing ignored demo fixture, inspect and use make demo-fixture only, retaining its invocation and source status; no regeneration or tool installation.

Run exactly once each, sequentially, using the task-1 guard: go test -race -count=1 -v -json -timeout=20m ./internal/stage/... ; then go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^Test(Stage|Native)'. These are independent gates, so an assertion-only failure in the first does not cancel observation of the second after its process group is terminal and capacity/preservation checks pass. If a resource limit, preservation failure or unsafe environment prevents the second gate, report it NOT RUN/INCOMPLETE with the reason. No -short, -skip, narrowed function list, altered assertion or optional-suite substitution. The controller invocation includes every matched StageOutcome and StageTask case; it intentionally does not run the separate TestControllers Ginkgo API group. Keep unchanged per-package 20-minute watchdogs and the 1500-second outer bound. Do not repeat either gate automatically, even if an assertion appears flaky.

Retain complete merged stdout/stderr in new raw streams, exact argv, source commit, guard hash, UTC/monotonic start/end, PIDs/process group, directly observed Popen.wait status, stop reason, selected environment and resource samples. JSON mode contains full Go Output events; preserve non-JSON lines rather than dropping compiler, panic or race diagnostics. Wait for direct processes and inspect owned process-group/known descendant absence; label nonwaitable descendant exits UNKNOWN rather than inventing success. Use actual test events to census each top-level and subtest RUN/PASS/FAIL/SKIP by package/name, with exact skip reasons, missing terminal events, package results and detector findings. Match observed top-level runs to inventories, including explicit Outcome/Task coverage in the controller group. Report skipped optional tests truthfully; do not claim zero skips without evidence or turn dry inventory into executed assertions. Separate a test assertion failure under -race from an actual 'WARNING: DATA RACE' report; retain stacks/details for both. PASS requires actual exit0, no guard stop, terminal package results, no assertion failure or detector report, and no unexplained missing inventory tests. Tests which elect to skip remain disclosed and their behavior remains unqualified.
  </action>
  <verify><automated>Execute both exact guarded uncached race commands once, then parse every raw event into the package/test/subtest/skip/detector census, reconcile runtime names against inventories and check actual process exits, limits and source preservation.</automated></verify>
  <done>Both full groups have authenticated actual outcomes or explicit unrun/incomplete reasons, with no narrowed-only replacement, repeated attempt, hidden skip or omitted failure tail.</done>
</task>

<task type="auto">
  <name>Diagnose observed failures read-only and hand off authenticated evidence</name>
  <files>/tmp/tide-full-stage-race-20261020-kfn/diagnosis.json, /tmp/tide-full-stage-race-20261020-kfn/closure-verification.json, /tmp/tide-full-stage-race-20261020-kfn/handoff.json, .planning/quick/261020-kfn-diagnose-and-requalify-full-stage-and-co/261020-kfn-SUMMARY.md</files>
  <action>
If either group fails, read exact failure output and cited test/source locations before proposing a cause. Retain each failing top-level/subtest name, assertion or detector report, source line, relevant elapsed timing and environment facts. Compare only with authenticated historical evidence: old durable counts are available, while old private raw logs are not currently recovered. Do not assert exact old/new failure identity, baseline reproduction or environment causation without evidence. Read-only source/git archaeology is allowed; further test attempts, overlays, instrumentation, application/test edits or an automatic code fix are outside this plan. Return enough observed evidence to scope the next correction. If neither group fails, state the new scoped PASS and its exact skips without erasing historical failure records or claiming that the entire TEST-02/API/adoption gate has run.

Recheck tracked source/generated files, all nine protected hashes/modes/tool symlinks/mtimes and three unrelated worktree heads, and verify owned processes have ended. Preserve original user dirty files/modes; do not reset/stash/clean unrelated changes or alter any cluster, image, container, kubeconfig, Docker setting or installed tool. Write an exclusively created handoff with SHA-256, byte size and path for every retained input/helper/log/receipt, exact source binding and per-gate dispositions. SUMMARY records both commands, actual exits, counts, skip reasons, detector versus assertion findings, guard outcomes, diagnostic limits and remaining full-goal gates. Leave parent acceptance documents, ROADMAP and STATE untouched. No source commit is expected for an evidence-only task. Leave the exact SUMMARY uncommitted and provide its size/hash so parent can rescue authenticated bytes before manifest-scoped SDK cleanup; do not remove the worktree or edit its immutable manifest.
  </action>
  <verify><automated>Recompute every handoff artifact hash, reconcile the final census with the raw logs and process receipts, verify all pre/post preservation witnesses and exact SUMMARY bytes, and validate SUMMARY frontmatter/structure without changing unrelated files.</automated></verify>
  <done>The parent receives exact current outcomes, bounded read-only diagnosis for any failure and independently verifiable evidence, while source, historical evidence and unrelated state remain preserved.</done>
</task>

</tasks>

<verification>
Parent independently authenticates the private helper/receipts/logs, actual waited exits, source/manifest binding, complete inventories and Outcome/Task inclusion, all test-event and skip totals, detector diagnostics and resource bounds before advancing any durable disposition. New results supersede only the corresponding current race-group qualification; they do not rewrite old failures, establish all normal TEST-02/API protocols or satisfy A01–A19 runtime/browser acceptance.
</verification>

<success_criteria>
- Both exact complete race groups execute uncached under the verified staff-group Go temporary environment, or retain explicit incomplete/not-run reasons.
- Exact test/subtest/skip inventories, assertion failures and race detector reports are reviewable from complete raw logs with actual process exits.
- Any remaining failure has observed read-only diagnostic evidence; application fixes require a separate focused plan.
- All protected user/tool/worktree state and historical evidence remain intact; no cluster changes or extra agents occur.
</success_criteria>

<source_audit>
GOAL: current complete Stage/native controller race requalification — covered by tasks1–3, not a substitute for the broader active TIDE goal.
REQ: QUICK-FULL-STAGE-RACE-REQUALIFICATION is a task-local provenance requirement, not a newly completed adoption criterion — covered by exact commands, test inventories, process/resource receipts and parent review.
RESEARCH: no new research phase, dependency or tool installation; the authenticated prior guard and installed Go TempDir evidence supply the existing pattern.
CONTEXT: continuing authorization, complete group scope including Outcome/Task, finite serial resource bounds, corrected GOTMPDIR/TMPDIR and preservation constraints are implemented explicitly. Different-depth, browser/session/streams/accessibility, representative coding and other unrun protocol/API gates remain separate required work.
</source_audit>

<output>
Create the exact SUMMARY path above and return the private handoff path/hash, precise tested revision, per-gate actual exits/dispositions/counts, any remaining failures and owned-process status. Do not mark the full TIDE goal complete or request another approval for its already authorized continuation.
</output>
