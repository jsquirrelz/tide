---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 15
subsystem: infra
tags: [tournament, tidepool, budget, verification-loop, vendor-gate]

# Dependency graph
requires:
  - phase: 61-tournament-selection-cost-gated-opt-in
    provides: "61-12 (settlement/release), 61-13 (TournamentPanelLandedUID durable marker), 61-14 (discriminator + prompt channel) — dispatchTournamentReduce's zero-clear branch and resolveTournamentPanelSeats this plan edits"
provides:
  - "A zero-clear tournament round routes straight to the onExhaustion terminal (routeTournamentZeroClear) — never a silent filter-round regeneration (WR-01 closed)"
  - "resolveTournamentPanelSeats' degenerate branch (Panel nil or K<=1) resolves a real vendor/model via the same fallback the K>1 branch uses, so the per-seat vendor gate always runs (WR-02 closed)"
affects: [61-tournament-selection-cost-gated-opt-in]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "A reduce strategy with no regeneration lap (tournament) gets its OWN zero-clear router (routeTournamentZeroClear) that reuses the shared seam-resolution preamble (resolveRungWinnerParent + rungSeamPointers) and the shared onExhaustion terminal (exhaustFilterZeroClear) but skips the MaxIterations/iteration gate entirely — never routed through the regen-capable router (routeFilterZeroClear) that OTHER strategies share."
    - "A degenerate (K<=1) panel seat resolves its vendor/model via the SAME fallback chain (resolveVerifierVendor/resolveVerifierModel) a real K>1 panel's seats use, computed unconditionally before the branch — never a bare zero-value struct that a downstream vendor-skip (distinctSeatVendors) can silently swallow."

key-files:
  created: []
  modified:
    - internal/controller/tournament.go
    - internal/controller/tournament_test.go

key-decisions:
  - "Tournament has no regeneration lap at all — a zero-clear round always escalates on the FIRST occurrence (mirroring phase/milestone/project's hardcoded maxIterations:0 clamp), even when the seam's own rung-level policy (e.g. plan's default MaxIterations=1) would otherwise permit a bounded re-run. Re-running the tournament's own N*(1+K)+1 shape automatically would itself be an unbudgeted cost; silently substituting a cheaper filter round instead is the exact shape-degrade WR-01 exists to close."
  - "routeFilterZeroClear and triggerFilterRegeneration are left byte-unchanged — the fix lives entirely in a new tournament.go-local router (routeTournamentZeroClear), not a shared-file behavior change."
  - "The degenerate seat's fallback vendor/model resolution is unconditional (computed before the nil/K<=1 branch check), matching the plan's literal fix shape rather than resolving lazily only inside the branch."

patterns-established:
  - "Pattern: strategy-specific zero-clear routing — a reduce strategy that has no regeneration semantics gets its own thin router function that reuses the shared seam-resolution + onExhaustion-terminal helpers but never touches the shared regen-capable router other strategies use."

requirements-completed: [FAN-05]

# Metrics
duration: ~25min
completed: 2026-08-05
---

# Phase 61 Plan 15: Tournament Zero-Clear Routing + Degenerate Seat Vendor Resolution Summary

**Closed WR-01 (a zero-clear tournament round no longer silently regenerates as an unopted filter round) and WR-02 (the degenerate tournament panel seat now resolves a real vendor/model so the per-seat vendor gate runs), both RED-first with regressions that failed against unmodified source.**

## Performance

- **Duration:** ~25 min (commit span 03:17:48–03:22:30 UTC-4 for the 4 task commits; reading/design preceded the first commit)
- **Started:** 2026-08-05T03:17:48-04:00 (first RED commit)
- **Completed:** 2026-08-05T03:22:30-04:00 (final GREEN commit)
- **Tasks:** 2
- **Files modified:** 2

## Accomplishments

