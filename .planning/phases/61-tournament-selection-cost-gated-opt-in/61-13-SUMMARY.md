---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 13
subsystem: infra
tags: [kubernetes, controller-runtime, tournament, fan-out, CRD, idempotency]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "61-12's settlement (TidepoolWinnerSettledUID) + tournament hard-fail escalation, and 61-11's merge-member tidepool-role label"
provides:
  - "TaskStatus.TournamentPanelLandedUID durable per-attempt marker + bounded TaskStatus.PersistedPanelDecisions"
  - "dispatchTournamentReduce skips dispatchTournamentPanel/collectTournamentDecisions entirely once the panel has landed AND settled for the current attempt"
  - "A TTL-GC'd tournament panel seat Job during the long merge/salvage stage no longer re-dispatches (re-bills) the whole N*K panel"
affects: [61-VERIFICATION.md gap 4 / CR-03, any future plan touching dispatchTournamentReduce or tournament.go's decisions map]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Durable per-attempt marker gated on TWO status fields (TournamentPanelLandedUID AND TidepoolWinnerSettledUID), not one — closes a narrow conflict-retry window where reconstructing from persisted decisions with no real Usage would under-roll the budget"
    - "Bounded, count-only persisted decisions (BlockerCount/FindingCount, not raw Findings) reconstructed into synthesized placeholder Findings at read time — reproduces filterCandidateScore/blockerCount/len(Findings) deterministically without carrying free-text detail into CRD status"

key-files:
  created: []
  modified:
    - api/v1alpha3/task_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - charts/tide-crds/templates/task-crd.yaml
    - config/crd/bases/tideproject.k8s_tasks.yaml
    - internal/controller/tournament.go
    - internal/controller/tournament_test.go

key-decisions:
  - "Persisted decisions carry counts only (BlockerCount/FindingCount/Verdict/Summary), never raw per-finding free-text (Dimension/Evidence/SuggestedFix) — sufficient to reproduce the SAME rank/winner deterministically while keeping CRD status bounded"
  - "The matched-marker skip is gated on BOTH TournamentPanelLandedUID and TidepoolWinnerSettledUID matching the current attempt key, not the panel-landed marker alone — protects the once-only budget roll-up from reconstructing with a zero-value Usage during the brief window between the two patches"
  - "config/crd/bases/tideproject.k8s_tasks.yaml (kubebuilder's Kustomize CRD source, upstream of the Helm chart) was regenerated and committed alongside the plan's declared files — required for `make manifests`/`make helm-crds` to stay zero-diff, even though not explicitly listed in the plan's files_modified"

requirements-completed: [FAN-05]

# Metrics
duration: ~25min
completed: 2026-08-05
---

# Phase 61 Plan 13: Tournament Panel Durable Landed Marker (CR-03) Summary

**Durable per-attempt `TournamentPanelLandedUID` marker + bounded `PersistedPanelDecisions` close the TTL-GC re-bill gap: `dispatchTournamentReduce` now skips the whole N·K panel dispatch/collect once it has landed and settled, reconstructing the identical winner/rank from persisted counts instead.**

## Performance

- **Duration:** ~25 min
- **Completed:** 2026-08-05T07:02:58Z
- **Tasks:** 2
- **Files modified:** 6

## Accomplishments
- Closed VERIFICATION.md gap 4 / CR-03: a seat Job's 600s TTL-GC firing mid-merge (merge-member create + prompt-writer Job + a real planner Job up to 660s + salvage push + prune push + any retry lap routinely exceeds the TTL) no longer triggers an unbounded re-dispatch of the whole N·K bracket panel.
- Added a schema-additive, zero-diff-manifest durable marker (`TournamentPanelLandedUID`) mirroring `TidepoolWinnerSettledUID`'s per-attempt shape, plus a bounded `[]TournamentPanelDecision` slice that reconstructs the exact same bracket winner and runner-up ordering the live panel fold produced.
- Proved the durable-idempotency property with a RED-first regression (`TestDispatchTournamentReduce_TTLGCdSeatJob_DoesNotReDispatch`) that fails against pre-fix source (seat Job re-Created) and passes after the fix (zero re-Created seat Jobs, round proceeds with the persisted winner).

## Task Commits

Each task was committed atomically:

1. **Task 1: schema — TournamentPanelLandedUID marker + bounded persisted decisions** - `69a39066` (feat)
2. **Task 2a: RED — TTL-GC'd tournament panel re-dispatches (re-bills) N*K seats** - `18501b55` (test)
2. **Task 2b: GREEN — matched panel-landed marker skips re-dispatch, proceeds with persisted decisions** - `3dec8213` (fix)

**Plan metadata:** (this commit) — SUMMARY.md

_TDD Gate Compliance: `test(...)` RED commit `18501b55` exists, `fix(...)` GREEN commit `3dec8213` lands after it — gate sequence verified in git log._

## Files Created/Modified
- `api/v1alpha3/task_types.go` - `TaskStatus.TournamentPanelLandedUID` (+optional) + `TaskStatus.PersistedPanelDecisions []TournamentPanelDecision` (+optional) + the new `TournamentPanelDecision` struct
- `api/v1alpha3/zz_generated.deepcopy.go` - regenerated via `make generate` (controller-gen); deep-copy for the new slice/struct
- `charts/tide-crds/templates/task-crd.yaml` - regenerated via `make helm-crds`; zero-noise diff (exactly the two new status fields)
- `config/crd/bases/tideproject.k8s_tasks.yaml` - regenerated via `make manifests`; the Kustomize CRD source the Helm chart derives from
- `internal/controller/tournament.go` - `persistTournamentPanelDecisions` (once-only, RetryOnConflict + optimistic lock, mirrors `stampTidepoolWinnerSettledUID`), `reconstructTournamentDecisions` (rebuilds the `map[string]pkgdispatch.GateDecision` from the persisted form with synthesized count-only Findings), and `dispatchTournamentReduce`'s new matched-marker branch that skips `dispatchTournamentPanel`/`collectTournamentDecisions` entirely
- `internal/controller/tournament_test.go` - `TestDispatchTournamentReduce_PersistsPanelLandedMarker_RoundTripsToSameWinner` (Task 1) + `TestDispatchTournamentReduce_TTLGCdSeatJob_DoesNotReDispatch` (Task 2, RED→GREEN regression)

## Decisions Made
- **Bounded reconstruction over full round-trip:** `TournamentPanelDecision` carries `BlockerCount`/`FindingCount` (not the raw `[]Finding` slice), so `reconstructTournamentDecisions` synthesizes placeholder Findings (exact blocker/other counts, generic severities) rather than persisting real per-finding free-text. This reproduces `filterCandidateScore`/`blockerCount`/`len(Findings)` — everything `rankTournamentCandidates`, `renderTournamentMergePrompt`, and `buildSalvageRecord` need to rank and render identically — while keeping CRD status a bounded state store per PERSIST-02. The tradeoff: a TTL-GC'd round's salvage record loses per-finding `Dimension`/`Evidence`/`SuggestedFix` detail (that detail lives on the candidate's own panel-seat envelope/trace, never CRD status).
- **Dual-marker gate:** the matched-marker skip requires BOTH `TournamentPanelLandedUID` and `TidepoolWinnerSettledUID` to match the current attempt key, not the panel-landed marker alone. Rationale: in normal operation both markers land in the same `dispatchTournamentReduce` call (settlement runs immediately after ranking), but a conflict or transient error on the settlement patch can leave a narrow window where only the landed marker is durable. Skipping straight to reconstruction in that window would settle with a zero-value `Usage` (the persisted form carries no cost data), silently under-billing the round. Falling through to a fresh `collectTournamentDecisions` call in that narrow window keeps the once-only budget roll-up correct; the window closes within the same reconcile-retry cascade, long before a seat Job's own 600s TTL could fire, so it never reopens the re-bill this marker exists to close.
- **Included `config/crd/bases/tideproject.k8s_tasks.yaml` in Task 1's commit** even though the plan's `files_modified` frontmatter didn't list it — it's the Kustomize CRD source `make helm-crds` reads from to regenerate `charts/tide-crds/templates/task-crd.yaml`; omitting it would leave `make manifests` dirty (Rule 2: keep generated artifacts consistent).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Gated the matched-marker skip on both markers, not TournamentPanelLandedUID alone**
- **Found during:** Task 2 (wiring the consult-before-re-dispatch guard)
- **Issue:** The plan's stated design ("check whether TournamentPanelLandedUID == ...attempt key. If it matches, load the persisted decisions...") gates the skip on the panel-landed marker alone. Tracing the settlement code path showed that on a rare conflict/error in `stampTidepoolWinnerSettledUID`'s own patch, a retried reconcile could observe the panel-landed marker matched but the settlement marker NOT yet set — a marker-alone gate would reconstruct decisions from the persisted (count-only) form and settle using a zero-value `Usage`, silently rolling up $0 for a round that had real billable panel spend.
- **Fix:** Gated the skip on `TournamentPanelLandedUID == attemptKey && TidepoolWinnerSettledUID == attemptKey`. When only the landed marker matches (the narrow post-conflict window), the function falls through to a fresh `dispatchTournamentPanel`/`collectTournamentDecisions` call — safe because that window resolves within the same reconcile-retry cascade, well inside the 600s TTL the CR-03 fix exists to survive.
- **Files modified:** internal/controller/tournament.go
- **Verification:** `TestDispatchTournamentReduce_Winner_SettlesUsageAndReleasesSeatsOnce`/`TestDispatchTournamentReduce_ZeroClear_SettlesUsageAndReleasesSeatsOnce` (61-12, unmodified) still pass, confirming settlement correctness is unaffected; the new TTL-GC regression confirms the primary CR-03 property holds.
- **Committed in:** `3dec8213` (Task 2 GREEN commit)

---

**Total deviations:** 1 auto-fixed (1 missing-critical correctness gap)
**Impact on plan:** The fix strengthens the plan's own design without changing its observable contract (same marker names, same skip behavior in the common case) — no scope creep.

## Issues Encountered
- `make lint` (run to verify zero new issues) surfaced 3 pre-existing `modernize` (`rangeint`) findings in `internal/controller/tidepool_rails.go`/`tidepool_rails_test.go`, git-archaeologied to plan 61-12 (commit `62c452f9`), not this plan's files. Out of scope per the deviation-rules scope boundary; logged to `deferred-items.md` rather than fixed.
- Environment-only: `go build ./...` initially reported a `cmd/tide-demo-init` embed-pattern error unrelated to any file this plan touches (`git log -1` on that file shows a Phase-15 commit, no local diff); it self-resolved after `make lint`'s `go generate ./cmd/tide-demo-init/...` step ran and was clean thereafter. Not a product defect.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- CR-03 (VERIFICATION.md gap 4) is closed: the tournament panel is now durably idempotent across a TTL-GC'd seat Job during the merge/salvage stage.
- Companion gap-closure plan 61-14 (tournament_merge.go / task_controller.go / system_merge.tmpl) runs concurrently on disjoint files — no coordination needed for this plan's own scope.
- Remaining VERIFICATION.md gaps (CR-01/CR-02/CR-04, WR-01..04, Defect A/B) are tracked separately and untouched by this plan.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-05*

## Self-Check: PASSED

All declared files found on disk; all four commits (`69a39066`, `18501b55`, `3dec8213`, `8132af2b`) confirmed present in `git log --oneline --all`.
