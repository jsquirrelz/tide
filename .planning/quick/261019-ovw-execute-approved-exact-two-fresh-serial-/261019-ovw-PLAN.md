---
phase: quick
plan: 261019-ovw
type: execute
wave: 1
depends_on: []
files_modified:
  - scripts/stage-cpu-comparison/run.py
  - scripts/stage-cpu-comparison/test_runtime.py
  - .planning/quick/261019-ovw-execute-approved-exact-two-fresh-serial-/261019-ovw-PLAN.md
  - .planning/quick/261019-ovw-execute-approved-exact-two-fresh-serial-/261019-ovw-SUMMARY.md
  - docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json
  - docs/design/tide-reimagined/current-acceptance.md
  - docs/design/tide-reimagined/adoption-record.md
  - docs/design/tide-reimagined/development-qualification.md
  - .planning/STATE.md
autonomous: true
requirements: [A02, A07, A09, A10, A16]
requirements_scope: "Approved same-depth diagnostic experiment contribution; no automatic acceptance-ID or full-goal completion"
user_setup: []
must_haves:
  truths:
    - "The exact reviewed package runs once against at most the two approved fresh namespaces, with original observer clocks and business contracts"
    - "The shared retained node remains at3GiB memory without restart and returns to verified2CPU on every terminal path"
    - "Actual native authority, complete role history, finance, Pod overlap and join ordering determine acceptance; pressure improvement alone cannot pass"
    - "Failures, missing evidence and original observer dispositions remain immutable and are published with their actual limits"
  artifacts:
    - path: /tmp/tide-approved-cpu-comparison-20261019/preflight.json
      provides: "Fresh credential-free identity, package, capacity and authorization authentication"
    - path: /tmp/tide-approved-cpu-comparison-20261019/authorization-approved.json
      provides: "Exact user-approved package and shared-node quota binding"
    - path: docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json
      provides: "Durable actual execution, rollback, provenance and acceptance-scope receipt"
  key_links:
    - from: scripts/stage-cpu-comparison/run.py
      to: /tmp/tide-approved-cpu-comparison-20261019/authorization-approved.json
      via: "Exact authorization equality, package hashes and built audit hash"
      pattern: authorization!=expected
    - from: scripts/stage-cpu-comparison/run.py
      to: scripts/stage-cpu-comparison/phase_evidence.py
      via: "Original deadline, bounded producer lifecycle and guarded archive preservation"
      pattern: receive_fd
---

<objective>
Execute the explicitly approved two fresh serial canonical CPU windows and obtain trustworthy local-cluster evidence for the persistent improved-TIDE goal. The user's latest “I approve” authorizes this concrete experiment; no redundant approval checkpoint is required. Preparation integrated at d82f77be is already reviewed and must not be repeated.

The experiment is a same-depth contribution, not full adoption. Full A01–A19, different-depth concurrency/join/root/Project acceptance, accepted browser/session/growing streams, representative coding and all unwaived source/runtime failures remain binding beyond this task.
</objective>

<execution_context>
@/Users/justinsearles/.claude/get-shit-done/workflows/execute-plan.md
@/Users/justinsearles/.claude/get-shit-done/templates/summary.md
</execution_context>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@.planning/quick/261019-7q1-prepare-executable-fresh-canonical-cpu-c/261019-7q1-SUMMARY.md
@docs/design/tide-reimagined/evidence/stage-guarded-runtime-preparation-20261019.json
@scripts/stage-cpu-comparison/run.py
@/tmp/tide-approved-cpu-comparison-20261019/init.json
@/tmp/tide-guarded-runtime-preparation-20261019/qualification-reviewed.json
@/tmp/tide-guarded-runtime-preparation-20261019/authorization-proposal-NOT-APPROVED.json

Node tide-host-backed-20261007-control-plane; UID f0dd12c1-4bfb-4e5a-b1d2-044371ca72fa; container22c589d35a039a6ff26fb71e63da4362a10711b2df3d1834aae1eeffeaacfca4; StartedAt2026-10-12T12:32:37.953619338Z. Approved CPU2→4→2 affects ALL retained node workloads; memory3221225472bytes is unchanged and no restart is authorized. Use explicit retained-cluster kubeconfig, never change the default context/config.

