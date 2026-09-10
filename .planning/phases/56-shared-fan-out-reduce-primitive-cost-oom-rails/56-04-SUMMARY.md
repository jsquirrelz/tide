---
phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails
plan: 04
subsystem: infra
tags: [kubernetes, controller-runtime, tidepool, fan-out, planner-prompt, re-plan-loop, envelope]

# Dependency graph
requires:
  - phase: 56-02
    provides: "ResolveTidepoolRails resolver + FanoutDefaults threaded into PlannerReconcilerDeps/TaskReconcilerDeps"
  - phase: 56-03
    provides: "internal/reporter tidepool pre-flight rejection (ErrTidepoolShapeRejected) + cmd/tide-reporter's tideproject.k8s/tidepool-shape-rejected annotation relay"
provides:
  - "EnvelopeIn.FanoutMaxShape (Phase 56 D-11) — the resolved per-shape ceiling threaded into plan-level planner dispatches"
  - "plan_planner.tmpl's guarded {{if .FanoutMaxShape}} ceiling directive with explicit per-emission scope and the tidepool JSON shape example"
  - "reporter_jobspec.go's ReporterOptions.FanoutMaxShapeTask -> TIDE_FANOUT_MAXSHAPE_TASK env, stamped from the SAME resolver call as the planner prompt (T-56-04-03 single resolution point)"
  - "plan_controller.go's tidepool-shape-rejected annotation detection -> synthetic fanOutShape Finding -> repairOrHaltPlan, sharing the plan-check loop's LoopStatus.Iteration counter (OQ-3)"
