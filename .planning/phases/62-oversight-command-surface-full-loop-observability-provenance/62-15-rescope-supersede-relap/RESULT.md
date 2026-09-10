# Phase 62 Plan 15 — Rescope-Supersede Re-lap Evidence

Live re-verification of the 62-14 RESULT.md §2c defect (the approve-triggered
supersede cascade culling the just-approved anchor node itself) on a fresh
`tide-test` kind cluster, stub subagents only (D-14), following the
constrained-VM recipe literally: delete → recreate → pre-warm → full
`test-int-kind-prep` → the new spec → the three pre-existing oversight specs
→ teardown. Full command-by-command transcript: `run.log`.

## 0. Environment

- Cluster: kind `tide-test`, deleted and recreated fresh for this re-lap,
  torn down at the end (`run.log`'s final block: `kind get clusters` →
  `No kind clusters found.`).
- Images (all `:test`, built from this plan's own commit tree —
  `internal/controller/cull_cascade.go`'s Task 1 fix AND
  `internal/reporter/materialize.go`'s Task 2 fix are both baked into
  `controller:test` and `tide-reporter:test` respectively), `imagePullPolicy:
  IfNotPresent`, kind-loaded via `make test-int-kind-prep` (`run.log`
  `MAKE_TEST_INT_KIND_PREP_EXIT=0`).
- `bin/tide` built fresh by `test-int-kind-prep` (`go build -o bin/tide
  ./cmd/tide`) and exported as `TIDE_BINARY` — the live re-lap's approve step
  runs the REAL CLI binary, not a direct annotation patch.
- Proof tier: stub subagents only throughout (D-14/D-62-15e). Every dispatch
  observed during this re-lap (project/milestone/phase/plan/task planner and
  executor Jobs alike) resolved to `ghcr.io/jsquirrelz/tide-stub-subagent:test`
  (confirmed live via manager logs during the debugging passes that preceded
  this clean run: `"model":"stub","image":"ghcr.io/jsquirrelz/tide-stub-subagent:test"`
  on every `"resolved subagent dispatch"` line for every level). No real
  `ANTHROPIC_API_KEY` was ever configured — `tide-provider-secret` in the
  fixture namespace carries the same dummy base64 value every other 62-13/
  62-14 fixture uses (`dGVzdC1hcGkta2V5LXN0dWItc3ViYWdlbnQtZG9lcy1ub3QtdXNlLWl0`
  = `test-api-key-stub-subagent-does-not-use-it`). **Total spend: $0.00.**

## 1. Fixture (leaf-to-root apply order, 62-14 RESULT.md §0)

