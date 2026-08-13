# Requirements: TIDE v1.0.10 — King Tide

**Defined:** 2026-07-21 (Oversight cluster rewritten 2026-07-22 per the Oversight reframe)
**Milestone:** v1.0.10 — King Tide: Five Loops, One Successor Runtime, Dynamic Workflows
**Sources:** `.planning/research/SUMMARY.md` (+ STACK/FEATURES/ARCHITECTURE/PITFALLS, committed `c00a7ffc`), `notes/langgraph-successor-runtime-strategy.md`, `notes/five-loop-model.md`, `notes/sounding-dynamic-orchestration-design.md` (fan-out/cost framing only — not pre-approved scope), `notes/oversight-reframe-2026-07-22.md` + `notes/oversight-command-surface-design.md` (the OVR cluster's governing design)

## v1.0.10 Requirements

### Authoring Migration (MIG) — the evidence-gated ladder

- [x] **MIG-01**: A write-capable LangGraph authoring image exists behind the unchanged `pkg/dispatch.Subagent` envelope seam — verifier pin set reused, hand-authored `@tool` functions (no deepagents), commit-in-pod via the existing two-tier git model (agent identity in pod; `tide-push` keeps remote creds)
- [x] **MIG-02**: Child-CRD emission from the LangGraph image is schema-constrained structured output (the verifier's `ToolStrategy` pattern pointed at `ChildCRDSpec`) — replacing prompt-and-parse for LangGraph-authored levels; the reporter path stays byte-identical for CLI-authored levels (mixed fleets)
- [x] **MIG-03**: Per-rung runtime selection resolves through the existing config chain — `ResolveProvider` generalizes past hardcoded `"anthropic"` so `LevelConfig`/chart defaults can select vendor per level, replacing the three hand-rolled inline `Vendor: "langgraph"` sites
- [x] **MIG-04**: Each planner rung promotes only on evidence plus human approval — a shadow-pair comparison (both runtimes dispatch the same fixture; comparative judge on the Phase-49 verdict schema) gated through the System loop's promotion machinery (SYS-02), the promotion decision parked at the SYS-01 approval gate for the human, with per-rung rollback to the CLI runtime
- [x] **MIG-05**: The task-executor rung migrates last, gated on new agent-loop-quality eval dimensions (tool-loop behavior, commit protocol fidelity) added to the harness BEFORE the rung is judged — the research-flagged build gap, closed not skipped — and promotes only via the SYS-01 evidence-plus-human-approval park
- [x] **MIG-06**: The CLI-deprecation decision is a recorded artifact — a decision doc driven by the accumulated rung evidence (parity table per role, cost deltas, incident list), with the chosen posture (deprecate / retain-as-fallback / retain) wired into chart defaults

### Multi-Provider Endgame (PROV)

- [x] **PROV-01**: The authoring image resolves its model via `init_chat_model` so provider selection is config, not code — Anthropic + OpenAI (`langchain-openai`, native `ProviderStrategy` structured output) both dispatchable through the same envelope
- [x] **PROV-02**: credproxy is provider-aware — per-provider upstream base URLs and billing-exhaustion classification (today: singular `UpstreamBaseURL`, Anthropic-string matcher), with the existing HMAC/token flow preserved
- [x] **PROV-03**: A per-provider conformance suite proves the Phase-49 golden verdict fixture and the MIG-02 child-CRD emission round-trip on every enabled provider BEFORE that provider ships — structured-output mechanisms differ (tool-forcing vs `json_schema`); fail-closed on nonconformance
- [x] **PROV-04**: New provider pricing rows are empirically probed (the CACHE-01/pricing-drift lesson: never assume) and covered by the drift-check mechanism before a provider can dispatch billable work
  - **D-15 annotation (recorded operator override, Phase 63 discussion, 2026-08-08):** The requirement's "empirically probed" clause is explicitly waived by operator decision, citing the Phase 62 D-03 concept-over-letter precedent ("think concepts, not words"). The concept that IS satisfied: per-provider pricing rows exist and are covered by the drift-check mechanism BEFORE that provider dispatches billable work — OpenAI's rows are transcribed from the published pricing page (`internal/pricing/pricing.go`) and drift-watched weekly (`hack/check-pricing-drift-openai.sh`), rather than empirically probed against a billing console. Full decision text: `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-CONTEXT.md` D-15.

### System Loop (SYS)

- [x] **SYS-01**: Generic eval-gated promotion machinery exists — a candidate (template/prompt/runtime/config change) is dispatched through the eval harness against a trailing baseline and produces an evidence packet that parks at the existing approval-gate machinery for the human promotion decision (evidence is necessary, human approval is sufficient — never an autonomous promotion), with a TESTED rollback path; candidate identity/version and experiment outcome are recorded artifacts
- [x] **SYS-02**: The LangGraph rung ladder (MIG-04/05) rides SYS-01 as its first consumer — one promotion mechanism, not a parallel bespoke system
- [x] **SYS-03**: System-loop anti-gaming is structural — a candidate change that also touches its own evaluator/baseline/fixtures in the same experiment is a system escalation, never a promotion (the Task-loop actor-separation invariant one level up), enforced by manifest intersection not prompt
- [x] **SYS-04**: Eval/shadow spend is budget-capped through the existing reservation accounting — System-loop experiments and MIG shadow-pairs reserve and settle like any dispatch; a capped eval budget halts experiments, never production work

### Oversight Command Surface (OVR) — evidence informs, the human decides

Rewritten 2026-07-22: the prior OVR-01..06 (adaptive gate policy + classifier corpus) drifted from "evidence-gated" to "evidence-DECIDED" and were rejected — see `notes/oversight-reframe-2026-07-22.md`. The Oversight loop is the human's command surface: goals get set, budgets get allocated, work gets culled. Governing design: `notes/oversight-command-surface-design.md`.

- [x] **OVR-01**: A first-class cull verb exists — `tide cull <node>` sets a declarative superseded marker on the target's spec; transitive dependents in the global execution DAG are eagerly marked Culled (a new human-decided terminal reason reusing the strict-profile failure contract's shape — the sacred wave-boundary contract is not amended); in-flight pods in the subtree are killed; siblings and non-dependents keep flowing; the subtree's allocated-minus-spent refunds to the parent budget envelope
- [x] **OVR-02**: A first-class rescope verb exists — a goal edit always carries a human-named blast radius (`tide rescope <node>`): dispatch holds under the node, the goal text is edited, that level's planner re-runs, and re-planned artifacts park at the descent gate UNCONDITIONALLY (never gate-config-dependent); everything outside the named radius is untouched
- [x] **OVR-03**: Budget allocation is sparse, human-set envelopes — an optional per-Milestone/Phase `spec.budget` envelope enforced at dispatch time against subtree spend; a breach parks exactly that subtree (a scoped BudgetExhausted mirroring the project-wide BillingHalt class) while siblings flow; `tide budget set`/`tide budget move` reallocate; unset children draw from the nearest ancestor's residual
- [x] **OVR-04**: The command model is declarative — culled markers, goal text, and budget envelopes are spec fields on Project/child CRDs; CLI verbs and dashboard actions are patch-sugar over the same fields; no stored decision log (the dead-config class); `LoopPolicy.Autonomy` and `LoopPolicy.EvaluatorRef` are REMOVED (zero consumers, carried-never-resolved; Go↔Python envelope golden co-bumped) — autonomy stays derived from gate + escalation config
- [x] **OVR-05**: The command surface is proven live — a real cluster run demonstrates a mid-flight cull (kills, cascades, refunds), a rescope (holds, re-plans, parks for approval), and an envelope breach (parks only its subtree), per the per-new-surface live-proof rule

### Dynamic Workflows (FAN)

- [x] **FAN-01**: A shared N-way fan-out + reduce primitive exists — one logical node dispatches N sibling Jobs with a reduce/aggregation step, generalizing the existing `ChildCount` succession-gating; waves stay derived, no runtime DAG mutation; the MIG-04 shadow-pair is its degenerate N=2 consumer
- [x] **FAN-02**: Cost/OOM rails land in the SAME phase as the first fan-out shape — per-shape `maxShape` bounds + a per-wave aggregate cap + reservation accounting for every fanned Job, proven under load on kind (run-2b OOM precedent) before any second shape ships
- [x] **FAN-03**: Adversarial verification runs at verify seams — N independent refuter-evaluators with a deterministic reduce policy (quorum/dominance rules recorded in config), diversity-aware (distinct prompts/lenses), riding the existing verdict schema
- [x] **FAN-04**: Generate-and-filter runs at planner seams — N candidate artifacts generated in parallel, judged on the shared verdict schema, winner proceeds (with runner-up salvage recorded), bounded by FAN-02 rails
- [x] **FAN-05**: Tournament selection is available as an explicit cost-gated opt-in — bracket (O(n)) not round-robin, budget precomputed from the `N·(1+K)+1` shape and reserved up front, never a default posture

### Observability & Proof (OBS — continues v1.0.9 numbering)

- [x] **OBS-05**: The shipped `SelfInstruments("langgraph")` zero-spans gap is closed — OpenInference LangChain instrumentation + OTLP exporter added to both LangGraph images, spans verified live parenting correctly under the W3C traceparent contract
- [x] **OBS-06**: Every new loop and fan-out shape emits loop-native provenance on the existing `loop.*`/`evaluation.*` conventions — System-loop promotions, fan-out sibling groups, and Oversight command decisions are queryable in Phoenix without bespoke instrumentation

## Future Requirements

Deferred to later milestones:

- **Project-outcome verification** (the mechanism formerly scoped as Phase 63 "Product loop", deferred 2026-07-22) — an independent evaluator judges the completed artifact tree against the Project's outcome prompt; a REPAIRABLE verdict proposes re-planning. If revived: machine-initiated new-Milestone authoring is a *rescope proposal* that parks at the approval gate UNCONDITIONALLY (goal-setting is Oversight territory), never gate-config-dependent.
- **Product-loop external-signal daemon** — continuous backlog triage (GitHub-issues-style) feeding real external signals (issues, logs, user feedback) into Projects; the five-loop model's long-run vision. The name "Product loop" is reserved for this arc.
- **Freeze/thaw verb** — reversible dispatch hold (`.planning/seeds/freeze-thaw-verb.md`); deliberately excluded from the v1 Oversight surface.
- **protectedPaths rails** — approval-park on high-risk path globs (`.planning/seeds/protected-paths-rails.md`); a rail, not a verb.
- **Decision-history records** — the minimal-record JSONL decision diary (oversight-reframe note §"Minimal-record fallback") lands ONLY with a real consumer, per the grow-per-consumer rule (Phase 49 D-06). Any future ML-based Oversight *scoring* is evidence-informing only — the adaptive/auto-adjusting gate-policy concept was rejected outright.
- **Gemini third provider** — dual CA-trust path (`SSL_CERT_FILE` + `REQUESTS_CA_BUNDLE`) unverified through credproxy; structured-output support MEDIUM confidence. Needs its own build spike first.
- **GPG signing (SIGN-02/03/04)** and **CACHE-F1 direct-SDK caching** — carried forward unchanged.

## Out of Scope

| Item | Reasoning |
|------|-----------|
| Adaptive/auto-adjusting gate policy (the original OVR-01..04) | "Evidence-gated" drifted into "evidence-DECIDED" — machinery moving the human's dial. Rejected 2026-07-22; gates stay a human dial that evidence informs. |
| Classifier feature schema + labeled-record corpus (the original OVR-05..06 / Phase 55) | Scaffolding for the rejected adaptive resolver; no consumer this milestone (grow-per-consumer rule). |
| A stored autonomy/decision field on `LoopPolicy` | Autonomy is derived from gate + escalation config; a stored third field is the dead-config-that-can-disagree class (the v1.0.0 `spec.subagent.image` precedent). |
| A second graph engine / cross-pod LangGraph `Send`/supervisor | Locked invariant: waves stay derived, cycles are bugs, no runtime DAG mutation — dynamism lives in-pod and at dispatch seams |
| deepagents dependency in the authoring image | Mock-filesystem abstraction fights real git writes; widens the audit surface of a prompt-injection-exposed write path |
| Hosted eval SaaS (LangSmith evals, promptfoo, DeepEval) | `internal/eval` + the shared verdict schema cover the need; no new external dependency for the System loop |
| Reopening the D-07 `maxIterations=0` clamp at phase/milestone/project | Any future outcome-driven re-planning routes through NEW milestone authoring parked for approval; post-execution rework discards paid work |
| Round-robin tournament judging | O(n²) cost; bracket/cascade shapes only |

## Traceability

<!-- Filled by roadmap creation. Maps REQ-IDs to phases. -->

| Requirement | Phase | Status |
|-------------|-------|--------|
| MIG-01 | Phase 57 | Complete |
| MIG-02 | Phase 57 | Complete |
| MIG-03 | Phase 54 | Complete |
| MIG-04 | Phase 57 | Complete |
| MIG-05 | Phase 60 | Complete |
| MIG-06 | Phase 63 | Complete |
| PROV-01 | Phase 63 | Complete |
| PROV-02 | Phase 63 | Complete |
| PROV-03 | Phase 63 | Complete |
| PROV-04 | Phase 63 | Complete |
| SYS-01 | Phase 55 | Complete |
| SYS-02 | Phase 57 | Complete |
| SYS-03 | Phase 55 | Complete |
| SYS-04 | Phase 55 | Complete |
| OVR-01 | Phase 62 | Complete |
| OVR-02 | Phase 62 | Complete |
| OVR-03 | Phase 62 | Complete |
| OVR-04 | Phase 62 | Complete |
| OVR-05 | Phase 62 | Complete |
| FAN-01 | Phase 56 | Complete |
| FAN-02 | Phase 56 | Complete |
| FAN-03 | Phase 58 | Complete |
| FAN-04 | Phase 59 | Complete |
| FAN-05 | Phase 61 | Complete |
| OBS-05 | Phase 54 | Complete |
| OBS-06 | Phase 62 | Complete |

**Coverage:** 26/26 requirements mapped, 0 orphans, 0 duplicates. (Was 30/30 — PROD-01..03 moved to Future Requirements; OVR-01..06 rewritten as OVR-01..05, 2026-07-22.)
