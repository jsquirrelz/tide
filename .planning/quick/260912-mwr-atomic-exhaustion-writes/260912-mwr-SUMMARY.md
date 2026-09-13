---
quick: 260912-mwr
title: Commit exhaustion phase + ExitReason in one status write at every level
status: complete
---

# What happened

The second open finding from 260910-jvl: higher-level terminal/loop/halt
multiwrite recovery. `exhaustVerifyLoop` — the shared D-08 branch point that
differentiates requireApproval (park at AwaitingApproval) from escalate
(VerifyHalted plus project-wide ConditionVerifyHalt) — performed its own
mutate-then-patch cycle. Its three higher-level callers therefore stamped
their ConditionFailed reason and `LoopStatus.ExitReason` in a SECOND status
patch, with the code documenting the split as deliberate ("the remaining
higher-level callers still have separate metadata writes").

A crash or failed write between the two left a level terminal with an empty
ExitReason. That state is unrepairable — terminal phases short-circuit the
reconcile — and on the requireApproval leg it is invisible to
`planVerifyResolvedByOperator`, which recognizes an operator resume only when
`ExitReason == ExitEscalated`. A torn park would therefore swallow every
`tide approve`, which is precisely the Phase 52 DEFECT-C endless
approve→re-verify→re-park cycle. Task's `haltVerify` had already solved this
one level down by committing phase, condition, loop status and completion
time in a single optimistic patch.

# The fix (RED-first, commit b2d186c3)

`patchLevelStatus` keeps its signature and delegates to a new
`patchLevelStatusMutating`, which takes a `mutate func()` applied after the
primary and extra conditions but before the patch — inside the same
DeepCopy-captured base. `exhaustVerifyLoop` gained a
`stamp func(phase string)` parameter threaded into that hook, so callers
commit their terminal metadata in the same write as the phase.

All three callers converted:

- `exhaustLevelVerify` (level_verify.go) — ConditionFailed with the caller's
  reason plus `applyLevelLoopStatus(..., ExitEscalated)`.
- `exhaustPlanVerifyLoop` (plan_controller.go) — "PlanCheckExhausted" plus
  `applyPlanLoopStatus(..., ExitEscalated)`.
- `escalateFilterSeamExhausted` (tidepool.go) — the seam's own
  `loopStatus.ExitReason = ExitEscalated`, which its re-entry guard reads.

Each closure branches on the phase the hook hands it instead of re-deriving
the policy, so the requireApproval leg still skips ConditionFailed rather
than contradicting a merely-parked level. The stale "SECOND, focused patch"
and "callers MUST invoke it BEFORE mutating" comments were rewritten to
describe the atomic contract.

# Tests

`TestExhaustionCommitsExitReasonAtomically` (higher_verifier_settlement_test.go)
asserts the invariant at the write layer via an interceptor: every
SubResourcePatch showing the source at VerifyHalted or AwaitingApproval must
carry `LoopStatus.ExitReason` in the same payload, and the persisted object
must end with one. Six level/leg combinations (milestone, phase, plan ×
escalate, requireApproval), all RED on HEAD, all green after.

Fast tier MAKE_EXIT=0 (45 packages), lint 0 issues, `make test-int` lap 6
green (heavy 62/62, kind 37/37, MAKE_EXIT=0). F-75 recorded in
docs/development-findings.md.
