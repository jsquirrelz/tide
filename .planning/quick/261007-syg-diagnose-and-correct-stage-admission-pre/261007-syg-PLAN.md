---
phase: quick
plan: 261007-syg
type: execute
wave: 1
depends_on: []
requirements: [A02, A07, A09, A10]
files_modified:
  - internal/controller/stage_outcome_preparation.go
  - internal/controller/stage_outcome_preparation_test.go
  - internal/controller/stage_outcome_dispatch.go
  - internal/controller/stage_outcome_dispatch_test.go
  - internal/controller/stage_outcome_dispatch_observation_test.go
  - internal/controller/stage_outcome_reconcile.go
  - internal/controller/stage_outcome_completion_activation_test.go
  - internal/stage/native_observation.go
  - internal/stage/native_observation_test.go
  - internal/stage/native_observation_filesystem_test.go
  - internal/stage/admission_lease.go
  - internal/stage/admission_lease_test.go
  - docs/design/tide-reimagined/evidence/stage-admission-preparation-source-20261008.json
  - docs/design/tide-reimagined/adoption-record.md
  - docs/design/tide-reimagined/current-acceptance.md
autonomous: true
must_haves:
  truths:
    - A focused reproducible read/lease/activation case explains the selected source correction before implementation
    - Preparation avoids demonstrably redundant work while each authority and mutation boundary still performs its required current uncached validation
    - Original eligible suspended outcome activation makes bounded progress without another Job, reservation, clock or immutable input
    - Late, changed, conflicting or unavailable authority remains held and original conservative Unknown/settlement recovery is preserved
    - Required affected source gates pass on exact final source; source performance evidence is not a claim of live A02 acceptance
  artifacts:
    - path: internal/controller/stage_outcome_dispatch_observation_test.go
      provides: Discriminating repeated-observation/read-count and mutation-boundary regressions tied to measured admission work
    - path: internal/controller/stage_outcome_completion_activation_test.go
      provides: Original suspended-identity activation progress and pre/post cutoff authority regressions
    - path: docs/design/tide-reimagined/evidence/stage-admission-preparation-source-20261008.json
      provides: Parent-owned diagnosis, red/green/provenance/gate evidence and explicit runtime qualification limits
  key_links:
    - from: Retained runtime chronology and later outcome profile
      to: Focused counted-read/lease-scope reproduction
      via: Exact bounded fixture inputs and measured actual preparation/activation call paths without claiming earlier executor causality
    - from: Focused preparation/activation correction
      to: Native observations, leases, current authorities and original pinned worker/loop clocks
      via: Discriminating positive and mutation/error/expiry negatives at every changed boundary
    - from: Final changed Go source and fresh source-gate receipt
      to: Following canonical manager build and fresh unchanged A02 delivery
      via: Exact committed source and unchanged fixture/policy/cap/window handoff, with no live-speedup claim in this source task
---

<objective>
Diagnose and correct Stage admission preparation latency and suspended root activation under unchanged authority fences. Prove the cause with a focused read-count/lease-scope benchmark or API regression, implement the supported correction, and run fresh affected Go source gates. Preserve current uncached authority, original execution identity/input/window/caps and conservative Unknown recovery. Canonical rebuilding and a fresh unchanged bounded A02 run are the next delivery; the full Stage/Workbench adoption goal remains active.
</objective>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@docs/design/tide-reimagined/adoption-goal.md
@docs/design/tide-reimagined/acceptance-verification.md
@docs/design/tide-reimagined/checkpoint-and-next-deliveries.md
@docs/design/tide-reimagined/current-acceptance.md
@docs/design/tide-reimagined/evidence/stage-host-backed-candidate-runtime-20261007.json
@internal/controller/stage_outcome_preparation.go
@internal/controller/stage_outcome_dispatch.go
@internal/controller/stage_outcome_reconcile.go
@internal/controller/stage_outcome_dispatch_observation_test.go
@internal/controller/stage_outcome_completion_activation_test.go
@internal/controller/stage_outcome_activation_expiry.go
@internal/stage/native_observation.go
@internal/stage/admission_lease.go
@internal/stage/outcome_subject.go
@internal/stage/stage_acceptance.go
@Makefile