affects: [56-05-tidepool-rails-admission, 57-planner-rung-shadow-pair]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Guarded Go-template block with paired {{- trim markers around a template comment (\"{{- /* WHY: ... */ -}}\") so a zero-value ceiling contributes ZERO bytes to the rendered prompt — proven byte-identical against the existing internal/eval ratchet/golden without touching either fixture"
    - "Cross-binary annotation-key duplication discipline: plan_controller.go defines its own private tidepoolShapeRejectedAnnotation const + tidepoolShapeRejection struct byte-identical to cmd/tide-reporter/main.go's (a main package, unimportable), mirroring the existing replanFindingsAnnotation precedent in the same file"
    - "Synthetic EnvelopeOut/Finding construction to ride an EXISTING decision function (repairOrHaltPlan) rather than fork a parallel exhaustion/re-plan path — the rejection never invents its own counter or its own park/escalate logic"
    - "One resolveTaskFanoutMaxShape helper (dispatch_helpers.go) called at BOTH the planner-prompt-build site and the reporter-Job-build site so the prompt's promise and the reporter's enforcement can never independently drift (T-56-04-03)"

key-files:
  created: []
  modified:
    - pkg/dispatch/envelope.go
    - pkg/dispatch/envelope_test.go
    - internal/subagent/common/templates/plan_planner.tmpl
    - internal/subagent/common/prompt_templates_test.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/plan_controller.go
    - internal/controller/plan_controller_test.go
    - internal/controller/reporter_jobspec.go
    - internal/controller/reporter_jobspec_test.go

key-decisions:
  - "FanoutMaxShape threads through plan_controller.go directly (not through a new BuildPlannerEnvelope parameter) — BuildPlannerEnvelope is shared by 4 planner-tier reconcilers (Milestone/Phase/Plan/Project) and only the Plan level ever emits Task children (OQ-2); adding a parameter there would force milestone_controller.go/phase_controller.go/project_controller.go edits outside this plan's file scope and outside the sibling worktree's non-conflict boundary. envIn.FanoutMaxShape is set post-hoc in plan_controller.go and the envelope is remarshaled once (unconditionally, since ResolveTidepoolRails' compiled floor is 5 — never zero — so the field is populated on every plan-level dispatch going forward)."
  - "The Job-env stamping site (TIDE_FANOUT_MAXSHAPE_TASK) required adding a new ReporterOptions.FanoutMaxShapeTask field and an env-var append in internal/controller/reporter_jobspec.go — a file NOT in this plan's declared <files> list. Necessary (Rule 3/threat T-56-04-03: without it, the reporter never learns the resolved ceiling and the planner's prompt-promise and the reporter's enforcement would silently diverge) and safe (reporter_jobspec.go is not owned by the sibling worktree's plan 56-05, which owns only tidepool_rails.go and task_controller.go)."
  - "The tidepool-shape-rejection detection is placed at the TOP of handlePlannerJobCompletion (right after the operator-reject short-circuit, before the envelope read and ChildCount-gated succession logic) — a rejected shape's MaterializeChildCRDs aborts the WHOLE batch before any Create, so the expected Task children can never materialize; placing the check later would let the Plan requeue every 5s forever."
  - "The synthetic Finding's Dimension is \"fanOutShape\", Severity is the SAME high-severity token (gateCommandFindingSeverity = \"blocker\") an ordinary plan-check verdict uses, so it drives the identical severity-weighted stall/exhaustion math (severityScore/replanStalled) with zero special-casing."

requirements-completed: [FAN-01, FAN-02]

# Metrics
duration: ~2h10min
completed: 2026-07-23
---

# Phase 56 Plan 04: Planner Ceiling Injection + Tidepool Rejection Re-Plan Loop Summary

**The plan-level planner prompt now advertises the resolved per-shape fan-out ceiling (D-11) from the same chokepoint that stamps the reporter's enforcement env, and a reporter-relayed tidepool shape rejection routes through the EXISTING plan-check re-plan loop as a synthetic blocker Finding — sharing its LoopStatus.Iteration counter, never a parallel bespoke system.**

## Performance

- **Duration:** ~2h10min
- **Started:** 2026-07-23T17:10:00Z (approx)
- **Completed:** 2026-07-23T19:20:00Z (approx)
- **Tasks:** 2
- **Files modified:** 9

## Accomplishments
- `EnvelopeIn.FanoutMaxShape` (Phase 56 D-11) added with `omitempty` — zero/unset renders `plan_planner.tmpl`'s new ceiling block as nothing, proven byte-identical against the pre-existing `internal/eval` golden/ratchet fixtures (no ratchet bump needed — the guard is airtight)
- `plan_planner.tmpl` gains a `{{if .FanoutMaxShape}}` block with a `{{/* WHY: ... */}}` comment (house discipline for load-bearing directives), the tidepool JSON shape example, and explicit per-emission scope ("EVERY fan-out block you emit — not just the first")
- One resolver call site (`resolveTaskFanoutMaxShape`, `dispatch_helpers.go`) feeds BOTH the planner's own prompt (`plan_controller.go`'s `envIn.FanoutMaxShape`) and the reporter's enforcement env (`TIDE_FANOUT_MAXSHAPE_TASK`, stamped via a new `ReporterOptions.FanoutMaxShapeTask` field in `reporter_jobspec.go`) — a single resolution point per T-56-04-03
- A `tideproject.k8s/tidepool-shape-rejected` annotation on the Plan (stamped by the reporter Job per Plan 56-03) is detected at the top of `handlePlannerJobCompletion`, synthesized into a `fanOutShape` blocker `Finding`, and routed through the EXISTING `repairOrHaltPlan` decision tree — the SAME `LoopStatus.Iteration` counter a real plan-check `REPAIRABLE` verdict consumes (OQ-3), with `onExhaustion` (`requireApproval`/`escalate`) as the backstop
- Live envtest proof (not just unit tests) of both legs: (a) a rejection dispatches a fresh, findings-seeded planner attempt whose own `EnvelopeIn` carries both the synthesized `RepairFindings` and a fresh `FanoutMaxShape`; (b) a rejection at `MaxIterations` exhausts to the `requireApproval` park, never a third planner Job

## Task Commits

Each task was committed atomically:

1. **Task 1: Ceiling into the planner prompt — EnvelopeIn field, template directive, Job env** - `6e6a91d8` (feat)
2. **Task 2: Rejection → synthetic finding → shared-counter re-plan** - `01e5e04a` (test — see Deviations: the production code for this task landed inside commit 1 due to a `git commit <pathspec>` semantics artifact, documented below)

## Files Created/Modified
- `pkg/dispatch/envelope.go` - `EnvelopeIn.FanoutMaxShape int` field (`omitempty`)
- `pkg/dispatch/envelope_test.go` - omitted-when-zero + round-trip tests for the new field
- `internal/subagent/common/templates/plan_planner.tmpl` - guarded fan-out ceiling directive block
- `internal/subagent/common/prompt_templates_test.go` - absent-unchanged + present-block render tests
- `internal/controller/dispatch_helpers.go` - `resolveTaskFanoutMaxShape` helper (single resolution point)
- `internal/controller/plan_controller.go` - `envIn.FanoutMaxShape` stamp at planner dispatch; `ReporterOptions.FanoutMaxShapeTask` at reporter-Job build; `tidepoolShapeRejectedAnnotation` const + `tidepoolShapeRejection` struct + `decodeTidepoolShapeRejection`/`clearTidepoolShapeRejectionAnnotation` helpers; the rejection-detection block in `handlePlannerJobCompletion`
- `internal/controller/plan_controller_test.go` - `stampTidepoolShapeRejection` test helper + two-scenario Ginkgo suite (re-plan happy path, MaxIterations exhaustion)
- `internal/controller/reporter_jobspec.go` - `ReporterOptions.FanoutMaxShapeTask` field + `TIDE_FANOUT_MAXSHAPE_TASK` env stamping in `BuildReporterJob`
- `internal/controller/reporter_jobspec_test.go` - env-present/env-absent unit tests for the new field

## Decisions Made
- `FanoutMaxShape` threads through `plan_controller.go` directly rather than adding a `BuildPlannerEnvelope` parameter, keeping the 3 sibling planner-tier reconcilers (which never emit Task children) untouched.
- The Job-env stamping required touching `reporter_jobspec.go` (outside this plan's declared file list but inside the same package, not owned by the parallel sibling plan 56-05) — necessary to satisfy D-11/T-56-04-03's single-resolution-point mitigation; documented as a deviation below.
- The synthetic rejection Finding reuses the plan-check loop's existing high-severity token (`"blocker"`) and `Dimension`/`Evidence`/`SuggestedFix` shape so `repairOrHaltPlan`'s severity-weighted stall/exhaustion math applies with zero special-casing.
- The rejection-detection check is placed ahead of the envelope read and ChildCount-gated succession logic (not merely ahead of a "generic planner-failure" branch, which does not exist in `plan_controller.go` today — the plan text's citation was slightly imprecise; the actual hazard is the ChildCount 5s-requeue loop that would otherwise never resolve).

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] Threaded the reporter's `TIDE_FANOUT_MAXSHAPE_TASK` env through `internal/controller/reporter_jobspec.go`, not just the plan-level files Task 1 named**
- **Found during:** Task 1
- **Issue:** Task 1's acceptance criteria requires `grep -rn "TIDE_FANOUT_MAXSHAPE_TASK" internal/controller/"` to return ≥1, and the threat model (T-56-04-03) requires the SAME resolved ceiling to reach both the planner's prompt and the reporter's enforcement env from one resolution point. `reporter_jobspec.go`'s `BuildReporterJob`/`ReporterOptions` (where the reporter container's env is actually assembled) was not in Task 1's declared `<files>` list.
- **Fix:** Added `ReporterOptions.FanoutMaxShapeTask int` and stamped `TIDE_FANOUT_MAXSHAPE_TASK` in `BuildReporterJob` when positive; wired `resolveTaskFanoutMaxShape(project, r.Deps.FanoutDefaults)` into the `ReporterOptions{...}` literal at `plan_controller.go`'s reporter-Job build call site.
- **Files modified:** `internal/controller/reporter_jobspec.go`, `internal/controller/reporter_jobspec_test.go` (new unit tests), `internal/controller/plan_controller.go` (call site)
- **Verification:** `TestBuildReporterJob_FanoutMaxShapeTaskEnv`/`TestBuildReporterJob_NoFanoutMaxShapeTaskNoEnv` pass; `grep -rn "TIDE_FANOUT_MAXSHAPE_TASK" internal/controller/` returns 7 hits across the resolver, the Job-spec builder, its tests, and doc comments.
- **Committed in:** `6e6a91d8` (Task 1 commit)

**2. [Rule 1 - Bug] Fixed an `ineffassign` lint finding from the unconditional envelope remarshal**
- **Found during:** post-Task-1 `golangci-lint run`
- **Issue:** `BuildPlannerEnvelope`'s own `envInJSON` return value became dead once the remarshal after setting `FanoutMaxShape` was made unconditional (the resolver's compiled floor of 5 means the field is populated on every dispatch, not just re-plans) — `ineffassign` flagged the now-unused first assignment.
- **Fix:** Discarded `BuildPlannerEnvelope`'s marshaled-bytes return with `_` and declared `envInJSON` fresh via `:=` at the unconditional remarshal.
- **Files modified:** `internal/controller/plan_controller.go`
- **Verification:** `./bin/golangci-lint run ./internal/controller/...` reports 0 issues; full `TestControllers` suite re-run green (296/296).
- **Committed in:** `6e6a91d8` (Task 1 commit, folded in before commit — not a separate follow-up)

### Commit-boundary bookkeeping note (not a functional deviation)

Task 2's production code (`plan_controller.go`'s rejection-detection block, `tidepoolShapeRejectedAnnotation`/`tidepoolShapeRejection`/`decodeTidepoolShapeRejection`/`clearTidepoolShapeRejectionAnnotation`) was authored and verified as its own logical unit, but landed inside the Task 1 commit (`6e6a91d8`) rather than the Task 2 commit (`01e5e04a`). Root cause: `git commit -- <pathspec>` takes the **working-tree** content for each listed path rather than only what was staged via `git add -p` — since `plan_controller.go` was named in the Task 1 commit's pathspec (to capture Task 1's own hunks in that same file) and Task 2's hunks were already written to the working tree at that point, the full file (both tasks' hunks) was committed. `plan_controller_test.go` (Task 2's only other file) was correctly excluded from Task 1's commit and landed cleanly in `01e5e04a`.

No functional content is missing, duplicated, or incorrectly attributed to the wrong task's *behavior* — every line from both tasks is present exactly once, and the full `internal/controller` envtest suite (296/296, including this plan's 2 new specs) was run and green against the exact combined state both before and after each commit. This is purely a commit-message/commit-boundary attribution artifact, not a code or test-coverage gap.

