---
phase: quick
plan: 261019-uix
subsystem: controller
tags: [admission, timing, isolation, native-evidence]
requires: []
provides:
  - Default-inert admission timing across four real dispatch roles
  - Two accepted isolated finite native runs with complete history and finance
  - Corrected and validated safe timing capture across all24operations
affects: [local-runtime-qualification]
tech-stack:
  added: []
  patterns: [context-scoped observer, private explicit target, compiled reader binding]
key-files:
  created:
    - internal/controller/stage_admission_timing.go
    - internal/stage/admission_timing.go
    - scripts/stage-cpu-comparison/isolated.py
    - scripts/stage-cpu-comparison/test_isolated.py
    - test/qualification/stagecpu/nativeaudit/source_binding_test.go
    - docs/design/tide-reimagined/evidence/stage-isolated-admission-20261020.json
  modified:
    - internal/stage/admission_session.go
    - internal/stage/native_observation.go
    - test/qualification/stagecpu/nativeaudit/audit.go
    - cmd/tide-stage-audit/main.go
key-decisions:
  - Explicit user authority permits necessary reversible local resource stops
  - Existing debug verbosity opts in without a new manager flag or chart change
  - Compiled source/image binding retains all seven original authority hashes
  - Failed timing capture remains unchanged; a distinct finite run validates its tested correction
requirements-completed: []
duration: 154.5min
completed: 2026-10-20
status: complete
---

# Quick261019-uix: isolated admission qualification

**Both finite native runs accept join, root and Project; the corrected run also captures all24 timing operations. Full adoption remains incomplete.**

## Source and ownership

The original creation base is`522821333da1130ace0d2725ea851806ee212f84`. Planner PLAN commits are`52282133` and parent binding amendment`7d09101d`. Executor RED`2f827a1b` and implementation`e88a060e` integrate through SDK merge`fd8fc462`; parent reader/adapter commits are`b50eecf3` and`fc6f4f2a`. No optional agent or additional init/planner/checker cycle occurs. Parent owns all runtime actions.

Exact executor SUMMARY is rescued before cleanup:10,119bytes/SHA`26bacf51c123667845fae1215ba8fcae030ff70448d85f9cba1998e1530d1f5d`, retained privately at/tmp/tide-isolated-admission-20261020/executor-SUMMARY-original.md. Authenticated handoff SHA is`5e22bad3dfd20fdc3359d184d3466ebd9c93d603b93697f129ce89d900e2294b`. SDK first refuses its uncommitted SUMMARY; only its exact rescued original is removed. A sandbox ORIG_HEAD lock failure is resolved by scoped escalation. Final nested`ok:true`, one`merged_removed`, no pending entry removes only the original manifest's owned path/branch; the original base is not rewritten.

## Resource isolation and build

The user explicitly authorized “Proceed. Stop any resources in Docker/kind you deem necessary.” All three old Kind nodes and the paused builder are stopped; minikube was already stopped. IDs, images, mounts, volumes and restart policies remain preserved. A first mount-list-order assertion fails after one stop; set comparison independently verifies preservation, with that direct stop receipt remaining UNKNOWN. No retained resource is deleted or pruned; restart recipes are retained and not executed.

Authenticated local OCI/Docker archives preserve all support images. The old node lacks one compressed BusyBox layer; its failed export is retained and the same config/RootFS is recovered from resident host Docker without a download. Docker rejects digest RepoTags in the manager-base archive; metadata-only tag adaptation preserves every hashed blob. A fresh host-backed6GiB filesystem avoids filling Docker's internal disk. The initial wrapper omits`/sbin/init` and fails before Kubernetes or fixture admission; logs/container remain. The corrected distinct cluster boots with4CPU/6GiB verified before init and in actual cgroups.

