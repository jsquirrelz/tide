---
phase: 61-tournament-selection-cost-gated-opt-in
verified: 2026-08-06T20:27:23Z
status: passed
score: 12/12 must-haves verified
overrides_applied: 0
re_verification:
  previous_status: gaps_found
  previous_score: 9/12
  gaps_closed:
    - "truth 10 (BLOCKER) — the aggregate-cap wedge is cured at BOTH levels (61-17): gateChecksTidepoolSibling routes a group-less Task straight to checkReadinessGates, and tidepoolWaveCapCheck's groupN partition applies the terminal skip when groupID==\"\". Independently probed: the round-2 repro now returns held=false, AND a fresh over-correction probe confirms LIVE group-less members still consume capacity for real groups."
    - "truth 11a (WR-01 seat leak) — parkTidepoolFilterAwaitingSeamApproval now calls the shared releaseRoundVerifierSlots; TestGenerateFilterHardFail_TournamentStrategy_RequireApproval_ReleasesSeats asserts TotalReserved()==0 through the real checkTidepoolReduceReadiness entry point (61-18)."
    - "truth 11b (WR-02 crash-window re-bill) — the skip gate is TournamentPanelLandedUID ALONE; TaskStatus.PersistedPanelUsage persists all 8 pkgdispatch.Usage fields in the SAME optimistic-locked patch as the fold. RED at 7fa76832 genuinely fails pre-fix (seat Job re-Created); green post-fix (61-18)."
    - "WR-06 (metric re-emission) — routeTournamentZeroClear takes a firstDrive discriminator; the completion counter fires only on the reconcile that stamped the settlement marker (61-18)."
    - "truth 12a (merge durability) — terminal-phase check before the prompt gate, durable RoundPromptStagedUID + TidepoolWinnerCarriedUID markers consulted BEFORE the name-only Job Get, and a phase-guarded member delete (61-19)."
    - "truth 12b (transient-error fold) — podjob.ErrPanelSeatsUnreadable/ErrPanelSeatsIncomplete discriminate transport/lag from semantic failures; collectTournamentDecisions aborts with NOTHING persisted on the transport class, while duplicate-seat and unparseable envelopes keep their fail-closed BLOCKED identity (61-20)."
    - "truth 12c / WR-05 (one-shot drive) — driveTournamentPlanSeamVerifyReachable is a re-entrant, bounded tri-state drive gating finalizeTidepoolQuorumSucceeded, with ConditionTournamentPlanVerifyDrivePending as the durable clock and a loud Warning-Event give-up (61-20)."
    - "Round-3 review CR-01 — retryOrExhaustTournamentMerge's refusal is narrowed to members that may carry a dispatch; a never-dispatched member (phase \"\"/Pending AND RoundPromptStagedUID==\"\") is deletable, restoring the bounded-retry exhaustion terminal. Independently probed pre/post: pre-fix 12 laps stuck at iteration=0; post-fix the seam escalates in 3 laps (Plan VerifyHalted / exitReason=escalated)."
    - "Round-3 review CR-02 — the settled zero-clear re-entry re-drives terminal routing unless a durable terminal exists; RED at f6605b77 fails pre-fix on all three assertions (seam never AwaitingApproval, park missing, +1 reservation leaked) and passes post-fix, with the WR-06 once-only metric preserved."
    - "Round-3 review WR-01 — a prior False/Missed drive record is treated as terminal, so a re-entered drive never restarts the 2-minute clock, re-emits the Warning Events, or clobbers the durable miss."
    - "Round-3 review WR-02 — a non-NotFound member Get error propagates as a reconcile error instead of bypassing the refusal guard while still burning a seam loop iteration."
    - "Layer B ci-only gate on final HEAD — `make test-int` run against 09609b9e on a fresh tide-test kind cluster (images rebuilt from HEAD): MAKE_EXIT=0, zero `--- FAIL`/`FAIL` lines, Layer A 56/56 + Layer B 37/37 incl. the live FAN-05 tournament spec at both trigger legs."
  gaps_remaining: []
  regressions: []
gaps: []
deferred:
  - truth: "Filter path (handleTidepoolFilterCompletion) shares the CR-02 settled-re-entry routing-loss shape"
    addressed_in: "Out-of-phase follow-up (logged in deferred-items.md)"
    evidence: "Pre-existing since Phase 59, NOT introduced by Phase 61's diff; the round-3 review scoped its CR-02 prescription to the tournament path and the fixer honored that scope. Fix shape now proven and ports directly (commit 8af82808 / RED f6605b77)."
  - truth: "Layer-A envtest load-race at project_boundary_push_test.go:685 (debug13b Test 9)"
    addressed_in: "Out-of-phase follow-up (logged in deferred-items.md)"
    evidence: "Parallel-load-dependent flake in the pr10 family; Phase 61's diff touches no boundary-push logic. Did not trigger in this verifier's package run (345 specs green) nor in the final make test-int run (0 FAIL lines)."
  - truth: "Rogue project-level planner dispatch's boundary-push stage-envelopes quirk"
    addressed_in: "Out-of-phase follow-up (logged in deferred-items.md)"
    evidence: "Accidental chart-config side effect, orthogonal to the tournament product surface; confirmed not to affect round correctness in the 61-16 live lap."
