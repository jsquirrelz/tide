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

- **RESOLVED by gap-closure plan 63-14 (2026-08-12), confirmed LIVE.**
  Originally: plan 63-09's live conformance run discovered that the
  LangGraph unified image's ORDINARY (non-rung) plan-level planner cannot
  emit materializable Task children: `pkg/dispatch.ChildCRDSpec.SourcePath`
  (which `internal/reporter/materialize.go` copies onto the mandatory
  `Task.Spec.PromptPath`) has no LangGraph-side producer — the Python
  `ChildCRDSpec` model had no `source_path` field, and an ordinary planner
  has no worktree/file-write tool to set one via. Fix: a new model-authored
  inline `ChildCRDSpec.Prompt` field, written to a PVC prompt artifact by
  the trusted in-namespace reporter (never the model) before Create.
  Confirmed live in plan 63-14's re-lap: the ordinary planner emitted
  Task/add-salute-function with a real inline prompt, the reporter
  materialized it with `spec.promptPath` stamped to
  `prompts/<planner-uid>/add-salute-function.json`, and the Task's own
  dispatch read the prompt and committed real, correct work — see
  `test/conformance/records/anthropic.md`'s LEG 2 entry (PASS) and
  `63-14-SUMMARY.md`. `TestEnabledVendorsHaveConformanceRecord` for
  anthropic remains RED only because of a SEPARATE, newly-surfaced defect
  (the merge-conflict entry below), not this one.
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

## From plan 63-14

- **NEW, root-caused, NOT fixed (out of Task 4's declared file scope —
  `test/conformance/records/anthropic.md` only — and explicitly prohibited
  by the plan's own "do not adjust the fixture ... to manufacture a green"
  instruction).** Once plan 63-14's Tasks 1-3 fixes let BOTH of the
  conformance fixture's Tasks (`conformance-fixture-task` and the
  materialized `add-salute-function`) reach `Succeeded` in the SAME run for
  the first time, the boundary-push AND both per-Plan wave-push Jobs all
  failed identically: `tide-push: merge conflict integrating
  tide/wt-<uid> into tide/run-conformance-fixture-project-<n>`.
  Root-caused via direct bare-repo inspection
  (`git show --stat`/`git show <sha> -- main.go` against
  `envelopes/.../repo.git` through a throwaway debug Pod mounting the
  fixture's own PVC): both Tasks' commits independently add a NEW function
  immediately after `Greeting` AND insert a NEW `fmt.Println` line at the
  EXACT SAME anchor point in `func main()` — `conformance-fixture-task`'s
  seeded prompt (`hack/scripts/conformance-provider.sh` Step 5) and the
  planner's `outcomePrompt` (`hierarchy.yaml`) both independently say
  "immediately after the existing Greeting print". A 3-way git merge cannot
  reconcile two insertions at the identical line without a real conflict.
  This is NOT a regression in TIDE's push/integration mechanism —
  `tide-push` correctly detected the conflict and failed loudly rather than
  silently corrupting the run branch or force-overwriting either commit
  (the intended fail-closed behavior). It is a fixture-content collision,
  invisible until now because neither Task had ever reached `Succeeded`
  simultaneously before this plan's fixes. Blocks: LEG 3
  (executor-smoke) reaching PASS, and therefore
  `TestEnabledVendorsHaveConformanceRecord` reaching green for anthropic.
  **Recommended fix** (for a dedicated follow-up plan, NOT this one): adjust
  either prompt's insertion instruction to target a non-colliding location
  (e.g. append the new `Println` line at the END of `func main()` rather
  than "immediately after the existing Greeting print"), OR declare an
  explicit Task-level `dependsOn` in `hierarchy.yaml` serializing the two
  Tasks so their commits never race for the same base. Full evidence
  (commit SHAs, diffs, exact conflict messages) in
  `test/conformance/records/anthropic.md`'s LEG 3 entry and
  `63-14-SUMMARY.md`.
