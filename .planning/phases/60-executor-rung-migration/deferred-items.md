# Deferred Items — Phase 60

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
