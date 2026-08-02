# Phase 59: Generate-and-Filter at Planner Seams - Context

**Gathered:** 2026-08-01
**Status:** Ready for planning

<domain>
## Phase Boundary

Generate-and-filter at planner seams (FAN-04): all four planner seams (plan/phase/milestone/project) can dispatch N candidate planners in parallel as rung tidepool siblings (branch-per-sibling), **filter** them with N independent per-candidate verifier verdicts on the shared Phase-49 `GateDecision` schema, deterministically **pick** the winner, and materialize only the winner's children through the proven 57-19/22/23 winner-carry path — with a durable salvage record of the whole round and everything bounded by the Phase-56 rails.

Most of the raw machinery already exists: the `TidepoolSpec.Rung` planner fan-out, `SiblingOverrides`, branch-per-sibling isolation, `resolveRungWinnerParent` (all four levels), and the winner-carry reporter — so SC1 ("DAG not multiplied by N") is largely structural today. The genuinely new work is: a **production trigger surface** (per-level config gate + planner-emitted request), **verdict-schema judging** (replacing this pattern's reliance on the thin `{"winner"}` no-tools judge), the **salvage record** (SC2), and **controller-synthesized round hosting** (the shadow-pair fixtures hand-applied theirs).

Not in scope: FAN-05 tournament (Phase 61), panel-per-candidate composition (deferred opt-in), RAG/memory retrieval over the salvage corpus (future arc), OBS-06 Phoenix provenance queries (Phase 62), the executor rung (Phase 60).

</domain>

<decisions>
## Implementation Decisions

### Seam scope & trigger surface
- **D-01: All four planner seams this phase** — plan/phase/milestone/project. The machinery is level-generic (`Rung` enum + `resolveRungWinnerParent`; the 57.1 ladder proved every rung live). Live billable proof at the plan seam; kind-level coverage for the rest.
- **D-02: Shape source is config + planner-emitted, but CONFIG GATES.** Extends Phase 56 D-01's both-sources posture with an authority rule: the per-level operator config is an enablement gate; a planner-emitted request only fires where the gate is open, and is then bounded by rails. Model-initiated spend always has a standing operator grant (the verify tier's posture-gate analogy).
- **D-03: Can't-afford → park/hold, NEVER degrade.** Existing D-10 postures unchanged: config-declared over rails → loud PARK; aggregate-cap pressure → HOLD until capacity frees; budget refusal → the sticky budget-halt class. The seam never silently falls back to a single planner.
- **D-04: The planner-emitted request lives as a small additive optional field in the child's spec** (Plan/Phase/Milestone specs — e.g. a `generateFilter`/`n` request block, NOT the full tidepool block), emitted inside `ChildCRDSpec.Spec` JSON per the existing tidepool-in-child-Task precedent. No new wire surface; CRD admission validates it; the config gate + rails check at dispatch time. Internal tidepool mechanics stay TaskSpec-only (OQ-2 preserved).

### Judging — filter, then pick
- **D-05: Filter = N independent per-candidate verdicts.** Each candidate gets its own `GateDecision` from a verifier-role dispatch, judged BLIND against the seam's spec (no anchoring). Reuses the verify tier + `ClassifyVerdict` + the OBS-04 findings chain. K=1 verifier per candidate this phase; panel-per-candidate composition is deferred (schema must not preclude it, grow-per-consumer says don't pre-build).
- **D-06: Pick = deterministic severity-weighted findings score among floor-clearing candidates** (blocker ≫ major ≫ minor, the Phase 52 weighting family); ties break to lowest sibling index. Explainable in the reduce record. Consequence: this pattern's reduce is fully deterministic in-controller once verdicts exist — NO LLM judge Job (the round reserves zero judge spend).
- **D-07: Zero floor-clearers routes through the level's loop.** A zero-clear round is a failed verification iteration: `ResolveLoopPolicy` for that level decides — a bounded re-generation lap (fresh N candidates, evaluator findings fed back as evidence) if iterations remain, else `onExhaustion` (requireApproval park / VerifyHalt escalate). No new machinery.
- **D-08: The winner's filter verdict SUBSTITUTES for the seam's verification iteration.** It records through the same loop machinery (`LastEvaluation`, findings chain); no second identical dispatch on the same artifact. Holds regardless of whether the level's verify tier is separately enabled.

