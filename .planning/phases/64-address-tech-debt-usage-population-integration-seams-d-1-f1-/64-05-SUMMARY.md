---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-
plan: 05
subsystem: infra
tags: [langgraph, langchain, python, usage-metadata, wire-contract, envelope, pydantic-free-dict, go-python-parity]

# Dependency graph
requires:
  - phase: 64 (plan 64-04, parallel wave-1 sibling)
    provides: "verifier/pricing.py cost-computation consumer of this plan's raw usage_sink dict (not directly imported here — this plan produces the raw-usage contract, 64-04 consumes it)"
provides:
  - "agent.run_agent's usage_sink keyword-only param: in-place aggregation of token usage across every LLM invocation of an agent loop, provider-agnostic, never-raising"
  - "envelope.write_envelope_out/write_termination_stub's usage keyword-only param: pass-through emission of a caller-assembled usage dict onto the wire, byte-identical to today when omitted"
  - "Go+Python parity proof that pkg/dispatch/testdata/envelope_out_golden.json's usage block round-trips identically through both languages"
affects: [64-06 (threads usage_sink/usage through every dispatch branch in __main__.py), pricing/cost-rollup consumers of Usage.EstimatedCostCents]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "langchain_core.callbacks.get_usage_metadata_callback() wraps compiled.invoke, with a message-sum fallback when the callback captures nothing (empirically: LangChain's GenericFakeChatModel/FakeToolCallingModel test doubles never route through the real callback-manager plumbing, so every test here exercises the fallback path, not the callback path)"
    - "try/finally around the invoke populates a caller-supplied sink on both the success and exception path, never partially written"
    - "optional-dict-kwarg-joined-only-when-not-None discipline, extended to a 6th field (usage) on both envelope writers, matching the existing run_evidence/verdict/git/artifacts precedent"

key-files:
  created: []
  modified:
    - cmd/tide-langgraph-verifier/verifier/agent.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py
    - pkg/dispatch/terminal_reason_test.go

key-decisions:
  - "DEC-2/DEC-2b (locked at plan time): run_agent keeps -> str, gains an optional usage_sink dict populated in place via try/finally around get_usage_metadata_callback(), with a message-sum fallback"
  - "DEC-3 (locked at plan time): iterations counts AIMessage instances in the returned message list, matching the removed CLI runtime's one-stream-turn-per-iteration definition"
  - "Empirical finding (this plan): get_usage_metadata_callback captured nothing (cb.usage_metadata == {}) against every fake test model — the message-sum fallback is what actually aggregates usage in every test here. This matters for the live path: production dispatches use real init_chat_model-constructed models, which DO route through LangChain's callback manager, so the callback path is expected to fire live even though it never fires under test doubles."
  - "write_termination_stub's usage joins BEFORE the reason-truncation loop (not gated into it) since usage is bounded by construction (6 ints + 1 optional short string) and must never be a truncation-loop shrink target"

patterns-established:
  - "A missing usage key and a present-but-omitted usage key are wire-equivalent (both unmarshal to Go's zero-value Usage{}), so both writers OMIT the key when the caller passes None rather than serializing an empty object — keeps every pre-D-1 caller's document byte-identical, proven by dedicated byte-identity tests rather than by inspection"

requirements-completed: [D-1]

# Metrics
duration: ~25min
completed: 2026-08-13
---

# Phase 64 Plan 05: Usage Aggregation + Wire Emission (D-1 slice 2) Summary

**Agent-loop token usage now aggregates across every LLM invocation (not just the final message) into a caller-supplied sink, and both `write_envelope_out`/`write_termination_stub` can emit that usage onto the wire in the exact shape the shared Go-emitted golden already pins — proven identical in both languages by deleting the golden's `usage` key and watching both the Go and Python parity tests fail, then restoring it.**

## Performance

- **Duration:** ~25 min
- **Completed:** 2026-08-13
- **Tasks:** 2/2 completed
- **Files modified:** 5

## Accomplishments
- `run_agent` sums `usage_metadata` across every `AIMessage` in the agent loop (never samples only the last message), populates a caller-supplied `usage_sink` dict in place, and stays fully populated even when the loop raises `GraphRecursionError` (try/finally around the invoke)
- `write_envelope_out`/`write_termination_stub` gained a `usage` keyword-only parameter, joined only when not `None`, with `write_termination_stub` joining `usage` before the reason-truncation loop so the strictly-under-4096-byte invariant accounts for it
- Cross-language parity proven live: deleting `pkg/dispatch/testdata/envelope_out_golden.json`'s `usage` key fails both `TestEnvelopeOut_GoldenFixtureRoundTrip` (Go) and `test_envelope_out_golden_fixture_parity` (Python); the fixture was restored byte-identical afterward

