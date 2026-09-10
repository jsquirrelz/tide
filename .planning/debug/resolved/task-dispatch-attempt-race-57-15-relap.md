---
status: resolved
trigger: "Plan 57-15 Task 1 re-lap (post-57-20): the LangGraph sibling Task
  (shadow-pair-plan-rung-reduce-s1) was stamped phase=Failed,
  reason=ExceededAttempts, message=\"Exceeded max attempts 1\" within ~1s of
  dispatch, while its own Job (tide-task-da319908-...-1) went on to Complete
  successfully (exitCode 0, childCount 2, terminalReason completed) — the
  real dispatch succeeded but the Task record permanently disagrees."
created: 2026-07-28
updated: 2026-07-28
---

## Current Focus

hypothesis: CONFIRMED. `prepareDispatch`'s attempt counter (`nextAttempt`,
`internal/controller/task_controller.go:2286`) recomputes the next attempt
number from a fresh `List` of Jobs labeled with this Task's UID on every
invocation, with no awareness of "did THIS reconcile pass already create the
Job I'm about to count." When a benign, routine resourceVersion conflict
(the same "object has been modified" pattern that fires constantly across
every controller in this codebase — Plan, Phase, Milestone, Task alike, see
evidence below) hits the Status patch AFTER a Job has already been created
in the SAME reconcile, the automatic requeue re-enters `prepareDispatch`
from scratch, re-lists Jobs, finds the Job it JUST created, and over-counts
it as a previous attempt — inflating `attempt` past `maxAttemptsPerTask` and
permanently failing the Task via an UNLOCKED patch, even though the Job it
just created is live and (in this observed case) succeeds moments later.
test: DONE — reproduced live via the manager log timeline + cross-referencing
the Task's terminal status against its own Job's terminal status and pod
termination message.
expecting: n/a (diagnosis complete for this occurrence; root cause is
structural, not fixed here).
next_action: gap-closure plan to make the max-attempts check safe against a
Job the SAME dispatch attempt just created — see "Resolution" below.

## Symptoms

expected: A Task that successfully creates its dispatch Job reaches
`phase: Running` and, on Job completion, `phase: Succeeded`/`Failed`
reflecting the Job's REAL outcome.
actual: Task `shadow-pair-plan-rung-reduce-s1` reached `phase: Failed`,
`reason: ExceededAttempts` within ~1 second of Task creation — before its
Job (`tide-task-da319908-8f84-432e-a2ea-6a40b3c098ac-1`) had even started
its container, let alone completed. The Job went on to run for real (real
Anthropic API call, production tier `claude-sonnet-4-6`) and reached
`status.succeeded: 1` (`Complete` condition `True`) ~62s later, with pod
terminationMessage `{"exitCode": 0, ..., "terminalReason": "completed",
"changedFileCount": 0, "childCount": 2}` — a clean, schema-valid LangGraph
planner success. The Task record never updated; `handleFailedTerminal`
(`task_controller.go:797`) short-circuits any Task already in terminal
`Failed` phase, so this real success is now permanently unreachable from the
Task's own status.
errors: `"Operation cannot be fulfilled on tasks.tideproject.k8s
\"shadow-pair-plan-rung-reduce-s1\": the object has been modified; please
apply your changes to the latest version and try again"` (a routine K8s
optimistic-concurrency conflict, NOT itself a bug) followed by a silent
mis-classification into `ExceededAttempts`.
reproduction: Plan 57-15 Task 1 re-lap, kind `tide-test`, namespace
`tide-shadow-pair-plan-rung`, 2026-07-28, `~22:30:22-23Z`. Evidence bundle:
`.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-15-rung1-billable-proof/relap2-*`.
started: First observed at this timing window; the SAME conflict pattern
(object-modified errors on Plan/Phase/Milestone/Task) also fired in Lap 1
(`57-15-rung1-billable-proof/manager.log`, `20:24:38Z`/`20:26:05-06Z`)
WITHOUT corrupting any Task's terminal state that time — so this is a
narrow timing window (conflict landing specifically on the POST-Job-creation
status patch), not a conflict-on-every-occurrence bug.