### Runner-up salvage (SC2)
- **D-09: Minimal durable RAG-ready record now; retrieval deferred.** User reframe: making losing candidates *useful later* belongs to a future project-wide memory/RAG capability. This phase ships only the durable raw record — one structured per-round file staged on the run branch via git-as-artifact-store (the `.tide/` staging convention), deliberately formatted so a future RAG layer can ingest it as a corpus. No retrieval, no indexing, no new surfacing.
- **D-10: All N candidates are recorded, winner included** — per-candidate branch ref, `GateDecision` + findings, emitted `ChildCRDSpec`s, pick-rule score, and the committed planning-artifact content. The round record is complete and comparable (winner-vs-losers is the interesting future signal); marginal cost near zero since the bytes already exist.
- **D-11: The record is self-contained; non-winner branches are PRUNED after it stages** — deleted via the existing `tide-push` credential surface. No `tide/wt-<uid>` litter accumulates on the operator's repo; nothing is lost because the record carries the content.
- **D-12: Surfacing = existing artifacts API only.** The record is reachable through the gitfetch-backed artifacts API + existing dashboard artifact browsing; the Phase 56 tidepool badge already marks the reduce node. Zero new UI this phase.

### Diversity, N & posture
- **D-13: Clones OK; diversity optional.** Default is N samples of the one strong planner config — for GENERATION, independent samples are genuinely valuable (Phase 58's "not K clones" rationale is a refutation property and does not transfer). `SiblingOverrides` already lets an operator add per-candidate model diversity when wanted.
- **D-14: Default N=3** when enabled (the Phase 56 billable proof's proven shape); CEL floor stays 2; bounded by `maxShape`.
- **D-15: Opt-in everywhere.** OFF by default at all four levels, fresh installs included. The verify tier's sticky install-ON precedent was a safety-default justification; this is a quality/cost multiplier — closer to FAN-05's "never a default posture" family.

### Mechanics & accounting
- **D-16: One atomic round reservation** — N×planner + N×verifier estimates reserved up-front at admission (no judge Job to reserve); settle per dispatch, refund the residual at round close. An unaffordable round is refused before ANY spend, never stranded mid-round (pure Phase 56 D-13 extension). Filter verifier pods count against the Phase-32 concurrency gate (standing binding constraint, carried forward).
- **D-17: Round hosting is controller-synthesized, ownerRef-cascade lifecycle, fully visible.** The round's CRs (rung siblings + reduce + any hosting structure) are owned by the seam's CR and live until it is deleted — the same lifecycle as every CR today, no new GC machinery. They render as ordinary nodes with the existing Phase 56 tidepool hull/badge; kubectl-inspectable. Active GC/TTL deferred.
- **D-18: BOTH trigger legs get live billable proofs at the plan seam** — one lap for a config-declared round (N=3 → filter → pick → winner-carry → salvage staged → prune proven) AND one where a REAL parent planner emits the fan-out request (the emission directive + validation is exactly the "wired but never ran the shipped path" risk). Cheap-tier laps shake out mechanics first, per D-07/Phase-57 discipline.

### Claude's Discretion
- Exact field names/shape for the per-level config block and the child-spec `generateFilter` request; whether the deterministic filter-then-pick lands as a new `ReduceSpec.Strategy` value or a sibling mechanism (follow house patterns; CEL sanity).
- Salvage record schema, path naming under the `.tide/` staging convention, and size discipline (redaction chokepoint applies if any envelope content flows through).
- Filter-verifier evidence surface — follow the 57-22 precedent: read each candidate's REAL product from the channel it used (envelope `ChildCRDs` and/or its `tide/wt-<uid>` branch).
- Hosting-structure synthesis mechanics (how the controller creates the round under each seam kind), condition/reason vocabulary (tide metaphor where natural), event strings.
- Fixture design, cluster naming, cheap-tier model choice for the proof laps (constrained-VM recipe + one-heavy-run-at-a-time discipline apply; no kind clusters are currently up).
- Planner-template emission directive wording (explicit per-emission scope per the Opus literal-instruction guidance); goldens + byte ratchets co-bumped in the same commit.
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into this phase's verification per the standing v1.0.8/v1.0.9 lesson.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` — Phase 59 goal + SC1–SC3 (winner-only materialization; runner-up recorded; FAN-02 rails bound the shape).
- `.planning/REQUIREMENTS.md` — FAN-04 (this phase); FAN-02 (the rails it must ride); FAN-03 (Phase 58, the panel this must not duplicate); FAN-05 (Phase 61 boundary — tournament must not be pre-built).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (live-billable-proof rule; "wired but never ran the shipped path" defect class; verifier pods count against the concurrency gate; iteration history in traces/artifacts never CRD status).

### Prior-phase context this phase is bound by
- `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-CONTEXT.md` — D-01 (both shape sources), D-02/D-03 (siblings are real CRs; reduce is a DAG node), D-07 (branch-per-sibling), D-08/D-09 (group failure semantics), D-10 (reject/park/hold, never clamp), D-13 (whole-shape reservation), D-15/D-16 (tidepool vocabulary + dashboard affordance).
- `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-CONTEXT.md` — D-01 (SiblingOverrides scope fence), D-13 (re-emit loop for emission misses), the winner-carry arc this phase productionizes.
- `.planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/58-VERIFICATION.md` + `58-06-SUMMARY.md` — the panel precedent (seat config, fail-closed validation, `reduceGateDecisions` severity handling) whose composition D-05 defers.

### Code touchpoints — fan-out, reduce & winner-carry
- `api/v1alpha3/task_types.go` — `TidepoolSpec` (N/Reduce/Rung/SiblingOverrides, immutability CEL, the deliberate no-CEL-ceiling note), `DispatchOverride`, materialized `Rung`.
- `internal/controller/tidepool.go` — `dispatchTidepoolReduce` (quorum/judge split), `pickQuorumWinner`, `stampTidepoolWinner`, `ensureRungWinnerCarried`, `resolveRungWinnerParent` (all-four-level walk), `failTidepoolWinnerCarriedNothing`.
- `internal/controller/task_controller.go` — `expandConfigDeclaredTidepool` (the config-declared entry point D-02's gate extends), `handleTidepoolJudgeCompletion` + once-only settlement marker, `buildReduceEnvelopeIn`.
- `internal/controller/tidepool_rails.go` — `ResolveTidepoolRails` (maxShape/aggregateCap resolution + shape gate).
- `internal/reporter/materialize.go` — `ExpandTidepool`, `MaterializeChildCRDs`, `ChildrenAlreadyMaterialized` (the 57-23 `--winner-carry` skip); `cmd/tide-reporter/main.go` — the winner-carry `--require-children` reporter + the CLI child-channel lift (260729-lge).
- `pkg/dispatch/envelope.go` + `pkg/dispatch/childcrd.go` — `ChildCRDSpec` (D-04's request rides `Spec` RawExtension), `EnvelopeOut.ChildCRDs`, the planner-emitted tidepool-block parse precedent (`envelope_test.go`).

### Code touchpoints — verdicts, verify tier & loop
- `pkg/dispatch/verdict.go` ↔ `cmd/tide-langgraph-verifier/verifier/verdict.py` — the shared `GateDecision` schema (D-05's filter unit) + shared golden fixture discipline.
- `internal/controller/verify_panel.go` + `pkg/dispatch/verify_defaults.go` — Phase 58's seat/panel config validation + `reduceGateDecisions` (severity/dominance handling D-06's weighting can draw from).
- `internal/controller/dispatch_helpers.go` — `verificationEnabledForLevel`, `ResolveProvider`/`resolveImage`, `levelOverrideKey` (levels keyed by artifact PRODUCED — the recurring misread).
- `api/v1alpha3/loop_types.go` + `ResolveLoopPolicy` — the loop contract D-07/D-08 record through.
- `internal/systemloop/` shadow-floor evidence path (57-22 `siblingChildEvidence` + `Deps.SiblingOut`) — the read-the-real-product-from-its-channel precedent for filter evidence.

### Code touchpoints — git, salvage & chart
- `pkg/git/worktree.go` (`tide/wt-<uid>` naming) + `pkg/git/integrate.go` (`succeededTaskBranches` rung-winner exclusion) — the branch surfaces D-11 prunes.
- The OBS-04 run-branch staging chain (`tide-push` task-findings staging → gitfetch-backed artifacts API) — D-09's salvage record rides this path.
- `charts/tide/values.yaml` — the `fanout:` rails block + the Phase 58 `subagent.verify.levels.task.panel` block (the config-shape precedents; chart is the FIXED contract, binary catches up).
- `internal/subagent/common/templates/{project,milestone,phase,plan}_planner.tmpl` + `prompt_templates.go` — the emission-directive surface for D-04 (ratchets are STRICT).

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **The winner-carry chain is proven end-to-end** (57-19/22/23 + the deterministic kind `shadow_winner_carry_test.go` + the 57-15 lap-5 live proof) — winner-only materialization at planner seams is existing, tested behavior; this phase productionizes its trigger, not its mechanics.
- **Rung tidepool machinery** — `TidepoolSpec.Rung` dispatches every sibling as a planner at the named level; `SiblingOverrides` covers optional per-candidate diversity (D-13) with zero new schema.
- **Verify tier + `ClassifyVerdict` + OBS-04 findings chain** — D-05's filter is N ordinary verifier dispatches; verdict classification, findings persistence, and the fail-closed doctrine all exist.
- **`reduceGateDecisions`** (Phase 58) — severity-aware K→1 fold logic D-06's weighted pick can draw from (different fold, same severity vocabulary).
- **Rails + ReservationStore** — `ResolveTidepoolRails`, the shape gate, atomic group reservation (D-16 extends, not new ledger).
- **Git-as-artifact-store staging** — the `.tide/` run-branch convention + artifacts API give D-09's salvage record a fully-built persistence + read path.

### Established Patterns
- Materialize-then-rederive (waves stay derived; a round is materialization, never runtime DAG mutation).
- Fail-closed everywhere — verdicts, terminal reasons, config parsing; zero-clear rounds and unparseable verdicts must land on the safe terminal.
- Reject-never-clamp / benign-park / hold (Phase 56 D-10) — D-03 inherits all three postures unchanged.
- Grow-per-consumer — build FAN-04's needs only; do not pre-build tournament brackets or panel composition.
- Live-billable-proof rule — every new loop-closing path gets a real run attached to verification (D-18 applies it twice).
- Defect fixes land RED-first; extend existing test tables, don't fork.

### Integration Points
- CRD: additive optional request field on Plan/Phase/Milestone specs (D-04) — v1alpha3, `make manifests` zero-diff discipline, CEL sanity.
- Chart: per-level generate-filter gate + defaults block (D-02/D-14/D-15) alongside the existing `fanout:` rails — FIXED contract, chart-first.
- Planner templates: emission directive for the request block (explicit per-emission scope), goldens + ratchets co-bumped same commit.
- Reporter/controller: round synthesis (D-17), salvage staging + branch prune (D-09/D-11) extend the winner-carry completion path.

</code_context>

<specifics>
## Specific Ideas

- **The salvage reframe (user, locked):** *"I'm wondering if this makes more sense to defer as part of project-wide memory accessible RAG."* — resolved as: this phase ships only the minimal durable raw record in a deliberately RAG-ingestable format; the retrieval/memory system is a future capability that consumes the corpus this phase quietly starts accumulating. Confirmed verbatim: "minimal durable salvage record now, RAG-ready format, defer retrieval."
- The user consistently chose the recommended thorough option at every other fork — full four-seam scope, park-never-degrade, both-legs-live proofs — matching the established "no partial surface" posture.

</specifics>

<deferred>
## Deferred Ideas

- **Project-wide memory / RAG over the salvage corpus** — retrieval, indexing, planning-informed-by-losing-candidates (user-raised this discussion). Own phase/milestone; the salvage record format must stay ingestion-friendly so this arc needs no re-migration.
- **Panel-per-candidate filter composition** (K-seat Phase 58 panel × N candidates) — future opt-in; schema must not preclude it.
- **Active GC/TTL for round CRs** — ownerRef cascade only this phase; revisit if etcd pressure or DAG clutter appears (possibly alongside OVR-01 cull machinery).
- **Collapsible tidepool super-node in the dashboard** — carried again from Phase 56's deferred list; rounds render visible/uncollapsed this phase.
- **Branch-hygiene/TTL policy for ordinary (non-round) task branches** — D-11 prunes only generate-filter non-winners; a general repo-hygiene policy remains unowned.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` — carried decision from Phases 56/57: explicitly deferred in REQUIREMENTS.md Future Requirements; keyword-only match.
- `2026-07-03-signed-commits-verified-badge.md` — carried decision from Phases 56/57: GPG scope (SIGN-02/03/04), Future Requirements; weak match.

</deferred>

---

*Phase: 59-Generate-and-Filter at Planner Seams*
*Context gathered: 2026-08-01*
