---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 02
subsystem: infra
tags: [helm, chart-config, fail-closed-validation, tournament, dispatch]

# Dependency graph
requires:
  - phase: 58-judge-panel-at-verify-seams
    provides: VerifyPanel/VerifyPanelSeat/VerifyPanelReduce + validateVerifyPanel (reused verbatim for the K-panel sub-block)
  - phase: 59-generate-and-filter-at-planner-seams
    provides: GenerateFilterLevelDefault/ParseGenerateFilterLevelDefaults skeleton (mirrored exactly) + the chart-first no-sticky-posture config precedent
provides:
  - pkg/dispatch.TournamentLevelDefault + ParseTournamentLevelDefaults (fail-closed parser, reuses VerifyPanel/validateVerifyPanel)
  - subagent.tournament.levels.{plan,phase,milestone,project} chart block, OFF at every level, quoted "n":3, panel:null
  - --tournament-levels-json manager flag with fail-closed os.Exit(1) startup validation
  - internal/controller.PlannerReconcilerDeps.TournamentDefaults field carrying the parsed config to the reconciler
affects: [61-03, 61-04, 61-05]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Chart-first fail-closed config surface: values.yaml default -> --<x>-levels-json flag -> Parse<X>LevelDefaults (os.Exit(1) on error) -> Deps.<X>Defaults, mirrored three times now (verify/generate-filter/tournament)"
    - "hack/helm/tide-values.yaml + hack/helm/augment-tide-chart.sh are the canonical chart SOURCE — charts/tide/{values.yaml,templates/deployment.yaml} are helmify-regenerated outputs enforced reproducible by a pre-commit hook; never hand-edit the generated tree directly"

key-files:
  created:
    - pkg/dispatch/tournament_defaults.go
    - pkg/dispatch/tournament_defaults_test.go
  modified:
    - hack/helm/tide-values.yaml
    - hack/helm/augment-tide-chart.sh
    - charts/tide/values.yaml
    - charts/tide/templates/deployment.yaml
    - cmd/manager/main.go
    - internal/controller/dispatch_helpers.go

key-decisions:
  - "Shipped panel: null for all four disabled tournament levels instead of the plan's literal k:2/seats:[] placeholder — validateVerifyPanel enforces seat-count/clone checks on any present Panel regardless of Enabled, so the literal placeholder would os.Exit(1) the manager on every fresh install."
  - "Chart edits redirected to hack/helm/tide-values.yaml + hack/helm/augment-tide-chart.sh (the canonical source), not charts/tide/ directly — the chart-reproducibility pre-commit hook reverts direct edits to the helmify-generated tree."

requirements-completed: [FAN-05]

# Metrics
duration: 15min
completed: 2026-08-04
---

# Phase 61 Plan 02: Tournament Config Surface Summary

**Chart-first fail-closed tournament-selection config gate (OFF at all four levels), reusing Phase 58's VerifyPanel/validateVerifyPanel verbatim for the K-panel sub-block.**

## Performance

- **Duration:** ~15 min
- **Started:** 2026-08-04T14:03:22-04:00
- **Completed:** 2026-08-04T14:14:02-04:00
- **Tasks:** 2 completed
- **Files modified:** 8 (2 created, 6 modified)

## Accomplishments
- `pkg/dispatch.ParseTournamentLevelDefaults` — fail-closed parser reusing `VerifyPanel`/`validateVerifyPanel` verbatim; rejects unknown levels, sub-floor N, enabled-without-panel, and malformed panels (cloned/mismatched seats), all via a green table test
- `subagent.tournament.levels.{plan,phase,milestone,project}` chart block shipped OFF everywhere with the quoted-`"n"` Norway-problem discipline preserved
- `--tournament-levels-json` manager flag with the same fail-closed `os.Exit(1)` startup validation shape as `--verify-levels-json`/`--generate-filter-levels-json`
- `Deps.TournamentDefaults` threaded onto `PlannerReconcilerDeps`, ready for the reduce dispatch (61-03) and trigger (61-05) to consume

## Task Commits

Each task was committed atomically (Task 1 is TDD — test then implementation):

1. **Task 1: tournament_defaults.go RED** - `8daf5e34` (test)
2. **Task 1: tournament_defaults.go GREEN** - `539649ab` (feat)
3. **Task 2: Chart block + manager flag + Deps threading** - `9c4497f8` (feat)

**Plan metadata:** pending (this commit)

## Files Created/Modified
- `pkg/dispatch/tournament_defaults.go` - `TournamentLevelDefault{Enabled,N,Panel}` + `ParseTournamentLevelDefaults` fail-closed parser
- `pkg/dispatch/tournament_defaults_test.go` - table-driven test covering every behavior-block case
- `hack/helm/tide-values.yaml` - canonical source for the `subagent.tournament.levels.*` block
- `hack/helm/augment-tide-chart.sh` - `ARGS61` idempotent injection block for `--tournament-levels-json`
- `charts/tide/values.yaml`, `charts/tide/templates/deployment.yaml` - regenerated via `make helm` from the two source files above
- `cmd/manager/main.go` - flag decl, fail-closed parse, `TournamentDefaults` assignment onto `plannerDeps`
- `internal/controller/dispatch_helpers.go` - `Deps.TournamentDefaults map[string]pkgdispatch.TournamentLevelDefault` field