---

# Phase 61: Tournament Selection (Cost-Gated Opt-In) Verification Report

**Phase Goal:** Bracket-style tournament selection is available as an explicit, cost-gated opt-in, never a default posture — the highest-multiplier fan-out shape, proven live before it ships.
**Verified:** 2026-08-06T20:27:23Z
**Status:** passed
**Re-verification:** Yes — round 3, after gap plans 61-17..61-20 (waves 13-16) plus the post-execution review-fix pass. This report REPLACES the 2026-08-06T16:07:20Z report.

## Goal Achievement

All twelve observable truths carried forward from the round-2 report are VERIFIED, all four round-3 code-review findings (2 Critical + 2 Warning) are closed in real code with genuine RED-first regressions, and all three phase gates — `make lint`, full Layer A, and the ci.yaml-only Layer B kind suite — are green on final HEAD `09609b9e`. The phase goal holds.

The round-2 BLOCKER — the aggregate-cap wedge that made the feature stop working after `AggregateCap` completed rounds — is cured at both the primary and defense-in-depth levels, and this verifier **independently reproduced the fix in both directions**: the round-2 repro (10 Succeeded group-less merge members + 1 fresh at the shipped default `AggregateCap=10`) now returns `held=false`, and a *fresh over-correction probe* confirms the cure did not relax the cap — 8 LIVE group-less merge members plus a 3-wide real group still hold at `AggregateCap=10`, while 5 Succeeded group-less members contribute zero at cap 11.

The two review Criticals were the highest-risk items (each reshaped a failure leg the gap round had just touched). Both were independently probed against pre-fix source:

- **CR-01** (never-dispatched merge member wedges the bounded retry): a verifier-authored scratch probe driving `ensureTournamentMerge` in a loop against a persistently failing prompt-writer sat at `iteration=0` for 12 laps on the pre-fix tree (the infinite 10s park loop the review predicted), and reaches the seam's exhaustion terminal in 3 laps on HEAD (`Plan.Status.Phase=VerifyHalted`, `LoopStatus.ExitReason=escalated`, reduce `Failed`). A second probe confirms CR-01's narrowing did **not** reopen the 61-19 hazard: a Succeeded merge member is still spared, with the seam loop budget untouched.
- **CR-02** (interrupted zero-clear router permanently loses terminal routing): the shipped RED (`f6605b77`) fails pre-fix on all three assertions — seam never reaches `AwaitingApproval`, the park marker never lands, and the reduce's `+1` reservation stays at 100 — and passes on HEAD, with the WR-06 once-only completion metric preserved across three reconciles.

**No new regression was found.** Each of the previous two rounds introduced exactly one; this round's four fixes were checked against each other's interactions (CR-01's narrowing vs 61-19's terminal guard; CR-02's re-drive vs WR-06's metric gate and vs `failTidepoolGroup`'s terminal stamp; WR-01's terminal-Missed short-circuit vs the drive's success path; WR-02's error return vs the delete/iteration ordering) and against the 61-17 rails change, and all hold.

The Layer B verification-coverage residual flagged in this report's first pass is now discharged with observed evidence (see Behavioral Spot-Checks and the Layer B Gate Evidence section).

