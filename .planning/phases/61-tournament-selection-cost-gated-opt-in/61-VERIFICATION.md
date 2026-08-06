---
phase: 61-tournament-selection-cost-gated-opt-in
verified: 2026-08-06T16:07:20Z
status: gaps_found
score: 9/12 must-haves verified
overrides_applied: 0
re_verification:
  previous_status: gaps_found
  previous_score: 3/5
  gaps_closed:
    - "SC4 live proof tail — D-15 assertion 5's second half (standing-tier re-verify) OBSERVED LIVE both legs, operator-approved (61-16)"
    - "Defect A — merge member stamped LabelTidepoolRole=sibling; zero `not something we can merge` in the live lap"
    - "Defect B — driveTournamentPlanSeamVerifyReachable drives the host Plan into the standing verify tier; live REPAIRABLE verdict rendered"
    - "CR-01 — settlement (RollUpUsage + releaseTournamentVerifierReservations) marker-gated on winner + zero-clear paths; live CostSpentCents 396c/457c"
    - "CR-02 — hard-failed tournament round escalates the seam (tidepool.go:183 gate generalized to filter||tournament)"
    - "CR-03 — TournamentPanelLandedUID + bounded PersistedPanelDecisions; CRD schemas in sync both trees"
    - "CR-04 — isTournamentMergeMemberTask requires /merge/prompt.md suffix; promptWriteFailed parks with bounded requeue + condition + Event"
    - "WR-01 (r1) — routeTournamentZeroClear never fires triggerFilterRegeneration"
    - "WR-02 (r1) — degenerate panel seat resolves resolveVerifierVendor/resolveVerifierModel"
    - "WR-03 (r1) — merge member absorbed by setFailureHaltIfNeeded's sibling tolerance guard"
    - "WR-04 (r1) — system_merge.tmpl + mergePromptRenderData name each candidate's envelopes/<uid>/children/ channel (confirmed in the live merge prompts)"
    - "Deferred lint debt — `make lint` now exits 0 (0 issues); the gocyclo + rangeint findings are cleared"
  gaps_remaining: []
  regressions:
    - "NEW: terminal tournament merge members permanently consume aggregate wave capacity — introduced by the 61-11 Defect-A label stamp; reproduced by the verifier under `go test`"