- **WR-01 closed:** `dispatchTournamentReduce`'s zero-clear branch (`ranked==0`) now calls a new `routeTournamentZeroClear` instead of `routeFilterZeroClear`. The new router mirrors `routeFilterZeroClear`'s seam-resolution preamble (`resolveRungWinnerParent` + `rungSeamPointers`) and its `emitMetrics(true)` call, but skips straight past the `MaxIterations`/iteration gate and calls `exhaustFilterZeroClear` directly — a tournament round never fires `triggerFilterRegeneration`'s hard-coded `Reduce{Strategy: filter}` + `generate-filter/` seed. `routeFilterZeroClear` / `triggerFilterRegeneration` themselves are byte-unchanged; the generate-and-filter regen path is fully untouched.
- **WR-02 closed:** `resolveTournamentPanelSeats`' degenerate branch (`Panel == nil || Panel.K <= 1`) now returns `[]pkgdispatch.VerifyPanelSeat{{Vendor: resolveVerifierVendor(...), Model: resolveVerifierModel(...)}}` — the SAME fallback resolution the `K>1` branch already applies per-seat — instead of the bare zero-value `VerifyPanelSeat{}`. `distinctSeatVendors` now sees a real (non-empty) vendor for the degenerate seat, so `dispatchTournamentPanel`'s per-seat vendor gate actually runs against it. A genuinely-unconfigured vendor still parks fail-closed at the existing gate — this fix removes a silent skip, not a hard-coded default.

## Task Commits

Each task was committed atomically, RED-first:

1. **Task 1: WR-01 — zero-clear tournament round routes to onExhaustion**
   - `62649a89` `test(61-15): RED - tournament zero-clear silently regenerates as a filter round`
   - `2a73c8c4` `fix(61-15): GREEN - tournament zero-clear routes to onExhaustion, no filter regen`
2. **Task 2: WR-02 — degenerate tournament panel seat resolves vendor/model**
   - `9682c6d7` `test(61-15): RED - degenerate tournament panel seat dispatches with empty vendor/model`
   - `275c2b34` `fix(61-15): GREEN - degenerate tournament seat resolves vendor/model like the K>1 branch`

_Note: TDD gate sequence verified — each RED commit's test fails against the prior GREEN state (or unmodified source for Task 1), and the following GREEN commit's `go test ./internal/controller/ -run 'Tournament'` runs clean._

## Files Created/Modified

- `internal/controller/tournament.go` — added `routeTournamentZeroClear` (Task 1); rewrote `resolveTournamentPanelSeats`' degenerate branch to resolve a real vendor/model unconditionally (Task 2); updated `dispatchTournamentReduce`'s doc comment and zero-clear branch call site.
- `internal/controller/tournament_test.go` — added `TestTournamentZeroClearRouting_PlanSeam_NeverRegeneratesAsFilterRound` (WR-01 regression, plan-rung seam with a real bounded lap available); added `TestResolveTournamentPanelSeats_DegenerateBranch_ResolvesRealVendorModel` and `TestResolveTournamentPanelSeats_DegenerateBranch_VendorGateRunsOnRealVendor` (WR-02 regressions); replaced the stale "out of scope" comment above the zero-clear test section with a reference to the new WR-01 regression.

## Decisions Made

- **Tournament gets NO regeneration lap, ever** — even on a seam whose rung-level `MaxIterations` policy would otherwise permit one (e.g. plan's default `MaxIterations=1`). A zero-clear round escalates on the very first occurrence, exactly like phase/milestone/project's hardcoded `maxIterations:0` clamp. Rationale: re-running the tournament's own `N*(1+K)+1` shape automatically is itself an unbudgeted cost the operator never opted into; silently substituting a cheaper filter round in its place (the pre-fix behavior) is the exact undocumented shape-degrade D-12 exists to forbid. If a future strategy-preserving tournament regen is ever wanted, it is a separate, deliberately scoped change (documented in the plan and in `routeTournamentZeroClear`'s doc comment, not attempted here).
- **`routeFilterZeroClear` / `triggerFilterRegeneration` stay byte-unchanged** — the fix is a new, tournament-only router, not a shared-file behavior change. This keeps the filter path's own regen semantics completely unaffected and auditable independently (its own test suite passes unmodified).
- **The degenerate seat's fallback vendor/model resolution is computed unconditionally** (before the nil/K<=1 check), matching the K>1 branch's own resolution shape and the plan's literal fix instruction — not a lazy resolve inside the branch.

