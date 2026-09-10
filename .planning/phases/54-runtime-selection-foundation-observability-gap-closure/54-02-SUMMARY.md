---
phase: 54-runtime-selection-foundation-observability-gap-closure
plan: 02
subsystem: observability
tags: [opentelemetry, openinference, langchain, otlp, redaction, python, tracing]

# Dependency graph
requires:
  - phase: 51-the-task-loop
    provides: cmd/tide-langgraph-verifier verifier image + envelope contract
  - phase: 44-llm-message-array-spans
    provides: internal/reporter/tracesynth.go redact-then-truncate chokepoint (Go source of truth)
provides:
  - "verifier/tracing.py: LangChainInstrumentor registration + TRACEPARENT extraction + redacting OTLP exporter (the D-09 shared module Phase 58's unified image inherits)"
  - "verifier/redact.py: character-for-character Python port of internal/harness/redact + tracesynth.go's redact-then-truncate chokepoint"
  - "pkg/dispatch/testdata/message_redaction_golden.json: shared Go<->Python cross-language golden fixture (D-10), 8 cases"
  - "Go+Python consumer tests proving byte-identical redact-then-truncate output"
  - "4 new patch-exact Python instrumentation pins + regenerated hash-locked lockfile"
affects: [54-04-otlp-export-wiring, 58-unified-authoring-image]

# Tech tracking
tech-stack:
  added: [openinference-instrumentation-langchain==0.1.67, opentelemetry-sdk==1.44.0, opentelemetry-api==1.44.0, opentelemetry-exporter-otlp-proto-grpc==1.44.0]
  patterns: ["redact-FIRST-truncate-SECOND chokepoint (D-09)", "exporter-wrapper redaction (not span-processor mutation)", "shared Go<->Python golden fixture for cross-language parity"]

key-files:
  created:
    - cmd/tide-langgraph-verifier/verifier/redact.py
    - cmd/tide-langgraph-verifier/verifier/tracing.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py
    - pkg/dispatch/testdata/message_redaction_golden.json
  modified:
    - cmd/tide-langgraph-verifier/requirements.in
    - cmd/tide-langgraph-verifier/requirements.txt
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/conftest.py
    - cmd/tide-langgraph-verifier/Dockerfile
    - internal/reporter/tracesynth_test.go

key-decisions:
  - "A2 spike resolved LIVE (not just documented as a risk): opentelemetry-sdk==1.44.0's ReadableSpan.attributes is a frozen BoundedAttributes mapping once a span has ended — in-place mutation raises TypeError, confirmed by direct construction+mutation test. RedactingOTLPSpanExporter therefore builds a NEW ReadableSpan per span with sanitized attributes rather than mutating span._attributes as the RESEARCH.md code-example sketch assumed."
  - "Golden fixture expected values were generated FROM the real Go redactTruncate implementation via a throwaway generator program (cmd/gengolden-scratch, deleted before commit) — never hand-derived, per plan instruction."
  - "Global OTel tracer-provider 'set once per process' semantics required a test-only reset fixture (reset_global_tracer_provider) so test_instrumentor_parents_under_traceparent isn't order-dependent on which test calls tracing.setup() first in the shared pytest process."

requirements-completed: [OBS-05]

# Metrics
duration: ~35min
completed: 2026-07-21
---

# Phase 54 Plan 02: OpenInference LangChain Instrumentation + Redaction Parity Summary

**Closed the `SelfInstruments("langgraph")` zero-spans gap: verifier/tracing.py registers OpenInference LangChain auto-instrumentation + an OTLP gRPC exporter with a redact-then-truncate last-mile wrapper, proven byte-identical to the Go reporter's guards via a new shared golden fixture.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-07-21T23:44:00Z (approx, plan read)
- **Completed:** 2026-07-22T00:05:00Z
- **Tasks:** 3
- **Files modified:** 10 (4 new, 6 modified)

