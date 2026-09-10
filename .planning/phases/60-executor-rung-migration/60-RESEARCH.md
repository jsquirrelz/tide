# Phase 60: Executor Rung Migration - Research

**Researched:** 2026-08-03
**Domain:** Internal architecture extension (Go controller + Kubernetes CRD schema + Python LangGraph agent image) — no new external technology. This is a "wire a new value through an existing machine" phase, not a "learn a new library" phase.
**Confidence:** HIGH (every claim below is `[VERIFIED: codebase]` — confirmed by reading the cited file/line directly this session, not from training-data assumptions about TIDE's own code)

## Summary

Phase 60 extends the rung-ladder machinery Phase 57/57.1 already proved four times (plan/phase/milestone/project rungs) to a fifth, structurally different rung: `task`. The difference that matters is not schema — `TidepoolSpec.Rung`, `TaskSpec.Rung`, and `PromotionTarget.Level` are all either already `task`-ready or need only a one-line CEL enum addition — it is **role shape**. Every prior rung dispatched its sibling as `Role="planner"` (an artifact-emitting, childless-worktree dispatch). The task rung must dispatch as `Role="executor"` (a worktree-committing, childless dispatch) — the FIRST rung where the sibling's product is a git diff, not child CRDs. Every piece of rung machinery built for the planner ladder implicitly assumed "rung sibling == planner sibling," and this research traced each of those assumptions to its exact code location.

The central finding is a single load-bearing bug hiding in plain sight: `internal/controller/task_controller.go`'s `buildEnvelopeIn` (the function that turns a `Task.Spec.Rung` into an `EnvelopeIn`) currently computes `dispatchLevelForTask(task) != "task"` as its gate for "is this a rung sibling." Once `Rung: "task"` becomes a legal value, `dispatchLevelForTask` returns `"task"` for a task-rung sibling by construction, so this gate evaluates **false** and the entire rung-stamping branch is skipped — silently leaving `EnvelopeIn.Rung` empty. Every downstream mechanism that discriminates "is this a rung-marked, evidence-only dispatch" by testing `Rung != ""` (winner-carry gating, branch-integration exclusion, filter-winner LoopStatus stamping) would then misclassify a task-rung sibling as an ordinary production Task. This is exactly the seam-hazard class CONTEXT.md's D-04 warns about, traced to its precise root cause.

A second, independent finding: the LangGraph image has zero "executor" surface today by design (`agent.ROLE_REGISTRY`'s own comment names Phase 60 as the phase that adds it) — no tool set, no worktree-materialization call, no commit call, no `git`/`artifacts` stamping in `write_envelope_out`, and no `RunEvidence` population at all (the CLI runtime populates `RunEvidence.ChangedFiles` after every write-capable commit; the LangGraph image has never called `write_envelope_out(run_evidence=...)` in its history). All of this must be built new, mirroring patterns Phase 57/57-20/quick-task-260729-lge2 already established (`render_planner_system_prompt`, `commit.ensure_worktree`, `shadow_evidence.py`'s pod-side deterministic pre-step) rather than inventing new ones.

**Primary recommendation:** Treat this as two nearly-independent work streams that meet at the evidence packet: (1) a Go-side fix to `buildEnvelopeIn`'s rung-stamping gate plus a matching fix to `ensureRungWinnerCarried`'s early-return guard (both single-function, well-isolated changes), and (2) a Python-side "executor" role build-out in the LangGraph image mirroring the "planner" role's existing shape exactly (tool set, worktree pre-step, deterministic commit, envelope stamping) plus a genuinely new bounded command-execution tool and a new executor floor template + evidence-packet pre-step. Do not let (2)'s novelty (there is no existing "read a SIBLING's worktree diff pod-side" precedent) get treated as solved by analogy to `shadow_evidence.py` — that module reads a sibling's `out.json`, not a sibling's git worktree; the executor floor's diff-correctness/commit-fidelity evidence needs a new deterministic pre-step.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Rung→Role envelope typing (task rung dispatches as executor) | Controller (`internal/controller/task_controller.go`) | API schema (`api/v1alpha3/task_types.go`) | The controller is the single point that turns a materialized `Task.Spec.Rung` into an `EnvelopeIn`; the CRD only carries the declared value |
| Winner-carry / integration-exclusion gating for a task-rung sibling | Controller (`internal/controller/tidepool.go`, `git_writer.go`) | — | Both are pure in-controller decision logic; no cross-tier split |
| Executor tool set + worktree/commit lifecycle | LangGraph image (`cmd/tide-langgraph-verifier/verifier/`) | Harness parity reference (`internal/harness/`, Go CLI subagent) | The LangGraph pod is a self-contained write-capable dispatch; the Go harness is the CLI runtime's equivalent and is the CONTRACT the LangGraph side must match, not a shared code path |
| Bounded command-execution tool (D-10) | LangGraph image (new `tools.py` function) | Cluster egress (`charts/tide/templates/dispatch-egress-networkpolicy.yaml`) | The tool itself only needs worktree-cwd confinement + a timeout; network confinement is ALREADY enforced structurally by the existing role-agnostic egress NetworkPolicy (`role: executor` is already in its `podSelector` — zero chart change needed) |
| Executor floor evidence packet (branch diff, RunEvidence, tool-loop trace) | LangGraph image (new pod-side deterministic pre-step, mirroring `shadow_evidence.py`) | Controller (`internal/systemloop/experiment_controller.go`, env var threading) | Same "pod reads its own PVC mount, no manager cross-ns read" pattern quick task 260729-lge2 established — the evaluator pod already mounts the shared per-Project PVC read-only |
| Executor floor judgment (verdict) | LangGraph image (LLM judge, new template) | System-loop dispatch plumbing (`internal/systemloop/`) | Template rendering + LLM judgment happens in-pod like every other floor judge; the controller only decides WHICH template to render |
| Promotion / rollback | Controller (`internal/systemloop/promotion.go`) | CRD schema (already `task`/`image`-ready) | Zero new code needed — `PromotionTarget.Level` enum and `levelConfigPointer`'s switch already handle `"task"` |

## Project Constraints (from CLAUDE.md)

- **GSD Workflow Enforcement**: no direct repo edits outside an active GSD workflow (`/gsd-quick`, `/gsd-debug`, `/gsd-execute-phase`) — this phase's plan must route through `/gsd-execute-phase`.
- **`charts/tide/values.yaml` is a FIXED contract** — binary catches up to chart, never reverse. Per CONTEXT.md's Code touchpoints list, "Chart: only if a new config surface emerges" — this research found NONE (egress NetworkPolicy already covers `role: executor`; `PromotionTarget`/`LevelConfig` schema is already `task`-ready). No chart edits are expected for this phase.
- **Don't mount host `~/.claude/`** into executor containers; use `ANTHROPIC_API_KEY`/credproxy — unaffected by this phase (LangGraph image already uses credproxy exclusively).
- **Don't hard-code one LLM provider** — unaffected; this phase does not touch `ResolveProvider`/vendor resolution.
- **Byte-ratchet discipline**: `internal/eval/render_test.go`'s strict byte-ratchets cover EXACTLY the five planner/executor templates (`project_planner`, `milestone_planner`, `phase_planner`, `plan_planner`, `task_executor`). `task_executor.tmpl` is NOT rewritten this phase (CONTEXT.md, confirmed by research: the CLI executor's contract needs zero change for a task-rung sibling — see Architecture Patterns below), so its existing ratchet (`TestByteRatchet_TaskExecutor`) stays untouched. The NEW executor floor template (system-side) must NOT get a byte ratchet — per the recorded decision (`internal/systemloop/evaluator_prompt_test.go`'s own comment, verified this session): "verifier/reduce/shadow templates are pinned by render tests instead." Follow `TestRenderShadowFloorPrompt`'s exact pattern (per-field `strings.Contains` assertions + explicit "must NOT render this transport-only field" assertions).
- **Extend existing test tables and files; don't fork them** — applies directly: `evaluator_prompt_test.go`, `experiment_controller_test.go`, `tidepool_test.go`, `agent.py`'s `tests/test_agent.py`, `tests/test_commit.py` are all existing files this phase extends.
- **Defect fixes land RED-first** — the `buildEnvelopeIn` rung-stamping gate fix and the `ensureRungWinnerCarried` early-return fix (both identified as pre-existing seam hazards, not yet exercised) should get a RED regression test proving the CURRENT code mishandles `Rung: "task"` before the fix lands, mirroring the 57-15 cascade's own root-cause-test-first pattern.
- **Prompt-template byte ratchets are STRICT — trim a template, update its ratchet in the same commit** — N/A this phase (no ratcheted template changes expected).
- **57-20's image-build-break lesson**: any new Python module added to `cmd/tide-langgraph-verifier/verifier/` MUST be added to BOTH the Dockerfile's `COPY` list AND its `RUN cd / && python -c "import ..."` build-time import guard (`cmd/tide-langgraph-verifier/Dockerfile:45-58,93`) in the same commit, or the image ships broken and the gap surfaces only at live dispatch — this bit the project twice already (57-20 forgot `planner_prompt.py`; the guard was written specifically to catch this class going forward).

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| MIG-05 | The task-executor rung migrates last, gated on new agent-loop-quality eval dimensions (tool-loop behavior, commit protocol fidelity, diff correctness, tool-error recovery) added to the harness BEFORE the rung is judged, and promotes only via the SYS-01 evidence-plus-human-approval park | Architecture Patterns §1 (Rung→Role fix), §2 (executor role build-out), §3 (evidence packet + new floor template), §4 (promotion — confirmed zero-code-change); Common Pitfalls enumerates every seam hazard found; Code Examples gives exact current-code citations for every touchpoint |
</phase_requirements>

## Standard Stack

No new external libraries, frameworks, or SDKs are introduced by this phase. Every dependency needed (LangGraph, `langchain.agents.create_agent`, `ToolStrategy`, `ChatAnthropic`, `subprocess`, git CLI) is already pinned and in use by the existing LangGraph image (Phase 48/57). This section is intentionally thin — see `research/STACK.md` for the project's overall pinned versions, unchanged by this phase.

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| A structural (cwd + timeout + no-ambient-creds) bounded command tool | An allowlist of specific commands (e.g. `go build`, `npm test`) | CONTEXT.md D-10 explicitly locks the structural approach ("The bounds are structural, not allowlist-based") — an allowlist would need per-project customization and fights the "any repo" portability goal. Not re-litigated here; documented for completeness. |
| A new `run_command` tool with the model choosing the command string | Extending `run_gate_command`'s existing `TIDE_GATE_COMMAND`-only model | `run_gate_command`'s CR-01 security invariant ("the model decides WHEN, never WHAT") is explicitly preserved for the verifier role per D-10 — the executor needs a genuinely new tool, not a relaxation of the existing one, to avoid weakening that invariant for other roles that import `tools.py`. |

## Package Legitimacy Audit

**No external packages are introduced by this phase.** The new Python modules described below (executor prompt, executor tool, evidence-packet builder) use only the Python standard library (`subprocess`, `os`, `json`) and modules already imported elsewhere in `cmd/tide-langgraph-verifier/verifier/` (`langchain.agents`, `langchain.agents.structured_output.ToolStrategy`). `requirements.txt`/`requirements.in` need no edits. The Package Legitimacy Gate is not applicable — skipped per its own scope ("phases that install external packages").

## Architecture Patterns

### System Architecture Diagram

```
                     ┌─────────────────────────────────────────┐
                     │  Task.Spec.Tidepool.Rung = "task"         │
                     │  (config-declared, fixture-authored)      │
                     └───────────────────┬───────────────────────┘
                                          │ ExpandTidepool (internal/reporter/materialize.go)
                                          │ — stamps sibling.Spec.Rung = "task" on BOTH siblings
                                          ▼
              ┌───────────────────────────────────────────────────┐
              │  2 sibling Tasks: -s0 (CLI image), -s1 (LangGraph) │
              │  SiblingOverrides[0]=CLI image, [1]=LangGraph image│
              └───────────┬───────────────────────┬───────────────┘
                          │                       │
        buildEnvelopeIn() │                       │ buildEnvelopeIn()
   (task_controller.go)   │                       │
                          ▼                       ▼
        ┌─────────────────────────┐   ┌─────────────────────────┐
        │ s0: Role=executor        │   │ s1: Role=executor        │
        │     Level=task            │   │     Level=task            │
        │     Rung=task (FIX NEEDED)│   │     Rung=task (FIX NEEDED)│
        │     dispatches CLI image  │   │     dispatches LangGraph  │
        │     (Go harness, unchanged│   │     image — NEW executor  │
        │      task_executor.tmpl)  │   │     role build-out        │
        └────────────┬─────────────┘   └────────────┬─────────────┘
                     │ commits to                    │ commits to
                     │ tide/wt-<s0-uid>               │ tide/wt-<s1-uid>
                     ▼                                ▼
        ┌─────────────────────────────────────────────────────┐
        │ Reduce CR (strategy: quorum, minSuccess: 2)           │
        │ succeedTidepoolQuorum → stampTidepoolWinner           │
        │           → ensureRungWinnerCarried (FIX NEEDED:      │
        │             must short-circuit carryViaBranch for     │
        │             Rung=="task", NOT call resolveRungWinner  │
        │             Parent, which has no "task" case)         │
        └───────────────────────────┬───────────────────────────┘
                                    │ winner determined (cosmetic —
                                    │ BOTH siblings' branches are
                                    │ throwaway per D-03)
                                    ▼
        ┌─────────────────────────────────────────────────────┐
        │ SystemExperiment (ShadowPair.Rung = "task")           │
        │ deriveShadowFloorContext reads BOTH siblings directly │
        │ from live Task objects — winner-agnostic               │
        └───────────────────────────┬───────────────────────────┘
                                    │ dispatch (Role=verifier, Level=system)
                                    ▼
        ┌─────────────────────────────────────────────────────┐
        │ Floor evaluator pod (LangGraph verifier image,        │
        │ ReadOnly PVC mount)                                   │
        │  1. NEW pod-side pre-step: read each sibling's         │
        │     worktree at /workspace/worktrees/<sibling-uid>/    │
        │     (shared PVC, read-only) → bounded diff             │
        │  2. Read each sibling's out.json → RunEvidence,         │
        │     TerminalReason, git.headSHA                        │
        │  3. Run fixture gate command against candidate's        │
        │     worktree (deterministic sub-check, D-06)            │
        │  4. Render NEW executor floor template with injected    │
        │     evidence blocks                                    │
        │  5. LLM judges tool-loop behavior + tool-error recovery │
        │     (qualitative); deterministic checks DOMINATE        │
        └───────────────────────────┬───────────────────────────┘
                                    │ GateDecision (APPROVED/REPAIRABLE/BLOCKED)
                                    ▼
        ┌─────────────────────────────────────────────────────┐
        │ AwaitingApproval → SYS-01 human park → tide approve    │
        │ --system → ApplyPromotion (ZERO code change needed —  │
        │ PromotionTarget{Level:"task",Field:"image"} already    │
        │ resolves via levelConfigPointer's existing "task" case)│
        └─────────────────────────────────────────────────────┘
```

### Recommended Project Structure

No new top-level packages. Changes land inside existing files/directories:

```
api/v1alpha3/
├── task_types.go              # +1 enum value ×2 (TidepoolSpec.Rung, TaskSpec.Rung)
└── system_experiment_types.go # +1 enum value (ShadowPairRef.Rung)

internal/controller/
├── task_controller.go         # buildEnvelopeIn rung-stamping gate fix
├── tidepool.go                # ensureRungWinnerCarried early-return fix
└── git_writer.go              # (no change — already correct, see Pitfall/Reuse notes)

internal/systemloop/
├── evaluator_prompt.go        # new ExecutorShadowFloorContext + RenderExecutorShadowFloorPrompt (or extend existing)
└── experiment_controller.go   # template-selection branch on floorCtx.Rung == "task"

internal/subagent/common/templates/
└── system_shadow_executor.tmpl   # NEW — the executor floor judge template (naming: mirror "shadow"/"system" convention)

cmd/tide-langgraph-verifier/verifier/
├── agent.py                   # ROLE_REGISTRY["executor"] entry
├── executor_prompt.py         # NEW — render_executor_system_prompt(), mirrors planner_prompt.py
├── tools.py                   # NEW bounded command-execution tool function
├── commit.py                  # unchanged (already role-agnostic)
├── envelope.py                # write_envelope_out(): +git, +artifacts params
├── __main__.py                # new executor branch (mirrors _handle_planner_result)
├── executor_evidence.py       # NEW — pod-side deterministic pre-step for the floor evaluator (mirrors shadow_evidence.py, but reads WORKTREES not out.json)
└── tests/
    ├── test_agent.py          # extend: ROLE_REGISTRY["executor"] resolution
    ├── test_commit.py         # extend if commit message needs role-awareness (likely not)
    ├── test_executor_prompt.py    # NEW
    └── test_executor_evidence.py  # NEW

test/integration/kind/testdata/
└── shadow-pair-task-rung/     # NEW fixture (mirror shadow-pair-plan-rung's file set)
```

### Pattern 1: Rung→Role gate must become rung-VALUE-aware, not rung-PRESENCE-aware

**What:** `task_controller.go`'s `buildEnvelopeIn` currently treats "rung is set" and "rung is a planner rung" as the same condition. Once `task` becomes a legal `Rung` value, they diverge.

**Current code** (`internal/controller/task_controller.go:2664-2670`, verified this session):
```go
isReduceCR := task.Spec.Tidepool != nil && task.Spec.Tidepool.Reduce != nil
if rungLevel := dispatchLevelForTask(task); rungLevel != "task" && !isReduceCR {
    envIn.Role = rolePlanner
    envIn.Level = rungLevel
    envIn.Dispatch = &pkgdispatch.DispatchMeta{ParentName: task.Name}
    envIn.Rung = rungLevel
}
```

`dispatchLevelForTask` (`internal/controller/dispatch_helpers.go:1122-1126`) is:
```go
func dispatchLevelForTask(task *tideprojectv1alpha3.Task) string {
	if task != nil && task.Spec.Rung != "" {
		return task.Spec.Rung
	}
	return "task"
}
```

For a task-rung sibling, `task.Spec.Rung == "task"`, so `dispatchLevelForTask` returns `"task"`, so `rungLevel != "task"` is **false**, so the whole branch is skipped. `envIn.Rung` is NEVER set (stays the zero value `""`) even though this IS a rung-marked sibling. `envIn.Role`/`envIn.Level` happen to land correctly at their pre-existing defaults (`"executor"`/`"task"`, set earlier in the same function) purely by coincidence — the `Rung` field itself is the casualty.

**Why it matters:** `EnvelopeIn.Rung != ""` is the wire-level discriminator every downstream "is this a rung-marked, evidence-only dispatch" check reads (`IsRepoWriteCapable`'s OR-branch is harmless here since `Role=="executor"` already makes it true either way — but `succeededTaskBranches`'s exclusion, `ensureRungWinnerCarried`'s branch, and `stampFilterWinnerLoopStatus`'s branch all key off `Task.Spec.Rung`, the MATERIALIZED field, which IS correctly stamped by `ExpandTidepool` — the bug is specifically in the ENVELOPE, not the CRD). A missing `EnvelopeIn.Rung` would NOT actually break `succeededTaskBranches` (that reads `Task.Spec.Rung`, materialized correctly). It WOULD matter for anything that reads the wire-level `EnvelopeIn.Rung` downstream — verify whether any consumer does before treating this as cosmetic. At minimum it is an inconsistency: every OTHER rung's `EnvelopeIn.Rung` is non-empty and observable in the dispatched envelope (useful for debugging/tracing); a task rung's would silently be the one exception.

**Recommended fix shape** (for the planner to size, not prescribed as final):
```go
isReduceCR := task.Spec.Tidepool != nil && task.Spec.Tidepool.Reduce != nil
if rung := task.Spec.Rung; rung != "" && !isReduceCR {
    envIn.Rung = rung
    if rung != "task" {
        envIn.Role = rolePlanner
        envIn.Level = rung
        envIn.Dispatch = &pkgdispatch.DispatchMeta{ParentName: task.Name}
    }
    // rung == "task": Role/Level stay at their executor/task defaults, set above.
}
```
This is a minimal, symmetric change: `Rung` is stamped whenever the Task carries one (any of the 5 values), and the Role/Level override applies ONLY to the four planner rungs — exactly matching CONTEXT.md D-02's framing ("Rung→Role mapping becomes rung-typed, not hardcoded planner").

### Pattern 2: `ensureRungWinnerCarried` must be gated OFF for the task rung (D-04)

**What:** The winner-carry reporter-spawn machinery is planner-rung-only; an ungated task-rung winner hard-fails.

**Current code** (`internal/controller/tidepool.go:597-600`, verified):
```go
func (r *TaskReconciler) ensureRungWinnerCarried(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, reduce *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (winnerCarryResult, error) {
	if winnerSibling.Spec.Rung == "" {
		return carryViaBranch, nil
	}
	parentKind, _, parentObj, carry, err := r.resolveRungWinnerParent(ctx, winnerSibling, project)
	...
```

`resolveRungWinnerParent`'s switch (`tidepool.go:686-752`) has cases for exactly `"plan"`, `"phase"`, `"milestone"`, `"project"`; its `default` case (verified, line 749-751):
```go
default:
    return "", "", nil, carryFailedEmpty, fmt.Errorf(
        "ensureRungWinnerCarried: rung %q on winner %q has no materialization parent resolver", winnerSibling.Spec.Rung, winnerSibling.Name)
```

A `Rung: "task"` winner falls through to `default` → `carryFailedEmpty` → the caller (`succeedTidepoolQuorum`, `handleTidepoolJudgeCompletion`, or `handleTidepoolFilterCompletion`, ALL of which funnel through this one function) translates `carryFailedEmpty` into `failTidepoolWinnerCarriedNothing`, hard-failing the reduce CR with `ReasonWinnerCarriedNothing` on every single run. This is EXACTLY the structural hard-fail CONTEXT.md D-04 warns about, traced to its precise mechanism.

**Recommended fix shape:** widen the early-return guard to also cover `"task"`:
```go
if winnerSibling.Spec.Rung == "" || winnerSibling.Spec.Rung == "task" {
    return carryViaBranch, nil
}
```
This is semantically correct, not just a workaround: `carryViaBranch` means "the winner's product is its branch" — true for a task-rung sibling (it DOES commit real work, per SC2). The branch is separately excluded from PRODUCTION integration by `succeededTaskBranches` (see Pattern 3 below) — that is the mechanism that actually implements D-03's "throwaway" semantics, not `ensureRungWinnerCarried`. Do not conflate the two: `ensureRungWinnerCarried` only decides "does this winner need a materializing reporter Job" (no, executors emit no children); `succeededTaskBranches` decides "does this winner's branch integrate into the run branch" (no, it's a fixture experiment).

Because `ensureRungWinnerCarried` is the SINGLE choke point all three reduce-completion paths (quorum, async judge, generate-and-filter) call through, this one fix covers all three — confirmed by reading `succeedTidepoolQuorum` (line 438-451), `handleTidepoolJudgeCompletion` (line 3629+), and `handleTidepoolFilterCompletion` (line 4165+), all of which call `r.ensureRungWinnerCarried(...)`.

### Pattern 3: `succeededTaskBranches`'s existing exclusion already delivers D-03 "for free" — verified, not assumed

**What:** CONTEXT.md D-03 claims `succeededTaskBranches`' `Rung != ""` exclusion "already delivers this for free." This research independently confirmed the mechanism, not just the outcome.

**Current code** (`internal/controller/git_writer.go:115-121`, verified — note: this function lives in `internal/controller/git_writer.go`, NOT `pkg/git/integrate.go` as CONTEXT.md's canonical-refs list states; `pkg/git/integrate.go` exists but does not define this function — a minor doc drift worth flagging, not a blocker):
```go
// Plan 57-19: a winner-labeled sibling that is also a write-capable
// rung planner carries its product via the child-CRD materialization
// leg, never via this (deliberately empty) branch — exclude it so it
// can never reach --integrate-task-branches as a silent no-op merge.
if role == tidepoolRoleSibling && t.Labels[owner.LabelTidepoolWinner] == "true" && t.Spec.Rung != "" {
    continue
}
```
This reads `Task.Spec.Rung` (the CRD field, correctly materialized by `ExpandTidepool` regardless of the `buildEnvelopeIn` bug in Pattern 1) — so a `Rung: "task"` winner IS correctly excluded from the run branch's `--integrate-task-branches` set, today, with zero code change. The comment's REASONING ("carries its product via the child-CRD materialization leg") is technically wrong for an executor winner (which carries NO product forward at all — D-03: "sibling artifacts are throwaway"), but the BEHAVIOR (exclusion) is exactly right either way. Recommend updating this comment in the same commit as the `ensureRungWinnerCarried` fix (Pattern 2) so a future reader isn't misled about WHY a task-rung winner is excluded — but this is a comment-accuracy nit, not a functional gap.

### Pattern 4: Promotion machinery needs literally zero code changes

**Verified** (`internal/systemloop/promotion.go:278-291`, `api/v1alpha3/system_candidate_types.go:51-58`):
```go
// PromotionTarget
// +kubebuilder:validation:Enum=milestone;phase;plan;task
Level string `json:"level"`
// +kubebuilder:validation:Enum=model;vendor;image
Field string `json:"field"`
```
```go
func levelConfigPointer(levels *tideprojectv1alpha3.LevelOverrides, level string) (**tideprojectv1alpha3.LevelConfig, error) {
	switch level {
	...
	case "task":
		return &levels.Task, nil
	...
```
Both the schema and the resolver already handle `Level: "task"` / `Field: "image"`. `ApplyPromotion`/`ApplyRollback`/`ReapplyPromotion` are all generic over `PromotionTarget` and need no changes. The 57.1-08 proof shape (below, Code Examples) is directly reusable.

### Pattern 5: The CLI executor's contract (`task_executor.tmpl`) needs ZERO changes

**Verified reasoning:** Every prior rung's Go template needed a `{{if .Rung}}`-guarded directive block added (`plan_planner.tmpl`'s v8/v9 history, `internal/subagent/common/prompt_templates.go:57-76`) because an ORDINARY hierarchy planner (`Role=="planner"`) is read-only-of-repo by default (D-A4), and the rung-marked variant needed an EXTRA instruction telling it to become write-capable. `task_executor.tmpl` has NO such asymmetry: an ordinary executor Task dispatch and a task-rung sibling dispatch are BOTH `Role=="executor"`, and the CLI executor template's existing contract (worktree-confined, DeclaredOutputPaths write-scoping, commit-no-push) is identical for both. `internal/harness/worktree.go`'s `EnsureWorktree` already gates on `IsRepoWriteCapable()` (`Role=="executor" || Rung!=""`), which is trivially true for `Role=="executor"` regardless of `Rung` — so the Go CLI harness needs zero code change either. This matches CONTEXT.md's explicit note verbatim and this research independently confirmed the mechanism.

### Pattern 6: The LangGraph "executor" role must be built from scratch, mirroring "planner"'s exact shape

**Verified gaps** (every citation below confirmed by reading the file this session):

1. **`ROLE_REGISTRY`** (`cmd/tide-langgraph-verifier/verifier/agent.py:82-108`) has no `"executor"` key. The comment at lines 79-85 explicitly reserves it for Phase 60 and deliberately avoids spelling the string literal "so a blunt grep for it stays a true negative." New entry needed:
   ```python
   "executor": (
       [git_read, read_file, write_file, edit_file, run_gate_command, <NEW_bounded_command_tool>],
       <response_format — Claude's Discretion per CONTEXT.md; None for prose-only, or a new typed completion record>,
   ),
   ```

2. **`run_agent`** (`agent.py:140-189`) special-cases `role == "planner"` for system-prompt construction (`render_planner_system_prompt`) and `GraphRecursionError` handling (`EmissionExhaustedError`). An executor dispatch does NOT need the emission-contract system prompt shape (no `ChildCRDEmission` — D-13), but DOES need its own system prompt (mirroring `task_executor.tmpl`'s directives) rather than falling through to `system_prompt = prompt` (today's behavior for every non-planner role, which would mean NO executor-specific instructions render at all — just the raw fixture prompt as both system AND user turn). Recommend a parallel `render_executor_system_prompt()` in a new `executor_prompt.py`, mirroring `planner_prompt.py`'s exact shape (a compiled-in Python string, NOT a render of `task_executor.tmpl` — that Go template is the CLI's own contract; per Pattern 5 above and CONTEXT.md, it stays unmodified and is not reused literally by the Python side, matching the existing `plan_planner.tmpl` vs `render_planner_system_prompt` precedent).

