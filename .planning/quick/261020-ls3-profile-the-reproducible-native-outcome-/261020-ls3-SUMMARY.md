---
phase: quick-261020-ls3
plan: "01"
subsystem: testing
tags: [race, cpu-profile, runtime-trace, native-observation, outcome-admission]
requires:
  - phase: quick-261020-kfn
    provides: Preserved full-race outcomes and real-clock admission-headroom failure
provides:
  - One unchanged selected race-test outcome with CPU, block and syscall/sync/scheduler trace profiles
  - Source-bound function attribution and explicit post-request timing limits
  - Authenticated private handoff with preserved state and process closure
affects: [race-qualification, native-read-performance, outcome-admission]
tech-stack:
  added: []
  patterns: [One finite profile attempt, independent source equality for parent-root cache reuse]
key-files:
  created:
    - .planning/quick/261020-ls3-profile-the-reproducible-native-outcome-/261020-ls3-SUMMARY.md
  modified: []
key-decisions:
  - Keep the unexpected selected-test PASS without repeating it to chase a failure
  - Attribute whole-test cumulative CPU to exact functions without assigning the full interval to RequestedAt
  - Preserve all clocks, worker coverage, grace, authority checks and independent native freshness boundaries
patterns-established:
  - CPU, block and runtime trace views distinguish active computation from aggregate goroutine delay
requirements-completed: [QUICK-NATIVE-OUTCOME-WALL-ATTRIBUTION]
duration: 12min
completed: 2026-10-20
---

# Quick 261020-ls3: Native outcome function profile

The single profiled acceptance test PASSED in 42.27 seconds. It did not reproduce the previous complete-group admission assertion failure. CPU, blocking and all three requested runtime-trace views are usable. This diagnostic identifies expensive native validation functions; it does not establish the post-RequestedAt duration or advance the complete race gate.

## Source and environment proof

Tested HEAD and immutable manifest expected_base are 199bb40e046d176769317eea6f66ebc1d470a319, branch worktree-agent-gsd-ls3. The authorized read-only command cwd was /Users/justinsearles/Projects/tide, using its existing race cache. All 4,203 tracked files except the three original protected dirty planning files matched owned-worktree inputs before and after execution. Both HEADs matched the manifest, owned tracked status was clean and root tracked status contained exactly those three original files. The actual dependency inventory covered 27 local package variants and 16 embedded files, compared Go files, testdata and module inputs, found no additional untracked/ignored Go inputs entering those packages and no module replacements. No source, test, clock, cap, assertion, lease or authority fence changed.

The reused guard was authenticated as SHA-256 5181f2eef5d678fe5f238d92b85d6ec3f7f4101aed20716b2474afa7c49428eb; the real Go TempDir control source was authenticated as 00b95a6840c13870bd26e402a1de46e9c57ddf8a132a4d486eddd127df73008b. An authentication shape error in the new helper was corrected before any Go command launched. The final helper and original guard remain private evidence.

Execution used installed Go1.26.3 darwin/amd64, native CGO/race support, installed Apple compiler and envtest assets, user501/GID20, GOMAXPROCS2, GOFLAGS -p=1, GOWORK off and existing offline caches. Separate owned TMPDIR/GOTMPDIR lived under the actual group20 user temporary root. The real testing.T.TempDir/setgid control passed once, exit0, 5.838 seconds. Input inventory exited0 in 9.619 seconds.

The previous full-group run used its owned worktree physical path; this selected profile used matching root inputs. Its unique temporary paths differ, and GOENV=off explicitly disabled persistent Go environment configuration. Recorded Go/CGO/compiler flags otherwise agree, apart from the source-local GOMOD path. This is an environment comparison, not a controlled attribution of the differing result.

## Exact attempt and outcome

    /usr/local/bin/go test -race -count=1 -v -json -timeout=20m \
      -run '^TestStageAcceptanceObservationDoesNotAcquireWriterLease$' \
      -cpuprofile=/tmp/tide-outcome-profile-20261020-ls3/cpu.pprof \
      -blockprofile=/tmp/tide-outcome-profile-20261020-ls3/block.pprof \
      -trace=/tmp/tide-outcome-profile-20261020-ls3/runtime.trace \
      -o /tmp/tide-outcome-profile-20261020-ls3/controller.test ./internal/controller

Exactly one top-level RUN and one PASS occurred, with no subtests, skip, assertion failure or DATA RACE report. Actual directly waited go exit was0, launcher wall109.238 seconds, selected test42.27 seconds and package46.034 seconds. Compilation/launch is separately recorded by the launcher-to-RUN interval in test-census.json. The original Go20-minute watchdog remained unchanged; the outer900-second guard did not fire. No retry, baseline overlay or second selected test ran.

