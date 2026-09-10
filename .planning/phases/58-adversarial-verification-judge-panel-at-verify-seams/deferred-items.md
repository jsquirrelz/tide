# Phase 58 — Deferred Items

Out-of-scope findings surfaced while executing plan 58-03, logged per the
executor's scope-boundary rule (only auto-fix issues directly caused by the
current task's own changes; pre-existing failures in unrelated files are
logged here, not fixed).

## 1. Pre-existing `goconst` lint finding — `internal/subagent/anthropic/subagent.go:465`

`make lint` (the full-repo `tide-lint` multichecker) reports:

```
internal/subagent/anthropic/subagent.go:465:16: string `planner` has 6 occurrences, make it a constant (goconst)
	if in.Role == "planner" {
```

Confirmed pre-existing and unrelated to plan 58-03's diff:
- `git diff --stat be0b868b HEAD -- internal/subagent/anthropic/subagent.go` is
  empty — this file is untouched by any of 58-03's four commits.
- Reproduced independently via the pre-built `bin/golangci-lint` binary run
  directly against `./internal/subagent/anthropic/...` alone, so it is not an
  artifact of `make lint`'s custom `tide-lint` wrapper.
- The file is disjoint from plan 58-03's declared and actual file set
  (`internal/controller/dispatch_helpers.go`, `internal/controller/task_controller.go`,
  `internal/controller/task_verify_dispatch_test.go`,
  `internal/dispatch/podjob/jobspec.go`, `internal/dispatch/podjob/jobspec_test.go`).

Not fixed (out of scope). `golangci-lint run ./internal/controller/... ./internal/dispatch/podjob/...`
(the packages 58-03 actually touches) is 0 issues.

## 2. Pre-existing `project_boundary_push` envtest flake

`go test ./internal/controller/...` (full package, no focus filter) fails
non-deterministically at:

```
project_boundary_push_test.go:685 — "ProjectReconciler — boundary-push bounded
auto-retry (debug #13b) / Test 9: succeeded Job already stamped with the FULL
cumulative map → terminal success, no re-dispatch"
Timed out after 5.001s waiting for a ConditionStatus to flip False -> True.
```

Reproduced twice across two independent full-package runs (325/326 and
325/326 passed both times, same single spec failing both times). Confirmed
pre-existing and already tracked, not introduced by this plan:
- `.planning/PROJECT.md`'s Phase 57.1 close note (dated 2026-08-01, the
  session immediately before Phase 58 started) explicitly lists "the tracked
  `project_boundary_push` envtest flake" among carried-forward deferred items.
- `git diff --stat be0b868b HEAD -- internal/controller/project_boundary_push.go internal/controller/project_boundary_push_test.go`
  is empty — neither file is touched by plan 58-03.

Not fixed (out of scope, pre-existing, already tracked). The plan's own
`--ginkgo.focus 'VerifierDispatch|VerifyPanelDispatch'` target (10/10 specs)
and the full package run minus this one unrelated spec are both green.

## 3. Verify-dispatch Findings never reach `Task.Status.LoopStatus.LastEvaluation` in a live cluster (pre-existing, Phase 51 architecture)

Discovered while authoring plan 58-05's live K=3 kind spec
(`verify_panel_ceiling_test.go`). `internal/dispatch/podjob.PodStatusEnvelopeReader.
ReadVerifierOut`/`ReadVerifierPanelOut` read a verifier Job's verdict from the
terminated Pod's `status.containerStatuses[].state.terminated.message` ONLY —
the manager has no cross-namespace PVC mount to read a verifier's real
`out.json` directly (the same size×locality architecture that keeps
`ChildCRDs`/`Result` off the termination message too). The termination
message carries only the tiny `pkg/dispatch.TerminationStub`
(`GateDecision` string + `FindingsCount`/`HighSeverityCount` as bounded
integers) — never the `Findings[]` array. Both readers' stub-graft
(`out.Verdict = &GateDecision{Verdict: ..., Summary: "verdict relayed via
termination stub (N findings, M high-severity; full GateDecision on the
namespace-local PVC)"}`) reconstructs `Verdict` + a human-readable `Summary`
but leaves `Findings` nil.

Consequence, confirmed by direct code trace (not fixed, not re-derived from
assumption): `internal/controller/task_controller.go`'s `applyLoopStatus`
computes `EvaluationSummary.FindingsCount` as `len(out.Verdict.Findings)` —
which is always 0 for a LIVE (real-Pod) verify dispatch, K=1 or K>1,
regardless of what a real verifier or the 58-05 stub actually reported.
`reduceGateDecisions`' Findings-union behavior (Pitfall 3) is real and
already unit-tested at the Go level (58-01, in-hand `GateDecision` values),
but is unobservable from `Task.Status` in a live cluster — the per-seat
counts only survive as free text inside the reconstructed `Summary` string
of a NON-panel path's condition message, and are dropped entirely once
`reduceGateDecisions`/`unionFindings` run over K decisions that each already
carry zero `Findings`.

Not fixed here: the fix would touch `internal/dispatch/podjob/backend.go`
and/or `internal/controller/task_controller.go`'s `applyLoopStatus`, neither
of which is in plan 58-05's `files_modified` (that surface belongs to the
already-landed 58-02/58-03/58-04). `verify_panel_ceiling_test.go` instead
asserts per-seat `FindingsCount`/`HighSeverityCount`/`GateDecision` by
reading each seat Pod's OWN termination message directly (bypassing the
lossy graft), and asserts the Task-CRD-level reduced `Decision` separately
— the two halves that ARE live-observable. A future plan wanting
`Task.Status.LoopStatus.LastEvaluation.FindingsCount` to be non-zero live
would need to plumb `TerminationStub.FindingsCount`/`HighSeverityCount`
through the stub-graft (e.g. onto `EvaluationSummary` directly, bypassing
the `len(Findings)` computation) rather than relying on `Findings` surviving
the termination-message round-trip.

## 4. Verifier image lacks a Go toolchain (operator-tracked, 58-06 lap 2)

Live 58-06 evidence (`58-06-billable-panel-proof/RESULT.md`, Lap 2): every
real verifier seat running a Go-based `run_gate_command` hits a
deterministic `exit 127` inside `tide-langgraph-verifier` — the image ships
no Go toolchain. Pre-existing (not panel-specific; any single-verifier
gate command written in Go has the same ceiling); the K=3 panel still
converged because seats judge on `git_read` + findings, but gate-command
fidelity inside the verifier image is capped until the image grows the
toolchain (or gate commands run in a sidecar/executor-image context).
Operator explicitly routed this for follow-up at the 58-06 sign-off
(2026-08-01).

## 5. 8¢ budget-rollup gap on exhausted-attempt Failed terminal (operator-tracked, 58-06 lap 2)

Live 58-06 evidence (Lap 2): `Project.Status.Budget.costSpentCents`
recorded 125¢ vs 133¢ ground truth — the missing 8¢ is the final
exhausted-attempt's spend, dropped at the `Failed` terminal after repair
iterations exhausted. DISTINCT from lap 1's root cause (stale-envelope
`ReadOut`, root-fixed at `ad8f91af` and re-proven live in lap 2): this gap
is on the terminal path where the last attempt's usage never reaches
`RollUpUsage`. Needs its own trace through the exhaustion terminal in
`internal/controller/task_controller.go`. Operator explicitly routed this
for follow-up at the 58-06 sign-off (2026-08-01).
