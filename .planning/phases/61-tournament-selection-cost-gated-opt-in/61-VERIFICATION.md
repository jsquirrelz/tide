---
phase: 61-tournament-selection-cost-gated-opt-in
verified: 2026-08-05T04:58:17Z
status: gaps_found
score: 3/5 must-haves verified
overrides_applied: 0
gaps:
  - truth: "A live single-node kind run proves the full shipped tournament path end-to-end (bracket record + graft provenance staged, merged artifact materialized via winner-carry AND re-verified by the standing verify tier) — 'proven live before it ships'"
    status: partial
    reason: "Assertions 1-4 proven live in 61-10 ($3.77 within caps, bracket record + graft provenance staged, winner-carry children materialized+Succeeded). Assertion 5's SECOND half ('re-verified by the standing tier') was NEVER observed live — blocked by two root-caused defects in shared reconciler code. Operator approved 61-10 evidence WITH explicit gap-closure routing for both; the tail is carried forward, not closed."
    artifacts:
      - path: "internal/controller/git_writer.go:114"
        issue: "Defect A: the Phase-56/57-19 winner/rung branch-exclusion in succeededTaskBranches lives INSIDE `if role := t.Labels[owner.LabelTidepoolRole]; role != \"\"`. The tournament merge/graft Task carries NO tideproject.k8s/tidepool-role label (only project, tidepool-winner:\"true\", wave-index — created by createTournamentMergeMember, tournament_merge.go:260-297, which stamps no tidepool labels), so the whole exclusion is skipped and the merge Task's phantom branch `tide/wt-<mergeTaskUID>` (never created — the merge dispatch's only real output is child CRDs, not a worktree commit) is unconditionally appended (git_writer.go:138). Every subsequent wave-integration Job then fails `not something we can merge` (confirmed live in the 61-10 push-wave pod log, both legs). Shared, project-wide reconciler code — wide blast radius."
      - path: "internal/controller/plan_controller.go:1300"
        issue: "Defect B: dispatchPlanVerifier is called from exactly one path (checkPlanVerifyingState, reachable only when Plan.Status.Phase==LevelPhaseVerifying). That phase is set only at plan_controller.go:1184 (gated on Phase=='') and :2549 (gated on Phase==Running). A plan-seam tournament round is driven entirely by the tidepool/reduce Task status machinery (ensureRungWinnerCarried, wave integration) and NEVER sets Plan.Status.Phase (empty throughout the 61-10 lap, confirmed). So the standing plan-check verify tier has no reachable trigger for a plan-seam tournament round's winner-carried output. Structural, independent of Defect A."
    missing:
      - "Defect A fix: stamp the tournament merge/graft Task with an appropriate LabelTidepoolRole at creation (tournament_merge.go createTournamentMergeMember), OR widen succeededTaskBranches' exclusion to key off tidepool-winner==true + Spec.Rung!='' directly (outside the role!='' guard). Closed = a live re-lap shows wave-integration succeeds for both legs' plan-seam tournament winners (no phantom-branch merge failure)."
      - "Defect B fix: give the tournament plan-seam flow a reachable trigger into dispatchPlanVerifier (drive Plan.Status.Phase, or invoke the standing verify tier from the winner-carry path), OR record an explicit operator decision that plan-seam tournament merges are exempt from the standing verify tier. Closed = a live re-lap observes the winner-carried artifact re-verified by the standing plan-check tier (D-06), or the exemption is documented."
      - "One final live billable re-lap (61-10 Task 1, third pass) to independently observe assertion 5's second half once A/B are in the binary."
  - truth: "Cost-gate integrity: the reserved N*(1+K)+1 budget is settled/released after the round, and real panel billable spend is accounted against the project budget (the 'cost-gated' half of the phase goal)"
    status: failed
    reason: "CR-01 (code review, confirmed by grep). The tournament reduce reserves N*K seat slots + 1 merge slot up front (verified) but NOTHING in the tournament path ever settles or releases them: tournament.go and tournament_merge.go contain ZERO budget.RollUpUsage / Release / Settle calls. The seat keys filterVerifierReservationKey(uid)+\"-seat\"+i (tidepool_rails.go:427) are released by NO code path — releaseFilterVerifierReservations (tidepool_rails.go:496) releases only the bare <uid>-filter key AND is called only for reduceStrategyFilter (tidepool.go:942, task_controller.go:4280/4323)."
    artifacts:
      - path: "internal/controller/tournament.go:86-113"
        issue: "dispatchTournamentReduce forwards the summed panel usage only on the zero-clear branch; on the winner path the panel Usage is discarded — no budget.RollUpUsage, no seat release, no setPricingFallbackIfNeeded/emitTaskMetrics/setBudgetBlockedIfNeeded. Contrast handleTidepoolFilterCompletion which does all of these."
      - path: "internal/controller/tidepool_rails.go:427"
        issue: "Reserves per-candidate per-seat keys that are never released. TotalReserved() is permanently inflated by N*K*estimate per round for the manager's lifetime → later group admissions denied / phantom BudgetBlocked. Real panel token spend never reaches Project.Status.Budget.CostSpentCents → the operator's absolute cap under-enforces actual spend (directly undercuts the goal's 'cost-gated' property)."
    missing:
      - "Mirror handleTidepoolFilterCompletion's settlement block in dispatchTournamentReduce after collectTournamentDecisions, gated by a TidepoolWinnerSettledUID-style attempt-keyed once-only marker: budget.RollUpUsage(summed panel usage); release every filterVerifierReservationKey(uid)+\"-seat\"+i slot (seats 0..K-1); setPricingFallbackIfNeeded; emitTaskMetrics; setBudgetBlockedIfNeeded."
      - "Extend failTidepoolGroup's slot-release (and CR-02's tournament hard-fail branch) to release the tournament seat keys."
      - "Closed = a live re-lap shows Project.Status.Budget.CostSpentCents reflects the real panel spend, AND TotalReserved returns to baseline after the round finalizes."
  - truth: "Failure-path integrity: a hard-failed tournament round escalates the seam (not a permanent silent park)"
    status: failed
    reason: "CR-02 (code review, confirmed). tidepool.go:173 groupFailed branch gates seam-escalation on `task.Spec.Tidepool.Reduce.Strategy == reduceStrategyFilter && task.Spec.Tidepool.Rung != \"\"` — a tournament round whose candidates all fail before any verdict falls through to the bare failTidepoolGroup, which patches only the reduce CR and leaves the seam permanently parked (the exact Phase-59 'Root cause #2' defect exhaustFilterHardFail was built to fix). triggerTournamentRound's idempotency marker returns triggered=true on every subsequent reconcile, so the seam's ordinary single-planner dispatch stays suppressed forever with no condition/escalation."
    artifacts:
      - path: "internal/controller/tidepool.go:173"
        issue: "Strategy gate is filter-only; tournament falls through to failTidepoolGroup (permanent park). failTidepoolGroup's WR-06 verifier-slot release is also filter-only, so this path leaks the round's N*K seat reservations too (compounds CR-01)."
    missing:
      - "Generalize the gate to `(strategy == reduceStrategyFilter || strategy == reduceStrategyTournament) && task.Spec.Tidepool.Rung != \"\"` (exhaustFilterHardFail is already rung/strategy-generic internally). Extend failTidepoolGroup's slot-release to tournament seat keys. Closed = an envtest (or live) proof that a 0/N tournament round escalates the seam instead of parking silently."
  - truth: "Tournament panel dispatch is durably idempotent — a seat-Job TTL-GC during the merge/salvage pipeline does not re-dispatch (re-bill) the whole N*K panel"
    status: failed
    reason: "CR-03 (code review, confirmed structurally). Every non-terminal reduce reconcile re-runs dispatchTournamentPanel; all seat Jobs carry TTLSecondsAfterFinished:600 (jobspec.go:80,825); the merge/salvage stage routinely exceeds 600s (merge-member create + prompt-writer Job + real planner Job up to 660s + salvage push + prune push + any merge retry lap). A TTL-GC'd seat Job returns NotFound → the seat is re-added to pending → whole-shape admission re-Creates all N*K seats with fresh billable dispatches, every TTL window until finalize, and indefinitely if the merge member wedges (CR-04). Re-ranked verdicts can also flip the winner mid-merge (provenance drift). Per CR-01 the spend is budget-invisible, so nothing bounds it."
    artifacts:
      - path: "internal/controller/tournament.go:386-401"
        issue: "dispatchTournamentPanel NotFound branch re-admits/re-Creates seats with no durable per-attempt landed marker. task_types.go's TaskTraceReporterSpawnedUID doc comment documents this exact 'name-only spawn gate re-opens after TTL-GC' defect class and its durable-UID-marker cure; the tournament panel shipped without one. (Did NOT manifest in 61-10 because the round converged before TTL expiry — latent, not yet live-observed.)"
    missing:
      - "Persist a durable per-attempt marker (e.g. TournamentPanelLandedUID = '<reduceUID>-<attempt>') + the folded per-candidate decisions once every seat is observed terminal; when the marker matches, skip dispatchTournamentPanel/collectTournamentDecisions and proceed straight to the merge seam with the persisted decisions."
  - truth: "The tournament merge-member discriminator (isTournamentMergeMemberTask) uniquely identifies the merge member, not every candidate sibling"
    status: failed
    reason: "CR-04 (code review, confirmed). isTournamentMergeMemberTask (tournament_merge.go:93-97) = `Rung != \"\" && Tidepool == nil && HasPrefix(PromptPath, tournamentPromptPathPrefix)`. ExpandTidepool builds each candidate sibling as base.DeepCopy() with Spec.Tidepool=nil, Spec.Rung=<group rung>, and the seed's tournament/-prefixed PromptPath inherited unchanged (materialize.go:492-503, confirmed) — so all N siblings satisfy all three legs. tournamentMergePromptGate then fires for every candidate, spawning N redundant prompt-writer reporter Jobs per round (content byte-identical, so no corruption, but wasted Jobs + one park lap each)."
    artifacts:
      - path: "internal/controller/tournament_merge.go:93-97"
        issue: "Discriminator misses the sibling case. Its own doc comment only claims to distinguish the merge member from the SEED and from plain Tasks — not from candidate siblings."
      - path: "internal/controller/tidepool.go:813-815"
        issue: "The failure branch is a silent deadlock: on promptWriteFailed, ensureRoundPromptWritten returns ctrl.Result{} and tournamentMergePromptGate returns shouldHalt with an EMPTY result — no RequeueAfter, no condition patch, no Event. The candidate never dispatches and never requeues; the reduce then waits forever on 'all siblings terminal'. A single transient reporter failure on any of the N redundant Jobs wedges the whole round with zero operator surface."
    missing:
      - "Tighten the discriminator to the merge member's unique PromptPath shape (HasSuffix '/merge/prompt.md') OR exclude Labels[owner.LabelTidepoolRole]=='sibling'. Independently, give the merge gate's promptWriteFailed branch a bounded RequeueAfter + a visible condition/Event so the merge member itself can never go dark."
  - truth: "A zero-clear tournament round never silently degrades into a shape the operator did not opt into (WR-01)"
    status: partial
    reason: "WR-01 (code review, confirmed). dispatchTournamentReduce routes zero floor-clearers through routeFilterZeroClear (tidepool.go:1145-1150); on a plan-rung seam (default maxIterations:1) that triggers triggerFilterRegeneration, which hard-codes the regen seed as Reduce{Strategy: reduceStrategyFilter} with a generate-filter/ PromptPath — created directly, bypassing the generateFilter config gate entirely (fires even when subagent.generateFilter.levels.plan.enabled=false). A tournament round's bounded retry therefore re-runs as a FILTER round: no K-panel, no merge stage, a shape the operator did not enable. Undercuts SC3's 'only activates via explicit opt-in'. Acknowledged in a test comment (tournament_test.go:259-262) as out-of-scope but never routed."
    artifacts:
      - path: "internal/controller/tidepool.go:1205-1229"
        issue: "triggerFilterRegeneration hard-codes reduceStrategyFilter + generate-filter/ PromptPath regardless of the exhausted round's originating strategy."
    missing:
      - "Thread the originating strategy into the regen trigger (parameterize triggerFilterRegeneration on strategy + PromptPath prefix, copying Reduce.Strategy from the exhausted reduce), OR route a plan-rung tournament zero-clear straight to exhaustFilterZeroClear (consume no regen lap) and document that tournament has no regeneration."
  - truth: "The degenerate tournament panel path resolves a real vendor/model and honors the per-seat vendor gate (WR-02)"
    status: partial
    reason: "WR-02 (code review, confirmed). When TournamentDefaults[level].Panel is nil or K<=1, resolveTournamentPanelSeats (tournament.go:146-171) returns one zero-value seat; no caller gates on len(seats)<=1; distinctSeatVendors (dispatch_helpers.go:853-864) skips empty-string vendors so the vendor gate never runs, and buildTournamentVerifierEnvelopeIn stamps Provider{Vendor:'',Model:''}. Reachable via a helm upgrade removing the level's tournament block mid-round, or a hand-applied tournament Task at an unconfigured level."
    artifacts:
      - path: "internal/controller/tournament.go:146-171"
        issue: "Degenerate branch returns an unresolved zero-value seat; unlike the filter path's buildFilterVerifierEnvelopeIn which resolves through resolveVerifierVendor/resolveVerifierModel."
    missing:
      - "In the panel==nil||K<=1 branch, resolve the single seat via resolveVerifierVendor/resolveVerifierModel fallback exactly like the K>1 branch."
  - truth: "The tournament merge member is exempt from the conservative-profile FailureHalt while its bounded seam-level retry has iterations remaining (WR-03)"
    status: failed
    reason: "WR-03 (code review, confirmed — a second consequence of Defect A). setFailureHaltIfNeeded's tolerance guard (failure_halt.go:100) only absorbs a Failed task labeled LabelTidepoolRole=='sibling'. The merge member carries no tidepool labels, so on a FailureProfile:conservative project its ordinary Failed terminal (a crashed merge planner Job) stamps project-wide ConditionFailureHalt, which checkDispatchHolds then reads to block the RE-CREATED merge member's own dispatch. retryOrExhaustTournamentMerge burns its iteration budget parking against the halt it caused — defeating T-61-04's 'retry ONLY the merge stage' design on conservative projects."
    artifacts:
      - path: "internal/controller/tournament_merge.go:260-297"
        issue: "createTournamentMergeMember stamps no tidepool-role label → not exempted by the conservative-profile halt tolerance guard."
    missing:
      - "When fixing Defect A's label gap, ensure the chosen labeling (or an explicit merge-member exemption in setFailureHaltIfNeeded) also exempts the merge member from the conservative-profile halt while its seam-level bounded retry has iterations remaining."
  - truth: "The merge prompt names the runner-ups' real product channel so the graft stage can graft actual material (WR-04)"
    status: partial
    reason: "WR-04 (code review, confirmed). system_merge.tmpl:15-22 + renderTournamentMergePrompt (tournament_merge.go:335-364) identify the winner's base and every runner-up's graft material ONLY by tide/wt-<uid> branch name. Tournament rounds exist only at planner rungs, where the worktree branch is deliberately empty (ensureRungWinnerCarried doc, tidepool.go:578-583) — the real product is EnvelopeOut.ChildCRDs at /workspace/envelopes/<uid>/children/*.json on the mounted PVC. The prompt never mentions that path, so the merge LLM's only usable graft inputs are each runner-up's one-line Summary + score → the D-05 'graft the best material from every runner-up' contract degrades to summary-guided regeneration."
    artifacts:
      - path: "internal/subagent/common/templates/system_merge.tmpl:15-22"
        issue: "Graft references are dead (empty planner-rung branches); the collectCandidateChildCRDs 'read the real product from its channel' precedent was applied to the salvage record but not to the merge prompt."
    missing:
      - "Extend mergeRunnerUpRenderData (and the winner's reference) with the workspace-relative children path (envelopes/<uid>/children/) — or inline each runner-up's bounded child JSON via boundSalvageChildCRDs — and update system_merge.tmpl to direct the model at those paths."
