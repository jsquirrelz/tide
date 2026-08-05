---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 14
subsystem: infra
tags: [kubernetes, controller-runtime, tournament-selection, prompt-templates, gate-checks]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "61-11 (wave 9) — merge member stamped LabelTidepoolRole=sibling, gateChecksTidepoolSibling/tournamentMergeMemberSiblingPromptGate"
provides:
  - "isTournamentMergeMemberTask discriminates the merge member from candidate siblings by PromptPath /merge/prompt.md suffix, not role label (CR-04)"
  - "tournamentMergePromptGate's promptWriteFailed branch surfaces a bounded RequeueAfter + Reconciling condition + Warning Event instead of an empty-result silent halt (CR-04)"
  - "The tournament merge prompt names each candidate's real workspace-relative children/ product channel, not only its empty planner-rung branch (WR-04)"
affects: [61-verification, gap-closure]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "PromptPath-suffix discriminators over role-label discriminators once a role label is shared across multiple Task shapes in the same reconcile path"
    - "A gate that must never go dark routes its own failure branch through a dedicated park-with-condition-and-Event helper, distinct from the seam-level escalation owned by the reduce's own reconcile"

key-files:
  created: []
  modified:
    - internal/controller/tournament_merge.go
    - internal/controller/task_controller.go
    - internal/controller/tournament_merge_test.go
    - internal/subagent/common/templates/system_merge.tmpl
    - internal/subagent/common/prompt_templates_test.go
    - api/v1alpha3/shared_types.go

key-decisions:
  - "isTournamentMergeMemberTask now requires BOTH the tournament/ prefix AND the /merge/prompt.md suffix — the role label (shared with siblings since 61-11) cannot discriminate, per the plan's interfaces section"
  - "tournamentMergePromptGate's promptWriteFailed branch stamps a Reconciling-typed condition (new Reason ReasonTournamentMergePromptWriteFailed) and a 10s bounded requeue on the merge member itself, while seam-level escalation stays owned by ensureTournamentMerge/retryOrExhaustTournamentMerge (the shared ensureRoundPromptWritten helper is untouched)"
  - "Added tournamentGraftChildrenPath(uid) helper returning workspace-relative envelopes/<uid>/children/, mirroring podjob/collectCandidateChildCRDs' existing mount convention, rather than inlining the fmt.Sprintf at each call site"
  - "system_merge.tmpl keeps the branch reference for the record but reframes it as non-readable and adds the children/ path as the load-bearing graft input, matching the render-test-pinned (not byte-ratcheted) convention already recorded for this template"

requirements-completed: [FAN-05]

# Metrics
duration: 15min
completed: 2026-08-05
---

# Phase 61 Plan 14: Merge-Member Discriminator + Graft-Channel Prompt Summary

