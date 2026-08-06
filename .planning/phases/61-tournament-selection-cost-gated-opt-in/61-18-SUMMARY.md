---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 18
subsystem: infra
tags: [kubernetes, controller-runtime, tournament-selection, budget-reservations, crd-schema]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "61-12/61-13/61-15/61-16 tournament reduce settlement, CR-03 panel-landed marker, zero-clear routing"
provides:
  - "Shared releaseRoundVerifierSlots helper reached from BOTH tournament exhaustion legs (escalate AND requireApproval) — closes the N*K seat reservation leak on the requireApproval policy leg"
  - "TournamentPanelUsage bounded persisted type + TaskStatus.PersistedPanelUsage, written in the SAME optimistic-locked patch as PersistedPanelDecisions — a manager crash between the panel-landed and settlement markers now settles from real persisted spend instead of re-billing the whole N*K panel"
  - "dispatchTournamentReduce's CR-03 skip gate generalized to TournamentPanelLandedUID alone (decoupled from TidepoolWinnerSettledUID)"
  - "routeTournamentZeroClear call moved inside the settlement's own !alreadySettled guard — a parked (requireApproval) zero-clear round now emits its completion counter exactly once, never on re-entry"
  - "Dead TournamentPanelDecision.Index field removed from both CRD trees"
affects: [61-19, 61-20, milestone-close]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Strategy-switched reservation-release helper shared across a round's multiple terminal paths (releaseRoundVerifierSlots) — extract-then-reuse instead of duplicating a release call per exhaustion leg"
    - "Two independent durable markers on the same CRD status (TournamentPanelLandedUID vs TidepoolWinnerSettledUID) — landing gates the panel, settlement gates the budget/metrics — so a crash between them degrades gracefully instead of re-billing"
    - "Router call placed as the LAST statement inside a once-only settlement guard, with a bare-park fall-through outside it — mirrors the pre-existing filter-path shape (handleTidepoolFilterCompletion) rather than inventing a new re-entry guard"

key-files:
  created: []
  modified:
    - internal/controller/tidepool.go
    - internal/controller/tournament.go
    - api/v1alpha3/task_types.go
    - api/v1alpha3/zz_generated.deepcopy.go
    - charts/tide-crds/templates/task-crd.yaml
    - config/crd/bases/tideproject.k8s_tasks.yaml
    - internal/controller/tidepool_filter_test.go
    - internal/controller/tournament_test.go

key-decisions:
  - "Extracted failTidepoolGroup's strategy switch into releaseRoundVerifierSlots as a pure refactor, then called it from BOTH parkTidepoolFilterAwaitingSeamApproval and failTidepoolGroup — releasing an absent reservation key is a documented no-op, so the two call sites can never double-release or conflict"
  - "Gated dispatchTournamentReduce's CR-03 skip on TournamentPanelLandedUID alone instead of requiring TidepoolWinnerSettledUID too — the two markers are deliberately independent (panel-landing vs budget-settlement), which is exactly what makes a crash between them harmless once usage is persisted alongside decisions"
  - "Persisted TournamentPanelUsage in the SAME optimistic-locked patch as PersistedPanelDecisions (never a second patch) — a torn write (marker set, usage missing) must never be observable to a concurrent reconciler"
  - "Removed the dead TournamentPanelDecision.Index field in the same commit as adding PersistedPanelUsage (both schema changes land together, one CRD regeneration, no drift window)"

requirements-completed: [FAN-05]

# Metrics
duration: ~2h40m
completed: 2026-08-06
---

# Phase 61 Plan 18: Tournament cost-gate integrity on the requireApproval leg + crash-window durability + parked-round metric guard Summary

**Closes 61-VERIFICATION.md gaps 2 and 6: the requireApproval exhaustion leg now releases its round's N*K seat reservations, a manager crash between the panel-landed and settlement markers settles from persisted spend instead of re-billing the whole panel, and a parked zero-clear round counts one completion, ever.**

## Performance

- **Duration:** ~2h40m
- **Tasks:** 3 (all TDD, RED-then-GREEN)
- **Files modified:** 8

## Accomplishments

