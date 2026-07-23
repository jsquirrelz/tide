---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 07
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, fan-out, reduce, judge, llm-dispatch, git-integration]

# Dependency graph
requires:
  - phase: 56-06
    provides: "computeTidepoolReadiness/checkTidepoolReduceReadiness readiness wiring, dispatchTidepoolReduce's quorum/judge strategy switch (judge parked pending this plan), failTidepoolGroup/succeedTidepoolQuorum, LabelTidepoolGroup/Role/Winner label vocabulary (LabelTidepoolWinner defined but unstamped until this plan)"
provides:
  - "pkg/dispatch/envelope.go: ReduceOutcome/ReduceDispatchContext/ReduceSiblingSummary wire types, EnvelopeIn.Reduce (orchestrator-resolved sibling table) + EnvelopeOut.Reduce (judge's winner selection) + TerminationStub.ReduceWinner (<4KB relay)"
  - "internal/subagent/common/templates/task_reduce.tmpl: compiled-in judge prompt (role=\"reduce\", level=\"task\"), PromptTemplateVersion bumped v5->v6"
  - "cmd/claude-subagent: readReduceOutcome parses the judge's reduce.json post-run; cmd/stub-subagent: dispatchReduceSuccess emits a canned Dev.ReduceWinner for the zero-spend kind ceiling prong"
  - "internal/controller/task_controller.go: buildReduceEnvelopeIn + dispatchTidepoolJudge (judge Job dispatch through the SAME executor Job/envelope path, no new dispatch machinery) + handleTidepoolJudgeCompletion (fail-closed winner validation intercepted before output-path validation)"
  - "internal/controller/tidepool.go: pickQuorumWinner + stampTidepoolWinner (quorum's own deterministic winner stamp — D-07's uniform integration rule across both reduce classes)"
  - "internal/controller/git_writer.go: succeededTaskBranches winner-only exclusion filter (D-07) — reduce-role Task always excluded, sibling-role Task excluded unless winner-stamped"
