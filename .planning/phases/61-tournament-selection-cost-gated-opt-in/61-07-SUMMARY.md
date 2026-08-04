---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 07
subsystem: testing
tags: [kind, ginkgo, tournament, fan-out, integration-test, ci-gates]

# Dependency graph
requires:
  - phase: 61-03
    provides: dispatchTournamentReduce (N*K panel dispatch, deterministic rank), the whole-shape N*(1+K)+1 reservation
  - phase: 61-04
    provides: ensureTournamentMerge (the real "+1" graft-merge Job dispatch + winner-carry)
  - phase: 61-05
    provides: triggerTournamentRound (both trigger legs) + checkTournamentGenerateFilterConflict (D-12)
  - phase: 61-06
    provides: stageAndPruneTournamentRound (salvage record + prune-after-stage), wired into the real dispatch path
provides:
  - "test/integration/kind/testdata/tournament-fixture/ — the kind Layer-B fixture: config-declared leg, planner-emitted leg (own isolated namespace), rails-overmaxshape leg, D-12 mutual-exclusion leg, stub verdict mode, a budget cap covering the whole N*(1+K)+1 reservation"
  - "test/integration/kind/tournament_test.go — the cheap-tier Ginkgo spec proving the full tournament round (bracket + real graft-merge dispatch + winner-carry + salvage/prune) end-to-end on a live kind cluster with stub images, zero/cheap spend"
  - "tournamentPanelSeatJobName (internal/controller/tournament.go) — the production fix for a K8s 63-char label-value violation the live lap surfaced in dispatchTournamentPanel's seat-job naming"
  - "roleExecutor (internal/controller/dispatch_helpers.go) — the goconst-driven consolidation of the \"executor\" role literal, mirroring Phase 57's identical fix for \"planner\""
  - "ci.yaml-only gate results recorded for this phase: verify-dashboard-freshness PASS, kind image-pin test PASS, make lint 1 pre-existing gocyclo finding documented in deferred-items.md (not fixed — safety-critical, out of this plan's scope)"
affects: [61-08]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Disjoint-namespace-per-scenario when two scenarios in the SAME kind fixture target the SAME rung: cmd/stub-subagent's dispatchPlannerSuccess names a plan-rung round's real winner-carried child literally \"stub-task-1\" (not scoped by round/Plan name) — generate-filter-ceiling-fixture's four scenarios avoid this naturally (each targets a DIFFERENT rung, so a DIFFERENT stub name); this fixture's two plan-rung legs (config-declared, planner-emitted) needed a genuinely separate Namespace to avoid an ownership-mismatch AlreadyExists collision."
    - "K8s label-value length is a real, easy-to-miss constraint on any job-naming scheme that appends a per-seat suffix to an existing verifier-job-naming helper: K8s auto-derives a job-name pod-template label from a Job's own .metadata.name, capped at 63 chars — a naming scheme proven safe at K=1 (no suffix) is not automatically safe once a \"-seatN\" suffix is added for K>1."
    - "Eventually (not a single Get) around any status field a SEPARATE reconcile (not the one that just flipped Status.Phase=Succeeded) is responsible for stamping — the merge member's own winner label is stamped by the REDUCE task's reconcile, not synchronously with the merge member's own Job-completion reconcile."

key-files:
  created:
    - test/integration/kind/testdata/tournament-fixture/namespace.yaml
    - test/integration/kind/testdata/tournament-fixture/namespace-pe.yaml
    - test/integration/kind/testdata/tournament-fixture/hierarchy.yaml
    - test/integration/kind/testdata/tournament-fixture/config-declared.yaml
    - test/integration/kind/testdata/tournament-fixture/planner-emitted.yaml
    - test/integration/kind/testdata/tournament-fixture/rails-overmaxshape.yaml
    - test/integration/kind/testdata/tournament-fixture/mutual-exclusion.yaml
    - test/integration/kind/tournament_test.go
    - .planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md
  modified:
    - internal/controller/tournament.go
    - internal/controller/tournament_test.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/span_emission.go
    - internal/controller/task_controller.go

