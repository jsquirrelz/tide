---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 18
subsystem: agentic-dispatch
tags: [worktree, git, langgraph, claude-code, kind, gap-closure, checkpoint-pending]

requires:
  - phase: 57 (plans 57-16, 57-17)
    provides: "D-G1 Rung field on EnvelopeIn; EnsureWorktree gated on IsRepoWriteCapable(); cmd.Dir wired for write-capable dispatches; plan_planner.tmpl worktree directive"
provides:
  - "Deterministic commit for every write-capable planner dispatch (env.IsRepoWriteCapable()), not just Role==\"executor\" — DEFECTS.md #2's remaining gap, now proven closed LIVE for the CLI sibling"
  - "plan_planner.tmpl rung directive corrected to NOT ask the model to run git itself (unsafe under --permission-mode acceptEdits)"
  - "LangGraph verifier RECURSION_LIMIT raised 50 -> 100 for the 5-tool planner role"
  - "shadow-pair-plan-rung fixture's two baseline-resolution instructions corrected to the deterministic tide/wt-<uid> derivation"
  - "Live lap-5 evidence bundle: two distinct per-sibling branches, s0 carrying a real commit; D-G1 and D-A4 both confirmed on the live wire"
  - "A resolved, non-vacuous BaselineSnapshot.Ref candidate: tide/wt-a6a22d07-f68d-4e5e-be90-6e9cb131bb6e (recorded, NOT released)"
affects:
  - "plan 57-15 (billable promotion lap) — still HELD: a valid baseline ref now exists, but the operator checkpoint releasing it is unanswered"
  - "Phase 57.1's remaining rungs — inherit the fix, the corrected fixture docs, and the open CLI-vs-LangGraph output-channel question"

tech-stack:
  added: []
  patterns:
    - "Deterministic Go-side CommitWorktree gated on the shared IsRepoWriteCapable() predicate, mirroring the LangGraph sibling's non-agentic commit_worktree — never rely on a model's own Bash tool call for a required git operation under --permission-mode acceptEdits (Write/Edit only, not Bash)"
    - "Two write-capable runtimes in one shadow-pair can disagree about WHERE their artifact lands (worktree file vs structured envelope emission); a branch-level assertion silently encodes a preference for one of them"

key-files:
  created:
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-18-branch-isolation-proof/RESULT.md
  modified:
    - cmd/claude-subagent/main.go
    - cmd/claude-subagent/commit_test.go
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/prompt_templates_test.go
    - internal/subagent/common/templates/plan_planner.tmpl
    - test/integration/kind/testdata/shadow-pair-plan-rung/README.md
    - test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-18-branch-isolation-proof/ (full bundle re-captured from lap 5)

key-decisions:
  - "Root-caused DEFECTS.md #2's remaining half to cmd/claude-subagent/main.go gating CommitWorktree on Role==\"executor\" instead of the shared IsRepoWriteCapable() predicate — now confirmed LIVE: sibling s0's branch carries commit 50e0715 with PLAN.md + 3 children JSONs"
  - "Did NOT weaken check_branches.py to make the gate pass. It still reports FAIL on the one assertion that genuinely does not hold (s1's branch has no commit of its own)"
  - "Did NOT decide the CLI-vs-LangGraph output-channel asymmetry unilaterally (Rule 4): changing where the LangGraph planner writes its artifact alters what 57-15's evaluator compares, so it is presented as an Option A/B operator decision at Task 2's checkpoint"
  - "Did NOT self-approve Task 2's blocking checkpoint and did NOT release 57-15, even though a correct non-vacuous baseline ref now exists"

requirements-completed: []

duration: "~1h (lap 5, resume session) on top of the prior session's ~2h"
completed: "2026-07-27 (Task 1 done; Task 2 checkpoint PENDING operator review)"
---

# Phase 57 Plan 18: Branch-Isolation Gap Closure Summary

**A live cheap-tier lap proved the branch-isolation mechanism end-to-end — two distinct per-sibling `tide/wt-<uid>` branches, the CLI sibling committing for real onto its own branch and not onto the shared run branch — and simultaneously surfaced that the LangGraph sibling's branch is empty because that runtime emits its artifact through the envelope rather than the worktree.**