3. **`__main__.py`'s worktree pre-step gate** (line 384, verified): `if role == "planner" and env.rung:` — needs to ALSO cover `role == "executor"` (an ordinary, non-rung executor dispatch is ALWAYS write-capable, unconditionally — unlike a planner, which is write-capable only when rung-marked). The correct condition is closer to "is this dispatch write-capable" (mirroring Go's `IsRepoWriteCapable()`) than "is this role == planner AND rung-marked." Recommend adding an `env.is_repo_write_capable()`-equivalent helper to `envelope.py`'s `EnvelopeIn` (mirrors `pkg/dispatch.EnvelopeIn.IsRepoWriteCapable()` byte-for-byte: `role == "executor" or bool(rung)`) so Go and Python share the identical predicate, rather than re-deriving the condition ad hoc at each Python call site (2 call sites found: the worktree pre-step at line 384, and the commit call inside `_handle_planner_result` at line 202 — both currently hand-spell `env.rung` truthiness; a shared helper prevents them drifting independently, the SAME reasoning `IsRepoWriteCapable`'s own Go doc comment gives for being "the SINGLE definition of write-capability").

4. **`main()`'s role dispatch branch** (lines 445-462, verified): only `if role == "planner":` exists; everything else falls through to the generic verifier/system path (`_assemble_verdict`, `env.verify`/gate-command dominance, `verdict.parse_gate_decision`). An executor dispatch needs a THIRD branch, parallel to `_handle_planner_result`, that:
   - Runs the agent loop with the new executor system prompt.
   - Calls `commit.commit_worktree(tools._worktree_dir(), env.task_uid)` deterministically post-loop (D-12 — never model-invoked, mirrors `_handle_planner_result`'s existing call at line 204 and the Go CLI's `cmd/claude-subagent/main.go:166-189` pattern exactly).
   - On a non-empty commit, stamps `git.headSHA` (NEW capability — see finding 5 below) and `artifacts` onto `EnvelopeOut`.
   - On an empty commit (`is_empty == True`), sets `TerminalReason="blocked"` — mirroring the Go CLI's exact behavior (`cmd/claude-subagent/main.go:177-181`: `ExitCode=1, Result="empty-diff", TerminalReason=blocked`) for wire-contract parity between the two runtimes' evidence.

