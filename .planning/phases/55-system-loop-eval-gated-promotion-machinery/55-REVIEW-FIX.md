---
phase: 55-system-loop-eval-gated-promotion-machinery
fixed_at: 2026-07-23T14:20:00Z
review_path: .planning/phases/55-system-loop-eval-gated-promotion-machinery/55-REVIEW.md
iteration: 1
findings_in_scope: 9
fixed: 9
skipped: 0
status: all_fixed
---

# Phase 55: Code Review Fix Report

**Fixed at:** 2026-07-23T14:20:00Z
**Source review:** 55-REVIEW.md
**Iteration:** 1

**Summary:**
- Findings in scope: 9 (1 Critical + 8 Warning; Info findings excluded per instruction)
- Fixed: 9
- Skipped: 0

All fixes landed on `main` via fast-forward (`cbc6d355..74cfbb0e`), one atomic
commit per finding, each with tests. Gates after all fixes: `make test`
MAKE_EXIT=0 (44 packages ok, zero `--- FAIL`/`FAIL` lines), `make lint` 0
issues, `make manifests generate` zero-diff, `make test-langgraph-verifier`
106/106 passed.

**Binding invariants re-verified against source after all fixes:**
- `ConditionEvalBudgetHalt` count in `internal/controller/dispatch_helpers.go` = 0 ✓
- `internal/systemloop` imports neither `internal/eval` nor `internal/controller` ✓
- `"system"` never entered the `GatePolicy` vocabulary (project_types.go matches are prose about the system git binary only) ✓
- Promotion applied only inside the approve-consume branch (`ApplyPromotionFromSnapshot`/`ApplyPromotion` call sites at experiment_controller.go:624/639, both behind the approve gate) ✓
- Eval-budget halt stays sticky — halted branch still returns with no requeue; resume annotation remains the only re-derivation trigger (55-08 specs still green) ✓

## Fixed Issues

### CR-01: System-evaluator Job reservations leak into the PRODUCTION ReservationStore on manager restart

**Files modified:** `internal/budget/reservation.go`, `internal/budget/reservation_test.go`, `internal/systemloop/experiment_controller.go`, `internal/systemloop/experiment_controller_test.go`, `cmd/manager/main.go`
**Commit:** 8bad9009
**Applied fix:** Both review options, structurally: `RederiveReservations` now skips Jobs labeled `tideproject.k8s/level=system` regardless of other labels (production store can never absorb an eval-pool Job), AND the system-evaluator dispatch omits `EstimatedCostCents` so the cost label is never stamped. Corrected the provably-false main.go design comment (including its inverted "conservative" claim). Regression tests: a labeled system-evaluator Job is NOT absorbed while a production verifier Job in the same list is; the dispatched evaluator Job carries no estimated-cost label.

### WR-01: Promotion can be recorded-but-never-applied, then stamped Succeeded as "approved and applied"

**Files modified:** `internal/systemloop/promotion.go`, `internal/systemloop/experiment_controller.go`, `internal/systemloop/promotion_test.go`
**Commit:** d01fcc42
**Applied fix:** New `ReapplyPromotion` patches `Project.Spec` strictly FROM THE RECORD (Level/Field/Value — `PreviousValue` never re-derived); the AwaitingApproval arm takes it whenever a `levelsPatch` record exists. The idempotency guard now skips only the RECORD step, never the APPLY step. Unit tests for apply-lost/already-applied/git-mechanism/missing-record; envtest spec drives the crash-window retry end to end.

### WR-02: TOCTOU between recorded evidence and applied change (bait-and-switch on the live candidate)

**Files modified:** `api/v1alpha3/system_experiment_types.go`, `api/v1alpha3/zz_generated.deepcopy.go`, `config/crd/bases/tideproject.k8s_systemexperiments.yaml`, `charts/tide-crds/templates/systemexperiment-crd.yaml`, `internal/systemloop/promotion.go`, `internal/systemloop/experiment_controller.go`, `internal/systemloop/promotion_test.go`, `internal/systemloop/experiment_controller_test.go`
**Commit:** b8bbea9a
**Applied fix:** Implemented the review's STRONGER shape (a version-equality check is dodgeable — the same adversary authors `Spec.Version`): `SystemExperimentStatus` gains `CandidateKind` + `CandidateTarget`, snapshotted at dispatch; the approve arm promotes via `ApplyPromotionFromSnapshot`, never re-reading the live candidate. Legacy pre-snapshot experiments fall back to live-candidate resolution. CRD bases + tide-crds subchart regenerated. Bait-and-switch envtest spec proves the evaluated value lands and the mutated one never does.

### WR-03: Manifest intersection dodgeable with absolute or parent-relative path forms

