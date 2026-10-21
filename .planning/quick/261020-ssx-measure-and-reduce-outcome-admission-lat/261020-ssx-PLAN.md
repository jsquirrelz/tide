---
phase: quick-261020-ssx
plan: "01"
type: execute
wave: 1
depends_on: []
files_modified:
  - internal/controller/stage_outcome_preparation.go
  - internal/controller/stage_outcome_admission_profile_test.go
  - internal/stage/admission_timing.go
  - internal/stage/admission_timing_test.go
  - internal/stage/native_observation.go
  - internal/stage/native_observation_test.go
  - internal/stage/outcome_input_artifact.go
  - internal/stage/task_acceptance_artifact.go
  - internal/stage/task_acceptance.go
  - .planning/quick/261020-ssx-measure-and-reduce-outcome-admission-lat/261020-ssx-SUMMARY.md
autonomous: true
requirements:
  - QUICK-OUTCOME-ADMISSION-SOURCE-FIX
must_haves:
  truths:
    - Outcome admission has measured real-clock costs relative to the original RequestedAt, distinct from fixture restoration, compilation and whole-test duration.
    - An evidence-backed production optimization reduces the expensive admission work while preserving every current API, Git object, reference catalog, lease and financial fence.
    - The original acceptance regression and meaningful adversarial mutation checks pass without changing its fixture, deadlines, assertions or worker and Job grace budgets.
    - Required normal and complete Stage/controller race gates have explicit source-bound outcomes; incomplete coverage never becomes a passing gate.
  artifacts:
    - path: internal/controller/stage_outcome_admission_profile_test.go
      provides: Reproducible real-clock admission measurement using existing native outcome fixtures
    - path: internal/stage/native_observation_test.go
      provides: Mutation, boundary and bounded-read regression coverage for the optimized native validation
    - path: .planning/quick/261020-ssx-measure-and-reduce-outcome-admission-lat/261020-ssx-SUMMARY.md
      provides: Exact source changes, before/after evidence, complete gate dispositions and authenticated private handoff
  key_links:
    - from: internal/controller/stage_outcome_preparation.go
      to: internal/stage/native_observation.go
      via: Independently fenced current preparation input, with no proof crossing a mutation boundary
    - from: /tmp/tide-outcome-admission-20261020-ssx/handoff.json
      to: .planning/quick/261020-ssx-measure-and-reduce-outcome-admission-lat/261020-ssx-SUMMARY.md
      via: Exact tested source, complete logs, measurements, process exits and preserved-state witnesses
---

<objective>
Measure and fix the expensive source path that causes original outcome admission to reject work because the retained verification window cannot contain the original worker and Job grace. Deliver a production optimization and source qualification, rather than another environment-only diagnostic. The user explicitly authorized this initiative and stopping necessary Docker/Kind resources; no further permission is needed.

The original loop remains120 seconds, worker30 seconds and Job grace60 seconds. Do not increase deadlines/caps, freeze real time, move RequestedAt later, change admission semantics, omit tests or substitute a narrower green run for full qualification.
</objective>

<execution_context>
@/Users/justinsearles/.claude/get-shit-done/workflows/execute-plan.md
@/Users/justinsearles/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@CLAUDE.md
@AGENTS.md
@.planning/STATE.md
@Makefile
@docs/design/tide-reimagined/evidence/linux-stage-race-reference-20261020.json
@docs/design/tide-reimagined/evidence/outcome-admission-profile-20261020.json
@docs/design/tide-reimagined/evidence/full-stage-race-20261020.json
@internal/controller/stage_outcome_preparation.go
@internal/controller/stage_outcome_dispatch.go
@internal/controller/stage_admission_timing.go
@internal/controller/stage_acceptance_test.go
@internal/stage/admission_timing.go
@internal/stage/native_observation.go
@internal/stage/native_observation_test.go
@internal/stage/outcome_intent.go

Planning HEAD5634c90d. Parent commits this PLAN, creates one isolated executor worktree and supplies immutable {agent_id,worktree_path,branch,expected_base}. Verify exact base and source inputs. Parent exclusively waits while the mandatory executor is active and owns integration, durable qualification docs and STATE. No optional agents. Executor makes scoped source/test commits with normal hooks; leave the exact final SUMMARY uncommitted for parent rescue before manifest-scoped SDK cleanup. Do not fast-forward the owned branch to later parent-only plan edits or alter the manifest.

