---
phase: quick
plan: 261013-3cm
subsystem: infra
tags: [kubernetes, cgroup, cpu, read-only, diagnosis]
requires:
  - phase: quick261012-ux8
    provides: Complete synthetic callback count/timer qualification without production changes
provides:
  - Three matched current read-only cluster observations
  - Separately reviewable CPU-only fresh live experiment proposal
affects: [stage-adoption, runtime-qualification]
tech-stack:
  added: []
  patterns: [Serial bounded read probes with direct subprocess waits]
key-files:
  created:
    - docs/design/tide-reimagined/evidence/stage-cluster-read-diagnosis-20261013.json
  modified:
    - docs/design/tide-reimagined/current-acceptance.md
    - docs/design/tide-reimagined/adoption-record.md
    - docs/design/tide-reimagined/development-qualification.md
    - .planning/STATE.md
key-decisions:
  - Current near-continuous CPU throttling justifies a separately approved CPU-only fresh phase experiment
  - Current fast API and fixed native reads do not establish original dispatch causation
patterns-established: []
requirements-completed: []
duration: 42min
completed: 2026-10-13
---

# Quick 261013-3cm parent delivery

Tasks 1–3 complete for the read-only diagnostic. Full adoption remains incomplete.

PLAN commit: b3f0c7c55f3d86dcfbd647c8f2e20e21353f62cd. No executor or source merge commit exists.


<!-- quick261013-3cm:begin -->
## 2026-10-13 — current cluster reads and resource diagnosis

[Read diagnosis receipt](evidence/stage-cluster-read-diagnosis-20261013.json) records three serial rounds in 83.176 seconds. All 30 direct round probes exit 0 without timeouts. Actual Docker/cgroup limits are 2 CPU/3 GiB, despite Kubernetes advertising 12 CPU/8,026,120 KiB. CPU usage is 1.991/2.004/1.999 equivalents; 99.24%/100%/100% of periods throttle and CPU some-pressure occupies 53.34%/53.19%/49.08% of sampled intervals. These aggregate current observations include concurrent cluster and probe work; they do not establish original s7o causation or per-controller CPU.

Small API reads take 0.150–0.227 seconds, including startup/transport; fixed native filesystem reads take 0.225–0.241 seconds, including Docker exec. Three selected files retain identical metadata/hashes. No Git binary exists in the node, so decode, iterator and full native authority remain unmeasured. Controls cannot be subtracted as exact server latency. Memory ends at 93.2–93.8% of limit with no new max/OOM events or memory-pressure increase; IO some-pressure stays below 0.3%. Aggregate API metrics do not isolate individual probes.

Parent independently authenticates 116 proof files, seven handoff artifacts, 4,154 tracked source files against working bytes/Git, seven host tools and 65 loaded closure-helper modules; raw CPU/memory/pressure/IO/API delta arithmetic and all 66 direct wait receipts match. Three pre-existing dirty documents are preserved separately. Initial helper/sandbox/import/suffix errors and two parent review assertions remain recorded. The executed measurement helper lacks a contemporaneous launch hash: reconstructed prior bytes and current bytes are separately authenticated. Guest binaries/system libraries, earlier per-invocation module closures and descendant census are unavailable; guest/tool-shell/transient child exits remain UNKNOWN. No browser/proxy/forward or source tests ran.

Exact original executor SUMMARY SHA `203b4a8b82300ea37be939b4922016cb089ee92089e5ff7e07b4e4b9ea55d831` is rescued before cleanup. Original-manifest SDK reports actual exit 0, `ok:true`, one `merged_removed`, no pending entry; only the owned path/branch/registration disappears. Parent HEAD stays `b3f0c7c5`: there is no source merge commit. Nine protected byte/mode/symlink records and four tool mtimes, original result and three unrelated heads remain exact. Retained four object UIDs and paused builder match recorded closure; loop UUIDs were checked only at capability discovery. No whole native financial or unsupplied historical/browser preservation claim follows.

Next: prepare two fresh serial namespace/run fixtures at 2 CPU versus separately approved 4 CPU, memory held at 3 GiB, exact canonical source/compiler/images and unchanged original 2400-second clocks, caps, token minima, pool/worker rules and full 14-role assertions. Proposed node update is `docker update --cpus 4 tide-host-backed-20261007-control-plane`, followed by verified rollback to `--cpus 2`; no restart. This affects every workload on the retained node and requires separate explicit quota approval. Namespace isolation is not full cluster isolation. Compare measured dispatch phases and CPU pressure while independently requiring accepted overlap/join/root/Project/history/finance. Fast reads oppose a general transport/fixed-read stall; lower pressure alone will not qualify acceptance.

Original s7o runtime, required StageOutcome/full-Stage race failures and browser/session/live failures remain unresolved. Full A01–A19, different-depth concurrency, complete native finance/history and representative coding remain incomplete. No requirement completes in this diagnostic delivery.
<!-- quick261013-3cm:end -->

## Parent verification and issues

All raw counter/duration/coverage checks pass. Source working/Git hashes and exact protected records pass. One initial parent assertion incorrectly included the three dirty planning files in clean-source equality; another assumed a cgroup period of 100000 rather than the observed 200000. Both actual exits were 1 and remain transcribed in the private issue receipt. Corrected review checks independent dirty preservation and actual quota/period ratio. SDK cleanup runs once before any manual merge; none is needed. Original SUMMARY and proof hashes are retained in the public receipt. No source suites were repeated.

Initial SDK summary verification returned passed=false for an inline file list and late commit reference; corrected block file paths and explicit PLAN commit pass. Normal commit hooks preserved dirty file bytes but reset the three dirty planning file modes from0600 to0644, tripping the actual postcommit helper exit1 after commit exit0. Parent restored the exact original0600 modes and rechecked all protected fields.

## Self-Check: PASSED

Diagnostic artifacts, exact owned cleanup and scoped preservation checks pass. Full runtime, browser, required races and adoption obligations remain outstanding.
