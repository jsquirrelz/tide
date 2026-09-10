---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 19
subsystem: agentic-dispatch
tags: [tidepool, fan-out, reduce, reporter, git-integration, gap-closure]

requires:
  - phase: 57 (plans 57-16, 57-17, 57-18)
    provides: "D-G1 Rung field on EnvelopeIn/TaskSpec; the shadow-pair fixture; live-proven branch isolation for the CLI sibling; the discovered false-green (envelope-only winner integrates to nothing)"
provides:
  - "succeededTaskBranches excludes a Rung!=\"\" tidepool winner's empty branch — it can never merge as a silent \"Already up to date\" no-op"
  - "ReporterOptions.RequireChildren + the --require-children reporter flag: a materialization run finding zero ChildCRDs is now a hard exitInvariant, never a green zero-materialize"
  - "ensureRungWinnerCarried: spawns a --require-children materializing reporter Job against a Rung!=\"\" winner's target Plan, and gates the reduce's own terminal phase on that reporter's terminal state"
  - "ReasonWinnerCarriedNothing: a distinct Failed reason for a valid winner whose product never landed (neither branch nor children)"
  - "TidepoolWinnerSettledUID: durable per-attempt marker closing the T-52-15-class budget/metrics double-count on the async judge path's carryPending re-entry window"
  - "D-A4 preserved and asserted: a Rung==\"\" (executor) winner opens no materialization path and still integrates via its own branch, exactly as before this plan"
affects:
  - "plan 57-15 (wave 10, the live billable plan-rung promotion proof) — UNBLOCKED: the winner-integration path it exercises is no longer false-green"
  - "Phase 57.1's remaining rungs — the phase/milestone/project rungs reuse ensureRungWinnerCarried's seam (fails closed today; only \"plan\" is implemented)"

tech-stack:
  added: []
  patterns:
    - "A winner-integration guardrail lives at the DECISION layer (which branch/reporter feeds the run), not inside the git-merge primitive itself — pkg/git.IntegrateTaskBranches stays untouched because idempotent retry semantics make an empty branch indistinguishable from an already-merged one post-hoc; the check only has both carriers (branch presence + materialized children) visible BEFORE the merge is attempted."
    - "A non-idempotent settlement block (budget roll-up + completion metric) guarded by a durable per-attempt CRD-status marker, stamped BEFORE the roll-up, mirrors TaskTraceReporterSpawnedUID's precedent — the marker-patch failure path returns early rather than degrading forward, because an unguarded roll-up (not a missed one) is the direction that must never happen."

key-files:
  created: []
  modified:
    - internal/controller/git_writer.go
    - internal/controller/git_writer_test.go
    - internal/controller/reporter_jobspec.go
    - cmd/tide-reporter/main.go
    - cmd/tide-reporter/main_test.go
    - internal/controller/tidepool.go
    - internal/controller/tidepool_test.go
    - internal/controller/task_controller.go
    - api/v1alpha3/task_types.go
    - api/v1alpha3/shared_types.go
    - config/crd/bases/tideproject.k8s_tasks.yaml
    - charts/tide-crds/templates/task-crd.yaml
    - test/integration/kind/testdata/shadow-pair-plan-rung/README.md