Namespaces are exactly stage-cpu-baseline-7q1-20261019 and stage-cpu-comparison-7q1-20261019; corresponding Projects are repository-a02-cpu-baseline-7q1-20261019 and repository-a02-cpu-comparison-7q1-20261019. Built audit is /tmp/tide-guarded-runtime-preparation-20261019/tide-stage-audit-finance, SHA256e55eb66ff3aa916fa52ef0fd045bc52f6dab8d1d101408eab0d0532e893fbc4d. Use reviewed qualification JSON and exact CLI: python3 scripts/stage-cpu-comparison/run.py execute --authorization /tmp/tide-approved-cpu-comparison-20261019/authorization-approved.json --qualification /tmp/tide-guarded-runtime-preparation-20261019/qualification-reviewed.json --audit /tmp/tide-guarded-runtime-preparation-20261019/tide-stage-audit-finance --root /tmp/tide-approved-cpu-comparison-20261019/execution. The execution root must not exist before this sole invocation.
</context>

<observed_deviation>
The sole original command ended exit1 after317.007s, setup FAIL, zero observer windows and zero admitted Projects. Manager startup rejected the generated pre-digested inference registry; canonical ParseInferenceEndpoints forbids an input digest and computes it internally. Independent rollback verifies2CPU/3221225472bytes, original node/container/StartedAt, no baseline Project. Preserve this original command/root/authorization/result unchanged.

Necessary reversible correction: isolated executor changes only generated operator-registry input to omit its computed digest, proves a new meaningful RED/GREEN and reruns the bounded Python qualification. No business policy, endpoint identity, canonical application/image, credential authority, quota or observer clock changes. Parent integrates exact qualified correction using the original manifest, preserving Task1 SUMMARY rescue and new SUMMARY before cleanup.

After correction, parent may perform one bounded diagnostic continuation using the SAME baseline namespace/resources and still-unused two Project admissions; comparison namespace must remain absent until its original setup. This is not a second original command or a successful original setup. A credential-free, hashed continuation recipe must authenticate original terminal FAIL/zero admissions, retained baseline Deployment UIDs, current namespace identity, exact corrected package/audit and approved same quota/identities. Repair only the generated manager registry field under UID/resourceVersion tests, finish only missing fresh webhook creation, and bound this separate repair/readiness phase to300s. Reuse current experiment-only credentials/PVCs, not old retained workloads. No namespace deletion/recreation, duplicate Project, original-window reset, extra fresh namespace or additional quota scope is permitted. Each observer starts ONCE on its first admission and keeps2400s; existing Experiment/Backend controls still own quiet, comparison and rollback. Preserve initial setup FAIL in overall evidence even if supplemental native audits pass; no acceptance-ID completion or original strict PASS may be inferred. If correction/continuation fails, retain exact failure and reassess instead of repeatedly reapplying or reopening clocks. Authorization for the actual two-window/shared-node action persists; this narrow fixture correction does not require redundant permission.
</observed_deviation>

<tasks>

<task type="auto">
  <name>Task 1: Authenticate current execution inputs in the isolated mandatory executor</name>
  <files>/tmp/tide-approved-cpu-comparison-20261019/preflight.json, /tmp/tide-approved-cpu-comparison-20261019/authorization-approved.json, /tmp/tide-approved-cpu-comparison-20261019/protected-before.json, .planning/quick/261019-ovw-execute-approved-exact-two-fresh-serial-/261019-ovw-SUMMARY.md</files>
  <action>
Executor owns ONLY this short read-only preflight and uncommitted SUMMARY. Authenticate all nine reviewed package hashes and the existing built audit against qualification/public receipt; do not rebuild, run Go tests, redo7q1 qualification, rehash56 OCI blobs or change source. Establish current protected baseline: three unrelated dirty files' exact bytes/modes0600, protected tools/config/settings and three unrelated worktree heads. The compatible functional custom linter SHA cf399063e5ecd0e0b7177037fe2f8a156d960ed2a9522d7e9bd9efd69838a89f is now the baseline; earlier original-byte loss remains disclosed, never called recovered.

