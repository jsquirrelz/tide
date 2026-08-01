---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
plan: 05
subsystem: verification
tags: [go, k8s-jobs, verifier-dispatch, kind, stub-subagent, judge-panel]

# Dependency graph
requires:
  - phase: 58-03
    provides: "dispatchVerifyPanel K-seat panel branch + owner.LabelVerifySeat + EnvelopeSeatSuffix"
  - phase: 58-04
    provides: "checkVerifyingPanelState all-K-terminal gate + handleVerifierCompletion read+reduce"
provides:
  - "cmd/stub-subagent/main.go dispatchVerifierSuccess — deterministic, per-seat, finding-bearing GateDecision at zero API spend (Role==\"verifier\")"
  - "test/integration/kind/verify_panel_ceiling_test.go — live K=3 stub judge panel proof: atomic dispatch, dominance reduce -> BLOCKED, no OOM"
  - "test/integration/kind/testdata/verify-panel-ceiling-fixture/ — trimmed (no git remote) hierarchy for a LOCKED-gate, stub-verified Task"
affects: [58-06-billable-proof]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Mutate-the-shared-release-in-place-then-revert for a kind spec needing chart config no per-Project field can express (subagent.verify.levels.task.panel is chart-tier only) — an isolated second Helm release was considered and rejected: both releases default to watchNamespace=\"\" (cluster-wide), so two live managers would race to reconcile every namespace simultaneously. Mirrors egress_policy_test.go/verifier_concurrency_test.go's own mutate-in-place precedent, wrapped in Ginkgo BeforeEach/AfterEach instead of a standalone go test + t.Cleanup."
    - "Live per-seat verdict assertions read each seat Pod's OWN termination message directly (bypassing the controller's lossy stub-graft) rather than the Task CRD's LoopStatus — see Deviations for why FindingsCount is unobservable at the CRD level for ANY live verify dispatch."

key-files:
  created:
    - test/integration/kind/verify_panel_ceiling_test.go
    - test/integration/kind/testdata/verify-panel-ceiling-fixture/namespace.yaml
    - test/integration/kind/testdata/verify-panel-ceiling-fixture/per-namespace-resources.yaml
    - test/integration/kind/testdata/verify-panel-ceiling-fixture/hierarchy.yaml
  modified:
    - cmd/stub-subagent/main.go
    - .planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/deferred-items.md

key-decisions:
  - "Panel k=3/seats/reduce config lives ONLY in the Go test's own helm upgrade (--set-json subagent.verify.levels.task=...), never in the fixture's hierarchy.yaml — pkg/dispatch.VerifyPanel is a chart-tier LevelVerifyDefault field (--verify-levels-json), not a Project/Task CRD field. hierarchy.yaml carries only the LOCKED Verification.GateCommand; MaxIterations/OnExhaustion are left unset on the Task so ResolveLoopPolicy falls through to the chart override, proving the full chart-to-dispatch resolution chain rather than hardcoding the loop policy at the Task level."
  - "onExhaustion=escalate (not the chart default requireApproval) so a BLOCKED verdict resolves to the unambiguous LevelPhaseVerifyHalted terminal — irrelevant to VerdictBlocked's own semantics (it always escalates immediately, bypassing the repair-iteration loop regardless of MaxIterations/OnExhaustion), but keeps the spec's terminal-state assertion simple (no `tide approve` step needed)."
  - "Seat tokens ride Provider.Model (stub-verifier-approve/-repairable/-blocked), not Verify.Lens, with all 3 seats sharing vendor=anthropic — satisfies the chart's own SC1 'not K clones' validation (model/lens differ) while keeping the diversity axis under test isolated to the ONE field the stub's verifierSeatVerdict actually branches on first."

patterns-established:
  - "dispatchVerifierSuccess (cmd/stub-subagent/main.go) — the Role==\"verifier\" zero-spend branch, mirroring dispatchReduceSuccess's read-only/no-worktree shape: writes no artifacts, derives Verdict from a case-insensitive substring token in Provider.Model/Verify.Lens, and ALWAYS attaches one Finding (Severity=\"blocker\" for BLOCKED, \"advisory\" otherwise)."

requirements-completed: [FAN-03]

# Metrics
duration: ~49min
completed: 2026-08-01
---

# Phase 58 Plan 05: K=3 Stub Judge Panel Kind Mechanics Lap Summary

**A live single-node kind run proves the whole K-judge panel mechanism end-to-end at zero API spend — atomic K=3 seat dispatch under the raised effective cap, a planted BLOCKED seat winning the dominance reduce, and no OOM — driven by a new deterministic, finding-bearing `Role=="verifier"` branch taught to the stub-subagent.**

## Performance

