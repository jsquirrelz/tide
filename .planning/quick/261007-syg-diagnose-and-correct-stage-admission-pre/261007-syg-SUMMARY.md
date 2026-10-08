---
phase: quick
plan: 261007-syg
executor: /root/gsd_kind_storage_executor
status: complete
requirements-completed: []
---

# Stage outcome retained preparation source work

Tasks 1–2 were executor-owned; parent review, integration and Task 3 are complete. This is source evidence, not live A02 acceptance. The retained 13-second executor gap, original root no-worker Unknown charge and different-depth concurrency gap remain unqualified. The later CPU profile does not establish earlier executor causation.

## Ownership

- Agent: `/root/gsd_kind_storage_executor`
- Worktree: `/Users/justinsearles/Projects/tide/.worktrees/agent-261007-syg`
- Branch: `worktree-agent-261007-syg`
- Expected base: `a8457faf0d5575bef49d12852fb1085af47a8b12`
- Baseline production source: `890cc0615c45bcf99b01f0d7c6f24b8cf8a717dd`
- Private packet/ownership manifest: `/tmp/tide-stage-admission-20261008/worktree-manifest.json`
- Private diagnosis: `/tmp/tide-stage-admission-20261008/diagnosis-private.json`
- Normal-hook RED test commit: `0c8163cfdd1bf4592bde78173d54de84602401de`
- Normal-hook GREEN source/test commit: `4e5185dddd6ba7b079d7dc6844fa4df11dcb16e1`
- Complete private source-gate receipt: `/tmp/tide-stage-admission-20261008/gates-private.json`
- Exact final source aggregate SHA-256: `7f618e853ad781269d80b5acd4437704d55a86b7588189bef00a27cae5f15cf8`

## Measured diagnosis and correction

An unchanged retained intent previously reran the complete current preparation input four times through initial preparation, no-write intent-writer checks and no-write loop-writer checks. Every pass included two workspace reads. Actual new/regression cases retain the baseline failures before the focused source correction.

| Fixture | Baseline API gets | Candidate API gets | Baseline counted native traversals | Candidate counted native traversals | Workspace gets |
| --- | ---: | ---: | ---: | ---: | --- |
| Public accepted-child fixture | 466 | 89 | 341 / 49 unique objects | 49 / 49 unique objects | 8 → 2 |
| Original 1 Project / 4 Stage / 3 Task root | 1,436 | 254 | 937 / 124 unique objects | 124 / 124 unique objects | 8 → 2 |

The private original corpus copies snapshot `00554.json` and the fenced immutable native export, with 72 native references. Provenance hashes and exact source paths are retained in `retained-root-fixture/provenance.json`. Only fake, newly owned local credential/PVC identities are supplied; no provider traffic or runtime mutation is possible. The temporary private Go adapter is retired from the worktree and retained in the packet.

The production change is confined to `internal/controller/stage_outcome_preparation.go`. Existing intent and existing authenticated initial loop use one fresh synchronous read-only dispatch-input observation and current owner/lease fences. Only genuinely missing loop membership falls back to the original full checked writer path. Corrupted loops and inputs fail closed. First creation, financial reservation/claim, Job build/create/bind/start, common native/lease implementation, worker timeouts, windows, caps, conservative Unknown rules and log strings remain unchanged.

Counter work is not total filesystem I/O: the native counter counts initial validation traversals, and the API counter excludes List/background lease reads. Separate focused filesystem instrumentation proves final uncached reads still happen: public replay reopens 48 loose objects plus the pack containing one original object; the original root reopens 123 loose objects plus its one original packed object. Both independently reread the filesystem reference catalog. Existing native byte-mutation/reference/cache-boundary regressions provide the complementary negative proofs.