Using bounded credential-free read-only commands, freshly verify exact node UID/container/StartedAt, actual2CPU/3GiB, both proposed namespaces absent, explicit kubeconfig identity, all seven current CRI manifest pins present and retained webhooks excluding both namespaces. Reuse prior content-closure receipt; no duplicate layer rehash. Check distinct host, VM overlay and /var/PVC/log free surfaces against reviewed floors/margins and2GiB runtime allowance; never add shared free surfaces. Bind the latest explicit user approval by copying the exact proposal fields with approved=true only, preserving all package/audit/identity/namespaces/window/quota/shared-scope bindings. Do not generate live credentials, setup, apply, admit, change quota or invoke execute. Record actual command exits, current bytes/hash/provenance, any refusal and unknown descendants honestly. Private packet0700 and retained receipts0600. Return preflight receipt and exact uncommitted SUMMARY for parent review; do not commit docs/STATE or spawn agents.
  </action>
  <verify><automated>Parse preflight/authorization JSON; independently compare all package/audit digests and exact authorization fields to run.py expected schema; inspect actual read-only command exits and protected hashes/modes. Verify execution root remains absent and no setup/admission/quota action occurred.</automated></verify>
  <done>Parent receives short fresh authenticated launch evidence and exact approval JSON, or an explicit concrete current refusal; executor has finished before parent execution begins.</done>
</task>

<task type="auto">
  <name>Task 2: Parent executes the exact reviewed experiment once and monitors verified rollback</name>
  <files>/tmp/tide-approved-cpu-comparison-20261019/execution/, /tmp/tide-approved-cpu-comparison-20261019/parent-process-receipt.json, /tmp/tide-approved-cpu-comparison-20261019/rollback-verification.json</files>
  <action>
Parent ONLY after executor finishes authenticates its receipt, then invokes the exact reviewed execute CLI once with approved JSON, reviewed qualification, built audit and absent fresh execution root. Retain process handle, bounded stdout/stderr and direct final exit outside guarded execution root; poll confirmed-live handle and communicate at intervals≤60s. Do not race mutations or write inside guarded root. Read-only scoped diagnostics may inspect actual manager logs/native status/Pods/pressure if useful; do not expose Secret/credential payloads.

Allow the reviewed backend to own preflight, fresh TLS/Secret/resources, setup300s, original baseline2400s, canonical quiet60s, approved4CPU comparison2400s and rollback60s. Exactly one admission per approved namespace; no rerun/reapply/reset/extension/retry second admission. Preserve all roles, finance, worker/check clocks, pools, image pins, business budgets and128capture/per-window plus2GiB total evidence bounds. Baseline FAIL remains FAIL even if valid terminal disposition permits comparison; unsafe/incomplete capture, identity, capacity or unresolved quiet aborts before4CPU. A missing/stopped/partial artifact is never acceptance. On failure or interrupt retain original disposition and exact evidence, wait actual parent process and verify2CPU/3GiB, same UID/container/StartedAt. If rollback failed, record exact state and perform only the already approved identity-fenced restoration to2CPU; do not restart or mutate old workloads. Necessary reversible fixes remain authorized, but any original window result stays immutable and no extra fresh namespace/admission is authorized by this plan. Surface any material scope change concretely.
  </action>
  <verify><automated>Inspect the same process handle to actual terminal exit; parse backend terminal/window/quiet/process receipts and reconstruct retained archive hashes/member evidence without modifying guarded root. Independently query exact node/container CPU2/memory3221225472/StartedAt and record actual rollback result; authenticate original deadlines, admission counts and actual window dispositions.</automated></verify>
  <done>The sole approved attempt is terminal with actual results and independent verified rollback, or exact rollback failure is recorded and approved restoration pursued. Original failures and missing evidence remain explicit.</done>
</task>

<task type="auto">
  <name>Task 3: Parent publishes actual evidence and closes exact owned workflow</name>
  <files>docs/design/tide-reimagined/evidence/stage-approved-cpu-comparison-20261019.json, docs/design/tide-reimagined/current-acceptance.md, docs/design/tide-reimagined/adoption-record.md, docs/design/tide-reimagined/development-qualification.md, .planning/quick/261019-ovw-execute-approved-exact-two-fresh-serial-/261019-ovw-SUMMARY.md, .planning/STATE.md</files>
  <action>
