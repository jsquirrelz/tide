---
phase: 61-tournament-selection-cost-gated-opt-in
reviewed: 2026-08-05T04:49:42Z
depth: standard
files_reviewed: 57
files_reviewed_list:
  - api/v1alpha3/milestone_types.go
  - api/v1alpha3/phase_types.go
  - api/v1alpha3/plan_types.go
  - api/v1alpha3/shared_types.go
  - api/v1alpha3/task_types.go
  - charts/tide-crds/templates/milestone-crd.yaml
  - charts/tide-crds/templates/phase-crd.yaml
  - charts/tide-crds/templates/plan-crd.yaml
  - charts/tide-crds/templates/task-crd.yaml
  - charts/tide/templates/deployment.yaml
  - charts/tide/values.yaml
  - cmd/credproxy/main.go
  - cmd/manager/main.go
  - cmd/tide-langgraph-verifier/verifier/envelope.py
  - cmd/tide-reporter/main.go
  - hack/helm/augment-tide-chart.sh
  - hack/helm/tide-values.yaml
  - internal/controller/dispatch_helpers.go
  - internal/controller/generate_filter_salvage_test.go
  - internal/controller/generate_filter_salvage.go
  - internal/controller/hosting_chain_test.go
  - internal/controller/hosting_chain.go
  - internal/controller/milestone_controller.go
  - internal/controller/phase_controller.go
  - internal/controller/plan_controller.go
  - internal/controller/project_controller.go
  - internal/controller/span_emission.go
  - internal/controller/task_controller.go
  - internal/controller/tidepool_filter_test.go
  - internal/controller/tidepool_rails_test.go
  - internal/controller/tidepool_rails.go
  - internal/controller/tidepool_schema_test.go
  - internal/controller/tidepool.go
  - internal/controller/tournament_merge_test.go
  - internal/controller/tournament_merge.go
  - internal/controller/tournament_test.go
  - internal/controller/tournament.go
  - internal/credproxy/readycheck_test.go
  - internal/credproxy/readycheck.go
  - internal/dispatch/podjob/jobspec_test.go
  - internal/dispatch/podjob/jobspec.go
  - internal/reporter/materialize_test.go
  - internal/reporter/materialize.go
  - internal/subagent/common/prompt_templates_test.go
  - internal/subagent/common/prompt_templates.go
  - internal/subagent/common/templates/milestone_planner.tmpl
  - internal/subagent/common/templates/phase_planner.tmpl
  - internal/subagent/common/templates/project_planner.tmpl
  - internal/subagent/common/templates/system_merge.tmpl
  - pkg/dispatch/envelope.go
  - pkg/dispatch/tournament_defaults_test.go
  - pkg/dispatch/tournament_defaults.go
  - test/integration/kind/testdata/tournament-fixture/config-declared.yaml
  - test/integration/kind/testdata/tournament-fixture/hierarchy.yaml
  - test/integration/kind/testdata/tournament-fixture/mutual-exclusion.yaml
  - test/integration/kind/testdata/tournament-fixture/namespace-pe.yaml
  - test/integration/kind/testdata/tournament-fixture/namespace.yaml
  - test/integration/kind/testdata/tournament-fixture/planner-emitted.yaml
  - test/integration/kind/testdata/tournament-fixture/rails-overmaxshape.yaml
  - test/integration/kind/tournament_test.go
findings:
  critical: 4
  warning: 4
  info: 4
  total: 12
status: issues_found
---

# Phase 61: Code Review Report

**Reviewed:** 2026-08-05T04:49:42Z
**Depth:** standard
**Files Reviewed:** 57 (plus cross-reference reads of `internal/controller/task_controller.go` changed hunks, `internal/budget/reservation.go`, `internal/controller/artifact_push.go`, `internal/controller/unsupported_vendor.go`, `internal/controller/failure_halt.go`, `internal/dispatch/podjob/backend.go`, `pkg/dispatch/verify_defaults.go`)
**Status:** issues_found

## Summary

