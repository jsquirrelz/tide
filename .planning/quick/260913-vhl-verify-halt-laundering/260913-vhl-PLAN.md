---
quick: 260913-vhl
title: A blocked level-verify verdict must never be laundered into Succeeded/Complete
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Highest-severity item from the 2026-09-13 posture sweep, verified end-to-end
against source before planning: a BLOCKED project-level verify verdict is
stamped `Complete` and **published to the operator's real repository**.

The chain, all confirmed by reading:

1. `exhaustLevelVerify` escalates → level Phase `VerifyHalted`,
   `LoopStatus.ExitReason = ExitEscalated`, and `setVerifyHaltIfNeeded`
   stamps project-wide `ConditionVerifyHalt`.
2. `checkVerifyHalt` has exactly two callers — `checkDispatchHolds`
   (dispatch_helpers.go:1639) and the project planner-dispatch site
   (project_controller.go:1750). It gates **dispatch only**. Nothing on the
   completion or push path consults it; `grep VerifyHalted
   internal/controller/project_controller.go` returns nothing at all.
3. `levelVerifyDecision` (level_verify.go:157) returns `levelVerifyConverged`
   for ANY non-empty `ExitReason`, and `maybeRunLevelVerify` maps that to
   `handled=false`, whose contract is "the caller should proceed to
   patch{Level}Succeeded exactly as it does today."
4. `checkProjectComplete` therefore falls past its own verify gate — the one
   whose comment says "verify BEFORE the level stamps Complete — an
   unverified outcome must not publish" — and patches `PhaseComplete` +
   `ConditionSucceeded=True` ("All owned Milestones reached Succeeded").
5. `reconcilePhase3Lifecycle` then fast-paths a Complete project into
   `reconcileBoundaryPush`, landing the run branch on the remote.

The convergence guard (T-52-25) was designed for the APPROVED exit; the
escalated exit slips through it. Severity is the irreversible external side
effect: a git push to the operator's repository off a blocked verdict.

**Plan level is already correct** — `planVerifyResolvedByOperator` +
`plan_controller.go:1242,2621` hold an escalated Plan unless the operator
resolved it. Milestone, Phase and Project route through `maybeRunLevelVerify`
and have no equivalent. One fix at the shared decision point covers all
eleven call sites (Milestone ×5, Phase ×5, Project ×1).
</objective>

<tasks>
<task type="auto">
  <name>1. RED: an escalated level must not reach Succeeded/Complete</name>
  <files>internal/controller/level_verify_unit_test.go (extend); project/milestone/phase tests</files>
  <action>
    Table over milestone/phase/project: a level with Phase=VerifyHalted and
    LoopStatus.ExitReason=ExitEscalated must leave maybeRunLevelVerify
    handled=true, and the Project seam must NOT patch PhaseComplete. Pair it
    with the positive case that must keep working: ExitApproved still
    converges to Succeeded, and an operator-resolved escalation (the
    AwaitingApproval leg, resumed) also proceeds — otherwise the fix would
    strand every requireApproval park, which is the whole point of that leg.
  </action>
  <verify>RED on HEAD for the escalated cases, green for the two proceed cases.</verify>
</task>

<task type="auto">
  <name>2. Split converged into approved / held, sharing one resolution detector</name>
  <files>internal/controller/level_verify.go; plan_controller.go</files>
  <action>
    New level-agnostic `levelVerifyResolvedByOperator(conditions, loopStatus)`
    — ExitEscalated plus WaveOrLevelPaused=False with
    ReasonApprovedByUser/ReasonResumedByUser — and refactor
    `planVerifyResolvedByOperator` to delegate, so "the operator resolved
    this" has ONE definition instead of two that can drift.
    `levelVerifyDecision` gains `levelVerifyHeld`: any non-approved exit
    reason that the operator has not resolved. `maybeRunLevelVerify` returns
    handled=true with a bare `ctrl.Result{}` for it — a terminal hold, no
    requeue, since the approve/resume annotation write re-triggers the watch
    (the same shape the AwaitingApproval parks already rely on).
    Fail-closed on purpose: ExitApproved is the ONLY reason that proceeds, so
    a future exit reason holds rather than publishes.
  </action>
  <verify>Task-1 tests green; milestone/phase/project/level-verify suites green.</verify>
</task>

<task type="auto">
  <name>3. Records</name>
  <files>docs/development-findings.md; .planning/posture-backlog-260913.md; .planning/</files>
  <action>Finding row; strike the item from the backlog with its commit;
  handoff + memory.</action>
  <verify>fast tier + full make test-int green; artifacts committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Generalizes an in-repo precedent (the Plan guard) to the
three levels that lack it, at the ONE shared decision point rather than
eleven call sites. The operator-resolution detector is preserved so the
requireApproval leg still resumes; without it this fix would convert a
recoverable park into a permanent stall.
</plan_validation>
