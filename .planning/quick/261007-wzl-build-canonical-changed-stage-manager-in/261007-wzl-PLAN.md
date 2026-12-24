---
phase: quick
plan: 261007-wzl
type: execute
wave: 1
depends_on: []
requirements: [A02, A07, A09, A10]
files_modified:
  - docs/design/tide-reimagined/evidence/stage-preparation-candidate-runtime-20261008.json
  - docs/design/tide-reimagined/evidence/stage-preparation-candidate-browser-20261008.mjs
  - docs/design/tide-reimagined/development-qualification.md
  - docs/design/tide-reimagined/adoption-record.md
  - docs/design/tide-reimagined/current-acceptance.md
autonomous: true
must_haves:
  truths:
    - Both manager and dashboard build canonically from the exact changed committed controller source, because dashboard workflow and inspector import controller
    - Support/CLI/auditor reuse requires authenticated exact dependency/input equivalence; changed production closures are freshly built without overlays
    - Authenticated current image identities import directly into the qualified ext4-backed node under original capacity and per-build bounds
    - Executor installs and preflights a fresh isolated namespace/fixture and returns a complete quiesced handoff before any Project admission or original runtime clock
    - Parent alone starts the sole original bounded observer and admits the prepared Project, then verifies actual runtime and deployed-browser evidence without changing source or configuration during the clock
    - Positive actual executor overlap, no premature join Task dispatch, full Tasks/Stages/root/Project acceptance and exact current/historical accounting are proved or explicitly remain failed
    - Retained clusters, failed attempts, authority boundaries, original clocks/caps, global configuration and unrelated work stay preserved
  artifacts:
    - path: docs/design/tide-reimagined/evidence/stage-preparation-candidate-runtime-20261008.json
      provides: Parent-owned canonical build/import, fresh runtime/browser and retained preservation receipt with complete gates and honest limits
    - path: docs/design/tide-reimagined/evidence/stage-preparation-candidate-browser-20261008.mjs
      provides: Parent-owned observer of the actual deployed candidate, exact selection/role/log/artifact/accounting identities and live/terminal states
  key_links:
    - from: Exact committed source containing 4e5185dd preparation correction
      to: Fresh canonical manager AND dashboard images
      via: Repository Dockerfiles, audited Go/dependency/input closures, rebuilt embedded SPA and authenticated OCI contents
    - from: Executor ready fixture and quiesced builder handoff
      to: Parent-owned original 2400-second observer and Project admission
      via: Exact expected base, immutable image/fixture manifests, ownership and authoritative terminal/live process handles
    - from: Actual subagent intervals, join Task authority and all native current/historical attempts
      to: Runtime acceptance and deployed Workbench presentation
      via: Unchanged policy/windows/caps, production authority validators and parent browser/native correlation
---

<objective>
Build and install the canonical changed Stage manager and dashboard, prepare a fresh unchanged isolated fixture, then let the parent run and inspect the original bounded A02 procedure in the real browser. The executor must return after all installations/preflights and builder quiescence, before admitting any Project or starting the original observer. Verify actual overlapping executors, join dispatch timing, complete acceptance and all-role accounting on stable current images. The source benchmark does not establish runtime improvement; full A01–A19, different-depth independent concurrency and representative coding remain required.
</objective>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@docs/design/tide-reimagined/adoption-goal.md
@docs/design/tide-reimagined/acceptance-verification.md
@docs/design/tide-reimagined/checkpoint-and-next-deliveries.md
@docs/design/tide-reimagined/current-acceptance.md
@docs/design/tide-reimagined/development-qualification.md
@docs/design/tide-reimagined/evidence/stage-admission-preparation-source-20261008.json
@docs/design/tide-reimagined/evidence/stage-host-backed-candidate-runtime-20261007.json
@docs/design/tide-reimagined/evidence/stage-host-backed-kind-storage-20261007.json
@docs/design/tide-reimagined/evidence/stage-host-backed-candidate-browser-20261007.mjs
@Dockerfile
@Dockerfile.dashboard
@cmd/dashboard/api/workflow.go
@cmd/dashboard/api/inspector.go
@cmd/tide-langgraph-verifier/Dockerfile
@images/credproxy/Dockerfile
@images/tide-push/Dockerfile
@images/tide-reporter/Dockerfile
@images/tide-git-http-server/Dockerfile
@Makefile

