---
status: resolved
trigger: "Plan 57-15 Task 1, 3rd re-lap (post-57-20/57-21): the quorum
  reduce (shadow-pair-plan-rung-reduce) converged straight to Succeeded
  with message \"tidepool quorum reduce reached reduce.minSuccess
  approvals; group converged with no billable Job dispatched\" immediately
  after both siblings Succeeded, but ZERO new child Task CRDs were
  materialized under the owning Plan — the winner (s0, CLI, Rung=\"plan\")
  never had its decomposition carried forward despite Plan 57-19's
  ensureRungWinnerCarried existing specifically to do this."
created: 2026-07-29
updated: 2026-07-29
---

## Current Focus

hypothesis: CONFIRMED. `ensureRungWinnerCarried`
(`internal/controller/tidepool.go:480`) derives the materializing reporter
Job's name via `ReporterJobNameFor(parentPlan.UID, attempt)`
(`internal/controller/reporter_jobspec.go:317`), where `attempt =
reduce.Status.Attempt` — the quorum reduce CR's own Attempt field, which is
NEVER SET for a synchronous quorum reduce (it stays the int zero-value, 0).
`ReporterJobNameFor` collapses any `attempt <= 1` to the SAME bare name
`tide-reporter-<parentUID>` with no attempt suffix — the exact name the
ordinary (non-tidepool) hierarchy-planner trace-only reporter Job ALSO uses
for its own first dispatch against the identical parent Plan
(`internal/controller/plan_controller.go`'s own reporter spawn, confirmed at
`manager.log:19`, spawned 05:16:14Z: `job":"tide-reporter-a8d93294-...`).

This fixture's own documented rogue-Job shape (README.md apply-order step
5 — `project.yaml`'s `Levels.plan.image` pin resolves for ANY plan-level
dispatch, so applying the fixture always fires one extra ordinary
hierarchy-planner Job against the hand-authored Plan, which the operator
must delete) leaves behind exactly this collision: that rogue dispatch's
OWN trace-only reporter Job completes successfully (real Job, `Complete
1/1`, but never invoked with `--require-children` — it is a
`TraceOnly: true` reporter, per plan 57-18's finding) under the bare name
`tide-reporter-<planUID>`. Minutes later, when the REAL tidepool reduce
converges and its Rung="plan" winner needs a `--require-children`
materializing reporter, `ensureRungWinnerCarried` computes the SAME name
(`ReporterJobNameFor(planUID, 0)` == `ReporterJobNameFor(planUID, 1)` ==
`tide-reporter-<planUID>`), finds the OLD trace-only Job still present
(not yet TTL-cleaned), sees `isJobSucceeded == true`, and returns
`carryDone` immediately — WITHOUT ever calling `r.Create` for a real
materializing reporter Job. The winner's real product (PLAN.md + 3
children/*.json, committed on its own `tide/wt-81e1518c-...` branch) is
never read, never materialized as child Task CRDs, and the reduce reports
`Succeeded` on a false positive.

test: DONE — cross-referenced the live cluster state (job listing,
creation timestamps, `metadata.uid` of the Plan) against the manager log's
only two `"spawned reporter Job"` lines (project-scope at 05:15:22Z,
plan-scope/rogue-dispatch at 05:16:14Z) and the code path in
`tidepool.go`/`reporter_jobspec.go`.
expecting: n/a (diagnosis complete; fix not applied — Rule 4, architectural,
affects the shared reporter-job-naming scheme, not scoped to this fixture).
next_action: gap-closure plan to give `ensureRungWinnerCarried`'s
materializing reporter Job a name (or discriminating label) that cannot
collide with an ordinary ancestor-planner's trace-only reporter Job for the
SAME parent — see Resolution below.

## Symptoms

expected: a Rung != "" tidepool winner's real decomposition (children
committed via its own branch's `children/*.json`, or the LangGraph
runtime's structured `EnvelopeOut.ChildCRDs`) materializes as real child
Task CRDs owned by the target Plan before the reduce reports `Succeeded`
(Plan 57-19's whole point — closing the 57-18 false-green).
actual: the reduce reported `Succeeded` in the SAME reconcile window the
second sibling (s0) reached its own terminal phase (`05:20:49Z` for both),
with the identical message text `"tidepool quorum reduce reached
reduce.minSuccess approvals; group converged with no billable Job
dispatched"` that ALSO covers the legitimate `carryViaBranch` (executor
winner) case — this message string does not distinguish "no reporter was
needed" from "a reporter's stale prior result was silently reused."
`kubectl get task -o json | jq '...ownerReferences...Plan...'` after
convergence lists only the three PRE-EXISTING tidepool Tasks
(`shadow-pair-plan-rung-reduce{,-s0,-s1}`) — zero new child Task CRDs.
errors: none — no error was logged; this is a SILENT false-green, not a
crash or a visible reconcile failure.
reproduction: Plan 57-15 Task 1, 3rd re-lap, kind `tide-test`, namespace
`tide-shadow-pair-plan-rung`, 2026-07-29, `~05:20:49Z`. Reproducible on any
fixture apply that (a) leaves the documented rogue ordinary-planner Job's
trace-only reporter Job un-TTL'd at the moment the real tidepool reduce
converges, and (b) has a Rung != "" winner. Given this fixture's README
step 5 explicitly documents the rogue Job as recurring on EVERY fresh
apply, this collision is not a one-off — it is the default outcome for
THIS fixture shape whenever the reduce converges before the rogue
reporter's TTL cleanup fires (a race whose outcome depends only on wall-clock
timing, not on anything this plan controls).
started: first observed at this timing window — this is the FIRST live run
in which the reduce ever reached `Succeeded` with a `Rung="plan"` winner on
a build that includes 57-19's `ensureRungWinnerCarried` AND the
attempt-race fix (57-21) that let dispatch survive to this point at all.
Neither 57-14's mechanics lap (pre-57-19, trace-only invariant simply held
and was accepted as an open gap) nor 57-15 Lap 1/2 (both stopped before the
reduce ever converged) exercised this code path live before now.

## Eliminated

- NOT a recurrence of the 57-18 false-green itself: `succeededTaskBranches`
  correctly EXCLUDED the winner's `tide/wt-81e1518c-...` branch from
  `--integrate-task-branches` — the boundary push log
  (`tide-push-wave-a8d93294-...-1`) reports `"merged 0 task branch(es)"`,
  confirmed against the winner's own UID. The branch-exclusion half of
  57-19's fix works exactly as designed.
- NOT the attempt-counting race (57-21, already fixed and re-verified this
  same lap): both sibling Tasks show clean `attempt: 1`,
  `reason: JobComplete`, no `ExceededAttempts` anywhere in this run.
- NOT the LangGraph emission-contract crash (57-20, already fixed and
  re-verified this same lap): sibling s1's Job completed with `childCount:
  2`, no recursion-limit error.
- NOT a `RequireChildren`/`--require-children` logic bug in
  `cmd/tide-reporter`: that code path was never reached at all for the
  winner-carry attempt — the Job that WAS reused predates this reduce
  entirely and was never invoked with the flag.
- NOT specific to which sibling wins: the collision is keyed on
  `(parentPlan.UID, attempt<=1)` only — it would equally reuse the stale
  Job had s1 (LangGraph) won the quorum instead of s0 (CLI).

## Evidence

- timestamp: 2026-07-29T05:16:14Z (`manager.log` line 19)
  checked: the ONLY plan-scope `"spawned reporter Job"` log line in the
  entire run window
  found: `"job":"tide-reporter-a8d93294-b068-4ba9-b3a0-48b51935f9f4"`,
  `"plan":"shadow-pair-plan-rung-plan"` — spawned by the PLAN controller
  for the rogue ordinary hierarchy-planner dispatch (task-uid==plan-uid),
  well before the tidepool siblings were even applied.
  implication: this Job's name is `tide-reporter-<planUID>` (bare, no
  attempt suffix) per `ReporterJobNameFor`'s `attempt<=1` branch.
- timestamp: 2026-07-29T05:20:49Z (`manager.log`, full grep of
  `"spawned reporter Job"` across the whole log)
  checked: whether ANY task-scope reporter Job was spawned around reduce
  convergence
  found: zero matches. The only two `"spawned reporter Job"` lines in the
  entire log are the project-scope one (05:15:22Z) and the plan-scope rogue
  one (05:16:14Z) — neither is a winner-carrier materializing reporter.
  implication: `ensureRungWinnerCarried`'s `r.Create` branch was never
  taken; the `getErr == nil` / `isJobSucceeded` reuse branch was.
- timestamp: 2026-07-29 (live cluster read, `kubectl get task -o json |
  jq '...ownerReferences...Plan...'`, post-convergence)
  checked: child Task CRDs owned by `shadow-pair-plan-rung-plan`
  found: only the three pre-existing tidepool Tasks (`reduce`, `-s0`,
  `-s1`) — no new children, despite s0's real, committed 3-child
  decomposition existing on its own branch.
  implication: the winner's product was never materialized, exactly the
  57-18 false-green's OBSERVABLE symptom, reached via a different root
  cause than 57-18's (that one was an empty-branch git merge no-op; this
  one is a reporter-Job-name collision).
- timestamp: 2026-07-29 (code read,
  `internal/controller/reporter_jobspec.go:317-322`)
  checked: `ReporterJobNameFor`'s exact naming rule
  found: `if attempt > 1 { return "tide-reporter-%s-%d" } ; return
  "tide-reporter-%s"` — i.e. attempts 0 AND 1 produce the IDENTICAL bare
  name. `reduce.Status.Attempt` (the value `ensureRungWinnerCarried` passes)
  is never set by the quorum reduce path, so it is always 0 — colliding
  with the FIRST attempt of ANY other reporter Job (trace-only or
  materializing) ever spawned against the same parent Plan.
  implication: this collision is not unique to the rogue-Job artifact —
  ANY prior reporter Job against the same Plan (a routine trace-only
  reporter from an earlier ordinary planner dispatch, a previous failed
  attempt's own reporter, etc.) can pre-empt the winner-carrier's name and
  short-circuit it to a false `carryDone`.
- timestamp: 2026-07-29 (live cluster read, `tide-push-wave-...-1` Job log)
  checked: whether the winner's branch was (correctly) excluded from
  branch integration despite the reporter-carry defect
  found: `"tide-push: integration-only run — merged 0 task branch(es)"` —
  confirms `succeededTaskBranches`'s Rung != "" exclusion still holds; this
  is purely a materialization-carrier defect, not a regression of 57-19's
  branch-exclusion half.

## Resolution

root_cause: |
  `ensureRungWinnerCarried` (`internal/controller/tidepool.go:506`) computes
  its materializing reporter Job's name via the SAME `ReporterJobNameFor`
  helper used by ordinary (non-winner-carry) reporter dispatches elsewhere
  in the codebase (`plan_controller.go`'s trace-only reporter, `project_
  controller.go`'s project-scope reporter), keyed only on `(parentUID,
  attempt)` with no discriminator for PURPOSE (trace-only vs.
  require-children materialization) or CALLER (ordinary hierarchy dispatch
  vs. tidepool winner-carry). Because the quorum reduce's own
  `Status.Attempt` is never set (it stays 0, and `ReporterJobNameFor`
  collapses 0 and 1 to the same bare name), the winner-carrier's computed
  name collides with ANY other reporter Job — trace-only or otherwise —
  ever spawned against the same parent Plan on its first attempt. The
  `getErr == nil` branch then trusts that Job's terminal status
  unconditionally (`isJobSucceeded` → `carryDone`), with no check that the
  Job it found was actually invoked with `RequireChildren: true` or was
  ever pointed at the WINNER's envelope at all.
fix: NOT APPLIED (diagnose-only, discovered mid-execution of an unrelated
  plan; orthogonal to 57-15/57-19/57-20/57-21's own scope). Belongs to its
  own gap-closure plan. Candidate fix directions (Rule 4 — architectural,
  affects the shared reporter-Job-naming scheme used by every parent-kind
  reporter dispatch in the system, not just tidepool winners):
    (a) Give the winner-carrier materializing reporter Job a NAME (or a
        stable discriminating label, e.g. a `tideproject.k8s/reporter-
        purpose=winner-carry` label plus a name suffix like
        `tide-reporter-<planUID>-winner-<reduceUID>`) that cannot collide
        with an ordinary ancestor-planner's trace-only reporter Job for the
        same parent, or
    (b) Key the winner-carry Job's identity off the WINNER SIBLING's own
        UID (which is always unique per dispatch attempt) instead of the
        parent Plan's UID + a rarely-incrementing attempt counter, or
    (c) Before trusting a `getErr == nil` reuse, verify the found Job was
        actually created WITH `RequireChildren`/`--require-children` (e.g.
        by checking its container args or a label
        `tideproject.k8s/require-children=true` stamped at creation) rather
        than trusting any successfully-completed Job of that name
        unconditionally.
  Any fix needs its own regression test reproducing this EXACT collision
  shape: a fake client pre-seeded with a Succeeded, non-require-children
  reporter Job at the SAME name `ensureRungWinnerCarried` would compute,
  then asserting the function does NOT return `carryDone` from that stale
  Job — mirroring how 57-19's own envtest (d) proved the async-judge
  exactly-once guard.
verification: |
  Root-caused by (1) the manager log's exhaustive `"spawned reporter Job"`
  grep across the full run (only 2 lines, neither a winner-carrier), (2)
  live cluster cross-reference of the Plan's owned Task CRDs (zero new
  children), (3) code read of `ReporterJobNameFor`'s exact collision
  condition, (4) confirmation that the ONLY reporter Job with a colliding
  name in this run was the fixture's own documented rogue-dispatch
  trace-only reporter. Fix itself is unverified — belongs to a future
  gap-closure plan.
files_changed: []

## Closure (2026-08-13, v1.0.10 milestone-close triage)

Fix verified landed at HEAD: WinnerCarryReporterJobNameFor (internal/controller/reporter_jobspec.go:245) — purpose-discriminated reporter Job name, Phase 57-22; cited as naming precedent by Phase 64.1 research.
