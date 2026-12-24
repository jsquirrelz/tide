---
phase: quick
plan: 261019-uix
type: execute
wave: 1
depends_on: []
files_modified:
  - internal/controller/stage_admission_timing.go
  - internal/controller/stage_admission_timing_test.go
  - internal/controller/stage_dispatch.go
  - internal/controller/stage_task_dispatch.go
  - internal/controller/stage_task_check_dispatch.go
  - internal/controller/stage_outcome_dispatch.go
  - internal/controller/stage_task_executor_admission_measurement_test.go
  - internal/stage/admission_timing.go
  - internal/stage/admission_timing_test.go
  - internal/stage/admission_session.go
  - internal/stage/native_observation.go
  - scripts/stage-cpu-comparison/isolated.py
  - scripts/stage-cpu-comparison/test_isolated.py
  - test/qualification/stagecpu/nativeaudit/audit.go
  - test/qualification/stagecpu/nativeaudit/source_binding_test.go
  - cmd/tide-stage-audit/main.go
  - cmd/tide-stage-audit/main_test.go
  - docs/design/tide-reimagined/evidence/stage-isolated-admission-20261020.json
  - docs/design/tide-reimagined/current-acceptance.md
  - docs/design/tide-reimagined/adoption-record.md
  - docs/design/tide-reimagined/development-qualification.md
  - .planning/quick/261019-uix-instrument-admission-latency-and-qualify/261019-uix-SUMMARY.md
  - .planning/STATE.md
autonomous: true
requirements: [A02, A07, A09, A10, A16]
requirements_scope: "Admission/performance diagnostic contribution; original full acceptance requirements remain binding"
user_setup: []
must_haves:
  truths:
    - "The finite fixture runs alone in a dedicated local cluster after competing Docker resources are stopped reversibly"
    - "Actual timings distinguish admission acquisition/session, native validation, preparation/reservation, Job creation/binding and activation across planner/executor/check/outcome roles"
    - "Instrumentation preserves existing results, errors, cancellation, authority fences, leases, costs and clocks, and emits no credential material"
    - "Canonical native authority, complete role history/finance, real Pod overlap and join ordering determine acceptance independently of lower latency"
    - "Prior failures remain immutable; failed new runs are retained and only a tested correction can justify a distinct finite validation run"
  artifacts:
    - path: /tmp/tide-isolated-admission-20261020/resource-inventory-before.json
      provides: "Original container IDs, states, quota and mounts for reversible resource isolation"
    - path: internal/controller/stage_admission_timing.go
      provides: "Default-inert safe production timing wiring for Stage admission roles"
    - path: docs/design/tide-reimagined/evidence/stage-isolated-admission-20261020.json
      provides: "Dated source/image/runtime provenance, actual diagnostics and strict acceptance disposition"
  key_links:
    - from: internal/controller/stage_task_dispatch.go
      to: internal/stage/admission_session.go
      via: "Context-scoped timing across the original renewable Project Lease without changed authority"
      pattern: lease.Run
    - from: internal/stage/native_observation.go
      to: internal/controller/stage_admission_timing.go
      via: "Opt-in observation of existing native checks; no proof reuse or validation bypass"
      pattern: ObserveNativeRead
    - from: scripts/stage-cpu-comparison/isolated.py
      to: scripts/stage-cpu-comparison/run.py
      via: "Explicit isolated target and reuse of bounded canonical capture/audit controls"
      pattern: KubernetesBackend
---

<objective>
Measure and qualify TIDE admission/activation in a dedicated local cluster, then use a fresh matched CPU comparison only if actual evidence warrants it. The user selected this approach and explicitly authorized: “Proceed. Stop any resources in Docker/kind you deem necessary.” Necessary reversible stops and local setup require no additional approval checkpoint.

The persistent full improved-TIDE objective remains unchanged: complete A01–A19, independent different-depth concurrency, accepted join/root/Project and complete native/history/finance, accepted browser/session/growing streams/accessibility, representative coding and all unwaived source/race/normal gates. This plan advances the diagnostic slice and does not redefine completion.
</objective>

