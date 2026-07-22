---
phase: 55-system-loop-eval-gated-promotion-machinery
plan: 06
subsystem: systemloop
tags: [controller-runtime, kubebuilder, system-loop, eval-gated-promotion, envtest, fail-closed, gates]

# Dependency graph
requires:
  - phase: 55-system-loop-eval-gated-promotion-machinery
    provides: "55-05's Running-phase completion handler (reconcileRunning) that parks an APPROVED verdict at AwaitingApproval; the AwaitingApproval-and-beyond placeholder arm this plan replaces"
provides:
  - "internal/systemloop/promotion.go — ApplyPromotion/ApplyRollback, the SC2 tested one-step promotion/rollback pair with the by-kind mechanism split (levelsPatch for config/runtime candidates, git-recorded-decision-only for template/prompt candidates)"
  - "internal/systemloop/experiment_controller.go — reconcileAwaitingApproval (reject-wins-over-approve, idempotent ApplyPromotion call, one-shot approve-annotation consume, Phase=Succeeded) and reconcileSucceeded (rollback-annotation consume, ApplyRollback, Phase=RolledBack); patchRejected (SystemExperiment's own terminal Rejected phase)"
  - "37 tests (19 fake-client unit tests in promotion_test.go for ApplyPromotion/ApplyRollback + 5 new envtest specs for the reconciler arms, alongside the 13 pre-existing systemloop envtest specs) proving every plan behavior row"
