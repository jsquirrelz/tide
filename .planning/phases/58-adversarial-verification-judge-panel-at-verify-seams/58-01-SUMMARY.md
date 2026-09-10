---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
plan: 01
subsystem: verification
tags: [go, chart-config, gate-decision, fail-closed-validation, reduce]

# Dependency graph
requires:
  - phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
    provides: "D-13 incremental-reservation pattern precedent (referenced, not consumed this plan); pkgdispatch.GateDecision/Verdict wire schema"
  - phase: 51-the-task-loop
    provides: "hasDeterministicFailure dominance precedent, verifier dispatch/consume pair this phase's Wave 2-3 will extend"
provides:
  - "VerifyPanel/VerifyPanelSeat/VerifyPanelReduce schema on pkg/dispatch.LevelVerifyDefault, parsed + fail-closed-validated by the EXISTING ParseVerifyLevelDefaults"
  - "reduceGateDecisions(decisions, strategy, minSuccess) — deterministic K->1 GateDecision fold (dominance|quorum), findings always unioned"
  - "additive subagent.verify.levels.task.panel chart surface (k:1, seats:[], reduce:{strategy:dominance,minSuccess:1})"
affects: [58-02, 58-03, 58-04, "verify-seam dispatch/consume wiring", "K-judge panel dispatch plans"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Fail-closed chart-config validation: unknown/malformed/out-of-range panel values are rejected with the level + offending value named, never silently dropped or clamped"
    - "Findings-union-on-every-branch reduce: mergePanel always sets Findings=unionFindings(all K), so a dissenting seat's evidence survives convergence"
    - "verify_panel.go kept structurally separate from tidepool.go — opinion-converging (K judges, one artifact) vs product-diverging (K siblings, one winning branch) are different mechanisms even though dominance/quorum vote logic is shared in spirit"

key-files:
  created:
    - internal/controller/verify_panel.go
    - internal/controller/verify_panel_test.go
  modified:
    - pkg/dispatch/verify_defaults.go
    - pkg/dispatch/verify_defaults_test.go
    - hack/helm/tide-values.yaml
    - charts/tide/values.yaml

key-decisions:
  - "Panel config is chart-only operator posture (Assumption A2), riding the EXISTING --verify-levels-json -> ParseVerifyLevelDefaults path — no new manager flag/env, no CRD-tier override this plan"
  - "k=1 (or absent panel) is byte-identical to today's single-verifier behavior (Assumption A3) — purely additive"
  - "Reduce strategy enum is exactly dominance|quorum (Assumption A4) — deliberately distinct from Phase 56's ReduceSpec quorum|judge enum, a structurally different mechanism"
  - "maxVerifyPanelSeats=7 compiled ceiling (DoS/OOM guard, T-58-03), mirroring fanout.defaults.maxShape's discipline"

patterns-established:
  - "verify_panel.go file-header-as-design-doc convention (mirrors tidepool.go), explicitly documenting WHY this reduce is structurally separate from tidepool's fan-out"

requirements-completed: [FAN-03]

# Metrics
duration: 35min
completed: 2026-08-01
---

# Phase 58 Plan 01: Panel Config Schema + Reduce Primitive Summary

**VerifyPanel chart schema (k/seats/reduce) with fail-closed validation, plus a pure `reduceGateDecisions` K->1 fold that unions findings across every branch — the two self-contained contracts Waves 2-3's dispatch/consume wiring build against.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-08-01T16:22:11Z
- **Completed:** 2026-08-01T16:49:38Z
- **Tasks:** 2 completed
- **Files modified:** 6 (2 created, 4 modified)

## Accomplishments
- `pkg/dispatch.VerifyPanel`/`VerifyPanelSeat`/`VerifyPanelReduce` types land on `LevelVerifyDefault.Panel`, validated fail-closed inside the existing `ParseVerifyLevelDefaults` per-level loop — k range, k>1 seat-count/identity, reduce.strategy enum, and reduce.minSuccess range are all rejected with the level + offending value named.
- `internal/controller/reduceGateDecisions` folds K `GateDecision`s into one under `dominance` (any BLOCKED wins, REPAIRABLE beats APPROVED) or `quorum` (>= minSuccess APPROVED -> APPROVED, else worst verdict present) — both branches always union `Findings` across all K, so a dissenting judge's evidence survives convergence.
- `hack/helm/tide-values.yaml` (the canonical source `make helm` copies over `charts/tide/values.yaml`) gains an additive `subagent.verify.levels.task.panel` block; `helm template` renders `"panel"` inside the existing `--verify-levels-json` value with zero new manager wiring.

## Task Commits

Each task was committed atomically (TDD: test -> feat, plus one lint fixup):

1. **Task 1: Panel config schema + fail-closed validation + chart surface**
   - `e95595fc` test: failing tests for VerifyPanel schema + validation
   - `2906a7f0` feat: VerifyPanel schema + validation + chart surface
   - `60babe3f` fix: wrap over-long error string to satisfy `make lint` (lll)
2. **Task 2: reduceGateDecisions — deterministic K->1 fold with findings union**
   - `b4dd7848` test: failing tests for reduceGateDecisions K->1 fold
   - `06c9c633` feat: reduceGateDecisions K->1 panel fold

**Plan metadata:** (this commit, docs: complete plan)

## Files Created/Modified
- `pkg/dispatch/verify_defaults.go` - `VerifyPanel`/`VerifyPanelSeat`/`VerifyPanelReduce` types, `maxVerifyPanelSeats=7`, `validateVerifyPanel`/`allSeatsIdentical` helpers wired into `ParseVerifyLevelDefaults`
- `pkg/dispatch/verify_defaults_test.go` - 9 new subtests covering absent/k=1/out-of-range/seat-mismatch/identical-seats/bad-strategy/bad-minSuccess/malformed-type
- `internal/controller/verify_panel.go` - `reduceGateDecisions`, `dominanceVerdict`, `quorumVerdict`, `worstVerdict`, `mergePanel`, `summarizePanel`, `unionFindings`
- `internal/controller/verify_panel_test.go` - 7 named-scenario `*testing.T` tests (dominance/quorum/findings-union/unknown-strategy/empty-decisions)
- `hack/helm/tide-values.yaml` / `charts/tide/values.yaml` - additive `panel:` block under `subagent.verify.levels.task`

## Decisions Made
- Chart-only config (A2), k=1-degenerate-default (A3), and the dominance|quorum enum distinct from tidepool's quorum|judge (A4) — all three were pre-resolved by the plan's frontmatter/objective per RESEARCH's Assumptions Log; no new decision surfaced during execution.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Edited `hack/helm/tide-values.yaml`, not `charts/tide/values.yaml`, as the chart's true source of truth**
- **Found during:** Task 1 (chart panel block) — the pre-commit `chart-reproducibility` hook regenerated `charts/tide/values.yaml` from `hack/helm/tide-values.yaml` via `make helm`, silently reverting my first edit to the generated file (25 lines dropped).
- **Issue:** `charts/tide/values.yaml`'s own header states it is "hand-maintained," but `make helm-controller`'s `augment-tide-chart.sh` step actually copies `hack/helm/tide-values.yaml` OVER it on every regeneration — the generated file is not itself the source.
- **Fix:** Applied the identical `panel:` block edit to `hack/helm/tide-values.yaml`, then ran `make helm` to regenerate `charts/tide/values.yaml` from it, and confirmed `make verify-chart-reproducible` passes.
- **Files modified:** `hack/helm/tide-values.yaml`, `charts/tide/values.yaml` (both committed together)
- **Verification:** `make verify-chart-reproducible` exits 0; `helm template ./charts/tide` renders `"panel"` in `--verify-levels-json`
- **Committed in:** `2906a7f0` (Task 1 commit)

**2. [Rule 1 - Bug] Wrapped an over-long error string flagged by `make lint`'s `lll` check**
- **Found during:** Task 1 verification — the phase's own ci.yaml-only `make lint` gate (wired into this plan's `<verification>` block per the standing v1.0.8/v1.0.9 lesson) caught a 140-character line in the seats-identical validation error.
- **Issue:** `validateVerifyPanel`'s byte-identical-seats error message exceeded golangci-lint's 120-char `lll` limit.
- **Fix:** Split the format string across two lines with Go string concatenation; message text unchanged.
- **Files modified:** `pkg/dispatch/verify_defaults.go`
- **Verification:** `./bin/golangci-lint run ./pkg/dispatch/... ./internal/controller/...` -> 0 issues; full `make lint` -> 0 issues; `go test ./pkg/dispatch/... -run TestParseVerifyLevelDefaults` still green
- **Committed in:** `60babe3f`

