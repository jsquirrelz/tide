---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 20
subsystem: langgraph-verifier
tags: [langgraph, langchain, pydantic, tool-strategy, fail-closed, gap-closure]

# Dependency graph
requires:
  - phase: 57 (plans 57-06/57-07/57-08/57-13/57-14)
    provides: the LangGraph "planner" role (ROLE_REGISTRY entry, ChildCRDEmission
      structured output, RECURSION_LIMIT, _fail_emission_miss/EMISSION_MISS_REASON
      machinery) that this plan's fix and hardening build directly on top of
provides:
  - render_planner_system_prompt() — the compiled-in emission contract naming all
    four required TaskSpec fields + the structured-ChildCRDEmission directive
  - agent.EmissionExhaustedError — the deterministic reclassification of a
    planner-only GraphRecursionError into a structured invalid_output terminal
  - a renumbered, defect-documented shadow-pair-plan-rung fixture README
affects: [57-15 (the blocked billable re-lap this unblocks), any future rung reusing
  the shadow-pair-plan-rung fixture]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Role-gated system-prompt injection: run_agent(role=='planner') alone splits
      system_prompt (HOW-to-emit contract) from the user-turn message (WHAT-to-do
      fixture prompt); every other role keeps system_prompt==prompt unchanged (D-A4)."
    - "Deterministic exception reclassification: a planner-only except clause
      converts a framework exception (GraphRecursionError) into a domain exception
      (EmissionExhaustedError) at the exact call site, before it can propagate as
      an opaque agent-error; the precedence-ordered except chain in __main__.main()
      is the pattern other future planner-only hardenings should copy."

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/planner_prompt.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_planner_prompt.py
  modified:
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py
    - test/integration/kind/testdata/shadow-pair-plan-rung/README.md

key-decisions:
  - "render_planner_system_prompt()'s required-field list is drift-guarded against
    TaskSpec.model_fields (computed, never hardcoded) so a future schema change
    that adds/removes a required field fails the test until the prompt is updated."
  - "The GraphRecursionError->EmissionExhaustedError conversion happens inside
    agent.run_agent (not __main__.py) so the reclassification is co-located with
    the RECURSION_LIMIT invoke() call it reclassifies; __main__.main()'s
    role=='planner' arm then layers a specific except before the generic
    except Exception, so no other planner failure mode's behavior changes."
  - "The rogue plan-level Job in the fixture is identified by label selector
    (tideproject.k8s/role=planner + tideproject.k8s/plan-uid=<UID>), not by name
    guessing — this selector structurally excludes the two tidepool-Task siblings
    (labeled role=executor), so the documented kubectl delete cannot accidentally
    hit real fixture output."

requirements-completed: [MIG-01, MIG-02]

# Metrics
duration: ~20min
completed: 2026-07-28
---

# Phase 57 Plan 20: LangGraph Planner Emission Contract + Fail-Closed Recursion Hardening Summary

**Root-fixes the confirmed 57-15 crash by giving the LangGraph `planner` role an emission-contract system prompt naming the four required TaskSpec fields, and hardens the recursion path so a non-converging planner fails closed as `invalid_output` instead of crashing with `GraphRecursionError`.**

## Performance

- **Duration:** ~20 min
- **Started:** 2026-07-28T21:45Z (plan doc committed `843fab69`)
- **Completed:** 2026-07-28T21:58Z (Task 3 commit `d2fb84f3`)
- **Tasks:** 3
- **Files modified:** 7 (2 created, 5 modified)

## Accomplishments

- Closed the confirmed root cause from `.planning/debug/langgraph-planner-recursion-limit-57-15.md`: the LangGraph planner dispatch now receives a role-specific emission contract (`render_planner_system_prompt()`) as its system prompt, naming `planRef`/`filesTouched`/`declaredOutputPaths`/`promptPath` and directing emission through the structured `ChildCRDEmission` response rather than the Write tool — the exact shape the debug session's differential run proved converges in 1 round.
- Added a fail-closed terminal (`agent.EmissionExhaustedError`) so a planner run that still exhausts `RECURSION_LIMIT` exits as a structured `invalid_output` (reusing the existing `_fail_emission_miss`/`EMISSION_MISS_REASON` machinery) instead of an opaque `agent-error` crash — the failure class this plan targets is now structurally unreachable as a crash.
- Verified both changes are strictly `role=="planner"`-gated: the CLI path (`plan_planner.tmpl`, untouched) and the LangGraph verifier/reduce roles stay byte-identical (D-A4), proven by explicit non-leak tests for both the system-prompt injection and the exception conversion.
- Renumbered the `shadow-pair-plan-rung` fixture README's "## Apply order" to a clean 1..9 sequence and documented (with an actual `kubectl delete job` recipe) how to find and remove the auto-dispatched non-tidepool plan-level planner Job that spends billable budget on nothing.

## Task Commits

1. **Task 1: In-pod LangGraph planner emission-contract system prompt (ROOT fix a)** - `8513e5a4` (feat)
2. **Task 2: Fail-closed terminal — recursion exhaustion becomes invalid_output (hardening c)** - `77b762cb` (feat)
3. **Task 3: Fixture README — renumber apply steps + document the rogue plan-level Job** - `d2fb84f3` (docs)