## Eliminated

- NOT a LangGraph candidate defect: the candidate's own Job/pod reached a
  clean, schema-valid success independently of the Task record's fate.
- NOT caused by 57-19 or 57-20: neither plan touched
  `internal/controller/task_controller.go`'s attempt-counting/dispatch-retry
  logic (57-19 touched winner-integration/reduce gating; 57-20 touched only
  the LangGraph Python image's prompt template and its own fail-closed
  terminal-reason mapping).
- NOT a duplicate-Job-creation bug: `crictl`/`kubectl get jobs` confirms
  exactly ONE Job exists for this Task UID (`tide-task-da319908-...-1`,
  attempt-labeled `1`) — the race is in the ATTEMPT-COUNTING arithmetic on
  retry, not in Job creation itself (`client.Create`'s own `AlreadyExists`
  idempotency guard was never exercised here).

## Evidence

- timestamp: 2026-07-28 (live manager log,
  `57-15-rung1-billable-proof/relap2-manager-race-excerpt.log`)
  checked: the exact reconcile timeline for
  `shadow-pair-plan-rung-reduce-s1`, single reconcileID `720c7582`
  found: `22:30:23Z` `"resolved subagent dispatch"` (step 10's locked
  Status.Attempt patch already succeeded, log line lives INSIDE
  `createDispatchJob` after that patch) immediately followed by
  `22:30:23Z` `"Reconciler error"` `"the object has been modified..."` for
  the SAME reconcileID — meaning the Job was already created (or about to be,
  atomically) when a LATER status patch (step 12, patching to `Running`)
  hit a conflict from a concurrent writer.
  implication: the automatic requeue after this error re-enters
  `prepareDispatch` from a fresh `Get`, and — per the code path below —
  recomputes attempt from the Job list, which now includes the Job this
  very reconcile round just created.
- timestamp: 2026-07-28 (code read, `internal/controller/task_controller.go`)
  checked: `nextAttempt` (`:2286-2316`) and `prepareDispatch`'s max-attempts
  branch (`:1102-1125`)
  found: `nextAttempt` lists ALL Jobs labeled with this Task's UID and
  returns `max(attempt label) + 1`, unconditionally, on every call — no
  distinction between "a Job from a prior, truly-failed attempt" and "the
  Job THIS reconcile call itself just created before hitting a later
  conflict." The max-attempts branch that consumes this value
  (`if attempt > maxAttempts`) patches the Task to `Failed` via
  `client.MergeFrom(task.DeepCopy())` — an UNLOCKED patch, unlike step 10's
  `client.MergeFromWithOptions(..., client.MergeFromWithOptimisticLock{})` a
  few lines above it in `createDispatchJob`. There is no check anywhere in
  this path for "does a Job already exist for MY current dispatch that is
  still live/running" before concluding the attempt budget is exhausted.
  implication: any dispatch whose POST-Job-creation status patch hits a
  conflict (a routine, frequent occurrence in this codebase — confirmed
  identical pattern firing for Plan/Phase/Milestone/Task alike in BOTH laps
  of this fixture) is one requeue away from being permanently and silently
  marked Failed with `ExceededAttempts`, discarding a live or already-
  successful Job. With `maxAttemptsPerTask: 1` (this fixture's own budget
  cap, chosen deliberately small — T-57-14-03), the window for this to bite
  is especially narrow, but the underlying arithmetic bug does not depend on
  that value; any `maxAttemptsPerTask` is vulnerable to the SAME race on its
  final permitted attempt.
