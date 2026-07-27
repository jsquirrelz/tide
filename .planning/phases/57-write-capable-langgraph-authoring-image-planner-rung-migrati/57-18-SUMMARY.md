---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 18
subsystem: agentic-dispatch
tags: [worktree, git, langgraph, claude-code, kind, gap-closure, blocked]

requires:
  - phase: 57 (plan 57-16, 57-17)
    provides: "D-G1 Rung field on EnvelopeIn; EnsureWorktree gated on IsRepoWriteCapable(); cmd.Dir wired for write-capable dispatches; plan_planner.tmpl worktree directive"
provides:
  - "Deterministic commit for every write-capable planner dispatch (env.IsRepoWriteCapable()), not just Role==\"executor\" — closes DEFECTS.md #2's actual remaining gap"
  - "plan_planner.tmpl rung directive corrected to NOT ask the model to run git itself (a live lap showed that instruction is unsafe under --permission-mode acceptEdits)"
  - "LangGraph verifier RECURSION_LIMIT raised 50 -> 100 for the 5-tool planner role"
  - "shadow-pair-plan-rung fixture's two baseline-resolution instructions corrected to the deterministic tide/wt-<uid> derivation"
  - "Live evidence: D-G2 worktree/branch-per-sibling mechanics confirmed across 4 attempts; D-G1 rung wire contract confirmed; D-A4 non-regression confirmed live"
affects:
  - "plan 57-15 (billable promotion lap) — BLOCKED: no valid BaselineSnapshot.Ref exists yet; do not proceed until a follow-up lap produces one"
  - "Phase 57.1's remaining rungs — inherit both the fix and the corrected fixture docs"

tech-stack:
  added: []
  patterns:
    - "Deterministic Go-side CommitWorktree gated on the shared IsRepoWriteCapable() predicate, mirroring the LangGraph sibling's non-agentic commit_worktree — never rely on a model's own Bash tool call for a required git operation under --permission-mode acceptEdits (Write/Edit only, not Bash)"

