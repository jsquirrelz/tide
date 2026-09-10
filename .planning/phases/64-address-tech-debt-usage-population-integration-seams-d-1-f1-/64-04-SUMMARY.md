---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1
plan: 04
subsystem: infra
tags: [pricing, langgraph, envelope, usage-tracking, golden-fixture, python-go-parity]

# Dependency graph
requires:
  - phase: 63-multi-provider-endgame-cli-deprecation-decision
    provides: internal/pricing (relocated Go price tables, PROV-04) and the LangGraph-only dispatch surface this plan ports pricing onto
provides:
  - internal/pricing.Vendors() — authoritative sorted vendor enumeration
  - internal/pricing/testdata/pricing_table_golden.json — Go-emitted, drift-guarded cross-language price-table golden
  - cmd/tide-langgraph-verifier/verifier/pricing.py — in-pod cost/cache-savings/build_usage plus TIDE_PRICING_OVERRIDES_JSON merge
affects: [64-05-usage-population-envelope-wiring]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Go-emitted golden with an -update regeneration flag, read by both go test and pytest, extending pkg/dispatch/testdata's one-golden convention to a compiled-table (not hand-authored-fixture) source"
    - "In-pod Python port of a Go-stdlib-only package, pinned by a golden in both directions, mirroring envelope.py's existing wire-shape porting convention"

key-files:
  created:
    - internal/pricing/testdata/pricing_table_golden.json
    - internal/pricing/testdata/README.md
    - cmd/tide-langgraph-verifier/verifier/pricing.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py
  modified:
    - internal/pricing/pricing.go
    - internal/pricing/pricing_test.go
    - cmd/tide-langgraph-verifier/verifier/tests/conftest.py
    - cmd/tide-langgraph-verifier/Dockerfile

key-decisions:
  - "DEC-1 (locked at plan authoring, not re-litigated during execution): cost is computed IN THE POD from a hand-ported verifier/pricing.py, pinned by a new Go-emitted golden — not a Go-side recompute decorator, not a runtime-loaded generated data file."
  - "Price representation in Python is a plain dict with the golden's own lowerCamelCase keys (inputCentsPerMTok etc.), not a dataclass mirroring ModelPrice's untagged Go field names — makes the golden-parity comparison a direct dict equality, no translation layer."
  - "effective_table validates the WHOLE overrides document before merging any of it, so one bad model entry rejects the entire document rather than partially applying — matches pkg/dispatch.ParsePricingOverrides' all-or-nothing validation semantics."

requirements-completed: [D-1]

# Metrics
duration: ~35min
completed: 2026-08-13
---

# Phase 64 Plan 04: Price-Table Golden + In-Pod Cost Computation Summary

**Go-emitted cross-language price-table golden plus a hand-ported `verifier/pricing.py` giving the LangGraph image in-pod cost computation, cache-savings, and a working `TIDE_PRICING_OVERRIDES_JSON` transport for the first time since the CLI runtime was removed.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-08-13 (session start, before first commit ~09:52 local)
- **Completed:** 2026-08-13T14:02:15Z
- **Tasks:** 3
- **Files modified:** 8 (4 created, 4 modified)

## Accomplishments
- `internal/pricing.Vendors()` is now the single authoritative vendor enumeration, and a new Go-emitted golden (`internal/pricing/testdata/pricing_table_golden.json`) pins every compiled price row, conservative tier, and the cache-write multiplier — regenerable via `-update`, drift-tested in both directions.
- `cmd/tide-langgraph-verifier/verifier/pricing.py` is a field-for-field Python port of `internal/pricing/pricing.go`'s tables and formulas (`table`, `lookup`, `cost`, `cache_savings`, `build_usage`), proven row-for-row against the shared golden — the LangGraph image can now compute `estimatedCostCents` for any supported vendor/model without importing the Go-only package.
- `TIDE_PRICING_OVERRIDES_JSON` — stamped on the dispatch pod since Phase 14 but silently ignored since the CLI runtime's removal in Phase 63 — is honored again via `effective_table()`, with fail-loud, all-or-nothing validation matching `pkg/dispatch.ParsePricingOverrides`.

## Task Commits

Each task was committed atomically:

1. **Task 1: Go-emitted price-table golden plus vendor enumeration (D-1)** - `599efabc` (feat)
2. **Task 2: Port the price table and cost formulas into verifier/pricing.py (D-1)** - `6eca76e5` (feat)
3. **Task 3: Honor TIDE_PRICING_OVERRIDES_JSON in-pod (D-1)** - `bc04751b` (feat)

_All three tasks were TDD (RED confirmed via a real test run before implementation, GREEN confirmed after; no separate refactor commit was needed)._