deferred: []
---

# Phase 61: Tournament Selection (Cost-Gated Opt-In) Verification Report

**Phase Goal:** Bracket-style tournament selection is available as an explicit, cost-gated opt-in, never a default posture — the highest-multiplier fan-out shape, proven live before it ships.
**Verified:** 2026-08-05T04:58:17Z
**Status:** gaps_found
**Re-verification:** No — initial verification

## Goal Achievement

The tournament machinery is fully BUILT and structurally sound: all 10 plans' primary artifacts exist, are substantive, compile (`go build ./...` clean), and pass their unit suites (`internal/controller -run Tournament` ok; `pkg/dispatch -run Tournament|IsRepoWriteCapable` ok; `internal/credproxy` + `internal/dispatch/podjob` probe tests ok). Three of the four ROADMAP success criteria are independently verified — bracket-is-O(n), off-by-default opt-in, and reserve-N·(1+K)+1-up-front are all real in the code and were re-confirmed on the 61-10 live billable run.

The phase goal is **NOT achieved** on two counts, both grounded in code and live evidence (not SUMMARY narrative):

1. **"Proven live before it ships" is incomplete.** The full shipped end-to-end path (winner-carry → standing-tier re-verify, D-15 assertion 5 second half) has NEVER run clean. The 61-10 re-lap root-caused two defects in shared reconciler code — Defect A (`git_writer.go` phantom-branch inclusion) and Defect B (`dispatchPlanVerifier` structurally unreachable). The operator approved the 61-10 evidence **with explicit gap-closure routing for A/B**; the tail is carried forward, unresolved.