## Deviations from Plan

None — plan executed exactly as written. Both fixes landed in the exact files/functions the plan specified (`internal/controller/tournament.go` + `internal/controller/tournament_test.go`), RED-first, with `routeFilterZeroClear`/`triggerFilterRegeneration` left untouched as instructed.

## Issues Encountered

- **Worktree cwd-drift (self-corrected, no code impact):** partway through verification, a `Bash` call using `cd /Users/justinsearles/Projects/tide && ...` silently drifted the shell's working directory out of the worktree (`.claude/worktrees/agent-a9442504fd3995577`) into the main repo checkout, per the known Claude Code worktree hazard (#3097). This caused one round of `go build`/`go test`/`git status` to run against the main repo's tree (which showed as clean, masking the fact that the edits — made correctly via the `Edit` tool with absolute worktree paths — had not yet been verified). Caught immediately via the pre-commit cwd-drift assertion protocol (`git rev-parse --show-toplevel` mismatch check), corrected by re-deriving `WT_ROOT` from the git worktree's `gsd-spawn-toplevel` sentinel and never `cd`-ing to the bare repo path again. No source files were affected — the drift was isolated to shell verification commands, and all subsequent build/vet/test/commit operations were re-run and confirmed correct from the worktree root.
- **`go test ./internal/controller/...` (full package, no `-run` filter) fails at `[BeforeSuite]`** with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory` — the Ginkgo envtest suite (`TestControllers`) requires kubebuilder envtest binaries (`etcd`, `kube-apiserver`) that are not installed on this host. This is a pre-existing environmental limitation, unrelated to this plan's diff (confirmed: the two modified files are pure unit-tested Go, and `go test ./internal/controller/ -run 'Tournament'` — which covers every test this plan touches — runs clean via the fake client, no envtest dependency). Not fixed (out of scope; `setup-envtest` binary installation is a local toolchain concern, not a code defect).
- **`golangci-lint` binary not present on this host** — could not run the lint gate locally. `go build ./internal/... ./pkg/...` and `go vet ./internal/controller/...` both ran clean. No new integer range loops were introduced by this diff (both touched loops — the pre-existing `for i := 0; i < panel.K; i++` in the K>1 branch — were left byte-unchanged), so the `for x := range n` modernize finding class the orchestrator flagged in wave 10 does not apply here.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- WR-01 and WR-02 (61-VERIFICATION.md gap 6 and gap 7, both `partial`) are closed by this plan. The remaining open gaps from 61-VERIFICATION.md (Defect A git_writer.go phantom-branch, Defect B dispatchPlanVerifier unreachable, CR-01 settlement — already closed by 61-12 per this plan's `depends_on`, CR-02/CR-03/CR-04, WR-03, WR-04) are out of this plan's declared scope and are tracked separately per the verification report's own gap-closure grouping.
- Full `Tournament`-scoped unit suite (46 tests) is green; `go build ./...` (minus the pre-existing, unrelated `cmd/tide-demo-init` embed-pattern issue) and `go vet ./internal/controller/...` are clean.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-05*

## Self-Check: PASSED

- FOUND: internal/controller/tournament.go
- FOUND: internal/controller/tournament_test.go
- FOUND: commit 62649a89 (test RED, Task 1)
- FOUND: commit 2a73c8c4 (fix GREEN, Task 1)
- FOUND: commit 9682c6d7 (test RED, Task 2)
- FOUND: commit 275c2b34 (fix GREEN, Task 2)