The identical count-three benchmark command uses `-run '^$'`, exact benchmark names, `-benchmem`, `-benchtime=1x` and the original `-timeout=20m`. Original nested-root replay measured 7.55–7.59 seconds and 686–688 MB allocated; candidate initially measured 1.83–1.97 seconds and 186–187 MB. The identical final-source benchmark after linter cleanup measured 1.97–2.08 seconds and 186.5–187.1 MB, with the same deterministic work counts. Public replay measured 1.04–1.09 seconds / approximately 95 MB before, 0.22–0.25 seconds initially after, and 0.224–0.285 seconds / approximately 22 MB on final source. Timing/allocation support deterministic work counts; they do not prove deployed performance. Benchmark code/fixture provenance is retained privately.

## Safety and failures retained

Focused positives/negatives passed: current replay preserves the full original receipt; unavailable API, lost lease, changed child/owner/input, corrupt loop, mid-observation native catalog mutation and removed branch reject; actual removed-loop membership recovers through the unchanged writer without new input/clock/attempt/accounting; original suspended activation remains eligible and original full-worker cutoff checks remain held at every mutation phase. Baseline synthetic eligible activation already passed, so no routing bug or activation production correction is claimed. The original root corpus preserves the 480-second worker / 60-second grace / 720-second loop values; the synthetic activation case is controller composition evidence, not live root activation.

Historical probes remain inspectable: the first input-commit-count-only test passed and was insufficient; initial new tests/private adapter had compilation mistakes; a guessed API-call mutation happened before the observation and had an invalid expected rejection; initial filesystem instrumentation assumed all objects were loose and failed on authentic packed objects. The corrected native-boundary and mixed loose/packed measurement probes pass. No source safety check was removed to manufacture RED or GREEN.

Tools authenticate controller-gen 0.20.1, setup-envtest release-0.24, custom golangci-lint 2.11.4 with logcheck and copied original Kubernetes 1.36.0 assets. The unsupported symlink-cache query is retained before the authenticated owned-copy alternative. Original cached assets remain unchanged. The repository's linter has no total-work timeout by default; Go unit/protocol/API watchdogs remain 360 seconds / 20 minutes.

## Fresh gates and handoff

Tasks 1–2 implementation and affected-source verification passed parent review. Parent Task 3 is complete. No blanket race-suite PASS is claimed: the broader original race command failed and remains an explicit coverage limit.

| Fresh gate | Terminal exit | Executed results | Seconds |
| --- | ---: | --- | ---: |
| make lint-fix | 0 | zero remaining issues; one test-only promoted method cleanup | 597.6 |
| make test | 0 | 45 positive Go package groups; no Ginkgo selected by this unit tier | 244.0 |
| controller outcome protocol | 0 | 27 top-level / 90 subcases | 478.3 |
| controller outcome completion | 0 | 27 top-level / 92 subcases | 1,048.0 |
| controller Stage protocol | 0 | 61 top-level / 176 subcases | 263.5 |
| controller API | 0 | Ginkgo 458/458 passed; zero failed, pending or skipped; AfterSuite and plain Go exit passed | 937.2 |
| native Stage protocol | 0 | 293 top-level / 1,416 subcases | 765.2 |
| narrowly changed preparation race | 0 | four top-level / 10 subcases; zero data-race diagnostics | 275.1 |
| native/admission/cleanup lease race | 0 | 24 top-level / 33 subcases; zero data-race diagnostics | 279.2 |
| identical final-source benchmark | 0 | three public and three authentic original-root samples | 57.2 |

Every required fresh affected source gate has the same final source aggregate SHA-256, with no source changes after linter cleanup. The temporary private benchmark adapter authenticates separately and was retired before the commit; removing it restores that exact final aggregate. All original Go 360-second / 20-minute watchdogs remain unchanged, with heavy tiers sequential. Native Stage coverage ran fresh because the existing observation is newly used; 408 common observation/lease, Task, budget and unchanged dispatch/completion files authenticate against the exact base. Conditional controller Task and financial tiers retain unchanged source provenance; fresh unit, outcome, API and native Stage coverage are listed explicitly rather than claiming those two separate commands ran.

