---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 07
subsystem: manager-wiring
tags: [controller-runtime, kubebuilder, system-loop, manager, wiring, static-gates]

# Dependency graph
requires:
  - phase: 55-system-loop-eval-gated-promotion-machinery
    provides: "55-04 ExperimentReconciler's Pending-phase pipeline + ExperimentDeps shape (CandidateReconciler, ExperimentDeps.EvalReservations/ReserveEstimateCents/VerifierImage/CredproxyImage/SigningKey/ResolveProvider/VerifierOut)"
  - phase: 55-system-loop-eval-gated-promotion-machinery
    provides: "55-05 Running-phase completion handler (Deps.VerifierOut's first real consumer)"
provides:
  - "cmd/manager/main.go — second, wholly independent budget.ReservationStore (evalReservations) constructed for the SYS-04 eval-budget pool, never handed to any production reconciler and deliberately excluded from the RederiveReservations runnable"
  - "systemloop.CandidateReconciler + systemloop.ExperimentReconciler registered in the manager's reconciler set, following the WaveReconciler block's exact idiom"
  - "ExperimentDeps fully populated from the same config sources PlannerReconcilerDeps already uses (VerifierImage, CredproxyImage, SigningKey, ReserveEstimateCents, envReader as VerifierOut, a ResolveProvider closure over controller.ResolveProvider)"
  - "green make lint (incl. import firewalls), green make test (Layer A, all packages), zero-diff make manifests generate, and all four Phase 55 isolation invariants grep-proven on the assembled tree"
affects: [55-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "ResolveProvider injected as a closure — internal/systemloop never imports internal/controller; the closure signature func(*tidev1alpha3.Project, string) pkgdispatch.ProviderSpec matches ExperimentDeps.ResolveProvider's declared field type exactly, so main.go only needed to close over the existing controller.ResolveProvider(project, level, helmDefaults) three-arg function"
    - "CandidateReconciler concurrency reuses cfg.MaxConcurrentReconciles.Wave (pure identity/status reconciler, no dispatch — same shape as Wave); ExperimentReconciler concurrency reuses cfg.MaxConcurrentReconciles.Task (dispatches evaluator Jobs — same shape as Task). No new config knob introduced, per plan instruction."

key-files:
  created: []
  modified:
    - cmd/manager/main.go

key-decisions:
  - "evalReservations placed immediately after the production reservationStore (step 6.b.2/6.b.3) with a comment naming both the T-55-21 isolation invariant and the deliberate exclusion from the RederiveReservations Manager Runnable (verifier-Job precedent: JobKindVerifier Jobs carry no estimated-cost label, so a restart conservatively starts the eval pool at zero)."
  - "systemloop reconciler registration placed after ImportReconciler (end of section 7, before the webhook section) rather than interleaved with the six planner/task reconcilers above — keeps the existing six-reconciler block's numbering/comments untouched and groups the two new System-loop reconcilers as a single, clearly-commented block."
  - "VerifierOut reuses the manager's single existing envReader (*podjob.PodStatusEnvelopeReader) instance rather than constructing a second one — it already implements ReadVerifierOut(ctx, projectUID, taskUID) (pkgdispatch.EnvelopeOut, error), matching systemloop.VerifierOutReader exactly, so no new reader construction was needed."

requirements-completed: [SYS-01, SYS-04]

# Metrics
duration: 25min
completed: 2026-07-22
---

# Phase 55 Plan 07: System Loop Manager Wiring + Static Gate Suite Summary

**Wired systemloop.CandidateReconciler + systemloop.ExperimentReconciler into cmd/manager/main.go with a second, structurally isolated eval ReservationStore, then ran the full CI-only-gates suite (make lint, make test, make manifests generate, four isolation greps) green on the assembled tree.**

## Performance

- **Duration:** ~25 min
- **Started:** 2026-07-22T19:20:00Z (approx.)
- **Completed:** 2026-07-22T19:45:00Z
- **Tasks:** 2 completed
- **Files modified:** 1

## Accomplishments
- `cmd/manager/main.go`: constructed `evalReservations := budget.NewReservationStore()` immediately after the production `reservationStore`, documented as a SECOND, wholly independent instance never handed to any production reconciler and deliberately excluded from the `RederiveReservations` runnable.
- Registered `systemloop.CandidateReconciler` (reuses `cfg.MaxConcurrentReconciles.Wave`) and `systemloop.ExperimentReconciler` (reuses `cfg.MaxConcurrentReconciles.Task`) via the exact `WaveReconciler` idiom (Client/Scheme/WatchNamespace/MaxConcurrentReconciles + `SetupWithManager` + `os.Exit(1)` on error).
- `ExperimentDeps` populated with all seven fields from the identical sources `plannerDeps`/`TaskReconcilerDeps` already draw from: `EvalReservations` (the new second store), `ReserveEstimateCents` (`budgetReservePerDispatchCents`), `VerifierImage`, `CredproxyImage`, `SigningKey`, `ResolveProvider` (a closure over `controller.ResolveProvider(project, level, helmProviderDefaults)`), and `VerifierOut` (the shared `envReader`).
- Confirmed scheme registration needs no changes — `SystemCandidate`/`SystemExperiment` are already covered by the single `tidev1alpha3.AddToScheme` call (same `SchemeBuilder` as every other v1alpha3 kind).
- Ran the full static-gate suite the milestone's carried lesson requires per-phase: `make lint` (0 issues, both import firewalls OK), `make test` (all packages green, 0 `FAIL` lines, `internal/systemloop` 72.1% coverage, `cmd/manager` 11.2% coverage), `make manifests generate` (zero-diff — `internal/systemloop`'s RBAC markers were already generated by 55-04/55-05's controller-gen runs), and all four Phase 55 isolation invariant greps (`ConditionEvalBudgetHalt` count 0, `internal/eval`↔`internal/systemloop` cross-import 0 both directions, `internal/controller` import inside `internal/systemloop` 0, `"system"` absent from `GatePolicy`'s `auto|approve|pause` vocabulary).

