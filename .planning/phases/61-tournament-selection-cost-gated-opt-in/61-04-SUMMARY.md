---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 04
subsystem: infra
tags: [tidepool, fan-out, reduce, tournament, winner-carry, prompt-templates, k8s-jobs]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in (plan 03)
    provides: dispatchTournamentReduce orchestration (panel -> collect -> rank), the ensureTournamentMerge stub/handoff point, the round prompt-staging gate generalized to recognize a lone Spec.Rung-only merge member
  - phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
    provides: ensureRungWinnerCarried/resolveRungWinnerParent/stampTidepoolWinner (tidepool.go), reused UNMODIFIED
  - phase: 59-generate-and-filter-at-planner-seams
    provides: ensureRoundPromptWritten/routeFilterZeroClear/escalateFilterSeamExhausted/rungSeamPointers (tidepool.go), reused UNMODIFIED
provides:
  - "ensureTournamentMerge: the real merge-seam implementation (replaces the 61-03 stub) — synthesizes a synthetic (N+1)th tidepool member, stages its prompt via ensureRoundPromptWritten BEFORE dispatch (T-61-11), dispatches via the ordinary rung-planner path, re-stamps LabelTidepoolWinner + carries via the UNMODIFIED ensureRungWinnerCarried on Succeeded, and bounds a merge-Job-failure retry to ONLY the merge stage via the seam's own LoopPolicy/LoopStatus.Iteration"
  - "system_merge.tmpl: the graft-merge prompt (winner base + every runner-up scoped explicitly, never-a-from-scratch-rewrite prohibition, coverage-not-conservatism directive), registered as role=\"merge\" in LoadPromptTemplate, render-test pinned (not byte-ratcheted)"
  - "isTournamentMergeMemberTask + a minimal gateChecks addition (task_controller.go): the merge member's OWN reconcile never dispatches its planner Job until its prompt-writer Job confirms staging — closes the T-61-11 dispatch-to-missing-prompt race the reduce-side check alone cannot prevent"