## Accomplishments
- Ported `internal/harness/redact`'s 6 secret patterns + `internal/reporter/tracesynth.go`'s redact-then-truncate chokepoint (constants, head+tail elision, exact marker text) to `verifier/redact.py`, pure stdlib, no OTel imports
- Built `pkg/dispatch/testdata/message_redaction_golden.json`: 8 cases (one per secret pattern, a clean >32KiB truncation case, and an order-proof straddling-secret case) with `expected` values generated from the real Go implementation — Go and Python consumer tests both pass against the identical file
- Built `verifier/tracing.py`: `setup()` extracts `TRACEPARENT` via `TraceContextTextMapPropagator`, registers a `TracerProvider` + `LangChainInstrumentor`, no-ops when the OTLP endpoint is unset (D-11); `RedactingOTLPSpanExporter` wraps `export()` (never a span-end mutation hook) and applies redact-truncate to every string attribute plus a joint whole-span budget degrade mirroring `boundedSpanAttrs`
- Wired `tracing.setup(OTEL_EXPORTER_OTLP_ENDPOINT)` into `__main__.main()` before agent/model construction; extended the Dockerfile's explicit COPY list + build-time import smoke test to cover the two new modules
- Live-resolved RESEARCH.md's Assumption A2 (MEDIUM risk): confirmed `ReadableSpan.attributes` is genuinely immutable post-span-end on the pinned SDK, and implemented the "construct sanitized copies" fallback the research flagged as the alternative

## Task Commits

Each task was committed atomically:

1. **Task 1: Instrumentation pins + redact.py port + shared golden fixture + dual-language consumers** - `275dd24d` (test)
2. **Task 2: tracing.py — instrumentor registration, TRACEPARENT extraction, redacting exporter** - `7b0157d9` (feat)
3. **Task 3: Entrypoint wiring + Dockerfile packaging guard** - `8af47007` (feat)

_No plan-metadata commit yet — SUMMARY.md commit below is the metadata commit for this worktree (STATE.md/ROADMAP.md updates deferred to the orchestrator per worktree-mode contract)._

## Files Created/Modified
- `cmd/tide-langgraph-verifier/verifier/redact.py` - Python port of the Go redact-then-truncate chokepoint (pure stdlib)
- `cmd/tide-langgraph-verifier/verifier/tracing.py` - instrumentor registration, TRACEPARENT extraction, redacting OTLP exporter
- `cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py` - golden-fixture parity tests + 4 tracing behavior tests
- `pkg/dispatch/testdata/message_redaction_golden.json` - shared 8-case Go<->Python golden fixture
- `internal/reporter/tracesynth_test.go` - `TestRedactTruncateGolden` + straddling-secret regression assertion
- `cmd/tide-langgraph-verifier/verifier/tests/conftest.py` - `MESSAGE_REDACTION_GOLDEN_FIXTURE` constant
- `cmd/tide-langgraph-verifier/requirements.in` / `requirements.txt` - 4 new patch-exact instrumentation pins + regenerated hash-locked lockfile
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - `tracing.setup()` call wired before agent construction
- `cmd/tide-langgraph-verifier/Dockerfile` - COPY list + import smoke test extended for `redact.py`/`tracing.py`