## Decisions Made
- **Panel validation applies regardless of `Enabled`** (mirrors the existing `N` "inert but well-formed" doctrine) — this is a deliberate carry-forward of `verify_defaults.go`'s convention, not a new design choice, but it has a real consequence for chart defaults (see Deviations).
- **Chart defaults ship `panel: null`, not a `k:2/seats:[]` stub** — see Deviations below for the full reasoning; this keeps `enabled: false` genuinely safe (parses cleanly) rather than merely documented-as-safe.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Chart default `panel:{k:2,seats:[]}` would crash the manager at startup**
- **Found during:** Task 2 (chart block authoring), before commit — caught by directly invoking the parser against the exact JSON the chart would render, per "observe first."
- **Issue:** The plan's literal instruction was to ship `panel: {k: 2, seats: [], reduce: {...}}` for all four disabled levels, with a comment claiming "seats: [] is a placeholder... enabled: false ships safe." But `ParseTournamentLevelDefaults` calls `validateVerifyPanel` whenever `Panel != nil`, **regardless of `Enabled`** (this mirrors the codebase's own established doctrine that a disabled level's config is still validated to catch typos, `generate_filter_defaults.go`'s "N is inert but must still validate" comment). `validateVerifyPanel` rejects a `k:2` panel with 0 seats (`"requires exactly 2 seats, got 0"`) unconditionally. Shipping this literally would `os.Exit(1)` the manager on every fresh install with default chart values — the opposite of "OFF and safe."
- **Fix:** Shipped `panel: null` (omitted) for all four disabled tournament levels instead, mirroring the existing `subagent.verify.levels.{plan,phase,milestone,project}` precedent (only the enabled `task` level declares a panel there too). Updated the values.yaml comment to describe the actual behavior: an operator enabling a level must ALSO add a full `{k, seats, reduce}` panel block; omitting it hits the D-03 "enabled tournament MUST declare its K-panel" error directly.
- **Files modified:** `hack/helm/tide-values.yaml` (canonical source), `charts/tide/values.yaml` (regenerated)
- **Verification:** Ran the shipped default JSON (`{"milestone":{"enabled":false,"n":3,"panel":null},...}`) through `ParseTournamentLevelDefaults` directly — `nil` error (was a hard `os.Exit(1)`-triggering error before the fix). `helm template charts/tide` renders clean; `go build` passes.
- **Committed in:** `9c4497f8` (Task 2 commit)

**2. [Rule 3 - Blocking] Direct edits to `charts/tide/` reverted by the chart-reproducibility pre-commit hook**
- **Found during:** Task 2, first commit attempt — the `chart-reproducibility` pre-commit hook ran `make helm` and reported the working tree drifted from a fresh regeneration, reverting my direct edits to `charts/tide/values.yaml` and `charts/tide/templates/deployment.yaml`.
- **Issue:** Those two files are helmify-regenerated outputs, not the canonical chart source (per the header comment in `charts/tide/values.yaml` itself: "the `make helm-controller` target generates charts/tide/ via helmify, then copies THIS file over" — the real "THIS file" is `hack/helm/tide-values.yaml`). Similarly, `templates/deployment.yaml`'s injected arg blocks are idempotently re-applied by a Python script embedded in `hack/helm/augment-tide-chart.sh`, keyed on `# phaseNN-*-injected` marker comments.
- **Fix:** Applied the identical values.yaml block to `hack/helm/tide-values.yaml`, and added a new `ARGS61_MARKER`/`ARGS61_BLOCK` idempotent injection (mirroring the existing `ARGS59` generate-filter block) to `hack/helm/augment-tide-chart.sh`, anchored after the `phase59-generate-filter-args-injected` marker. Ran `make helm` to regenerate `charts/`.
- **Files modified:** `hack/helm/tide-values.yaml`, `hack/helm/augment-tide-chart.sh`, `charts/tide/values.yaml`, `charts/tide/templates/deployment.yaml`
- **Verification:** `make helm` run twice produces zero further diff (idempotent); `make verify-chart-reproducible` passes; the pre-commit hook passed clean on the actual commit.
- **Committed in:** `9c4497f8` (Task 2 commit)

---

**Total deviations:** 2 auto-fixed (1 bug, 1 blocking)
**Impact on plan:** Both fixes were necessary to make the plan's own must-have truth ("Tournament is OFF by default... in the shipped chart") actually hold at runtime, and to get any commit to land at all given the repo's chart-reproducibility gate. No scope creep — same files, same shapes, corrected data/routing only.

## Issues Encountered
None beyond the two deviations above.

## User Setup Required
None - no external service configuration required. The tournament tier remains OFF until an operator explicitly sets `enabled: true` and supplies a real `panel` block at a level (via `--set` or a values override).

## Next Phase Readiness
- `Deps.TournamentDefaults` is populated and ready for 61-03 (reduce dispatch) and 61-05 (trigger) to consume.
- `pkg/dispatch.TournamentLevelDefault`/`ParseTournamentLevelDefaults` are stable, tested building blocks for the tournament request/trigger surface landing in later plans of this phase.
- No blockers.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-04*

## Self-Check: PASSED

All 9 declared files confirmed present on disk; all 4 commit hashes
(`8daf5e34`, `539649ab`, `9c4497f8`, `f8bb8106`) confirmed present in
`git log --oneline --all`.
