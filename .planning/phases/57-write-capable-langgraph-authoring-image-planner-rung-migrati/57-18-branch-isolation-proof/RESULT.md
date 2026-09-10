# Plan 57-18 — branch-isolation live result

**Lap 5, 2026-07-27, cluster `tide-shadow-rung-18b` (now torn down).**
First lap in which every dispatch reached a real model response with all three
57-16/57-17/57-18 fixes live in the images.

---

## Verdict: MECHANISM PROVEN — GATE STILL FAILS ON ONE ASSERTION

`check_branches.py` reports **FAIL**, on exactly one assertion, for a reason
that is **not** a branch-isolation defect:

```
check_branches.py: FAIL
  - sibling branch(es) carry ZERO commits of their own (log is byte-identical
    to the shared run branch): ['tide/wt-f1962461-fc45-43b1-bad0-c73bc66da6a2']
```

The gate is left failing deliberately. It was not weakened to accommodate this
result, and Task 2's checkpoint is returned **UNAPPROVED**.

## What the evidence does prove

| # | Assertion | Result |
|---|-----------|--------|
| 1 | Two distinct `tide/wt-<uid>` branches, matching the two sibling UIDs | **PASS** |
| 2 | Each branch carries ≥ 1 commit of its own | **FAIL for s1** (see Finding) |
| 3 | The shared run branch carries no sibling commit that belongs on a sibling branch | **PASS** |
| 4 | Both live `in.json` carry `rung: plan` | **PASS** |
| 5 | D-A4 holds live for an ordinary hierarchy planner | **PASS** |

Raw evidence, from `branches.txt`:

```
* master
+ tide/run-shadow-pair-plan-rung-project-1785195343
+ tide/wt-a6a22d07-f68d-4e5e-be90-6e9cb131bb6e     <- s0, CLI reference
+ tide/wt-f1962461-fc45-43b1-bad0-c73bc66da6a2     <- s1, LangGraph candidate
```

**s0 (CLI) committed for real** — this is what DEFECTS.md #2 said never happened:

```
--- git log --oneline tide/run-…-1785195343..tide/wt-a6a22d07-… ---
50e0715 tide: task a6a22d07-f68d-4e5e-be90-6e9cb131bb6e authored
--- git diff --stat ---
 PLAN.md                                 | 74 +++++++++++++++++++++++++++++++++
 children/task-01-add-farewell-func.json | 11 +++++
 children/task-02-update-main.json       | 11 +++++
 children/task-03-farewell-test.json     | 11 +++++
 4 files changed, 107 insertions(+)
```

**Assertion 3 is affirmatively verified, not inferred from absence:** the shared
run branch's own log is captured in `branches.txt` and its tip is
`b909e3b tide: stage planning artifacts (project)` — the project-level staging
commit. `50e0715` is *not* on it. 57-14's run-branch substitution is dead.

**D-G1 on the live wire** (`in-sibling-0.json` / `in-sibling-1.json`): both
carry `role: planner`, `level: plan`, `rung: plan`.

**D-A4 live** (`d-a4-live.txt`): an ordinary plan-level planner dispatch
(Task UID `37293968-…`) ran in this same cluster against this same
`tide-claude-subagent:57-18` image. Its `in.json` contains zero `"rung"` keys,
`/workspace/worktrees/` holds no directory for its UID, and no
`tide/wt-37293968-…` branch exists. The rung marker is doing the discriminating.

## Finding — why s1's branch is empty (root-caused, not guessed)

The LangGraph sibling **did** get its own worktree and its own branch, **did**
run to `Succeeded`, and **did** author a valid 2-child decomposition. What it
never did was write anything *into its worktree* that git could see.

Observed, in order:

1. Its pod log says exactly:
   `planner worktree diff is empty; continuing without a commit (the only output was the children directory)`
   — that message is emitted by `verifier/__main__.py` when
   `commit.commit_worktree()` returns `is_empty=True`.
2. `commit_worktree` is called **unconditionally** and `_run` raises on any
   non-zero git exit, so this was a genuine clean `git status --porcelain`, not
   a swallowed failure.
3. The worktree on the PVC held only `main.go` (tracked) and
   `.tide/planning/project/shadow-pair-plan-rung-project/MILESTONES.md`.
4. `git ls-tree -r --name-only tide/run-…-1785195343` shows **MILESTONES.md was
   already committed on the run branch** by the project-level staging commit.
   The repo has no `.gitignore`. So the tree really was clean.

