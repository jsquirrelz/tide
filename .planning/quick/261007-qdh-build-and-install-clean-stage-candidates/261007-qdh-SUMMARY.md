---
phase: quick
plan: 261007-qdh
subsystem: development-qualification
tags: [kind, buildkit, containerd, stage, dashboard]
requires: [261007-pkc]
provides: [canonical-current-candidates, bounded-failed-original-A02-evidence]
affects: [A02]
tech-stack:
  added: []
  patterns: [host-backed canonical BuildKit, guarded direct OCI import]
key-files:
  created: [.planning/quick/261007-qdh-build-and-install-clean-stage-candidates/261007-qdh-SUMMARY.md]
  modified: []
key-decisions:
  - Preserve original fixture and all clocks; failed concurrency and root Unknown remain failures
  - Reconstruct only private read-only observers because historical harness source is absent
  - Keep original same-leaf topology; different-depth concurrency remains unproven
  - Reuse manager only after exact current input and authenticated OCI equivalence
requirements-completed: []
tasks-executed: [1, 2, 3]
task-3: complete-scoped-failed-run
status: complete
runtime-acceptance: failed
duration: original runtime observation 2400 seconds
completed: 2026-10-07
---

# Quick 261007-qdh executor summary

Task 1 PASS. Task 2 FAIL. Parent Task 3 PASS for scoped deployed presentation/preservation of the failed run. No full A02 or adoption acceptance is claimed. No production source changes or commits were made.

## Task 1

A clean archive of commit 0c4d897dc96b2fbc31a7d4284ea2d04dc9326f18 retained all 4,106 tracked regular file inputs unchanged. Canonical Dockerfiles freshly built dashboard, combined worker/verifier, credproxy, push, reporter and Git HTTP images with no overlays, each below its original 1,800-second bound. The manager OCI was reused after exact 473-input relevant source/recipe/module/ignore/closure proof and complete archive/blob authentication. Recorded nine manager source gates, including 458/458 controller API specs, match current inputs; they are retained provenance, not newly rerun gates. The clean CLI built successfully. Current frontend freshness passed 519/519 tests in 54 files. The actual canonical dashboard binary contains all three exact current f65 A17 HTML/JS/CSS assets.

All seven OCI images passed full descriptor/blob/platform/config/diff-ID authentication, conservative footprint plus original margin checks, direct k8s.io containerd import and actual CRI identity verification. The qualified node stayed at 2 CPUs and 3 GiB. The owned BuildKit launcher used authenticated retained rootfs binaries, original overlayfs/max-parallelism 1 config/socket and existing exclusively mounted ext4 cache. Prohibited Engine restoration and failed launcher/placeholder probes are preserved. Completed builder work is quiesced; user-selected builder/cache/backup and active node loop1 remain preserved.

## Task 2

The exact retained original Project specification and byte-identical inference fixture SHA f8714592871e1fa85f5211c613a3ee1e4950a7547001856e2381d0fbeef6fbe4 were authenticated. Only authorized new namespace/cluster/UID/current pins/seed addresses and fresh local credentials were adapted. The original 12-second parallel executor sleep, two-second other role behavior, capture 2,400-second bound, 12-minute Stage windows, 200 fixture-cent Project cap and 20 fixture-cent verification cap were unchanged. Actual API readyz/etcd, PVC Git HTTP clone/push and TLS inference traffic passed before one fresh admission. No paid provider calls occurred.

Project repository-a02-candidate-qdh-20261007, UID 719364fe-44d6-48c6-9f95-18a074b35120, runs in stage-candidate-qdh-20261007 on the dedicated host-backed node. All three Tasks and three non-root Stages accepted. The first and third actual subagent containers ran 23:47:25–23:48:06 and 23:48:19–23:49:01 UTC: a real 13-second executor gap, so positive concurrency FAIL. Both independent Tasks belong to the same deepest leaf Stage; different-depth concurrent proof remains unproven. The shallower join Task had no execution intent before both accepted prerequisites, but the dependent Stage planner intent and charged planner Job occurred earlier. Broad scope-intent absence therefore FAIL; Task-execution chronology is recorded separately. One original third-Task check was replaced within its unchanged window; all historical charges and pinned inputs remain visible.

Root outcome requested 00:06:15 UTC, reserved 10 cents at 00:07:40 and marked dispatch at 00:08:09. Its original immutable worker cap is 480 seconds plus 60 seconds Job grace; the 12-minute loop ends 00:18:15 and the full-cap admission cutoff is 00:09:15. A suspended Job was created 00:08:48 with no activated worker or Pod. The first observed admission hold followed the cutoff: “verification loop remaining duration cannot contain original worker and Job grace.” The original five-minute activation expiry was 00:13:09. Recovery later bound the original suspended Job UID and terminated Unknown at 00:14:28. Its conservative 10-cent settlement yielded Project totals 24 fixture cents, 280 tokens and one Unknown. Root/Project acceptance FAIL. No clocks, caps, runtime flags or attempts were changed. The observer ended under its original bound; final exact exit and elapsed time are in the private receipt.

Read-only production authority validators authenticate accepted Task/non-root Stage evidence and the original Unknown charge, while rejecting root/Project acceptance. Production obligation rederivation and immutable verification-loop accounting PASS with zero remaining reservation cents. The strict historical auditor FAIL is preserved: Unknown lacks an output and original planner/executor output envelopes lack loopRunID; no IDs were invented. Complete captured native settlement charges are 14 completed role cents plus 10 Unknown cents. Transient StageAcceptanceUnverified messages, resource versions, independent-check history, leases, manager errors, startup events and bounded existing pprof evidence are retained. The profile was collected later during outcome preparation; it supports an authority/lease overhead hypothesis but does not prove the earlier executor-gap cause.