5. **`write_envelope_out`** (`envelope.py:149-236`, verified in full) has NO `git`/`artifacts` parameters at all. `EnvelopeOut.Git *GitOutput{HeadSHA string}` and `EnvelopeOut.Artifacts []string` exist on the Go side (`pkg/dispatch/envelope.go:400-403,419-424`) but the Python writer has never needed to populate them (planner dispatches carry neither). This function needs two new keyword params (`git: dict[str, str] | None = None`, `artifacts: list[str] | None = None`) joined into the output dict only when non-`None`, mirroring every other optional field's `omitempty` discipline already established in this function.

6. **`RunEvidence` is NEVER populated by the LangGraph image today, for ANY role** (verified: `grep -n "run_evidence" __main__.py` returns zero matches; `grep -rn "PromptVersion|RuntimeVersion" verifier/*.py` returns zero matches outside `tests/`). The Go CLI runtime populates `RunEvidence.ChangedFiles`/`ChangedFileTotal` after every write-capable commit via `completeRunEvidenceWithChangedFiles` (`cmd/claude-subagent/main.go:216-230`, calling `harness.ChangedFileManifest`). For the executor floor's evidence packet (D-07) to have real, comparable substance from BOTH siblings, the LangGraph executor branch should populate an equivalent `run_evidence` dict (at minimum `changedFiles`/`changedFileTotal` derived from `git -C <worktree> diff --name-status <parent-of-first-commit>..HEAD` or equivalent) when calling `write_envelope_out`. This is new work with no existing Python-side precedent to copy — budget it as such, don't assume it already exists because the Go side has it.