**Root cause: the two runtimes use different output channels.**
The CLI sibling follows `plan_planner.tmpl`'s rung directive and writes
`PLAN.md` + `children/*.json` *into the worktree* → non-empty diff → commit.
The LangGraph image emits its children through the structured emission tool
into the *envelope* `children/` dir (57-06/57-08's deliberate airtight
child-CRD channel) → nothing lands in the worktree → empty diff → no commit,
which is the documented, intended behavior of that code path.

`fixture-prompt.md` asks only for a decomposition; it never asks for a
`PLAN.md`. So the LangGraph sibling did not fail its prompt — the two images
simply disagree about whether a plan-rung planner's artifact belongs on the
branch or in the envelope.

## Open decision for the operator (Rule 4 — not taken unilaterally)

This is a product-shape question about the candidate under evaluation, and it
changes what 57-15's evaluator would be comparing. It was **not** decided here.

- **Option A — make the LangGraph planner author its plan artifact into the
  worktree** so both siblings are comparable on-branch. Root-fixes the
  asymmetry; requires a candidate-image behavior change (prompt/entrypoint) and
  a re-lap. Makes assertion 2 satisfiable as literally written.
- **Option B — accept the asymmetry**: judge the shadow-pair on the emitted
  children (both produced valid ones), use only the CLI sibling's branch as
  57-15's baseline, and amend the "each with ≥1 commit" assertion to
  "each write-capable sibling that produces worktree output commits it."
  Requires no code change; leaves the two runtimes structurally different.

## BaselineSnapshot.Ref

```
tide/wt-a6a22d07-f68d-4e5e-be90-6e9cb131bb6e
```

Task `shadow-pair-plan-rung-reduce-s0`, UID
`a6a22d07-f68d-4e5e-be90-6e9cb131bb6e`. Byte-identical to line 3 of
`baseline-ref.txt`. This ref is **correct and non-vacuous** — it carries commit
`50e0715` with 107 insertions across 4 files, and it is **not** the shared
`tide/run-…` branch.

**It is recorded here, but NOT released.** 57-15 must not consume it until the
operator answers the decision above.

## Doc fix covered by this release

Both baseline-resolution instructions were corrected to the deterministic
derivation and committed in `f5e6dc1d`:

- `test/integration/kind/testdata/shadow-pair-plan-rung/README.md` step 5
- `test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml` header

Neither file mentions `status.branchName` or `status.git.branchName` any more,
and the now-invalid run-branch fallback paragraph is gone outright. Both cite
`pkg/git.TaskBranchName` as the source of truth. Lap 5 confirms the correction
is right: the derived `tide/wt-<uid>` ref for s0 appears verbatim in
`branches.txt` carrying a real commit, while the run branch does not carry the
sibling's work — exactly the failure mode the old fallback would have caused.

## Cost and teardown

- **46 cents ($0.46)** tracked for lap 5 (`COST.md`; floor — the LangGraph image
  still never populates `EnvelopeOut.Usage`, `deferred-items.md` D-1).
- Cap `absoluteCapCents: 500` never approached. No evaluator dispatch.
- No `SystemExperiment` applied, no `PromotionRecord`, no `tide approve --system`
  (`crd-state.txt`).
- Cluster `tide-shadow-rung-18b` deleted; `kind get clusters` → `No kind clusters found.` (`teardown.txt`).

---

## Operator decision

**PENDING — Task 2's checkpoint has not been answered.**

No approval or rejection has been recorded. This plan's Task 2 is a blocking
`checkpoint:human-verify`; auto-mode was OFF for this run and the executor did
not self-approve. Once the operator answers, their decision and reasoning are to
be written verbatim below, and — on approval — 57-15 is released against the
`BaselineSnapshot.Ref` named above.

**Operator decision — 2026-07-28: ROOT-FIX THE FALSE-GREEN FIRST. Task 2 NOT approved as-is.**

The branch-isolation mechanism is accepted as proven (DEFECTS.md #2 closed for the
CLI sibling; D-G1/D-A4 confirmed live). But 57-18 does not close on Option A or B.
The post-lap finding stands, and its load-bearing claims were re-verified against
live code on 2026-07-28:

- Winner integration is git-merge-only — `IntegrateTaskBranches` → `git merge --no-ff`
  (`pkg/git/integrate.go:70`). An empty sibling branch merges as a silent "Already up
  to date" (exit 0), and the post-merge `git merge-base --is-ancestor` gate passes for a
  ref equal to the run-branch tip → green push, nothing promoted.
- The only Task-parent reporter Job is `TraceOnly: true`
  (`internal/controller/task_controller.go:1528` → `cmd/tide-reporter/main.go:296`
  early-returns before materialization), so no envelope/child-CRD carrier exists in the
  winner path.
- `stampTidepoolWinner` sets only `LabelTidepoolWinner="true"` (`tidepool.go:281`); the
  winner produces a label, not an integration.