Applied Task → Plan → Phase → Milestone → Project (`oversight_verbs_test.go`'s
`TestOversightRescopeSupersedeSparesAnchor`, this plan's Task 2): a Project
with the default `Gates.Phase="auto"` gate profile (newStubProject's
default), one Milestone whose ONLY Phase is the anchor
(`rescope-supersede-anchor-phase`), one old Plan/Task under it
(`wait-for-signal` + a 300s wall-clock cap for a deterministic in-flight Pod).

**Finding during Task 2 authoring (documented, not silently routed around):**
the FIRST attempt at this fixture used the SAME root-to-leaf apply order the
three older `oversight_verbs_test.go` specs use (Project → Milestone → Phase
→ Plan → Task). That raced the anchor Phase's own "already materialized, skip
dispatch" idempotency guard exactly as 62-14 RESULT.md §0 documents: the
Phase's first reconcile fired before the old Plan fixture existed and
dispatched a spurious extra planner. Re-authored leaf-to-root per the read
list's own citation of that lesson; the spec's final form applies Task → Plan
→ Phase → Milestone → Project.

## 2. Live sequence

### 2a. Old Task reaches a running dispatch, then rescope fires

```
$ kubectl get task rescope-supersede-old-task -n oversight-rescope-supersede-test -o jsonpath='{.status.phase}'
Running
```

`e.rescopePhase(ns, "rescope-supersede-anchor-phase", 1)` patches
`spec.rescope` (revision 1) — the same trigger `tide rescope` itself patches.

### 2b. ConditionRescopeHold=True/RescopeInProgress, in-flight pod gone

Captured live via a concurrent poller (3s interval) run alongside the test:

```
=== poll 20 @ 2026-08-07T10:07:16Z ===
phase.tideproject.k8s/rescope-supersede-anchor-phase   Running
task.tideproject.k8s/rescope-supersede-old-task        Running
--- anchor phase conditions ---
[{"lastTransitionTime":"2026-08-07T10:07:14Z","message":"Rescope in progress:
dispatch under this node is held while the goal is re-planned...",
"reason":"RescopeInProgress","status":"True","type":"RescopeHold"}, ...]
--- pods ---
tide-phase-b8a5a17b-...-1-vdctn   0/2   Init:1/2   ...
tide-task-183472f3-...-1-8nrhq    0/2   Completed  ...   (about to be deleted)
```

5 seconds later, the old Task's in-flight Pod is confirmed gone:

```
=== poll 21 @ 2026-08-07T10:07:19Z ===
phase.tideproject.k8s/rescope-supersede-anchor-phase   Running
task.tideproject.k8s/rescope-supersede-old-task        Running
--- pods ---
tide-phase-b8a5a17b-...-1-vdctn   0/2   Completed   ...
(no tide-task-* pod listed — the old Task's dispatch Pod is gone)
```

### 2c. Anchor reaches AwaitingApproval DESPITE the project's `auto` gate profile

9 seconds after the hold was set (D-62-15d: the spec approves immediately on
first observing this state, no settling wait):

```
=== poll 22 @ 2026-08-07T10:07:23Z ===
phase.tideproject.k8s/rescope-supersede-anchor-phase   AwaitingApproval
--- anchor phase conditions ---
[..., {"lastTransitionTime":"2026-08-07T10:07:23Z","message":"Re-plan parked —
review the re-planned artifact above. Approving replaces the old subtree: it
will be culled and its unspent budget refunded.","reason":"AwaitingApproval",
"status":"True","type":"WaveOrLevelPaused"}]
```

`rescopeForcesApprovalPark`'s unconditional override fired correctly against
a project whose `spec.gates.phase == "auto"`.

### 2d. `tide approve` (the REAL binary) — old subtree culled, anchor survives, fresh Plan appears

```
$ bin/tide --kubeconfig <kubeconfig> -n oversight-rescope-supersede-test approve rescope-supersede-project
```

3 seconds later:

```
=== poll 23 @ 2026-08-07T10:07:26Z ===
phase.tideproject.k8s/rescope-supersede-anchor-phase   Running
plan.tideproject.k8s/rescope-supersede-old-plan        Culled
plan.tideproject.k8s/stub-plan-1                       Running     <- FRESH re-plan's own child, no supersede label
task.tideproject.k8s/rescope-supersede-old-task        Culled
--- anchor phase conditions ---
[{"...","reason":"PlannerDispatched", ...},
 {"lastTransitionTime":"2026-08-07T10:07:23Z","message":"Phase approved;
 children will dispatch","reason":"ApprovedByUser","status":"False",
 "type":"WaveOrLevelPaused"}]
```

`ConditionRescopeHold` is absent from the conditions array (removed) — the
anchor Phase itself is `Running`, NOT `Culled`, and the fresh re-plan's own
child Plan (`stub-plan-1`, the stub planner's deterministic phase-level
output name) has already materialized carrying no
`tideproject.k8s/superseded-by-rescope` label.

### 2e. `consistently` window — the anchor and its Milestone never flip to Culled

The spec's own `consistently(20*time.Second, ...)` checks (mirroring the
20s windows the three pre-existing specs already use) held for the full
window on both the anchor Phase and the owning Milestone
(`rescope-supersede-milestone`) — neither node's Status.Phase was ever
observed as `Culled` at any poll point across the whole run.

### 2f. Final state — dispatch fully resumed