**Tightened the tournament merge-member discriminator to its unique `/merge/prompt.md` PromptPath suffix (closing CR-04's sibling over-match and silent-wedge defects) and pointed the merge prompt at each candidate's real `envelopes/<uid>/children/` product channel instead of its empty planner-rung branch (closing WR-04's dead graft references).**

## Performance

- **Duration:** ~15 min (2026-08-05T02:38:54-04:00 base → 2026-08-05T02:53:09-04:00 last commit)
- **Tasks:** 2 completed (both TDD, RED then GREEN)
- **Files modified:** 6

## Accomplishments

- `isTournamentMergeMemberTask` no longer matches candidate siblings — it requires the merge member's own unique `/merge/prompt.md` PromptPath suffix, since the role label (`LabelTidepoolRole=sibling`) is now shared between the merge member and every real candidate (61-11, wave 9).
- `tournamentMergePromptGate`'s `promptWriteFailed` branch no longer returns an empty, unrequeued `ctrl.Result{}`. It now routes through a new `parkTournamentMergePromptWriteFailed` helper that stamps a bounded 10s `RequeueAfter`, a `Reconciling` condition (new `ReasonTournamentMergePromptWriteFailed`), and a Warning Event naming the failed prompt-writer Job — so a transient reporter failure is always operator-visible and keeps requeuing until the reduce's own `retryOrExhaustTournamentMerge` re-drives it.
- The tournament merge prompt (`system_merge.tmpl` + `renderTournamentMergePrompt`) now names each runner-up's (and the winner's) real workspace-relative product channel (`envelopes/<uid>/children/`), restoring the D-05 "graft the best material from every runner-up" contract instead of degrading to summary-guided regeneration off empty planner-rung branches.

## Task Commits

Each task followed RED → GREEN:

1. **Task 1: CR-04 — tighten discriminator + wedge-proof gate**
   - `0d93e953` test(61-14): RED - discriminator matches siblings + promptWriteFailed wedges the merge member
   - `812f18c3` fix(61-14): GREEN - merge discriminator = /merge/prompt.md suffix; promptWriteFailed surfaces + requeues
2. **Task 2: WR-04 — point the merge prompt at the real children/ channel**
   - `dcfb2aba` test(61-14): RED - merge prompt names empty planner-rung branches, not the children product channel
   - `f288a85b` fix(61-14): GREEN - merge prompt directs the graft at each runner-up's real children/ product channel

## Files Created/Modified

- `internal/controller/tournament_merge.go` — `isTournamentMergeMemberTask` suffix tightening; `mergeRunnerUpRenderData`/`mergePromptRenderData` gain `ChildrenPath`/`WinnerChildrenPath`; new `tournamentGraftChildrenPath` helper; `renderTournamentMergePrompt` populates both fields
- `internal/controller/task_controller.go` — `tournamentMergePromptGate` routes `promptWriteFailed` through new `parkTournamentMergePromptWriteFailed` (bounded requeue + condition + Event)
- `internal/controller/tournament_merge_test.go` — new discriminator test, new `tournamentMergePromptGate` promptWriteFailed test, new `renderTournamentMergePrompt` children-path test
- `internal/subagent/common/templates/system_merge.tmpl` — directs the model at each candidate's real children/ path, Opus-literal scoped ("read every runner-up's children/ directory, not just the first")
- `internal/subagent/common/prompt_templates_test.go` — `mergePromptFixture`/`mergeRunnerUpFixture` gain `WinnerChildrenPath`/`ChildrenPath`; render assertions extended
- `api/v1alpha3/shared_types.go` — new `ReasonTournamentMergePromptWriteFailed` condition reason constant

## Decisions Made

- Used the plan-mandated `strings.HasSuffix(task.Spec.PromptPath, "/merge/prompt.md")` discriminator rather than a role-label exclusion, since 61-11 already made the role label shared between the merge member and its siblings.
- Kept `ensureRoundPromptWritten` (the shared filter-round helper) completely untouched, per the plan's explicit instruction — all new behavior lives in the tournament-specific `tournamentMergePromptGate`/new helper.
- Chose a 10s bounded requeue for the promptWriteFailed park (matching `ensureRoundPromptWritten`'s own `promptWritePending` cadence already used on this seam) rather than the plan's suggested 30s example — consistency with the existing cadence on the same code path took precedence over the plan's illustrative number.
- Kept the branch reference in the merge prompt (for record-keeping) alongside the new children/ path rather than removing it, since the plan's action explicitly said "alongside (or replacing)".

## Deviations from Plan

None — plan executed exactly as written. The 10s vs. 30s RequeueAfter choice (noted above) is a within-spec implementation detail; the plan itself said "e.g. 30s, matching the parked-arm cadence" and the closest existing parked-arm cadence on this seam is `ensureRoundPromptWritten`'s own 10s.

## Issues Encountered

- Early in the session a `cd /Users/justinsearles/Projects/tide && go test ...` command accidentally targeted the main repo checkout instead of this worktree, producing a confusing "no tests to run" result (the main repo's copy of the test files had none of the new tests). Corrected by running all subsequent commands from the worktree's default cwd (no `cd`); no files were affected in the main repo, and no worktree-safety rule was violated once caught.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- CR-04 and WR-04 are both closed with RED→GREEN regressions (`go test ./internal/controller/ -run Tournament` and `go test ./internal/subagent/common/ -run 'Merge|Prompt'` both green; `go build ./...`/`go vet` clean on all touched packages).
- The other 61-VERIFICATION.md gaps (CR-01 settlement, CR-02 hard-fail escalation, CR-03 TTL re-billing, WR-01/WR-02/WR-03 and Defects A/B from 61-10/61-11) are out of this plan's scope and remain tracked separately.
- `internal/controller` and `internal/subagent/common` unit suites are clean; the pre-existing `TestControllers` Ginkgo envtest suite could not run in this sandbox (missing `/usr/local/kubebuilder/bin/etcd` binary) — unrelated to this plan's changes, confirmed via `go vet`/targeted `go build` passing clean on every touched package.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-05*

## Self-Check: PASSED

All 6 modified files confirmed present on disk; all 4 task commits (`0d93e953`, `812f18c3`, `dcfb2aba`, `f288a85b`) confirmed in git log.
