---
phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati
plan: 07
subsystem: infra
tags: [kubernetes, controller-runtime, dispatch, tidepool, fan-out, langgraph]

# Dependency graph
requires:
  - phase: 57
    provides: "57-03's schema — DispatchOverride, TidepoolSpec.Rung, TaskSpec.DispatchOverride/Rung, ExpandTidepool's per-sibling materialization"
provides:
  - "override-aware image/provider resolution (resolveTaskImage, resolveTaskProvider, dispatchLevelForTask) layered ahead of the existing resolveImage/ResolveProvider precedence chains"
  - "a rung-marked Task dispatches as a genuine planner (Role=planner, Level=<rung>, planner caps, matching token) instead of an executor look-alike"
  - "live envtest proof that a shadow-pair sibling's dispatch Job references its own overridden image and carries a role=planner/level=plan envelope"
affects: [58, 59, 60, 61]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Task-scoped resolver wrappers (resolveTaskImage/resolveTaskProvider) layer a higher-precedence tier ahead of the existing level-keyed resolvers without touching their signatures"
    - "dispatchLevelForTask centralizes the rung->dispatch-level selection so every caller stays consistent with the single levelOverrideKey mapping table"
    - "BuildOptions.Kind for a Task's own dispatch Job stays JobKindExecutor unconditionally — Kind drives podjob.JobName's naming/lookup contract; only the token/caps floor widens for a rung-marked dispatch, never the Job's own naming identity"

key-files:
  created: []
  modified:
    - internal/controller/dispatch_helpers.go
    - internal/controller/task_controller.go
    - internal/controller/dispatch_helpers_test.go
    - internal/controller/tidepool_test.go
    - internal/controller/tidepool_schema_test.go

key-decisions:
  - "BuildOptions.Kind stays JobKindExecutor unconditionally at every Task-owned Job-build site (createDispatchJob, dispatchRepairAttempt, dispatchTidepoolJudge) — switching it to JobKindPlanner for a rung-marked dispatch would route jobspec.go's naming switch through PlannerJobName instead of JobName(taskUID, attempt), breaking checkRunningState's exact-match Get() lookup and silently stalling the Task forever. Only the signed token's validity (and, transitively, the caps floor DefaultCaps returns) widens to the planner floor when a rung is declared."
  - "The rung branch lives inside buildEnvelopeIn (shared by both the plain dispatch path and TASK-02's dispatchRepairAttempt), not duplicated per call site, so a rung-marked sibling's repaired attempt also dispatches planner-shaped consistently with its first attempt."
  - "dispatchTidepoolJudge (the reduce CR's own LLM judge dispatch) is left untouched for Kind/caps — its resolveImage call becomes resolveTaskImage for consistency, but since the reduce CR's DispatchOverride/Rung are always nil/empty (plan 57-03 invariant), this resolves byte-identically; the reduce CR structurally cannot take the rung branch (buildEnvelopeIn is never called for it)."

requirements-completed: [SYS-02, MIG-04, MIG-01]

duration: ~35min
completed: 2026-07-24
---

# Phase 57 Plan 07: Dispatch-side rung and per-sibling override wiring Summary

**A tidepool sibling's `DispatchOverride` now actually selects its Job's image/vendor/model, and a `Rung`-marked sibling dispatches as a genuine planner (Role=planner, Level=<rung>) with planner-floor caps and a matching token — proven live via envtest on the Job's own container image and decoded envelope, not just the resolver's return value.**

## Performance

- **Duration:** ~35 min
- **Started:** 2026-07-24T21:20:00-04:00 (approx)
- **Completed:** 2026-07-24T22:00:00-04:00 (approx)
- **Tasks:** 3
- **Files modified:** 5