```
=== poll 38 @ 2026-08-07T10:08:15Z ===
project.tideproject.k8s/rescope-supersede-project      Running   True
milestone.tideproject.k8s/rescope-supersede-milestone            (never Culled)
phase.tideproject.k8s/rescope-supersede-anchor-phase   Running
plan.tideproject.k8s/rescope-supersede-old-plan        Culled
plan.tideproject.k8s/stub-plan-1                       Succeeded
task.tideproject.k8s/rescope-supersede-old-task        Culled
task.tideproject.k8s/stub-task-1                       Succeeded
```

The fresh re-plan's own Task (`stub-task-1`) dispatched and reached
`Succeeded` — dispatch resumed fully under the surviving anchor.

(An unrelated, harmless observation: this fixture also triggers a spurious
Project-level initial planner dispatch of its own — same class of
first-reconcile-races-a-not-yet-visible-child noted in §1, but at the
Project→Milestone level, materializing an orphan `stub-milestone-1` subtree
disconnected from the named `rescope-supersede-milestone` this spec asserts
on. It does not affect any assertion this spec makes and was left alone —
recorded here for honesty, not silently hidden.)

## 3. Second defect found live: `internal/reporter/materialize.go`

The first attempt at this re-lap (post the leaf-to-root fixture fix) still
failed: `freshChildPlanUnderPhase` timed out after 60s with no unlabeled Plan
ever appearing under the anchor, even though the rescope-triggered planner
Job and its reporter Job both completed successfully.

**Root cause (code-read + RED-first regression):**
`internal/reporter/materialize.go`'s `ChildrenAlreadyMaterialized` — the
idempotency guard `cmd/tide-reporter`'s reader Job calls before
materializing a planner's emitted children — counts ANY existing Plan whose
`Spec.PhaseRef` matches the parent Phase's name as "already materialized",
with no exclusion for a Plan carrying
`owner.LabelSupersededByRescope`. The reconciler-side dispatch guard
(`phase_controller.go`'s `reconcilePlannerDispatch`, and its milestone/plan/
project siblings) already excludes a rescope-superseded child via
`rescopeChildExcluded` (`rescope_hold.go`) — this reporter-side guard is its
un-excluded twin. Consequence: the rescope-triggered planner Job ran to
completion and emitted a fresh `Plan` child, but the reporter refused to
create it because the OLD, still-visible (D-01: "held, inert, but visible")
Plan already satisfied the specRef match — silently starving every
rescope-triggered re-plan of its own children forever. A rescoped node's
`ConditionRescopeHold` could hold indefinitely with dispatch never resuming,
regardless of the Task 1 roll-up fix.

**Root-fixed, RED-first** (`internal/reporter/materialize_test.go`):
- `TestChildrenAlreadyMaterialized_RescopeSupersededChildExcluded` — confirmed
  RED (`ChildrenAlreadyMaterialized = true with only a rescope-superseded
  child present; want false`) before the fix.
- `TestChildrenAlreadyMaterialized_OrdinaryChildStillGuards` — the
  preservation half (an ordinary, non-superseded existing child still counts),
  green before and after.