Observed Linux/ext4 reference at8288821f: TestStageAcceptanceObservationDoesNotAcquireWriterLease FAIL31.09s with “verification loop remaining duration cannot contain original worker and Job grace”; actual inside-Go and Docker exits1, no detector report, real TempDir/setgid control PASS. Full Linux groups NOT RUN. Both full Darwin groups hit their unchanged20m package watchdogs; controller had16 top-level timing failures and substantial unstarted coverage. The isolated Darwin CPU/trace capture passed42.27s and showed cumulative costs in verifyStageOutcomeDispatchInput, ReadOutcomeCheckInputArtifact, ReadTaskAcceptance, nativeObservationReferences and nativeObservation.check, but no RequestedAt boundary. Whole-test time is not post-request admission and overlapping profiles are not additive critical-path time.

Existing instrumentation: WithAdmissionTiming/MeasureAdmission/BeginAdmission and debug logger opt-in; operations already include prepare, reserve/claim/job/activation, native-observation and native-revalidation. Public ObserveNativeRead intentionally unwraps prior buffered views and starts a fresh independent authority boundary. Private recursive observeNativeRead may share a bounded synchronous read. Current implementation freshly checks all observed object bytes and uncached references, including forwarding-storer defenses. Limits8192 references/16384 objects/64MiB total/16MiB per object and safe fallback remain binding. OutcomeIntentWriter.Check callbacks and post-write checks protect different mutations; never elide or share their proofs across those mutations.

Preserve all nine protected paths and three unrelated heads recorded in /tmp/tide-isolated-admission-20261020/protected-before.json. Preserve the original three dirty planning files byte-for-byte and mode0600; normal commit hooks may restore0644, so rehash then restore0600. Preserve default kubeconfig, Docker Desktop settings, installed tool bytes/symlinks/mtimes and all unrelated edits. Never global stash/clean/reset/prune. Installed host Go1.26.3 and envtest1.36.2 are verified leads. Go1.26 testing.T.TempDir uses GOTMPDIR, so both GOTMPDIR and TMPDIR must be dedicated user501:group20 directories; changing TMPDIR alone is insufficient. Use owned temp directories outside the sandbox for meaningful setgid tests, and never weaken those assertions.

Prefer warm host tools/cache for measurement and source work. Retained Linux compiler caches are available in /tmp/tide-linux-race-20261020-m9s/node.ext4, UUID3bc7a939-d6c4-4b31-9de4-3d961d1ba9e0; prior owned builders are stopped and loop detached. Reusing that data requires exact identity/UUID checks and a new explicitly owned idempotent bootstrap with the current source worktree read-only, pinned cached Go image dce756ae, UID501/GID20/caps0/no-new-privs,2CPU/3GiB, networknone and actual setsid --wait/internal-exit receipts. Do not reformat, overwrite historical helpers or restart the old candidate builder whose host launcher is missing. No pulls, tool installs or new runtime infrastructure. Current accepted node5b90a7ef retains StartedAt2026-10-20T03:13:45.986818695Z,4CPU/6GiB and accepted v1a fixture. Preserve it unless measured resources require a reversible stop, recording/restoring its actual prior state.

One heavy command at a time. Reuse an authenticated prior direct guard, recording new own helpers/receipts without overwriting history. Cumulative NEW allocated storage budget4GiB with512MiB closure reserve, counting backing-file growth plus all new evidence once; count retained file growth against its baseline rather than reclaiming or resetting it. Host free floor8,275,640,320 bytes; each distinct guest writable surface floor1,250,459,648 bytes; VM MemAvailable floor768MiB when Docker is involved. Same-device free values and cache/backing allocations are not additive. Record command/source/environment, actual waited process exit, full terminal output, allocation/free/memory samples and closure. A stopped Docker client alone does not prove the inside-Go process ended. Guard breach stops only owned work and records INCOMPLETE.
</context>

<tasks>