Parent HEAD 21add32122f11b143af515bdeb895db958b7b120, branch refactor/stage-concurrency-qualification. Source correction 4e5185dddd6ba7b079d7dc6844fa4df11dcb16e1 merged as 483b92b36654e89d00806707511c695d6c6d8820. Only production stage_outcome_preparation.go plus two tests changed. Existing intent/loop replay now uses one fresh read-only validation instead of four complete passes under the Project lease, preserving checked missing-loop writer fallback and all fresh boundaries. Authentic root replay 1436 API/937 initial native/8 PVC reads becomes 254/124/2; all 124 unique objects and independent uncached 123 loose/one pack/catalog rereads remain. Host benchmark 7.55–7.59s/~687MB becomes 1.97–2.08s/~187MB. No activation routing defect was found; baseline eligible activation already passes, and the earlier Task gap cause remains unproven.

Affected source fingerprint is 1174 Go/module/Make inputs SHA256 7f618e853ad781269d80b5acd4437704d55a86b7588189bef00a27cae5f15cf8. Fresh mandatory lint/unit/outcome 27/90/completion 27/92/controller Stage 61/176/API 458/458 pass. Native Stage records 293 passes/1416 subcases with one optional actual Python worker-wire skip; narrow affected race 4/10 and native/lease 24/33 pass. The broader clock-sensitive race command fails: only exact baseline expiry reproduces its failure, other activation/cutoff race failures remain coverage limits. No clock/cap/helper/watchdog changed. Shared 408 files including common observations/leases/Task/budget/dispatch/completion are exact; conditional Task/financial commands were not rerun. Preserve these limits; no blanket race PASS or claim every broader failure is pre-existing. No new production edits or indiscriminate gate reruns in this delivery; authenticate the qualified final source fingerprint/coverage before reuse.

Important dependency: cmd/dashboard/api/workflow.go and inspector.go import internal/controller. Therefore build fresh manager through Dockerfile AND fresh dashboard through Dockerfile.dashboard from the new clean committed source. Do not reuse the old dashboard as equivalent merely because f65f1f9b frontend source is unchanged. Inspect actual CLI and five support dependency closures; changed production inputs require fresh canonical builds, unchanged inputs permit authenticated qdh image/provenance reuse. Fresh build/embedded assets/freshness are independently authenticated; no source injection or thin TIDE image layering.

Qualified receiving cluster tide-host-backed-20261007, node tide-host-backed-20261007-control-plane UID f0dd12c1-4bfb-4e5a-b1d2-044371ca72fa. Explicit private kubeconfig /tmp/tide-host-kind-20261007/kubeconfig (0600), context kind-tide-host-backed-20261007; default context unset. Original node limits 2 CPU/3GiB. Active /dev/loop1, UUID f147fa72-af06-45f7-a60f-92261f3a4af6, backs /tmp/tide-host-kind-20261007/node.ext4 (12GiB), /var→/node-var and actual containerd/kubelet/etcd/PVC/log state. NEVER detach loop1 or restart this node/shared Docker. Prior receiving free 8,937,828,352 bytes/VM 639,041,536/host approximately 21GB must be reprobed. Original host floor 7GiB, import margin 625,229,824 bytes and per-image canonical build bound 1800 seconds stay unchanged. No shared settings/prune/restart/builder/cache/context mutation or paid calls. The unanswered +8GiB disk question is not approval.