key-decisions:
  - "Deviation (justified, per the plan's own instruction): did NOT make an empty winner branch a hard error inside pkg/git.IntegrateTaskBranches. That function is called idempotently on every push retry over the full branch set (pkg/git/integrate_test.go:122-139 pins the legitimate \"Already up to date\" no-op for an ALREADY-merged branch), and git topology cannot distinguish \"empty branch\" from \"already-merged branch\" after a --no-ff merge — the merge-base becomes the branch tip either way. The guardrail moves up to the winner-integration DECISION layer (succeededTaskBranches + ensureRungWinnerCarried), where both carriers are visible BEFORE the merge is attempted, and the check is a one-time, retry-safe decision. pkg/git/integrate.go and its idempotency test are untouched."
  - "The async judge path's exactly-once guard orders the durable marker stamp BEFORE the budget roll-up, and returns early on a marker-patch failure WITHOUT rolling up. This yields at-most-once (never at-least-once) budget accounting on a crash-between-stamp-and-rollup: an undercount-by-one is tolerable (the cap is a backstop already sized for slop), while an overcount could spuriously trip IsCapExceeded."
  - "ensureRungWinnerCarried implements only the \"plan\" rung today, failing closed (a clear error, not a guessed parent) on phase/milestone/project — those rungs land against the same seam in Phase 57.1, per the plan's own scope."
  - "succeedTidepoolQuorum was restructured to return the winnerCarryResult (not directly patch the reduce Succeeded) so its caller (dispatchTidepoolReduce) owns translating carryPending/carryDone/carryFailedEmpty into the right taskGateResult — keeping the quorum and judge call sites symmetric without forcing one shared 3-way branch helper across two structurally different completion shapes (synchronous vs. Job-driven)."

requirements-completed: [MIG-01, MIG-04]

duration: "~2h"
completed: "2026-07-28"
---

# Phase 57 Plan 19: Winner-Integration Guardrail Summary

