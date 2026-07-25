# Plan 57-14 Task 2 — Defects Found on the Cheap-Tier Mechanics Lap

Cluster: `tide-shadow-rung` (kind, deleted after this run — see SUMMARY.md).
Lap count: 2 (attempt 1: fixture-materialization gaps, no LLM dispatch reached
either sibling's model call for the run I killed early; attempt 2: fixed
fixture + fixed LangGraph worktree defect, both siblings ran to completion).

## 1. [Root-fixed] LangGraph write-capable planner had no worktree materialization path

**Category:** Product defect (Rule 1 — bug), first-time-exercised.

**Found during:** Attempt 1's live dispatch. The LangGraph sibling (s1)
exited 1: `commit-failed: command ['git', '-C',
'/workspace/worktrees/<task-uid>', 'status', '--porcelain'] exited 128:
fatal: cannot change to '/workspace/worktrees/<task-uid>': No such file or
directory`. The CLI sibling (s0) succeeded in the same attempt.

**Root cause:** `internal/harness/worktree.go`'s `EnsureWorktree` (called
unconditionally by `cmd/claude-subagent/main.go` before every dispatch)
short-circuits to a no-op for any envelope `Role != "executor"` — a D-A4
invariant from plan 03-07, when planners only ever emitted
`children/*.json` and never touched the repo. Phase 57 (plan 57-06, D-08)
broke that invariant for the LangGraph write-capable image:
`agent.ROLE_REGISTRY` grants `write_file`/`edit_file` to `role="planner"`
unconditionally, and `verifier/tools.py`'s own docstring already assumed
"the already-materialized Task worktree" — but nothing on the Python side
(or the Go side) ever materialized it for a planner dispatch. The CLI
subagent (`s0`) does not hit this because Claude Code has its own bash
tool access and self-heals by creating *some* working tree via its own
agentic action (see defect 2 below — it does NOT recreate the intended
per-sibling worktree, it lands on the shared run-branch worktree instead).
The LangGraph image has no such escape hatch — `git worktree` is
deliberately never in `tools.ALLOWED_GIT_SUBCOMMANDS` (Pitfall D) — so it
fails deterministically instead of silently landing somewhere unintended.

