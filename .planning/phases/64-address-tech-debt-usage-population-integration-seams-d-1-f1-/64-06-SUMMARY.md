---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-
plan: 06
subsystem: infra
tags: [langgraph, python, usage-metadata, wire-contract, envelope, pricing, cost-accounting]

# Dependency graph
requires:
  - phase: 64 (plan 64-04, wave-1 sibling)
    provides: "verifier/pricing.py's build_usage/effective_table — the cost-computation primitives this plan calls from the single assembly site"
  - phase: 64 (plan 64-05, wave-1 sibling)
    provides: "agent.run_agent's usage_sink keyword (in-place raw-usage aggregation) and envelope.write_envelope_out/write_termination_stub's usage keyword (pass-through wire emission) — both producer/consumer primitives this plan wires together"
provides:
  - "verifier/__main__._assemble_usage — the ONE site in the image where a dispatch's raw token usage is priced into the EnvelopeOut/TerminationStub usage block"
  - "usage_sink threaded through all four run_agent_fn call sites (planner, executor, reduce, generic verifier/system tail)"
  - "usage threaded through all fourteen terminal-write call sites, success and failure alike, with pre-model failures deliberately carrying none"
affects: [SystemExperiment.Status.CostCents rollups, Project.Status.budget, verify-completion cost rollups, SYS-04 real-dollar tally — all now receive real, non-zero cents instead of the prior zero-valued wire]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Single assembly-site pattern: one module-level helper (_assemble_usage) is the ONLY call site of pricing.build_usage in the file, invoked from multiple call sites — grep-enforced via `grep -c 'pricing.build_usage('` returning exactly 1"
    - "Pre-model vs. post-model failure classification: every _fail/_fail_emission_miss/_empty_diff_blocked call site in main() and its _handle_* helpers is explicitly categorized (via inline comments) as either carrying the assembled usage (model ran) or carrying none (model never ran) — never inferred implicitly"

key-files:
  created: []
  modified:
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_reduce_dispatch.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py

key-decisions:
  - "usage is threaded as an explicit keyword-only parameter (usage: dict[str, Any] | None = None) on every helper (_fail, _fail_emission_miss, _empty_diff_blocked, _handle_planner_result, _handle_executor_result, _handle_reduce_result) rather than derived inside each helper — the caller in main() always owns assembling it via _assemble_usage(env, raw_usage), keeping the pricing formula genuinely singular"
  - "Pre-model failure sites (envelope-read, unsupported-vendor, unknown-role, worktree-setup-failed, prompt-unresolved, build_model itself, and reduce-context-missing) pass NO usage at all rather than an assembled-from-empty-dict zero — both produce a zero-valued usage block once priced, but the KEY's presence/absence is what stays distinguishable on the wire between a genuine zero-cost run and a dispatch that never reached a provider (T-64-22)"

patterns-established:
  - "Test doubles for run_agent_fn are updated with an EXPLICIT usage_sink keyword-only parameter (matching how they already spell out role/level/rung), never **kwargs — consistent with the plan's own interfaces block and the existing agent.run_agent signature style"

requirements-completed: [D-1]

# Metrics
duration: ~35min
completed: 2026-08-13
---

# Phase 64 Plan 06: Usage Assembly + Wire Threading (D-1 final slice) Summary

**One `_assemble_usage` site in `verifier/__main__.py` now prices every dispatch's raw token usage (via plan 64-04's `pricing.build_usage`) and threads it through all fourteen terminal-write call sites — success, cap-exceeded, and failure alike — so `EnvelopeOut.Usage`/`TerminationStub.Usage` finally carry real cents instead of arriving zero-valued at the manager, while pre-model failures deliberately carry no usage key at all.**

## Performance

- **Duration:** ~35 min
- **Completed:** 2026-08-13
- **Tasks:** 2/2 completed
- **Files modified:** 7

