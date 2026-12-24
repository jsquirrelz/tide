---
phase: quick
plan: 261007-pkc
status: complete-scoped-infrastructure
requirements: [A02]
---

# Host-backed Kind storage qualification

All three tasks are complete for a single task-owned development node. Parent independently inspected the new node, retained clusters and configuration, retained the public receipt and updated adoption/STATE records. No TIDE deployment, inference, concurrent Stage acceptance, representative coding or full adoption qualification occurred.

## Task 1

The new 12 GiB logical sparse file was formatted as ext4 UUID `f147fa72-af06-45f7-a60f-92261f3a4af6`. Actual containerd 2.2.0 read its preserved preloaded core images, all 153 containerd seed files matched, an actual overlay lower/upper snapshot was mounted and written, and a tiny independent OCI fixture was imported/read. A clean unmount/detach/remount preserved exact marker SHA-256 `7c41aa26dfa48f028d185c420a0e31c4be335dfc61f7f5ad7b140d1cd5c4f83a`. Initial ctr image-mount convenience API and snapshot-column observer failures remain in private logs; direct overlay snapshot verification passed without reformating or stretching the initial window.

## Task 2

Kind 0.31.0 booted `tide-host-backed-20261007` through the unchanged upstream entrypoint in 116.55 seconds against a 600-second deadline. The node was limited to 2 CPUs and 3 GiB before initialization. `/var`, including actual containerd, kubelet, etcd, local-path PVC and Pod/container logs, is backed by the owned ext4 file.

Kind automatically creates a /var anonymous volume. To prevent its 463 MiB immutable seed from allocating into the nearly full shared VM, an audited tiny non-TIDE Docker commit layer adds the wrapper and whiteouts /var; the exact fresh-image /var seed was copied/hashed on ext4 and restored there once before upstream initialization. Original entrypoint SHA-256 is `d9fce9a15f585727d51417225d548ffc301e1ff77a7517ead472e5e91873a1eb`; wrapper SHA-256 is `15869f98db3d3a8d34c16e31fa2e6e4f984bb0e65566d924d2f32ec1f3e76fb5`; derived image config is `sha256:6fadae1de5699e6f42ee3be9ce25f6c2db3008b16ee79821a72f0bf035db27a4`. The first diff allowlist omitted the empty /task mountpoint; the outer shell continued to commit. Corrected diff audit and actual derived-image empty /task and /var checks passed. No private bind contents were included.

Independent NodeReady, API, etcd, CoreDNS and local-path gates passed. The initial local-path-helper Pod exited 127 because that minimal image has no sleep; its failure/UID was preserved. Only that owned Pod was replaced with a tiny OCI shell fixture derived from exact fresh-base binaries/libs. The existing PVC and original qualification deadline remained unchanged. Real cluster DNS resolution and Kubernetes Service TCP connectivity passed, and exact PVC marker hash is `1917f5b0a898a2164a8f60a5384c1e70664ec8efcda595e0b0e403de0a57e560`.

Exactly one owned Docker restart ran. The first nodes wait returned Forbidden during RBAC startup and the first actual DNS query failed despite cached Ready status. These failures and CoreDNS API-service timeouts remain retained. Actual Pod-network-namespace Kubernetes Service HTTPS subsequently returned /version, DNS recovered at 227.07 seconds, and all final gates completed at 231.25 seconds against the original 300-second deadline. No second restart, deadline reset, cap relaxation or admission edit occurred.

ConfigMap data and resourceVersion, all four fixture object UIDs, PVC inode/size/mtime/hash, Node UID, all 10 Pod UIDs and all 11 image identities remained exact. The wrapper initialized once and reused persistent state once. Recorded core/fixture Pod restart counts are 1, and local-path provisioner is 2. Docker automatic RestartCount does not count the one manual restart. DNS recovery latency and transient false confidence from cached Ready remain explicit limits, not erased failure evidence.

The original host floor of 7 GiB and import margin of 625,229,824 bytes remained unchanged. Sample minimum host free bytes were 28,895,735,808 and shared VM free bytes were 643,457,024. At handoff the file has 12,884,901,888 logical bytes and 2,237,538,304 allocated bytes, with 10,266,656,768 receiving-filesystem free bytes. Future imports must inspect actual footprint plus the same margin rather than assume this receipt qualifies them.

## Handoff

- Packet: `/tmp/tide-host-kind-20261007`
- Ownership: `ownership-manifest.json`
- Full task receipt and terminal handles: `executor-handoff.json`
- Persistence comparison: `persistence-comparison.json`
- Private kubeconfig (0600): `/tmp/tide-host-kind-20261007/kubeconfig`
- Private context: `kind-tide-host-backed-20261007`
- Retained node: `tide-host-backed-20261007-control-plane`
- Retained image: `tide-host-kind-node:20261007`
- Retained anonymous volume: `006d49a73b526461af7325cdb506bb297ee9286ab30d539f32578987fe59e262` (underlying /var, overmounted by ext4)
- Active loop: `/dev/loop1`; old inactive owned `/dev/loop0` detached
- Scratch/probe/image-prep/layer-check containers retired, raw logs and host artifacts retained
- Capacity watcher session 30352 terminal exit 0; all executor handles terminal; no live executor processes

No Go, production source, lock, global Docker settings, existing cluster or default kubeconfig changes were made. No code commits were needed for this private infrastructure experiment. Parent must independently verify before/after preservation for the existing clusters; that has not been claimed by the executor.

Executor metadata: agent `/root/gsd_kind_storage_executor`; worktree `/Users/justinsearles/Projects/tide/.worktrees/agent-261007-pkc`; branch `worktree-agent-261007-pkc`; expected base `978636e72988a45e48485333bfa9c7fa8c0ca165`. Worktree guard passed at first action. This summary remains uncommitted for parent completion.

## Task 3: Parent preservation and handoff

Independent explicit-context API/etcd, DNS/Service traffic, marker/image/object identity, Ready/no-pressure and state mount checks pass. The parent preserves all 94 native financial scopes and specs, 39 accepted conditions, 124 retained Pod UIDs/images, exact manager/dashboard UIDs/pins/readiness/restarts 4/2, Docker settings/disk size and default kubeconfig bytes/unset context. Full Pod status equality is FAIL: the known repo-fixture seed init-container continues its deliberately failing existing-repository loop, increasing from 253 to 258. Its UID/PVC and listener recovery remain intact; historical zero-restart failure and seed idempotence gap are not reset. The first parent accepted-condition predicate used type rather than reason and failed; that receipt remains private alongside the corrected 39-condition audit.

Public evidence: [storage receipt](../../../docs/design/tide-reimagined/evidence/stage-host-backed-kind-storage-20261007.json), development qualification, chronological adoption history and current acceptance matrix. No production code or Go changes; unit/lint checks are inapplicable to this private infrastructure and evidence-only delivery. JSON/identity/capacity/log gates are verified directly. Only the manifest-owned executor worktree/unchanged branch is eligible for retirement after its exact uncommitted summary is preserved; unrelated planning edits/worktrees remain untouched.

Next delivery uses this receiving filesystem under the original margin for clean current manager/dashboard/support images, then fresh unchanged concurrent Task/join/Stage/root/Project acceptance with positive overlap and exact all-role no-Unknown settlements plus real browser correlation. No candidate import/deployment or A02/adoption PASS is claimed here. Full goal remains active.

Manifest cleanup first refused the executor's sole uncommitted summary. Exact private backup and completed parent copy were verified; only that executor summary was removed, then the same bounded helper returned `merged_removed`. No code merge was required because the branch stayed at its expected base. Other worktrees were not discovered or touched.
