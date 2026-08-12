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
- **RESOLVED by gap-closure plan 63-14 (2026-08-12).** Root-caused with
  captured evidence (hack/scripts/test-verifier-readonly.sh probes (f)/(g)):
  `__main__._run_commands_out_of_band` and `tools.run_gate_command` both ran
  the gate command with `cwd=worktree_dir` DIRECTLY inside the pod's
  read-only `/workspace` mount (`internal/dispatch/podjob/jobspec.go`'s
  `opts.ReadOnly` variant). For the conformance fixture's single-`package
  main` module, `go build ./...` writes its output binary into cwd, which
  fails `EROFS`: `open <module>: read-only file system` — CONFIRMED the
  original read-only-cwd hypothesis exactly, live, via probe (g) against the
  pre-fix image (`exit_code=1`, the identical error probe (f) reproduces
  directly). Phase 60 WR-01 had already fixed this exact defect class for
  ONE call site (`executor_evidence._run_gate_command_against_sibling`, the
  executor-floor evaluation path) but never generalized it to the Task-loop
  verifier's own gate path — this plan closes that gap. Fix: the
  staged-copy-run-cleanup body is now ONE shared implementation
  (`tools.run_command_in_staged_copy` + `tools._ensure_owner_writable`),
  used by all three gate-running call sites
  (`executor_evidence._run_gate_command_against_sibling`,
  `tools.run_gate_command`, `__main__._run_commands_out_of_band`). Probe (g)
  now returns `exit_code=0` against the same read-only mount. This was the
  cause of LEG 3's branch (real, confirmed via direct PVC/bare-repo
  inspection) never being pushed to the remote — the Task loop never
  reached `Succeeded`.