<execution_context>
@/Users/justinsearles/.claude/get-shit-done/workflows/execute-plan.md
@/Users/justinsearles/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@docs/design/tide-reimagined/current-acceptance.md
@docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json
@internal/controller/stage_dispatch.go
@internal/controller/stage_task_dispatch.go
@internal/controller/stage_task_check_dispatch.go
@internal/controller/stage_outcome_dispatch.go
@internal/controller/stage_task_executor_admission_measurement_test.go
@internal/stage/admission_session.go
@internal/stage/native_observation.go
@scripts/stage-cpu-comparison/run.py
@scripts/stage-cpu-comparison/phase_evidence.py
@Makefile
@/tmp/tide-isolated-admission-20261020/init.json
@/tmp/tide-isolated-admission-20261020/authorization.json
@/tmp/tide-isolated-admission-20261020/resource-inventory-before.json
@/tmp/tide-isolated-admission-20261020/protected-before.json

Discovery is local-pattern only: no dependency or external research is needed. Existing dispatch functions acquire a Project Lease and compose preparation, reservation, repeated native/input checks, Job binder Ensure and starter Start under lease.Run. ObserveNativeRead supplies bounded authoritative proofs; the existing executor measurement test is test-only stack/client instrumentation. Do not mistake either for deployed callback timings.

Original diagnostic remains FAIL: same-depth independent executor Pods ran sequentially; all authority/history/finance/temporal requirements are unqualified and the4CPU comparison never ran. UID-joined post-window observations show claim→Pod creation231–233s versus Pod creation→worker15–18s. One sample attributes0.728core to older managers versus0.059core to the baseline namespace; memory was near3GiB. These clues do not establish sole causation.

Private packet is /tmp/tide-isolated-admission-20261020 (0700; receipts0600). DockerVM has12CPU and8218746880bytes RAM; initial host free≈24.6GB. Three retained Kind nodes run, the candidate builder is paused, minikube already stopped. Preserve every retained container/volume/image/mount and prior evidence. Initial dedicated node budget is4CPU/6GiB. Use an explicit private kubeconfig; default kubeconfig/context and Docker Desktop settings remain unchanged. Parent chooses and records unique cluster/namespace identities from quick ID uix before mutation.
</context>

<observed_provenance_requirement>
The existing native auditor hardcodes the original application revision and manager image in ExpectedSourceBinding. An instrumented manager has a different truthful source/image identity. Parent Task3 may add narrowly tested build-time application/image binding plus an inert print-binding CLI mode, preserving the default original binding and all seven canonical authority-file hashes. Before building the bound reader, verify those seven files remain exact; bind its binary hash, committed instrumentation source and actual deployed manager digest in the isolated authorization. Wrong source/image/file bindings must remain strict temporal negatives. No runtime-supplied acceptance override or audit-domain relaxation is permitted. This necessary reader/adapter provenance wiring is owned by parent after Task2, before the manager/reader source freeze and live run.
</observed_provenance_requirement>

<tasks>

<task type="auto">
  <name>Task 1: Parent preserves current evidence and isolates available Docker capacity</name>
  <files>/tmp/tide-isolated-admission-20261020/latest-retained-state.json, /tmp/tide-isolated-admission-20261020/image-closure.json, /tmp/tide-isolated-admission-20261020/resource-isolation.json, /tmp/tide-isolated-admission-20261020/owned-worktree-manifest.json</files>
  <action>
Parent owns every live Docker/Kind/Kubernetes command. Confirm prior owned observers/processes are terminal before stopping their source node. Retain a bounded latest filtered API/native/role/financial state and selected manager diagnostics from the retained baseline; label this late evidence separately and never promote its original window. Inventory required locally resident digest-pinned Kind/node/support/manager build inputs and export necessary authenticated OCI content BEFORE stopping the container that supplies it. Preserve exact IDs/mounts/images and finite host/guest free-space floors, export/build/artifact allowances and direct command exits. Do not initiate a default pull, tool install, broad image import, prune or sweep. If a selected image closure is unavailable, resolve only that concrete missing input with a recorded bounded action.

Using the inventory IDs, stop competing retained Kind nodes and the builder as needed, handling its paused state with the smallest supported stop sequence. Do not delete containers/clusters, volumes, images or mounts; do not change restart policies merely for convenience. Verify retained IDs/mounts still exist, selected containers are actually stopped, minikube remains stopped and capacity supports one4CPU/6GiB node with measured DockerVM headroom. Record original state and exact restart recipe; leave competitors stopped while the isolated experiment runs. Do not restart them automatically into contention. A necessary scoped adjustment must preserve and report its original state.

