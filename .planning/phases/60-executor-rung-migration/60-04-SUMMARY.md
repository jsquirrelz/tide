---
phase: 60-executor-rung-migration
plan: 04
subsystem: infra
tags: [langgraph, python, executor, git, subprocess, wire-contract, security]

# Dependency graph
requires:
  - phase: 60-executor-rung-migration
    provides: "60-02's run_command tool, write_envelope_out(git=..., artifacts=...), and EnvelopeIn.is_repo_write_capable()"
provides:
  - "ROLE_REGISTRY[\"executor\"]: the planner's authoring tools + the new bounded run_command tool, response_format=None"
  - "render_executor_system_prompt(): compiled-in prose contract, no level branching, no EnvelopeOut emission language"
  - "__main__.py executor dispatch branch: worktree-gate widen + D-11 DeclaredOutputPaths commit chokepoint + D-12 deterministic commit + empty-diff=blocked + git.headSHA/artifacts/runEvidence stamping"
  - "commit.py: worktree_diff_paths (pre-commit) + changed_file_manifest (post-commit, bounded)"
affects: [60-05-executor-floor-evidence, 60-06, 63-multi-provider-cli-deprecation]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "D-11 commit chokepoint: read the worktree's pre-commit diff paths (git status --porcelain) and reject fail-closed BEFORE commit_worktree lands — bash writes routed around tool-layer confinement cannot escape this, since it reads the actual diff, not a log of tool calls"
    - "Wire parity with the CLI executor for empty-diff: ExitCode=1, Result=\"empty-diff\", TerminalReason=blocked, mirrored from cmd/claude-subagent/main.go:177-181"
    - "RunEvidence bounding applied at the source (commit.changed_file_manifest caps to 100 files / 256 bytes per path) rather than left to the caller, per envelope.py's own documented caller-owns-bounding contract (T-50-01)"

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/executor_prompt.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_prompt.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py
  modified:
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/commit.py
    - cmd/tide-langgraph-verifier/Dockerfile

key-decisions:
  - "ROLE_REGISTRY[\"executor\"] response_format=None (D-13, prose-only) — the deterministic post-loop commit is the product of record, not a structured emission the model must validate against"
  - "DeclaredOutputPaths violation uses the generic _fail helper per the plan's explicit instruction, but _fail gained an optional terminal_reason kwarg (default \"\", byte-identical for every pre-existing call site) so this new call site and the commit-failed call site can stamp \"blocked\"/\"tool_failure\" precisely instead of leaving terminal_reason unset"
  - "changed_file_manifest truncates each path to 256 bytes and caps at 100 entries at the source, mirroring pkg/dispatch.RunEvidence.Bounded exactly — envelope.py's write_envelope_out docstring documents the caller owns this bounding; applying it in commit.py keeps every future run_evidence caller safe by construction rather than relying on each call site to remember"

patterns-established:
  - "Pattern: commit chokepoint precedes commit — any new write-capable dispatch branch that needs a policy check on what it's about to commit must read the diff via a pre-commit git status/diff read, never approve-then-check-after"

requirements-completed: [MIG-05]

# Metrics
duration: ~25min
completed: 2026-08-03
---

# Phase 60 Plan 04: Executor Role Wiring — LangGraph Image Summary

**The LangGraph "executor" role now runs the full agent loop and commits real work in-pod: a fail-closed `ROLE_REGISTRY["executor"]` entry, a compiled-in worktree-confined system prompt, and a new `__main__.py` dispatch branch that enforces DeclaredOutputPaths at the commit chokepoint, commits deterministically, fails empty diffs as blocked, and stamps `git.headSHA`/`artifacts`/`runEvidence` — never child CRDs.**

## Performance

- **Duration:** ~25 min
- **Completed:** 2026-08-03T08:40:10Z
- **Tasks:** 3
- **Files modified:** 8 (3 created, 5 modified)

## Accomplishments
- `render_executor_system_prompt()` gives the executor a hand-translated prose contract (worktree-confined, DeclaredOutputPaths write-scoping, commit-is-deterministic-not-your-job) with zero `EnvelopeOut`/emission-schema language — the commit is a post-loop step the model never narrates
- `ROLE_REGISTRY["executor"]` grants the planner's authoring tools plus the new bounded `run_command` tool (60-02), `response_format=None`; `run_agent`'s HOW/WHAT split now covers three roles (planner/executor/everything-else) instead of two, with the executor's `GraphRecursionError` falling through unreclassified (a different failure shape than the planner's emission-miss)
- The `__main__.py` worktree pre-step gate widened from `role == "planner" and env.rung` to `env.is_repo_write_capable()`, so an ordinary executor dispatch (unconditionally write-capable) gets its worktree materialized before the agent loop runs
- New `_handle_executor_result`: reads the worktree's pre-commit diff paths, rejects any path outside `DeclaredOutputPaths` fail-closed BEFORE `commit_worktree` lands (the D-11 chokepoint — bash writes cannot route around it), fails an empty diff as `blocked` with exact wire parity to the CLI executor's `empty-diff` result, and on a valid commit stamps `git.headSHA`/`artifacts`/`runEvidence` — SC2 (a real in-pod git commit on the unchanged two-tier contract) is satisfied by construction
- Real `docker build` of the LangGraph image succeeded, including the build-time import guard for the two new modules

## Task Commits

Each task was committed atomically:

1. **Task 1: Author executor_prompt.py + drift-guard test + Dockerfile COPY/import-guard** - `3ed606e8` (feat)
2. **Task 2: Add ROLE_REGISTRY["executor"] + run_agent executor system-prompt split** - `8d1f2329` (feat)
3. **Task 3: Add the __main__ executor dispatch branch** - `ce2dcff1` (feat)