Phase 61 (tournament-selection cost-gated opt-in fan-out) was reviewed at standard depth against the diff range `8daf5e3^..HEAD`. The config-parse tier (`ParseTournamentLevelDefaults`), the chart surface, the D-12 mutual-exclusion machinery, the CRD schema additions, the 61-08 `IsRepoWriteCapable` Go↔Python parity fix, and the 61-09 credproxy exec-probe fix are all sound and well-tested. The two known live-surfaced defects (A: merge Task missing `tidepool-role` label vs `succeededTaskBranches`; B: `dispatchPlanVerifier` unreachable for tournament winners) are acknowledged and not re-reported except where a new consequence was found (WR-03).

However, the tournament reduce's **settlement/close-out spine is missing**: unlike the filter path's `handleTidepoolFilterCompletion`, no tournament code path ever rolls the N*K panel's real billable spend into the project budget or releases the N*K seat reservation slots (CR-01); a hard-failed tournament round bypasses the seam-escalation fix Phase 59 built for exactly this failure class (CR-02); the panel has no durable landed marker, so seat-Job TTL-GC during the long merge/salvage pipeline re-dispatches (re-bills) the entire N*K panel (CR-03); and the merge-member discriminator matches every candidate sibling, spawning N redundant prompt-writer Jobs per round with a silent-wedge failure branch (CR-04).

## Structural Findings (fallow)

No structural pre-pass was provided for this review.

## Narrative Findings (AI reviewer)

## Critical Issues

### CR-01: Tournament panel spend is never settled — N*K seat reservations leak forever and real billable Usage never reaches the project budget

**File:** `internal/controller/tournament.go:86-113` (dispatchTournamentReduce), `internal/controller/tidepool_rails.go:425-429` (seat-slot reservation), `internal/controller/tidepool_rails.go:496-500` (releaseFilterVerifierReservations)
**Issue:** `ensureTidepoolGroupReservation` reserves one slot per candidate per seat under key `<uid>-filter-seat<i>` (tidepool_rails.go:427). Nothing in the entire tournament path ever releases or settles those keys: `releaseFilterVerifierReservations` releases only the bare `<uid>-filter` key and is called only for `Strategy == reduceStrategyFilter` (tidepool.go:941-943; task_controller.go:4280, 4323). `grep` confirms zero `Release`/`Settle` calls and zero `budget.RollUpUsage` calls in `tournament.go`/`tournament_merge.go`. Compounding it, `dispatchTournamentReduce` discards the summed panel `usage` on the winner path entirely (tournament.go:99-112 — `usage` is only forwarded on the zero-clear branch, and even there `routeFilterZeroClear` only emits metrics; its filter caller does `budget.RollUpUsage` *before* routing at task_controller.go:4275, which the tournament caller never does). Consequences: (a) `TotalReserved()` is permanently inflated by `N*K*estimate` per round for the manager's lifetime, so `HasHeadroom` denies later group admissions and raises phantom `BudgetBlocked` conditions; (b) N*K real billable verifier Jobs' token spend never reaches `Project.Status.Budget.CostSpentCents`, so the operator's absolute cap under-enforces actual spend; (c) no `setPricingFallbackIfNeeded`, `emitTaskMetrics`, or once-only settlement marker fires on the tournament winner path at all.
**Fix:** Mirror `handleTidepoolFilterCompletion`'s settlement block in `dispatchTournamentReduce` after `collectTournamentDecisions`, gated by a `TidepoolWinnerSettledUID`-style attempt-keyed marker: `budget.RollUpUsage(ctx, r.Client, project, usage)`, release every `filterVerifierReservationKey(uid)+"-seat"+i` slot (a tournament sibling of `releaseFilterVerifierReservations` that iterates seats 0..K-1), `setPricingFallbackIfNeeded`, `emitTaskMetrics`, `setBudgetBlockedIfNeeded`. Also release the seat slots in `failTidepoolGroup`'s tournament case (see CR-02).

### CR-02: A hard-failed tournament round (0/N or below minSuccess) permanently wedges the seam — the exact Phase 59 "Root cause #2" defect, reintroduced for the new strategy