gaps:
  - truth: "A tournament round remains dispatchable across a project's lifetime — completing a round does not permanently consume the project's aggregate fan-out capacity"
    status: failed
    reason: "Round-2 review CR-01, independently REPRODUCED by this verifier under `go test` (not code-reading alone). The 61-11 Defect-A fix stamps every merge member `LabelTidepoolRole=sibling` with NO `LabelTidepoolGroup`. That routes it through `gateChecksTidepoolSibling` → `tidepoolWaveCapCheck`, whose partition puts every listed sibling-role Task with `Labels[LabelTidepoolGroup] == groupID` into `groupN` — and for a merge member `groupID` is `\"\"`, matching every OTHER group-less merge member in the same project, INCLUDING terminal ones (the `groupN` branch `continue`s BEFORE the Succeeded/Failed skip, which lives only on the `otherNonTerminal` branch, tidepool_rails.go:255-262). Succeeded merge members are never deleted (only Failed ones, retryOrExhaustTournamentMerge:541-546), so each completed round leaves a permanently-counted phantom group member. REPRODUCTION: a fake-client fixture with 10 Succeeded group-less merge members + 1 fresh one under the DEFAULT `AggregateCap=10` returned `held=true, requeueAfter=30s` with `TidepoolWaveCapHeld/TidepoolWaveCapExceeded: \"tidepool group of 11 sibling(s) would push the project's in-flight fanned-sibling count to 11, exceeding the resolved aggregate cap 10; holding the WHOLE group until capacity frees\"`. The 11th round's merge stage then parks forever and the reduce never finalizes. Raising AggregateCap is a treadmill — every completed round consumes another unit permanently. The headline TIDE-on-TIDE use case (plan-level tournaments across a 10+-plan milestone in one Project) hits this in a single run. Pre-61-11 the merge member carried no role label and never entered this gate — this is a regression introduced by this phase's own round-2 gap closure, invisible in the 2-round live lap."
    artifacts:
      - path: "internal/controller/tidepool_rails.go:251-262"
        issue: "tidepoolWaveCapCheck's groupN branch has no terminal-phase skip; when groupID==\"\" it counts every terminal group-less merge member in the project as live capacity."
      - path: "internal/controller/tournament_merge.go:383"
        issue: "createTournamentMergeMember stamps LabelTidepoolRole=sibling with no group label. Its own doc comment claims the merge member's dispatch-gate branch 'degrades to a harmless no-op group reservation' — true for ensureTidepoolGroupReservation (which has a groupID==\"\" early return, tidepool_rails.go:349-352) but NOT for tidepoolWaveCapCheck, which has no such guard."
      - path: "internal/controller/task_controller.go:919-935"
        issue: "gateChecksTidepoolSibling calls tidepoolWaveCapCheck unconditionally after the prompt gate — no group-less/merge-member exclusion."
    missing:
      - "Exclude the group-less merge member from the group rails entirely: in gateChecksTidepoolSibling, when task.Labels[owner.LabelTidepoolGroup] == \"\" (the SAME discriminator tournamentMergeMemberSiblingPromptGate already uses), skip tidepoolWaveCapCheck/ensureTidepoolGroupReservation and go straight to checkReadinessGates — the merge member is a single convergence-stage Task whose budget slot is already the round's up-front '+1' reservation."
      - "Defense in depth: make tidepoolWaveCapCheck's groupN branch apply the same Succeeded/Failed terminal skip the otherNonTerminal branch has (at minimum when groupID == \"\")."
      - "RED-first regression: >=2 Succeeded group-less merge members + one fresh member against a small AggregateCap must NOT hold. (The existing tidepool_rails_test.go wave-cap table covers only real grouped siblings — no case exercises a group-less member.)"
  - truth: "Cost-gate integrity holds on EVERY terminal path — the N*K seat reservations are released and the panel is never re-billed"
    status: partial
    reason: "The primary settlement path is genuinely fixed and live-proven (CostSpentCents 396c/457c; markers stamped). Two residual legs remain, both code-confirmed. (a) WR-01: a hard-failed round (0/N — panel never dispatched, so settlement never runs) whose seam policy is `onExhaustion=requireApproval` routes exhaustFilterHardFail → escalateFilterSeamExhausted:1416-1418 → parkTidepoolFilterAwaitingSeamApproval, which calls only `r.Deps.Reservations.Release(string(task.UID))` (tidepool.go:1454) — the bare reduce slot. failTidepoolGroup (the only tournament seat-release site on that path) is never reached, so the round's N*K `<uid>-filter-seat<i>` reservations stay held for the manager's lifetime. This is the exact leak class the round-1 CR-01 was blocked on, surviving on one policy leg; the 61-12 regression test covers only the default `escalate` leg. (b) WR-02: the CR-03 skip requires BOTH markers (`panelLanded && alreadySettled`, tournament.go:106-125). A manager crash between persistTournamentPanelDecisions and stampTidepoolWinnerSettledUID, with >600s downtime, lets K8s TTL-GC the terminal seat Jobs; on restart the fall-through re-Creates all N*K billable verifier Jobs — the re-bill CR-03 exists to prevent. Secondary: on that fall-through the fresh fold is ranked and settled but persistTournamentPanelDecisions no-ops (marker matches), so a differing fresh verdict diverges from what every later matched-marker reconcile reconstructs (provenance drift)."
    artifacts:
      - path: "internal/controller/tidepool.go:1441-1456"
        issue: "parkTidepoolFilterAwaitingSeamApproval releases only the bare reduce UID slot; no strategy-switched seat release."
      - path: "internal/controller/tournament.go:106-159"
        issue: "Two-marker skip gate leaves a crash-window in which the panel is re-dispatched and re-billed."
    missing:
      - "Release the round's verifier slots on the requireApproval leg (thread siblings into parkTidepoolFilterAwaitingSeamApproval, or release inside escalateFilterSeamExhausted before the policy branch), strategy-switched exactly like failTidepoolGroup's block. Extend the hard-fail test table with a requireApproval case asserting seat keys reach 0."
      - "Persist the summed panel Usage (one int + fallback-model string — bounded) alongside PersistedPanelDecisions in the SAME patch, then gate the skip on `panelLanded` alone: `panelLanded && !alreadySettled` reconstructs decisions AND usage from status and runs only the settlement block."
  - truth: "The merge/graft stage is durable across its own wall-clock — no reporter-Job TTL window can duplicate a billable merge lap or destroy a Succeeded merge member"
    status: failed
    reason: "WR-03, code-confirmed. `ensureTournamentMerge` re-runs `ensureRoundPromptWritten` on EVERY reduce reconcile at tournament_merge.go:147-156 — BEFORE the `switch mergeMember.Status.Phase` at :158 — and `ensureRungWinnerCarried` is likewise re-consulted on every reconcile of the Succeeded branch. Both are name-only Job lookups against reporter Jobs carrying `TTLSecondsAfterFinished: 300` (reporter_jobspec.go:539). The merge/salvage stage routinely exceeds 300s (real merge planner Job to its wall-clock cap, then salvage push, then prune push, each on 10s requeues). Once the prompt-writer TTL-GCs: benign case re-Creates the writer and re-parks promptWritePending mid-salvage (recurring every TTL window); hazardous case — the re-created writer FAILS transiently → promptWriteFailed → `retryOrExhaustTournamentMerge`, which deletes the merge member WITHOUT checking its phase (tournament_merge.go:541-546 does a plain Get+Delete on failedMergeName) — killing a Running member's in-flight billable Job via owner-ref cascade, or deleting a Succeeded member whose children were already materialized, then re-dispatching a second billable merge and a second winner-carry. The analogous carry-reporter re-open can turn a re-created carrier's failure into carryFailedEmpty → failTidepoolWinnerCarriedNothing, failing a round that already carried. This is the exact 'name-only spawn gate re-opens after TTL-GC' class the codebase documents on TaskTraceReporterSpawnedUID and that 61-13 just cured for the panel — the merge stage's two reporter gates shipped without it."
    artifacts:
      - path: "internal/controller/tournament_merge.go:147-158"
        issue: "Prompt gate runs before the terminal-phase switch on every reconcile."
      - path: "internal/controller/tournament_merge.go:536-546"
        issue: "retryOrExhaustTournamentMerge deletes the merge member unconditionally, with no phase check."
    missing:
      - "Check mergeMember.Status.Phase BEFORE the prompt gate in ensureTournamentMerge — a Succeeded/Failed member no longer needs its prompt staged."
      - "Add a durable 'prompt written for member UID' marker (mirror TournamentPanelLandedUID's shape) so a TTL'd writer Job never re-opens the gate; same for the carry reporter."
      - "In retryOrExhaustTournamentMerge, refuse to delete a merge member whose phase is not Failed."
  - truth: "A transient infrastructure error never durably converts a paid, APPROVED candidate into a BLOCKED one"
    status: failed
    reason: "WR-04, code-confirmed. `collectTournamentDecisions` (tournament.go:476-483) folds ANY `readVerifierPanelEnvelopes` error — including transient K8s API/transport errors from ReadVerifierPanelOut's pod-status reads — into a fail-closed BLOCKED decision for that candidate. Pre-61-13 that was self-healing (the next reconcile re-collected). Post-61-13 the very same reconcile persists the fold via persistTournamentPanelDecisions (tournament.go:156-158) and every subsequent reconcile reconstructs from it — so a hiccup at the one collect moment permanently blocks a candidate that has a real APPROVED verdict sitting in its seat envelopes, and if it hits all candidates, a fully-paid round durably zero-clears and escalates the seam. Fail-closed is correct for genuinely unparseable envelopes; making transient transport errors durable is not."
    artifacts:
      - path: "internal/controller/tournament.go:476-483"
        issue: "Error-class-blind fail-closed fold, now made permanent by the CR-03 marker."
    missing:
      - "Distinguish error classes in the collect loop: return the error to the caller (ordinary backoff retry) on a transport/API error, reserving the persisted BLOCKED fold for zero-seat / unparseable-envelope outcomes. ReadVerifierPanelOut already separates 'could not list pods' from per-seat parse failures."
  - truth: "The Defect-B plan-verify reachability drive is durable — a plan-seam tournament round always reaches the standing plan-check tier when the level is enabled"
    status: partial
    reason: "WR-05. `driveTournamentPlanSeamVerifyReachable` (tournament_merge.go:266-290) runs EXACTLY ONCE, at tournament_merge.go:211, on the reconcile where the salvage stage first returns proceed=true, immediately before finalizeTidepoolQuorumSucceeded stamps the reduce terminal. If the host Plan's ValidationState is not yet Validated/FileTouchMismatch at that one moment, the drive early-returns at :277 with only a V(0) Info log — no Event, no condition — the reduce finalizes, and the round permanently loses its plan-check tier. This is not theoretical: the 61-16 live lap HIT it, and the fixture's own new TIMING NOTE (test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml:132-146) records that it 'silently leaves Plan.Status.Phase empty forever (no retry — the reduce Task is terminal once Succeeded)'. The live proof was obtained by an OPERATIONAL workaround (patch ValidationState immediately after apply), not by a product-side fix; the race remains for any directly-authored Plan whose validation lands after carryDone."
    artifacts:
      - path: "internal/controller/tournament_merge.go:211,266-290"
        issue: "One-shot best-effort drive with a silent skip branch and no retry."
    missing:
      - "Make the drive re-entrant: gate finalizeTidepoolQuorumSucceeded on the drive having either succeeded or been positively determined inapplicable (park on the existing 10s requeue while the host Plan is unvalidated, bounded by a small retry budget)."
      - "At minimum, emit a Warning Event on the host Plan when the drive is skipped, so the miss is operator-visible instead of a V(0) Info log."
  - truth: "Tournament completion metrics are emitted once per round — a parked round does not inflate completion/cost dashboards"
    status: failed
    reason: "WR-06, code-confirmed. The filter path guards zero-clear re-entry (task_controller.go:4396-4398, alreadySettled early return). `dispatchTournamentReduce` calls `routeTournamentZeroClear` UNCONDITIONALLY at tournament.go:192 — outside the `if !alreadySettled` settlement block — and that router's first action (tournament.go:347-349) is `emitTaskMetrics(..., countCompletion=true)`, before escalateFilterSeamExhausted's re-entry guard can short-circuit. On the `escalate` leg the reduce goes terminal Failed and re-entry stops; on the `requireApproval` leg the reduce parks Pending (non-terminal), so every subsequent watch event — including the N*K seat Jobs' own TTL-GC deletion events ~600s later, plus cache resyncs and manager restarts — re-runs the matched-marker path, hits ranked==0, and increments the task-completion counter again with zero usage."
    artifacts:
      - path: "internal/controller/tournament.go:186-192,346-349"
        issue: "Unconditional routeTournamentZeroClear + unguarded countCompletion=true metric emission."
    missing:
      - "Mirror the filter path's guard: in the ranked==0 branch, when alreadySettled (a re-entry, not the genuine terminal), return a bare park without re-invoking routeTournamentZeroClear — or move routeTournamentZeroClear's emitTaskMetrics after the escalation's re-entry guard."
