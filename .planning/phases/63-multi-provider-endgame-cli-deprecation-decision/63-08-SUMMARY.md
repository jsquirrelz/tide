---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 08
subsystem: infra
tags: [langgraph, python, pydantic, tidepool, reduce, envelope, structured-output]

# Dependency graph
requires:
  - phase: 63-multi-provider-endgame-cli-deprecation-decision
    provides: "63-03 EnvelopeIn.reduce wire field on the Go↔Python envelope contract; 63-06 the LangGraph image's init_chat_model/provider-vendor construction site"
provides:
  - "A reduce-role dispatch to the LangGraph image renders a real sibling-table judge prompt (verifier/reduce_prompt.py, the Python successor to task_reduce.tmpl)"
  - "A zero-tool agent.ReduceDecision structured-output model + agent.validate_reduce_winner fail-closed exact-match helper"
  - "A dedicated role==\"reduce\" branch in verifier/__main__.py emitting the validated winner on both out.json (reduce.winner) and the termination stub (reduceWinner) — the channels task_controller.go's handleTidepoolJudgeCompletion already reads"
  - "Closure of the latent fall-through defect where an unhandled reduce envelope built a VERIFIER agent with git_read/run_gate_command tools"
affects: [63-multi-provider-endgame-cli-deprecation-decision, phase-63-cli-removal, phase-63-chart-default-flip]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Compiled-in Python system prompts (reduce_prompt.py) mirror the planner_prompt.py/executor_prompt.py divide — never a render of the CLI's Go template"
    - "run_agent threads a caller-rendered system_prompt through an optional keyword-only param when the caller (not run_agent itself) holds the data needed to render it"
    - "write_envelope_out/write_termination_stub omit-when-empty optional fields (reduce_winner) mirror Go's pointer+omitempty tags exactly — never a null/empty placeholder"

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/reduce_prompt.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_reduce_prompt.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_reduce_dispatch.py
  modified:
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/Dockerfile

key-decisions:
  - "ReduceDecision (winner+rationale) replaces GateDecision as ROLE_REGISTRY[\"reduce\"]'s response_format — confirmed via grep that no Go consumer reads a reduce dispatch's EnvelopeOut.Verdict (only out.Reduce.Winner at task_controller.go:3888), so this is not a breaking wire change"
  - "run_agent's system_prompt threading for reduce is caller-supplied (verifier.__main__ renders it, run_agent just accepts it) rather than self-rendered like planner/executor, because run_agent has no access to the envelope's sibling table"
  - "A missing/empty env.reduce context fails the dispatch closed (exit 1, reduce-context-missing); an invalid/unvalidated WINNER from the judge does NOT — the dispatch exits 0 and omits the reduce key, per EnvelopeIn.Reduce's own doc comment that the controller's fail-closed membership check owns that case (D-08/D-09)"

patterns-established:
  - "Reduce-role dispatch shape: fail-closed-before-agent-runs (missing context) vs. fail-closed-after-agent-runs (invalid winner, still exit 0) are two distinct failure classes with two distinct handling sites"

requirements-completed: [MIG-06]

# Metrics
duration: ~35min
completed: 2026-08-08
---

# Phase 63 Plan 08: LangGraph Reduce Role Summary

**Ported task_reduce.tmpl to a compiled-in Python system prompt and wired the LangGraph image's zero-tool `reduce` role end to end — sibling-table prompt, `agent.ReduceDecision` structured output, fail-closed exact-match winner validation, and `reduce.winner`/`reduceWinner` emission on the envelope wire `task_controller.go` already reads.**

## Performance

- **Duration:** ~35 min
- **Tasks:** 3
- **Files modified:** 7 (3 created, 4 modified)

## Accomplishments
- `verifier/reduce_prompt.py`: `render_reduce_system_prompt` carries every semantic constraint `task_reduce.tmpl` carried (sibling table, no-tools/no-worktree-access, minSuccess/strategy threshold, exactly-one-winner instruction, task UID), with two documented divergences (structured output instead of a `reduce.json` Write-tool instruction; rationale as a structured field instead of prose) and a fail-closed `EmptyReduceSiblingsError` on an empty sibling list.
- `agent.ReduceDecision` (winner + rationale) is now `ROLE_REGISTRY["reduce"]`'s `response_format`, replacing `GateDecision` — verified via `grep -rn 'out\.Verdict' --include='*.go' internal/ cmd/ pkg/` that no Go consumer reads a reduce dispatch's `EnvelopeOut.Verdict` (only `out.Reduce.Winner`), so this is not a breaking wire change. `agent.validate_reduce_winner` does fail-closed exact-match validation against declared sibling names — no case-folding, no whitespace-trimming, no near-match normalization.
- `run_agent` gains an optional keyword-only `system_prompt` param: when `role=="reduce"` and a caller-rendered prompt is supplied, it's used verbatim; every existing call shape and every other role's behavior is byte-unchanged.
- `verifier/__main__.py` gains a dedicated `role == "reduce"` branch ahead of the generic fall-through: fails closed with `reduce-context-missing` when `env.reduce` is absent/empty, renders the sibling-table prompt, invokes the agent, validates the winner, and writes it through a new `_handle_reduce_result` handler onto both `out.json` (`reduce.winner`) and the termination stub (`reduceWinner`) — omitting both keys entirely on an invalid/empty winner rather than a null placeholder, and closing the latent defect where an unhandled reduce envelope fell through to the verifier registry's `git_read`/`run_gate_command` tools.

## Task Commits

Each task was committed atomically:

1. **Task 1: Port task_reduce.tmpl to a compiled-in Python renderer** - `ec19bc23` (feat)
2. **Task 2: Reduce-role agent branch and validated winner structured output** - `743b2065` (feat)
3. **Task 3: Reduce branch in __main__ and winner emission on the envelope wire** - `2a586e85` (feat)

_No TDD RED/GREEN split — each task wrote its production code and its own test file(s) together per the plan's `tdd="true"` instruction, verified green before commit; no failing-first commit was required since these are net-new modules/branches with no prior implementation to regress against._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/verifier/reduce_prompt.py` - Compiled-in reduce system-prompt renderer, the Python successor to `task_reduce.tmpl`
- `cmd/tide-langgraph-verifier/verifier/tests/test_reduce_prompt.py` - Behavior coverage for the renderer (9 tests)
- `cmd/tide-langgraph-verifier/verifier/tests/test_reduce_dispatch.py` - Agent wiring + end-to-end `main()` dispatch coverage (18 tests)
- `cmd/tide-langgraph-verifier/verifier/agent.py` - `ReduceDecision` model, `validate_reduce_winner`, `ROLE_REGISTRY["reduce"]` response_format swap, `run_agent`'s caller-supplied `system_prompt` threading
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - `role == "reduce"` branch + `_handle_reduce_result` handler
- `cmd/tide-langgraph-verifier/verifier/envelope.py` - `write_envelope_out`/`write_termination_stub` gain an omit-when-empty `reduce_winner` param
- `cmd/tide-langgraph-verifier/Dockerfile` - COPY list + build-time import guard extended for `verifier.reduce_prompt`

## Decisions Made
- **`out.Verdict` consumer grep (Task 2's required check):** `grep -rn 'out\.Verdict' --include='*.go' internal/ cmd/ pkg/` returns many hits, but every one is either a verifier/verify-panel/system-loop consumer or a test — none reads a **reduce**-role dispatch's `EnvelopeOut.Verdict`. The reduce completion path (`task_controller.go:3880` `handleTidepoolJudgeCompletion`) reads exclusively `out.Reduce.Winner` (`task_controller.go:3888`). Confirmed safe to swap `ROLE_REGISTRY["reduce"]`'s response_format off `GateDecision` onto the new `ReduceDecision` model without a breaking wire change.
- **Exit code on an invalid/empty winner stays 0.** `pkg/dispatch/envelope.go`'s own `EnvelopeIn.Reduce`/`ReduceOutcome` doc comments state a nil `Reduce` or empty winner is NOT a dispatch error — the controller's own fail-closed membership check (D-08/D-09) fails the whole tidepool group rather than guessing. The reduce branch therefore always exits 0 after a clean agent run regardless of winner validity; only a **missing sibling table** (no candidates to judge at all) is treated as a dispatch-level failure.
- **`system_prompt` threading is caller-supplied for reduce, self-rendered for planner/executor.** `run_agent`'s own signature has no access to the envelope's sibling table, so (unlike `render_planner_system_prompt(level)`/`render_executor_system_prompt()`, both called internally) the reduce prompt is rendered by `verifier.__main__` (which holds the envelope) and threaded in via the new keyword-only `system_prompt` param.

## Deviations from Plan

None — plan executed exactly as written. All three tasks' `<behavior>` blocks and `<acceptance_criteria>` are satisfied; no Rule 1/2/3/4 auto-fixes were needed.

## Issues Encountered

None.

## User Setup Required

None - no external service configuration required.

## Verification

- `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/` — **341 passed** (baseline 314 per the 63-06 SUMMARY; strictly higher per Task 3's acceptance criterion).
- `make test-langgraph-verifier` exits 0 (341 passed).
- `make docker-build-langgraph-verifier` exits 0 (both after Task 1 and again after Task 3's changes) — proves every new module is copied into the image and the build-time import guard passes.
- `make lint` exits 0 (0 issues) — expected, since this plan touches zero Go files.
- `git diff --name-only -- '*.go'` is empty — confirmed no Go file was modified by this plan.
- `git diff e20177e5 HEAD -- cmd/tide-langgraph-verifier/verifier/agent.py` shows the `"verifier"`/`"planner"`/`"executor"` `ROLE_REGISTRY` dict entries byte-unchanged (only the `"reduce"` entry and `run_agent`'s internal variable naming changed).
- Wire proof: drove `verifier.__main__.main()` end to end offline against a real reduce envelope fixture (script + fixture under the scratchpad, not committed), producing a real `out.json`; `python3 -c "import json;d=json.load(open('<path>'));assert d['reduce']['winner'];print('WIRE-OK')"` printed `WIRE-OK`. Fixture path: `/private/tmp/claude-501/-Users-justinsearles-Projects-tide/19e0c3e1-109c-40f2-b198-1d324df24ef3/scratchpad/reduce-wire-proof/out.json` (ephemeral scratchpad, not part of the repo).

## Next Phase Readiness

The LangGraph image can now serve the reduce role end to end (sibling-table prompt, zero tools, validated winner on both wire channels), closing the removal prerequisite this plan's `<objective>` names. This plan's own scope is complete; the phase's other in-flight plans (per the orchestrator's scope note: a concurrent D-06 wiring gap fix in `internal/controller/dispatch_helpers.go`/`unsupported_vendor.go`) are untouched by this diff. No blockers for the phase's remaining plans (chart default flip, CLI package removal) as far as the reduce role is concerned.

## Self-Check: PASSED

All 8 created/modified files confirmed present on disk; all 4 commit hashes
(`ec19bc23`, `743b2065`, `2a586e85`, `73a12b06`) confirmed in `git log`.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-08*