## Accomplishments
- `resolveTaskImage`/`resolveTaskProvider`/`dispatchLevelForTask` insert the per-sibling override and rung-aware level selection at the top of the existing `resolveImage`/`ResolveProvider` precedence chains without touching either function's signature — every existing planner call site is byte-identical.
- `task_controller.go`'s executor envelope builder (`buildEnvelopeIn`, shared by the plain dispatch path and the TASK-02 repair-attempt path) branches to a planner-shaped envelope (`Role="planner"`, `Level=<rung>`, `Dispatch: &DispatchMeta{ParentName: task.Name}`) when a rung is declared, explicitly guarded against the group's reduce CR.
- The signed token's validity (and the caps floor feeding it) widens to the planner floor for a rung-marked dispatch, while the Job's own naming/lookup identity (`BuildOptions.Kind`) deliberately stays `JobKindExecutor` everywhere a Task owns its dispatch Job — this was the plan's one real landmine (see Deviations).
- Live envtest proof: a `Rung="plan"` shadow-pair group with two `SiblingOverrides` expands into two siblings, each dispatches on its OWN container image, and each Job's decoded envelope carries `role: "planner"`, `level: "plan"` — while the reduce CR's own path (nil override, empty rung, zero-Job quorum convergence) is unaffected.

## Task Commits

1. **Task 1: Insert the dispatch override at the top of the image and provider chains** - `25cf7eca` (feat)
2. **Task 2: Branch the Task dispatch on the rung marker and use the override-aware resolvers** - `b953ce81` (feat)
3. **Task 3: Envtest coverage for override resolution, rung dispatch, and CEL admission** - `55a31382` (test)

**Plan metadata:** (this commit) `docs: complete 57-07 plan`

## Files Created/Modified
- `internal/controller/dispatch_helpers.go` - `dispatchLevelForTask`, `resolveTaskImage`, `resolveTaskProvider` wrappers
- `internal/controller/task_controller.go` - all four `resolveImage(project, "task", ...)` sites (dispatch, SelfInstruments, reduce-judge, repair-attempt) switched to `resolveTaskImage`; `buildEnvelopeIn`'s rung branch; token/caps widening in `prepareDispatch` and `dispatchRepairAttempt`
- `internal/controller/dispatch_helpers_test.go` - `TestDispatchLevelForTask`, `TestResolveTaskImage`, `TestResolveTaskProvider`
- `internal/controller/tidepool_test.go` - live envtest spec for the shadow-pair dispatch (Job image + decoded envelope)
- `internal/controller/tidepool_schema_test.go` - CEL admission cases for `siblingOverrides` count mismatch (reject) and exact-n match (accept)

