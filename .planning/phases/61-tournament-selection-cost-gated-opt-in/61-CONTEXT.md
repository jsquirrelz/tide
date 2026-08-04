# Phase 61: Tournament Selection (Cost-Gated Opt-In) - Context

**Gathered:** 2026-08-04
**Status:** Ready for planning

<domain>
## Phase Boundary

Tournament selection (FAN-05) — the highest-multiplier fan-out shape (`N·(1+K)+1`: N candidate generators, K verifier verdicts per candidate, +1 merge) — becomes available at all four planner seams as an explicit, cost-gated opt-in that is never a default posture. Four ROADMAP success criteria:

1. A tournament dispatch computes and reserves its full `N·(1+K)+1` budget up front, as one atomic reservation, before ANY bracket Job dispatches.
2. Tournament judging runs as a bracket — O(n) comparisons total, never round-robin (never all-pairs).
3. Tournament is OFF by default everywhere and only activates via explicit opt-in config.
4. A live single-node kind run proves the shape stays within its reserved budget and concurrency ceiling.

Almost all raw machinery exists — the Phase 56 tidepool primitive + rails, Phase 58's K-seat diversity-aware panel + `reduceGateDecisions`, Phase 59's per-candidate verdict filter, deterministic pick, winner-carry, salvage record, config gate, and planner-emitted request precedent. The genuinely new work: the score-seeded bracket + tie-break rules, the graft merge stage (a new role/dispatch), the `N·(1+K)+1` component-sum pre-flight, and the tournament trigger surface (config block + request field + mutual-exclusion validation).

Not in scope: task-seam (executor) tournament, RAG/retrieval over the round-record corpus (future arc), OBS-06 Phoenix provenance queries (Phase 62), multi-provider/CLI-deprecation (Phase 63), panel-per-candidate composition beyond reusing the Phase 58 seat machinery.

</domain>

<decisions>
## Implementation Decisions

### Bracket mechanics & judging
- **D-01: Score-seeded bracket — the judging unit is per-candidate panel verdicts, never head-to-head LLM matches.** Each of N candidates receives K independent verifier verdicts; severity-weighted scores seed a deterministic bracket-structured advance. This matches the `N·(1+K)+1` formula exactly, reuses both proven reduce steps (the ROADMAP dependency line made literal), adds zero new comparative-judge surface, and satisfies SC2: "bracket not round-robin" means comparison count is O(n), never all-pairs. No comparative-judge Jobs exist in this design.
- **D-02: The per-candidate K panel IS Phase 58's seat machinery** — diversity-aware seats (distinct prompts/lenses), fail-closed seat validation, `reduceGateDecisions` severity handling — applied per candidate. K resolves from the seam's panel/seat config. Not K identical clones, not 59's K=1 filter.
- **D-03: Tie-breaks are a deterministic key chain**: severity-weighted score → fewer blockers → fewer total findings → lowest sibling index as the final key. Fully explainable, recorded in the reduce record, zero extra spend. (The roadmap research-flagged tie-break rules as novel — this is the locked answer.)
- **D-04: Eligibility floor + loop routing (59 D-07 carried verbatim).** Only floor-clearing candidates advance. A zero-clear round is a failed verification iteration routed through `ResolveLoopPolicy` for the seam's level — bounded re-generation lap if iterations remain, else `onExhaustion` (requireApproval park / escalate). Never best-score-wins-regardless.

### The '+1' merge stage (graft)
- **D-05: The +1 is a REAL graft merge Job.** A merge-role dispatch receives the winner's artifact plus floor-clearing runner-ups' material and grafts their best ideas onto the winner's base — never a from-scratch rewrite. This is what distinguishes FAN-05 from FAN-04-with-K; the formula's +1 is load-bearing in SC1's reservation. Not pick-only, not an opt-in-within-the-opt-in.
- **D-06: The merged artifact re-enters the seam's ordinary verify loop.** The graft forfeits Phase 59 D-08's verdict-substitution: the merged output is a new artifact the K panels never judged, so it is validated by the standing verify tier (when enabled at that level) with the existing repair/exhaustion loop behind it. Deterministic schema/emission validation always applies. No in-tournament post-merge verdict, no winner-fallback machinery — the reserved shape stays exactly `N·(1+K)+1`.
- **D-07: Graft material = the round record, floor-clearers only.** The merge Job reads the winner's artifact + floor-clearing runner-ups' artifacts + their verdict findings + bracket scores from the Phase 59 salvage-record staging path — the bytes already exist there; no second evidence channel. Bounded; the redaction chokepoint applies. Floor-failing candidates are excluded from graft material.
- **D-08: The salvage record extends to tournament rounds.** One record per tournament in the same RAG-ready format: all N candidates (content + verdicts), bracket scores + tie-break keys applied, and merge provenance (what the graft took from which runner-up). Non-winner branches pruned after staging per 59 D-11. The future RAG arc ingests tournament rounds for free.

