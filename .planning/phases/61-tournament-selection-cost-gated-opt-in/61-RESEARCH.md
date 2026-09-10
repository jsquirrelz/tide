# Phase 61: Tournament Selection (Cost-Gated Opt-In) - Research

**Researched:** 2026-08-04
**Domain:** Internal Go/K8s controller extension — dynamic fan-out/reduce orchestration (no new external libraries)
**Confidence:** HIGH — every recommendation below is grounded in a direct read of the shipped Phase 56/58/59 code this phase extends; the two genuinely novel pieces (bracket scoring/tie-break, merge-stage dispatch) are flagged LOW/MEDIUM and left as concrete, reuse-heavy design proposals for the planner to lock down, not asserted as already-proven.

<user_constraints>
## User Constraints (from CONTEXT.md)

### Locked Decisions

**Bracket mechanics & judging**
- **D-01: Score-seeded bracket — the judging unit is per-candidate panel verdicts, never head-to-head LLM matches.** Each of N candidates receives K independent verifier verdicts; severity-weighted scores seed a deterministic bracket-structured advance. This matches the `N·(1+K)+1` formula exactly, reuses both proven reduce steps (the ROADMAP dependency line made literal), adds zero new comparative-judge surface, and satisfies SC2: "bracket not round-robin" means comparison count is O(n), never all-pairs. No comparative-judge Jobs exist in this design.
- **D-02: The per-candidate K panel IS Phase 58's seat machinery** — diversity-aware seats (distinct prompts/lenses), fail-closed seat validation, `reduceGateDecisions` severity handling — applied per candidate. K resolves from the seam's panel/seat config. Not K identical clones, not 59's K=1 filter.
- **D-03: Tie-breaks are a deterministic key chain**: severity-weighted score → fewer blockers → fewer total findings → lowest sibling index as the final key. Fully explainable, recorded in the reduce record, zero extra spend. (The roadmap research-flagged tie-break rules as novel — this is the locked answer.)
- **D-04: Eligibility floor + loop routing (59 D-07 carried verbatim).** Only floor-clearing candidates advance. A zero-clear round is a failed verification iteration routed through `ResolveLoopPolicy` for the seam's level — bounded re-generation lap if iterations remain, else `onExhaustion` (requireApproval park / escalate). Never best-score-wins-regardless.

**The '+1' merge stage (graft)**
- **D-05: The +1 is a REAL graft merge Job.** A merge-role dispatch receives the winner's artifact plus floor-clearing runner-ups' material and grafts their best ideas onto the winner's base — never a from-scratch rewrite. This is what distinguishes FAN-05 from FAN-04-with-K; the formula's +1 is load-bearing in SC1's reservation. Not pick-only, not an opt-in-within-the-opt-in.
- **D-06: The merged artifact re-enters the seam's ordinary verify loop.** The graft forfeits Phase 59 D-08's verdict-substitution: the merged output is a new artifact the K panels never judged, so it is validated by the standing verify tier (when enabled at that level) with the existing repair/exhaustion loop behind it. Deterministic schema/emission validation always applies. No in-tournament post-merge verdict, no winner-fallback machinery — the reserved shape stays exactly `N·(1+K)+1`.
- **D-07: Graft material = the round record, floor-clearers only.** The merge Job reads the winner's artifact + floor-clearing runner-ups' artifacts + their verdict findings + bracket scores from the Phase 59 salvage-record staging path — the bytes already exist there; no second evidence channel. Bounded; the redaction chokepoint applies. Floor-failing candidates are excluded from graft material.
- **D-08: The salvage record extends to tournament rounds.** One record per tournament in the same RAG-ready format: all N candidates (content + verdicts), bracket scores + tie-break keys applied, and merge provenance (what the graft took from which runner-up). Non-winner branches pruned after staging per 59 D-11. The future RAG arc ingests tournament rounds for free.

**Trigger surface & seam scope**
- **D-09: All four planner seams** — plan/phase/milestone/project (59 D-01 parity; the machinery is level-generic). Live billable proof at the plan seam, kind-level coverage for the rest. Task-seam tournament explicitly out of scope.
- **D-10: Both trigger legs, config gates (59 D-02 authority rule carried).** Config-declared AND planner-emitted — a tournament request block analogous to `GenerateFilterRequest` rides the child spec; the per-level operator config gate is enablement, an emitted request only fires where the gate is open, and rails bound everything. Model-initiated spend always sits behind a standing operator grant.
- **D-11: Chart defaults N=3, K=2, `enabled: false` at every level** — mirrors the `generateFilter.levels.*` config style (including the quoted-`"n"` Norway-problem discipline). `N·(1+K)+1` = 10 Jobs at defaults; maxShape/aggregate-cap rails and the up-front reservation still gate every round. CEL floor stays request-side minimum only — no CEL ceiling (T-56-01-01/T-59-01-01 discipline: the rail is config-resolved at admission, never hard-coded CEL max).
- **D-12: Tournament and generate-and-filter are mutually exclusive per seam, enforced loudly.** Both gates open at the same level is a config error that parks at admission (the reject/park posture) — never a silent precedence pick, never a request-level model choice.