**File:** `internal/controller/tidepool.go:173` (checkTidepoolReduceReadiness groupFailed branch)
**Issue:** The seam-escalation route for a hard-failed round is gated on `task.Spec.Tidepool.Reduce.Strategy == reduceStrategyFilter && task.Spec.Tidepool.Rung != ""`. A tournament round whose candidates all fail before any verdict lands (infra failure, image crash, budget kill) falls through to the bare `failTidepoolGroup`, which "patches only this reduce CR and leaves the seam permanently parked" — the precise failure Phase 59's `exhaustFilterHardFail` was built to fix (quoted from the comment three lines above the gate). The seam Plan/Phase/Milestone's ordinary single-planner dispatch stays suppressed forever, because `triggerTournamentRound`'s idempotency marker finds the existing seed Task and returns `triggered=true` on every subsequent reconcile (hosting_chain.go:480-487). No condition or escalation ever lands on the seam. Additionally, `failTidepoolGroup`'s WR-06 verifier-slot release (tidepool.go:941-943) also only fires for the filter strategy, so this path leaks the tournament round's N*K seat reservations too (compounds CR-01).
**Fix:**
```go
// tidepool.go:173 — generalize the round-strategy gate:
strategy := task.Spec.Tidepool.Reduce.Strategy
if (strategy == reduceStrategyFilter || strategy == reduceStrategyTournament) && task.Spec.Tidepool.Rung != "" {
    return r.exhaustFilterHardFail(ctx, task, project, siblings)
}
```
(`exhaustFilterHardFail` is already rung/strategy-generic internally — it resolves the seam via `resolveRungWinnerParent` from the siblings' `Spec.Rung`.) Also extend `failTidepoolGroup`'s slot-release branch to release tournament seat keys.

### CR-03: No durable panel-landed marker — seat-Job TTL-GC during the merge/salvage pipeline re-dispatches (re-bills) the entire N*K panel, repeatedly

**File:** `internal/controller/tournament.go:386-401` (dispatchTournamentPanel NotFound branch), `internal/dispatch/podjob/jobspec.go:80,825` (DefaultTTLSecondsAfterFinished=600)
**Issue:** Every reconcile of a non-terminal tournament reduce re-runs the full pipeline from `dispatchTournamentPanel` (dispatchTidepoolReduce → dispatchTournamentReduce), and the reduce parks with a 10s requeue throughout the merge stage. All seat Jobs carry `TTLSecondsAfterFinished: 600`. The merge stage comfortably exceeds 600s in a real run: merge-member create + prompt-writer reporter Job + a real planner Job (up to 660s active deadline) + salvage stage push Job + prune push Job, plus any bounded merge retry lap (delete + re-create + fresh prompt-writer + fresh planner). Once a terminal seat Job is TTL-GC'd, `r.Get` returns NotFound → the seat is added to `pending` → the whole-shape admission re-`Create`s all N*K seat Jobs with fresh billable dispatches. This repeats every TTL window until the reduce finalizes — and *indefinitely* if the merge member wedges (e.g. CR-04's silent park, or a missing reporter image). There is no reservation re-charge on this path (dispatchTournamentPanel deliberately makes no store call), and per CR-01 the spend is budget-invisible, so nothing bounds it. A secondary correctness effect: the re-run panel's fresh verdicts are re-ranked, so the "winner" fed into `ensureTournamentMerge`/`stageAndPruneTournamentRound`'s MergeProvenance can silently flip mid-merge while the merge member (already created from the first winner's material) proceeds — provenance and prompt drift apart. Note the verdicts are read from pod container statuses (`ReadVerifierPanelOut`, backend.go:404-455), which vanish with the TTL'd Job, so re-dispatch is the *only* recovery — this is structural, not a timing accident. The `TaskTraceReporterSpawnedUID` doc comment (task_types.go) documents this exact "name-only spawn gate re-opens after TTL-GC" defect class and its durable-UID-marker cure; the tournament panel shipped without one.
**Fix:** Persist a durable per-attempt marker on the reduce once every seat has been observed terminal and decisions collected (mirror `TidepoolWinnerSettledUID`: e.g. `status` condition or field `TournamentPanelLandedUID = "<reduceUID>-<attempt>"`, plus persisting the folded per-candidate decisions — the salvage record path already serializes exactly this shape). When the marker matches, skip `dispatchTournamentPanel`/`collectTournamentDecisions` and proceed straight to the merge seam with the persisted decisions.

### CR-04: `isTournamentMergeMemberTask` matches every tournament round candidate sibling — N redundant prompt-writer Jobs per round, and a failed one parks its candidate forever with no requeue, wedging the whole round

**File:** `internal/controller/tournament_merge.go:93-97` (isTournamentMergeMemberTask), `internal/controller/task_controller.go` (tournamentMergePromptGate), `internal/reporter/materialize.go:488-516` (ExpandTidepool sibling shape)
**Issue:** `ExpandTidepool` builds each candidate sibling as `base.DeepCopy()` with `Spec.Tidepool = nil`, `Spec.Rung = <group rung>`, and the seed's `Spec.PromptPath` inherited unchanged (`tournament/<round>/prompt.md`). Every tournament candidate sibling therefore satisfies all three legs of `isTournamentMergeMemberTask` (Rung != "", Tidepool == nil, tournament/ prefix) — the predicate's own doc comment only claims to distinguish the merge member from the *seed* and from plain Tasks; it misses the sibling case entirely. Consequences: (1) `tournamentMergePromptGate` fires for all N candidates, each spawning its own `RoundPromptWriterJobNameFor(sibling.UID)` reporter Job that redundantly rewrites the same `tournament/<round>/prompt.md` (content happens to be byte-identical, so no corruption — but N wasted reporter Jobs and one park lap per candidate per round). (2) The failure branch is a silent deadlock: on `promptWriteFailed`, `ensureRoundPromptWritten` returns `ctrl.Result{}` (tidepool.go:813-815) and `tournamentMergePromptGate` returns `taskGateResult{shouldHalt: true, result: res}` — an *empty* result with **no RequeueAfter, no condition patch, no Event**. The candidate never dispatches and never requeues; the reduce then waits forever on "all siblings terminal" (10s requeue loop). The designed recovery driver (`ensureTournamentMerge` → `retryOrExhaustTournamentMerge`) only watches the *merge member's* writer Job, never a sibling's, so a single transient reporter failure on any of the N redundant Jobs wedges the round with zero operator surface.
**Fix:** Tighten the discriminator to the merge member's unique PromptPath shape:
```go
func isTournamentMergeMemberTask(task *tideprojectv1alpha3.Task) bool {
    return task.Spec.Rung != "" &&
        task.Spec.Tidepool == nil &&
        strings.HasPrefix(task.Spec.PromptPath, tournamentPromptPathPrefix) &&
        strings.HasSuffix(task.Spec.PromptPath, "/merge/prompt.md")
}
```
(or exclude `Labels[owner.LabelTidepoolRole] == "sibling"`). Independently, give the merge gate's `promptWriteFailed` branch a bounded requeue + a visible condition so the merge member itself can never go dark either.

## Warnings

### WR-01: A zero-clear tournament round's regeneration lap silently degrades into a generate-and-filter round the operator never enabled

**File:** `internal/controller/tidepool.go:1145-1150` (routeFilterZeroClear regen branch), `internal/controller/tidepool.go:1205-1229` (triggerFilterRegeneration seed)
**Issue:** `dispatchTournamentReduce` routes zero floor-clearers through `routeFilterZeroClear` "reused UNMODIFIED". On a plan-rung seam (default `maxIterations: 1`), that triggers `triggerFilterRegeneration`, which hard-codes the regen seed as `Reduce{Strategy: reduceStrategyFilter}` with a `generate-filter/` PromptPath. A tournament round's bounded retry therefore re-runs as a *filter* round: no K-panel, no merge stage, a different reservation formula, and a shape the operator explicitly did not opt into — created directly, bypassing the `generateFilter` config gate entirely (it fires even when `subagent.generateFilter.levels.plan.enabled=false`). This is the "silent precedence pick / silent shape degrade" class D-12 exists to park loudly. The gap is acknowledged in a test comment (`tournament_test.go:259-262`: "regen-lap's own strategy-preservation correctness, which is out of this plan's declared scope") but is not routed to any gap plan or surfaced to the operator.
**Fix:** Thread the originating strategy into the regen trigger (parameterize `triggerFilterRegeneration` on strategy + PromptPath prefix, copying `Reduce.Strategy` from the exhausted reduce), or — if a regen tournament round is intentionally out of scope — make a plan-rung tournament zero-clear route straight to `exhaustFilterZeroClear` (consume no regen lap) and document that tournament has no regeneration.

### WR-02: The degenerate panel path dispatches seat Jobs with empty Provider.Vendor/Model and silently skips the per-seat vendor gate

**File:** `internal/controller/tournament.go:146-171` (resolveTournamentPanelSeats), `internal/controller/tournament.go:584-599` (buildTournamentVerifierEnvelopeIn), `internal/controller/dispatch_helpers.go:853-864` (distinctSeatVendors)
**Issue:** When `TournamentDefaults[level].Panel` is nil or `K<=1`, `resolveTournamentPanelSeats` returns one zero-value seat and its doc comment claims "callers gate on len(seats)<=1 as the degenerate single-verifier case" — but no caller does. `dispatchTournamentPanel` dispatches the empty seat as-is: `distinctSeatVendors` skips empty-string vendors, so the WR-03 vendor gate never runs for it, and `buildTournamentVerifierEnvelopeIn` stamps `Provider{Vendor: "", Model: ""}` into the envelope — unlike the filter path's `buildFilterVerifierEnvelopeIn`, which resolves through `resolveVerifierVendor`/`resolveVerifierModel` (task_controller.go:4147-4150). Reachable in production: a helm upgrade that disables/removes the level's tournament block while a round is mid-flight (Deps map re-resolves to zero value on the next reconcile), or a hand-applied tournament Task at an unconfigured level (the reduce path never re-checks the config gate). Behavior then depends on the verifier image's handling of an empty vendor rather than on any controller-side gate.
**Fix:** In the `panel == nil || panel.K <= 1` branch, resolve the single seat exactly like the K>1 branch's fallback: `return []pkgdispatch.VerifyPanelSeat{{Vendor: resolveVerifierVendor(project, level, ...), Model: resolveVerifierModel(project, level, ...)}}`.

### WR-03 (new aspect of known Defect A): the unlabeled merge member's failure raises a project-wide FailureHalt under conservative profile, freezing its own bounded retry

**File:** `internal/controller/tournament_merge.go:260-297` (createTournamentMergeMember — no tidepool labels), `internal/controller/failure_halt.go:100` (sibling-only tolerance guard)
**Issue:** Beyond the already-routed `succeededTaskBranches` consequence, the missing `tideproject.k8s/tidepool-role` label has a second effect: `setFailureHaltIfNeeded`'s tolerance guard only absorbs a Failed task labeled `LabelTidepoolRole == "sibling"`. The merge member carries no tidepool labels, so on a `FailureProfile: conservative` project, its ordinary Failed terminal (a crashed merge planner Job) stamps project-wide `ConditionFailureHalt` — which `checkDispatchHolds` then reads to block the *re-created* merge member's own dispatch. The bounded merge-only retry (`retryOrExhaustTournamentMerge`) burns its iteration budget parking against the halt it caused, and recovery requires `tide resume --retry-failed` — defeating T-61-04's "retry ONLY the merge stage" design on conservative projects.
**Fix:** When fixing Defect A's label gap, ensure the chosen labeling (or an explicit merge-member exemption in `setFailureHaltIfNeeded`) also exempts the merge member from the conservative-profile halt while its seam-level bounded retry has iterations remaining.

### WR-04: The merge prompt hands the graft stage dead references — planner-rung candidate branches are deliberately empty, and the runner-ups' real product channel is never named

**File:** `internal/subagent/common/templates/system_merge.tmpl:15-22`, `internal/controller/tournament_merge.go:335-364` (renderTournamentMergePrompt)
**Issue:** The merge prompt identifies the winner's base and every runner-up's graft material exclusively by `tide/wt-<uid>` branch name. Tournament rounds only exist at planner rungs (plan/phase/milestone/project — `tournamentLevelKeys`), and for a rung-planner dispatch the worktree branch is "deliberately empty — 57-06/57-08's airtight child-CRD channel" (`ensureRungWinnerCarried`'s own doc, tidepool.go:578-583): the real product is `EnvelopeOut.ChildCRDs`, durably at `/workspace/envelopes/<uid>/children/*.json` on the PVC the merge pod mounts. The prompt never mentions that path, so the merge LLM's only usable graft inputs are each runner-up's bounded one-line `Summary` and score — the D-05 "graft the best material from every runner-up" contract degrades to summary-guided regeneration unless the model independently discovers the envelopes directory. (The salvage record correctly reads `ChildCRDs` for exactly this reason — `collectCandidateChildCRDs`'s "read the real product from its channel" precedent was applied to the record but not to the merge prompt.)
**Fix:** Extend `mergeRunnerUpRenderData` (and the winner's reference) with the workspace-relative children path (`envelopes/<uid>/children/`) — or inline each runner-up's bounded child JSON, reusing `boundSalvageChildCRDs` — and update `system_merge.tmpl` to direct the model at those paths instead of (or alongside) the branch refs.

## Info

### IN-01: `rankTournamentCandidates` uses non-stable `sort.Slice` with a tie-able final key

**File:** `internal/controller/tournament.go:247-259`
**Issue:** Two floor-clearers with equal score/blockers/findings whose `LabelTidepoolIndex` labels are both missing or unparsable both key to `math.MaxInt`, leaving the comparator with no total order — `sort.Slice` is not stable, so rank order (including the winner) can differ between reconciles. Production siblings always carry unique indexes, but hand-applied fixtures may not, and CR-03's re-rank path makes any nondeterminism live.
**Fix:** Use `sort.SliceStable` (input order from `listTidepoolSiblings` is deterministic per snapshot), or log a warning when two clearers tie at `math.MaxInt`.

### IN-02: Merge-stage exhaustion reuses `failTidepoolGroup`'s below-minSuccess vocabulary, producing a self-contradictory operator message

**File:** `internal/controller/tournament_merge.go:423-428`, `internal/controller/tidepool.go:908-919`
**Issue:** On merge exhaustion, `escalateFilterSeamExhausted`'s default leg stamps the reduce Failed via `failTidepoolGroup` with the winner+graft (all Succeeded) as `siblings`, yielding `Reason=TidepoolGroupFailed` and a message like "tidepool group failed: 2/2 sibling(s) succeeded, below reduce.minSuccess=1" — arithmetically false and mislabeling a merge-stage failure as a quorum shortfall.
**Fix:** Pass a merge-specific message/reason (e.g. reuse the already-built `message` from `retryOrExhaustTournamentMerge`) into the reduce's terminal stamp instead of the below-minSuccess template.

### IN-03: The reduce's Pending park message is wrong on the vendor-gate branch

**File:** `internal/controller/tournament.go:94-96, 366-372, 178-192`
**Issue:** When `dispatchTournamentPanel` parks on `vendorGateCheck` (unsupported seat vendor), it returns `(false, nil)` and the caller parks via `parkTournamentReducePending` with "waiting for every candidate's tournament panel Job to reach a terminal phase" — while zero Jobs exist and none ever will until the operator fixes the vendor config. The UnsupportedVendor condition is on the reduce, but the Reconciling message actively misleads.
**Fix:** Return a distinct signal (or park with a vendor-specific message) from the vendor-parked branch.

### IN-04: New credproxy probe tests select the sidecar positionally

**File:** `internal/dispatch/podjob/jobspec_test.go:377-446`
**Issue:** `TestBuildJobSpec_CredproxyReadinessProbeIsExecCheckReady` / `...HasStartupProbeExecCheckReady` assert on `initContainers[1]`. BuildJobSpec inserts the worktree-checkout init container *between* the envelope-writer and credproxy for level-verify Jobs, so any future change to `buildTestOptions` (or a copied test with WorktreeCheckoutImage set) would silently assert against the wrong container.
**Fix:** Select the container by `ContainerNameCredproxy` instead of index (a helper already exists in the test file's style for the subagent container).

---

_Reviewed: 2026-08-05T04:49:42Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
