# Phase 56: Shared Fan-Out + Reduce Primitive + Cost/OOM Rails - Context

**Gathered:** 2026-07-23
**Status:** Ready for planning

<domain>
## Phase Boundary

The shared N-way fan-out + reduce primitive (FAN-01) plus its cost/OOM rails (FAN-02), landing together in this phase per the never-retrofit binding constraint. One logical node dispatches N sibling Jobs converging on a pluggable reduce step, generalizing the existing `ChildCount` succession-gating — bounded by per-shape `maxShape`, a per-wave aggregate cap, and up-front reservation accounting, proven under load on single-node kind (dogfood run-2b OOM precedent).

This is the milestone's highest-leverage build item: the Phase 57 shadow-pair (N=2 comparative judge) and all three dynamic-workflow patterns — judge panel (FAN-03, Phase 58), generate-and-filter (FAN-04, Phase 59), tournament (FAN-05, Phase 61) — are this same mechanism with different N and reduce strategy.

Not in scope: the specific downstream shapes/policies (FAN-03 quorum config, FAN-04 runner-up salvage, FAN-05 bracket math), the sounding classifier/judge-subagent/ML tiers from the design note, OBS-06 Phoenix provenance queries (Phase 62), pod-kill/short-circuit machinery (OVR-01, Phase 62).

</domain>

<decisions>
## Implementation Decisions

### Shape declaration surface
- **D-01: Shape source is BOTH config and planner.** Per-seam config declares shapes through the house precedence chain (chart → Project spec → per-level, the `ResolveProvider`/`ResolveLoopPolicy` pattern); planners may ALSO emit an optional fan-out block per child CRD. Controller-initiated consumers (Phase 57 shadow-pair) use the same internal mechanism with literal N=2. All sources are bounded by the FAN-02 rails (see D-10).
- **D-02: Siblings are real child CRs, same Kind as the work being fanned** (e.g. N Task siblings under a Plan). No new CRD Kind. Materialized like planner children — waves re-derived over them, so this is materialization, not runtime DAG mutation. A label/field marks tidepool membership (group ID + sibling index) for the reducer, provenance, and dashboard.
- **D-03: The reduce step is itself a DAG node** — one more same-Kind CR with `dependsOn` = all N siblings. The global indegree map handles convergence for free: siblings land in wave W, reduce in W+1; waves stay derived by construction; resumption needs nothing new. Parent succession gates on the reduce CR completing — this IS the `ChildCount` generalization (SC2).