<task type="auto">
  <name>Measure the original admission interval and identify the expensive fresh validation</name>
  <files>internal/controller/stage_outcome_admission_profile_test.go, internal/controller/stage_outcome_preparation.go, internal/stage/admission_timing.go, internal/stage/admission_timing_test.go, /tmp/tide-outcome-admission-20261020-ssx/baseline.json</files>
  <read_first>internal/controller/stage_outcome_preparation_test.go, internal/controller/stage_outcome_completion_evidence_test.go, internal/stage/outcome_intent.go, internal/budget/stage_verification_loop.go</read_first>
  <action>
Create a private0700 packet/files0600, verify source/protected-state/tool prerequisites and inspect existing authenticated guard/control recipes. First read the actual retained Linux assertion and the original fixture helper chain. Use existing timing hooks with an isolated test-local observer or logger to measure one faithful native outcome fixture, preserving the original acceptance test bytes. Add only necessary opt-in instrumentation to capture the existing RequestedAt instant and phase boundaries under real time, with unchanged work count, return values/errors and clock choice. Do not publish payloads, credentials, free-form names or private evidence in logs. Record nested event boundaries rather than summing inclusive durations; explicitly distinguish fixture restore, pre-request work, intent persistence, loop append, repeated native validation, financial admission, Job bind and activation. Measurement must survive failure long enough to retain completed phases. If new operation labels are needed, add bounded allowlist entries and tests for opt-out/error/panic semantics using established timing-test patterns.

Capture a source-bound before-fix run with -race -count=1 and the original20m watchdog, using the same compiler/platform/limits/filesystem intended for the comparable after-fix measurement. Existing warmed host compilation is preferred; retain any actual pass or failure honestly. Collect a targeted CPU profile only if phase timing leaves a concrete expensive phase unresolved; no environment-rebuild detour or repeated cold profiling. Use measured call counts and relevant object/reference counts to select one source optimization in the listed preparation/native artifact readers. Write the hypothesis, actual RequestedAt-relative intervals and planned authority-preservation argument into baseline.json before implementation. A full-test elapsed time or cumulative CPU sample alone cannot select the change.
  </action>
  <verify><automated>Run the new faithful profile case with go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^TestStageOutcomeAdmissionProfile$'; run changed timing tests with go test -count=1 ./internal/stage/... -run '^Test.*AdmissionTiming'; mechanically verify actual exit/full terminal events and phase/request boundaries in baseline.json.</automated></verify>
  <done>The actual expensive admission phase and its position relative to original RequestedAt are recorded with a specific safe source-change hypothesis, without a fixture, budget or time workaround.</done>
</task>

<task type="auto" tdd="true">
  <name>Reduce measured validation work while retaining independent mutation fences</name>
  <files>internal/controller/stage_outcome_preparation.go, internal/stage/native_observation.go, internal/stage/native_observation_test.go, internal/stage/outcome_input_artifact.go, internal/stage/task_acceptance_artifact.go, internal/stage/task_acceptance.go</files>
  <read_first>internal/stage/outcome_input_test.go, internal/stage/task_acceptance_test.go, internal/stage/outcome_intent_test.go, internal/controller/stage_outcome_preparation_test.go</read_first>
  <behavior>
    - The measured valid native outcome produces the same authenticated input and reaches original admission without extending its window.
    - Object deletion and same-hash byte tampering, reference addition/removal/movement and API identity/resourceVersion changes during validation reject the result.
    - A mutation between independent observations or writer callbacks cannot inherit an earlier proof, including when a forwarding wrapper conceals the observation interface.
    - Cancellation and reference/object/byte limits retain existing fail-closed or safe unbuffered behavior, with no unbounded retained state.
  </behavior>
  <action>
Implement the measured source optimization, concentrating on repeated bulk/ref/object validation inside one synchronous read rather than eliminating fresh checks. Before editing production code, add a meaningful regression for the observed redundant work or resulting admission defect and a mutation case that would expose an unsafe version of the proposed change; observe the intended red behavior where applicable. Reuse existing adversarial tests instead of duplicating implementation-shaped assertions. Preserve independent current API checks, current filesystem object bytes/hash authentication, full reference catalog checks and every lease/financial/writer fence. If batching, scoped sharing or bounded inventory reuse is supported by measurements, keep it entirely inside a single synchronous read-only observation and invalidate it on return, errors and panic; public ObserveNativeRead must still begin an independent proof even for wrapped views. Preserve original bounds/fallback and forwarding-storer defenses. Do not turn fs metadata, an old API resourceVersion, cached Git objects or a prior success into authority for new mutation. Do not change exact existing log strings, chart/config contracts, generated files or any original regression assertions. Only modify the candidate reader files actually justified by measurement; leave unused candidates untouched. If the safe fix requires a materially different source path, retain the measurement and return its exact required scope for parent plan amendment rather than making an unreviewed broad rewrite.

