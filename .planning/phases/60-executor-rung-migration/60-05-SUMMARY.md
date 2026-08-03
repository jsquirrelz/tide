---
phase: 60-executor-rung-migration
plan: 05
subsystem: eval
tags: [systemloop, langgraph, evidence, pod-side-substitution, tdd, security]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    plan: "01"
    provides: "Rung=task legal on TidepoolSpec/TaskSpec/ShadowPairRef; buildEnvelopeIn stamps Role=executor/Level=task/Rung=task on the wire; ensureRungWinnerCarried carries a task-rung winner via branch"
  - phase: 60-executor-rung-migration
    plan: "03"
    provides: "ExecutorShadowFloorContext + RenderExecutorShadowFloorPrompt + system_shadow_executor.tmpl (the four D-05 dimensions, evidence fields as real Go template fields)"
  - phase: 60-executor-rung-migration
    plan: "04"
    provides: "the LangGraph executor's real in-pod commit (git.headSHA/artifacts/runEvidence stamped to out.json); the fail-closed ROLE_REGISTRY[\"executor\"] entry"
provides:
  - "experiment_controller.go dispatch selects RenderExecutorShadowFloorPrompt for a Rung=task shadow pair (planner rungs unchanged), threading the fixture gate command + both sibling UIDs to the evaluator pod via env vars only"
  - "cmd/tide-langgraph-verifier/verifier/executor_evidence.py — the pod-side deterministic pre-step reading each sibling's REAL worktree diff, running the fixture gate command against each sibling worktree, and reconstructing a per-runtime tool-loop trace"
  - "SC1 (agent-loop eval dimensions exist + are evidence-fed BEFORE any billable rung lap) is now satisfied end to end: template (60-03) + real evidence packet (this plan)"
affects: ["60-06", "60-07"]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Controller-side rung-value branch inside an existing floorCtx != nil arm, converting the SAME resolved ShadowFloorContext into the richer ExecutorShadowFloorContext via a small pure conversion function (newExecutorShadowFloorContext) rather than changing deriveShadowFloorContext's core sibling-resolution logic — keeps the malformed-pair/not-ready gating shared across all five rungs"
    - "Reused the existing BuildOptions.GateCommand -> TIDE_GATE_COMMAND plumbing (Plan 06's verifier wiring) to thread the fixture's gate command to the evaluator pod, rather than adding a new podjob.BuildOptions field — zero jobspec.go diff"
    - "Pod-side evidence pre-step gates on BOTH env-var presence AND token-presence in the prompt before running any subprocess — a planner-rung shadow-pair dispatch shares the SAME TIDE_SHADOW_CANDIDATE_UID/TIDE_SHADOW_REFERENCE_UID env vars but never pays executor_evidence.py's git/gate-command subprocess cost, since its prompt never carries the 8 executor-floor tokens"
    - "Redact-then-truncate at ONE chokepoint (redact.redact_truncate, D-09) applied uniformly to all 8 evidence values immediately before substitution"
    - "Deliberate per-runtime asymmetric tool-loop-trace evidence (RESEARCH.md Open Question 1, option (b), RESOLVED): CLI reference from events.jsonl, LangGraph candidate from RunEvidence.Commands with a visible fallback to the result narration when Commands is empty"

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/executor_evidence.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py
  modified:
    - internal/systemloop/experiment_controller.go
    - internal/systemloop/experiment_controller_test.go
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/Dockerfile

key-decisions:
  - "deriveShadowFloorContext keeps its exact pre-existing signature/behavior for sibling resolution; only gained a SECOND return value (the resolved gate command, read from the candidate sibling's VerificationSpec, falling back to the reference's) — consumed only by the task rung, harmlessly ignored by the four planner rungs"
  - "The fixture gate command is threaded via the EXISTING podjob.BuildOptions.GateCommand -> TIDE_GATE_COMMAND env var (Plan 06's verifier wiring), not a new field — this plan's files_modified list never named jobspec.go, and the existing field was unused by the shadow-pair dispatch path"
  - "executor_evidence.py's own token-presence check (in addition to env-var presence) is the mechanism that keeps a planner-rung floor evaluation from paying this module's subprocess cost — not a rung/role check, since the module has no direct visibility into the dispatch's rung, only the rendered prompt text and the shared transport env vars"
  - "Tool-loop trace source is deliberately asymmetric per runtime (RESEARCH.md Open Question 1, option (b), pre-resolved): CLI reference reconstructs a step list from events.jsonl; LangGraph candidate reads RunEvidence.Commands, falling back to a visible '(no per-command trace recorded ...)' + the result narration when Commands is empty (plan 60-04's executor does not yet populate Commands — only changedFiles)"
  - "Corrected the plan's acceptance-criteria grep target from the (nonexistent) internal/controller/experiment_controller.go to the actual internal/systemloop/experiment_controller.go — the plan's own frontmatter files_modified and key_links.from both already name the correct systemloop path; only one grep line in acceptance_criteria carried the typo"