## Verification Evidence

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | **SC1** — A tournament dispatch computes and reserves its full `N·(1+K)+1` budget up front before any bracket Job dispatches | ✓ VERIFIED | `reduceIsTournament` reservation math is byte-unchanged by round 3 (`git diff e0f5683a..HEAD -- internal/controller/tidepool_rails.go` is 19 lines, all the terminal-skip guard + its comment). Live-proven in 61-16 (atomic same-second sibling admission, zero `BudgetBlocked` across two full-shape reservation cycles per leg); re-exercised by the final Layer B tournament spec. |
| 2 | **SC2** — Tournament judging runs as a bracket (O(n)), never round-robin | ✓ VERIFIED | `dispatchTournamentPanel` untouched by round 3; one `tide-tourn-panel-<candidateUID>-s<N>` Job per candidate×seat, no pairwise construction. Live 61-16: exactly N·K Jobs per leg (6 and 4). Final Layer B run records "N*K panel, deterministic bracket rank". |
| 3 | **SC3** — Tournament is off by default and only activates via explicit opt-in config | ✓ VERIFIED | `charts/tide/values.yaml:476-493` — all four levels `enabled: false`, `panel: null`, re-read on final HEAD. `routeTournamentZeroClear` still never calls `triggerFilterRegeneration` (no silent filter degrade); the Layer B spec asserts "zero silent degrade" and that the D-12 mutual-exclusion park holds. |
| 4 | **SC4** — A live single-node kind run proves the shape stays within reserved budget and concurrency ceiling | ✓ VERIFIED | `61-16-billable-proof/RESULT.md` (27KB) present with `## Operator sign-off — APPROVED (2026-08-06)`; all five D-15 assertions both legs, $8.53 within the 2500¢ caps, teardown recorded. Round 3 was code-only by design (ROADMAP: "all code-level, no billable lap"); the final `make test-int` re-ran the zero/cheap-spend Layer B tournament spec green on a fresh cluster built from final HEAD. |
| 5 | Defect A — a plan-seam merge/graft Task is excluded from `succeededTaskBranches` | ✓ VERIFIED | `createTournamentMergeMember` stamps `LabelTidepoolRole=sibling` (tournament_merge.go:532); live lap had zero `not something we can merge`. The mis-wired third consumer of that label (the group rails) is now severed — truth 10. |
| 6 | WR-03 (r1) — the merge member's Failed terminal under a conservative FailureProfile is absorbed | ✓ VERIFIED | Same label reaches `setFailureHaltIfNeeded`'s sibling tolerance guard; `failure_halt` suite green in the full package run. |
| 7 | Defect B — a plan-rung tournament winner's host Plan reaches `dispatchPlanVerifier` through the STANDING tier | ✓ VERIFIED | `driveTournamentPlanSeamVerifyReachable` patches `""→Running` for plan-rung winners only, never downgrading; the standing seam is byte-unchanged and still AND-gated on `verificationEnabledForLevel` + ValidationState. `tournament_plan_verify_reachability_test.go` is **unmodified** across the round-3 range (`git log e0f5683a..HEAD --` returns 0 commits) and passes in the 345-spec envtest run — the 61-20 must-have. |
| 8 | CR-02 (r2) — a hard-failed tournament round escalates the seam instead of parking permanently | ✓ VERIFIED | `checkTidepoolReduceReadiness`'s gate is `(filter \|\| tournament) && Rung != ""` (tidepool.go:183); both policy legs now release seats (truth 11). |
| 9 | CR-04 / WR-04 (r1) — the merge discriminator is unique, the promptWriteFailed branch cannot wedge, the merge prompt names the real product channel | ✓ VERIFIED | `isTournamentMergeMemberTask` requires the `/merge/prompt.md` suffix. The "cannot wedge" half is now genuinely true end-to-end: the round-3 review found the 61-19 guard had made the exhaustion terminal unreachable on this exact route, and CR-01's fix restores it — **verifier-probed**: exhaustion reached in 3 laps on HEAD vs 12 laps of no progress pre-fix. |
| 10 | **A tournament round remains dispatchable across a project's lifetime — completing a round does not permanently consume aggregate fan-out capacity** | ✓ VERIFIED | Primary fix: `gateChecksTidepoolSibling` returns straight to `checkReadinessGates` when `task.Labels[owner.LabelTidepoolGroup] == ""` (task_controller.go:941-943). Defense in depth: `tidepoolWaveCapCheck`'s `groupN` branch applies the terminal skip when `groupID == ""` (tidepool_rails.go:272-274). Shipped regressions `TestTidepoolWaveCapCheck_GroupLessMergeMembers_TerminalNeverConsumeCapacity` + `TestGateChecksTidepoolSibling_MergeMember_SkipsGroupRails` green; **verifier over-correction probe** confirms the cap is not relaxed (8 live group-less + 3-wide real group still holds at cap 10). |
| 11 | **Cost-gate integrity holds on EVERY terminal path — seats released, panel never re-billed, one completion metric per round** | ✓ VERIFIED | (a) `parkTidepoolFilterAwaitingSeamApproval` (tidepool.go:1557-1571) calls `releaseRoundVerifierSlots`; `TestGenerateFilterHardFail_TournamentStrategy_RequireApproval_ReleasesSeats` asserts every `-filter-seat<i>` key AND `TotalReserved()` reach 0 through the real readiness entry point. (b) The skip gate is `panelLanded` ALONE (tournament.go:112-141); `PersistedPanelUsage` round-trips all 8 `pkgdispatch.Usage` fields in the same optimistic-locked patch as the fold (`usageToPersisted`/`usageFromPersisted`, nil-safe). (c) `routeTournamentZeroClear(..., firstDrive)` gates `emitTaskMetrics(countCompletion=true)`. |
| 12 | **The merge stage and the Defect-B drive are durable across their own wall-clock and against transient faults** | ✓ VERIFIED | (a) The prompt gate is skipped entirely for a terminal member (tournament_merge.go:162), `RoundPromptStagedUID`/`TidepoolWinnerCarriedUID` are consulted BEFORE the name-only Job Get (tidepool.go:865, :633) and stamped via the `RetryOnConflict` + re-Get + compare-and-skip + optimistic-lock idiom, and the delete is phase-guarded. (b) `collectTournamentDecisions` returns transport/lag errors to the caller with NOTHING persisted, while duplicate-seat and unparseable envelopes stay fail-closed BLOCKED (proven by both `backend_test.go` polarity tests). (c) The drive is a re-entrant bounded tri-state gating `finalizeTidepoolQuorumSucceeded`, with a durable clock condition and a loud give-up. |