Historical observer/auditor source was absent. All private observer/auditor code was reconstructed read-only using current unchanged production validators, with entrypoints/source/binary hashes in auditor-provenance.json. Retained failed/equivalent negative inputs were rejected. The fake retained snapshot replay failed the strict resourceVersion fence and is not represented as full native replay. Authentic retained API plus an intentionally empty private repository rejected 35 authority errors. Original observer discrepancies remain explicit: its executor selector differed from canonical subagent and its current-slot accounting omitted historical replacement charges. Separate raw/native diagnostics establish the real failing chronology without changing the live observer or weakening predicates.

## Handoff

Private packet: /tmp/tide-host-candidate-20261007. Authoritative Task receipts: task1-receipt.json and task2-receipt.json. Handoff/ownership: executor-handoff.json, ownership-manifest.json and owned-resource-identities.json. Every executor/diagnostic/port-forward handle is terminal; qualified node, candidate namespace, manager/dashboard and fixture Pods, PVCs and bounded read-only reader Pod remain for parent verification. Private kubeconfig /tmp/tide-host-kind-20261007/kubeconfig, explicit context kind-tide-host-backed-20261007. Dashboard Service stage-dashboard-qualification, port 8080. Exact current CRI pins and asset hashes remain in Task 1/deployment receipts.

Fresh Secret names only: tide-signing-key, git-fixture, inference-key, inference-tls, webhook-server-cert. An attempted old Secret-value export was rejected before execution by automatic review; the safer names/types/key-name inspection and fresh owned keys succeeded. No old Secret values were copied.

Parent owns actual deployed-dashboard browser verification, all old-cluster/config/financial preservation comparisons, public evidence/history/STATE and final docs commit/worktree cleanup. Preserve candidate resources for that work; never detach active node loop1. No production source edit belongs to this build/runtime qualification. A focused source diagnosis/correction is the next delivery. This uncommitted summary follows the explicit parent split and does not update STATE, ROADMAP or requirements.


## Parent Task 3 and completion

Canonical deployed asset hashes match current HTML/JS/CSS. Parent independently
checks all seven actual CRI image identities, Ready/pressure-free original node UID,
zero-restart candidate manager/dashboard pins, 473 manager inputs and 115 production
validator source hashes. A fresh native export is reference-stable and rederives
accepted three Tasks/three non-root Stages while rejecting root/Project acceptance.
The first export observer failed an unsupported installed-Python `extractall`
keyword; its failure is retained, and validated member/symlink boundaries remain
with the compatible call. Actual Pod subagent intervals independently establish
the 13-second gap. All 853 snapshots preserve absence of join execution before
both accepted prerequisites; broad early dependent Stage planning stays separate.

The final retained real-browser observer passes 43 main records and a separate
24 artifact records on the deployed canonical dashboard, with zero console
errors/exceptions or API HTTP failures. All eight scopes, 14 retained Jobs,
planner/executor/check/outcome source UIDs, native receipts, $0.24/280 tokens/one
Unknown/zero reservations, 18 actual artifact contents/provenance, desktop and
1024/390 pane access are verified. Screenshots are inspected. Root's Unknown
charge archive is visible without an accepted outcome record/output. Selector,
DOM serialization, first-Markdown selection and native popup/browser-hang failures
remain private. Only the owned headless Chrome is recovered; keyboard Debug/Reset
presets provide evidence access. Native select-popup, growing streams and audible
screen-reader coverage remain open. Different-depth concurrency is unproven.

All 94 old specs and every non-condition status field, including the schema's
verificationExecution, loops/Git/root bindings, compare exact; 39 accepted
conditions and 124 Pod UIDs/image pins remain exact. Old manager/dashboard
restart counts remain 4/2; original seed init retry count advances 261→276.
Full Pod status exactness and historical zero-restart remain FAIL. Docker settings,
disk size, default kubeconfig/context, three unrelated tracked edits and three
known other worktree identities remain exact. The earlier scoped financial
projection named outcomeExecution and missed verificationExecution; the broader
comparison corrects that observer limitation.

Returned manifest metadata is complete. The bounded GSD helper first blocks the
sole untracked SUMMARY; its bytes are preserved privately and in the parent before
only the original is removed. The helper then reports merged_removed for exactly
worktree-agent-261007-qdh at base 0c4d897d. Other worktrees remain untouched.
The reader Pod is retired using UID 3aaced14-16fe-487d-a7d1-cfc5a05e06ee as an API
deletion precondition after native exports. Candidate node/namespace/PVCs/images,
immutable build/native archives and cache/backup remain for the next diagnosis.

Public evidence: stage-host-backed-candidate-runtime-20261007.json and its actual
CDP browser observer. Qualification/history/short matrix and checkpoint next work
are updated. This quick delivery is complete with a failed acceptance result;
full A02, representative coding, A01–A19/adoption and the original goal remain open.

A later main observer startup recheck exits 1 on the owned Chrome debugger’s original
5-second timeout before any context is created. The separate earlier 43 main / 24
artifact PASS records remain retained; browser-session reliability is unqualified.
Only exact task-owned browser/port-forward listeners are retired after evidence.
