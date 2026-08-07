# Phase 62: Oversight Command Surface + Full-Loop Observability Provenance - Context

**Gathered:** 2026-08-06
**Status:** Ready for planning

<domain>
## Phase Boundary

The human's three Oversight functions — culling, goal revision, budget allocation — get first-class verbs at the boundaries that already exist, as declarative spec edits with `tide` CLI sugar (evidence informs, the human decides; no adaptive gate machinery), and every loop/fan-out shape shipped this milestone becomes Phoenix-queryable on the existing `loop.*`/`evaluation.*` conventions. Requirements OVR-01..05 + OBS-06; six ROADMAP success criteria:

1. `tide cull <node>`: declarative superseded marker → transitive dependents in the global execution DAG eagerly marked Culled (a new human-decided terminal reason reusing the strict-profile failure contract's shape — the wave-boundary contract is NOT amended), in-flight pods killed, siblings/non-dependents flow, allocated-minus-spent refunds to the parent envelope.
2. `tide rescope <node>`: goal edit + human-named blast radius → dispatch holds under the node, that level's planner re-runs on the new text, re-planned artifacts park at the descent gate UNCONDITIONALLY.
3. Optional per-Milestone/Phase budget envelopes enforced at dispatch time; breach parks exactly that subtree (scoped BudgetExhausted mirroring the project-wide halt class); `tide budget set`/`move` reallocate; unset children draw from the nearest ancestor's residual.
4. `LoopPolicy.Autonomy` + `LoopPolicy.EvaluatorRef` REMOVED (Go↔Python envelope golden co-bumped) — autonomy stays derived from gate + escalation config, never stored.
5. All three verbs proven on a live cluster run (mid-flight cull that kills+refunds; rescope whose re-plan parks; envelope breach that parks only its subtree).
6. System-loop promotions, fan-out sibling groups, and Oversight command decisions queryable in Phoenix on existing conventions, no bespoke instrumentation.

Not in scope: freeze/thaw and protectedPaths (deliberately seeded, not built — `.planning/seeds/`), dashboard mutation endpoints (see D-13), any adaptive/auto-adjusting gate machinery (rejected by the reframe), the run-branch decision diary (recorded-not-adopted; no consumer), multi-provider/CLI-deprecation (Phase 63).

</domain>

<decisions>
## Implementation Decisions

### Rescope semantics
- **D-01: Supersede on approval.** Old children under the rescoped node stay held (visible, inert) while the re-plan parks at the descent gate; APPROVING the re-planned artifact atomically marks the old subtree Culled (reusing the cull cascade + refund machinery internally) and materializes the new children. Nothing is destroyed before the human approves the replacement; rejecting/abandoning the re-plan leaves the old subtree intact (held). REJECTED: cull-at-rescope-time (destroys before the replacement exists); planner-diffs-and-adopts (machinery choosing the effective blast radius — the evidence-decided drift class).
- **D-02: Kill now.** In-flight pods under a rescoped node are killed immediately, same posture as cull — the human just declared the premise invalid; running pods are the run-2 money-burning moment. The design note's open kill-vs-drain question for rescope is closed: kill. No --drain flag in v1.
- **D-03: Goal text lives in the ARTIFACT; the spec carries only a thin rescope marker.** Operator override of the requirement's letter ("think concepts, not words"): goal text at every level below Project already lives in the parent-authored artifact (MILESTONE.md section, phase brief, PLAN.md) that the re-run planner reads — a post-rescope spec text field would create a second source of truth (the dead-config-that-can-disagree class this same phase removes with Autonomy). The spec gets a small declarative rescope field (revision/generation + human-named radius) that the controller watches to trigger hold → kill → re-plan → park. OVR-04's letter narrows to "the rescope MARKER is a spec field"; its concept (declarative command model, no imperative decision log) holds fully.
- **D-04: The CLI carries the edit.** `tide rescope <node> --goal-file <edited.md>` (and/or opening $EDITOR on the current artifact section) writes the edited artifact through the existing staging/push path AND sets the spec marker in one verb invocation. One command, atomic intent, no git knowledge required. Human-edits-git-then-triggers is not the v1 flow.
- **D-05: Rescopable levels = Project through Plan** (every planner-parent level; project rescope edits OutcomePrompt with a named radius). Tasks are NOT rescopable — a Task has no planner beneath it; a bad task spec is fixed by rescoping its Plan.

### Cull semantics
- **D-06: Irreversible terminal.** Culled is terminal like Failed; marker removal once set is rejected (CEL immutability) or ignored by the controller. The cascade killed pods and refunded budget — not reconstructible. Wrong-cull recovery = rescope the parent (re-plans a fresh subtree through the gate).
- **D-07: All four child levels cullable** (Milestone/Phase/Plan/Task) — the depgraph cascade machinery is level-generic. Project-level cull stays `tide cancel` (delete), which already exists.
- **D-08: Succeeded nodes ARE cullable — retroactive supersede.** The node gets the Culled/Superseded marker (Succeeded history stays visible in status), the eager cascade kills + culls transitive dependents, refund is naturally ~0 for the node itself but real for never-dispatched dependents. This is the "bad output already consumed downstream" moment the verb exists for.
- **D-09: CLI addressing = kind/name argument for all three verbs**: `tide cull phase/23-foo`, `tide rescope milestone/7-bar`, `tide budget set phase/23-foo --amount ...`. kubectl-familiar, unambiguous, one grammar; namespace via the existing -n/--namespace flag. No discovery magic, no bare-name kind inference.

### Budget envelopes
- **D-10: Reserve/settle against the SAME ReservationStore.** Envelope enforcement at dispatch rides the existing reserve→settle discipline: a dispatch must fit settled + reserved within the subtree's envelope; reservations settle to actuals; refunds release. One accounting mechanism, no second ledger; fan-out whole-shape reservations (Phase 56/61) compose for free. Settled-only comparison REJECTED (reintroduces the run-1 overshoot class).
- **D-11: `tide budget move` = decrease-then-increase ordered patches.** Envelopes are node-local spec fields on Milestone/Phase CRs (requirement-literal; no central Project-spec map, no annotation intent-queue). Move validates remaining ≥ amount, shrinks --from first, then grows --to; a crash between patches leaves total allocation SMALLER — fail-safe, never over-allocates; the CLI reports exactly what landed.
- **D-12a: Breach park is sticky + explicit resume.** Raising the envelope (`budget set`/`move`) is necessary but not sufficient — the human runs `tide resume` against the parked node to lift the scoped BudgetExhausted, mirroring BillingHalt/EvalBudgetHalt exactly (including the resume time-fence machinery). No auto-clear on headroom.
- **D-12b: Envelopes are independent CEILINGS; overcommit is fine.** Children's envelopes may sum past the parent's or the project cap — every dispatch checks the FULL chain (own envelope, each set ancestor's, project cap) and the tightest binds first. No cross-object sum validation (can't live in CEL, races with concurrent edits, forces the full-partition accounting the design rejected).

### Dashboard + proof
- **D-13: Dashboard = display + copy-command; mutations stay CLI-only.** The dashboard SHOWS oversight state (Culled subtrees, rescope holds/parks, envelope gauges + breach parks) and offers copy-the-exact-CLI-command affordances per node. The DASH-05 GET-only executable invariant (`cmd/dashboard/router_test.go`) is preserved; real dashboard mutation actions land only with a dashboard auth story, future phase. ROADMAP's "dashboard sugar" is satisfied as display+affordance, not endpoints.
- **D-14: OVR-05 proof = stub subagents on a live kind cluster.** The three verbs are control-plane machinery — kill/cascade/refund/hold/park need real pods and a real cluster, not real LLM output. Stub subagents give in-flight pods to kill and a planner re-run that parks. The live-billable rule targets loop-closing dispatch paths, which these verbs are not. (Operator explicitly chose full-stub over a billable rescope leg.)
- **D-15: OBS-06 acceptance = deterministic span tests + one live Phoenix leg.** Span-emission tests pin the attributes (loop.*/evaluation.* conventions extended to promotions, sibling groups, oversight events); a documented Phoenix query recipe is verified once against a live Phoenix fed by the SAME kind cluster as the OVR-05 proof run (spans emit regardless of stub-vs-real models). v1.0.8 PROOF-01 precedent. Note: `internal/systemloop` emits ZERO spans today — System-promotion provenance is new emission, not just queries.
- **D-16: Oversight decisions are recorded as SPANS, nothing else.** Each oversight event (cull reconciled, rescope triggered, breach parked, resume) emits a span on the project trace populating the defined-but-empty `human_intervention` attribute + loop.* context (node, verb, refund amount for cull). Phoenix-queryable per OBS-06; nothing stored in etcd or the run branch, so OVR-04's no-decision-log holds — traces are observability, not state (nothing reconciles from them). The reframe note's JSONL diary stays recorded-not-adopted (still no consumer).

### Carried decisions (locked upstream — do not re-litigate)
- Declarative command model: spec fields + CLI patch-sugar, no stored decision log, no imperative verb queue (OVR-04, design note).
- Cull = eager cascade via the global execution DAG + kill-now + refund, a NEW terminal reason reusing the strict-profile failure contract's shape — wave-boundary contract untouched (OVR-01).
- Rescope re-plan parks at the descent gate UNCONDITIONALLY — never gate-config-dependent (OVR-02).
- Budget envelopes are sparse/optional per Milestone/Phase; breach parks only its subtree; unset children draw from nearest ancestor's residual; refund = allocated-minus-spent to parent envelope (OVR-03; child allocation is a claim against the parent's residual — implied by the refund definition).
- `Autonomy` + `EvaluatorRef` removal with Go↔Python envelope golden co-bump, the practiced pattern (OVR-04; EvaluatorRef is threaded into envelopes today — strip both sides).
- v1 verbs are exactly approve/cull/rescope/budget; freeze-thaw + protectedPaths stay seeded (design note).
- Evidence informs, the human decides; no adaptive gate machinery ever (reframe note).
- Iteration history in traces/artifacts, never CRD status; fail-closed everywhere; reject/park/hold never clamp.
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into this phase's verification; `make test-int` cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form, never Ginkgo-SUCCESS-only.
- Chart is the FIXED contract; `make manifests` zero-diff; goldens/ratchets co-bumped same commit; defect fixes land RED-first.

