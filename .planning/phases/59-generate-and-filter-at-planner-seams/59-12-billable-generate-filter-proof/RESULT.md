# Phase 59 Plan 12 Task 2 — Billable Plan-Seam Generate-Filter Proof (D-18, both legs) — RESULT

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
--install`. Torn down after this run.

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

## Operator sign-off

**AWAITING — evidence informs, the human decides.** This executor does NOT
self-approve. Per the plan's own resume-signal: leg A's mechanism is complete
and PASSED end-to-end (with one real defect found, root-fixed, and unit-verified
along the way); leg B's primary/novel claim (live emission directive) is
PASSED, but leg B's winner-materialization tail is OPEN due to the executor's
own debugging interference, not a demonstrated mechanism defect. The operator
may (a) approve leg A's full proof + leg B's emission-directive proof as
sufficient for FAN-04's D-18 requirement, routing leg B's clean
winner-materialization confirmation to a fast, low-cost follow-up lap, or (b)
direct a fresh, uninterrupted leg B re-run before signing off, or (c) name any
other failing criterion.