New packet /tmp/tide-stage-candidate-wzl-20261008/worktree-manifest.json is empty; executor worktree does not yet exist. Parent commits this plan, then creates a new isolated executor worktree. Preserve the three original dirty planning files, three other worktrees and every private/retained artifact. Executor owns Tasks 1–2 only, creates an uncommitted SUMMARY, and does not update STATE/ROADMAP/public docs or commit private configs. No executor code commit is expected absent source edits; retain branch/expected_base even if they remain identical to the plan base. Parent waits until executor returns, then owns all admission/runtime/browser and final evidence work in Task 3.

Owned builder tide-candidate-builder-20261007 was quiesced with PID 0/exit 1 after expected SIGTERM. Verify current ownership/state/config before resuming only this builder via authenticated /tmp/tide-host-candidate-20261007/builder-launcher.sh, owned rootfs, dedicated /run/user/1000/buildkit/buildkitd.sock, overlayfs/max-parallelism 1 and retained /tmp/tide-resume-20261007/cache.ext4 (12GiB logical/~5GiB allocated). Backup archive 262470144 bytes SHA256 487b03fd7e302ff516309389c1ee01613e6532dc86ecadbd355112997ab4d564 remains. Full Engine backup restore is prohibited under current VM margin. Inspect the actual previous build-sequence.py; do not overwrite its immutable qdh 0c4d source or execute it as if it represented this source. Copy/adapt selected private scaffolding only when necessary, retaining original guards/deadlines and actual tool handles. Quiesce builder again before handoff and before parent admission.

Retain prior manager manifest 43b174f43aa754b1330226dcc4b57ea807be14ab12082fa9d5a370eb81c92743 and dashboard db30f6be242532b2e611fac166f6c5467be9e99e823822686820c923293c187f and their immutable bytes. Prior support manifests: worker 91dae2f6488428bc0261a792620637e75026bd7922d4c725fa8d5cb6918ea481; credproxy 20468c7be588561366bca7added7fb98e367608a2194987ede08e006f99ed404; push b77b811a61144db216cf32ae2ff17ab26f1e35552b1f38ba15a9dba737d643dc; reporter ad4f4dd493baace87ac0096c25329c261c1771bdaa33436f5d217e761fb1eebd; Git HTTP c5acdc66e776381ee47a7fde7c92e14a1a6db86c597d841768db6dd66fecad22. Actual qualified aliases/config/rootfs identities are in the qdh packet/receipt; verify all seven current identities through CRI, without retagging old bytes or fabricating aliases.

Prior packet /tmp/tide-host-candidate-20261007 has executor-handoff.json and build/audit/harness helpers. Original fixture Project spec SHA256 b15174d9ec752f04f1d5e0473efb8cd50e91fe99f0c3badc22f8e20869cff819 and inference fixture bytes SHA256 f8714592871e1fa85f5211c613a3ee1e4950a7547001856e2381d0fbeef6fbe4 are exact. Prepare new owned namespace stage-candidate-wzl-20261008 and unique Project repository-a02-candidate-wzl-20261008, but parent admits it only in Task 3. Adapt only namespace/fresh identities/current pins/owned Git and local TLS inference endpoints/fresh local keys. Original sleep 12s, worker 480s+60s grace, Stage 720s, Project 200¢/verification 20¢, planner 1/executor 2/overall 3/reserve 10, node 2CPU/3GiB and observer 2400s remain exact. Do not reshape four Stages/three Tasks: first and third independent Tasks share the deepest leaf; the shallower second/join is dependent. Different-depth independent concurrency remains unproven even if this fixture passes.

