---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 19
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, tournament, crd, ttl-gc, durable-marker]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: the tournament merge/reduce seam (61-11 through 61-18) that this plan hardens
provides:
  - Terminal-phase check ahead of the merge stage's prompt gate (ensureTournamentMerge)
  - Phase-guarded delete in retryOrExhaustTournamentMerge (never deletes a live merge member)
  - Durable RoundPromptStagedUID marker closing ensureRoundPromptWritten's TTL-GC window
  - Durable TidepoolWinnerCarriedUID marker closing ensureRungWinnerCarried's TTL-GC window
affects: [61-VERIFICATION.md gap 3 closure, any future tournament/generate-filter reporter-gate work]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Durable per-attempt/per-Task UID marker on TaskStatus closes a name-only reporter-Job spawn gate against the Job's own TTLSecondsAfterFinished window — mirrors TaskTraceReporterSpawnedUID/TidepoolWinnerSettledUID/TournamentPanelLandedUID; stamp via RetryOnConflict + re-Get + compare-and-skip + client.MergeFromWithOptimisticLock, returning the patch error to the caller (fail-closed, never a believed-but-unpersisted marker)."
    - "A retry/delete path that keys only on a Task's NAME must re-fetch and phase-check the live object BEFORE mutating any shared budget (seam LoopStatus.Iteration) or issuing the delete — a transient failure on a re-created dependency Job must never be conflated with the dependent object's own terminal state."

key-files:
  created: []
  modified:
    - internal/controller/tournament_merge.go
    - internal/controller/tournament_merge_test.go
    - api/v1alpha3/task_types.go
    - internal/controller/tidepool.go
    - internal/controller/tidepool_winner_carry_rung_test.go
    - charts/tide-crds/templates/task-crd.yaml
    - config/crd/bases/tideproject.k8s_tasks.yaml

key-decisions:
  - "Guard ensureTournamentMerge's ensureRoundPromptWritten call on mergeMember.Status.Phase being non-terminal, rather than only relying on the durable marker — skips the Job Get/Create entirely for a Succeeded/Failed member instead of merely short-circuiting its result."
  - "retryOrExhaustTournamentMerge fetches the merge member and checks its phase BEFORE patching the seam's LoopStatus.Iteration, so a refusal never consumes the seam's bounded retry budget."
  - "Both new markers are keyed on a real UID (the prompt-writer Job's UID; the winner sibling's UID) rather than a boolean, so a genuinely different retry attempt or winner is never silently skipped."

patterns-established:
  - "TTL-GC'd reporter-gate defect class (documented on TaskTraceReporterSpawnedUID) now has three closed instances across the codebase — 61-13 (panel), 61-19 (merge prompt + winner carry). Any NEW reporter-Job-backed gate should default to a durable marker from day one rather than a name-only Get."

requirements-completed: [FAN-05]

# Metrics
duration: ~25min
completed: 2026-08-06
---

# Phase 61 Plan 19: Tournament Merge-Stage TTL-GC Gap Closure Summary

**Two durable UID markers (RoundPromptStagedUID, TidepoolWinnerCarriedUID) plus a terminal-phase-guarded prompt gate and a phase-guarded merge-member delete close 61-VERIFICATION.md gap 3 — a TTL-GC'd reporter Job can no longer duplicate a billable tournament merge lap, destroy a live merge member, or falsely fail a round that already carried its winner.**

## Performance

- **Duration:** ~25 min (commit span 13:56–14:15, plus ~5 min Full Layer A envtest verification)
- **Started:** 2026-08-06T13:56:47-04:00
- **Completed:** 2026-08-06T14:15:14-04:00
- **Tasks:** 3
- **Files modified:** 7

## Accomplishments
- Closed the merge stage's two reporter-Job TTL-GC gates the panel (61-13) already had a cure for, applying the exact same durable-marker pattern
- Proved (RED-first, all three legs) that pre-fix: a terminal merge member re-triggered its own prompt gate, a live merge member could be deleted by a transient retry, a TTL-GC'd prompt-writer re-opened staging, and a TTL-GC'd winner-carrier could falsely fail an already-carried round
- Verified the fix against the FULL Layer A envtest suite (345 specs), green apart from the pre-existing documented `project_boundary_push_test.go:685` load-race flake

## Task Commits

Each task was committed atomically, RED-first:

1. **Task 1: terminal merge member skips prompt gate + phase-guarded retry delete**
   - `1c4e4280` — `test(61-19): RED - a TTL'd prompt-writer re-opens the merge gate and the retry deletes a live merge member`
   - `e31c57d8` — `fix(61-19): GREEN - terminal-phase check before the merge prompt gate + phase-guarded member delete`
2. **Task 2: durable RoundPromptStagedUID**
   - `e9c9907e` — `test(61-19): RED - a TTL-GC'd prompt-writer Job re-opens the staging gate`
   - `2149b741` — `fix(61-19): GREEN - durable RoundPromptStagedUID marker closes the prompt-writer TTL window`
3. **Task 3: durable TidepoolWinnerCarriedUID**
   - `9193a31a` — `test(61-19): RED - a TTL-GC'd winner-carrier Job re-opens the carry gate and can fail a round that already carried`
   - `448a33bf` — `fix(61-19): GREEN - durable TidepoolWinnerCarriedUID marker closes the winner-carrier TTL window`

_Six commits total — RED/GREEN pairs on all three legs, as required by the plan's verification block._