affects: [56-08-dashboard-tidepool-provenance, 56-09-ceiling-proof, 56-10-billable-proof, 57-planner-rung-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "A judge reduce dispatch is Role=\"reduce\" (never \"executor\") specifically so cmd/claude-subagent's mandatory commit-on-completion contract (empty-diff -> Failed) never fires for a dispatch whose only output is a winner selection, not code — and so harness.EnsureWorktree's own Role!=\"executor\" short-circuit means no worktree is ever provisioned"
    - "task_reduce.tmpl is rendered IN-POD via the same common.LoadPromptTemplate(role,level) mechanism every planner/executor template already uses (unlike the Python verifier, whose prompt is pre-rendered controller-side) — the controller only resolves the DATA (EnvelopeIn.Reduce), never the template itself"
    - "The judge Job dispatches through Kind=JobKindExecutor with the SAME JobName(uid,attempt) function an ordinary executor uses, so checkRunningState/handleJobCompletion require zero new lookup machinery — only the EnvelopeIn Role/Prompt-source data differs"
    - "handleTidepoolJudgeCompletion intercepts INSIDE handleJobCompletion, positioned BEFORE output-path validation — a judge's reduce.json write would otherwise be flagged as an undeclared-path violation, since DeclaredOutputPaths on a reduce CR is a byte-copy of the original sibling spec and irrelevant to judging"
    - "D-07's winner-only integration is uniform across BOTH reduce execution classes: quorum's own deterministic pickQuorumWinner (lexicographically-first approving sibling) stamps LabelTidepoolWinner exactly like the judge does, so succeededTaskBranches' single filter serves both without a strategy-aware branch"

key-files:
  created:
    - internal/subagent/common/templates/task_reduce.tmpl
  modified:
    - pkg/dispatch/envelope.go
    - pkg/dispatch/envelope_test.go
    - cmd/claude-subagent/main.go
    - cmd/claude-subagent/main_test.go
    - cmd/stub-subagent/main.go
    - cmd/stub-subagent/main_test.go
    - internal/subagent/common/prompt_templates.go
    - internal/subagent/common/prompt_templates_test.go
    - internal/controller/task_controller.go
    - internal/controller/tidepool.go
    - internal/controller/tidepool_test.go
    - internal/controller/tidepool_rails.go
    - internal/controller/git_writer.go
    - internal/controller/git_writer_test.go
    - internal/controller/failure_halt.go

key-decisions:
  - "Winner selection is ALWAYS a label stamp on the winning SIBLING, never the reduce CR's own branch (Assumption A2, from the plan's own <context>) — the reduce Task carries Branch=\"\" so it never provisions a worktree; only a pre-existing sibling `tide/wt-<uid>` branch ever integrates"
  - "Fixed a regression the plan's OWN filter would otherwise introduce: succeedTidepoolQuorum (56-06) never stamped a winner, so once succeededTaskBranches gained the winner-only filter, EVERY quorum group's Succeeded siblings would have silently stopped integrating. Root-fixed by adding pickQuorumWinner (deterministic lexicographically-first approving sibling) + stampTidepoolWinner to the quorum success path — not deferred, since the CONTEXT.md decision explicitly requires \"the integration rule stays uniform\" across both reduce classes"
  - "No byte ratchet registered for task_reduce.tmpl — internal/eval's ratchet/golden system (testdata/ratchets, testdata/goldie) only covers the five planner/executor templates enumerated in render_test.go's templateCases; task_verifier.tmpl and the four level-verifier templates are NOT in that system either. task_reduce.tmpl follows the verifier-template precedent: tested via a render assertion in prompt_templates_test.go, no golden fixture. Grep-verified: internal/eval/testdata/ratchets/ lists only {milestone,phase,plan,project}_planner.txt + task_executor.txt"
  - "PromptTemplateVersion bumped v5->v6 for the new template addition per the file's own MAINTENANCE RULE (\"applies to every template file... not just one\")"
  - "goconst fix: extracted tidepoolRoleSibling/reduceStrategyJudge/reduceStrategyQuorum/metricReasonInternal package-level consts in internal/controller — this plan's own new literal occurrences crossed the 3-occurrence lint threshold on pre-existing string literals already scattered across tidepool.go/tidepool_rails.go/git_writer.go/failure_halt.go/task_controller.go; touched those pre-existing files minimally (literal-swap only) to keep make lint green"

requirements-completed: [FAN-01]

# Metrics
duration: ~90min
completed: 2026-07-23
---

# Phase 56 Plan 07: LLM Reduce Class (Judge Strategy) + Winner-Only Git Integration Summary

**Tidepool judge reduce dispatches a real subagent Job (Role="reduce") through the unchanged executor Job/envelope seam, relays its winner selection through the <4KB termination-stub carrier, and only the fail-closed-validated winning sibling's branch ever integrates into the run branch — quorum's own winner selection was retrofitted with the same stamp so the new git filter doesn't silently drop every deterministic-class group's work.**

## Performance

- **Duration:** ~90 min
- **Tasks:** 2 (both completed)
- **Files modified:** 14 modified + 1 created

## Accomplishments

- D-04's LLM reduce class ships live: a judge reduce Task renders task_reduce.tmpl in-pod, dispatches through the exact same `podjob.JobKindExecutor` / `JobName(uid,attempt)` path an ordinary executor uses, and its completion is read via the same `EnvReader.ReadOut` seam — genuinely "no new dispatch machinery," as the plan required.
- Fail-closed winner relay: `EnvelopeOut.Reduce.Winner` → `TerminationStub.ReduceWinner` (name only, D-06 refs-never-blobs) → controller validates non-empty + group-member + Succeeded before ever stamping a winner; anything else fails the whole group with `ReasonTidepoolGroupFailed`, mirroring the P51 nil-verdict-relay lesson explicitly.
- D-07's winner-only branch integration is live and uniform: `succeededTaskBranches` excludes every reduce-role Task's own branch and every un-stamped sibling, tested with a four-row matrix (plain Task / loser sibling / winner sibling / reduce CR).
- Closed a gap the plan's own filter would have silently introduced: 56-06's quorum success path never stamped a winner. Fixed by adding `pickQuorumWinner` (deterministic, lexicographically-first approving sibling) to `succeedTidepoolQuorum`, so quorum groups integrate exactly one branch too, per the plan's own "the integration rule stays uniform" instruction.
- Full envtest coverage: judge dispatch → Running → Job creation; judge completion → Succeeded + single winner label on a valid winner; three invalid-winner table entries (empty / non-member / Failed-sibling) each failing the group with zero winner labels stamped.

## Task Commits

1. **Task 1: Winner relay schema + judge template** - `48c15645` (feat)
2. **Task 2: Judge dispatch + fail-closed winner stamping + winner-only branch filter** - `eefe8f14` (feat)

_No separate plan-metadata commit — this is a worktree-isolated executor run; the orchestrator applies the shared STATE.md/ROADMAP.md updates centrally after merge, per this plan's worktree-mode instructions._

## Files Created/Modified

- `pkg/dispatch/envelope.go` - `ReduceOutcome`/`ReduceDispatchContext`/`ReduceSiblingSummary` types; `EnvelopeIn.Reduce`, `EnvelopeOut.Reduce`, `TerminationStub.ReduceWinner`, `Dev.ReduceWinner`, `NewTerminationStub` mapping
- `pkg/dispatch/envelope_test.go` - round-trip/omitempty tests for the new fields; `TestNewTerminationStub_StaysSmall` extended with a maximal-length winner name; `TestTerminationStub_NoForbiddenFields`'s compile-time field literal updated
- `internal/subagent/common/templates/task_reduce.tmpl` - new compiled-in judge prompt
- `internal/subagent/common/prompt_templates.go` - doc comment + `PromptTemplateVersion` v5→v6
- `internal/subagent/common/prompt_templates_test.go` - `TestLoadPromptTemplate_TaskReduce` (3-sibling fixture, asserts every name + single-winner instruction + reduce.json path)
- `cmd/claude-subagent/main.go` - `readReduceOutcome` (parses reduce.json, tolerant of absence) wired into `run()` for Role=="reduce"
- `cmd/claude-subagent/main_test.go` - `TestClaudeSubagentMain_ReduceRole_ParsesReduceJSON` + `_MissingReduceJSONIsNotAnError`
- `cmd/stub-subagent/main.go` - `dispatchReduceSuccess` (canned `Dev.ReduceWinner`, no file/worktree writes)
- `cmd/stub-subagent/main_test.go` - `TestStub_ReduceRole_EmitsConfiguredWinner` + `_EmptyWinnerProducesNilReduce`
- `internal/controller/task_controller.go` - `buildReduceEnvelopeIn`, `dispatchTidepoolJudge`, `handleTidepoolJudgeCompletion`; `handleJobCompletion` intercept; `checkReadinessGates` threads `project` through; shared consts
- `internal/controller/tidepool.go` - `pickQuorumWinner`, `stampTidepoolWinner`; `dispatchTidepoolReduce`'s judge case now dispatches instead of parking; `succeedTidepoolQuorum` stamps a winner
- `internal/controller/tidepool_test.go` - judge-dispatch envtest rewritten from "parks" to "dispatches and transitions Running"; new valid/invalid-winner completion specs; `pickQuorumWinner`/winner-stamp unit tests
- `internal/controller/tidepool_rails.go`, `internal/controller/failure_halt.go` - literal-swap onto the shared consts (goconst fix)
- `internal/controller/git_writer.go` - `succeededTaskBranches` winner-only exclusion filter
- `internal/controller/git_writer_test.go` - four-row tidepool integration matrix test

## Decisions Made

See `key-decisions` in frontmatter. The most consequential: **quorum's success path needed a winner stamp too**, discovered by reasoning through the plan's own "the integration rule stays uniform" instruction against 56-06's already-shipped `succeedTidepoolQuorum` (which never stamped anything) — without the fix, this plan's own git-writer filter would have silently zeroed out every quorum group's git integration, a regression this plan itself would have introduced. Root-fixed rather than deferred, in-scope since `tidepool.go` was already a declared file for this plan's Task 2.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 2 - Missing Critical] Quorum reduce never stamped a winner — would silently break git integration for every quorum group**
- **Found during:** Task 2, while implementing the `succeededTaskBranches` winner-only filter
- **Issue:** 56-06's `succeedTidepoolQuorum` marks the reduce CR Succeeded but never selects/stamps a winning sibling. The plan's own `<context>` states the winner-only integration rule "stays uniform" across both reduce classes — applying the new filter without fixing quorum would exclude 100% of quorum groups' Succeeded siblings from the run branch.
- **Fix:** Added `pickQuorumWinner` (deterministic: lexicographically-first Succeeded sibling counted as an approval by the existing `countQuorumApprovals` logic) and call `stampTidepoolWinner` from `succeedTidepoolQuorum` before marking the reduce Succeeded.
- **Files modified:** `internal/controller/tidepool.go`, `internal/controller/tidepool_test.go`
- **Verification:** `TestPickQuorumWinner_*` unit tests + `TestSucceedTidepoolQuorum_StampsWinnerOnFirstApprovingSibling` envtest-free fake-client test; full envtest suite green.
- **Committed in:** `eefe8f14` (Task 2 commit)

