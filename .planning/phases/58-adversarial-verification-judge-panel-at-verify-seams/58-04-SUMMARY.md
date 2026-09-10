---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
plan: 04
subsystem: verification
tags: [go, k8s-jobs, verifier-consume, reduce, gate-decision]

# Dependency graph
requires:
  - phase: 58-01
    provides: "reduceGateDecisions(decisions, strategy, minSuccess) — deterministic K->1 GateDecision fold, findings always unioned"
  - phase: 58-02
    provides: "podjob.ReadVerifierPanelOut + ErrPanelSeatsIncomplete — seat-aware K-envelope reader"
  - phase: 58-03
    provides: "dispatchVerifyPanel — K seat Jobs named verifierJobName+\"-seatN\", stamped owner.LabelVerifySeat"
provides:
  - "checkVerifyingPanelState — the K>1 counterpart to checkVerifyingState's single-Job lookup, gating on ALL K seats terminal before consuming (internal/controller/task_controller.go)"
  - "readVerifierPanelEnvelopes + handleVerifierCompletion's K>1 branch — reads all K seat verdicts and reduces to ONE GateDecision BEFORE the unchanged ClassifyVerdict switch (internal/controller/task_controller.go)"
affects: [58-05-kind-mechanics-lap, 58-06-billable-proof]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "New-branch-before-old-code byte-identical guarantee (58-03 precedent, applied to the consume side): checkVerifyingState's K>1 branch is an early return before the untouched k<=1 tail; handleVerifierCompletion's K>1 branch computes `out` in an if/else, then both paths converge into the SAME unchanged nil-guard+marshal+ClassifyVerdict tail — never a second ClassifyVerdict call site"
    - "Zero-seat-Jobs / not-all-terminal is an ordinary requeue, never a partial reduce — mirrors computeTidepoolReadiness's (tidepool.go) discipline at the Job-list level instead of the Task-CR level"
    - "A representative terminal seat Job (not the full K set) is sufficient for span parenting / synthesizeNoEnvelopeOut's base envelope metadata — the real K-seat verdict data comes from the independent readVerifierPanelEnvelopes read, never from that one Job's own termination message"

key-files:
  created: []
  modified:
    - internal/controller/task_controller.go
    - internal/controller/task_verify_loop_test.go

key-decisions:
  - "checkVerifyingState resolves K directly from r.Deps.VerifyDefaults.Levels[\"task\"].Panel (chart-only, zero API calls) rather than via resolveVerifyPanelSeats — the gate only needs a seat COUNT to decide which Job-lookup shape to run, not the seats' resolved vendor/model/lens (that's dispatchVerifier's own concern)"
  - "handleVerifierCompletion's K>1 and k<=1 branches share ONE nil-guard+marshal+ClassifyVerdict tail (an if/else computing `out`, not two independent early-return code paths) — required by the plan's explicit 'do not add a second ClassifyVerdict call site' constraint, which differs from dispatchVerifier's own early-return-before-original-code shape (58-03) because that function has no analogous single-chokepoint requirement"
  - "An ErrPanelSeatsIncomplete from readVerifierPanelEnvelopes requeues fail-open-to-retry (never halts) even though checkVerifyingState's own all-K-terminal gate should normally prevent this call from ever seeing an incomplete panel — defense-in-depth against the reader's own notion of 'terminal' (Pod termination messages) lagging the Job-terminal check"

patterns-established:
  - "dispatchPanelToVerifying + completeSeatJob + panelMapEnvReader (task_verify_loop_test.go) — reusable test fixtures for any future K-seat consume-side spec, mirroring 58-03's dispatchK3Panel/panelK3TestConfig precedent on the consume side"

requirements-completed: [FAN-03]

# Metrics
duration: ~35min
completed: 2026-08-01
---

# Phase 58 Plan 04: Panel-Aware checkVerifyingState + handleVerifierCompletion Read+Reduce Summary

**The verifying-state gate now waits for all K judge-panel seats before consuming, and handleVerifierCompletion folds K seat verdicts into ONE GateDecision that runs through the exact same, unmodified ClassifyVerdict switch every k<=1 verification has always used — so a dissenting seat's gate-command blocker still dominates via the pre-existing hasDeterministicFailure re-check.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-08-01T18:16:00Z (approx)
- **Completed:** 2026-08-01T18:39:51Z
- **Tasks:** 2 completed
- **Files modified:** 2 (1 source file, 1 test file)