### Trigger surface & seam scope
- **D-09: All four planner seams** — plan/phase/milestone/project (59 D-01 parity; the machinery is level-generic). Live billable proof at the plan seam, kind-level coverage for the rest. Task-seam tournament explicitly out of scope.
- **D-10: Both trigger legs, config gates (59 D-02 authority rule carried).** Config-declared AND planner-emitted — a tournament request block analogous to `GenerateFilterRequest` rides the child spec; the per-level operator config gate is enablement, an emitted request only fires where the gate is open, and rails bound everything. Model-initiated spend always sits behind a standing operator grant.
- **D-11: Chart defaults N=3, K=2, `enabled: false` at every level** — mirrors the `generateFilter.levels.*` config style (including the quoted-`"n"` Norway-problem discipline). `N·(1+K)+1` = 10 Jobs at defaults; maxShape/aggregate-cap rails and the up-front reservation still gate every round. CEL floor stays request-side minimum only — no CEL ceiling (T-56-01-01/T-59-01-01 discipline: the rail is config-resolved at admission, never hard-coded CEL max).
- **D-12: Tournament and generate-and-filter are mutually exclusive per seam, enforced loudly.** Both gates open at the same level is a config error that parks at admission (the reject/park posture) — never a silent precedence pick, never a request-level model choice.