**2. [Rule 3 - Blocking] goconst lint failures from this plan's own new literal occurrences**
- **Found during:** post-implementation `make lint`/golangci-lint pass
- **Issue:** `bin/golangci-lint run` flagged `"sibling"`, `"judge"`, and `"internal"` as repeated string literals (3+ occurrences) once this plan's new comparisons/dispatch code landed alongside pre-existing literal usages in `tidepool.go`, `tidepool_rails.go`, `git_writer.go`, `failure_halt.go`.
- **Fix:** Extracted `tidepoolRoleSibling`/`reduceStrategyJudge`/`reduceStrategyQuorum`/`metricReasonInternal` package-level consts in `task_controller.go` and swapped the literal at each flagged call site (mechanical replacement only, no behavior change).
- **Files modified:** `internal/controller/task_controller.go`, `tidepool.go`, `tidepool_rails.go`, `git_writer.go`, `failure_halt.go`
- **Verification:** `bin/golangci-lint run ./...` → `0 issues`; full envtest suite re-run green after the swap.
- **Committed in:** `eefe8f14` (Task 2 commit)

---

**Total deviations:** 2 auto-fixed (1 missing-critical, 1 blocking-lint)
**Impact on plan:** Both fixes are necessary for correctness (quorum integration) and repo-wide lint compliance; no scope creep beyond mechanical literal-to-const swaps in files this plan's own change made lint-red.

