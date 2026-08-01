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