Reviewed measured scope amendment: baseline.json records26.8seconds dispatch,14 independent verify-input calls taking19.016 inclusive seconds, and targeted validateTaskAcceptance cost5.58 cumulative CPU-seconds. Root inspected validateTaskAcceptance and the faithful profile helper. Add task_acceptance.go to the candidate scope to avoid repeating the fully validated immutable Task receipt proof within one nativeObservation. Any memo must be keyed by the complete canonical receipt and inventory/path validation context, bounded by the existing shared observation limits, return independently owned TaskInput data and cease on observation closure. Preserve context cancellation and recursive inventory obligations on hits. All current membership, API identity/resourceVersion, approval, branch and policy checks still execute, as do uncached Git object/catalog final fences and independent observation/writer-callback boundaries. Tests must cover receipt mutation, returned-input mutation, independent/wrapped boundaries and fresh API mutation so reuse cannot hide a changed proof. Preserve baseline and profile artifacts; do not claim their overlapping CPU totals as wall savings. Parent-only PLAN revision does not change the immutable executor baseaac63a88e8417c62d115664f827026e073d7f146.

Run focused adversarial checks, then the unchanged TestStageAcceptanceObservationDoesNotAcquireWriterLease and the faithful profile case with identical race/compiler/platform/limits. Preserve both original failures and any new failures; no retry-to-green. Compare completed RequestedAt-relative phases and operation counts, disclose instrumentation overhead and require an actual reduction in the selected cost plus unchanged authority behavior. An isolated green original test without this comparison is insufficient. Commit scoped source/test changes with normal hooks. If a safe optimization is not established, do not label an instrumentation-only commit as the source fix or declare the initiative complete.
  </action>
  <verify><automated>Run go test -race -count=1 -v -json -timeout=20m ./internal/stage/... -run '^TestNativeObservation'; run go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^(TestStageAcceptanceObservationDoesNotAcquireWriterLease|TestStageOutcomeAdmissionProfile)$'; include existing relevant preparation/intent mutation cases selected from inspected names, retain exact selectors/exits, and compare baseline/post-fix phase evidence.</automated></verify>
  <done>A focused production change has measured benefit, the unchanged original regression passes, and mutation/boundary/bounds checks demonstrate preservation of fresh authority; otherwise the exact remaining source blocker is retained without a success claim.</done>
</task>

<task type="auto">
  <name>Qualify the final source and hand off exact outcomes</name>
  <files>/tmp/tide-outcome-admission-20261020-ssx/final-gates.json, /tmp/tide-outcome-admission-20261020-ssx/closure-verification.json, /tmp/tide-outcome-admission-20261020-ssx/handoff.json, .planning/quick/261020-ssx-measure-and-reduce-outcome-admission-lat/261020-ssx-SUMMARY.md</files>
  <action>
After the focused fix is verified, inspect the actual Makefile and tool paths, then run required lint-fix and make test serially with original selectors/watchdogs. Protect the installed custom linter: use make -o /Users/justinsearles/Projects/tide/bin -o /Users/justinsearles/Projects/tide/bin/controller-gen -o /Users/justinsearles/Projects/tide/bin/setup-envtest -o /Users/justinsearles/Projects/tide/bin/golangci-lint, with LOCALBIN,CONTROLLER_GEN,ENVTEST,GOLANGCI_LINT explicitly pointing to these original tools and ENVTEST_K8S_VERSION=1.36.2. Verify actual tool bytes/links before and after; never trigger replacement installs. Use dedicated user/group-correct GOTMPDIR and TMPDIR and established module/build cache. Inspect all lint fixes and generated changes, retain only authorized changes and commit them before final race qualification. Required Make targets must execute, not be replaced by handpicked tests.