requirements-completed: [MIG-05]

# Metrics
duration: ~50min
completed: 2026-08-03
---

# Phase 60 Plan 05: Real Executor Evidence Packet (D-07) Summary

**The controller now selects the executor floor template for a task-rung shadow pair and threads the fixture gate command + sibling UIDs to the evaluator pod via env vars only; a new pod-side deterministic pre-step (`executor_evidence.py`) reads each sibling's REAL git-worktree diff, runs the fixture's gate command against each sibling's own committed worktree for the D-06 diff-correctness mechanical half, and reconstructs a per-runtime (events.jsonl vs RunEvidence.Commands) tool-loop trace — all bounded and redacted before substitution.**

## Performance

- **Duration:** ~50 min
- **Completed:** 2026-08-03T09:22:00Z
- **Tasks:** 2 completed (Task 2 ran full RED -> GREEN TDD)
- **Files modified:** 6 (2 created, 4 modified)

## Accomplishments

- `experiment_controller.go`'s `dispatch` gained a third arm inside its existing `floorCtx != nil` block: `floorCtx.Rung == "task"` renders `RenderExecutorShadowFloorPrompt` (via a new `newExecutorShadowFloorContext` converter) instead of `RenderShadowFloorPrompt`; the four planner rungs are unaffected (proven by a dedicated regression test, not just unchanged behavior).
- `deriveShadowFloorContext` now ALSO resolves the fixture's gate command from the sibling Tasks' own `VerificationSpec.GateCommand` (candidate authoritative, reference as fallback) — a harmless second return value for the four planner rungs, consumed only by the task rung.
- The fixture gate command and both sibling UIDs are threaded to the evaluator pod via env vars ONLY (`TIDE_GATE_COMMAND` reusing the existing `BuildOptions.GateCommand` plumbing; `TIDE_SHADOW_CANDIDATE_UID`/`TIDE_SHADOW_REFERENCE_UID` unchanged) — never template-rendered, confirmed by a live envtest assertion against the rendered prompt.
- New `cmd/tide-langgraph-verifier/verifier/executor_evidence.py`: a non-agentic, env-var-and-token-gated pod-side pre-step that, for each sibling, (1) reads the REAL committed diff (`git show HEAD` against `/workspace/worktrees/<sibling-uid>/`, realpath-confined), (2) runs the fixture's gate command against that SAME worktree and substitutes a fail-closed PASS/FAIL/timeout/unavailable result (D-06's diff-correctness mechanical half — never a silent PASS), (3) reads a bounded `terminalReason`/`git.headSHA`/`changedFileTotal` summary off `out.json`, and (4) reconstructs a per-runtime tool-loop trace (CLI reference from `events.jsonl`; LangGraph candidate from `RunEvidence.Commands`, with a visible fallback). Every value is redact-then-truncated (`redact.redact_truncate`, D-09) at one chokepoint before substitution.
- Wired into `__main__.py` at the same deterministic point `shadow_evidence`/`filter_evidence` already run, before the agent loop starts. `Dockerfile` gained the COPY line and import-guard entry in the SAME commit, and a real `docker build` was run locally to confirm the image still builds (the 57-20-class "forgotten COPY" failure mode).

## Task Commits

Each task was committed atomically (Task 2 followed RED-first TDD):

