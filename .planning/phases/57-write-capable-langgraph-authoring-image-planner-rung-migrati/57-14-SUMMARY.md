---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 14
subsystem: system-loop-fixtures
tags: [fixture, shadow-pair, tidepool, system-loop, kind, worktree, live-proof]
status: complete
requires:
  - 57-08 (LangGraph unified authoring/verifier image)
  - 57-12 (egress proxy fix + kind install pattern)
  - 57-13 (shadow-pair rung schema: TidepoolSpec.Rung/SiblingOverrides, ShadowPairRef)
provides:
  - "test/integration/kind/testdata/shadow-pair-plan-rung/ — the rung-parameterized fixture directory, live-proven end-to-end"
  - "verifier.commit.ensure_worktree — the LangGraph write-capable planner's worktree-materialization pre-step"
  - ".planning/phases/57-.../57-14-rung1-mechanics/ — cheap-tier live-run evidence + defect register"
affects:
  - "plan 57-15 (billable promotion lap) — consumes this fixture + the worktree fix directly"
  - "Phase 57.1's remaining three rungs — reuse this directory by changing 3 values"
  - "a future gap-closure plan — must resolve DEFECTS.md #2 (CLI sibling branch-per-sibling gap) before Phase 57.1 rungs reuse this fixture"
tech-stack:
  added: []
  patterns:
    - "Config-declared tidepool Task (Tidepool.Reduce != nil, no group label) auto-expands to N siblings server-side — no hand-authored sibling YAML"
    - "spec.tidepool.rung + siblingOverrides materializes a Task-parented dispatch as a genuine planner (Role=planner, Level=<rung>) instead of an executor look-alike"
    - "Deterministic (non-agentic, non-tool-call) git bootstrap steps live in verifier/commit.py, never as a LangChain tool — mirrors the existing commit_worktree discipline for the new ensure_worktree pre-step"
key-files:
  created:
    - test/integration/kind/testdata/shadow-pair-plan-rung/project.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/fixture-prompt.md
    - test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/system-candidate.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/per-namespace-resources.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/README.md
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-14-rung1-mechanics/ (evidence directory)
  modified:
    - cmd/tide-langgraph-verifier/verifier/commit.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
decisions:
  - "Fixture reuses examples/projects/medium's already-shipped in-cluster git remote (cross-namespace Service DNS) instead of duplicating a git-http-server/demo-remote-init Deployment in this directory — the plan's own artifact list scopes this fixture to Project/Task/SystemCandidate/SystemExperiment/prompt only, and medium is a permanent fixture unlikely to be deleted out from under a throwaway one."
  - "Both sibling images are committed as __CLI_IMAGE__/__LANGGRAPH_IMAGE__ placeholder tokens, substituted via sed at apply time — satisfies the plan's env/kustomize-substitution requirement without a live cluster to test against at author time."
  - "Root-fixed the LangGraph worktree gap as a deterministic Python pre-step (verifier.commit.ensure_worktree) called before the agent loop, not as a LangChain tool — mirrors commit_worktree's own non-agentic discipline (the model decides neither WHEN nor WHAT for either git bootstrap step)."
  - "Deliberately did NOT broaden internal/harness/worktree.go's EnsureWorktree (the CLI subagent's own Go-side gate) to also cover role=planner — doing so only fixes half the problem (the CLI subagent never sets cmd.Dir, and plan_planner.tmpl has no worktree-location instruction for the CLI to act on), and there is no envelope field today distinguishing an ordinary hierarchy planner from a write-capable rung sibling for template conditioning. Routed to a follow-up gap-closure plan (DEFECTS.md #2) rather than a rushed, wide-blast-radius Go change."
metrics:
  duration: "~1h (Task 1, context-constrained session) + ~3h (Task 2, this session)"
  completed: "2026-07-25"
---

# Phase 57 Plan 14: Plan-Rung Shadow-Pair Fixture + Cheap-Tier Mechanics Lap Summary

The plan-rung shadow-pair fixture is authored, live-proven end-to-end on a
fresh kind cluster at cheap-tier cost, and the run surfaced and root-fixed a
first-time-exercised product defect: the write-capable LangGraph planner had
no way to materialize its own git worktree before writing to it.

