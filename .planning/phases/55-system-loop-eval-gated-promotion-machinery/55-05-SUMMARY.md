---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 05
subsystem: systemloop
tags: [controller-runtime, kubebuilder, system-loop, eval-gated-promotion, envtest, fail-closed]

# Dependency graph
requires:
  - phase: 55-system-loop-eval-gated-promotion-machinery
    provides: "55-04 ExperimentReconciler's Pending-phase pipeline + ExperimentDeps/VerifierOutReader dependency-injection shape (Deps.VerifierOut declared, unconsumed)"
provides:
  - "internal/systemloop/experiment_completion.go — reconcileRunning consumes a terminal evaluator Job's verdict via Deps.VerifierOut.ReadVerifierOut, classifies fail-closed through the shared pkgdispatch.ClassifyVerdict, settles the eval reservation exactly once, records the evidence packet, and parks APPROVED at AwaitingApproval / fails REPAIRABLE|BLOCKED|unreadable"
  - "ExperimentReconciler.Reconcile's Running-phase switch arm now dispatches to reconcileRunning; AwaitingApproval-and-beyond stays the 55-06 placeholder"
  - "13 envtest specs (9 from 55-04 + 4 new) proving every completion behavior row via an injected stubVerifierOutReader"
affects: [55-06, 55-07, 55-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "reconcileRunning/patchRunningFailed/patchRunningTerminal mirror level_verify.go's handleLevelVerifierCompletion/exhaustLevelVerify shape (fail-closed classification, patch-then-settle ordering) but consume ExperimentDeps.VerifierOut directly — no readVerifierEnvelope type-assertion dance needed, since Deps.VerifierOut already IS the verifier-specific reader"
    - "A nil/unreadable out.Verdict is never special-cased separately — json.Marshal(nil) + pkgdispatch.ClassifyVerdict fold it into VerdictBlocked automatically, so 'missing verdict' and 'malformed verdict' share one fail-closed code path"
    - "Idempotency guard is a single check (Status.Evaluation != nil) at the top of reconcileRunning — the evidence packet is written exactly once; a second reconcile (annotation self-watch, routine requeue) is a pure no-op"
    - "envtest's real apiserver (k8s 1.36) validates finished-Job status strictly: Complete=True requires an accompanying SuccessCriteriaMet=True condition plus StartTime/CompletionTime; Failed=True requires a FailureTarget=True precursor and rejects CompletionTime entirely — test helpers must stamp the full condition set, not just the terminal condition"

key-files:
  created:
    - internal/systemloop/experiment_completion.go
    - internal/systemloop/experiment_completion_test.go
  modified:
    - internal/systemloop/experiment_controller.go

key-decisions:
  - "ExperimentDeps.EvalReservations (a SECOND, wholly independent ReservationStore — never the Project's production budget) is settled but budget.RollUpUsage is deliberately NEVER called from this file — the eval pool's spend is derived exclusively via SumSettledEvalSpend summing SystemExperiment.Status.CostCents, never rolled into Project.Status.budget, preserving the two-pool isolation 55-04 established (SC4/T-55-11)"
  - "Both 'ReadVerifierOut returns an error' and 'Job terminal-failure with no verifier stub' collapse into the SAME code branch (rErr != nil) — backend.go's real ReadVerifierOut has no filesystem fallback for the verifier role, so a Job that never wrote a termination stub surfaces as a read error regardless of the Job's own success/failure, making the two plan behavior rows one implementation branch"
  - "Patch-then-settle ordering (status patch lands BEFORE budget.ReservationStore.Settle) mirrors exhaustLevelVerify/settleLevelVerifierSpend's exact sequencing — Settle is idempotent (map delete, no-op if absent), so a crash between the two only leaves a stale reservation entry, never a silently-dropped evidence packet"

requirements-completed: [SYS-01]

# Metrics
duration: 25min
completed: 2026-07-22
---

# Phase 55 Plan 05: System-Loop Evaluation Completion — Verdict Read, Evidence Packet, Approval Park Summary

**Running-phase completion handler that reads a terminal evaluator Job's verdict through the injected VerifierOutReader, classifies it fail-closed via the shared pkgdispatch.ClassifyVerdict, settles the eval-budget reservation exactly once, records the evidence packet on Status.Evaluation, and parks ONLY an APPROVED verdict at AwaitingApproval — REPAIRABLE/BLOCKED/unreadable all fail the experiment with the evidence still recorded.**

## Performance

- **Duration:** 25 min
- **Started:** 2026-07-22T18:58:00Z
- **Completed:** 2026-07-22T19:23:00Z
- **Tasks:** 2 completed
- **Files modified:** 3 (2 created, 1 modified)

## Accomplishments
- `internal/systemloop/experiment_completion.go`: `reconcileRunning` locates the deterministic evaluator Job (`podjob.VerifierJobName("system", uid, 1)`), waits for it to reach terminal state, and reads the verdict via `Deps.VerifierOut.ReadVerifierOut` — an unreadable envelope, a Job that failed before writing a stub, and a successfully-read verdict all fold through one fail-closed classification path.
- `patchRunningTerminal` classifies via the shared `pkgdispatch.ClassifyVerdict` (never reimplemented), maps `FindingsCount`/`HighSeverityCount` from the `GateDecision` when present, records `CostCents` from `out.Usage.EstimatedCostCents`, and branches: APPROVED parks at `AwaitingApproval` with a message naming the exact `tide approve <project> --system <experiment>` command; REPAIRABLE/BLOCKED fails with `ExitReason=EvidenceRejected`.
- `patchRunningFailed` handles the unreadable-envelope bucket: `ExitReason=VerifierEnvelopeUnreadable`, `Evaluation.Decision=BLOCKED` (fail-closed record), `Phase=Failed`.
- Idempotency: a single `Status.Evaluation != nil` guard at entry makes a second reconcile of an already-parked/failed experiment a pure no-op — proven by a dedicated envtest spec asserting `CompletedAt` and `CostCents` are byte-identical across two reconciles and `TotalReserved()` stays 0.
- 4 new envtest specs (13 total in the package) exercise every completion behavior row via an injected `stubVerifierOutReader`, including `SumSettledEvalSpend` returning the settled `CostCents` after an APPROVED completion — closing the loop on the derived eval-pool contract 55-02/55-04 established.

## Task Commits

Each task was committed atomically:

1. **Task 1: Running-phase completion — verdict read, evidence packet, settle** - `36d1e63a` (feat)
2. **Task 2: Envtest specs for the completion paths via stub reader** - `5562ba78` (test)

## Files Created/Modified
- `internal/systemloop/experiment_completion.go` - `reconcileRunning`, `patchRunningFailed`, `patchRunningTerminal` — the Running-phase completion handler
- `internal/systemloop/experiment_completion_test.go` - `stubVerifierOutReader`, `reachRunning`/`markJobTerminal` test helpers, 4 envtest specs
- `internal/systemloop/experiment_controller.go` - Running-phase switch arm now calls `reconcileRunning`; default arm's doc comment updated to name only 55-06 as the remaining placeholder

## Decisions Made
- Reused `pkgdispatch.ClassifyVerdict`'s own fail-closed guarantee for a nil/missing verdict rather than adding a separate "VerifierVerdictMissing" branch (level_verify.go's precedent) — `json.Marshal(nil *GateDecision)` produces `"null"`, which `ClassifyVerdict` folds to `VerdictBlocked` exactly like any other unparseable `gate_decision`, keeping the completion handler's branch count minimal while staying fail-closed.
- A JSON-marshal failure on `out.Verdict` (structurally near-impossible given `GateDecision`'s plain-string fields) is folded into the same `VerifierEnvelopeUnreadable` bucket rather than inventing a third exit-reason literal not requested by the plan's acceptance criteria.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] envtest's k8s 1.36 apiserver rejects the codebase's existing "bare terminal condition" Job-status test idiom**
- **Found during:** Task 2, first envtest run of the new specs
- **Issue:** The precedent this plan's `<read_first>` and sibling test files use (`task_controller_test.go`, `level_verify_unit_test.go`) patches a Job's status with only `Conditions: [{JobComplete, True}]` (or swallows the Patch error entirely via `_ = k8sClient.Status().Patch(...)`). Against this repo's pinned envtest k8s version (1.36), the real apiserver's status-subresource validation rejects that shape outright: `Complete=True` requires an accompanying `SuccessCriteriaMet=True` condition plus `StartTime`/`CompletionTime`; `Failed=True` requires a `FailureTarget=True` precursor condition and rejects `CompletionTime` entirely. Because this plan's specs assert the Patch succeeds (unlike the precedent's `_ = ...`), the validation error surfaced immediately and cascaded — the first spec's Job never reached DeferCleanup, leaving it in-flight and starving every subsequent spec's dispatch via the namespace-wide in-flight-1 concurrency gate (7 specs failed with "concurrency cap reached" / empty phase before the fix).
- **Fix:** `markJobTerminal` now stamps the full condition set the apiserver requires: `StartTime` + (`SuccessCriteriaMet`+`Complete` + `CompletionTime`) for the success case, `StartTime` + (`FailureTarget`+`Failed`, no `CompletionTime`) for the failure case.
- **Files modified:** `internal/systemloop/experiment_completion_test.go`
- **Verification:** all 13 specs green, stable across 3 randomized (`-ginkgo.randomize-all`) reruns; `make test` MAKE_EXIT=0
- **Committed in:** `5562ba78` (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (test-fixture-only bug, zero production-code impact)
**Impact on plan:** Caught and fixed before the Task 2 commit landed; no scope creep. Future `internal/systemloop`/`internal/controller` tests that mark a Job terminal against this repo's pinned envtest version should follow `markJobTerminal`'s full-condition-set shape rather than the older `task_controller_test.go`/`level_verify_unit_test.go` precedent.

## Issues Encountered
None beyond the auto-fixed deviation above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `ExperimentDeps.VerifierOut` now has its first real consumer; 55-06's approval/reject/rollback consume machinery is the only remaining unhandled `SystemExperiment` phase (`AwaitingApproval` and beyond) — the default switch arm's doc comment names it explicitly.
- The `AnnotationChangedPredicate` self-watch wired in 55-04's `SetupWithManager` already re-triggers reconciliation on the `tideproject.k8s/approve-system=true` write `tide approve --system` (55-03) produces — 55-06 needs no additional watch wiring.
- `make test` (Layer A, full suite) ran green at `5562ba78` — all packages including `cmd/tide-demo-init` (its 55-01/55-02/55-04-flagged embed issue is resolved by `make test`'s `generate` prerequisite step, confirmed not a regression from this plan by reproducing the same failure on the pre-plan HEAD via `go build ./...` directly).
- `internal/systemloop` coverage: 72.1% of statements.

## Known Stubs
None — this plan wires a real consumer for `ExperimentDeps.VerifierOut`, closing the 55-04-flagged "declared-but-nil" stub note.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-22*