## Issues Encountered

- **Two unrelated, pre-existing envtest flakes observed during full-suite verification runs** (not caused by this plan): `task_verify_dispatch_test.go`'s "preserves the legacy exit-0 -> Succeeded path" spec and `project_boundary_push_test.go`'s "debug13b" boundary-push retry spec each failed once across 4 full-suite runs, each time on a *different* random Ginkgo seed, each passing cleanly in isolation and in 2 of the 4 full runs. Neither test's code path is reachable from this plan's changes (both fixtures carry no `Spec.Tidepool`). This matches STATE.md's already-tracked `layer-a-envtest-flakes-pr9` deferred item ("CI-side Layer A envtest flakes; local envtest runs green") — not a new regression.
- Initial design ambiguity resolved by reading `cmd/claude-subagent/subagent.go`'s actual `common.LoadPromptTemplate(in.Role, in.Level)` call site: confirmed `task_reduce.tmpl` renders in-pod (like every planner/executor template) rather than controller-side (like the Python verifier's pre-rendered prompt) — the plan's "orchestrator-rendered" phrasing meant the DATA is orchestrator-resolved, not that the controller calls `template.Execute()` itself. Verified against the D-11 `FanoutMaxShape` precedent's identical phrasing.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Both D-04 execution classes are now live: quorum (56-06, in-controller) and judge (this plan, real Job dispatch) — D-05's "one of each class" is satisfied.
- D-07 is provable today: the four-row `git_writer_test.go` matrix + the judge/quorum winner-stamp envtest specs demonstrate a fixture group's losers never appear in the integration branch list.
- 56-10's D-14.2 billable proof (a real 3-sibling judge reduce committing branch-per-sibling on a fixture repo) is now runnable against real code, not a park stub — this was the plan's stated purpose ("without this, the D-14.2 billable proof would silently integrate loser branches").
- No CRD schema changes this plan (no `api/v1alpha3` edits) — `make manifests`/`make generate` confirmed zero-diff.
- `make test-int`'s kind-based Layer B suite was NOT run this plan (deferred to wave close / 56-09 per the plan's own verification note and this executor's worktree scope, which has no live kind cluster); Layer A (`go test ./internal/controller/... ./pkg/dispatch/... ./internal/subagent/... ./cmd/...`) is fully green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

- FOUND: pkg/dispatch/envelope.go
- FOUND: internal/subagent/common/templates/task_reduce.tmpl
- FOUND: cmd/claude-subagent/main.go
- FOUND: cmd/stub-subagent/main.go
- FOUND: internal/controller/task_controller.go
- FOUND: internal/controller/tidepool.go
- FOUND: internal/controller/git_writer.go
- FOUND commit: 48c15645 (Task 1)
- FOUND commit: eefe8f14 (Task 2)
