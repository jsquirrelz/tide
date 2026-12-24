---
phase: quick
plan: 261007-qdh
type: execute
wave: 1
depends_on: []
requirements: [A02]
files_modified:
  - docs/design/tide-reimagined/evidence/stage-host-backed-candidate-runtime-20261007.json
  - docs/design/tide-reimagined/evidence/stage-host-backed-candidate-browser-20261007.mjs
  - docs/design/tide-reimagined/development-qualification.md
  - docs/design/tide-reimagined/adoption-record.md
  - docs/design/tide-reimagined/current-acceptance.md
autonomous: true
must_haves:
  truths:
    - Current canonical dashboard and five support images build from one clean committed source archive through repository Dockerfiles with zero overlays
    - Reusing the authenticated canonical manager requires exact current-input equivalence to its fd024333 provenance; different relevant input requires canonical rebuilding
    - Every required OCI image passes authenticated guarded direct containerd import and actual CRI identity verification before candidate deployment
    - A fresh unchanged nested parallel fixture demonstrates actual positive independent executor overlap, accepted prerequisites and join/Stages/root/Project within original bounds
    - The join has no intent, reservation or Job before both prerequisites accept; every role settles once with no final Unknown, pending usage, reservation or active owned work
    - Parent observes the deployed canonical dashboard in the real browser and preserves retained financial/spec/acceptance evidence and global configuration
  artifacts:
    - path: docs/design/tide-reimagined/evidence/stage-host-backed-candidate-runtime-20261007.json
      provides: Bounded clean-build, direct-import, runtime and parent-browser/preservation receipt with exact gate results and honest failure limits
    - path: docs/design/tide-reimagined/evidence/stage-host-backed-candidate-browser-20261007.mjs
      provides: Parent-owned real-browser observer correlating exact deployed runtime identities and native evidence
  key_links:
    - from: Clean archive of committed qualification source
      to: Canonical Linux amd64 manager/dashboard/worker/credproxy/push/reporter/Git HTTP identities
      via: Relevant-input provenance, repository Dockerfiles, authenticated OCI blobs and guarded direct imports into the qualified node
    - from: Original nested parallel Task/join fixture
      to: Accepted dependency readiness and pinned independent checks
      via: Production Stage/Task controllers and SDK roles with unchanged policy, windows and budgets
    - from: Native intent/reservation/Job/Pod/settlement/artifact records
      to: Deployed dashboard and actual browser selection
      via: Exact Project/resource/dispatch UID boundaries and independent current-source native authority audit
---

<objective>
Build and install clean Stage candidates on the qualified host-backed Kind node and run the unchanged parallel Task/join acceptance procedure. Require fresh current dashboard/support builds, authenticated guarded image imports, actual overlapping independent executors, accepted prerequisites/join/Stages/root/Project and exact all-role accounting, then parent-owned real-browser correlation. Preserve old failures and configuration. A failed bounded run is diagnostic evidence, not permission to change the original fixture or claim the full adoption goal complete.
</objective>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@docs/design/tide-reimagined/adoption-goal.md
@docs/design/tide-reimagined/checkpoint-and-next-deliveries.md
@docs/design/tide-reimagined/current-acceptance.md
@docs/design/tide-reimagined/development-qualification.md
@docs/design/tide-reimagined/evidence/stage-host-backed-kind-storage-20261007.json
@docs/design/tide-reimagined/evidence/stage-resume-clean-build-20261007.json
@docs/design/tide-reimagined/evidence/stage-outcome-pod-inventory-fence.json
@docs/design/tide-reimagined/evidence/stage-task-check-input-observation.json
@docs/design/tide-reimagined/evidence/workbench-accessibility-acceptance-20261007.json
@Dockerfile
@Dockerfile.dashboard
@cmd/tide-langgraph-verifier/Dockerfile
@images/credproxy/Dockerfile
@images/tide-push/Dockerfile
@images/tide-reporter/Dockerfile
@images/tide-git-http-server/Dockerfile
@Makefile