## Accomplishments
- `checkVerifyingState` gained a K>1 branch (`checkVerifyingPanelState`) that lists the panel's seat Jobs by the `verifierJobName+"-seat"` prefix and gates on ALL K being terminal — a 2-of-3-terminal panel requeues without consuming (never a partial reduce), zero seat Jobs retries `dispatchVerifier` (idempotent), and only an all-K-terminal panel proceeds to `handleVerifierCompletion`.
- `handleVerifierCompletion` gained a K>1 branch that reads all K seat verdicts via a new `readVerifierPanelEnvelopes` helper (interface-assertion to `podjob.ReadVerifierPanelOut`, falling back to a single-read wrapped as a one-element slice for readers that don't implement it), folds them via `reduceGateDecisions`, and hands the single reduced `GateDecision` to the **exact same, byte-unmodified** nil-guard + marshal + `ClassifyVerdict` switch the k<=1 path has always run — exactly one `ClassifyVerdict` call site remains in the function (grep-verified).
- The reduced decision's unioned `Findings` (58-01) preserve a dissenting seat's gate-command blocker Finding through convergence, so the pre-existing `hasDeterministicFailure` re-check still routes a majority-APPROVED-but-one-blocked panel through `repairOrHalt` — no new dominance code needed on the consume side.
- The k<=1 (no panel) path is behavior-byte-identical on both functions: same Job lookup, same envelope read, same error messages, same halt reasons.

## Task Commits

Each task was committed atomically (TDD: test -> feat):

1. **Task 1: Panel-aware checkVerifyingState — all-K-terminal gate**
   - `bda7cbb1` test: failing tests for panel-aware checkVerifyingState all-K-terminal gate
   - `4e858845` feat: panel-aware checkVerifyingState all-K-terminal gate
2. **Task 2: handleVerifierCompletion read-K + reduce -> unchanged ClassifyVerdict**
   - `dcb4374f` test: failing tests for handleVerifierCompletion panel read+reduce
   - `31bb0bd1` feat: handleVerifierCompletion read-K + reduce -> unchanged ClassifyVerdict

**Plan metadata:** (this commit, docs: complete plan)

## Files Created/Modified
- `internal/controller/task_controller.go` - `checkVerifyingPanelState` (new), `checkVerifyingState`'s new K>1 branch point, `verifierPanelEnvelopeReader` interface + `readVerifierPanelEnvelopes` (new), `handleVerifierCompletion`'s new K>1 `out`-computation branch sharing the unchanged classification tail
- `internal/controller/task_verify_loop_test.go` - 9 new Ginkgo specs under a `VerifyPanelConsume`-focus-token Describe (4 for checkVerifyingState, 5 for handleVerifierCompletion), plus reusable fixtures `dispatchPanelToVerifying`, `completeSeatJob`, `panelMapEnvReader`

## Decisions Made
- `checkVerifyingState` resolves K straight from the chart-config Panel field (no project/vendor resolution needed) — the gate only needs a seat count, not the seats' resolved identities.
- `handleVerifierCompletion`'s K>1 and k<=1 branches share ONE classification tail via an if/else computing `out`, rather than dispatchVerifier's own early-return-before-original-code shape (58-03) — required by the plan's explicit "no second ClassifyVerdict call site" constraint.
- `ErrPanelSeatsIncomplete` requeues even though checkVerifyingState's own gate should normally prevent it from firing — kept as defense-in-depth against the reader's Pod-termination-message notion of "terminal" lagging the Job-terminal check.

## Deviations from Plan

None - plan executed exactly as written. Both tasks matched their `must_haves` and `acceptance_criteria` exactly.

## Issues Encountered

- **Pre-existing, tracked `project_boundary_push_test.go:685` envtest flake** — the full unfocused `go test ./internal/controller/...` run (334/335 passed) hit the SAME single spec (`ProjectReconciler — boundary-push bounded auto-retry (debug #13b) / Test 9`) already logged in this phase's `deferred-items.md` (item 2, surfaced during plan 58-03) and carried forward in `.planning/PROJECT.md`'s Phase 57.1 close note. Confirmed zero diff overlap: `git diff --stat 0c56bf9c HEAD -- internal/controller/project_boundary_push.go internal/controller/project_boundary_push_test.go` is empty. Not fixed (out of scope, pre-existing, already tracked — not re-logged to `deferred-items.md` since it's the identical already-documented flake). This plan's own targeted verification (`--ginkgo.focus 'VerifyPanelConsume'`, 9/9 green) and the full package minus this one unrelated spec are both green.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The whole K-judge panel mechanism (dispatch from 58-03, consume+reduce from this plan) is wired end-to-end in Go: `checkVerifyingState`/`handleVerifierCompletion` are panel-aware, `dispatchVerifyPanel`/`reduceGateDecisions`/`ReadVerifierPanelOut` are all consumed correctly, and the k<=1 path is unregressed.
- Plan 58-05 (the cheap-tier kind mechanics lap) can now drive a real K=3 stub judge panel through the FULL dispatch->consume->reduce cycle on a live cluster at zero spend — this plan's `checkVerifyingPanelState`/`handleVerifierCompletion` panel branch is exactly what that lap will exercise via `checkVerifyingState`'s reconcile loop.
- No blockers. `go test ./internal/controller/... -v -args --ginkgo.focus 'VerifyPanelConsume'` (9/9), the full `go test ./internal/controller/...` package (334/335, the 1 failure is the pre-existing unrelated flake above), and `make lint` (0 issues) are all green.

## Self-Check: PASSED

Both modified files (`internal/controller/task_controller.go`,
`internal/controller/task_verify_loop_test.go`) confirmed present on disk.
All 4 task commits (`bda7cbb1`, `4e858845`, `dcb4374f`, `31bb0bd1`) confirmed
present in `git log --oneline --all`. `grep -c "pkgdispatch.ClassifyVerdict("
internal/controller/task_controller.go` returns exactly `1`.

---
*Phase: 58-adversarial-verification-judge-panel-at-verify-seams*
*Completed: 2026-08-01*
