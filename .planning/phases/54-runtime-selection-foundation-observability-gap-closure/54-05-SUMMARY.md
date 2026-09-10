---
phase: 54-runtime-selection-foundation-observability-gap-closure
plan: 05
subsystem: observability
tags: [langgraph, opentelemetry, openinference, phoenix, traceparent, redaction, verifier]

# Dependency graph
requires:
  - phase: 54-01
    provides: generalized vendor resolution (D-02 default vendor path)
  - phase: 54-02
    provides: LangGraph SelfInstruments + TraceContextTextMapPropagator extraction
  - phase: 54-03
    provides: atomic vendor flip (manager+image pair from one commit)
  - phase: 54-04
    provides: OTLP endpoint/headers wiring at all 3 verifier dispatch sites
provides:
  - Live billable proof that native OpenInference/LangChain spans export from a real verifier dispatch to self-hosted Phoenix (SelfInstruments zero-spans gap closed)
  - Root-cause fix for a real defect the live proof surfaced (verifier Job TraceParent never stamped at any of the 3 dispatch sites)
  - Live confirmation of correct W3C TRACEPARENT parenting and coarse/native span sibling structure
  - Live confirmation of D-10 redaction (planted secret -> [REDACTED]) on the shipped path, not just unit tests
  - A2 (span mutability) and A3 (context inheritance) research assumptions settled by observation
affects: [55, 56, phase-54-verification, future-observability-work]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Verifier Job TraceParent resolution mirrors each dispatch site's own coarse-evaluator-span parent resolution (task_controller.go PlanTraceSpanID, plan_controller.go PhaseTraceSpanID, level_verify.go target.ParentSpanID) - keeps native spans and the coarse evaluator span as true siblings"
    - "Live-proof-before-signoff: SC3 required an actual billable kind+Phoenix dispatch, not inference from unit tests - caught a defect zero unit test caught (all unit tests were green)"

key-files:
  created:
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/EVIDENCE.md
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/defect-found-and-fixed.md
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/span-tree-summary.txt
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/phoenix-trace-spans.json
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/redaction-proof.txt
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/env-var-and-vendor-checks.txt
    - .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/verifier-pod-log-run3.txt
    - internal/controller/task_verify_dispatch_test.go
  modified:
    - internal/controller/task_controller.go
    - internal/controller/plan_controller.go
    - internal/controller/level_verify.go

key-decisions:
  - "Planted the dummy secret inside the candidate worktree's proof.go (read via the verifier's git_read investigation step) rather than a README, after Runs 1/2 showed the model's own chosen investigation path never read the README - a genuine finding about where to plant secrets for this prompt/tool shape"
  - "Cluster torn down after operator sign-off per plan's default verification direction (no explicit keep-it instruction given)"

patterns-established:
  - "Live-proof checkpoints for observability wiring: a green unit-test suite is necessary but not sufficient - the TraceParent omission passed every unit test and static gate in Task 1 and was only caught by an actual dispatch"

requirements-completed: [OBS-05, MIG-03]

# Metrics
duration: 3h40m
completed: 2026-07-22
---

# Phase 54 Plan 05: SC3 Live Proof Evidence Summary

**Live billable LangGraph verifier dispatch on kind+self-hosted-Phoenix proved native OpenInference spans export correctly, and surfaced+fixed a real TraceParent-stamping bug that all prior unit tests missed.**

## Performance

- **Duration:** ~3h40m (Task 1 pre-flight through Task 3 sign-off)
- **Started:** 2026-07-21T22:00:00Z (approx, pre-flight gate suite)
- **Completed:** 2026-07-21T23:59:00Z
- **Tasks:** 3 (pre-flight, live proof + fix, operator sign-off)
- **Files modified:** 11 (3 controller files + 1 new test + 7 evidence artifacts)