Historical observer/auditor source was absent. Qdh reconstructed read-only validators authenticate 115 production files, binary 700c59dca969cf33f94e065a02ebaabd4ffbe9a43071742ac712276a7d698e16 and actual failed-root/Unknown negatives. Reuse only after exact current authority/dependency closure proof; rebuild affected helpers against the clean source when required. Preserve reconstruction limitations, no invented receipts/loop IDs/cross-observation cache. Actual canonical worker container is subagent. Current-slot accounting must retain distinct historical checker/replacement attempts, not label legitimate rechecks duplicate or ignore their charges. Broad old early-dependent-Stage planning absence fails separately; normative A02 predicate is no JOIN TASK DISPATCH before accepted prerequisites. First qdh join execution 23:58:19 follows both Tasks and containing branch acceptance across 853 snapshots. Review actual role contracts before treating missing loopRunID on initial non-verification roles as a normative failure; preserve broader old diagnostics separately.

Prior qdh remains failed: 13-second actual executor gap; three Tasks/three non-root Stages accepted; suspended root never activates and settles Unknown under original clocks. Root requested 00:06:15/reserved 07:40/dispatch 08:09/suspended Job 08:48/full-worker cutoff 09:15/activation expiry 13:09/Unknown 14:28/window end 18:15 UTC. Final 24 fixture cents/280 tokens/one Unknown; 14 current roles/15 historical attempts including checker replacement, no final derived reservations/pending/active work. Five transient StageAcceptanceUnverified recover within that same run. Native root/Project audit FAIL remains.

Old namespace stage-qualified-014c27b3 in tide-stage-check-20261001, explicit /tmp/tide-resume-20261007/kubeconfig, all 94 full specs/non-condition statuses/39 accepted conditions remain preserved; old manager/dashboard Ready, restarts 4/2. Original seed init retries continue without reset/delete/reseed; strict zero-restart remains FAIL. Docker settings SHA256 0e0449b67ebef889ffdea1e41e622c654f11a5e378a021246540165f69d48abb/Disk69227MiB and default kubeconfig/context remain exact. Preserve qdh namespace/Project UID 719364fe-44d6-48c6-9f95-18a074b35120/PVCs/archives/cache and source-task parent-{native,config,preservation-source} captures. Previously auto-review rejected old Secret-value capture before execution; use only Secret names/types/key names and fresh local keys, never old values. No raw private configuration is committed.
</context>

<source_audit>
| Source | Item | Task coverage | Status/limits |
| --- | --- | --- | --- |
| GOAL | Satisfactory full adopted Stage/Workbench operation | Tasks 1–3 verify changed-source runtime delivery | COVERED for this delivery; full A01–A19/different-depth concurrency/coding stay required |
| REQ | Clean current canonical builds, exact pinned source/tool/image identity and unchanged source-gate provenance | Task 1 | COVERED; manager AND dashboard fresh, support/CLI/auditor closure-based reuse/rebuild |
| REQ | Actual executor overlap, no premature join Task dispatch, full acceptance and pinned original checks | Task 3 | COVERED on sole unchanged original observer/fixture |
| REQ | A07/A09/A10 original identity/windows/caps and exact all-role current/historical accounting | Tasks 2–3 | COVERED; Unknown prevents PASS; legitimate distinct attempts remain counted |
| REQ | Real deployed browser scope/Job/role/log/artifact/accounting correlation | Task 3 parent only | COVERED; no Vite/response override or blanket reliability claim |
| RESEARCH/OBSERVATION | Measured replay correction, dashboard controller dependency, broader race failures, host-backed node/builder and reconstructed validator limitations | Tasks 1–3 | COVERED through current authentication and explicit limits |
| CONTEXT | Executor finishes install/preflight and quiesces builder before parent alone admits Project/starts clock | Tasks 1–3 | COVERED as mandatory ownership boundary |
| CONTEXT | Original floors/settings/retained clusters/configuration/private artifacts, no paid calls or source/runtime tweaks to obtain PASS | Tasks 1–3 | COVERED explicitly |

No separate quick CONTEXT.md/RESEARCH.md or new phase assignment exists. The parent task, adopted procedures and source/runtime receipts are authority. Broader requirements remain active and are not narrowed to this deterministic fixture.
</source_audit>

<tasks>