key-files:
  created:
    - .planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-18-branch-isolation-proof/ (evidence bundle, including check_branches.py which correctly FAILS against this session's evidence)
  modified:
    - cmd/claude-subagent/main.go
    - cmd/claude-subagent/commit_test.go
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/prompt_templates_test.go
    - internal/subagent/common/templates/plan_planner.tmpl
    - test/integration/kind/testdata/shadow-pair-plan-rung/README.md
    - test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml

key-decisions:
  - "Root-caused DEFECTS.md #2's remaining half (CLI sibling succeeds without committing) to cmd/claude-subagent/main.go gating the deterministic CommitWorktree call on Role==\"executor\" instead of the shared IsRepoWriteCapable() predicate — fixed at that gate rather than continuing to rely on a model-invoked git commit"
  - "Reverted an intermediate fix (a literal git-command prompt directive) after live evidence showed it was actively unsafe — the model's own Bash-invoked git commit either silently no-ops or crashes the whole claude CLI process under --permission-mode acceptEdits"
  - "Bumped LangGraph RECURSION_LIMIT 50->100 after reproducing (twice) a recursion-limit failure on the planner role's 5-tool surface, which the original 50 was never tuned against (tuned for the 2-tool verifier role)"
  - "Did NOT self-approve Task 2's checkpoint, and did NOT reach it: Task 1's own check_branches.py verification fails honestly, blocked by external Anthropic account credit exhaustion (BillingHalt/CreditBalanceTooLow), not by any remaining code defect"

requirements-completed: []

duration: "~2h (single continuous live session, 4 dispatch attempts)"
completed: "2026-07-27 (BLOCKED, not complete)"
---

# Phase 57 Plan 18: Branch-Isolation Gap Closure Summary

**Root-caused and fixed DEFECTS.md #2's actual remaining gap — a rung-marked planner's commit was never deterministic, only prompt-requested — but the final live re-confirmation is BLOCKED by Anthropic account credit exhaustion, not by any known code defect.**

## Performance

- **Started:** 2026-07-27T~14:00Z (image builds)
- **Completed (blocked):** 2026-07-27T19:21:54Z
- **Tasks:** 1 of 2 (Task 1 partially complete — code fixes done and unit-tested; live gating artifact `check_branches.py` fails honestly; Task 2's checkpoint never reached)
- **Files modified:** 9 (6 code/template + 2 fixture docs + 1 new evidence directory with 14 files)

## Accomplishments

- Found and root-fixed the actual reason DEFECTS.md #2 was only half-closed: `cmd/claude-subagent/main.go`'s deterministic `CommitWorktree` call was gated on `Role=="executor"`, never extended to a rung-marked write-capable planner (`Role=="planner" && Rung!=""`). Changed to the shared `env.IsRepoWriteCapable()` predicate.
- Discovered — live, the hard way — that asking the model to `git commit` itself via a prompt directive is unsafe: under `--permission-mode acceptEdits` (Write/Edit auto-approved, Bash not), the model's own commit attempt either silently no-ops or crashes the whole `claude` CLI invocation (`claude exit 1`). Corrected the `plan_planner.tmpl` directive to tell the model NOT to run git itself.
- Reproduced a LangGraph `RECURSION_LIMIT` exhaustion twice on the plan-rung sibling's 5-tool surface and raised the limit 50 -> 100 (tuned originally for a 2-tool role).
- Confirmed live, across all 4 dispatch attempts (8 sibling dispatches total): every sibling got its own `/workspace/worktrees/<uid>/` directory and its own `tide/wt-<uid>` branch (D-G2 mechanics), and every sibling's `in.json` carried `rung: "plan"` (D-G1 wire contract).
- An unplanned ordinary hierarchy-planner dispatch fired naturally in this cluster (a session-timing side effect, not a fixture defect) and supplied live D-A4 non-regression evidence at no incremental cost: no `rung` key, no worktree, no branch.
- Corrected both of the fixture's baseline-resolution instructions (`README.md` step 5, `system-experiment.yaml`'s header) to the deterministic `tide/wt-$(kubectl get task ... -o jsonpath='{.metadata.uid}')` derivation, removing the now-invalid run-branch fallback outright.
- **Did NOT achieve:** a single coherent live run where both siblings' branches carry a real commit. Attempt 4 — the first attempt carrying all three fixes — never got a real model response: the Anthropic account backing `~/.tide/anthropic.key` ran out of credit mid-session (`Project.Status.Conditions` shows `BillingHalt/CreditBalanceTooLow`).

## Task Commits

1. **Task 1 (partial — code fixes):** `a3d1c576` (fix) — deterministic commit gate + corrected template directive + recursion limit
2. **Task 1 (partial — fixture docs):** `f5e6dc1d` (docs) — README.md/system-experiment.yaml baseline-resolution correction
3. **Task 1 (partial — evidence):** `2a5a8223` (docs) — the evidence bundle, including a `check_branches.py` that correctly fails

**Task 2 was NOT executed** — its checkpoint (`checkpoint:human-verify`, `gate="blocking"`) requires Task 1's artifacts to actually satisfy the plan's must-haves, which they do not yet (no sibling branch carries a commit in any single run). Presenting Task 2's evidence now would misrepresent the state.

_Note: no `test(...)`/TDD-gate commits — this plan is `type: execute`, not `type: tdd`._

## Files Created/Modified

- `cmd/claude-subagent/main.go` — commit gate widened to `env.IsRepoWriteCapable()`
- `cmd/claude-subagent/commit_test.go` — new `TestRunRungPlannerCommitsWorktree`; renamed comment on `TestRunPlannerSkipsCommit` to clarify it targets the ordinary (Rung=="") case
- `cmd/tide-langgraph-verifier/verifier/agent.py` — `RECURSION_LIMIT` 50 -> 100
- `internal/subagent/common/prompt_templates.go` — `PromptTemplateVersion` v8 -> v9 with full rationale
- `internal/subagent/common/prompt_templates_test.go` — `RungDirectiveBlock`/`RungByteRatchet` updated for the corrected directive text (byte count 4634 -> 4908 -> 4858 across two edits)
- `internal/subagent/common/templates/plan_planner.tmpl` — rung directive tells the model NOT to run git itself
- `test/integration/kind/testdata/shadow-pair-plan-rung/README.md` — step 5 corrected
- `test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml` — header comment corrected
- `.planning/phases/57-.../57-18-branch-isolation-proof/` — full evidence bundle (branches.txt, sibling-uids.txt, in-sibling-{0,1}.json, d-a4-live.txt, crd-state.txt, COST.md, BLOCKER.md, manager.log, run.log, run.clean.log, teardown.txt, check_branches.py, baseline-ref.txt)

## Decisions Made

See `key-decisions` in frontmatter. The most consequential: reverting the first, well-intentioned fix (an explicit `git add -A && git commit` instruction in the prompt) after live evidence showed it was actively harmful, and locating the real fix one layer down in the deterministic Go harness — the same discipline the LangGraph sibling already used and the CLI sibling never got.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - bug, found live, Task 1] CLI sibling reports Succeeded without ever committing**
- **Found during:** Task 1, attempt 1 (baseline lap, before any fix).
- **Issue:** `cmd/claude-subagent/main.go`'s deterministic `CommitWorktree` call only fires for `Role=="executor"`. A rung-marked planner sibling (`Role=="planner", Rung=="plan"`) writes files into its worktree, exits 0, and is reported `Succeeded` — but its `tide/wt-<uid>` branch never receives a commit.
- **Fix attempt A (insufficient):** added a literal `git add -A && git commit -m ...` instruction to `plan_planner.tmpl`'s rung directive. Attempt 2 showed this did NOT fix the problem — the model still didn't commit.
- **Fix attempt B (root cause, applied):** widened the commit gate in `cmd/claude-subagent/main.go` from `env.Role == "executor"` to `env.IsRepoWriteCapable()`.
- **Files modified:** `cmd/claude-subagent/main.go`, `cmd/claude-subagent/commit_test.go`, `internal/subagent/common/templates/plan_planner.tmpl` (directive corrected to NOT ask for a model-invoked commit — see deviation 3 below), `internal/subagent/common/prompt_templates.go`/`prompt_templates_test.go`.
- **Verification:** `go test ./cmd/claude-subagent/... ./internal/subagent/common/... ./internal/eval/...` all green, including a new test proving the rung-marked path now commits and the ordinary-planner (`Rung==""`) path still does not (D-A4 preserved). NOT yet verified live end-to-end (blocked — see Issues Encountered).
- **Commit:** `a3d1c576`.