Application source is the committed`fc6f4f2a` archive. The initial selected archive omits local`pkg` imports and fails; the corrected archive verifies all28 local production imports. Manager binary SHA`6e11d67aca3c053a8a85e08502172257e1acfbf8e5049463faf8e1c369c4b24f` is authenticated inside every selected image layer. Actual manager digest is`cce04d84a3e24b0b4fc1b8c465e3f98e2eac0dfa1190f30785e31179ece42c95`; config ID`e6dd47bcfb415b6c1a335e4c51d3962f3859bfcb8c7f8120c6e7106f4e98296f`. The canonical alias is added from the actual hashed containerd target, then verified through CRI. The reader binary SHA`3f8473b6514dd6df1c85de64417350b333fe20ebc4ca3af674c27860d935c4e0` binds exactly that source/image while retaining all seven authority hashes. Wrong source/image/file CLI controls each exit1; genuine positive exits0.

## Actual qualification

Task2 RED fails at all four real dispatch entry points before instrumentation. All10 new timing tests pass; API23/23 and focused race43 top-level/64subcases pass with zero skips. Parent lint passes with zero issues after observed style corrections. Full Python/backend suite passes91/91, zero skips, including real native positives, material negatives, CAS reconstruction and ordinary CLI replay. Removing the ready-manager authentication guard makes its regression fail. A new Ready manager Pod/image is authenticated before each admission.

Required normal checks remain unqualified. Executor make-test stops at its4GiB closure reserve after observing permission failures; it does not complete. Parent normal make-test completes after658.988seconds:44 packages pass, dashboard API/import CLI fail shared-permission/setgid checks. Nativeaudit passes in130.960seconds with81.5% statement coverage. Existing native/composition fixture and historical full-race failures remain unwaived. Installed tools are not replaced; the previously lost original linter remains unrecovered, distinct from the preserved compatible baseline.

## Runtime and measurement

The first run's original window passes authority/history/finance/temporal, join/root/Project and15 settled roles in839.472seconds:4planners,3executors,4checks,4outcomes,15 simulated cents/300tokens. Independent workers overlap25seconds. Its numeric-only timing parser fails on the real ISO logger timestamps; primary timing capture remains INCOMPLETE. Same-window and separately labelled post-window safe observations do not promote it.

Four parser controls pass after a meaningful ISO-format RED. Canonical quiet passes before scaling the first fixture's four support deployments to zero, preserving its data. A distinct namespace/Project validates the corrected parser with unchanged300-second setup,2400-second observer, caps, pools, prices, reserves and worker rules. Native acceptance passes in936.133seconds with the same15-role/15c/300token totals. Independent workers overlap9seconds;41batches preserve4,314 safe records across all24operations and four roles. Both direct coordinators exit0; original failures and clocks are retained.

Parent independently verifies35/39 phase archives, reconstructs accepted native bytes and reproduces both exact accepted results through the ordinary CLI. Validation independent claim→Pod times are5/7seconds; first-run values11/21seconds. Prior shared-node values231–233seconds are observational comparison only. Outcome admission remains expensive:90.856seconds maximum total,43.919seconds binding and30.994seconds preparation. Inclusive nested/concurrent durations are non-additive elapsed time, not server CPU. No semantic optimization, authority bypass or CPU-only attribution occurs; a matched CPU experiment is not needed for this scoped result.

## Preservation and remaining work

All nine protected byte/mode/symlink records, applicable tool mtimes and three unrelated worktree heads verify. Default kubeconfig and Docker Desktop settings remain unchanged. Five original containers remain stopped and preserved; the accepted validation namespace remains available on`tide-isolated-uix-20261020-r1`. Every recorded direct check is terminal; unobserved descendant exits remain UNKNOWN. No blanket historical/process preservation is inferred.

[Durable evidence](../../../docs/design/tide-reimagined/evidence/stage-isolated-admission-20261020.json) records exact targets, image/source hashes, canonical results, timing statistics, invariants and private proof references. Genuine different-depth work, complete A01–A19, accepted browser/session/growing streams/accessibility, representative coding and all unwaived gates remain open. No complete acceptance ID or full goal is marked achieved.

## Self-Check: PASSED

Scoped files and commits exist, including `internal/controller/stage_admission_timing.go` and `scripts/stage-cpu-comparison/isolated.py`. Both accepted results replay exactly from verified CAS bytes; source/reader/image bindings and preservation checks pass.