<task type="auto">
  <name>Task 1: Canonical affected-image builds, authenticated support reuse and guarded direct imports</name>
  <files>Private /tmp/tide-stage-candidate-wzl-20261008: worktree/ownership manifests, immutable clean archive/source closure manifests, build/audit/import logs and results, OCI archives, CLI/provenance and actual CRI image inventory</files>
  <action>
Executor first populate worktree-manifest.json with actual agent_id/worktree_path/branch/expected_base (parent's committed plan HEAD), exact source revision and owned artifact/resource/process names. Inspect worktree status, actual tools and existing builder launcher/build sequence before use. Authenticate source correction, 1174-input qualified fingerprint and actual gate/coverage records; preserve broad race/Python-wire skip limitations. No production edits or heavy source-gate reruns absent changed inputs. Produce a new exact clean Git archive of the committed worktree base, hashes and file/input manifest; never include parent dirty/untracked artifacts, rewrite qdh source or inject overlays. Preserve all original failed inputs/images.

Compute actual Go dependency and Dockerfile input closures for manager, dashboard, CLI and each support; authenticate against source-gate and prior qdh build/provenance manifests. Dashboard imports controller, so manager Dockerfile and dashboard Dockerfile.dashboard MUST freshly build current source even with unchanged frontend assets. Rebuild any other affected production closure canonically using its repository recipe; unchanged worker/verifier/credproxy/push/reporter/Git HTTP closures may reuse only their exact authenticated OCI/input/config/rootfs/CRI identities, explicitly labeled reuse. Inspect CLI closure and perform the clean -mod=readonly -trimpath -buildvcs=false compile if affected; otherwise authenticate its exact unchanged binary/input provenance. Apply the same closure rule to native-auditor helper preparation in Task 2.

Revalidate host 7GiB reserve, actual receiving ext4 free/physical bytes, VM original 625229824-byte margin and original node/builder limits. Authenticate/resume only the known owned builder/rootfs/launcher/socket/cache after verifying current terminal ownership; do not restore the full backup through Docker Engine, alter selected user's builder or touch active node loop1. Preserve retained cache/backup/old image bytes. Copy/adapt only necessary selected private build scaffolding into the new packet, changing exact source/output/tag paths while keeping original 1800-second per-image watchdog and capacity guards. Record every actual process/tool/session/watchdog handle and sample before/during/after writes. Use explicit linux/amd64, repository recipes, plain logs, OCI host outputs/metadata and original parallelism. No thin TIDE layering, margin tricks, source/freshness skips or global restart/prune.

Build fresh manager and dashboard, plus any affected support, from that same clean archive. Record exact commands/tool/base/package versions, complete exits/elapsed time/guard failures/source hashes before and after. Run make verify-dashboard-freshness on the immutable source and inspect actual test/build/freshness exits/counts; current UI source is unchanged but actual regenerated/embedded SPA bytes must match the fresh canonical server. Authenticate every OCI index/platform/config/layer/root diffID and rootfs identity, extract/inspect relevant binary/embedded asset hashes, and preserve old aliases/manifests without retagging. Fresh source gates do not substitute for container builds.

Before each import conservatively measure compressed/uncompressed/snapshot footprint and actual receiving ext4 plus required unchanged 625229824-byte margin, host reserve and residual VM writes. Stream directly into qualified-node containerd/k8s.io using actual supported tooling, keeping large OCI outputs host-backed; no bulk Docker Engine candidate load. Inspect terminal import/guard results and actual CRI Linux amd64 digest aliases/config/rootfs for all seven required current components, including authenticated reused supports. No installation proceeds unless build/reuse/import gates pass. Retain failure/timeout evidence and re-poll the same confirmed handle rather than restarting solely because observation expired.
  </action>
  <verify>
    <automated>Inspect exact clean source/closures/qualified fingerprints, terminal fresh manager AND dashboard build exits under 1800s bounds, conditional support/CLI results, make verify-dashboard-freshness test/build exits/counts and embedded hashes; authenticate OCI layer/root diffIDs and seven actual CRI identities with each conservative import guard and terminal process state.</automated>
  </verify>
  <done>Exact current canonical manager/dashboard and every required authenticated support/CLI identity are available under original bounds, all affected closures rebuilt and reuse explicitly proved; failures block Task 2 and no Project/observer clock is started.</done>
</task>

<task type="auto">
  <name>Task 2: Install and preflight the fresh isolated fixture, then return without Project admission</name>
  <files>Private /tmp/tide-stage-candidate-wzl-20261008: fresh owned namespace/deployment/PVC/local credential/fixture configs, prepared project.json and equivalence manifest, validator/observer preflight artifacts, readiness/Git/TLS/profile results, executor-handoff.json and uncommitted quick SUMMARY</files>
  <action>
After Task 1 passes, install only in fresh stage-candidate-wzl-20261008 using established supported namespaced manifests, current pinned images, explicit --development-stage-runtime/--watch-namespace, inventory/admission/credential/profile/PVC/RBAC/local webhook routing. Do not mutate retained namespaces or existing CRD schemas; authenticate unchanged installed schema read-only. Record actual new Deployment/Pod/PVC/Service/current imageID identities, node UID/limits and readiness; redact argument/env values, retain safe flag names/booleans/numeric durations. Generate fresh local TLS/API keys; inspect old Secret names/types/key names only, never copy/export old values. Original qdh and old cluster evidence remain untouched.

Prepare the new Project spec at the new packet path, with unique repository-a02-candidate-wzl-20261008 namespace/name/current pins and fresh owned Git/TLS inference endpoints. Prove path-level equivalence to original Project SHA b15174d9ec752f04f1d5e0473efb8cd50e91fe99f0c3badc22f8e20869cff819 and exact inference fixture SHA f8714592871e1fa85f5211c613a3ee1e4950a7547001856e2381d0fbeef6fbe4, except authorized fresh namespace/identity/pins/endpoints/keys. Preserve four-Stage/three-Task topology, original 12s executor behavior, planner/executor/overall concurrency 1/2/3, reserve10, worker480+grace60, Stage720, Project200¢/verification20¢ and original observer2400s. No reshaping independent depths or modifying sleeps/timeouts/policy/clocks. Verify fresh local repository seed/HTTP clone/push/delete of an owned probe branch and actual three local TLS inference profiles with no paid traffic. Record probe baseline/identities and prove preflight does not alter prepared role semantics; do not hide probe effects by resetting fixture state.

Inspect/reuse actual qdh read-only observer/native auditor helpers and authenticated production-validator provenance; rebuild affected authority/helper closures against this clean archive. Run normative native accepted-child positives and actual retained failed-root/Unknown negatives read-only before any new clock. Do not invent loopRunID on initial non-verification roles or silently waive a real contract: review source/specification and preserve original broader historical assertions separately. Observer predicate must track join TASK execution intent/reservation/Job admission relative to its actual accepted dependencies, not a dependent Stage planner. Preserve qdh broad planning-absence failure as a separate diagnostic. Count actual subagent start/termination intervals, all current and distinct historical/replacement settlements/receipts/native archives, and original input/base authority; do not substitute Pod/Job timestamps or discard legitimate prior attempts. Record any reconstructed-helper limitations explicitly. No cross-observation authority caching or fabricated receipts.

Prepare parent kickoff instructions, original fixed-deadline observer command/paths and apply command but DO NOT execute either. Before returning verify no Project with the prepared name exists, no admitted fresh runtime role Jobs/intents/reservations exist, all fixture/deployment/Git/TLS/profile/auditor gates pass and canonical assets are available. Quiesce the owned builder and build/capacity/probe processes with authoritative terminal states; preserve ready installation/node/cache/archives for parent. No active build may remain during the future runtime clock. Create executor-handoff.json with complete agent_id/worktree_path/branch/expected_base/source/archive/images/namespace/prepared Project hashes, exact node/kubeconfig/context/source-gates/fixture policies, observer/auditor/negative-result paths and every tool/process/session/loop/resource handle and terminal/live owner state. Live Deployment infrastructure is distinct from an active build or admitted role. Explicitly state ProjectNotAdmitted=true and OriginalObserverNotStarted=true. Create uncommitted SUMMARY only; no production/code/private-config/public-doc/STATE/ROADMAP commit is expected. Return full metadata and readiness/failure evidence to parent; do not start a runtime run to make this executor task look complete.
  </action>
  <verify>
    <automated>Inspect fresh exact Pod/imageIDs/flags/node limits and terminal Git/TLS/three-profile/read-only-validator preflights; compare fixture equivalence/policies/topology; verify prepared Project and owned runtime roles absent, original observer not started and builder/probes terminal; validate complete handoff/ownership JSON and actual live infrastructure handles.</automated>
  </verify>
  <done>A fully ready current isolated installation, unchanged prepared fixture and qualified read-only harness are handed to parent with builder quiesced and exact metadata, while Project admission and sole original runtime clock have never started.</done>
</task>

<task type="auto">
  <name>Task 3: Parent alone runs the original bounded fixture, live browser and final native/preservation qualification</name>
  <files>docs/design/tide-reimagined/evidence/stage-preparation-candidate-runtime-20261008.json, docs/design/tide-reimagined/evidence/stage-preparation-candidate-browser-20261008.mjs, docs/design/tide-reimagined/development-qualification.md, docs/design/tide-reimagined/adoption-record.md, docs/design/tide-reimagined/current-acceptance.md, .planning/quick/261007-wzl-build-canonical-changed-stage-manager-in/261007-wzl-SUMMARY.md, .planning/STATE.md</files>
  <action>
Parent starts only after executor RETURNS and full handoff is reviewed. Independently authenticate canonical source/build/freshness/source-gate limits, all seven current CRI and Deployment/Pod/config identities, node limits, fixture equivalence, auditor positives/negatives, prepared Project absence and builder/probe terminal states. Confirm all live handles through authoritative state; no active build/source edit/deployment change may compete with the new clock. Start only a new task-owned Chrome and explicit deployed Service port-forward, preserve user's Chrome, verify actual startup/DOM/assets/read-only APIs before admission and record any failure. Use actual canonical deployed dashboard, never Sites/Vite/API interception. Preserve prior 67-record failed-run browser evidence and later startup timeout; do not assert blanket browser reliability.

Record immediate original/retained preservation baseline. Start the SOLE original observer once with a recorded fixed 2400-second deadline and apply the prepared Project once using the authenticated CLI and explicit kubeconfig/context/namespace. Capture actual Project/root/resource UIDs and immutable inputs in the kickoff packet. If apply/observation transport becomes ambiguous, inspect the same object/process handle rather than resubmitting a different identity or restarting the clock. Poll specific confirmed-live handles, record complete terminal exits and transient native/Job/Pod statuses before cleanup, and keep side probes read-only/bounded. No source/config/cap/window/timeout/sleep/fixture changes during the clock to make a stable-candidate claim; no revival of historical attempts.

Measure positive overlap of the two actual independent subagent container intervals and admission/preparation/reservation/Job/checkout/start lag. Verify no join Task execution intent/reservation/Job before its actual accepted prerequisites (including containing Stage dependencies as declared), then all three Tasks/four Stages/root/Project become accepted by the original bounds. Track original check subject/base/input while sibling integration advances, original retry/window/paid history and five prior transient acceptance diagnostics without erasing them. Run complete current-production native authority/artifact audits and exact every-role ledger including historical/replacement attempts, original Job/Pod/charge/settlement/loop obligations and artifacts. Require no Unknown/pending/reservations/duplicate Jobs/charges/refunds/artifacts or active owned role work at terminal acceptance; distinct legitimate rechecks are paid history, not duplicates. Failure/expiry retains original identity and conservative settlement; perform supported original recovery without clock reset and label any post-observer recovery evidence separately. Do not stop original observer early for convenience or treat a polling timeout as terminal.

During the live run and after its terminal result inspect actual browser selected Project/Stages/Tasks, all supported role Jobs/Pods/containers/logs, exact URL/pins, source/ended/error states, accepted artifacts/checks/gates/native receipts/budget accounting and observed overlap/join evidence. Use native keyboard/AX interaction and visually inspect desktop/compact screenshots, console/API/network errors. Adapt only selected existing observer scaffolding/env origin/debugger settings to private copies, retaining original failures and per-phase results. The browser observes real current and temporal evidence; historical presentation cannot substitute for a currently accepted run. Keep context-dependent UI diagnosis local. If runtime or browser fails, retain exact timing/cutoff/no-worker/charge/authority failure and identify its scope; do not broaden into the entire remaining suite or edit source mid-run.

Recompare old 94 specs/non-condition statuses/39 accepted conditions, old manager/dashboard UID/images/restarts4/2, retained qdh native/history/identities, original node state and Docker settings/disk/default-context/kubeconfig bytes plus three dirty files/other worktrees. Report ongoing original seed retries separately; strict zero-restart FAIL remains. Preserve new candidate node/namespace/PVCs/archives/cache and runtime failure evidence. Cleanup only manifest-owned completed observers/probes/browser/port-forward/readers/build handles after capture; never shared resources or active loop1. Worktree cleanup discovers only returned manifest; rescue the uncommitted SUMMARY before retiring an unchanged branch/worktree and preserve all ownership metadata.

Write bounded public build/reuse/import/runtime/browser/preservation receipts and reusable observer with exact source/tool/image/asset/fixture/UID identities, original capacity/deadline guards, process results/counts, actual intervals/join timestamps/accepted authority/current+historical accounting, source race/helper/browser limits and failures. Append chronological history, update matrix/development only to proved scope and finish parent SUMMARY/STATE via scoped normal docs commits. Successful preparation/build/install is not runtime acceptance; partial branch/overlap/accounting or failed-run browser evidence is not complete A02. This delivery can complete with accurately captured runtime FAIL while A02/full goal remain active. Even full unchanged-fixture PASS leaves different-depth independent concurrency, remaining A01–A19 and representative real coding open.
  </action>
  <verify>
    <automated>Inspect sole observer/apply complete exits and unchanged original deadline, actual subagent interval intersection, join Task timing/dependency acceptance, all final native accepted authorities/current+historical accounting and no active/pending work; run parent browser phases against current deployed hashes and inspect screenshots/errors; validate public JSON and exact retained preservation/handle/manifest comparisons before scoped docs commit/cleanup.</automated>
  </verify>
  <done>Parent records authoritative stable-current-image runtime/browser PASS or exact bounded failure with complete original-clock/accounting/preservation evidence; executor never admitted the Project, all owned handles/cleanup remain explicit, and full adoption/different-depth/coding requirements remain active.</done>
</task>

</tasks>

<success_criteria>
Exact changed controller source freshly builds both manager and dashboard, affected closures rebuild and unchanged support/CLI/auditor reuse is authenticated, and guarded direct imports/CRI identities pass. Executor hands off ready fixtures/installations with builder quiesced, no Project and no original observer started. Parent alone runs the sole original 2400-second unchanged procedure and actual deployed browser, proving or honestly failing actual overlap, join dispatch ordering, complete Tasks/Stages/root/Project acceptance and exact current/historical accounting. Original windows/caps/authority/Unknown rules, retained evidence/configuration/unrelated work remain preserved. Source/runtime/browser limits survive; full A01–A19, different-depth concurrency and representative coding are never inferred from this one fixture.
</success_criteria>
