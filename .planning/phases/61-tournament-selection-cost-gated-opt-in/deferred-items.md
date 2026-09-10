# Phase 61 — Deferred Items

## `make lint` gocyclo: `TaskReconciler.gateChecks` at 32 (threshold 30)

**Found during:** Plan 61-07, Task 3 (wiring the ci.yaml-only `make lint` gate into phase verification for the first time — the carried STATE.md lesson this task exists to close).

**Finding:** `golangci-lint`'s `gocyclo` linter flags `internal/controller/task_controller.go:671` — `func (r *TaskReconciler) gateChecks(...)` — at cyclomatic complexity 32, over the configured threshold of 30.

**Root cause (git-archaeologied, not assumed):** `gateChecks` was already at or near the threshold before Phase 61. Plan 61-04 (`internal/controller/task_controller.go`, per its own SUMMARY "Deviations") added a ~15-line `isTournamentMergeMemberTask` check to close the T-61-11 dispatch-race gap (the merge member's own reconcile must re-verify its prompt is staged before ever dispatching). That addition is almost certainly what pushed the function over 30 — confirmed present at the worktree's own base commit (`1130f91e`, "docs(phase-61): update tracking after wave 4"), i.e. BEFORE plan 61-07 (this plan) touched anything.

**Why NOT fixed in 61-07:**
- `gateChecks` is safety-critical dispatch-gating logic — the single chokepoint every Task reconcile passes through before a Job may dispatch. A rushed extraction under this plan's own time budget, without the deep understanding of all 32 branches building/testing that refactor properly would require, carries real regression risk with no commensurate benefit (a lint threshold is advisory, not a correctness gate).
- Per the deviation-rules scope boundary: "Only auto-fix issues DIRECTLY caused by the current task's changes... Pre-existing warnings, linting errors, or failures in unrelated files are out of scope." `task_controller.go` is not in plan 61-07's declared file scope, and the complexity increase traces to plan 61-04, not this plan.
- Two OTHER `make lint` findings surfaced in this same first-run (goconst on `span_emission.go`'s `"executor"` literal, `internal/controller/tournament_test.go`'s own rangeint/prealloc) WERE fixed in 61-07 — those were either in this plan's own file (tournament_test.go) or a trivial, zero-risk, well-precedented constant extraction (mirroring Phase 57 plan 57-12's identical fix for `"planner"`). `gateChecks`' gocyclo is qualitatively different: an ACTUAL logic-structure refactor of a 32-branch safety-critical function, not a mechanical substitution.

**Current state:** `make lint` exits non-zero (exit 2) with exactly this ONE finding. Every other `make test-int` gate (Layer A envtest 56/56, Layer A2 heavy, Layer B kind 37/37 incl. the new tournament spec, `make verify-dashboard-freshness`, the kind image-pin test) is green.

**Recommended follow-up:** A dedicated gap-closure plan (or a quick task) that reads `gateChecks` in full, identifies a clean extraction point (e.g. pulling one or two of the later, more independent checks — the merge-member staging gate is itself already a good extraction candidate — into a named helper `gateChecks` calls), and proves the extraction behavior-preserving via the EXISTING `gateChecks` test coverage (regression, not new tests) before landing. Do not attempt this as a rushed same-plan fix.

**RESOLVED (post-wave-5 orchestrator fix, same session):** the recommended extraction was applied exactly as described — the T-61-11 merge-member staging leg moved to a named helper `tournamentMergePromptGate` (the same D-10 extraction pattern as `handleVerifyHaltedTerminal`/`handleFailedTerminal`), gateChecks now calls it through a single `gated` branch. Verified: `go build`/`go vet` clean, `make lint` exit 0 (0 issues), tournament merge tests green, full `internal/controller` envtest 293 passed with only the pre-existing diff-unrelated `debug13b` boundary-push flake (passed in isolation immediately after, third such occurrence this session — `layer-a-envtest-flakes-pr9` class).

## `make lint` modernize (rangeint): `tidepool_rails.go`/`tidepool_rails_test.go`

**Found during:** Plan 61-13, Task 1 (`make lint` run to verify the CR-03 panel-landed marker change).

**Finding:** `golangci-lint`'s `modernize` linter flags 3 `for seat := 0; seat < k; seat++` loops as convertible to `for seat := range k` (Go 1.22+ range-over-int): `internal/controller/tidepool_rails.go:520` and `internal/controller/tidepool_rails_test.go:741,753`.