**Fix:** Added `verifier/commit.ensure_worktree(task_uid, branch,
worktree_dir)` — a deterministic (non-agentic, non-tool-call) pre-step
mirroring `pkg/git.AddWorktree`'s `git worktree add -b tide/wt-<uid>
<dir> <branch>`, idempotent via the same `.git`-exists check
`EnsureWorktree` uses. Wired into `verifier/__main__.py`'s `main()`
immediately after Role validation and before the agent loop starts (so
`write_file`/`edit_file` tool calls during the loop, not just the final
`commit_worktree` call, see a real worktree).

**Files modified:** `cmd/tide-langgraph-verifier/verifier/commit.py`,
`cmd/tide-langgraph-verifier/verifier/__main__.py`.

**Verified:** Rebuilt `tide-langgraph-verifier:test`, reloaded into the
kind cluster, deleted and re-applied the tidepool Task. Sibling s1
(LangGraph) reached `Succeeded` with 2 real children
(`add-farewell-function-and-main-call.json`, `add-farewell-test.json`,
both `kind: Task`) committed on `tide/wt-2239b3e6-d82f-42bb-8d80-e259f2b14497`
(confirmed via `git -C /workspace/repo.git branch -a` from a debug pod).

**Commit:** applied in this plan's Task 2 commit (see SUMMARY.md).

## 2. [Found, root-caused, NOT fixed — follow-up scope] CLI sibling commits to the shared run branch instead of its own sibling branch

**Category:** Product defect (Rule 4 — architectural; genuinely needs a
design decision, not a narrow patch).

**Found during:** Attempt 2's live dispatch, while verifying assertion #4
("each sibling committed to its OWN branch"). `git -C /workspace/repo.git
branch -a` from a debug pod shows only ONE per-task branch,
`tide/wt-2239b3e6-...` (the LangGraph sibling, s1). The CLI sibling (s0)
has NO `tide/wt-<s0-uid>` branch — its `estimatedCostCents: 59` real commit
landed directly on the shared run branch,
`tide/run-shadow-pair-plan-rung-project-1785011098`.

**Root cause, three-part:**
1. `internal/harness/worktree.go`'s `EnsureWorktree` short-circuits for
   `Role != "executor"` (same invariant as defect 1) — no per-task
   worktree/branch is pre-created for the CLI sibling either.
2. `internal/subagent/anthropic/subagent.go`'s `Run()` never sets
   `cmd.Dir` for the `claude` CLI subprocess — the subprocess's working
   directory is whatever the container's own default is, not derived from
   `in.TaskUID`.
3. The ONLY place a dispatch is told where its worktree lives is a PROMPT
   INSTRUCTION baked into the role's template —
   `internal/subagent/common/templates/task_executor.tmpl` has an explicit
   line ("Operate inside your per-Task worktree… `/workspace/worktrees/
   {{.TaskUID}}/`"). `plan_planner.tmpl` (the template BOTH shadow-pair
   siblings render) has NO such line, because an ordinary hierarchy
   planner was never expected to touch the repo. Claude Code therefore had
   no instruction telling it where to `cd`, found the already-checked-out
   run-branch worktree on its own, and committed there.

**Why this is Rule 4, not Rule 1/2/3:** `plan_planner.tmpl` is the SAME
template rendered for BOTH (a) an ordinary real Plan-level planner (must
stay read-only of the repo — D-A4 is still correct there) and (b) a
`rung: plan` shadow-pair sibling (must write+commit — Phase 57's whole
point). There is NO field on `EnvelopeIn` today that discriminates these
two cases; `Role`/`Level`/`Dispatch` are byte-identical for both (per this
plan's own Task 1 schema research). Fixing this properly requires an
actual design decision: either (a) add a discriminator to the envelope
schema (a cross-language, Go+Python golden-file change) so the template
and the Go harness can tell "ordinary planner" from "rung sibling" apart,
or (b) redefine `Role == "planner"` to mean "write-capable whenever the
runtime supports it" system-wide, which has correctness implications for
every existing ordinary hierarchy-planner dispatch. Neither is a
same-file, narrow fix — this is exactly the class of change Rule 4 routes
to a checkpoint/dedicated plan, not an in-place auto-fix.

**Impact on THIS plan's assertions:** Assertion #4 ("Each sibling
committed to its OWN branch") holds for the CANDIDATE (LangGraph) sibling
— the side Phase 57 is actually migrating — but not for the REFERENCE
(CLI) sibling. The floor-verdict evaluator was given the run branch (which
does contain the CLI sibling's real, isolated diff, just not on its own
ref) as `baseline.ref` in place of the missing `tide/wt-<s0-uid>` — a
documented, honest substitution, not a silent one.

**Recommendation:** A gap-closure plan (mirroring this phase's own 57-06→
wave-2-gate and 53-10/53-11 precedent) should decide the discriminator
shape and apply the fix uniformly to `harness.EnsureWorktree`, `subagent.go`
(cmd.Dir), and the rung-dispatch prompt-rendering path — before Phase
57.1's remaining three rungs reuse this fixture, since every rung shares
the same gap.

## 3. [Root-fixed, fixture-only] Missing per-namespace RBAC/ServiceAccounts

**Category:** Fixture gap (Task 1's own artifact), not a product defect.

**Found during:** Attempt 1. `FailedCreate: serviceaccount
"tide-subagent"/"tide-reporter" not found` on every dispatch Job in
`tide-shadow-pair-plan-rung` — the chart only provisions `tide-subagent`/
`tide-push`/`tide-reporter` SAs in `tide-system`; every other Project
namespace (examples/projects/medium, billable-judge-fixture) mirrors them
locally, but Task 1's fixture never authored the equivalent file.

**Fix:** Added `test/integration/kind/testdata/shadow-pair-plan-rung/
per-namespace-resources.yaml` (ServiceAccounts + Roles + RoleBindings for
`tide-subagent`/`tide-push`/`tide-reporter`, mirroring `examples/projects/
medium`'s file minus the PVC block, which `project.yaml` already owns).
Also mirrored the `tide-signing-key` Secret into the namespace (credproxy
sidecar requires it; medium's README documents the same manual step).
Updated README.md's apply order to include this file + the signing-key
mirror as a new step 0b.

**Files modified:**
`test/integration/kind/testdata/shadow-pair-plan-rung/per-namespace-resources.yaml`
(new), `test/integration/kind/testdata/shadow-pair-plan-rung/README.md`.

## 4. [Root-fixed, fixture-only] PVC WaitForFirstConsumer deadlock

**Category:** Fixture gap, environmental (kind-only), not a product defect
— an already-known, already-solved class in this codebase
(`pvcPrewarmPod` in `test/integration/kind/suite_test.go`, and
`billable-judge-fixture/per-namespace-resources.yaml`'s `tide-pvc-warmup`
Pod) that Task 1's fixture never carried forward.

**Found during:** Attempt 1. `Project` reconciler logged "shared PVC not
yet Bound; requeueing" indefinitely — kind's `rancher.io/local-path`
StorageClass uses `volumeBindingMode: WaitForFirstConsumer`, and the
Project reconciler's own PVC-Bound gate blocks the ONE thing
(`tide-init` Job creation) that would normally trigger first-consumer
binding, deadlocking with no consumer pod ever scheduled.

**Fix:** Documented and applied a throwaway `busybox:1.36` pause Pod
mounting `tide-projects` (mirrors `pvcPrewarmPod`/`tide-pvc-warmup`
exactly) as a new README.md apply-order step, run immediately after
`project.yaml`.

**Files modified:** `test/integration/kind/testdata/shadow-pair-plan-rung/README.md`.

## 5. [Root-fixed, fixture-only] README's seed-prompt heredoc command is broken

**Category:** Fixture doc bug (Rule 1).

**Found during:** Attempt 2 (re-seeding after a fresh apply).
README.md's documented `kubectl run ... --overrides=...` command embeds a
raw heredoc inside a `jq`-constructed shell string; the nested quoting
breaks under a real shell (`/bin/sh: syntax error: unexpected word
(expecting ")")`) — the JSON payload never reaches the file.

**Fix:** Replaced the heredoc with a base64-encode/decode round trip
(`echo <b64> | base64 -d > path`), which has no nested-quoting hazard.

**Files modified:** `test/integration/kind/testdata/shadow-pair-plan-rung/README.md`.

## 6. [Root-fixed, fixture-only] Missing `Project.Spec.Budget.EvalCapCents`

**Category:** Fixture gap (Task 1's own artifact).

**Found during:** Attempt 2, applying `system-experiment.yaml`. The
experiment halted immediately with `ConditionEvalBudgetHalt=True`,
reason `EvalBudgetNotConfigured`: "Project.Spec.Budget.EvalCapCents is
unset or zero; the operator must allocate eval budget before System-loop
experiments dispatch." `project.yaml` set `budget.absoluteCapCents` but
never `budget.evalCapCents` (Phase 55's System-loop eval-budget gate,
separate from the dispatch budget pool).

**Fix:** `project.yaml` now sets `budget.evalCapCents: 200` alongside
`absoluteCapCents: 500`. The operator-resume step (`tide resume
<project> --system <experiment>`, or the equivalent
`tideproject.k8s/resume-system=true` annotation on the Project) is now a
documented README.md apply-order step.

**Files modified:** `test/integration/kind/testdata/shadow-pair-plan-rung/project.yaml`,
`test/integration/kind/testdata/shadow-pair-plan-rung/README.md`.

## Known, pre-existing, out-of-scope (not re-litigated here)

- `EnvelopeOut.Usage` is never populated by the LangGraph verifier image,
  so the LangGraph sibling's real per-dispatch cost never reaches
  `Project.Status.Budget.CostSpentCents` — already tracked
  (`deferred-items.md` D-1, Phase 55 SUMMARY). Confirmed still true here:
  `out-sibling-1.json`'s `usage` field is absent while `out-sibling-0.json`
  (CLI) carries a real `estimatedCostCents`. Cumulative spend recorded in
  SUMMARY.md is therefore a floor, not an exact total.
