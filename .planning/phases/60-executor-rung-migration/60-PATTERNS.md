# Phase 60: Executor Rung Migration - Pattern Map

**Mapped:** 2026-08-03
**Files analyzed:** 23 (2 schema, 3 controller fixes, 3 Go test files, 3 systemloop/template, 4 Python modified, 2 Python new, 5 Python test files, 1 Dockerfile, fixture set + 1 kind spec)
**Analogs found:** 23 / 23 — every touchpoint has a byte-verified, same-repo analog. RESEARCH.md already read every one of these files in full this session and cites exact line numbers; this document adds the concrete copy-from excerpts the planner needs.

This phase is a "wire a new value through an existing machine" phase (RESEARCH.md's own framing) — every file below is either a small, surgical fix to an existing function, or a new file that mirrors an existing sibling file's exact shape one level up (the planner-rung ladder). There is no genuinely novel architecture; the two files flagged in "No Analog Found" are the only places where the analog is partial rather than exact.

## File Classification

| New/Modified File | Role | Data Flow | Closest Analog | Match Quality |
|---|---|---|---|---|
| `api/v1alpha3/task_types.go` (`TidepoolSpec.Rung`, `TaskSpec.Rung`) | model (CRD schema) | CRUD (enum widen) | same file, same fields (self-modification) | exact |
| `api/v1alpha3/system_experiment_types.go` (`ShadowPairRef.Rung`) | model (CRD schema) | CRUD (enum widen) | `api/v1alpha3/task_types.go`'s `Rung` fields | exact |
| `internal/controller/task_controller.go` (`buildEnvelopeIn` rung-stamping gate) | controller | transform (Task → EnvelopeIn) | same function, same file (fixing its own gate) | exact |
| `internal/controller/tidepool.go` (`ensureRungWinnerCarried` early-return) | controller | event-driven (reduce-completion state machine) | same function, same file | exact |
| `internal/controller/git_writer.go` (`succeededTaskBranches` comment) | controller | CRUD (branch-set query) | same function, same file (comment-only) | exact |
| `internal/controller/task_controller_extracted_test.go` (extend RED test) | test | request-response (unit) | `TestBuildEnvelopeIn_RungSibling` (same file, :711-784) | exact |
| `internal/controller/tidepool_test.go` (new RED test) | test | request-response (unit) | any existing `resolveRungWinnerParent`/`ensureRungWinnerCarried` table test in the same file | role-match |
| `internal/systemloop/evaluator_prompt.go` (new executor floor context/renderer) | service (prompt renderer) | transform | `ShadowFloorContext`/`RenderShadowFloorPrompt` (same file, :87-167) | exact |
| `internal/systemloop/experiment_controller.go` (template-selection branch) | controller | event-driven (dispatch decision) | `dispatch`'s existing `floorCtx.Rung` branch (:437-499) + `deriveShadowFloorContext` (:651-702) | exact |
| `internal/subagent/common/templates/system_shadow_executor.tmpl` (NEW) | template | request-response (LLM prompt) | `internal/subagent/common/templates/system_shadow.tmpl` (full file, 81 lines) | exact |
| `internal/systemloop/evaluator_prompt_test.go` (new `TestRenderExecutorShadowFloorPrompt`) | test | request-response (render test) | `TestRenderShadowFloorPrompt` (:110-160, cited in RESEARCH.md) | exact |
| `cmd/tide-langgraph-verifier/verifier/agent.py` (`ROLE_REGISTRY["executor"]` + `run_agent` executor branch) | service (role→tool-set factory) | request-response | same file's `"planner"` registry entry + `run_agent`'s planner special-case (:96-99, 159-182) | exact |
| `cmd/tide-langgraph-verifier/verifier/tools.py` (new bounded command tool) | utility (LangChain tool) | event-driven (agent tool-call) | `run_gate_command` (:303-363) for subprocess/timeout shape; `_resolve_in_worktree` (:91-113) for confinement | role-match (new capability, existing shape) |
| `cmd/tide-langgraph-verifier/verifier/envelope.py` (`write_envelope_out` +git/+artifacts) | model (wire-contract writer) | transform (dict → JSON) | same function, same file (:149-236) | exact |
| `cmd/tide-langgraph-verifier/verifier/__main__.py` (worktree-gate widen + new executor branch) | controller (entrypoint) | event-driven (dispatch state machine) | `_handle_planner_result` (:165-228) + the `role == "planner" and env.rung` gate (:384-388) | exact |
| `cmd/tide-langgraph-verifier/verifier/executor_prompt.py` (NEW) | service (prompt renderer) | transform | `planner_prompt.py` (full file, 131 lines) | exact |
| `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` (NEW) | service (pod-side deterministic pre-step) | file-I/O (worktree diff read) | `shadow_evidence.py` (full file, 142 lines) — structurally similar, reads a DIFFERENT source (see No Analog Found) | role-match |
| `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` (extend) | test | request-response (pytest) | `test_planner_role_has_write_tools_and_emission_schema` / `test_reduce_role_has_no_tools` (:219-236) | exact |
| `cmd/tide-langgraph-verifier/verifier/tests/test_executor_prompt.py` (NEW) | test | request-response (pytest) | `test_planner_prompt.py` (drift-guard pattern) | exact |
| `cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py` (NEW) | test | request-response (pytest) | `test_shadow_evidence.py` | role-match |
| `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` (extend) | test | request-response (pytest) | existing `write_envelope_out` assertions in the same file | exact |
| `cmd/tide-langgraph-verifier/Dockerfile` (COPY + import-guard for new modules) | config | batch (build-time) | existing `COPY .../shadow_evidence.py .../filter_evidence.py` lines (:45-58) + import guard (:93) | exact |
| `test/integration/kind/testdata/shadow-pair-task-rung/` (NEW fixture dir) | config (test fixture) | batch | `test/integration/kind/testdata/shadow-pair-plan-rung/` (7-file set) | exact |
| `test/integration/kind/shadow_task_rung_test.go` (NEW Layer B spec) | test | request-response (kind e2e) | the existing `shadow-pair-plan-rung` kind spec (name not read this session — grep `shadow.*plan.*rung` in `test/integration/kind/*_test.go` before authoring) | role-match |

## Pattern Assignments

### `api/v1alpha3/task_types.go` — `TidepoolSpec.Rung` / `TaskSpec.Rung` enum widen

**Analog:** the fields themselves (additive CEL enum change + doc-comment revision, D-02).

**Current `TidepoolSpec.Rung`** (lines 206-227, verified):
```go
// Rung makes EVERY sibling in this group dispatch as a PLANNER at the
// named rung (Phase 57 D-01 operator-approved extension) — envelope
// Role="planner", Level=<rung>, planner caps — so a shadow-pair sibling
// exercises the SHIPPED planner path rather than an executor look-alike
// (the "wired but never ran the shipped path" defect class this
// milestone exists to stop repeating).
// ...
// +optional
// +kubebuilder:validation:Enum=project;milestone;phase;plan
Rung string `json:"rung,omitempty"`
```
This doc comment's premise ("EVERY sibling... dispatch as a PLANNER") is exactly what D-02 makes false — it MUST be revised in the same commit as the CEL enum widen (`...Enum=project;milestone;phase;plan;task`), not left stale (CLAUDE.md's "match reality" discipline / RESEARCH State of the Art table).