**A tidepool winner that is a write-capable rung planner now carries its real decomposition forward as materialized child CRDs (via a `--require-children` reporter Job gated to the winner's target Plan) instead of merging its deliberately-empty worktree branch as a silent no-op — closing the exact 57-18 false-green, with the async judge path's budget/metrics settlement now guarded to fire exactly once across re-entries.**

## Performance

- **Started:** 2026-07-28 (session start)
- **Completed:** 2026-07-28
- **Tasks:** 3 of 3
- **Files modified:** 13

## Accomplishments

- **Closed the winner-integration false-green** 57-18 discovered: a rung-planner winner's empty `tide/wt-<uid>` branch used to merge as a silent "Already up to date" no-op (`pkg/git.IntegrateTaskBranches`), the post-merge `--is-ancestor` gate passed for a ref equal to the run-branch tip, and the reduce reported `Succeeded` having promoted nothing.
- **`succeededTaskBranches` now excludes a `Rung != ""` winner-labeled sibling** — its product is carried by the child-CRD materialization leg, never the empty branch. An executor winner (`Rung==""`) is unaffected.
- **`ensureRungWinnerCarried`** spawns a materializing (`RequireChildren: true`) reporter Job against the winner's `Spec.PlanRef` target Plan and reports back `carryViaBranch` / `carryPending` / `carryDone` / `carryFailedEmpty`. Both reduce classes (quorum, synchronous; judge, async Job-driven) gate their own terminal phase on this result.
- **`--require-children` hard-fails a zero-carry materialization** (`cmd/tide-reporter`): a winner whose envelope carries zero `ChildCRDs` now exits `exitInvariant` instead of the prior green "materialized 0 … CRDs" success — the reduce fails with the new `ReasonWinnerCarriedNothing`, never a guessed green.
- **Closed a live async-judge budget/metrics double-count (Blocker 1, T-52-15 class)**: the winner-carrier pending wait keeps the reduce `Running`, so `checkRunningState` re-invokes `handleTidepoolJudgeCompletion` every ~10s against the same completed Job. The new durable `TidepoolWinnerSettledUID` per-attempt marker (stamped before the roll-up) guards the winner stamp + `budget.RollUpUsage` + completion metric to run exactly once — pinned by a live envtest reconciling the reduce 3+ times while the carrier stays non-terminal and asserting `CostSpentCents` increments by the winner's cost exactly once.
- **D-A4 preserved and asserted, not assumed**: a `Rung==""` (executor) winner never spawns a materializing reporter and still integrates via its own branch — a dedicated envtest scenario (c) proves both halves.
- **`make manifests`/`make helm-crds` regenerate cleanly**, scoped to exactly the one additive `TaskStatus.TidepoolWinnerSettledUID` field in both `config/crd/bases/` and the `charts/tide-crds/` mirror — verified via `git diff`.
- **`make lint` clean** (0 issues) after fixing two `lll` long-line offenses, two `unconvert` redundant-conversion offenses, and one `gofmt` formatting issue this plan's own new code introduced.
- **`make test-int` GREEN in the strong MAKE_EXIT + no-FAIL form** — the full pipeline ran to completion on a real kind cluster: Layer A envtest 56/56 PASS, Layer A2 heavy controller envtest PASS, Layer B kind 30/30 Ginkgo specs PASS plus every bundled plain go-test (including `integration_miss_test.go` and `tidepool_ceiling_test.go`, which directly exercise `succeededTaskBranches` and the quorum-reduce convergence path this plan restructured) — see Verification below for the exact evidence.
- **The shadow-pair README now instructs the operator to assert the fix end-to-end** for 57-15's live lap: the winner's children must exist as real child `Task` CRDs owned by the Plan, the winner's branch must be absent from `--integrate-task-branches`, and a green push with zero materialized children is named explicitly as the false-green this plan closes.

## Task Commits

1. **Task 1: Route rung-planner winners off the empty-branch merge + hard-fail a zero-carry winner** - `1bdabe07` (feat)
2. **Task 2: Winner child-CRD materialization leg + reduce gating (quorum + async judge, exactly-once) + D-A4 assertion** - `eeb57452` (feat)
3. **Task 3: Wire the 57-15 fixture assertion + close the CI-only gates** - `5633ae5d` (test — also closes `make lint`)
4. **Post-Task-3 fix: correct the README's ownerReferences jq filter** - `4ea8103c` (fix — a self-review catch, verified locally against jq before landing)

_No separate TDD gate commits: this plan is `type: execute`, not `type: tdd`._

## Files Created/Modified

- `internal/controller/git_writer.go` - `succeededTaskBranches` excludes a `Rung != ""` winner's branch
- `internal/controller/git_writer_test.go` - unit test proving the exclusion + the executor-winner inclusion
- `internal/controller/reporter_jobspec.go` - `ReporterOptions.RequireChildren` + the `--require-children` Arg
- `cmd/tide-reporter/main.go` - `--require-children` flag + the zero-children hard-fail guard
- `cmd/tide-reporter/main_test.go` - unit tests for all three `--require-children` cases + flag parsing
- `internal/controller/tidepool.go` - `winnerCarryResult`, `ensureRungWinnerCarried`, restructured `succeedTidepoolQuorum`/`dispatchTidepoolReduce`, `finalizeTidepoolQuorumSucceeded`, `parkTidepoolReduceCarryPending`, `failTidepoolWinnerCarriedNothing`
- `internal/controller/tidepool_test.go` - envtest (a) HAPPY / (b) LOUD FAIL / (c) D-A4 / (d) ASYNC JUDGE EXACTLY-ONCE, plus the pre-existing shadow-pair-dispatch test updated for the new carry-pending behavior
- `internal/controller/task_controller.go` - `handleTidepoolJudgeCompletion` restructured around the once-only settlement guard + the carrier leg; `stampTidepoolWinnerSettledUID`
- `api/v1alpha3/task_types.go` - `TaskStatus.TidepoolWinnerSettledUID` (additive)
- `api/v1alpha3/shared_types.go` - `ReasonWinnerCarriedNothing` (additive)
- `config/crd/bases/tideproject.k8s_tasks.yaml`, `charts/tide-crds/templates/task-crd.yaml` - regenerated, scoped to the one new field
- `test/integration/kind/testdata/shadow-pair-plan-rung/README.md` - the winner-materialization + false-green assertion for 57-15's live lap

## Verification

`make test-int` was run to completion (not deferred — Docker + kind were available in this environment) and asserted GREEN in the strong form the plan's own acceptance criteria requires:

```
$ ps -p 65911            # the make test-int process
  (no output — process exited)
$ grep -nE '^--- FAIL|^FAIL\s' /tmp/57-19-test-int.log
  (no output — zero matches, grep exit=1)
$ kind get clusters
No kind clusters found.  # AfterSuite tore the cluster down cleanly
```

Layer-by-layer:

- **Layer A (envtest):** `Ran 56 of 56 Specs in 69.443 seconds` — `SUCCESS! -- 56 Passed | 0 Failed | 0 Pending | 0 Skipped`.
- **Layer A2 (heavy controller envtest, Phase 38 DEBT-03):** `ok github.com/jsquirrelz/tide/internal/controller 68.662s`.
- **Layer B (kind):** the bundled plain go-tests (helm-template contract tests, image-pin tests, `TestEgressPolicyBoundary`, etc.) all `--- PASS`, followed by `Ran 30 of 30 Specs in 1746.983 seconds` — `SUCCESS! -- 30 Passed | 0 Failed | 0 Pending | 0 Skipped`, then `ok github.com/jsquirrelz/tide/test/integration/kind 1884.354s`. Total wall time ~31 minutes for Layer B alone, well inside the 50m/55m budgets.

Two Layer B specs directly exercise the code this plan changed and are worth calling out by name: `integration_miss_test.go` (both the single-wave-degenerate and 2-parallel-final-wave cases, which call `succeededTaskBranches` — the function Task 1 modified) and `tidepool_ceiling_test.go` (`D-14.1`, which drives two real quorum reduces through `dispatchTidepoolReduce`/`succeedTidepoolQuorum`/`finalizeTidepoolQuorumSucceeded` — the functions Task 2 restructured — end to end on a live cluster, asserting zero reduce Jobs and exactly one quorum winner per group). Both passed clean.

`go build ./...`, `go vet ./...`, `make lint` (0 issues), and `make manifests`/`make helm-crds` (zero-diff after the initial regeneration) were also run and are green, per the earlier Accomplishments section.

## Decisions Made

See `key-decisions` in the frontmatter above — summarized: (1) the guardrail sits at the winner-integration decision layer, not inside `pkg/git.IntegrateTaskBranches`, because that primitive's retry-idempotency makes an empty branch and an already-merged branch indistinguishable post-hoc; (2) the async-judge exactly-once marker is stamped before the roll-up so a crash-between undercounts, never overcounts; (3) only the "plan" rung is implemented, failing closed on the rest; (4) `succeedTidepoolQuorum` returns the carry outcome rather than patching Succeeded itself, letting `dispatchTidepoolReduce` own the taskGateResult translation.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `make lint` offenses in this plan's own new code**
- **Found during:** Task 3 (closing the CI-only gates)
- **Issue:** `gofmt` misformatted an import block in `tidepool_test.go`; two new lines in `cmd/tide-reporter/main.go` exceeded the 120-char `lll` limit; `tidepool.go` and `tidepool_test.go` each carried one redundant `int(...)` conversion around an already-`int` field (`unconvert`).
- **Fix:** ran `gofmt -w`; split the two long string literals across lines; dropped the two redundant conversions.
- **Files modified:** `cmd/tide-reporter/main.go`, `internal/controller/tidepool.go`, `internal/controller/tidepool_test.go`
- **Verification:** `make lint` → `0 issues.`
- **Committed in:** `5633ae5d` (Task 3 commit)

**2. [Rule 1 - Bug] A pre-existing envtest (`shadow-pair dispatch`, Phase 57 D-01) asserted the OLD synchronous-convergence behavior**
- **Found during:** Task 2 (restructuring `dispatchTidepoolReduce`'s quorum branch)
- **Issue:** the Phase 57 D-01 shadow-pair-dispatch test asserted that a quorum reduce with both siblings carrying `Rung="plan"` converges to `Succeeded` synchronously with zero billable Jobs the moment both siblings Succeed — exactly the false-green shape this plan closes. Its own fixture never configures `ReporterImage`, so under the new behavior the reduce correctly parks `Pending` (`carryPending`, no reporter image configured).
- **Fix:** updated the test's final assertion to `LevelPhasePending` with a comment explaining the Plan 57-19 behavior change, and a forward-reference to the new "winner-carrier guardrail" Describe block that drives the full carry-to-`Succeeded` path with a configured `ReporterImage` + a completed reporter Job.
- **Files modified:** `internal/controller/tidepool_test.go`
- **Verification:** `go test ./internal/controller/... -ginkgo.focus="shadow-pair dispatch"` → PASS
- **Committed in:** `eeb57452` (Task 2 commit)

**Total deviations:** 2 auto-fixed (both Rule 1 — a bug/staleness the plan's own restructuring directly caused; neither is scope creep beyond closing the false-green).

## Issues Encountered

- **CRD schema drift mid-Task-2**: adding `TaskStatus.TidepoolWinnerSettledUID` without regenerating `config/crd/bases/` and the `charts/tide-crds/` mirror caused envtest scenario (d) to fail with `unknown field "status.tidepoolWinnerSettledUID"` (the apiserver's schema pruning silently dropped the field on every patch). Fixed by running `make manifests` then `make helm-crds`; both diffs are scoped to exactly the one new field (verified via `git diff`).
- **Full-suite envtest CPU-contention flakes (pre-existing, not this plan's)**: running the complete `internal/controller` Ginkgo suite (318 specs) back-to-back surfaced two DIFFERENT unrelated specs failing on different runs — `task_verify_dispatch_test.go` (`VerifierDispatch`, Phase 51) once, and `project_boundary_push_test.go` (debug #13b) once — both `Eventually`-timeout failures under load. Neither test touches any file this plan modifies (confirmed by grep); both pass reliably in isolation (3/3 clean re-runs each), and both match the pre-existing "layer-a-envtest-flakes-pr9" CPU-contention class already tracked in STATE.md's Deferred Items and confirmed again in this same phase's own `deferred-items.md` (Plan 57-10's entry). Not fixed here — pre-existing, environmental, unrelated to this plan's code.

## Next Phase Readiness

- **57-15 (wave 10) is unblocked.** The winner-integration path it exercises live is no longer false-green: a rung-planner winner that carries children now materializes them under the Plan and Succeeds only once that lands; a winner that carries nothing fails loudly with `ReasonWinnerCarriedNothing`.
- **Phase 57.1's remaining rungs** (phase/milestone/project) reuse `ensureRungWinnerCarried`'s seam directly — only the `parentKind`/`parentName` resolution switch needs a new case per rung; today they fail closed with a clear error rather than silently guessing a parent.
- Per the objective's explicit instruction, this executor did NOT touch `.planning/STATE.md` or `.planning/ROADMAP.md` — the orchestrator owns those updates.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-28*

## Self-Check: PASSED

```
FOUND: internal/controller/git_writer.go
FOUND: internal/controller/git_writer_test.go
FOUND: internal/controller/reporter_jobspec.go
FOUND: cmd/tide-reporter/main.go
FOUND: cmd/tide-reporter/main_test.go
FOUND: internal/controller/tidepool.go
FOUND: internal/controller/tidepool_test.go
FOUND: internal/controller/task_controller.go
FOUND: api/v1alpha3/task_types.go
FOUND: api/v1alpha3/shared_types.go
FOUND: config/crd/bases/tideproject.k8s_tasks.yaml
FOUND: charts/tide-crds/templates/task-crd.yaml
FOUND: test/integration/kind/testdata/shadow-pair-plan-rung/README.md
FOUND commit 1bdabe07 (Task 1)
FOUND commit eeb57452 (Task 2)
FOUND commit 5633ae5d (Task 3)
FOUND commit 4ea8103c (post-Task-3 jq fix)
```

All claimed files exist on disk and all claimed commits are on `main`. `make test-int` was run to real completion (not deferred) with the honest MAKE_EXIT + no-FAIL evidence recorded in the Verification section above.
