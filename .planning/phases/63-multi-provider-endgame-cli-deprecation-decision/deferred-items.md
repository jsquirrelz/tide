# Deferred Items — Phase 63

Out-of-scope discoveries logged during plan execution, per the executor's
scope-boundary rule (pre-existing issues in unrelated files are logged, not
fixed).

## From plan 63-07

- **`internal/subagent/anthropic/subagent.go:471` goconst (repo-wide `make lint`)**
  — `string "planner" has 6 occurrences, make it a constant (goconst)`.
  Pre-existing at this plan's base commit (`300add98`), introduced by sibling
  plan 63-05 ("relocate price table to internal/pricing with OpenAI rows",
  commit `4c6be75c`). Zero diff from plan 63-07 touches this file
  (`git diff --stat -- internal/subagent/anthropic/subagent.go` is empty on
  this plan's branch). `./bin/golangci-lint run ./internal/controller/...
  ./internal/dispatch/podjob/... ./api/...` (every package this plan
  modifies) returns 0 issues — the plan's own `make lint` acceptance
  criterion is satisfied at that scope. The repo-wide `make lint` will not
  go green until this pre-existing finding is fixed, likely as part of
  Phase 63's CLI-deprecation removal work (D-02/D-03 — this file's package
  is slated for deletion) or a small unrelated cleanup.

## From plan 63-09

- **CRITICAL — not deferred as out-of-scope, but requires a dedicated
  follow-up plan before MIG-06 (CLI removal) can proceed safely.** Plan
  63-09's live conformance run discovered that the LangGraph unified
  image's ORDINARY (non-rung) plan-level planner cannot emit materializable
  Task children: `pkg/dispatch.ChildCRDSpec.SourcePath` (which
  `internal/reporter/materialize.go` copies onto the mandatory
  `Task.Spec.PromptPath`) has no LangGraph-side producer — the Python
  `ChildCRDSpec` model has no `source_path` field, and an ordinary planner
  has no worktree/file-write tool to set one via. Every prior "plan rung"
  proof (Phase 57/57.1) covered the RUNG-MARKED shadow-pair mechanism
  (Milestone/Phase/Plan-emission or CLI-side worktree file lifting), never
  ordinary Task-child emission via the LangGraph structured tool-call path.
  Full root cause + live evidence in `63-09-SUMMARY.md` and
  `test/conformance/records/anthropic.md`'s LEG 2 entry. Blocks: MIG-06 CLI
  removal (the CLI is currently the ONLY runtime that correctly emits Task
  children for an ordinary planner) and `TestEnabledVendorsHaveConformanceRecord`
  (now correctly RED — the D-13 gate's intended behavior).
- **Open question (not root-caused, no fix attempted):** the verifier's
  `run_gate_command` (`cmd/tide-langgraph-verifier/verifier/tools.py`) ran
  `go build ./... && grep -q 'func Conform' main.go` against the executor's
  real committed worktree and got `exit_code=1` on all 3 repair attempts,
  despite the identical source building cleanly (`go build ./...` exit 0)
  outside the sandbox. Ruled out: the code itself (confirmed correct
  locally), an empty `go.sum` (zero external deps, so no network/checksum
  fetch should be needed), and the GOCACHE/HOME-under-read-only-root wiring
  (the `/scratch` emptyDir + `HOME=/scratch`/`TMPDIR=/scratch` env override
  appear present in `internal/dispatch/podjob/jobspec.go` for the
  `opts.ReadOnly` verifier variant). Not isolated further — no access to the
  gate command's own captured stdout/stderr beyond the one-line evidence
  string. This kept the Task loop from ever reaching `Succeeded`, which is
  why LEG 3's branch (real, confirmed via direct PVC/bare-repo inspection)
  was never pushed to the remote.