**Score:** 12/12 truths verified.

### Round-3 Code-Review Findings (61-REVIEW.md)

| ID | Severity | Fix commits | Status | Verifier evidence |
|----|----------|-------------|--------|-------------------|
| CR-01 — never-dispatched merge member wedges the prompt-writer bounded retry | BLOCKER | `1639b153` RED / `2662600e` GREEN | ✓ CLOSED | Shipped RED fails pre-fix (`Iteration = 0, want 1`; member not deleted). Verifier arc probe: 12 laps stuck pre-fix, exhaustion in 3 laps on HEAD. Boundary preserved: `TestRetryOrExhaustTournamentMerge_StagedPromptPendingMember_StillRefused` + verifier Succeeded-member probe. |
| CR-02 — settled re-entry permanently loses zero-clear terminal routing | BLOCKER | `f6605b77` RED / `8af82808` GREEN | ✓ CLOSED | Shipped RED fails pre-fix on all three assertions (seam Phase `""`, no park condition, reservation still 100) and passes on HEAD; WR-06 once-only metric asserted across three reconciles. |
| WR-01 — plan-verify drive give-up is not durable | WARNING | `3515b38f` | ✓ CLOSED | `parkOrGiveUpTournamentPlanSeamVerifyDrive` short-circuits on a prior `False`/`ReasonTournamentPlanVerifyDriveMissed` record before any stamp; `TestDriveTournamentPlanSeamVerifyReachable_PriorMissedRecord_IsTerminal` green. |
| WR-02 — transient member-Get error bypasses the refusal guard and burns an iteration | WARNING | `2842b75b` | ✓ CLOSED | Non-NotFound Get errors return `fmt.Errorf("retryOrExhaustTournamentMerge: get merge member %q: %w", ...)` before the guard/patch; `TestRetryOrExhaustTournamentMerge_TransientMemberGetError_ReturnsError` green. |
| IN-01 — group-less `role=sibling` Tasks bypass every budget gate | INFO | (not addressed) | ℹ️ OPEN, ACCEPTED | Correct for the controller's merge member (its slot is the round's `+1` reservation); today no other producer emits a group-less sibling-role Task (`grep` for `LabelTidepoolRole` stampers: reporter materialize sets a group, tidepool.go:80 sets a group, systemloop uses its own role). See Anti-Patterns. |
| IN-02 — drive-pending park reuses the staging message | INFO | (not addressed) | ℹ️ OPEN, ACCEPTED | Operator-signal wording only; the `TournamentPlanVerifyDrivePending` condition on the same object disambiguates. |

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/controller/task_controller.go` | group-less early return in `gateChecksTidepoolSibling` | ✓ VERIFIED | :941-943, after the prompt gate, using the SAME `LabelTidepoolGroup == ""` discriminator the prompt gate uses. |
| `internal/controller/tidepool_rails.go` | terminal skip in the `groupN` partition when `groupID == ""` | ✓ VERIFIED | :272-274; the `groupID != ""` fixed-width count is untouched (diff is 19 lines total). |
| `internal/controller/tidepool.go` | shared `releaseRoundVerifierSlots` reached from BOTH exhaustion legs; both durable markers consulted+stamped | ✓ VERIFIED | :1063-1077 helper; called at :1029 (`failTidepoolGroup`) and :1570 (`parkTidepoolFilterAwaitingSeamApproval`); `RoundPromptStagedUID` at :865/:930, `TidepoolWinnerCarriedUID` at :633/:706. |
| `internal/controller/tournament.go` | `panelLanded`-alone skip reconstructing decisions AND usage; `firstDrive`-gated metric; settled re-entry re-drive | ✓ VERIFIED | :112-141 skip, :183-234 zero-clear settlement/re-entry, :404-409 `firstDrive` gate, :688-717 usage converters, :548-556 error-class discrimination. |
| `internal/controller/tournament_merge.go` | terminal-phase check before the prompt gate; re-entrant bounded drive; CR-01/WR-02-corrected retry | ✓ VERIFIED | :162 terminal guard, :266-433 drive + park/give-up, :674-760 retry with the narrowed refusal and the propagated Get error. |
| `internal/dispatch/podjob/backend.go` | exported transport/config sentinel | ✓ VERIFIED | `ErrPanelSeatsUnreadable` at :355, wrapped at :421 and :428 (double-`%w` preserves both chains); `ErrPanelSeatsIncomplete` unchanged at :362. |
| `api/v1alpha3/task_types.go` + `zz_generated.deepcopy.go` | `TournamentPanelUsage`, `PersistedPanelUsage`, `RoundPromptStagedUID`, `TidepoolWinnerCarriedUID`; dead `Index` removed | ✓ VERIFIED | Struct + deepcopy present; `TournamentPanelDecision` no longer carries `Index`. (Doc-comment drift — see Anti-Patterns.) |
| `charts/tide-crds/templates/task-crd.yaml` + `config/crd/bases/…_tasks.yaml` | regenerated schema in BOTH trees, no drift | ✓ VERIFIED | `persistedPanelUsage`, `roundPromptStagedUID`, `tidepoolWinnerCarriedUID` present in both; the `persistedPanelDecisions`→`persistedPanelUsage` block diffs byte-identical; whole-file diff is 59 lines, all helm templating/line-wrap. Also re-proven live: the final Layer B run installed the chart on a fresh cluster and the tournament spec drove real CRs through it. |
| `api/v1alpha3/shared_types.go` | drive condition/reason vocabulary | ✓ VERIFIED | `ConditionTournamentPlanVerifyDrivePending` :559, `…Waiting` :565, `…Missed` :573. |
| `test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml` | TIMING NOTE updated — workaround no longer load-bearing | ✓ VERIFIED | :132-154 now states A2/B2 are an OPTIMIZATION, not a correctness requirement, and documents the re-entrant/bounded product behavior. |
| `.planning/…/61-REVIEW.md`, `deferred-items.md` | round-3 review + out-of-scope registry committed | ✓ VERIFIED | Review committed at `1f382856`; deferred-items carries the filter-path CR-02 twin, the envtest load-race, and the rogue-planner quirk. |

### Key Link Verification

| From | To | Via | Status | Details |
|------|-----|-----|--------|---------|
| `createTournamentMergeMember` `role=sibling` stamp | `tidepoolWaveCapCheck` | **link severed** by the group-less early return | ✓ WIRED (severed as intended) | The round-2 MIS-WIRED link is gone; `TestGateChecksTidepoolSibling_MergeMember_SkipsGroupRails` proves the condition is never stamped. |
| `escalateFilterSeamExhausted` requireApproval branch | the round's `-filter-seat<i>` keys | `siblings` threaded into `parkTidepoolFilterAwaitingSeamApproval` → `releaseRoundVerifierSlots` | ✓ WIRED | `TotalReserved()==0` asserted end-to-end. |
| `TaskStatus.TournamentPanelLandedUID` | settlement (`RollUpUsage` + seat release) | `panelLanded` alone reconstructs decisions AND usage; `alreadySettled` alone gates settlement | ✓ WIRED | Crash-window RED discriminates; markers are deliberately independent. |
| `dispatchTournamentReduce` zero-clear re-entry | `routeTournamentZeroClear` | durable-terminal check (`Failed`/`Succeeded`/`WaveOrLevelPaused`) then re-drive with `firstDrive=false` | ✓ WIRED | Three-call test: re-drive completes routing, third call bare-halts, metric counted once. |
| `ensureRoundPromptWritten` | `TaskStatus.RoundPromptStagedUID` | consult before the name-only Job Get; stamp on Succeeded | ✓ WIRED | Shared chokepoint — cures the merge member AND the generate-and-filter round seed with zero caller changes. |
| `ensureRungWinnerCarried` | `reduce.Status.TidepoolWinnerCarriedUID` | consult before the reporter Job Get; keyed on the WINNER's UID (not a bare bool) | ✓ WIRED | `TestEnsureRungWinnerCarried_TTLGCdCarrier_DoesNotReopenGate` green; a genuinely different winner still carries. |
| `readVerifierPanelEnvelopes` transport error | reconcile error return (ordinary backoff) | `errors.Is` against the podjob sentinels in `collectTournamentDecisions` | ✓ WIRED | Both polarity directions tested (transport→retry, integrity→BLOCKED). |
| `driveTournamentPlanSeamVerifyReachable` | `finalizeTidepoolQuorumSucceeded` | tri-state: `pending` parks the reduce, `done`/`gaveUp` proceed | ✓ WIRED | Pre-existing envtest reachability spec passes UNMODIFIED (the 61-20 must-have). |
| final-HEAD chart + binaries | the live Layer B tournament round | `test-int-kind-prep` rebuilds images from HEAD, helm-installs onto a fresh `tide-test` cluster | ✓ WIRED | Log line 674 `Creating cluster "tide-test"`; spec at line 5888 drives both trigger legs to winner-only materialization + salvage + prune. |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `dispatchTournamentReduce` | `decisions` | live: `collectTournamentDecisions` ← real seat envelopes; matched-marker: `reconstructTournamentDecisions` ← `PersistedPanelDecisions` | Yes — counts round-trip exactly (`BlockerCount`/`FindingCount` reproduce `filterCandidateScore`/`blockerCount`); an empty persisted set is a loud fail-closed error, never a silent re-dispatch | ✓ FLOWING |
| `dispatchTournamentReduce` | `usage` | live: `sumPanelUsage(allSeats)`; matched-marker: `usageFromPersisted(PersistedPanelUsage)` | Yes — all 8 `pkgdispatch.Usage` fields persisted and restored; nil-safe degrade to the pre-61-18 zero for legacy attempts | ✓ FLOWING |
| `tidepoolWaveCapCheck` | `groupN` | project-scoped sibling-role Task list | Yes — terminal group-less members contribute 0; LIVE group-less members and every real group member still count (verifier-probed both directions) | ✓ FLOWING (round-2 HOLLOW status cleared) |
| reduce `Status.Conditions` | `ConditionTournamentPlanVerifyDrivePending` | `parkOrGiveUpTournamentPlanSeamVerifyDrive` | Yes — `meta.SetStatusCondition` preserves the original `LastTransitionTime` across re-stamps, so the budget clock is genuine | ✓ FLOWING (stale-on-success caveat → Anti-Patterns) |
| host Plan `Status.Phase` | verify trigger state | merge `carryDone` → drive → standing Running→Verifying seam | Yes — live `""→Running→Verifying` with a real REPAIRABLE verdict (61-16); now re-entrant so a late-landing validation is no longer lost | ✓ FLOWING |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Whole tree compiles | `go build ./...` | exit 0, no output | ✓ PASS |
| ci.yaml-only lint gate (the carried STATE.md lesson) | `make lint` | `0 issues.` (incl. the DAG-05/SUB-01 import guards and `cmd/tide-lint`) | ✓ PASS |
| Full Layer A controller tier (envtest + unit) | `KUBEBUILDER_ASSETS=… go test -short -timeout 900s ./internal/controller/...` | `ok … 80.821s` (345 specs; no boundary-push flake this run) | ✓ PASS |
| Supporting packages | `go test ./internal/dispatch/podjob/ ./internal/budget/ ./pkg/dispatch/ ./internal/subagent/common/` | all `ok` | ✓ PASS |
| Round-3 + review regressions, targeted | `go test ./internal/controller/ -run 'TestTidepoolWaveCap\|TestGateChecksTidepoolSibling\|TestRetryOrExhaustTournamentMerge\|TestDispatchTournamentReduce\|TestEnsureTournamentMerge\|TestDriveTournamentPlanSeam\|TestCollectTournamentDecisions\|TestEnsureRoundPromptWritten\|TestEnsureRungWinnerCarried\|TestGenerateFilterHardFail' -v` | all PASS (incl. every new round-3 and review-fix regression) | ✓ PASS |
| **CR-01 RED discriminates** | worktree @ `1639b153`, run the two new merge-retry tests | `FAIL` — `Iteration = 0, want 1`; member not deleted | ✓ PASS (genuine RED) |
| **CR-02 RED discriminates** | worktree @ `f6605b77`, run the interrupted-router test | `FAIL` — seam Phase `""`, no park condition, reservation still 100 | ✓ PASS (genuine RED) |
| **61-18 WR-02 RED discriminates** | worktree @ `7fa76832`, run the crash-window test | `FAIL` — seat Job re-Created after the crash-window reconcile | ✓ PASS (genuine RED) |
| **Verifier probe: CR-01 exhaustion arc** | scratch test looping `ensureTournamentMerge` against a persistently failing prompt-writer | HEAD: terminal in 3 laps (`planPhase=VerifyHalted`, `exitReason=escalated`). Pre-fix (`1639b153`): 12 laps, `iteration=0` throughout | ✓ PASS (defect closed, probe discriminates) |
| **Verifier probe: CR-01 did not reopen the 61-19 hazard** | scratch test — Succeeded merge member through `retryOrExhaustTournamentMerge` | member spared, `Iteration = 0` | ✓ PASS |
| **Verifier probe: cap not over-relaxed** | scratch test — 8 LIVE + 5 Succeeded group-less members + a 3-wide real group | holds at `AggregateCap=10`, clears at 11 | ✓ PASS |
| CRD schema sync across both trees | `diff` of the persisted-panel blocks + whole-file diff | blocks byte-identical; whole-file diff is 59 lines, all helm templating/wrapping | ✓ PASS |
| Debt-marker gate (`TBD`/`FIXME`/`XXX`) on every phase-modified file | `grep -nE "TBD\|FIXME\|XXX"` ×8 files | zero matches | ✓ PASS |
| **Layer B ci.yaml-only gate on final HEAD `09609b9e`** | `make test-int` (fresh `tide-test` kind cluster, images rebuilt from HEAD by `test-int-kind-prep`) | `MAKE_EXIT=0`; `grep -cE '^--- FAIL\|^FAIL\s'` → **0**; Layer A `56 Passed \| 0 Failed` + `ok test/integration/envtest 64.336s` + `ok internal/controller 59.564s`; Layer B `Ran 37 of 37 Specs in 2154.734s — 37 Passed \| 0 Failed \| 0 Pending \| 0 Skipped` + `ok test/integration/kind 2219.041s` | ✓ PASS |
| Working tree clean after verification | `git status --porcelain` | only pre-existing untracked items (`minttoken` Jul 28, `test/integration/kind/project.yaml` Aug 2, `.prompts/`, `.worktrees/`) — all scratch tests and worktrees removed; `kind get clusters` → none | ✓ PASS |

### Layer B Gate Evidence (final HEAD)

Run by the coordinator against `09609b9e`; full log preserved at `/private/tmp/claude-501/-Users-justinsearles-Projects-tide/de046e20-688b-4cfc-95d5-e74800151323/scratchpad/61-round3-test-int.log` (1.07 MB). **Independently re-read by this verifier**, per the house discipline that a Ginkgo `SUCCESS!` line alone is not sufficient (the kind package bundles plain go-tests alongside the Ginkgo specs):

| Check | Log evidence | Result |
|-------|--------------|--------|
| Exit status | line 6180 `MAKE_EXIT=0` | ✓ |
| No hidden go-test failures | `grep -cE '^--- FAIL\|^FAIL\s'` over the full log → `0` | ✓ |
| Fresh cluster from final HEAD | line 674 `Creating cluster "tide-test" ...`; line 687 `Set kubectl context to "kind-tide-test"` | ✓ |
| Layer A Ginkgo | lines 5427-5428 `Ran 56 of 56 Specs in 63.203 seconds` / `SUCCESS! -- 56 Passed \| 0 Failed \| 0 Pending \| 0 Skipped` | ✓ |
| Layer A packages | line 5431 `ok test/integration/envtest 64.336s`; line 5433 `ok internal/controller 59.564s` | ✓ |
| Layer B Ginkgo | lines 6149-6150 `Ran 37 of 37 Specs in 2154.734 seconds` / `SUCCESS! -- 37 Passed \| 0 Failed \| 0 Pending \| 0 Skipped`; line 6151 `--- PASS: TestIntegrationKind (2154.74s)` | ✓ |
| **The FAN-05 tournament spec itself ran and passed** | line 5888 `Tournament-selection round — zero/cheap-spend bracket + graft-merge mechanics at the plan seam (FAN-05) … at both trigger legs, and parks (never degrades) the rails/D-12 legs`; line 5923 records N·K panel, deterministic bracket rank, real graft-merge dispatch, winner-only materialization via winner-carry, salvage staged, prune attempted, **rails over-maxShape park and D-12 mutual-exclusion park both hold (zero siblings, zero OOM, zero silent degrade)** | ✓ |
| Plain go-test contract tests (the trap this project's release history records) | line 6177 `--- PASS: TestHelmDeploymentTemplateMarkerDerefIsNilSafe`; lines 6153-6170 all helm-template verifier/vendor/posture contract tests PASS; line 6179 `ok test/integration/kind 2219.041s` | ✓ |
| Teardown | `kind get clusters` → `No kind clusters found` | ✓ |

The `debug13b` Layer-A load-race logged in `deferred-items.md` did **not** trigger in this run (0 FAIL lines).

### Probe Execution

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| — | `find scripts -path '*/tests/probe-*.sh'` | no matches | SKIPPED — this repo has no shell probes. The phase's "probe" references (61-09/61-10) are Go probe tests in `internal/credproxy` and `internal/dispatch/podjob`; the podjob package ran green above and both ran again inside the final `make test-int`. |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| FAN-05 | 61-01 … 61-20 (all 20 plans declare `requirements: [FAN-05]`) | Tournament selection is available as an explicit cost-gated opt-in — bracket (O(n)) not round-robin, budget precomputed from the `N·(1+K)+1` shape and reserved up front, never a default posture | ✓ SATISFIED | **Bracket/O(n)** ✓ (truth 2). **`N·(1+K)+1` reserved up front** ✓ (truth 1, math untouched by round 3). **Never a default posture** ✓ (truth 3 — all four levels `enabled: false`; the final Layer B run asserts "zero silent degrade" and the D-12 park). **Available** ✓ — the round-2 blocker is cured and verifier-reproduced in both directions (truth 10); the bounded-retry exhaustion terminal is reachable again (CR-01). **Cost-gated** ✓ on every terminal path — both exhaustion policy legs release the N·K seat keys, the crash window can no longer re-bill the panel, and the completion metric fires once (truth 11). **Proven live** ✓ (truth 4, operator-approved 61-16 billable lap + the final zero/cheap-spend Layer B re-run on final HEAD). |

**Orphan check:** `grep "FAN-05" .planning/REQUIREMENTS.md` → one requirement line + one traceability row (`FAN-05 | Phase 61 | Pending`). `gsd-sdk query roadmap.get-phase 61` lists FAN-05 as the phase's sole requirement. No orphaned requirements. FAN-05's traceability row is still `Pending` and should flip on phase close.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| `internal/controller/tournament_merge.go` | 366-433 | `ConditionTournamentPlanVerifyDrivePending=True` is never cleared when a later drive succeeds — a Succeeded reduce can carry a stale "waiting for host Plan validation" condition forever | ℹ️ Info | Operator-signal only. Unreachable as a functional hazard: once `hostPlan.Status.Phase != ""` the drive returns `done` before `parkOrGiveUp` is ever consulted, so the stale `True` can never trigger a spurious give-up. Same family as review IN-02. |
| `internal/controller/tournament.go` | 183-234 | A crash between `stampTidepoolWinnerSettledUID` and the router's `emitTaskMetrics` permanently loses the round's completion metric (`firstDrive=false` on every re-entry) | ℹ️ Info | Accounting-only, narrow window. The alternative (metric-first) would risk the double-count WR-06 exists to prevent. Budget roll-up sits in the same marker-first window and is the pre-existing 61-12 CR-01 posture (fail-safe toward under-reporting, never double-billing). |
| `api/v1alpha3/task_types.go` | 534 | `TournamentPanelDecision`'s doc comment still names the removed `Index` field | ℹ️ Info | Doc drift from 61-18's field removal; the struct itself is correct and both CRD trees are in sync. |
| `internal/controller/task_controller.go` | 941-943 | Review IN-01: the group-less early return also skips the sibling branch's budget path for ANY group-less `role=sibling` Task, not just the controller's merge member | ℹ️ Info | Correct for the merge member (its slot IS the round's `+1` reservation, and re-checking would double-count). No other producer emits a group-less sibling-role Task today (verified by grepping all four `LabelTidepoolRole` stampers). A future/hand-authored one would dispatch ungated — the review's suggested `isTournamentMergeMemberTask(task)` assertion remains a cheap hardening. |
| `internal/controller/tournament.go` | 132-139 | A hand-authored `reduce.minSuccess: 0` could reach `dispatchTournamentReduce` with an all-Failed candidate set, stamping `TournamentPanelLandedUID` with an EMPTY `PersistedPanelDecisions`; every later re-entry then hits the fail-closed integrity error | ℹ️ Info | Unreachable via controller-created rounds — every constructor uses `MinSuccess: 1` (`hosting_chain.go:352,555`, `tidepool.go:1358`), and `computeTidepoolReadiness` routes a 0-success round to `exhaustFilterHardFail` before the tournament reduce. Failure mode is a loud erroring reconcile with backoff, not a silent wedge. |
| `internal/controller/tournament_merge_test.go` | (61-20 RED `013b4d31`) | The 61-20 RED commit's tests fail at COMPILE time against pre-fix source (`undefined: tournamentPlanSeamVerifyDriveBudget`) rather than on assertions | ℹ️ Info | Weaker RED shape than the other three sampled (61-17/61-18/review CR-01/CR-02 all produce genuine assertion-level REDs). The test still could not pass pre-implementation, so RED-first ordering is preserved; noted for discipline, not correctness. |

No 🛑 Blocker or ⚠️ Warning anti-patterns. Zero `TBD`/`FIXME`/`XXX` markers across every file this phase modified.

### Human Verification Required

None outstanding.

The one item this report raised on its first pass — re-running the ci.yaml-only Layer B kind gate against final HEAD — was discharged with observed evidence and independently re-read from the preserved log (see Layer B Gate Evidence). The phase's own blocking human gate (61-16's live billable proof) was operator-APPROVED on 2026-08-06 and is recorded in `61-16-billable-proof/RESULT.md`.

### Gaps Summary

None. All twelve observable truths are verified, all four round-3 review findings (2 Critical + 2 Warning) are closed in real code with RED-first regressions this verifier independently confirmed discriminate against pre-fix source, no new regression was introduced — the interactions between this round's own fixes (CR-01 × 61-19's terminal guard, CR-02 × WR-06's metric gate, WR-01 × the drive's success path, WR-02 × the delete/iteration ordering, and all of them × 61-17's rails change) were each checked and hold — and all three phase gates are green on final HEAD `09609b9e` (`make lint` 0 issues; Layer A 56/56 + 345 controller specs; Layer B 37/37 with `MAKE_EXIT=0` and zero `FAIL` lines).

Three items remain informational and out of phase scope, already logged in `deferred-items.md`: the filter path's pre-existing CR-02 twin (Phase 59 surface — the fix shape is now proven and ports directly), the `debug13b` Layer-A load-race (did not trigger in the final full run), and the rogue project-level planner's boundary-push quirk. Six Info-level observations are recorded above; none affect goal achievement.

The phase goal — "bracket-style tournament selection is available as an explicit, cost-gated opt-in, never a default posture, proven live before it ships" — holds. `available` is now genuinely durable across a project's lifetime; `cost-gated` holds on every terminal path; `never a default posture` is chart-enforced at all four levels and re-asserted live; and `proven live` rests on both the operator-approved 61-16 billable lap and the final zero/cheap-spend Layer B re-run on final HEAD. Phase 61 is ready to close; flip FAN-05's `Pending` row in `.planning/REQUIREMENTS.md` on close.

---

_Verified: 2026-08-06T20:27:23Z_
_Verifier: Claude (gsd-verifier)_
