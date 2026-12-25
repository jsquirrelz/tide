# Bounded Task repair

## Why

A Task's executor runs once per admitted revision. A check that names three
small defects ends the Task, and an operator must replace the whole Stage
revision. `Project.spec.maxAttemptsPerTask` is documented as the retry bound
and no code reads it. `2026-12-23-remove-failure-halt-design.md` left it to be
built or removed; the decision is to build it.

## Behavior

- **Bound:** `maxAttemptsPerTask` counts every executor attempt in one
  revision, the first included. Unset means 3, which is what
  `project-authoring.md` already says. 1 keeps today's behavior.
- **What starts another attempt:** a settled check whose verdict is
  `REPAIRABLE`, or an executor that settled as `Failed` with a readable result.
- **What does not:** a `BLOCKED` verdict, which asks for a person; an `Unknown`
  executor or check, which leaves no evidence to repair from; a provider or
  billing failure, which is not the Task's; any declared hold.
- **Starting point:** after a rejected check, the rejected commit. After a
  failed executor, which leaves no commit, wherever that attempt started, with
  the findings it was given still attached. The input keeps the original base
  beside the starting commit, so declared paths are still checked against the
  Task's whole change.
- **What the model sees:** the admitted prompt, unchanged, then the check's
  findings or the failure reason, marked as coming from the previous attempt.
- **Independence:** each new executor attempt gets a new check with its own
  window. Nothing from an earlier verdict counts toward acceptance.
- **Approval:** none is asked again. The plan, prompt, paths and criteria are
  the ones already approved.
- **Money:** every attempt reserves before it starts and settles before the
  next is requested, so Project and Stage budgets bound repair as they do now.
- **Status:** the Task names the attempt, the bound and the cause. When the
  bound is reached it parks with today's replacement advice.

## What already fits

The API accepts a replacement executor once its predecessor is settled, and
storage requires the archived receipts of both the executor and its check.
Charge coverage expects contiguous attempts, and the check window is counted per
executor. A rejected commit stays under `refs/tide/task-checkpoints/`; only
acceptance moves the run branch.

## Left for a later change

Tasks in a revision that a Stage repair planned belong to that Stage's
verification loop, whose membership records one executor for each Task. They
keep one attempt until the loop can record more.

## Rejected

- **The planner's `verification.maxIterations` as the bound.** The planner would
  set its own spending limit, and it defaults to 0.
- **The Stage's `maxRepairAttempts`.** It replans the whole Stage and starts only
  after every Task was accepted.
- **Always starting from the original base.** The model would rewrite work the
  check found correct, and could break it.
- **Continuing the earlier conversation.** Its transcript is not retained, and a
  long one would crowd out the findings.

## Proof

Each rule above gets a test that fails first, including restart between
settlement and the next request, and a mutation that removes it. Then one live
run in which a rejected Task is repaired and accepted.