## Task Commits

Each task was committed atomically:

1. **Task 1: Construct eval store, populate ExperimentDeps, register both reconcilers** - `0224965d` (feat)
2. **Task 2: Phase guard gates — lint, firewalls, isolation greps, Layer A** - no commit (verification-only, `files: none` per plan; zero code changes, all gates already green)

## Files Created/Modified
- `cmd/manager/main.go` - constructs the second eval `ReservationStore`, registers `systemloop.CandidateReconciler`/`systemloop.ExperimentReconciler`, populates `ExperimentDeps` from existing config sources

## Decisions Made
- Placed the eval-store construction and the two new reconciler registrations at the two points documented in `key-decisions` above (frontmatter) rather than interleaving them into the existing six-reconciler block, to keep that block's line-by-line precedent comments untouched.
- Reused the existing `envReader` instance for `ExperimentDeps.VerifierOut` instead of constructing a dedicated reader — it already satisfies `systemloop.VerifierOutReader` with no adapter needed.

## Deviations from Plan

None - plan executed exactly as written. Both tasks' acceptance criteria were met without any auto-fixes: the build compiled clean on the first attempt, and every static gate (lint, test, manifests, isolation greps) was already green against the wired tree with no root-cause fixes required.

## Issues Encountered
None.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- The System loop (`CandidateReconciler` + `ExperimentReconciler`) is now live in the shipped manager binary alongside the existing six planner/task reconcilers, with a structurally isolated eval-budget pool.
- 55-08 (the plan's stated next step per the phase's dependency chain) can now target a live billable proof run against this wired manager — no further wiring gaps remain in `cmd/manager/main.go` for the System loop.
- `internal/systemloop`'s import boundary (the inverse firewall documented in its `doc.go`) holds on the fully assembled tree: it imports `internal/budget`/`internal/dispatch/podjob`/`internal/credproxy`/`pkg/dispatch`/`api/v1alpha3`/`internal/owner`/`internal/finalizer` but never `internal/controller` or `internal/eval`, confirmed by live grep against the post-wiring tree (not just the package in isolation).

## Known Stubs
None — this plan wires the manager's real reconciler registration; no new stub surfaces were introduced.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-22*

## Self-Check: PASSED

- FOUND: cmd/manager/main.go
- FOUND: .planning/phases/55-system-loop-eval-gated-promotion-machinery/55-07-SUMMARY.md
- FOUND: commit 0224965d (Task 1)
- FOUND: commit 26e31261 (SUMMARY.md)
- Confirmed: `grep -c "systemloop.ExperimentReconciler\|systemloop.CandidateReconciler" cmd/manager/main.go` = 2