- **WR-01** — `parkTidepoolFilterAwaitingSeamApproval` now releases the round's per-candidate verifier reservation slots (filter `-filter` keys or tournament `-filter-seat<i>` keys) via a new shared `releaseRoundVerifierSlots` helper, extracted verbatim from `failTidepoolGroup`'s own strategy switch. Both exhaustion policy legs (escalate and requireApproval) now release identically — the leak class round-1 CR-01 was blocked on no longer survives on either leg.
- **WR-02** — Added a bounded `TournamentPanelUsage` type and `TaskStatus.PersistedPanelUsage`, persisted in the same optimistic-locked patch as `PersistedPanelDecisions`. `dispatchTournamentReduce`'s CR-03 skip gate changed from `panelLanded && alreadySettled` to `panelLanded` alone, reconstructing both decisions and usage from durable state. A manager crash between the panel-landed and settlement markers can no longer re-Create (re-bill) a single billable verifier Job — it settles from the persisted spend instead.
- **WR-06** — Moved the `routeTournamentZeroClear` call inside the settlement's own `!alreadySettled` guard, with the filter path's exact bare-park fall-through after it. The router's `emitTaskMetrics(..., countCompletion=true)` now fires exactly once per attempt instead of on every reconcile of a requireApproval-parked round (seat Jobs' own TTL-GC deletion events, cache resyncs, manager restarts no longer inflate the completion counter).
- **IN-01** — Removed the dead `TournamentPanelDecision.Index` field (written, never read).
- **IN-05** — Corrected 5 stale `routeFilterZeroClear` doc-comment references in `tournament_test.go` to name the tournament path's actual router (`routeTournamentZeroClear`, since 61-15), preserving every genuine filter-path cross-reference.

## Task Commits

1. **Task 1: WR-01 — requireApproval leg releases the round's N*K seat reservations**
   - `f73b0f26` — `test(61-18): RED - requireApproval hard-fail leg leaks the round's N*K seat reservations`
   - `9d59ebc0` — `fix(61-18): GREEN - release the round's verifier slots on the requireApproval exhaustion leg`
2. **Task 2: WR-02 — persist panel Usage with the fold; panelLanded alone closes the crash window (+ IN-01)**
   - `7fa76832` — `test(61-18): RED - crash window between the panel-landed and settlement markers re-bills the N*K panel`
   - `1fabacef` — `fix(61-18): GREEN - persist panel usage with the fold; panelLanded alone closes the crash window`
3. **Task 3: WR-06 — a parked zero-clear round emits its completion metric exactly once (+ IN-05)**
   - `8223032f` — `test(61-18): RED - a parked zero-clear tournament round re-emits its completion metric on every re-entry`
   - `d2900048` — `fix(61-18): GREEN - guard tournament zero-clear re-entry, mirroring the filter path`

**Plan metadata:** (this commit, docs: complete plan)

## Files Created/Modified

- `internal/controller/tidepool.go` — `releaseRoundVerifierSlots` shared helper (Task 1); `parkTidepoolFilterAwaitingSeamApproval` gained a `siblings` parameter and now releases the round's verifier slots
- `internal/controller/tournament.go` — CR-03 gate generalized to `panelLanded` alone; `persistTournamentPanelDecisions` takes and persists `usage`; new `usageToPersisted`/`usageFromPersisted` conversion helpers; `routeTournamentZeroClear` call moved inside the settlement guard with a bare-park fall-through
- `api/v1alpha3/task_types.go` — new `TournamentPanelUsage` type + `TaskStatus.PersistedPanelUsage` field; dead `TournamentPanelDecision.Index` removed
- `api/v1alpha3/zz_generated.deepcopy.go` — regenerated via `make generate`
- `charts/tide-crds/templates/task-crd.yaml`, `config/crd/bases/tideproject.k8s_tasks.yaml` — regenerated via `make manifests` + `make helm-crds`; both trees carry `persistedPanelUsage` and no longer carry `persistedPanelDecisions.index`, byte-consistent with each other
- `internal/controller/tidepool_filter_test.go` — `TestGenerateFilterHardFail_TournamentStrategy_RequireApproval_ReleasesSeats`
- `internal/controller/tournament_test.go` — `TestDispatchTournamentReduce_CrashWindow_PanelLandedNotSettled_NeverReDispatches`, `TestDispatchTournamentReduce_ZeroClear_ParkedReEntry_EmitsCompletionOnce`, plus the IN-05 doc-comment corrections