Parent source HEAD 890cc0615c45bcf99b01f0d7c6f24b8cf8a717dd, branch refactor/stage-concurrency-qualification. Three unrelated tracked edits (.planning/.continue-here.md, .planning/debug/chaos-release-writer.md, .planning/debug/verifier-cap-race.md), all other worktrees and private artifacts must remain exact. Executor receives a new isolated worktree after parent commits this plan and owns Tasks 1–2; parent waits, then owns Task 3. Packet /tmp/tide-stage-admission-20261008 has empty worktree-manifest.json. Agent skill query is empty; no new delegation or planning system.

The deployed c1415df8 canonical manager was reused only after current 473 relevant inputs/28 packages matched fd024333 provenance. Its nine prior gates pass, including controller API 458/458. New source edits invalidate affected provenance and require fresh gates, including make lint-fix and make test. No runtime mutation is part of this source task. Generated files use established generators only; preserve exact load-bearing log strings and scaffold markers. Adopted Stage contracts supersede historical mandatory hierarchy vocabulary.

Latest original unchanged A02 remains retained in /tmp/tide-host-candidate-20261007. Project repository-a02-candidate-qdh-20261007 UID 719364fe-44d6-48c6-9f95-18a074b35120, namespace stage-candidate-qdh-20261007. Three Tasks and three non-root Stages accepted. Independent actual executor intervals 23:47:25–23:48:06 and 23:48:19–23:49:01 UTC have a 13-second gap: overlap FAIL. They share the deepest leaf, so different-depth concurrency remains unproven. Materialization is two seconds apart, preparation/reservation/Job creation approximately 51 seconds apart, checkout approximately one second each, Job→subagent startup 20–23 seconds. Join execution first requested 23:58:19 only after prerequisites and containing branch acceptance, as independently scanned across 853 snapshots. Early dependent Stage planning is a separate assertion; do not conflate it with premature join execution or change topology.

Root outcome requested 2026-10-08 00:06:15 UTC; reserved 00:07:40; dispatch marker 00:08:09; original suspended Job created 00:08:48. Pinned worker 480 seconds plus Job grace 60 seconds and original loop deadline 00:18:15 make the full-worker admission cutoff 00:09:15. No worker Pod activated. The first observed duration hold is after cutoff; activation expires at 00:13:09, original suspended identity later recovers as Running and settles Unknown at 00:14:28. Final 24 fixture cents/280 tokens/one Unknown comprise 14 completed-role cents plus 10 conservative Unknown cents; all current roles settle and final derived reservations/pending/active role work are zero. Preserve original inputs/clocks/receipts and conservative recovery; no-worker Unknown is not acceptance.