**Current `TaskSpec.Rung`** (lines 437-446, verified) carries the identical CEL enum and needs the identical one-line widen — it is the materialized landing spot `ExpandTidepool` copies the group value onto.

**`make manifests` zero-diff discipline** applies: regenerate CRD YAML in the same commit, verify no unrelated diff.

---

### `internal/controller/task_controller.go` — `buildEnvelopeIn` rung-stamping gate (Pattern 1, the load-bearing bug)

**Analog:** the function's own pre-existing planner-rung branch, verified at lines 2664-2670:
```go
isReduceCR := task.Spec.Tidepool != nil && task.Spec.Tidepool.Reduce != nil
if rungLevel := dispatchLevelForTask(task); rungLevel != "task" && !isReduceCR {
    envIn.Role = rolePlanner
    envIn.Level = rungLevel
    envIn.Dispatch = &pkgdispatch.DispatchMeta{ParentName: task.Name}
    envIn.Rung = rungLevel
}
```
`dispatchLevelForTask` (`internal/controller/dispatch_helpers.go:1121-1126`):
```go
func dispatchLevelForTask(task *tideprojectv1alpha3.Task) string {
	if task != nil && task.Spec.Rung != "" {
		return task.Spec.Rung
	}
	return "task"
}
```
Once `Rung: "task"` is legal, `dispatchLevelForTask` returns `"task"` for a task-rung sibling, so `rungLevel != "task"` is **false** and `envIn.Rung` never gets stamped — the seam hazard CONTEXT.md D-04 warns about, traced to its exact line. RESEARCH.md's recommended fix shape (Pattern 1, illustrative — verify against the full function/imports before committing):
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

**RED-first test to extend:** `TestBuildEnvelopeIn_RungSibling` (`internal/controller/task_controller_extracted_test.go:711-784`) is the EXACT existing analog to extend with a new `t.Run` subtest for `Task.Spec.Rung == "task"`, asserting `envIn.Rung == "task"` AND `envIn.Role == "executor"` AND `envIn.Level == "task"` (unlike the four planner rungs, Role/Level must NOT be overwritten). Full excerpt of the existing subtest to mirror:
```go
t.Run("rung-marked Task carries rung on the wire", func(t *testing.T) {
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-rung-sibling", Namespace: "default", UID: types.UID("uid-rung-sibling")},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             "plan-01",
			FilesTouched:        []string{"main.go"},
			DeclaredOutputPaths: []string{"main.go"},
			Rung:                "plan",
		},
	}
	envIn, envBytes, err := r.buildEnvelopeIn(context.Background(), task, project, 1, "tok", "")
	if err != nil {
		t.Fatalf("buildEnvelopeIn: %v", err)
	}
	if envIn.Rung != "plan" {
		t.Errorf("EnvelopeIn.Rung = %q, want %q", envIn.Rung, "plan")
	}
	if envIn.Role != rolePlanner {
		t.Errorf("EnvelopeIn.Role = %q, want %q (rung sibling dispatches as a planner)", envIn.Role, rolePlanner)
	}
	if envIn.Level != "plan" {
		t.Errorf("EnvelopeIn.Level = %q, want %q", envIn.Level, "plan")
	}
	if !strings.Contains(string(envBytes), `"rung":"plan"`) {
		t.Errorf(`rendered envelope JSON missing "rung":"plan"; got: %s`, string(envBytes))
	}
	if !envIn.IsRepoWriteCapable() {
		t.Error("IsRepoWriteCapable() = false, want true for a rung-marked sibling")
	}
})
```
The `task` rung's new subtest should assert `envIn.Role == "executor"` (not `rolePlanner`) and `envIn.Level == "task"` — the one place this rung diverges from the copy-paste of the `plan` subtest.

---

### `internal/controller/tidepool.go` — `ensureRungWinnerCarried` early-return (Pattern 2)

**Analog:** the function's own existing early-return, verified at lines 597-600:
```go
func (r *TaskReconciler) ensureRungWinnerCarried(ctx context.Context, winnerSibling *tideprojectv1alpha3.Task, reduce *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) (winnerCarryResult, error) {
	if winnerSibling.Spec.Rung == "" {
		return carryViaBranch, nil
	}

	parentKind, _, parentObj, carry, err := r.resolveRungWinnerParent(ctx, winnerSibling, project)
	...
```
`resolveRungWinnerParent`'s switch (lines 686-753) has cases for exactly `"plan"`, `"phase"`, `"milestone"`, `"project"`; its `default` (verified, lines 749-751):
```go
default:
    return "", "", nil, carryFailedEmpty, fmt.Errorf(
        "ensureRungWinnerCarried: rung %q on winner %q has no materialization parent resolver", winnerSibling.Spec.Rung, winnerSibling.Name)
```
A `Rung: "task"` winner falls into `default` → `carryFailedEmpty` → `failTidepoolWinnerCarriedNothing` hard-fails the reduce CR on every run — a 100%-reproducible defect, not a flake (Pitfall 2). Fix shape (widen the early-return, RESEARCH's recommended shape):
```go
if winnerSibling.Spec.Rung == "" || winnerSibling.Spec.Rung == "task" {
    return carryViaBranch, nil
}
```
Semantically correct, not a workaround: `carryViaBranch` means "the winner's product is its branch," true for an executor sibling (SC2 — it commits real work). D-03's "throwaway" semantics are separately implemented by `succeededTaskBranches`'s exclusion (see next section) — do not conflate the two chokepoints.

**Second, separate call site (Pitfall 3):** `stampFilterWinnerLoopStatus` (`tidepool.go:1006-1029`, per RESEARCH) ALSO calls `resolveRungWinnerParent` and would hit the identical `default` branch for a `filter`-strategy reduce. The task-rung fixture's `reduce.strategy` MUST be `"quorum"` (never `"filter"`) to sidestep this call site entirely — a fixture-design constraint, not a code fix this phase needs to make (Pitfall 3's own framing: "not a live hazard if the fixture follows precedent").