### Reduce step model
- **D-04: Reduce strategy is pluggable with two execution classes.** Deterministic strategies (quorum/dominance/collect) run in-controller — the reduce CR completes without dispatching a billable Job. LLM strategies (merge/judge) dispatch a normal subagent Job through the existing envelope seam. Strategy is a named field on the shape.
- **D-05: Phase 56 ships one strategy of each class** — one deterministic (e.g. quorum-vote over sibling verdicts) + one LLM (merge/judge dispatch). The minimum that proves both execution classes live. Phase 58/59/61's specific policies are NOT pre-built (grow-per-consumer).
- **D-06: Sibling outputs flow through existing channels per the size×locality rule.** Small structured outputs (verdicts, envelope summaries) via the existing envelope/CR path; large artifacts stay where the work lands them (git refs recorded in the sibling's envelope; PVC for same-ns bulk). The reducer receives refs, never blobs — nothing new in etcd.
- **D-07: Branch-per-sibling isolation for committing work.** Each fanned sibling commits to its own git ref (sibling-suffixed branch); the reduce selects/merges and only the winner's ref integrates into the node's real output line. Matches the two-tier git model; gives shadow-pair/tournament comparison artifacts for free.

### Sibling failure semantics
- **D-08: Fan-out group edges are a DISTINCT edge class — all-terminal + minSuccess.** The reduce dispatches when ALL siblings are terminal (Succeeded or Failed) AND successes ≥ the shape's `minSuccess`. Below threshold → the group fails → the parent node fails normally. Ordinary `dependsOn` edges keep the sacred wave-boundary contract untouched (the OVR-01 "new shape, not an amendment" precedent). Shadow-pair sets minSuccess=N; quorum panels tolerate losses.
- **D-09: Infra-retry only; no top-up; group outcome drives halts; stragglers run to completion.**
  - Each sibling keeps standard infra-retry (eviction/transient rerun); a genuinely failed sibling is NOT replaced — N is fixed at materialization, minSuccess absorbs losses, cost stays pre-computable.
  - Under `FailureProfile: conservative`, only GROUP failure (below-minSuccess or failed reduce) raises `ConditionFailureHalt`; tolerated sibling deaths are absorbed (still get conditions/events for visibility).
  - No short-circuit/early-cancel this phase — the reduce always waits for all-terminal; pod-kill machinery belongs to OVR-01 (Phase 62). Short-circuit noted as deferred cost optimization.

### Rails config + breach behavior
- **D-10: NO CLAMPING, ANYWHERE.** (User reframe: "clamping will prevent a plan from being implemented — this is a verification fail/retry scenario.") Three breach behaviors by source/rail:
  - **Planner-emitted shape over the per-shape rail** → fail-closed validation REJECT of the emission, routed through the existing plan-level loop as evaluator feedback ("fan-out requested N=8, ceiling is 5 — re-emit within bounds"); the planner re-emits; `onExhaustion: requireApproval` backstops. The artifact stays planner-authored, never controller-rewritten.
  - **Config-declared shape over the rails** → benign PARK with a loud condition + event (the D-06/`UnsupportedVendor` pattern from Phase 54: operator-recoverable, re-resolves on edit, never silent, never sticky-Failed).
  - **Per-wave aggregate cap breach** → HOLD the whole group with a visible condition until wave capacity frees. Capacity backpressure, not an authoring error — no re-plan, never clamp (clamping to residual capacity would be order-dependent and arbitrary).
- **D-11: The planner IS told the per-shape ceiling.** Planner templates render orchestrator-side with resolved rails in scope — inject the ceiling into the prompt with explicit per-emission scope ("any fan-out block you emit must request N ≤ {maxShape}"), per the Opus-4.8 literal-instruction guidance. Rejection is the backstop, not the norm. The aggregate cap is NOT promised to the planner (it depends on what else shares the derived wave) — it is enforced at dispatch admission regardless of source.
- **D-12: The per-wave aggregate cap counts total fanned sibling Jobs a wave may contain** (admission at group-dispatch time — the hold rail). The Phase-32 `executorConcurrency` pool semaphore remains the independent pod-memory rail beneath it. Two rails, two resources: the cap bounds wave fan-out content (queue depth, etcd churn, cost blowup); the pool bounds simultaneous pods (memory).
- **D-13: Reservation is whole-shape up-front.** At group materialization, reserve N × estimate + reduce in one atomic reservation; settle per sibling as each completes; refund the residual at group close. An over-budget shape is refused before any spend. FAN-05's "precomputed and reserved up front" posture inherits this for free.
- **D-14: Live proof is two-pronged (SC4 + the live-billable-proof rule).**
  1. **Ceiling load prong:** stub subagent image drives a wave to the configured aggregate cap on single-node kind — no OOM, holds engage, deterministic quorum reduce proven — zero API spend.
  2. **Billable prong:** a small real committing generate shape — N=3 siblings each doing real (small) authoring work, committing branch-per-sibling on a fixture repo, converging on an LLM reduce that selects/integrates the winner's ref. Exercises the full write path (branch isolation, winner integration, LLM reduce dispatch, reservation settle) so branch-per-sibling ships proven, not "wired but never ran".
  Note: no kind clusters are currently up (tide-test and dogfood both torn down); stand up fresh per the constrained-VM recipe.

### Vocabulary & dashboard
- **D-15: The fan-out group is a `tidepool`.** Reuses the spec's existing vocabulary ("Tidepool = sub-DAG developed in parallel isolation") — CRD surface like `tidepool`/`tidepoolRef` fields, log lines "tidepool 3/5 siblings terminal". The reduce step is plain **`reduce`** (matches FAN-01 wording and map-reduce vocabulary): `reduce.strategy`, `reduce.minSuccess` under the tidepool block.
- **D-16: Dashboard gets group-badged nodes this phase.** Siblings render as the ordinary nodes they are (free, since they're real CRs), plus a lightweight tidepool affordance driven by the group label: shared visual grouping (hull/tint) + a badge on the reduce node (strategy, minSuccess, sibling tally). No collapsible super-node this phase. The live proof's screenshots double as documentation.

### Claude's Discretion
- Exact CRD field names/layout for the tidepool block, group-membership label keys, and condition/reason strings (follow house patterns; tidepool + reduce vocabulary per D-15).
- Config surface details: chart value names, default ceilings, per-level override shape (mirror the existing `subagent.defaults`/`subagent.levels` block), CEL validation on shape fields.
- Which deterministic and which LLM strategy ship as the one-of-each (D-05), and the reduce CR's spec/prompt synthesis.
- Billable-proof logistics: cluster naming, fixture repo, model tier for cost control (constrained-VM recipe + one-heavy-run-at-a-time discipline apply).
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind pin tests) must be wired into this phase's verification per the standing v1.0.8/v1.0.9 lesson.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` — Phase 56 goal + success criteria SC1–SC4 (derived waves; ChildCount generalization; refuse/park at dispatch; live ceiling run without run-2b OOM).
- `.planning/REQUIREMENTS.md` — FAN-01, FAN-02 (this phase); FAN-03/04/05 + SYS-04 + OVR-03 (scope boundaries the primitive must not pre-build but must not preclude).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (rails-same-phase, live-billable-proof rule, waves-stay-derived, sounding-doc-is-precedent-not-locked).
- `notes/sounding-dynamic-orchestration-design.md` — precedent framing ONLY (shape grammar, cost table, invariants map); its judge-subagent/ML/classifier apparatus is explicitly NOT in scope.
- `notes/five-loop-model.md` — loop vocabulary (the plan-level loop that D-10's reject/retry rides).

### Code touchpoints (primitive)
- `internal/controller/project_controller.go`, `phase_controller.go`, `plan_controller.go` — the `ChildCount`-gated succession sites (Plan 09-08 "Defect B" uniform pattern) that D-03 generalizes.
- `pkg/dispatch/envelope.go` — `ChildCRDSpec` (planner-emitted fan-out block lands here), `EnvelopeOut.ChildCount`, `MaterializeChildCRDs` Kind allowlist.
- `pkg/dag/` — `ComputeWaves` (layered Kahn) + the Phase 24/25 global `depgraph.go` resolver / `computeGlobalIndegree` the reduce-edge class plugs into.
- `internal/controller/failure_halt.go` + Phase 25 wave-boundary sites — where D-08/D-09's group-outcome semantics integrate.
- `api/v1alpha3/` — `project_types.go` (`LevelConfig`/`SubagentConfig` for the config chain), `loop_types.go` (`LoopPolicy` — the plan-loop D-10 rides).

### Code touchpoints (rails)
- `internal/pool/pool.go` — POOL-01 semaphores (the independent pod-concurrency rail under D-12).
- `internal/controller/budget_blocked.go`, `internal/systemloop/eval_budget.go` — reservation/settle/refund accounting D-13 extends (Phase 55 sticky EvalBudgetHalt precedent).
- `internal/config/config.go` — `executorConcurrency` resolution (config-surface precedent for the cap).
- Phase 54's D-06 `UnsupportedVendor` park pattern — the config-breach park shape (condition + event, re-resolve on edit).
- `internal/subagent/common/templates/*.tmpl` — planner templates that gain the ceiling injection (D-11) and the optional fan-out emission directive.

### Dashboard
- `dashboard/web/` GlobalExecutionDAGView (Phase 26 D-07) — the React Flow view gaining group-badged tidepool rendering (D-16); `make verify-dashboard-freshness` gate applies.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- `ChildCount`-gated succession (uniform across project/phase/plan controllers) — the exact pattern D-03 generalizes; parent gating moves from "count children" to "reduce CR terminal".
- Global indegree/depgraph machinery (Phase 24/25) — convergence comes free once the reduce is a materialized node with sibling edges; resumption = re-derive, unchanged.
- Reservation accounting + sticky budget-halt classes (SYS-04/Phase 55) — D-13's atomic group reservation extends reserve/settle/refund, not a new ledger.
- `pool.Pool` semaphores — untouched; remain the pod-memory rail beneath the new aggregate cap.
- Precedence-chain resolvers (`ResolveProvider`/`resolveImage`/`ResolveLoopPolicy`) — the shape/rails config chain copies this house pattern.
- Phase 49 verdict schema — sibling verdict outputs the deterministic quorum strategy consumes.
- Stub subagent image + kind Layer B harness — the zero-spend ceiling prong (D-14.1).

### Established Patterns
- Materialize-then-rederive (planner children → `MaterializeChildCRDs` → waves re-derived) — fan-out rides this, satisfying "no runtime DAG mutation" by construction.
- Fail-closed verdict/emission handling + plan-level loop (`maxIterations:1` re-plan) — D-10's reject/retry is this loop with rail-violation feedback, not new machinery.
- D-06 benign-park with explicit condition (Phase 54) — the config-breach behavior.
- Two-tier git model (agent identity in pod; `tide-push` keeps remote creds) — branch-per-sibling extends it without new credential surface.
- Live-proof rule: every new loop-closing path gets a billable run attached to verification (Phase 51/52/53/55 precedent) — D-14.2.

### Integration Points
- CRD schema: additive optional tidepool/reduce fields on v1alpha3 (no version bump; `make manifests` zero-diff discipline; CEL for shape sanity).
- Chart: `charts/tide/values.yaml` gains rails + shape defaults (FIXED contract — chart-first, binary catches up); manager Deployment env → `cmd/manager/env.go`.
- Planner templates: ceiling injection + optional fan-out emission block (explicit per-emission scope), goldens + byte ratchets co-bumped same commit.
- Dashboard: group label → React Flow badge/hull; screenshot capture per house practice.

</code_context>

<specifics>
## Specific Ideas

- User reframe that locked D-10: "My fear is that clamping will prevent a plan from being implemented. This actually feels like a verification fail/retry scenario." — over-asks are quality failures the loop fixes, never silent controller rewrites.
- User confirmed the planner must be told the per-shape ceiling in its prompt (D-11) — asked "Will the planner be aware of the ceiling?" before locking breach behavior.
- Vocabulary: "tidepool" deliberately reuses the spec's existing term rather than coining new metaphor; "reduce" stays plain per FAN-01's own wording.

</specifics>

<deferred>
## Deferred Ideas

- **Short-circuit + straggler cancellation** — early reduce decision (quorum mathematically reached) killing in-flight siblings and refunding unspent reservation. Deferred: pod-kill + refund machinery is OVR-01 territory (Phase 62); revisit as a cost optimization once cull exists.
- **Collapsible tidepool super-node in the dashboard** — expandable group rendering for large N; a UI-phase-worthy effort if wide shapes become common.
- **Top-up/replacement siblings** — re-dispatching to restore N after a genuine failure; rejected this phase (runtime shape growth, open-ended cost) but could pair with future adaptive shapes.
- **Per-sibling Task-loop iteration inside a tidepool** — running the full verification-driven repair loop per sibling before it counts as failed; cost multiplies iterations × N, needs its own budget story.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` — explicitly deferred in REQUIREMENTS.md Future Requirements; keyword-only match, no bearing on the fan-out primitive.
- `2026-07-03-signed-commits-verified-badge.md` — GPG scope (SIGN-02/03/04), Future Requirements; weak match.

</deferred>

---

*Phase: 56-Shared Fan-Out + Reduce Primitive + Cost/OOM Rails*
*Context gathered: 2026-07-23*