_TDD: each task's tests were written first (confirmed RED against the not-yet-existing symbols/branches — `UnknownRoleError`, `AttributeError` on `None.schema`, missing module) then implemented (confirmed GREEN) before committing — RED and GREEN landed in the same commit per task, following the same small-focused-addition precedent 60-02 set._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/verifier/executor_prompt.py` - new `render_executor_system_prompt()`, no `level` param
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_prompt.py` - 7 drift-guard tests
- `cmd/tide-langgraph-verifier/Dockerfile` - COPY line + import-guard entry for `executor_prompt.py`
- `cmd/tide-langgraph-verifier/verifier/agent.py` - `ROLE_REGISTRY["executor"]`, `run_agent`'s widened system-prompt split, guarded `response_format is not None` before reading `.schema`
- `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` - executor tool-set/response_format test, executor system-prompt split test, executor recursion-passthrough test
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - widened worktree gate, `_path_in_declared_scope`, `_empty_diff_blocked`, `_handle_executor_result`, the `elif role == "executor":` dispatch arm, `_fail`'s new `terminal_reason` kwarg
- `cmd/tide-langgraph-verifier/verifier/commit.py` - `worktree_diff_paths` (pre-commit) and `changed_file_manifest` (post-commit, bounded) helpers
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py` - 6 new end-to-end offline dispatch tests

## Decisions Made
- `ROLE_REGISTRY["executor"]`'s `response_format=None` (D-13 discretion, prose-only) — verified `create_agent` accepts `response_format=None` at the pinned `langchain==1.3.14` (all 234 tests pass with this path exercised); guarded the `expected_type = response_format.schema` read in `run_agent` so a `None` response_format doesn't crash
- DeclaredOutputPaths violation routes through the generic `_fail` helper per the plan's explicit instruction; extended `_fail` with an optional `terminal_reason` kwarg (default `""`, byte-identical for all pre-existing call sites) so this new call site and the commit-failed call site can stamp `"blocked"`/`"tool_failure"` — matches `pkg/dispatch.TerminalReasonBlocked`'s documented meaning ("a policy/output-path violation... prevented the attempt from producing a change") more precisely than leaving it unset
- Added per-path (256 bytes) and per-manifest (100 entries) bounding directly inside `commit.changed_file_manifest`, mirroring `pkg/dispatch.RunEvidence.Bounded` exactly, rather than leaving it to the `__main__.py` call site — `envelope.py`'s own `write_envelope_out` docstring documents the caller owns this bounding (T-50-01); bounding at the source means every future caller of `changed_file_manifest` inherits the protection automatically

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Bounded RunEvidence.changedFiles per-path length, not just count**
- **Found during:** Task 3 self-review (post-implementation, pre-commit)
- **Issue:** `changed_file_manifest` capped the number of entries (100, mirroring `MaxRunEvidenceChangedFiles`) but not each entry's path length — `pkg/dispatch.RunEvidence.Bounded()` on the Go side also truncates each path to `MaxRunEvidencePathBytes` (256), and `envelope.py`'s `write_envelope_out` docstring explicitly states the caller must bound `run_evidence` before passing it in (T-50-01: DoS via an unbounded manifest). A pathological worktree with one absurdly long path could inflate the envelope past its expected size.
- **Fix:** Added `MAX_CHANGED_FILE_PATH_BYTES = 256` and truncate each returned path to it in `changed_file_manifest`, mirroring `truncateRunEvidenceString`'s bound exactly.
- **Files modified:** cmd/tide-langgraph-verifier/verifier/commit.py
- **Verification:** Full pytest suite re-run green (234/234) after the fix; no existing test asserted an unbounded path, so no regression.
- **Committed in:** ce2dcff1 (Task 3 commit, applied before committing)

---

**Total deviations:** 1 auto-fixed (1 missing critical)
**Impact on plan:** Necessary for the T-50-01 DoS mitigation the codebase already documents as a caller responsibility; no scope creep — stayed inside the same function this task was already adding.

## Issues Encountered
None.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness

- SC2 (a real in-pod git commit on the unchanged two-tier git contract from the LangGraph executor) is satisfied by construction; offline test coverage exercises the write-capable gate, empty-diff, DeclaredOutputPaths violation (both an exact-file and a directory-descendant case), and a valid commit's full `git.headSHA`/`artifacts`/`runEvidence` stamping.
- A real `docker build` confirmed the new modules (`executor_prompt.py`) ship correctly and the import guard catches a missing COPY at build time, not just at live dispatch.
- Plan 60-05 ("executor floor evidence" per the phase's own dependency graph) can now build the executor floor judge's evidence packet against a REAL, shipped executor dispatch path rather than a stub.
- Not built in this plan (explicitly out of scope per the plan's own text): `executor_evidence.py` (the pod-side worktree-diff evidence pre-step for the floor judge), the shadow-floor-executor prompt/context/renderer on the Go side, and the CRD/controller-side `Rung: "task"` wiring (Patterns 1-3 in 60-PATTERNS.md) — these are separate plans in this phase's wave structure.

---
*Phase: 60-executor-rung-migration*
*Completed: 2026-08-03*

## Self-Check: PASSED

- `cmd/tide-langgraph-verifier/verifier/executor_prompt.py` — FOUND
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_prompt.py` — FOUND
- `cmd/tide-langgraph-verifier/verifier/tests/test_executor_dispatch.py` — FOUND
- `.planning/phases/60-executor-rung-migration/60-04-SUMMARY.md` — FOUND
- Commit `3ed606e8` (Task 1) — FOUND
- Commit `8d1f2329` (Task 2) — FOUND
- Commit `ce2dcff1` (Task 3) — FOUND
- Commit `a2c0d967` (SUMMARY) — FOUND
