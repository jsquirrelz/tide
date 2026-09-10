# Phase 57 — Deferred Items (out-of-scope discoveries)

## From Plan 57-04

- **`go build ./...` fails on `cmd/tide-demo-init` in a fresh worktree**: the
  package's `//go:embed all:fixture` directive requires
  `cmd/tide-demo-init/fixture/`, which is gitignored by design (comment at
  `.gitignore`: "materialized from `examples/tide-demo-fixture/` at build
  time via `go:generate`" / `make demo-fixture`). This is unrelated to any
  file `files_modified` by this plan and pre-dates it (last touched by
  commit `25fce55c`, an unrelated Phase 15 change). Scoped verification for
  this plan used `go build ./internal/... ./pkg/...` (exits 0) instead of
  the full `./...` glob. Not fixed here — out of scope per the executor's
  scope-boundary rule.
- **`go test ./internal/systemloop/...` `TestSystemloop` (the Ginkgo/envtest
  suite entry point) fails in this environment**: `unable to start control
  plane itself ... fork/exec /usr/local/kubebuilder/bin/etcd: no such file
  or directory`. `etcd`/envtest assets are not installed on this worktree's
  host. Pre-existing/environmental, unrelated to this plan's changes — the
  plain `Test*` render functions in the same package (including the new
  `TestRenderShadowFloorPrompt`) run and pass independently of the Ginkgo
  suite bootstrap. Not fixed here.

## From Plan 57-06

- **`make verify-langgraph-schema` fails**: `cmd/tide-langgraph-verifier/verifier/models/task_spec.py`
  has drifted from `config/crd/bases/tideproject.k8s_tasks.yaml`. Git
  archaeology: `verifier/models/` was last regenerated at commit `945d0654`
  (plan 57-02, "generate Pydantic child-spec models from CRD schemas"), but
  the CRD file was subsequently changed by commit `5ad5e0fe` (plan 57-03,
  "add DispatchOverride type + group-level planner Rung to
  TidepoolSpec/TaskSpec") — a sibling wave-1 plan this worktree merged in.
  The diff is exactly plan 57-03's additions (`DispatchOverride`, `Rung`,
  `SiblingOverride`, `Vendor` enum, and the `rung`/`dispatchOverride` fields
  on `TaskSpec`) missing from the committed generated models. None of plan
  57-06's `files_modified` (`agent.py`, `envelope.py`, the two test files)
  touch `config/crd/bases/` or `verifier/models/` — this is a cross-plan
  regeneration gap between 57-02/57-03, not something 57-06 introduced or
  can fix within its own scope. `make test-langgraph-verifier`,
  `make verify-langgraph-pins`, and the D-11 fail-closed-registry proof all
  pass independently of this gap. Flagging for a gap-closure plan (the
  pattern the phase has already used for cross-plan regeneration gaps, e.g.
  53-10/53-11) rather than fixing here.

  **RESOLVED at the wave-2 post-merge gate** (orchestrator, not a gap-closure
  plan): the drift was a live red gate on `main`, so it was fixed at the root
  with `make gen-langgraph-models` rather than carried forward.
  `make verify-langgraph-schema` and `make test-langgraph-verifier` (156/156)
  both pass on the regenerated tree.
## From Plan 57-07

- **`golangci-lint run ./internal/controller/...` reports one `goconst`
  finding**: `span_emission.go:206:10: string \`planner\` has 3 occurrences,
  make it a constant`. Verified pre-existing at commit `d22ff49d` (before
  any 57-07 work) via `git show d22ff49d:internal/controller/{dispatch_helpers,span_emission}.go`
  — dispatch_helpers.go already carried 2 code-level `"planner"` literals
  and span_emission.go 1, totaling 3, matching the finding exactly. Plan
  57-07 Task 2 added a 4th literal (`task_controller.go`'s
  `envIn.Role = "planner"`) but golangci-lint's reported count/location is
  byte-identical before and after (verified via `git stash`), so goconst is
  not counting the new occurrence toward this finding. Not fixed here —
  pre-existing, out of scope, and not worsened by this plan's changes.

## From Plan 57-10

- **`make lint` still reports the SAME pre-existing `goconst` finding on
  `span_emission.go:206`** (string `planner` has 3 occurrences, make it a
  constant). Re-confirmed via `git log --oneline -1 -- internal/controller/span_emission.go`
  → last touched by commit `07d50053` (an unrelated Phase 54 WR-02 fix), not
  by any 57-10 commit. None of this plan's `files_modified` touch
  `span_emission.go`. Not fixed here — pre-existing, out of scope, unchanged
  by this plan (same finding plan 57-07 already logged above).

- **`go test ./internal/controller/... -run TestControllers` intermittently
  fails one spec**: `project_boundary_push_test.go:685`, "Test 9: succeeded
  Job already stamped with the FULL cumulative map → terminal success, no
  re-dispatch" — an `Eventually` with a 5s bound timing out waiting for a
  condition status flip. This spec exercises the W-2 TidePush boundary-push
  retry state machine and never references `BuildJobSpec`,
  `EgressProxyEndpoint`, or any symbol this plan touches (verified via grep
  of the test file). This plan's only edit to `project_controller.go` is one
  additive struct-literal field in the unrelated JobKindPlanner dispatch
  path. The full `make test` run earlier in this same session (after all
  three 57-10 task commits landed) reported `internal/controller` green (`ok`,
  125.8s, 76.3% coverage); two subsequent isolated re-runs of just
  `TestControllers` both failed on this SAME spec with a tight 5s Eventually
  bound while this worktree shared the host with concurrent `make
  lint`/`make test` invocations and several other active agent worktrees —
  matching the pre-existing, already-tracked "layer-a-envtest-flakes-pr9"
  CPU-contention flake noted in STATE.md's Deferred Items. Not fixed here —
  unrelated code path, pre-existing flake class, not introduced by this plan.

## From Plan 57-13

- **`make lint` still reports the SAME pre-existing `goconst` finding on
  `span_emission.go:206`** (string `planner` has 3 occurrences) — re-confirmed
  via `git log --oneline -1 -- internal/controller/span_emission.go`, last
  touched by commit `07d50053` (unrelated Phase 54 WR-02 fix), not by any
  57-13 commit. Same finding plans 57-07/57-10 already logged above.
- **`make lint` reports one new-to-this-run `staticcheck` finding**:
  `internal/controller/plan_controller_test.go:903:14: QF1008: could remove
  embedded field "Client" from selector`. Verified pre-existing via
  `git log --oneline -1 -- internal/controller/plan_controller_test.go` →
  last touched by commit `0e882dbb` (plan 57-11, unrelated to this plan);
  `plan_controller_test.go` is not in this plan's `files_modified`. Not
  fixed here — pre-existing, out of scope, unchanged by this plan.
- (Fixed, not deferred) `make lint` also reported one `unconvert` finding in
  this plan's OWN new code — `internal/systemloop/experiment_controller_test.go:828`,
  a redundant `string(...)` wrap around `EvaluationSummary.Decision` (already
  a plain `string`). Fixed inline in the same commit; noted here only for the
  record since it showed up in the same `make lint` run as the two
  pre-existing findings above.

## From Plan 57-14

- **Task 2 (cheap-tier mechanics lap on a fresh kind cluster) was NOT
  executed** — this session hit a hard context-budget wall during Task 1's
  schema research (mid-session context warning fired at 74% used/26%
  remaining before any cluster work began). Task 1 (the fixture) is
  complete and committed; Task 2 needs a fresh execution session. See
  `57-14-SUMMARY.md` for the full apply-order handoff.
- **Flagging forward (not this plan's to fix): `cmd/tide-reporter` has no
  `--parent-kind Task` support** (per Wave 5's 57-13 SUMMARY, which flagged
  but did not fix this). A `rung: plan` shadow-pair sibling is the first
  Task-parented planner dispatch in the codebase — every existing planner
  dispatch is parented by Milestone/Phase/Plan. When Task 2 runs, the
  LangGraph sibling's candidate child-count may read 0 not because the
  runtime failed to emit children but because the counting/materialization
  path doesn't yet recognize a Task parent. Whoever resumes Task 2 should
  treat this as the first hypothesis if `children-sibling-1/` comes up
  empty, and root-fix it in `task_controller.go`'s config-declared-tidepool
  expansion path and/or `cmd/tide-reporter` per plan 57-14's own
  root-fix-not-workaround instruction — not in this fixture.

## From Plan 57-21

- **`make test-int` Layer B: "Import resume E2E Tier b: salvage-20260618
  adoption" fails** (`test/integration/kind/import_resume_test.go:355`,
  `Eventually` timeout at line 682 — "Project
  import-resume-salvage/dogfood-codex-runtime not yet ImportComplete",
  181.6s). This is the ONLY failure in an otherwise 29/30-green kind run
  (2452s wall-clock); `make lint` is clean (0 issues); all 6 targeted
  regression/constraint tests (`TestPrepareDispatch_InFlightJobNotOvercounted`,
  `SucceededInFlightJobHonored`, `TestDispatch_PostJobCreationConflictDoesNotExhaust`,
  `FailedPriorAttemptStillExhausts`, `ExceedMaxAttempts`, `AttemptIncrement`)
  are green. Investigated per CLAUDE.md's git-archaeology protocol rather
  than dismissed on sight:
  - **Code-path separation**: `ConditionImportComplete` is set exclusively
    by `ImportReconciler` (`internal/controller/import_controller.go`) and
    consumed/patched by `ProjectController`
    (`internal/controller/project_controller.go:1617-1642`). Neither file
    is touched by plan 57-21 — the entire diff is `task_controller.go`
    (`prepareDispatch`/`resolveDispatchAttempt`/the `:1112` lock) plus the
    new `task_dispatch_attempt_race_test.go`
    (`git diff --stat d6761217..HEAD` confirms exactly these two files).
    Tier b's salvage fixture is designed to skip planner Job dispatch
    entirely ("0 planner Jobs {milestone,phase}"), so `TaskReconciler`'s
    dispatch path — the only code this plan changed — is not even
    reachable before the timeout fires; the failure occurs while waiting
    for the Project's OWN `ImportComplete` condition, upstream of any Task
    dispatch.
  - **Pre-existing, code-documented race in the exact area that failed**:
    `import_controller.go:712-725` (`newImportCompleteReassertPredicate`)
    describes precisely this failure class — "a concurrent, non-optimistic
    Project status patch... replaces the whole conditions array with a base
    read that predates the mark and drops ImportComplete... leaving
    ImportComplete=False for minutes and failing waitForImportComplete" —
    already observed and partially mitigated for the sibling
    `import-resume-partial` fixture. Tier b (`salvage-20260618`) is a
    different fixture exercising the same condition-clobber-prone code.
  - **Vintage**: `git log -S "salvage-20260618" -- test/integration/kind/import_resume_test.go`
    → commit `3afc0afc` (Phase 29, "two-tier kind E2E for zero-cost import
    resumption"), long predating Phase 57.
  - Per the plan's own verification criterion ("A FAIL anywhere in
    internal/controller/ is this plan's and blocks") this FAIL is in
    `test/integration/kind/`, not `internal/controller/`. Not fixed here —
    pre-existing environmental/timing flake in an already-documented
    condition-clobber race, unrelated code path, not introduced by this
    plan. Flagging for a future gap-closure plan if it recurs (the
    `newImportCompleteReassertPredicate` fix may need to cover the salvage
    fixture's specific status-patch source too).