### Pattern 7: The executor floor evidence packet needs a genuinely new pod-side pre-step — `shadow_evidence.py` is NOT directly reusable

**Verified distinction:** `shadow_evidence.py` (the 260729-lge2 pattern D-07 cites as precedent) reads each sibling's `out.json` — a small JSON file the sibling itself already wrote to its OWN envelope directory (`/workspace/envelopes/<sibling-uid>/out.json`), on the SAME shared per-Project PVC the evaluator pod also mounts (read-only). This works because `out.json` is small, structured, and already exists at a well-known path.

The executor floor's evidence needs are different in kind:
- **Branch diff** (D-07): requires running `git diff`/`git log` against the sibling's OWN worktree directory (`/workspace/worktrees/<sibling-uid>/`), which is a full git working tree, not a JSON file. The evaluator pod's existing tools (`git_read`, `run_gate_command`) are hard-scoped to `_worktree_dir()` = the EVALUATOR's OWN task UID's worktree (`tools.py:70-80`), which does not exist for a `ReadOnly: true`, no-worktree verifier dispatch — they cannot reach a SIBLING's worktree at all today. A new deterministic pre-step (not a model-invoked tool call, matching `commit.py`'s and `shadow_evidence.py`'s own "never a LangChain tool" discipline) must resolve `/workspace/worktrees/<sibling-uid>/` directly and run bounded `git diff`/`git log` subprocess calls against it, reusing `verifier/redact.py`'s existing `redact_truncate`/`truncate_head_tail` primitives (verified present: `redact.py:61,70,99`) for the size/redaction discipline D-07 requires.
- **Mechanical diff-correctness half (D-06)**: running the fixture's gate command against the CANDIDATE's worktree as `cwd` — again requires reaching a sibling's worktree directory the evaluator's existing tools cannot address, and needs its own bounded-timeout subprocess call (mirroring `_run_commands_out_of_band`'s pattern in `__main__.py:245-278`, which today only runs commands against the CURRENT dispatch's own worktree for the standing Task-loop verifier — not directly reusable without generalizing its `worktree_dir` parameter, which it already accepts as an argument, so this is a straightforward call-site reuse once pointed at the sibling's worktree path).
- **Tool-loop trace (D-07)**: the CLI reference sibling writes `events.jsonl` (raw Claude-CLI stream-json) to `/workspace/envelopes/<uid>/events.jsonl` (verified: `internal/subagent/anthropic/subagent.go:90-91,346`), readable pod-side by the evaluator. **The LangGraph candidate sibling writes NO equivalent file** — its instrumentation is live OTel span export via OpenInference (`tracing.setup()`, Phase 54 OBS-05), not a local artifact (confirmed: `internal/reporter/tracesynth.go`'s own doc comment states it is "specifically the anthropic-CLI runtime's trace adapter" and `pkg/dispatch.SelfInstruments` is the routing datum that SKIPS this parser for LangGraph dispatches). This is a genuine asymmetry the plan must resolve — see Open Questions below; this research surfaces it rather than resolving it, since CONTEXT.md marks evidence-packet format as Claude's Discretion.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| Discriminating a rung-marked sibling from an ordinary dispatch | A new field/label | The EXISTING `Rung != ""` / `IsRepoWriteCapable()` predicates | Single-source-of-truth discipline already established (`pkg/dispatch/envelope.go:277-281`'s own doc comment: "editing THIS method, nowhere else — that is what stops the two gates from drifting apart") |
| Resolving the task rung's promotion target / config slot | A new `Levels.Task` alias or a new `levelOverrideKey` case | The EXISTING `levelOverrideKey("task") == "task"` mapping and `PromotionTarget.Level` enum (already includes `task`) | Verified zero-schema-change (Pattern 4) — building anything new here duplicates working machinery |
| Network confinement for the new command-execution tool | A new NetworkPolicy / per-role egress rule | The EXISTING role-agnostic `dispatch-egress-networkpolicy.yaml`, whose `podSelector` already matches `role: executor` | Verified: the policy selects `{planner, executor, verifier}` uniformly by the SAME label the manager already stamps; a task-rung sibling's Job is `role=executor` regardless of rung (Job Kind stays `JobKindExecutor` unconditionally per `task_controller.go:1329-1346`'s own comment) — zero chart change needed |
| A redaction/truncation scheme for the new evidence packet | New Python truncation helpers | The EXISTING `verifier/redact.py` (`redact_truncate`, `truncate_head_tail`) and the `shadow_evidence.py`/`filter_evidence.py` bounding-constant convention (`MAX_EVIDENCE_BLOCK_BYTES`, `_SPEC_SNIPPET_MAX_CHARS`) | Same redaction chokepoint discipline D-07 explicitly requires reusing |
| Comparing candidate vs. reference in the floor judge | A "which is better" comparative judge | The EXISTING absolute-floor framing (`system_shadow.tmpl`'s exact prose pattern: "never a contest," "the reference artifact is better is never a failure reason") | D-14 locks this; the new executor floor template should copy this framing verbatim, adapting only the four criteria |

**Key insight:** Every piece of machinery this phase needs already exists in a nearly-identical shape one level up (the planner rung ladder). The failure mode to avoid is NOT "missing infrastructure" — it's "infrastructure that silently assumes planner shape" (Patterns 1, 2, 6, 7 above are all instances of this). Budget the phase as a careful audit-and-generalize exercise, not a from-scratch build.

## Common Pitfalls

### Pitfall 1: The `buildEnvelopeIn` rung-stamping gate silently no-ops for `Rung: "task"`
**What goes wrong:** `EnvelopeIn.Rung` stays empty for a task-rung sibling even though `Task.Spec.Rung` is correctly `"task"`.
**Why it happens:** `dispatchLevelForTask(task) != "task"` was written when `"task"` was not a legal `Rung` value, so nobody anticipated it evaluating to `"task"` itself.
**How to avoid:** Apply Pattern 1's fix; add a RED regression test asserting `EnvelopeIn.Rung == "task"` for a `Task.Spec.Rung == "task"` dispatch BEFORE fixing (mirrors CLAUDE.md's "defect fixes land RED-first").
**Warning signs:** A live cheap-tier lap where the dispatched envelope's `rung` wire key is empty on a task-rung sibling — check via `kubectl logs` on the reporter or by inspecting the Job's env/envelope directly, per CLAUDE.md's Observe First discipline.

### Pitfall 2: `ensureRungWinnerCarried` hard-fails every task-rung reduce
**What goes wrong:** Every task-rung tidepool group's reduce CR fails with `ReasonWinnerCarriedNothing` on its very first run, regardless of whether both siblings succeeded.
**Why it happens:** `resolveRungWinnerParent`'s switch has no `"task"` case; its `default` fails closed to `carryFailedEmpty` (correct fail-closed behavior for an UNANTICIPATED rung, but wrong for the NOW-ANTICIPATED task rung once D-01 ships).
**How to avoid:** Apply Pattern 2's fix BEFORE any cheap-tier mechanics lap — this is a 100%-reproducible, deterministic failure, not a flake; a mechanics lap without the fix will burn a cycle rediscovering it live (the exact "seam hazard discovered live" class the 57-15 cascade taught this project to avoid, per CONTEXT.md D-04's own framing).
**Warning signs:** Reduce CR reaches `Failed`/`ReasonWinnerCarriedNothing` immediately after both siblings reach `Succeeded` — check `kubectl describe task <reduce-cr>` for the exact reason string.