affects: [55-07, 55-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Record-before-apply (ApplyPromotion): the PromotionRecord is written to exp.Status.Promotion via its own status patch BEFORE the Project spec is touched — a crash between the two leaves a recorded intent, never an unrecorded spec mutation (T-55-20). The reconciler's idempotency guard (skip ApplyPromotion when exp.Status.Promotion is already set) is what keeps a retry from re-deriving PreviousValue off a Project spec ApplyPromotion may have already mutated on a prior attempt."
    - "Self-contained persistence for BOTH promotion and rollback: ApplyRollback also issues its OWN status patch for exp.Status.RolledBackAt (mirroring ApplyPromotion's recordPromotion) rather than leaving it as an in-memory-only mutation — see the Deviations section for the exact bug this closes."
    - "Collapse-to-nil-when-zero on rollback: after restoring a LevelConfig field to its recorded PreviousValue, ApplyRollback checks whether every field on that LevelConfig is now zero-value and, if so, sets the Levels.<level> pointer back to nil — otherwise a nil-tier promotion would round-trip to an allocated-but-empty *LevelConfig{} instead of true nil, breaking the byte-identical round-trip requirement (SC2)."
    - "Two-patch consume-then-terminate ordering per arm (annotation-only patch first, then the terminal status patch) mirrors internal/controller/level_status.go's consumeApproveAndResume shape exactly, generalized here to SystemExperiment's own terminal (not resume-to-Running) semantics."
    - "'system' is hardcoded always-requires-approval: reconcileAwaitingApproval never reads any GatePolicy — grep-asserted 0 occurrences of GatePolicy in experiment_controller.go."

key-files:
  created: []
  modified:
    - internal/systemloop/promotion.go
    - internal/systemloop/promotion_test.go
    - internal/systemloop/experiment_controller.go

key-decisions:
  - "ApplyRollback returns (string, error) rather than error alone — the plan's action prose said 'return a message' for the git mechanism but its function-signature line said 'error'; the message is genuinely needed by the reconciler's RolledBack condition, so the two-value signature was adopted for both mechanisms uniformly (not just git) rather than inventing a second accessor."
  - "RolledBack condition Type/Reason (conditionRolledBack, reasonRolledBackByUser) are package-local constants, not added to api/v1alpha3/shared_types.go — RolledBack is a SystemExperiment-only terminal state with no cross-CRD reuse candidate (unlike ConditionParentUnresolved's D-06 reuse), mirroring experiment_completion.go's own precedent of package-scoped-only exit-reason vocabulary (exitReasonVerifierEnvelopeUnreadable/exitReasonEvidenceRejected)."
  - "The reject annotation is read directly off the SystemExperiment object (gates.CheckRejected(exp)), not off the Project — there is no `tide reject --system` CLI verb (out of this plan's files_modified scope); an operator uses the documented kubectl annotate escape hatch, the same pattern AnnotationResetBoundaryPush's doc comment establishes for Project-scoped annotations."
  - "SystemExperimentPhaseRejected is genuinely TERMINAL (unlike Milestone/Phase/Plan's D-05 resumable-pause reject model) — a SystemExperiment's evidence packet is never re-evaluated in place; a rejected candidate needs a new SystemExperiment to retry, matching the type's own existing doc comment."

requirements-completed: [SYS-01]

# Metrics
duration: 20min
completed: 2026-07-22
---

# Phase 55 Plan 06: Human-Decision Promotion Machinery — Approve/Reject/Rollback Summary

**ApplyPromotion/ApplyRollback (by-kind mechanism split: live Levels.<level> patch for config/runtime, recorded git decision for template/prompt) plus the AwaitingApproval/Succeeded reconciler arms that consume approve/reject/rollback annotations — proving park → approve → promote → rollback and reject end to end in envtest.**

## Performance

- **Duration:** 20 min
- **Started:** 2026-07-22T15:40:44-04:00
- **Completed:** 2026-07-22T16:00:28-04:00
- **Tasks:** 2 completed
- **Files modified:** 3 (0 created — promotion.go/promotion_test.go were created in this plan but tracked as "modified" below since promotion.go received a post-Task-1 correction; see Deviations)

## Accomplishments
- `internal/systemloop/promotion.go`: `ApplyPromotion` resolves the `Levels.<level>` pointer (allocating a fresh `LevelConfig` when nil), records a `PromotionRecord{Mechanism: levelsPatch, PreviousValue}` BEFORE patching the Project spec (record-before-apply, T-55-20), and for template/prompt candidates records `Mechanism: git` with zero Project writes (RESEARCH.md Pitfall 3). `ApplyRollback` reads the recorded Level/Field/PreviousValue back (T-55-19, never a re-derivation), collapses an allocated-but-now-empty `LevelConfig` back to a nil tier, and persists `RolledBackAt` via its own status patch.
- `internal/systemloop/experiment_controller.go`: `reconcileAwaitingApproval` checks reject before approve (conservative order), calls `ApplyPromotion` behind an idempotency guard (`exp.Status.Promotion == nil`), consumes the one-shot `approve-system` annotation via its own patch, then patches `Phase=Succeeded`. `reconcileSucceeded` consumes a `rollback-system=true` annotation, runs `ApplyRollback`, and patches `Phase=RolledBack` — ignoring the approve annotation entirely, so a replay against an already-Succeeded experiment is a genuine no-op. `patchRejected` sets `SystemExperimentPhaseRejected` (a true terminal, distinct from the D-05 resumable-pause model) with `ExitReason` equal to the operator's own reject-annotation text.
- 19 fake-client unit tests (Task 1) cover every `ApplyPromotion`/`ApplyRollback` behavior row including field routing (model/vendor/image), unknown-field/level/kind errors, and both nil-tier and set-tier round trips.
- 5 new envtest specs (Task 2, alongside the 13 pre-existing systemloop specs — 18 total, all green) prove the reconciler arms live: promote-and-succeed, reject-and-terminate, permanent park with no annotation, the full promote-then-rollback round trip restoring `Project.Spec.Subagent` byte-identically, and approval replay being ignored.
- `grep -c "GatePolicy" internal/systemloop/experiment_controller.go` = 0 — "system" approval is never policy-configurable, matching the phase's core invariant.
- `make test` (Layer A, full suite) green; `internal/systemloop` coverage 74.9% (up from 55-05's 72.1%); all 18 envtest specs stable across 3 randomized (`-ginkgo.randomize-all`) reruns.

## Task Commits

Each task was committed atomically (Task 1 as a genuine RED/GREEN pair — the test file was verified to fail to compile with `promotion.go` moved aside before the implementation was restored and both commits landed):

1. **Task 1a: RED — failing unit tests for ApplyPromotion/ApplyRollback** - `b1ca2045` (test)
2. **Task 1b: GREEN — ApplyPromotion/ApplyRollback implementation** - `2439ee9d` (feat)
3. **Task 2: AwaitingApproval/Succeeded reconciler arms + envtest specs** - `0ff387b4` (feat)

## Files Created/Modified
- `internal/systemloop/promotion.go` - `ApplyPromotion`, `ApplyRollback`, `recordPromotion`, `levelConfigPointer`, `getLevelField`/`setLevelField`, `isZeroLevelConfig`
- `internal/systemloop/promotion_test.go` - 19 fake-client unit tests (Task 1) + 5 envtest specs (Task 2) with `reachAwaitingApproval`/`newApprovalTestCandidate` helpers
- `internal/systemloop/experiment_controller.go` - `reconcileAwaitingApproval`, `reconcileSucceeded`, `patchRejected`, `consumeAnnotation`; `Reconcile`'s phase switch now dispatches AwaitingApproval/Succeeded to their own arms instead of the 55-05 placeholder default

## Decisions Made
See `key-decisions` in the frontmatter above (ApplyRollback's two-value return signature, package-local RolledBack condition vocabulary, reject annotation read directly off the experiment, SystemExperimentPhaseRejected's genuine terminality).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] ApplyRollback's in-memory-only RolledBackAt mutation was silently clobbered by a later Patch call**
- **Found during:** Task 2, the round-trip envtest spec (`promotion_test.go`'s "round trip: promote via annotation then rollback via annotation")
- **Issue:** The original `ApplyRollback` design (per the plan's literal action text) mutated `exp.Status.RolledBackAt` in memory only, leaving the caller (`reconcileSucceeded`) to fold it into a later combined status patch. But `reconcileSucceeded` issues a separate, non-status `Patch` call to consume the rollback annotation BETWEEN `ApplyRollback` and the final status patch — and controller-runtime's `Patch()` overwrites the passed object with the API server's response, which reflects the last-*persisted* server state. Since `RolledBackAt` was never persisted, that clobber silently reset it back to nil, and the final status patch's `MergeFrom` diff (captured after the clobber) then saw no change to include.
- **Fix:** `ApplyRollback` now persists `RolledBackAt` via its own status patch (mirroring `ApplyPromotion`'s `recordPromotion` self-contained persistence) instead of leaving it in-memory-only. `reconcileSucceeded` was simplified back to its natural sequential order (`ApplyRollback` → consume annotation → final Phase/Condition patch) since the fragile "capture the patch base before the clobber" workaround is no longer needed.
- **Files modified:** `internal/systemloop/promotion.go`, `internal/systemloop/experiment_controller.go`
- **Verification:** the round-trip spec's `Expect(rolledBack.Status.RolledBackAt).NotTo(BeNil())` assertion, previously red, is green; full suite re-run 3× with `-ginkgo.randomize-all` stayed green.
- **Committed in:** `0ff387b4` (Task 2 commit — `promotion.go` was already committed for Task 1 at that point, so this fix lands as a further edit to the same file in Task 2's commit rather than amending Task 1's history).

---

**Total deviations:** 1 auto-fixed (a genuine correctness bug this plan's own envtest coverage caught before landing — zero scope creep, no plan-scope files touched beyond the three already in the plan's `<files>` lists).
**Impact on plan:** Necessary for correctness (a real, silently-lost status write); found and fixed within the same plan's execution, verified by the exact spec designed to catch it.

## Issues Encountered
None beyond the auto-fixed deviation above.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- SC1's human-decision half and SC2's tested one-step rollback are both complete: park → human annotation → promote → single-annotation rollback, all envtest-proven, with the by-kind mechanism split recorded honestly (git-mediated for template/prompt, live Levels patch for config/runtime).
- `ExperimentReconciler`'s full lifecycle is now handled: Pending (55-04) → Running (55-05) → AwaitingApproval/Succeeded (this plan). No placeholder arms remain in `Reconcile`'s phase switch.
- 55-07/55-08 (main.go wiring / further phase work) can build on `ApplyPromotion`/`ApplyRollback` as the stable exported seam — their signatures (`ApplyPromotion(ctx, client.Client, *SystemExperiment, *SystemCandidate, *Project) error` and `ApplyRollback(ctx, client.Client, *SystemExperiment, *Project) (string, error)`) are unlikely to need further changes.
- `make test` (Layer A, full suite) ran green at `0ff387b4` — all packages including the previously-flagged `cmd/tide-demo-init` embed step (resolved by `make test`'s `generate`/`demo-fixture` prerequisite, confirmed pre-existing and unrelated to this plan by reproducing on a fresh `go build ./...` before running `make demo-fixture`).
- `internal/systemloop` coverage: 74.9% of statements (up from 55-05's 72.1%).

## Known Stubs
None — every arm this plan adds (approve, reject, rollback) is wired to a real, envtest-proven code path with no placeholder branches remaining in `ExperimentReconciler`.

---
*Phase: 55-system-loop-eval-gated-promotion-machinery*
*Completed: 2026-07-22*

## Self-Check: PASSED

All created/modified files present on disk (`internal/systemloop/promotion.go`, `internal/systemloop/promotion_test.go`, `internal/systemloop/experiment_controller.go`, this SUMMARY.md) and all four commit hashes (`b1ca2045`, `2439ee9d`, `0ff387b4`, `e79efd9b`) confirmed in `git log --oneline --all`.