**RED-first test:** extend `internal/controller/tidepool_test.go`'s existing `resolveRungWinnerParent`/`ensureRungWinnerCarried` table (grep the file for `func TestResolveRungWinnerParent` or `func TestEnsureRungWinnerCarried` to find the exact table shape before authoring — RESEARCH.md's Wave-0-gap line names this file but this session did not open it; treat the four existing rung cases (`plan`/`phase`/`milestone`/`project`) as the literal table rows to extend with a fifth `task` row asserting `carryViaBranch, nil` with zero `resolveRungWinnerParent` call).

---

### `internal/controller/git_writer.go` — `succeededTaskBranches` comment accuracy (Pattern 3, comment-only)

**Current code** (verified, lines 115-121):
```go
// Plan 57-19: a winner-labeled sibling that is also a write-capable
// rung planner carries its product via the child-CRD materialization
// leg, never via this (deliberately empty) branch — exclude it so it
// can never reach --integrate-task-branches as a silent no-op merge.
if role == tidepoolRoleSibling && t.Labels[owner.LabelTidepoolWinner] == "true" && t.Spec.Rung != "" {
    continue
}
```
This reads `Task.Spec.Rung` (the CRD field, correctly materialized by `ExpandTidepool` regardless of Pattern 1's `buildEnvelopeIn` bug) — a `Rung: "task"` winner is ALREADY correctly excluded, zero functional change needed. The comment's reasoning ("carries its product via the child-CRD materialization leg") is wrong for an executor winner (D-13: no children at all — the branch is simply throwaway per D-03), so update the comment in the SAME commit as the Pattern 2 fix so a future reader isn't misled about WHY a task-rung winner is excluded. This is a documentation-accuracy nit, not a functional gap — do not add a redundant `Rung != "task"` special case; the existing `Rung != ""` condition already covers it.

---

### `internal/systemloop/evaluator_prompt.go` — new executor floor context + renderer

**Analog:** `ShadowFloorContext` / `RenderShadowFloorPrompt`, the SAME file, verified in full (lines 87-167):
```go
type ShadowFloorContext struct {
	// Rung is the planner rung under judgment: project|milestone|phase|plan
	Rung string
	FixturePrompt string
	CandidateBranch string
	CandidateUID string   // TRANSPORT ONLY — never rendered by the template
	ReferenceBranch string
	ReferenceUID string    // TRANSPORT ONLY — never rendered by the template
	CandidateImage string
	ReferenceImage string
}

func RenderShadowFloorPrompt(floorCtx ShadowFloorContext) (string, error) {
	tmpl, err := common.LoadPromptTemplate("shadow", "system")
	if err != nil {
		return "", fmt.Errorf("systemloop: load shadow floor prompt template: %w", err)
	}
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, floorCtx); err != nil {
		return "", fmt.Errorf("systemloop: render shadow floor prompt template: %w", err)
	}
	return buf.String(), nil
}
```
Copy this shape exactly for the new executor floor type/renderer: a plain struct (no methods) with a doc comment naming which template it renders, TRANSPORT ONLY fields marked exactly like `CandidateUID`/`ReferenceUID` are, and a `Render*Prompt` function that is a 5-line `LoadPromptTemplate` + `tmpl.Execute` wrapper — `common.LoadPromptTemplate("<name>", "system")`'s filename convention is unchanged; only the second loader-key string and the context type differ. New fields the executor floor needs (per D-06/D-07, Claude's Discretion on exact naming): a fixture gate-command result summary (deterministic diff-correctness half), redacted branch-diff excerpts per sibling, and `RunEvidence`/`TerminalReason` summaries per sibling — all still TRANSPORT-free once resolved to plain strings server-side (the pod-side `executor_evidence.py` pre-step substitutes the actual diff/trace content the same way `shadow_evidence.py` substitutes child evidence — see below).

---

### `internal/systemloop/experiment_controller.go` — template-selection branch

**Analog:** the existing `floorCtx != nil` branch in `dispatch` (verified, lines 453-499) and `deriveShadowFloorContext` (verified, lines 651-702):
```go
var floorCtx *ShadowFloorContext
if exp.Spec.ShadowPair != nil {
    fc, notReady, dErr := r.deriveShadowFloorContext(ctx, exp)
    ...
    floorCtx = fc
}
...
var prompt string
var pErr error
if floorCtx != nil {
    prompt, pErr = RenderShadowFloorPrompt(*floorCtx)
} else {
    prompt, pErr = RenderSystemEvaluatorPrompt(SystemEvalContext{...})
}
```
And `deriveShadowFloorContext`'s terminal construction:
```go
return &ShadowFloorContext{
    Rung:            sp.Rung,
    FixturePrompt:   boundShadowText(exp.Spec.Baseline.Summary, maxShadowFixturePromptBytes),
    CandidateBranch: pkggit.TaskBranchName(string(candidateTask.UID)),
    CandidateUID:    string(candidateTask.UID),
    ReferenceBranch: pkggit.TaskBranchName(string(referenceTask.UID)),
    ReferenceUID:    string(referenceTask.UID),
    CandidateImage:  dispatchOverrideImage(candidateTask),
    ReferenceImage:  dispatchOverrideImage(referenceTask),
}, ctrl.Result{}, nil
```
Add a THIRD arm inside the `if floorCtx != nil` block: `if floorCtx.Rung == "task" { prompt, pErr = RenderExecutorShadowFloorPrompt(...) } else { prompt, pErr = RenderShadowFloorPrompt(*floorCtx) }` — mirrors the existing `floorCtx != nil` / `else` two-way branch's exact shape, just one level deeper. `deriveShadowFloorContext` itself resolves the SAME two siblings regardless of rung (`sp.Rung` is already read generically at line 693) — only the context TYPE construction after `siblingTerminal` diverges for the task rung, since it additionally needs the evidence-packet fields Pattern 7 below builds.

