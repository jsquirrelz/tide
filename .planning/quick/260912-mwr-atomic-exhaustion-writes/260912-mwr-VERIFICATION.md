---
id: 260912-mwr
status: complete
gate_decision: APPROVED
production_gate: BLOCKED
---

# Atomic exhaustion writes verified — 2026-09-13

`make test-int` lap 6 (/tmp/tide-testint-6.log): MAKE_EXIT=0, zero
`^--- FAIL|^FAIL\s` lines, heavy 62/62 (the tier that carries the
level-verify, plan-check and tidepool-seam exhaustion suites), kind 37/37.
Fast tier MAKE_EXIT=0 (45 packages) and lint 0 issues preceded the commit.

Fix commit `b2d186c3`, RED-first:

- RED: `TestExhaustionCommitsExitReasonAtomically` drives BLOCKED verdicts
  through `handleLevelVerifierCompletion` (milestone, phase) and
  `handlePlanVerifierCompletion` (plan) under both policy legs, and fails any
  SubResourcePatch that shows the source at VerifyHalted or AwaitingApproval
  without `LoopStatus.ExitReason` in the same payload. On HEAD it failed all
  six level/leg combinations; it passes after the change, alongside the
  existing settlement-ordering and receipt-identity matrices.
- Fix: `patchLevelStatusMutating` adds a mutate hook applied after the
  primary and extra conditions and inside the same patch base;
  `exhaustVerifyLoop` threads a caller `stamp func(phase string)` through it.
  `exhaustLevelVerify`, `exhaustPlanVerifyLoop` and
  `escalateFilterSeamExhausted` moved their ConditionFailed reason and
  LoopStatus/ExitReason stamps into that closure and dropped their second
  `Status().Patch`. Hook placement is load-bearing: a caller condition on the
  same Type replaces the exhaustion one (meta.SetStatusCondition semantics),
  preserving the precedence the former second write established.
- The requireApproval leg still skips ConditionFailed — the closures branch
  on the phase the hook receives rather than re-deriving the policy, so a
  merely-parked level is never stamped Failed.

Production exposure closed: a crash between the two writes used to persist a
terminal level with an empty ExitReason — unrepairable, since terminal phases
short-circuit — and on the requireApproval leg invisible to
`planVerifyResolvedByOperator`, which requires ExitEscalated, recreating the
DEFECT-C endless approve→re-verify→re-park cycle.

gate_decision APPROVED refers to this task's own verification only;
production remains BLOCKED behind the live M3 lap (explicit paid-call
authorization) and the deployment-environment gates.
