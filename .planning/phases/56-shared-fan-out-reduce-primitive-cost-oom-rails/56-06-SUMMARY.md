---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 06
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, fan-out, reduce, quorum, failure-halt]

# Dependency graph
requires:
  - phase: 56-05
    provides: "tidepool_rails.go dispatch-admission gates (shape park, wave-cap hold, whole-group reservation) + LabelTidepoolGroup/Role/Index group labeling both tidepool shape sources converge on"
provides:
  - "internal/controller/tidepool.go: computeTidepoolReadiness (D-08 all-terminal + minSuccess resolver, structurally separate from computeGlobalIndegree), checkTidepoolReduceReadiness (checkReadinessGates wiring), dispatchTidepoolReduce/countQuorumApprovals/succeedTidepoolQuorum (D-04/D-05 in-controller quorum execution, zero billable Jobs), failTidepoolGroup (OQ-1 group-failure stamp riding the existing gates.BoundaryDetected denial)"
  - "internal/controller/failure_halt.go: setFailureHaltIfNeeded now task-aware, absorbing a tolerated tidepool sibling's failure under conservative FailureProfile (D-09) while the reduce CR's own group failure still raises the halt"
affects: [56-07-judge-reduce-git-writer, 56-09-ceiling-proof, 57-planner-rung-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "checkTidepoolReduceReadiness is a sibling branch inside checkReadinessGates, gated on task.Spec.Tidepool.Reduce != nil, positioned BEFORE the computeGlobalIndegree call/listProjectTasks calls it needs -- never folded into that resolver or its supporting Plan/Phase/Milestone list calls (avoids needless List traffic for reduce CRs too)"
    - "countQuorumApprovals treats a Succeeded sibling with NO recorded verdict as an approval (stub-image/D-14.1 compatibility) but a Succeeded sibling WITH a non-APPROVED recorded verdict as NOT an approval -- an operator override that Succeeded a REPAIRABLE/BLOCKED-verdicted sibling never retroactively counts"
    - "failTidepoolGroup/succeedTidepoolQuorum patch Status.Phase directly with zero new parent-propagation code -- the existing gates.BoundaryDetected denies succession while any child (now including the reduce CR) is non-Succeeded (OQ-1)"
    - "setFailureHaltIfNeeded's new task parameter is nilable -- every pre-Phase-56 call site may still pass nil; the D-09 tidepool-sibling absorption check is the ONLY new behavior gated on it being non-nil"

key-files:
  created:
    - internal/controller/tidepool.go
    - internal/controller/tidepool_test.go
  modified:
    - internal/controller/task_controller.go
    - internal/controller/failure_halt.go
    - internal/controller/failure_halt_test.go

key-decisions:
  - "computeTidepoolReadiness's childless contract (empty sibling slice -> false,false) mirrors gates.BoundaryDetected's matched>0 discipline exactly -- a vacuous group is not a real group, never a failure"
  - "The D-09 absorption guard lives INSIDE setFailureHaltIfNeeded (task-aware signature) rather than duplicated at each of its two call sites (handleFailedTerminal, handleJobCompletion) -- one guard, two callers, cannot drift"
  - "Task 1 and Task 2's production code landed in one commit (tidepool.go/task_controller.go/tidepool_test.go) because checkTidepoolReduceReadiness's 'ready' branch calls dispatchTidepoolReduce -- splitting readiness from execution mid-file would leave an artificially non-functional intermediate commit; the D-09 failure_halt.go/failure_halt_test.go change (genuinely separable, Task-2-only file) landed in its own commit"

requirements-completed: [FAN-01]

# Metrics
duration: ~35min
completed: 2026-07-23
---

# Phase 56 Plan 06: Tidepool Convergence Semantics Summary

**Tidepool reduce CRs now converge via a structurally separate all-terminal+minSuccess readiness resolver, complete quorum groups entirely in-controller with zero billable Jobs, and stamp group failure through the pre-existing BoundaryDetected denial -- with conservative-profile FailureHalt now absorbing tolerated sibling deaths while still halting on real group failure.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-07-23T19:16:00Z (approx, following 8924f581)
- **Completed:** 2026-07-23T19:45:29Z
- **Tasks:** 2
- **Files modified:** 5 (2 created, 3 modified)

## Accomplishments
- `computeTidepoolReadiness`: all-terminal (Succeeded|Failed) + minSuccess D-08 edge class, proven structurally distinct from `computeGlobalIndegree` (whose Succeeded-only + permanent-on-Failed rule would deadlock on a Failed-but-tolerated sibling) via a Wave 0 envtest pinning that exact anti-deadlock case
- `checkTidepoolReduceReadiness` wired into `checkReadinessGates` as a sibling branch gated on `Spec.Tidepool.Reduce != nil`, parking Pending+`AwaitingDispatch`+10s-requeue on not-ready, exactly mirroring the ordinary indegree>0 shape
- `dispatchTidepoolReduce`/`countQuorumApprovals`/`succeedTidepoolQuorum`: the quorum strategy converges entirely in-controller (D-04's deterministic class) -- proven via envtest that zero Jobs exist after a quorum reduce reaches Succeeded; approvals counted per D-05 (no-verdict Succeeded siblings count, non-APPROVED-verdict Succeeded siblings do not)
- `failTidepoolGroup`: stamps the reduce CR Failed with `ReasonTidepoolGroupFailed`, riding the EXISTING `gates.BoundaryDetected` succession denial with zero new propagation code (OQ-1) -- proven via envtest with a real Plan owner ref
- The "judge" strategy parks Pending with a bounded requeue (Plan 56-07's dispatch path), proven to never fall through to executor dispatch (zero Jobs)
- `setFailureHaltIfNeeded` is now task-aware: a tolerated tidepool sibling's failure under conservative `FailureProfile` is absorbed (no project-wide halt), while the reduce CR's own group failure still raises `ConditionFailureHalt` exactly like an ordinary task failure (D-09) -- both legs proven via a single envtest scenario reconciling the same group twice
- Wave 0 coverage: 16 plain Go unit tests (fake client / pure functions) + 8 Ginkgo envtest specs (real Reconcile against a live envtest apiserver)

## Task Commits

Each task was committed atomically:

1. **Task 1+2: computeTidepoolReadiness + readiness-gate wiring + quorum reduce execution** - `cd756a62` (feat)
2. **Task 2: D-09 conservative FailureHalt absorption for tolerated tidepool siblings** - `dd8655fe` (fix)

## Files Created/Modified
- `internal/controller/tidepool.go` (new) - readiness resolver, quorum/judge execution, group-failure stamp
- `internal/controller/tidepool_test.go` (new) - 16 plain Go unit tests + 8 Ginkgo envtest specs
- `internal/controller/task_controller.go` - `checkReadinessGates`'s new tidepool-reduce sibling branch
- `internal/controller/failure_halt.go` - `setFailureHaltIfNeeded` gains a `task` parameter + the D-09 absorption guard
- `internal/controller/failure_halt_test.go` - 7 existing call sites updated to the new signature (pass `nil`, unaffected behavior)

## Decisions Made
- `computeTidepoolReadiness`'s empty-sibling-set case returns `(false, false)` (childless contract), mirroring `gates.BoundaryDetected`'s `matched>0` discipline -- a vacuous group is never treated as a real group.
- The D-09 guard is centralized inside `setFailureHaltIfNeeded` (a new `task` parameter) rather than duplicated at its two call sites, so both `handleFailedTerminal` and `handleJobCompletion` can never independently drift.
- Task 1 and Task 2's tidepool.go/task_controller.go/tidepool_test.go production code landed in one commit (see key-decisions above for the compilation-boundary rationale); the D-09 failure_halt.go change — a genuinely separable, Task-2-only file — landed in its own commit.

## Deviations from Plan

None — plan executed exactly as written. The single commit-boundary adjustment (Task 1+2 sharing one commit for the interdependent readiness/execution code in tidepool.go) is documented above under Decisions Made, not a functional deviation: no plan-declared file was left unimplemented, no acceptance criterion was skipped, and every file each task named was touched (tidepool.go/tidepool_test.go/task_controller.go for Task 1, plus failure_halt.go for Task 2).

## Issues Encountered
- A `cd /Users/justinsearles/Projects/tide && ...` invocation mid-session persisted across subsequent Bash calls (per this environment's "working directory persists between commands" behavior) and silently pointed several `go test`/`go build` invocations at the MAIN repo checkout instead of this worktree — the new tests appeared to "not exist" (`go test -list` returned nothing) until the cwd was corrected back to the worktree root. No code or commits were affected (git operations were run separately and correctly scoped), but this is exactly the cwd-drift hazard `worktree-path-safety.md` warns about; all Bash invocations after detection avoided `cd` into the main repo path.
- `internal/controller/tidepool_test.go` initially tripped 2 `golangci-lint` `modernize`/`rangeint` findings (`for i := int32(0); i < n; i++`) — converted to `for i := range n` (Go 1.22+ range-over-int) before the final commit; `0 issues` on the full `./internal/controller/...` lint run.
- The pre-existing, previously-documented `layer-a-envtest-flakes-pr9` flake (`project_boundary_push_test.go:685`, debug #13b Test 9) surfaced once during a full 305-spec run under load; confirmed pre-existing (file untouched by this plan, last modified Phase 41) and re-ran green in isolation immediately after.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Both tidepool convergence classes (deterministic quorum, in-controller) and the judge park point are live; Phase 56 Plan 07 can wire the judge strategy's actual LLM dispatch (prompt synthesis, envelope seam, branch-per-sibling winner integration) directly into `dispatchTidepoolReduce`'s existing `"judge"` case without touching the readiness/quorum/failure code this plan built.
- `countQuorumApprovals`/`succeedTidepoolQuorum`/`failTidepoolGroup` are all reusable, structurally-separate building blocks -- Plan 56-09's ceiling proof and Phase 57's shadow-pair (N=2) inherit a working, envtest-proven convergence mechanism with no additional plumbing.
- No blockers. `go build ./...`, `go vet ./...`, the full `internal/controller` envtest suite (`TestControllers`, 305 specs; 304/305 on the full run with the one pre-existing unrelated flake reproducing green in isolation; 8/8 new tidepool specs green on every run), and `golangci-lint run ./internal/controller/...` (0 issues) are all green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 6 created/modified files verified present on disk (`internal/controller/tidepool.go`, `internal/controller/tidepool_test.go`, `internal/controller/task_controller.go`, `internal/controller/failure_halt.go`, `internal/controller/failure_halt_test.go`, `56-06-SUMMARY.md`); all 3 commit hashes (`cd756a62`, `dd8655fe`, `7a7e21dc`) verified present in `git log --oneline --all`. No missing items.
