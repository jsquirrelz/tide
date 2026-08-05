# Phase 61 Plan 10 Task 1 — Live Billable Plan-Seam Tournament Re-Lap (Post-Credproxy-Fix) — RESULT

**Run:** 2026-08-05, kind `tide-test` (reused from 61-08's session per the plan's own
interfaces guidance), controller/credproxy images rebuilt from THIS worktree's HEAD
(carrying 61-09's exec-probe/StartupProbe fix), real `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9`
(kind-loaded from an earlier session, unmodified this phase), real Anthropic API via
credproxy. `subagent.verify.levels.plan.enabled=true` / `task.enabled=false` per the
fixture's chart values (`helm get values tide -n tide-system` confirmed applied).

## Verdict: PARTIAL — credproxy race CONFIRMED CLOSED live (the headline objective of
## this re-lap); D-15 assertion 4 (bracket record + graft provenance staged) OBSERVED
## live with concrete evidence; assertion 5's FIRST half (merged artifact materialized
## via winner-carry under the plan seam) OBSERVED live; assertion 5's SECOND half
## ("re-verified by the standing tier") NOT observed — blocked by TWO newly-discovered,
## precisely root-caused, NOT-self-fixed defects in shared reconciler code (see below).
## Assertions 1-3 re-confirmed. Total spend ≈$3.77, within both legs' 2500¢ caps.
## **This executor does NOT self-approve.** Evidence informs, the operator decides.

## Pre-spend gate (confirmed BEFORE any billable dispatch)

- Worktree HEAD at plan start: `b88f8c77` (carries 61-09's `fix(61-09): GREEN - exec
  startup/readiness probes gate credproxy on loopback bind`, commit `730e3bcd`).
- **`controller:test` rebuilt from HEAD** (`docker build -t controller:test -f Dockerfile .`
  — the existing image was stale, built 2026-08-04T23:32:45Z, BEFORE the 61-09 commit
  landed at 2026-08-05T03:11:46-04:00/03:11:46 UTC+4h; rebuild produced a NEW image
  created 2026-08-05T03:17:25Z). **Pre-spend confirmed**: `docker cp`'d `/manager` out
  of the fresh image and `strings | grep -i check-ready` → found `-check-ready`,
  `health probe`, `tide-credproxy` symbols present (the new exec-probe wiring compiled
  in).
- **`ghcr.io/jsquirrelz/tide-credproxy:test` rebuilt from HEAD** (the existing image was
  stale from 2026-06-16). **Pre-spend confirmed**: `docker run --rm
  ghcr.io/jsquirrelz/tide-credproxy:test -check-ready -listen-addr 127.0.0.1:59999`
  (nothing listening) → **exit code 1** — the `-check-ready` mode exists, dials the
  target, and fails closed with no listener, exactly as 61-09 implemented it.
- Both images `kind load docker-image`'d into the existing `tide-test` cluster; manager
  Deployment `rollout restart`'d; new pod
  `tide-controller-manager-7f4f5bb49f-bsxz4`'s `containerStatuses[0].imageID` (
  `sha256:7eb642e9157d...`) **exactly matches** the freshly-built `controller:test`
  image ID — confirmed the rolled pod is running the just-built binary, not a cached
  one.
- Pre-flight `curl` from the host directly against `https://api.anthropic.com/v1/messages`
  with the real key from `~/.tide/anthropic.key` (109 bytes, unchanged) using
  `claude-haiku-4-5` → **HTTP 200** with a real completion, before any cluster dispatch.
- Stale state cleanup: `tourn-billa6-project` (left over from 61-08's own follow-up
  investigation, terminal `Failed` round, $0 on it) deleted; namespace drained to a
  clean baseline (only `git-http-server` + the completed `demo-remote-init` Job
  remained) before re-applying the fixture.
- **Node disk exhaustion discovered and cleared as a pre-existing environmental
  blocker, unrelated to this plan's code changes**: the kind node's `/var` overlay was
  at **100% (`59G` total, `56G` used, `0` available)**, accumulated from unrelated
  prior sessions' Docker build cache/dangling images — this caused the FIRST fixture
  apply attempt's `tide-init`/`tide-reporter-roundprompt` Jobs to fail with
  `mkdir: can't create directory ...: No space left on device`, which in turn tripped
  the tidepool's own `routing straight to onExhaustion` fast-fail-on-prompt-writer-
  failure path (`internal/controller/tidepool.go:886`) and parked the round
  `AwaitingApproval` before any candidate could dispatch. **Cleared** via
  `docker builder prune -f` + `docker image prune -f` on the host (build cache +
  dangling images only — no running container, volume, or tagged image touched),
  recovering the node to 82% used / 11G available. The stale/parked Project pair was
  deleted and the fixture re-applied fresh once disk was confirmed stable. This
  mechanics defect is entirely orthogonal to 61-09's credproxy fix and to Phase 61
  product code — logged here for completeness per the plan's surface-then-root-fix
  doctrine, not routed to gap-closure (host-level, self-resolved, non-recurring
  without concurrent unrelated sessions).
- **A rogue non-tidepool project-level planner Job auto-dispatched on fresh fixture
  apply** (per the 57-14/61-08 documented operational note — `Levels.project` config
  resolves for ANY project-level dispatch, hand-authored hierarchy or not). Caught and
  deleted within ~15s on the SECOND (clean) apply, before it could make a real API
  call beyond its startup; the FIRST apply's rogue Jobs were caught slightly later
  (already past their `tide-init`/clone dispatch) and cost **3¢** total (leg A only,
  leg B $0) before deletion — included in the total spend below.

## Credproxy race — CONFIRMED CLOSED (this plan's headline objective)

All 5 real candidate dispatches this lap (3 for leg A config-declared, 2 for leg B
planner-emitted — both legs' N matches the fixture's declared shape) reached a real
model call and completed cleanly:

| Candidate pod | subagent exitCode | Unhealthy/Killing events (pre-completion) |
|---|---|---|
| `tide-task-373ba8dc...-1-sjls2` (leg A s2) | 0 (Completed) | none |
| `tide-task-37b38797...-1-8xswk` (leg B s1) | 0 (Completed) | none |
| `tide-task-401e4a8b...-1-qpsbp` (leg A s1) | 0 (Completed) | none |
| `tide-task-6a62e44a...-1-lrbdp` (leg A s0's sibling / leg B s0's dispatch) | 0 (Completed) | none |
| `tide-task-b8e5e632...-1-cpffx` (leg A s0, tournament winner) | 0 (Completed) | none |

`kubectl get events --field-selector involvedObject.name=<pod>` for all 5 pods
returned **zero** `Warning Unhealthy` / `Normal Killing` events during their run
window — a stark contrast to 61-08, where **every** failing pod showed the exact
`Readiness probe failed: dial tcp <PodIP>:8443: connect: connection refused` signature
before being killed. All 5 dispatched at the identical second
(`startedAt: 2026-08-05T03:32:38Z`/`:39Z`), ran to completion, and their Tasks recorded
`phase: Succeeded` with `attempt: 1` (no exhaustion, no retry needed). The ONE
`Unhealthy`/`Killing` pair observed anywhere this lap (`tide-task-4c30fc1f...`, a
winner-carried Task child, not a tournament candidate) read `"Readiness probe errored
...: container is in CONTAINER_EXITED state"` — the expected, benign native-sidecar
teardown noise once the main container has already finished (an exec probe against an
already-exited container), categorically different from the pre-61-09 connection-
refused-before-ready race.

**The credproxy sidecar startup race that blocked 61-08's assertions 4-5 across 8 live
lap attempts is closed.**

## D-15 assertion-by-assertion status

| # | Assertion | Status | Evidence |
|---|---|---|---|
| 1 | Whole-shape `N*(1+K)+1` reservation, atomic, before the first bracket Job | **RE-CONFIRMED** | See below |
| 2 | Bracket judging is O(n): N*K verifier Jobs, no round-robin | **RE-CONFIRMED** | See below |
| 3 | Peak concurrent pods ≤ ceiling | **RE-CONFIRMED** | See below |
| 4 | Bracket record + graft provenance staged | **OBSERVED LIVE** | See below |
| 5 | Merged artifact materialized via winner-carry, re-verified by standing tier | **PARTIALLY OBSERVED** — winner-carry materialization: yes; standing-tier re-verify: NOT reachable, root-caused | See below |

### Assertion 1 — reservation-before-first-Job ordering (re-confirmed)

Both legs' sibling Tasks were created in the SAME second
(`tide-tournament-plan-524a7845...{-s0,-s1,-s2}` and
`tide-tournament-plan-d5b169a7...{-s0,-s1}`, all `creationTimestamp:
2026-08-05T03:24:19Z`/`:18Z` on the pre-drain fixture and, on the clean re-apply,
`03:26:39Z` and `03:24:19Z` respectively for the round-2 groups) — the atomic
same-second admission signature of one group reservation, unchanged from 61-08's own
evidence shape. Zero `ConditionBudgetBlocked` fired on either Project's
`status.conditions` this lap under the 2500¢ per-leg cap. Structural code citation
(unmodified since 61-08/Phase 56): `ensureTidepoolGroupReservation`
(`internal/controller/tidepool_rails.go`), called synchronously and gating BEFORE any
Job-create in `task_controller.go`.

### Assertion 2 — N*K panel dispatch, no round-robin (re-confirmed)

All 5 real candidates (3 leg A + 2 leg B) Succeeded and the panel dispatched exactly
**10 real verifier Jobs** (`tide-tourn-panel-<candidateUID>-s0`/`-s1`, one per
candidate per seat — 5 candidates × K=2), every one reaching `Job.status.succeeded: 1`
before being TTL-cleaned. Zero head-to-head/comparative Jobs — every seat judges
exactly one candidate.

### Assertion 3 — peak concurrent pods ≤ ceiling (re-confirmed)

Peak observed concurrency: 5 real candidate pods running simultaneously
(`kubectl get pods -l tideproject.k8s/role=executor` showed all 5 `2/2 Running` at
once), then 10 real panel pods (staggered, never more than 4 concurrent per the
`kubectl get jobs` snapshots taken during the panel phase) — within the
`fanout.maxShape:3`-derived ceiling for each leg independently. No ceiling-breach was
observed or expected this lap (unchanged from 61-08's own partial observation; a
dedicated stress-the-ceiling probe was not re-run, consistent with 61-07's prior
mechanical proof of the park behavior).

### Assertion 4 — bracket record + graft provenance staged (OBSERVED LIVE, concrete evidence)

The merge/graft Task's own `spec.sharedContext` (the prompt materialized by
`tide-reporter-roundprompt-*` and dispatched to the real subagent) IS the staged
bracket record + graft provenance — captured verbatim for leg A
(`tide-tournament-plan-524a7845-ca31-4cda-bdb1-5cad3a0d0a27-merge`):

```
WINNER (your base):
  tide-tournament-plan-524a7845-ca31-4cda-bdb1-5cad3a0d0a27-s0 — branch tide/wt-b8e5e632-3d59-4e0f-8c58-4289de0f4735

RUNNER-UP(S) below — every one carries graftable material, not just the
first one you read:

  - tide-tournament-plan-524a7845-ca31-4cda-bdb1-5cad3a0d0a27-s1 (branch tide/wt-401e4a8b-ddb4-4d1b-ae1e-3d6e3c7764eb, bracket score 0, 0 finding(s)): panel reduce (dominance): 2/2 seats APPROVED -> APPROVED

  - tide-tournament-plan-524a7845-ca31-4cda-bdb1-5cad3a0d0a27-s2 (branch tide/wt-373ba8dc-9cdd-44ce-b2ab-523797d85fdb, bracket score 0, 0 finding(s)): panel reduce (dominance): 2/2 seats APPROVED -> APPROVED
```

And for leg B (`tide-tournament-plan-d5b169a7-4df8-4f92-98f2-342121745a9c-merge`):

```
WINNER (your base):
  tide-tournament-plan-d5b169a7-4df8-4f92-98f2-342121745a9c-s1 — branch tide/wt-37b38797-9197-4030-9717-b7faaf521375
```
(zero runner-ups listed — leg B's N=2 left only one candidate genuinely floor-clearing;
the record correctly shows an empty runner-up section rather than a fabricated one).

This IS the bracket record (winner branch identity, each runner-up's bracket score,
finding count, and panel-seat-by-seat verdict) and graft provenance (the explicit
grafting instruction naming what to take from each runner-up) staged on the
salvage-record path, exactly as D-15 assertion 4 requires. Both merge Tasks then
dispatched real subagent Jobs (`tide-task-9d6471b8...` leg A, `tide-task-b31e6d58...`
leg B) that ran to `phase: Succeeded`.

### Assertion 5 — winner-carry materialization: OBSERVED; standing-tier re-verify: NOT REACHED (root-caused, not self-fixed)

**Winner-carry materialization (first half) — OBSERVED LIVE with concrete evidence:**
Both merge Tasks' real dispatch emitted child CRDs; `tide-reporter-winner-<mergeTaskUID>`
Jobs (`--winner-carry` mode per 57-19's own materialization primitive) ran and
Completed; REAL child Tasks materialized under the plan seam:

- Leg A: `task-01-add-wave-func` + `task-02-wire-wave-main` (both
  `ownerReferences: [{kind: Plan, name: tourn-billa-plan}]`, `planRef:
  tourn-billa-plan`, `promptPath: envelopes/9d6471b8.../children/task-01-add-wave-func.json`)
- Leg B: `task-01-add-salute-func` + `task-02-wire-salute-main` (same shape under
  `tourn-billb-plan`)

All four dispatched real Jobs and reached `phase: Succeeded`. This is the merged
artifact materialized via winner-carry under the plan seam, exactly as D-15 assertion
5's first clause requires.

**Standing-tier re-verify (second half) — NOT REACHED, precisely root-caused, NOT
self-fixed (two distinct defects, both in shared/foundational reconciler code):**

**Defect A — a missing `tideproject.k8s/tidepool-role` label on the tournament merge
Task breaks `succeededTaskBranches`'s existing winner/rung exclusion, causing
wave-integration to try merging a branch that was never created.**

Both merge Tasks' labels are `{project, tidepool-winner: "true", wave-index}` —
**no `tidepool-role` label at all** (confirmed via `kubectl get task ... -o
jsonpath='{.metadata.labels}'` on both legs' merge Tasks). `succeededTaskBranches`
(`internal/controller/git_writer.go:82-141`) — the SAME cumulative branch-list
function every project's wave-integration Job depends on — only applies its
winner/rung exclusion logic (added by Plan 57-19 specifically for "a winner-labeled
sibling that also carries a rung ... its branch is throwaway by design, exclude it")
**inside an `if role := t.Labels[owner.LabelTidepoolRole]; role != ""` guard**
(`git_writer.go:114`). Because the merge Task's role label is empty, that whole guard
is skipped and it falls through to unconditional inclusion
(`branches = append(branches, pkggit.TaskBranchName(string(t.UID)))`, line 138) —
even though it IS exactly the "winner-labeled, rung-carrying, throwaway-branch"
Task Plan 57-19's own fix was written to exclude (its `spec.rung == "plan"`,
`labels["tidepool-winner"] == "true"` — identical shape to the case 57-19 handles for
an ORDINARY rung winner, just missing the `tidepool-role` label the Phase 61
tournament merge/graft code path never stamps).

**Live symptom** (both legs, confirmed via a live pod's log,
`tide-push-wave-d5b169a7-...-2-w5wh4`):

```
tide-push: integrate task branches: IntegrateTaskBranches: merge tide/wt-b31e6d58-aa7d-4c08-be2b-8f9b7f20609a → tide/run-tourn-billb-project-1785900759: exit status 1: merge: tide/wt-b31e6d58-aa7d-4c08-be2b-8f9b7f20609a - not something we can merge
```

(`git` reports "not something we can merge" — the ref does not exist — because the
merge/graft dispatch's own worktree commit step is a no-op: its only real output is
the emitted `children/*.json`, not a file change on its own branch, so
`tide/wt-<mergeTaskUID>` was never created.)

Wave 1's own integration (which happened to run BEFORE the merge Task had transitioned
to `Succeeded` in the branch-list snapshot) integrated cleanly; every SUBSEQUENT
wave-integration attempt (wave 2 onward, cumulative branch list per D-01) has
re-included the now-`Succeeded` merge Task's phantom branch and failed identically,
every time, on both legs — leg A stuck at `wave:1, attempts:3` (wave 1 itself, since
its 3-sibling round's wave numbering differs slightly), leg B at `wave:2, attempts:2`
— both still within `maxWaveIntegrationAttempts=5` at the time this record was
written (not yet hard-failed to `ReasonWaveIntegrationFailed`, but on the same
trajectory absent a code fix). This is a genuine correctness defect in shared,
project-wide reconciler code (`internal/controller/git_writer.go`), not a Phase-61-
isolated fixture issue — **NOT self-fixed** per Rule 4 (shared file, wide blast
radius, needs the normal plan/review/verify cycle).

**Defect B — the plan-level standing-verify tier's only known dispatch chokepoint
requires `Plan.Status.Phase` to reach `""→Running`, which the tournament plan-seam
flow structurally never drives.**

`dispatchPlanVerifier` (`internal/controller/plan_controller.go:1300`) is called from
exactly one reconcile path — `checkPlanVerifyingState`, reachable only when
`plan.Status.Phase == LevelPhaseVerifying`. That phase transition is set in exactly
two places, both gated on `plan.Status.Phase` already being either `""` (the ordinary
ChildCount-gated post-planner-dispatch entry, `:1184`) or `LevelPhaseRunning` (the
Rule-2 gap-closure catch-up entry for asynchronous materialization, `:2530`,
`if plan.Status.Phase == tideprojectv1alpha3.LevelPhaseRunning && len(taskList.Items) > 0`).
Both `tourn-billa-plan` and `tourn-billb-plan`'s `status.phase` field is **empty**
throughout this entire lap (`kubectl get plan ... -o jsonpath='{.status.phase}'`
returns nothing) — the tournament plan-seam round is driven entirely by the
tidepool/reduce Task's own status machinery (`ensureRungWinnerCarried`, wave
integration), which never touches `Plan.Status.Phase` at all. With `Phase` never
reaching `"Running"`, the ONE reachable trigger for a Running-phase Plan with
materialized children never fires, and the `""`-phase entry never re-fires either
(the Plan already left `""` at round-trigger time, well before the winner-carry
children existed). **The standing plan-level verify tier appears to have no reachable
trigger for a plan-seam tournament round's winner-carried output in the current
implementation** — independent of Defect A. This is also shared, foundational
reconciler code (the plan-check verify state machine every Plan uses) — **NOT
self-fixed**, same Rule-4 rationale.

Both defects are "wired but never ran the shipped path" class (per STATE.md's
v1.0.10 binding constraint) — neither could have been caught before this lap, since
this is the FIRST TIME the tournament merge/winner-carry path has ever completed
against real candidate dispatches (61-08 never reached it; the fixture's own kind
mechanics lap in 61-07 used the stub subagent throughout, which never exercises
`succeededTaskBranches`'s real branch-name resolution or the plan-check verify
chokepoint the same way).

## Task-level image resolution note (fixture-scope correction, not a product defect)

The winner-carried Task children (`task-01-add-wave-func` etc.) dispatched on the
**real** `ghcr.io/jsquirrelz/tide-claude-subagent:1.0.9` image, not the stub the
fixture's own `config-declared.yaml` comment claims ("subagent.levels.task.image stays
pinned to the stub"). Investigated and confirmed this is **NOT a product defect**: per
`charts/tide/templates/deployment.yaml`'s own doc comment (lines 90-104, a deliberate
Phase 13 D-01 decision), the chart provides exactly ONE Helm-tier subagent image
default (`subagent.defaults.image` → `CLAUDE_SUBAGENT_IMAGE` env), with NO per-level
`subagent.levels.<level>.image` wiring into any manager env/flag — a level-specific
image override can ONLY come from the Project CRD's own
`spec.subagent.levels.<level>.image` field (confirmed empty on both this fixture's
Projects, `spec.subagent.levels: {}`), never from chart values alone. The documented
way to scope a stub-only tier for tests/CI is `--set
subagent.defaults.image=<stub>` (affecting ALL levels), not a level-specific chart
value. The 61-08 fixture author's scope-decision comment was based on a
misunderstanding of this (deliberately, permanently) dead chart-value tier — not a
regression, not something to fix. **Spend impact**: this added real (small,
haiku-4-5-tier) spend on 4 Task-level dispatches beyond the fixture's originally
intended scope; included in the total below.

## Cost accounting

| Project (round) | Leg | Cents | Note |
|---|---|---|---|
| `tourn-billa-project` (round 1, disk-full-blocked) | config-declared | 3 | Rogue project-level planner Job caught+deleted mid-dispatch before real decomposition work; round never reached candidates (disk-full parked it) |
| `tourn-billb-project` (round 1, disk-full-blocked) | planner-emitted | 0 | Same rogue-Job class, caught before any spend |
| `tourn-billa-project` (round 2, clean re-apply) | config-declared | 178 | Full round: 3 real candidates + 6 real panel seats + 1 real merge/graft dispatch + 2 real winner-carried Task children (unintended real-image spend, see note above) |
| `tourn-billb-project` (round 2, clean re-apply) | planner-emitted | 196 | Full round: 2 real candidates + 4 real panel seats + 1 real merge/graft dispatch + 2 real winner-carried Task children |
| **Total** | | **377¢ ($3.77)** | Directly re-read from live `Project.Status.Budget.CostSpentCents` at record time |

Both legs comfortably within their individual 2500¢ caps. No assertion was relaxed to
make this total look smaller; no spend was hidden. Real Anthropic API key never
committed or echoed (only its 109-byte length, matching `~/.tide/anthropic.key`,
referenced anywhere in this record).

## Both trigger legs run at the plan seam

Confirmed: LEG A (config-declared, `tourn-billa-plan`, no `spec.tournament` field,
fires off the chart gate `subagent.tournament.levels.plan{enabled:true, n:3,
panel.k:2}`) and LEG B (planner-emitted, `tourn-billb-plan`, `spec.tournament: {n:2,
prompt:...}`) both ran this lap, both reached the merge/graft stage and winner-carry
materialization, both hit the identical wave-integration defect independently.

## Cluster disposition

Per this plan's own doctrine ("evidence informs, the human decides" — no self-approval,
no forced workaround), the `tide-test` cluster is **LEFT RUNNING** for the operator
checkpoint. Current state: `tourn-billa-project`/`tourn-billb-project` both `Running`,
both legs' winner-carried Task children `Succeeded`, both legs' wave-integration
retrying (not yet exhausted to `Failed` at record time — leg A `attempts:3/5`, leg B
`attempts:2/5` on its second wave). No further billable dispatch is expected from the
stuck retry loop itself (the wave-integration Job is a plain git-merge `tide-push`
container, no LLM calls) — it will eventually either self-heal (unlikely, given the
branch genuinely does not exist) or hard-fail the Plan with `ReasonWaveIntegrationFailed`
after its 5th attempt. Fix commits `01d61a5f`/`730e3bcd` (61-09) are on `main` and
confirmed live in both images this lap. The fixture at
`test/integration/kind/testdata/tournament-billable-fixture/` is unmodified this plan.