---

**Total deviations:** 2 auto-fixed (1 blocking chart-source correction, 1 lint bug fix)
**Impact on plan:** Both fixes were required for the plan's own acceptance criteria (chart reproducibility, `make lint` clean) to actually pass. No scope creep — no new functionality added beyond what Tasks 1-2 specified.

## Issues Encountered
- `go build ./...` fails at `cmd/tide-demo-init` on a missing embedded `fixture` directory — confirmed pre-existing and unrelated to this plan's diff (zero files touched by either task; `go build ./pkg/... ./internal/... ./cmd/manager/... ./cmd/tide-reporter/...` is clean). Not fixed (out of scope per the deviation rules' scope boundary — no plan file touches `cmd/tide-demo-init`).
- Local envtest run required `KUBEBUILDER_ASSETS` pointed at an absolute path after `make setup-envtest` (a relative path from command substitution failed to resolve inside the harness's per-call cwd reset) — not a code defect, just local-environment plumbing; documented here for the next executor in this worktree.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- `pkg/dispatch.VerifyPanel`/`VerifyPanelSeat`/`VerifyPanelReduce` and `internal/controller.reduceGateDecisions` are both tested, validated, self-contained contracts ready for Waves 2-3 to wire into `dispatchVerifier`/`handleVerifierCompletion` (K-Job dispatch, seat-aware envelope reading, concurrency-cap coordination) without any schema or vote-logic risk remaining.
- No blockers. Full `internal/controller` suite (321 specs, envtest) and `pkg/dispatch` suite both green; `make lint` and `make verify-chart-reproducible` both clean.

## Self-Check: PASSED

All 7 created/modified files confirmed present on disk; all 6 commits (5 task
commits + this SUMMARY commit) confirmed present in `git log --oneline --all`.