2. **The "cost-gated" property is compromised.** The tournament reduce reserves the N·(1+K)+1 budget up front but never settles or releases it (CR-01, grep-confirmed): the N·K seat reservations leak for the manager's lifetime and real panel billable spend never reaches `Project.Status.Budget.CostSpentCents`, so the operator's absolute cap under-enforces actual spend.

An additional cluster of settlement/merge-spine defects (CR-02 permanent-park on hard fail; CR-03 TTL-driven re-billing; CR-04 discriminator matches every sibling + silent wedge) and four warnings (WR-01..04) are real and confirmed against the code.

### Observable Truths

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| 1 | SC1: A tournament dispatch computes and reserves its full N·(1+K)+1 budget up front before any bracket Job dispatches | ✓ VERIFIED | `reduceIsTournament` (tidepool_rails.go:390) computes N·K seat estimates + 1 merge slot on the reduce UID; whole-shape reservation placed synchronously before any Job-create; 61-10 live assertion 1 re-confirmed atomic same-second sibling admission, zero spurious BudgetBlocked under cap. (Settlement of that reservation is a SEPARATE failed truth — see #5.) |
| 2 | SC2: Tournament judging runs as a bracket (O(n)), never round-robin | ✓ VERIFIED | `dispatchTournamentPanel` dispatches one verifier Job per candidate per seat; 61-10 live assertion 2 — 10 real panel Jobs for 5 candidates × K=2, zero head-to-head/comparative Jobs |
| 3 | SC3: Tournament is off by default and only activates via explicit opt-in config | ✓ VERIFIED | charts/tide/values.yaml `subagent.tournament.levels.{plan,phase,milestone,project}.enabled: false`; CEL `Minimum=2` on TournamentRequest.N; config gate + planner-emitted leg both require explicit opt-in; D-12 mutual-exclusion parks loudly (ReasonTournamentGenerateFilterBothEnabled). (WR-01 caveat: a zero-clear regen lap silently degrades to filter — see gap.) |
| 4 | SC4: A live single-node kind run proves the full shipped tournament path stays within reserved budget + concurrency ceiling AND completes end-to-end (bracket record, graft, winner-carry, standing-tier re-verify) — "proven live before it ships" | ✗ FAILED | 61-10: assertions 1-4 OBSERVED live ($3.77 within both 2500¢ caps; bracket record + graft provenance staged; winner-carry children Succeeded). Assertion 5 SECOND half ("re-verified by the standing tier") NOT observed — Defect A (git_writer.go:114 phantom-branch inclusion, live-confirmed `not something we can merge` on both legs) + Defect B (dispatchPlanVerifier structurally unreachable for a plan-seam tournament, plan_controller.go:1300). Operator approved WITH gap-closure routing. |
| 5 | Cost-gate integrity: the reserved budget is settled/released after the round and real panel billable spend is accounted against the project budget | ✗ FAILED | CR-01: `tournament.go`/`tournament_merge.go` contain ZERO budget.RollUpUsage/Release/Settle calls (grep-confirmed). Seat keys `...-seat<i>` (tidepool_rails.go:427) released by no path — releaseFilterVerifierReservations (tidepool_rails.go:496) releases only the bare key and is filter-only. Reservation leaks forever; real spend budget-invisible → absolute cap under-enforces. |

**Score:** 3/5 truths verified

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `api/v1alpha3/task_types.go` | ReduceSpec.Strategy enum += tournament + TournamentRequest{N,Prompt} | ✓ VERIFIED | Enum `quorum;judge;filter;tournament` (line 288); TournamentRequest with CEL Minimum=2, no upper ceiling, no K field (D-02) |
| `api/v1alpha3/{plan,phase,milestone}_types.go` | `Tournament *TournamentRequest` on Plan/Phase/Milestone only | ✓ VERIFIED | plan_types.go:79 + phase/milestone; project_types.go has none (correct) |
| `charts/tide/values.yaml` | tournament.levels.* OFF by default | ✓ VERIFIED | enabled:false at all four levels |
| `pkg/dispatch/tournament_defaults.go` | ParseTournamentLevelDefaults fail-closed | ✓ VERIFIED | 115 lines; exports present; reuses VerifyPanel/validateVerifyPanel |
| `internal/controller/tournament.go` | dispatchTournamentReduce, rank, collect, dispatchTournamentPanel | ✓ VERIFIED (substantive) — ⚠ CR-01/CR-03 gaps within | 626 lines; all functions present; unit tests green — but no settlement (CR-01), no durable landed marker (CR-03) |
| `internal/controller/tournament_merge.go` | ensureTournamentMerge, winner-carry, bounded retry | ✓ VERIFIED (substantive) — ⚠ CR-04/WR-03/WR-04 within | 440 lines; ensureRungWinnerCarried wired — but discriminator over-matches (CR-04), no role label (WR-03), dead graft refs (WR-04) |
| `internal/controller/tidepool_rails.go` | reduceIsTournament N·(1+K)+1 estimates | ✓ VERIFIED | Correct arithmetic; per-slot lifecycle guards |
| `internal/controller/generate_filter_salvage.go` | SalvageRecord tournament fields + MergeProvenance | ✓ VERIFIED | MergeProvenance/SalvageCandidate/tie-break present |
| `internal/controller/hosting_chain.go` | triggerTournamentRound at all four seams + D-12 park | ✓ VERIFIED | triggerTournamentRound wired from all four *_controller.go; D-12 reason emitted |
| `internal/subagent/common/templates/{phase,milestone,project}_planner.tmpl` | {{if .TournamentN}} directive | ✓ VERIFIED | TournamentN present in all three; ratchets co-bumped |
| `internal/dispatch/podjob/jobspec.go` | credproxy ExecAction ReadinessProbe + StartupProbe, no TIDE_PROXY_LISTEN | ✓ VERIFIED | ExecAction `/usr/local/bin/credproxy -check-ready` on both probes (552-575); TIDE_PROXY_LISTEN only in test as a negative assertion |
| `internal/credproxy/readycheck.go` | CheckReady(addr,timeout) fail-closed | ✓ VERIFIED | func CheckReady present |
| `cmd/credproxy/main.go` | -check-ready mode; loopback default preserved | ✓ VERIFIED | -check-ready flag (line 70,90); listen-addr default 127.0.0.1:8443 unchanged |
| `test/integration/kind/tournament_test.go` + fixture | cheap-tier kind mechanics spec | ✓ VERIFIED | Present; 61-07 ci.yaml-only gates recorded pass |
| `.../61-10-billable-proof/RESULT.md` | completing live-billable evidence + operator sign-off | ⚠ PARTIAL | Records assertions 1-4 live + operator sign-off, but assertion 5 second half explicitly NOT observed (carried forward) |

### Key Link Verification

| From | To | Via | Status | Details |
|------|-----|-----|--------|---------|
| tidepool.go dispatchTidepoolReduce | tournament.go dispatchTournamentReduce | switch case reduceStrategyTournament | ✓ WIRED | tidepool.go:258 |
| cmd/manager/main.go | ParseTournamentLevelDefaults | --tournament-levels-json, os.Exit(1) on error | ✓ WIRED | fail-closed parse |
| {plan,phase,milestone,project}_controller.go | triggerTournamentRound | per-seam trigger | ✓ WIRED | all four call sites |
| tournament_merge.go | ensureRungWinnerCarried | winner-carry against re-stamped merge member | ✓ WIRED | present + live-materialized in 61-10 |
| jobspec.go credproxy probes | credproxy -check-ready | ExecAction in container netns | ✓ WIRED | live-confirmed race closed in 61-10 (5/5 candidates, zero Unhealthy-before-completion) |
| tournament reduce | ReservationStore (settle/release) | RollUpUsage + seat release after round | ✗ NOT_WIRED | CR-01 — no settlement path exists in the tournament code |
| tournament merge Task | succeededTaskBranches winner/rung exclusion | tidepool-role label | ✗ NOT_WIRED | Defect A — merge Task carries no tidepool-role label; exclusion skipped |
| plan-seam tournament winner-carry | dispatchPlanVerifier (standing tier) | Plan.Status.Phase→Verifying | ✗ NOT_WIRED | Defect B — Phase never driven; verify tier unreachable |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| dispatchTournamentPanel | per-seat verdicts | ReadVerifierPanelOut ← real pod container statuses | Yes (61-10: 10 real REPAIRABLE/APPROVED verdicts) | ✓ FLOWING |
| salvage record MergeProvenance | bracket scores + graft provenance | collectTournamentDecisions + buildTournamentMergeProvenance | Yes (61-10 assertion 4: staged prompt shows winner branch + runner-up scores + panel verdicts) | ✓ FLOWING |
| winner-carry children | child Tasks under seam | ensureRungWinnerCarried ← EnvelopeOut.ChildCRDs | Yes (61-10: task-01/02 materialized + Succeeded both legs) | ✓ FLOWING |
| Project.Status.Budget.CostSpentCents | settled panel spend | (none — no RollUpUsage on tournament path) | No | ✗ DISCONNECTED (CR-01) |
| wave-integration run branch | merged winner artifact | succeededTaskBranches → IntegrateTaskBranches | No (phantom branch, merge fails) | ✗ DISCONNECTED (Defect A) |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Code compiles | `go build ./...` | exit 0 | ✓ PASS |
| Tournament controller unit suite | `go test ./internal/controller -run Tournament` | ok 1.735s | ✓ PASS |
| Tournament defaults + write-capability parity | `go test ./pkg/dispatch -run 'Tournament\|IsRepoWriteCapable'` | ok 0.370s | ✓ PASS |
| Credproxy readycheck + jobspec probe wiring | `go test ./internal/credproxy/... ./internal/dispatch/podjob/... -run 'Ready\|Probe\|CheckReady'` | ok | ✓ PASS |
| Seat reservation keys released anywhere | `grep -rn '"-seat"' internal/ \| grep -v _test` | only WRITE at tidepool_rails.go:427; no release site | ✗ FAIL (confirms CR-01) |

### Probe Execution

No `scripts/*/tests/probe-*.sh` probes are declared for this phase; the phase's runnable proof is the 61-10 live billable kind run (operator-gated, evidence recorded in 61-10-billable-proof/RESULT.md, not a re-runnable script). Unit + build spot-checks above stand in for automated verification of the code artifacts. Probe status: N/A (no conventional probes; live proof is operator-gated).

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
|-------------|-------------|-------------|--------|----------|
| FAN-05 | 61-01..61-10 (all declare it) | Tournament selection as explicit cost-gated opt-in — bracket (O(n)) not round-robin, budget precomputed from N·(1+K)+1 and reserved up front, never a default posture | ⚠ PARTIALLY SATISFIED / BLOCKED | Bracket-O(n) ✓, reserve-up-front ✓, off-by-default ✓ (all live-proven). BLOCKED on: cost-gate integrity (CR-01 — reservation never settled, real spend budget-invisible) and proven-live-end-to-end (Defects A/B — standing-tier re-verify never ran). REQUIREMENTS.md still lists FAN-05 as Pending (line 109) — consistent with not-yet-fully-satisfied. |

No ORPHANED requirements: FAN-05 is the sole phase requirement and every plan declares it.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| internal/controller/tournament.go | 86-113 | Missing settlement (no RollUpUsage/Release on winner path) | 🛑 Blocker | CR-01 — reservation leak + budget-invisible spend |
| internal/controller/tidepool.go | 173 | Strategy gate filter-only on groupFailed | 🛑 Blocker | CR-02 — tournament hard-fail permanently parks seam |
| internal/controller/tournament.go | 386-401 | No durable panel-landed marker | 🛑 Blocker | CR-03 — TTL-GC re-dispatches/re-bills N·K panel |
| internal/controller/tournament_merge.go | 93-97 | Over-broad discriminator (matches siblings) | 🛑 Blocker | CR-04 — N redundant Jobs + silent wedge |
| internal/controller/tidepool.go | 813-815 | Empty result on promptWriteFailed (no requeue/condition/event) | 🛑 Blocker | CR-04 — silent deadlock |
| internal/controller/git_writer.go | 114 | Exclusion guarded on tidepool-role!='' | 🛑 Blocker | Defect A — phantom-branch wave-integration failure |
| internal/controller/plan_controller.go | 1300 | Verify chokepoint requires Phase transition the flow never drives | 🛑 Blocker | Defect B — standing verify tier unreachable |
| internal/controller/tidepool.go | 1205-1229 | Regen hard-codes filter strategy | ⚠ Warning | WR-01 — silent shape degrade |
| internal/controller/tournament.go | 146-171 | Degenerate seat unresolved vendor/model | ⚠ Warning | WR-02 — empty-vendor dispatch skips gate |
| internal/controller/tournament_merge.go | 260-297 | Merge member no tidepool-role label | ⚠ Warning | WR-03 — conservative-profile self-halt |
| internal/subagent/common/templates/system_merge.tmpl | 15-22 | Graft refs = empty planner-rung branches | ⚠ Warning | WR-04 — graft degrades to summary-guided regen |
| internal/controller/tournament.go | 247-259 | Non-stable sort.Slice, tie-able final key | ℹ Info | IN-01 — nondeterministic rank on tie |
| internal/controller/tournament_merge.go | 423-428 | Merge exhaustion reuses below-minSuccess vocabulary | ℹ Info | IN-02 — self-contradictory operator message |
| internal/controller/tournament.go | 94-96 | Wrong Pending park message on vendor-gate branch | ℹ Info | IN-03 — misleading Reconciling message |
| internal/dispatch/podjob/jobspec_test.go | 377-446 | Sidecar selected positionally (initContainers[1]) | ℹ Info | IN-04 — brittle test |

No unreferenced TBD/FIXME/XXX debt markers were found in the phase's modified product files (the settlement gap is an absence of code, not a debt comment).

### Human Verification Required

The status is `gaps_found` (most restrictive), so the remaining live observation is folded into gap closure rather than a standalone human-UAT list. For completeness, the item that ultimately requires a live billable operator-gated run:

**1. Assertion 5 second-half live re-lap (final pass)**
- **Test:** After Defects A + B (and ideally CR-01/CR-02) are fixed in the binary, re-lap 61-10 Task 1 on a fresh single-node kind cluster with real Anthropic dispatch, both legs.
- **Expected:** Wave-integration succeeds for both plan-seam tournament winners (no phantom-branch failure), AND the winner-carried artifact is re-verified by the standing plan-check tier (D-06); settled spend appears in Project.Status.Budget.CostSpentCents and TotalReserved returns to baseline.
- **Why human:** Requires real billable dispatch + operator sign-off (evidence informs, the human decides).

### Gaps Summary

The tournament feature is architecturally complete and 3 of 4 ROADMAP success criteria are live-proven, but two independent classes of defect keep the phase goal from being met:

**Class 1 — "proven live before it ships" is unfinished (Defects A + B).** The end-to-end shipped path (winner-carry → standing-tier re-verify) has never run clean. Both are root-caused in shared, wide-blast-radius reconciler code, live-confirmed in 61-10, and were explicitly routed to gap closure by the operator (not self-approved).

**Class 2 — the tournament settlement/merge spine is missing or unsound (CR-01..04, WR-01..04).** These share a root theme: the tournament reduce path reuses the filter path's dispatch machinery but was never given the filter path's close-out spine. CR-01 (no settlement → leaked reservations + budget-invisible spend) directly undercuts the goal's "cost-gated" property; CR-02/CR-03/CR-04 are correctness/wedge/re-billing defects on the same close-out seam; WR-01..04 are quality gaps around regen degrade, degenerate-seat vendor resolution, conservative-halt exemption, and the graft prompt's dead references.

Recommended grouping for `/gsd-plan-phase 61 --gaps`: (1) the settlement-spine plan (CR-01 + CR-02 + CR-03, all in `dispatchTournamentReduce`/`failTidepoolGroup`, one coherent close-out block); (2) the wave-integration + verify-tier reachability plan (Defect A + WR-03 label fix, Defect B verify trigger); (3) the merge-member discriminator + prompt-writer wedge plan (CR-04); (4) polish (WR-01, WR-02, WR-04, IN-01..04). Then one final live re-lap for assertion 5's second half.

---

_Verified: 2026-08-05T04:58:17Z_
_Verifier: Claude (gsd-verifier)_
