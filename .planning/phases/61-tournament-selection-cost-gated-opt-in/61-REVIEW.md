---
phase: 61-tournament-selection-cost-gated-opt-in
reviewed: 2026-08-06T15:52:18Z
depth: standard
files_reviewed: 22
files_reviewed_list:
  - api/v1alpha3/shared_types.go
  - api/v1alpha3/task_types.go
  - api/v1alpha3/zz_generated.deepcopy.go
  - charts/tide-crds/templates/task-crd.yaml
  - config/crd/bases/tideproject.k8s_tasks.yaml
  - internal/controller/failure_halt_test.go
  - internal/controller/git_writer_test.go
  - internal/controller/task_controller.go
  - internal/controller/tidepool.go
  - internal/controller/tidepool_filter_test.go
  - internal/controller/tidepool_rails.go
  - internal/controller/tidepool_rails_test.go
  - internal/controller/tournament.go
  - internal/controller/tournament_merge.go
  - internal/controller/tournament_merge_test.go
  - internal/controller/tournament_plan_verify_reachability_test.go
  - internal/controller/tournament_test.go
  - internal/subagent/common/prompt_templates_test.go
  - internal/subagent/common/templates/system_merge.tmpl
  - test/integration/kind/testdata/tournament-billable-fixture/config-declared.yaml
  - test/integration/kind/testdata/tournament-billable-fixture/hierarchy.yaml
  - test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml
findings:
  critical: 1
  warning: 6
  info: 7
  total: 14
status: issues_found
---

# Phase 61: Code Review Report (Round 2 — gap-round delta)

**Reviewed:** 2026-08-06T15:52:18Z
**Depth:** standard
**Files Reviewed:** 22 (delta `e836cbfc..0a52065e`, i.e. plans 61-11..61-16; cross-reference reads of `internal/controller/failure_halt.go`, `git_writer.go`, `dispatch_helpers.go`, `generate_filter_salvage.go`, `verify_panel.go`, `reporter_jobspec.go`, `internal/reporter/materialize.go`, `internal/budget/tally.go`, `cmd/tide-reporter/main.go`)
**Status:** issues_found

## Summary

This is a round-2 delta review. Diff base `e836cbfc` is the commit the round-1 report covered; this report REPLACES that report, so still-open round-1 Info items are carried forward explicitly (IN-02..IN-04 below).

**Round-1 fix verification (all 8 verified as shipped):**