- Fix: a new `rescopeSupersededChild` helper (checking
  `owner.LabelSupersededByRescope`, duplicated rather than imported —
  `internal/reporter` is deliberately `internal/controller`-import-free per
  the file's own doc comment) is consulted in all four `ChildrenAlreadyMaterialized`
  switch cases before the specRef/ownerRef match.
- `go test ./internal/reporter/... -count=1`: green (`ok
  github.com/jsquirrelz/tide/internal/reporter`).
- `tide-reporter:test` image rebuilt and kind-loaded with the fix before the
  clean recipe run this RESULT.md documents.

This defect is out of this plan's originally declared `files_modified` set
(`internal/reporter/materialize.go`, `internal/reporter/materialize_test.go`)
but is squarely Rule 1 (broken behavior — violates the same D-01 contract
Task 1 fixes) / Rule 3 (blocking — no test-side workaround exists; the fix
is required for this plan's own Task 2 success criterion to be achievable at
all) per the executor's deviation rules, and is documented in full here and
in the task commit.

## 4. `go test` invocations — exit status + FAIL grep + PASS line

```
$ go test ./test/integration/kind/ -run 'TestOversightRescopeSupersedeSparesAnchor' -count=1 -v -timeout=25m
--- PASS: TestOversightRescopeSupersedeSparesAnchor (140.95s)
ok  	github.com/jsquirrelz/tide/test/integration/kind	141.958s
$ echo NEWSPEC_GO_EXIT=$?
NEWSPEC_GO_EXIT=0
```

`grep -nE '^--- FAIL|^FAIL\s' run.log` over the whole recipe: **zero matches**
(confirmed above and re-confirmed against the committed `run.log`).

## 5. Pre-existing oversight specs re-run green in the same cluster

```
$ go test ./test/integration/kind/ -run 'TestOversightCullKillsInFlightPod|TestOversightBudgetEnvelopeParksSubtreeOnly|TestOversightRescopeHoldsDispatchUnderNode' -count=1 -v -timeout=25m
--- PASS: TestOversightCullKillsInFlightPod (81.11s)
--- PASS: TestOversightBudgetEnvelopeParksSubtreeOnly (92.87s)
--- PASS: TestOversightRescopeHoldsDispatchUnderNode (73.04s)
ok  	github.com/jsquirrelz/tide/test/integration/kind	248.016s
$ echo PRIORSPEC_GO_EXIT=$?
PRIORSPEC_GO_EXIT=0
```

The `ensurePushSARBAC`/`ensureReporterSARBAC` addition to
`oversightEnv.createNamespace` (needed by this plan's new spec) did not
disturb any of the three pre-existing specs.

## 6. Spend + credential scan

- **Total spend: $0.00.** Every dispatch resolved to the stub subagent image
  throughout (§0); no real `ANTHROPIC_API_KEY` was ever configured in this
  cluster.
- Credential scan of `run.log` and this directory for `ANTHROPIC`,
  `Bearer <token>`, `signedToken`, `TIDE_SIGNING_KEY=<value>`:
  **clean — zero matches** (`grep -inE "ANTHROPIC|Bearer |signedToken|TIDE_SIGNING_KEY="`
  over `run.log` and this file returns nothing beyond this sentence's own
  literal citation of the pattern names).
- Cluster torn down: `run.log`'s final block —
  `kind delete cluster --name tide-test` → `Deleted nodes:
  ["tide-test-control-plane"]` → `kind get clusters` → `No kind clusters
  found.`

## 7. Per-success-criterion verdict

- Approving a rescoped node's re-plan culls only the superseded old subtree;
  the anchor and its owning Milestone survive regardless of whether the
  fresh children have materialized yet: **PASSED** — §2d/§2e, live on a real
  cluster with the exact ~3-9 second window the 62-14 incident hit.
- The ordinary dependency-driven roll-up is unchanged and now has its own
  unit test (`TestCullCascade_OrdinaryRollUpStillMarksFullyCulledAncestors`,
  Task 1): **PASSED**.
- The full rescope narrative runs green on a real cluster with stub
  subagents, zero spend, cluster torn down: **PASSED** — §2, §4, §6.
- The three pre-existing oversight specs still pass in the same cluster:
  **PASSED** — §5.

## 8. Summary of live-discovered defects (two, both root-fixed)

1. **`applyCullRollUp` roll-up race culls the just-approved rescoped node
   itself** (the defect this plan exists to close, per 62-14 RESULT.md §2c) —
   FOUND (62-14), ROOT-FIXED (this plan's Task 1), REGRESSION-LOCKED (four
   named unit tests), RE-VERIFIED LIVE (this document).
2. **`ChildrenAlreadyMaterialized` (`internal/reporter/materialize.go`)
   starves a fresh re-plan of its own children when the old, superseded
   child is still visible** — FOUND live during this plan's own Task 2
   re-lap, ROOT-FIXED (RED-first, two named unit tests), image rebuilt and
   re-verified live in the same run this document records. Out of this
   plan's originally declared file scope; documented as a deviation in the
   task commit and here.

Both were caught BECAUSE this re-lap exercised the real, previously-blocked
rescope-approve-and-resume path end-to-end for the first time — the same
"wired but never ran the shipped path" defect class 62-14 RESULT.md itself
flags.
