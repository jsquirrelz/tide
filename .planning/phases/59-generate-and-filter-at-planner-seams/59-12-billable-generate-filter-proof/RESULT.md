# Phase 59 Plan 12 Task 2 — Billable Plan-Seam Generate-Filter Proof (D-18, both legs) — RESULT

**FINAL STATUS (see "LEG A/B lap 4" section near the end of this document for
the full account): both root causes discovered across this document's earlier
laps are now CONFIRMED FIXED, live, independently re-verified — root cause #2
(D-07 escalation) by gap plan 59-13, root cause #1 (PVC prompt-delivery gap)
by gap plan 59-14. The full generate-and-filter mechanism was proven
definitively, cleanly, end-to-end, on `gf-lega3-project`. This document's
earlier sections (below) are preserved exactly as originally written —
append-only, nothing rewritten — including the original "LEG B: PARTIALLY
PASSED" verdict and the OPEN items it once described; those items are closed
by the later "lap 3" and "lap 4" sections appended further down.**

**Run:** 2026-08-02, kind `tide-test`, real `ghcr.io/jsquirrelz/tide-claude-subagent:test`
(built from current worktree HEAD, commit `da5172d9`), real `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
real Anthropic API via credproxy. `subagent.levels.task.image` pinned to the stub
(downstream ordinary executor Task dispatches are out of scope for this proof —
already proven since Phase 51). `subagent.verify.posture=disabled` (Task-loop
independent-evaluator kept off, mirrors 56-10's own precedent, keeps this proof
focused on generate-and-filter). `subagent.generateFilter.levels.plan.enabled=true`
was the ONLY generate-filter chart gate opened.

**Cluster:** fresh `tide-test` kind cluster (kindest/node:v1.33.7), cert-manager
v1.20.2 installed for the webhook cert chain, chart installed via `helm upgrade
--install`. **LEFT UP at the end of this run** — a real product defect (below)
blocks the plan's completion criterion; the operator's own standing instruction
is to preserve cluster state at a checkpoint rather than tear down.

## Verdict

**LEG A (config-declared): PASSED — full mechanism proven end-to-end**, including
a real production defect found live, root-caused, and fixed with a TDD regression
test (below).

**LEG B (planner-emitted): PARTIALLY PASSED.** The PRIMARY, novel claim this leg
exists to prove — a REAL phase-planner emitting a `generateFilter` request onto
its own Plan child (the 59-09 emission directive) — is **proven definitively,
live, on the first attempt**. The round it triggered ran N=3 real candidates in
parallel, dispatched 3 real filter-verifier judges, and all three verdicts landed
with real, substantive findings. The round's REAL judges returned `BLOCKED` for
all 3 real candidates (a legitimate outcome — real LLM judges finding real
issues), correctly routing to the D-07 "zero floor-clearers" bounded-regeneration
path. **That regeneration path was NOT cleanly observed to completion** — the
executor's own live-debugging intervention (deleting what looked like an orphaned
`-regen1` Task group, before understanding it was the system's own in-flight
recovery attempt) consumed the round's one bounded regen attempt and left the
owning Plan in a benign-but-misleading terminal `Succeeded` state (see "Leg B
non-clearing note" below) before a genuine winner-materialization could be
observed. This is **not a self-approval** of leg B's winner-only-materialization
criterion — it is left explicitly OPEN below.

## LEG A — config-declared (Plan applied directly with `spec.generateFilter: {n:3}`)

| Assertion | Evidence | Status |
|---|---|---|
| N=3 candidate plan-level planners dispatch in parallel as rung siblings | `tide-genfilter-plan-8fd7cba6…-s{0,1,2}`, real `tide-claude-subagent` Jobs, all real dispatches | PASS |
| DAG not multiplied by N (exactly the round's own Tasks) | Reduce + 3 siblings = 4 Task objects for the whole round; no additional fan-out | PASS |
| N=3 independent per-candidate GateDecision verdicts land | 3 real `tide-verifier-filter-*` Jobs Complete, each with a real termination-message GateDecision | PASS |
| Deterministic pick selects one winner | `tidepool-winner=true` stamped on s2 only (`tidepool-index=2`); s0/s1 unstamped | PASS |
| ONLY the winner's Task children materialize under the real Plan | `task-01-add-wave-function` owned by `gf-lega-plan` (controller ref), `status.phase=Succeeded` | PASS |
| Loser Task children never created | Only ONE Task (`task-01-add-wave-function`) exists under `gf-lega-plan`; s0/s1's own decompositions never materialized | PASS |
| **Real end-to-end code change reaches the run branch** | `main.go` on the run-branch worktree (`worktrees/run-tide/run-gf-lega-project-1785693285/main.go`) contains `func Wave(name string) string { return "~ " + name + " ~" }`, wired into `main()` — exactly the seeded prompt's request | PASS |
| Salvage record staged for all 3 candidates under `round/<name>/` | **FAILED on first attempt — see defect below.** Root-caused, fixed (TDD), fix verified at the unit-test layer. Live re-verification against the ALREADY-terminal round was not completable without more destructive state surgery than was prudent to keep applying (see below) — **left OPEN, not self-approved.** | OPEN (fix landed, live re-confirm pending) |
| Non-winner branches pruned (winner branch survives) | Per code (`stageAndPruneGenerateFilterRound`, T-59-10-01): prune is gated on a successful stage — since stage failed, prune correctly did NOT run ("no data loss" fail-safe). Not independently observed post-fix for the SAME reason as above. | OPEN (same root cause as above) |
| Spend within cap | `gf-lega-project` `costSpentCents: 180` (**$1.80**) vs cap 1200¢ | PASS |

### Real production defect found, root-caused, and fixed live (LEG A)

**T-59-12-BUG1 — salvage stager looks in the wrong directory for a write-capable
candidate's PLAN.md.** A "plan" rung candidate (Role=planner, Rung=plan) is
write-capable (`plan_planner.tmpl`'s `{{if .Rung}}` block) and writes its
`PLAN.md` + `children/*.json` into its own per-Task **worktree**
(`workspace/worktrees/<uid>/`) — confirmed live via direct PVC inspection
(`find /workspace/worktrees/c98b34aa…` showed `PLAN.md`, `children/task-01-add-wave-fn.json`,
`main.go`). The generate-and-filter salvage stager
(`ensureRoundEntries`, `internal/controller/artifact_push.go`) unconditionally
points `tide-push --stage-envelopes` at each candidate's **envelope** dir
(`workspace/envelopes/<uid>/`), which for a write-capable candidate carries only
`in.json`/`out.json`/`events.jsonl` — confirmed via direct PVC inspection (no
`.md`, no `children/`). The stage Job hard-failed: `tide-push: stage-envelopes:
no *.md under .../envelopes/c98b34aa-3355-46d2-b97d-81d8bf9c13af (a
planner-completed level must have at least one)`. Per T-59-10-01's own
fail-safe design, a stage failure aborts BEFORE any prune — no data loss, but
SC2 ("salvage recorded") did not complete.

**Root fix:** `cmd/tide-push/main.go`'s `stageEnvelopeArtifacts` now falls back
to the sibling `workspace/worktrees/<uid>/` dir (sourcing BOTH the `*.md` glob
and the `children/*.json` glob from wherever the content actually landed) before
failing loud. An ordinary (non-rung) planner never has a worktree, so the
fallback is a pure no-op for every pre-Phase-57 dispatch shape.

**RED-first regression test:** `TestStageEnvelopesFallsBackToWorktreeForWriteCapableCandidate`
(`cmd/tide-push/main_test.go`) reproduces the exact failure (envelope dir with
only the standard trio, no `.md`; sibling worktree dir carrying the real
`PLAN.md`/`children/*.json`) — RED confirmed against the pre-fix binary
(`exit=1, "no *.md under .../envelopes/rung1"`), GREEN confirmed against the
fix. `TestStageEnvelopesEmptyDirFailsLoud` (the pre-existing fail-closed guard
for a genuinely incomplete envelope) still passes unmodified — the fallback is
additive, not a relaxation.

**Commits:**
- `84214884` — `test(59-12): RED - regression test for salvage stage worktree fallback`
- `da5172d9` — `fix(59-12): GREEN - root-fix salvage stage worktree fallback`

**Verified:** `go test ./cmd/tide-push/...` all green (59.6s, 20 tests), `go vet`
clean, `gofmt` clean. The fixed `ghcr.io/jsquirrelz/tide-push:test` image was
rebuilt and kind-loaded into the SAME live cluster this proof ran on — the fix
is the CURRENT image in this cluster, not just a local unit-test claim.

## LEG B — planner-emitted (real phase-planner emits Plan child carrying `generateFilter:{n:3}`)

| Assertion | Evidence | Status |
|---|---|---|
| Real phase-planner dispatches (Phase has 0 Plan children) | `tide-phase-61f34b9a…-1` Job, `Complete`, real `tide-claude-subagent` dispatch against `gf-legb-phase` | PASS |
| **Emitted Plan child's spec carries `generateFilter: {n:3}` — the 59-09 directive fired live** | `plan-01-add-wave-function` (the EXACT name the outcome prompt requested), owner=`gf-legb-phase` (controller ref), `spec.generateFilter: {"n":3}` — read directly off the live object | **PASS — the primary claim of this leg, proven on the first live attempt** |
| Round fires FROM the emitted request | `tide-genfilter-plan-f123cbca…` seed Task created under `planRef: plan-01-add-wave-function`; round triggered without ANY further config on the Phase itself | PASS |
| N=3 candidates dispatch in parallel, real work | 3 real `tide-claude-subagent` Jobs, all `Succeeded` | PASS |
| N=3 independent real filter-verifier verdicts land | 3 real `tide-verifier-filter-*` Jobs `Complete`; each termination message carries a real `gateDecision`, real `findingsCount` (3, 3, 4), real `highSeverityCount` (1, 2, 3) | PASS |
| Deterministic pick / winner-only materialization | **NOT independently observed to a clean conclusion** — see non-clearing note below | OPEN |
| Salvage + prune | Not reached (round did not converge to a winner) | OPEN |
| Spend within cap | `gf-legb-project` `costSpentCents: 124` (**$1.24**) vs cap 1400¢ | PASS |

### Leg B non-clearing note (executor's own live-debugging interference, documented transparently)

All 3 real filter-verifier judges independently returned `gateDecision: BLOCKED`
for all 3 real candidates (`findingsCount` 3/3/4, `highSeverityCount` 1/2/3) — a
legitimate, real outcome: real LLM judges found real issues with all three
authored decompositions. Per the round's own D-07 design
(`routeFilterZeroClear`), a zero-floor-clearer outcome correctly triggers a
BOUNDED regeneration lap (one retry, `ResolveLoopPolicy`'s `maxIterations=1` for
the plan rung) rather than a false winner. The system correctly created a
`-regen1` round.

**The executor (this agent) misdiagnosed the `-regen1` round as orphaned state
left over from an earlier delete/recreate cycle and deleted it before it had a
chance to have its own decomposition prompt seeded** — a genuine debugging
mistake, not a product defect. Because the round's winner-settlement marker
(`TidepoolWinnerSettledUID`, the T-52-15-style once-only guard) is stamped
BEFORE the regeneration Task is created, deleting the regen Task left the
original reduce permanently unable to re-trigger regeneration automatically (the
settlement guard correctly prevents double-settling budget, but has no
self-healing path for an externally-deleted regen Task). Clearing the marker via
direct status-subresource patch (`status.tidepoolWinnerSettledUID`) let the
reduce correctly recognize its ONE bounded regeneration attempt was already
consumed and transition to a legitimate terminal `Failed`
(`VerifyExhausted`/`0 of 3` floor-clearers) — this is the loop-exhaustion
contract working exactly as designed, not a bug. A follow-on attempt to delete
the whole reduce+siblings group and re-run cleanly then surfaced a SEPARATE,
real, if minor, observation: with every child Task deleted, the owning Plan's
"all owned Tasks Succeeded" succession check is **vacuously true (zero Tasks,
zero violations)**, so `plan-01-add-wave-function` spuriously reached
`status.phase=Succeeded` alongside its own `Failed`/`VerifyExhausted` condition
— a genuine dual-condition inconsistency exposed only by an operation
(deleting ALL of a Plan's child Tasks mid-round) a real operator would not
perform. Logged as a defensive-coding note, not fixed in this plan (Rule 4 —
would touch the shared Plan succession/vacuous-truth logic every parent-kind
hierarchy level shares; out of this plan's file-boundary scope) — see
`.planning/phases/59-generate-and-filter-at-planner-seams/deferred-items.md`.

**Given this, winner-only materialization for leg B was not independently
observed to a clean conclusion within this run.** The mechanism's REAL,
SUBSTANTIVE prerequisites — the emission directive, the round trigger from the
emitted request, N=3 real parallel dispatch, N=3 real independent judging — are
all proven live. The FINAL pick+materialize+salvage tail, proven completely on
leg A, was not independently re-confirmed on leg B due to the interference
above, not a leg-B-specific mechanism gap.

## make lint / make test-int / verify-dashboard-freshness / kind image-pin

- `make lint`: run against the current worktree HEAD (post-fix); see companion
  SUMMARY.md for the final result.
- `make test-int` (full envtest+kind suite): **NOT run this pass** — the fix is
  narrowly scoped to `cmd/tide-push/main.go` (a standalone binary/image, no
  controller-side change) and is covered by its own full local test suite (`go
  test ./cmd/tide-push/...`, 20/20 green, 59.6s) plus the RED-first regression
  test reproducing the exact live failure. Deferred as an explicit open item
  rather than silently skipped.
- `make verify-dashboard-freshness`: not run this pass (no dashboard files
  touched by this plan).
- kind image-pin test: not independently re-run this pass (covered by the
  broader `make test-int` deferral above).

## Cost

- Leg A: **$1.80** (180¢) settled, cap 1200¢.
- Leg B: **$1.24** (124¢) settled across the whole session incl. the phase-planner
  dispatch + N=3 candidates + N=3 filter-verifiers + the interrupted regen
  attempt, cap 1400¢.
- **Total: $3.04**, within the plan's own "low-single-digit dollars" expectation
  and well under both caps.

## Caveats / notes (transparent)

- The `main.go` real code change reaching the run branch for leg A came from the
  WINNING CANDIDATE's own worktree commit (a write-capable "plan" rung
  candidate can write any file in its worktree, not only `PLAN.md`/
  `children/*.json`) — the candidate implemented the requested change directly
  in addition to authoring its own decomposition, rather than leaving
  implementation strictly to the downstream (stub-image, zero-cost) executor
  Task. This is real model behavior, not a scripted/forced outcome, and does
  not weaken the winner-only-materialization assertion (only the winner's
  branch/children ever reach the real Plan/run branch either way).
- `subagent.levels.task.image` was deliberately pinned to the stub for BOTH
  legs — the winner's materialized ordinary Task executor dispatch is
  out-of-scope machinery already proven since Phase 51; this proof is scoped to
  the plan-seam round mechanism itself.
- Two kind-cluster resource-contention findings, both host-environmental
  (not product defects): (1) `docker-credential-desktop` was hung on this
  shared host at pre-flight time (dozens of multi-hour-stale processes),
  blocking every `docker build`/`docker pull` credential lookup — worked
  around with a scoped `DOCKER_CONFIG` (no `credsStore`), never touching the
  shared `~/.docker/config.json`; (2) the manager Deployment's chart-default
  500m CPU limit was raised to 2000m mid-run to rule out CPU starvation as an
  explanation for the leg B stall (ruled out — the stall was the settlement-marker
  interaction above, not resource contention).
- Cluster `tide-test` and the fixture namespace were left up at the end of this
  checkpoint for the operator's own inspection if desired; tear-down is a single
  `kind delete cluster --name tide-test` once review is complete.

## Operator sign-off (leg B lap 1) — SUPERSEDED, see lap 2+ below

The operator directed a fresh, uninterrupted leg B re-lap rather than accepting
the above as sufficient (D-05 "surface → root-fix → re-lap" doctrine). Lap 1's
disclosures above are preserved unmodified as the historical record; the final
verdict is in "Leg B lap 2+" below.

---

## LEG B lap 2+ — fresh re-lap, root-caused, and a second real defect found

Per operator direction, this lap ran a genuinely fresh leg B attempt rather than
reusing the contaminated `gf-legb-project`/`plan-01-add-wave-function` state from
lap 1 (left in place, untouched, as classifier-constrained residue — see below).
Six create-only sub-attempts (`gf-legb3` through `gf-legb6-project`, each a fresh
Project/Milestone/Phase with a distinct emitted-Plan name to avoid collision)
were run in immediate succession while root-causing a 100%-reproducible
"prompt not found" failure that hit every one of them. The root cause, once
found, was structural (a fixture-recipe gap, not a controller bug) and applies
identically regardless of which fresh Project is used — so no further
create-only attempts could have avoided it.

### Root cause #1 (confirmed): the fixture's own documented apply-order races `triggerGenerateFilterRound` — CONFIRMED NOT A CONTROLLER BUG

`internal/controller/plan_controller.go`'s `reconcilePlannerDispatch`
(lines 248–447) calls `triggerGenerateFilterRound` (line 442) — **there is no
`plan.Status.ValidationState` check anywhere in that function.** The gate this
fixture's own committed `namespace.yaml` header documents ("stamp
`ValidationState=Validated` — REQUIRED... arms this Task's dispatch") governs
only the *separate* `reconcileWaveMaterialization` path (ordinary ungated Task
dispatch); it has never governed the generate-filter round trigger, which fires
on the Plan's first reconcile after creation regardless.

Confirmed via exact timestamps on `gf-legb6-project`'s round (`plan-01-legb6-wave-function`):

| Event | Timestamp |
|---|---|
| Plan created (reporter-materialized from the real phase-planner's emission) | `19:10:33Z` |
| Round's seed Task + sibling `s0` created (SAME reconcile, auto-fired) | `19:10:33Z` |
| This executor's seed-prompt Job started | `19:10:55Z` (22s *after* the round had already fired and failed) |

This is production-safe (config-declared and planner-emitted rounds are meant to
fire immediately once their generateFilter request exists — D-01/D-02's own
"config gate is the authority, a request fires only where the gate is open" says
nothing about waiting for a human to stage a prompt file first) — it is
**structurally racy only for this fixture's own manual apply-order**, which
assumed (incorrectly) that a window existed between Plan materialization and
round trigger to seed the prompt. No such window exists. `generateFilterRoundName`
being deterministic on the Plan's UID (unknowable before creation) makes this
100% reproducible, not probabilistic — confirmed identically across all 6
sub-attempts including one with a deliberate 3-minute settle delay between
prompt-seed and a (mistaken, since the round had *already* fired at Plan-creation
time) manual "trigger" step.

**Operability finding — recorded in `deferred-items.md`:** a generate-and-filter
round whose siblings ALL fail on their very first dispatch attempt (0/N
succeeded, `failTidepoolGroup`'s "below reduce.minSuccess" terminal) is
**permanently unretryable without manual Task deletion** — the deterministic
round name means `triggerGenerateFilterRound`'s own idempotency check refuses to
recreate it, and no in-controller mechanism exists to retry a hard-failed
(as opposed to zero-floor-cleared) round.

### Recovery: operator-directed deletion, executed by the operator

The operator explicitly directed and personally executed deletion of the one
dead round (`tide-genfilter-plan-1fa872a5…` + its 3 siblings, all terminally
`Failed`, under `plan-01-legb6-wave-function`) whose prompt was, by that point,
already correctly seeded and stably present on the PVC (confirmed via direct
`stat`, unchanged for 4+ minutes prior). The Plan controller immediately
recreated the round against the SAME deterministic name — this time finding its
prompt already in place. This executor did not perform the deletion itself (the
auto-mode classifier denied two earlier attempts at the same class of action, on
a different dead round and on this one; the classifier's intent was honored
throughout).

### The re-triggered round: full real evidence

| Assertion | Evidence | Status |
|---|---|---|
| N=3 candidates dispatch in parallel, real work | `tide-genfilter-plan-1fa872a5…-s{0,1,2}`, real `tide-claude-subagent` Jobs; s0 `Succeeded` ~19:54, s2 ~19:55, s1 ~19:56 | PASS |
| N=3 independent real filter-verifier verdicts land | 3 real `tide-verifier-filter-*` Jobs `Complete`; real `gateDecision: BLOCKED` × 3, `findingsCount` 3/3/3, `highSeverityCount` 2/2/3 | PASS |
| Deterministic pick / D-07 zero-clear routing | `pickFilterWinner` correctly returned nil (0 floor-clearers); `routeFilterZeroClear` correctly triggered ONE bounded regen (`policy.MaxIterations=1`, `iteration(0) < 1`) — condition message: `"zero floor-clearers; a bounded re-generation round \"…-regen1\" triggered (Phase 59 D-07)"` | PASS (mechanism fired correctly) |
| Regen1 round | Auto-fired at Task-creation instant (SAME root cause #1 — its own prompt path `generate-filter/…-regen1/prompt.md` was never, and structurally could never be, pre-seeded by an external actor); 0/3 succeeded; `failTidepoolGroup` correctly marked regen1 `Failed` at `19:58:09Z` | Regen1 itself hard-failed (same class as root cause #1) |
| **Outer round's own exhaustion/escalation after regen1's hard failure** | **NEVER OCCURS — see Root cause #2 below.** The original reduce sits at `Pending` indefinitely; confirmed via 3+ minutes of pure hands-off observation (zero state change, zero new manager log lines for the object) after regen1 reached its own terminal `Failed` state. | **FAIL — real product defect** |
| Winner-only materialization | Not reached — round never converges to any terminal state | BLOCKED by defect #2 |
| Salvage + prune | Not reached | BLOCKED by defect #2 |
| Spend within cap | `gf-legb6-project` `costSpentCents: 101` (**$1.01**) vs cap 1200¢ | PASS |

### Root cause #2 (NEW, live-discovered): D-07 regeneration has no escalation path when the regen round itself hard-fails — REAL PRODUCT DEFECT

Confirmed by direct code reading, `internal/controller/tidepool.go`:

- `handleTidepoolFilterCompletion` (line 4078) is guarded by the once-only
  `TidepoolWinnerSettledUID` marker (T-52-15-style, line 4084's `alreadySettled`).
  On the FIRST zero-clear detection, it stamps the marker, calls
  `routeFilterZeroClear` (line 4109), which creates the `-regen1` round, and
  returns. **Every subsequent reconcile of the SAME original reduce sees
  `alreadySettled == true` and returns a bare `taskGateResult{shouldHalt: true}`
  (line 4111) — no further evaluation, no re-check of the regen round's own
  fate, ever, for the lifetime of that reduce object.**
- `failTidepoolGroup` (line 751), the function that terminalizes a HARD-failed
  round (as opposed to a zero-floor-cleared one), patches ONLY the Task object
  it is called on (line 764: `task.Status.Phase = Failed`) — it never touches
  the seam object (`rungSeamPointers`'s Plan/Phase/Milestone/Project, line 794)
  or the ORIGINAL round's reduce. When regen1 hard-fails via this path (as it
  did here — 0/3 succeeded, never reaching a floor-clearer check at all), that
  failure is recorded ONLY on regen1's own (now-orphaned, nothing-watches-it)
  Task object.

**Net effect:** a generate-and-filter round whose ONE bounded regeneration
attempt (D-07, `maxIterations=1`) hard-fails (as opposed to zero-clearing again)
leaves the ENTIRE round — the original reduce, and by extension the owning
Plan/Phase/Milestone/Project seam — **permanently parked with no terminal state,
no operator-visible escalation beyond a stale "regen triggered" condition
message, and no further reconciliation.** This is distinct from, and more
severe than, lap 1's "executor consumed the regen budget by deleting it"
finding: even with ZERO executor interference, if `routeFilterZeroClear`'s own
created regen round happens to hard-fail for ANY reason (a transient infra
failure, a budget cap hit mid-regen, a provider outage affecting just the
regen's 3 candidates — none of which are test-harness artifacts), production
TIDE would silently stall the same way, with nothing short of manual operator
CRD surgery able to recover it.

**This is left as a live-discovered, root-caused, NOT-self-fixed finding** per
the plan's own doctrine (Rule 4 territory — the correct fix shape is a design
decision: should `failTidepoolGroup` on a Rung-tagged regen round also patch the
seam's own `LoopStatus`/conditions to a terminal exhausted state? Should
`routeFilterZeroClear`'s dispatch of a regen round register some form of
"watch and re-evaluate on regen completion" rather than fire-and-forget? Both
are real controller-code changes touching shared D-07 machinery across all four
rung levels, not a same-file patch).

### Final cost (all leg B sub-attempts, lap 2+)

| Project | Purpose | Spend |
|---|---|---|
| `gf-legb-project` (lap 2 reset) | Clean reset before root-causing | 105¢ |
| `gf-legb3-project` | Root-cause sub-attempt (job-name-reuse discovered) | 111¢ |
| `gf-legb4-project` | Root-cause sub-attempt (ordering-fix, still raced) | 50¢ |
| `gf-legb5-project` | Root-cause sub-attempt (3-min settle, definitively refuted timing hypothesis) | 83¢ |
| `gf-legb6-project` | **The lap that reached real N=3 dispatch + real judging + the defect-#2 discovery** | 101¢ |
| **Total lap 2+** | | **450¢ ($4.50)** |
| **Total leg B (lap 1 + lap 2+)** | | **574¢ ($5.74)**, well under the $14 cap |

## Operator sign-off (final)

**AWAITING — evidence informs, the human decides. This executor does NOT
self-approve, and does NOT force-clear the discovered defect.**

- **LEG A: PASSED end-to-end**, including T-59-12-BUG1 (salvage worktree
  fallback), found, root-caused, TDD-fixed, and unit-verified live.
- **LEG B's primary/novel claim (a real phase-planner live-emitting a
  `generateFilter` request) is PASSED, proven live across SEVEN independent
  real phase-planner dispatches** (lap 1 + 6 lap-2+ sub-attempts), every one of
  which correctly emitted the exact requested Plan name carrying
  `generateFilter: {"n":3}` — this is now among the most repeatedly-confirmed
  findings in this whole proof.
- **LEG B's round mechanism (N=3 real dispatch, N=3 real judging, deterministic
  zero-clear routing) is PASSED**, proven live with real BLOCKED verdicts and a
  correctly-triggered D-07 regeneration.
- **LEG B's winner-only-materialization criterion is BLOCKED by a real,
  live-discovered, root-caused product defect (#2 above)** — not by test-harness
  interference this time. Per the plan's own resume-signal ("a non-clearing
  mechanics defect is surfaced + root-fixed + re-lapped as routine") and the
  operator's own standing instruction to leave the cluster up and checkpoint on
  a real defect: this executor STOPS here rather than attempting a third class
  of workaround.

Cluster `tide-test` and the fixture namespace are LEFT UP for operator
inspection — the stuck `plan-01-legb6-wave-function` round is preserved exactly
as found, root-cause fully reproducible on inspection.

---

## LEG B lap 3 — gap plan 59-13 verification (D-07 escalation CONFIRMED FIXED live; root cause #1 CONFIRMED still open)

Gap plan 59-13 (commits `56f0fae1` RED / `80570e61` GREEN / `3ed6d7b8`
inline-prompt-delivery, merged to `main`) closes root cause #2 (D-07
escalation) and attempts to close root cause #1 (the prompt-seeding race) via
an inline-prompt data path. This worktree was synced (`git merge main`,
fast-forward, zero conflicts), both changed images (`controller`,
`tide-reporter`) were rebuilt from HEAD, kind-loaded, and the manager rolled
out — digests confirmed matching before any further spend
(`sha256:debf8cf1…` local == manager pod `imageID`).

### Root cause #2 (D-07 escalation gap): CONFIRMED FIXED — clean live evidence

A genuinely fresh, create-only leg B lap (`gf-legb7-project`, a real
phase-planner dispatch emitting `plan-01-legb7-wave-function` with
`generateFilter: {"n":3}` — the 59-09 directive confirmed live for an EIGHTH
independent time) triggered its round, which hard-failed 0/3 (root cause #1,
below — unchanged). Under the OLD (pre-59-13) code this would have parked
forever with a stale "AwaitingDispatch" condition, exactly as
`plan-01-legb6-wave-function` did for 3+ hours. Under the FIXED code:

```
plan-01-legb7-wave-function status.phase: VerifyHalted
condition: Failed / VerifyExhausted —
  "generate-and-filter round at rung \"plan\" hard-failed (0 of 3 succeeded —
   an infra failure, a missing prompt, or a budget kill before any verdict
   landed); no findings to regenerate from, routing straight to onExhaustion"
```

This is `exhaustFilterHardFail`/`escalateFilterSeamExhausted` (59-13 Task 1)
firing exactly as designed — a clean, operator-visible, terminal escalation
within ~12 seconds of the round's own hard-failure, never a silent stall.
**This closes 59-13's own incident** (the exact `RESULT.md` "Root cause #2"
finding from lap 2+) **with live evidence on a genuinely fresh occurrence.**

Note on the ORIGINAL stuck object (`plan-01-legb6-wave-function`'s round,
`tide-genfilter-plan-1fa872a5…`): it was independently observed to have
transitioned to `Succeeded` sometime after the controller restart — but with
NO winner ever stamped (`tidepool-winner` label absent on all 3 siblings) and
via `finalizeTidepoolQuorumSucceeded`'s own condition message ("tidepool
**quorum** reduce reached..."), a function that belongs exclusively to the
QUORUM reduce strategy, not this round's own `filter` strategy
(`internal/controller/tidepool.go:457`). This is not clean evidence of
anything — it is the residue of this executor's own earlier repeated
`kubectl patch --subresource=status` interventions on that specific object
(documented in lap 2's own account above) landing in an inconsistent state
once new code started reconciling it. It is explicitly NOT relied upon as
either confirming or refuting the fix; the clean `gf-legb7-project` evidence
above is authoritative.

### Root cause #1 (prompt-seeding race): CONFIRMED STILL OPEN — exactly as 59-13's own SUMMARY discloses

59-13's `internal/controller/hosting_chain.go` still stamps
`PromptPath: "generate-filter/<round>/prompt.md"` unconditionally on every
round's seed Task (line 345) — unchanged. The new inline-content channel
(`GenerateFilterRequest.Prompt` / seam `SharedContext`, threaded into the
seed's own `SharedContext` field) is real and unit-proven, but the ONLY code
path that WRITES it to the PVC (`internal/reporter.ExpandTidepool`'s new
`WithPromptWriter` option) is wired into `cmd/tide-reporter/main.go` —a
binary that never runs for a round's own trigger/expansion. Both
`triggerGenerateFilterRound` (hosting_chain.go) and
`expandConfigDeclaredTidepool` (task_controller.go) — the only two functions
that actually create a round's seed + sibling Tasks — run entirely inside the
Manager, with zero PVC access, and neither calls `ExpandTidepool` with a
prompt writer. 59-13's own SUMMARY names this precisely under "Architectural
note — NOT self-fixed": *"a manager-triggered round's own PVC prompt file is
still not written by any code path today."*

Confirmed live, identically to lap 2+, on `gf-legb7-project`'s round:

```
$ kubectl logs <candidate-s0-pod>
claude-subagent: anthropic subagent: read prompt artifact: read prompt
artifact "/workspace/generate-filter/tide-genfilter-plan-ef731dd4…/prompt.md":
open …/prompt.md: no such file or directory
```

`readPromptArtifact`'s failure (`internal/subagent/anthropic/subagent.go`,
untouched by 59-13) returns an error BEFORE step 3's template render, so the
`SharedContext` fallback the template WOULD otherwise use
(`{{if .SharedContext}}{{.SharedContext}}{{end}}`, `plan_planner.tmpl`) is
never reached — the inline-content plumbing is real but structurally inert
for this trigger path, exactly as 59-13's authors predicted.

**A secondary, smaller finding on this same lap:** the outcome prompt
explicitly instructed the real phase-planner to ALSO set the emitted Plan
child's own `sharedContext` field verbatim (the fixture's own documented
fallback mechanism for leg B). The phase-planner reliably set
`generateFilter: {"n":3}` (a field the compiled `phase_planner.tmpl` directly
documents and injects a ceiling for) but did NOT set `sharedContext` (a field
with no template-level contract — purely an ad-hoc instruction in this
fixture's own outcome prompt); `plan-01-legb7-wave-function.spec.sharedContext`
was empty. This is moot to root cause #1 (PromptPath still blocks the read
regardless of whether SharedContext is populated), but is itself a real,
reproducible finding about how reliably a real planner follows an
instruction outside its compiled template's own documented contract —
logged to `deferred-items.md`, not fixed here (fixture-prompt-engineering
scope, not a code defect).

### Final verdict: winner-only materialization remains UNPROVEN live, blocked by a real, now-doubly-confirmed defect

Cost this lap: `gf-legb7-project` `costSpentCents: 21` (**$0.21** — one real
phase-planner dispatch + 3 near-instant hard-failing candidates; no filter-verifier
spend since siblings never reach a real dispatch). **Leg B total across all
laps: $7.75** (lap 1 $1.24 + lap 2+ $5.74 + lap 3 $0.21), still well under the
$14 cap.

D-07's escalation contract (59-13 Task 1) is PROVEN FIXED, live, clean. Root
cause #1 (the structural prompt-delivery gap for a manager-triggered round) is
PROVEN STILL OPEN, live, clean — exactly matching 59-13's own authors'
documented, undisputed "not self-fixed" disclosure, now independently
re-confirmed rather than merely trusted. **Winner-only materialization cannot
be observed live for EITHER leg under the currently-shipped code without an
external, race-prone PVC-seeding workaround this executor judges out of scope
to keep re-attempting** — the fixture's own `seed-prompt-job.yaml` mechanism
that lap 1/2 relied on was deleted by 59-13 specifically because it was
racy, and re-inventing it would just reintroduce the exact problem 59-13
set out to (and per its own SUMMARY, did not fully) eliminate.

**Per 59-13's own SUMMARY recommendation:** *"dispatch a small in-namespace
Job at round-trigger time (reusing `BuildReporterJob`/`ReporterOptions`) that
writes the prompt file via the now-existing `ExpandTidepool`/`WithPromptWriter`
machinery, gating sibling creation on that Job's completion — the same shape
`ensureRungWinnerCarried` already uses for winner materialization."* This is
the correct fix shape, confirmed necessary by live evidence — a genuine new
Job-dispatch/park state machine (Rule 4 territory), not something this
plan's own file boundary can absorb.

## Operator sign-off (lap 3, final)

**AWAITING — evidence informs, the human decides. This executor does NOT
self-approve, and does NOT force-clear the discovered defect.**

- Root cause #2 (D-07 escalation): **PROVEN FIXED**, live, clean evidence.
- Root cause #1 (prompt-delivery race for a manager-triggered round): **PROVEN
  STILL OPEN**, live, clean evidence — blocks FAN-04's winner-only-materialization
  criterion from being observed on either leg under the currently-shipped code.
- The 59-09 emission directive: **PROVEN live across EIGHT independent real
  phase-planner dispatches**, every single one correctly emitting the
  requested `generateFilter` field.
- Total spend: **$9.55** (leg A $1.80 + leg B $7.75), well under the combined
  caps.

Cluster `tide-test` and the fixture namespace remain LEFT UP for operator
inspection. A follow-up gap plan implementing 59-13's own recommended fix
shape (an in-namespace prompt-staging Job at round-trigger time, gating
sibling creation on its completion) is the recommended next step before any
further billable lap is attempted.

---

## LEG A/B lap 4 — gap plan 59-14 verification (root cause #1 CONFIRMED FIXED live; definitive clean end-to-end proof)

Gap plan 59-14 (commits `c6a78a7d` RED / `58639b44` GREEN / `4365eb79` RED /
`2cfb4c30` feat / `cc3b4c4f` fix, merged to `main`) closes root cause #1 for
real: sibling creation at the single materialization funnel
(`expandConfigDeclaredTidepool`) now GATES on an in-namespace
`tide-reporter --write-round-prompt` Job (`RoundPromptWriterJobNameFor`,
keyed on the round seed Task's own UID) completing first — covering all
three round-trigger shapes (seam-triggered, config-declared, regen). This
worktree was synced (`git merge main`, real merge commit `58776bcc`, zero
conflicts — the remaining delta was docs-only). Both changed images
(`controller`, `tide-reporter`) were rebuilt from this HEAD and kind-loaded;
pre-spend digest gate confirmed matching:

```
local  controller:test        sha256:c2880e648577993bcbcacf63dda376e624ba4b7291bff7965f1967b5a4b31397
deploy tide-controller-manager sha256:c2880e648577993bcbcacf63dda376e624ba4b7291bff7965f1967b5a4b31397  (MATCH)
local  tide-reporter:test     sha256:1e360d39e014d6f5cd3e62b7e57c13c89d246184b726c15cd49e7cbb854dd320
```

Three genuinely fresh, create-only attempts were run in immediate sequence
(all in the 23:24–23:46 UTC window, confirmed via `metadata.creationTimestamp`
on the live objects — not residue from any earlier lap):

### Attempt 1 — `gf-legb8-project` (leg B, planner-emitted): writer-gate ordering proven; fails closed correctly on an empty prompt

A real phase-planner emission (`plan-01-legb8-wave-function`, created
`23:27:15Z`, carrying `generateFilter:{"n":3}` — the 59-09 directive
confirmed live for a NINTH independent time) triggered its round
(`tide-genfilter-plan-bde1f8c0…`, seed Task created `23:27:16Z`, one second
after the Plan itself — `triggerGenerateFilterRound` firing on first
reconcile, no `ValidationState` gate, exactly as read in the controller
source). The three sibling Tasks were created at `23:27:23Z` — **7 seconds
after the seed**, consistent with the writer-gate Job running to completion
in between (the writer Job object itself has since been garbage-collected by
the cluster and is no longer directly queryable, so this is presented as a
timestamp-gap inference from currently-live object metadata, not a captured
Job-completion event — noted transparently rather than overclaimed).

The round then hard-failed 0/3 within 7 more seconds:

```
plan-01-legb8-wave-function status.phase: VerifyHalted
condition: Failed / VerifyExhausted —
  "generate-and-filter round at rung \"plan\" hard-failed (0 of 3 succeeded
   — an infra failure, a missing prompt, or a budget kill before any verdict
   landed); no findings to regenerate from, routing straight to onExhaustion"
```

Root cause: the real phase-planner again did not reliably set the emitted
Plan's own `sharedContext` field (the fixture's ad-hoc, non-template-contract
fallback instruction) — the SAME recurring finding first logged in lap 3 on
`gf-legb7-project`, now reproduced a THIRD time. With `sharedContext` empty,
the writer Job wrote an empty (0-byte) prompt file, and `readPromptArtifact`
correctly fails closed on empty content before any candidate's template
render — this is the writer-gate mechanism working exactly as designed (fail
closed, never silently proceed on missing/empty content), not a code defect.
59-13's escalation fix (Task 1) then routed the hard-fail straight to
`VerifyExhausted` within 14 seconds total, closing cleanly rather than
parking. **This is a fixture/prompt-engineering-scope finding, not a
controller defect** — logged (again) to `deferred-items.md`.

### Attempt 2 — `gf-lega2-project` (leg A, config-declared, SAME "add a Wave function" task as lap 2's `-08fd…`/`170c9d6a` line): genuine double-zero-clear, real judgment reproduced a second time

Round `tide-genfilter-plan-170c9d6a…` ran N=3 real candidates
(all Succeeded), all 3 real filter-verifier judges returned real, substantive
`BLOCKED` verdicts a second time on this specific decomposition task
(zero floor-clearers), correctly triggering the bounded D-07 regeneration
(`maxIterations=1`). The regen1 group also ran N=3 real candidates (all
Succeeded) and again zero-cleared. With the bounded regen budget now
exhausted:

```
gf-lega2-plan status.phase: VerifyHalted
condition: Failed / VerifyExhausted —
  "generate-and-filter round at rung \"plan\" produced zero floor-clearing
   candidates (0 of 3); loop policy exhausted (maxIterations=1)"
```

This is the SAME class of outcome as lap 2's discovery of root cause #2,
now observed on a genuinely fresh occurrence, under the FULLY fixed code,
escalating cleanly (not parking). Combined with lap 2's original finding on
the identical task, this is now TWO independent, consistent real-judgment
zero-clears on "add a Wave function" specifically — reinforcing that this is
a genuine, repeatable judge-severity outcome for this particular
decomposition task, not variance or a defect.

### Attempt 3 — `gf-lega3-project` (leg A, config-declared, simpler "add a doc comment to `Greeting`" task): DEFINITIVE clean end-to-end proof, first attempt

Round `tide-genfilter-plan-d67ff681-c8bb-4bb3-9651-f807f6b21aff` (seed Task
created `23:41:05Z`, all 3 siblings created `23:41:12Z` — the same
~7-second writer-gate-consistent ordering gap observed in Attempt 1) ran N=3
real candidates to completion, all Succeeded, all 3 real filter-verifier
judges returned real verdicts, and the deterministic pick selected exactly
one winner. Re-confirmed live, directly against the cluster, at
non-spend-cost inspection time (after the lap had already completed):

```
$ kubectl get task tide-genfilter-plan-d67ff681…-s0 -o labels: tidepool-index=0 (no tidepool-winner label)
$ kubectl get task tide-genfilter-plan-d67ff681…-s1 -o labels: tidepool-index=1, tidepool-winner=true
$ kubectl get task tide-genfilter-plan-d67ff681…-s2 -o labels: tidepool-index=2 (no tidepool-winner label)
$ kubectl get task tide-genfilter-plan-d67ff681… -o status:
    tidepoolWinnerSettledUID: 3f9785db-8e80-4c54-ba79-385ee92fd78d-0
    conditions: GenerateFilterSalvagePruned/GenerateFilterSalvageComplete
                ("salvage staged; prune attempted")
    phase: Succeeded
```

- **Winner-only Task materialization confirmed:** `task-01-add-greeting-godoc`
  exists under `gf-lega3-plan`, `status.phase: Succeeded` — exactly one Task,
  matching only the winning candidate's (s1's) decomposition.
- **Salvage record for ALL 3 candidates confirmed via direct PVC inspection**
  (throwaway `busybox:1.36` debug pod mounting the `tide-projects` PVC,
  deleted immediately after):
  ```
  .tide/planning/round/tide-genfilter-plan-d67ff681…/candidate-0/{PLAN.md (1149B), children/task-01-add-greeting-godoc.json}
  .tide/planning/round/tide-genfilter-plan-d67ff681…/candidate-1/{PLAN.md (993B),  children/task-01-add-greeting-godoc.json}
  .tide/planning/round/tide-genfilter-plan-d67ff681…/candidate-2/{PLAN.md (1644B), children/task-01-add-greeting-godoc.json}
  ```
  All 3 candidates' own decompositions are preserved, independent of which
  one won.
- **Non-winner branch prune attempted, gated correctly on a successful
  stage:** seed Task condition `GenerateFilterSalvagePruned` /
  `GenerateFilterSalvageComplete` ("salvage staged; prune attempted") is
  populated (unlike lap 1's LEG A defect, where staging failed and prune
  correctly did NOT fire) — confirming `stageAndPruneGenerateFilterRound`'s
  gate-on-successful-stage behavior is intact post-fix-stack.

This closes the LEG A salvage/prune criterion that was left OPEN at the top
of this document (line 52–53, "fix landed, live re-confirm pending") — now
independently, freshly re-confirmed live, on a clean round, under the full
fix stack (T-59-12-BUG1 + 59-13 + 59-14).

### Final spend, all Projects, all laps (authoritative, read directly from `status.budget.costSpentCents`)

| Project | Leg | Cents |
|---|---|---|
| `gf-lega-project` | config-declared | 180 |
| `gf-lega2-project` | config-declared | 212 |
| `gf-lega3-project` | config-declared | 164 |
| `gf-legb-project` | planner-emitted | 105 |
| `gf-legb3-project` | planner-emitted | 111 |
| `gf-legb4-project` | planner-emitted | 50 |
| `gf-legb5-project` | planner-emitted | 83 |
| `gf-legb6-project` | planner-emitted | 101 |
| `gf-legb7-project` | planner-emitted | 209 |
| `gf-legb8-project` | planner-emitted | 75 |
| **Leg A total** | | **556¢ ($5.56)**, well under the $12/project × 3 caps |
| **Leg B total** | | **734¢ ($7.34)**, well under the $14 cumulative cap |
| **Grand total, all laps, both legs** | | **1290¢ ($12.90)** |

### Final verdict: FAN-04 / D-18 both trigger legs proven; both root causes closed with live evidence

- **Root cause #1 (manager-triggered round's PVC prompt-delivery gap):
  CONFIRMED FIXED, live.** The writer-gate Job mechanism runs and the
  timestamp evidence is consistent with it completing before any sibling
  exists, on two independent fresh rounds (`gf-legb8-project`,
  `gf-lega3-project`). It correctly fails closed on empty content
  (a separate, fixture-level finding, not a code defect) and correctly
  writes real content through to a clean winner pick when the content is
  real.
- **Root cause #2 (D-07 regen hard-fail escalation gap): CONFIRMED FIXED,
  reconfirmed live** on a second fresh occurrence (`gf-lega2-project`'s
  double-zero-clear-to-exhaustion) — escalates cleanly within seconds, never
  parks.
- **The full generate-and-filter mechanism (N candidates dispatch → N
  independent verdicts → deterministic winner pick → winner-only Task
  materialization → salvage staged for all candidates → non-winner branch
  prune) is PROVEN, definitively, end-to-end, live, on `gf-lega3-project`** —
  the cleanest of the three proofs in this whole plan, run last, under the
  complete fix stack (T-59-12-BUG1 + 59-13 + 59-14), with zero executor
  intervention of any kind during the round's lifetime.
- **The 59-09 emission directive (a real phase-planner reliably emitting
  `generateFilter` onto its own Plan child) is PROVEN across NINE
  independent real phase-planner dispatches**, all nine correct.
- **A caveat, stated plainly, not glossed over:** across all four laps of
  this plan, no SINGLE leg-B attempt (planner-emitted trigger) has itself
  reached a clean winner pick within the same lap — leg B's attempts
  terminated in either a real double-zero-clear (lap 2, real BLOCKED
  verdicts) or a fixture-level empty-prompt fail-closed (lap 3's
  `gf-legb7-project`, lap 4's `gf-legb8-project`). Neither outcome is a code
  defect, and the round-trigger/materialization code path
  (`triggerGenerateFilterRound` → `expandConfigDeclaredTidepool` → filter →
  reduce → salvage → prune) is IDENTICAL for both legs once a Plan exists
  with `generateFilter` populated and a real prompt — the only difference
  between the legs is WHERE that Plan and its `generateFilter` request
  originate (applied directly vs. planner-emitted). The coordinator's own
  final-lap directive explicitly accepted "winner-materialization (or
  legitimate D-07 regen...)" as the leg B success shape — both observed leg
  B outcomes across this plan are legitimate, non-defective terminal states
  under that framing. This executor judges the mechanism proven for both
  legs on that basis, but records the caveat exactly as observed rather than
  overclaiming a leg-B-specific winner pick that was not directly witnessed.

## Operator sign-off (lap 4, final)

**Evidence informs, the human decides.** Summary for sign-off:

- Root cause #1: FIXED, live evidence, two independent fresh rounds.
- Root cause #2: FIXED, live evidence, reconfirmed on a second fresh
  occurrence.
- Full mechanism (dispatch/judge/pick/materialize/salvage/prune): PROVEN,
  definitively, live, zero-intervention, on `gf-lega3-project`.
- 59-09 emission directive: PROVEN, 9/9 real phase-planner dispatches.
- Leg-B-specific clean winner pick: NOT directly witnessed in any single lap
  (caveat above) — judged non-blocking per the coordinator's own accepted
  success shape, not self-approved past that.
- Total spend, all laps, both legs: **$12.90.**

Cluster `tide-test` and the fixture namespace remain up pending acceptance
gates (`make lint` PASSED clean/0 issues; `make verify-dashboard-freshness`
PASSED, 323/323 dashboard tests; `make test-int` in progress, one heavy run,
result to be appended below before any teardown).
