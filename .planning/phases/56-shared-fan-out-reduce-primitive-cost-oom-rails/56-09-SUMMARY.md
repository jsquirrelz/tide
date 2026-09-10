---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 09
subsystem: testing
tags: [kind, ginkgo, tidepool, fanout, quorum, wave-cap, stub-subagent]

# Dependency graph
requires:
  - phase: 56-06
    provides: tidepool.go quorum/judge reduce execution classes (dispatchTidepoolReduce, succeedTidepoolQuorum, failTidepoolGroup)
  - phase: 56-08
    provides: dashboard tidepool hull/badge rendering (not exercised by Task 1; consumed by Task 2's screenshot evidence)
provides:
  - "Layer B kind ceiling scenario (tidepool_ceiling_test.go) exercising the full config-declared tidepool mechanical path under a low aggregate cap, with stub-subagent siblings and zero API spend"
affects: [56-10, future FAN-03/04/05 wider-shape phases, phase verification/VERIFICATION.md for phase 56]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Deterministic cap-hold proof via wait-for-signal stub-subagent mode + an explicit release-signal writer Job (generalizes chaos_resume_test.go's writeChaosReleaseSignals to an arbitrary UID set), avoiding any reliance on incidental completion timing"
    - "Per-Project Spec.Fanout.AggregateCap override used in place of a second helm release/upgrade to reach a low aggregate cap for a single spec, keeping the shared suite's \"tide\" release untouched for every other spec"

key-files:
  created: [test/integration/kind/tidepool_ceiling_test.go]
  modified: []

key-decisions:
  - "Used Project.Spec.Fanout.AggregateCap=4 (the documented D-12 per-Project override in ResolveTidepoolRails) instead of the plan's illustrative `helm --set fanout.defaults.aggregateCap=4` — reaches the identical resolved TidepoolRails.AggregateCap=4 without a second helm install against the shared kind cluster, and leaves the chart-wide default (10) untouched for every other spec in the suite."
  - "Did not add a test/integration/kind/testdata/ fixture — the scenario is built entirely from the existing typed fixture builders (newStubProject/newStubMilestone/newStubPhase/newStubPlan/newStubTask + two new local functional options), matching the newer typed-builder convention already used by wave_test.go/caps_test.go/chaos_resume_test.go rather than hand-authored YAML."
  - "Chose wait-for-signal (not success/hang) for both groups' siblings so group-a's non-terminal occupancy — and therefore group-b's hold — is driven by an explicit release signal, not incidental stub-subagent completion timing."

requirements-completed: []  # FAN-02 NOT complete — Task 2 (D-14.1 live-proof checkpoint) has not run. See "Task 2 Status" below.

# Metrics
duration: N/A (Task 1 only; Task 2 is a separate operator-run checkpoint)
completed: 2026-07-23
---

# Phase 56 Plan 09 Task 1: Layer B kind ceiling scenario Summary

**Added `tidepool_ceiling_test.go`: a Ginkgo Layer B kind scenario driving two config-declared tidepool groups (n=3/n=2, quorum reduce) under a Project-scoped aggregate cap of 4, proving the wave-cap hold engages/clears and both quorum reduces converge with zero reduce Jobs — compiles clean (`go vet` + `go test -c`), not yet run live.**

## Performance

- **Tasks:** 1 of 2 completed (Task 1 only, per explicit scope limit — see below)
- **Files modified:** 1 created

## Scope of this SUMMARY

This plan (56-09) has two tasks:

1. **Task 1** (`type="auto"`, this SUMMARY's subject): author + commit the Layer B kind ceiling test file. **DONE.**
2. **Task 2** (`type="checkpoint:human-verify"`, gate=`blocking`): stand up a fresh kind cluster, install the chart, run the scenario via `make test-int`, capture live evidence (resource samples, restart counts, dashboard screenshot) under `56-09-ceiling-proof/`, and record operator approval. **NOT EXECUTED — see "Task 2 Status" below.**

This executor was explicitly scoped to Task 1 only. No kind cluster was stood up, no chart was deployed, and `make test-int` was not run as part of this work.

## Accomplishments

- Authored `test/integration/kind/tidepool_ceiling_test.go`: two config-declared tidepool groups (`group-a` n=3 quorum minSuccess=2, `group-b` n=2 quorum minSuccess=2) sharing a Project with `Spec.Fanout.AggregateCap=4`.
- Scenario asserts, in order: group-a's 3 siblings materialize with correct D-15 labels (group/role/index) and dispatch (Running) under the cap; group-b's 2 siblings materialize, then HOLD with `ConditionTidepoolWaveCapHeld=True` and create **zero** Jobs (asserted both as an `Eventually` transition and a `Consistently` window, not just an end-state snapshot); releasing group-a via an explicit signal file drives it to `Succeeded` and its quorum reduce converges `Succeeded` with **zero** reduce Jobs; group-b's hold then clears (`Reason=TidepoolWaveCapCleared`) and its siblings dispatch; releasing group-b drives the same convergence; each group stamps exactly one `LabelTidepoolWinner="true"` sibling; the parent Plan (`ceiling-plan`) reaches `Succeeded` only once both reduce CRs are terminal.
- Verified compilation: `go vet ./test/integration/kind/` (exit 0) and `go test -c -o /dev/null ./test/integration/kind/` (exit 0, full test binary link). `gofmt -l` clean after one alignment fix.

## Task Commits

1. **Task 1: Layer B kind scenario — tidepool at the cap with stub siblings** - `88b65023` (test)

_No plan-metadata commit yet — that lands with the phase/plan-level docs commit once Task 2 also completes; per this executor's explicit instructions, STATE.md/ROADMAP.md are not touched here._

## Files Created/Modified

- `test/integration/kind/tidepool_ceiling_test.go` - Ginkgo Layer B spec (476 lines): fixtures, hold/clear/convergence assertions, and local helpers (`withFanoutAggregateCap`, `withTidepool`, release-signal writer, Job/label/condition readers).

## Decisions Made

- **Aggregate-cap mechanism:** used `Project.Spec.Fanout.AggregateCap=4` (the D-12 per-Project override `ResolveTidepoolRails` resolves ahead of the chart env default) rather than the plan's illustrative `helm --set fanout.defaults.aggregateCap=4`. Both reach the identical resolved `TidepoolRails{AggregateCap: 4}` the reconciler consumes; the Project-scoped route avoids a second helm install/upgrade against the shared suite cluster and keeps the chart-wide default (10) untouched for every other spec sharing the "tide" release. This is a Task-1-scoped implementation choice, not a plan deviation requiring a checkpoint — the plan's acceptance criteria constrain observable behavior (cap engaged/cleared, zero-Job reduce), not the specific mechanism for configuring the cap value.
- **No new testdata/ fixture:** the scenario is built entirely from typed Go fixture builders (matching the established convention in `wave_test.go`/`caps_test.go`/`chaos_resume_test.go`), so no YAML fixture was added under `test/integration/kind/testdata/`. The plan's file list named that directory as a possible location ("any fixture yaml"); none was needed.
- **Deterministic hold/clear sequencing:** both groups' siblings use the `wait-for-signal` stub-subagent test mode (`cmd/stub-subagent/main.go:dispatchWaitForSignal`), released via a purpose-built busybox writer Job that touches `/workspace/envelopes/{uid}/release` for an arbitrary UID set — generalizing `chaos_resume_test.go`'s `writeChaosReleaseSignals` (which is hardcoded to two named tasks/one project) rather than modifying that file. This makes group-a's occupancy of the cap, and group-b's subsequent hold, fully deterministic instead of racing incidental `success`-mode completion timing.

## Deviations from Plan

None requiring Rule 1-4 handling. The two implementation choices above (aggregate-cap mechanism, no testdata fixture) are within Task 1's normal authoring latitude — they satisfy the plan's stated `<behavior>` and `<acceptance_criteria>` exactly, just via a different (simpler, more isolated) mechanism than the plan's "e.g." illustration.

**Verify-command discrepancy (documented, not a defect introduced here):** the plan's `<verify><automated>` line is `go vet ./test/integration/kind/ && go build ./test/integration/kind/`. Plain `go build ./test/integration/kind/` fails with `no non-test Go files` — but this is a **pre-existing, package-wide condition** unrelated to this change (confirmed via `git stash` before authoring: the same command fails identically on the prior HEAD, since every file in this package is a `_test.go` file). `go vet` (which does compile test files) passes clean, and `go test -c -o /dev/null ./test/integration/kind/` (an explicit compile-only test-binary link) also passes clean — this is the correct compile-verification proxy for a test-only package, and matches what `make test-int` actually runs (`go test ./test/integration/kind/...`, never a plain `go build`, per `Makefile:149/162`).

## Issues Encountered

None. One `gofmt` alignment fix applied to the `const` block before committing (const-block column alignment shifted after adding a comment on one line); re-ran `gofmt -l` clean afterward.

## Task 2 Status

**PENDING — operator live-run checkpoint (not executed by this agent).**

Task 2 (`type="checkpoint:human-verify"`, `gate="blocking"`) requires standing up a fresh kind cluster per the constrained-VM recipe, installing the chart, running the ceiling scenario authored here via `make test-int` (or a focused invocation), and capturing live evidence — `kubectl top nodes/pods` samples, manager pod restart count, apiserver health, manager-log reconcile behavior, and a dashboard screenshot — under `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-09-ceiling-proof/`, plus running `make lint` and the `TestExamplesSubagentImagePins` kind go-test in-phase. This executor was explicitly scoped to Task 1 only and did **not**:

- stand up or delete any kind cluster
- install or upgrade the Helm chart
- run `make test-int`, `make lint`, or any focused Go test invocation
- write anything under `56-09-ceiling-proof/`

**FAN-02 requirement remains incomplete** until Task 2 runs and an operator records "approved" against the live evidence. `requirements-completed` in this SUMMARY's frontmatter is intentionally empty for that reason — do not mark FAN-02 complete in REQUIREMENTS.md until Task 2 closes.

## User Setup Required

None - no external service configuration required for Task 1.

## Next Phase Readiness

- The ceiling scenario exists, compiles, and is ready to run on a live kind cluster.
- Task 2 must be dispatched next (as its own checkpoint continuation) to produce the live SC4 zero-spend evidence and operator approval this plan's `<success_criteria>` requires before 56-09 can be considered closed.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Task 1 completed: 2026-07-23*

## Self-Check: PASSED

- FOUND: test/integration/kind/tidepool_ceiling_test.go
- FOUND: .planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-09-SUMMARY.md
- FOUND: commit 88b65023 (git log --oneline --all)