---

### `internal/subagent/common/templates/system_shadow_executor.tmpl` (NEW)

**Analog:** `internal/subagent/common/templates/system_shadow.tmpl`, verified in full (81 lines):
```
You are TIDE's shadow-pair FLOOR judge for the {{.Rung}} planner rung — an
independent, read-only judgment of ONE candidate artifact (the LangGraph
sibling) against a FIXED FLOOR, never a contest against the reference
artifact. ...

This evaluation has NO repository worktree and NO gate command — judge
entirely from the declared summaries below. ...

Judge the candidate against these four floor criteria. Each is concrete and
checkable; judge every one of them, not a sample:

  1. Schema validity — ...
  2. Decomposition faithfulness — ...
  3. Dependency coherence — ...
  4. No catastrophic regression — ...

Report a finding for EVERY criterion that fails, however small, tagged
with an explicit severity ... and an explicit confidence ... on each one.
Coverage is your job, not triage ...

Verdict semantics — pick exactly one:
  - APPROVED: the candidate clears all four floor criteria above.
  - REPAIRABLE: ...
  - BLOCKED: ...
A deterministic failure you observe ... always dominates your own
probabilistic judgment ...

Emit your output as a GateDecision with:
  - verdict: one of APPROVED, REPAIRABLE, BLOCKED.
  - summary: a one-line human-readable rollup of the verdict.
  - findings: one entry per deviation observed, each carrying dimension,
    severity, and confidence.
```
Copy this file's EXACT structure for the new executor floor template: the opening "FLOOR judge... never a contest" framing (verbatim reference-not-contest prose, D-14), the "judge entirely from X — do not attempt Y" disclaimer adapted to say the evaluation DOES have worktree/diff access this time (unlike the planner floor), the four-numbered-criteria block replaced with D-05's four locked dimensions (tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery — each rendered concrete/checkable per the D-05 house style), the identical coverage-plus-severity-plus-confidence directive paragraph (copy verbatim — D-08 explicitly requires reusing this exact language), the identical "deterministic failure ... always dominates" sentence (D-06's dominance rule, copy verbatim), and the identical `GateDecision` emission footer. Per RESEARCH.md and the byte-ratchet constraint, this template gets NO byte ratchet (only the five planner/executor templates are ratcheted) — pin it with a render test instead (see `TestRenderShadowFloorPrompt` below).

**Render-test pinning pattern to mirror** (`internal/systemloop/evaluator_prompt_test.go:110-160`, per-field `strings.Contains` assertions, PLUS explicit transport-only-field-must-NOT-render assertions):
```go
func TestRenderShadowFloorPrompt(t *testing.T) {
	t.Run("fully populated renders every field", func(t *testing.T) {
		floorCtx := ShadowFloorContext{ /* ... */ }
		out, err := RenderShadowFloorPrompt(floorCtx)
		// assert each field individually — a single spot-check would not catch a dropped field
		if !strings.Contains(out, floorCtx.Rung) { t.Errorf(...) }
		// transport-only fields (substituted pod-side, never template-rendered) must NOT appear:
		if strings.Contains(out, floorCtx.CandidateUID) {
			t.Errorf("rendered prompt must NOT render CandidateUID %q — transport-only field", floorCtx.CandidateUID)
		}
	})
}
```

---

### `cmd/tide-langgraph-verifier/verifier/agent.py` — `ROLE_REGISTRY["executor"]` + `run_agent` executor branch

**Analog:** the `"planner"` registry entry and `run_agent`'s planner special-case, SAME file (verified, lines 92-107, 140-189):
```python
ROLE_REGISTRY: dict[str, tuple[list, Any]] = {
    "verifier": ([git_read, run_gate_command], ToolStrategy(GateDecision)),
    "planner": (
        [git_read, read_file, write_file, edit_file, run_gate_command],
        ToolStrategy(ChildCRDEmission),
    ),
    "reduce": ([], ToolStrategy(GateDecision)),
}
```
The reserved-executor-entry comment (verified, lines 82-91) is the exact spot this phase resolves: "No task-executor rung entry is added this phase (that role's string value, deliberately not spelled out literally here so a blunt grep for it stays a true negative)... It is MIG-05/Phase 60." Add a fourth key here (per D-13, `response_format` is Claude's Discretion — `None` for prose-only, matching Open Question 2's recommendation that the model's text plays a smaller correctness role since the deterministic commit is the real product of record):
```python
"executor": (
    [git_read, read_file, write_file, edit_file, run_gate_command, run_command],
    None,  # or a new typed completion record — verify against pinned langchain==1.3.14 first
),
```

**`run_agent`'s planner-only system-prompt split** to mirror (verified, lines 159-169):
```python
system_prompt = render_planner_system_prompt(level) if role == "planner" else prompt
compiled = build_agent_for_role(model, role, system_prompt=system_prompt)
```
Widen to `render_planner_system_prompt(level) if role == "planner" else render_executor_system_prompt() if role == "executor" else prompt` — every OTHER role keeps `system_prompt=prompt` byte-unchanged (D-A4; the mixed-fleet guarantee T-57-08-04 names). The `EmissionExhaustedError`/`GraphRecursionError` handling (lines 176-182) stays `role == "planner"`-gated only — an executor's recursion exhaustion is a DIFFERENT failure shape (no child-emission contract to miss), so do not fold it into the same except clause.

---

### `cmd/tide-langgraph-verifier/verifier/tools.py` — new bounded command-execution tool

**Analog:** `run_gate_command`'s subprocess/timeout shape (verified, lines 303-363) for the mechanics, `_resolve_in_worktree`'s confinement (verified, lines 91-113) for any path-shaped argument:
```python
@tool
def run_gate_command(command: str | None = None) -> str:
    """... SECURITY INVARIANT (T-48-05 / ASVS V5): the command actually executed
    is read ONLY from the orchestrator-set TIDE_GATE_COMMAND environment
    variable — never from a model tool-call argument or repo content. ...
    """
    del command  # SECURITY: model-supplied value, always discarded — never executed
    gate_command = os.environ.get(GATE_COMMAND_ENV, "")
    if not gate_command:
        return ("exit_code=1\nstdout:\nstderr:\n"
                f"{GATE_COMMAND_ENV} is unset or empty; refusing to run a gate command")
    worktree_dir = _worktree_dir()
    if not os.path.isdir(worktree_dir):
        return f"exit_code=1\nstdout:\nstderr:\n{_worktree_unavailable_message()}"
    try:
        result = subprocess.run(
            gate_command, shell=True, cwd=worktree_dir,
            capture_output=True, text=True,
            timeout=GATE_COMMAND_TIMEOUT_SECONDS, check=False,
        )
    except subprocess.TimeoutExpired:
        return ("exit_code=124\nstdout:\nstderr:\n"
                f"gate command timed out after {GATE_COMMAND_TIMEOUT_SECONDS}s")
    except OSError as exc:
        return f"exit_code=1\nstdout:\nstderr:\ncould not run gate command in {worktree_dir!r}: {exc}"
    return f"exit_code={result.returncode}\nstdout:\n{result.stdout}\nstderr:\n{result.stderr}"
```
CRITICAL DIVERGENCE (D-10/RESEARCH's Alternatives table): the new tool is the ONE place in the entire image where the MODEL chooses WHAT runs, not just WHEN — `run_gate_command`'s `del command` discard pattern must NOT be copied; the new tool's `command: str` parameter IS the thing that gets executed. Everything else (worktree-`cwd` confinement, `subprocess.run(..., shell=True or False, capture_output=True, text=True, timeout=..., check=False)`, `TimeoutExpired` → `exit_code=124` convention, `OSError` → `exit_code=1` convention, the "not every dispatch provisions a worktree" `os.path.isdir` guard) should be copied verbatim from `run_gate_command`/`git_read`. Use a dedicated timeout constant (mirror `GATE_COMMAND_TIMEOUT_SECONDS`'s naming) rather than reusing the gate-command one, so the two are independently tunable. Security-review disproportionate to code size per RESEARCH's V5 finding — this is the highest-scrutiny new surface in the phase.

---

### `cmd/tide-langgraph-verifier/verifier/envelope.py` — `write_envelope_out` +git/+artifacts

**Analog:** the function's own existing optional-field `omitempty` discipline, SAME file (verified in full, lines 149-236):
```python
def write_envelope_out(
    path: str | os.PathLike[str],
    *,
    exit_code: int,
    result: str,
    reason: str = "",
    terminal_reason: str = "",
    loop_run_id: str = "",
    attempt_id: str = "",
    run_evidence: dict[str, Any] | None = None,
    verdict: dict[str, Any] | None = None,
    child_crds: list[dict[str, Any]] | None = None,
) -> None:
    ...
    out: dict[str, Any] = {
        "apiVersion": API_VERSION, "kind": KIND_OUT, "exitCode": exit_code,
        "result": result, "terminalReason": terminal_reason,
    }
    if exit_code != 0:
        out["reason"] = reason
    if loop_run_id:
        out["loopRunID"] = loop_run_id
    if attempt_id:
        out["attemptID"] = attempt_id
    if run_evidence is not None:
        out["runEvidence"] = run_evidence
    if verdict is not None:
        out["verdict"] = verdict
    if child_crds is not None:
        out["childCRDs"] = child_crds
        out["childCount"] = len(child_crds)
    ...
```
Add `git: dict[str, str] | None = None` and `artifacts: list[str] | None = None` keyword params, joined identically: `if git is not None: out["git"] = git` / `if artifacts is not None: out["artifacts"] = artifacts` — mirrors `verdict`'s exact `is not None` gating (Go's `EnvelopeOut.Git *GitOutput{HeadSHA string}` and `.Artifacts []string`, `pkg/dispatch/envelope.go:400-403,419-424`, both `omitempty`). Also extend the docstring's existing per-param paragraph block with two new paragraphs in the same voice ("`git` mirrors `EnvelopeOut.Git`... joined as `git` only when not None, mirroring Go's pointer+`omitempty` tag").

**`EnvelopeIn` write-capability helper (RESEARCH finding 3):** add an `is_repo_write_capable()` method to the `EnvelopeIn` dataclass (verified, lines 48-81) mirroring `pkg/dispatch.EnvelopeIn.IsRepoWriteCapable()` byte-for-byte (`role == "executor" or bool(rung)`) — replaces the two hand-spelled `env.rung`-truthiness call sites in `__main__.py` (worktree pre-step gate + commit call) with one shared predicate, per the SAME "single definition of write-capability" reasoning the Go doc comment gives.

---

### `cmd/tide-langgraph-verifier/verifier/__main__.py` — worktree gate widen + new executor branch

**Analog 1 — the gate to widen** (verified, line 384):
```python
if role == "planner" and env.rung:
    try:
        commit.ensure_worktree(env.task_uid, env.raw.get("branch", ""), tools._worktree_dir())
    except commit.CommitError as exc:
        return _fail(resolved_in_path, stub_path, f"worktree-setup-failed: {exc}")
```
Widen the condition to `env.is_repo_write_capable()` (per the new helper above) — an ORDINARY executor dispatch (`role == "executor"`, `rung == ""`) is UNCONDITIONALLY write-capable (unlike planner, which needs the `and env.rung` gate), so `role == "planner" and env.rung` alone would miss it.

**Analog 2 — the branch to mirror** (`_handle_planner_result`, verified in full, lines 165-228):
```python
def _handle_planner_result(
    in_path: str, stub_path: str, env: EnvelopeIn, result_text: str
) -> int:
    ...
    if env.rung:
        try:
            _, is_empty = commit.commit_worktree(tools._worktree_dir(), env.task_uid)
        except commit.CommitError as exc:
            return _fail(in_path, stub_path, f"commit-failed: {exc}")
        if is_empty:
            print("planner worktree diff is empty; continuing without a commit "
                  "(the only output was the children directory)", file=sys.stderr)
    envelope.write_children_dir(_children_dir_for(in_path), children=children)
    envelope.write_envelope_out(
        _out_path_for(in_path), exit_code=0, result=_one_line(result_text),
        terminal_reason="completed", child_crds=children,
    )
    envelope.write_termination_stub(
        stub_path, exit_code=0, terminal_reason="completed",
        child_count=envelope.expanded_child_count(children),
    )
    return 0
```
The new `_handle_executor_result` (name discretionary) mirrors this shape but: (1) commit is ALWAYS attempted (unconditional, not `if env.rung:` — an executor's commit is never optional), (2) an empty diff is a FAILURE not a soft-continue (D-12/RESEARCH finding 4: `TerminalReason="blocked"`, mirroring `cmd/claude-subagent/main.go:177-181`'s `ExitCode=1, Result="empty-diff"` exactly), (3) enforce D-11's DeclaredOutputPaths ⊆ commit-diff-paths check BEFORE calling `commit.commit_worktree` — a NEW fail-closed gate `commit.py` today has no equivalent of (V4/ASVS finding), (4) on success, call the widened `write_envelope_out(..., git={"headSHA": head_sha}, artifacts=[...])` instead of `child_crds=...`. Dispatch this branch from `main()`'s existing `if role == "planner":` fork (verified, line 445) — add a parallel `elif role == "executor":` arm alongside it, leaving the generic verifier/system fall-through path (lines 464-526) byte-unchanged for every other role (T-57-08-04's mixed-fleet guarantee).

---

### `cmd/tide-langgraph-verifier/verifier/executor_prompt.py` (NEW)

**Analog:** `planner_prompt.py`, verified in full (131 lines) — same file shape: a module-level doc comment explaining WHY this is a compiled-in Python string and not a render of the Go `.tmpl` (the `task_executor.tmpl` vs `render_executor_system_prompt` divide mirrors the existing `plan_planner.tmpl` vs `render_planner_system_prompt` precedent exactly), a small lookup table if the contract varies by dimension, and a single `render_*_system_prompt() -> str` function returning a fully-formed prompt string:
```python
def render_planner_system_prompt(level: str = DEFAULT_LEVEL) -> str:
    """... kept in sync with verifier.models.TaskSpec.model_fields by
    tests/test_planner_prompt.py's drift guard ...
    """
    child_kind, parent_ref_field = _LEVEL_CONTRACT.get(level, _LEVEL_CONTRACT[DEFAULT_LEVEL])
    ...
    return (
        "You are TIDE's write-capable "
        f"{parent_noun} planner, running as a LangGraph agent. Your job is "
        ...
    )
```
Unlike `planner_prompt.py`, the executor prompt has no per-level branching (there is exactly one contract — worktree-confined, DeclaredOutputPaths write-scoping, commit-is-deterministic-not-your-job) — so `render_executor_system_prompt()` needs no `level` parameter. Its content should be a hand-translated prose equivalent of `task_executor.tmpl`'s directives (verified in full, 35 lines):
```
Your job:
  - Read your task instructions from in.json (filesystem path below).
  - Operate inside your per-Task worktree (path below). Stay inside
    DeclaredOutputPaths — writes outside that set are rejected by the
    in-pod harness.
  - Run tests / lints / build steps; let the harness enforce wall-clock and
    iteration caps.
  - Commit your work in the per-Task worktree; do not push. Subagent pods
    have no git credentials.
```
Drop the `EnvelopeOut` emission-format bullets from that template (D-13: the LangGraph image's commit/git.headSHA/artifacts stamping is a deterministic POST-loop step per `__main__.py`'s new executor branch, never something the model narrates or emits itself) — the prose prompt should tell the model to write/edit/test/commit-mentally (the actual commit is out of its hands), not describe an envelope schema it never touches directly.

**Drift-guard test to mirror:** `tests/test_planner_prompt.py`'s own pattern (RESEARCH cites its drift-guard framing; this session did not open the file — grep it for the exact assertion shape before authoring `test_executor_prompt.py`).

---

### `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` (NEW) — see also "No Analog Found" below

**Analog (structural discipline only, NOT the data source):** `shadow_evidence.py`, verified in full (142 lines):
```python
"""Deterministic, non-agentic pod-side shadow-pair evidence pre-step.

Quick task 260729-lge2: this module is NOT a LangChain tool (no `tool`
decorator from langchain_core.tools) and MUST NEVER become one — mirrors
commit.py's discipline exactly. The model never triggers this step and
never influences its output; __main__.main() calls
`substitute_shadow_evidence` deterministically, once, immediately after
prompt resolution and BEFORE the agent loop starts.
...
"""
ENV_CANDIDATE_UID = "TIDE_SHADOW_CANDIDATE_UID"
ENV_REFERENCE_UID = "TIDE_SHADOW_REFERENCE_UID"
CANDIDATE_TOKEN = "__CANDIDATE_CHILD_EVIDENCE__"
REFERENCE_TOKEN = "__REFERENCE_CHILD_EVIDENCE__"
MAX_EVIDENCE_BLOCK_BYTES = 2048

def substitute_shadow_evidence(prompt: str, workspace_root: str) -> str:
    candidate_uid = os.environ.get(ENV_CANDIDATE_UID, "")
    reference_uid = os.environ.get(ENV_REFERENCE_UID, "")
    if not candidate_uid and not reference_uid:
        return prompt  # true no-op for every non-shadow dispatch
    out = prompt
    if candidate_uid:
        out = out.replace(CANDIDATE_TOKEN, _read_child_evidence(workspace_root, candidate_uid))
    ...
    return out

def _read_child_evidence(workspace_root: str, sibling_uid: str) -> str:
    """... Never raises: a sibling that crashed before writing out.json ...
    must still produce a judgeable prompt ..."""
    out_path = os.path.join(workspace_root, "envelopes", sibling_uid, "out.json")
    try:
        ...
    except (FileNotFoundError, OSError, json.JSONDecodeError, KeyError, TypeError) as exc:
        block = f"Child count: unavailable — envelope unreadable: {exc}"
    return _bound_text(block, MAX_EVIDENCE_BLOCK_BYTES)
```
Copy this module's non-agentic discipline (module-level doc comment stating it is NOT a `@tool`, env-var-gated no-op for every non-matching dispatch, never-raises `except`-and-degrade-to-a-visible-placeholder error handling, `_bound_text`-style truncation via `redact.py`'s `truncate_head_tail`/`redact_truncate`) EXACTLY. Do NOT copy the data source: `shadow_evidence.py` reads each sibling's `out.json` (a small JSON file); the executor evidence packet needs `git diff`/`git log` subprocess calls against `/workspace/worktrees/<sibling-uid>/` (a full git working tree the evaluator's existing `tools.py` functions cannot address — they are hard-scoped to `_worktree_dir()` = the EVALUATOR's OWN uid). See "No Analog Found" below — this is new subprocess-against-a-sibling's-directory work with `redact.py`'s `redact_truncate`/`truncate_head_tail` (verified present, full file read — lines 61-105) as the size/redaction primitive to reuse, not a data-read pattern to copy from `shadow_evidence.py`.

**Test analog:** `tests/test_shadow_evidence.py` for the pytest structure (env-var-gate no-op case, malformed-source degrade case, truncation-boundary case) — reuse its test-shape, not its fixtures (which are `out.json`-shaped, not worktree-shaped).

---

### `cmd/tide-langgraph-verifier/Dockerfile` — COPY + import-guard entries (Pitfall 4)

**Analog:** the existing per-file COPY block and import guard, verified:
```dockerfile
COPY cmd/tide-langgraph-verifier/verifier/__init__.py \
     cmd/tide-langgraph-verifier/verifier/__main__.py \
     cmd/tide-langgraph-verifier/verifier/envelope.py \
     cmd/tide-langgraph-verifier/verifier/tools.py \
     cmd/tide-langgraph-verifier/verifier/agent.py \
     cmd/tide-langgraph-verifier/verifier/planner_prompt.py \
     cmd/tide-langgraph-verifier/verifier/verdict.py \
     cmd/tide-langgraph-verifier/verifier/redact.py \
     cmd/tide-langgraph-verifier/verifier/tracing.py \
     cmd/tide-langgraph-verifier/verifier/childcrd.py \
     cmd/tide-langgraph-verifier/verifier/commit.py \
     cmd/tide-langgraph-verifier/verifier/shadow_evidence.py \
     cmd/tide-langgraph-verifier/verifier/filter_evidence.py \
     /app/verifier/
...
RUN cd / && python -c "import verifier, verifier.__main__, verifier.tracing, verifier.redact, verifier.childcrd, verifier.commit, verifier.models, verifier.planner_prompt, verifier.shadow_evidence, verifier.filter_evidence"
```
Add `cmd/tide-langgraph-verifier/verifier/executor_prompt.py` and `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` to the COPY list (per-file, matching `planner_prompt.py`'s/`shadow_evidence.py`'s own per-file convention — NOT the directory-COPY exception reserved for `verifier/models/`), AND add `verifier.executor_prompt, verifier.executor_evidence` to the `python -c "import ..."` guard string, IN THE SAME COMMIT that introduces either file. This exact class of omission already shipped a broken image twice (57-20 forgot `planner_prompt.py`); `pytest`/`make test-langgraph-verifier` will NOT catch a missing COPY line — only a real `docker build` will. `tools.py` (already COPY'd) needs no new COPY entry for the new command tool (it's an addition inside the existing file), but any genuinely new module file does.

---

### `test/integration/kind/testdata/shadow-pair-task-rung/` (NEW fixture) + Layer B spec

**Analog:** `test/integration/kind/testdata/shadow-pair-plan-rung/` — verified file set (7 files: `project.yaml`, `per-namespace-resources.yaml`, `README.md`, `system-candidate.yaml`, `system-experiment.yaml`, `tidepool-task.yaml`, `fixture-prompt.md`). Copy this exact file set 1:1 for the new fixture directory. The one structurally different file is `tidepool-task.yaml`: RESEARCH.md verified this must carry a REAL executor prompt (unlike the planner-rung fixtures' decomposition-only `base` Task), per D-18:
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
`fixture-prompt.md` must describe D-18's real small coding task with a gate command (tests) — Phase 51's red/green task fixtures (`test/integration/kind/testdata/`) are the raw material RESEARCH cites; grep that directory for the closest existing red/green pair before authoring from scratch. The Layer B Go spec (new file, e.g. `shadow_task_rung_test.go`) should mirror whatever plain-`go test` spec drives `shadow-pair-plan-rung` today — grep `test/integration/kind/*_test.go` for its name before authoring (not opened this session; RESEARCH.md's Wave-0-gaps table names the fixture directory but not the exact spec filename).

## Shared Patterns

### Fail-closed role/rung resolution (applies to every touchpoint in this phase)
**Source:** `agent.py` `ROLE_REGISTRY` (lines 92-107) + `resolveRungWinnerParent`'s `default` case (`tidepool.go:749-751`) + `dispatchLevelForTask` (`dispatch_helpers.go:1121-1126`).
**Apply to:** every new registry/switch entry this phase adds (`ROLE_REGISTRY["executor"]`, the CRD CEL enum widen, the future floor-template selection branch). An unrecognized value must fail CLOSED (no default, no union, no silent success) — the exact discipline `UnknownRoleError`/`carryFailedEmpty`/`_fail` already enforce. Do not add a permissive fallback anywhere in this chain.

### Non-agentic deterministic post-/pre-step (never a `@tool`)
**Source:** `commit.py` (module doc comment, lines 1-14) + `shadow_evidence.py` (module doc comment, lines 1-23).
**Apply to:** `executor_evidence.py` (NEW) and the executor branch's commit call in `__main__.py`. Both existing modules state explicitly: "this module is NOT a LangChain tool... and MUST NEVER become one" — the model never triggers these steps and never influences their output; the entrypoint calls them deterministically at a fixed point in the control flow (before the agent loop / after the agent loop). Preserve this invariant for every new deterministic step this phase adds (D-12 locks it for commit specifically; extend the same discipline to the evidence pre-step).

### Worktree/path confinement (`os.path.realpath` double-check)
**Source:** `tools.py`'s `_resolve_in_worktree` (lines 91-113).
**Apply to:** any new tool or evidence-reader that accepts a path-shaped argument or resolves a sibling's worktree path — both the worktree root and the joined candidate must be passed through `os.path.realpath` before comparison (defeats both `..`-traversal AND symlink-escape in one check). The new bounded command tool and `executor_evidence.py`'s sibling-worktree resolution should both reuse this exact double-realpath pattern rather than writing a new confinement check from scratch (RESEARCH's Don't Hand-Roll table + ASVS V4 finding).

### Subprocess timeout + fail-recoverable-not-crash discipline
**Source:** `tools.py`'s `git_read`/`run_gate_command` (lines 228-363), `commit.py`'s `_run` (lines 56-77).
**Apply to:** the new bounded command tool, `executor_evidence.py`'s gate-command-against-sibling-worktree subprocess call. Pattern: `subprocess.run(..., capture_output=True, text=True, timeout=<CONST>, check=False)` wrapped in `try/except subprocess.TimeoutExpired` (→ a structured "timed out" string result, NEVER an uncaught exception — `TimeoutExpired` is a `SubprocessError`, not `OSError`, and would crash the whole agent loop if uncaught) and `except OSError` (→ a structured "could not run" string). Also reuse the "not every dispatch provisions a worktree" `os.path.isdir(worktree_dir)` pre-check both existing tools share — found live as a real crash class during the Phase 55 SC1 proof.

### Redaction-then-truncation ordering (D-09, locked)
**Source:** `redact.py` (full file, verified) — `redact_truncate(s)` = `truncate_head_tail(string(s), MAX_MESSAGE_CONTENT_BYTES)`, STRING (redact) always before TRUNCATE.
**Apply to:** any new evidence text this phase bounds before interpolating into the executor floor prompt (branch diffs, tool-loop trace excerpts). Never reverse the order — truncating first can split a secret across the cut so the pattern no longer matches, leaving a partial credential visible.

### RED-first regression tests for pre-existing seam-hazard bugs
**Source:** CLAUDE.md's "Defect fixes land RED-first" convention + `TestBuildEnvelopeIn_RungSibling`'s existing two-subtest shape (`task_controller_extracted_test.go:711-784`).
**Apply to:** Pattern 1 (`buildEnvelopeIn`) and Pattern 2 (`ensureRungWinnerCarried`) fixes — both are pre-existing bugs this research discovered by reading current code, not yet exercised by any test. Each needs a test proving the CURRENT (pre-fix) behavior is wrong, landing in the same commit sequence as (test RED) → (fix) → (test GREEN), mirroring the 57-15 cascade's own root-cause-test-first lesson.

### Dockerfile COPY + import-guard co-commit discipline
**Source:** Dockerfile lines 45-58 (COPY) + line 93 (import guard) + their own comment history (lines 84-92, citing the 57-20 incident).
**Apply to:** `executor_prompt.py` and `executor_evidence.py` — every new `.py` module under `verifier/` needs BOTH a COPY line and an import-guard entry in the SAME commit that introduces the file, verified with a real `docker build` (not just `pytest`) before declaring the Python-side work complete.

## No Analog Found

Files/capabilities where this session's search found only a partial or structural analog — the planner should budget these as genuinely new work, not "wire an existing pattern":

| File | Role | Data Flow | Reason |
|---|---|---|---|
| `cmd/tide-langgraph-verifier/verifier/tools.py` (new bounded command tool) | utility (LangChain tool) | event-driven | `run_gate_command` is the closest SHAPE analog (subprocess/timeout/confinement mechanics), but it is structurally the WRONG security model to copy from directly: it discards its model-supplied argument entirely (`del command`), while the new tool must be the one place in the image where the model's argument IS what executes. No existing tool in this codebase lets the model choose WHAT runs — this is a genuinely new trust boundary, not a copy-and-rename. Budget explicit security review time per RESEARCH's ASVS V5 finding. |
| `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` (pod-side worktree-diff pre-step) | service (evidence builder) | file-I/O | `shadow_evidence.py` is the closest STRUCTURAL analog (non-agentic pre-step discipline, env-var gating, never-raises error handling) but reads a fundamentally different source: `out.json` (a small JSON file at a well-known path) vs. a sibling's live git worktree (requiring new `git diff`/`git log` subprocess calls against a path the evaluator's existing tools cannot address — `tools.py`'s functions are hard-scoped to the EVALUATOR's own `_worktree_dir()`, not a sibling's). There is no existing "read a sibling's worktree pod-side" precedent anywhere in the codebase (RESEARCH's own explicit warning: "Do not let (2)'s novelty... get treated as solved by analogy to `shadow_evidence.py`"). |
| Tool-loop-trace evidence source for the LangGraph candidate sibling | (design question, not a file) | — | The CLI reference sibling writes `events.jsonl` (readable pod-side); the LangGraph candidate has NO equivalent file — its only instrumentation is live OTel span export (Phase 54 OBS-05), not a local artifact. RESEARCH's Open Question 1 flags this explicitly and recommends accepting ASYMMETRIC evidence depth between siblings (D-14's absolute-floor framing tolerates this, since it is never a head-to-head contest) rather than building a new "LangGraph writes its own trace file" mechanism — but this is Claude's Discretion per CONTEXT.md and must be decided deliberately in the plan, not defaulted. |

## Metadata

**Analog search scope:** `internal/controller/`, `internal/systemloop/`, `internal/subagent/common/templates/`, `api/v1alpha3/`, `cmd/tide-langgraph-verifier/verifier/` (+`tests/`), `cmd/tide-langgraph-verifier/Dockerfile`, `test/integration/kind/testdata/shadow-pair-plan-rung/`. All scope inherited from RESEARCH.md's own exhaustive "Code touchpoints" canonical-refs list (CONTEXT.md) — this session independently re-read every cited file to extract copy-from excerpts rather than re-deriving the touchpoint list from scratch.

**Files scanned this session (fresh reads, not reused from RESEARCH.md verbatim):** `agent.py`, `planner_prompt.py`, `shadow_evidence.py`, `tools.py`, `evaluator_prompt.go`, `system_shadow.tmpl`, `task_executor.tmpl`, `redact.py`, `commit.py`, `envelope.py` (lines 1-248), `__main__.py` (lines 160-539), `task_controller.go` (lines 2630-2729), `tidepool.go` (lines 590-759), `git_writer.go` (lines 1-130), `task_types.go` (lines 195-450), `dispatch_helpers.go` (lines 1108-1178), `experiment_controller.go` (lines 437-511, 651-702), `task_controller_extracted_test.go` (lines 700-785), `test_agent.py` (grep + lines 156-241), `Dockerfile` (lines 40-99).

**Pattern extraction date:** 2026-08-03