The first broader race command (`race-controller-preparation`) terminated exit 1 after 683.4 seconds. Its expiry setup, enabled/disabled pending-activation setups and after-creation-intent/after-binding deadline phases failed at the unchanged full-worker-window fence. Changed retained-intent read/fence/missing-loop and native mutation cases passed within that failing run, with zero data-race diagnostics. The authentic synthetic policy has a 120-second original loop, 30-second worker and 60-second grace, leaving 30 seconds of real-clock setup slack. The original expiry helper injects its test clock only after initial dispatch. An isolated exact-base archive authenticated 4,110 Git blobs; its unchanged same expiry test under race also failed at the identical original-window fence after 36.7 seconds (comparison gate exit 1, total 115.9 seconds). This reproduces only that baseline expiry setup failure. The other broader failed subcases were not independently baseline-reproduced and remain failed race coverage, even though every original phase passed fresh without race. No fixture/helper clock, cap or production source was changed to make this command green. Parent explicitly authorized the separate narrower affected-source and native/lease race gates after that retained comparison; their terminal results are above.

The GREEN normal-hook commit includes only the focused production preparation correction and additional safety tests. The earlier RED commit includes the discriminating work regression and bounded fixture/benchmark test support. Total changed files against the expected base are exactly:

- `internal/controller/stage_outcome_preparation.go`
- `internal/controller/stage_outcome_preparation_test.go`
- `internal/controller/stage_outcome_dispatch_observation_test.go`

The full private manifest inventories 27 terminal gate handles and every authoritative tool session, including failed probes. The final process check found no running process matching this task's exact worktree/packet markers; owned API envtest cleanup passed. No observer, watcher or watchdog remains alive. The private source/benchmark/unchanged-boundary/terminal-process receipts remain in the owned packet. The worktree stays attached to its exact owned branch, with only this SUMMARY uncommitted; no cleanup was performed. No docs/STATE/history/private artifacts were committed and no deployment, Docker, kubecontext or paid provider action was taken. Parent owns independent review, preservation evidence, integration and the next canonical changed-manager build / unchanged bounded A02 runtime case.

## Parent review and integration — 2026-10-08 UTC

The parent independently reviewed all 46 added production lines, existing read-only dispatch/native boundaries, original checked-writer fallback and all added test cases. Gate logs authenticate by SHA-256; the exact 1,174 committed Go/module/Makefile input aggregate matches final mandatory gate source. All 408 unchanged shared/Task/financial/dispatch/completion inputs were rehashed against both current files and exact Git base. Native Stage coverage has 294 selected top-level tests: 293 passed and one optional actual Python worker-wire test skipped; 1,416 subcases passed. The broader race command remains FAIL; only its expiry setup failure was reproduced on baseline. No blanket race or live acceptance claim is made.

Source commits merged normally as `483b92b36654e89d00806707511c695d6c6d8820`. The workflow helper used one exact returned manifest entry and reported `merged_removed`; only this executor worktree/branch was retired. The original uncommitted executor SUMMARY is preserved byte-for-byte privately. Other worktree identities and the three unrelated tracked dirty-file hashes remain exact. A fresh read-only retained-cluster check revalidated all 94 specs/every non-condition status and all 39 accepted conditions. Docker settings, default kubeconfig bytes and default context remain exact. Parent-owned process inspection found no active source-task processes. No runtime writes, Docker actions or paid calls occurred.

Public evidence: [stage-admission-preparation-source-20261008.json](../../../docs/design/tide-reimagined/evidence/stage-admission-preparation-source-20261008.json). Private source/probe/benchmark/baseline archives remain retained. Planned activation correction was narrowed because unchanged baseline eligible activation already passed: only measured existing-intent preparation changed. Initial counted traversal metrics exclude the independently observed final uncached loose/packed-object and catalog reads.

Next delivery: canonical changed-manager build from exact clean committed source under original build/storage bounds, guarded import into the existing host-backed node, fresh unchanged bounded A02 and actual deployed Workbench correlation. The prior 13-second gap/root Unknown/24 fixture cents/280 tokens remains FAIL. Source performance is proven only on the replay. Different-depth concurrency, full A01–A19, browser/session reliability and representative real coding remain open; the full adoption goal is active.
