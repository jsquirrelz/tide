---
quick: 260913-wav
title: A partially-applied wave approval must self-heal, not strand Tasks forever
status: in-progress
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Second-highest item from the 2026-09-13 posture sweep, verified against
source: an interrupted wave approval permanently strands the wave's Tasks,
and re-approving is inert.

`maybePauseForWaveApprove` (plan_controller.go:2795) does three writes on the
approve path:

1. ONE Plan patch consuming the `approve-wave-N` annotation **and** stamping
   `wave-approved-N=true` (correctly atomic — that part is fine).
2. A per-Task loop deleting `tideproject.k8s/wave-paused`.
3. A Plan status patch flipping WaveOrLevelPaused to False.

Write 2 is not atomic with write 1, and the function's prior-approval
short-circuit at `:2844` tests the approved LABEL and returns **before**
`gates.CheckWaveApprove` at `:2848`. So if the loop stops partway — a single
resourceVersion conflict returns an error at `:2873`, no crash required — the
next reconcile short-circuits out and the remaining Tasks keep `wave-paused`
forever. Re-annotating cannot help: the short-circuit precedes the approval
check.

Verified load-bearing facts: `plan_controller.go:2871` is the ONLY `delete` of
`LabelWavePaused` in the repository, and `task_controller.go:1245` blocks
dispatch on its presence (`git_writer.go:110` also skips those Tasks). The
only recovery is a manual `kubectl label`.
</objective>

<tasks>
<task type="auto">
  <name>1. RED: an interrupted clear must complete on the next reconcile</name>
  <files>internal/controller/plan_controller_test.go (or the wave-gate test file)</files>
  <action>
    Interceptor fails the Task patch for the second of three Tasks in the
    pending wave; assert the first reconcile errors (today's behavior, fine),
    then let the next reconcile run clean and assert NO Task in the wave
    still carries wave-paused. RED on HEAD: the short-circuit returns early
    and tasks 2..3 stay paused.
  </action>
  <verify>RED before, green after.</verify>
</task>

<task type="auto">
  <name>2. Make the approved short-circuit fall through to the idempotent clear</name>
  <files>internal/controller/plan_controller.go</files>
  <action>
    The clearing loop is ALREADY idempotent — it skips any Task without the
    label (`:2867`). So the prior-approval short-circuit should re-run it
    rather than skip it: on `wave-approved-N == "true"`, run the same clear
    loop and return, instead of returning immediately. That converts a
    partial application into a self-healing one without re-consuming an
    annotation or re-pausing anything (the "must not re-pause" intent the
    short-circuit exists for is preserved — it still never falls into the
    pause arm). Extract the loop so both paths share one body.
  </action>
  <verify>Task-1 test green; wave-gate and plan suites green.</verify>
</task>

<task type="auto">
  <name>3. Records</name>
  <files>docs/development-findings.md; .planning/posture-backlog-260913.md; .planning/</files>
  <action>Finding row; strike from the backlog; handoff + memory.</action>
  <verify>fast tier + full make test-int green; committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Reuses the existing idempotent loop rather than adding a
journal or a new marker; preserves the no-re-pause invariant the
short-circuit was written for; no CRD or chart surface changes.
</plan_validation>