## Files Created/Modified
- `internal/controller/tournament_merge.go` — `ensureTournamentMerge` skips the prompt gate entirely once `mergeMember.Status.Phase` is terminal; `retryOrExhaustTournamentMerge` fetches the merge member and refuses to patch the seam iteration or delete when its phase is not `Failed` (Warning Event + bounded requeue instead)
- `internal/controller/tournament_merge_test.go` — 4 new tests: `TestEnsureTournamentMerge_TerminalMember_SkipsPromptGate`, `TestRetryOrExhaustTournamentMerge_RefusesToDeleteNonFailedMember`, `TestEnsureRoundPromptWritten_TTLGCdWriter_DoesNotReopenGate`, plus fixture UID fix
- `api/v1alpha3/task_types.go` — two new `+optional` `TaskStatus` string fields: `RoundPromptStagedUID`, `TidepoolWinnerCarriedUID`
- `internal/controller/tidepool.go` — `ensureRoundPromptWritten` consults/stamps `RoundPromptStagedUID` before the name-only Job Get; `ensureRungWinnerCarried` consults/stamps `TidepoolWinnerCarriedUID` (keyed on the winner's UID) before the name-only reporter Job Get; new `stampRoundPromptStagedUID`/`stampTidepoolWinnerCarriedUID` helpers mirroring `stampTidepoolWinnerSettledUID`'s idiom; removed the now-stale `//nolint:unparam` on `ensureRungWinnerCarried`'s `reduce` parameter
- `internal/controller/tidepool_winner_carry_rung_test.go` — new `TestEnsureRungWinnerCarried_TTLGCdCarrier_DoesNotReopenGate` (3 legs: Succeeded → carryDone, TTL-GC → still carryDone with zero re-Created Job, replacement-FAILED-Job → still carryDone, never carryFailedEmpty)
- `charts/tide-crds/templates/task-crd.yaml` / `config/crd/bases/tideproject.k8s_tasks.yaml` — regenerated via `make manifests generate helm-crds`; diff scoped to exactly `roundPromptStagedUID` and `tidepoolWinnerCarriedUID` in both trees, byte-identical schema

`api/v1alpha3/zz_generated.deepcopy.go` was declared in the plan but produced no diff — both new fields are plain strings, copied by value in the existing struct assignment, no deepcopy regen needed.

## Decisions Made
- Guarded the merge-stage prompt-gate call on the merge member's own terminal phase (not solely the durable marker) — this means a terminal member's reconcile never even attempts the Job Get, which is a stronger and cheaper guarantee than relying on the marker alone.
- Kept `retryOrExhaustTournamentMerge`'s NotFound-member and genuinely-Failed-member paths byte-for-byte identical to pre-fix behavior (verified via the existing `TestEnsureTournamentMerge_FailedMerge_BoundedRetry_DeletesAndReparks` and `..._Exhausted_ParksSeamAwaitingApproval` tests staying green unmodified).
- Both markers key on a real UID rather than a boolean, matching the `TidepoolWinnerSettledUID`/`TournamentPanelLandedUID` precedent — a fresh retry attempt (new merge member object, empty status) or a genuinely different winner is never silently short-circuited.

## Deviations from Plan

None — plan executed exactly as written. One minor in-flight test-fixture correction (not a deviation from plan intent): the Task 2 RED test's writer-Job fixture needed an explicit `UID` field, since the controller-runtime fake client (unlike a real apiserver) does not auto-assign one on `Create` — without it, the stamped marker value would have been an indistinguishable empty string. Caught and fixed before the GREEN commit landed; folded into the GREEN commit alongside the production fix.

## Issues Encountered
- `make lint` initially flagged `logf.FromContext(ctx).V(0).Info(...)` in the Task 1 refusal-path log line (`logcheck`: `.V(0)` is semantically redundant with the default level). Fixed by dropping the explicit `.V(0)` — `Info()` alone is the same default level the plan's "log at V(0)" instruction called for; re-ran `golangci-lint run ./internal/controller/...` to confirm `0 issues.` before continuing.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- 61-VERIFICATION.md gap 3 (truth 12a) is closed: the merge stage's two reporter gates now carry the same TTL-GC cure the panel (61-13) already had.
- Full Layer A envtest suite green apart from the pre-existing, unrelated `project_boundary_push_test.go:685` load-race flake (already logged in `deferred-items.md`, confirmed structurally untouched by this diff — zero project-boundary-push files modified).
- No new gaps surfaced during this plan; ready for the orchestrator's post-wave STATE.md/ROADMAP.md update.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-06*

## Self-Check: PASSED

- FOUND: internal/controller/tournament_merge.go
- FOUND: internal/controller/tournament_merge_test.go
- FOUND: internal/controller/tidepool.go
- FOUND: internal/controller/tidepool_winner_carry_rung_test.go
- FOUND: api/v1alpha3/task_types.go
- FOUND: charts/tide-crds/templates/task-crd.yaml
- FOUND: config/crd/bases/tideproject.k8s_tasks.yaml
- FOUND: .planning/phases/61-tournament-selection-cost-gated-opt-in/61-19-SUMMARY.md
- FOUND commit 1c4e4280 (test RED — Task 1)
- FOUND commit e31c57d8 (fix GREEN — Task 1)
- FOUND commit e9c9907e (test RED — Task 2)
- FOUND commit 2149b741 (fix GREEN — Task 2)
- FOUND commit 9193a31a (test RED — Task 3)
- FOUND commit 448a33bf (fix GREEN — Task 3)
- FOUND commit ce2dc00e (docs: plan summary)
