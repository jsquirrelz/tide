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