## Files Created/Modified
- `internal/pricing/pricing.go` - added `Vendors() []string`, the compiled vendor enumeration; no price value or lookup semantics changed
- `internal/pricing/pricing_test.go` - `TestPricingTableGolden_MatchesCompiledTables` (with `-update` regeneration flag) and `TestVendors_CoversEveryCompiledTable`
- `internal/pricing/testdata/pricing_table_golden.json` - the Go-emitted cross-language golden (schemaVersion, cacheWriteMult pair, globalConservativeTier, per-vendor conservativeTier + models)
- `internal/pricing/testdata/README.md` - documents the fixture and the three-way (Go table + golden + pricing.py) same-commit rule
- `cmd/tide-langgraph-verifier/verifier/pricing.py` - the hand-ported price tables, `table`/`conservative_tier`/`lookup`/`cost`/`cache_savings`/`build_usage`/`effective_table`
- `cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py` - 29 tests: golden parity, table/lookup/cost/cache_savings/build_usage behavior, and 9 `TIDE_PRICING_OVERRIDES_JSON` override tests
- `cmd/tide-langgraph-verifier/verifier/tests/conftest.py` - `PRICING_TABLE_GOLDEN_FIXTURE` path constant
- `cmd/tide-langgraph-verifier/Dockerfile` - `pricing.py` added to the per-file COPY list and the build-time import guard, same commit as the module (Task 2)

## Decisions Made
- Followed the plan's locked DEC-1 exactly: in-pod cost computation via a hand-ported price table, not a Go-side recompute or a runtime-loaded generated file. No re-litigation was needed during execution.
- Chose a plain-dict `Price` representation in Python (golden's own JSON keys) over a dataclass mirroring `ModelPrice`'s Go field names, so the golden-parity test is a direct dict comparison with zero translation code to keep in sync.
- `effective_table`'s invalid-override path never raises (catches broadly and falls back to the compiled table) because the plan explicitly calls out that this code runs inside the terminal write path, where an exception would cost the dispatch its envelope.

## Deviations from Plan

None - plan executed exactly as written. No Rule 1/2/3/4 auto-fixes were needed; all three tasks' acceptance criteria were met on the first implementation pass.

## Issues Encountered
- Docker was not available in this execution environment (`docker info` failed), so the plan's overall `<verification>` criterion `make docker-build-langgraph-verifier succeeds` could not be run directly. As a proxy, the exact `python -c "import ..."` command from the Dockerfile's build-time import guard (including the new `verifier.pricing` import) was run locally against the venv with `PYTHONPATH` set to mirror the image's layout, from `cwd=/` as the guard itself does — it succeeded, confirming the import chain resolves. The actual container build should still be run as part of this phase's overall verification (or CI) before the image is shipped; flagging this as a should-verify item rather than treating it as covered.
- `go build ./...` reports a pre-existing, unrelated failure (`cmd/tide-demo-init/main.go:112: pattern all:fixture: no matching files found`), confirmed via `git log` to predate this plan by many commits (Phase 15) and untouched by this diff. `go build ./internal/pricing/...` and `go vet ./internal/pricing/...` are both clean.

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- `verifier/pricing.py`'s `build_usage()` is ready to be wired into `agent.py`'s multi-round usage aggregation and `envelope.py`'s `write_envelope_out`/`write_termination_stub` call sites — that wiring is explicitly plan 64-05's scope (D-1's second half), not this plan's.
- The raw-usage dict shape `build_usage` consumes (`input_tokens`, `output_tokens`, `cache_read_tokens`, `cache_creation_tokens`, `iterations`) matches the flattened LangChain `UsageMetadata` contract this plan's `<interfaces>` block and 64-05 share — no interface renegotiation needed at handoff.
- No blockers. The one open item is a should-verify, not a blocker: run `make docker-build-langgraph-verifier` in an environment with Docker available (this plan's local proxy check passed but is not a substitute for a real image build).

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1*
*Completed: 2026-08-13*

## Self-Check: PASSED

All 8 created/modified files confirmed present on disk (internal/pricing/pricing.go,
internal/pricing/pricing_test.go, internal/pricing/testdata/pricing_table_golden.json,
internal/pricing/testdata/README.md, cmd/tide-langgraph-verifier/verifier/pricing.py,
cmd/tide-langgraph-verifier/verifier/tests/test_pricing.py,
cmd/tide-langgraph-verifier/verifier/tests/conftest.py, cmd/tide-langgraph-verifier/Dockerfile).
All 4 commits (`599efabc`, `6eca76e5`, `bc04751b`, `a70247b4`) confirmed present via
`git log --oneline --all`.
