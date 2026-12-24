---
phase: quick
plan: 261007-pkc
type: execute
wave: 1
depends_on: []
requirements: [A02]
files_modified:
  - docs/design/tide-reimagined/evidence/stage-host-backed-kind-storage-20261007.json
  - docs/design/tide-reimagined/development-qualification.md
  - docs/design/tide-reimagined/adoption-record.md
  - docs/design/tide-reimagined/current-acceptance.md
autonomous: true
must_haves:
  truths:
    - A fresh task-owned ext4 filesystem supports the actual containerd snapshotter and writable state independently of shared Docker VM capacity
    - The original Kind entrypoint and CLI bootstrap remain in control of a new isolated node, with all base-image preload inputs preserved
    - NodeReady, system components, local PVC writes and task-owned node restart persistence are proved before candidate runtime integration
    - Existing clusters, native financial and acceptance evidence, kubeconfig contexts and Docker settings remain preserved
    - Original capacity margins and bounded observation deadlines remain enforced; infrastructure qualification does not imply A02 acceptance
  artifacts:
    - path: docs/design/tide-reimagined/evidence/stage-host-backed-kind-storage-20261007.json
      provides: Bounded storage/snapshot/bootstrap/persistence receipt with exact inputs, terminal results, preservation evidence and qualification limits
  key_links:
    - from: Task-owned sparse host file
      to: Fresh dedicated Kind node containerd/kubelet/etcd/PVC/log state
      via: Verified loop-mounted ext4 filesystem installed before the untouched upstream entrypoint executes
    - from: Pinned upstream kindest/node image
      to: Derived node bootstrap
      via: Read-only inspection and preservation of original bootstrap and preloaded image inputs
    - from: Infrastructure qualification receipt
      to: Fresh canonical manager/dashboard concurrent Stage integration
      via: Explicit handoff only after terminal storage and node gates pass
---

<objective>
Qualify a bounded host-backed storage path for a new isolated Kind node so the clean canonical Stage candidate can run without changing shared Docker settings or disturbing retained clusters. First prove ext4 and containerd snapshot behavior in a scratch container, then prove actual Kind bootstrap and persistent node/PVC state. This task removes an infrastructure obstacle to the next concurrent Stage delivery; it does not replace the required positive executor overlap, accepted join/Stages/root/Project, exact all-role accounting and real browser correlation.
</objective>

<context>
@AGENTS.md
@CLAUDE.md
@.planning/STATE.md
@docs/design/tide-reimagined/adoption-goal.md
@docs/design/tide-reimagined/checkpoint-and-next-deliveries.md
@docs/design/tide-reimagined/current-acceptance.md
@docs/design/tide-reimagined/development-qualification.md
@docs/design/tide-reimagined/evidence/stage-task-check-input-observation.json

Parent observed shared VM free space 648,339,456 bytes against the original import margin of 625,229,824 bytes. A global 8GiB disk increase has been asked asynchronously and remains unanswered; no permission is implied. Host free space is approximately 28GiB, with the existing 7GiB minimum retained. The manager candidate c1415df8 canonical OCI archive exists; it has not been imported or rolled out. Current dashboard source includes the subsequent Workbench fixes, so an older dashboard archive must not be described as current.

The locally present pinned node input is kindest/node:v1.33.7@sha256:d26ef333bdb2cbe9862a0f7c3803ecc7b4303d8cea8e814b481b09949d353040 (observed image config 292f54007d435c6d0ec6e62f12bf50873e58de33f652066aa609aeab00b5ae22; image size 1,039,170,995 bytes). Observed tools are Kind 0.31.0, Docker 29.5.2 and kubectl 1.34.1. The existing node is privileged and executes /usr/local/bin/entrypoint /sbin/init; mount, mkfs.ext4 and losetup are available. Verify these inputs and inspect the fresh image's actual bootstrap/preload layout rather than assuming the retained node's layout or copying its live state. The prior host-file ext4/overlayfs BuildKit path is useful evidence, not proof that this Kind configuration works.

