---
phase: quick-261020-m9s
plan: "01"
subsystem: testing
tags: [linux, race, outcome-admission, ext4, qualification]
requires:
  - phase: quick-261020-ls3
    provides: Preserved Darwin profile and unqualified admission timing boundary
provides:
  - Actual nonroot Linux ext4 TempDir and setgid control PASS
  - One unchanged Linux acceptance reference with authenticated assertion failure
  - Explicit full-group NOT RUN dispositions and preserved source/resource closure
affects: [race-qualification, native-read-performance, outcome-admission]
tech-stack:
  added: []
  patterns: [Pinned offline Linux worker, independently waited Go exit, cumulative host-backed accounting]
key-files:
  created:
    - .planning/quick/261020-m9s-qualify-the-complete-stage-race-groups-o/261020-m9s-SUMMARY.md
  modified: []
key-decisions:
  - Stop before both complete groups when the original focused reference fails
  - Preserve launcher and probe defects separately from the genuine application assertion
  - Preserve clocks, caps, worker coverage, Job grace and every authority fence
patterns-established:
  - Linux ext4 reproduces the original admission-headroom rejection after filesystem control succeeds
requirements-completed: []
duration: 27min
completed: 2026-10-20
---

# Quick 261020-m9s: Linux Stage race qualification

The real nonroot Linux filesystem control PASSED. The single acceptance reference FAILED after 31.09 seconds with “verification loop remaining duration cannot contain original worker and Job grace.” Docker and inside-Go both exited 1. The required fail-stop prevented inventories and both complete race groups from running. This task does not qualify the full race gate.

## Source and execution boundary

Actual tested HEAD and immutable manifest expected_base remain 8288821f9b32391ef4acfe9cc4ec0e2389790f90 on worktree-agent-gsd-m9s. The executor did not fast-forward, edit application/tests or modify its manifest. All 4,209 tracked inputs were hashed before the reference and rehashed unchanged before SUMMARY creation, including selected embedded templates/rules and module inputs. Initial difference from planning HEAD 27dfc13c is only the original PLAN. Parent-only PLAN amendments explicitly authorized two distinct helper corrections; reviewed hashes b598d6a0564c921ba87245e89fa26458fe0f8889eadc6889506a4621eb1e99e0 and 25c771d83f238143d6e81ff18bdaec8f4e04609644ca6b5422e90660114e91c1 are retained separately. No dependency install, network fetch, replacement module, overlay, narrowed full-group substitute, altered clock/assertion or source optimization occurred.

Pinned Go image sha256:dce756aef3eacf18000abe0a7317dbd3d7a598b1670aaa17fe85cf46c66e11b9 provides Go 1.26.3 linux/amd64 and GCC. Worker r2 is 83cbe1161cd1616957126d5b40d136c7fe0fccdb6304b8a8c2171f6d5e6c6910, configured 2CPU/3GiB with memory-swap equal memory, no network and read-only root/source/common Git/module cache. Restricted bootstrap capabilities sufficed; no privileged fallback ran. The owned 6GiB backing file was formatted once with the cached pinned Kind image. Its UUID is 3bc7a939-d6c4-4b31-9de4-3d961d1ba9e0; the dynamically selected loop6 backing/UUID were checked before mounting and again before detaching.

Every compiler/test ran as UID 501/GID 20, cleared supplementary groups, zero effective/permitted/bounding/inheritable/ambient capabilities and no-new-privs. Dedicated HOME/cache/build/test temporary paths were on the new ext4. GOENV/GOWORK off, installed local toolchain, GOPROXY/GOSUMDB off, CGO_ENABLED=1, GOMAXPROCS=2 and GOFLAGS -p=1 were explicit; no inherited GORACE or TIDE diagnostics entered the clean environment. Preflight read-only go version metadata was invoked by bootstrap root; this is disclosed separately from nonroot compiler/test execution. No Darwin envtest binary was supplied: the selected plain Stage/Native tests exclude TestControllers. Six Native fixtures were inspected and do not require envtest; runtime inventories were not reached.

## Preserved setup defects and reviewed corrections

The initial restricted bootstrap rejected losetup's literal “/dev/loop6 (lost)” path before attachment. A distinct bootstrap normalized only that exact suffix and then validated the numeric device, major7, exact backing and UUID. The exited initial container/helper remain retained.

The first actual control capture was INCOMPLETE: setsid without --wait detached from Docker exec; the client exited 0 before the inside-Go command exited 141 after its output pipe closed. No terminal assertion output survived. The coordinator's exit-file read then failed, leaving an interval without continuous resource sampling. That guard limitation remains explicit; no complete peak claim is made for that interval. The initial filesystem was flushed/unmounted, loop detached and worker stopped before root review.

Root authorized corrected-wait with setsid --wait, a separate retained inside-output log, a distinctly named worker and idempotent bootstrap on the same retained UUID. The client and inside-Go both exited 1 with full terminal output in 6.195 seconds. Its helper incorrectly required TempDir beneath /work/data/tmp, whereas actual Go 1.26 testing.T.TempDir used GOTMPDIR=/work/data/gotmp. That early probe assertion did not test the later filesystem/setgid obligations. No reference or broad test ran in that attempt.