All analysis commands used the retained exact binary, ran serially under the same cumulative guard and exited0. CPU/block -top and cumulative views plus go tool trace -pprof=syscall/sync/sched and corresponding pprof views are retained privately.

## Measured attribution

CPU profile duration is42.41 seconds, with41.74 sampled CPU-seconds. Flat samples include syscall.rawsyscalln11.50 seconds, opaque runtime._ExternalCode10.43 seconds and racecall2.81 seconds. Opaque external samples cannot all be assigned to a specific application function or exclusively to race instrumentation.

| Function | Cumulative sampled CPU seconds |
| --- | --- |
| StageReconciler.dispatchStageOutcomeWithLease | 14.01 |
| StageReconciler.verifyStageOutcomeDispatchInput | 9.97 |
| ReadOutcomeCheckInputArtifact | 9.40 |
| ReadTaskAcceptance | 8.33 |
| nativeObservationReferences | 5.63 |
| nativeObservation.check | 5.31 |
| OutcomeIntentWriter.Ensure | 2.71 |

These scopes overlap and must not be summed. Source follows dispatch input verification into retained subject/child validation and recursive Task acceptance proof. Native observations enumerate the reference catalog before reading and independently reread fresh objects/catalogs before success. That repeated native Git/filesystem validation is a concrete substantial whole-test cost.

Trace syscall delay totals2.74 seconds across events, including1.35 seconds in nativeObservationReferences and1.10 seconds in nativeObservation.check; these cumulative paths also overlap. Measured process waiting is0.16 seconds, which does not support a dominant subprocess-wait hypothesis for this capture. Child CPU/internals remain outside the parent CPU profile. Scheduler delay aggregates1.051 seconds.

Block delay totals164.54 seconds and trace synchronization delay164.43 seconds across goroutines. They predominantly reflect testing waits, profiler wakeable sleeps and the lease-renewer select. They are not a164-second critical path or additive elapsed components.

## Limits and next correction

There is no explicit RequestedAt event or trace region. The profile covers restored fixture work before that boundary, dispatch admission and later completion/accepted observation. The42.27-second whole-test duration cannot be called the post-request admission interval or directly compared with30-second headroom. CPU/block/trace and race overhead are unmeasured; no paired unprofiled rerun was performed. The current selected PASS neither fixes nor explains away earlier whole-group failures.

The evidence supports reviewing repeated native artifact validation and reference/object rereads in dispatch/binding for redundant work inside one bounded synchronous read-only observation. Any separate correction must preserve independent fresh checks at writer/binder and authority boundaries, mutable API checks, recursive path/inventory conflict obligations, original clocks and all budgets. This capture does not identify a safe deletion of a freshness check. A focused invariant regression and unchanged-budget proof remain necessary.

The full A01–A19, independent different-depth concurrency, complete full-race/native coverage, browser/session/growing streams/accessibility and representative coding goal remains open. No adoption criterion advances from this measurement.

## Resource and preservation evidence

Private packet: /tmp/tide-outcome-profile-20261020-ls3. Handoff: /tmp/tide-outcome-profile-20261020-ls3/handoff.json. Evidence includes source-inputs.json, all actual process receipts, raw JSONL, CPU/block/trace profiles, derived profiles/views, test-census.json, diagnosis.json and closure-verification.json. Native profiles and unsanitized paths remain private.

One cumulative4GiB allocation allowance with512MiB closure reserve and host floor8,275,640,320 bytes covered inventory, control, capture and serial analysis. Peak new allocation was740,372,480 bytes; no capacity/wall stop occurred. Existing caches were preserved. Only newly owned reproducible test/compiler temporary trees were retired after all owned process groups and discovered PIDs were absent. Descendant exit codes remain UNKNOWN unless directly waited. All nine protected file records and three unrelated worktree HEADs were reverified, including original three planning files at0600 and tool identities/mtimes. No Docker, Kind, image or default configuration action occurred.

No task source commit was needed: the only repository artifact is this exact uncommitted SUMMARY for parent rescue and manifest-scoped SDK integration. Parent owns durable documentation and STATE closure.

## Self-Check

PASS: one selected attempt and its actual outcome are retained. CPU/block and syscall/sync/scheduler trace profiles parsed successfully. Source equality, process closure, protected state and authenticated private witnesses were verified. This check covers diagnostic artifact integrity only.