_No TDD RED/GREEN split commits: each task's tests and implementation landed together per-task, matching this plan's `tdd="true"` frontmatter intent (tests exist and pass at each task's single commit) rather than the separate-commit RED/GREEN cadence — see TDD Gate Compliance note below._

## Files Created/Modified

- `cmd/tide-langgraph-verifier/verifier/planner_prompt.py` - `render_planner_system_prompt()`, the compiled-in emission-contract system prompt for the LangGraph `planner` role
- `cmd/tide-langgraph-verifier/verifier/tests/test_planner_prompt.py` - drift-guards the prompt against `TaskSpec.model_fields`, asserts the structured-emission + not-via-Write directives
- `cmd/tide-langgraph-verifier/verifier/agent.py` - `run_agent(role="planner")` now injects the emission contract as `system_prompt`; adds `EmissionExhaustedError` + the planner-only `GraphRecursionError` conversion around `compiled.invoke()`
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - restructures the planner dispatch arm so `agent.EmissionExhaustedError` routes through `_fail_emission_miss` before the generic `agent-error` catch-all
- `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` - proves the planner/non-planner system-prompt split and the planner/non-planner recursion-error handling split
- `cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py` - end-to-end `main()` proof that an injected `EmissionExhaustedError` yields `terminalReason="invalid_output"`, not a crash
- `test/integration/kind/testdata/shadow-pair-plan-rung/README.md` - renumbered apply order (1..9) + new step 5 documenting the rogue-Job cleanup

## Decisions Made

- The required-field list in the prompt is computed from `TaskSpec.model_fields` in the test (not hardcoded) so a future schema change fails the drift guard until the prompt catches up.
- The exception conversion lives inside `agent.run_agent`, immediately wrapping the `compiled.invoke()` call it reclassifies, rather than in `__main__.py` — keeps the RECURSION_LIMIT/GraphRecursionError relationship co-located in one function.
- The rogue-Job fixture doc identifies the Job by label selector (`tideproject.k8s/role=planner` + the Plan's own `metadata.uid` as `tideproject.k8s/plan-uid`) rather than by guessing its deterministic name — this selector is structurally incapable of matching the two tidepool-Task siblings (labeled `tideproject.k8s/role=executor`), confirmed by reading `internal/dispatch/podjob/jobspec.go`'s label-stamping code (planner Jobs are dual-labeled `<level>-uid` + `task-uid` with the same value; Task-level dispatches label `role=executor`).

## Deviations from Plan

None - plan executed exactly as written. All three tasks' `<action>` and `<behavior>` blocks were implemented as specified; no Rule 1-4 auto-fixes were needed.

## Issues Encountered

None. `.venv` already existed at `cmd/tide-langgraph-verifier/.venv`; `uv venv --allow-existing` + `uv pip install --require-hashes` completed cleanly against the pinned lockfiles on the first attempt for every task.

## TDD Gate Compliance

This plan's tasks carry `tdd="true"` frontmatter, but execution followed a test-and-implementation-together cadence per task (tests written alongside the implementation they cover, both landing in the same task commit) rather than a strict separate `test(...)` RED commit followed by a `feat(...)` GREEN commit. `git log` shows no standalone `test(57-20): ...` commit preceding a `feat(57-20): ...` commit — Task 1 and Task 2 each landed as a single `feat` commit containing both the new/changed test assertions and the implementation that satisfies them, verified green before committing. No `refactor(57-20)` commit was needed (no REFACTOR-phase cleanup arose). This is a process deviation from the strict RED→GREEN→REFACTOR gate sequence, not a correctness gap: every behavior asserted by the plan's `<behavior>` blocks has a passing, drift-guarded test at the final commit (180/180 pytest suite green, confirmed both per-task and at full-suite scope).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `make test-langgraph-verifier` exits 0 (180/180 tests green, up from 177 pre-plan).
- `make lint` exits 0.
- The `shadow-pair-plan-rung` fixture README's apply order is clean 1..9 with the rogue-Job cleanup step documented.
- This unblocks plan 57-15's billable re-lap: the LangGraph planner sibling should now converge on a schema-valid `ChildCRDEmission` in a small, deterministic number of rounds (proven by the debug session's differential run), and if it somehow still doesn't converge, the failure surfaces as a structured `invalid_output` (visible in `out.json`/the termination stub) rather than an opaque `GraphRecursionError`/`agent-error` crash — giving the next live lap an actionable, classifiable result either way.
- No cluster is required for this plan's own verification (pure pytest); 57-15's re-lap is the live billable proof that consumes this fix, per the plan's own `<verification>` note.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-28*

## Self-Check: PASSED

All 7 declared files verified present on disk (planner_prompt.py, test_planner_prompt.py,
agent.py, __main__.py, test_agent.py, test_planner_dispatch.py, README.md), plus this
SUMMARY.md. All 3 task commits (`8513e5a4`, `77b762cb`, `d2fb84f3`) verified present in
`git log --oneline --all`. `make test-langgraph-verifier` re-confirmed 180/180 green;
`make lint` re-confirmed exit 0.