Root reviewed that specific helper error and authorized one corrected-probe. Its helper resolves GOTMPDIR and real TempDir with filepath.EvalSymlinks, verifies the exact owned base and separator-prefixed descendant, and preserves every identity, GID20, chmod02770, ext4 magic and inherited child GID/setgid assertion. It PASSED once: actual client 0/inside-Go 0, 6.225 seconds, one terminal control PASS, no remaining process group. Earlier helpers, outputs and receipts were not overwritten. Partial compilation cache from the initial attempt was reused and remains charged to the whole-packet allowance.

## Exact reference and fail-stop

    /usr/local/go/bin/go test -race -count=1 -v -json -timeout=20m \
      ./internal/controller/... \
      -run '^TestStageAcceptanceObservationDoesNotAcquireWriterLease$'

Exactly one top-level RUN and FAIL occurred, with zero subtests, skips and DATA RACE reports. The terminal package FAIL is complete. Test duration 31.09 seconds, package 31.23 seconds and directly waited launcher 536.5445408909582 seconds distinguish the cold Linux compilation from the executed test. Actual Docker-client exit 1 equals the shell's directly waited Go exit 1; inside identity/PID/exit and raw output are retained. No guard or watchdog stop occurred. Observed process groups were empty after completion; unobserved descendant exit codes remain UNKNOWN.

The failing call is internal/controller/stage_acceptance_test.go:22, which enters approvedSyntheticStageOutcome → terminalSyntheticOutcome → configuredSyntheticOutcomeDispatch → configuredOutcomePreparation, then dispatches the outcome. The actual rejection predicate is internal/budget/stage_verification_loop.go:355–357: original worker seconds plus original Job grace exceed view.Remaining. internal/controller/stage_outcome_preparation.go:51 captures stageOutcomeNow immediately at OutcomeIntentWriter.Ensure after fixture restoration. No explicit RequestedAt runtime event or per-phase elapsed profile was captured here. The 31.09-second whole-test duration must not be presented as a measured post-request interval.

This reproduces the same original admission-headroom symptom on Linux/ext4 after the real setgid control passed. Darwin filesystem/setgid alone cannot explain all observations. Compilation, cgroup reclaim, platform and filesystem were not independently controlled interventions; no sole CPU/filesystem cause or safe freshness-check deletion is established. The next source investigation must measure elapsed admission work while preserving the original authority and budget boundaries.

Both full commands are NOT RUN because the required reference failed:

    go test -race -count=1 -v -json -timeout=20m ./internal/stage/...
    go test -race -count=1 -v -json -timeout=20m ./internal/controller/... -run '^Test(Stage|Native)'

Neither runtime inventory nor Go list platform-file metadata ran. Linux complete Outcome/Task/Native coverage, skips and platform differences remain unmeasured. Retained Darwin inventory counts 308/187 are context only. The raw empty-set difference calculation in platform-inventory-differences.json is explicitly superseded by platform-inventory-disposition.json as NOT MEASURED; it does not establish Linux omissions. Historical Darwin whole-group timeouts/failures and the isolated profiled PASS remain unchanged and unwaived. A01–A19, different-depth concurrency, browser/session/growing streams/accessibility and representative coding remain open.

## Resources and closure

The cumulative guard counted the entire original packet and allocated backing-file blocks once across all attempts; guest cache/build du was never added to the same backing allocation. The 4GiB allowance retained 512MiB closure reserve; host floor 8,275,640,320 bytes, distinct guest free floors 1,250,459,648 bytes and VM available-memory floor 805,306,368 bytes stayed unchanged. Continuous reference capture contains 103 samples. Peak sampled allocation 2,789,122,048 bytes; post-flush whole packet 2,790,285,312 bytes. Minimum observed host free 27,237,859,328 bytes, ext4 free 3,195,330,560 bytes, overlay free 3,383,451,648 bytes and VM MemAvailable 4,792,225,792 bytes exceeded their floors. Worker memory reclaim recorded 949 max events; oom/oom_kill/oom_group_kill were all 0. No resource stop or limit change occurred. The initial detached interval's missing continuous guard coverage is not repaired by these later measurements.

All owned Go groups were absent before flush/unmount. Only the recorded new loop6 association was detached; all five newly owned containers are stopped and retained. The original five competing containers remain stopped. The accepted node remains running with its exact original StartedAt 2026-10-20T03:13:45.986818695Z and 4CPU/6GiB limits. Nine protected records, including original three dirty planning files at 0600 and installed tool identities/mtimes/symlinks, plus three unrelated worktree HEADs match. Default kubeconfig, Docker settings, old resources and source are preserved. No pruning or cache/evidence deletion occurred.

Private packet: /tmp/tide-linux-race-20261020-m9s. Current evidence: corrected-probe/result-summary.json, focused-reference-census.json, diagnosis.json, closure-verification.json and the raw launch/output/inside-exit/process receipts. Corrected-wait and initial artifacts remain independently labeled. Root handoff: /tmp/tide-linux-race-20261020-m9s/handoff.json. Only this uncommitted SUMMARY changes the worktree; parent owns durable acceptance/STATE changes and rescue before manifest-scoped SDK cleanup. No task source commit was necessary.

## Self-Check

PASS: observed attempt outcomes, exact source, process closure, preserved state and authenticated private witnesses are retained. This check covers artifact integrity and safe closure only.