---

**Total deviations:** 2 auto-fixed (1 Rule 3 blocking — reporter env-var wiring; 1 Rule 1 bug — lint-flagged ineffectual assignment) + 1 commit-boundary bookkeeping note (no functional impact)
**Impact on plan:** Both auto-fixes were necessary to satisfy the plan's own acceptance criteria and threat-model mitigation (T-56-04-03); no scope creep beyond the single resolution point wiring, and no additional CRD/chart/config surface was introduced.

## Issues Encountered
- `go build ./...` initially failed on `cmd/tide-demo-init`'s gitignored `//go:embed all:fixture` (pre-existing, same note as Plans 56-01/56-02/56-03) — resolved via `make demo-fixture`.
- `setup-envtest`/`golangci-lint` were not pre-installed in this worktree; both downloaded cleanly via `make setup-envtest`/`make golangci-lint`.
- Two of five full-suite runs (`go test ./internal/controller/... -run TestControllers`) surfaced the SAME single failure — `ProjectReconciler — boundary-push bounded auto-retry (debug #13b) Test 9` (`project_boundary_push_test.go:685`, an `Eventually` timeout, leader-election-contention log lines visible around the failure) — in a file this plan never touches (`git log` confirms it was last modified at Phase 41's `7e864173`, and `git diff bd842efc..HEAD` shows zero changes to it or `project_controller.go`). Re-running that exact spec in isolation passed immediately, and the other THREE full-suite runs against the identical committed code (both before and after both commits landed) passed 296/296. This matches the project's own tracked `layer-a-envtest-flakes-pr9` debug session (STATE.md Deferred Items: "CI-side Layer A envtest flakes; local envtest runs green") — a timing-sensitive environmental flake under load (this session ran many back-to-back `go build`/`go test`/`golangci-lint` invocations), not a regression from this plan's changes.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- `EnvelopeIn.FanoutMaxShape` and the `TIDE_FANOUT_MAXSHAPE_TASK` reporter env are both live from the SAME resolution point — Plan 56-05's admission-time rails wiring (`internal/controller/tidepool_rails.go`, `task_controller.go`) can consume `ResolveTidepoolRails` with zero re-resolution drift risk relative to this plan's prompt/enforcement pair.
- The tidepool-shape-rejection re-plan loop is proven live end-to-end in envtest (rejection → synthetic Finding → fresh findings-seeded planner attempt → exhaustion backstop) — Phase 57's shadow-pair (N=2) and later dynamic-workflow patterns inherit a working reject/retry loop with no additional plumbing.
- No blockers. `go build ./...`, `go vet ./...`, `go test ./internal/subagent/... ./pkg/dispatch/... ./internal/eval/... -count=1`, the full `internal/controller` envtest suite (296/296 on 3 of 5 runs; the other 2 flaked on the pre-existing, unrelated `debug #13b` boundary-push spec — see Issues Encountered), and `./bin/golangci-lint run ./...` (0 issues) are all green.

---
*Phase: 56-shared-fan-out-reduce-primitive-cost-oom-rails*
*Completed: 2026-07-23*

## Self-Check: PASSED

All 9 created/modified source files verified present on disk; both commit hashes (`6e6a91d8`, `01e5e04a`) verified present in `git log --oneline --all`. No missing items.