**Files modified:** `internal/systemloop/manifest_intersection.go`, `internal/systemloop/manifest_intersection_test.go`
**Commit:** 05737e06
**Applied fix:** Non-canonical forms FAIL CLOSED as intersection hits before prefix matching: any declared path that is absolute, equals `..`, or Cleans to a `../` prefix counts as a hit regardless of the protected set. Doc comment corrected. Six new table cases including absolute-but-unprotected (still a hit) and interior-`..`-that-Cleans-relative (matches normally).

### WR-04: Consume-before-terminal-write crash windows strand the experiment (approve and reject arms)

**Files modified:** `internal/systemloop/experiment_controller.go`, `internal/systemloop/promotion_test.go`
**Commit:** 81db4ef8
**Applied fix:** Approve arm: a recorded `Status.Promotion` marks approve-in-flight — the retry proceeds to Succeeded even with no annotation; a late reject inside that window no longer wins (a Rejected terminal has no rollback arm). Reject arm inverted to terminal-status-first/consume-second — a failed consume leaves the phase Rejected and the decision survives (replay defense preserved by the terminal phase itself). Envtest specs for both windows plus a fake-client interceptor test proving the Rejected status lands before the consume.

### WR-05: In-flight-1 cap and eval headroom gate TOCTOU-racy at MaxConcurrentReconciles=16

**Files modified:** `cmd/manager/main.go`
**Commit:** 5b63a4e4
**Applied fix:** `ExperimentReconciler` is now explicitly serial (`MaxConcurrentReconciles: 1`) with the rationale in the registration comment — the System loop's stated model is one evaluator at a time; both check-then-act races collapse to informer-lag only. Config-wiring change; no unit-testable seam (existing in-flight/headroom envtest coverage unchanged).

### WR-06: TTL-GC'd evaluator Job strands Running experiment; Pending retry self-halts on its own reservation

**Files modified:** `internal/budget/reservation.go`, `internal/budget/reservation_test.go`, `internal/systemloop/experiment_completion.go`, `internal/systemloop/experiment_completion_test.go`, `internal/systemloop/experiment_controller.go`, `internal/systemloop/experiment_controller_test.go`
**Commit:** 89dee9fa
**Applied fix:** (1) New `reconcileRunningJobMissing`: on Job-NotFound try `ReadVerifierOut` first (completed-then-GC'd Job → consume the verdict normally); unreadable → requeue inside a 2-minute grace fence keyed off the Running condition's `LastTransitionTime` (immediate fail-closed would misfire in the post-dispatch informer-lag window); beyond the fence → fail closed as `VerifierEnvelopeUnreadable`. Never a silent park. (2) The budget gate subtracts the experiment's own held reservation via new `budget.ReservationStore.ReservedFor` (mirrors the in-flight gate's own-Job self-exclusion). Specs cover all three missing-Job branches plus the crash-then-rerun no-self-halt case.

### WR-07: `ResolveProvider(project, "system")` resolves Model to "" on per-level-model installs

**Files modified:** `internal/controller/dispatch_helpers.go`, `internal/controller/dispatch_helpers_test.go`, `internal/systemloop/experiment_controller.go`, `internal/systemloop/experiment_controller_test.go`
**Commit:** febe4e29
**Applied fix:** `levelOverrideKey` maps `"system"` → `"task"` (the other verifier tier) so `Levels.Task.Model` / `Spec.Subagent.Model` / the chart task-tier default all resolve — no chart change needed (values.yaml stays FIXED). If the model still resolves empty, the Pending pipeline parks benignly BEFORE reserving/dispatching with a `ProviderUnresolved`/`ModelUnconfigured` condition naming the three config sources and a 30s self-healing requeue; a later successful dispatch clears the condition. Tests: resolution-chain unit test + park→fix→dispatch→cleared envtest spec.

### WR-08: `git_read`/`run_gate_command` catch OSError but not `subprocess.TimeoutExpired`

**Files modified:** `cmd/tide-langgraph-verifier/verifier/tools.py`, `cmd/tide-langgraph-verifier/verifier/tests/test_tools.py`
**Commit:** 74cfbb0e
**Applied fix:** Both tools catch `subprocess.TimeoutExpired` ahead of `OSError`: `git_read` returns a "timed out after Ns" tool-result string; `run_gate_command` returns `exit_code=124` mirroring `_run_commands_out_of_band`'s ME-03 convention. A hung command is now a recoverable tool result, never an agent-loop crash. Two new pytest cases raise `TimeoutExpired` through a monkeypatched `subprocess.run` (suite 106/106).

## Skipped Issues

None — all 9 in-scope findings fixed.

---

_Fixed: 2026-07-23T14:20:00Z_
_Fixer: Claude (gsd-code-fixer)_
_Iteration: 1_