- **Duration:** ~49 min
- **Started:** 2026-08-01T14:48:00-04:00
- **Completed:** 2026-08-01T15:36:58-04:00
- **Tasks:** 2 completed
- **Files modified:** 6 (2 source, 3 testdata YAML, 1 deferred-items.md update)

## Accomplishments
- `cmd/stub-subagent/main.go` gained a `Role=="verifier"` branch (`dispatchVerifierSuccess`) that writes no artifacts and touches no worktree, deriving a deterministic per-seat `GateDecision` from a case-insensitive substring token in `Provider.Model`/`Verify.Lens` ("blocked"→BLOCKED, "repairable"→REPAIRABLE, else APPROVED) and always attaching one `Finding` (Severity "blocker" for BLOCKED, "advisory" otherwise) — zero API spend.
- `test/integration/kind/verify_panel_ceiling_test.go`: a live Ginkgo spec (`Label("kind")`) that reconfigures the shared "tide" Helm release with a k=3 dominance panel (seats: approve/repairable/blocked) and repoints the verify-role dispatch image at the kind-loaded stub-subagent, drives a real Task through the full `dispatchVerifyPanel` → `checkVerifyingPanelState` → `handleVerifierCompletion` → `reduceGateDecisions` path, and asserts: exactly 3 distinct `verify-seat` Jobs created within the same reconcile pass (Pitfall 1), all 3 terminal with no OOMKilled container, each seat's own termination message carrying its distinct deterministic verdict + finding count, and the Task's CRD-recorded verdict reaching BLOCKED via dominance (`LevelPhaseVerifyHalted`).
- `testdata/verify-panel-ceiling-fixture/` (namespace/per-namespace-resources/hierarchy YAML), trimmed from the `billable-judge-fixture/` shape: no git remote (a stub verifier writes no artifacts and reads no worktree), full Project→Milestone→Phase→Plan→Task hierarchy in one static `hierarchy.yaml` (the Task's LOCKED `GateCommand: "true"` with `MaxIterations`/`OnExhaustion` left unset so the chart's panel config governs).
- **Live run PASSED**: `go test ./test/integration/kind/... --ginkgo.focus 'K=3 stub judge panel'` — 1/1 Ginkgo spec green (168.6s), 0 FAIL lines in the full log (read per CLAUDE.md discipline, not the Ginkgo SUCCESS line alone), zero API spend. `make lint` — 0 issues. Full package `go test` (including the unrelated `TestEgressPolicyBoundary`, which also mutates the shared release, run interleaved) — `ok`, confirming the mutate-in-place pattern doesn't destabilize sibling specs.

## Task Commits

Each task was committed atomically:

1. **Task 1: stub-subagent verifier verdict mode** - `f52a1879` (feat)
2. **Task 2: K=3 stub-panel ceiling/convergence kind spec + fixture + ci gates** - `74f99e84` (feat)

**Plan metadata:** (this commit, docs: complete plan)

## Files Created/Modified
- `cmd/stub-subagent/main.go` - `dispatchVerifierSuccess` + `verifierSeatVerdict`, wired as a new `Role=="verifier"` branch in `dispatchSuccess`
- `test/integration/kind/verify_panel_ceiling_test.go` - the live K=3 panel Ginkgo spec + `verifyPanelHelmArgs`/`verifyPanelChartDir`/`verifyPanelListSeatPods` helpers
- `test/integration/kind/testdata/verify-panel-ceiling-fixture/namespace.yaml` - fixture namespace
- `test/integration/kind/testdata/verify-panel-ceiling-fixture/per-namespace-resources.yaml` - tide-projects PVC, tide-subagent/tide-push SAs+RBAC, dummy tide-provider-secret
- `test/integration/kind/testdata/verify-panel-ceiling-fixture/hierarchy.yaml` - Project→Milestone→Phase→Plan→Task (LOCKED gate command, no tidepool)
- `.planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/deferred-items.md` - item 3 (see Deviations)

## Decisions Made
- Chart-only panel config (`--set-json subagent.verify.levels.task=...`) lives in the Go test's own `helm upgrade`, never in `hierarchy.yaml` — `pkg/dispatch.VerifyPanel` has no Project/Task CRD surface (confirmed by reading `pkg/dispatch/verify_defaults.go` before authoring the fixture); the plan's own action text hedged "Project or helm-install" because this wasn't pinned down at planning time.
- Mutate the SHARED "tide" release in place (BeforeEach helm upgrade → It → AfterEach helm upgrade revert) rather than standing up a second isolated release — both default to `watchNamespace=""` (cluster-wide watch, `values.yaml:36`), so two live managers would double-reconcile every namespace in the cluster. This mirrors `egress_policy_test.go`'s `TestEgressPolicyBoundary` (a plain go-test doing the identical mutate/revert dance on the same release) and `verifier_concurrency_test.go` (uses the shared release's default verify config unmodified) — confirmed safe live: both specs ran in the same `go test` invocation without interfering.
- `onExhaustion=escalate` (chart override) rather than the chart's own default `requireApproval`, so the BLOCKED terminal is the unambiguous `LevelPhaseVerifyHalted` (no `tide approve` step the spec would otherwise need to drive).