## What This Plan Delivered

### Task 1 — the fixture (complete, committed `fcd5e888`, prior session)

`test/integration/kind/testdata/shadow-pair-plan-rung/` — a rung-parameterized
fixture directory modeled on `billable-judge-fixture/`'s config-declared
tidepool pattern, adapted for a **plan-rung** shadow pair per plan 57-13's
schema (`TidepoolSpec.Rung`, `TidepoolSpec.SiblingOverrides`, `ShadowPairRef`):

- **`project.yaml`** — Namespace + workspace PVC + provider Secret (stub key,
  static-checks only) + Project + hand-authored Milestone/Phase/Plan.
  `spec.subagent.levels.plan.image` pinned to `__CLI_IMAGE__` (the
  pre-promotion state). `targetRepo` points at `examples/projects/medium`'s
  already-shipped in-cluster git remote.
- **`fixture-prompt.md`** — the plan-level decomposition prompt both siblings
  render into `plan_planner.tmpl`'s "Original prompt:" section. Three named,
  checkable deliverables against `examples/tide-demo-fixture`'s `main.go`
  (add `Farewell`, wire it into `main()`, add a table-driven test).
- **`tidepool-task.yaml`** — the single config-declared reduce-shaped Task:
  `n: 2`, `rung: plan` (group-level), `siblingOverrides: [{image:
  __CLI_IMAGE__}, {image: __LANGGRAPH_IMAGE__}]` (index 0 = REFERENCE, index
  1 = CANDIDATE), `reduce: {strategy: quorum, minSuccess: 2}`.
- **`system-candidate.yaml`** — `kind: runtime`, `target: {level: plan,
  field: image, value: __LANGGRAPH_IMAGE__}`.
- **`system-experiment.yaml`** — `shadowPair: {tidepoolGroup:
  shadow-pair-plan-rung-reduce, rung: plan}`, `baseline.ref` a documented
  placeholder filled in post-run.
- **`README.md`** — full apply order, a file-purpose table, and the
  "reusing this fixture for another rung" section.

Full schema-research grounding and offline-validation results are recorded
in this plan's prior partial summary (superseded by this file) and preserved
in commit `fcd5e888`'s message.

### Task 2 — the live cheap-tier mechanics lap (this session)

Stood up a fresh kind cluster (`tide-shadow-rung`), built and loaded all 10
required images, installed the chart (stub-subagent as the cluster-wide
default, matching `suite_test.go`'s own convention — only
`spec.subagent.levels.plan.image` resolves to a real image), applied
`examples/projects/medium`'s git remote infra, then applied the fixture.

**Six live assertions, all confirmed with captured evidence** (see
`57-14-rung1-mechanics/`):

1. **Distinct images** — `crd-state.txt` / Job specs: s0 =
   `tide-claude-subagent:test`, s1 = `tide-langgraph-verifier:test`.
2. **Uniform role/level** — both `in-sibling-{0,1}.json`: `role=planner`,
   `level=plan`.
3. **LangGraph produced schema-valid children** — `children-sibling-1/`
   has 2 files, both `kind: Task` (in the five-Kind allowlist).
4. **Branch-per-sibling** — holds for the CANDIDATE (LangGraph) sibling
   (`tide/wt-2239b3e6-...`, confirmed via `git branch -a` from a debug pod);
   does **not** hold for the REFERENCE (CLI) sibling, which committed to the
   shared run branch instead. Root-caused and documented as a deferred,
   architectural gap — see Deviations below and `DEFECTS.md` #2.
5. **Trace-only invariant held** — `kubectl get plan,task` shows only the
   fixture's own hand-authored objects; neither sibling's children
   materialized into real CRs.
6. **No promotion applied** — `SystemExperiment` reached `AwaitingApproval`
   with `Status.Evaluation={"decision":"BLOCKED", ...}` populated;
   `Project.Spec.Subagent.Levels.plan.Image` unchanged
   (`ghcr.io/jsquirrelz/tide-claude-subagent:test`). No `tide approve
   --system` was run.

Cluster torn down at the end (`kind delete cluster --name tide-shadow-rung`,
confirmed via `kind get clusters`).

## Task Commits

