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

## Plan 57.1-04

### Reporter's Task materialization always empties `promptPath` for an envelope-only (LangGraph) plan-level child

**Found during:** Task 3's post-promotion dispatch proof (`post-promo-plan-2`,
job `tide-plan-22abcd05-f019-4559-92af-8982897df872-1`) — the real
plan-level LangGraph planner dispatch on the newly-promoted image succeeded
(`exitCode 0`, real schema-constrained `Task` child with all 4 required
fields non-empty, `promptPath: "prompts/57.1-04/hello-again-implement.md"`
in both `envelopes/<uid>/children/*.json` and `out.json.childCRDs`), but the
tide-reporter's materializing Job failed 3× (`Error`,
`BackoffLimitExceeded`) with `spec.promptPath: Invalid value: "":
spec.promptPath in body should be at least 1 chars long`.

**Root cause (confirmed by reading the code, not just observed):**
`internal/reporter/materialize.go:398` unconditionally stamps
`tk.Spec.PromptPath = child.SourcePath` for every materialized `Task`
child — a deliberate design for the CLI (worktree) channel, where
`internal/subagent/anthropic/subagent.go` is the ONLY code path that ever
sets `ChildCRDSpec.SourcePath` (confirmed: `grep -rln SourcePath --include
"*.go"` returns exactly that one production call site plus
`materialize.go`'s own read and `pkg/dispatch/childcrd.go`'s field
declaration — no Python/LangGraph code sets it, ever). For an envelope-only
(LangGraph) `Task`-kind child, `child.SourcePath` is therefore always `""`,
so the reporter overwrites the model's carefully-emitted non-empty
`promptPath` placeholder (which `render_planner_system_prompt("plan")`
explicitly instructs and which the model correctly supplied) with an empty
string, which then fails the CRD's `MinLength=1` admission rule.

**Why not fixed here:** `internal/reporter/materialize.go` is not in this
plan's declared `files_modified` (`.planning/phases/.../57.1-04-phase-rung-billable-proof/`
only). It is a plan-level (Task-kind), ordinary-hierarchy materialization
gap, orthogonal to the PHASE rung's promotion this plan proves — the plan's
own post-promotion-dispatch acceptance criterion (mirroring 57-15's own
precedent, whose `post-promotion-children/` is likewise raw envelope JSON,
not live materialized Task CRDs) only requires the Job to succeed on the
promoted image with schema-constrained children captured, which it does.
Fixing this defect requires a real Go code change (reporter or a Python-side
`SourcePath` stamp for the envelope channel) plus new tests and a full
`make test-int` re-verification — genuine scope creep for a `.planning`-only
evidence plan. It is also NOT new — `git log -- internal/reporter/materialize.go`
shows the `PromptPath = child.SourcePath` line predates this plan (Phase 57
plan 14), and 57-15's own post-promotion dispatch almost certainly hit the
identical gap (its evidence is the same raw-JSON shape, with no reporter
success/failure claim either way).

**Disposition:** out of scope, not fixed. Affects EVERY ordinary
(non-tidepool) plan-level LangGraph planner dispatch that emits a `Task`
child today — worth a dedicated gap-closure plan (e.g. stamp `SourcePath`
on the LangGraph side to the same `envelopes/<uid>/children/<name>.json`
path the pod already writes, mirroring the CLI convention) before the
executor rung (MIG-05/Phase 60) makes this path load-bearing rather than a
proof-only dispatch.

## Plan 57.1-05

### Rogue plan-level planner Job cleanup leaves the Project's own boundary-push condition Failed