**Root cause (git-archaeologied):** all three sites land in commit `62c452f9` ("fix(61-12): GREEN - settle tournament panel usage + release every seat slot once, marker-gated") — wave 9's plan 61-12, not this plan. Confirmed via `git log --oneline -1 -- internal/controller/tidepool_rails.go internal/controller/tidepool_rails_test.go`.

**Why NOT fixed in 61-13:** neither file is in plan 61-13's declared `files_modified` scope (`api/v1alpha3/task_types.go`, `api/v1alpha3/zz_generated.deepcopy.go`, `charts/tide-crds/templates/task-crd.yaml`, `internal/controller/tournament.go`, `internal/controller/tournament_test.go`). Per the deviation-rules scope boundary, pre-existing findings in unrelated files stay out of scope — this plan's own new code (the `TournamentPanelLandedUID` marker + persist/reconstruct functions in `tournament.go`) introduced 0 new lint findings.

**Current state:** `make lint` exits non-zero (exit 1) with exactly these 3 `modernize` findings, all pre-dating this plan. Trivial, zero-risk, well-precedented fix (mechanical `for i := 0; i < n; i++` → `for i := range n` substitution) — a good candidate for a follow-up quick task or the next plan touching `tidepool_rails.go`.

## Rogue project-level planner dispatch's own boundary-push fails with "no *.md" even on a clean completion

**Found during:** Plan 61-16, Task 1 (the completing live billable tournament re-lap).