1. **Task 1: Author the plan-rung shadow-pair fixture** — `fcd5e888` (feat,
   prior session)
2. **Task 2: Cheap-tier mechanics lap on a fresh kind cluster** — `cbd6332e`
   (feat, this session) — includes the root-fixed LangGraph worktree defect,
   the four root-fixed fixture-only gaps, and the full evidence directory

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - missing critical functionality, Task 1] Fixture needs a git remote but the plan's file list doesn't include git-http-server plumbing**
- **Found during:** Task 1 authoring.
- **Fix:** Pointed `targetRepo` at `examples/projects/medium`'s existing
  in-cluster git remote instead of duplicating a git-http-server Deployment.
- **Files modified:** `project.yaml`, `README.md`.
- **Commit:** `fcd5e888`.

**2. [Rule 1 - bug, Task 2, first-time-exercised] LangGraph write-capable planner had no worktree materialization path**
- **Found during:** Task 2's first live dispatch — s1 exited 1,
  `commit-failed: ... cannot change to '/workspace/worktrees/<uid>': No such
  file or directory`.
- **Root cause:** `internal/harness/worktree.go`'s `EnsureWorktree`
  short-circuits (no worktree) for any `Role != "executor"` — a plan 03-07
  D-A4 invariant, correct when planners never touched the repo. Phase 57
  (plan 57-06) broke that invariant for the LangGraph image
  (`agent.ROLE_REGISTRY` grants `write_file`/`edit_file` to `role="planner"`
  unconditionally) without ever wiring the materialization step the write
  tools assume exists. The CLI sibling doesn't hit this because Claude
  Code's own bash access self-heals (see deviation 5 below for what that
  self-heal actually does).