key-decisions:
  - "No seed-prompt-job.yaml in the fixture (deviates from the plan's literal files_modified list): Phase 59 plans 59-13/59-14 already retired the externally-authored, racy prompt-staging Job for the closest analog (generate-and-filter) in favor of a controller-dispatched, in-namespace prompt-writer (ensureRoundPromptWritten/WriteRoundPrompt) that plan 61-03 already generalized to recognize the tournament/ PromptPath prefix — reproducing the retired Job would reintroduce exactly the race 59-13 fixed."
  - "Fixture design mirrors generate-filter-ceiling-fixture's cheap-tier shape (hierarchy.yaml + namespace.yaml, no external git-http-server manifest — the Go test provisions it inline via the shared medium_http_test.go helpers), not generate-filter-fixture's billable-proof shape (real demo-remote YAML files) — the latter is 61-08's own domain (the billable proof), not this cheap-tier plan's."
  - "config-declared.yaml doubles as the Helm values overlay (the file literally IS what opens the tournament chart gate, applied via helm upgrade -f) rather than a K8s manifest — 'opens the tournament chart gate' is inherently a chart-config action; the other three scenario files are genuine per-scenario K8s manifests (each a full disjoint Project tree)."
  - "D-12's mutual-exclusion park is proven via CR-level dual-authorship alone (spec.generateFilter AND spec.tournament both set on one Plan) with the generateFilter chart gate left OFF — checkTournamentGenerateFilterConflict's own bothRequestsAuthored branch fires independent of either gate's state, so this is a stronger, more targeted proof than also opening the generateFilter gate."
  - "Root-fixed (not worked around) the K8s 63-char label-value violation dispatchTournamentPanel's own seat-job naming hit on the live cluster: tournamentPanelSeatJobName is a dedicated, shorter scheme scoped to the tournament panel's own seat dispatch — the shared VerifierJobName helper and Phase 59's filter-verifier call site (which never needed the extra \"-seatN\" suffix) are untouched."
  - "Fixed the goconst finding on the pre-existing \"executor\" literal (span_emission.go/task_controller.go) but NOT the gocyclo finding on gateChecks — the former is a zero-risk, well-precedented constant extraction (Phase 57 plan 57-12 did the identical fix for \"planner\"); the latter is a real logic-structure change to a 32-branch safety-critical dispatch gate that plan 61-04 (not this plan) pushed over the gocyclo threshold, and a same-plan rushed extraction carries real regression risk for no correctness benefit. Documented in deferred-items.md rather than silently patched or silently left unmentioned."

requirements-completed: [FAN-05]

# Metrics
duration: ~2h10m
completed: 2026-08-04
---

# Phase 61 Plan 07: Tournament Cheap-Tier Kind Mechanics Proof Summary

**A live single-node kind cluster proves the whole cost-gated tournament round — N*K panel, deterministic bracket rank, a REAL graft-merge Job dispatch, winner-carry materialization, and salvage/prune — at both trigger legs and both park paths, at zero/cheap spend; the run surfaced and root-fixed a genuine K8s label-length production bug in the panel's own seat-job naming.**

## Performance

- **Duration:** ~2h10m (includes 4 full kind-cluster rebuild/re-run cycles while iterating a live production bug and two test-design races to ground; the final clean `make test-int` run alone took ~40 min)
- **Started:** 2026-08-04T20:23:25Z
- **Completed:** 2026-08-04T22:45:28Z
- **Tasks:** 3
- **Files modified:** 14 (9 created, 5 modified)

## Accomplishments