After PLAN is committed, create the executor's isolated worktree at the ACTUAL current creation HEAD and record the original four-field SDK manifest with expected_base equal to that HEAD. Parent stops related source reads/edits/tests while the mandatory executor owns Task2. No optional agents or additional init/planner/checker cycles. Preserve the nine protected paths and three unrelated worktree heads from protected-before.json, including the three pre-existing dirty Markdown byte hashes/modes0600. The earlier custom-linter loss remains disclosed; current compatible baseline is not the recovered original.
  </action>
  <verify><automated>Parse retained-state/image/isolation receipts and inspect actual command exits; independently compare Docker IDs/mounts and stopped states, host and guest capacity, protected hashes/modes and unrelated heads. Verify private kubeconfig use and no deletion/prune/settings/default-context action. Authenticate the original worktree manifest against actual creation HEAD.</automated></verify>
  <done>Prior evidence and required OCI inputs are safely retained, competing resources are stopped reversibly, capacity is measured and the exact isolated executor ownership is recorded.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2: Mandatory isolated executor adds safe timing at the existing admission boundaries</name>
  <files>internal/controller/stage_admission_timing.go, internal/controller/stage_admission_timing_test.go, internal/controller/stage_dispatch.go, internal/controller/stage_task_dispatch.go, internal/controller/stage_task_check_dispatch.go, internal/controller/stage_outcome_dispatch.go, internal/controller/stage_task_executor_admission_measurement_test.go, internal/stage/admission_timing.go, internal/stage/admission_timing_test.go, internal/stage/admission_session.go, internal/stage/native_observation.go, .planning/quick/261019-uix-instrument-admission-latency-and-qualify/261019-uix-SUMMARY.md</files>
  <behavior>
    - Default-disabled observation emits no new timing records and leaves callback invocation count/order, returned values and original error identity unchanged.
    - Explicitly enabled observation identifies role/operation and monotonic elapsed seconds on success, error and cancellation, including busy acquisition, initial refresh and renewal/release failure.
    - Nested native checks remain independently authoritative; timing neither caches proof nor crosses mutation boundaries, extends deadlines or swallows cancellation/panic/errors.
    - Emitted fields use safe object/attempt/Job identifiers and bounded operation/status values; injected token/error/argument/environment/Secret sentinels never appear.
  </behavior>
  <action>
Executor owns source/tests in its worktree ONLY, with no Docker/Kind runtime, parent docs/STATE commit or optional agents. Introduce a small context-scoped timing observer in internal/stage and controller structured-log wiring, using the existing logr verbosity mechanism if it can be explicitly enabled on the manager without a chart contract change. Default behavior is inert. An explicit manager option is permitted only if existing verbosity cannot supply a safe opt-in; record and test that choice, adding only its exact necessary wiring to owned files. Avoid global mutable sinks and per-object metric labels. Use time.Now/time.Since monotonic intervals; emit one completion status for each attempted operation and no raw error strings. Maintain lowercase-initial messages and preserve every existing load-bearing log string exactly.

Instrument actual planner, Task executor, Task check and Stage outcome composition: total dispatch; ancestry/current reads; Project Lease acquisition/session; repository/input/native verification; preparation; reservation and claim; Job construction/create/bind; activation. Wrap existing Check/Build/Create callbacks once at their actual invocation boundaries so repeated validation cost is visible without duplicated calls. In admission_session distinguish initial read/refresh, callback work, renewal and bounded release; in native_observation measure original independent observation and final revalidation without changing proof semantics. Propagate original callback contexts/results/errors unchanged. Choose bounded stable operation names and safe correlation fields sufficient to join a role/attempt to eventual API Job/Pod timestamps. Overlapping inclusive durations must be labelled non-additive, never subtracted as exact server CPU time. No semantic performance optimization precedes measurement.

Add meaningful RED-first success/error/cancellation/privacy/default-inert tests and extend existing relevant admission measurement controls rather than fork their fixtures. Prove tests execute (named counts, not zero-match success); use mutation or the actual pre-change failure to establish regression sensitivity. Inspect Makefile/tool versions first. Run required make lint-fix and make test with installed-only absolute tool overrides that prevent any tool replacement/download; inspect target prerequisites and current tool digests before invocation. If normal checks fail, retain their actual errors and pursue concrete owned causes without waiving prior race/normal failures. Run focused native/lease/controller/API and affected race checks appropriate to changed paths, serially with bounded resources. Retain exact source/compiler/test environment and actual direct exits; do not install/overwrite tools, dependencies or generated files. Normal scoped source commits/hooks only. Return authenticated handoff and exact uncommitted SUMMARY for rescue; parent alone integrates through SDK.
  </action>
  <verify><automated>Run new timing tests and existing affected admission/native/lease controls with explicit nonzero test counts, retain meaningful RED and final GREEN logs, then installed-only make lint-fix/make test and affected API/race gates. Verify disabled/enabled return/error/call parity, secret-sentinel exclusion, source diff scope and original protected tool hashes.</automated></verify>
  <done>Actual deployed boundaries have opt-in safe timing with tested result/cancellation/privacy parity; exact source and honest check outcomes are handed off without runtime changes or unrelated edits.</done>
