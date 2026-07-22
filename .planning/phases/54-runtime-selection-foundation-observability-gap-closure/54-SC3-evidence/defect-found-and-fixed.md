# SC3 live-proof defect: verifier Job TRACEPARENT never stamped

## What the live proof surfaced

Task 2's FIRST live dispatch (`proof-task-green`, task UID
`74c6623f-9e3e-473e-8b25-132e15ff151b`) produced a verifier Job whose
`subagent` container carried NO `TRACEPARENT` env var at all. Its coarse
evaluator span (`tide.dispatch.task.verify`, id `16e4944c7769bd03`) and its
Task AGENT span (`16546c3c7132d2c0`) both landed in Phoenix as **orphan trace
roots** — exactly must-have truth #2's failure mode ("not orphan roots").

This is precisely the "wired but never ran the shipped path" defect class
named in PROJECT.md's v1.0.10 binding constraints (Phase 22 stale embed,
Phase 51 nil-verdict relay, Phase 52 DEFECT-B/C) — the live proof exists to
catch exactly this.

## Root cause

`dispatchVerifier` (`internal/controller/task_controller.go`) built its
`podjob.BuildOptions` literal for the verifier Job WITHOUT a `TraceParent`
field — unlike every other dispatch site in the codebase (executor, planner,
reporter), which all set `TraceParent: traceparentForLevel(...)`. Plan
54-04's D-11 OTLP wiring added `OTLPEndpoint`/`OTLPHeadersSecret` to all
three verifier dispatch sites but never added `TraceParent` to any of them —
a systemic omission across:

- `internal/controller/task_controller.go` — `dispatchVerifier` (Task-level)
- `internal/controller/plan_controller.go` — plan-check verifier dispatch
- `internal/controller/level_verify.go` — the shared phase/milestone/project
  verifier dispatch (`dispatchLevelVerifier`)

Without `TRACEPARENT`, `verifier/tracing.py`'s `setup()` never calls
`TraceContextTextMapPropagator().extract()` / `otel_context.attach()`
(`cmd/tide-langgraph-verifier/verifier/tracing.py:171-174`), so
`LangChainInstrumentor` creates every native span under a FRESH,
self-generated trace root instead of parenting under the manager's dispatch
tree — spans that are real, correctly structured internally, but
disconnected from the run they belong to (silently, no error, no crash —
the same "no error, no crash, just wrong" failure shape called out for the
`http://`-prefixed-endpoint pitfall in docs/observability.md).

## Fix

Added the SAME parent-span resolution each site's own coarse-evaluator-span
emission ALREADY performs (`emitEvaluatorSpanForVerifier`,
`emitPlanEvaluatorSpan`, and level_verify.go's pre-resolved
`target.ParentSpanID`) to the dispatch-time `BuildOptions` literal at all
three sites, so the verifier Job's `TraceParent` uses the exact same parent
the coarse span already uses — native spans and the coarse evaluator span
now land as true siblings, never orphaned, never nested:

- `task_controller.go`'s `dispatchVerifier`: fetches the Task's own Plan
  (`task.Spec.PlanRef`) and uses `parentPlan.Status.PlanTraceSpanID`.
- `plan_controller.go`'s plan-check verifier dispatch: fetches the Plan's
  own Phase (`plan.Spec.PhaseRef`) and uses `parentPh.Status.PhaseTraceSpanID`.
- `level_verify.go`'s shared phase/milestone/project verifier dispatch:
  reuses the already-resolved `target.ParentSpanID` the caller passes in.

All three degrade gracefully to an empty `TraceParent` (matching the
existing documented behavior of `traceparentForLevel`/`FormatTraceparent`)
when the parent level has no persisted span yet — exactly what RUN 1 above
demonstrates as a negative control, and exactly what every pre-existing
executor/planner/reporter dispatch site already does.

## Verification

- `go build ./...` clean; `go vet ./internal/controller/...` clean;
  `gofmt -l` clean.
- New regression test:
  `internal/controller/task_verify_dispatch_test.go` —
  `"stamps the verifier Job's TRACEPARENT from the parent Plan's persisted
  span ID (54-05 fix)"` — seeds a Plan's `PlanTraceSpanID`, drives a real
  verifier dispatch through `TaskReconciler.Reconcile`, and asserts the
  verifier Job's `TRACEPARENT` env var matches
  `traceparentForLevel(project, seededSpanID, true)` exactly. Mirrors the
  pre-existing `task_dispatch_traceparent_test.go`'s identical pattern for
  the executor-dispatch hop.
- Full `internal/controller` package: `go test ./internal/controller/...`
  green (previously-passing specs unaffected).
- Full pre-flight gate suite re-run clean after the fix: `make test`,
  `make lint`, `make manifests generate` (zero diff).
- Live re-proof (RUN 2 and RUN 3 above): manager image rebuilt from the
  fixed commit, kind-loaded, deployment rolled; a fresh Plan span was
  stamped (simulating what a real planning-descent reconcile would already
  have persisted before any Task dispatches) and TWO fresh live verifier
  dispatches both show the coarse evaluator span and the native LangGraph
  span tree correctly parented as siblings under the SAME Plan span, with
  the deterministic project TraceID intact.

This fix is committed as part of this plan's Task 2 (evidence capture);
see the plan's commit history for the exact hash.