1. **Task 1: Controller — select the executor floor template + thread evidence transport** - `04245fd6` (feat)
2. **Task 2 RED: add failing test for executor-rung evidence pre-step** - `452dfd87` (test)
2. **Task 2 GREEN: pod-side executor-rung evidence pre-step** - `a0ba4bf0` (feat)

_Task 2's RED was verified by temporarily removing `executor_evidence.py` and confirming `pytest` fails to collect `test_executor_evidence.py` with `ImportError: cannot import name 'executor_evidence'` before the module was restored and committed alongside the implementation._

## Files Created/Modified

- `internal/systemloop/experiment_controller.go` - third dispatch arm (`floorCtx.Rung == "task"`), `deriveShadowFloorContext`'s new gate-command return value, `newExecutorShadowFloorContext` converter, 8 pod-side-substitution token constants, `BuildOptions.GateCommand` threading gated on the task rung
- `internal/systemloop/experiment_controller_test.go` - two new envtest specs: task-rung template selection + env-var/token-non-render assertions, and a planner-rung no-regression assertion (including a `TIDE_GATE_COMMAND`-absence check)
- `cmd/tide-langgraph-verifier/verifier/executor_evidence.py` - the new pod-side evidence pre-step (new)
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py` - 16 tests covering env-var/token-gate no-op, real-worktree PASS, gate-command FAIL/timeout/missing, missing-worktree degrade, realpath confinement, oversized-diff truncation, secret redaction, run-evidence read, and both tool-loop-trace sources (new)
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - `executor_evidence` import + `substitute_executor_evidence` call site, alongside `shadow_evidence`/`filter_evidence`
- `cmd/tide-langgraph-verifier/Dockerfile` - COPY line + import-guard entry for `executor_evidence.py`

## Decisions Made

- Kept `deriveShadowFloorContext`'s sibling-resolution logic (list/sort/malformed-check/terminal-check) completely shared across all five rungs; only its return shape grew by one value (the gate command) and the caller's post-resolution branch (`floorCtx.Rung == "task"`) decides which renderer/context-type to build. This mirrors PATTERNS.md's own framing ("mirrors the existing floorCtx != nil / else two-way branch's exact shape, just one level deeper") more literally than re-deriving siblings twice per rung would.
- Reused `podjob.BuildOptions.GateCommand` (already stamps `TIDE_GATE_COMMAND`, Plan 06's verifier wiring) instead of adding a new `BuildOptions` field for the fixture gate command — the shadow-pair dispatch path never previously set this field, and the plan's own `files_modified` list never named `jobspec.go`. The model's pre-existing `run_gate_command` tool (granted to every `role="verifier"` dispatch, including the floor evaluator) can technically also read this env var, but the system-level evaluator pod has no worktree of its own (`ReadOnly` + no `WorktreeCheckoutImage`), so the tool would degrade to its own pre-existing "worktree unavailable" message — a harmless pre-existing degrade path, not a new hazard, and `system_shadow_executor.tmpl` already tells the model not to attempt its own tool calls for this dispatch.
- `executor_evidence.py`'s gating combines env-var presence (this is a shadow-pair dispatch) with token presence in the prompt (this is SPECIFICALLY a task-rung/executor-floor prompt) — the module cannot see the dispatch's `Rung` directly (only the rendered prompt text and the transport env vars, which are shared with planner-rung dispatches), so token presence is the correct, cheap signal to skip all subprocess work for a planner-rung floor evaluation.
- Applied `redact.redact_truncate` uniformly to all 8 evidence values at the single top-level substitution point in `substitute_executor_evidence`, rather than scattering redaction calls across each private read/run helper — matches the codebase's stated "redact-then-truncate at a single chokepoint" convention (PROJECT.md Key Decisions) and satisfies the acceptance criterion literally (the module calls `redact.py`'s own `redact_truncate`, not a bare truncate).
- Documented the D-14/Open Question 1 tool-loop-trace decision (option (b), asymmetric per-runtime depth) directly in `executor_evidence.py`'s module docstring, cross-referencing RESEARCH.md's own pre-recorded resolution.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Corrected a stale/inaccurate acceptance-criteria grep target**
- **Found during:** Task 1 verification
- **Issue:** The plan's Task 1 `<acceptance_criteria>` cited `grep -n 'Rung == "task"' internal/controller/experiment_controller.go` — that file does not exist (`internal/controller/` has no `experiment_controller.go`; the System-loop's experiment controller lives at `internal/systemloop/experiment_controller.go`, which is what the SAME plan's own frontmatter `files_modified` and `key_links.from` correctly name).
- **Fix:** Verified the grep against the correct path (`internal/systemloop/experiment_controller.go`), confirmed it shows the template-selection arm (`Rung == "task"` at two call sites plus one doc-comment reference).
- **Files modified:** none (verification-only; no code change needed)
- **Verification:** `ls internal/controller/experiment_controller.go` (No such file) vs `ls internal/systemloop/experiment_controller.go` (exists); `grep -n 'Rung == "task"' internal/systemloop/experiment_controller.go` returns 3 lines.
- **Committed in:** N/A (documentation-only observation, not a code fix)

---

**Total deviations:** 1 auto-fixed (1 doc-accuracy note, no code change)
**Impact on plan:** None on delivered behavior — this was a typo in the plan's own acceptance-criteria text, not a defect in the implementation.

## Issues Encountered

- No `.venv` existed for `cmd/tide-langgraph-verifier` at session start; created it via `uv venv --python 3.13 .venv --allow-existing` + `uv pip install --python .venv/bin/python --require-hashes -r requirements.txt -r requirements-dev.txt` (mirrors `make test-langgraph-verifier`'s own idempotent setup step) before running any Python tests.
- No pre-existing new lint findings: `./bin/golangci-lint run ./internal/systemloop/...` returns `0 issues`; the full-repo `./bin/golangci-lint run ./...` returns exactly the ONE pre-existing `goconst` finding on `internal/controller/span_emission.go:208` already documented in `deferred-items.md` by plan 60-01 (confirmed unrelated to this plan's diff — that file is untouched by any commit in this plan).
- `black --check` flags formatting differences in `executor_evidence.py`/`test_executor_evidence.py`, but the SAME check also flags every pre-existing committed sibling module (`shadow_evidence.py`, `filter_evidence.py`, `__main__.py`) — confirmed black is not an enforced gate in this repo (no CI workflow step runs it); left unformatted to match the surrounding code's existing (non-black-strict) style, per CLAUDE.md's "match the surrounding code" convention.

## User Setup Required

None — no external service configuration required.

## Next Phase Readiness

- SC1's evidence-plumbing half now exists and is unit/render/envtest-tested end to end: a task-rung shadow-pair experiment renders the executor floor template with a real, bounded, redacted evidence packet built pod-side, satisfying the phase's own ordering constraint (dimensions + evidence must exist BEFORE any billable rung lap).
- A real `docker build` of `cmd/tide-langgraph-verifier` succeeds with the new module shipped and import-guarded.
- Not built in this plan (explicitly out of scope per its own objective): the actual billable shadow-pair lap / SYS-01 promotion flow (D-17's proof shape — cheap-tier mechanics lap, then one billable lap, then `tide approve --system`), the `test/integration/kind/testdata/shadow-pair-task-rung/` fixture, and the Layer B kind spec — these are later plans in this phase's wave structure (per the phase's own dependency graph, plans 60-06/60-07).
- No blockers introduced by this plan's own changes.

## Self-Check: PASSED

- FOUND: `internal/systemloop/experiment_controller.go`
- FOUND: `internal/systemloop/experiment_controller_test.go`
- FOUND: `cmd/tide-langgraph-verifier/verifier/executor_evidence.py`
- FOUND: `cmd/tide-langgraph-verifier/verifier/tests/test_executor_evidence.py`
- FOUND: `cmd/tide-langgraph-verifier/verifier/__main__.py`
- FOUND: `cmd/tide-langgraph-verifier/Dockerfile`
- FOUND commits: `04245fd6`, `452dfd87`, `a0ba4bf0`
- `go test ./internal/systemloop/... -count=1`: 40/40 specs pass
- `.venv/bin/python -m pytest verifier/tests/ -x -q` (cmd/tide-langgraph-verifier): 250/250 pass
- Real `docker build -f cmd/tide-langgraph-verifier/Dockerfile .`: succeeds (import guard included)
- `./bin/golangci-lint run ./internal/systemloop/...`: 0 issues

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*