## Accomplishments
- Closed the SelfInstruments zero-spans gap: a real verifier dispatch on kind now produces native `LangGraph`/`ChatAnthropic`/tool-call spans visible in Phoenix with populated `llm.*` OpenInference attributes
- Found and root-fixed a real defect live: `dispatchVerifier`, the plan-check verifier dispatch, and `level_verify.go`'s shared phase/milestone/project verifier dispatch never stamped `TraceParent` on the verifier Job — Plan 54-04 wired `OTLPEndpoint`/`OTLPHeadersSecret` at all 3 sites but missed `TraceParent`, so native spans landed as orphan trace roots
- Live-confirmed correct W3C parenting and sibling structure (coarse evaluator span + native `LangGraph` root span share one parent, never nested, never duplicated) across two post-fix dispatches
- Live-confirmed D-10 redaction on the shipped path: a planted fake Anthropic key was read by the verifier's own investigation and rendered `[REDACTED]` in Phoenix span content — 29 redacted occurrences, zero raw leaks across the full span export
- Settled A2 (span mutability — `RedactingOTLPSpanExporter._sanitize_span` builds a new `ReadableSpan`) and A3 (context inheritance — extracted parent context correctly threads through 10+ tool/model turns) by direct observation, not inference
- Operator reviewed the live evidence directly in Phoenix (trace `5da7208961164ec6857973d103523168`) and signed off: SC3 CLOSED

## Task Commits

Each task was committed atomically:

1. **Task 1: Pre-flight — full static gate suite + image builds** - verification-only, no commit (all gates green: `make test`, `make test-langgraph-verifier`, `make verify-langgraph-pins`, `make lint`, `make manifests generate` zero-diff)
2. **Task 2 (fix): Stamp verifier Job TraceParent at all 3 dispatch sites** - `e316b2b4` (fix) — auto-fixed live-discovered defect before continuing the proof
3. **Task 2: Live billable proof — kind + Phoenix + instrumented dispatch + evidence capture** - `738501b5` (docs)
4. **Task 3: Operator sign-off on the SC3 live proof** - this commit (docs) — sign-off recorded below, no code change

**Plan metadata:** this commit (docs: complete plan)

## Files Created/Modified
- `internal/controller/task_controller.go` - `dispatchVerifier` now reads the Task's Plan `Status.PlanTraceSpanID` and stamps it as `TraceParent`
- `internal/controller/plan_controller.go` - plan-check verifier dispatch now reads the Plan's Phase `Status.PhaseTraceSpanID`
- `internal/controller/level_verify.go` - shared phase/milestone/project verifier dispatch now reuses the caller-resolved `target.ParentSpanID`
- `internal/controller/task_verify_dispatch_test.go` - new regression test asserting the verifier Job's `TRACEPARENT` env matches `traceparentForLevel(project, seededSpanID, true)`
- `.planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/` - 7-file live-proof evidence directory (EVIDENCE.md index, defect writeup, span-tree summary, raw Phoenix API export, redaction proof, env/vendor checks, verifier pod log)