## Accomplishments
- `_assemble_usage(env, raw_usage)` is the SINGLE site in the image computing `estimatedCostCents` — `grep -c 'pricing.build_usage('` returns exactly 1, `grep -c 'usage_sink='` returns exactly 4 (planner, executor, reduce, and the generic verifier/system tail call sites)
- Every success-path terminal write (planner, executor, reduce, and the generic tail's two writes) now carries a real, priced `usage` block on both `out.json` and the termination stub
- Every failure-path terminal write reached AFTER the model ran (schema-miss/recursion-exhausted planner, executor agent-error/empty-diff/declared-output-paths-violation/commit-failed, reduce agent-error, generic agent-error) also carries the real usage burned before failing — `grep -c 'usage=usage'` returns 24 (≥ the plan's required 12)
- Every PRE-model failure (envelope-read, unsupported-vendor, unknown-role, worktree-setup-failed, prompt-unresolved, `build_model` itself, reduce-context-missing) writes NO usage key at all — proven by a strict `"usage" not in parsed` test, not a falsy check
- The failure path where `reason` is longest (an oversized agent-loop exception message) plus a full usage block still serializes strictly under the 4096-byte termination-stub cap, with every usage field intact

## Task Commits

Each task was committed atomically:

1. **Task 1: Assemble usage once and thread it through every success-path terminal write (D-1)** - `416befce` (feat)
2. **Task 2: Report burned tokens on the failure and cap-exceeded paths (D-1)** - `f43eb4f8` (feat)

_Both tasks are `tdd="true"`; tests were authored alongside the implementation in each commit (doubles updated first so the suite kept running, then the production path threaded, then new assertions added) rather than split into separate RED/GREEN commits, matching plan 64-05's own precedent for this file._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/verifier/__main__.py` — `_assemble_usage` helper; `raw_usage` sink initialized once before the role branches; `usage_sink=` threaded through all four `run_agent_fn` call sites; `usage=` threaded through `_handle_planner_result`/`_handle_executor_result`/`_handle_reduce_result` and the generic tail's two writes (Task 1); `usage=` threaded through `_fail`/`_fail_emission_miss`/`_empty_diff_blocked` and every model-has-run call site, explicit no-usage comments at every pre-model site (Task 2)
- `cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py` — `_fake_run_agent_with_usage` double + planner success-path usage test; recursion-exhausted-planner-carries-usage test; every existing double gained `usage_sink`
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py` — `_fake_run_agent_with_usage` double + executor valid-commit usage test; every existing double gained `usage_sink`
- `cmd/tide-langgraph-verifier/verifier/tests/test_reduce_dispatch.py` — `_fake_reduce_run_agent_with_usage` double + reduce-branch usage test; every existing double gained `usage_sink`
- `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` — `_fake_run_agent_with_usage` double + generic-tail usage test, pricing-fallback test, `TIDE_PRICING_OVERRIDES_JSON` override test, pre-model no-usage-key test, oversized-reason-plus-usage size-invariant test
- `cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py` — every bare-lambda `run_agent_fn` double gained `usage_sink` (Rule 1/3 fix — not in the plan's own interfaces list, discovered via grep; see Deviations)
- `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py` — every `run_agent_fn` double (bare lambdas + `_spy_run_agent`) gained `usage_sink` (Rule 1/3 fix — this file is not in the plan's `<files>` list at all; see Deviations)

## Decisions Made
- Kept the `usage` parameter explicit and keyword-only on every touched helper (never `**kwargs`), matching both the plan's own instruction and the existing style of `agent.run_agent`'s `usage_sink` parameter.
- Categorized every one of the file's `_fail`/`_fail_emission_miss`/`_empty_diff_blocked` call sites explicitly (inline comments) as pre-model or post-model rather than leaving the distinction implicit — a deliberate readability choice per the plan's own instruction ("so a future reader does not 'fix' the inconsistency").
- Chose hand-computed, exact-division token counts for every new usage test (e.g. `claude-sonnet-4-6`'s 300/1500 cents-per-MTok rates against round token counts) so `estimatedCostCents` assertions never depend on ceiling-rounding behavior being re-derived correctly in the test itself.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1/Rule 3 - Bug/Blocking] Plan's `<interfaces>` test-double list was incomplete — two more files needed the `usage_sink` keyword**

- **Found during:** Task 1, first full-suite run after threading `usage_sink=` into `__main__.py`'s four `run_agent_fn` call sites.
- **Issue:** The plan's `<interfaces>` block names specific doubles in five test files (`test_executor_dispatch.py`, `test_planner_dispatch.py`, `test_reduce_dispatch.py`, `test_findings_artifact.py`'s `_raising_run_agent`, `test_agent.py`'s `_raising_run_agent`) that need to accept the new `usage_sink` keyword. It omits: (a) seven bare `lambda model, prompt: ...` doubles in `test_findings_artifact.py` that dispatch through the generic verifier/system tail (the same call site `_fake_verifier_run_agent` — which IS listed — also hits), and (b) `test_verdict.py` entirely, a sixth file (not in the plan's `<files>` list at all) with ten more `run_agent_fn` doubles (eight bare lambdas, one multi-line lambda, one named `_spy_run_agent`) exercising the same generic tail via the verify/gate-command dominance tests. Both classes broke with `TypeError: <lambda>() got an unexpected keyword argument 'usage_sink'`, caught by the generic tail's own `except Exception` and misreported as an `agent-error` failure instead of the test's intended behavior.
- **Fix:** Added an explicit `usage_sink: dict | None = None` (or `*, usage_sink=None` for bare lambdas) keyword-only parameter to all 17 additional doubles across the two files, matching the same explicit-parameter style the plan's own listed doubles use.
- **Files modified:** `cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py`, `cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py`.
- **Verification:** Full suite green (435/435) after the fix; `git diff` on both files shows only the added keyword, no behavior change.
- **Committed in:** `416befce` (Task 1 commit).

---

**Total deviations:** 1 auto-fixed (Rule 1/3 — plan's own test-double inventory was incomplete against the actual `usage_sink=` blast radius; found via exhaustive grep across `verifier/tests/*.py`, not just the five files the plan named).
**Impact on plan:** Necessary to keep the plan's own acceptance criterion ("Every existing dispatch test still passes with unchanged expectations") true. No scope creep — every fix is the identical one-line keyword addition the plan's own listed doubles already needed.

## Issues Encountered
- `make docker-build-langgraph-verifier` (listed in the plan's overall `<verification>`) could not run directly — the Docker daemon is not available in this sandboxed environment (same limitation plans 64-04/64-05 hit). As a proxy, ran the exact `python -c "import verifier, verifier.__main__, ..."` command from the Dockerfile's build-time import guard (line 164, which already lists `verifier.pricing`) against the venv with `PYTHONPATH` set to mirror the image's `/app` layout — it succeeded (`IMPORT CHAIN OK`), confirming the import chain resolves including this plan's new `pricing` import into `__main__.py`. Flagging for the phase-level verifier to confirm the actual image build separately if a Docker daemon is available there.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
D-1 (usage population) is now fully closed end to end: plan 64-04 delivered the price table + `build_usage`, plan 64-05 delivered the aggregation sink + wire emission primitives, and this plan (64-06) wires them together at the one dispatch-entrypoint seam that actually produces `EnvelopeOut`/`TerminationStub` documents. `SystemExperiment.Status.CostCents`, `Project.Status.budget` rollups, and the SYS-04 real-dollar tally should now receive real, non-zero cents on the next live dispatch — worth a live billable proof at the phase-level verification stage per this project's own "wired but never ran the shipped path" recurring-defect-class lesson. No blockers for the remaining F1/F2/F3 plans in this phase.

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-*
*Completed: 2026-08-13*

## Self-Check: PASSED

- FOUND: cmd/tide-langgraph-verifier/verifier/__main__.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_planner_dispatch.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_reduce_dispatch.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
- FOUND commit: 416befce (Task 1)
- FOUND commit: f43eb4f8 (Task 2)
- FOUND commit: ca4f45cf (SUMMARY.md)