deferred: []
---

# Phase 61: Tournament Selection (Cost-Gated Opt-In) Verification Report

**Phase Goal:** Bracket-style tournament selection is available as an explicit, cost-gated opt-in, never a default posture — the highest-multiplier fan-out shape, proven live before it ships.
**Verified:** 2026-08-06T16:07:20Z
**Status:** gaps_found
**Re-verification:** Yes — after round-2 gap closure (plans 61-11..61-16). This report REPLACES the 2026-08-05 report.

## Goal Achievement

All four ROADMAP Success Criteria are now independently verified, including SC4 — the live proof tail that blocked round 1 is genuinely closed. Every one of the round-1 report's nine gaps is fixed in real code with genuine RED-first regressions, and the previously-deferred `make lint` debt is cleared (`make lint` → **0 issues**). The `go build ./...` tree is clean, the tournament/rails/failure-halt/template/dispatch/budget/credproxy/podjob suites all pass, and the new CRD status fields are byte-synced across `charts/tide-crds` and `config/crd/bases`.

**The phase goal is nevertheless NOT achieved**, on one count that is fatal to the word "available" in the goal statement, plus a cluster of settlement/durability residuals:

1. **A regression introduced by this phase's own gap closure permanently degrades the feature.** The 61-11 Defect-A fix stamps the merge member `LabelTidepoolRole=sibling` with no group label, which routes it into `tidepoolWaveCapCheck` — where the `groupN` branch counts group-less **terminal** merge members. Every completed tournament round permanently consumes one unit of the project's `AggregateCap` (default 10), so the 11th round in a project wedges at `TidepoolWaveCapHeld` on a 30s requeue forever. **This verifier reproduced it under `go test`, not by code-reading**: 10 Succeeded merge members + 1 fresh, `AggregateCap=10` → `held=true`. A feature that stops working after N rounds is not "available"; the headline TIDE-on-TIDE case (plan-level tournaments across a 10+-plan milestone in one Project) hits it in a single run. Invisible in the 2-round live lap by construction.

