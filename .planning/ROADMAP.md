# Roadmap: TIDE — Topologically-Indexed Dependency Execution

## Milestones

- ✅ **v1.0.0 — Self-Hosting MVP** — Phases 1–11 (shipped 2026-06-11) — ⚠ shipped on an invalid execution foundation (per-plan waves; see v1.0.2 Spring Tide)
- ✅ **v1.0.1 — Orchestrator Trustworthiness + Telemetry Completion** — Phases 12–17 (shipped 2026-06-13) — ⚠ same invalid foundation
- ⊘ **v1.0.2 — Ebb Tide: Token & Cost Optimization** — Phases 18–21 (completed; **SUPERSEDED — will not be released**, artifacts preserved). Superseded after dogfood run #2 surfaced the per-plan-waves defect.
- ✅ **v1.0.2 — Spring Tide: Global Execution DAG (severe corrective patch)** — Phases 22–26 (complete; **shipped within the v1.0.3 tag**, not separately tagged). Re-architected execution to ONE global Execution DAG spanning the entire Project — the patch that makes the Topologically-Indexed paradigm real. Superseded Ebb Tide.
- ✅ **v1.0.3 — Spring Tide + Planning Resumption & Cost Resilience** — Phases 22–29 (shipped 2026-06-25, tag `v1.0.3`, published: 7 images + 2 OCI charts). Global Execution DAG end-to-end (22–26) + operator resumption tooling (27–29): budget-bypass resume correctness, plan-import core, and `tide` export/import-envelopes with a kind E2E acceptance gate.
- ✅ **v1.0.4 — tide-import image publish + release-matrix guardrail** — (shipped 2026-06-25, tag `v1.0.4`, published). Patch: publishes the `tide-import` image in the build-images matrix and adds the matrix↔chart image-coverage release gate.
- ✅ **v1.0.5 — Resumable Import: Partial-Tree Resume** — Phase 30 (shipped 2026-06-27, tag `v1.0.5`, published: 8 images + 2 OCI charts + 5 binaries @ 1.0.5, verified anon). adopt-complete + re-plan-incomplete: fixes the v1.0.3 import defect dogfood run #2 surfaced (incomplete-envelope nodes materialized as `Running`-with-no-envelope zombies → stall). Unblocked deferred dogfood run #2. Full archive: [milestones/v1.0.5-ROADMAP.md](milestones/v1.0.5-ROADMAP.md) · [milestones/v1.0.5-REQUIREMENTS.md](milestones/v1.0.5-REQUIREMENTS.md).
- ✅ **v1.0.6 — Adoption-Path Correctness & Dispatch Safety** — Phases 31–33 (shipped 2026-06-29, tag `v1.0.6`, published: 8 images + 2 OCI charts + 5 binaries @ 1.0.6, verified anon). Corrective patch closing the four code-level defects dogfood run #2b surfaced on the adoption path: D1+D2 lifecycle/cost seam (Phase 31), D3 dispatch concurrency cap (Phase 32), D4 planner failure semantics (Phase 33). Audit: tech_debt (13/13 reqs, 0 blockers). Full archive: [milestones/v1.0.6-ROADMAP.md](milestones/v1.0.6-ROADMAP.md) · [milestones/v1.0.6-REQUIREMENTS.md](milestones/v1.0.6-REQUIREMENTS.md) · [milestones/v1.0.6-MILESTONE-AUDIT.md](milestones/v1.0.6-MILESTONE-AUDIT.md).
- ✅ **v1.0.7 — First-Run Paper Cuts: Run Integrity & Operator Ergonomics** — Phases 34–41 (shipped 2026-07-15, tag `v1.0.7`). Closed what the first external-repo run (2026-07-03) surfaced short of new subagent stages: the silent wave-parallel integration miss, the 2.8× Claude-5 budget overcount, git ergonomics (baseRef, agent identity, promptFile), dashboard blind spots (artifact view at approve gates, project view, log-drawer states), the Prometheus setup step, and the v1.0.6 audit tech-debt carry — plus the Phase 40 full API version-lifecycle crank (v1alpha3 sole version) and the Phase 41 12-item refactoring review. 44 requirements, 44 satisfied; audit tech_debt, 0 blockers. Full archive: [milestones/v1.0.7-ROADMAP.md](milestones/v1.0.7-ROADMAP.md) · [milestones/v1.0.7-REQUIREMENTS.md](milestones/v1.0.7-REQUIREMENTS.md) · [milestones/v1.0.7-MILESTONE-AUDIT.md](milestones/v1.0.7-MILESTONE-AUDIT.md).
- ✅ **v1.0.8 — Phoenix Rising: OpenInference Trace Emission + Self-Hosted Phoenix** — Phases 42–47 (shipped 2026-07-17, tag `v1.0.8`, published: 8 images + 2 OCI charts + 5 binaries, verified anon). TIDE runs are observable in a self-hosted Arize Phoenix — the Milestone→Phase→Plan→Task dispatch chain emits real OpenInference/OTel spans (dispatch-chain AGENT spans, full LLM message arrays, W3C traceparent propagation), a documented self-hosted Phoenix recipe wires the chart's existing OTLP endpoint end-to-end, and a runtime-neutral adapter seam keeps the trace contract stable ahead of the LangGraph beachhead. Live PROOF-01: a 392-span five-level trace tree, human-signed-off. Full archive: [milestones/v1.0.8-ROADMAP.md](milestones/v1.0.8-ROADMAP.md) · [milestones/v1.0.8-REQUIREMENTS.md](milestones/v1.0.8-REQUIREMENTS.md).
- ✅ **v1.0.9 — Slack Tide: The Task Loop (Verification-Driven Quality Iteration)** — Phases 48–53 (shipped 2026-07-21, tag `v1.0.9`, published: 9 images + 2 OCI charts + 5 binaries, verified anon) — TIDE closes its first real feedback loop: each Task's artifact is checked by an independent read-only LangGraph evaluator, and a repairable failure drives a fresh attempt with a compact evidence packet, bounded by a `LoopPolicy`, escalating to a human on exhaustion. Ships on a minimal common loop contract (`LoopPolicy`/`LoopStatus`) the wider [five-loop model](notes/five-loop-model.md) reuses, plus Execution-loop hardening and loop-native observability. Supersedes the "vNext — Specialist Verify Tier" framing below (reframed 2026-07-18 from a gate that halts to a loop that closes). Full archive: [milestones/v1.0.9-ROADMAP.md](milestones/v1.0.9-ROADMAP.md) · [milestones/v1.0.9-REQUIREMENTS.md](milestones/v1.0.9-REQUIREMENTS.md).
- 🚧 **v1.0.10 — King Tide: Five Loops, One Successor Runtime, Dynamic Workflows** — Phases 54–63 (scoping 2026-07-21; Oversight reframe 2026-07-22) — TIDE's authoring stack completes the evidence-gated migration to the LangGraph runtime (through the CLI-deprecation decision and the multi-provider `init_chat_model` endgame), the System loop and the human's Oversight command surface of the [five-loop model](notes/five-loop-model.md) join the live Execution and Task loops (cull / rescope / budget verbs as declarative spec edits — evidence informs, the human decides; see [oversight-command-surface-design.md](notes/oversight-command-surface-design.md)), and the three dynamic-workflow patterns (adversarial verification, generate-and-filter, tournament) operate at the stage-dispatch seams behind a new shared fan-out primitive. The Product loop (project-outcome verification + external signals) is deferred to a future arc under its true name. Absorbs and supersedes the "v1.x — LangGraph Authoring Migration" backlog entry below. 26 requirements, 10 phases, 100% mapped.
- ⊘ **v1.x — LangGraph Authoring Migration (evidence-gated)** — (backlog; reframed 2026-07-06 from "Polyglot Subagent Runtimes: LangGraph Strategy") — **ABSORBED into v1.0.10 "King Tide"** (2026-07-21): the evidence-gated planner-first/executor-last ladder + CLI-deprecation decision + multi-provider endgame are now v1.0.10 Phases 54/57/60/63. Framing preserved for reference — [framing doc](milestones/v1.x-polyglot-subagent-MILESTONE.md) · [strategy note](notes/langgraph-successor-runtime-strategy.md)
- ⊘ **vNext — Specialist Verify Tier + LangGraph Beachhead** — (scoped 2026-07-06 via /gsd:explore) — **SUPERSEDED by v1.0.9 "Slack Tide"** (reframed 2026-07-18: verification is not a gate that halts, it's the feedback signal that closes a loop; the plan-check/level-verify/integration-check three-stage framing collapsed into ONE loop contract parameterized per level). Framing preserved for reference — [framing doc](milestones/vnext-specialist-verify-MILESTONE.md) · [strategy note](notes/langgraph-successor-runtime-strategy.md)
- 📋 **vLater — Dogfood Run #2 (retarget pending)** — (original deliverable — TIDE builds the OpenAI backend — dissolved by multi-provider-via-LangGraph; new build target chosen at scoping; still gated on multi-node infrastructure) — archived Flood Tide phase details remain a starting point: [milestones/v1.0.7-floodtide-ROADMAP.md](milestones/v1.0.7-floodtide-ROADMAP.md)

## Phases

<details>
<summary>✅ v1.0.9 Slack Tide (Phases 48–53) — COMPLETE 2026-07-21</summary>

- [x] Phase 48: LangGraph Evaluator Image + Credproxy-TLS Spike (5/5 plans) — completed 2026-07-18
- [x] Phase 49: Common Loop Contract + Verdict/Envelope/Persistence Schema (4/4 plans) — completed 2026-07-18
- [x] Phase 50: Execution-Loop Hardening + Loop-Native Observability (7/7 plans) — completed 2026-07-19
- [x] Phase 51: The Task Loop (8/8 plans) — completed 2026-07-20
- [x] Phase 52: Per-Level LoopPolicy Parameterization (11/11 plans) — completed 2026-07-21
- [x] Phase 53: Chart Config + Dashboard Provenance Surfacing (11/11 plans) — completed 2026-07-21

Full phase details: [milestones/v1.0.9-ROADMAP.md](milestones/v1.0.9-ROADMAP.md)

</details>

### 🚧 v1.0.10 King Tide (Phases 54–64) — SCOPING

**Milestone Goal:** TIDE's authoring stack completes the evidence-gated migration to the LangGraph runtime, the System loop and the human's Oversight command surface run live alongside the Execution and Task loops (evidence informs, the human decides), and the three dynamic-workflow patterns operate behind a shared fan-out primitive.

- [x] **Phase 54: Runtime Selection Foundation + Observability Gap Closure** - Per-level vendor/runtime selection resolves through config; both LangGraph images emit real, correctly-parented spans (completed 2026-07-22)
- [x] **Phase 55: System Loop — Eval-Gated Promotion Machinery** - Candidates evaluated against a trailing baseline park for human promotion approval, with tested rollback and structural anti-gaming (completed 2026-07-23)
- [x] **Phase 56: Shared Fan-Out + Reduce Primitive + Cost/OOM Rails** - N-way dispatch + reduce, with cost/concurrency ceilings proven live before any consumer ships (completed 2026-07-24 — D-14.2 billable judge proof PASSED: winner-only integration proven live, $1.06; surfaced+root-fixed 2 defects the zero-spend ceiling proof could not — D-13 group-reservation double-count + reduce winner-relay drop)
- [x] **Phase 57: Write-Capable LangGraph Authoring Image + Shadow-Pair Mechanism + Rung 1** - The authoring image, structured child emission, the egress boundary, and the shadow-pair machinery — proven end-to-end by promoting the first rung (plan) live (completed 2026-07-30)
- [x] **Phase 57.1: Planner Rung Ladder Completion — phase → milestone → project** - The remaining three rungs promoted on live billable shadow-pair evidence plus human approval; closes D-05's all-four condition (completed 2026-08-01)
- [x] **Phase 58: Adversarial Verification (Judge Panel) at Verify Seams** - K independent, diversity-configured refuter-evaluators converge on a deterministic reduce rule (completed 2026-08-01)
- [x] **Phase 59: Generate-and-Filter at Planner Seams** - N candidate plans generated in parallel; only the judged winner materializes children (completed 2026-08-02)
- [x] **Phase 60: Executor Rung Migration** - The task-executor rung migrates last, gated on new agent-loop-quality eval dimensions built for it (completed 2026-08-04)
- [x] **Phase 61: Tournament Selection (Cost-Gated Opt-In)** - Bracket tournament available as an explicit, budget-precomputed opt-in — never a default posture (completed 2026-08-05)
- [x] **Phase 62: Oversight Command Surface + Full-Loop Observability Provenance** - Cull/rescope/budget verbs as declarative spec edits (evidence informs, the human decides); every shipped loop/fan-out shape Phoenix-queryable (completed 2026-08-07)
- [x] **Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision** - `init_chat_model` multi-provider dispatch, provider-aware credproxy, and the recorded CLI-deprecation decision (completed 2026-08-12)
- [x] **Phase 64: Address tech debt: usage population + integration seams (D-1, F1, F2, F3)** - Not planned yet (completed 2026-08-13)

## Phase Details

### Phase 54: Runtime Selection Foundation + Observability Gap Closure

**Goal**: Per-level runtime/vendor selection resolves through the existing config chain, and both LangGraph images (verifier + the forthcoming authoring image) emit real, correctly-parented OpenInference spans.
**Depends on**: Nothing (first phase of v1.0.10)
**Requirements**: MIG-03, OBS-05
**Success Criteria** (what must be TRUE):

  1. An operator can set `Levels.<level>.Vendor` in chart/CRD config and the resolved dispatch uses that vendor — the three hand-rolled inline `Vendor: "langgraph"` call sites are gone, replaced by a generalized `ResolveProvider`.
  2. Selecting an unsupported vendor for a level fails fast at resolution time, not silently at dispatch.
  3. A live LangGraph dispatch produces OpenInference spans visible in Phoenix, correctly parented under the W3C traceparent contract — the shipped `SelfInstruments("langgraph")` zero-spans gap no longer exists.

**Plans**: 5 plans

Plans:
**Wave 1**

- [x] 54-01-PLAN.md — Vendor schema + CEL enum + enabled-vendor registry + resolveVendor + manager fail-closed wiring (wave 1)
- [x] 54-02-PLAN.md — Python OpenInference instrumentation + redact.py port + shared golden fixture parity (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 54-03-PLAN.md — Atomic vendor flip (3 inline sites + Python sentinel) + SelfInstruments image re-key + UnsupportedVendor benign park (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 54-04-PLAN.md — Verifier-Job OTLP env plumbing (D-11) + chart vendor knobs (wave 3)

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 54-05-PLAN.md — SC3 live billable proof on kind + Phoenix, operator sign-off (wave 4, checkpoint)

### Phase 55: System Loop — Eval-Gated Promotion Machinery

**Goal**: A generic candidate (template/prompt/runtime/config change) can be dispatched through the eval harness, compared against a trailing baseline, and parked for human promotion approval with the eval evidence as review context — evidence is necessary, human approval is sufficient — leaving a recorded, rollback-tested artifact trail; the mechanism every subsequent migration rung rides.
**Depends on**: Nothing new (extends `internal/eval` independently; sequenced before Phase 57, which consumes it)
**Requirements**: SYS-01, SYS-03, SYS-04
**Success Criteria** (what must be TRUE):

  1. A candidate change is evaluated against a trailing baseline and produces an evidence packet that parks at the existing approval-gate machinery for the human promotion decision — never an autonomous promotion — with a recorded candidate identity/version and experiment outcome.
  2. Reverting a promoted candidate is a tested, one-step rollback.
  3. A candidate experiment that also touches its own evaluator/baseline/fixtures in the same change is hard-blocked or requires elevated approval — never silently promoted.
  4. System-loop eval/shadow spend reserves and settles against a capped eval budget distinct from production `BudgetCents`; exhausting it halts experiments without touching production dispatch.

**Plans**: 8 plans in 6 waves

Plans:
**Wave 1**

- [x] 55-01-PLAN.md — SystemCandidate + SystemExperiment CRDs, EvalBudgetHalt vocabulary, BudgetSpec.EvalCapCents (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 55-02-PLAN.md — internal/systemloop mechanics: SYS-03 manifest intersection + SYS-04 eval-budget pool (wave 2)
- [x] 55-03-PLAN.md — tide approve --system explicit promotion-approval flag (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 55-04-PLAN.md — Candidate/Experiment reconcilers through evaluator dispatch: manifest hard-block, budget gate, JobKindVerifier seam (wave 3)

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 55-05-PLAN.md — Completion loop: fail-closed verdict read, evidence packet, AwaitingApproval park (wave 4)

**Wave 5** *(blocked on Wave 4 completion)*

- [x] 55-06-PLAN.md — Human decision path: promotion apply + tested one-step rollback + reject (wave 5)
- [x] 55-07-PLAN.md — Manager wiring: second eval ReservationStore, deps threading, phase guard gates (wave 5)

**Wave 6** *(blocked on Wave 5 completion)*

- [x] 55-08-PLAN.md — Live billable proof: block/halt/park/approve/promote/rollback on kind + operator sign-off (wave 6, checkpoint)

### Phase 56: Shared Fan-Out + Reduce Primitive + Cost/OOM Rails

**Goal**: One logical node can dispatch N sibling Jobs with a pluggable reduce step, bounded by per-shape and per-wave cost/concurrency ceilings proven under load — the single highest-leverage build item in the milestone, since the shadow-pair migration and all three dynamic-workflow patterns are the same mechanism with different N and reduce strategy.
**Depends on**: Nothing new (independent primitive; sequenced before Phase 57, which is its first consumer)
**Requirements**: FAN-01, FAN-02
**Success Criteria** (what must be TRUE):

  1. A node can fan out to N sibling Jobs and converge on a single reduce step with no runtime DAG mutation — waves stay derived.
  2. The mechanism generalizes the existing `ChildCount` succession-gating pattern rather than introducing a parallel bespoke wait mechanism.
  3. A fan-out shape exceeding its configured `maxShape` or the per-wave aggregate cap is refused/parked at dispatch time, not discovered via OOM.
  4. A live single-node kind run drives a real fan-out shape at its configured ceiling without reproducing the dogfood run-2b OOM incident.

**Plans**: 10 plans in 6 waves

Plans:
**Wave 1**

- [x] 56-01-PLAN.md — CRD schema: TidepoolSpec/ReduceSpec + FanoutConfig + labels/conditions + CEL (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 56-02-PLAN.md — Rails config chain: chart fanout block → env → ResolveTidepoolRails → Deps (wave 2)
- [x] 56-03-PLAN.md — Materializer expansion + expansion-aware stub ChildCount + ReserveGroup (wave 2)
- [x] 56-08-PLAN.md — Dashboard tidepool hull/badge + additive API fields + fresh embed (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 56-04-PLAN.md — Planner ceiling injection + fan-out emission directive + reject→re-plan loop (wave 3)
- [x] 56-05-PLAN.md — Rails admission: shape park, aggregate-cap hold, group reservation + config-declared expansion (wave 3)

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 56-06-PLAN.md — Tidepool readiness (all-terminal+minSuccess) + quorum reduce + failure semantics (wave 4)

**Wave 5** *(blocked on Wave 4 completion)*

- [x] 56-07-PLAN.md — LLM judge reduce + winner relay + winner-only branch integration (wave 5)
- [ ] 56-09-PLAN.md — Kind ceiling fixture + D-14.1 ceiling-load live proof (wave 5, checkpoint)

**Wave 6** *(blocked on Wave 5 completion)*

- [ ] 56-10-PLAN.md — D-14.2 billable N=3 judge proof + operator sign-off (wave 6, checkpoint)

**Research**: true

### Phase 57: Write-Capable LangGraph Authoring Image + Shadow-Pair Mechanism + Rung 1

**Goal**: Planner roles migrate to a write-capable LangGraph image behind the unchanged `pkg/dispatch.Subagent` seam, promoted rung-by-rung only on evidence from the System loop plus human approval of each rung, with the shadow-pair comparison riding the fan-out primitive as its degenerate N=2 consumer. This phase builds the whole mechanism and proves it end-to-end by promoting the FIRST rung (plan) live.
**Depends on**: Phase 54 (vendor/runtime selection), Phase 55 (promotion machinery), Phase 56 (fan-out primitive for shadow-pair)
**Requirements**: MIG-01, MIG-02, MIG-04, SYS-02
**Success Criteria** (what must be TRUE):

  1. A write-capable LangGraph authoring image emits schema-constrained `ChildCRDSpec` structured output, replacing prompt-and-parse for LangGraph-authored levels; the CLI-authored reporter path stays byte-identical for mixed fleets.
  2. A planner rung promotes to LangGraph only after a shadow-pair comparison (CLI vs. LangGraph dispatched on the same fixture) clears the Phase-55 promotion threshold AND the human approves the rung at the SYS-01 approval park, and can be rolled back to the CLI runtime per-rung — demonstrated live on the plan rung (D-06's bottom-up first rung).
  3. The shadow-pair comparison runs as a real N=2 consumer of the Phase-56 fan-out primitive, not a separate bespoke mechanism — proving SYS-02's "one promotion mechanism, not a parallel bespoke system" claim.

**Scope note (split 2026-07-24)**: The planner returned `PHASE SPLIT RECOMMENDED` at 16 plans / 7 waves. The boundary is build-work vs. the four serial live billable rung proofs, which share zero files with the build plans and cannot start until all of them land. This is an artifact boundary, **not** a scope reduction and **not** a D-05 partial-migration exit — Phase 57.1 is mandatory, and no rung may record a "stays CLI" outcome in either phase.

**Blast-radius note for Phase 57.1** (verified from `levelOverrideKey`): `levelOverrideKey("phase") == "plan"` AND `levelOverrideKey("plan") == "plan"` — the phase-level and plan-level dispatches share the `Levels.Plan` config key ("two dispatches share this one slot", per `LevelOverrides.Plan`'s own doc comment). Promoting the plan rung in Phase 57 therefore also switches phase-level dispatch to the LangGraph image. This does NOT discharge 57.1's obligation to produce the phase rung's own live billable evidence and human approval — it means that rung's config flip may already be in place when its evidence lands.

**Plans**: 22 plans in 12 waves

Plans:
**Wave 1**

- [x] 57-01-PLAN.md — Authoring tool surface (read/write/edit, worktree-confined) + deterministic post-loop commit (wave 1)
- [x] 57-02-PLAN.md — CRD-schema → Pydantic codegen + ChildCRDEmission structured-output model + drift gate (wave 1)
- [x] 57-03-PLAN.md — Per-sibling DispatchOverride on TidepoolSpec + ExpandTidepool application (wave 1)
- [x] 57-04-PLAN.md — Floor-semantics shadow judge template + PromptTemplateVersion bump + render tests (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 57-05-PLAN.md — tide-egress-proxy image (digest-pinned, fail-closed ACL) + Makefile + release matrix (wave 2)
- [x] 57-06-PLAN.md — Fail-closed ROLE_REGISTRY (D-11 proof test) + envelope childCRDs/children writer (wave 2)
- [x] 57-07-PLAN.md — Override-aware image/provider resolution + rung-shaped planner envelope for siblings (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 57-08-PLAN.md — Entrypoint planner branch: promptPath, emission, children write, commit, fail-closed miss (wave 3)
- [x] 57-09-PLAN.md — Chart egress surface + backend seam + proxy/NetworkPolicy templates + image-key collapse (wave 3)

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 57-10-PLAN.md — Dispatch-pod proxy env wiring with credproxy excluded from NO_PROXY (wave 4)
- [x] 57-11-PLAN.md — D-13 bounded re-emit through the plan-level loop + mixed-fleet materializer parity (wave 4)

**Wave 5** *(blocked on Wave 4 completion)*

- [x] 57-12-PLAN.md — Live kind egress-policy proof + `make lint` wired into CI (wave 5)
- [x] 57-13-PLAN.md — ShadowPair block + floor-evaluator dispatch + park/promote/rollback coverage (wave 5)

**Wave 6** *(blocked on Wave 5 completion)*

- [x] 57-14-PLAN.md — Plan-rung shadow-pair fixture + cheap-tier mechanics lap on kind (wave 6)

**Wave 7** *(blocked on Wave 6 completion)*

- [x] 57-16-PLAN.md — Gap closure: plumb Rung onto EnvelopeIn (Go+Python) + widen EnsureWorktree to write-capable dispatches (wave 7)

**Wave 8** *(blocked on Wave 7 completion)*

- [x] 57-17-PLAN.md — Gap closure: cmd.Dir on the claude subprocess + plan_planner.tmpl worktree directive (version/golden/ratchet co-bump) (wave 8)

**Wave 9** *(blocked on Wave 8 completion)*

- [x] 57-18-PLAN.md — Gap closure: cheap-tier live re-lap proving two distinct tide/wt-<uid> sibling branches (wave 9, checkpoint)
- [x] 57-19-PLAN.md — Gap closure: winner-integration child-CRD carrier leg for rung-planner winners + empty-carrier hard error (closes 57-18 false-green; wave 9)

**Wave 10** *(blocked on Wave 9 completion)*

- [x] 57-21-PLAN.md — Gap closure: fix the task-dispatch attempt-count race (post-Job-creation status-patch Conflict requeue over-counts a Task's own in-flight Job → false ExceededAttempts); ROOT resolveDispatchAttempt idempotency guard + optimistic-lock defense-in-depth + RED regression — unblocks the 57-15 re-lap (deterministic proof, no billable run)

**Wave 11** *(blocked on Wave 10 completion)*

- [x] 57-22-PLAN.md — Gap closure: shadow-pair floor-evidence read (`siblingChildEvidence` → each sibling's REAL out.json `EnvelopeOut.ChildCRDs`, not a structurally-zero CRD-ownership scan — DEFECT 1) + winner-carry reporter Job-name collision (name the winner-carry reporter off the winner-sibling UID — DEFECT 2); deterministic NON-billable coverage: systemloop envtest (floor-evidence read) + kind full-path (winner-carry materialization), RED-at-HEAD → GREEN. Gates the 57-15 re-lap (wave 11)

**Wave 12** *(blocked on Wave 11 completion)*

- [x] 57-15-PLAN.md — Rung 1 (plan) live billable shadow-pair + SYS-01 approval + rollback proof (wave 12, checkpoint)

### Phase 57.1: Planner Rung Ladder Completion — phase → milestone → project

**Goal**: The remaining three planner rungs promote to LangGraph on live billable shadow-pair evidence plus human approval at the SYS-01 park, closing D-05's condition that ALL FOUR rungs (project/milestone/phase/plan) run on LangGraph.
**Depends on**: Phase 57 (authoring image, structured emission, shadow-pair machinery, rung 1 proven)
**Requirements**: MIG-04, SYS-02
**Success Criteria** (what must be TRUE):

  1. The phase, milestone, and project rungs each promote after a live billable shadow-pair clears the absolute floor (D-04 — never a contest against the CLI) and the human approves at the SYS-01 park, with per-rung rollback to the exact recorded `PreviousValue` proven.
  2. All four `Levels.<key>.Image` values are confirmed flipped to the LangGraph image — D-05's all-four condition, with no rung recorded as "stays CLI". A rung that resists the floor gets a gap-closure plan, never a partial exit.
  3. A mixed-fleet regression proves the CLI-authored reporter path is still byte-identical, and `make test-int` is verified on `MAKE_EXIT` plus a `^--- FAIL|^FAIL\s` grep — never on the Ginkgo summary line alone.

**Note on the project rung**: its promotion target is `PromotionTarget{Level: "milestone", Field: "image"}`. Level keys name the artifact each dispatch PRODUCES (`levelOverrideKey("project") == "milestone"`), so `PromotionTarget.Level` correctly has no `project` value. A task titled "add project to the enum" is the tell that this convention was misread.

**Plans**: 8 plans in 8 waves (strictly serial: one build gap closes first, then three rungs each get a cheap mechanics lap + a billable proof, in D-06 bottom-up order phase -> milestone -> project)

Plans:

- [x] 57.1-01-PLAN.md — Generalize `ensureRungWinnerCarried`'s parent resolver via the zero-new-schema hierarchy walk (phase/milestone/project cases, fail-closed) + unit/envtest/mixed-fleet Layer-A coverage
- [x] 57.1-02-PLAN.md — Extend kind Layer-B `shadow_winner_carry_test.go` to prove per-rung winner materialization under the correct target Kind on a live cluster (Pitfall 1 gate) + ci.yaml-only gates green
- [x] 57.1-03-PLAN.md — Phase-rung cheap-tier mechanics lap (re-point fixture, phase-answerable prompt, winner Plan child under target Phase, park, no promotion)
- [x] 57.1-04-PLAN.md — Phase-rung billable proof + SYS-01 approval park + promotion/rollback (idempotent shared-slot confirmation, disclosed)
- [x] 57.1-05-PLAN.md — Milestone-rung cheap-tier mechanics lap (winner Phase child under target Milestone via the two-hop walk, park, no promotion)
- [x] 57.1-06-PLAN.md — Milestone-rung billable proof + SYS-01 approval + genuine Levels.phase flip/rollback
- [x] 57.1-07-PLAN.md — Project-rung cheap-tier mechanics lap (level-offset honored: target.level milestone; winner Milestone child under target Project, zero-hop, park, no promotion)
- [x] 57.1-08-PLAN.md — Project-rung billable proof + SYS-01 approval + genuine Levels.milestone flip/rollback; confirms all four rungs on LangGraph (D-05 closed)

**Cross-cutting constraints:**

- The experiment parks at AwaitingApproval with Status.Evaluation populated and no promotion applied
- The applied SystemExperiment's spec.baseline.ref is the CLI sibling's own tide/wt-<uid> branch — never the placeholder, never the shared run branch (D-02)
- The floor verdict parked at the SYS-01 approval gate and a human approved (or rejected with a named failing criterion) explicitly
- No rung is recorded as 'stays CLI'; a rejection routes to a gap-closure plan (D-05)
- Rollback restores the exact recorded PreviousValue, machine-verified by check_promotion.py with the nil-vs-empty distinction

### Phase 58: Adversarial Verification (Judge Panel) at Verify Seams

**Goal**: Verify seams can run K independent, diversity-configured refuter-evaluators with a deterministic reduce policy.
**Depends on**: Phase 56 (fan-out primitive)
**Requirements**: FAN-03
**Success Criteria** (what must be TRUE):

  1. A verify seam dispatches K sibling verifier Jobs with distinct prompts/model seats (not K clones of one config) and converges on a documented quorum/dominance reduce rule recorded in config.
  2. The judge panel's verdict rides the existing verdict schema unchanged.

**Plans**: 6 plans in 5 waves

Plans:
**Wave 1**

- [x] 58-01-PLAN.md — Panel config schema + fail-closed validation + chart surface + reduceGateDecisions (wave 1)
- [x] 58-02-PLAN.md — VerifyContext.Lens + single-template lens block + seat-aware ReadVerifierPanelOut + LabelVerifySeat (wave 1)

**Wave 2** *(blocked on Wave 1)*

- [x] 58-03-PLAN.md — resolveVerifyPanelSeats + K-seat dispatch + whole-panel atomic admission + incremental reservation (wave 2)

**Wave 3** *(blocked on Wave 2)*

- [x] 58-04-PLAN.md — checkVerifyingState all-K-terminal gate + handleVerifierCompletion read-K + reduce → unchanged ClassifyVerdict (wave 3)

**Wave 4** *(blocked on Wave 3)*

- [x] 58-05-PLAN.md — stub verifier verdict mode + zero-spend K=3 kind ceiling/convergence prong + ci gates (wave 4)

**Wave 5** *(blocked on Wave 4)*

- [x] 58-06-PLAN.md — real billable K≥2 diversity-panel fixture + live billable proof + operator sign-off (wave 5, checkpoint)

### Phase 59: Generate-and-Filter at Planner Seams

**Goal**: Planner seams can generate N candidate artifacts in parallel, judge them on the shared verdict schema, and materialize only the winner's children.
**Depends on**: Phase 56 (fan-out primitive)
**Requirements**: FAN-04
**Success Criteria** (what must be TRUE):

  1. N candidate planner artifacts are generated in parallel and judged on the shared verdict schema; only the winning candidate's `ChildCRDSpec`s materialize — the DAG is not multiplied by N.
  2. A runner-up candidate is recorded (salvage), not silently discarded.
  3. Generate-and-filter fan-out stays bounded by the Phase-56 `maxShape`/aggregate-cap rails.

**Plans**: 14 plans in 10 waves (14 = 12 + 2 gap-closure)

Plans:
**Wave 1**

- [x] 59-01-PLAN.md — CRD schema: ReduceSpec 'filter' enum + GenerateFilter request field (Plan/Phase/Milestone) + FanoutLevelOverrides phase/milestone/project + regen
- [x] 59-02-PLAN.md — Chart generateFilter block (OFF-by-default, n:3) + fail-closed level parser + child-spec {n} probe + manager wiring
- [x] 59-03-PLAN.md — Filter-verifier evidence: FilterCandidateUID env + pod-side single-candidate substitution + system_filter.tmpl (single token)
- [x] 59-04-PLAN.md — Branch-delete primitive (go-git spike first) + tide-push --delete-branches (sequenced after stage)

**Wave 2** *(blocked on Wave 1)*

- [x] 59-05-PLAN.md — 'filter' reduce strategy: N K=1 verifier dispatch + deterministic severity-weighted pick (index tiebreak) + completion, zero judge spend

**Wave 3** *(blocked on Wave 2)*

- [x] 59-06-PLAN.md — Rails: whole-round 2N reservation (extend, no double-count) + maxShape resolution for phase/milestone/project

**Wave 4** *(blocked on Wave 3)*

- [x] 59-07-PLAN.md — Hosting-chain synthesis (per-Rung scratch anchor) + four-seam round trigger (config-declared leg), rails-bounded

**Wave 5** *(blocked on Wave 4)*

- [x] 59-08-PLAN.md — Loop integration: D-08 winner-verdict substitution + D-07 zero-clear routing (MaxIterations=0 clamp accepted for phase/milestone/project)
- [x] 59-09-PLAN.md — Planner-emitted leg: EnvelopeIn.GenerateFilterN guarded population + emission directives in {phase,milestone,project}_planner.tmpl + ratchet co-bumps

**Wave 6** *(blocked on Wave 5)*

- [x] 59-10-PLAN.md — Salvage record (all N candidates, RAG-ready) staged + non-winner branch prune (strictly after stage)

**Wave 7** *(blocked on Wave 6)*

- [x] 59-11-PLAN.md — Zero-spend kind ceiling mechanics prong at ALL FOUR seams (stub images) + ci.yaml-only gates as phase acceptance

**Wave 8** *(blocked on Wave 7)*

- [x] 59-12-PLAN.md — Two live billable plan-seam proofs (config-declared + planner-emitted) + operator sign-off (checkpoint)

**Wave 9** *(gap closure — blocked on Wave 8)*

- [x] 59-13-PLAN.md — GAP: D-07 regen/original hard-fail escalates the seam onExhaustion (RED-first, settlement-guard preserved) + kill the fixture prompt-seeding race (inline prompt delivery)

**Wave 10** *(gap closure — blocked on Wave 9)*

- [x] 59-14-PLAN.md — GAP: in-namespace round prompt-writer Job (reuse BuildReporterJob) structurally gates round sibling creation on its completion; a failed writer escalates the seam fail-closed — closes RESULT.md "Root cause #1" for BOTH manager-trigger paths (RED-first)

### Phase 60: Executor Rung Migration

**Goal**: The task-executor rung migrates to the LangGraph runtime last, gated on new agent-loop-quality eval dimensions built specifically for it — the hardest parity bet in the ladder, closed as a scheduled build item rather than an assumption.
**Depends on**: Phase 57 (planner rungs prove the ladder pattern), Phase 55 (promotion machinery, extended with new eval dimensions)
**Requirements**: MIG-05
**Success Criteria** (what must be TRUE):

  1. New eval dimensions (tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery) exist in the harness BEFORE the executor rung is judged — not assumed to fall out of the planner rungs.
  2. The LangGraph executor writes a real git commit inside the pod via the existing two-tier git model (agent identity in pod, `tide-push` keeps remote creds), unchanged from the CLI executor's contract.
  3. The executor rung promotes only after clearing the new eval dimensions against the CLI baseline via the Phase-55 promotion machinery — evidence plus human approval of the rung per SYS-01 — with a tested rollback to the CLI executor.

**Plans**: 7 plans

Plans:
**Wave 1**

- [x] 60-01-PLAN.md — Rung enum widen + Go seam-hazard fixes (buildEnvelopeIn rung-stamp, ensureRungWinnerCarried task-rung), RED-first
- [x] 60-02-PLAN.md — LangGraph leaf foundation: bounded command tool (new trust boundary) + envelope git/artifacts + is_repo_write_capable
- [x] 60-03-PLAN.md — Executor floor template (4 D-05 dimensions) + render-test pinning

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 60-04-PLAN.md — Executor role wiring: ROLE_REGISTRY entry, executor prompt, dispatch branch (commit chokepoint + deterministic commit + RunEvidence)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 60-05-PLAN.md — Executor floor evidence: controller template-selection + pod-side worktree-diff pre-step

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 60-06-PLAN.md — Task-rung fixture + cheap-tier mechanics lap on kind (no billable spend)

**Wave 5** *(blocked on Wave 4 completion)*

- [x] 60-07-PLAN.md — Billable floor lap + SYS-01 approval + live promotion + exact rollback (checkpoint)

**Research**: true

### Phase 61: Tournament Selection (Cost-Gated Opt-In)

**Goal**: Bracket-style tournament selection is available as an explicit, cost-gated opt-in, never a default posture — the highest-multiplier fan-out shape, proven live before it ships.
**Depends on**: Phase 56 (fan-out primitive), Phase 58 and Phase 59 (reuses both patterns' proven reduce steps)
**Requirements**: FAN-05
**Success Criteria** (what must be TRUE):

  1. A tournament dispatch computes and reserves its full `N·(1+K)+1` budget up front before any bracket Job dispatches.
  2. Tournament judging runs as a bracket (O(n)), never round-robin.
  3. Tournament is off by default and only activates via explicit opt-in config.
  4. A live single-node kind run proves the tournament's highest-multiplier shape stays within its reserved budget and concurrency ceiling.

**Plans**: 20 plans in 16 waves (61-09/61-10 = gap-closure round 1, credproxy sidecar race; 61-11..61-16 = gap-closure round 2, the verify-tail + settlement/merge spine surfaced by 61-VERIFICATION.md + 61-REVIEW.md, closed by root fixes and one completing live re-lap; 61-17..61-20 = gap-closure round 3, the aggregate-cap regression the round-2 label stamp introduced plus the residual cost-gate/durability legs -- all code-level, no billable lap)
**Research**: true

Plans:
**Wave 1**

- [x] 61-01-PLAN.md — CRD foundation: ReduceSpec.Strategy enum += tournament + TournamentRequest{N,Prompt} on Plan/Phase/Milestone specs + schema-test flip (wave 1)
- [x] 61-02-PLAN.md — Chart config surface: tournament_defaults.go fail-closed parse (reuses VerifyPanel) + tournament.levels.* OFF-by-default block + manager flag + Deps.TournamentDefaults (wave 1)

**Wave 2** *(blocked on Wave 1)*

- [x] 61-03-PLAN.md — Reduce core: switch arm + whole-shape N·(1+K)+1 reservation + deterministic rank/tie-break + fail-closed per-candidate collection + N·K panel dispatch (parks at merge seam) (wave 2)

**Wave 3** *(blocked on Wave 2)*

- [x] 61-04-PLAN.md — Merge stage (graft): synthetic (N+1)th member on the rung-planner path + winner re-stamp + unmodified winner-carry + D-06 re-entry + system_merge.tmpl (wave 3)
- [x] 61-05-PLAN.md — Trigger surface: triggerTournamentRound at all four seams, both trigger legs, TournamentN envelope injection + D-12 mutual-exclusion park (wave 3)

**Wave 4** *(blocked on Wave 3)*

- [x] 61-06-PLAN.md — Round-record provenance (salvage bracket scores/tie-break/merge provenance, redacted, prune-after-stage) + planner emission directive on {phase,milestone,project}_planner.tmpl + ratchet co-bump (wave 4)

**Wave 5** *(blocked on Wave 4)*

- [x] 61-07-PLAN.md — Cheap-tier kind mechanics lap (both legs + over-maxShape rail + D-12 park, stub images, zero spend) + fixture + ci.yaml-only gates (wave 5)

**Wave 6** *(blocked on Wave 5, checkpoint)*

- [x] 61-08-PLAN.md — SC4 live billable plan-seam proof (both trigger legs, full D-15 assertions) + operator sign-off (wave 6, checkpoint)

**Wave 7** *(gap closure — blocked on Wave 6)*

- [x] 61-09-PLAN.md — Root-fix the credproxy sidecar startup race: RED-first regression + exec StartupProbe/ReadinessProbe (reach the loopback bind, gate the main container) + -check-ready credproxy mode + remove dead TIDE_PROXY_LISTEN; loopback bind preserved (wave 7)

**Wave 8** *(gap closure — blocked on Wave 7, checkpoint)*

- [x] 61-10-PLAN.md — Re-lap 61-08 Task 1 with the credproxy race fixed: independently observe D-15 assertions 4-5 (bracket record + graft provenance staged; merged artifact via winner-carry, re-verified by the standing tier) live + operator sign-off (wave 8, checkpoint)

**Wave 9** *(gap closure round 2 — blocked on Wave 8; disjoint files, parallel)*

- [x] 61-11-PLAN.md — Class 1 verify-tail root fixes: Defect A (stamp the merge member's tidepool-role label so succeededTaskBranches excludes its phantom branch) + WR-03 (same label absorbs the conservative self-halt) + Defect B (drive a plan-rung tournament winner's host Plan into the standing plan-check verify tier) (wave 9)
- [x] 61-12-PLAN.md — Settlement/close-out spine: CR-01 (RollUpUsage + release every -seat<i> slot once, marker-gated, winner + zero-clear paths) + CR-02 (hard-failed tournament round escalates the seam via exhaustFilterHardFail + releases seats) (wave 9)

**Wave 10** *(gap closure round 2 — blocked on Wave 9; disjoint files, parallel)*

- [x] 61-13-PLAN.md — CR-03: durable TournamentPanelLandedUID marker + bounded persisted decisions so a seat-Job TTL-GC during the merge stage never re-dispatches (re-bills) the N*K panel or flips the winner (wave 10)
- [x] 61-14-PLAN.md — CR-04 (tighten isTournamentMergeMemberTask to the /merge/prompt.md suffix + wedge-proof the promptWriteFailed branch) + WR-04 (point the merge prompt at each runner-up's real children/ product channel) (wave 10)

**Wave 11** *(gap closure round 2 — blocked on Wave 10)*

- [x] 61-15-PLAN.md — WR-01 (a zero-clear tournament round routes to onExhaustion, never a silent filter regen) + WR-02 (degenerate panel seat resolves a real vendor/model and honors the vendor gate) (wave 11)

**Wave 12** *(gap closure round 2 — blocked on Wave 11, checkpoint)*

- [x] 61-16-PLAN.md — Completing live billable re-lap on a fresh kind cluster (images from HEAD carrying 61-11..61-15): observe D-15 assertion 5's second half (standing-tier re-verify), Defect A closed live (wave-integration succeeds), CR-01 settlement (CostSpentCents reflects real spend, TotalReserved back to baseline) + operator sign-off (wave 12, checkpoint)

**Wave 13** *(gap closure round 3 -- blocked on Wave 12)*

- [x] 61-17-PLAN.md — Aggregate-cap regression: exclude the group-less tournament merge member from the tidepool group rails + terminal-skip the empty-group partition, so completing a round never permanently consumes fan-out capacity (wave 13)

**Wave 14** *(gap closure round 3 -- blocked on Wave 13)*

- [x] 61-18-PLAN.md — Cost-gate completeness: WR-01 requireApproval leg releases the N*K seat reservations + WR-02 persisted panel usage lets the panel-landed marker alone close the crash-window re-bill + WR-06 zero-clear re-entry emits one completion metric (wave 14)

**Wave 15** *(gap closure round 3 -- blocked on Wave 14)*

- [x] 61-19-PLAN.md — Merge-stage durability (WR-03): terminal-phase check before the prompt gate, phase-guarded member delete, and durable RoundPromptStagedUID / TidepoolWinnerCarriedUID markers so no 300s reporter-Job TTL window duplicates a billable merge lap or destroys a Succeeded member (wave 15)

**Wave 16** *(gap closure round 3 -- blocked on Wave 15)*

- [x] 61-20-PLAN.md — WR-04 transient panel-read errors retry instead of persisting a fail-closed BLOCKED fold + WR-05 re-entrant bounded plan-verify reachability drive gating the reduce finalize; carries the phase regression gate (wave 16)

### Phase 62: Oversight Command Surface + Full-Loop Observability Provenance

**Goal**: The human's three Oversight functions — culling, goal revision, budget allocation — get first-class verbs at the boundaries that already exist, as declarative spec edits with CLI/dashboard sugar (evidence informs, the human decides; no adaptive gate machinery), and every loop/fan-out shape shipped this milestone is Phoenix-queryable on the existing loop-native conventions. Design: [oversight-command-surface-design.md](notes/oversight-command-surface-design.md).
**Depends on**: Phase 55 (System-loop promotions must exist for provenance coverage), Phase 61 (tournament — the last fan-out shape; the command verbs themselves need nothing new)
**Requirements**: OVR-01, OVR-02, OVR-03, OVR-04, OVR-05, OBS-06
**Success Criteria** (what must be TRUE):

  1. `tide cull <node>` marks a subtree superseded via a declarative spec field: transitive dependents in the global execution DAG are eagerly marked Culled (a new human-decided terminal reason reusing the strict-profile failure contract's shape — the wave-boundary contract is not amended), in-flight pods are killed, siblings and non-dependents keep flowing, and the subtree's allocated-minus-spent refunds to the parent envelope.
  2. `tide rescope <node>` pairs a goal-text edit with the human-named subtree it invalidates: dispatch holds under the node, that level's planner re-runs on the new text, and re-planned artifacts park at the descent gate unconditionally — everything outside the named radius never notices.
  3. Optional per-Milestone/Phase budget envelopes enforce at dispatch time: a breach parks exactly that subtree (a scoped BudgetExhausted mirroring the project-wide halt class) while siblings keep flowing; `tide budget set`/`tide budget move` reallocate, and unset children draw from the nearest ancestor's residual.
  4. `LoopPolicy.Autonomy` and `LoopPolicy.EvaluatorRef` are removed (Go↔Python envelope golden co-bumped) — autonomy stays derived from gate + escalation config, never stored.
  5. All three verbs are proven on a live cluster run — a mid-flight cull that kills and refunds, a rescope whose re-plan parks for approval, and an envelope breach that parks only its subtree.
  6. System-loop promotions, fan-out sibling groups, and Oversight command decisions are queryable in Phoenix on the existing `loop.*`/`evaluation.*` conventions with no bespoke instrumentation.

**Plans**: 18 plans across 8 waves

Plans:
**Wave 1**

- [x] 62-01-PLAN.md — Oversight CRD vocabulary + cull/rescope/budget spec markers (wave 1)
- [x] 62-02-PLAN.md — Shared primitives: dag.ForwardReachable, TotalReservedFor, oversight/tidepool span attrs (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 62-03-PLAN.md — OVR-04 dead-schema removal: Autonomy, EvaluatorRef, VerificationSpec.Evaluator (wave 2)
- [x] 62-04-PLAN.md — Cull cascade engine: transitive mark + kill-now, CullReconciler + RBAC (wave 2)
- [x] 62-05-PLAN.md — Loop-native provenance: oversight spans, System-loop promotion spans, sibling-group correlation, Phoenix recipes (wave 2)
- [x] 62-06-PLAN.md — CLI: kind/name addressing + `tide cull` (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 62-07-PLAN.md — Subtree spend derivation + Task settled-cost wiring + cull refund (wave 3)
- [x] 62-08-PLAN.md — Rescope: hold, kill, re-plan, unconditional park, supersede-on-approval (wave 3)
- [x] 62-09-PLAN.md — CLI: `tide rescope`, `tide budget set|move`, describe-budget envelopes (wave 3)

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 62-10-PLAN.md — Budget envelope enforcement, scoped BudgetExhausted, oversight dispatch holds, node-scoped resume (wave 4)
- [x] 62-11-PLAN.md — Dashboard oversight wire fields (GET-only, additive) (wave 4)

**Wave 5** *(blocked on Wave 4 completion)*

- [x] 62-12-PLAN.md — Dashboard SPA oversight display + copy-command affordances (wave 5)
- [x] 62-13-PLAN.md — kind Layer B oversight-verbs specs (real pod kill, scoped park) (wave 5)

**Wave 6** *(blocked on Wave 5 completion)*

- [x] 62-14-PLAN.md — OVR-05 live three-verb proof + OBS-06 Phoenix leg + ci-gate sweep (wave 6)

**Wave 7** *(gap closure — the two defects the 62-14 live proof surfaced and recorded)*

- [x] 62-15-PLAN.md — Gap: rescope-supersede roll-up must spare its own anchor + live re-lap (wave 7)
- [x] 62-16-PLAN.md — Gap: manager-side `oversight.resume` span for the scoped budget-park lift (wave 7)

**Wave 8** *(gap closure — the two defects the HUMAN-UAT live check surfaced and diagnosed)*

- [x] 62-17-PLAN.md — Gap (BLOCKER): dashboard detail surface dead on the shipped chart — batch/jobs RBAC + render-gate floor + fail-open spend index + live proof (wave 8)
- [x] 62-18-PLAN.md — Gap (minor): open node panel goes stale on envelope/condition changes — debounced SSE-driven detail refresh (wave 8)

### Phase 63: Multi-Provider Endgame + CLI-Deprecation Decision

**Goal**: The authoring/executor image dispatches through `init_chat_model` across providers, credproxy is provider-aware, and the accumulated rung evidence resolves the CLI-deprecation decision — the milestone's closing move, sequenced after the ladder proves out.
**Depends on**: Phase 60 (executor rung proven), Phase 57 (planner rungs proven)
**Requirements**: PROV-01, PROV-02, PROV-03, PROV-04, MIG-06
**Success Criteria** (what must be TRUE):

  1. The authoring image resolves its model via `init_chat_model`, dispatching the same envelope through both Anthropic and OpenAI.
  2. credproxy classifies billing-exhaustion and routes upstream per-provider — no longer a singular hardcoded Anthropic matcher/URL.
  3. Each enabled provider passes a conformance suite (golden verdict fixture + child-CRD round-trip) before it can be selected anywhere, failing closed on nonconformance.
  4. A new provider's pricing rows are empirically probed and covered by the drift-check mechanism before that provider dispatches billable work. *(Recorded operator override, CONTEXT D-15: the "empirically probed" clause is waived — OpenAI rows are transcribed from the published pricing page and extended into the weekly drift check; no console-verified replay. The satisfied concept is rows-exist-and-are-drift-watched before billable dispatch.)*
  5. A recorded decision doc (parity table per role, cost deltas, incident list) resolves deprecate/retain-as-fallback/retain for the CLI runtime, wired into chart defaults. *(Posture pre-decided at the phase discussion, CONTEXT D-01/D-02: DEPRECATE with immediate code removal — the phase records the decision and executes the removal rather than parking for it.)*

**Plans**: 14 plans in 8 waves

Plans:
**Wave 1**

- [x] 63-01-PLAN.md — MIG-06 recorded CLI-deprecation decision doc: parity table, cost deltas, incident list, removal scope + survivor set (wave 1)
- [x] 63-02-PLAN.md — Operator-funded OpenAI key checkpoint + live authentication pre-flight (wave 1, checkpoint)
- [x] 63-03-PLAN.md — EnvelopeIn wire extension: provider.params + judge reduce context, Go↔Python golden co-bump (wave 1)
- [x] 63-04-PLAN.md — credproxy provider-prefixed route table + OpenAI quota-exhaustion matcher + per-provider key wiring (wave 1)
- [x] 63-05-PLAN.md — Pricing relocation to internal/pricing with OpenAI rows + two-provider drift check + PROV-04 D-15 annotation (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 63-06-PLAN.md — init_chat_model construction + langchain-openai pin + provider-scoped params allowlist (wave 2)
- [x] 63-07-PLAN.md — Per-provider secretRef + both base-URL envs + D-06 vendor-requires-model fail-closed + D-11 halt coverage (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 63-08-PLAN.md — Reduce-role port to the LangGraph image: sibling-table prompt, zero-tool judge, validated winner on the wire (wave 3)

**Wave 4** *(blocked on Wave 3 completion)*

- [x] 63-09-PLAN.md — PROV-03 conformance suite: three-leg live driver, record format, enabled-vendor coupling gate, Anthropic mechanics lap (wave 4)

**Wave 5** *(blocked on Wave 4 completion)*

- [x] 63-10-PLAN.md — OpenAI TLS/credproxy smoke + three-leg billable conformance laps + D-13 gate flip in the record commit (wave 5)
- [x] 63-14-PLAN.md — Gap closure: ordinary-planner Task-child emission via inline prompt + reporter write site, gate-command output persistence, read-only-sandbox gate root-fix, Anthropic all-PASS re-lap (wave 5, gap closure)

**Wave 6** *(blocked on Wave 5 completion)*

- [x] 63-11-PLAN.md — Live tidepool reduce proof on the LangGraph image, then the chart + manager default image flip (wave 6)

**Wave 7** *(blocked on Wave 6 completion)*

- [x] 63-12-PLAN.md — CLI runtime removal: packages, binary, spike, image, build/release/chart surface (wave 7)

**Wave 8** *(blocked on Wave 7 completion)*

- [x] 63-13-PLAN.md — Samples/fixtures/CI/docs repoint + full phase gate sweep including the ci-only gates (wave 8)

## Progress

| Phase | Milestone | Plans Complete | Status | Completed |
|-------|-----------|----------------|--------|-----------|
| 1–11 (see archive) | v1.0.0 | 137/137 | Complete | 2026-06-11 |
| 12–17 (see archive) | v1.0.1 | 38/38 | Complete | 2026-06-13 |
| 18–21 (superseded) | v1.0.2 (Ebb) | 14/14 | Complete (superseded) | 2026-06-16 |
| 22–26 (see archive) | v1.0.2 (Spring Tide) | 19/19 | Complete | 2026-06-17 |
| 27–29 (see archive) | v1.0.3 | 14/14 | Complete | 2026-06-22 |
| 30 (see archive) | v1.0.5 | 3/3 | Complete | 2026-06-27 |
| 31–33 (see archive) | v1.0.6 | 8/8 | Complete | 2026-06-29 |
| 34–41 (see archive) | v1.0.7 | 51/51 | Complete | 2026-07-15 |
| 42–47 (see archive) | v1.0.8 | 32/32 | Complete | 2026-07-17 |
| 48–53 (see archive) | v1.0.9 | 46/46 | Complete | 2026-07-21 |
| 54. Runtime Selection Foundation + Obs Gap Closure | v1.0.10 | 5/5 | Complete    | 2026-07-22 |
| 55. System Loop — Eval-Gated Promotion Machinery | v1.0.10 | 8/8 | Complete    | 2026-07-23 |
| 56. Shared Fan-Out + Reduce Primitive + Cost/OOM Rails | v1.0.10 | 10/10 | Complete    | 2026-07-24 |
| 57. Write-Capable LangGraph Authoring Image — Planner Rungs | v1.0.10 | 23/23 | Complete   | 2026-07-30 |
| 57.1 Planner Rung Ladder Completion — phase/milestone/project | v1.0.10 | 8/8 | Complete    | 2026-08-01 |
| 58. Adversarial Verification (Judge Panel) | v1.0.10 | 6/6 | Complete    | 2026-08-01 |
| 59. Generate-and-Filter at Planner Seams | v1.0.10 | 14/14 | Complete    | 2026-08-03 |
| 60. Executor Rung Migration | v1.0.10 | 12/12 | Complete    | 2026-08-04 |
| 61. Tournament Selection (Cost-Gated Opt-In) | v1.0.10 | 20/20 | Complete    | 2026-08-06 |
| 62. Oversight Command Surface + Full-Loop Provenance | v1.0.10 | 18/18 | Complete    | 2026-08-07 |
| 63. Multi-Provider Endgame + CLI-Deprecation Decision | v1.0.10 | 14/14 | Complete    | 2026-08-12 |

### Phase 64: Address tech debt: usage population + integration seams (D-1, F1, F2, F3)

**Goal:** The four v1.0.10 milestone-audit tech-debt items are closed at the root: real token usage and cost settle on the wire from every dispatch (D-1), the last raw-cast verdict chokepoint fails closed (F1), the cull cascade and tidepool machinery agree on what "terminal" and "released" mean (F2), and no shipped CRD artifact names a removed image (F3).
**Requirements**: none in REQUIREMENTS.md — scope contract is the audit item set {D-1, F1, F2, F3} (`.planning/v1.0.10-MILESTONE-AUDIT.md` frontmatter `tech_debt` + §6)
**Depends on:** Phase 63
**Success Criteria** (what must be TRUE):

  1. A verify-panel seat's non-canonical `gateDecision` string classifies BLOCKED instead of behaving as approved-equivalent inside the dominance/quorum/worst fold (F1).
  2. A culled tidepool sibling counts as terminal for reduce readiness and wave capacity, and never counts toward `reduce.minSuccess` (F2).
  3. Culling a sibling mid-round releases its derived `<uid>-filter` / `<uid>-filter-seat<i>` reservations, and the cull refund measures those same reservations before releasing them (F2).
  4. Every dispatch through the LangGraph image writes a populated `usage` block — summed across the agent loop, priced in-pod against a golden-pinned table honoring `TIDE_PRICING_OVERRIDES_JSON` — on both `out.json` and the termination stub, including the failure paths (D-1).
  5. A live cheap-tier billable lap shows non-zero `Task.status.loopStatus.costCents` and non-zero `Project.status.budget.costSpentCents`, operator-approved (D-1).
  6. Neither shipped CRD YAML references `tide-claude-subagent` (F3).

**Plans**: 7 plans in 3 waves

Plans:
**Wave 1**

- [x] 64-01-PLAN.md — F1 panel-seat verdict re-derivation through ClassifyVerdict + fold invariant test; F3 stale CRD image example + `make manifests` (wave 1)
- [x] 64-02-PLAN.md — F2 readiness half: Culled as a terminal phase in tidepool readiness, terminal-count, and wave-capacity accounting (wave 1)
- [x] 64-03-PLAN.md — F2 reservation half: derived-key release + cull-scoped committed measurement + first cull×tidepool regression test (wave 1)
- [x] 64-04-PLAN.md — D-1 pricing port: Go-emitted price-table golden, `verifier/pricing.py`, in-pod `TIDE_PRICING_OVERRIDES_JSON` merge (wave 1)
- [x] 64-05-PLAN.md — D-1 producer primitives: agent-loop usage aggregation + `usage` keyword on both wire writers, pinned by the shared golden (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [x] 64-06-PLAN.md — D-1 threading: one cost-assembly site + `usage` on all 14 terminal writes, success and failure paths (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [x] 64-07-PLAN.md — D-1 live billable proof on a fresh kind cluster + operator sign-off (wave 3, checkpoint)

### Phase 64.1: Fix tide-push Job-name collision: artifact push starves boundary push, run branch can silently miss approved task commits (INSERTED)

**Goal:** `triggerArtifactPush` and `triggerBoundaryPush` no longer share a Job name, so an artifact-stage push can never starve a boundary push, and `BoundaryPushed=True` means task branches integrated AND run branch pushed.

**Success Criteria** (what must be TRUE):

  1. The artifact-stage push and the boundary push for one Project carry different deterministic Job names, and every production site computing either name resolves through one shared helper (D-01).
  2. `triggerArtifactPush` defers with `errGitWriterBusy` while another git-writer Job is in flight, symmetric with `triggerBoundaryPush`'s existing D-02 gate (D-01).
  3. `maybeTriggerTaskFindingsPush` still suppresses a redundant dispatch when EITHER push class already carries the Task's entry — the cross-class piggyback survives the split (D-01).
  4. A deterministic fake-client regression test forces the collision ordering and fails RED at HEAD before the fix lands; no live kind lap is required (D-03).
  5. A succeeded boundary push whose integrated-branch set is a strict subset of the currently Succeeded task branches is superseded, not latched as terminal; unstamped pre-64.1 Jobs still go terminal unchanged (D-02).

**Requirements**: no REQ-IDs mapped (inserted defect phase) — acceptance is CONTEXT.md decisions D-01, D-02, D-03
**Depends on:** Phase 64
**Plans:** 1/3 plans executed

Plans:
**Wave 1**

- [x] 64.1-01-PLAN.md — D-01 prerequisite: one shared helper owns every tide-push Job name; findings-push piggyback becomes name-class-aware (wave 1)

**Wave 2** *(blocked on Wave 1 completion)*

- [ ] 64.1-02-PLAN.md — D-01/D-03 the fix: RED-first collision regression, artifact push onto its own name, symmetric git-writer busy gate, fixtures re-pointed (wave 2)

**Wave 3** *(blocked on Wave 2 completion)*

- [ ] 64.1-03-PLAN.md — D-02 semantics: integrated-branch provenance stamp, `isStaleIntegrationPush` supersede, honest `BoundaryPushed` condition message (wave 3)