## Decisions Made
- **Exporter-wrapper redaction confirmed as the only viable mechanism** (not a design choice, a live-verified constraint): `opentelemetry-sdk==1.44.0`'s `BoundedAttributes.__setitem__` raises `TypeError` when `_immutable=True` (the state every ended span's attributes carry). `RedactingOTLPSpanExporter._sanitize_span` builds a fresh `ReadableSpan` per span rather than attempting in-place mutation.
- **Attribute-key grouping for the joint budget uses literal string prefixes** (`llm.input_messages.`, `llm.output_messages.`, `input.value`, `output.value`) rather than importing `openinference.semconv.trace.SpanAttributes` — avoids adding a 5th direct `requirements.in` pin for constants already available as a transitive dependency; matches the RESEARCH.md code example's own approach.
- **Golden fixture cases hand-designed, expected values machine-generated**: authored 8 input strings (one per secret pattern + a clean truncation case + an order-proof straddling case using the same `testSecret` fixture string the existing Go test suite already uses), then computed `expected` via a throwaway Go program calling the real `redactTruncate` — deleted before commit, never hand-derived.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] RESEARCH.md's Code Example mutation pattern doesn't work on the pinned SDK**
- **Found during:** Task 2 (tracing.py implementation, the mandated A2 spike)
- **Issue:** RESEARCH.md's Code Example (`span._attributes[key] = ...`) and Assumption A2 flagged this as MEDIUM risk, unverified. Live testing confirmed `ReadableSpan.attributes` is a frozen `BoundedAttributes` mapping once a span ends — the sketched mutation raises `TypeError`.
- **Fix:** `RedactingOTLPSpanExporter.export()` builds a new `ReadableSpan` per span (same name/context/parent/resource/events/links/kind/status/timestamps, sanitized attributes dict) and passes the sanitized copies to `super().export()`. Verified the reconstructed spans encode correctly via `opentelemetry.exporter.otlp.proto.grpc.trace_exporter.encode_spans`.
- **Files modified:** cmd/tide-langgraph-verifier/verifier/tracing.py
- **Verification:** `test_export_redacts_and_truncates_attributes` and `test_joint_budget_degrades_larger_side_first` both pass; manual `encode_spans` smoke-check confirmed serialization correctness.
- **Committed in:** 7b0157d9 (Task 2 commit)

---

**Total deviations:** 1 auto-fixed (1 bug — resolving a documented MEDIUM-risk research assumption)
**Impact on plan:** Necessary for correctness; the plan's own RESEARCH.md flagged this exact risk and asked the implementer to spike it first. No scope creep — same file, same task.

## Issues Encountered
- **Acceptance-criteria grep imprecision (not a functionality gap):** Task 3's acceptance criterion `grep -c 'verifier.tracing' cmd/tide-langgraph-verifier/Dockerfile` returns 1 cannot be satisfied exactly as written once both the required COPY line (`cmd/tide-langgraph-verifier/verifier/tracing.py`) and the required smoke-test import (`verifier.tracing`) are present — unescaped `.` in the grep pattern matches the `/` in the COPY line's path too, so the count is inherently 2 once both required lines exist. Verified via `grep -n` that the two matches are exactly the COPY line and the smoke-test RUN line (no accidental third mention); the `tracing.py`-specific and `redact.py`-specific grep checks (which don't have this wildcard collision) both return exactly 1 as specified. Functional behavior (COPY + import guard) is fully correct and docker-build-verified.

## User Setup Required

None - no external service configuration required. Live OTLP export wiring (manager forwarding `OTEL_EXPORTER_OTLP_ENDPOINT`/headers-secret onto the verifier Job, D-11) and the SC3 live-Phoenix proof are out of this plan's scope (later plans in this phase per the wave sequencing).

## Next Phase Readiness
- `verifier/tracing.py` + `verifier/redact.py` are ready to be imported by whichever later plan wires `podjob.BuildOptions`' OTLP fields and calls `tracing.setup()` with a real cluster endpoint (Pitfall 5's plumbing gap is unchanged by this plan — `OTEL_EXPORTER_OTLP_ENDPOINT` is read from pod env but nothing yet sets it on the verifier Job).
- The shared golden fixture and Go/Python consumer tests are a durable regression guard: any future change to `redactTruncate`/`truncateHeadTail`/`redact.String` that changes output shape will trip both language's test suites before landing.
- `SUPPORTED_VENDOR = "langgraph"` sentinel in `__main__.py` is deliberately untouched — confirmed via acceptance-criteria grep — reserved for 54-03's atomic vendor-resolution commit.
- No blockers for downstream plans in this phase.

---
*Phase: 54-runtime-selection-foundation-observability-gap-closure*
*Completed: 2026-07-21*

## Self-Check: PASSED

All 11 created/modified files confirmed present on disk; all 4 task/metadata commit hashes (`275dd24d`, `7b0157d9`, `8af47007`, `312787e3`) confirmed in git log.