- `test/integration/kind/testdata/tournament-fixture/` — a kind Layer-B fixture covering all four `<must_haves>` scenarios at the plan seam: config-declared (N=3 from the shared chart gate), planner-emitted (N=2 from `spec.tournament.n`, its own isolated namespace), rails-overmaxshape (D-03 park, zero siblings), and D-12 mutual-exclusion (both `spec.generateFilter` and `spec.tournament` authored on one Plan, parks loudly).
- `test/integration/kind/tournament_test.go` — the Ginkgo spec driving all four legs live: N*K=6 (resp. 4) panel Jobs land real per-candidate verdicts, the deterministic bracket tie-break lands on s0, a REAL graft-merge Job dispatches and is re-stamped the winner (never the original bracket-winner sibling), the merged artifact materializes under the seam via the unmodified winner-carry path, and the salvage stage+prune Jobs dispatch with `TournamentSalvagePruned` reaching True.
- Root-fixed a genuine production bug the FIRST live run surfaced: `dispatchTournamentPanel`'s seat-job name (`VerifierJobName(...)+"-seatN"`, Phase 59's filter-verifier naming reused verbatim) is 65 characters for a real UUID — one over K8s's 63-char label-value cap (K8s auto-derives a `job-name` pod-template label from the Job's own name) — so EVERY panel-seat Job create failed with `Invalid value: ... must be no more than 63 characters`. `tournamentPanelSeatJobName` is a dedicated, shorter naming scheme; a RED-first regression test (`TestTournamentPanelSeatJobName_FitsK8sLabelValueLimit`) proves the invariant via `k8s.io/apimachinery/pkg/util/validation.IsValidLabelValue`.
- Fixed a genuine fixture-design race the SECOND live run surfaced: two plan-rung tournament rounds (config-declared, planner-emitted) sharing one namespace both try to materialize a winner-carried child literally named `stub-task-1` (`cmd/stub-subagent`'s naming is not round-scoped) — the second round's reporter found the name `AlreadyExists` (owned by the FIRST round's target) and silently treated it as already-carried. Isolated the planner-emitted leg into its own Namespace.
- Wired the three ci.yaml-only gates into this phase's verification for the first time (`make lint`, `make verify-dashboard-freshness`, the kind image-pin test) — closing the STATE.md-carried "GSD per-phase verification never runs these" gap. `verify-dashboard-freshness` and the image-pin test are clean; `make lint` surfaced 4 findings, 3 fixed (2 in this plan's own new test file, 1 a zero-risk `goconst` constant extraction mirroring Phase 57's identical precedent), 1 genuinely deferred (`gocyclo` on `gateChecks`, safety-critical, traces to plan 61-04 not this plan — see `deferred-items.md`).
- Full `make test-int` verified green in MAKE_EXIT + zero-FAIL-lines form: Layer A envtest 56/56, Layer A2 heavy (incl. the previously-observed-flaky boundary-push Test 9, which passed under the full run's own budget), Layer B kind 37/37 specs including the new tournament spec, plus every bundled plain go-test (helm-template contract tests, the image-pin test).

## Task Commits

1. **Task 1: tournament-fixture directory (both legs, rails leg, D-12, budget cap, stub verdicts)** - `5a4dcaa3` (test)
2. **Task 2: Cheap-tier kind mechanics spec on a live cluster** - three commits, see below (deviation: the live lap surfaced a production bug and a fixture-design race that needed root-fixing before the spec could pass, each landed as its own atomic commit rather than folded silently into the spec commit):
   - `50a8e60c` (fix) - the K8s 63-char label-value production bug
   - `1872a25a` (fix) - the planner-emitted-leg namespace isolation
   - `8b4753c5` (test) - the Ginkgo spec itself, now green
3. **Task 3: Wire ci.yaml-only gates into phase verification** - two commits:
   - `ffe1f317` (chore) - the `make lint` gate wiring + the "executor" goconst fix
   - `0d678aca` (docs) - the gate-results record + `deferred-items.md`

_Note: no separate plan-metadata commit in worktree mode — the orchestrator handles shared-file commits after merge._

## Files Created/Modified

- `test/integration/kind/testdata/tournament-fixture/namespace.yaml` - the shared Namespace + tide-secrets Secret (config-declared/rails-overmaxshape/mutual-exclusion legs)
- `test/integration/kind/testdata/tournament-fixture/namespace-pe.yaml` - the SECOND, isolated Namespace + Secret for the planner-emitted leg
- `test/integration/kind/testdata/tournament-fixture/hierarchy.yaml` - the config-declared leg's disjoint Project→Milestone→Phase→Plan tree
- `test/integration/kind/testdata/tournament-fixture/config-declared.yaml` - the Helm values overlay opening `subagent.tournament.levels.plan` (n:3, k:2 dominance panel) for the whole Describe block
- `test/integration/kind/testdata/tournament-fixture/planner-emitted.yaml` - the disjoint tree whose Plan authors `spec.tournament.n:2`, overriding the chart default
- `test/integration/kind/testdata/tournament-fixture/rails-overmaxshape.yaml` - the disjoint tree with `fanout.maxShape:2` below the chart's n:3
- `test/integration/kind/testdata/tournament-fixture/mutual-exclusion.yaml` - the disjoint tree whose Plan authors BOTH `spec.generateFilter` and `spec.tournament`
- `test/integration/kind/tournament_test.go` - the Ginkgo Describe/It + all helper functions driving the four legs
- `internal/controller/tournament.go` - `tournamentPanelSeatJobName` (the K8s label-length fix)
- `internal/controller/tournament_test.go` - the fixture updated to match production's new job-name construction; `TestTournamentPanelSeatJobName_FitsK8sLabelValueLimit` added; a pre-existing rangeint/prealloc lint pair fixed
- `internal/controller/dispatch_helpers.go` - `roleExecutor` constant (mirrors `rolePlanner`)
- `internal/controller/span_emission.go` - `role = "executor"` → `role = roleExecutor`
- `internal/controller/task_controller.go` - `Role: "executor"` → `Role: roleExecutor`
- `.planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md` - the `gocyclo`-on-`gateChecks` deferred-item write-up

## Decisions Made

See `key-decisions` in the frontmatter for the full rationale on: (1) omitting `seed-prompt-job.yaml`, (2) mirroring the cheap-tier ceiling-fixture shape rather than the billable-proof fixture shape, (3) `config-declared.yaml` doubling as the Helm values overlay, (4) proving D-12 via CR-level dual-authorship alone, (5) the root-fix (not workaround) for the K8s label-length bug, (6) fixing `goconst` but deferring `gocyclo`.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] `dispatchTournamentPanel`'s seat-job name exceeds the K8s 63-char label-value limit**
- **Found during:** Task 2, first live kind run
- **Issue:** `VerifierJobName(filterVerifierJobLevel, candidateUID, 1) + "-seat" + seatIdx` (Phase 59's filter-verifier naming reused verbatim) is "tide-verifier-filter-" (21) + a 36-char UUID + "-1-seatN" (8) = 65 chars — K8s auto-derives a `job-name` pod-template label from the Job's own `.metadata.name`, and label VALUES cap at 63 chars. EVERY panel-seat Job create failed with `spec.template.labels: Invalid value: ...: must be no more than 63 characters`, so the reduce Task parked forever, never reaching the merge stage.
- **Fix:** `tournamentPanelSeatJobName(candidateUID, seatIdx)` — a dedicated, shorter scheme (`"tide-tourn-panel-<uid>-s<N>"`, 56 chars for a real UUID) scoped to the tournament panel's own seat dispatch only; the shared `VerifierJobName` helper and Phase 59's own filter-verifier call site (K=1, no suffix, 59 chars, never over the cap) are untouched.
- **Files modified:** `internal/controller/tournament.go`, `internal/controller/tournament_test.go` (the existing 61-03 fixture updated to construct the same name; `TestTournamentPanelSeatJobName_FitsK8sLabelValueLimit` added as a RED-first regression via `k8s.io/apimachinery/pkg/util/validation.IsValidLabelValue`)
- **Verification:** `go test ./internal/controller/... -run 'TestDispatchTournamentPanel|TestTournamentZeroClearRouting|TestTournamentPanelSeatJobName'` green; live kind re-run: the config-declared leg's N*K=6 panel Jobs all dispatched and reached terminal
- **Committed in:** `50a8e60c`

**2. [Rule 1 - Bug] Two plan-rung tournament rounds in one namespace collide on the stub subagent's fixed "stub-task-1" child name**
- **Found during:** Task 2, second live kind run
- **Issue:** `cmd/stub-subagent`'s `dispatchPlannerSuccess` names a plan-rung round's real winner-carried child literally `stub-task-1` (not scoped by round or Plan name). The config-declared leg's round materialized it FIRST (owned by `tourn-cfg-plan`); the planner-emitted leg's own merge member then tried to materialize the SAME name, found it `AlreadyExists`, and the materializing reporter treated it as already-carried WITHOUT creating a child under `tourn-pe-plan` — a genuine fixture-design defect (both legs deliberately target the SAME rung, unlike `generate-filter-ceiling-fixture`'s four DIFFERENT-rung legs, which never collide this way), not a production defect.
- **Fix:** Isolated the planner-emitted leg into its own Namespace (`tournament-fixture-test-pe`, `namespace-pe.yaml`); its `git.repoURL`/`targetRepo` still point at the original namespace's already-provisioned `git-http-server` Service (cross-namespace in-cluster DNS resolves fine — no second git remote needed).
- **Files modified:** `test/integration/kind/testdata/tournament-fixture/namespace-pe.yaml` (new), `test/integration/kind/testdata/tournament-fixture/planner-emitted.yaml`, `test/integration/kind/tournament_test.go` (helper functions threaded a `ns` parameter)
- **Verification:** Live kind re-run: both legs' winner children materialized under their own correct targets, both rounds converged Succeeded
- **Committed in:** `1872a25a`

**3. [Rule 1 - Bug, test-only] Racy `LabelTidepoolWinner`/child-materialization assertions**
- **Found during:** Task 2, second/third live kind runs
- **Issue:** The merge member's own `Status.Phase=Succeeded` (set by its own Job-completion reconcile) and its `LabelTidepoolWinner` re-stamp + winner-carry (set by a SEPARATE reconcile of the round's own reduce Task, watching the merge member) are not synchronous — a single `Get` immediately after the phase check raced the label stamp and the winner-child materialization.
- **Fix:** Wrapped the label check in its own `Eventually`; moved the winner-child-materialization assertion to AFTER the round's own Succeeded wait (mirroring `generate_filter_ceiling_test.go`'s identical ordering, where materialization is only GUARANTEED complete once the round itself reaches Succeeded).
- **Files modified:** `test/integration/kind/tournament_test.go`
- **Verification:** Live kind re-run: both races gone, both legs pass reliably
- **Committed in:** `8b4753c5` (folded into the spec's own commit — test-only, discovered while iterating the same file before its first green run)

**4. [Rule 1 - Bug] `goconst`: the pre-existing "executor" string literal (3+ occurrences)**
- **Found during:** Task 3, first `make lint` run (the first time this gate has run in-phase)
- **Issue:** `role = "executor"` (`span_emission.go:208`) and `Role: "executor"` (`task_controller.go:2684`) are hand-typed literals also repeated across several test files — the SAME class of finding Phase 57 plan 57-12 already fixed for `"planner"` (`rolePlanner`, whose own doc comment names this as a recurring pattern).
- **Fix:** `roleExecutor = string(podjob.JobKindExecutor)` mirroring `rolePlanner` exactly; both real code call sites updated. Pure constant substitution, identical runtime string value.
- **Files modified:** `internal/controller/dispatch_helpers.go`, `internal/controller/span_emission.go`, `internal/controller/task_controller.go`
- **Verification:** `go build ./internal/controller/...` clean; `TestSynthesizePlannerSpanTaskRoleExecutor` and `TestBuildEnvelopeIn_RungSibling` still pass; `golangci-lint run ./internal/controller/...` no longer flags `goconst`
- **Committed in:** `ffe1f317`

---

**Total deviations:** 4 auto-fixed (3 Rule 1 - bug, including one genuine production defect and one genuine fixture-design defect surfaced by the live kind lap; the fourth a zero-risk lint-driven constant consolidation)
**Impact on plan:** All four were necessary for the plan's own must-have truths to hold at runtime (#1, #2) or for correct/reliable test assertions (#3), or to make measurable progress on Task 3's own required gate (#4). No scope creep — each fix is narrowly targeted at the surfaced defect.

## Known Gaps (documented, not fixed — out of this plan's declared scope)

- **`make lint` does NOT exit 0.** One finding remains: `gocyclo` on `internal/controller/task_controller.go`'s `gateChecks` (cyclomatic complexity 32, threshold 30). Git-archaeologied to plan 61-04's own T-61-11 addition (already present at this worktree's base commit, before plan 61-07 touched anything) — safety-critical dispatch-gating logic, out of this plan's declared file scope, and a same-plan rushed extraction carries real regression risk for a lint-threshold benefit only. Full write-up and recommended follow-up in `.planning/phases/61-tournament-selection-cost-gated-opt-in/deferred-items.md`. Every OTHER gate this plan is responsible for (`make test-int` full green, `verify-dashboard-freshness`, the kind image-pin test) is clean.

## Known Stubs

None — every fixture scenario exercises the real dispatch path (stub images, never a stubbed controller behavior); the tournament round's mechanics, rails, and D-12 park are all proven against real controller code.

## Issues Encountered

- The kind cluster gets torn down by `AfterSuite` after every `go test ./test/integration/kind/...` invocation (pass or fail) — each of the 4 debugging iterations required a fresh `make test-int-kind-prep` (image rebuild + cluster recreate + reload) before the next scoped `-ginkgo.focus` run, adding real wall-clock time. Followed the constrained-VM one-heavy-run-at-a-time recipe throughout (no concurrent kind/acceptance runs); `kind get clusters` returned none before every prep.
- `dispatchOneTournamentPanelSeat`'s `credproxy.Sign` call and the manager's signing-key secret needed no extra per-namespace setup (unlike `ensureSigningKeySecret`/`pvcPrewarmPod` in the verify-panel/tidepool ceiling fixtures) — confirmed by reading `generate_filter_ceiling_test.go`'s own BeforeEach, which also skips both for its own filter-verifier dispatch (same `credproxy.Sign` call shape).
- A stray `test/integration/kind/project.yaml` file (generated by `import_resume_test.go`'s Tier c round-trip leg via `tide import-envelopes`'s own `os.Remove("project.yaml")`-deferred cleanup, which apparently doesn't always fire) appeared after the full `make test-int` run — confirmed pre-existing/unrelated (the defer + comment predate Phase 61 entirely, commit `03f8d8b6`, Phase 40) and untouched by this plan's diff. Deleted the single stray file (not a blanket `git clean`) before committing; did not touch `import_resume_test.go`.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- Plan 61-08 (the billable proof) can now build on a cheap-tier-proven mechanics path: the panel dispatch, bracket rank, real graft-merge dispatch, winner-carry, and salvage/prune are ALL confirmed working end-to-end on a live cluster — 61-08 inherits `tournamentPanelSeatJobName`'s fix directly (the SAME code path a real billable panel dispatch would hit).
- `deferred-items.md`'s `gocyclo`-on-`gateChecks` finding should be folded into either a dedicated gap-closure plan or `/gsd:secure-phase 61`'s own housekeeping pass — not blocking 61-08 (the finding is advisory, not a correctness gap, and every functional gate is green).
- No other blockers.

---
*Phase: 61-tournament-selection-cost-gated-opt-in*
*Completed: 2026-08-04*

## Self-Check: PASSED

All 15 declared key-files (7 fixture files, tournament_test.go, tournament.go,
tournament_test.go, dispatch_helpers.go, span_emission.go, task_controller.go,
deferred-items.md, this SUMMARY.md) confirmed present on disk; all 7 commit
hashes (`5a4dcaa3`, `50a8e60c`, `1872a25a`, `8b4753c5`, `ffe1f317`, `0d678aca`,
`a5446b4d`) confirmed present in `git log --oneline --all`.
