---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 03
subsystem: api
tags: [envelope, wire-contract, golden-fixture, provider-params, tidepool-reduce, langgraph]

# Dependency graph
requires:
  - phase: 56-fanout-reduce-primitive
    provides: EnvelopeIn.Reduce / ReduceDispatchContext (Go-side, already populated at the reduce dispatch site)
  - phase: 61-executor-rung-migration
    provides: ProviderSpec.Params (Go-side, already populated by the per-level provider resolver)
provides:
  - "EnvelopeIn.provider_params and EnvelopeIn.reduce on the Python (LangGraph) side of the envelope wire contract, sourced from the same Go-emitted golden fixture both languages read"
  - "Go round-trip assertions for provider.params and the two-sibling reduce block (incl. the omitempty no-verdict case) on the shared golden fixture"
affects: [63-06-init-chat-model-provider-params, 63-08-reduce-role-langgraph-port]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Go-emitted golden fixture co-bump: extend pkg/dispatch/testdata/envelope_in_golden.json + its Go test in the SAME commit that extends the Python reader + its test, so a rename on either side of the wire fails a test instead of silently dropping a field"
    - "Wire-layer-only field addition: provider_params carries no key validation/normalization at the read site (the allowlist is scoped to the future model-construction site, T-63-03-02) — mirrors the existing verify/dispatch untyped-passthrough treatment"

key-files:
  created: []
  modified:
    - pkg/dispatch/testdata/envelope_in_golden.json
    - pkg/dispatch/envelope_test.go
    - cmd/tide-langgraph-verifier/verifier/envelope.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py

key-decisions:
  - "provider_params coalesces absent-or-null to {} (never None) so every existing anthropic-only envelope keeps parsing unchanged; reduce coalesces absent-or-null to None so every non-judge dispatch keeps parsing unchanged — matches the plan's explicit behavior contract."
  - "No param-key validation or normalization added at this wire layer (T-63-03-02) — that allowlist has exactly one owner, the model-construction site plan 63-06 builds."

patterns-established:
  - "Provider/reduce additions to EnvelopeIn stay untyped dicts on the Python side (matching `verify`'s precedent) rather than growing typed dataclasses for single-consumer fields."

requirements-completed: [PROV-01, MIG-06]

# Metrics
duration: ~15min
completed: 2026-08-08
---

# Phase 63 Plan 03: EnvelopeIn Wire Extension (provider.params + reduce) Summary

**Extended the Go<->Python EnvelopeIn wire contract with `provider.params` and the judge `reduce` sibling table, pinned by one Go-emitted golden fixture both languages read — closing the gap where these two already-populated Go fields were silently dropped on the Python read side.**

## Performance

- **Duration:** ~15 min
- **Completed:** 2026-08-08T20:25:02-04:00
- **Tasks:** 2
- **Files modified:** 4

## Accomplishments
- Extended `pkg/dispatch/testdata/envelope_in_golden.json` with a `provider.params` object (`temperature`/`top_p`, string-valued to match `ProviderSpec.Params`'s `map[string]string`) and a top-level `reduce` block with a two-sibling table — one sibling carrying a `verdict`, the other deliberately omitting it (the `omitempty` case).
- Extended `TestEnvelopeIn_RungGoldenFixtureRoundTrip` (Go) to assert both new blocks decode correctly and survive a re-marshal/re-unmarshal round trip.
- Added `EnvelopeIn.provider_params: dict[str, str]` and `EnvelopeIn.reduce: dict[str, Any] | None` to the Python dataclass, populated in `read_envelope_in` with fail-safe absent/null coalescing.
- Extended the Go/Python golden-parity test pair plus five new Python tests covering absent-key, explicit-null, and missing-verdict-sibling tolerance.

## Task Commits

Each task was committed atomically:

1. **Task 1: Extend the golden fixture and the Go round-trip assertions** - `8ddd3fab` (test)
2. **Task 2: Thread provider_params and reduce into the Python EnvelopeIn** - `d3f47968` (feat)

**Plan metadata:** this SUMMARY commit (docs: complete plan) — pending, per worktree parallel-executor protocol.

## Files Created/Modified
- `pkg/dispatch/testdata/envelope_in_golden.json` - added `provider.params` and a two-sibling `reduce` block (additive only; every pre-existing key byte-unchanged)
- `pkg/dispatch/envelope_test.go` - extended `TestEnvelopeIn_RungGoldenFixtureRoundTrip` with `Provider.Params`/`Reduce` decode + round-trip assertions
- `cmd/tide-langgraph-verifier/verifier/envelope.py` - added `provider_params`/`reduce` dataclass fields + reader population, with a documented no-validation-here contract
- `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py` - extended the golden-parity test + added 5 new tests for absent/null/missing-verdict tolerance

## Decisions Made
- `provider_params` defaults to `{}` (never `None`) on absent/null; `reduce` defaults to `None` on absent/null — exactly the plan's specified behavior contract, verified by dedicated tests rather than inferred from the golden fixture alone.
- No param-key validation/normalization was added at this wire layer — deliberately deferred to plan 63-06's single model-construction site (T-63-03-02), preventing two disagreeing authorities over the same allowlist.

## Deviations from Plan

None - plan executed exactly as written.

## Issues Encountered

None. `make test-langgraph-verifier` baseline was 287 passed before this plan's changes; after Task 2 it reports 292 passed (5 new tests, matching the 5 new test functions added — the golden-parity test extension added assertions to an existing test, not a new test).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- `EnvelopeIn.Provider.Params` and `EnvelopeIn.Reduce` now reach the LangGraph image as typed/structured fields on both sides of the wire, unblocking plan 63-06 (`init_chat_model` provider-params wiring) and plan 63-08 (the judge reduce-role LangGraph port) without either needing to re-touch `envelope.py`'s read path.
- No blockers or concerns identified for downstream plans in this phase.

---
*Phase: 63-multi-provider-endgame-cli-deprecation-decision*
*Completed: 2026-08-08*

## Self-Check: PASSED

- FOUND: `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-03-SUMMARY.md`
- FOUND: commit `8ddd3fab` (Task 1)
- FOUND: commit `d3f47968` (Task 2)
- FOUND: commit `904ecfb3` (this SUMMARY)