## Performance

- **Started (this lap):** 2026-07-27T23:20Z (fixture apply on the warm cluster)
- **Completed (this lap):** 2026-07-27T23:55Z
- **Tasks:** 1 of 2 (Task 1 complete; Task 2 is a blocking `checkpoint:human-verify`, returned unapproved)
- **Live spend:** 46 cents this lap; 319 cents ($3.19) across both sessions, against a $5 cap
- **Dispatches:** 3 (one ordinary plan planner + both tidepool siblings), all `Succeeded`, single attempt

## Accomplishments

- **Proved the fix live.** Sibling s0 (CLI reference, `tide-claude-subagent:57-18`) committed `50e0715 tide: task a6a22d07-… authored` onto its own `tide/wt-a6a22d07-…` branch — PLAN.md plus three `children/*.json`, 107 insertions. This is precisely what DEFECTS.md #2 recorded as never happening.
- **Verified assertion 3 affirmatively, not by absence.** The shared run branch's own log is captured alongside both sibling logs; its tip is still `b909e3b tide: stage planning artifacts (project)`. The sibling's commit is not on it. 57-14's run-branch substitution is dead, which is exactly why the fixture's baseline instructions had to change.
- **D-G1 observed on the live wire:** both `in-sibling-{0,1}.json` carry `role: planner`, `level: plan`, `rung: plan`.
- **D-A4 observed live, in the same cluster and same image:** an ordinary plan-level planner dispatch (Task UID `37293968-…`) produced an `in.json` with zero `"rung"` keys, no `/workspace/worktrees/<uid>/` directory and no `tide/wt-<uid>` branch. The rung marker is doing the discriminating, not the role.
- **Ran clean on the first attempt.** The prior session needed four; this lap needed one, after cheaply verifying the loaded images actually carried the fixes (`grep -a IsRepoWriteCapable` on the binary, `RECURSION_LIMIT = 100` in the Python) rather than trusting build timestamps.
- **Resolved the baseline handoff.** `baseline-ref.txt` now names a real, non-vacuous ref carrying a real commit — recorded, not released.
- **`make lint` clean** (`0 issues.`), including the DAG-05 / SUB-01 forbidden-import gates.
- **Did NOT achieve:** a lap where *both* branches carry a commit. That assertion is not met, and `check_branches.py` says so.

## Task Commits

1. **Task 1 (prior session — code fixes):** `a3d1c576` (fix) — deterministic commit gate widened to `IsRepoWriteCapable()`, corrected template directive, `RECURSION_LIMIT` 50→100
2. **Task 1 (prior session — fixture docs):** `f5e6dc1d` (docs) — README step 5 + `system-experiment.yaml` header baseline-resolution correction
3. **Task 1 (prior session — partial evidence):** `2a5a8223` (docs)
4. **Task 1 (this lap — live evidence + RESULT.md):** `95b008f3` (docs)

**Task 2 was NOT executed** — see "Checkpoint" below.

_No `test(...)`/TDD-gate commits: this plan is `type: execute`, not `type: tdd`._

## Verification

`check_branches.py` — the plan's own gating checker — **FAILS**, deliberately and honestly:

```
check_branches.py: FAIL
  - sibling branch(es) carry ZERO commits of their own (log is byte-identical
    to the shared run branch): ['tide/wt-f1962461-fc45-43b1-bad0-c73bc66da6a2']
```

| Assertion | Result |
|-----------|--------|
| Two distinct `tide/wt-<uid>` branches matching the two sibling UIDs | PASS |
| Each branch carries ≥ 1 commit of its own | **FAIL for s1** |
| Run branch free of the sibling commit that belongs on a sibling branch | PASS |
| Both live `in.json` carry `rung: plan` | PASS |
| D-A4 holds live for an ordinary hierarchy planner | PASS |