**Found during:** Task 2's live cheap-tier milestone-rung lap. After deleting
the documented rogue plan-level planner Job (README step 5 — the hand-authored
scaffold Plan's own ordinary hierarchy dispatch, caught and deleted before it
could spend, same pattern as every prior rung's lap), the Project's own
top-level boundary-push Job (`tide-push-<projectUID>`) went `Failed` after 5
attempts with `tide-push: stage-envelopes: no *.md under
/workspace/envelopes/<planUID> (a planner-completed level must have at least
one)`.

**Root cause (confirmed by reading the log + matching the UID):** the deleted
rogue Job's `TaskUID` equals the scaffold Plan's own UID
(`8bf65cd2-deba-423b-8b5a-1c17caa91569`). Deleting it mid-flight (per the
documented Pitfall-3 pattern) leaves the Plan marked as having a dispatched
planner but with an empty/nonexistent `envelopes/<planUID>/` directory, and
the boundary-push staging step (`tide-push`) scans every "planner-completed"
level's envelope dir for at least one `*.md` artifact, choking on this one
empty entry. All FOUR downstream `tide-push-wave-*` Jobs (the real,
successfully-materialized Phase/Plan continuations) succeeded independently —
only the single top-level Project boundary push is affected.

**Why not fixed here:** `cmd/tide-push/` and `internal/controller/`'s push
staging logic are not in this plan's declared `files_modified` (the four
fixture files + the evidence directory only). This is a side effect of the
documented, cross-rung rogue-Job cleanup workaround (present since plan
57-14's original README), not something specific to the milestone rung, and
it does not block any of this plan's must_haves — `crd-state.txt`'s own
capture scope (`task,phase,milestone,systemcandidate,systemexperiment`)
deliberately excludes `Project`, and the actual mechanism under test (the
shadow-pair dispatch, winner-carry materialization, and the floor evaluator)
all completed and were captured cleanly, independent of this Project-level
condition.

**Disposition:** out of scope, not fixed. Worth a dedicated gap-closure plan:
either the rogue-Job deletion should also clear the Plan's "planner
dispatched" condition it left behind, or `tide-push`'s stage-envelopes scan
should tolerate a level whose planner Job was deleted before completion
(treat as `AwaitingDispatch` again, not "planner-completed with no
artifact"). Affects any fixture in this family that stamps a hand-authored
Plan `Validated` and then deletes the rogue Job it triggers.

## Plan 57.1-07

### Downstream continuation's wider fan-out (3 Milestones) trips credproxy
readiness under single-node kind resource contention

**Found during:** Task 2's live cheap-tier project-rung lap. After the
winner's 3 Milestone children materialized owned by the target Project, the
ordinary hierarchy machinery cascaded them into 3 concurrent milestone-level
-> phase-level -> plan-level planner dispatches. All 3 concurrent plan-level
dispatch pods' `tide-credproxy` sidecar containers failed their readiness
probe repeatedly (`dial tcp ...:8443: connect: connection refused`) and were
killed after ~2 minutes, failing their subagent's Anthropic calls before any
tokens were spent — all 3 `tide-plan-*` Jobs terminated
`Failed`/`BackoffLimitExceeded`, and the Project's own top-level boundary-push
Job subsequently `Failed` as a consequence.

**Root cause:** not confirmed at the code level (out of scope to
investigate — see below); observationally this is resource contention on a
single-node kind cluster under the widest concurrent fan-out this whole
rung ladder has produced (3 Milestones cascading in parallel, vs. the
milestone rung's 3 Phases or the plan/phase rungs' single chains). Zero real
API cost was attributable (confirmed: `Project.Status.Budget.CostSpentCents`
stayed at 137 throughout, unaffected by the 3 failed attempts).

**Why not fixed here:** this plan's file scope (fixture YAML + evidence
directory) touches nothing in the dispatch/credproxy path. All four of this
plan's declared must_haves were confirmed BEFORE this downstream cascade
began; `crd-state.txt`'s capture scope deliberately excludes `Project`,
matching every prior rung's plan.

**Disposition:** out of scope, not fixed. Recommendation for plan 08 (the
project-rung billable proof, which will use real Anthropic calls at every
cascaded level by design): either raise the kind node's CPU/memory headroom
before that lap, or stagger/throttle the winner-carried children's own
downstream dispatch, to avoid the same credproxy-readiness contention at
real (non-zero-cost) API-call scale.