Existing tide-stage-check-20261001 and tide-workbench-read clusters must remain untouched. Never migrate, remount, stop, restart, delete or copy the retained node's live containerd directory. Preserve its 94 native financial scopes and 39 accepted conditions and the historical failed A02 attempts. Preserve the three unrelated dirty planning files, other worktrees and all private archives. Do not change global Docker settings, kubeconfig defaults, chart values, Go sources, runtime clocks, concurrency/budget caps, admission defaults or inference routing. No shared pruning, paid calls, fabricated backend response or new reusable repository orchestrator for this one experiment.

Executor owns Tasks 1–2 in its isolated GSD worktree. Parent owns Task 3 and existing-cluster financial/acceptance capture. Coordinate private artifact paths and expected before/after captures before executor starts; parent does not debug or execute this task concurrently while the executor is active. New private fixtures, minimal entrypoint wrapper, derived-image inputs, watchdog commands and raw captures live beneath a task-specific /tmp packet. Only bounded public evidence/docs are repository outputs. Use explicit tool/runtime versions and explicit kubeconfig/resource versions, and keep credentials and full environment values out of output.
</context>

<source_audit>
| Source | Item | Coverage |
| --- | --- | --- |
| GOAL | Perform the new Stage runtime satisfactorily on a local isolated cluster | Tasks 1–2 enable a fresh clean-candidate cluster; Task 3 preserves the full remaining runtime criteria |
| REQ | Next bounded delivery clean builds, positive overlap, accepted join/Stages/root/Project, exact all-role settlement and real browser | Task 3 hands off a qualified node; none of these runtime criteria is claimed by node bootstrap alone |
| OBSERVATION | Shared VM import headroom is insufficient under the original margin; host ext4/overlayfs BuildKit already worked | Task 1 tests the specific alternative on the pinned Kind image before node creation |
| CONTEXT | Pending shared-disk approval, original host/import floors, retained clusters/evidence, isolated ownership and no paid calls | Explicit guards in every task; parent before/after preservation capture |

No separate quick CONTEXT.md/RESEARCH.md or new phase requirement assignment exists. This plan uses the parent-observed state and accepted adoption documents and leaves the full goal and roadmap intact.
</source_audit>

<tasks>

<task type="auto">
  <name>Task 1: Prove bounded host-file ext4 and actual containerd snapshot support</name>
  <files>Private task-owned packet: capacity/identity captures, sparse filesystem, probe commands/logs and bootstrap-layout inspection; no production source changes</files>
  <action>
Executor first inspect its worktree status and the actual local tools, node image digest/config, upstream entrypoint, containerd configuration/preload inputs, and Kind configuration support. Capture a read-only digest of the existing Docker settings without printing nested values; inventory existing clusters and default kubeconfig context through redacted metadata. Obtain the parent-owned baseline preservation receipt. Record exact artifact paths and unique task-owned container/image/volume/cluster names in a private ownership manifest before creating them.

Revalidate host available bytes and shared VM available bytes. Keep the host 7GiB floor and original 625,229,824-byte import margin unchanged on every filesystem that will receive extracted imports or writable image state. A filesystem whose remaining bytes are less than the import footprint plus that original margin does not qualify. Sparse logical allocation is not physical capacity evidence: capture logical/allocated host bytes, guest ext4 free blocks and host free bytes before and during copying/writes. Choose one bounded sparse file up to 8–12GiB logical only if the physical host reserve remains safe. Use direct existing commands with a finite wall-clock watchdog and recorded sampling; stop new writes if a guard fails. Do not lower margins or reset a timed-out operation's observation clock to obtain a pass.

Use a new scratch privileged container from the exact pinned image, with only task-owned host paths bound and entrypoint overridden solely for this probe. Format only the newly created file after positively matching the ownership manifest. Mount it through an owned loop device. Inspect the immutable base-image state and preserve the real preloaded images/bootstrap directories: if moving a writable state directory would cover populated base content, retain a read-only seed bind before covering it and copy that seed into the new filesystem. If upstream boot imports immutable archives elsewhere, preserve those archives and paths instead. Never read/copy another cluster's live containerd directory. Prove the intended writable directories are ext4-backed using findmnt/device/inode evidence, not a successful mkdir alone.