Other acceptance criteria, all confirmed by grep: `status.branchName` / `status.git.branchName` gone from both fixture files (0 each); `metadata.uid`, `tide/wt-` and `TaskBranchName` present in README (3/3/1) and `metadata.uid` in `system-experiment.yaml` (2); bundle secret-scan 0 matches; no `PromotionRecord`; teardown recorded (`No kind clusters found.`).

**Not run this lap:** `make test-int` and `make verify-dashboard-freshness`. No Go, chart, dashboard or `test/integration/kind` **source** file changed in this lap — only `.planning/` evidence — and the code changes from the prior session are covered by `make lint` (clean) plus the unit suites that session ran. They should be run before this plan is treated as closed.

## The finding (root-caused, not guessed)

The LangGraph sibling got its own worktree and its own branch, ran to `Succeeded`, and authored a valid two-child decomposition. It simply wrote nothing into its worktree that git could see:

1. Its pod log: `planner worktree diff is empty; continuing without a commit (the only output was the children directory)` — emitted when `commit.commit_worktree()` returns `is_empty=True`.
2. `commit_worktree` is called unconditionally, and `_run` raises on any non-zero git exit — so this was a genuinely clean `git status --porcelain`, not a swallowed failure.
3. The worktree held only `main.go` (tracked) and `.tide/planning/…/MILESTONES.md`.
4. `git ls-tree` on the run branch shows `MILESTONES.md` was **already committed there** by the project-level staging commit, and the repo has no `.gitignore`. The tree really was clean.

**Root cause: the two runtimes use different output channels.** The CLI sibling follows `plan_planner.tmpl`'s rung directive and writes `PLAN.md` + `children/*.json` into the worktree → non-empty diff → commit. The LangGraph image emits children through its structured emission tool into the *envelope* `children/` dir (57-06/57-08's deliberate airtight child-CRD channel) → nothing reaches the worktree → empty diff → no commit, which is that code path's documented, intended behavior. `fixture-prompt.md` only ever asked for a decomposition; it never asked for a `PLAN.md`. The LangGraph sibling did not fail its prompt.

## Checkpoint — Task 2 NOT approved

Task 2 is `checkpoint:human-verify` with `gate="blocking"`, and auto-mode was OFF. It is returned to the operator unanswered. `RESULT.md` carries an explicit `## Operator decision — PENDING` section awaiting a verbatim response, and 57-15 remains held.

The operator decision is a Rule 4 fork the executor did not take:

- **Option A — make the LangGraph planner author its plan artifact into the worktree**, so both siblings are comparable on-branch. Root-fixes the asymmetry; needs a candidate-image behavior change and a re-lap; makes the assertion satisfiable as literally written.
- **Option B — accept the asymmetry**: judge the pair on emitted children (both produced valid ones), use only the CLI sibling's branch as 57-15's baseline, and amend the assertion to "each write-capable sibling that produces worktree output commits it."

## Deviations from Plan

### Auto-fixed Issues (prior session, re-confirmed live this lap)

**1. [Rule 1 — bug] CLI sibling reported Succeeded without ever committing**
- **Issue:** `cmd/claude-subagent/main.go` gated the deterministic `CommitWorktree` call on `Role=="executor"`; a rung-marked planner (`Role=="planner", Rung=="plan"`) never reached it.
- **Fix:** gate widened to `env.IsRepoWriteCapable()`.
- **Verification:** unit tests green in the prior session; **confirmed live this lap** — commit `50e0715` on `tide/wt-a6a22d07-…`.
- **Commit:** `a3d1c576`.

**2. [Rule 1 — bug] LangGraph sibling exhausted its recursion limit on the planner role**
- **Issue:** `RECURSION_LIMIT = 50` was tuned for the 2-tool verifier role; the plan-rung planner carries 5 tools.
- **Fix:** raised to 100.
- **Verification:** pytest green; **confirmed live this lap** — the sibling completed a full explore/author/emit loop with no recursion failure.
- **Commit:** `a3d1c576`.

**3. [Rule 1 — bug] The literal git-command prompt directive was itself unsafe**
- **Issue:** under `--permission-mode acceptEdits` (Write/Edit auto-approved, Bash not), a model-invoked `git commit` either no-ops or kills the `claude` CLI (`claude exit 1`).
- **Fix:** directive now tells the model explicitly NOT to run git itself.
- **Verification:** unit tests green; **confirmed live this lap** — the CLI sibling completed normally and the Go-side post-step did the committing.
- **Commit:** `a3d1c576`.