## Task Commits

Each task was committed atomically:

1. **Task 1: Aggregate agent-loop token usage into a caller-supplied sink (D-1)** - `bd832de6` (feat)
2. **Task 2: Emit usage from both wire writers, pinned by the shared golden (D-1)** - `34d0e86a` (feat)

_Note: both tasks are `tdd="true"`; tests were authored alongside the implementation in each commit (single commit per task, not split into separate RED/GREEN commits) since the plan's own acceptance criteria are structured as "write tests first, then implement" within one task scope rather than the strict multi-commit RED/GREEN/REFACTOR cycle._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/verifier/agent.py` - `run_agent` gains `usage_sink` kwarg + `_aggregate_usage`/`_add_usage_entry`/`_safe_int` helpers
- `cmd/tide-langgraph-verifier/verifier/tests/test_agent.py` - 4 new usage tests (multi-round sum, sink-optional, recursion-exhaustion populates all 5 keys, missing-metadata yields zeros)
- `cmd/tide-langgraph-verifier/verifier/envelope.py` - `write_envelope_out`/`write_termination_stub` gain `usage` kwarg + docstring paragraphs
- `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` - extended golden-fixture parity test + 4 new usage tests (both writers' None-omits-key byte-identity, stub joins usage, stub-with-usage-and-oversized-reason stays under cap)
- `pkg/dispatch/terminal_reason_test.go` - `TestEnvelopeOut_GoldenFixtureRoundTrip` extended with per-field `Usage` assertions against the golden + a re-parsed `Usage` equality check

## Decisions Made
- DEC-2/DEC-2b and DEC-3 were locked at plan-authoring time (see PLAN.md `<objective>`); this execution confirmed both are implementable exactly as specified with no deviation.
- Empirical capture-path finding (required by the plan's own acceptance criteria): `get_usage_metadata_callback()` captured `{}` (nothing) against every `GenericFakeChatModel`/`FakeToolCallingModel` fake used in `test_agent.py` — verified directly via a standalone repro script, not inferred. The message-sum fallback (`result["messages"]`'s `AIMessage.usage_metadata`) is what actually produced every test's aggregated totals. This is expected: LangChain's fake chat models bypass the real callback-manager event stream (`on_llm_end`) that the callback handler listens for. A live dispatch uses a real `init_chat_model`-constructed model (Anthropic or OpenAI), which does emit through the real callback manager, so the callback path is expected to be the one that fires in production — worth re-confirming empirically once plan 64-06 wires this through a real (non-fake) dispatch.

## Deviations from Plan

None - plan executed exactly as written. Both tasks' behaviors, actions, and acceptance criteria were implemented and verified without needing Rule 1/2/3 auto-fixes or Rule 4 escalations.

## Issues Encountered
`make docker-build-langgraph-verifier` (listed in the plan's overall `<verification>` section) could not run in this worktree — the Docker daemon is not available in this sandboxed environment (`ERROR: failed to connect to the docker API at unix:///Users/justinsearles/.docker/run/docker.sock`). This is an environment limitation, not a code defect: no Dockerfile-affecting files were touched by this plan (only `verifier/agent.py`, `verifier/envelope.py`, and their tests), and the full `make test-langgraph-verifier` (venv install + pytest, 397 passed) and `go test ./pkg/dispatch/...` both ran clean. Flagging for the phase-level verifier to confirm the image build separately if a Docker daemon is available there.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
Plan 64-06 (threading `usage_sink`/`usage` through every dispatch branch in `__main__.py`) can proceed: the two producer primitives (`agent.run_agent`'s `usage_sink` aggregation, `envelope.write_envelope_out`/`write_termination_stub`'s `usage` emission) are both fully implemented, tested, and wire-compatible with the shared golden. No blockers.

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-*
*Completed: 2026-08-13*

## Self-Check: PASSED

- FOUND: cmd/tide-langgraph-verifier/verifier/agent.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
- FOUND: cmd/tide-langgraph-verifier/verifier/envelope.py
- FOUND: cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py
- FOUND: pkg/dispatch/terminal_reason_test.go
- FOUND: .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-05-SUMMARY.md
- FOUND commit: bd832de6 (Task 1)
- FOUND commit: 34d0e86a (Task 2)
- FOUND commit: 17a6c644 (SUMMARY.md)