Start the scratch container's own containerd with the inspected snapshotter/config on the host-backed filesystem and an isolated socket. Prove it can enumerate/read its actual seeded core images, create/mount/remove an overlay snapshot, and import/read a tiny task-owned OCI fixture (or existing bounded non-paid fixture input) while keeping the receiving-filesystem original margin. Check terminal command results, actual snapshotter and mount devices. Write a marker, unmount/detach cleanly after the owned daemon exits, remount the same file and confirm exact bytes. A bare ext4 mount or unrelated BuildKit success is insufficient. Capture failures/logs before changing hypothesis; after three failed attempts reassess the storage/bootstrap approach. Do not create the Kind cluster unless this probe is terminally PASS and fresh guards still hold.
  </action>
  <verify>
    <automated>Inspect terminal exits for ext4 mount, isolated containerd startup/image reads, actual overlay snapshot mount, bounded tiny import and clean remount marker hash; inspect receiving filesystem and host/VM free-byte samples against the unchanged floors.</automated>
  </verify>
  <done>Actual pinned-image containerd snapshot/import and ext4 persistence gates pass within original capacity guards, with immutable preload preservation and explicit owned-resource records; otherwise record a precise terminal FAIL and skip Task 2.</done>
</task>

<task type="auto">
  <name>Task 2: Bootstrap and restart a fresh isolated host-backed Kind node</name>
  <files>Private task-owned packet: minimal derived-node wrapper/image input, Kind config, private kubeconfig, bootstrap/system/PVC/restart logs and storage observations</files>
  <action>
Only after Task 1 passes, revalidate guards and inspect whether the established upstream entrypoint permits the needed mount preparation. Prefer a minimal derived image when the Kind configuration cannot set entrypoint. Pin its base exactly; add only a small wrapper that attaches/mounts the owned sparse file, restores any positively identified immutable seed once, routes containerd/kubelet/etcd/PVC/log writable directories to the verified ext4 storage, and then execs the untouched original entrypoint with its original arguments. Preserve /sbin/init and Kind's own CLI bootstrap. Inspect which paths Kind/containerd/kubelet/local-path provisioner actually use, including log directories, and route those exact paths; do not assume all writes follow /var/lib. Keep transient sockets/tmpfs normal. Marker-based initialization must be restart-idempotent and fail closed for incomplete or conflicting seed state. A restart must not format, overwrite or reinitialize an existing filesystem. Capture wrapper hash, upstream entrypoint hash, original/derived image identities and mount/config contents without sensitive values. Avoid network pulls; use already present pinned inputs. Keep any minimal Docker build's metadata/write footprint within the current shared VM guard.

Create a uniquely named dedicated one-control-plane Kind cluster using the verified pinned derived node and supported extraMounts for task-owned host storage. Use an explicit private kubeconfig so the user's current context is unchanged. Set a finite initial boot deadline and capture the live handle, complete terminal exit and node/container logs. Watch capacity on both host-backed storage and residual shared VM metadata. If bootstrap fails, preserve logs and private state, stop only task-owned writes and do not restart another attempt solely because observing it timed out. Never change original deadlines/caps, node admission configuration or existing clusters to make this experiment pass.

After Kind returns success, independently verify NodeReady, API readiness, etcd health/data path, CoreDNS and local-path provisioner readiness and actual core images/snapshotter. Prove containerd, kubelet, etcd, local PVC and pod/container logs reside on the intended filesystem/device; record any residual shared VM writes and capacity trend. Use a tiny task-owned namespace/Pod/PVC with an already seeded image to write and read exact marker bytes, produce one bounded log line and verify actual image execution, scheduling, service/DNS resolution and PVC path ownership. Persist one tiny Kubernetes object and record its UID/resourceVersion before restart. Do not deploy TIDE or run inference in this task.

Perform one bounded restart of this new task-owned node container only. Preserve initial Pod/node UIDs and failure evidence. Verify the upstream bootstrap resumes, NodeReady and system readiness return, Kubernetes object UID/data survives, PVC bytes and original persistent image state remain exact and no reseed/format occurs. Capture restart count/terminal results rather than asserting zero restarts. Keep the qualified node, private kubeconfig, file, minimal image and ownership manifest available for parent candidate integration; retire the scratch container, probe-only snapshots and other completed task-owned resources only after preserving receipts, never shared resources. Do not use kind delete cluster against retained clusters; if the new cluster cannot qualify, keep its inspectable failure state unless parent explicitly orders an owned clean rerun.
  </action>
  <verify>
    <automated>Inspect kind create terminal status and independent explicit-kubeconfig NodeReady/API/etcd/CoreDNS/provisioner gates; compare findmnt/devices for every routed state path, exact PVC/object/image bytes before/after the single owned restart, and terminal capacity samples under unchanged margins.</automated>
  </verify>
  <done>A fresh isolated Kind node boots through the original entrypoint, its real image/pod/PVC/etcd/log state is host-backed, and one owned restart preserves exact persistent state with all capacity guards intact. Failed or incomplete gates prohibit runtime-integration qualification.</done>