**2. [Rule 1 - bug, found live, Task 1] LangGraph sibling exhausts its recursion limit on the planner role**
- **Found during:** Task 1, attempts 1 and 2 (reproduced identically both times).
- **Issue:** `RECURSION_LIMIT = 50` in `cmd/tide-langgraph-verifier/verifier/agent.py` was tuned for the 2-tool task-verifier role; the plan-rung planner role carries 5 tools (`git_read, read_file, write_file, edit_file, run_gate_command`) and needs more graph steps to explore + author + emit 2-3 child Task JSONs.
- **Fix:** bumped `RECURSION_LIMIT` to 100 — still far below `create_agent`'s own 9999 default.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/agent.py`.
- **Verification:** `cmd/tide-langgraph-verifier`'s pytest suite (17 tests) green. NOT yet verified live (attempt 3's LangGraph sibling failed for an unrelated reason — see Issues Encountered; attempt 4 never got a model response at all).
- **Commit:** `a3d1c576`.

**3. [Rule 1 - bug, found live, Task 1] The literal git-commit prompt directive (fix attempt A above) is itself unsafe**
- **Found during:** Task 1, attempt 3.
- **Issue:** With the literal `git add -A && git commit` instruction in place, the CLI sibling's dispatch failed with `"claude exit 1"` and zero token usage — consistent with the model's own Bash-invoked git commit being denied under `--permission-mode acceptEdits` (which auto-approves only Write/Edit, never Bash) and the CLI treating that denial as fatal.
- **Fix:** reverted the literal-command instruction; the directive now explicitly tells the model NOT to run git itself, since committing is now a deterministic Go-side post-step (deviation 1).
- **Files modified:** `internal/subagent/common/templates/plan_planner.tmpl`, `internal/subagent/common/prompt_templates.go`, `internal/subagent/common/prompt_templates_test.go` (byte ratchet updated twice: 4634 -> 4908 -> 4858).
- **Verification:** unit tests green. Live re-confirmation blocked (attempt 4, see below).
- **Commit:** `a3d1c576`.

### Found, Root-Caused, BLOCKED (not a code defect)