affects: [61-05, 61-06, 61-07, 61-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Merge member = a lone Rung-carrying Task with NO Spec.Tidepool block, dispatched through the UNMODIFIED ordinary rung-planner path (buildEnvelopeIn's existing Rung != \"\" stamping) — zero new dispatch/envelope code, confirmed by reading ensureRungWinnerCarried/resolveRungWinnerParent in full BEFORE writing any code (RESEARCH Assumption A1: both operate purely on Spec.Rung/Spec.PlanRef/UID, never a tidepool-group label)"
    - "PlanRef/Rung copied from the bracket winner, never re-derived via ensureRungHostingChain — the round's hosting chain already exists from when the round was originally triggered, and every round sibling (including the winner) already carries the identical PlanRef via reporter.ExpandTidepool's base.DeepCopy() shape"
    - "Owner ref set to PlanRef's own Plan object up front (mirrors expandConfigDeclaredTidepool's sibling convention exactly) so Reconcile's own step-4 owner-ref attempt becomes a harmless idempotent no-op instead of an 'already owned by another controller' conflict"
    - "Merge-stage retry reuses the SEAM's own LoopStatus.Iteration counter (the SAME one routeFilterZeroClear consumes for a zero-clear regen lap) — one seam-level loop budget, never a second/bespoke counter; escalateFilterSeamExhausted (tidepool.go) reused UNMODIFIED for exhaustion since it is rung/strategy-generic"
    - "A NEW template is loaded via common.LoadPromptTemplate(\"merge\", \"system\") but rendered SERVER-SIDE into Spec.SharedContext, not delivered via EnvelopeIn.Prompt — the merge member dispatches through the PromptPath-staged-file convention every Rung Task not itself a hierarchy planner uses, distinct from the verifier dispatch class system_filter.tmpl/system_shadow.tmpl serve"

key-files:
  created:
    - internal/controller/tournament_merge.go
    - internal/controller/tournament_merge_test.go
    - internal/subagent/common/templates/system_merge.tmpl
  modified:
    - internal/controller/tournament.go
    - internal/controller/task_controller.go
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/prompt_templates_test.go

key-decisions:
  - "RESEARCH Assumption A1 VERIFIED, not just assumed: ensureRungWinnerCarried/resolveRungWinnerParent were read in full before writing tournament_merge.go and confirmed to operate purely on winnerSibling.Spec.Rung + Spec.PlanRef + UID — no tidepool-group label is ever read — so the merge member (a genuinely-distinct, non-tidepool-labeled Task CR) resolves identically without any adaptation to that shared machinery."
  - "Resolved RESEARCH Pattern 3's Open Question 3 in favor of the simpler design: the merge member is a plain Rung-carrying Task Created directly (mirroring PATTERNS.md's own explicit recommendation), NOT a nested 1-member tidepool sub-round-trip through expandConfigDeclaredTidepool — a nested round would re-enter dispatchTidepoolReduce's own tournament case on the merge output, dispatching an unwanted second K-panel against the merge's own result."
  - "Resolved RESEARCH Open Question 1/A4: a merge-Job failure retries ONLY the merge stage, bounded by the SAME seam-level LoopStatus.Iteration counter routeFilterZeroClear already consumes for zero-clear regeneration — D-14's 'fresh rounds are new reservations' language is scoped to a zero-floor-clearing round, never a post-bracket merge crash, so both retry classes share one loop budget rather than a second/bespoke counter."
  - "renderTournamentMergePrompt threads decisions (the map dispatchTournamentReduce already built via collectTournamentDecisions) into the prompt so each runner-up's score/findings/summary is REAL bracket-verdict content, not a placeholder — a minor signature addition beyond the plan's own pseudocode (ensureTournamentMerge(ctx, reduce, project, winner, graftMaterial, decisions)), needed to satisfy the plan's own \"each graft-material candidate's artifact/findings/bracket score\" requirement without introducing new podjob plumbing."

requirements-completed: [FAN-05]

# Metrics
duration: ~16min (commit span; substantially longer including upfront context-gathering — reading ensureRungWinnerCarried/resolveRungWinnerParent/expandConfigDeclaredTidepool/hosting_chain.go/WriteRoundPrompt in full, and working through the T-61-11 dispatch-race design before writing any code)
completed: 2026-08-04
---

# Phase 61 Plan 04: Tournament Merge Stage Summary

**The tournament reduce's merge stage — the "+1" in N·(1+K)+1 — now dispatches a real graft Job through the unmodified rung-planner path, with a structural prompt-staging gate closing the dispatch-to-missing-prompt race the reduce-side check alone could not prevent.**

## Performance

- **Duration:** ~16 min (commit span, 15:28–15:44)
- **Tasks:** 3 completed
- **Files modified:** 7 (3 created, 4 modified)

## Accomplishments

- `system_merge.tmpl` authored and registered (`role="merge"`, `PromptTemplateVersion` bumped v11→v12): the graft-merge prompt explicitly scopes "graft from EVERY runner-up, not just the first" and prohibits a from-scratch rewrite, carries the coverage-not-conservatism directive, and is render-test pinned (NOT added to the byte-ratchet set).
- `ensureTournamentMerge` (tournament_merge.go) replaces the 61-03 stub: synthesizes the merge member as a synthetic (N+1)th tidepool member (a lone `Spec.Rung`-carrying Task with NO `Spec.Tidepool` block), stages its prompt via the reused `ensureRoundPromptWritten` before ever treating it as dispatched, and on Succeeded re-stamps `LabelTidepoolWinner` and carries via the UNMODIFIED `ensureRungWinnerCarried`.
- The 61-03 stub is DELETED from `tournament.go`; the merge-seam invocation in `dispatchTournamentReduce` now calls the real implementation.
- A merge Job Failed retries ONLY the merge stage (deletes the stale merge member, increments the seam's own `LoopStatus.Iteration`, re-Creates fresh on the next reconcile) bounded by `ResolveLoopPolicy` — never a fresh N-candidate round; exhaustion routes through the reused `escalateFilterSeamExhausted` (requireApproval park / escalate).
- Closed a genuine dispatch-race gap the plan's own threat model (T-61-11) flags but that the reduce-side `ensureRoundPromptWritten` call alone cannot prevent: the merge member is a real, persisted Task CR (required so the prompt-writer reporter Job can `Get` it by name), so its OWN independent reconcile could otherwise race ahead of its prompt-writer Job and attempt to dispatch to a not-yet-written file. A minimal `isTournamentMergeMemberTask` gate in `gateChecks` (task_controller.go) closes this — the merge member's own reconcile re-checks the identical staging precondition before ever reaching `checkReadinessGates`.
- Envtest coverage (`tournament_merge_test.go`, fake-client harness mirroring `tournament_test.go`/`tidepool_winner_carry_rung_test.go`): idempotent synthesis, the prompt-staging gate proven from BOTH the reduce's and the merge member's own perspective, winner-carry keyed on the merge member's own UID with an explicit collision guard against the original bracket winner's UID, D-06 re-entry (the reduce's `LoopStatus` stays untouched), bounded retry (plan rung) and exhaustion (phase rung, mirroring `TestTournamentZeroClearRouting`'s own assertions).

## Task Commits

1. **Task 1: system_merge.tmpl merge-role prompt + registration + render-test pin** - `436b5af8` (feat)
2. **Task 2: ensureTournamentMerge — synthesize, STAGE prompt, dispatch, re-stamp winner, carry, bounded retry (and DELETE the 61-03 stub)** - `89c57775` (feat)
3. **Task 3: Merge-member envtest — synthesis, prompt-staging gate, re-stamp, carry reuse, D-06 re-entry, bounded retry** - `41d2bae3` (test)

_Note: no separate plan-metadata commit in worktree mode — the orchestrator handles shared-file commits after merge._

## Files Created/Modified

- `internal/subagent/common/templates/system_merge.tmpl` - NEW: the graft-merge prompt (winner base, every runner-up scoped explicitly, never-a-from-scratch-rewrite prohibition, coverage-not-conservatism directive, level-generic JSON child-CRD emission contract)
- `internal/subagent/common/prompt_templates.go` - `role="merge"` registered in `LoadPromptTemplate`'s doc table; `PromptTemplateVersion` v11→v12
- `internal/subagent/common/prompt_templates_test.go` - NEW `TestRenderTournamentMergePrompt`: pins the per-runner-up scope phrase, the from-scratch-rewrite prohibition, every runner-up name rendering (not just the first), and the coverage-not-conservatism directive
- `internal/controller/tournament_merge.go` - NEW: `tournamentMergeMemberName`, `isTournamentMergeMemberTask`, `ensureTournamentMerge`, `parkTournamentMergeStaging`, `createTournamentMergeMember`, `mergePromptRenderData`/`mergeRunnerUpRenderData`, `renderTournamentMergePrompt`, `retryOrExhaustTournamentMerge`, `dereferenceTournamentTasks`
- `internal/controller/tournament_merge_test.go` - NEW: 5 tests covering synthesis idempotency, the prompt-staging gate (both call sites), winner-carry UID-keying + D-06 re-entry, bounded retry, and exhaustion
- `internal/controller/tournament.go` - the 61-03 `ensureTournamentMerge` stub method DELETED; `dispatchTournamentReduce`'s merge-seam call site now threads `decisions` through to the real implementation
- `internal/controller/task_controller.go` - `gateChecks` gains a minimal `isTournamentMergeMemberTask` check (see Deviations)

## Decisions Made

See `key-decisions` in the frontmatter above for the full rationale on: (1) Assumption A1 verification, (2) the plain-Task vs. nested-tidepool design choice, (3) the merge-retry loop-budget sharing decision, and (4) threading `decisions` into the prompt render.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Added a minimal `isTournamentMergeMemberTask` gate to `gateChecks` (task_controller.go)**
- **Found during:** Task 2, while implementing the T-61-11 mitigation the plan's own threat model requires
- **Issue:** The plan's Task 2 action text describes staging the prompt from the REDUCE's own perspective (`ensureTournamentMerge` calling `ensureRoundPromptWritten`) — but the merge member itself is necessarily a real, persisted Task CR (the prompt-writer reporter Job does a live `client.Get` by name against it, so it cannot be staged before it exists). Once persisted with `Spec.Rung` set (required for `WriteRoundPrompt`'s own `hasRung` gate to fire), the merge member's OWN independent `TaskReconciler.Reconcile` → `gateChecks` pass has no existing gate preventing it from racing ahead and dispatching its planner Job before the SAME prompt-writer Job the reduce just triggered actually completes — round SIBLINGS avoid this because `isRoundSeedTask`'s gate applies BEFORE they are ever Created (they don't exist as CRs yet), but that gate is explicitly scoped to a `Spec.Tidepool.Reduce != nil` Task (its own doc comment states this precondition) and does not apply to a lone `Spec.Rung`-only Task with no Tidepool block. Without a fix, T-61-11's own must-have ("a promptWritePending state parks the merge (zero dispatch)") would not structurally hold for the merge member's own dispatch path — only for the reduce's perception of readiness.
- **Fix:** Added `isTournamentMergeMemberTask(task)` (tournament_merge.go, in-scope) — a lone Rung-carrying, Tidepool-nil Task whose PromptPath carries the `tournament/` prefix — and a ~15-line check in `gateChecks` (task_controller.go, out of the plan's declared file list) that re-runs the identical `ensureRoundPromptWritten` call (same deterministic Job name, keyed on the merge member's own UID) and parks (never dispatches) until `promptWriteDone`. A `promptWriteFailed` result also stays parked here — `ensureTournamentMerge` (the reduce's own reconcile) is what detects the failure and drives the seam's bounded retry/escalation; the merge member never escalates itself.
- **Files modified:** `internal/controller/task_controller.go` (the gate), `internal/controller/tournament_merge.go` (the discriminator)
- **Verification:** `TestEnsureTournamentMerge_PromptStagingGate_ZeroDispatchWhilePending` explicitly asserts `r.gateChecks(ctx, &mergeMember)` returns `shouldHalt=true` and creates zero new Jobs while the prompt-writer Job is pending. Full `internal/controller` suite green (342/342 specs, 1 pre-existing unrelated flake re-confirmed passing in isolation — see Issues Encountered).
- **Committed in:** `89c57775` (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (Rule 2 — missing critical functionality; the T-61-11 mitigation the plan itself requires cannot structurally hold without it)
**Impact on plan:** Necessary for the plan's own threat-model mitigation to be real rather than aspirational. No scope creep beyond the ~15-line gate + its ~10-line discriminator; every other file matches the plan's declared scope.

## Known Stubs

None — the merge stage is a complete, dispatchable implementation. No placeholder/empty-value paths were introduced.

## Threat Flags

None beyond what the plan's own `<threat_model>` already registers (T-61-03/T-61-04/T-61-07/T-61-08/T-61-11) — every one of those five threats is addressed by this plan's own code (redaction chokepoint, loop-policy-bounded retry, UID-keyed reporter Job naming, `Role="planner"` reuse with no new role string, and the prompt-staging gate covered by the deviation above).

## Issues Encountered

- envtest binaries were not pre-provisioned in this worktree (same gotcha 61-03's own SUMMARY documented): ran `make setup-envtest` inline, then used an ABSOLUTE `KUBEBUILDER_ASSETS` path for all envtest runs.
- Full `internal/controller` suite: 341/342 specs passed; the sole failure (`ProjectReconciler boundary-push bounded auto-retry ... Test 9`, `project_boundary_push_test.go:685`, an `Eventually` 5s timeout) is git-archaeology-confirmed unrelated to this plan's diff — `git diff --stat` against this plan's base shows only `task_controller.go`/`tournament.go`/`tournament_merge.go`/`tournament_merge_test.go` touched, zero overlap with `project_boundary_push_test.go` or any `ProjectReconciler` file. Re-ran the SAME spec in isolation immediately after (`-ginkgo.focus="Test 9: succeeded Job already stamped"`) and it passed in 8.6s — confirms the documented `layer-a-envtest-flakes-pr9` CPU-contention class (STATE.md), not a regression.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The tournament reduce now runs end-to-end through a real merge dispatch: panel → rank → merge (real Job, staged prompt, winner-carry) → the seam's ordinary verify loop — no remaining handoff stub in `tournament.go`/`tournament_merge.go`.
- `go build`/`go vet` clean across `internal/controller`, `internal/subagent/common`; `golangci-lint run --new-from-rev` on the full diff reports 0 issues; `gofmt -l` clean.
- Template ratchet set (`internal/eval/testdata/ratchets/`) untouched (`git diff --exit-code` clean) — `system_merge.tmpl` is render-test pinned only, per the plan's own instruction.
- `make test-int` (kind cluster) was NOT run — the plan's own `<verification>` block frames it as a wave-level check ("after the wave"), matching 61-03's own precedent; deferred to the orchestrator's phase/wave-level verification pass.
- Two known gaps carried forward from 61-03's own SUMMARY remain open and are unaffected by this plan: `triggerFilterRegeneration`'s hardcoded filter-strategy regen seed, and `checkTidepoolReduceReadiness`'s `groupFailed` branch not special-casing tournament hard-fails — both flagged for 61-05 (trigger surface) or a gap-closure plan, neither touched by this plan's merge-stage work.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-04*

## Self-Check: PASSED

All declared key-files (`internal/controller/tournament_merge.go`,
`internal/controller/tournament_merge_test.go`,
`internal/subagent/common/templates/system_merge.tmpl`, plus the four
modified files) confirmed present on disk; all 4 commit hashes
(`436b5af8`, `89c57775`, `41d2bae3`, `7c9ce889`) confirmed present in
`git log --oneline --all`.