</task>

<task type="auto">
  <name>Task 3: Retain infrastructure evidence and hand off the clean Stage concurrency run</name>
  <files>docs/design/tide-reimagined/evidence/stage-host-backed-kind-storage-20261007.json, docs/design/tide-reimagined/development-qualification.md, docs/design/tide-reimagined/adoption-record.md, docs/design/tide-reimagined/current-acceptance.md, .planning/quick/261007-pkc-qualify-a-bounded-host-backed-kind-stora/261007-pkc-SUMMARY.md, .planning/STATE.md</files>
  <action>
Parent exclusively owns this task after executor returns. Independently inspect the private terminal logs, node/storage readiness and ownership manifest. Capture the retained clusters' before/after exact native financial fields and accepted conditions using explicit v1alpha3 resources; compare all 94 scopes and 39 accepted conditions, actual retained manager/dashboard Pod UIDs/pins/restarts, original default kubecontext and read-only Docker settings digest. Unexpected retained-state drift must be investigated and reported, not erased. Ensure the three unrelated planning edits and other worktrees remain preserved. Confirm only manifest-owned scratch resources were retired and the new node/storage assets remain reviewable for integration.

Write a bounded public receipt with exact base/derived image and wrapper identities, commands/tool versions, filesystem/logical/allocated/free bytes, original guards, immutable seed method, actual containerd snapshotter, complete boot/probe/restart exits, system/PVC/object persistence results, preserved original-cluster fields, and honest limits/failures. Keep raw daemon logs, kubeconfigs and configuration containing associations private. Document this qualified development storage path only to the extent the experiment proves it. Append chronological adoption evidence, update the current matrix's infrastructure limitation, and complete the quick summary/STATE row without replacing historical failures or marking A02/adoption PASS.

If and only if the node qualifies, the next delivery imports the already canonical manager candidate and a freshly built current dashboard plus pinned worker/verifier/fixture dependencies into this receiving filesystem under the original import margin. It runs a fresh deterministic two-independent-Task-plus-join fixture with unchanged policy/windows/caps: positive executor overlap, accepted prerequisites/join/Stages/root/Project, pinned original check inputs, exact all-role settlements with no Unknown/pending/reservations/duplicates, and real browser/source identity/artifact/log/accounting correlation. Representative coding measurement and the rest of A01–A19 still follow. This Task 3 records that concrete handoff; candidate deployment and A02 acceptance are not claimed from infrastructure gates. If probe/node fails, record the specific technical blocker and keep the full goal active; do not turn another UI slice into a substitute for runtime progress.
  </action>
  <verify>
    <automated>Validate the bounded evidence JSON; independently read all gate exits and live new-node state; compare exact retained financial/acceptance and settings/context snapshots and inspect scoped git diff/status before committing only this quick task's approved public artifacts.</automated>
  </verify>
  <done>The public receipt proves the actual storage/node qualification or records a terminal failure with its exact limit. Retained clusters/configuration/evidence remain exact, and the next clean concurrent Stage run is explicitly unqualified until executed.</done>
</task>

</tasks>

<success_criteria>
A task-owned host-file filesystem supports the actual pinned Kind/containerd image and snapshot paths with the original import margin and host reserve. A new isolated node boots through the untouched Kind entrypoint and preserves real API/PVC/image state through its own bounded restart. Existing clusters, finances/acceptance, contexts, Docker settings and unrelated work remain preserved. Durable evidence identifies exact commands/inputs/terminal results and any failure. Infrastructure success enables the clean candidate Stage concurrency run; the full adoption goal remains active until all actual operational requirements pass.
</success_criteria>
