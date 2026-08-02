---
phase: 59-generate-and-filter-at-planner-seams
plan: 04
subsystem: infra
tags: [go-git, git-push, tide-push, branch-deletion, generate-and-filter]

# Dependency graph
requires:
  - phase: 57
    provides: pkg/git Push (BasicAuth/PAT credential surface, refspec/error-wrap shape) that DeleteBranch mirrors
provides:
  - "pkg/git.DeleteBranch(ctx, repo, branch, pat) — deletes a remote branch via the spike-confirmed empty-source refspec"
  - "tide-push --delete-branches CSV flag, gated on a successful stage/push"
affects: [59-10]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Empty-source refspec (config.RefSpec(\":refs/heads/<branch>\")) through PushContext deletes a remote ref in go-git v5.19.0; a delete against an already-absent branch is an idempotent no-op (gogit.NoErrAlreadyUpToDate, swallowed rather than surfaced)"
    - "A destructive git primitive reuses the existing x-access-token BasicAuth/PAT credential surface verbatim — never a new credential path"
    - "CSV flags with structureless tokens (branch names, no colon) reject a blank token by index+raw-input rather than silently skipping it (contrast with splitCSV's silent-skip convention used by --integrate-task-branches)"

key-files:
  created:
    - pkg/git/branch_delete.go
    - pkg/git/branch_delete_test.go
  modified:
    - cmd/tide-push/main.go
    - cmd/tide-push/main_test.go

key-decisions:
  - "Resolved RESEARCH Open Question 2 / Assumption A1 empirically: TestDeleteBranchSpikeConfirmsEmptySourceRefspec proves go-git v5.19.0 deletes a remote ref via an empty-source refspec pushed through PushContext, before DeleteBranch's shape was committed"
  - "Deleting an already-absent branch is an idempotent no-op (gogit.NoErrAlreadyUpToDate swallowed inside DeleteBranch), not a named error — spike-confirmed by TestDeleteBranchAlreadyAbsent, so 59-10's caller can double-delete safely"
  - "--delete-branches is parsed fail-closed up front (before any git operation, mirroring --stage-envelopes), but the delete ACTION only runs after runPush's success boundary (finishPushSuccess), never inline with staging — closes T-59-04-02 (prune-before-stage race)"

patterns-established:
  - "finishPushSuccess is runPush's single success exit (both the real-push and idempotent-already-up-to-date paths funnel through it) — a natural seam for any future post-push, pre-envelope step"

requirements-completed: [FAN-04]

# Metrics
duration: ~25min
completed: 2026-08-02
---

# Phase 59 Plan 04: DeleteBranch Primitive + tide-push --delete-branches Flag Summary

**pkg/git.DeleteBranch deletes a remote branch via a spike-confirmed empty-source refspec on Push's exact credential surface, wired into tide-push as a `--delete-branches` CSV flag gated on a successful stage/push.**

## Performance

- **Duration:** ~25 min
- **Completed:** 2026-08-02T01:58:15Z
- **Tasks:** 2
- **Files modified:** 4 (2 created, 2 modified)

## Accomplishments

- Resolved the plan's LOW-confidence open question (RESEARCH Open Question 2 / Assumption A1) with a real spike test BEFORE committing `DeleteBranch`'s shape: an empty-source refspec (`":refs/heads/<branch>"`) pushed through `PushContext` does delete the remote ref in go-git v5.19.0.
- Shipped `pkg/git.DeleteBranch`, mirroring `Push`'s signature/auth/error-wrap exactly — same `x-access-token` BasicAuth/PAT surface, no new credential path (T-59-04-03).
- Discovered (via the spike) that deleting an already-absent branch surfaces `gogit.NoErrAlreadyUpToDate`, the same sentinel `Push`'s own idempotent-restage callers already treat as success — `DeleteBranch` swallows it so a double-delete is a safe no-op rather than a distinguishable error.
- Wired `tide-push --delete-branches` (CSV of branch names), parsed fail-closed up front via `parseDeleteBranches` (mirrors `parseStageEnvelopes`'s up-front-before-any-git-op convention), with the delete action itself gated on the stage/push success boundary via a new shared `finishPushSuccess` exit (T-59-04-02 — never inline with staging).

## Task Commits

Each task was committed atomically:

1. **Task 1: go-git delete-refspec spike + DeleteBranch primitive** - `fc2d8118` (feat)
2. **Task 2: tide-push --delete-branches flag** - `bae3572f` (test, RED) → `6ae25fab` (feat, GREEN)

**Plan metadata:** (this commit, docs: complete plan)

## Files Created/Modified

- `pkg/git/branch_delete.go` - `DeleteBranch(ctx, repo, branch, pat)`: empty-source-refspec delete on Push's credential surface; empty-branch guard; idempotent on already-absent branches.
- `pkg/git/branch_delete_test.go` - Spike test proving the refspec form (Task 1's mandated de-risking step), `TestDeleteBranch` (real push-then-delete against a scratch remote), `TestDeleteBranchAlreadyAbsent` (idempotency), `TestDeleteBranchValidatesArgs` (nil repo / empty branch guards).
- `cmd/tide-push/main.go` - `--delete-branches` flag + `parseDeleteBranches` (fail-closed CSV parse); `runPush` now funnels both success exits through a new `finishPushSuccess`, which calls `deleteNamedBranches` (attempts every branch even if one fails, combined error via `errors.Join`) only after the push has already landed.
- `cmd/tide-push/main_test.go` - `TestParseDeleteBranches` (happy path, empty no-op, blank-token rejection table) and `TestDeleteBranchesFlag` (empty flag no-op, two-branch CSV deletes both post-push, malformed CSV rejected before any git operation) driven through the full `run(cfg)` entry point.

## Decisions Made

- The refspec form and the idempotency-on-absent-branch behavior were both determined empirically via spike tests rather than assumed from documentation — per the plan's explicit instruction and per the "Observe First" project-wide rule. Both are now asserted by executable tests, not just documented.
- `--delete-branches`' fail-closed blank-token rejection deliberately diverges from the existing `splitCSV` helper's silent-skip convention (used by `--integrate-task-branches`): a branch-name CSV has no structural marker to key a more specific malformed-token error on, so an empty token itself is the signal, and rejecting it (rather than silently dropping it) avoids a caller's typo silently pruning fewer branches than intended.
- A partial delete failure (some branches deleted, one fails) is surfaced as a generic failure exit with a distinct envelope reason (`branch-delete-failed`) — but the push itself, already landed by that point, is never treated as undone. This plan does not invent a new dedicated exit code for it (matching the existing `push-failed`/`diff-failed`/`gitleaks-error` convention of reusing `exitGenericFail` with a distinguishing reason).

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered

None. The Task 1 spike ran clean on the first attempt (empty-source refspec confirmed the plan's documented idiom without needing to fall back to the alternative forms it flagged as a contingency).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `pkg/git.DeleteBranch` and `tide-push --delete-branches` are ready for plan 59-10 to consume: 59-10 owns computing the non-winner branch set (this round's own `tide/wt-<sibling-uid>` branches minus the winner, T-59-04-01) and the controller-side stage-before-prune sequencing enforcement.
- No blockers. `go-git` stays pinned at v5.19.0 (verified unchanged in go.mod).

---
*Phase: 59-generate-and-filter-at-planner-seams*
*Completed: 2026-08-02*

## Self-Check: PASSED

All created files verified present (`pkg/git/branch_delete.go`, `pkg/git/branch_delete_test.go`, `cmd/tide-push/main.go`, `cmd/tide-push/main_test.go`, this SUMMARY.md); all 4 task/plan commits (`fc2d8118`, `bae3572f`, `6ae25fab`, `f878af07`) verified present in `git log`.
