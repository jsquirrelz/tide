---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 11
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, tournament, git-writer, failure-halt, plan-check-verify, gocyclo]

# Dependency graph
requires:
  - phase: 61 (plans 61-01..61-10)
    provides: the tournament merge/graft stage (tournament_merge.go), the winner/rung branch-exclusion in git_writer.go, the sibling tolerance guard in failure_halt.go, and the standing plan-check verify tier (Phase 52 D-03) this plan wires the tournament winner-carry into
provides:
  - "Defect A closed: the tournament merge/graft Task is stamped a sibling-role tidepool member at creation, so succeededTaskBranches excludes its phantom tide/wt-<uid> branch — wave-integration never tries to merge it"
  - "WR-03 closed: the same label routes the merge member's Failed terminal through failure_halt.go's sibling tolerance guard, so a conservative-profile project never self-halts against the merge stage's own bounded retry"
  - "Defect B closed: a plan-rung tournament winner's host Plan is driven Phase \"\"->Running once its merge member carries, making the STANDING (unchanged) enablement-gated reconcileWaveMaterialization seam reachable — the merged artifact re-enters the plan-check verify tier (D-06)"
affects: [61-16 (completing live re-lap), phase-61-verification-reverify]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Label reuse over new vocabulary: a synthetic tidepool member gets an EXISTING role value (sibling) rather than a new one, so downstream consumers (git_writer.go, failure_halt.go) need zero changes — only the label-stamping call site changes."
    - "Cross-controller Status.Phase drive, idempotent empty->X only: TaskReconciler patches a Plan's Status.Phase exactly once (empty->Running), never downgrading an already-advanced Plan — the owning PlanReconciler retains sole authority over every subsequent transition (Verifying/Succeeded/Failed)."
    - "Fail-closed-toward-no-wedge for cross-controller drives: an unresolvable or unvalidated target object is logged and skipped, never allowed to block the caller's own finalize path."

key-files:
  created:
    - internal/controller/tournament_plan_verify_reachability_test.go
  modified:
    - internal/controller/tournament_merge.go
    - internal/controller/git_writer_test.go
    - internal/controller/failure_halt_test.go
    - internal/controller/tournament_merge_test.go
    - internal/controller/task_controller.go

key-decisions:
  - "Defect A/WR-03 fixed by stamping LabelTidepoolRole=sibling on the merge member at creation (recommended option), NOT by widening git_writer.go's exclusion condition — git_writer.go and failure_halt.go are byte-unchanged, per the plan's acceptance criteria."
  - "Rule-1 deviation: the label reuse silently routed the merge member into gateChecks' tidepool-sibling early-return branch, which would have skipped the T-61-11 prompt-staging gate entirely (a real regression, caught by the pre-existing TestEnsureTournamentMerge_PromptStagingGate_ZeroDispatchWhilePending test). Fixed by extracting gateChecksTidepoolSibling + tournamentMergeMemberSiblingPromptGate (task_controller.go, outside this plan's declared files_modified) — the merge member is discriminated from a real round candidate by the absence of LabelTidepoolGroup (every real candidate always carries its round's group label; the merge member never does)."
  - "Defect B fixed at the carryDone branch of ensureTournamentMerge (tournament_merge.go), driving hostPlan.Status.Phase empty->Running, scoped to winner.Spec.Rung==\"plan\" only — matches T-61-11's live-proven defect (61-10). Phase/milestone/project-rung tournament winner-carry's own level-verify reachability is a SEPARATE, not-yet-confirmed question, carried forward rather than expanding this plan's scope (see Carried-Forward Notes)."

requirements-completed: [FAN-05]

# Metrics
duration: ~57min
completed: 2026-08-05
---

# Phase 61 Plan 11: Merge-Member Label Fix + Plan-Seam Verify Reachability Summary