### Surfaced, root-caused, NOT fixed (Rule 4 — operator decision)

**4. CLI and LangGraph siblings disagree about where a plan-rung artifact belongs**
- See "The finding" above. Fixing it changes the candidate image's behavior and therefore what 57-15's evaluator compares, so it is a scope/product decision, not an auto-fix. Presented as Option A/B at Task 2's checkpoint.

### Cleared

**5. Anthropic account credit exhaustion (prior session's blocker)** — resolved before this lap; `BLOCKER.md` is marked HISTORICAL and superseded by `RESULT.md`.

**Total deviations:** 3 auto-fixed (Rule 1, all now live-confirmed) + 1 surfaced for operator decision (Rule 4) + 1 external blocker cleared.

## Issues Encountered

- An ordinary plan-level planner dispatch fired again before the fixture's `Validated` stamp landed, despite stamping it as early as the Plan object existed — the reconciler wins that race. Harmless and useful (it supplies the D-A4 evidence), but the fixture README's step ordering cannot actually prevent it; treat that dispatch as expected, not as a defect.
- The debug pod mounts the PVC at `/pvc`, so `git status` run *inside a worktree* from that pod fails with `fatal: not a git repository: /workspace/repo.git/worktrees/…` — the worktree's `.git` file records the pod-side `/workspace` path. Read the bare repo directly (`git -C <pvc>/repo.git`) instead of operating inside a worktree from a debug pod.

## Next Phase Readiness

**57-15 is NOT released.** A correct, non-vacuous `BaselineSnapshot.Ref` now exists (`tide/wt-a6a22d07-f68d-4e5e-be90-6e9cb131bb6e`, commit `50e0715`), but the blocking operator checkpoint is unanswered and `check_branches.py` still fails.

On **Option A**, a re-lap is needed after the candidate-image change; the recipe is unchanged and now single-attempt reliable. On **Option B**, the assertion and `check_branches.py` need amending, after which the recorded baseline ref can be lifted straight into 57-15. Either way, run `make test-int` and `make verify-dashboard-freshness` before closing.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-27 (Task 1 complete; Task 2 checkpoint pending)*

## Self-Check: PASSED

```
FOUND: 57-18-branch-isolation-proof/branches.txt
FOUND: 57-18-branch-isolation-proof/sibling-uids.txt
FOUND: 57-18-branch-isolation-proof/in-sibling-0.json
FOUND: 57-18-branch-isolation-proof/in-sibling-1.json
FOUND: 57-18-branch-isolation-proof/d-a4-live.txt
FOUND: 57-18-branch-isolation-proof/crd-state.txt
FOUND: 57-18-branch-isolation-proof/COST.md
FOUND: 57-18-branch-isolation-proof/RESULT.md
FOUND: 57-18-branch-isolation-proof/baseline-ref.txt
FOUND: 57-18-branch-isolation-proof/teardown.txt
FOUND: 57-18-branch-isolation-proof/check_branches.py
FOUND: 57-18-SUMMARY.md   (57-18-SUMMARY.partial.md removed)
FOUND commit a3d1c576 (Task 1 — code fixes, prior session)
FOUND commit f5e6dc1d (Task 1 — fixture docs, prior session)
FOUND commit 2a5a8223 (Task 1 — partial evidence, prior session)
FOUND commit 95b008f3 (Task 1 — lap-5 live evidence + RESULT.md)
FOUND commit 0abf889b (docs — this summary)
```

Artifacts exist and commits are on `main`. Note that the plan's own gating
checker `check_branches.py` still reports FAIL by design — the self-check
verifies that this summary's claims are backed by real files and real commits,
not that the plan's success criteria are all met. They are not: Task 2's
checkpoint is unanswered.

kind cluster `tide-shadow-rung-18b` confirmed deleted (`kind get clusters` →
"No kind clusters found.").
