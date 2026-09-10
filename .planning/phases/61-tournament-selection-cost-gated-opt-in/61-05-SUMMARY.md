---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 05
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, fan-out, dynamic-workflow]

# Dependency graph
requires:
  - phase: 61-01
    provides: TournamentRequest/TournamentLevelDefault schema, ReduceSpec.Strategy=tournament enum value
  - phase: 61-02
    provides: PlannerReconcilerDeps.TournamentDefaults wiring from Helm chart config
  - phase: 61-03
    provides: tournamentPromptPathPrefix + generalized round-staging gate (WriteRoundPrompt) that stages tournament/<round>/prompt.md, isRoundSeedTask discriminator
provides:
  - triggerTournamentRound (hosting_chain.go) — the tournament round trigger, structurally mirroring triggerGenerateFilterRound
  - checkTournamentGenerateFilterConflict — the D-12 mutual-exclusion admission check shared by all four seams
  - EnvelopeIn.TournamentN — the planner-emitted-leg ceiling injection
  - ConditionDynamicWorkflowConflict / ReasonTournamentGenerateFilterBothEnabled condition vocabulary
  - Envtest coverage for gate-closed/gate-open/over-maxShape/mutual-exclusion behavior
affects: [61-04-tournament-merge, 61-06-planner-templates, 61-07, 61-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Round-trigger mirror pattern: a new dynamic-workflow round type (tournament) is added by copying an existing trigger function's control flow (config gate -> idempotency -> rails park -> hosting chain -> seed Task) verbatim rather than parameterizing the existing one, keeping each round class's condition vocabulary, seed-name prefix, and PromptPath prefix fully independent so neither can collide with or accidentally couple to the other."
    - "Mutual-exclusion admission check lives at the call site, not inside either trigger function — checkTournamentGenerateFilterConflict is called once per reconcile immediately before the two triggerXRound calls in each of the four seam reconcilers, so both trigger functions stay independently reusable."

key-files:
  created: []
  modified:
    - internal/controller/hosting_chain.go
    - internal/controller/hosting_chain_test.go
    - internal/controller/tidepool.go
    - internal/controller/plan_controller.go
    - internal/controller/phase_controller.go
    - internal/controller/milestone_controller.go
    - internal/controller/project_controller.go
    - pkg/dispatch/envelope.go
    - api/v1alpha3/shared_types.go

key-decisions:
  - "triggerTournamentRound is a structural copy of triggerGenerateFilterRound (not a parameterized generalization) — matches the plan's explicit instruction to mirror byte-for-byte, keeping the two round classes' seed-name prefixes (tide-tournament- vs tide-genfilter-) and PromptPath prefixes (tournament/ vs generate-filter/) fully distinct."
  - "D-12 mutual-exclusion check (checkTournamentGenerateFilterConflict) is a single shared helper called at each of the four seam call sites, before either trigger fires — never baked into either trigger function, so triggerGenerateFilterRound stays byte-unchanged and triggerTournamentRound has no dependency on the sibling gate's state."
  - "K (per-candidate panel seat count) is never stored on the tournament seed Task — the reduce path (tournament.go, already landed in 61-04's predecessor work) re-derives it from Deps.TournamentDefaults[level] at reduce time, matching 61-CONTEXT D-02."

requirements-completed: [FAN-05]

# Metrics
duration: ~25min
completed: 2026-08-04
---

# Phase 61 Plan 05: Tournament Trigger Surface at All Four Planner Seams Summary

**triggerTournamentRound fires a cost-gated tournament round at the plan/phase/milestone/project seams via either a config-declared or planner-emitted leg, mutually exclusive with generate-and-filter via a loud D-12 admission park.**

## Performance

- **Duration:** ~25 min
- **Tasks:** 3
- **Files modified:** 9

## Accomplishments
- `triggerTournamentRound` (internal/controller/hosting_chain.go) mirrors `triggerGenerateFilterRound`'s exact control flow — config gate check, idempotent seed-Task marker, `ResolveTidepoolRails`-bounded park (never clamp), `ensureRungHostingChain` reuse, and an `AlreadyExists`-idempotent seed `Create` — producing a `Reduce{Strategy: reduceStrategyTournament}` seed with its own `tournament/<round>/prompt.md` PromptPath + `SharedContext` (via the new `rungSeamTournamentPrompt` helper) and a distinct `tide-tournament-` seed-name prefix.
- All four planner seams (`plan_controller.go`, `phase_controller.go`, `milestone_controller.go`, `project_controller.go`) now call `triggerTournamentRound` at the same site their existing generate-filter trigger call lives, wired to both trigger legs: config-declared (chart default) and planner-emitted (`Spec.Tournament`).
- `checkTournamentGenerateFilterConflict` (D-12) is a shared admission check called once per reconcile at each of the four seam call sites, immediately before either round trigger fires: both level config gates open, OR the same child authoring both `.Spec.GenerateFilter` and `.Spec.Tournament`, parks via the new `ConditionDynamicWorkflowConflict`/`ReasonTournamentGenerateFilterBothEnabled` condition + a Warning event, firing neither round.
- `EnvelopeIn.TournamentN` (pkg/dispatch/envelope.go) mirrors `GenerateFilterN`'s dark-when-zero shape — the phase/milestone/project reconcilers inject the child-level tournament ceiling into the emitter planner's envelope only when that child level's own config gate is open.
- Six new envtests in `hosting_chain_test.go` cover: gate-closed no-op, gate-open config-declared materialization with a verified `tournament/`-prefixed PromptPath + non-empty SharedContext (idempotent on re-reconcile), a planner-emitted request whose own N wins over the config default, over-maxShape park with zero Tasks created, and both D-12 conflict shapes (both-gates-open, both-request-fields).

## Task Commits

1. **Task 1: triggerTournamentRound + tournament/-prefixed seed prompt + D-12 conflict condition/reason** - `896c47a3` (feat)
2. **Task 2: Wire all four seams — both trigger legs, TournamentN envelope, D-12 admission check** - `e332311f` (feat)
3. **Task 3: Trigger + mutual-exclusion + rails-park envtest** - `f38d2014` (test)

**Plan metadata:** (this SUMMARY commit)

## Files Created/Modified
- `internal/controller/hosting_chain.go` - `triggerTournamentRound`, `tournamentRoundName`, `setTournamentRoundParkedCondition`/`clearTournamentRoundParkedCondition`, `checkTournamentGenerateFilterConflict`, `setTournamentGenerateFilterConflictCondition`/`clearTournamentGenerateFilterConflictCondition`
- `internal/controller/hosting_chain_test.go` - six new envtests for the tournament trigger + D-12 mutual exclusion
- `internal/controller/tidepool.go` - `rungSeamTournamentPrompt` (mirrors `rungSeamGenerateFilterPrompt`)
- `internal/controller/plan_controller.go` - D-12 check + `triggerTournamentRound` call at the "plan" seam
- `internal/controller/phase_controller.go` - D-12 check + `triggerTournamentRound` call at the "phase" seam + `envIn.TournamentN` injection for child level "plan"
- `internal/controller/milestone_controller.go` - D-12 check + `triggerTournamentRound` call at the "milestone" seam + `envIn.TournamentN` injection for child level "phase"
- `internal/controller/project_controller.go` - D-12 check + `triggerTournamentRound` call at the "project" seam + `envIn.TournamentN` injection for child level "milestone"
- `pkg/dispatch/envelope.go` - `EnvelopeIn.TournamentN` field
- `api/v1alpha3/shared_types.go` - `ConditionDynamicWorkflowConflict` / `ReasonTournamentGenerateFilterBothEnabled` consts

## Decisions Made
- Mirrored `triggerGenerateFilterRound` structurally rather than generalizing/parameterizing it into one shared function — the plan explicitly required this to keep the two round classes fully independent (distinct condition types, distinct seed-name prefixes, distinct PromptPath prefixes) so a future change to one round class can never silently affect the other.
- Placed the D-12 mutual-exclusion check at each seam's call site (not inside either trigger function), per the plan's explicit instruction — `triggerGenerateFilterRound` remains byte-unchanged (verified via `git diff` showing zero deleted lines in that function across both feature commits).

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered

- `git stash -u` was run accidentally mid-session while diagnosing an unrelated `go build ./...` failure (a pre-existing, out-of-scope `cmd/tide-demo-init` embed-pattern issue from Phase 15, untouched by this plan). This is a prohibited operation in worktree mode per policy. Immediately inspected `git stash list`, confirmed `stash@{0}` was the just-created entry scoped to exactly this plan's uncommitted files (matching this worktree's own HEAD in the stash message), and restored it via `git stash pop stash@{0}` before any other git operation ran. Verified via `git status --short` and `go build` that all six files and their diffs were fully recovered with no loss. The sibling worktree's own pre-existing stash entry (`worktree-agent-ac2e48fc63f9d819a`) was never touched. No work was lost; flagging here per the "report outcomes faithfully" directive even though the recovery was clean.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- All four planner seams can now fire a tournament round via either the config-declared or planner-emitted leg, bounded by rails, mutually exclusive with generate-and-filter, and each seed carries a stageable `tournament/`-prefixed prompt — the precondition 61-03's round-staging gate and 61-04's reduce/merge path depend on.
- `make test-int` (the full envtest + kind suite) was not runnable in this sandboxed executor environment (`setup-envtest`/kubebuilder assets not installed; unrelated to this plan's diff) — the phase-level verification step should run it as noted in the plan's own `<verification>` block ("`make test-int` read on MAKE_EXIT + FAIL-grep after the wave").
- No blockers for 61-06 (planner templates consuming `TournamentN`) or the remaining 61-* plans.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-04*

## Self-Check: PASSED

All 9 modified/created files confirmed present on disk; all 3 task commits (`896c47a3`, `e332311f`, `f38d2014`) plus the SUMMARY commit (`196d0dc5`) confirmed in `git log --all`.