**Finding:** the documented rogue non-tidepool project-level planner Job that
auto-dispatches on any fresh fixture apply (`Levels.project` config resolves
for ANY project-level dispatch — 57-14/61-08's own operational note)
completed with `exitCode:0, childCount:1, terminalReason:completed` for
BOTH legs this lap, yet leg A's own subsequent boundary-push Job
(`tide-push-<project-uid>`) failed all 5 attempts with the identical
`"tide-push: stage-envelopes: no *.md under /workspace/envelopes/<uid> or
/workspace/worktrees/<uid> (a planner-completed level must have at least
one)"` error — while leg B's own boundary push, from an outwardly identical
rogue-Job completion shape, succeeded (`"Run branch ... pushed to remote"`).

**Root cause (NOT fully traced — orthogonal to this plan's scope):** the
boundary-push stage-envelopes step expects a markdown rationale artifact
alongside the real planner's child-CRD JSON emissions; a real project-level
planner dispatch apparently doesn't always write one, and the difference
between leg A's and leg B's outcome (given both rogue Jobs otherwise looked
identical: `exitCode:0`, `childCount:1`) was not isolated further.

**Why NOT fixed here:** the rogue project-level dispatch is itself an
ACCIDENTAL side effect of chart config (not something this fixture, or
Phase 61's own tournament-selection product surface, intends to exercise);
the boundary-push staging logic lives in shared `git_writer.go`/`tide-push`
code with wide blast radius across every Project in the system, squarely
Rule-4 territory. Confirmed NOT to affect the tournament round's own
correctness — leg A's round completed all D-15 assertions + CR-01
settlement cleanly despite this failure (the run branch not being pushed
did not block the winner-carried children's own dispatch/clone path, which
resolved successfully). No further billable spend results from the
permanently-failed boundary-push Job (a plain git-merge/push container, no
LLM calls).

**Current state:** `tide-push-730c6774-5448-4150-9dfd-e44416f28198` (leg A's
project-uid-scoped boundary push) sits permanently `Failed`
(`BackoffLimitExceeded`, 3/3 pod failures) on the `tide-test` cluster left
running for the 61-16 Task 2 checkpoint. Zero further retries will occur
(attempt budget exhausted); zero further cost.

**Recommended follow-up:** if the rogue project-level dispatch is itself
ever intentionally fixed/suppressed (a separate, long-carried operational
note across 57-14/61-08/61-16), this boundary-push staging quirk becomes
moot. If NOT, a dedicated investigation into why `stage-envelopes` sometimes
finds a markdown artifact for a real project-level planner completion and
sometimes doesn't (same exitCode, same childCount) would need to compare
both legs' actual `out.json`/emitted file trees — not attempted here per
Rule-4 scope discipline.

## `make lint` goconst recurrence: `internal/subagent/anthropic/subagent.go` — 2026-08-06 (Plan 61-17)

**Found during:** Plan 61-17, Task 2 (`make lint` re-run to verify the GREEN aggregate-cap fix).

**Finding:** `golangci-lint`'s `goconst` linter flags `internal/subagent/anthropic/subagent.go:465` — `if in.Role == "planner"` — the string literal `"planner"` now has 6 occurrences in the file, over the linter's threshold.

**Root cause (git-archaeologied, not assumed):** the file's last touching commit is `de11ef3e` ("fix(260729-lge): lift worktree-committed child CRDs into the CLI envelope"), which predates this plan's base commit and is entirely outside plan 61-17's declared `files_modified` (`internal/controller/task_controller.go`, `internal/controller/tidepool_rails.go`, `internal/controller/tidepool_rails_test.go`, `internal/controller/tournament_merge.go`). `git diff --stat HEAD` at the end of this plan's Task 2 confirms zero changes to `internal/subagent/anthropic/subagent.go`. This is the same finding CLASS the phase already fixed once on `span_emission.go`'s `"executor"` literal (61-07) — the recurrence here is on a DIFFERENT file/literal, introduced by intervening work outside this plan.

**Why NOT fixed in 61-17:** per the deviation-rules scope boundary, pre-existing findings in unrelated files stay out of scope — `internal/subagent/anthropic/` is not in this plan's declared scope, and the fix (extracting a `const rolePlanner = "planner"`, mirroring the Phase 57 plan 57-12 precedent already cited in this file for the same class) carries no relationship to the aggregate-cap wedge this plan closes.

**Current state:** `make lint` exits non-zero (exit 1) with exactly this ONE finding, isolated entirely to `subagent.go`. Plan 61-17's own 4 modified files (including the new `tidepool_rails_test.go` regressions) contribute ZERO lint findings — confirmed by re-running `make lint` after fixing two self-introduced `modernize`/`prealloc` findings in the plan's own new test code.

**Recommended follow-up:** a trivial, zero-risk, well-precedented constant extraction (mirroring the `span_emission.go` fix), landed as a quick task or folded into the next plan touching `internal/subagent/anthropic/subagent.go`.

## Filter path shares the CR-02 settled-re-entry routing-loss shape — 2026-08-06 (round-3 review fix pass)

**Found during:** the round-3 delta code review's CR-02 fix (`8af82808` made the tournament zero-clear's `alreadySettled` re-entry re-drive terminal routing idempotently).

**Finding:** `handleTidepoolFilterCompletion` (`internal/controller/task_controller.go:4393-4421`) has the same pre-existing shape: once the filter path's settled marker lands, a router error on the settling reconcile leaves later re-entries unable to complete terminal routing (seam never escalated/parked, reduce wedged, reservation leaked).

**Root cause:** pre-existing since Phase 59 — NOT introduced by Phase 61's diff. The round-3 review's prescribed CR-02 fix scoped only the tournament path; the fixer honored that scope.

**Why NOT fixed here:** out of the round-3 review's prescribed scope; the filter path is Phase 58/59 surface with its own test matrix. The fix shape is now proven on the tournament path (`firstDrive` discriminator + durable-terminal check) and ports directly.

**Recommended follow-up:** a quick task or the next plan touching `task_controller.go`'s filter completion — mirror `routeTournamentZeroClear`'s `firstDrive` pattern (commit `8af82808`) onto `handleTidepoolFilterCompletion`, with the same interrupted-router RED regression shape (`f6605b77`).

## Layer-A envtest load-race: project_boundary_push_test.go:685 (debug13b Test 9) — 2026-08-06

Phase-61 regression gate observed `ProjectReconciler — boundary-push bounded auto-retry (debug #13b) Test 9` fail ONLY under all-packages-parallel `make test` load (2/2 full-suite runs), while green at package level (345/345) and 4/4 in label-filtered isolation. Timeline shows the manager-side reconciler reading the full-map stamp as a partial (stale informer under load) → superseding push (extra Job) → the spec's no-churn assertion trips. Same family as the root-fixed pr10 race in this file (`layer-a-envtest-flakes-pr10.md`, house fix: drive-until-observable Eventually); product behavior (idempotent supersede) is not a correctness defect. Phase-61's diff touches no boundary-push logic. Root-fix candidate: apply the pr10 house pattern to the debug13b specs.