**4. Anthropic account credit exhausted mid-session**
- **Found during:** Task 1, attempt 4 (the attempt carrying all three fixes above).
- **Issue:** Both siblings failed instantly with zero token usage; s1's error message is explicit: `"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."` `Project.Status.Conditions` now carries `BillingHalt/CreditBalanceTooLow`, confirming the controller's own fail-closed billing gate fired correctly project-wide.
- **Why not fixed here:** this is an external provider-account condition, not a bug in this repository. No code change can resolve it.
- **Recommendation:** top up (or replace) the key at `~/.tide/anthropic.key`, then have a continuation agent re-run this plan's Task 1 attempt-4 shape (all three fixes are already committed and unit-tested — only a fresh live confirmation is needed) before Task 2's checkpoint is ever presented to the operator.
- **Full detail:** `.planning/phases/57-.../57-18-branch-isolation-proof/BLOCKER.md`.

---

**Total deviations:** 3 auto-fixed (all Rule 1 — bugs found live, each verified via unit tests) + 1 external blocker (not code-fixable).
**Impact on plan:** Task 1's code-level goal (make the CLI sibling's commit deterministic) is done and unit-tested. Task 1's LIVE verification goal (prove it end-to-end on a fresh cluster) is genuinely incomplete — `check_branches.py` correctly reports FAIL. Task 2's checkpoint was never reached and must not be presented to the operator until a follow-up live lap closes this.

## Issues Encountered

- The live lap required 4 dispatch attempts instead of 1, each surfacing a new problem in sequence (see Deviations 1-3) — a textbook case of "the same failure class repeating means iterate; a different failure class means question the framing," which held here: attempts 1-2 were the same class (no commit), attempt 3 was a different class (the fix itself being unsafe), and attempt 4 was a different class again (external billing, not a code issue at all) — correctly recognized as the point to stop iterating and report rather than attempt a workaround.
- An unplanned ordinary hierarchy-planner dispatch fired before this session stamped the fixture's Plan `Validated` (a reconcile-timing side effect of this session's own step ordering — the reconciler dispatched a real planner Job in the gap between applying `project.yaml` and reaching README step 2). Cost $0.25, caused no harm, and incidentally supplied the D-A4 live evidence this plan needed anyway.

## User Setup Required

**The Anthropic account backing `~/.tide/anthropic.key` needs credit added before this plan's Task 1 can be live-reconfirmed.** Visit https://console.anthropic.com (Plans & Billing) and add credit, or point the fixture at a different funded key. No other external configuration is needed — the cluster recipe, images, and fixture apply order are all documented and already proven working up to the point of the billing halt.

## Next Phase Readiness

**NOT ready for plan 57-15.** Do not release the billable production-tier lap: no sibling branch in this session's evidence carries a commit, so there is no valid `BaselineSnapshot.Ref` to hand off. `baseline-ref.txt` is deliberately marked UNRESOLVED.

**Ready for a continuation:** once the Anthropic account has credit, a continuation agent should re-run this plan's Task 1 with the exact attempt-4 shape (images already built with tag `57-18` locally, or rebuild — all three fixes are committed on `main`). If that lap produces two sibling branches each with a real commit, proceed to Task 2's checkpoint for real operator review. If it still fails, apply Observe First again before hypothesizing further — do not assume the same root causes recur.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-27 (BLOCKED)*

## Self-Check: PASSED

```
FOUND: cmd/claude-subagent/main.go
FOUND: cmd/claude-subagent/commit_test.go
FOUND: cmd/tide-langgraph-verifier/verifier/agent.py
FOUND: internal/subagent/common/prompt_templates.go
FOUND: internal/subagent/common/prompt_templates_test.go
FOUND: internal/subagent/common/templates/plan_planner.tmpl
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/README.md
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/system-experiment.yaml
FOUND: .planning/phases/57-.../57-18-branch-isolation-proof/check_branches.py
FOUND: .planning/phases/57-.../57-18-branch-isolation-proof/BLOCKER.md
FOUND: .planning/phases/57-.../57-18-SUMMARY.md
FOUND commit a3d1c576 (Task 1 — code fixes)
FOUND commit f5e6dc1d (Task 1 — fixture docs)
FOUND commit 2a5a8223 (Task 1 — evidence bundle)
FOUND commit 3027d290 (docs — this summary)
```

kind cluster `tide-shadow-rung-18` confirmed deleted (`kind get clusters` -> "No kind clusters found").