Review actual native authority, all original planner/executor/task-check/outcome histories, usage acknowledgements/obligations/exact costs/tokens, Pod overlap/join prerequisite bindings, API-cut provenance and CPU-pressure comparison. Report each audit domain separately and use strict full audit verdict; synthetic passing preparation and improved pressure do not prove runtime acceptance. Browser/session/growing-stream and different-depth/coding scope require their own evidence; do not imply this backend supplies them or waive old failures. Inspect actual manager logs/status before proposing a runtime fix.

Rescue exact uncommitted executor SUMMARY and needed owned artifacts before original-four-field/original-base SDK cleanup-wave; inspect nested integration/removal/pending results and only remove the owned worktree/branch/registration. Preserve three unrelated heads, protected baseline and original dirty bytes/modes. No broad cleanup or manual merge before SDK. Publish credential-free dated evidence JSON, three existing docs and final SUMMARY with source/package/audit hashes, authorization, actual command exits/counts/deadlines, capacity/refusal details, all captured phases/partial evidence, rollback and independent preservation/cleanup proof. STATE changes ONLY Lastactivity and one Quick Tasks Completed row; no progress/status/ROADMAP rewrite. Run actual SDK PLAN/SUMMARY schema/structure/summary checks, JSON parse and git diff --check; inspect booleans, not only tool exit0. Make normal scoped commit with hooks and restore original dirty modes0600 afterward. Keep full_goal_complete=false and requirements_completed=[] unless independently proven against original full requirements; this experiment alone cannot do so. Continue from observed performance evidence within authorization rather than declaring the persistent goal done.
  </action>
  <verify><automated>Installed gsd-sdk frontmatter.validate/verify.plan-structure/verify.summary results are inspected; public JSON parses, referenced current evidence hashes and actual exits match; git diff --check and normal scoped commit/hooks succeed. Verify protected files/modes and three unrelated heads, exact owned SDK cleanup, terminal rollback state and unwaived full-goal scope.</automated></verify>
  <done>Durable reviewable actual runtime evidence and exact ownership cleanup are committed with honest outcome, limits and next action; full adoption remains subject to independent outstanding requirements.</done>
</task>

</tasks>

<source_audit>
GOAL: trustworthy local-cluster performance evidence advances the persistent complete-TIDE objective; Tasks1–3 cover this approved contribution without redefining full completion. REQ:A02/A07/A09/A10/A16 contribute through native/role/finance/temporal/runtime evidence, with no automatic completed IDs. RESEARCH: no new research or dependencies; reviewed7q1 package and prior image-content closure are reused, with fresh identity/capacity/pin-presence/webhook preflight in Task1. CONTEXT: explicit approval for exact two fresh serial≤2400s windows, shared-node2→4→2CPU/unchanged3GiB/no restart maps to Tasks1–2; original clocks/contracts/guards/no retry/verified rollback map to Task2; immutable failures, protected state, exact isolated cleanup and durable restricted delivery map to Task3. Independent browser/different-depth/coding and unwaived source gates remain original full-goal work, not excluded or promoted.
</source_audit>

<threat_model>
Runtime authorization crosses the host/shared-node boundary; exact package/audit/UID/container/memory/StartedAt checks mitigate spoofing/tampering and quota scope escape. Guarded capture crosses guest-native-to-host storage; original deadlines, member/path/hash checks and finite receiving/free-space guards mitigate tampering/resource exhaustion. Credentials cross fresh setup only; private0700/0600 packet, bounded credential-free receipts and no Secret payload output mitigate disclosure. Actual process exits, immutable original window results and independently verified rollback mitigate false success/repudiation. No package installation or dependency change occurs.
</threat_model>

<verification>
Sequential ownership is executor preflight → parent sole runtime → parent evidence/cleanup/commit. No test/build/requalification cycle precedes execution. Fresh preflight refusal or genuine runtime FAIL is a valid recorded outcome, never permission to reset clocks, repeat admission or claim adoption. Scoped pressure evidence cannot substitute for native accepted history and finance or remaining full-goal requirements.
</verification>

<success_criteria>
The approved exact experiment has a truthful actual outcome, safely preserved bounded evidence and independently verified shared-node rollback. Public evidence, summary and state activity accurately reflect runtime results, preservation and remaining full scope; unrelated work/configuration remains intact.
</success_criteria>

<output>
Executor returns uncommitted SUMMARY plus private preflight/authentication receipt only. Parent owns all live execution and six-path final evidence delivery, normal scoped commit and exact original-manifest SDK cleanup.
</output>