## Deviations from Plan

### Auto-fixed Issues

None — no Rule 1-3 auto-fixes were needed; both tasks matched their `must_haves`/`acceptance_criteria`.

### Discovered, Logged, Not Fixed (out of scope)

**1. [Scope Boundary] `Task.Status.LoopStatus.LastEvaluation.FindingsCount` is structurally always 0 for a live verify dispatch (pre-existing Phase 51 architecture)**
- **Found during:** Task 2, while designing the live spec's "recorded findings include the blocked seat's finding" assertion.
- **Issue:** `internal/dispatch/podjob.PodStatusEnvelopeReader.ReadVerifierOut`/`ReadVerifierPanelOut` read a verifier Job's verdict from the terminated Pod's termination MESSAGE only (the manager has no cross-namespace PVC mount) — which carries only the tiny `TerminationStub` (`GateDecision` string + bounded `FindingsCount`/`HighSeverityCount` integers), never the `Findings[]` array. Both readers' stub-graft reconstructs `Verdict`+`Summary` but leaves `Findings` nil, so `applyLoopStatus`'s `len(out.Verdict.Findings)` is always 0 — for K=1 or K>1, real verifier or stub. `reduceGateDecisions`'s Findings-union (Pitfall 3) is real and already unit-tested (58-01, in-hand `GateDecision` values), but genuinely unobservable from `Task.Status` in a live cluster.
- **Why not fixed:** The fix touches `internal/dispatch/podjob/backend.go` and/or `internal/controller/task_controller.go`'s `applyLoopStatus`, neither in this plan's `files_modified` (that surface belongs to the already-landed 58-02/58-03/58-04). Confirmed pre-existing: `ReadVerifierOut`'s identical stub-graft shape predates Phase 58 (58-PATTERNS.md's own analog citation).
- **Adaptation:** `verify_panel_ceiling_test.go` asserts per-seat `GateDecision`/`FindingsCount`/`HighSeverityCount` by reading each seat Pod's OWN termination message directly (bypassing the lossy graft), and separately asserts the Task-CRD-level reduced `Decision` is BLOCKED — the two halves that ARE live-observable.
- **Logged:** `deferred-items.md` item 3 (full trace + a concrete fix-shape suggestion for a future plan).

---

**Total deviations:** 0 auto-fixed; 1 discovered-and-logged out-of-scope architectural finding.
**Impact on plan:** None on this plan's own deliverables — both tasks' `must_haves` are satisfied as designed. The discovery changes HOW the live spec proves "findings survive the reduce" (per-seat termination-message read instead of CRD-status `FindingsCount`), not WHETHER it proves it.

## Issues Encountered

None beyond the finding documented above. `make lint` clean; `go vet`/`go build` clean on first pass for both tasks.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- The whole K-judge panel mechanism (58-03 dispatch, 58-04 consume+reduce, 58-05 zero-spend stub verdict + live mechanics proof) is now proven end-to-end on a real cluster: atomic K=3 dispatch, dominance reduce, no OOM.
- Plan 58-06 (the billable proof) can reuse this plan's fixture shape (namespace/per-namespace-resources/hierarchy pattern, minus the stub-image + shared-release-mutation scaffolding) with a REAL judge-panel image and REAL API spend, following the same "mechanics lap → billable lap" sequencing 56-09→56-10 established.
- `deferred-items.md` item 3 is a real, scoped fix opportunity for a future plan wanting `FindingsCount` observable on live Task status — not a blocker for 58-06 (the billable proof's own success criteria don't require it).
- No blockers. Live kind run: `go test ./test/integration/kind/... --ginkgo.focus 'K=3 stub judge panel'` — 1/1 PASSED, 0 FAIL lines; `make lint` 0 issues; `go vet`/`go build` clean; kind cluster torn down after the run (AfterSuite, `KEEP_KIND_CLUSTER` unset).

## Self-Check: PASSED

All 4 created files (`cmd/stub-subagent/main.go` modification confirmed via
diff; `verify_panel_ceiling_test.go`, `namespace.yaml`,
`per-namespace-resources.yaml`, `hierarchy.yaml`) confirmed present on disk.
Both task commits (`f52a1879`, `74f99e84`) confirmed present in
`git log --oneline --all`.

---
*Phase: 58-adversarial-verification-judge-panel-at-verify-seams*
*Completed: 2026-08-01*
