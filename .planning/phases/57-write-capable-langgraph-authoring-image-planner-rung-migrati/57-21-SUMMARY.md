---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 21
subsystem: infra
tags: [kubernetes, controller-runtime, optimistic-concurrency, ginkgo, tdd, task-dispatch]

# Dependency graph
requires:
  - phase: 57-15
    provides: "Live incident evidence + root-cause diagnosis (.planning/debug/task-dispatch-attempt-race-57-15-relap.md) that this gap-closure plan fixes."
provides:
  - "resolveDispatchAttempt idempotency guard in TaskReconciler.prepareDispatch — attempt derivation is now idempotent about a Job the current dispatch call already created."
  - "Optimistic-locked ExceededAttempts patch (defense-in-depth, matches createDispatchJob step 10's discipline)."
  - "RED-first regression suite (task_dispatch_attempt_race_test.go, 4 tests) reproducing the relap2 incident and pinning the genuinely-exhausted contract."
affects: [57-15 (unblocks the operator-gated 3rd re-lap), any future TaskReconciler dispatch-path work]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Idempotent attempt derivation keyed on Task.Status.Attempt (the optimistically-locked commit) + Job existence/isJobFailed check — mirrors createDispatchJob's existing AlreadyExists-as-success idempotency discipline rather than introducing a new mechanism."

key-files:
  created: [internal/controller/task_dispatch_attempt_race_test.go]
  modified: [internal/controller/task_controller.go]

key-decisions:
  - "Key the idempotency short-circuit on Task.Status.Attempt (the value createDispatchJob step 10 commits under an optimistic lock immediately before Job Create), not on re-deriving anything from a Job List — Status.Attempt is the single source of truth for 'my own committed in-flight attempt.'"
  - "Exclude genuinely-FAILED Jobs (isJobFailed) from the idempotency short-circuit so max-attempts enforcement is preserved — a truly-exhausted Task at its committed attempt still falls through to nextAttempt and reaches ExceededAttempts."
  - "Layer the optimistic lock on the :1112 ExceededAttempts patch as defense-in-depth ON TOP OF the root fix, not instead of it — the lock alone cannot prevent the over-count (a routine Conflict-then-requeue still re-enters prepareDispatch with fresh state), it only stops a STALE exhaustion decision from clobbering a Task that has meanwhile progressed."

requirements-completed: [MIG-04]

# Metrics
duration: ~70min (dominated by the ~41min make test-int wall-clock run)
completed: 2026-07-28
---

# Phase 57 Plan 21: Task-Dispatch Attempt-Count Race Root Fix Summary

**`resolveDispatchAttempt` makes `TaskReconciler.prepareDispatch`'s attempt counter idempotent about the current dispatch's own just-created Job, closing the race where a routine post-Job-creation status-patch Conflict permanently stamped a live (sometimes already-succeeded) dispatch `ExceededAttempts`.**

## Performance