</task>

<task type="auto">
  <name>Task 3: Parent qualifies the instrumented isolated fixture and publishes actual findings</name>
  <files>scripts/stage-cpu-comparison/isolated.py, scripts/stage-cpu-comparison/test_isolated.py, /tmp/tide-isolated-admission-20261020/, docs/design/tide-reimagined/evidence/stage-isolated-admission-20261020.json, docs/design/tide-reimagined/current-acceptance.md, docs/design/tide-reimagined/adoption-record.md, docs/design/tide-reimagined/development-qualification.md, .planning/quick/261019-uix-instrument-admission-latency-and-qualify/261019-uix-SUMMARY.md, .planning/STATE.md</files>
  <action>
After executor terminal, parent authenticates its handoff/source/test receipts and rescues exact SUMMARY before original-four-field/original-base SDK integration/cleanup. Inspect nested ok/integration/removal/pending fields, verify only owned path/branch/registration are removed and protected files/unrelated heads remain. No manual merge preceding SDK. Build one instrumented manager from the verified integrated source using authenticated existing compiler/base/support inputs and finite build allowance; retain exact binary/config/manifest/layer/source hashes and actual build exit. Authenticate image presence, deployed digest and new ready manager Pod before interpreting telemetry. Do not rebuild unaffected support images or overwrite installed host tools.

Create the dedicated quick-ID cluster with locally resident pinned node image and explicit private kubeconfig. Apply4CPU/6GiB limits before fixture workload and verify actual Docker/cgroup quota/memory as well as node UID/container/StartedAt; Kubernetes-advertised capacity alone is insufficient. Deploy only the unchanged finite fixture and required support resources. If needed, implement a tested explicit-target isolated adaptor in the two listed Python files, reusing the current bounded collector/CAS/auditor. Require actual target identity/quota/namespace/source-image bindings, distinct immutable output roots, negative wrong-target/duplicate-admission/rollback controls and source qualification before live use; never silently retarget a retained-cluster authorization. Keep the original setup300s, once-only admission and2400s observer clocks, pool/role limits, prices/reservations/usage contracts, token minima, archive/capture limits and storage floors. Enable timing explicitly on this manager only. Preserve at least the full four-planner/three-executor/three-check/four-outcome fixture assertions and actual UID-joined overlap/dependent-join ordering; its independent Tasks remain same-depth and do not qualify different-depth work.

Monitor a confirmed-live process handle to actual terminal exit, retaining safe timing logs, raw API histories, exact native CAS and pressure data within existing budgets. Observe actual logs/status/failure before any fix. Necessary focused source/runtime/harness corrections within this scope are authorized: reproduce and test each correction, retain every failed original run/result, then use a distinct explicitly recorded finite fixture run to validate tested corrected inputs. Never readmit an existing Project, reopen/reset its observer, extend clock/token/cost bounds or manufacture missing histories. After three failures of a hypothesis change approach. Do not stop at the first setup failure when a concrete authorized correction remains possible.

Evaluate which measured intervals consume time and how lease/native/API/resource behavior relates to them; report inclusive/concurrent timings honestly. Require canonical authority/history/accounting audit, complete obligations/acknowledgements/exact cents/tokens, real Pod overlap, join/root/Project acceptance and terminal disposition independently of speed. A fresh matched2CPU versus4CPU comparison is conditional: conduct it only if timing/pressure leaves resource sensitivity useful, after verified stopped/settled prior owned work, with identical instrumented source/support/fixture,6GiB memory and original finite clocks/contracts; define exact identities/rollback before mutation. Report separate run verdicts and confounds. Never substitute a failed original baseline or a late audit as a matched accepted sample. No redundant user approval for this authorized local work is required.