### Claude's Discretion
- Exact spec field names/shapes for the cull marker, rescope marker (revision + radius), and budget envelope; which CRD conditions/reasons carry the new states (tide metaphor where natural — e.g. the Culled terminal vocabulary).
- Which controller owns envelope enforcement and cascade marking (design note left open); how the eager cascade walks the depgraph (globalDependentsMapper exists).
- Refund arithmetic edge cases (nodes with no envelope in the chain; partially-settled reservations at kill time).
- CLI flag details beyond the locked grammar (`--goal-file` vs $EDITOR ergonomics, confirmation prompts for destructive verbs — cull should probably echo the cascade scope like `tide cancel --dry-run` does).
- Span attribute naming within the existing loop.*/evaluation.*/human_intervention families; sibling-group provenance shape (fan-out groups already share loop context — research what Phoenix needs for a group query); promotion span placement in `internal/systemloop`.
- Units/currency representation for envelopes (project precedent: cents internally, USD display; `describe_budget` integration).
- Fixture design, cluster naming, stub-subagent wiring for the proof run (constrained-VM recipe: one heavy run at a time, fresh kind cluster, torn down after).
- Whether rescope-of-Project (OutcomePrompt edit) shares the same marker mechanics or a Project-spec variant.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Governing design notes (the phase's constitution)
- `.planning/notes/oversight-command-surface-design.md` — THE design: four verbs, declarative command model, cull/rescope/budget semantics, rejected alternatives, deliberately-open planning questions (several closed by D-01..D-16 above).
- `.planning/notes/oversight-reframe-2026-07-22.md` — the reframe that produced this phase: evidence-informs-human-decides doctrine, Autonomy/EvaluatorRef removal derivation, the minimal-record fallback (recorded-NOT-adopted), the drift-pattern audit.
- `.planning/notes/five-loop-model.md` — the five-loop frame; Oversight = the human's ring.

### Milestone & requirements
- `.planning/ROADMAP.md` §Phase 62 — goal + SC1–SC6.
- `.planning/REQUIREMENTS.md` — OVR-01..05 + OBS-06 (rewritten 2026-07-22; the old OVR-01..06 adaptive-gate cluster is REJECTED, listed under Out of Scope).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints ("wired but never ran the shipped path" defect class; ci-only gates in phase verification; iteration history in traces/artifacts).
- `.planning/seeds/freeze-thaw-verb.md` + `.planning/seeds/protected-paths-rails.md` — the two verbs deliberately NOT built (do not accidentally scope them in).

### Code touchpoints — verbs & command surface
- `cmd/tide/` — the CLI verb family: `approve.go` (annotation-patch precedent + explicit-target flags), `cancel.go` (destructive-verb --force/--dry-run precedent), `resume.go` (the resume verb D-12a extends to scoped BudgetExhausted), `describe_budget.go` (budget read surface), `subcommands.go`/`root_flags.go` (registration + -n flag).
- `internal/controller/depgraph.go` — `buildScopeResolver`/`buildGlobalEdges`/`globalDependentsMapper` — the global execution DAG walk the cull cascade rides (readiness is re-derived each reconcile; the cascade marker must be spec/status, never a cached schedule).
- `internal/controller/failure_halt.go` + `billing_halt.go` + `budget_blocked.go` — the halt-class patterns the scoped BudgetExhausted mirrors (sticky condition + resume time-fence); strict-profile failure contract shape the Culled terminal reuses.
- `internal/budget/` — `reservation.go` (`ReservationStore`/`HasHeadroom` — D-10's single ledger), `precharge.go`, `tally.go`, `cap.go`.
- `internal/controller/gates.go` (or the gate machinery's home — grep `AnnotationApprovePrefix`) — the descent-gate park the rescope re-plan lands on unconditionally.

### Code touchpoints — schema removal & envelopes
- `api/v1alpha3/loop_types.go` — `Autonomy`/`AutonomyLevel` + `EvaluatorRef` (the fields to REMOVE; deepcopy + CRD manifests regenerate).
- `pkg/dispatch/` envelope types + `pkg/dispatch/testdata/envelope_in_golden.json` ↔ `cmd/tide-langgraph-verifier/verifier/models/` — the Go↔Python golden pair to co-bump when EvaluatorRef leaves the envelope.
- `internal/controller/dispatch_helpers.go` — `outcomePromptOf`/`BuildPlannerEnvelope` (how goal text reaches planners today; the rescope re-run feeds the edited artifact through this path), `dispatchLevelForTask`, resolver chokepoints.
- `api/v1alpha3/{milestone,phase,plan,task}_types.go` — the specs gaining cull/rescope/budget fields (v1alpha3 additive; CEL for marker immutability per D-06).

### Code touchpoints — observability (OBS-06)
- `pkg/otelai/attrs.go` — the 9 loop-native keys incl. defined-but-empty `human_intervention`/`evaluation.*` (D-16 populates; extend within existing families, never bespoke).
- `internal/systemloop/` — SystemExperiment controller + promotion machinery (ZERO spans today — new emission site).
- `internal/controller/tidepool.go` + `task_controller.go` fan-out paths — sibling-group span context (loopRunID/attemptID threading from Phase 50).
- Retroactive span synthesis pattern (PROJECT.md Key Decisions: spans created AND closed inside completion handlers, gated on state-transition edges — the oversight-event spans follow it).
- `docs/observability.md` + the v1.0.8 Phoenix recipe — where the OBS-06 query recipe documentation lands.

### Code touchpoints — artifact staging (rescope edit path)
- The run-branch staging chain (`.tide/` convention → `tide-push` → gitfetch-backed artifacts API) — D-04's CLI edit writes through it.
- `internal/controller/artifact_push.go` + `pkg/git/` — push/branch surfaces.
- `cmd/dashboard/router_test.go` — the GET-only invariant D-13 preserves (do NOT amend it).

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **The halt-class trio** (`BillingHalt`/`FailureHalt`/`VerifyHalt` + sticky `EvalBudgetHalt`) — scoped BudgetExhausted is the fourth member; condition + resume time-fence + park semantics all have three working precedents.
- **`ReservationStore`** — envelope enforcement is one more headroom caller against the same pool (D-10), exactly like the Phase 56/61 whole-shape reservations.
- **`globalDependentsMapper`/depgraph** — the transitive-dependents walk the cull cascade needs already exists for readiness re-derivation.
- **Gate/park machinery + `tide approve`/`resume`** — rescope's unconditional park and budget's sticky resume reuse them wholesale.
- **The Phase 40 API-crank discipline** — Autonomy/EvaluatorRef removal follows the practiced schema-removal + golden-co-bump pattern.
- **Cull terminal reason** — the strict-profile failure contract shape (`Failed` semantics: siblings continue, dependents never dispatch) is reused with a new reason, not new DAG semantics.

### Established Patterns
- Declarative spec + controller reconcile; annotations for one-shot verb intents (`approve` precedent) vs spec fields for durable state (cull marker, envelopes) — pick per-surface deliberately.
- Fail-closed: unknown/malformed marker states park loudly; CEL rejects invalid shapes at admission.
- Sticky halts + explicit `tide resume` (never auto-clear); refunds/settlement fire exactly once (durable markers pattern from Phases 59/61).
- Spans created+closed at completion edges, deterministic TraceID from Project UID, redact-before-truncate chokepoint.
- Live proof on fresh kind cluster, one heavy run at a time, torn down after; ci-only gates wired into verification.

### Integration Points
- CRD: cull marker + rescope marker + `spec.budget` envelope on v1alpha3 child types (additive, CEL immutability for cull); `LoopPolicy` shrinks (removal).
- CLI: three new cobra verbs + `resume` extension; kind/name grammar; `describe_budget` gains envelope display.
- Controllers: cascade marking + envelope enforcement at the dispatch chokepoints (`dispatchLevelForTask` + planner dispatch sites); supersede-on-approval hook in the gate approval path.
- Dashboard: read-only oversight state (culled rendering, envelope gauges, park badges) + copy-command affordances via existing GET APIs.
- Observability: new span emission in `internal/systemloop` + oversight-event spans in controllers + sibling-group context; Phoenix query recipe in docs.

</code_context>

<specifics>
## Specific Ideas

- **The operator's conceptual override on D-03 is load-bearing**: "Ignore strict requirements due to words, think concepts." Goal text belongs in the artifact (the thing the human already reviews at gates and the planner already reads); the spec carries the *marker*. Downstream agents should apply the same concept-over-letter lens if another OVR clause collides with an existing invariant — surface it, don't force the letter.
- Composition is the design's payoff: "cull 58, rescope milestone/7" is Spring Tide without the full stop (design note). The verbs must compose cleanly — rescope internally reuses cull's cascade at approval (D-01).
- The operator consistently chose the recommended thorough option at every fork except D-03 (conceptual override) — consistent with the established root-fix preference. Disagreements should surface at the plan checkpoint.

</specifics>

<deferred>
## Deferred Ideas

- **Freeze/thaw verb** (reversible dispatch hold) — seeded at `.planning/seeds/freeze-thaw-verb.md`, deliberately not v1.
- **protectedPaths rails** (approval-park on high-risk path globs) — seeded at `.planning/seeds/protected-paths-rails.md`.
- **Dashboard mutation actions** — land only with a dashboard auth story (D-13); the GET-only invariant stays.
- **Run-branch JSONL decision diary** — the reframe note's minimal-record fallback stays recorded-not-adopted; lands only with a real consumer (D-16).
- **Un-cull/resurrection machinery** — rejected for v1 (D-06); rescope-the-parent covers the recovery need.
- **Product loop (external-signal ingestion)** — Future Requirements, under its true name; a machine-initiated new Milestone is a rescope proposal that parks unconditionally if it ever returns.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` (score 0.6) — carried decision from Phases 56/57/59/60/61: explicitly deferred in REQUIREMENTS.md Future Requirements; keyword-only match.
- `2026-07-03-signed-commits-verified-badge.md` (score 0.6) — carried decision from Phases 56/57/59/60/61: GPG scope formally tracked as SIGN-02/03/04 in Future Requirements; folding would re-litigate a locked deferral.

</deferred>

---

*Phase: 62-Oversight Command Surface + Full-Loop Observability Provenance*
*Context gathered: 2026-08-06*