**Stamped the tournament merge/graft Task a sibling-role tidepool member (closing the phantom-branch wave-integration failure and the conservative-profile self-halt) and drove a plan-rung tournament winner's host Plan into the standing plan-check verify tier via the existing enablement-gated trigger — all three fixes land RED-first with envtest regressions, zero changes to git_writer.go/failure_halt.go/the plan-check enablement gate.**

## Performance

- **Duration:** ~57 min (commit `3baebfcd` base to `8f9295cc`)
- **Tasks:** 2
- **Files modified:** 5 (+1 created)

## Accomplishments

- **Defect A closed** — `succeededTaskBranches` (git_writer.go:114/134) now excludes the tournament merge member's phantom `tide/wt-<uid>` branch: `createTournamentMergeMember` stamps `owner.LabelTidepoolRole = tidepoolRoleSibling` at creation, before Create, so the AlreadyExists re-Get path also observes it.
- **WR-03 closed** — the same label routes the merge member's Failed terminal through `setFailureHaltIfNeeded`'s sibling tolerance guard (failure_halt.go:100): a conservative-profile project no longer self-halts against `retryOrExhaustTournamentMerge`'s own bounded retry.
- **Defect B closed** — `driveTournamentPlanSeamVerifyReachable` (new, tournament_merge.go), called from `ensureTournamentMerge`'s carryDone branch, patches a plan-rung winner's host Plan from `Status.Phase==""` to `Running` — idempotent, fail-closed on an unresolvable/unvalidated Plan. This makes the STANDING, byte-unchanged `reconcileWaveMaterialization` seam (plan_controller.go:2530) reachable, so the merged artifact re-enters the plan-check verify tier under the existing `verificationEnabledForLevel` gate.
- **Regression caught mid-task** — the label reuse silently diverted the merge member into `gateChecks`' Phase-56 tidepool-sibling branch, which would have skipped the T-61-11 prompt-staging gate entirely. Caught by the pre-existing `TestEnsureTournamentMerge_PromptStagingGate_ZeroDispatchWhilePending` test going RED after the label fix; root-fixed with a discriminator keyed on the absence of `LabelTidepoolGroup`.
- All three fixes proven RED-before/GREEN-after against unmodified source; `go build`, `go vet ./internal/controller/...`, `golangci-lint run ./internal/controller/...` all clean; full envtest suite 344/345 green (the 1 failure is a pre-existing, isolation-confirmed CPU-contention flake unrelated to this diff).

## Task Commits

1. **Task 1: Defect A + WR-03 — stamp the merge member's tidepool-role label**
   - `test(61-11): RED - merge member phantom branch + conservative self-halt` — `1bc34089`
   - `fix(61-11): GREEN - stamp merge member tidepool-role so it is winner/rung-excluded and halt-absorbed` — `98ce46bc`
2. **Task 2: Defect B — drive a plan-rung tournament winner's host Plan into the standing plan-check verify tier**
   - `test(61-11): RED - plan-seam tournament winner never reaches the standing plan-check tier` — `734f86b2`
   - `fix(61-11): GREEN - tournament plan-seam winner re-enters the standing plan-check verify tier` — `8f9295cc`

_Note: this plan followed a strict RED→GREEN cycle per task rather than a single commit per task — 4 commits total, matching the plan's own acceptance criteria ("Two commits exist: test(61-11): RED then fix(61-11): GREEN")._

## Files Created/Modified

- `internal/controller/tournament_merge.go` — `createTournamentMergeMember` stamps `LabelTidepoolRole=sibling`; new `driveTournamentPlanSeamVerifyReachable` called from `ensureTournamentMerge`'s carryDone branch
- `internal/controller/task_controller.go` — `gateChecksTidepoolSibling` + `tournamentMergeMemberSiblingPromptGate` extracted from `gateChecks` (Rule-1 fix + gocyclo threshold)
- `internal/controller/git_writer_test.go` — RED-first spec calling the real `createTournamentMergeMember` constructor, proving `succeededTaskBranches` excludes its branch
- `internal/controller/failure_halt_test.go` — RED-first spec proving `setFailureHaltIfNeeded` never halts on the merge member's conservative-profile Failed terminal
- `internal/controller/tournament_merge_test.go` — extends the synthesis test to assert the label is present at creation
- `internal/controller/tournament_plan_verify_reachability_test.go` (new) — two envtest specs: the reachability proof (Defect B closed) and an enablement-gate-preserved negative proof