Parent HEAD is d01ee28cd66ef9bbfe46b1127f943514d0d2a59f. Application manager candidate is c1415df8; current application inputs must be checked rather than inferred from that description. Three unrelated dirty planning files remain: .planning/.continue-here.md, .planning/debug/chaos-release-writer.md and .planning/debug/verifier-cap-race.md. Other worktrees and private artifacts must be preserved. This is a standard GSD quick task with executor ownership of Tasks 1–2 in a new isolated worktree, followed by parent-only Task 3; parent waits while executor owns execution.

Qualified node: tide-host-backed-20261007-control-plane; cluster tide-host-backed-20261007; private kubeconfig /tmp/tide-host-kind-20261007/kubeconfig and explicit context kind-tide-host-backed-20261007. Its existing 2 CPU/3GiB limits are unchanged. /var is ext4 on owned /dev/loop1, approximately 10.27GB free; the 12GiB logical sparse file currently allocates approximately 2.24GB. Shared VM has approximately 643.7MB free, original import margin 625,229,824 bytes; host approximately 28.85GB free, original host floor 7GiB. Revalidate all actual values. The unanswered global 8GiB disk-increase question grants no approval. Never alter shared Docker settings/restart/prune, retained nodes, default contexts, capacity/dispatch/budget caps, verification clocks, admission defaults or inference routing to obtain a pass. No paid calls.

Packet /tmp/tide-host-candidate-20261007 exists with empty worktree-manifest.json. Populate exact ownership before writes. Existing host BuildKit cache /tmp/tide-resume-20261007/cache.ext4 is logical 12GiB/approximately 5GiB allocated and must be preserved. Authenticated builder backup /tmp/tide-resume-20261007/builder-backup.tar has config d11d4e20439b3f65d76f89979c3323164eb8a2bba98b9b0308752a21095c2c9e. Read actual /tmp/tide-resume-20261007/buildkitd.toml and entrypoint.sh and prior /tmp/tide-dashboard-layout-build-20261007/build.py. The verified recipe uses host-file ext4, overlayfs, max-parallelism 1 and /run/user/1000/buildkit/buildkitd.sock. Original canonical per-build watchdog is 1,800 seconds; host 7GiB and build-node 128MiB floors remain, with the stronger unchanged import margin also enforced for each receiving/writable shared VM or node footprint. Do not change the selected user's builder or detach the new node's active loop device.

Authenticated manager archive /tmp/tide-resume-20261007/manager.oci.tar has archive SHA256 2d70909a98960426eea8276314bcc96912f98240b224fdb23e4204ef9a6afbd9 and Linux amd64 manifest sha256:43b174f43aa754b1330226dcc4b57ea807be14ab12082fa9d5a370eb81c92743. Its clean source is fd0243330432fc1fa377ebf1b0447dc51cf61415 and application candidate c1415df8fef1267dec1496fb8f74d12faad3b068. Reuse only after every relevant current manager input, recipe/module/dependency/ignore rule and application source matches authenticated provenance; otherwise rebuild through Dockerfile. Previous dashboard OCI predates A17 and cannot qualify as current. A17 receipt identifies current f65f1f9b source/embed assets: index.html SHA256 6dc093b24353e67629a089df3803a6a5fbc55e1a204832d3d53970022be579ff; index-Rm4C0WBx.js ffb67c9c29f21b7244ff96f5d950ae5040973c1270f594b662b4af6b68eeee82; index-DHoebbFA.css 35bfc91786661160b0f49579ea6cf5b2027f4d80655dd42764c695c291062e1b. Verify current source and actual build output; do not assert an older image contains these bytes.

Historical /tmp/tide-stage-outcome-pod-fence-20261006 packet is absent when planning. Recover the actual latest retained nested A02 specification/observer from selectively read evidence/provenance and current retained namespace specs/ConfigMaps, not a different static parallel fixture. Present recovery leads are /tmp/tide-resume-20261007/inference-fixture.py, inference-config-private.json, /tmp/tide-host-kind-20261007/before-native-private.json (94 preserved specs), and historical source fixtures/observer .py files/JSON summaries under docs/design/tide-reimagined/evidence. Old retained namespace stage-qualified-014c27b3 remains authoritative for read-only source specs and fixture ConfigMaps. Read raw associations privately; never print credentials or stage those raw configs. Only explicit new cluster/namespace/fresh identity/image pins/owned seed address adaptations are allowed, with exact original behavior/policy/windows/caps proved. stage-outcome-pod-inventory-fence.json freshRuntimeHarness records capture 2400s, Stage window 12m, Project budget 200 fixture cents and verification budget 20 fixture cents; confirm against recovered actual specification. The retained full A02 FAIL with 55-second executor gap, 11 settlements/20 fixture cents/200 tokens including 10 Unknown remains intact. Other earlier partial successes do not supersede it.
</context>