## Decisions Made

See `key-decisions` in frontmatter. Summary: the shared `releaseRoundVerifierSlots` extraction avoided duplicating the strategy-switch release logic across two call sites; gating the CR-03 skip on `TournamentPanelLandedUID` alone (rather than requiring both markers) is what closes the crash window, made safe by persisting usage in the SAME patch as the decisions it accompanies; and IN-01/IN-05 were folded in per the plan's explicit instruction since this plan already owns both files.

## Deviations from Plan

None — plan executed exactly as written. The plan's own `<action>` blocks anticipated the schema-scaffolding-in-RED tension (a `TournamentPanelUsage` type must exist for the RED test fixture to compile before GREEN wires the reconstruction logic); this was handled by adding the type + field + `make generate` deepcopy regen in the RED commit for Task 2, with the CRD manifest regeneration (`make manifests` + `make helm-crds`) and the dead-field removal landing together in the GREEN commit, matching the plan's "In the SAME commit, DELETE TournamentPanelDecision.Index" instruction for the GREEN step.

## Issues Encountered

- **Worktree HEAD drift at spawn time.** The worktree's HEAD was on an unrelated commit (`7b99cf54`, v1.0.10 milestone-roadmap docs) rather than the expected phase-61 wave-13 base (`ae990562`). Corrected via the mandated `git reset --hard` to the expected base commit, per the `<worktree_branch_check>` protocol (branch-name check passed first, confirming `worktree-agent-a2b17bf9d7e622e52` was a legitimate per-agent branch before resetting).
- **Local build required `make demo-fixture` first.** `go build ./...` failed on `cmd/tide-demo-init`'s `//go:embed all:fixture` directive (the gitignored fixture directory is materialized by a dedicated Makefile target). Ran `make demo-fixture` once; unrelated to this plan's diff.
- **envtest required `KUBEBUILDER_ASSETS`.** `go test ./internal/controller/ -count=1` failed at `BeforeSuite` (`fork/exec .../etcd: no such file or directory`) without the Makefile's env prefix. Ran `make setup-envtest` then exported `KUBEBUILDER_ASSETS` explicitly for the full-suite verification run.
- **The documented `project_boundary_push_test.go:685` load-race flake fired once** under all-packages-parallel load (344/345 passed). Re-ran the specific spec in isolation and it passed in 12.6s, confirming the pre-existing `layer-a-envtest-flakes-pr9`/debug13b class already logged in `.planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md` — zero overlap with this plan's diff (no boundary-push files touched).

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- All three residual gaps from 61-VERIFICATION.md (gap 2 PARTIAL, gap 6 FAILED) are now code-fixed and RED-first regression-tested. Cost-gate integrity holds on every terminal path of the tournament reduce (both exhaustion legs release reservations; a crash window settles from persisted state; a parked round counts one completion).
- Both CRD trees regenerated cleanly (`persistedPanelUsage` added, dead `index` removed, zero drift between `charts/tide-crds/` and `config/crd/bases/`).
- Full Layer A `internal/controller` suite green (344/345; the sole failure is the pre-existing, diff-unrelated `project_boundary_push_test.go:685` load-race, confirmed passing in isolation).
- `make lint` exits 0 with `0 issues.`.
- No further gap plans identified for this phase's tournament-strategy work as of this plan; ready for phase-level verification / next wave.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-06*

## Self-Check: PASSED

- FOUND: `.planning/phases/61-tournament-selection-cost-gated-opt-in/61-18-SUMMARY.md`
- FOUND: `f73b0f26` (test RED, Task 1)
- FOUND: `9d59ebc0` (fix GREEN, Task 1)
- FOUND: `7fa76832` (test RED, Task 2)
- FOUND: `1fabacef` (fix GREEN, Task 2)
- FOUND: `8223032f` (test RED, Task 3)
- FOUND: `d2900048` (fix GREEN, Task 3)