2. **Cost-gate and durability residuals survive on specific legs.** The `requireApproval` hard-fail leg still leaks all N·K seat reservations (WR-01); a crash between the two markers re-bills the whole panel (WR-02); the merge stage's two reporter gates lack the durable-marker cure 61-13 just applied to the panel, so a 300s TTL window can duplicate a billable merge lap or delete a Succeeded merge member (WR-03); a transient transport error is now durably persisted as BLOCKED, able to zero-clear a fully-paid round (WR-04); the Defect-B drive is one-shot and lost its race live, closed operationally rather than in product code (WR-05); and a parked zero-clear round re-emits its completion metric indefinitely (WR-06).

The phase's own precedent governs the disposition: the round-1 review's confirmed findings were routed to gap-closure plans (61-11..61-16) before the phase could be called done. The round-2 Critical is at least as consequential — it is a live-feature regression, not a latent edge — and warrants the same routing.

## Verification Evidence

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | **SC1** — A tournament dispatch computes and reserves its full `N·(1+K)+1` budget up front before any bracket Job dispatches | ✓ VERIFIED | `reduceIsTournament` (tidepool_rails.go:390-396) resolves K from `tournamentDefaults[reduce.Spec.Tidepool.Rung]`, adds N·K seat slots + 1 merge slot on the reduce UID; whole-shape reservation is placed synchronously in `ensureTidepoolGroupReservation` before any Job-create. Live 61-16: both legs' siblings created in the SAME second (leg B 15:00:57Z ×2, leg A 15:01:05Z ×3) — the atomic same-second admission signature; zero `BudgetBlocked` across TWO successive full-shape reservation cycles per leg. |
| 2 | **SC2** — Tournament judging runs as a bracket (O(n)), never round-robin | ✓ VERIFIED | `dispatchTournamentPanel` (tournament.go:634-680) iterates candidates × seats, one `tide-tourn-panel-<candidateUID>-s<N>` Job each; no pairwise/comparative construction anywhere. Live 61-16: 6 panel Jobs for leg A (N=3,K=2), 4 for leg B (N=2,K=2) = exactly N·K, all `succeeded: 1`, zero head-to-head Jobs. |
| 3 | **SC3** — Tournament is off by default and only activates via explicit opt-in config | ✓ VERIFIED | `charts/tide/values.yaml:476-493` — all four levels `enabled: false`, `panel: null`. Round-1 WR-01's silent filter-degrade escape hatch is closed: `routeTournamentZeroClear` (tournament.go:346) never calls `triggerFilterRegeneration`. |
| 4 | **SC4** — A live single-node kind run proves the shape stays within reserved budget and concurrency ceiling | ✓ VERIFIED | 61-16 live lap on a fresh `tide-test` kind cluster, images rebuilt from HEAD `d892c97d` with pre-spend digest + `strings`-in-binary confirmation and a matching rolled Pod imageID. All five D-15 assertions observed both legs, including assertion 5's second half for the first time. $8.53 total (396c + 457c), both within 2500c caps; peak 5 candidate pods + 10 panel pods, neither leg exceeding its own `fanout.maxShape:3`. Operator APPROVED at the blocking checkpoint; cluster torn down. |
| 5 | Defect A — a plan-seam merge/graft Task is excluded from `succeededTaskBranches`, so wave-integration never merges its phantom branch | ✓ VERIFIED | `createTournamentMergeMember` stamps `member.Labels[owner.LabelTidepoolRole] = tidepoolRoleSibling` (tournament_merge.go:383); `git_writer.go`'s existing exclusion now reaches it. Live: `grep -c "not something we can merge"` over the whole session's controller log → **0**; both legs' `tide-push-wave-*` Jobs Complete. |
| 6 | WR-03 (r1) — the merge member's Failed terminal under a conservative FailureProfile is absorbed, never a project-wide halt | ✓ VERIFIED | Same label reaches `setFailureHaltIfNeeded`'s sibling tolerance guard; `failure_halt_test.go` exercises it via the real constructor. |
| 7 | Defect B — a plan-rung tournament winner's host Plan reaches `dispatchPlanVerifier` through the STANDING tier, under the SAME enablement gate | ✓ VERIFIED | `driveTournamentPlanSeamVerifyReachable` (tournament_merge.go:266-290) patches `Status.Phase ""→Running` for plan-rung winners only, idempotent and never downgrading; the standing `reconcileWaveMaterialization` Running→Verifying seam is byte-unchanged and still AND-gated on `verificationEnabledForLevel` + ValidationState. Live: both Plans reached `Phase==Verifying`, real `tide-verifier-plan-*` Jobs on `tide-langgraph-verifier:test` succeeded, real `REPAIRABLE` verdict drove a genuine findings-seeded repair to terminal Succeeded. *(Durability caveat → truth 11.)* |
| 8 | CR-02 — a hard-failed tournament round escalates the seam instead of parking permanently | ✓ VERIFIED | `checkTidepoolReduceReadiness` gate generalized to `(strategy == reduceStrategyFilter \|\| strategy == reduceStrategyTournament) && Rung != ""` (tidepool.go:183) → `exhaustFilterHardFail`; `failTidepoolGroup` releases K seat slots (tidepool.go:963-968). RED-first `TestGenerateFilterHardFail_TournamentStrategy_EscalatesSeamAndReleasesSeats` green. |
| 9 | CR-04 / WR-04 (r1) — the merge discriminator is unique, the promptWriteFailed branch cannot wedge, and the merge prompt names the real product channel | ✓ VERIFIED | `isTournamentMergeMemberTask` requires `HasSuffix(PromptPath, "/merge/prompt.md")` (tournament_merge.go:101-106) — candidate siblings excluded, test green. `promptWriteFailed` routes through `parkTournamentMergePromptWriteFailed` (bounded requeue + condition + Warning Event). `system_merge.tmpl:18-29` + `mergePromptRenderData` name `WinnerChildrenPath`/`ChildrenPath`; the live merge prompts read `real children at envelopes/<uid>/children/` for the winner and every runner-up. |
| 10 | **A tournament round remains dispatchable across a project's lifetime — completing a round does not permanently consume aggregate fan-out capacity** | ✗ **FAILED (BLOCKER)** | Round-2 CR-01, **reproduced by this verifier under `go test`**. 10 Succeeded group-less merge members + 1 fresh, default `AggregateCap=10` → `held=true, requeueAfter=30s`, condition `TidepoolWaveCapHeld/TidepoolWaveCapExceeded`: *"tidepool group of 11 sibling(s) would push the project's in-flight fanned-sibling count to 11, exceeding the resolved aggregate cap 10; holding the WHOLE group until capacity frees."* Root cause: `tidepoolWaveCapCheck`'s `groupN` branch (tidepool_rails.go:255-262) `continue`s before the terminal skip, so for `groupID == ""` it counts every terminal merge member; merge members are never deleted on success. Regression introduced by truth 5's own fix. |
| 11 | Cost-gate integrity holds on EVERY terminal path — seats released, panel never re-billed | ⚠️ **PARTIAL** | Primary path verified (RollUpUsage + `releaseTournamentVerifierReservations` at tournament.go:175-178/202-209 + tidepool.go:968, marker-gated; live CostSpentCents 396c/457c with both markers stamped). Residuals: `parkTidepoolFilterAwaitingSeamApproval` (tidepool.go:1454) releases only `task.UID` — the `requireApproval` hard-fail leg leaks N·K seat keys; the two-marker skip gate (tournament.go:106-125) leaves a crash-window that re-Creates all N·K billable Jobs. |
| 12 | The merge stage and the Defect-B drive are durable across their own wall-clock / against transient faults | ✗ **FAILED** | Three code-confirmed defects: (a) `ensureRoundPromptWritten` runs before the terminal-phase switch on every reconcile (tournament_merge.go:147-158) against 300s-TTL reporter Jobs, and `retryOrExhaustTournamentMerge` deletes the merge member with **no phase check** (:541-546) — a re-created writer's transient failure can kill a Running or Succeeded merge member; (b) `collectTournamentDecisions` (:476-483) folds transport errors into a BLOCKED verdict that CR-03's marker then makes permanent; (c) `driveTournamentPlanSeamVerifyReachable` is one-shot and **lost its race live** in the 61-16 lap (documented in the fixture's own TIMING NOTE), closed operationally rather than in product code. |

**Score:** 9/12 truths verified (2 FAILED, 1 PARTIAL — plus truth 12 aggregating three findings).

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `internal/controller/tournament.go` | Reduce core: rank, fold, settle, panel dispatch, zero-clear route, degenerate seat resolution | ✓ VERIFIED | All present and wired. `RollUpUsage` ×2, `releaseTournamentVerifierReservations` ×2, `TournamentPanelLandedUID` persist/reconstruct, `routeTournamentZeroClear`, `resolveVerifierVendor` in the degenerate branch. |
| `internal/controller/tournament_merge.go` | Merge member creation + label stamp, `/merge/prompt.md` discriminator, Defect-B drive, bounded retry | ⚠️ VERIFIED-with-defect | All claimed elements present. The `LabelTidepoolRole=sibling` stamp at :383 is the source of the truth-10 BLOCKER; the retry's unconditional delete at :541-546 is the truth-12(a) defect. |
| `internal/controller/tidepool_rails.go` | `reduceIsTournament` N·(1+K)+1 estimate + `releaseTournamentVerifierReservations` | ⚠️ VERIFIED-with-defect | Reservation math and release helper correct. `tidepoolWaveCapCheck` (:251-262) carries the truth-10 partition bug. |
| `internal/controller/tidepool.go` | Hard-fail escalation gate, `failTidepoolGroup` seat release, seam exhaustion routing | ⚠️ VERIFIED-with-defect | CR-02 gate at :183 and release at :963-968 correct. `parkTidepoolFilterAwaitingSeamApproval` (:1441-1456) carries the truth-11 leak. |
| `api/v1alpha3/task_types.go` | `TournamentPanelLandedUID` + `PersistedPanelDecisions` | ✓ VERIFIED | Present; deepcopy regenerated. |
| `charts/tide-crds/templates/task-crd.yaml`, `config/crd/bases/…_tasks.yaml` | Regenerated Task CRD schema | ✓ VERIFIED | `tournamentPanelLandedUID` + `persistedPanelDecisions` present in BOTH trees (chart :792/:907, bases :790/:905) — no drift. |
| `internal/subagent/common/templates/system_merge.tmpl` | Graft references at each candidate's `children/` path | ✓ VERIFIED | Lines 18-29 name `WinnerChildrenPath` and per-runner-up `ChildrenPath`; template tests green; confirmed in the live merge prompts. |
| `charts/tide/values.yaml` | Tournament OFF-by-default at all four levels | ✓ VERIFIED | :476-493, all `enabled: false`. |
| `.planning/…/61-16-billable-proof/RESULT.md` | Completing live evidence + operator sign-off | ✓ VERIFIED | 440 lines; assertion-by-assertion table, pre-spend gate, CR-01 settlement section, cost accounting, and an explicit `## Operator sign-off — APPROVED (2026-08-06)` section with post-approval teardown recorded. |
| `test/integration/kind/testdata/tournament-billable-fixture/` | Fixture carrying the live lap's Rule-2 corrections | ✓ VERIFIED | `namespace.yaml:132-146` TIMING NOTE present; `hierarchy.yaml` carries the authored `verification.gateCommand`. |

### Key Link Verification

| From | To | Via | Status | Details |
|------|-----|-----|--------|---------|
| `createTournamentMergeMember` | `succeededTaskBranches` winner/rung exclusion | `LabelTidepoolRole` stamped at creation | ✓ WIRED | Label present at tournament_merge.go:383; live lap shows 0 phantom-branch merge failures. |
| `createTournamentMergeMember` | `setFailureHaltIfNeeded` sibling tolerance | same label | ✓ WIRED | `failure_halt_test.go` exercises the real constructor. |
| `createTournamentMergeMember` | `tidepoolWaveCapCheck` | same label, **unintended** | ✗ **MIS-WIRED** | The label also routes the merge member into the group rails, where group-less terminal members accumulate. This link should not exist. |
| `ensureTournamentMerge` carryDone | `dispatchPlanVerifier` | `driveTournamentPlanSeamVerifyReachable` → Plan `""→Running` → standing Running→Verifying seam | ⚠️ PARTIAL | Wired and live-proven, but one-shot: a Plan validated after `carryDone` silently misses the tier (live-observed). |
| `dispatchTournamentReduce` | `budget.RollUpUsage` + seat release | `TidepoolWinnerSettledUID` attempt-keyed marker | ⚠️ PARTIAL | Wired on winner + zero-clear paths; NOT reached on the `requireApproval` hard-fail leg. |
| `checkTidepoolReduceReadiness` groupFailed | `exhaustFilterHardFail` | generalized `filter \|\| tournament` strategy gate | ✓ WIRED | tidepool.go:183. |
| `dispatchTournamentReduce` | `TaskStatus.TournamentPanelLandedUID` | persist once all seats terminal; consult before re-dispatch | ⚠️ PARTIAL | Wired; skip requires both markers, leaving the crash-window. |
| `system_merge.tmpl` graft refs | each candidate's `envelopes/<uid>/children/` | `mergePromptRenderData` children path | ✓ WIRED | Confirmed in the live-rendered merge prompts for both legs. |
| rebuilt-from-HEAD binary | the live tournament re-lap | pre-spend digest + `strings`-in-binary + rolled-Pod imageID match | ✓ WIRED | `sha256:f02e8ae1…4829` matched between image and Pod `containerStatuses[0].imageID`. |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| `dispatchTournamentReduce` | `decisions` | `collectTournamentDecisions` ← `readVerifierPanelEnvelopes` (real seat envelopes on the PVC) | Yes — live seat verdicts folded to `2/2 seats APPROVED -> APPROVED` per runner-up | ✓ FLOWING (with the truth-12(b) transient-error caveat) |
| `dispatchTournamentReduce` | `usage` | `sumPanelUsage(allSeats)` → `budget.RollUpUsage` | Yes — live `CostSpentCents` 396c/457c, `tokensSpent` 178529/181945 | ✓ FLOWING |
| merge member `spec.sharedContext` | rendered merge prompt | `renderTournamentMergePrompt` ← `mergePromptRenderData` (winner + runner-up children paths, scores, findings) | Yes — live prompts carry real UIDs, branches, `children/` paths, per-candidate panel reductions | ✓ FLOWING |
| host Plan `Status.Phase` | verify trigger state | `driveTournamentPlanSeamVerifyReachable` ← merge carryDone | Yes — live `""→Running→Verifying`, real verifier Job, real `REPAIRABLE` verdict | ✓ FLOWING (one-shot caveat) |
| `tidepoolWaveCapCheck` | `groupN` | project-scoped sibling-role Task list | **Yes, but WRONG** — counts terminal merge members as live capacity | ✗ HOLLOW — the count does not represent in-flight work |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Whole tree compiles | `go build ./...` | exit 0, no output | ✓ PASS |
| Tournament/rails/failure-halt/discriminator suites | `go test ./internal/controller/ -run 'Tournament\|TidepoolWaveCap\|ReleaseTournament\|GenerateFilterHardFail\|IsTournamentMergeMember' -count=1` | `ok … 1.435s` | ✓ PASS |
| Prompt templates + wire contract + budget | `go test ./internal/subagent/common/ ./pkg/dispatch/ ./internal/budget/ -count=1` | all `ok` | ✓ PASS |
| 61-09 credproxy probe fix + podjob | `go test ./internal/credproxy/ ./internal/dispatch/podjob/ -count=1` | `ok` / `ok 14.808s` | ✓ PASS |
| ci.yaml-only lint gate (the carried STATE.md lesson) | `make lint` | `0 issues.` exit 0 | ✓ PASS — the two deferred lint items are cleared |
| CRD schema sync across both trees | `grep tournamentPanelLandedUID\|persistedPanelDecisions` in chart + bases | present in both | ✓ PASS |
| Round-2 fix commits are ancestors of HEAD | `git merge-base --is-ancestor` ×10 | all `on-main` | ✓ PASS |
| **Aggregate-cap wedge reproduction** | scratch `go test` — 10 Succeeded group-less merge members + 1 fresh, `AggregateCap=10` | `held=true requeueAfter=30s`, `TidepoolWaveCapHeld` stamped | ✗ **FAIL — defect reproduced** (scratch test removed after the run; tree clean) |

### Probe Execution

| Probe | Command | Result | Status |
|-------|---------|--------|--------|
| — | `find scripts -path '*/tests/probe-*.sh'` | no matches | SKIPPED — this repo has no shell probes; the phase's "probe" references (61-09/61-10) are Go probe tests in `internal/credproxy` and `internal/dispatch/podjob`, both run above and green. |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| FAN-05 | 61-01 … 61-16 (all 16 plans declare `requirements: [FAN-05]`) | Tournament selection is available as an explicit cost-gated opt-in — bracket (O(n)) not round-robin, budget precomputed from the `N·(1+K)+1` shape and reserved up front, never a default posture | ✗ **BLOCKED** | Bracket/O(n) ✓, `N·(1+K)+1` up-front reservation ✓, off-by-default ✓, live proof ✓. **"Available"** is not satisfied: the feature deterministically wedges after `AggregateCap` completed rounds per project (truth 10). **"Cost-gated"** is satisfied on the primary path but leaks on the `requireApproval` leg and can re-bill across a crash window (truth 11). |

**Orphan check:** `grep "Phase 61" .planning/REQUIREMENTS.md` → exactly one row (`FAN-05 | Phase 61 | Pending`). No orphaned requirements. FAN-05 remains correctly `Pending` in the traceability table.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| `internal/controller/tidepool_rails.go` | 255-262 | `continue` before the terminal-phase skip in the `groupN` partition | 🛑 Blocker | Terminal merge members counted as live capacity → deterministic wedge (truth 10). |
| `internal/controller/tournament_merge.go` | 541-546 | Unconditional `Get`+`Delete` with no phase check | 🛑 Blocker | Can delete a Running/Succeeded merge member → duplicate billable lap or false round failure. |
| `internal/controller/tournament.go` | 476-483 | Error-class-blind fail-closed fold, now durably persisted | ⚠️ Warning | Transient transport error permanently blocks a paid APPROVED candidate. |
| `internal/controller/tidepool.go` | 1454 | Single-key `Release(string(task.UID))` on a path that owes N·K keys | ⚠️ Warning | Reservation leak for the manager's lifetime on the `requireApproval` leg. |
| `internal/controller/tournament_merge.go` | 273-275, 277-280 | Silent skip with a V(0) `logger.Info` and no Event/condition | ⚠️ Warning | Defect-B drive miss is operator-invisible (live-observed). |
| `internal/controller/tournament.go` | 186-192 | Unguarded re-entry into a metric-emitting router | ⚠️ Warning | Completion-counter inflation on a parked round. |
| `internal/controller/tournament_merge.go` | 361-380 | Doc comment asserts the merge member "degrades to a harmless no-op group reservation" | ℹ️ Info | The claim holds for `ensureTidepoolGroupReservation` only; `tidepoolWaveCapCheck` has no `groupID == ""` guard. The comment actively misleads a future reader about the very defect it introduced. |
| `api/v1alpha3/task_types.go` | 562-566 | `TournamentPanelDecision.Index` persisted but never read; missing label persists as `math.MaxInt` | ℹ️ Info | Dead data; doc comment claims a purpose the code does not implement (IN-01). |
| `internal/controller/tournament_test.go` | — | Stale doc comment naming `routeFilterZeroClear` | ℹ️ Info | Predates the 61-15 routing change (IN-05). |

**Debt-marker gate:** no unreferenced `TBD`/`FIXME`/`XXX` markers found in the phase's modified controller/API/template files.

### Human Verification Required

None outstanding. The live-billable evidence that genuinely required human judgment (D-15 assertions, spend disclosure, the $8.53 overage) was already presented at 61-16's blocking `checkpoint:human-verify` and **APPROVED by the operator on 2026-08-06**, with the approval recorded in `61-16-billable-proof/RESULT.md` and the cluster torn down afterwards. Every gap in this report is code-level, statically confirmed, and reproducible without a cluster — no further human testing is needed to establish them.

The one item that *does* warrant a human decision is dispositional, not evidentiary: **whether the truth-10 regression must be fixed before Phase 61 is called done, or accepted as a documented limitation.** This report recommends the former (see below), consistent with the phase's own round-1 precedent and the project's standing "fix at the root, don't ship with a known issue" posture.

### Gaps Summary

Phase 61's round-2 gap closure did its job: all nine round-1 gaps are genuinely fixed in code, with RED-first regressions, and the live proof tail that blocked SC4 is closed with operator sign-off. All four ROADMAP Success Criteria pass. The build, the full tournament test surface, and the ci.yaml-only `make lint` gate are green.

What blocks the goal is a **regression the closure round itself introduced**. Stamping the merge member `role=sibling` was the correct minimal fix for Defect A and WR-03 — those exclusions genuinely only needed the label to reach it — but the same label is a key into a *third* consumer nobody checked: the aggregate wave-cap rails. Because merge members carry no group label and are never deleted on success, they accumulate in the `groupN` partition forever. At the default `AggregateCap=10`, the 11th tournament round in a project never dispatches its merge stage. This verifier reproduced the wedge directly rather than inferring it. A feature that stops working after ten uses is not "available as an explicit opt-in" in any sense the goal statement supports, and the failure mode is the worst kind: silent, deferred, and invisible to the very live lap that was supposed to prove the feature ships.

The remaining gaps cluster into two concerns, both worth closing in the same round:

- **Cost-gate completeness** (truth 11): the `requireApproval` hard-fail leg still leaks N·K seat reservations — the exact class the round-1 CR-01 was blocked on, surviving because the 61-12 regression test only exercised the default `escalate` leg. Separately, the two-marker skip gate leaves a crash-window that re-bills the entire panel.
- **Merge-stage and drive durability** (truth 12): 61-13 correctly applied the durable-marker cure to the panel, but the merge stage's two reporter gates (prompt-writer, winner-carrier) shipped without it, and `retryOrExhaustTournamentMerge` deletes the merge member without checking its phase — so a 300s TTL window plus one transient reporter failure can duplicate a billable merge or destroy a Succeeded one. The Defect-B drive is one-shot and *already lost its race* on the live lap; it was closed by a fixture timing workaround, not by product code.

Grouping for the closure round: gap 1 (aggregate-cap exclusion) is self-contained in `gateChecksTidepoolSibling`/`tidepoolWaveCapCheck` and should land first with its own RED-first regression. Gaps 2 and 6 share `tidepool.go`'s seam-exhaustion/settlement spine. Gaps 3, 4 and 5 all live in `tournament_merge.go`/`tournament.go` durability and share the same durable-marker idiom 61-13 already established — they can be authored as one plan.

**Not counted against this phase:** the `project_boundary_push_test.go:685` (debug13b Test 9) envtest failure under all-packages-parallel load is a documented member of the boundary-push load-race family (green at package level 345/345 and 4/4 in isolation); Phase 61's diff touches no boundary-push logic, and it is already logged to `deferred-items.md`. Likewise the rogue project-level planner's `stage-envelopes: no *.md` quirk is pre-existing, orthogonal, and logged.

---

_Verified: 2026-08-06T16:07:20Z_
_Verifier: Claude (gsd-verifier)_
