---
quick: 260913-jdg
title: The tidepool judge must re-adopt its in-flight Job, not mint a second billable one
status: planned
mode: quick-validate-inline
production_gate: BLOCKED
---

<objective>
Third item from the 2026-09-13 posture sweep, verified against source.

`dispatchTidepoolJudge` (task_controller.go:3753) calls `r.nextAttempt`
directly. It is the ONLY raw `nextAttempt` call outside `resolveDispatchAttempt`
itself — every ordinary dispatch goes through the latter, which exists
precisely because a fresh Job List "over-counts the Job this dispatch just
created."

`nextAttempt` returns `max(existing attempt labels) + 1`. So once the judge has
patched `Status.Attempt = N` and created the attempt-N Job, any later reconcile
that re-enters this path computes N+1 and creates a SECOND judge Job against
the same reduce input — two concurrent LLM calls, the first orphaned. A lost or
conflicted `Phase=Running` write after the Create is enough; no crash required.

`resolveDispatchAttempt` handles exactly this: with `Status.Attempt > 0` it
Gets `podjob.JobName(task.UID, Status.Attempt)` and returns that attempt
unchanged when the Job exists and has not failed, falling through to
`nextAttempt` only on NotFound or a genuinely failed Job so max-attempts
enforcement is preserved. Verified compatible: the judge builds with
`JobKindExecutor`, whose name is `JobName(opts.Task.UID, opts.Attempt)`
(jobspec.go:432) — the same key the resolver looks up.

The function's own comment claims it "mirrors createDispatchJob"; it mirrors
the shape but not the fix.
</objective>

<tasks>
<task type="auto">
  <name>1. RED: a re-entered judge dispatch must not create a second Job</name>
  <files>internal/controller/tidepool_test.go or a new judge-dispatch test</files>
  <action>
    Reduce CR with Status.Attempt=1 and an existing non-failed attempt-1 judge
    Job; re-enter dispatchTidepoolJudge and assert exactly ONE Job with the
    task-uid label. Pair with the preserved-enforcement case: a FAILED
    attempt-1 Job must still advance to attempt 2.
  </action>
  <verify>RED on HEAD (two Jobs), green after; failed-Job case green throughout.</verify>
</task>

<task type="auto">
  <name>2. Use the shared attempt resolver</name>
  <files>internal/controller/task_controller.go</files>
  <action>
    Swap `r.nextAttempt(ctx, task)` for `r.resolveDispatchAttempt(ctx, task)`
    and correct the stale "mirrors createDispatchJob" comment to name what it
    now actually shares.
  </action>
  <verify>Task-1 tests green; tidepool/tournament suites green.</verify>
</task>

<task type="auto">
  <name>3. Records</name>
  <files>docs/development-findings.md; .planning/posture-backlog-260913.md; .planning/</files>
  <action>Finding row; strike from the backlog; handoff + memory.</action>
  <verify>fast tier + full make test-int green; committed.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Restores parity with the path the codebase already
treats as correct (pinned by task_dispatch_attempt_race_test.go) rather than
inventing a second mechanism; preserves max-attempts enforcement because the
resolver falls through on a failed or absent Job.
</plan_validation>