## Decisions Made

- **Defect A/WR-03 fix shape:** label-stamp at creation (the plan's recommended option), not widening `succeededTaskBranches`'s condition — keeps git_writer.go/failure_halt.go byte-unchanged, matching the acceptance criteria.
- **Defect B fix shape:** drive `Status.Phase` from the merge member's own reduce reconcile (TaskReconciler), never from a new PlanReconciler trigger — the standing seam consumes the SAME state an ordinary planner dispatch already produces, so the fix adds zero new verify-dispatch logic.
- **Scope discipline:** Defect B's fix is scoped to `winner.Spec.Rung=="plan"` only, matching the plan's explicit D-09 instruction (live proof is plan-seam; other rungs are future work, not silently expanded into this plan).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] gateChecks silently skipped the T-61-11 prompt-staging gate for the merge member after the label stamp**
- **Found during:** Task 1, verifying `TestEnsureTournamentMerge_PromptStagingGate_ZeroDispatchWhilePending` after landing the label-stamp fix
- **Issue:** Once `createTournamentMergeMember` stamps `LabelTidepoolRole=sibling`, the merge member now ALSO satisfies `gateChecks`' Phase-56 tidepool-sibling early-return branch (`task_controller.go:856`), which returns straight to `checkReadinessGates` — bypassing `tournamentMergePromptGate` (further down the function), the gate that holds the merge member's own dispatch until its prompt is confirmed staged on the PVC (T-61-11). This is a genuine regression the pre-existing test caught immediately.
- **Fix:** Extracted the sibling branch into `gateChecksTidepoolSibling` and added `tournamentMergeMemberSiblingPromptGate`, which re-routes through `tournamentMergePromptGate` FIRST, discriminated from a real round candidate by the absence of `LabelTidepoolGroup` (every real candidate always carries its round's group label — confirmed via the plan's own read_first interface notes; the merge member never does). A real candidate sibling's dispatch path is unaffected. Both extractions also resolved the `gocyclo(gateChecks)` threshold (30) the added branch pushed to 32/31 — a pure refactor otherwise, mirroring the file's existing `tournamentMergePromptGate`/`handleVerifyHaltedTerminal` extraction precedent.
- **Files modified:** `internal/controller/task_controller.go` (outside this plan's declared `files_modified` — documented here per deviation protocol)
- **Verification:** `TestEnsureTournamentMerge_PromptStagingGate_ZeroDispatchWhilePending` passes; full envtest suite re-run green (344/345, 1 pre-existing unrelated flake); `golangci-lint run ./internal/controller/...` 0 issues (confirms gocyclo resolved)
- **Committed in:** `98ce46bc` (Task 1 GREEN commit)

---

**Total deviations:** 1 auto-fixed (Rule 1 — bug caught by an existing regression test, root-fixed at the discovery site)
**Impact on plan:** Necessary for correctness — without it, the label reuse that closes Defect A/WR-03 would silently reopen T-61-11 (the merge member could dispatch to an unstaged prompt). No scope creep: fixed at the exact call site the label change affected, verified by the pre-existing test suite, not a new feature.

## Issues Encountered

- **Task budget-path side-effect confirmed benign:** the label stamp also routes the merge member through `tidepoolWaveCapCheck`/`ensureTidepoolGroupReservation` (both called from the sibling branch). Analysis (not a fix — no bug found): `ensureTidepoolGroupReservation` no-ops on the merge member's absent `LabelTidepoolGroup` (`groupID == "" → return false, nil` immediately), and the merge member's own "+1" budget slot was already reserved via the round's N·(1+K)+1 up-front reservation when regular siblings admitted — so no double-reservation, no dropped check. `tidepoolWaveCapCheck` now correctly counts the merge member's own in-flight dispatch against the project-wide aggregate concurrency cap (a positive side effect, not previously true).
- **RED-test design required calling the real constructor, not a hand-labeled fixture:** for git_writer_test.go's and failure_halt_test.go's RED specs to genuinely fail pre-fix and pass post-fix (given git_writer.go/failure_halt.go themselves never change), the fixtures had to be produced by `createTournamentMergeMember` directly rather than a hand-crafted Task literal with pre-set labels — otherwise the test's outcome would be identical before and after the fix (testing `succeededTaskBranches`'/`setFailureHaltIfNeeded`'s own unchanged logic in isolation, not the actual defect). Resolved by calling the real constructor in both RED specs.
- **envtest cache-sync pitfall (Defect B test):** `mgrClient`'s cache does not observe a status-only mutation written via the direct `k8sClient` just because the object already exists in cache by name — required a dedicated `waitForPlanPhaseCacheSync` helper (polling `mgrClient.Get` for the specific Phase value), mirroring the codebase's own documented `waitForJobTerminalCacheSync` caveat.
- **PlanReconciler's first Reconcile is consumed by finalizer-add:** a Plan created directly via `k8sClient` has no `planFinalizer` yet, so the FIRST `PlanReconciler.Reconcile` call returns immediately after Step 3 (AddFinalizer) without ever reaching the dispatcher seam — required `reconcileWithRetry(pr.Reconcile, ..., 3)` instead of a single call, matching `plan_verify_dispatch_test.go`'s own established idiom.

## Carried-Forward Notes

- **Phase/milestone/project-rung tournament winner-carry reachability is unconfirmed** — `driveTournamentPlanSeamVerifyReachable` is scoped to `winner.Spec.Rung=="plan"` only (this plan's declared scope, D-09). Whether `maybeRunLevelVerify` is already reachable for a phase/milestone/project-rung tournament winner-carry, or needs an analogous fix, was NOT investigated — carried forward per the plan's own instruction ("add a one-line carried-item note to the SUMMARY rather than expanding this plan's scope"). A future gap-closure plan should confirm this before claiming full-rung parity.
- **CR-04 (merge-member discriminator over-match)** remains open and out of scope — `isTournamentMergeMemberTask` still structurally matches every ordinary round candidate sibling too (documented in 61-VERIFICATION.md, assigned to a separate gap-closure plan). This plan's new `tournamentMergeMemberSiblingPromptGate` discriminator (keyed on `LabelTidepoolGroup` absence) is a narrower, additive fix scoped to the ONE new call site this plan introduced — it does not touch or resolve CR-04's own broader discriminator defect at `tournamentMergePromptGate`'s original call site.
- **61-16 (completing live re-lap)** — per 61-VERIFICATION.md's gap-closure plan, a final live billable re-lap is needed to independently observe assertion 5's second half (wave-integration succeeds + winner-carried artifact re-verified by the standing tier) now that both Defect A and Defect B are in the binary.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- Defect A, WR-03, and Defect B are closed in the binary with RED-first regressions; `succeededTaskBranches`/`setFailureHaltIfNeeded`/the plan-check enablement gate are byte-unchanged.
- Ready for 61-16's live re-lap to independently confirm both fixes hold under real billable dispatch (wave-integration no longer fails on the merge member's phantom branch; the winner-carried artifact is observed reaching the standing plan-check tier).
- CR-01/CR-02/CR-03/CR-04/WR-01/WR-02/WR-04 (the settlement-spine + merge-member-discriminator + polish gaps from 61-VERIFICATION.md) remain open, assigned to separate gap-closure plans per the verification report's recommended grouping.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-05*

## Self-Check: PASSED

All 6 declared files confirmed present on disk; all 4 task commits (`1bc34089`, `98ce46bc`, `734f86b2`, `8f9295cc`) confirmed present in git history.
