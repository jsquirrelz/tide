---
phase: 60-executor-rung-migration
plan: 02
subsystem: api
tags: [langgraph, python, subprocess, security, envelope, wire-contract]

# Dependency graph
requires:
  - phase: 57-fan-out-plus-reduce-primitive-generate-and-filter
    provides: the LangGraph verifier image's existing tool/envelope shape (git_read, run_gate_command, write_envelope_out, EnvelopeIn)
provides:
  - "run_command: a new bounded, model-argument-executes @tool in verifier/tools.py, confined structurally (worktree cwd, dedicated timeout, no-worktree refusal, never-raises)"
  - "write_envelope_out(git=..., artifacts=...) — Go EnvelopeOut.Git/.Artifacts parity, omitted when None"
  - "EnvelopeIn.is_repo_write_capable() — the single shared write-capability predicate, mirrors pkg/dispatch.EnvelopeIn.IsRepoWriteCapable() byte-for-byte"
affects: [60-04-executor-role-build-out, 60-05-executor-floor-evidence]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "New model-argument-executes tool (D-10): confinement is structural (worktree cwd + dedicated timeout + existing egress NetworkPolicy + no ambient creds), never an allowlist — the opposite security model from run_gate_command's del-command discard"
    - "Single shared write-capability predicate on both Go and Python sides (EnvelopeIn.is_repo_write_capable / IsRepoWriteCapable), so call sites never hand-spell rung truthiness independently"

key-files:
  created: []
  modified:
    - cmd/tide-langgraph-verifier/verifier/tools.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_tools.py
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py

key-decisions:
  - "run_command reuses run_gate_command's exact subprocess/timeout mechanics but does NOT copy its `del command` discard — the model's command argument is what executes here, per D-10's structural-not-allowlist design"
  - "RUN_COMMAND_TIMEOUT_SECONDS (120s) is a dedicated constant, independently tunable from GATE_COMMAND_TIMEOUT_SECONDS (60s)"

patterns-established:
  - "Pattern: model-argument-executes tool — confinement via subprocess cwd + dedicated timeout + existing structural layers (egress NetworkPolicy, no ambient creds), documented explicitly in the tool's own docstring as a security invariant"

requirements-completed: [MIG-05]

# Metrics
duration: ~20min
completed: 2026-08-03
---

# Phase 60 Plan 02: Executor Tool + Envelope Leaves Summary

**New bounded command-execution tool (`run_command`) where the model's own argument executes, plus `write_envelope_out` git/artifacts stamping and a shared `EnvelopeIn.is_repo_write_capable()` predicate mirroring the Go side byte-for-byte.**

## Performance

- **Duration:** ~20 min
- **Completed:** 2026-08-03T07:50:33Z
- **Tasks:** 2
- **Files modified:** 4

## Accomplishments
- Added `run_command`, the ONE tool in the LangGraph verifier image where a model tool-call argument is the thing that actually executes — bounded by worktree-cwd confinement, a dedicated timeout, no-worktree refusal, and never-raises discipline (TimeoutExpired→124, OSError→1)
- `write_envelope_out` gained `git`/`artifacts` keyword params, joined only when not `None` — mirrors `EnvelopeOut.Git *GitOutput{HeadSHA}` (pointer+omitempty) and `EnvelopeOut.Artifacts []string`
- `EnvelopeIn.is_repo_write_capable()` gives the LangGraph image the same single write-capability predicate the Go `IsRepoWriteCapable()` doc comment argues for — `role == "executor" or bool(rung)`

## Task Commits

Each task was committed atomically:

1. **Task 1: Add the bounded command-execution tool** - `bd9fac19` (feat)
2. **Task 2: Add write_envelope_out git/artifacts params + EnvelopeIn.is_repo_write_capable()** - `98c7ce51` (feat)

_TDD: each task's tests were written first (confirmed RED — `AttributeError`/`TypeError` for the not-yet-existing symbols) then implemented (confirmed GREEN) before committing; RED and GREEN landed in the same commit per task since this plan's tasks are small, single-function additions rather than a separately-reviewable red/green pair._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/verifier/tools.py` - new `run_command` @tool + `RUN_COMMAND_TIMEOUT_SECONDS` constant + module docstring update
- `cmd/tide-langgraph-verifier/verifier/tests/test_tools.py` - 6 new tests for `run_command` (success, non-zero exit, no-worktree refusal, timeout→124, OSError→1, cwd/timeout confinement)
- `cmd/tide-langgraph-verifier/verifier/envelope.py` - `write_envelope_out` gains `git`/`artifacts` kwargs; `EnvelopeIn.is_repo_write_capable()` method added
- `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` - 7 new tests (git-set, artifacts-set, both-omitted-absent, 4-case `is_repo_write_capable` truth table)

## Decisions Made
- Followed the plan's explicit instruction not to copy `run_gate_command`'s `del command` discard — verified via `grep -n 'del command'` that only `run_gate_command` (line 341) has it, `run_command` does not
- Used a dedicated `RUN_COMMAND_TIMEOUT_SECONDS = 120` constant (distinct from `GATE_COMMAND_TIMEOUT_SECONDS = 60`) so the two are independently tunable, per the plan's acceptance criteria
- No path-shaped argument on `run_command` (`command` is a full shell string, not a path) — the `_resolve_in_worktree` realpath double-check the plan calls out for "any path-shaped argument" does not apply to this tool; noted in review, not added, since there's nothing to resolve

## Deviations from Plan

None - plan executed exactly as written. Set up a fresh `.venv` via `uv` (mirroring the Makefile's `test-langgraph-verifier` target, which is idempotent and does the same thing) since no venv existed in the worktree yet — routine environment setup, not a deviation.

## Issues Encountered
None.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness

- `run_command` is ready for the `ROLE_REGISTRY["executor"]` tool set (plan 60-04) to consume.
- `write_envelope_out(git=..., artifacts=...)` and `EnvelopeIn.is_repo_write_capable()` are ready for the new executor branch in `__main__.py` (plan 60-04) and the worktree-gate widen it needs.
- Full Python suite green: 218/218 passed (`cmd/tide-langgraph-verifier/verifier/tests/`), up from the pre-plan baseline of 205.
- No chart, CRD, or Go-side changes in this plan — zero cross-file coupling risk for parallel Wave-1 plans.

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*

## Self-Check: PASSED

- `.planning/phases/60-executor-rung-migration/60-02-SUMMARY.md` — FOUND
- Commit `bd9fac19` (Task 1) — FOUND
- Commit `98c7ce51` (Task 2) — FOUND