### Budget math, reservation lifecycle & live proof
- **D-13: Pre-flight cost = per-role component estimates, one atomic reservation.** Generation priced as a planner dispatch at that level, each verification as a verifier dispatch, merge as a planner-class dispatch: `N·gen + N·K·ver + merge`, reserved as ONE atomic whole-shape reservation against the existing single `ReservationStore` before any Job is created (SC1; the research's per-Job-check-orphans-partial-fan-out warning). No new estimate model, no operator-declared per-stage estimates.
- **D-14: Re-generation laps are fresh rounds with fresh reservations.** A failed round settles + refunds its residual at close; the re-lap pre-flights a NEW full reservation. An unaffordable re-lap refuses before any spend and routes to the sticky budget-halt class — never a partial lap, never carry-over residual accounting, never per-Job headroom dispatch (pure 59 D-16 + D-03 extension).
- **D-15: SC4 live proof = plan seam, BOTH trigger legs, full assertions.** Cheap-tier laps shake out mechanics first (including rails legs: an over-maxShape shape parks, aggregate-cap pressure holds); then live billable proof at the plan seam covering both the config-declared and planner-emitted legs. Assertions: reservation equals the component sum BEFORE the first Job; peak concurrent pods ≤ ceiling; settled spend ≤ reservation; bracket record + graft provenance staged; merged artifact materialized via winner-carry. Fresh single-node kind cluster per the constrained-VM recipe, torn down after. The graft merge is a NEW loop-closing path — the live-billable-proof rule applies to it, hence full asserts not budget-only.

### Carried decisions (locked upstream — do not re-litigate)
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

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` §Phase 61 — goal + SC1–SC4 (up-front reservation; bracket O(n); opt-in; live kind proof).
- `.planning/REQUIREMENTS.md` — FAN-05 (this phase); FAN-02 (the rails every round rides); FAN-03/FAN-04 (the two complete patterns whose reduce steps D-01/D-02 reuse).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (live-billable-proof rule; "wired but never ran the shipped path" defect class; verifier pods count against the concurrency gate; iteration history in traces/artifacts never CRD status).
- `.planning/notes/sounding-dynamic-orchestration-design.md` — the tournament archetype (`[{generate,N},{verify,K},{merge,1}]`, "score → best advances, graft runners-up") — precedent, NOT locked design; D-01..D-08 are the locked reading.
- `.planning/research/ARCHITECTURE.md` §fan-out/tournament — the single-pre-flight-reservation guidance (per-Job checks orphan partial fan-outs) D-13 implements.
- `.planning/research/PITFALLS.md` §tournament cost — the run-2b OOM precedent behind SC4.

### Prior-phase context this phase is bound by
- `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-CONTEXT.md` — tidepool primitive (siblings-as-real-CRs, reduce-as-DAG-node, branch-per-sibling, group failure semantics, D-10 reject/park/hold, D-13 whole-shape reservation).
- `.planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/58-VERIFICATION.md` + `58-06-SUMMARY.md` — the K-seat panel (seat config, fail-closed validation, `reduceGateDecisions`) D-02 applies per candidate.
- `.planning/phases/59-generate-and-filter-at-planner-seams/59-CONTEXT.md` — the closest analog end-to-end: config gate + planner-emitted request authority (D-02), park-never-degrade (D-03), request-as-additive-child-spec-field (D-04), per-candidate verdicts (D-05), deterministic pick (D-06), zero-clear loop routing (D-07), verdict substitution (D-08 — which D-06 here deliberately forfeits post-graft), salvage record + prune (D-09..D-11), atomic round reservation (D-16), both-legs live proof (D-18).
- `.planning/phases/60-executor-rung-migration/60-CONTEXT.md` — the task-seam boundary this phase does NOT cross.

### Code touchpoints — fan-out, reduce & rails
- `api/v1alpha3/task_types.go` — `TidepoolSpec` (N/Reduce/Rung/SiblingOverrides), `ReduceSpec` (`Enum=quorum;judge;filter` — the enum a tournament strategy extends; its doc comment explicitly says tournament is NOT pre-built, grow-per-consumer: this phase grows it), `GenerateFilterRequest` (the request-block precedent D-10 mirrors, incl. the no-CEL-ceiling discipline).
- `internal/controller/tidepool.go` — `dispatchTidepoolReduce`, `pickQuorumWinner`, `stampTidepoolWinner`, `ensureRungWinnerCarried`, `failTidepoolWinnerCarriedNothing`.
- `internal/controller/tidepool_rails.go` — the three independently-diagnosable gates (shape park / wave-cap hold / whole-group reservation) every tournament round rides; NO CLAMPING doctrine in the file header.
- `internal/controller/task_controller.go` — `expandConfigDeclaredTidepool` (config-declared entry point), `handleTidepoolJudgeCompletion` + once-only settlement marker, `buildReduceEnvelopeIn`.
- `internal/budget/reservation.go` — `ReservationStore`/`HasHeadroom` (D-13's single pre-flight gate; the SAME store, never a second counter).
- `internal/reporter/materialize.go` + `cmd/tide-reporter/main.go` — `ExpandTidepool`, winner-carry `--require-children` reporter, the CLI child-channel lift.

### Code touchpoints — verdicts, panel & loop
- `pkg/dispatch/verdict.go` ↔ `cmd/tide-langgraph-verifier/verifier/verdict.py` — shared `GateDecision` schema + golden discipline (D-01's scoring unit).
- `internal/controller/verify_panel.go` + `pkg/dispatch/verify_defaults.go` — Phase 58 seat/panel config validation + `reduceGateDecisions` (D-02 applies per candidate; D-03's weighting draws from its severity vocabulary).
- `internal/controller/dispatch_helpers.go` — `verificationEnabledForLevel` (D-06's re-entry gate), `ResolveProvider`/`resolveImage`/`levelOverrideKey`, the role-labeled in-flight pool accounting.
- `api/v1alpha3/loop_types.go` + `ResolveLoopPolicy` — D-04's zero-clear routing and D-06's post-graft loop.

### Code touchpoints — git, salvage record & chart
- The Phase 59 salvage-record staging chain (`.tide/` run-branch convention → `tide-push` → gitfetch-backed artifacts API) — D-07 reads from it, D-08 extends it.
- `pkg/git/worktree.go` + `pkg/git/integrate.go` — branch surfaces; prune-after-staging (59 D-11) carries.
- `charts/tide/values.yaml` — `generateFilter.levels.*` (quoted-`"n"` discipline) + `fanout:` rails blocks — the config-shape precedents for D-11's tournament block; chart is the FIXED contract.
- `internal/subagent/common/templates/{project,milestone,phase,plan}_planner.tmpl` + `prompt_templates.go` — the emission-directive surface for D-10's request leg (ratchets are STRICT, co-bump same commit).

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **The complete generate-and-filter round machinery (Phase 59)** — config gate, planner-emitted request parse, controller-synthesized round hosting, per-candidate verifier dispatch, deterministic pick, winner-carry, salvage record + prune, atomic round reservation. Tournament is structurally "generate-and-filter with K-wide panels, a bracket-ordered pick, and a graft merge appended" — the deltas are the bracket scoring, the merge stage, and the trigger surface; everything else is proven.
- **Phase 58's seat/panel machinery** — diversity-aware seats + fail-closed validation + severity-aware `reduceGateDecisions` — D-02 applies it per candidate with no new panel mechanism.
- **Rails + ReservationStore** — the three tidepool gates and the single project-wide reservation pool; D-13 is one more component-sum caller, not a new ledger.
- **The judge-reduce dispatch path** (`Strategy: judge` LLM reduce Jobs) — the merge stage's dispatch shape has a working precedent (a billable reduce-side Job through the envelope seam).

### Established Patterns
- Grow-per-consumer: `ReduceSpec`'s comment explicitly reserves tournament for this phase — extend the enum/mechanism now, exactly as anticipated.
- Fail-closed everywhere; deterministic failure dominates LLM approval; unparseable verdicts land on the safe terminal.
- Reject/park/hold — never clamp a declared shape, never silently degrade to a smaller pattern.
- Materialize-then-rederive — a tournament round is materialization; waves stay derived, no runtime DAG mutation.
- Live-billable-proof rule + "wired but never ran the shipped path" defect class — both trigger legs and the graft path need live coverage (D-15).
- Defect fixes land RED-first; extend existing test tables; `make manifests` zero-diff; goldens/ratchets co-bumped.

### Integration Points
- CRD: tournament request block on Plan/Phase/Milestone specs (D-10, `GenerateFilterRequest` analog) + `ReduceSpec.Strategy` growth — v1alpha3 additive, CEL sanity, zero-diff manifests.
- Chart: `tournament.levels.*` gate/defaults block alongside `generateFilter.levels.*` + `fanout:` rails (D-11/D-12) — chart-first, binary catches up.
- Controller: bracket scoring + tie-break chain in the reduce path, merge-stage dispatch + post-merge loop re-entry, mutual-exclusion validation, component-sum pre-flight.
- Templates: planner emission directive for the tournament request (explicit per-emission scope); a merge-role prompt surface (render-test-pinned).
- Reporter/salvage: round-record extension (bracket scores, tie-break keys, graft provenance) on the existing staging chain.

</code_context>

<specifics>
## Specific Ideas

- The user selected the recommended option at every fork — consistent with the established preference for the thorough root-fix-shaped choice (no partial surfaces, loud failures, full live proofs). Any disagreement should surface at the plan checkpoint.
- The load-bearing interpretive move (locked): "bracket (O(n)) not round-robin" constrains the COMPARISON STRUCTURE, not the judging mechanism — the score-seeded deterministic bracket satisfies it with zero comparative-judge Jobs, and the `N·(1+K)+1` formula stays exact. Downstream agents should not reintroduce head-to-head match Jobs.

</specifics>

<deferred>
## Deferred Ideas

- **Task-seam (executor) tournament** — N executors + K verifiers + merge over code diffs; genuinely different beast (code-diff grafting), future arc if ever.
- **RAG/retrieval over the round-record corpus** — carried from Phase 59; tournament rounds now feed the same corpus.
- **Panel-per-candidate composition beyond Phase 58 seat reuse** (custom per-candidate seat sets) — schema must not preclude it; don't pre-build.
- **Collapsible tidepool super-node in the dashboard** — carried again from Phases 56/59; tournament rounds render with the existing hull/badge.
- **Active GC/TTL for round CRs** — ownerRef cascade only, carried from 59 D-17.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` (score 0.6) — carried decision from Phases 56/57/59/60: explicitly deferred in REQUIREMENTS.md Future Requirements; keyword-only match.
- `2026-07-03-signed-commits-verified-badge.md` (score 0.2) — carried decision from Phases 56/57/59/60: GPG scope formally tracked as SIGN-02/03/04 in Future Requirements; folding would re-litigate a locked deferral.

</deferred>

---

*Phase: 61-Tournament Selection (Cost-Gated Opt-In)*
*Context gathered: 2026-08-04*