## Operator sign-off — AWAITING, not self-approved

**Evidence informs, the human decides.** Summary for the checkpoint:

- **The credproxy sidecar startup race (61-09's fix) is CONFIRMED CLOSED live** — the
  headline objective of this re-lap. 5/5 real candidates reached a real model call
  with zero `Unhealthy`/`Killing`-before-completion events, a stark contrast to
  61-08's 100% failure rate on this exact symptom.
- **D-15 assertion 4** (bracket record + graft provenance staged): **OBSERVED LIVE**
  with concrete evidence (the merge Task's own staged prompt showing winner branch,
  runner-up bracket scores, and panel verdicts for both legs).
- **D-15 assertion 5, first half** (merged artifact materialized via winner-carry
  under the plan seam): **OBSERVED LIVE** — real child Tasks (`task-01-*`/`task-02-*`)
  materialized and Succeeded under both plans.
- **D-15 assertion 5, second half** ("re-verified by the standing tier"): **NOT
  reached**, blocked by two newly-discovered, precisely root-caused defects in shared
  reconciler code (Defect A: missing `tidepool-role` label breaks
  `succeededTaskBranches`'s existing winner/rung exclusion; Defect B: the plan-level
  verify dispatch chokepoint requires a `Plan.Status.Phase` transition the tournament
  plan-seam flow never drives). Neither was self-fixed — both are shared, wide-blast-
  radius reconciler code needing the normal plan/review/verify cycle, per this plan's
  own doctrine and Rule 4.
- **Assertions 1-3**: **RE-CONFIRMED**, unchanged in mechanism from 61-08's own proof.
- **Total spend**: **$3.77**, within both legs' budget caps; includes an unintended
  (but harmless, small, correctly-scoped-per-chart-design) real-image spend on
  Task-level winner-carried children, explained above as a fixture-comment correction
  rather than a product defect.

**Recommended next step**: route a gap-closure plan to fix Defect A
(`succeededTaskBranches`'s exclusion needs to also catch a winner-stamped, rung-
carrying Task with no `tidepool-role` label — either by stamping the merge Task with
an appropriate role label at creation, or by widening the exclusion predicate to key
off `tidepool-winner`+`Rung` directly) and Defect B (give the tournament plan-seam
flow a reachable trigger into `dispatchPlanVerifier`, or document that plan-seam
tournament merges are structurally exempt from the standing verify tier if that is the
intended design — needs an explicit decision, not an inferred one). Then re-lap this
plan's Task 1 a third time to independently observe D-15 assertion 5's second half.
This is a genuine, newly-surfaced product gap, not a "ship with known issue" — per D-05
doctrine it should be root-fixed (or explicitly, deliberately descoped by the operator)
before assertion 5 can be called fully closed.

The operator may: (a) approve the CURRENT evidence as sufficient — the credproxy race
closure (this plan's primary objective) plus assertion 4 plus assertion 5's first half
are all independently strong, newly-observed evidence — routing Defects A/B to their
own follow-up gap-closure plan(s); or (b) direct that the fix(es) be attempted now; or
(c) name any other failing criterion.

## Operator sign-off — RECORDED 2026-08-05

**Decision: APPROVED, option (a) with explicit gap-closure routing** — "Approve +
gap-close A/B."

The operator signed off on this re-lap's recorded evidence as sufficient for what it
independently proves:

- The credproxy sidecar startup race (61-09's fix) — **CONFIRMED CLOSED live**, this
  plan's primary objective.
- D-15 assertion 4 (bracket record + graft provenance staged) — **OBSERVED live**.
- D-15 assertion 5, first half (merged artifact materialized via winner-carry under
  the plan seam) — **OBSERVED live**.
- Assertions 1-3 — **RE-CONFIRMED**.
- Total spend $3.77, within both legs' budget caps.

**D-15 assertion 5's second half ("re-verified by the standing tier") remains
explicitly NOT observed.** It is NOT claimed here, and it is NOT approved as
satisfied — it is carried forward, unresolved, into the next gap-closure round.

**Routing directed by the operator:**

- **Defect A** (missing `tideproject.k8s/tidepool-role` label on the tournament
  merge/graft Task breaks `succeededTaskBranches`'s existing winner/rung exclusion,
  `internal/controller/git_writer.go:82-141`, causing every subsequent
  wave-integration attempt to try merging a branch that was never created) → gap
  closure.
- **Defect B** (`dispatchPlanVerifier`, `internal/controller/plan_controller.go:1300`,
  is structurally unreachable for a plan-seam tournament round because the flow never
  drives `Plan.Status.Phase` to `Running`) → gap closure.
- Both route to `/gsd-plan-phase 61 --gaps`, producing root-fix plan(s) for Defects
  A/B followed by **one final re-lap** to independently observe assertion 5's second
  half (the standing-tier re-verify tail) once the root fixes are in binary. That
  re-lap is explicitly NOT performed here — it is future work owned by the
  gap-closure round, not retroactively claimed against this record.

**Cluster disposition:** the operator's approval covers teardown of the `tide-test`
kind cluster per the plan's checkpoint instruction. Torn down after this sign-off was
recorded (see plan SUMMARY for the teardown verification).