- **Duration:** ~70 min (first commit 20:42:52 → last commit 21:49:36 local; the bulk of that window is `make test-int`'s 2452s / ~41min kind wall-clock run)
- **Started:** 2026-07-28T20:29:26-04:00 (plan authored)
- **Completed:** 2026-07-28T21:49:36-04:00
- **Tasks:** 2/2
- **Files modified:** 2 (1 created, 1 modified)

## Accomplishments

- RED-first regression suite (4 tests) reproducing the relap2 incident from `.planning/debug/task-dispatch-attempt-race-57-15-relap.md`, confirmed RED at HEAD (three incident tests failing with the exact `*maxAttemptsError` mis-classification) before any production code changed.
- Root fix: `resolveDispatchAttempt` — attempt derivation is idempotent about a Job the current dispatch call already created, keyed on `Task.Status.Attempt` + `isJobFailed`.
- Defense-in-depth: the `:1112` `ExceededAttempts` Failed-stamping patch upgraded from unlocked `client.MergeFrom` to `client.MergeFromWithOptimisticLock`, matching `createDispatchJob` step 10's existing discipline.
- Full CI gate executed: `make test-int` (Layer A envtest + Layer A2 heavy envtest + Layer B kind, 29/30 kind specs green) and `make lint` (0 issues). The single kind failure was investigated per CLAUDE.md's git-archaeology protocol and confirmed pre-existing/environmental, outside this plan's diff — logged to `deferred-items.md`, not silently dismissed.

## Task Commits

1. **Task 1: RED regression — post-Job-creation conflict must not exhaust a live attempt; genuinely-exhausted still fails** - `8263537b` (test)
2. **Task 2: ROOT fix (resolveDispatchAttempt idempotency guard) + defense-in-depth optimistic lock; turn RED green** - `113aec76` (fix)

**Plan metadata:** (this commit, following SUMMARY.md)

## Files Created/Modified

- `internal/controller/task_dispatch_attempt_race_test.go` - 4 new tests: `TestPrepareDispatch_InFlightJobNotOvercounted`, `TestPrepareDispatch_SucceededInFlightJobHonored`, `TestDispatch_PostJobCreationConflictDoesNotExhaust` (full incident repro via an `interceptor.Funcs{SubResourcePatch}` conflict injected on the SECOND status patch of the sequence), and `TestPrepareDispatch_FailedPriorAttemptStillExhausts` (constraint, green throughout).
- `internal/controller/task_controller.go` - added `resolveDispatchAttempt` (idempotency guard, called from `prepareDispatch` in place of the bare `nextAttempt`); upgraded the `:1112` `ExceededAttempts` patch to `MergeFromWithOptimisticLock`.

## Decisions Made

- Keyed the fix on `Task.Status.Attempt` (see key-decisions in frontmatter) rather than threading "the Job this pass created" through the call stack — simpler, and it reuses the same commit-then-idempotent-Create/AlreadyExists discipline `createDispatchJob` already relies on.
- Kept `nextAttempt` itself unchanged (still list-and-max) — it remains the correct fallback for `Status.Attempt == 0` (fresh Task) and for a genuinely-FAILED prior attempt; no signature or behavior change to it was needed.

## Deviations from Plan

None — plan executed exactly as written. Task 1's RED-at-HEAD outcome matched the plan's predicted failure mode exactly (three incident tests fail with `*maxAttemptsError`; the three constraint/baseline tests pass). Task 2's fix matches the plan's prescribed shape (the `resolveDispatchAttempt` signature, the `!isJobFailed` discriminator, the `:1112` lock upgrade) one-for-one.

## CI Gate Results (CLAUDE.md load-bearing protocol)

Per CLAUDE.md: Ginkgo "SUCCESS!" alone is not the gate; `MAKE_EXIT` and a `^--- FAIL|^FAIL\s` grep are.

- **Targeted regression (six tests):** `go test ./internal/controller/ -run 'TestPrepareDispatch_InFlightJobNotOvercounted|TestPrepareDispatch_SucceededInFlightJobHonored|TestDispatch_PostJobCreationConflictDoesNotExhaust|TestPrepareDispatch_FailedPriorAttemptStillExhausts|TestPrepareDispatch_ExceedMaxAttempts|TestPrepareDispatch_AttemptIncrement' -count=1` → **PASS** (all six green, re-confirmed after the fix landed).
- **`make test-int`:** `MAKE_EXIT=1` (`make: *** [test-int] Error 1`). Layer A (envtest, Ginkgo) and Layer A2 (heavy envtest) both green. Layer B (kind): `Ran 30 of 30 Specs in 2452.008 seconds` — **29 Passed | 1 Failed**. `grep -nE '^--- FAIL|^FAIL\s' /tmp/57-21-clean-run.log` returns two lines, both from the single failing package:
  ```
  --- FAIL: TestIntegrationKind (2452.02s)
  FAIL	github.com/jsquirrelz/tide/test/integration/kind	2539.935s
  ```
  The one failing spec is **"Import resume E2E Tier b: salvage-20260618 adoption — 0 planner Jobs {milestone,phase} + $0 re-paid"** (`import_resume_test.go:355`, `Eventually` timeout at line 682 waiting for `ImportComplete`). This is **not** the anticipated `medium_http` fixture flake the plan's acceptance notes named — it is a different spec, so it was investigated fresh rather than pattern-matched:
  - `git diff --stat d6761217..HEAD` confirms this plan's entire diff is `task_controller.go` + the new test file — `import_controller.go` and `project_controller.go` (the sole owners of `ConditionImportComplete`) are untouched.
  - `import_controller.go:712-725` (`newImportCompleteReassertPredicate`) already documents this exact failure class — a concurrent non-optimistic Project status patch clobbering `ImportComplete` mid-adoption — as a pre-existing race previously observed on the sibling `import-resume-partial` fixture.
  - `git log -S "salvage-20260618" -- test/integration/kind/import_resume_test.go` → commit `3afc0afc`, Phase 29 (long predates Phase 57).
  - Full reasoning logged to `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/deferred-items.md` under "From Plan 57-21" (not fixed here — out of scope, pre-existing, unrelated code path).
- **`make lint`:** `0 issues`.
- **`go build ./...` / `go vet ./internal/controller/`:** clean.

**Assessment:** the plan's own verification criterion ("A FAIL anywhere in internal/controller/ is this plan's and blocks") is satisfied — the sole FAIL is in `test/integration/kind/`, investigated and confirmed unrelated. This plan's own regression suite (the load-bearing proof for MIG-04) is 100% green.

## Issues Encountered

- The initial ad-hoc `go test ./internal/controller/... -count=1` (run before switching to the proper `make test-int` recipe) appeared to hang with no output for several minutes — killed and re-run via the correct Makefile target, which sets `KUBEBUILDER_ASSETS` and other required env. No impact on the fix itself; just a tooling misstep during verification, corrected before any conclusions were drawn.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- MIG-04's regression coverage is now in place and green; the downstream, operator-gated 57-15 3rd re-lap (LangGraph candidate's billable proof) is unblocked to retry without risk of this race discarding a live/successful dispatch.
- The `import_resume_test.go` Tier b flake is logged in `deferred-items.md` for a future gap-closure plan if it recurs — `newImportCompleteReassertPredicate`'s fix may need to be generalized to cover whatever status-patch source clobbers the salvage fixture's `ImportComplete`, not just the `import-resume-partial` one it was written for.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-28*

## Self-Check: PASSED

- FOUND: `internal/controller/task_dispatch_attempt_race_test.go`
- FOUND: `internal/controller/task_controller.go`
- FOUND: `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-21-SUMMARY.md`
- FOUND commit `8263537b` (Task 1 RED regression)
- FOUND commit `113aec76` (Task 2 ROOT fix)