- **Fix:** Added `verifier.commit.ensure_worktree(task_uid, branch,
  worktree_dir)` — deterministic, non-agentic, mirrors `pkg/git.AddWorktree`
  — called in `__main__.py`'s `main()` right after Role validation, before
  the agent loop starts.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/commit.py`,
  `cmd/tide-langgraph-verifier/verifier/__main__.py`.
- **Verified:** Rebuilt the image, reloaded into kind, re-ran the tidepool
  Task. Sibling s1 reached `Succeeded` with 2 real children committed on its
  own branch. Full `make test-langgraph-verifier` run: 167/167 passed (no
  regressions). `go build ./...` and `go test ./internal/harness/...` both
  clean (no Go files touched by this fix).
- **Commit:** `cbd6332e`.

**3. [Rule 2 - missing critical functionality, Task 2] Missing per-namespace ServiceAccounts/RBAC**
- **Found during:** Task 2 attempt 1 — every dispatch Job FailedCreate'd,
  `serviceaccount "tide-subagent"/"tide-reporter" not found`.
- **Fix:** Added `per-namespace-resources.yaml` (SAs + Roles + RoleBindings
  for `tide-subagent`/`tide-push`/`tide-reporter`), mirroring
  `examples/projects/medium`'s file. Updated README's apply order.
- **Files modified:** `per-namespace-resources.yaml` (new), `README.md`.
- **Commit:** `cbd6332e`.

**4. [Rule 3 - blocking issue, Task 2] kind's WaitForFirstConsumer PVC deadlock**
- **Found during:** Task 2 attempt 1 — `Project` reconciler stuck logging
  "shared PVC not yet Bound; requeueing" indefinitely.
- **Fix:** Documented + applied the same throwaway pause-Pod prewarm pattern
  `test/integration/kind/suite_test.go`'s `pvcPrewarmPod` already uses, as a
  new README apply-order step.
- **Files modified:** `README.md`.
- **Commit:** `cbd6332e`.

**5. [Rule 1 - bug, Task 2] README's seed-prompt heredoc command is broken**
- **Found during:** Task 2, re-seeding the prompt after a fresh apply — real
  shell syntax error from nested heredoc-inside-jq-string quoting.
- **Fix:** Replaced with a base64 encode/decode round trip.
- **Files modified:** `README.md`.
- **Commit:** `cbd6332e`.

**6. [Rule 3 - blocking issue, Task 2] Missing `Project.Spec.Budget.EvalCapCents`**
- **Found during:** Task 2, applying `system-experiment.yaml` —
  `ConditionEvalBudgetHalt=EvalBudgetNotConfigured`.
- **Fix:** `project.yaml` now sets `budget.evalCapCents: 200`. Documented
  the `tide resume --system` / `tideproject.k8s/resume-system=true`
  annotation step in README.
- **Files modified:** `project.yaml`, `README.md`.
- **Commit:** `cbd6332e`.

### Found, Root-Caused, Deferred (NOT worked around)

**7. [Rule 4 - architectural] CLI sibling commits to the shared run branch instead of its own sibling branch**
- **Found during:** Task 2 attempt 2, verifying assertion #4. `git branch
  -a` from a debug pod shows only ONE per-task branch
  (`tide/wt-2239b3e6-...`, the LangGraph sibling). The CLI sibling has no
  `tide/wt-<uid>` branch — its real commit landed on the shared run branch.
- **Root cause (three-part, full detail in `DEFECTS.md` #2):**
  `harness.EnsureWorktree` short-circuits for the CLI too (same Role gate as
  defect 2 above); `subagent.go`'s `Run()` never sets `cmd.Dir` for the
  `claude` subprocess; and the ONLY thing that tells a dispatch where its
  worktree lives is a prompt-template instruction
  (`task_executor.tmpl` has one, `plan_planner.tmpl` — the template BOTH
  shadow-pair siblings render — does not). Claude Code found the
  already-checked-out run-branch worktree on its own and committed there.
- **Why deferred, not fixed here:** there is no field on `EnvelopeIn` today
  that distinguishes "ordinary hierarchy planner" (must stay read-only of
  the repo) from "write-capable rung sibling" (must write+commit) — both
  render the SAME template with the SAME Role/Level. A correct fix needs a
  real design decision (a new envelope discriminator, or a redefinition of
  what `Role == "planner"` means system-wide), not a same-file patch. This
  is Rule 4 territory — routed to a follow-up gap-closure plan rather than
  a rushed fix under this session's remaining budget.
- **Impact on this plan's own success criteria:** assertion #4 holds for
  the CANDIDATE (LangGraph) sibling — the side Phase 57 is actually
  migrating — but not for the REFERENCE (CLI) sibling. The floor-verdict
  evaluator was given the run branch (which does contain the CLI sibling's
  real, isolated diff, just not on its own ref) as `baseline.ref`, a
  documented substitution, not a silent one.
- **Recommendation:** resolve before Phase 57.1's remaining three rungs
  reuse this fixture, since every rung shares this gap. Full writeup in
  `.planning/phases/57-.../57-14-rung1-mechanics/DEFECTS.md`.

## Known Stubs

None in the committed fixture files — every placeholder (`__CLI_IMAGE__`,
`__LANGGRAPH_IMAGE__`, `__CLI_SIBLING_BRANCH__`) is a documented,
apply-time-substituted token. `system-experiment.yaml`'s `baseline.ref`
placeholder is explicitly called out as not-appliable-as-is in both the
file's header comment and the README.

## Threat Flags

None beyond the plan's own `<threat_model>`. T-57-14-04 (secrets in captured
evidence) was actively verified: `manager.log` and `crd-state.txt` were
grepped for API-key/bearer-token patterns before committing — clean. The
real Anthropic API key (from `~/.tide/anthropic.key`) was substituted into
the provider Secret via `kubectl create secret ... --dry-run=client | kubectl
apply -f -` and never echoed to any captured artifact.

## Self-Check: PASSED

```
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/project.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/fixture-prompt.md
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/system-candidate.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/per-namespace-resources.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/README.md
FOUND: cmd/tide-langgraph-verifier/verifier/commit.py (ensure_worktree)
FOUND: cmd/tide-langgraph-verifier/verifier/__main__.py (ensure_worktree call site)
FOUND: .planning/phases/57-.../57-14-rung1-mechanics/{DEFECTS.md,RUN-INFO.md,run.log,run.clean.log,manager.log,crd-state.txt,floor-verdict.json,children-sibling-0/,children-sibling-1/}
FOUND commit fcd5e888 (Task 1)
FOUND commit cbd6332e (Task 2)
```

kind cluster `tide-shadow-rung` confirmed deleted (`kind get clusters` →
"No kind clusters found").