- timestamp: 2026-07-28 (live cluster read,
  `57-15-rung1-billable-proof/relap2-task-s1-final.yaml` vs
  `relap2-job-s1-final.yaml`)
  checked: Task status vs Job status for the identical dispatch
  found: Task: `phase: Failed`, `reason: ExceededAttempts`,
  `attempt: 1`, `startedAt: "2026-07-28T22:30:23Z"`. Job: `status.succeeded:
  1`, `conditions: [{type: Complete, status: "True", reason:
  CompletionsReached}]`, `completionTime: "2026-07-28T22:31:25Z"`. Pod
  terminationMessage: `{"exitCode": 0, "terminalReason": "completed",
  "childCount": 2, "changedFileCount": 0}`.
  implication: ground truth confirms the Task record and its own Job
  disagree about the outcome of the SAME dispatch, and the Task's terminal
  short-circuit (`handleFailedTerminal`) means this disagreement is
  permanent absent manual intervention.

## Resolution

root_cause: |
  `TaskReconciler.prepareDispatch`'s max-attempts check
  (`internal/controller/task_controller.go:1111-1125`) recomputes the next
  dispatch attempt number from a live List of Jobs on EVERY invocation via
  `nextAttempt` (`:2286`), with no memory of Jobs the CURRENT reconcile call
  itself already created. `createDispatchJob`'s own step 10 (`:1194-1216`)
  patches Status.Attempt with an optimistic lock specifically to prevent a
  stale dispatch decision from clobbering a terminal state — but that
  protection stops at step 10; nothing protects step 12's later
  Running-status patch, and a conflict THERE (a routine occurrence — the
  identical conflict pattern fires harmlessly elsewhere in this same
  codebase constantly) triggers a full reconcile retry that re-derives
  `attempt` from the Job list, now inflated by the Job this same dispatch
  already created, exceeding `maxAttemptsPerTask` and permanently failing
  the Task via an unlocked patch — discarding a live (here, ultimately
  successful) dispatch with no recovery path.
fix: NOT APPLIED (diagnose-only, discovered mid-execution of an unrelated
  plan; this defect is orthogonal to 57-15/57-19/57-20's own scope). Belongs
  to its own gap-closure plan. Candidate fix directions (not decided here,
  Rule 4 — architectural/correctness-critical, affects every Task dispatch
  in the system, not just this fixture):
    (a) Make `nextAttempt` (or its caller) aware of a Job the CURRENT
        reconcile call has ALREADY created this pass (e.g. thread the
        just-created Job's attempt number through instead of re-deriving it
        from a fresh List after a downstream patch conflict), or
    (b) Make the max-attempts branch's Failed-stamping patch use the same
        optimistic-lock discipline as step 10, so a stale decision made
        against pre-dispatch state can never clobber a Task that has
        meanwhile progressed past dispatch, or
    (c) Treat "a live/Running Job already exists for this Task UID" as an
        earlier, cheaper short-circuit than the attempt-counting arithmetic
        entirely — mirroring the `AlreadyExists`-as-success idempotency
        discipline `createDispatchJob` step 11 already applies to Job
        creation itself.
  Any fix needs its own TDD regression test reproducing the conflict-after-
  Job-creation timing (a fake client that injects a conflict on the SECOND
  status patch of a single reconcile call would exercise this without
  needing a live cluster).
verification: |
  Root-caused by (1) live manager-log timeline cross-referenced against the
  exact code path (`prepareDispatch`/`nextAttempt`/`createDispatchJob`),
  (2) live Task-vs-Job status disagreement on the identical dispatch,
  (3) elimination of 57-19/57-20 and of duplicate-Job-creation as causes.
  Fix itself is unverified — belongs to a future gap-closure plan.
files_changed: []

## Closure (2026-08-13, v1.0.10 milestone-close triage)

Fix verified landed at HEAD: internal/controller/task_dispatch_attempt_race_test.go — the project's canonical RED-first regression (cited in CLAUDE.md) plus the root fix in prepareDispatch.
