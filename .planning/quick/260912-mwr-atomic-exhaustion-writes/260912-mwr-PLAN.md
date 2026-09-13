---
quick: 260912-mwr
title: Commit exhaustion phase + ExitReason in one status write at every level
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Close the second 260910-jvl open finding: higher-level terminal/loop/halt
multiwrite recovery. `exhaustVerifyLoop` (level_status.go) performs its own
mutate-then-patch cycle, so its three higher-level callers —
`exhaustLevelVerify` (level_verify.go), `exhaustPlanVerifyLoop`
(plan_controller.go), `escalateFilterSeamExhausted` (tidepool.go) — stamp
ConditionFailed/LoopStatus.ExitReason in a SECOND status patch. A crash (or
failed write) between the two leaves the level terminal with an empty
ExitReason, which is unrepairable — terminal phases short-circuit — and on
the requireApproval leg breaks the operator-resume detector
(planVerifyResolvedByOperator requires ExitReason==ExitEscalated), recreating
the DEFECT-C endless approve→re-verify→re-park cycle. Task's `haltVerify`
already commits everything in one optimistic patch; bring the higher levels
to the same atomic shape.
</objective>

<tasks>
<task type="auto">
  <name>1. RED: exhaustion patches must carry ExitReason in the same payload</name>
  <files>internal/controller/higher_verifier_settlement_test.go</files>
  <action>
    Interceptor-style regression (TestHigherVerifierSettlementOrdering
    precedent): drive BLOCKED verdicts through handleLevelVerifierCompletion
    (milestone/phase) and handlePlanVerifierCompletion (plan) under both
    policy legs (VerifyDefaults Levels OnExhaustion escalate /
    requireApproval); assert every SubResourcePatch that shows the source in
    a verify-exhaustion terminal (VerifyHalted, or AwaitingApproval park)
    also shows LoopStatus.ExitReason in the same payload. RED on HEAD: the
    first write carries the phase alone.
  </action>
  <verify>New test fails on HEAD at every level/leg.</verify>
</task>

<task type="auto">
  <name>2. Single-write fix via a stamp hook on the shared cycle</name>
  <files>internal/controller/level_status.go; level_verify.go; plan_controller.go; tidepool.go</files>
  <action>
    patchLevelStatus body becomes patchLevelStatusMutating with a
    `mutate func()` hook applied AFTER the primary+extra conditions, just
    before the patch (so a caller's ConditionFailed reason still dominates
    ReasonVerifyExhausted exactly as today's second write did);
    patchLevelStatus delegates with nil. exhaustVerifyLoop gains
    `stamp func(phase string)` threaded into the hook; the three callers
    move their ConditionFailed + LoopStatus stamps into the closure and drop
    their second Status().Patch. Fix exhaustLevelVerify's stale
    "mirrors haltVerify ... SECOND, focused patch" comment (haltVerify is
    single-write) and exhaustVerifyLoop's callers-must-not-premutate doc.
  </action>
  <verify>Task-1 test green; existing settlement/ordering/tidepool suites
  green; fast tier MAKE_EXIT=0; lint clean.</verify>
</task>

<task type="auto">
  <name>3. Records</name>
  <files>docs/development-findings.md; .planning/</files>
  <action>New finding row closing the jvl multiwrite item; STATE.md,
  .continue-here.md, memory; full make test-int lap (shared with
  260913-pyl's kind verification).</action>
  <verify>Lap MAKE_EXIT=0 + zero FAIL lines; artifacts committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Extends the repo's existing atomic-terminal pattern
(haltVerify) to the remaining callers through the already-shared D-08 branch
point; no schema changes; condition-precedence preserved by hook placement.
</plan_validation>