## Decisions Made
- See `key-decisions` in frontmatter — the `BuildOptions.Kind` invariant (stays `JobKindExecutor` for every Task-owned dispatch Job) is the load-bearing one: it prevents a rung-marked sibling's dispatch Job from silently becoming unfindable by `checkRunningState`'s deterministic `podjob.JobName(task.UID, attempt)` lookup.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug avoidance / architectural boundary respected] Discovered and avoided a Job-naming landmine in the plan's literal "pass podjob.JobKindPlanner" instruction**
- **Found during:** Task 2
- **Issue:** The plan's action text says to "pass `podjob.JobKindPlanner` instead of `JobKindExecutor`" for the dispatch Job's caps. Taken literally at `BuildOptions.Kind` (the field passed into `podjob.BuildJobSpec`), this would have switched `jobspec.go`'s internal naming switch from `JobName(opts.Task.UID, opts.Attempt)` ("tide-task-{uid}-{attempt}") to `PlannerJobName(opts.Level, parentUID, opts.Attempt)` ("tide-{level}-{uid}-{attempt}") for any non-"task" rung — silently breaking `checkRunningState`'s exact-match `Get()` lookup (`podjob.JobName(task.UID, task.Status.Attempt)`) and stalling a rung-marked Task in `Running` forever (NotFound is treated as `shouldHalt: true`, no re-dispatch).
- **Fix:** `BuildOptions.Kind` stays `JobKindExecutor` unconditionally at every Task-owned Job-build site (`createDispatchJob`, `dispatchRepairAttempt`, `dispatchTidepoolJudge` — the last untouched by design). Only the token-minting caps computation (`prepareDispatch`, `dispatchRepairAttempt`) widens to `podjob.JobKindPlanner` when `dispatchLevelForTask(task) != "task"`, satisfying the plan's stated threat mitigation (T-57-07-03: a planner-floor dispatch never carries an executor-floor token that could expire mid-run) without touching Job naming/lookup. `internal/dispatch/podjob/jobspec.go` (out of this plan's `files_modified`) was correctly left untouched.
- **Files modified:** `internal/controller/task_controller.go` (already counted in Task 2's commit)
- **Verification:** `go test ./internal/controller/...` full suite (313 specs) passes, including the existing `checkRunningState`-dependent dispatch specs and the new shadow-pair spec's own `Get()` lookup by `podjob.JobName(dispatched.UID, dispatched.Status.Attempt)`.
- **Committed in:** `b953ce81` (Task 2 commit)

**2. [Rule 1 - Minor] Extended the logging call at the primary dispatch site to use the rung-aware resolvers**
- **Found during:** Task 2
- **Issue:** `createDispatchJob`'s "resolved subagent dispatch" log line called the bare `resolveImage`/`ResolveProvider` at `"task"` even after `resolvedImage` itself became override/rung-aware, which would have logged a mismatched (image, model) pair for a rung-marked or overridden dispatch.
- **Fix:** Switched the log line's model resolution to `resolveTaskProvider` and the logged `"level"` field to `dispatchLevelForTask(task)`.
- **Files modified:** `internal/controller/task_controller.go` (already counted in Task 2's commit)
- **Verification:** `go build`/`go vet` clean; covered incidentally by the same dispatch specs.
- **Committed in:** `b953ce81` (Task 2 commit)

---

**Total deviations:** 2 auto-fixed (both Rule 1 — bug avoidance / consistency, no scope creep beyond the plan's own stated files/threat model)
**Impact on plan:** The Job-naming landmine avoidance is a strict improvement over a literal reading of the plan's action text; it achieves the plan's own stated `must_haves` (rung dispatches as planner with planner caps/token) and threat mitigation (T-57-07-03) without the silent dispatch-stall regression a literal reading would have introduced.

## Issues Encountered
- **Pre-existing `goconst` lint finding** (`internal/controller/span_emission.go:206`, `string \`planner\` has 3 occurrences`) — verified via `git show d22ff49d:...` that this predates any 57-07 work (3 code-level occurrences already existed before this plan) and the finding's reported count/location is byte-identical before and after this plan's changes. Logged to `deferred-items.md` rather than fixed (out of this plan's scope/files).
- **One flaky `make test` failure** (`ProjectReconciler — boundary-push bounded auto-retry (debug #13b)`, `project_boundary_push_test.go:685`, a 5s `Eventually` timeout) surfaced only under `make test`'s parallel-package CPU contention. Verified as environmental, not a regression: zero diff in that file's history since before this plan (`git diff --stat d22ff49d HEAD -- internal/controller/project_boundary_push_test.go` empty), and an isolated re-run of the exact failing spec (`-ginkgo.focus="debug #13b"`) passed 10/10. The full non-`-short` `internal/controller` suite (313/313 specs, run standalone) passed cleanly.
- **Pre-existing `go build ./...` failure on `cmd/tide-demo-init`** (`pattern all:fixture: no matching files found`) — already documented in this phase's `deferred-items.md` from plan 57-04; reconfirmed unrelated (`go build ./internal/... ./api/... ./pkg/...` exits 0).

## User Setup Required
None - no external service configuration required.

## Next Phase Readiness
- SC3's dispatch half is complete: a tidepool group with `Rung` + `SiblingOverrides` now produces a real shadow-pair dispatch divergence (different images, planner-shaped envelope), closing the gap plan 57-03 (schema-only) left open.
- Ready for downstream phases (58/59/60/61) that consume real dispatch-time divergence between siblings for judge-panel/generate-filter/tournament patterns.
- T-57-07-01 (an LLM-authored child emitting `dispatchOverride`/`rung` to change its own runtime) is `mitigate`-dispositioned in this plan's threat model as reachable-but-gated by the existing `MaterializeChildCRDs` allowlist; flagged there for a future phase to decide whether authored `dispatchOverride` should be restricted to operator-applied Tasks only.

---
*Phase: 57-write-capable-langgraph-authoring-image-planner-rung-migrati*
*Completed: 2026-07-24*

## Self-Check: PASSED

All 5 files_modified paths verified present; all 4 commit hashes (25cf7eca, b953ce81, 55a31382, 9c6facf2) verified present in git log.
