# Phase 60 — Deferred Items

## Plan 60-01: pre-existing `make lint` goconst failure (out of scope)

**Finding:** `make lint` fails with:
```
internal/controller/span_emission.go:208:10: string `executor` has 3 occurrences, make it a constant (goconst)
```

**Verified pre-existing, unrelated to plan 60-01's diff:**
- `git diff a10a65f6..HEAD -- internal/controller/task_controller.go internal/controller/tidepool.go internal/controller/git_writer.go` (the three files plan 60-01 modified) shows ZERO new `"executor"` string-literal additions in non-test code.
- The literal `"executor"` appears as a real (non-comment, non-test) Go string
  in at least 8 locations across 7 different packages, none touched by this
  plan: `internal/controller/span_emission.go:208`,
  `internal/controller/task_controller.go:2616` (pre-existing, unchanged by
  this plan), `pkg/dispatch/envelope.go:283`, `cmd/manager/main.go:461`,
  `cmd/stub-subagent/main.go:153,835`, `internal/dispatch/podjob/jobspec.go:430`,
  `internal/dispatch/podjob/caps.go:36`.
- `.golangci.yml`'s goconst config already excludes `_test\.go` paths — the
  two new `"executor"` literals plan 60-01's Task 2 test adds
  (`task_controller_extracted_test.go:781-782`) are correctly excluded and
  do not contribute to this finding.

**Why not fixed in-plan:** a proper fix (extracting a shared constant) spans
7 unrelated packages this plan's `files_modified` list never named
(`internal/dispatch/podjob`, `internal/pool`, `cmd/manager`,
`cmd/stub-subagent`, `pkg/dispatch`) — out of scope per the executor's scope
boundary ("only auto-fix issues directly caused by the current task's
changes"). Recommend a follow-up quick task or phase-60 gap plan that
introduces one shared `RoleExecutor` (or similar) constant and updates all
~8 call sites in one commit.

**Impact on this plan's own verification:** every task-level `<verify>`
automated check for plan 60-01 passes (Tasks 1-3, confirmed individually).
The plan-level `<verification>` block's `make lint` line is the only
failing item, and it fails for a reason wholly outside this plan's diff.

## Pre-existing, out-of-scope build failure (60-03)

`go build ./...` at the repo root fails on `cmd/tide-demo-init/main.go:112:12: pattern
all:fixture: no matching files found` — a `go:embed all:fixture` directive whose
`fixture/` directory is absent from this worktree checkout. Confirmed pre-existing and
unrelated to plan 60-03's diff:

- `cmd/tide-demo-init/main.go` was last touched by commit `25fce55c` ("fix(15): enable
  anonymous http receive-pack on the demo git server"), unrelated to Phase 60.
- Plan 60-03 touches only `internal/subagent/common/{prompt_templates.go,templates/system_shadow_executor.tmpl}`
  and `internal/systemloop/{evaluator_prompt.go,evaluator_prompt_test.go}`.
- Scoped build (`go build ./internal/... ./api/... ./pkg/...`) succeeds cleanly (exit 0),
  satisfying this plan's own task-level `go build ./internal/...` verification.

Not fixed per the executor's scope boundary (out-of-scope discovery, pre-existing in an
unrelated file). Left for the phase's overall `<verification>` step or a future plan to
address if it blocks a full `go build ./...` gate.

## Pre-existing envtest infra gap (60-03)

`go test ./internal/systemloop/...` (the Ginkgo `TestSystemloop` suite, distinct from the
plain `go test` `TestRenderExecutorShadowFloorPrompt` this plan adds) fails its
`BeforeSuite` with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory`
— the envtest binary bundle is not installed in this sandbox/worktree. Confirmed
unrelated to plan 60-03's diff (the plain, non-Ginkgo
`TestRenderExecutorShadowFloorPrompt` this plan adds passes standalone via
`go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt`). Not
fixed — installing envtest binaries is an environment-provisioning concern outside this
plan's file scope.