## Decisions Made
- Planted the dummy secret inside `proof.go` (read via the verifier's own `git_read` investigation step) rather than a README, after Runs 1/2 showed the agent's chosen investigation path never touched the README — this is a genuine finding worth carrying forward: secret-redaction probes must be placed where the target prompt/tool shape will actually read them, not wherever is most convenient to author
- Cluster torn down after operator sign-off, per the plan's default verification direction ("Cluster teardown AFTER approval ... never let a second heavy cluster coexist on this VM") — the operator's "approved" carried no explicit keep-it instruction

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Verifier Job TraceParent never stamped at any of the 3 dispatch sites**
- **Found during:** Task 2, first live dispatch (`proof-task-green`)
- **Issue:** Plan 54-04 wired `OTLPEndpoint`/`OTLPHeadersSecret` into the verifier `podjob.BuildOptions` at all 3 dispatch sites (task-level, plan-check, shared phase/milestone/project) but never added `TraceParent`, unlike every executor/planner/reporter dispatch site. Without `TRACEPARENT`, the verifier's `tracing.py setup()` never extracts/attaches the parent context, so `LangChainInstrumentor` created every native span under a fresh, self-generated trace root — spans that were internally correct but disconnected from the dispatch tree they belonged to. Silent: no error, no crash, just orphaned. All unit tests were green; only the live dispatch surfaced it.
- **Fix:** Added the same parent-span resolution each site's own coarse-evaluator-span emission already performs (`emitEvaluatorSpanForVerifier`, `emitPlanEvaluatorSpan`, `target.ParentSpanID`) to the dispatch-time `BuildOptions` literal at all 3 sites, threaded through the existing `traceparentForLevel` helper. Degrades gracefully to empty `TraceParent` when the parent level has no persisted span yet, matching pre-existing behavior everywhere else.
- **Files modified:** `internal/controller/task_controller.go`, `internal/controller/plan_controller.go`, `internal/controller/level_verify.go`, `internal/controller/task_verify_dispatch_test.go` (new regression test)
- **Verification:** `go build ./...`, `go vet ./internal/controller/...`, `gofmt -l` all clean; new test asserts the exact `TRACEPARENT` value; full `internal/controller` package green; live re-proof (Runs 2 and 3) confirms correct sibling parenting under a seeded Plan span with the deterministic project TraceID intact. Full root-cause detail: `54-SC3-evidence/defect-found-and-fixed.md`.
- **Committed in:** `e316b2b4`

---

**Total deviations:** 1 auto-fixed (1 bug — Rule 1)
**Impact on plan:** The fix was essential — without it, SC3's must-have truth #2 (correct TRACEPARENT parenting) would have failed outright. No scope creep; fix stayed within the 3 verifier dispatch sites Plan 54-04 had already touched.

## Issues Encountered
- Run 1 and Run 2's secret placement (README) was never read by the verifier's own investigation path, producing a false negative for the redaction check until the secret was moved into `proof.go` for Run 3 — not a code defect, a test-fixture placement issue, resolved within Task 2 before evidence capture.

## Operator Sign-off Record

**Status: APPROVED.**

The operator directly verified the live evidence in Phoenix (not just this evidence directory) and confirmed:
- Native LangGraph spans present in dispatch trace `5da7208961164ec6857973d103523168`
- Correctly parented, with the `tide.dispatch.task.verify` EVALUATOR span (`dc287a5008564888`) as sibling
- `evaluation.result` = APPROVED
- Planted secret rendered as `[REDACTED]` in the `ChatAnthropic` span `5c214b4def943b51`, message 7
- Independently confirmed via a live Phoenix API query: 5 `[REDACTED]` hits, 0 real-key patterns

Evidence directory reviewed: `.planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-SC3-evidence/` (index: `EVIDENCE.md`).

**SC3 CLOSED.** All five must-have truths PASSED. A2/A3 research assumptions settled by observation.

## Cluster Disposition

Per the plan's default verification direction, the `tide-test` kind cluster (and its Phoenix port-forward) was torn down after sign-off — no keep-it instruction was given. See commit history for the teardown step; no further cluster-side artifacts exist beyond what is captured in `54-SC3-evidence/`.

## User Setup Required

None - no external service configuration required. (Real Anthropic key usage was scoped to this plan's live proof only, sourced from `~/.tide/anthropic.key`, outside the repo.)

## Next Phase Readiness
- SC3 is closed; the observability gap-closure phase (54) now has a live-proven shipped path for native LangGraph spans, correct trace parenting, and redaction
- The TraceParent fix is a durable correctness improvement that benefits every future verifier dispatch (task, plan-check, and shared phase/milestone/project), not just this proof
- No blockers for downstream phases; phase 54 verification can proceed with this evidence attached

---
*Phase: 54-runtime-selection-foundation-observability-gap-closure*
*Completed: 2026-07-22*

## Self-Check: PASSED

- FOUND: commit `f17c56d1` (sign-off record)
- FOUND: commit `e316b2b4` (TraceParent fix)
- FOUND: commit `738501b5` (evidence capture)
- FOUND: `54-05-SUMMARY.md`
- FOUND: `internal/controller/task_verify_dispatch_test.go`