**Budget math, reservation lifecycle & live proof**
- **D-13: Pre-flight cost = per-role component estimates, one atomic reservation.** Generation priced as a planner dispatch at that level, each verification as a verifier dispatch, merge as a planner-class dispatch: `N·gen + N·K·ver + merge`, reserved as ONE atomic whole-shape reservation against the existing single `ReservationStore` before any Job is created (SC1; the research's per-Job-check-orphans-partial-fan-out warning). No new estimate model, no operator-declared per-stage estimates.
- **D-14: Re-generation laps are fresh rounds with fresh reservations.** A failed round settles + refunds its residual at close; the re-lap pre-flights a NEW full reservation. An unaffordable re-lap refuses before any spend and routes to the sticky budget-halt class — never a partial lap, never carry-over residual accounting, never per-Job headroom dispatch (pure 59 D-16 + D-03 extension).
- **D-15: SC4 live proof = plan seam, BOTH trigger legs, full assertions.** Cheap-tier laps shake out mechanics first (including rails legs: an over-maxShape shape parks, aggregate-cap pressure holds); then live billable proof at the plan seam covering both the config-declared and planner-emitted legs. Assertions: reservation equals the component sum BEFORE the first Job; peak concurrent pods ≤ ceiling; settled spend ≤ reservation; bracket record + graft provenance staged; merged artifact materialized via winner-carry. Fresh single-node kind cluster per the constrained-VM recipe, torn down after. The graft merge is a NEW loop-closing path — the live-billable-proof rule applies to it, hence full asserts not budget-only.

**Carried decisions (locked upstream — do not re-litigate)**
- Opt-in OFF by default everywhere; never a default posture (FAN-05/SC3, 59 D-15 family).
- Reject/park/hold, never clamp or silently degrade (56 D-10, 59 D-03); can't-afford → refuse before ANY spend.
- Winner-only materialization through the proven winner-carry path (57-19/22/23); `succeededTaskBranches` rung exclusion semantics.
- Fail-closed verdicts (`ClassifyVerdict`), deterministic-dominates-judge, unparseable → safe terminal.
- Verifier pods count against the Phase-32 concurrency gate; iteration history in traces/artifacts, never CRD status.
- Chart is the FIXED contract — binary catches up; `make manifests` zero-diff discipline; goldens + template ratchets co-bumped same commit.
- Every new loop-closing path gets one live billable proof attached to verification.

### Claude's Discretion
- Exact field names/shape for the tournament config block and the child-spec request block (follow the `generateFilter` precedents); whether the bracket lands as a new `ReduceSpec.Strategy` value (e.g. `tournament`) or a sibling mechanism — house patterns + CEL sanity decide.
- Score formula weights (Phase 52/58 severity-weighting family), bracket record format details, and how the deterministic bracket structure is represented in the reduce record.
- Merge-role mechanics: template wording (explicit per-item scope per the Opus literal-instruction guidance; coverage-not-conservatism directive), whether it's a new role string or a planner variant, render-test pinning (ratchets cover the five planner/executor templates only), merge failure semantics within the existing terminal-reason vocabulary.
- Stage-sequenced concurrency mechanics (gen → verify → merge is structurally sequential; within-stage parallelism bounded by existing rails/pools — no new concurrency machinery expected).
- Mutual-exclusion enforcement site (admission/config-parse vs dispatch-admission) and its condition/reason vocabulary (tide metaphor where natural).
- Fixture design, cluster naming, cheap-tier model choice for proof laps (one-heavy-run-at-a-time discipline; no kind clusters currently up — stand up fresh).
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into this phase's verification; `make test-int` cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form, never Ginkgo-SUCCESS-only.

### Deferred Ideas (OUT OF SCOPE)
- **Task-seam (executor) tournament** — N executors + K verifiers + merge over code diffs; genuinely different beast (code-diff grafting), future arc if ever.
- **RAG/retrieval over the round-record corpus** — carried from Phase 59; tournament rounds now feed the same corpus.
- **Panel-per-candidate composition beyond Phase 58 seat reuse** (custom per-candidate seat sets) — schema must not preclude it; don't pre-build.
- **Collapsible tidepool super-node in the dashboard** — carried again from Phases 56/59; tournament rounds render with the existing hull/badge.
- **Active GC/TTL for round CRs** — ownerRef cascade only, carried from 59 D-17.
</user_constraints>

<phase_requirements>
## Phase Requirements

| ID | Description | Research Support |
|----|-------------|------------------|
| FAN-05 | Tournament selection available as an explicit cost-gated opt-in — bracket (O(n)) not round-robin, budget precomputed from `N·(1+K)+1` and reserved up front, never a default posture | Full architecture mapped below: reservation formula reuses `ensureTidepoolGroupReservation`'s existing estimates-map builder (§Code Examples), bracket scoring reuses Phase 58's `reduceGateDecisions`/Phase 59's `filterCandidateScore` family (§Architecture Patterns Pattern 1), trigger/gate/chart surface mirrors `generateFilter` byte-for-byte (§Architecture Patterns Pattern 4), merge stage is the one genuinely novel design (§Architecture Patterns Pattern 3, flagged MEDIUM confidence) |
</phase_requirements>

## Summary

Tournament selection is not a new mechanism — it is Phase 59's generate-and-filter round (N candidates, per-candidate verifier verdict, deterministic pick, winner-carry, salvage-and-prune) with Phase 58's K-seat judge panel applied *per candidate instead of per-task*, plus exactly one genuinely new stage: a graft merge Job that folds floor-clearing runner-ups' material onto the winner before the seam's ordinary verify loop re-validates the result. Every piece of scaffolding this phase needs already exists in shipped code and can be extended in place: `ReduceSpec.Strategy`'s enum, `ensureTidepoolGroupReservation`'s estimates map, `dispatchTidepoolReduce`'s strategy switch, `triggerGenerateFilterRound`'s config-gate/rails/hosting-chain sequence, the `GenerateFilterRequest`/`GenerateFilterLevelDefault` schema pair, and the `stageAndPruneGenerateFilterRound` salvage/prune orchestration. The research below maps every locked decision (D-01..D-15) to the specific function, file, and line range it extends, and calls out by name the two places genuinely new design work is required: the score-seeded bracket's tie-break implementation (D-03, mechanical) and the merge stage's dispatch/carry model (D-05/D-06, structurally novel but a very close analog to the existing rung-planner dispatch + `ensureRungWinnerCarried` tail).

The single most important clarification for planning: **"bracket (O(n))" does not mean building an actual single-elimination pairing tree.** D-01 explicitly forbids head-to-head comparative-judge Jobs. The O(n) bound is satisfied because every candidate's score comes from its own independent K-panel (K judges look at ONE candidate each — never two candidates compared against each other), so the total judge dispatch count is `N·K`, linear in N by construction. There is no comparison step between candidates at all; "bracket-structured advance" means a single deterministic sort/rank pass over N already-scored candidates. Do not let "tournament"/"bracket" vocabulary pull the plan toward literal elimination rounds — that would reopen the "Round-robin tournament judging" item REQUIREMENTS.md's Out of Scope table explicitly rejects.

**Primary recommendation:** Grow `ReduceSpec.Strategy` with a `"tournament"` value; reuse Phase 58's `reduceGateDecisions` (unmodified) to fold each candidate's K seats into one `GateDecision`; reuse Phase 59's `filterCandidateScore`/`filterTidepoolIndex` tie-break primitives (unmodified) for D-03's ranking; extend `ensureTidepoolGroupReservation`'s estimates-map loop (not its call site or its caller) to add K reservation slots per candidate plus one slot on the reduce CR's own UID (mirroring the existing `reduceIsJudge` pattern) for the merge stage; and dispatch the merge Job as a synthetic extra tidepool member carrying `Spec.Rung=<level>` so the unmodified `ensureRungWinnerCarried` winner-carry tail applies to its output with zero new materialization code.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| N candidate generation (planner seams) | Controller (Task reconciler, tidepool sibling dispatch) | K8s Job / subagent pod | Reuses `expandConfigDeclaredTidepool` + rung-planner dispatch, unmodified |
| Per-candidate K-panel judging | Controller (dispatch) + subagent pod (verifier) | — | Extends `dispatchTidepoolFilter`'s per-candidate loop with Phase 58's per-seat Job loop |
| Score fold + bracket rank + tie-break | Controller (in-process, deterministic, non-billable) | — | Pure Go function over K already-landed `GateDecision`s; no dispatch, no Job |
| Merge/graft dispatch | Controller (dispatch) + subagent pod (write-capable rung planner) | — | New Job, dispatched exactly like an ordinary rung-planner sibling |
| Merged-artifact re-verification | Controller (`maybeRunLevelVerify` / task-loop, existing) | — | D-06: unmodified standing verify tier, no substitution |
| Budget pre-flight + reservation | Controller (`ensureTidepoolGroupReservation`, `ReservationStore`) | — | Same in-process store, same call site, extended estimates map |
| Salvage record + prune | Controller (`generate_filter_salvage.go`) + `tide-push` Job | Git remote (run branch) | Extends `SalvageRecord`/`buildSalvageRecord`, unmodified staging chain |
| Chart config surface | Helm chart (`values.yaml`) + manager flag parse (`pkg/dispatch`) | — | Mirrors `generateFilter.levels.*` and `verify.levels.task.panel` byte-for-byte |
| Live proof / concurrency ceiling | K8s (kind cluster) + `internal/pool` semaphores | Controller (`verifierInFlightCount`, `panelAdmissionInFlight`) | Existing project-scoped pool accounting, requesting more slots, no new pool type |

## Standard Stack

**No new external packages.** This phase is a 100% internal extension of existing Go/K8s controller code already vendored in this repository (`sigs.k8s.io/controller-runtime`, `k8s.io/api`, `k8s.io/apimachinery` — all already `go.mod` dependencies). No `go get`, no new Python packages, no new Helm subchart. `## Package Legitimacy Audit` is not applicable — skip it in the plan.

**Version verification:** N/A — no new dependencies.

### Alternatives Considered
| Instead of | Could Use | Tradeoff |
|------------|-----------|----------|
| Extending `ReduceSpec.Strategy` enum with `"tournament"` | A wholly separate `TournamentSpec` sibling mechanism outside `TidepoolSpec.Reduce` | `ReduceSpec`'s own doc comment (`api/v1alpha3/task_types.go:277-283`) explicitly reserves `"tournament"` as the enum's third grow-per-consumer value — this is the anticipated extension point, not an alternative design. A sibling mechanism would duplicate `TidepoolSpec`'s N/readiness/rails plumbing for no benefit. |
| Modeling the merge stage as a synthetic (N+1)th tidepool member dispatched through the existing rung-planner path | A bespoke standalone merge Job outside the tidepool group, wired by hand | The synthetic-member approach gets `ensureRungWinnerCarried`'s winner-carry tail, budget settlement, and trace-span parenting for free (see Pattern 3). A hand-wired Job would duplicate all of that. |

## Architecture Patterns

### System Architecture Diagram

```
Seam reconciler (Plan/Phase/Milestone/Project _controller.go)
  reconcilePlannerDispatch
        |
        v
  [tournament config gate open at this level?] --NO--> ordinary single-planner dispatch (unchanged)
        |YES
        v
  D-12 mutual-exclusion check (tournament gate vs generateFilter gate, same level)
        |both-open --> park (ConditionTournamentGenerateFilterConflict), Warning event, requeue
        |clear
        v
  triggerTournamentRound (mirrors triggerGenerateFilterRound)
    - resolve N/K (request > chart default)
    - rails ceiling check (ResolveTidepoolRails) --over--> park (D-11's maxShape rail)
    - ensureRungHostingChain (scratch Plan/Phase anchor, unmodified)
    - Create seed Task { Tidepool{N, Rung: level, Reduce:{Strategy:"tournament", MinSuccess:1}} }
        |
        v
  Task reconciler: expandConfigDeclaredTidepool (unmodified)
    -> N sibling Tasks (Rung=level) + 1 reduce Task (Strategy=tournament)
        |
        v
  D-13 whole-shape reservation (ensureTidepoolGroupReservation, EXTENDED estimates map):
    N x gen-slot (bare sibling UID)        <- existing, unconditional
  + N*K x verify-slot (candidateUID+seat)  <- NEW: extends reduceIsFilter's per-candidate loop to K
  + 1 x merge-slot (reduce.UID)            <- NEW: extends reduceIsJudge's existing pattern
    ============================================
    ONE atomic HasHeadroom check + ReserveGroup call, BEFORE sibling #1's Job Create()
        |
        v
  N candidate generation Jobs dispatch (rung-planner path, unmodified; write-capable per D-G1)
        |  (each candidate reaches Succeeded/Failed independently)
        v
  dispatchTournamentPanel (NEW; extends dispatchTidepoolFilter's per-sibling loop
                            with dispatchVerifyPanel's per-seat Job loop)
    for each Succeeded candidate: dispatch K filter-scoped, seat-scoped verifier Jobs
    (EnvelopeSeatSuffix = filterVerifierEnvelopeSuffix + "-seat" + i, FilterCandidateUID = candidate UID)
        |  (park/requeue until every candidate's K seats are terminal)
        v
  collectTournamentDecisions (NEW; per candidate: read K envelopes -> reduceGateDecisions (UNMODIFIED,
                              verify_panel.go) -> ONE GateDecision per candidate)
        |
        v
  pickTournamentBracket (NEW; D-01/D-03/D-04):
    floor = APPROVED only (mirrors pickFilterWinner)
    rank floor-clearers by: score (filterCandidateScore, UNMODIFIED) -> fewer blockers ->
                            fewer findings -> lowest LabelTidepoolIndex (filterTidepoolIndex, UNMODIFIED)
    winner = rank[0]; graftMaterial = rank[1:] (floor-clearers only, D-07)
        |
        |-- zero floor-clearers --> routeFilterZeroClear-shaped loop routing (D-04, REUSE the
        |                           existing ResolveLoopPolicy-driven regen/exhaustion router)
        v
  dispatch ONE merge Job as a synthetic tidepool member (NEW; D-05):
    Role="planner", Level=<rung's level>, Rung=<level> (IsRepoWriteCapable=true, D-G1)
    Prompt/SharedContext built from winner + graftMaterial's salvage-shaped content
    (winner's ChildCRDs/branch, runner-ups' ChildCRDs/branch + verdict findings + bracket scores)
        |
        v
  merge Job Succeeds --> stamp LabelTidepoolWinner on the MERGE member (supersedes the bracket winner)
        |
        v
  ensureRungWinnerCarried (UNMODIFIED) against the merge member
    -> materializing --require-children reporter Job -> real children under the seam
        |
        v
  D-06: standing verify tier (maybeRunLevelVerify, UNMODIFIED, no substitution) re-validates
  the merged artifact through the seam's ordinary repair/exhaustion loop
        |
        v
  stageAndPruneGenerateFilterRound-shaped salvage (EXTENDED, D-08): salvage record now carries
  bracket scores + tie-break keys + merge provenance; non-winner (incl. non-merge) branches pruned
        |
        v
  reduce CR Succeeded (finalizeTidepoolQuorumSucceeded, UNMODIFIED)
```

### Recommended Project Structure

No new top-level packages. New files land alongside their Phase 56/58/59 siblings:

```
api/v1alpha3/
├── task_types.go            # ReduceSpec.Strategy enum += "tournament" (extend, do not fork)
├── plan_types.go            # + Tournament *TournamentRequest field (mirrors GenerateFilter)
├── phase_types.go           # + Tournament *TournamentRequest field
├── milestone_types.go       # + Tournament *TournamentRequest field
pkg/dispatch/
├── tournament_defaults.go   # NEW: TournamentLevelDefault{Enabled,N} embedding *VerifyPanel (K/Seats/Reduce) — mirrors generate_filter_defaults.go, reuses validateVerifyPanel
internal/controller/
├── tidepool.go              # dispatchTidepoolReduce switch += case reduceStrategyTournament
├── tidepool_rails.go        # ensureTidepoolGroupReservation estimates loop extended (reduceIsTournament branch)
├── tournament.go            # NEW: dispatchTournamentPanel, collectTournamentDecisions, pickTournamentBracket, tie-break chain
├── tournament_merge.go      # NEW: merge-member synthesis + dispatch + winner re-stamp
├── hosting_chain.go         # triggerTournamentRound (mirrors triggerGenerateFilterRound) — same file or a tournament_trigger.go sibling
├── generate_filter_salvage.go  # SalvageRecord/SalvageCandidate += bracket score/tie-break/merge provenance fields
charts/tide/
├── values.yaml               # + subagent.tournament.levels.{plan,phase,milestone,project} block
├── templates/deployment.yaml # + --tournament-levels-json flag (mirrors --generate-filter-levels-json)
internal/subagent/common/templates/
├── {plan,phase,milestone,project}_planner.tmpl   # emission-directive addition for the tournament request leg (ratchet-bumped, mirrors 59's generateFilter directive)
├── system_merge.tmpl (or a merge-role variant)    # NEW template (render-test pinned, NOT byte-ratcheted — ratchets cover only the 5 planner/executor templates)
test/integration/kind/testdata/tournament-fixture/
├── namespace.yaml, hierarchy.yaml, seed-prompt-job.yaml, ...  # mirrors generate-filter-fixture/ (59-12) for the SC4 live proof
```

### Pattern 1: Score-seeded bracket = existing K-panel fold + existing filter score/tie-break, applied per candidate

**What:** D-01/D-02/D-03 need zero new judging primitives. `reduceGateDecisions` (`internal/controller/verify_panel.go:81-100`, Phase 58, unmodified) already folds K independent `GateDecision`s into one via `dominance`/`quorum` strategy, always unioning Findings. `filterCandidateScore` (`internal/controller/tidepool.go:328-342`, Phase 59, unmodified) already computes a severity-weighted score (blocker findings weighted 1000x). `filterTidepoolIndex` (`tidepool.go:349-359`, unmodified) already supplies the deterministic sibling-index tiebreak key. D-03's chain (score → fewer blockers → fewer findings → lowest index) needs one new function composing these three primitives across candidates, generalizing `pickFilterWinner`'s single-winner selection into a *ranked list* (so runner-ups are recoverable for the merge stage), not just a winner.

**When to use:** Every candidate's own K panel produces its OWN `GateDecision` independently — there is no cross-candidate comparison at this stage, which is exactly what keeps the design at O(n) dispatch cost.

**Example (composition, not verbatim — the new code):**
```go
// Source: internal/controller/tidepool.go pickFilterWinner (lines 361-399), generalized.
// NEW function in tournament.go — reuses filterCandidateScore/filterTidepoolIndex UNMODIFIED.
func rankTournamentCandidates(siblings []tideprojectv1alpha3.Task, decisions map[string]pkgdispatch.GateDecision) []*tideprojectv1alpha3.Task {
	var clearers []*tideprojectv1alpha3.Task
	for i := range siblings {
		s := &siblings[i]
		if s.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
			continue
		}
		d, ok := decisions[s.Name]
		if !ok || d.Verdict != pkgdispatch.VerdictApproved { // D-04 floor: APPROVED only
			continue
		}
		clearers = append(clearers, s)
	}
	sort.Slice(clearers, func(i, j int) bool {
		si, sj := filterCandidateScore(decisions[clearers[i].Name]), filterCandidateScore(decisions[clearers[j].Name])
		if si != sj {
			return si < sj // D-03 key 1: severity-weighted score, lower better
		}
		bi, bj := blockerCount(decisions[clearers[i].Name]), blockerCount(decisions[clearers[j].Name])
		if bi != bj {
			return bi < bj // D-03 key 2: fewer blockers
		}
		fi, fj := len(decisions[clearers[i].Name].Findings), len(decisions[clearers[j].Name].Findings)
		if fi != fj {
			return fi < fj // D-03 key 3: fewer total findings
		}
		return filterTidepoolIndex(clearers[i]) < filterTidepoolIndex(clearers[j]) // D-03 key 4: lowest index
	})
	return clearers // clearers[0] = winner, clearers[1:] = graft material (D-07)
}
```
`blockerCount` is a two-line helper extracted from `filterCandidateScore`'s own loop body (`tidepool.go:333-341`) — do not duplicate the severity-weight constants, extract and share them.

### Pattern 2: Per-candidate K-panel dispatch = Phase 59's per-candidate loop + Phase 58's per-seat loop, composed

**What:** `dispatchTidepoolFilter` (`task_controller.go:3824-3883`) already loops over every Succeeded sibling and dispatches ONE verifier Job per candidate (`dispatchOneFilterVerifier`, K=1 implicit). `dispatchVerifyPanel` (`task_controller.go:2942-3120`) already loops over K seats for ONE task and dispatches K Jobs with `EnvelopeSeatSuffix = "-seat" + i` and `owner.LabelVerifySeat`. Tournament composes both loops: for each candidate, dispatch K seat Jobs, combining `FilterCandidateUID` (keeps the envelope out of the candidate's own PVC directory, `filterVerifierEnvelopeSuffix`) with a seat suffix (keeps each seat's envelope distinct from its siblings): `EnvelopeSeatSuffix: filterVerifierEnvelopeSuffix + "-seat" + strconv.Itoa(i)`.

**When to use:** The dispatch admission loop in the new `dispatchTournamentPanel` function (`tournament.go`).

**Example:**
```go
// Source: composition of internal/controller/task_controller.go:3920-4018 (dispatchOneFilterVerifier)
// and :3050-3115 (dispatchVerifyPanel's seat loop). NEW code, not verbatim-copied — cite both origins
// in the implementation's doc comment.
for _, sibling := range floorCandidates { // Succeeded siblings only, mirrors dispatchTidepoolFilter
	for i, seat := range seats { // seats resolved via resolveVerifyPanelSeats-shaped config (K per seam-level)
		jobName := podjob.VerifierJobName(filterVerifierJobLevel, string(sibling.UID), 1) + "-seat" + strconv.Itoa(i)
		// ... same Get/AlreadyExists/Create idiom as dispatchOneFilterVerifier ...
		job := podjob.BuildJobSpec(podjob.BuildOptions{
			Kind:                podjob.JobKindVerifier,
			ReadOnly:            true,
			FilterCandidateUID:  string(sibling.UID),
			EnvelopeSeatSuffix:  filterVerifierEnvelopeSuffix + "-seat" + strconv.Itoa(i),
			// ... vendor/model per seat via a seam-level analog of resolveVerifyPanelSeats ...
		})
		job.Labels[owner.LabelFilterVerifier] = "true"
		job.Labels[owner.LabelVerifySeat] = strconv.Itoa(i)
	}
}
```
**Admission cap:** mirror `effectiveVerifierConcurrencyCap`/`panelAdmissionInFlight` (`dispatch_helpers.go:841-864`), generalized to admit the WHOLE `N·K` shape atomically per Pitfall 1's "never a partial panel dispatch" discipline — do not reuse `dispatchTidepoolFilter`'s current per-Job `verifierInFlightCount` check unmodified, since that admits one Job at a time and could partially dispatch a candidate's panel (some seats up, some deferred) if the cap is tight; extend it to check `N·K` headroom before dispatching candidate 0's seat 0, the same principle D-13 applies to budget.

**Envelope read-back (genuinely new, small plumbing):** neither `filterVerifierEnvelopeReader.ReadFilterVerifierOut` (candidate-scoped, K=1 implicit, `task_controller.go:4105-4107`) nor `verifierPanelEnvelopeReader.ReadVerifierPanelOut` (task-scoped panel, not candidate-aware, `task_controller.go:4864-4876`) covers "K seats for candidate X." A small reader extension (or a seat-suffix-aware wrapper composing the existing `EnvelopeSeatSuffix` convention already used to write these files) is required — flag this explicitly to the planner as one of the few pieces of truly new plumbing, not a pure composition of existing calls.

### Pattern 3: Merge stage = synthetic tidepool member on the rung-planner dispatch path (MEDIUM confidence — novel, but a very close analog)

**What:** D-05/D-06/D-13 describe the merge Job's *pricing class* ("planner-class dispatch") and *re-entry behavior* ("re-enters the seam's ordinary verify loop," forfeiting D-08 substitution) but not its exact dispatch/carry mechanics. The closest, most reuse-heavy design: model the merge dispatch as an (N+1)th member of the SAME tidepool group, materialized only after the bracket resolves (winner + graft material known), carrying `Spec.Rung = <level>` exactly like the N generation siblings — so it dispatches through the IDENTICAL rung-planner path (`Role="planner"`, `IsRepoWriteCapable()==true` per D-G1's `Rung != ""` predicate, `harness.EnsureWorktree` provisions a worktree). Its prompt/`SharedContext` carries the winner's artifact + graft material (built from the SAME salvage-shaped reads `generate_filter_salvage.go`'s `collectCandidateChildCRDs` already performs). Once it Succeeds, re-stamp `LabelTidepoolWinner` onto the MERGE member (removing/overriding the original bracket winner's stamp) and call the UNMODIFIED `ensureRungWinnerCarried` (`tidepool.go:597-662`) against it — this is the single biggest reuse win in the whole phase: zero new materialization code, the merge output rides the exact same `--require-children` reporter Job / winner-carry-result state machine every other rung winner already uses.

**Why this satisfies D-06:** because the merge member is dispatched through the ordinary rung-planner path (not the filter-substitution path), `stampFilterWinnerLoopStatus` (`task_controller.go:1015-1040`, the D-08 verdict-substitution write) is simply never called for a tournament reduce — the seam's `LoopStatus` is untouched by the tournament machinery, so the EXISTING `maybeRunLevelVerify` call site naturally re-validates the merged artifact on its own next reconcile, with zero new code. This is a strong structural argument the reuse is correct, not just convenient.

**When to use:** After `pickTournamentBracket` resolves a non-empty winner + graft-material set (see Pattern 1); before the reduce CR may reach Succeeded.

**What is genuinely novel and needs real design work in planning, not just composition:**
1. The merge Task's `PromptPath`/`SharedContext` content — building "winner's artifact + floor-clearers' material" into a renderable prompt is new prompt-engineering work (a new template, `Claude's Discretion` per CONTEXT.md), not a code-reuse question.
2. Whether the merge dispatch needs its OWN sub-round-trip through `expandConfigDeclaredTidepool` (as a 1-member tidepool "round 2") or can be Created directly as a plain Rung-carrying Task outside the tidepool group labels — the latter is simpler but means `ensureRungWinnerCarried`'s caller (which today always operates on a tidepool *sibling*) needs to accept a non-tidepool-labeled Task; verify this before committing to the pattern.
3. Failure semantics for a merge Job that fails outright (infra failure, crash) — D-05 doesn't specify; the natural mapping is D-04's zero-clear-round routing (`routeFilterZeroClear`/`ResolveLoopPolicy`), since a failed merge is structurally "this round produced nothing usable," but confirm this doesn't conflict with D-14's "re-generation laps are fresh rounds with fresh reservations" (a failed merge should NOT re-run the full N generation stage — only the merge step — unless D-14 is read to require a full fresh round even here; **this is an open question, see below**).

### Pattern 4: Trigger surface, chart config, and mutual exclusion — mirror `generateFilter` byte-for-byte

**What:** D-09/D-10/D-11/D-12 are, almost verbatim, the `GenerateFilterRequest`/`GenerateFilterLevelDefault`/`triggerGenerateFilterRound` precedent (Phase 59) with K added. Concretely:
- **CRD field:** `TournamentRequest{N int32, K int32, Prompt string}` on `PlanSpec`/`PhaseSpec`/`MilestoneSpec` (mirrors `GenerateFilterRequest`, `api/v1alpha3/plan_types.go:59-66`). Project omits it (chart-default-only, matching `GenerateFilter`'s omission on `ProjectSpec`).
- **Chart config type:** `pkg/dispatch/tournament_defaults.go`, a new `TournamentLevelDefault{Enabled bool, N int32, Panel *VerifyPanel}` — reuse `VerifyPanel`/`VerifyPanelSeat`/`VerifyPanelReduce` (`pkg/dispatch/verify_defaults.go:66-89`) VERBATIM for the K/seats/reduce-strategy sub-block rather than inventing a parallel shape, and reuse `validateVerifyPanel` (`verify_defaults.go:171-207`) directly for its validation — it already takes a `*VerifyPanel` and a level string.
- **Chart values.yaml block:** `subagent.tournament.levels.{plan,phase,milestone,project}` — mirror `generateFilter.levels.*`'s exact comment style and the quoted-`"n"` Norway-problem discipline (`charts/tide/values.yaml:397-434`); add `enabled: false`, `"n": 3`, and a `panel: {k: 2, seats: [], reduce: {strategy: dominance, minSuccess: 1}}` sub-block per D-11.
- **Manager flag:** `--tournament-levels-json` (mirrors `--generate-filter-levels-json`, `charts/tide/templates/deployment.yaml:71`, `cmd/manager/main.go:198,316`), parsed by a new `ParseTournamentLevelDefaults` mirroring `ParseGenerateFilterLevelDefaults` (`pkg/dispatch/generate_filter_defaults.go:74-99`) — fail-closed at manager startup (`os.Exit(1)` on malformed value), same discipline.
- **Trigger function:** `triggerTournamentRound`, structurally identical to `triggerGenerateFilterRound` (`hosting_chain.go:254-369`): idempotency check via a deterministic seed-Task name, D-11's rails-ceiling park (reuse `ResolveTidepoolRails` unmodified), `ensureRungHostingChain` reused UNMODIFIED (it is level-generic, not filter-specific), Create the seed Task with `Tidepool{N, Rung: level, Reduce: {Strategy: "tournament", MinSuccess: 1}}` and a NEW field carrying K onto the seed (either a `TidepoolSpec.K int32` addition — note this needs a matching CEL/kubebuilder change and `ExpandTidepool` propagation — or K is resolved purely from chart/seam config at panel-dispatch time and never stored on the CRD at all; **recommend the latter** to avoid touching `TidepoolSpec`'s shape, since `TidepoolSpec` is Task-scoped by OQ-2 and every existing consumer assumes K lives in verify-panel-shaped config, not on the tidepool block itself).
- **Mutual exclusion (D-12):** insert a check immediately before `triggerTournamentRound`/`triggerGenerateFilterRound` fire in each seam reconciler — if BOTH `deps.TournamentDefaults[level].Enabled` AND `deps.GenerateFilterDefaults[level].Enabled` are true for the same level, park with a new condition (e.g. `ConditionDynamicWorkflowConflict`/`ReasonTournamentGenerateFilterBothEnabled`) mirroring `setTidepoolShapeParkedCondition`'s idempotent set/clear shape (`tidepool_rails.go:87-121`) — this is a CONFIG-level conflict (not just a request-level one), so check it once per reconcile before EITHER trigger call, not inside either trigger function itself (keeps `triggerGenerateFilterRound` untouched, all new logic lives in the tournament-side call site). A request-level conflict (both `plan.Spec.GenerateFilter` AND `plan.Spec.Tournament` authored on the same child) should fail the SAME way, checked at the same call site before either trigger fires.

**Anti-pattern to avoid:** Do NOT enforce D-12 via CEL cross-field validation on the CRD spec (`!has(self.generateFilter) || !has(self.tournament)`) as the PRIMARY mechanism — CEL cannot see the config-gate state (whether the level's `.enabled` chart config is true), which is the actual conflict D-12 targets ("both gates open... is a config error"), and CONTEXT.md's own wording is "parks at admission," matching the dispatch-time pattern above, not a webhook-time rejection.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|--------------|-----|
| K-verdict fold into one decision | A new voting/dominance function | `reduceGateDecisions` (`verify_panel.go:81-100`) | Already handles dominance + quorum strategies, already unions Findings for coverage (T-58-02), already fails closed on empty/unknown strategy |
| Per-candidate severity scoring | A new scoring formula | `filterCandidateScore` (`tidepool.go:328-342`) | Already implements the blocker-weight-dominates-everything-else formula the codebase's severity vocabulary expects; extracting a NEW formula risks a second, subtly different weighting scheme (Assumption A2's "only 'blocker' is enforced" constraint) |
| Deterministic tiebreak key | Sorting by Task name or creation timestamp | `filterTidepoolIndex` (`tidepool.go:349-359`) | Pitfall 3 in the codebase's own comments explicitly warns `pickQuorumWinner`'s lexicographic-name tiebreak is the WRONG precedent for this reduce class — index-based is the established, tested pattern |
| Whole-shape budget pre-flight | A second reservation ledger / a per-Job check loop | `ensureTidepoolGroupReservation`'s existing estimates map + `ReservationStore` (single instance) | D-13 explicitly forbids a new estimate model; per-Job checks are the exact anti-pattern ARCHITECTURE.md's Pitfall/Anti-Pattern section names as "orphans partial fan-out" |
| Winner-carry materialization for the merge output | New reporter Job flags / a new winner-carry state machine | `ensureRungWinnerCarried` (`tidepool.go:597-662`), unmodified, called against the merge member | Already handles carryPending/carryDone/carryFailedEmpty tri-state, already spawns the `--require-children` reporter, already resolves the Plan→Phase→Milestone→Project hosting chain |
| Salvage record for the round | A new artifact format | `SalvageRecord`/`buildSalvageRecord` (`generate_filter_salvage.go`), extended with 2-3 new fields | Already versioned/documented/redaction-bounded/RAG-shaped (D-08 requires exactly this) |
| Stage-then-prune round close | A new push/branch-cleanup orchestration | `stageAndPruneGenerateFilterRound` (`generate_filter_salvage.go:479-608`), extended | Already implements the T-59-10-01 "never prune before a confirmed stage" ordering with its own dedicated Jobs |

**Key insight:** This phase has almost no genuinely new *mechanism* — it has new *composition* of three existing mechanisms (tidepool fan-out, K-seat panel, salvage/prune) plus one new *stage* (merge) that itself reuses the rung-planner dispatch path. Every "Don't Hand-Roll" entry above is a warning against re-deriving something the codebase has already built, tested, and hardened through five stacked defect-discovery cycles (Phase 56/57/58/59's own commit histories).

## Runtime State Inventory

Not applicable — this is a greenfield feature-addition phase (extends existing CRDs/controller code additively), not a rename/refactor/migration phase.

## Common Pitfalls

### Pitfall 1: Reintroducing head-to-head comparative-judge Jobs
**What goes wrong:** A literal reading of "tournament"/"bracket" leads to building pairwise comparison Jobs (candidate A vs candidate B), which is exactly the O(n²) round-robin shape REQUIREMENTS.md's Out of Scope table rejects and D-01 explicitly forbids.
**Why it happens:** "Bracket" and "tournament" are loaded words that usually mean single-elimination pairing in casual usage; the locked design uses them to mean "deterministic ranked advance from independently-scored candidates."
**How to avoid:** Anchor every design conversation on the `N·(1+K)+1` formula — if a design has more than `N·K` verifier Jobs, it has drifted from the locked shape. Zero Jobs should ever compare two candidates against each other.
**Warning signs:** Any function signature taking two candidate references and returning a winner; any Job dispatch keyed on a pair of UIDs.

### Pitfall 2: Judge collusion / correlated K seats (PITFALLS.md Pitfall 11, directly applicable)
**What goes wrong:** If a seam's K panel seats all resolve to the same model/prompt/vendor (K clones), "K of K agree" is much weaker evidence than it looks, and near-100% agreement is a correlation signal, not confidence.
**Why it happens:** The path of least resistance for chart defaults is to leave `panel.seats: []`, which — mirroring Phase 58's own `validateVerifyPanel` rule — is valid ONLY at K=1; K>1 requires exactly K seats and rejects all-byte-identical seats (`verify_defaults.go:177-195`, already enforced). Reuse this validation UNMODIFIED for the tournament panel config so this class of misconfiguration is rejected at manager startup exactly as it is for the Task-level panel today, not silently allowed to ship with cloned seats.
**How to avoid:** Reuse `validateVerifyPanel` verbatim against the tournament chart config's embedded `*VerifyPanel`; do not write a parallel, possibly-laxer validator.
**Warning signs:** A tournament chart default shipping with `seats: []` at `k: 2` — should be a startup validation error, not a silent K-clone panel.

### Pitfall 3: Per-Job budget checks orphaning a partial fan-out (ARCHITECTURE.md Anti-Pattern, PITFALLS.md Pitfall 10 — this project's own run-2b incident)
**What goes wrong:** Checking `HasHeadroom` once per Job as each is created (instead of once for the whole `N·(1+K)+1` shape before creating any) can dispatch N-1 candidates before discovering the Nth (or the merge slot) has no headroom, leaving a partially-fanned, partially-orphaned round with no clean way to unwind already-spent generation Jobs.
**Why it happens:** It is the natural incremental way to write the admission loop (loop over candidates, check-then-create each), and it is what a naive extension of `dispatchTidepoolFilter`'s existing per-Job `verifierInFlightCount` check (concurrency, not budget) might tempt someone to also do for budget.
**How to avoid:** D-13's whole-shape reservation happens ONCE, at the FIRST sibling's `gateChecks` pass (see the confirmed call-site analysis in Pattern 4/Code Examples below) — extend `ensureTidepoolGroupReservation`'s estimates map, never add a second reservation call inside the panel-dispatch or merge-dispatch functions themselves.
**Warning signs:** Any `HasHeadroom`/`Reserve` call inside `dispatchTournamentPanel` or the merge-dispatch function — those functions should ONLY dispatch Jobs whose reservation was already secured at group-admission time.

### Pitfall 4: Reservation double-count under a tight cap (this project's own D-13 incremental-charge fix, Phase 56)
**What goes wrong:** `ensureTidepoolGroupReservation`'s headroom check must charge only the INCREMENTAL delta beyond what the group already holds (`incremental := max(total-groupAlreadyReserved, 0)`, `tidepool_rails.go:404-420`) — re-checking the FULL total on every re-reconcile of every sibling, once one member is already reserved, deadlocks the group once the cap is under ~2x the group total (the exact regression the D-14.2 billable-proof lap surfaced and fixed in Phase 56).
**Why it happens:** It is the more "obvious" way to write a headroom check (check the total against the cap) without accounting for the store's own overwrite (not accumulate) semantics.
**How to avoid:** The existing `incremental`/`groupAlreadyReserved` computation ALREADY generalizes correctly to a larger estimates map (more keys = more entries summed into `total`, same subtraction logic) — do not rewrite this subtraction when extending the estimates map for K-per-candidate and the merge slot; only extend the map-building loop above it.
**Warning signs:** A new/parallel headroom check that doesn't subtract `groupAlreadyReserved` before comparing against the cap.

### Pitfall 5: Reporter Job name collisions (this project's own Phase 57-22/23 defect class, twice-repeated)
**What goes wrong:** A materializing reporter Job name collision with an ancestor planner's own trace-only reporter Job (or with another round's Job) silently short-circuits winner-carry to a false `carryDone`, or `ChildrenAlreadyMaterialized` false-positives on a target that already hosts other Tasks.
**Why it happens:** Two independently-built features (Phase 56's tidepool reduce, Phase 59's generate-filter salvage/prune) each need their own deterministic Job names and CAN collide if a new feature reuses a naming scheme too casually.
**How to avoid:** Follow `WinnerCarryReporterJobNameFor(winnerSibling.UID)`'s established convention (keyed on the DISPATCHING member's own UID, never the parent/group UID) for the merge member's own winner-carry reporter — since the merge member is a synthetic tidepool member with its OWN UID, this convention applies unmodified with zero new collision risk, PROVIDED the merge member is genuinely a distinct Task CR (reinforces Pattern 3's recommendation).
**Warning signs:** Any new Job name built from `reduce.UID` or `parentPlan.UID` + a fixed suffix (the exact shape that collided twice before) rather than a genuinely-unique dispatching member's own UID.

### Pitfall 6: Stub-image / structured-output verdict drift making a candidate silently un-floor-clearable
**What goes wrong:** If a candidate's panel read path (the new K-seat-per-candidate reader, Pattern 2's flagged genuinely-new plumbing) has a bug that always returns zero seats or malformed decisions, every candidate fails closed to BLOCKED and every round zero-clears — expensive (full N generation spend) before discovering a plumbing bug, not a real judging outcome.
**Why it happens:** This is exactly the class of bug Phase 59's own commit history repeatedly surfaced (`siblingChildEvidence` reading the wrong ownership scope, `ChildrenAlreadyMaterialized` false-positiving) — new read-back plumbing is the highest-risk new code in this phase.
**How to avoid:** Write a deterministic (non-billable, envtest-level) test asserting `collectTournamentDecisions` correctly reads back K real seat envelopes for a fixture candidate BEFORE any billable proof lap, mirroring the "the deterministic full-path kind test paid off — it surfaced defects for free" lesson explicitly recorded in this project's own STATE.md (57-22's `shadow_winner_carry_test.go`).
**Warning signs:** A cheap-tier proof lap that reports 100% BLOCKED verdicts across all N candidates on the first run — treat as a plumbing bug to root-cause, not a judging result to accept.

### Pitfall 7: Cross-provider/multi-seat structured-output schema drift (PITFALLS.md Pitfall 12, applicable if any seat resolves to a non-default vendor)
**What goes wrong:** A panel seat resolved to a different vendor than the seam's default (diversity per D-02) could parse a subtly different verdict shape that still validates but carries wrong semantics.
**Why it happens:** Only Anthropic is proven in production as of this milestone; OpenAI/multi-provider work is Phase 63, out of this phase's scope, but `VerifyPanelSeat.Vendor` already accepts `anthropic;openai;amazon;google;xai` values.
**How to avoid:** If the SC4 live proof's seat config exercises anything beyond the default vendor, treat any verdict-shape anomaly as a hard-stop, not a "probably fine" — this project's own fail-closed doctrine (`ClassifyVerdict`) is the backstop, but confirm it actually fires rather than silently parsing wrong semantics.
**Warning signs:** A live proof lap where a non-default-vendor seat's `GateDecision` is suspiciously always-empty-Findings/always-APPROVED regardless of actual candidate quality.

## Code Examples

### The reservation formula, verified as a pure estimates-map extension

```go
// Source: internal/controller/tidepool_rails.go:330-431 (ensureTidepoolGroupReservation),
// read in full. The call site (task_controller.go:815, inside gateChecks) already fires
// this at the FIRST sibling's own dispatch-admission pass — before ANY sibling's Job
// Create() call — because ALL N siblings + the reduce CR are still non-terminal at
// materialization time, so `estimates` already contains the FULL group total on the
// very first call. This is what makes D-13's "before any bracket Job dispatches"
// requirement an EMERGENT property of the existing call-site ordering, not something
// that needs new plumbing to enforce.

reduceIsJudge := reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyJudge
reduceIsFilter := reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyFilter
// NEW:
reduceIsTournament := reduce.Spec.Tidepool.Reduce.Strategy == reduceStrategyTournament

estimates := make(map[string]int64, ...)
for i := range siblings.Items {
	s := &siblings.Items[i]
	terminal := /* ... */
	if !terminal {
		estimates[string(s.UID)] = reserveEstimateCents // N x gen — UNCHANGED, applies to tournament too
	}
	if reduceIsFilter && phase != Failed {
		estimates[filterVerifierReservationKey(string(s.UID))] = reserveEstimateCents // existing K=1 filter slot
	}
	// NEW: K slots per candidate instead of 1
	if reduceIsTournament && phase != Failed {
		for seat := 0; seat < resolvedK; seat++ {
			key := filterVerifierReservationKey(string(s.UID)) + "-seat" + strconv.Itoa(seat)
			estimates[key] = reserveEstimateCents
		}
	}
}
if reduceIsJudge {
	estimates[string(reduce.UID)] = reserveEstimateCents // existing: ONE judge Job, keyed on reduce's own UID
}
// NEW: the merge slot reuses the EXACT SAME pattern reduceIsJudge already established —
// ONE more Job, dispatched BY the reduce CR itself (via a synthetic member, Pattern 3),
// keyed on the reduce CR's own UID.
if reduceIsTournament {
	estimates[string(reduce.UID)] = reserveEstimateCents
} else if !reduceIsJudge {
	estimates[string(reduce.UID)] = 0 // existing: quorum/filter reduce completes with no billable Job
}
```
This is the entire D-13 pre-flight formula, `N·gen + N·K·ver + merge` (all priced at the SAME flat `reserveEstimateCents` per D-13's "no new estimate model"), expressed as roughly 10 new lines inside an existing, already-idempotent, already-incremental-charge-safe function. `resolvedK` must be resolved from the seam-level tournament chart config (Pattern 4) — pass it into `ensureTidepoolGroupReservation` as a new parameter, or resolve it inside the function from `reduce`'s own `Rung` + a threaded config reference (match whichever style the surrounding function signature already uses for level-scoped config — check `ResolveTidepoolRails`'s own parameter shape for the house convention before choosing).

### The existing "reject/park, never clamp" condition pattern to reuse for D-12

```go
// Source: internal/controller/tidepool_rails.go:87-121 (setTidepoolShapeParkedCondition /
// clearTidepoolShapeParkedCondition), the established idempotent set/clear shape every
// new park condition in this codebase follows. Mirror this exactly for D-12's mutual-
// exclusion park — do not invent a differently-shaped condition helper.
func setTournamentGenerateFilterConflictCondition(conditions *[]metav1.Condition, level string) bool {
	existing := meta.FindStatusCondition(*conditions, ConditionDynamicWorkflowConflict)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return false // idempotent
	}
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:    ConditionDynamicWorkflowConflict,
		Status:  metav1.ConditionTrue,
		Reason:  ReasonTournamentGenerateFilterBothEnabled,
		Message: fmt.Sprintf("both tournament and generateFilter config gates are enabled at level %q; exactly one must be enabled — this is a config error, not a request-level choice", level),
	})
	return true
}
```

## State of the Art

| Old Approach (Phase 56-59) | New Approach (Phase 61) | When Changed | Impact |
|--------------------------|--------------------------|---------------|--------|
| K-seat judge panel is Task-level only (`subagent.verify.levels.task.panel`), judging ONE already-completed artifact | K-seat panel applied per-candidate at planner seams, judging N in-flight generation candidates | This phase | New chart config surface (`tournament.levels.*.panel`) parallel to, not replacing, the existing verify-tier panel |
| Generate-and-filter picks exactly ONE winner, discards everything else (K=1 filter-verifier, winner-take-all) | Tournament picks a winner AND retains floor-clearing runner-ups as graft material for a merge stage | This phase | New "keep the also-rans" retention path through round close, feeding the merge Job before pruning |
| `ReduceSpec.Strategy` enum: `quorum` (deterministic, zero Jobs), `judge` (1 LLM Job), `filter` (N K=1 verifier Jobs, deterministic pick) | + `tournament` (N generation + N·K verify + 1 merge Job — the highest-multiplier shape) | This phase | The enum's own doc comment (`task_types.go:277-283`) already anticipated this exact growth |
| Salvage record covers filter rounds only | Salvage record extends to tournament rounds with bracket scores + tie-break keys + merge provenance | This phase | Additive fields on `SalvageCandidate`/`SalvageRecord`, same staging/prune chain |

**Deprecated/outdated:** Nothing in this domain is deprecated — this is pure additive extension of a currently-shipping subsystem (Phase 56/58/59 all landed within the last two weeks of this milestone, per STATE.md).

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|----------------|
| A1 | Modeling the merge Job as a synthetic (N+1)th tidepool member (dispatched via the rung-planner path, carried via the unmodified `ensureRungWinnerCarried`) is the correct/cleanest architecture for D-05/D-06 | Architecture Patterns, Pattern 3 | MEDIUM — if `ensureRungWinnerCarried`'s caller assumptions (always operates on an actual tidepool-labeled sibling) don't cleanly extend to a post-bracket synthetic member, this could require more plumbing than estimated, or a genuinely different (non-reuse) merge-carry path. Verify this assumption FIRST in planning before committing task breakdown to it. |
| A2 | K is resolved purely from seam-level chart/config (never stored on `TidepoolSpec` itself) | Architecture Patterns, Pattern 4 | LOW-MEDIUM — if the planner instead threads K through `TidepoolSpec` (a new field), this requires a CEL/kubebuilder change + `ExpandTidepool` propagation the research did not fully design; recommend resolving K purely from config to avoid this, but flag for planner confirmation |
| A3 | The panel-verifier envelope read-back for "K seats scoped to candidate X" needs a small new reader interface/wrapper, not reachable by composing `filterVerifierEnvelopeReader` and `verifierPanelEnvelopeReader` as-is | Architecture Patterns, Pattern 2 | LOW — verified by reading both interfaces' signatures; if wrong, this is strictly LESS new code needed, not more |
| A4 | A merge Job's outright failure should route through the SAME `ResolveLoopPolicy`-driven zero-clear regeneration/exhaustion machinery as a zero-floor-clearing bracket, rather than triggering a full fresh N-candidate round per D-14 | Architecture Patterns, Pattern 3 (open question), Open Questions | MEDIUM — this is explicitly unresolved; if the planner decides differently (e.g., merge failure re-runs only the merge stage against the SAME winner+graft-material, cheaper than a full fresh round), the reservation/loop-routing design changes materially |
| A5 | Neither the bracket score fold (Pattern 1) nor the D-03 tie-break chain needs any new external research — this is pure deterministic Go composition of already-shipped primitives | Summary, Pattern 1 | LOW — high confidence, directly verified by reading the cited functions in full |

## Open Questions

*All three resolved and applied during Phase 61 planning (see per-question RESOLVED notes).*

1. **Does a merge Job's outright failure re-run the FULL tournament round (N generation + N·K verify) or only the merge stage against the SAME already-computed winner + graft material?** (RESOLVED — plan 61-04: narrow merge-stage-only retry against the same winner+graft within the same reservation merge slot, bounded by ResolveLoopPolicy; A4 recommendation adopted, D-14 "fresh rounds" scoped to zero-floor-clearing D-04 rounds only.)
   - What we know: D-14 says "re-generation laps are fresh rounds with fresh reservations" for a zero-floor-clearing round; D-05/D-06 treat the merge as a distinct, later stage of an otherwise-complete round.
   - What's unclear: whether a merge-stage-only failure is a "generation" failure D-14 governs, or a narrower failure class that should retry just the cheap merge component (re-dispatch ONE Job) without re-spending the (already-sunk) N·(1+K) generation+verify cost.
   - Recommendation: resolve explicitly at the plan-checkpoint stage — recommend treating merge failure as its OWN narrow retry (re-dispatch the merge Job against the same already-selected winner+graft-material, within the SAME reservation's merge slot, bounded by the seam's existing `MaxIterations`/loop policy) rather than discarding the whole round's sunk generation spend, since D-14's "fresh rounds" language is specifically scoped to "a failed round" in the zero-floor-clearer sense (D-04), not a post-bracket merge crash. Flag this reasoning to the planner rather than asserting it as locked.

2. **Exact field/type for threading K through the trigger→dispatch chain.** (RESOLVED — plan 61-01: K is NOT stored on TidepoolSpec/TournamentRequest; every K-consumer re-derives K from Deps.TournamentDefaults[level].Panel.K each reconcile, matching A2 and the "waves are derived, not declared" doctrine — no CRD schema change.)
   - What we know: D-11 fixes K=2 as the chart default; D-02 says K "resolves from the seam's panel/seat config."
   - What's unclear: whether the seed Task (materialized by `triggerTournamentRound`) needs to carry K explicitly (requiring a `TidepoolSpec` schema change) or whether every K-consuming function (panel dispatch, reservation estimate) can re-resolve K fresh from `(project, level, chart config)` on every reconcile, matching the "waves are derived, not declared" re-derivation doctrine this codebase applies everywhere else.
   - Recommendation: prefer re-deriving K from config on every reconcile (Assumption A2) — it matches house doctrine and avoids a CRD schema change; confirm no call site genuinely needs K persisted (e.g., if a candidate's own panel seats must stay stable across a controller restart mid-panel-dispatch, re-derivation is still safe since it comes from the SAME immutable chart/Project config each time).

3. **Whether the merge-role dispatch is `Role="planner"` (same role string as an ordinary rung sibling) or a new `Role="merge"` string.** (RESOLVED — plan 61-04: reuse Role="planner" with distinguishing behavior carried entirely in system_merge.tmpl; no new role string, no envelope-schema change — Open-Q3 recommendation adopted.)
   - What we know: D-13 prices it "as a planner-class dispatch"; CONTEXT.md's Claude's Discretion explicitly leaves "whether it's a new role string or a planner variant" open.
   - What's unclear: whether the verifier/reduce role-registry pattern (`ROLE_REGISTRY` in the LangGraph image, referenced in CLAUDE.md's fail-closed doctrine) needs a new registered role, or whether the merge prompt can ride the EXISTING `Role="planner"` path with a distinguishing prompt/template only.
   - Recommendation: prefer reusing `Role="planner"` (zero role-registry changes, zero envelope schema changes) with the distinguishing behavior carried entirely in the PROMPT/template — this is the minimal-surface-area choice and matches Pattern 3's synthetic-member design; a new role string is only justified if the LangGraph/CLI subagent's own dispatch logic needs to branch on role for a merge-specific behavior beyond prompt content (e.g., a different tool-loop policy) — investigate at plan-time whether that's actually needed.

## Environment Availability

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| Go toolchain | Controller/CRD code changes, `make manifests`, `make test` | ✓ (per CLAUDE.md: user manages via brew) | Go 1.26 (per STACK.md) | — |
| kubebuilder / controller-gen | CRD regen for `TournamentRequest`/`ReduceSpec.Strategy` enum growth | ✓ | v4.14.0 | — |
| kind | SC4 live single-node proof (D-15) | ✓ (per memory: constrained-VM recipe proven repeatedly this milestone) | v0.31 | — |
| Helm | Chart values.yaml / deployment.yaml changes | ✓ | Helm 3 | — |
| golangci-lint | `make lint` verification gate | ✓ (per memory: v2.11.4 confirmed local) | — | — |
| Anthropic API credentials | SC4's billable live proof leg | ✓ (per memory: real key at `~/.tide/anthropic.key`, outside repo) | — | — |

**Missing dependencies with no fallback:** None identified — this phase's environment needs are a strict subset of what every prior Phase 56-60 live-proof lap already used successfully on this same machine.

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Ginkgo v2.28 + Gomega (envtest, Layer A) and Ginkgo kind specs (Layer B), matching every prior phase in this milestone |
| Config file | `test/integration/kind/` (kind specs) + standard `go test` (envtest, package-local `*_test.go`) |
| Quick run command | `go test ./internal/controller/... ./pkg/dispatch/... -run Tournament` (once new test names exist) |
| Full suite command | `make test-int` — cite MAKE_EXIT + `grep -nE '^--- FAIL\|^FAIL\s'`, never Ginkgo-SUCCESS-only, per CLAUDE.md's explicit warning |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|---------------------|-------------|
| FAN-05 (SC1) | Whole-shape `N·(1+K)+1` reservation computed and reserved atomically before any Job dispatches | unit/envtest | `go test ./internal/controller/... -run TestEnsureTidepoolGroupReservation_Tournament` | ❌ Wave 0 |
| FAN-05 (SC2) | Bracket judging is O(n): exactly `N·K` verifier Jobs dispatched, zero comparative Jobs | envtest | `go test ./internal/controller/... -run TestDispatchTournamentPanel` | ❌ Wave 0 |
| FAN-05 (SC2) | Deterministic tie-break chain (score → blockers → findings → index) | unit | `go test ./internal/controller/... -run TestRankTournamentCandidates` | ❌ Wave 0 |
| FAN-05 (SC3) | Tournament off by default at all four levels; `ParseTournamentLevelDefaults` rejects malformed config | unit | `go test ./pkg/dispatch/... -run TestParseTournamentLevelDefaults` | ❌ Wave 0 |
| FAN-05 (D-12) | Mutual exclusion: both gates open at one level parks, never silently picks one | envtest | `go test ./internal/controller/... -run TestTournamentGenerateFilterMutualExclusion` | ❌ Wave 0 |
| FAN-05 (SC4) | Live single-node kind proof: reservation == component sum before first Job; peak pods ≤ ceiling; settled ≤ reservation; bracket record + graft provenance staged; merged artifact materialized | kind (Layer B) | fixture-driven, both trigger legs, per D-15 | ❌ Wave 0 |
| FAN-05 (D-01) | `tidepool_schema_test.go`'s existing "rejects a non-enum reduce.strategy value" test currently asserts `"tournament"` is REJECTED — MUST be updated in the SAME commit that grows the enum | envtest (existing file, modify) | `go test ./internal/controller/... -run TestTidepoolSchema` | ✅ exists, needs modification (`internal/controller/tidepool_schema_test.go:110-122`) |

### Sampling Rate
- **Per task commit:** targeted `go test ./internal/controller/... ./pkg/dispatch/... ./api/v1alpha3/...` scoped to touched packages
- **Per wave merge:** `make test-int` (MAKE_EXIT + FAIL-grep form)
- **Phase gate:** Full suite green + `make lint` + `verify-dashboard-freshness` + kind image-pin tests (ci.yaml-only gates, per CLAUDE.md's own carried lesson about GSD verification missing these) before `/gsd:verify-work`

### Wave 0 Gaps
- [ ] `internal/controller/tournament_test.go` — covers rank/tie-break, panel dispatch, reservation extension
- [ ] `internal/controller/tournament_merge_test.go` — covers merge-member synthesis + winner re-stamp + `ensureRungWinnerCarried` reuse
- [ ] `pkg/dispatch/tournament_defaults_test.go` — covers `ParseTournamentLevelDefaults` validation (mirrors `generate_filter_defaults_test.go`'s existing table shape — check if that file exists and extend its pattern rather than inventing a new test style)
- [ ] `test/integration/kind/testdata/tournament-fixture/` — full fixture directory (namespace, hierarchy, seed-prompt-job, budget cap) mirroring `generate-filter-fixture/` (59-12) for the SC4 live proof, both trigger legs
- [ ] Update `internal/controller/tidepool_schema_test.go:110-122` in the SAME commit as the enum growth — currently asserts `"tournament"` is rejected; must become an ACCEPT test (or be replaced by one) once the enum grows

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-------------------|
| V2 Authentication | No | This phase adds no new external-facing auth surface; dispatch tokens reuse the existing `credproxy.Sign` HMAC flow unmodified |
| V3 Session Management | No | N/A — no session concept in this controller-internal feature |
| V4 Access Control | No | No new RBAC surface beyond what tidepool/verifier Jobs already declare |
| V5 Input Validation | Yes | `ParseTournamentLevelDefaults` (fail-closed JSON/enum/range validation, mirrors `ParseGenerateFilterLevelDefaults`/`ParseVerifyLevelDefaults`); `TournamentRequest.N`/`K` CEL floors (Minimum, no ceiling — T-56-01-01/T-59-01-01 discipline); `validateVerifyPanel` reused for K-seat diversity/range validation |
| V6 Cryptography | No | No new crypto surface; existing HMAC-signed dispatch tokens unmodified |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|------------------------|
| Unbounded `N`/`K` causing resource-exhaustion DoS (a malicious or buggy planner-emitted request requesting a huge tournament) | Denial of Service | CEL floor only (Minimum=2 for N, presumably Minimum=1 for K), no CEL ceiling — the maxShape rail (`ResolveTidepoolRails`) is the config-resolved, dispatch-admission-time ceiling, exactly mirroring T-56-01-01/T-59-01-01's established discipline; do not add a CEL max (explicitly forbidden by the carried decisions) |
| Cloned/correlated K panel seats producing false-confidence verdicts | Tampering (of the trust signal, not data) | `validateVerifyPanel`'s existing "K>1 seats must not be all byte-identical" rule, reused verbatim (Pitfall 2 above) |
| Sensitive content leaking through the merge Job's graft-material prompt (winner + runner-ups' full artifact content) | Information Disclosure | The existing redaction chokepoint (`internal/harness/redact.String`, already applied by `salvageBoundText` before any salvage-record content is staged) MUST also gate the merge Job's PROMPT construction, not just the salvage record — verify this explicitly in planning, since the merge prompt is a NEW content-assembly path distinct from the salvage record's own write path |
| Budget-cap bypass via a merge-stage retry loop that doesn't route through the standard reservation gate | Elevation of Privilege (of spend) | Any merge-retry design (see Open Question 1) MUST still route through `ReservationStore`/`HasHeadroom`, never a bespoke retry counter that bypasses the existing budget machinery |

## Sources

### Primary (HIGH confidence — direct codebase reads, this session)
- `api/v1alpha3/task_types.go` (full read) — `TidepoolSpec`, `ReduceSpec`, `GenerateFilterRequest`, `TaskSpec` fields
- `internal/controller/tidepool.go` (full read, 1453 lines) — readiness, quorum/judge/filter reduce strategies, winner-carry tail, zero-clear loop routing
- `internal/controller/tidepool_rails.go` (full read) — the three admission gates + `ensureTidepoolGroupReservation`
- `internal/controller/task_controller.go` (targeted full-section reads: Reconcile, `expandConfigDeclaredTidepool`, `gateChecks`/`checkReadinessGates`, `dispatchVerifyPanel`, `buildReduceEnvelopeIn`, `dispatchTidepoolJudge`/`handleTidepoolJudgeCompletion`, `dispatchTidepoolFilter`/`dispatchOneFilterVerifier`/`collectFilterDecisions`/`handleTidepoolFilterCompletion`) — ~1200 lines read of 5315 total
- `internal/controller/verify_panel.go` (full read) — `reduceGateDecisions`, dominance/quorum verdict folding
- `internal/controller/generate_filter_salvage.go` (full read) — `SalvageRecord`, stage-then-prune orchestration
- `internal/controller/hosting_chain.go` (full read) — `triggerGenerateFilterRound`, `ensureRungHostingChain`
- `internal/reporter/materialize.go` (targeted read, `ExpandTidepool`/`WriteRoundPrompt`) — sibling/reduce materialization
- `pkg/dispatch/verify_defaults.go` (full read) — `VerifyPanel`/`ParseVerifyLevelDefaults`/`validateVerifyPanel`
- `pkg/dispatch/generate_filter_defaults.go` (full read) — `GenerateFilterLevelDefault`/`ParseGenerateFilterLevelDefaults`
- `pkg/dispatch/envelope.go` (targeted read) — `EnvelopeIn.Reduce`/`ReduceDispatchContext`, `IsRepoWriteCapable`
- `internal/budget/reservation.go` (full read) — `ReservationStore`, `HasHeadroom`, `ReserveGroup`
- `api/v1alpha3/loop_types.go` (full read) — `LoopPolicy`/`LoopStatus`/`ExitReason`
- `internal/controller/dispatch_helpers.go` (targeted read) — `FanoutDefaults`, `ResolveTidepoolRails`, `resolveVerifyPanelSeats`, `effectiveVerifierConcurrencyCap`, `panelAdmissionInFlight`
- `internal/dispatch/podjob/jobspec.go` (targeted grep) — `EnvelopeSeatSuffix`, `FilterCandidateUID`, `BuildOptions`
- `internal/owner/label.go` (targeted grep) — tidepool/filter-verifier/verify-seat label constants
- `internal/controller/tidepool_schema_test.go` — confirms the existing `"tournament"` enum-rejection test that must flip
- `charts/tide/values.yaml` (targeted read) — `verify.levels.task.panel`, `generateFilter.levels.*` chart config precedent
- `.planning/phases/61-tournament-selection-cost-gated-opt-in/61-CONTEXT.md` — locked decisions D-01..D-15
- `.planning/REQUIREMENTS.md`, `.planning/STATE.md` — FAN-05/FAN-02/FAN-03/FAN-04 requirement text and v1.0.10 binding constraints

### Secondary (MEDIUM confidence — this project's own prior research, cross-referenced against the shipped code above)
- `.planning/research/ARCHITECTURE.md` §(f)/§Scalability Considerations — the single-pre-flight-reservation guidance D-13 implements, the fan-out+reduce pattern table
- `.planning/research/PITFALLS.md` Pitfall 10 (fan-out OOM/run-2b) and Pitfall 11 (judge collusion) — directly applicable, cross-verified against `validateVerifyPanel`'s existing enforcement
- `.planning/research/SUMMARY.md` §Phase 8: Tournament Pattern — sequencing rationale, `N·(1+K)+1` formula origin
- `.planning/notes/sounding-dynamic-orchestration-design.md` — explicitly a precedent, not a locked design (per its own text and per this project's repeated convention of citing it as such); the `[{generate,N},{verify,K},{merge,1}]` archetype and "score → best advances, graft runners-up" framing directly informed Pattern 3 above

### Tertiary (LOW confidence — flagged, not load-bearing)
- The bracket/knockout-beats-round-robin cost-efficiency literature cited in `.planning/research/FEATURES.md`/`SUMMARY.md` (single-WebSearch-pass sourced per that document's own disclosure) — not re-verified this session; irrelevant to this phase's actual design since D-01 already locked the score-seeded (non-elimination) bracket shape, making the literature's specific claim about elimination-round efficiency moot for this implementation

## Metadata

**Confidence breakdown:**
- Standard stack: HIGH — no external dependencies, verified by `go.mod` inspection is unnecessary since nothing new is added
- Architecture (reuse of Phase 56/58/59 machinery): HIGH — every cited function was read in full or in targeted full-section form this session
- Architecture (merge-stage novel design, Pattern 3): MEDIUM — a well-grounded, reuse-heavy proposal, but genuinely unproven; flagged explicitly and logged as Assumption A1
- Pitfalls: HIGH — five of seven pitfalls are this project's own documented, previously-hit defects (Phase 56/57/59 commit history), not generic advice
- Open questions: appropriately left open (merge-retry semantics, K-threading mechanism, role-string choice) — these are genuine plan-time design decisions, not research gaps

**Research date:** 2026-08-04
**Valid until:** 30 days (stable internal codebase; re-verify if Phase 56/58/59 code is touched by an intervening gap-closure plan before Phase 61 planning begins)

## Project Constraints (from CLAUDE.md)

- **GSD Workflow Enforcement:** All file-changing work must route through a GSD command (`/gsd-quick`, `/gsd-debug`, `/gsd-execute-phase`); dash-form commands only, the `/gsd:<cmd>` namespace is dead.
- **`charts/tide/values.yaml` is a FIXED CONTRACT** — the binary catches up to the chart, never the reverse. Any new `tournament:` block must land with corresponding manager-flag parsing in the SAME commit, and `make manifests`/chart-render checks must show zero unexpected diff.
- **API group is `tideproject.k8s`** (never `tide.io`); sole served CRD version is `v1alpha3`.
- **LLM-authored child specs are JSON** (`ChildCRDSpec.Spec` is `runtime.RawExtension`) — the merge Job's emission, if it authors new children, must follow this unmodified.
- **Defect fixes land RED-first** — any gap-closure plan discovered mid-phase must add a regression test reproducing the incident before the fix.
- **Fail-closed defaults on every parse/verdict/registry path** — unknown role, unparseable verdict, or missing envelope resolves to the safe terminal, never a silent success. This applies directly to `collectTournamentDecisions`'s envelope read-back (Pitfall 6) and to the merge Job's own terminal-state classification.
- **Extend existing test tables and files; don't fork them** — `tidepool_schema_test.go`, `tidepool_filter_test.go`-style files are the established precedent; extend, don't duplicate.
- **Prompt-template byte ratchets are STRICT** for the five planner/executor templates only — a new `system_merge.tmpl` (or equivalent) is render-test pinned per the verifier/reduce/shadow-template precedent, NOT byte-ratcheted; but if the FOUR planner templates (`plan_planner.tmpl` etc.) gain a tournament-request emission directive, THAT edit's ratchet must be updated in the same commit.
- **Every new loop-closing path gets ONE live billable proof** on a fresh kind cluster — SC4/D-15 already encode this for the tournament round as a whole; the merge stage specifically, being called out in CONTEXT.md as "a NEW loop-closing path," needs its own assertion coverage within that same live proof, not a separate one.
- **`Go's `-run` filter silently no-ops on zero matches`** — cite exact, grep-confirmed test names in the plan, never assumed names.
- **Never mount host `~/.claude/`** into any dispatch container; **never** hardcode one LLM provider/git host/auth model — none of this phase's design touches those boundaries, but any new Job spec construction must continue routing through `podjob.BuildJobSpec`, never a hand-rolled Job manifest.
- **Don't replace layered Kahn** — the tournament round is materialization (siblings + reduce + merge member), not a new scheduling engine; waves stay derived over the resulting Task graph exactly as every other tidepool shape already works.