Capture runtime test inventories and included/ignored files, then run both exact complete groups once each, serially: go test -race -count=1 -v -json -timeout=20m ./internal/stage/... and go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^Test(Stage|Native)'. Keep original20m package watchdog/finite1500s outer bound. No -short, skip/narrow replacement, altered clock/cap or automatic retry. Use the validated warm environment; Linux reuse, if necessary, obeys the retained filesystem/identity/resource restrictions above and records platform differences rather than claiming sole CPU/filesystem causality. Assertion-only first-group failure permits the second after process closure/capacity checks; unsafe resources stop with explicit NOT RUN. Parse raw package/top-level/subtest pass/fail/skip, detector reports, exact skip reasons, unstarted inventory names and missing terminal events, including all Outcome/Task and TestNative matches. Complete gate PASS requires actual waited exit0, full package terminal results, no assertion or detector failures, no guard stop and no unexplained inventory omission. Keep original normal and incomplete Darwin/Linux receipts immutable. Any source edit after a gate invalidates that gate for the final source and requires the affected check again; otherwise do not broaden or repeat passing checks.

Close only owned processes and any new workers/loop association, retaining old caches/backing files/evidence. Recheck all protected hashes/modes/tool identities, original three600 files and three unrelated heads. Record exact source commits, source-input proof, measured before/after intervals/counts, full raw log hashes, direct exits, capacity peaks, guards, skips and closure in handoff.json. SUMMARY describes the actual production optimization and limitations, all gate dispositions, and broader open acceptance scope. Leave parent docs, STATE, ROADMAP and runtime images untouched. Leave SUMMARY uncommitted and provide exact bytes/SHA256 for parent rescue; never remove the worktree or change its immutable base/manifest. Parent owns integration and durable evidence reconciliation.
  </action>
  <verify><automated>Execute protected-tool make lint-fix and make test, both exact full race commands and mechanical inventory/terminal-event census; authenticate handoff hashes, source/protected-state/closure witnesses and validate SUMMARY frontmatter/structure with installed gsd-sdk.</automated></verify>
  <done>Parent receives reviewable source commits plus exact before/after and final-gate evidence, or truthful retained failure/incomplete dispositions with no waived authority or acceptance claim.</done>
</task>

</tasks>

<verification>
Parent independently checks the production diff against the measured hypothesis, uncached RequestedAt-relative evidence, unchanged original regression, adversarial mutations and exact complete gate receipts. Parent rescues exact SUMMARY before SDK manifest-scoped integration. Source qualification does not close A01–A19, different-depth concurrency, browser/session/growing streams/accessibility or representative coding; no runtime rebuild is necessary before source qualification.
</verification>

<source_audit>
GOAL: User-approved admission measurement and source optimization — tasks1–3 COVERED. REQ: QUICK-OUTCOME-ADMISSION-SOURCE-FIX — tasks1–3 COVERED; no unrelated phase requirements claimed. RESEARCH: retained Linux assertion, unresolved RequestedAt boundary and cumulative native-reader costs — task1 COVERED, task2 tests the hypothesis. CONTEXT: real original deadlines, all fresh authority fences, state preservation, mandatory serial workflow and complete source gates — tasks1–3 COVERED. Broader product acceptance remains outside this focused source-fix plan, with no waiver or completion claim.
</source_audit>

<success_criteria>
- Real original RequestedAt-relative measurements identify and demonstrate reduced source work under comparable conditions.
- A production optimization preserves fresh API/Git/catalog/lease/financial authority, cancellation, limits and independent mutation boundaries.
- The unchanged original acceptance regression and meaningful mutation regressions pass without time/budget/fixture weakening.
- Required lint-fix, normal tests and both full race groups have authenticated final-source outcomes; only complete passing evidence advances a gate.
- Exact source commits, uncommitted SUMMARY and private handoff survive integration; protected state and unrelated work remain intact.
</success_criteria>

<output>
Create .planning/quick/261020-ssx-measure-and-reduce-outcome-admission-lat/261020-ssx-SUMMARY.md, leave it uncommitted and report its exact SHA256/byte count with source commits and handoff path to the parent.
</output>