Decision: neither A (masks the gap by forcing the candidate to emit unrequested files)
nor B (releases 57-15 into the false-green path) is acceptable. Close the false-green
**first**, via a gap-closure plan (57-19): give the winner-integration path a
child-CRD/envelope leg for rung planners whose product is `ChildCRDs`, **or** make an
empty winner branch a hard error instead of a silent no-op. Only after that lands do we
finalize assertion #2's wording and release 57-15's billable lap.

57-15 remains HELD. `BaselineSnapshot.Ref` `tide/wt-a6a22d07-f68d-4e5e-be90-6e9cb131bb6e`
is recorded but NOT released. `check_branches.py` was NOT weakened.

Next action: `/gsd:plan-phase 57 --gaps` to author 57-19.

---

## Post-lap finding — assertion #2 is mis-specified AND the fallback is a false-green

Two things surfaced after the lap, during orchestrator review. Neither changes the
evidence above; both change what "closing this plan" means.

### (a) Assertion #2 encodes a CLI-shaped assumption

`fixture-prompt.md` asks the planner to *"Decompose this plan into Tasks"* and names
three deliverables. It never asks for a `PLAN.md`. The LangGraph sibling emitted its
children through the structured tool into the envelope — exactly what was requested.
The CLI sibling passes assertion #2 only as a side effect of volunteering an
unrequested 74-line `PLAN.md`.

So "each branch carries ≥ 1 commit" tests *how* a planner emits, not *whether* it
planned. That framed the fork as: (A) change the candidate image to write files, (B)
accept the asymmetry and judge on emitted children, or (C) tighten the prompt to
demand a `PLAN.md` from both.

### (b) Option B does not work today — envelope-only winners integrate to nothing

Traced in the manager/reporter/push code (no speculation; call sites cited):

- Winner selection produces only a **label**: `out.Reduce.Winner` →
  `stampTidepoolWinner` sets `LabelTidepoolWinner="true"` and nothing else
  (`internal/controller/task_controller.go:3110-3145`,
  `internal/controller/tidepool.go:256-310`).
- Its only consumer is `succeededTaskBranches`
  (`internal/controller/git_writer.go:97-105`), which contributes the winner's
  `tide/wt-<uid>` to `--integrate-task-branches`
  (`internal/controller/push_helpers.go:208-211` → `cmd/tide-push/main.go:835-836`).
- Integration is **git-merge-only** — `git merge --no-ff <taskBranch>`
  (`pkg/git/integrate.go:70-132`). There is no envelope/child-CRD leg in the winner
  path at all.
- **When the winner's branch is empty it silently no-ops and reports green.** The ref
  equals the run-branch tip, so the merge is "Already up to date", exit 0, no commit
  (`pkg/git/integrate_test.go:122-139` asserts exactly this shape); `IntegrateTaskBranches`
  only errors on non-zero exit, so it returns nil; and the post-merge gate
  `verifyIntegrationComplete` (`cmd/tide-push/main.go:1129-1144`) uses
  `git merge-base --is-ancestor`, which is TRUE for a ref equal to the tip. Result:
  no commits, no CRDs, no error, verified-complete push.
- No envelope fallback exists. `reporter.MaterializeChildCRDs` has one production
  caller (`cmd/tide-reporter/main.go:392`), gated to `Project|Milestone|Phase|Plan`
  parents (`:504-534`), and the only reporter Job spawned for a Task parent is
  `TraceOnly: true` (`internal/controller/task_controller.go:1523-1528`), which returns
  at `cmd/tide-reporter/main.go:296-303` before materializing. So **no** sibling's
  children are materialized — no loser-children leak, but no carrier for the winner
  either.

**Consequence for 57-15:** if the LangGraph image wins the promotion lap, TIDE
promotes *nothing* and reports success. Amending assertion #2 to judge on emitted
children — without closing this — would release a billable lap into a false-green
integration path. That is a product defect, not a fixture problem.

**Ambiguity named:** only `internal/controller`, `cmd/tide-reporter`, and `cmd/tide-push`
were traced. If some harness outside those materializes Task-parented children, it was
not found — `MaterializeChildCRDs` has exactly one non-test call site and
`internal/controller/dispatch_helpers.go:903`'s exported wrapper has zero non-test callers.

### Recommended shape (NOT approved — operator's call)

Close the false-green first, then decide the assertion. Concretely: either give the
winner path an envelope/child-CRD integration leg for rung planners whose product is
`ChildCRDs`, or make an empty winner branch a hard error instead of a silent
"Already up to date". Until one of those lands, neither B nor C is safe to release
57-15 on, and A only masks the gap by forcing the candidate to emit files it was
never asked for.