- **R1 CR-01 (settlement)** — VERIFIED. `dispatchTournamentReduce` now settles once, on both the winner and zero-clear paths, gated by the attempt-keyed `TidepoolWinnerSettledUID` marker: `budget.RollUpUsage`, `releaseTournamentVerifierReservations` (new, `tidepool_rails.go:517`), `setPricingFallbackIfNeeded`, `emitTaskMetrics`, `setBudgetBlockedIfNeeded`. Once-only proven by `TestDispatchTournamentReduce_Winner_SettlesUsageAndReleasesSeatsOnce` / `..._ZeroClear_...`. Residuals: WR-01 (requireApproval hard-fail leg still leaks seats), WR-02 (marker-split crash window).
- **R1 CR-02 (hard-fail escalation)** — VERIFIED. `checkTidepoolReduceReadiness:183` generalizes the seam-escalation gate to `filter || tournament`; `failTidepoolGroup:959-970` releases K seat slots at the group terminal; RED-first test `TestGenerateFilterHardFail_TournamentStrategy_EscalatesSeamAndReleasesSeats` passes.
- **R1 CR-03 (panel-landed marker)** — VERIFIED. `TournamentPanelLandedUID` + bounded `PersistedPanelDecisions` (CRD schema in sync in both `charts/tide-crds` and `config/crd/bases`; deepcopy correct), torn-write-free single patch (`persistTournamentPanelDecisions`), `reconstructTournamentDecisions` round-trips to the identical rank (`..._PersistsPanelLandedMarker_RoundTripsToSameWinner`), and the TTL-GC regression (`..._TTLGCdSeatJob_DoesNotReDispatch`) is green. Residuals: WR-02, WR-04, IN-01.
- **R1 CR-04 (merge discriminator + silent wedge)** — VERIFIED. `isTournamentMergeMemberTask` now requires the `/merge/prompt.md` suffix (candidate siblings excluded — `TestIsTournamentMergeMemberTask_ExcludesCandidateSiblings`); `promptWriteFailed` now parks with a bounded 10s requeue + `ReasonTournamentMergePromptWriteFailed` condition + Warning Event (`parkTournamentMergePromptWriteFailed`, test green). Residual: WR-03 (the reduce-side prompt gate ordering).
- **R1 WR-01 (zero-clear filter-round degrade)** — VERIFIED. `routeTournamentZeroClear` (tournament.go:346) never fires `triggerFilterRegeneration`; RED-first test proves no filter seed / no `generate-filter/` PromptPath is ever created and the seam escalates on the first zero-clear. Residual: WR-06 (metric re-emission divergence from the filter path's guarded re-entry).
- **R1 WR-02 (degenerate seat vendor)** — VERIFIED. `resolveTournamentPanelSeats`' degenerate branch resolves `resolveVerifierVendor`/`resolveVerifierModel` exactly like the K>1 branch; both new tests pass.
- **R1 WR-03 / Defect A (merge member label)** — VERIFIED. `createTournamentMergeMember:383` stamps `LabelTidepoolRole=sibling` at creation; the real-constructor tests in `git_writer_test.go` (branch exclusion) and `failure_halt_test.go` (conservative-halt absorption) pass; `gateChecksTidepoolSibling` + `tournamentMergeMemberSiblingPromptGate` correctly re-route the now-sibling-labeled merge member through the T-61-11 prompt gate, and `checkDispatchHolds` still runs before the sibling branch. Residual: NEW CR-01 below — the sibling label makes the merge member subject to `tidepoolWaveCapCheck`, where terminal merge members accumulate forever.
- **R1 WR-04 (merge prompt dead refs)** — VERIFIED. `system_merge.tmpl` + `mergePromptRenderData` now name each candidate's real `envelopes/<uid>/children/` product channel (winner and every runner-up); render tests in both packages pass.

**Round-2 verdict:** the six fix plans land their intended fixes cleanly and with genuine RED-first regressions. However, the review found one new Critical introduced by the Defect-A fix itself (CR-01: terminal merge members permanently consume aggregate wave capacity, deterministically wedging the (AggregateCap+1)-th round), plus six Warnings — most of them residual legs or second-order consequences of the round-1 fixes (a requireApproval-leg seat leak, a marker-split re-bill window, a 300s reporter-TTL gate re-open that can delete a Succeeded merge member, transient read errors made durable by the new marker, the one-shot Defect-B drive racing Plan validation, and a metric-inflation divergence from the filter path).

Compile check: `go build` green on all changed packages. Unit tests: all tournament/rails/failure-halt/template/reporter go-tests in the delta pass locally (envtest specs not run — Ginkgo suite requires envtest assets; the delta's envtest specs were verified by reading only).

## Structural Findings (fallow)

No structural pre-pass was provided for this review.

## Narrative Findings (AI reviewer)

## Critical Issues

### CR-01: Terminal tournament merge members permanently consume aggregate wave capacity — the (AggregateCap+1)-th round's merge stage wedges forever

**File:** `internal/controller/tournament_merge.go:383` (sibling-role stamp), `internal/controller/tidepool_rails.go:251-265` (tidepoolWaveCapCheck partition), `internal/controller/task_controller.go:919-935` (gateChecksTidepoolSibling)
**Issue:** The Defect-A fix stamps every merge member `LabelTidepoolRole=sibling` with NO `LabelTidepoolGroup`. That routes it through `gateChecksTidepoolSibling` → `tidepoolWaveCapCheck`, where the partition classifies every listed sibling-role Task with `s.Labels[LabelTidepoolGroup] == groupID` into `groupN` — and for a merge member `groupID` is `""`, which matches every OTHER merge member in the project, **including terminal ones** (the `groupN` branch has no Succeeded/Failed skip; only the `otherNonTerminal` branch does, tidepool_rails.go:255-262). Succeeded merge members are never deleted (only Failed ones, via `retryOrExhaustTournamentMerge`), so each completed tournament round leaves one permanently-counted phantom "group member" behind. With the default `AggregateCap=10` (`ResolveTidepoolRails`, dispatch_helpers.go:644), the 11th round's merge member computes `groupN=11 > 10` and is held with `ConditionTidepoolWaveCapHeld` on a 30s requeue **forever** — the reduce parks "awaiting the graft-merge stage" indefinitely and the seam never completes. Raising `AggregateCap` is a treadmill, not a fix: every completed round permanently consumes another unit. This is a deterministic eventual wedge for any project that runs more tournament rounds than the cap (TIDE-on-TIDE with plan-level tournaments across a 10+-plan milestone hits it in one run). Pre-61-11 the merge member carried no role label and never entered this gate, so this is introduced by the delta.
**Fix:** Exclude the merge member from the wave-cap gate entirely (it is a single convergence-stage Task, not a fanned shape) — e.g. in `gateChecksTidepoolSibling`, skip `tidepoolWaveCapCheck`/`ensureTidepoolGroupReservation` when `task.Labels[owner.LabelTidepoolGroup] == ""` (the same discriminator `tournamentMergeMemberSiblingPromptGate` already uses):
```go
if task.Labels[owner.LabelTidepoolGroup] == "" {
    // merge member: prompt gate already ran; its budget slot is the round's
    // up-front "+1" reservation — no group rails apply to a group-less member.
    return r.checkReadinessGates(ctx, task, project)
}
```
Alternatively (defense in depth), make `tidepoolWaveCapCheck`'s `groupN` branch skip terminal Tasks when `groupID == ""`. Add a regression test with ≥2 Succeeded group-less merge members + a fresh one against a small cap.

## Warnings

### WR-01: Hard-failed tournament round under `onExhaustion=requireApproval` still leaks all N*K seat reservations (residual leg of R1 CR-01/CR-02)

**File:** `internal/controller/tidepool.go:1441-1456` (parkTidepoolFilterAwaitingSeamApproval), `internal/controller/tidepool.go:1416-1418` (escalateFilterSeamExhausted requireApproval leg)
**Issue:** The 61-12 fix releases tournament seat slots at settlement (`dispatchTournamentReduce`) and at the group terminal (`failTidepoolGroup`). But a hard-failed round (0/N — panel never dispatched, so settlement never runs) whose seam policy is `requireApproval` routes `exhaustFilterHardFail` → `escalateFilterSeamExhausted` → `parkTidepoolFilterAwaitingSeamApproval`, which releases **only** the reduce's own bare-UID slot — `failTidepoolGroup` (the only tournament seat-release site on this path) is never called on that leg. The round's N*K never-dispatched `<uid>-filter-seat<i>` reservations stay held for the manager's lifetime, inflating `TotalReserved()` and risking phantom `BudgetBlocked` holds on later dispatch — exactly the R1 CR-01 leak class, surviving on one policy leg. (The filter strategy's N `-filter` keys have the same gap on this leg — pre-existing Phase 59 behavior, noted for the eventual root fix.) The 61-12 regression test only covers the plan-level default `escalate` leg.
**Fix:** Release the round's verifier slots in `parkTidepoolFilterAwaitingSeamApproval` (it already receives `task`; thread `siblings` through, or release inside `escalateFilterSeamExhausted` before branching on the policy leg), strategy-switched exactly like `failTidepoolGroup`'s new release block. Extend the hard-fail test table with a `requireApproval` case asserting seat keys reach 0.

### WR-02: A crash (or sustained patch failure) between the panel-landed and settled markers re-bills the entire N*K panel and can silently flip the winner mid-merge

**File:** `internal/controller/tournament.go:106-159` (marker gate + fall-through), `internal/controller/tournament.go:112-125` (window rationale comment)
**Issue:** The CR-03 skip requires **both** markers (`panelLanded && alreadySettled`). The code comment argues the settlement-only-pending window "closes within the same reconcile cascade, long before a seat Job's own 600s TTL could ever fire" — but that assumption breaks on a manager crash/restart between the two status patches: `persistTournamentPanelDecisions` lands, the process dies before `stampTidepoolWinnerSettledUID`, and the manager stays down (or crash-loops) >600s. K8s' TTL controller GC's the terminal seat Jobs independently of TIDE; on restart the reconcile takes the fall-through branch, `dispatchTournamentPanel` finds every seat NotFound, and re-Creates all N*K billable verifier Jobs — the exact re-bill CR-03 exists to prevent. Secondary correctness effect even without TTL-GC: on the fall-through, the fresh `collectTournamentDecisions` fold is ranked and settled, but `persistTournamentPanelDecisions` is a no-op (marker already matches), so if the fresh verdicts differ from the persisted ones, this reconcile's winner/merge inputs diverge from what every subsequent matched-marker reconcile will reconstruct — the provenance-drift class CR-03 aimed to close.
**Fix:** Persist the summed panel `Usage` (one int + fallback-model string — bounded) alongside `PersistedPanelDecisions` in the same patch, then gate the skip on `panelLanded` alone: a reconcile that finds `panelLanded && !alreadySettled` reconstructs decisions AND usage from status and runs only the settlement block — never re-reads or re-dispatches the panel.

### WR-03: The 300s reporter-Job TTL re-opens the merge member's prompt/carry gates during a >300s merge/salvage stage — a re-created reporter's failure deletes a Running-or-Succeeded merge member (duplicate billable lap / false round failure)

**File:** `internal/controller/tournament_merge.go:148-157` (prompt gate runs before the phase switch), `internal/controller/tournament_merge.go:536-546` (retry deletes the member unconditionally), `internal/controller/tidepool.go:814-861` (ensureRoundPromptWritten name-only gate), `internal/controller/reporter_jobspec.go:539` (ttlVal = 300)
**Issue:** `ensureTournamentMerge` re-runs `ensureRoundPromptWritten` on **every** reduce reconcile, **before** checking the merge member's terminal phase — and `ensureRungWinnerCarried` is likewise re-consulted on every reconcile of the Succeeded branch. Both gates are name-only Job lookups against reporter Jobs carrying `TTLSecondsAfterFinished: 300`. The merge/salvage stage routinely exceeds 300s (real merge planner Job up to its wall-clock cap, then salvage-stage push Job, then prune push Job, each parking on 10s requeues). Once the prompt-writer Job TTL-GCs: (a) benign case — NotFound → the writer is re-Created and the reduce re-parks `promptWritePending` mid-salvage (wasted reporter Jobs + added latency, recurring every TTL window); (b) hazardous case — the re-created writer Job **fails** (transient infra/image issue) → `promptWriteFailed` → `retryOrExhaustTournamentMerge`, which increments the seam iteration and **deletes the merge member without checking its phase** — killing a Running merge member's in-flight billable Job via owner-ref cascade, or deleting a Succeeded merge member whose children were already materialized, then re-creating and re-dispatching a fresh merge (second billable dispatch; a second winner-carry reporter materializing a second set of children under the same host Plan). The analogous carry-reporter TTL re-open can turn a re-created carrier's failure into `carryFailedEmpty` → `failTidepoolWinnerCarriedNothing` — failing a round that already carried successfully. This is the exact "name-only spawn gate re-opens after TTL-GC" defect class the codebase documents on `TaskTraceReporterSpawnedUID` and that 61-13 just fixed for the panel — the merge stage's two reporter gates shipped without the durable-marker cure.
**Fix:** Check `mergeMember.Status.Phase` **before** the prompt gate in `ensureTournamentMerge` (a Succeeded/Failed member no longer needs its prompt staged), and add a durable "prompt written for member UID" marker (mirror `TournamentPanelLandedUID`'s shape) so a TTL'd writer Job never re-opens the gate. In `retryOrExhaustTournamentMerge`, refuse to delete a merge member whose phase is not `Failed`.

### WR-04: A transient panel-envelope read error is durably persisted as a BLOCKED verdict — CR-03's marker makes the first fold final

**File:** `internal/controller/tournament.go:476-483` (collectTournamentDecisions fail-closed branch), `internal/controller/tournament.go:156-158` (immediate persist)
**Issue:** `collectTournamentDecisions` folds **any** `readVerifierPanelEnvelopes` error — including transient K8s API/transport errors from `ReadVerifierPanelOut`'s pod-status reads — into a fail-closed BLOCKED decision for that candidate. Pre-61-13 that was self-healing: the next reconcile re-collected. Post-61-13, the very same reconcile persists the fold via `persistTournamentPanelDecisions` and every subsequent reconcile reconstructs from it — a hiccup at the one collect moment permanently blocks a candidate that has a real APPROVED verdict sitting in its seat envelopes, and if it hits all candidates, a fully-paid round durably zero-clears and escalates the seam. Fail-closed is right for *genuinely unparseable* envelopes; it is wrong to make *transient transport errors* durable.
**Fix:** In the collect loop, distinguish error classes: return the error to the caller (failing the reconcile for an ordinary backoff-retry) when `readVerifierPanelEnvelopes` reports a transport/API error, reserving the persisted BLOCKED fold for zero-seat / unparseable-envelope outcomes. (`ReadVerifierPanelOut` already separates "could not list pods" errors from per-seat parse failures.)

### WR-05: The Defect-B plan-verify drive is one-shot and races Plan validation — a Plan validated after carryDone permanently misses the standing plan-check tier

**File:** `internal/controller/tournament_merge.go:266-290` (driveTournamentPlanSeamVerifyReachable), `test/integration/kind/testdata/tournament-billable-fixture/namespace.yaml:132-146` (TIMING NOTE documenting the live occurrence)
**Issue:** `driveTournamentPlanSeamVerifyReachable` runs exactly once, on the reconcile where the salvage stage first returns `proceed=true`, immediately before `finalizeTidepoolQuorumSucceeded` stamps the reduce terminal. If the host Plan's `ValidationState` is not yet `Validated`/`FileTouchMismatch` at that one moment, the drive is skipped with only an Info log, the reduce finalizes, and — as the fixture's own 61-16 TIMING NOTE records — "silently leaves Plan.Status.Phase empty forever (no retry — the reduce Task is terminal once Succeeded)". The billable lap worked around it operationally (patch ValidationState immediately after apply); the product-side race remains: any directly-authored Plan whose validation lands after the round's carryDone loses its plan-check tier for that round, recoverable only by a manual `kubectl` phase patch nobody is told to make (no Event, no condition — just a V(0) Info log).
**Fix:** Make the drive re-entrant instead of one-shot — e.g. gate `finalizeTidepoolQuorumSucceeded` on the drive having either succeeded or been positively determined inapplicable (park with the existing 10s requeue while the host Plan is unvalidated, bounded by a small retry budget), or emit a Warning Event on the host Plan when the drive is skipped so the miss is at least operator-visible.

### WR-06: A parked zero-clear tournament round re-emits its completion metric on every subsequent reconcile — divergence from the filter path's guarded re-entry

**File:** `internal/controller/tournament.go:186-192` (unconditional routeTournamentZeroClear), `internal/controller/tournament.go:347-349` (emitTaskMetrics countCompletion=true), vs `internal/controller/task_controller.go:4396-4398` (filter's alreadySettled early return)
**Issue:** The filter path guards zero-clear re-entry: once settled, `handleTidepoolFilterCompletion` returns a bare park without re-routing. `dispatchTournamentReduce` calls `routeTournamentZeroClear` **unconditionally** after the settlement block — and that router emits `emitTaskMetrics(..., countCompletion=true)` before `escalateFilterSeamExhausted`'s re-entry guard can short-circuit. On the `escalate` leg the reduce goes terminal Failed and re-entry stops; but on the `requireApproval` leg the reduce parks Pending (non-terminal), so every subsequent watch event — including the N*K seat Jobs' own TTL-GC deletion events ~600s later, plus cache resyncs and manager restarts — re-runs the matched-marker path, hits `ranked==0`, and increments the task-completion counter again with zero usage. Completion/cost dashboards drift for as long as the round stays parked.
**Fix:** Mirror the filter path's guard — in the `ranked==0` branch, when `alreadySettled` (i.e. this is a re-entry, not the genuine terminal), return a bare park without re-invoking `routeTournamentZeroClear`; or move the `emitMetrics` call in `routeTournamentZeroClear` after the escalation's re-entry guard.

## Info

### IN-01: `TournamentPanelDecision.Index` is persisted but never read — its doc comment claims a purpose the code does not implement

**File:** `api/v1alpha3/task_types.go:562-566`, `internal/controller/tournament.go:543` (write), `internal/controller/tournament.go:574-591` (reconstruct ignores it)
**Issue:** The field's doc (and the CRD description) says Index is captured "so the D-03 final tie-break key survives a matched-marker reconstruction without a fresh label read" — but `reconstructTournamentDecisions` never reads it, and `rankTournamentCandidates` re-derives the tie-break via a fresh `filterTidepoolIndex` label read on the live sibling. The persisted value is dead data; additionally a missing/unparsable label persists as `math.MaxInt` (9223372036854775807) in CRD status, which is confusing in `kubectl get -o yaml` output.
**Fix:** Either consume the persisted Index in the matched-marker rank (fulfilling the doc's claim) or drop the field + doc sentence. If kept, persist `-1` (or omit) instead of `math.MaxInt` for a missing label.

### IN-02 (carried forward from round 1): Merge-stage exhaustion still stamps the self-contradictory below-minSuccess message

**File:** `internal/controller/tournament_merge.go:550-555`, `internal/controller/tidepool.go:918-928` (failTidepoolGroup message)
**Issue:** Unfixed from round 1: on merge exhaustion, `escalateFilterSeamExhausted`'s default leg stamps the reduce Failed via `failTidepoolGroup` with the (all-Succeeded) winner+graft as `siblings`, producing "tidepool group failed: 2/2 sibling(s) succeeded, below reduce.minSuccess=1" — arithmetically false and mislabeling a merge-stage failure as a quorum shortfall. The seam gets the correct `message`; the reduce does not.
**Fix:** Thread the caller-built `message` into the reduce's terminal stamp (add a message override parameter to `failTidepoolGroup` or a merge-specific fail helper).

### IN-03 (carried forward from round 1): The reduce's Pending park message is wrong on the vendor-gate branch

**File:** `internal/controller/tournament.go:650-656` (vendor park returns (false, nil)), `internal/controller/tournament.go:306` (park message)
**Issue:** Unfixed from round 1: when `dispatchTournamentPanel` parks on an unsupported seat vendor it returns `(false, nil)`, and the caller parks with "waiting for every candidate's tournament panel Job to reach a terminal phase" — while zero Jobs exist and none will until the operator fixes the vendor config. The `UnsupportedVendor` condition is present but the Reconciling message actively misleads.
**Fix:** Return a distinct signal from the vendor-parked branch (or park with a vendor-specific message).

### IN-04 (carried forward from round 1, revised): rank tie-break has no total order when two clearers both lack parsable index labels

**File:** `internal/controller/tournament.go:432-444`
**Issue:** Round 1 flagged `sort.Slice` non-stability. Revised analysis: Go's sort is deterministic for identical input, and `listTidepoolSiblings` returns name-ordered items, so in practice the winner is stable across reconciles. The residual nuance: when two floor-clearers tie on all three score keys AND both key to `math.MaxInt` (missing/garbled index labels — hand-applied fixtures), the final order is an artifact of pdqsort over input order rather than any declared rule, and `sort.Slice` (vs `SliceStable`) means the input's name order is not even guaranteed to be preserved.
**Fix:** `sort.SliceStable`, or add a terminal name-comparison key so the comparator is a total order.

### IN-05: Stale test comment — zero-clear settlement test still says the round routes "through routeFilterZeroClear"

**File:** `internal/controller/tournament_test.go` (TestDispatchTournamentReduce_ZeroClear_SettlesUsageAndReleasesSeatsOnce doc comment)
**Issue:** The 61-12 test's comment predates the 61-15 routing change; the code now routes through `routeTournamentZeroClear`. The assertion body is unaffected, but the comment will misdirect a future reader about which router owns the terminal.
**Fix:** Update the comment to name `routeTournamentZeroClear`.

### IN-06: `subagent.levels.<level>.image` is a dead chart-value key — the silent-misconfig class that shipped v1.0.0's stub-image bug is recurring

**File:** `test/integration/kind/testdata/tournament-billable-fixture/config-declared.yaml:50-55` (the 61-16 finding note)
**Issue:** The fixture documents (from the 61-16 live lap) that `subagent.levels.<level>.image` is accepted by the chart but wired to nothing — the winner-carried Task children dispatched on the REAL subagent image while the fixture author believed they were on the stub. Triaged as a fixture-scope correction, but structurally this is the same "dead config key silently ignored" class as the v1.0.0 `spec.subagent.image` bug. A misconfigured production install would silently dispatch the wrong (billable) image.
**Fix:** Out of this delta's file scope, but worth a routed follow-up: either wire per-level images in `deployment.yaml` or reject/warn on the unused key (values.schema.json or a chart-parse check).

### IN-07: The seam's single `LoopStatus.Iteration` budget is now shared by THREE consumers — merge retries also debit the standing plan-check loop's laps

**File:** `internal/controller/tournament_merge.go:523-535` (merge retry increments seam iteration), `internal/controller/tidepool.go:1172` (zero-clear regen reads the same counter)
**Issue:** T-61-04 documents the merge retry sharing one seam budget with the zero-clear regen lap. But the host Plan's `LoopStatus.Iteration` is also the standing plan-check verify loop's repair/re-plan counter (Phase 52) — which the merged artifact re-enters by design (D-06, and now reachably so per the 61-11 fix). A merge crash that consumes the plan seam's single default iteration (`MaxIterations=1`) leaves the subsequent plan-check loop with zero repair laps: its first non-APPROVED verdict exhausts immediately. That three-way coupling is plausibly intended ("one seam budget") but is documented only for two of the three consumers.
**Fix:** Document the third consumer at `retryOrExhaustTournamentMerge`'s budget comment, or (if unintended) confirm with a test that a merge-retried round's plan-check loop retains its expected repair lap.

---

_Reviewed: 2026-08-06T15:52:18Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