### Pitfall 3: Reusing `reduce.strategy: "filter"` (instead of `"quorum"`) for the task-rung fixture would hit a THIRD, different hard-fail
**What goes wrong:** `handleTidepoolFilterCompletion`'s winner path calls `stampFilterWinnerLoopStatus` (`tidepool.go:1006-1029`), which ALSO calls `resolveRungWinnerParent` and has the exact same missing-`"task"`-case problem as Pitfall 2, but is a SEPARATE call site Pattern 2's fix does not cover (that fix is inside `ensureRungWinnerCarried`, which `handleTidepoolFilterCompletion` also calls, but AFTER `stampFilterWinnerLoopStatus` already errored).
**Why it happens:** FAN-04's generate-and-filter machinery (Phase 59) is a structurally different reduce strategy from the quorum reduce every prior rung (including, per D-01, this one) uses.
**How to avoid:** The task-rung fixture MUST use `reduce.strategy: "quorum"` (matching every prior rung's own fixture, `test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml:63-65`), never `"filter"`. This is not a live hazard if the fixture follows precedent, but is worth stating explicitly as a MUST, not an implicit assumption, since D-01 only says "the same N=2 tidepool the planner rungs rode" without naming the reduce strategy.
**Warning signs:** N/A if the fixture correctly uses quorum — this is a preventable-by-design pitfall, not a runtime symptom to watch for.

### Pitfall 4: A forgotten Dockerfile COPY/import-guard entry ships a broken image that only fails at live dispatch
**What goes wrong:** A new Python module (executor prompt, executor evidence pre-step, new tool) is added to `verifier/` but not to the Dockerfile's `COPY` list or its `python -c "import ..."` build-time guard; `make test-langgraph-verifier` (pytest against the SOURCE tree) still passes, `make lint` still passes, but the built image is missing the module and crashes on first live dispatch.
**Why it happens:** This exact class already bit the project twice (57-20 forgot `planner_prompt.py`'s COPY line — see `cmd/tide-langgraph-verifier/Dockerfile`'s own comment history at lines 84-92, which was extended specifically because of this incident).
**How to avoid:** Every new `.py` file under `cmd/tide-langgraph-verifier/verifier/` gets added to BOTH `Dockerfile:45-58` (COPY) AND `Dockerfile:93` (import guard) in the SAME commit that introduces it. Verify with a real `docker build` (not just `pytest`) before declaring the Python-side work complete.
**Warning signs:** `make test-langgraph-verifier` green but a live kind dispatch's pod logs show `ModuleNotFoundError` — this is a build-verification gap, not a runtime bug, so catch it with a build step, not a live cluster run.

### Pitfall 5: The LangGraph candidate sibling has no `events.jsonl` — a naive evidence-packet design that assumes symmetric file-based trace access will only work for the CLI reference sibling
**What goes wrong:** A tool-loop-trace evidence builder written and tested only against the CLI reference sibling (which DOES have `events.jsonl`) silently produces empty/degraded evidence for the LangGraph candidate sibling.
**Why it happens:** The two runtimes instrument themselves via structurally different mechanisms (CLI: raw stream-json tee to a file; LangGraph: live OTel span export, Phase 54 OBS-05) — there is no single file both write.
**How to avoid:** Design the tool-loop-trace evidence source explicitly per-runtime from the start (see Pattern 7 and Open Questions) rather than assuming a shared file path. `run_agent`'s own return value (`result["messages"]`, the full LangGraph conversation including tool calls) is a candidate-only alternative source that needs no OTel dependency — flagged as an option, not prescribed.
**Warning signs:** The floor evaluator's tool-loop-behavior finding for the LangGraph candidate reads as vacuous/generic compared to a rich CLI reference finding — a qualitative tell during the first cheap-tier lap's judge-rationale review.

### Pitfall 6: `RunEvidence` is currently a Go-only-populated field — assuming the LangGraph side already stamps it will produce a hollow evidence packet for the candidate
**What goes wrong:** An evidence-packet design that reads `EnvelopeOut.RunEvidence.ChangedFiles` symmetrically from both siblings' `out.json` files will get real data from the CLI sibling and an entirely absent field from the LangGraph sibling.
**Why it happens:** Verified via direct grep — `write_envelope_out`'s `run_evidence` parameter has never been passed by any LangGraph call site, for any role, in the codebase's history.
**How to avoid:** Budget populating `RunEvidence` in the new executor branch as NEW work (Pattern 6, finding 6), not as "already works, just read it."
**Warning signs:** A `changedFiles` evidence field that is present for `s0` (CLI) and absent/empty for `s1` (LangGraph) in the rendered floor prompt during the first cheap-tier lap.

## Code Examples

### The 57.1-08 promotion/rollback proof shape (directly reusable for D-17)

Source: `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md` (verified, read in full this session). The exact sequence Phase 60's own billable proof plan should replay:

```
1. tide approve <reduce-cr-name> -n <namespace> --system <experiment-name>
   → controller applies status.promotion (level=task, field=image, mechanism=levelsPatch)
   → live spec.subagent.levels.task.image = <langgraph image ref>
2. Read back: promotion-record.txt, levels-after-promotion.txt, image-after-promotion.txt
   → assert previousValue is either absent (genuine transition, <unset> before) or the prior CLI image
3. Post-promotion dispatch proof: a FRESH real Task-level dispatch (not part of the committed
   fixture) on the now-promoted Levels.task.image, asserting exitCode 0 and real committed output
4. Rollback: tideproject.k8s/rollback-system=true annotation
   → live image restored to the EXACT recorded previousValue (nil-vs-empty distinguished)
5. Re-promote through the SAME shipped path (delete terminal RolledBack object, re-apply)
   → floor evaluator independently re-judges, tide approve --system re-applied
6. Cluster teardown: kind delete cluster --name tide-test (after all captures taken)
```

### `RenderShadowFloorPrompt`'s render-test pinning pattern (mirror for the new executor floor template)

Source: `internal/systemloop/evaluator_prompt_test.go:110-160` (verified, read in full). Per-field `strings.Contains` assertions, PLUS explicit "must NOT render this transport-only field" assertions for any field threaded via env-var substitution rather than direct template rendering:

```go
func TestRenderShadowFloorPrompt(t *testing.T) {
	t.Run("fully populated renders every field", func(t *testing.T) {
		floorCtx := ShadowFloorContext{ /* ... */ }
		out, err := RenderShadowFloorPrompt(floorCtx)
		// assert each field individually — "Opus-authored templates drop fields silently;
		// a single spot-check would not catch it"
		if !strings.Contains(out, floorCtx.Rung) { t.Errorf(...) }
		// ...
		// transport-only fields (substituted pod-side, never template-rendered) must NOT appear:
		if strings.Contains(out, floorCtx.CandidateUID) {
			t.Errorf("rendered prompt must NOT render CandidateUID %q — transport-only field", floorCtx.CandidateUID)
		}
	})
}
```

### The `render_planner_system_prompt` pattern (mirror for `render_executor_system_prompt`)

Source: `cmd/tide-langgraph-verifier/verifier/planner_prompt.py` (verified, read in full). A compiled-in Python string function, keyed by dispatch level/shape, drift-guarded against the target schema by a dedicated test:

```python
def render_planner_system_prompt(level: str = DEFAULT_LEVEL) -> str:
    """... kept in sync with verifier.models.TaskSpec.model_fields by
    tests/test_planner_prompt.py's drift guard ..."""
    child_kind, parent_ref_field = _LEVEL_CONTRACT.get(level, _LEVEL_CONTRACT[DEFAULT_LEVEL])
    # ... returns a fully-formed system prompt string, NOT a render of the Go .tmpl file
```

An executor-role equivalent would drop the `ChildCRDEmission` framing entirely (D-13: no children) and instead state the worktree-confinement / DeclaredOutputPaths / commit-is-deterministic-not-your-job contract — i.e., a prose equivalent of `task_executor.tmpl`'s directives, hand-translated once, not derived from the Go template file at runtime.

### The existing task-rung-shaped fixture Task (already correctly generic — reusable pattern for D-18)

Source: `test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml` (verified, read in full). Confirms `ExpandTidepool` needs a real, ordinary Task spec as `base` — for a task-rung fixture this means an ordinary `filesTouched`/`declaredOutputPaths`/`promptPath`-bearing Task (unlike the planner-rung fixtures, whose `base` Task exists only as a vehicle for the tidepool block and never itself executes):

```yaml
apiVersion: tideproject.k8s/v1alpha3
kind: Task
metadata:
  name: shadow-pair-task-rung-reduce
  namespace: tide-shadow-pair-task-rung
spec:
  planRef: shadow-pair-task-rung-plan
  promptPath: "children/shadow-pair-task-rung-task.json"   # a REAL executor prompt this time
  filesTouched: [main.go, main_test.go]                     # REAL — both siblings actually execute
  declaredOutputPaths: [main.go, main_test.go]
  tidepool:
    "n": 2          # quoted — YAML 1.1 boolean coercion trap
    rung: task      # NEW value
    siblingOverrides:
      - image: __CLI_IMAGE__
      - image: __LANGGRAPH_IMAGE__
    reduce:
      strategy: quorum   # MUST be quorum, not filter — see Pitfall 3
      minSuccess: 2
```

Per D-18, the fixture prompt itself must be a real small coding task with a gate command (unlike the planner-rung fixtures' decomposition prompts) — Phase 51's red/green task fixtures (`test/integration/kind/testdata/`) are the cited raw material for this.

## State of the Art

| Old Approach | Current Approach | When Changed | Impact |
|--------------|------------------|---------------|--------|
| "Every rung sibling dispatches as a PLANNER" (`TidepoolSpec.Rung`'s current doc comment, `task_types.go:206`) | Rung→Role becomes rung-typed: planner rungs → `Role="planner"`; task rung → `Role="executor"` | This phase (D-02) | The doc comment itself needs updating in the same commit as the schema/controller changes — it currently asserts something Phase 60 makes false |
| `agent.ROLE_REGISTRY` has 3 roles (verifier, planner, reduce) | 4 roles (+ executor) | This phase (D-09) | The registry's own comment already anticipates and names this exact addition |
| Floor evaluator evidence = child-count only (via `siblingChildEvidence`, since REPLACED by the pod-side `out.json` read per 260729-lge2) | Floor evaluator evidence varies by rung: child-count-shaped for planner rungs, diff/commit/trace-shaped for the task rung | This phase (D-06/D-07) | The `ShadowFloorContext` type (or a sibling type) needs to grow new fields; the template-selection branch in `experiment_controller.go:453-499` needs a new arm |

**Deprecated/outdated:**
- `TidepoolSpec.Rung`'s doc comment ("EVERY sibling in this group dispatch as a PLANNER") — factually superseded by this phase; must be revised, not left stale (CONTEXT.md D-02 already flags this).
- `agent.ROLE_REGISTRY`'s comment reserving the executor role string ("deliberately not spelled out literally here so a blunt grep for it stays a true negative") — this phase is explicitly the one that resolves that reservation; the comment should be replaced with the real registry entry, not left as a forward-reference once the entry exists.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | `EnvelopeIn.Rung` being unset for a task-rung sibling (Pattern 1) is a real, observable inconsistency but may not break any CURRENT downstream consumer, since every functional gate (`succeededTaskBranches`, `ensureRungWinnerCarried`) reads `Task.Spec.Rung` (the CRD field, correctly stamped) rather than `EnvelopeIn.Rung` (the wire field). This research did not exhaustively grep EVERY consumer of `EnvelopeIn.Rung` specifically (as opposed to `Task.Spec.Rung`) to confirm zero functional impact — only that the two known candidates are unaffected. | Pattern 1 | If some consumer DOES read `EnvelopeIn.Rung` (e.g., pod-side Python via `env.rung`, which `envelope.py:143` DOES read: `rung=raw.get("rung", "")`), an empty value there would matter — e.g., if a future executor-side pod check gates on `env.rung` truthiness the way `__main__.py:384`'s planner gate does today. Recommend fixing Pattern 1 regardless of this uncertainty — the fix is cheap, symmetric, and closes an inconsistency that would otherwise need re-litigating per-consumer. |
| A2 | The recommended fix shape in Pattern 1 (`if rung := task.Spec.Rung; rung != "" && !isReduceCR { envIn.Rung = rung; if rung != "task" { ... } }`) is syntactically illustrative, not a verified-compiling diff — this research read the surrounding function but did not apply and compile the change. | Pattern 1 | Low risk — the planner/executor implementing this should treat it as a starting shape, verify against the full function context (imports, variable shadowing with the existing `rungLevel :=` pattern used elsewhere in the file), and run `go build`/`go vet` before committing. |
| A3 | The Dockerfile COPY list (Pattern 6, Pitfall 4) currently omits `verifier/models/` from the per-file COPY discipline "as the one deliberate exception" (directory COPY) — this research assumes a NEW executor-support module (e.g. `executor_prompt.py`) follows the per-file COPY convention like `planner_prompt.py` did, not the directory-COPY exception (which is reserved for codegen output specifically). | Recommended Project Structure, Pitfall 4 | Low risk — misjudging this only affects which exact Dockerfile line gets a new entry, not whether one is needed; the build-time import guard would catch either mistake immediately. |
| A4 | `resolveVendor`/`ResolveProvider` (`dispatch_helpers.go`) are assumed to need NO changes for the task rung, since `levelOverrideKey("task") == "task"` already existed before this phase (it was never `"task"`-blind the way `Rung`'s CEL enum and `buildEnvelopeIn`'s gate were) — this research confirmed the `levelOverrideKey` table's `"task"` case exists and is unchanged by rung-marking, but did not exhaustively trace every vendor/model resolution call site for a task-rung sibling specifically. | Architecture Patterns (implicit) | Low risk — `resolveTaskProvider`/`resolveTaskImage` (the Task-dispatch-specific wrappers, `dispatch_helpers.go:1108-1178`) already route through `dispatchLevelForTask`, which correctly returns `"task"` for a task-rung sibling (verified) — this is the SAME function whose OTHER caller (Pattern 1's `buildEnvelopeIn`) has the bug, but `resolveTaskProvider`/`resolveTaskImage` themselves have no analogous `!= "task"` gate to trip over, so this path is very likely already correct. |

**If this table is empty:** N/A — see above.

## Open Questions (RESOLVED)

1. **What is the tool-loop-trace evidence source for the LangGraph candidate sibling, given it writes no `events.jsonl`?**
   - What we know: The CLI reference sibling has a readable `events.jsonl` file, pod-side-accessible by the evaluator via the shared PVC. The LangGraph candidate's only current instrumentation is live OTel span export (not locally readable). `run_agent`'s own return value (`result["messages"]`, the full tool-call/tool-result conversation LangGraph's `create_agent` returns from `.invoke()`) is available in-process during the candidate's OWN dispatch (not the evaluator's) — it could be serialized to a new local file (mirroring `events.jsonl`'s role) at executor-dispatch time, giving the evaluator a symmetric, file-based source for BOTH siblings.
   - What's unclear: Whether the plan should (a) add a new LangGraph-side "write my own tool-loop trace to a local file" step (symmetric with the CLI, straightforward, adds a small new artifact), or (b) have the floor evaluator derive DIFFERENT-shaped evidence per runtime (CLI: parse `events.jsonl`; LangGraph: read `RunEvidence.Commands` only, once populated per Pitfall 6) and accept structurally asymmetric evidence depth between the two siblings, since the floor is absolute (D-14) rather than comparative — asymmetric evidence depth may be tolerable precisely because the judgment isn't a head-to-head contest.
   - Recommendation: Given D-14's absolute-floor framing (never a contest), option (b) is lower-effort and may be sufficient — the floor judge doesn't need SYMMETRIC evidence, only SUFFICIENT evidence per sibling. Recommend the plan explicitly decide this rather than defaulting to (a)'s extra build cost without confirming (b) is insufficient first. This is squarely inside CONTEXT.md's "Evidence-packet format... Claude's Discretion" — flagging for that discretion to be exercised deliberately, not by default.
   - RESOLVED: option (b) adopted (60-05 Task 2 — executor_evidence.py). The floor evaluator derives per-runtime tool-loop-trace evidence — CLI reference from `events.jsonl`, LangGraph candidate from `RunEvidence.Commands` / last-messages — and ACCEPTS structurally asymmetric evidence depth, since D-14's floor is absolute (sufficient-per-sibling, not symmetric-across-siblings). No new "LangGraph writes its own trace file" artifact is built (option (a) rejected as unneeded build cost). Documented in executor_evidence.py's module doc.

2. **Should the executor role's `response_format` be `None` (prose-only) or a new typed completion record?**
   - What we know: `ROLE_REGISTRY`'s existing entries all pair a tool list with a `ToolStrategy(<SomeModel>)`. `create_agent`'s `response_format` parameter accepts `None` (this research did not verify LangChain's exact behavior with `response_format=None` against the pinned `langchain==1.3.14` — flagged as unverified, not assumed).
   - What's unclear: Whether a typed completion record (e.g., an `ExecutorCompletion` model with `result: str`/`filesChanged: list[str]`) gives meaningfully better fail-closed parsing than falling back to `run_agent`'s existing prose path (`result["messages"][-1].content`), which is already how the verifier/reduce roles' non-structured fallback works today.
   - Recommendation: CONTEXT.md explicitly marks this Claude's Discretion (D-13). Given the executor's real output of record is the git commit itself (deterministic, D-12) plus `Artifacts`/`git.headSHA` (also deterministic, computed post-loop, not parsed from the model's text) — the model's own text output plays a smaller correctness role here than for planner (whose text/ChildCRDEmission IS the entire product). A prose-only `response_format=None` may be sufficient; verify against `langchain==1.3.14`'s actual `create_agent` signature before committing to either shape.
   - RESOLVED: bounded Claude's Discretion (D-13), deferred to 60-04 Task 2. Default is prose-only (`response_format=None`) — the executor's output of record is the deterministic git commit + `git.headSHA`/`artifacts` (computed post-loop, not parsed from model text), so a typed completion record earns its place only if it demonstrably improves fail-closed parsing against the pinned `langchain`; 60-04 Task 2 verifies `create_agent`'s `response_format=None` behavior against the pin before committing to either shape.

## Environment Availability

No new external dependencies. All required tooling (Python 3.13-slim-bookworm base image, git CLI inside the image, `kind`, `docker`, the pinned `langchain`/`langgraph`/`langchain-anthropic` packages) is already present and verified working by Phase 57/57.1's own billable proofs. Skipping this section's table — no new environment probes are needed.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Go framework | Go stdlib `testing` (unit) + Ginkgo v2.28/Gomega (envtest, Layer A) + plain `go test` (Layer B kind, `test/integration/kind`) |
| Python framework | pytest, via `cmd/tide-langgraph-verifier/verifier/tests/` |
| Go config | no separate config file; `go test ./...` / `make test` (unit tier) / `make test-int` (full: envtest + kind) |
| Python config | `cmd/tide-langgraph-verifier/requirements-dev.txt` + `.venv`, driven by `make test-langgraph-verifier` |
| Quick run command (Go) | `go test ./internal/controller/... ./internal/systemloop/... ./pkg/dispatch/... -run <TestName> -v` |
| Quick run command (Python) | `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_agent.py -x -q` |
| Full suite command (Go) | `make test-int` (MAKE_EXIT + `^--- FAIL\|^FAIL\s` form — NOT Ginkgo-SUCCESS-only, per CLAUDE.md) |
| Full suite command (Python) | `make test-langgraph-verifier` |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| MIG-05 | `buildEnvelopeIn` stamps `EnvelopeIn.Rung="task"` for a `Task.Spec.Rung="task"` dispatch | unit | `go test ./internal/controller/... -run TestBuildEnvelopeIn_TaskRung -v` | ❌ Wave 0 (new test) |
| MIG-05 | `ensureRungWinnerCarried` returns `carryViaBranch` for `Rung=="task"` without calling `resolveRungWinnerParent` | unit | `go test ./internal/controller/... -run TestEnsureRungWinnerCarried_TaskRung -v` | ❌ Wave 0 (new test) |
| MIG-05 | `agent.ROLE_REGISTRY["executor"]` resolves a tool set + response_format | unit | `pytest verifier/tests/test_agent.py -k executor -x -q` | ❌ Wave 0 (extend `test_agent.py`) |
| MIG-05 | New executor floor template renders every evidence field, omits transport-only fields | unit | `go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt -v` | ❌ Wave 0 (new test, mirrors `TestRenderShadowFloorPrompt`) |
| MIG-05 | `write_envelope_out` emits `git.headSHA`/`artifacts` when provided | unit | `pytest verifier/tests/test_envelope.py -k git -x -q` | ❌ Wave 0 (extend `test_envelope.py`) |
| MIG-05 | Executor dispatch: empty worktree diff → `TerminalReason=blocked` | unit | `pytest verifier/tests/test_planner_dispatch.py -k executor_empty_diff -x -q` (or a new `test_executor_dispatch.py`) | ❌ Wave 0 |
| MIG-05 | End-to-end: task-rung shadow-pair on kind, both siblings commit real diffs, floor evaluator reads both, quorum reduce converges | kind (Layer B) | `make test-int` (new spec, e.g. `shadow_task_rung_test.go`) | ❌ Wave 0 |
| MIG-05 | SYS-01 promotion flips `Levels.task.image` live; rollback restores exact `previousValue` | manual (billable proof, per D-16/D-17) | scripted `check_promotion.py`-style checker (mirrors 57.1-08's `check_promotion.py`) | ❌ Wave 0 |

### Sampling Rate
- **Per task commit:** targeted `go test`/`pytest -k` for the touched package/module.
- **Per wave merge:** `make test-int` (Go) + `make test-langgraph-verifier` (Python) + `make lint`.
- **Phase gate:** Full suite green (both languages) + a real `docker build` of the LangGraph image (Pitfall 4) before `/gsd:verify-work`; the billable SYS-01 proof lap is a SEPARATE, human-gated milestone within the phase, not part of the automated suite.

### Wave 0 Gaps
- [ ] `internal/controller/task_controller_extracted_test.go` (or a new file) — RED test proving the current `buildEnvelopeIn` gate mishandles `Rung: "task"` (Pattern 1), BEFORE the fix lands.
- [ ] `internal/controller/tidepool_test.go` — RED test proving the current `ensureRungWinnerCarried`/`resolveRungWinnerParent` hard-fails `Rung: "task"` (Pattern 2), BEFORE the fix lands.
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` — extend for the new `ROLE_REGISTRY["executor"]` entry.
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_executor_prompt.py` — new, mirrors `test_planner_prompt.py`'s drift-guard pattern.
- [ ] `cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py` — new, for the pod-side worktree-diff pre-step (Pattern 7).
- [ ] `internal/systemloop/evaluator_prompt_test.go` — new `TestRenderExecutorShadowFloorPrompt`, mirroring `TestRenderShadowFloorPrompt`'s exact per-field-assertion shape.
- [ ] `test/integration/kind/testdata/shadow-pair-task-rung/` — new fixture directory, mirroring `shadow-pair-plan-rung/`'s file set (project.yaml, per-namespace-resources.yaml, README.md, system-candidate.yaml, system-experiment.yaml, tidepool-task.yaml, fixture-prompt.md).
- [ ] Dockerfile COPY + import-guard entries for every new `.py` module (Pitfall 4) — not a test file, but a build-verification gap that belongs in Wave 0 planning regardless.

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-------------------|
| V2 Authentication | No | Unaffected — this phase adds no auth surface; the executor dispatch reuses the existing signed-token/credproxy flow unchanged |
| V3 Session Management | No | N/A |
| V4 Access Control | Yes | The new command-execution tool is a genuinely NEW code-execution surface. Structural bounds (D-10, verified in place): worktree-cwd confinement (mirrors `_resolve_in_worktree`'s realpath-based confinement, `tools.py:91-113`), the existing role-agnostic egress NetworkPolicy (deny-all-except-proxy/DNS), no ambient provider credentials in the pod (credproxy-only), and an explicit execution timeout (mirror `GATE_COMMAND_TIMEOUT_SECONDS`/`COMMIT_TIMEOUT_SECONDS`'s existing pattern) |
| V5 Input Validation | Yes | The new command tool accepts a MODEL-SUPPLIED command string (unlike `run_gate_command`, which discards its parameter and reads only `TIDE_GATE_COMMAND`) — this is the ONE tool in the entire image where the model chooses WHAT runs, not just WHEN. This is a deliberate, D-10-locked design choice (an executor must be able to run arbitrary build/test commands), not an oversight — but it means this tool is the highest-scrutiny new surface in the phase and should get explicit security review attention disproportionate to its code size |
| V6 Cryptography | No | Unaffected |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|----------------------|
| Prompt-injection-driven arbitrary command execution via the new bounded command tool (a malicious fixture repo's README/code could attempt to steer the model into running a destructive or exfiltrating command) | Tampering / Elevation of Privilege | Structural bounds already in place at other layers (worktree-cwd via `subprocess.run(..., cwd=worktree_dir, ...)`, deny-all-except egress, no ambient credentials in the pod) mean even a successfully-injected command has a bounded blast radius: it can read/write inside the worktree and reach only the egress-proxy/DNS/credproxy/API-server, matching `git_read`'s existing "defense-in-depth ON TOP of the structural ReadOnly-mount layer" precedent (`tools.py:243-245`) — apply the SAME "tool-layer allowlist/confinement is defense-in-depth on top of structural enforcement, never the sole layer" discipline to the new tool |
| Confinement-escape via a crafted `cwd`/path argument (mirrors the existing `_resolve_in_worktree` symlink/traversal defense) | Tampering | Reuse `_resolve_in_worktree`'s exact `os.path.realpath` double-check pattern (`tools.py:91-113`) for any path-shaped argument the new tool accepts, rather than writing a new confinement check from scratch |
| A hung/adversarial command consuming the pod indefinitely | Denial of Service | Mirror `GATE_COMMAND_TIMEOUT_SECONDS`'s existing `subprocess.TimeoutExpired` handling (`tools.py:342-363`) — the K8s Job's `activeDeadlineSeconds` remains the ultimate backstop regardless, per the existing project-wide convention |
| An executor emitting a "successful" `EnvelopeOut` while writing outside `DeclaredOutputPaths` | Tampering | D-11 (locked): enforcement is at the COMMIT chokepoint (diff paths ⊆ `DeclaredOutputPaths`, checked deterministically before the commit lands), not only at the tool layer — mirrors the CLI harness's existing HARN-05 enforcement contract; the new executor branch in `__main__.py` must implement this check before calling `commit.commit_worktree`, fail-closed on violation (a NEW check — `commit.py` today has no such gate; verified by reading it in full) |

## Sources

### Primary (HIGH confidence — all `[VERIFIED: codebase]`, read directly this session)
- `api/v1alpha3/task_types.go` — `TidepoolSpec.Rung` (:190-227), `TaskSpec` (:334-447), `TaskSpec.Rung` (:437-446)
- `api/v1alpha3/system_experiment_types.go` — `ShadowPairRef` (:77-102)
- `api/v1alpha3/system_candidate_types.go` — `PromotionTarget` (:51-64)
- `internal/controller/task_controller.go` — `buildEnvelopeIn` (:2570-2681), the reduce-CR owner-ref guard (:330-374), `handleTidepoolFilterCompletion` (:4152-4250), `dispatchLevelForTask`-driven token-kind selection (:1320-1368)
- `internal/controller/tidepool.go` — `stampTidepoolWinner`/`succeedTidepoolQuorum` (:400-451), `failTidepoolWinnerCarriedNothing` (:504-538), `ensureRungWinnerCarried`/`winnerCarryResult` (:540-653), `resolveRungWinnerParent` (:655-753), `stampFilterWinnerLoopStatus` (:994-1029)
- `internal/controller/git_writer.go` — `succeededTaskBranches` (:34-127)
- `internal/controller/dispatch_helpers.go` — `levelOverrideKey` (:383-431), `resolveVendor`/`ResolveProvider`/`resolveImage` (:432-1090), `dispatchLevelForTask`/`resolveTaskImage`/`resolveTaskProvider` (:1108-1178)
- `internal/harness/worktree.go` — `EnsureWorktree` (full file, 96 lines)
- `internal/reporter/materialize.go` — `ExpandTidepool` (:440-540)
- `pkg/dispatch/envelope.go` — `EnvelopeOut` fields (:370-424), `IsRepoWriteCapable` (:270-284), `GitOutput` (:507-518)
- `pkg/dispatch/run_evidence.go` — `RunEvidence`/`ChangedFile`/`Bounded` (full file)
- `pkg/dispatch/terminal_reason.go` — `TerminalReason` enum (full file)
- `internal/systemloop/evaluator_prompt.go` — `ShadowFloorContext`/`RenderShadowFloorPrompt` (:87-167)
- `internal/systemloop/evaluator_prompt_test.go` — `TestRenderShadowFloorPrompt` (:87-160+)
- `internal/systemloop/experiment_controller.go` — `dispatch` (:437-608), `deriveShadowFloorContext` (:651-702)
- `internal/systemloop/promotion.go` — `ApplyPromotion`/`levelConfigPointer` (full file)
- `internal/subagent/common/prompt_templates.go` — `LoadPromptTemplate`/`PromptTemplateVersion` (full file)
- `internal/subagent/common/templates/system_shadow.tmpl`, `task_executor.tmpl` (both read in full)
- `cmd/claude-subagent/main.go` — `run`/`completeRunEvidenceWithChangedFiles` (:104-256)
- `cmd/tide-langgraph-verifier/verifier/agent.py` — `ROLE_REGISTRY`/`build_agent_for_role`/`run_agent` (full file)
- `cmd/tide-langgraph-verifier/verifier/__main__.py` — `main`/`_handle_planner_result` (full file)
- `cmd/tide-langgraph-verifier/verifier/commit.py` — `ensure_worktree`/`commit_worktree` (full file)
- `cmd/tide-langgraph-verifier/verifier/tools.py` — all tool functions (full file)
- `cmd/tide-langgraph-verifier/verifier/envelope.py` — `write_envelope_out` and neighbors (:1-410)
- `cmd/tide-langgraph-verifier/verifier/planner_prompt.py` (full file)
- `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` (full file)
- `cmd/tide-langgraph-verifier/verifier/redact.py` — public API surface (grep-confirmed function names)
- `cmd/tide-langgraph-verifier/Dockerfile` (full file)
- `internal/reporter/tracesynth.go` — header doc comment (:1-45)
- `charts/tide/templates/dispatch-egress-networkpolicy.yaml` (full file)
- `test/integration/kind/testdata/shadow-pair-plan-rung/tidepool-task.yaml`, `system-experiment.yaml`, `fixture-prompt.md` (all read in full)
- `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md` (read in full)
- `Makefile` — `test-langgraph-verifier`, `test-int`, `lint`, `verify-dashboard-freshness` targets (grep-confirmed)
- `.planning/config.json` (read in full)

### Secondary (MEDIUM confidence)
- None — every claim in this document traces to a Primary source read this session. No WebSearch/Context7 lookups were needed; this phase is pure internal-architecture research with zero external-library surface.

### Tertiary (LOW confidence)
- None.

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — no new external dependencies; this section is a deliberate near-no-op
- Architecture (Rung→Role seam hazards): HIGH — every claim traced to a specific file/line read this session, including two previously-undocumented bugs (Patterns 1 and 2) found by tracing the actual current code rather than trusting CONTEXT.md's framing at face value
- Executor role build-out (Python side): HIGH on WHAT is missing (verified by direct grep/read), MEDIUM on the EXACT shape of the new code (the recommended shapes in Pattern 6/7 are illustrative starting points for the planner, not verified-compiling/verified-passing implementations)
- Evidence-packet design (D-06/D-07 mechanics): MEDIUM — the gap (no shared tool-loop-trace source between runtimes) is HIGH-confidence verified; the resolution is explicitly left as an Open Question per CONTEXT.md's own discretion framing

**Research date:** 2026-08-03
**Valid until:** 30 days (stable internal codebase; re-verify specific line numbers if Phase 57.1/59/other concurrent work lands additional commits to the same files before this phase's plan is executed)