Read exact diagnostic files selectively: /tmp/tide-host-candidate-20261007/executor-overlap-diagnostic-private.json, root-window-diagnostic-private.json, root-activation-chronology-private.json, stage-acceptance-transition-diagnostics-final-private.json, relevant runtime-snapshots/*.json, runtime-jobs-private.json, runtime-pods-private.json, runtime-executions-private.json, manager-cpu-profile-top.txt, manager-cpu-profile-cumulative.txt, manager-goroutine-profile-private.txt and the fenced exported native-snapshot-parent-terminal-independent-v2/repo.git. The 20-second CPU profile (9.50 seconds sampled CPU) was collected later during outcome preparation, not during the earlier executors. Cumulative StageReconciler approximately 56.5%, ObserveNativeRead 53.7%, AdmissionLease.Run 53.1%, ReadOutcomeSubject 42.5%, reconcileStagePlannerRecovery 40.8%, VerifyAcceptedStage 39.8%, dispatch/prepare outcome 39.2%, REST Get 19.8% are hypotheses about later work, not causal proof of the executor gap. Five transient StageAcceptanceUnverified transitions and lease conflicts remain retained.

Unchanged runtime contract: node 2 CPU/3GiB; independent executor sleep 12 seconds; planner concurrency 1, executor 2, overall 3; per-dispatch reserve 10; Stage window 12 minutes; Project budget 200 fixture cents; verification budget 20; observer bound 2400 seconds. Do not change any of these or reduce/reset pinned worker timeouts to obtain success. internal/stage/native_observation.go already bounds observation-local reuse with fresh object/reference rereads; nested ObserveNativeRead deliberately starts independent authority observations. No cross-observation cache, stale authoritative API substitution or blind deletion of these boundaries.

Qualified node/namespace/PVCs/archives/cache remain preserved. Explicit kubeconfig /tmp/tide-host-kind-20261007/kubeconfig (0600), context kind-tide-host-backed-20261007; node tide-host-backed-20261007-control-plane, active loop1 must not be detached. Receiving ext4 free 8,937,828,352 bytes, VM 639,041,536, host approximately 21GB at parent observation; original host floor 7GiB/import margin 625,229,824 unchanged. No Docker restart/prune/settings edit, retained-cluster/default-context mutation or paid calls. Unanswered disk-increase question is not approval. 67 browser records prove presentation of the failed deployed run; full accepted-fixture/browser reliability remain unqualified. Old 94 specs/non-condition statuses and 39 accepted conditions are exact; old manager/dashboard UIDs/images/restarts 4/2 retained; seed retries 261→276 and strict zero-restart FAIL remain. Parent browser/port-forwards/reader are retired.
</context>

<source_audit>
| Source | Item | Task coverage | Status/limits |
| --- | --- | --- | --- |
| GOAL | Satisfactory adopted Stage/Workbench operation on a local cluster | Tasks 1–3 advance the demonstrated runtime blocker | COVERED for this source delivery; full A01–A19/representative coding remain open |
| REQ | A02 positive overlap and complete nested acceptance under original policy/windows | Tasks 1–2 reproduce/correct preparation and activation; Task 3 hands off runtime qualification | COVERED source prerequisite; no claim that benchmark/tests establish live overlap or acceptance |
| REQ | A07 original attempt/window/caps and conservative recovery | Task 2 positive/late/expiry/Unknown negatives | COVERED |
| REQ | A09/A10 authority, budgets/leases and exactly-once job/reservation/charge/artifact invariants | Tasks 1–2 fresh-boundary/mutation/recovery regressions and affected protocols | COVERED |
| RESEARCH/OBSERVATION | Retained root chronology, 13s executor gap, later-only CPU profile, lease conflicts and transient acceptance | Task 1 distinguishes observations and produces a discriminating reproduction | COVERED; no causal claim from late profile alone |
| CONTEXT | No cross-observation authority caching, changed caps/clocks/topology, runtime mutation, paid calls or shared resource changes | Tasks 1–3 explicit boundaries and preservation | COVERED |
| CONTEXT | Isolated executor ownership, original watchdogs, fresh source gates, exact handoff and parent evidence | Tasks 1–3 | COVERED |

No separate quick CONTEXT.md/RESEARCH.md or new phase assignment exists. The parent task, accepted adoption procedures and latest retained runtime receipt are authoritative. Broader runtime/browser/coding requirements are not omitted or redefined; this source task prepares their next verification delivery.
</source_audit>

<tasks>

<task type="auto" tdd="true">
  <name>Task 1: Explain and reproduce repeated preparation/lease work and stalled eligible activation</name>
  <files>internal/controller/stage_outcome_preparation_test.go, internal/controller/stage_outcome_dispatch_observation_test.go, internal/controller/stage_outcome_dispatch_test.go, internal/controller/stage_outcome_completion_activation_test.go, internal/stage/native_observation_test.go, internal/stage/native_observation_filesystem_test.go, internal/stage/admission_lease_test.go; private diagnosis/read-count/benchmark/red-result artifacts in /tmp/tide-stage-admission-20261008</files>
  <behavior>
    - A bounded retained-shape preparation/recovery fixture counts actual API/native object/reference reads and lease-held work by authority phase, exposing the demonstrated repeated work rather than asserting a guessed elapsed-time speedup.
    - An eligible original suspended root Job with unchanged UID/input/intent/reservation can progress to activation before the original full-worker cutoff, with exactly one original Job and no duplicated charge/reservation.
    - An after-cutoff attempt stays held; lost/conflicting lease, changed API/native authority, unavailable reads, active/appearing worker Pods and original activation expiry retain their conservative behavior.
    - Fresh object/reference/API changes between independently required observations or mutation boundaries remain detectable even when a preceding read succeeded.
  </behavior>
  <action>
Executor first record actual agent_id/worktree_path/branch/expected_base/source HEAD and unique private artifact/test process ownership in worktree-manifest.json. Inspect worktree status, applicable guidance, scripts and actual Go/make/envtest versions before commands. Read the retained terminal chronology/logs/status before implementation source hypotheses; derive a small read-only selected snapshot/authority case from exact immutable export copies, never writing the retained repo or deployed objects. Separate later root preparation evidence from earlier executor timing and join execution from Stage planning.

Trace stageOutcomePreparationInput/prepareStageOutcomeWithLease, prepareAndDispatchStageOutcome/dispatchStageOutcomeWithLease/verifyStageOutcomeDispatchInput, reconcileStagePlannerRecovery, suspended Job bind/start/recovery and the relevant ObserveNativeRead/ReadOutcomeSubject/VerifyAcceptedStage/AdmissionLease.Run boundaries. Confirm actual function names and paths. Produce a private phase/call-count table naming each repeated proof, its authority lifetime, current API/native reads, write boundary and lease-held span. Explain which repetition is redundant and which fresh read is obligatory. Replay counted readers and real filesystem-backed native observations using existing fixture helpers; benchmark the same bounded hierarchy/reference cardinality before/after using deterministic read counts plus allocation/time measurements. Treat wall time as supporting evidence only; avoid fragile timing-only assertions or simulated sleeps that merely reproduce the fixture gap.

Extend existing tests rather than fork parallel harnesses. Add a focused failing correctness/read-work regression and an original suspended-activation progress case using existing injectable clocks/readers; preserve old implementation RED output and actual executed counts. Model the original 480+60-second admission requirement and 720-second original loop without real eight-minute sleeps. Include mutation and unavailable/conflicting authority negatives at the precise proposed optimization boundary. Do not manufacture a red test by deleting a safety check or changing original policy/caps. Before production edits, retain a concrete diagnosis linking reproduction to actual call paths and selected correction. If the measured cause does not support a safe correction, report that precise evidence gap instead of blindly adding caching or relaxing authority; reassess after three failed hypotheses.
  </action>
  <verify>
    <automated>Run only the newly named focused regression cases in ./internal/controller and ./internal/stage with the inspected existing envtest setup/watchdogs; retain complete RED exits/counts. Run the new bounded preparation benchmark with -run '^$' -bench the exact new name -benchmem -count=3 on baseline source, recording cardinality/read counters/lease phases and toolchain. Inspect diagnosis and negative-case inventory before implementation.</automated>
  </verify>
  <done>The measured cause and discriminating RED/API/lease/suspended-activation regressions explain a specific safe source correction; profile scope, original clocks and required authority boundaries are explicit, with no deployed mutation.</done>
</task>

<task type="auto" tdd="true">
  <name>Task 2: Correct demonstrated admission work and original suspended activation, then run fresh source gates</name>
  <files>internal/controller/stage_outcome_preparation.go, internal/controller/stage_outcome_dispatch.go, internal/controller/stage_outcome_reconcile.go and Task 1 tests; internal/stage/native_observation.go and internal/stage/admission_lease.go with existing tests only where the Task 1 diagnosis proves their change necessary</files>
  <behavior>
    - The selected redundant preparation/recovery proof or lease-held work is reduced on the same counted fixture without reusing authority across independently required observations.
    - Eligible original suspended activation progresses through exact input/spec/token/credential/PVC/lease/capacity/current-authority checks before the original cutoff; stale/late/ambiguous authority never activates.
    - Identity replacement, reference/object mutation, changed policy/ancestry/acceptance/base, billing recovery and lost lease prevent writes or require a fresh bounded observation.
    - Original expired/no-worker attempted dispatch remains conservatively Unknown; recovery, repeated reconcile and interruption never create another Job, charge, refund, reservation or accepted artifact.
  </behavior>
  <action>
Implement only the Task 1 evidence-supported correction in the declared admission/recovery paths. Prefer removing demonstrated duplicate immutable work within one explicitly read-only observation, or avoiding a proven unnecessary recovery path, with all required fresh object/reference/API checks preserved. If moving read-only preparation outside a Project lease is supported by the reproduction, re-fetch and revalidate all current authority after lease acquisition and again at each mutation boundary; do not carry pre-lease proofs as current permission. Do not generalize an observation-local cache into a cross-observation cache, change global cache/lease limits, substitute cached API values or bypass mutation-boundary validation. Keep bounded native object/reference/byte limits, filesystem uncached final rereads, sibling integration-base pinning, error/fallback behavior and lease fencing intact. Changes to native_observation/admission_lease are conditional on measured need, not mandatory refactoring.

Correct the original suspended identity's preparation/bind/activation progress only where the reproduced path shows avoidable delay or misrouting. Preserve exact original input/worker timeout/Job grace/loop start/deadline/dispatch marker/activation expiry. No renewed window or shorter timeout can be used to admit a formerly late attempt. Preserve startup/disabled-runtime recovery, original no-worker Unknown accounting, all durable receipts and attempt identity, and fail-closed behavior for appearing Pods, UID replacement, changed native/API authority or lost leases. Keep log wording/scaffold markers unchanged. If the necessary production fix lies outside the declared paths, report its concrete mechanism and required path to parent before widening source ownership; no unrelated UI/topology/fixture/default admission changes.

Rerun the focused positives/negatives and the same benchmark, recording actual read-work reduction and any cost moved outside the lease. Include targeted race checks for touched shared observation/lease/concurrent admission behavior and existing interruption/expiry/current-authority regressions. A benchmark improvement is a source-level claim only, not live executor overlap or root acceptance. Inspect generator/lint output and preserve unrelated edits; after Go changes run make lint-fix and make test. Run fresh make test-controller-outcome-protocol, make test-controller-outcome-completion, make test-controller-stage-protocol and make test-controller-api because outcome admission/recovery/current acceptance are affected. Run make test-stage-protocol, make test-controller-task-protocol and make test-financial-protocol if observation/lease/common authority or reservation accounting paths change; record exact coverage/reason if unchanged tiers retain provenance. Inspect existing commands first and keep original test watchdogs. Every new changed authority path requires its applicable fresh gate, not a prior c1415df8 PASS.

Run heavy source/API tiers sequentially with owned envtest assets/processes; do not use retained Kind workloads for fault tests. Capture full make exit, plain Go failures, actual Ginkgo executed counts/skips/timeouts, source hash before/after, process/session IDs and final terminal state. A green Ginkgo summary alone or zero selected tests is not PASS. Do not expand a timeout or silently repeat flaky checks; preserve failure and investigate. Regenerate only through existing make manifests/generate if markers/types are unexpectedly affected and obtain scoped ownership before such API widening. Commit source/tests atomically under normal hooks with no docs/STATE/private artifacts; return exact commit/files and handoff agent_id/worktree_path/branch/expected_base, private evidence hashes, complete gates/diagnosis/benchmark results, terminal handles and any still-confirmed live handles. No canonical image build/import/deployment or fresh runtime run occurs here.
  </action>
  <verify>
    <automated>Focused new and existing mutation/expiry/activation/recovery cases GREEN with executed counts; identical bounded baseline/candidate benchmark and targeted race results; terminal make lint-fix, make test, make test-controller-outcome-protocol, make test-controller-outcome-completion, make test-controller-stage-protocol and make test-controller-api results; conditional shared-boundary tiers above with explicit coverage disposition; inspect exact final source hashes, plain Go failures and all owned-process terminal states.</automated>
  </verify>
  <done>Evidence-supported preparation/activation correction passes discriminating safety regressions and fresh affected gates on exact source, with measured source work reduction, original identity/clocks/Unknown rules intact and complete executor handoff. Runtime speedup/acceptance remains unqualified.</done>
</task>

<task type="auto">
  <name>Task 3: Review source safety, retain evidence and hand off canonical unchanged-fixture qualification</name>
  <files>docs/design/tide-reimagined/evidence/stage-admission-preparation-source-20261008.json, docs/design/tide-reimagined/adoption-record.md, docs/design/tide-reimagined/current-acceptance.md, .planning/quick/261007-syg-diagnose-and-correct-stage-admission-pre/261007-syg-SUMMARY.md, .planning/STATE.md</files>
  <action>
Parent exclusively owns Task 3 after executor returns. Independently inspect diff, measured diagnosis/red-green/benchmark/race/full gate records and exact source provenance, and review every changed native/API/lease/mutation boundary against the negative inventory. Verify no hidden cap/window/default/runtime/fixture/log/authority weakening. Resolve any required failing gate before source qualification; historical/unrelated assertions are claims until their coverage/regressing input is inspected. Confirm complete handoff handles through authoritative live/terminal state before cleanup/merge, and integrate source only after review using the workflow's normal scoped commits.

Retain a bounded public diagnosis/source receipt with exact baseline/candidate commits, changed inputs, reproduction cardinalities/read counts/lease phases, red/green exits and actual counts, benchmark/race results, affected gate commands/exits/counts/source hashes and safety invariants. Explain that the profile concerns later outcome preparation and does not prove earlier executor-gap causality. Preserve the failed root's original Job/no-Pod/window/Unknown evidence and distinguish join dispatch from earlier planning. Recompare parent-owned native/configuration preservation evidence and unrelated dirty bytes/worktrees as appropriate for this source-only task; do not mutate candidate or old cluster state. Known seed retries and strict restart FAIL remain explicit, never reset or deleted.

Append source qualification history, update the current matrix without changing A02 FAIL or claiming runtime speedup, and finish SUMMARY/STATE through parent-owned normal scoped docs commits. Cleanup may discover only this executor's returned manifest; preserve private records and avoid staging raw configuration. Record next concrete delivery: canonical changed-manager build from exact clean committed source under original build/storage bounds, authenticated guarded import into the existing qualified host-backed node, then a fresh unchanged 2400-second nested A02 fixture with original 12-second executor behavior/12-minute Stage windows/200¢ Project/20¢ verification caps and policies. Require actual overlap, full prerequisite/join/Stages/root/Project acceptance, every-role exact settlement without Unknown/pending/reservations/duplicates and real deployed browser correlation before asserting runtime improvement. Different-depth concurrency, full A01–A19 and representative real coding remain required beyond this source slice.
  </action>
  <verify>
    <automated>Validate public evidence JSON and inspect each authoritative gate exit/count/source hash and benchmark safety negative; inspect git diff --check and scoped source/docs status, exact three unrelated dirty-file bytes and returned manifest/handle states before normal integration and manifest-scoped cleanup.</automated>
  </verify>
  <done>Reviewed source evidence proves only the corrected/gated source behavior, failed runtime and preservation limits remain intact, and exact canonical-build/fresh-unchanged-A02 handoff is recorded while the full adoption goal stays active.</done>
</task>

</tasks>

<success_criteria>
Measured retained-shape reproduction explains a focused admission/activation correction; discriminating red/green/current-authority/lease/expiry/recovery negatives and fresh affected source gates pass. Preparation work decreases without stale proof reuse or relaxed mutation fences, and eligible original suspended activation progresses within its unchanged window while late/no-worker recovery remains conservative. Parent reviews and retains exact source evidence and preserves unrelated/runtime state. No live speedup, overlap/root acceptance, complete A02/browser or full adoption completion is claimed before the following canonical changed-manager build and unchanged bounded runtime verification.
</success_criteria>
