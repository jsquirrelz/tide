# Deferred Items — Phase 57.1

Out-of-scope discoveries logged during plan execution, per the executor's
SCOPE BOUNDARY rule. Not fixed here.

## Plan 57.1-01

### Pre-existing envtest CPU-contention flakiness (internal/controller Ginkgo suite)

**Found during:** `make test` verification for Task 2/3.

**Symptom:** Running the full `internal/controller` Ginkgo suite (321+
specs) under CPU contention intermittently trips a DIFFERENT spec's
`Eventually(...).Should(...)` 5s timeout each run — observed failures on
two unrelated pre-existing specs in back-to-back runs:
`project_boundary_push_test.go` "Test 9: succeeded Job already stamped
with the FULL cumulative map" and `task_verify_dispatch_test.go` "preserves
the legacy exit-0 -> Succeeded path for a Task with no verification
contract (OQ2)". Neither test's file, nor any file in its dependency
chain, is touched by this plan's diff.

**Root cause (confirmed by git-archaeology, not just claimed):** a git
worktree pinned at the plan's base commit (`f4312030`, before any 57.1-01
changes) reproduces the identical `project_boundary_push_test.go` Test 9
failure on a second run, and passes clean on a first run — proving the
flake is pre-existing and order/load-sensitive, not caused by this plan's
diff. A subsequent run with `go test -p 1` (serialized package execution,
lower CPU contention) passed the full `internal/controller` suite clean.
This matches the already-tracked `layer-a-envtest-flakes-pr9` deferred
item (STATE.md Deferred Items) and the CLAUDE.md-documented
"Constrained-VM full-suite recipe" contention note.

**Verification impact:** none — `go test ./internal/controller/ -run
'TestEnsureRungWinnerCarried|MixedFleet' -count=1` (Task 1+3's unit
coverage) and the `-ginkgo.focus="phase571|winner-carrier"` targeted
envtest run (Task 2's new specs + all pre-existing plan-rung specs) both
pass deterministically in isolation. A subsequent full `make test` run
(machine settled) passed 0 FAIL across every package, including
`internal/controller`.

**Disposition:** out of scope for this plan (Rule 1 auto-fix does not
apply — the failure is not caused by this plan's changes). Not fixed.
Carried forward under the existing `layer-a-envtest-flakes-pr9`
investigation.

## Plan 57.1-03

### `phase_planner.tmpl`'s JSON emission example names a non-existent `PlanSpec.filesTouched` field

**Found during:** Task 2's live cheap-tier phase-rung lap — the floor
evaluator's `REPAIRABLE` verdict (see `57.1-03-phase-rung-mechanics/DEFECTS.md`
Defect #2 for full detail).

**Symptom:** `internal/subagent/common/templates/phase_planner.tmpl`'s
committed JSON emission-contract example shows `"filesTouched": []` (and the
CLI sibling additionally authored `objective`/`wave` fields) as part of a
Plan's `spec` — none of `objective`/`filesTouched`/`wave` exist on the real
`PlanSpec` (`api/v1alpha3/plan_types.go`: only `phaseRef`, `dependsOn`,
`sharedContext`, `verification`). `internal/reporter/materialize.go` silently
drops the unrecognized fields at materialization (confirmed: the real
materialized Plan CRDs' `.spec` carries only `phaseRef`+`dependsOn`
[where authored]+`verification`), so this has cost nothing functionally to
date — but it inflated a floor-evaluator finding into a misleading
`REPAIRABLE`/`major` "schema completeness regression" against a LangGraph
candidate whose emission (authored fresh against the real `PlanSpec` schema
by this plan's `render_planner_system_prompt("phase")` fix) is actually
MORE schema-faithful, not less.

**Disposition:** out of scope for this plan (`phase_planner.tmpl` is not in
plan 57.1-03's declared `files_modified`; the fix does not touch the fixture
re-pointing or the LangGraph defect this plan targets, and no must_have
depends on it). Not fixed. Recommended follow-up: trim
`phase_planner.tmpl`'s JSON example to the real `PlanSpec` shape
(`{phaseRef, dependsOn}` only) plus its byte ratchet, in a future
gap-closure plan or the phase-rung billable lap (plan 04).