<source_audit>
| Source | ID/item | Task coverage | Status/limits |
| --- | --- | --- | --- |
| GOAL | Next bounded concurrent Stage delivery on a real local isolated cluster | Tasks 1–3 | COVERED; full A01–A19 and representative coding remain separate required work |
| REQ | Clean repository commands, pinned inputs, exact versions/digests and no overlays | Task 1 | COVERED; manager reuse requires exact relevant-input proof; dashboard and five supports are fresh builds |
| REQ | Positive actual executor overlap at nested depths and complete prerequisite/join/Stages/root/Project acceptance | Task 2 | COVERED under original 2400s/12m/200¢/20¢ bounds |
| REQ | Join preacceptance absence, original pinned check inputs, retries within original window, exact all-role settlements/no Unknown/duplicates | Task 2 | COVERED; terminal fail evidence is retained rather than relabeled PASS |
| REQ | Actual deployed dashboard scope/Job/artifact/log/accounting correlation and affected source gates | Tasks 1–3 | COVERED; parent owns browser, source coverage is audited before deciding reruns |
| RESEARCH/OBSERVATION | Qualified host-backed node, actual BuildKit ext4 recipe, authenticated manager archive, absent historical packet and recovery leads | Tasks 1–2 | COVERED through exact current inspection/recovery gates |
| CONTEXT | Unanswered disk approval, unchanged floors/settings/retained clusters/caps, no paid calls, worktree/handle ownership and parent preservation | Tasks 1–3 | COVERED explicitly |

No separate quick CONTEXT.md/RESEARCH.md or new phase assignment exists. Accepted checkpoint exit criteria and the parent task are this quick task's source authority; broader adopted requirements are preserved, not declared satisfied by this delivery.
</source_audit>

<tasks>

<task type="auto">
  <name>Task 1: Fresh canonical builds, exact manager provenance and guarded direct imports</name>
  <files>Private /tmp/tide-host-candidate-20261007 packet: worktree/ownership manifests, clean archive/source manifest, per-role build/import results and logs, CLI/auditor binaries, authenticated OCI archives and image inventory; no production source edits</files>
  <action>