Publish credential-free dated evidence with exact source/image/package/audit hashes, stopped-resource IDs/mount preservation/restart recipes, concrete capacity/allowances, clocks/admission counts, direct exits, all failure/correction history, timings/audit/role/finance/temporal verdicts and limitations. Update the three existing acceptance docs coherently, final SUMMARY, and STATE Lastactivity plus one quick row ONLY. Preserve original failures and explicitly full_goal_complete=false/requirements_completed=[] unless full original requirements are independently proven; this diagnostic alone cannot do that. Run installed SDK PLAN/SUMMARY schema/structure/verify.summary checks and inspect actual booleans; JSON parse, receipt hash checks and git diff --check. Normal scoped commits/hooks, restoring original three dirty modes0600 after root hooks and authenticating bytes/tools/unrelated heads. Continue the persistent goal from observed evidence without silently waiving remaining browser/different-depth/coding/race/normal gates.
  </action>
  <verify><automated>Inspect actual owned build/runtime waits and image/Pod identity receipts, reconstruct retained CAS/member hashes and replay the unchanged canonical audit, recompute role/timing/pressure/finance/overlap joins from raw evidence. Verify finite original deadlines/admission counts, isolation/quota state, preserved stopped IDs/mounts/protected hashes and exact SDK cleanup. Installed SDK delivery checks, JSON parsing, reference hashes, git diff --check and normal scoped hooks must report their actual results.</automated></verify>
  <done>Instrumented isolated runtime has a truthful terminal outcome with measured admission boundaries and canonical acceptance disposition; tested corrections and any justified matched comparison have distinct immutable evidence. Reviewable source/evidence/docs are committed and protected state is verified, with remaining full objective explicit.</done>
</task>

</tasks>

<source_audit>
GOAL: trustworthy local-cluster performance and continued improved-TIDE completion map to all three tasks; this scoped plan does not replace the persistent full goal. REQ:A02/A07/A09/A10/A16 receive native/role/finance/temporal/diagnostic contributions in Tasks2–3; no completed acceptance IDs are implied. RESEARCH: existing lease/native/logging/collector architecture and current source evidence supply sufficient local discovery; no external dependency/research cycle. CONTEXT: the user's dedicated-cluster/instrumentation decision and explicit Docker/Kind stop authority map to Task1 and Task3; no new approval gate. Preservation, local image export before source stop,4CPU/6GiB/private kubeconfig and finite capacity map to Tasks1/3; safe default-inert timing and unchanged fences/contracts map to Task2; canonical outcomes, conditional matched CPU comparison and immutable failed runs map to Task3. Independent different-depth, browser/session/growing streams/coding and unwaived normal/race gates remain binding full-goal work, not excluded or promoted.
</source_audit>

<threat_model>
Host-to-Docker/Kind boundary: exact inventory IDs, preserved mounts/volumes, stop-only actions and explicit private kubeconfig mitigate wrong-target destruction and configuration drift. Source-to-image-to-runtime boundary: authenticated source/compiler/OCI closure, deployed digest/new Pod verification and exact target binding mitigate provenance substitution. Diagnostic callback/log boundary: context-local opt-in sink, bounded operation/status vocabulary, safe IDs and privacy/error/cancellation parity tests mitigate disclosure and changed authority. Native-to-host evidence boundary: unchanged finite receiver/deadline/capacity/hash/path guards mitigate tampering and exhaustion. Immutable original results, direct wait receipts, independent canonical replay and preserved failure history mitigate false success. No Secret payload, raw token, raw args/environment, dependency installation or broad cleanup is authorized by convenience.
</threat_model>

<verification>
Ownership is sequential: parent preservation/resource isolation → isolated mandatory executor source/tests → parent authenticated SDK integration/build/isolated runtime/evidence. No competing source/runtime owners or optional agents. Performance claims require actual deployed timing and canonical accepted evidence; isolated resource relief alone cannot pass acceptance. Distinct validation runs are allowed only after an observed, tested correction, with previous failure immutable and all original caps/clocks intact.
</verification>

<success_criteria>
Competing retained resources are safely stopped and preserved; the dedicated fixture produces trustworthy deployed admission/activation timings and an independently verified canonical outcome. Concrete failures are diagnosed and tested corrections validated within finite separate runs. Durable reviewable evidence, source/tests and restricted state activity are committed with exact ownership/protection checks and an honest remaining full-goal scope.
</success_criteria>

<output>
Write 261019-uix-SUMMARY.md with actual source commits, direct checks, runtime outcomes, preservation/SDK cleanup, measured bottlenecks and next action. Parent owns final evidence/docs/STATE and all live runtime; executor returns only its authenticated source/test handoff and exact uncommitted SUMMARY for rescue.
</output>