Executor populate worktree-manifest.json with actual agent_id, worktree_path, branch and expected_base (the parent's committed plan base), plus source HEAD; register unique owned builder/context/container/image/volume names, node identity, output paths and any live process handles before writes. Inspect actual tools/versions, Docker/Kind/node storage and private kubeconfig context/permissions. Capture ownership and redacted settings/context baselines; obtain parent pre-execution retained-state receipt. Read known recipes before executing them. Keep all raw runtime configs and credentials private. Use a clean Git archive of the current committed worktree base, zero overlays; record archive and relevant input manifests and confirm archive contents before/after builds. Do not include unrelated dirty/untracked files in build contexts.

Audit exact current Go/application manager inputs and Dockerfile/.dockerignore/go.mod/go.sum/dependency closure against fd024333 and its retained authenticated source, and match prior nine source gates/actual counts/log identities to that closure. Unchanged inputs may retain the recorded gates (including 458/458 controller API specs); do not rerun heavy suites solely to accumulate another green sample. Different affected inputs require the appropriate source gate and canonical build; no opportunistic Go corrections are authorized here. Authenticate the manager OCI archive, index/platform/config and every referenced blob. Reuse only if the relevant-input audit is exact; otherwise build the manager from the same clean current archive through Dockerfile, with the original finite per-build bounds. Freshly compile the CLI from this archive with go build -mod=readonly -trimpath -buildvcs=false -o /tmp/tide-host-candidate-20261007/tide ./cmd/tide; capture toolchain, terminal exit and binary hash.

Restore/use a task-owned builder with the existing host-backed cache, original overlayfs/max-parallelism 1 recipe and matching socket, preserving backup/cache and selected user's builder. Authenticate the backup and conservatively assess any newly allocated Engine metadata/layers before restoration; an Engine load that would violate its original margin is prohibited. Only completed task-owned resources may later be retired. Record finite process/watchdog handles and unchanged build floors; preserve host reserve, shared VM margin and new node's capacity continuously, not only once before launch. Keep OCI outputs on host-backed storage; never bulk-load candidate images into Docker Engine. Capture every process terminal exit, elapsed time, guard result and tool/base/package versions. Stop new owned writes on guard failure while retaining evidence; no global settings, pruning or timeout extensions.

Build these six required fresh outputs sequentially from the clean archive through their exact repository recipes: dashboard (Dockerfile.dashboard), combined worker/verifier (cmd/tide-langgraph-verifier/Dockerfile), credproxy (images/credproxy/Dockerfile), push (images/tide-push/Dockerfile), reporter (images/tide-reporter/Dockerfile) and Git HTTP fixture (images/tide-git-http-server/Dockerfile). Use explicit linux/amd64, --progress=plain, host-path OCI --output, metadata files and unique task tags with the named owned builder, preserving each Dockerfile and hash-locked package installation/import guards. Each has its original 1800-second bound. No thin TIDE image layering or replacing repository recipes with host binaries. Run the applicable frontend build/freshness checks on current source (make verify-dashboard-freshness; already verified source gates are provenance, not a fresh container build). Inspect terminal test counts/exits, actual produced HTML/JS/CSS hashes and their exact embedded bytes in the newly canonical dashboard binary; identify discrepancies before deployment.

For every required image, authenticate complete OCI contents and record archive/platform-manifest/config identities. Before each direct import conservatively measure compressed/uncompressed layer and snapshot footprint, available receiving ext4 bytes and host/VM free bytes, adding the unchanged 625,229,824-byte margin to the required receiving footprint. Respect original host 7GiB and node limits; sparse logical size alone is insufficient. Stream/import directly into the qualified node's k8s.io containerd using its actual compatible tooling, without an intermediate Docker Engine image load or large VM filesystem copy. Preserve capacity samples and import terminal exit and verify actual CRI digest aliases/platform/rootfs/image configuration. Pin manifest identities consistently in supported deployment configs; an image tag, successful ctr command or host archive alone is insufficient. Candidate deployment starts only after all seven manager/dashboard/support build/provenance/import gates pass.
  </action>
  <verify>
    <automated>Inspect exact clean-source/manager-input comparison and prior affected-gate coverage; terminal clean CLI and make verify-dashboard-freshness exits/counts; six fresh canonical build exits under original 1800s bounds (plus manager if required); OCI blob/platform/config authentication, embedded asset equality and each guarded direct import's actual CRI identity and capacity samples.</automated>
  </verify>
  <done>Canonical current manager/dashboard and all five freshly built supports have authenticated source/image identities, required gate provenance, clean CLI/freshness evidence and guarded CRI-verified availability on the qualified node; otherwise Task 2 is not started and the exact failed gate is retained.</done>
</task>

<task type="auto">
  <name>Task 2: Run the unchanged nested independent-Tasks-plus-join acceptance procedure</name>
  <files>Private /tmp/tide-host-candidate-20261007 packet: recovered fixture/harness equivalence manifest, owned namespace/config/seed material, deployed image/Pod/role identities, original-deadline observer captures, native artifact/authority audit and final accounting reconciliation</files>
  <action>
After Task 1 passes, recover and inspect the latest actual nested A02 template/observer and deterministic role fixture selectively from the retained sources identified above. Compare exact recovered specification, nested topology (three Tasks/four Stages/one Project where confirmed), prerequisite semantics, executor behavior/durations, profiles, policy/windows/caps and observation procedure against original recorded failure. Record hashes and a path-level equivalence diff. Only new cluster/namespace/fresh Project/resource identity/image pins and owned repository/seed addresses change. No same-depth static parallel.json substitute, extra sleeps to manufacture overlap, changed concurrency/budgets/windows, clock resets or weakened acceptance predicate. If authoritative fixture behavior cannot be recovered and proved equivalent, record that specific missing evidence and do not invent acceptance.

Deploy only to a uniquely task-owned namespace on the qualified node using supported canonical manifests and pinned manager/current dashboard/support images, explicit --development-stage-runtime and required --watch-namespace, namespaced inventory/admission/credentials and the same deterministic local inference protocol/profile. Production admission defaults remain gated. Generate fresh local fixture credentials and a fresh repository/PVC/seed; never copy old live stores or real credentials. Preserve exact new seed/base/Service/image/PVC/Pod identities and verify actual HTTP Git clone/push plus inference endpoint/profile readiness before admission. Inspect seed initialization behavior and retain any failure; do not mutate retained repo-fixture or conceal its known non-idempotent init gap. Candidate component startup/Ready is a prerequisite, not acceptance. Record actual imageIDs and runtime flags on rotated new Pods. Prevent evidence loss from TTL cleanup through existing supported retention configuration or immediate observer capture, without changing runtime work deadlines.

Rebuild the existing independent native acceptance/settlement auditor against this exact clean candidate archive, preserving its production validators and strict expected fresh Project UID; only private kubeconfig/module paths/fresh expected identity differ. Apply the fresh recovered Project via the newly clean CLI with explicit kubeconfig/context/namespace. Start the original 2400-second bounded observer before relevant admission, capture its live handle and initial deadline, and preserve every transient Job/Pod/intent/reservation/condition transition. Recheck the recovered Stage window 12m, Project budget 200 cents and verification budget 20 cents rather than assuming them. Never restart the observation clock, revive expired attempts or enlarge caps after failure; an observation timeout alone is not terminal, so inspect/re-poll its same authoritative handle until a terminal result is obtained.

Measure positive overlap of the two independent actual executor container startedAt/finishedAt intervals at different Stage depths, with admission/queue/activation timestamps explaining the result. Verify both branches integrate and independently verify/artifact-accept; before both are accepted the join has no intent, reservation or Job, afterward it accepts, then all containing Stages/root/Project accept. Record original check subject/input/base pinning as the sibling advances integration head and any retries with unchanged original windows/paid history. Complete per-role planner/executor/Task-check/Stage-outcome/Project execution attribution: exact intent, reservation, original Job/Pod UID, charge, immutable settlement, loop member, artifact hash and acceptance authority. Capture terminal statuses and raw evidence before TTL disappearance. Run the current-source independent native artifact/check authority audit and reconcile all execution roles and ancestor usage; require no Unknown, pending usage, outstanding reservations, duplicate Job/charge/refund/artifact or active owned work at the terminal acceptance boundary.

Observe manager logs, describe/status and terminal runtime failures before source hypotheses. Preserve a failed/timed-out run, earlier immutable evidence and all original clocks. After three failed attempts reassess; no retries simply to obtain a green sample. A focused source correction requires its own separate GSD plan/gates rather than opportunistic Go edits or a broader remaining acceptance suite in this task. Return precise diagnostic failure if any criterion fails, while leaving the new deployment/fixture inspectable for parent/browser work. Write executor-handoff.json with actual agent_id/worktree_path/branch/expected_base, source/clean archive, every image and namespace/Project identity, tool/process/session/watchdog/port-forward handles and their authoritative running/terminal states, original deadlines, result paths, unresolved gate failures and owned-resource manifest. Do not report complete handoff while silently abandoning a live observer; either preserve and explicitly transfer its confirmed handle to parent or wait for its terminal exit under the original bound.
  </action>
  <verify>
    <automated>Inspect fixture equivalence/deployed CRI identities and actual seed/HTTP/inference readiness; read the original observer's full terminal exit and per-criterion captures; compute actual executor interval intersection, validate join preacceptance absence and every final accepted authority, run the exact-source native auditor and complete every-role accounting/no-active-work reconciliation without extending any original bound.</automated>
  </verify>
  <done>The unchanged bounded fixture proves all runtime criteria, or its exact failed/unknown/incomplete criterion is retained with authoritative terminal/live-handle evidence. Source identities, original clocks/caps, historical failures and inspectable new artifacts remain intact for parent verification.</done>
</task>

<task type="auto">
  <name>Task 3: Verify the deployed browser, preserve old-cluster evidence and retain scoped results</name>
  <files>docs/design/tide-reimagined/evidence/stage-host-backed-candidate-runtime-20261007.json, docs/design/tide-reimagined/evidence/stage-host-backed-candidate-browser-20261007.mjs, docs/design/tide-reimagined/development-qualification.md, docs/design/tide-reimagined/adoption-record.md, docs/design/tide-reimagined/current-acceptance.md, .planning/quick/261007-qdh-build-and-install-clean-stage-candidates/261007-qdh-SUMMARY.md, .planning/STATE.md</files>
  <action>
Parent exclusively owns this task after executor returns and its handoff/live handles are inspected. Verify all Task 1–2 terminal gates, relevant source provenance, real new-node imageIDs/config/conditions and still-live handles independently. Serve the actual canonical deployed current dashboard using an owned explicit port-forward; do not use a Vite preview or override API replies to claim deployed-container acceptance. Confirm actual served HTML/JS/CSS hashes match the canonical fresh build. In the actual browser select the new Project/nested Stages/Tasks and exact planner/executor/check/outcome Jobs/Pods/containers, inspect logs/ended/source boundaries, accepted artifact/check evidence and accounting. Correlate actual overlapping executors and join gate/acceptance timestamps with native observer evidence; distinguish current state from retained temporal history. Inspect screenshots at useful desktop and compact viewports, console/network errors and exact URL/pin identity. A failed runtime may yield useful partial browser evidence but cannot establish the full accepted-fixture browser gate. Parent owns context-dependent UI debugging and does not delegate it.

Recompare the untouched old cluster's full 94 native financial/spec scopes and 39 accepted conditions, old manager/dashboard Pod UID/pins/4-and-2 restart counts, Docker settings digest/disk size/default kubecontext/kubeconfig bytes and retained node identity. Known original repo-fixture seed init count drift (253→258 in prior receipt, possibly further automatic retries) is reported separately; historical strict zero-restart and full Pod-status exactness remain FAIL. Do not reset counters or delete old failed jobs/records to make preservation green. Confirm untouched worktrees and the three dirty planning files remain preserved. Cleanup discovers only this executor's returned manifest; retire completed task-owned builder resources after receipts, preserving host cache/backup/candidate archives/new qualification node/deployment/evidence. Never shared-prune or indiscriminately stage untracked private artifacts.

Write bounded public runtime/build/browser evidence and the reusable parent observer with actual commands, source/archive/recipe/tool/image/asset identities, explicit namespace/UIDs, original guards/deadlines, actual executed counts/exits, all overlap/join/check/settlement/artifact results, preservation comparison and limitations. Keep raw configs, kubeconfigs, credentials, full daemon logs and associations private. Append chronological adoption history and update development/current acceptance only to the level proved; record failed/partial criteria honestly. Finish this quick summary and STATE row through scoped normal commits, including actual worktree/handoff cleanup disposition. Do not equate fresh builds, Ready Pods, partial overlap, successful branches or no pending usage alone with complete A02. A full A02 pass still leaves representative real coding measurement, remaining A01–A19 and other adopted delivery/release requirements open; the original full goal stays active.
  </action>
  <verify>
    <automated>Run the parent retained real-browser observer against the canonical deployed dashboard and inspect terminal assertions, actual served hashes, screenshots/console errors and native identity/accounting correlation; validate public JSON; compare exact old native/configuration snapshots and inspect scoped git status/diff before staging only approved public evidence/history/summary/STATE files.</automated>
  </verify>
  <done>Durable evidence reports actual current-image runtime/browser qualification or specific failure, old native/configuration state remains preserved with known restart drift explicit, manifest-scoped cleanup is recorded and the full adoption goal remains active.</done>
</task>

</tasks>

<success_criteria>
Fresh canonical current dashboard and all five support builds, authenticated manager provenance/rebuild, clean CLI and relevant source gates pass from an exact clean archive. All images import directly into the qualified host-backed node under unchanged margins and resolve exact CRI identities. The original nested fixture achieves positive actual independent executor overlap, no premature join work, accepted prerequisites/join/Stages/root/Project, pinned original checks and exact every-role terminal accounting with no Unknown/pending/reservations/duplicates/active work. The real browser on the deployed canonical dashboard matches selected native scopes/dispatches/artifacts/logs/accounting. Old-cluster evidence/global configuration/unrelated work remain preserved. Any failed criterion stays failed and inspectable; full A01–A19/adoption and representative coding completion are not inferred from this bounded delivery.
</success_criteria>
