# Phase 57: Write-Capable LangGraph Authoring Image — Planner Rung Migration - Context

**Gathered:** 2026-07-24
**Status:** Ready for planning

<domain>
## Phase Boundary

Three deliverables, ending with all four planner rungs live on LangGraph:

1. **A write-capable LangGraph authoring image** (MIG-01) — the write-capable inversion of the read-only verifier: hand-authored `@tool` functions (no deepagents), commit-in-pod via the existing two-tier git model (agent identity in pod; `tide-push` keeps remote creds), behind the **unchanged** `pkg/dispatch.Subagent` + envelope seam. Per Phase 54 D-09 (binding on this phase), this UNIFIES with the existing verifier image into ONE generic role-gated image.
2. **Schema-constrained child-CRD emission** (MIG-02) — the verifier's `ToolStrategy` pattern pointed at `ChildCRDSpec`, replacing prompt-and-parse for LangGraph-authored levels; the reporter/`MaterializeChildCRDs` path stays byte-identical for CLI-authored levels (mixed fleets).
3. **The evidence-gated rung ladder** (MIG-04, SYS-02) — a shadow-pair comparison riding the Phase-56 fan-out primitive as a real N=2 consumer, producing evidence that parks at the SYS-01 approval gate for human rung approval, with per-rung rollback to the CLI runtime.

**Definition of done: ALL FOUR planner rungs (project/milestone/phase/plan) promoted and running on LangGraph.** Not "machinery shipped and some rungs cleared" — the phase closes when every planner rung has cleared the floor and been human-approved (D-05).

**Framing correction locked during discussion (supersedes the comparative reading of MIG-04):** the migration is motivated by *structural* CLI limitations a quality judge cannot see — unfixable cross-pod caching (CACHE-01's `cch` nonce), vendor lock-in, the dead `Provider.Params` allowlist, and prompt-and-parse fragility. Promotion therefore gates on an **absolute floor**, never on out-scoring the CLI (D-04).

Not in scope: the task-executor rung (Phase 60, MIG-05), multi-provider `init_chat_model` / provider-aware credproxy / the CLI-deprecation decision (Phase 63, PROV-01..04 + MIG-06), FAN-03 general per-sibling diversity beyond what the shadow-pair needs (Phase 58), FAN-04 generate-and-filter (Phase 59), OBS-06 Phoenix provenance (Phase 62).

</domain>

<decisions>
## Implementation Decisions

### Promotion gate & phase completion

- **D-04: The gate is an ABSOLUTE FLOOR, not a contest.** A rung promotes when the LangGraph artifact clears a correctness/usability floor on the fixture — valid schema-constrained children, faithful decomposition, no catastrophic regression — **not** when it out-scores the CLI. Rationale (user, locked): the CLI is disqualified on structural grounds a quality judge cannot measure (caching, vendor lock-in, dead params), so gating a structurally-motivated migration on a comparative quality metric is the wrong instrument. The human still approves every rung at the SYS-01 park.
- **D-05: ALL FOUR rungs promote — no escape hatch.** The phase does not close until project/milestone/phase/plan all run on LangGraph. No pre-declared iteration budget, no auto-fallback-to-CLI, no "stays CLI" recorded outcome. A rung that resists gets iterated until it clears the floor. Planner explicitly must NOT plan a partial-migration exit.
- **D-06: Bottom-up rung order — plan → phase → milestone → project.** Lowest blast radius first (a bad plan-level decomposition damages one plan's tasks; a bad project-level one poisons the whole tree), most-exercised path, cheapest and richest fixtures. Confidence compounds upward.
- **D-07: Iterate cheap, promote billable.** Iteration laps run on a cheap model tier / stub fixtures to shake out mechanics; each rung's ACTUAL promotion decision runs a real billable shadow-pair on the production tier, attached to the verification record — honoring the per-new-surface live-billable-proof rule four times without an unaffordable iteration tail.

### Shadow-pair mechanism (SC3 — real fan-out consumer)

- **D-01: Minimal per-sibling override on the Phase-56 primitive.** `ExpandTidepool` (`internal/reporter/materialize.go:449-464`) `DeepCopy`s ONE base spec per sibling today — there is no per-sibling image override, so a divergent CLI-vs-LangGraph pair cannot be expressed. Add an optional per-sibling override (image; vendor/model if cheap) to `TidepoolSpec`/`ExpandTidepool`. Shadow-pair = literal N=2, sibling-0 CLI image, sibling-1 LangGraph image. **Just enough for divergent siblings** — FAN-03's general "distinct prompts/lenses" diversity stays deferred to Phase 58 (grow-per-consumer). This satisfies SC3's "real N=2 consumer, not a separate bespoke mechanism" and SYS-02's one-mechanism claim.
- **D-02: Head-to-head, evidence-only.** Both runtimes dispatch fresh on the SAME fixture (satisfies MIG-04's "same fixture" wording and SC3's real-N=2). The shadow-pair is an **experiment**: its artifacts are throwaway, never integrated into a production line. The CLI sibling's committed branch is recorded as the `BaselineSnapshot.Ref` (git-committed — satisfies Phase 55's declared-baseline contract, which is deliberately a git ref + prose, NOT a rolling telemetry query). An approved promotion flips live `Levels.<level>.Image` so FUTURE real dispatches use LangGraph.
- **D-03: The judge emits a floor verdict with the CLI as reference.** A `GateDecision`-shaped verdict on the Phase-49 schema answering "does the LangGraph artifact clear the floor?", with the CLI sibling included as a reference point for spotting regressions rather than a score to beat. **Every outcome parks at SYS-01** with both artifacts attached — no auto-promote, no auto-reject, no pre-filter (a match-or-beat pre-filter is exactly the evidence-DECIDED pattern the 2026-07-22 Oversight reframe rejected).

### Image architecture & tool surface

- **D-09: UNIFY NOW into one generic role-gated image** (delivers Phase 54 D-09, which named this phase as where the separate verifier image is superseded). One codebase, one published image, one entrypoint; envelope `Role` selects the tool set (verifier → read-only pair; planner → authoring tools). Chart image keys collapse accordingly.
- **D-08: Planner tools + orchestrator-declared allowlisted bash.** Reuse `git_read`; add `read_file`, `write_file`/`edit_file` (confined to the worktree), and a restricted `git_commit`. Plus a narrowly allowlisted command runner following the **`TIDE_GATE_COMMAND` pattern — orchestrator-declared, never model-chosen** (`verifier/tools.py:156-215`: the model may decide WHEN, never WHAT), for cases where a planner must inspect build/test state to decompose well.
- **D-11: Evaluator independence survives unification via a fail-closed registry + the existing pod layers.** Tool registration resolves from envelope `Role` **once at process start** and **fails closed on an unknown/absent Role** (no tools rather than all tools). The existing ReadOnly mount + credential omission + per-class NetworkPolicy stay load-bearing beneath it — a registry bug alone still cannot write. **Ships with a test proving a verify-role dispatch cannot instantiate a write tool.** This preserves the validated Key Decision "evaluator independence is structural, never prompt-enforced" — the invariant that stops an implementation agent from stamping its own verification.
- **D-10: Full CMA-style declarative egress config lands this phase.** Per-dispatch-class `allowed_hosts` + package-manager enablement as chart/CRD config, not just a minimal deny-by-default rule. User previously flagged this as "enterprise and production critical"; a write-capable image that reads untrusted repo content and holds commit capability is the path it exists for. (Carried forward from Phase 54's deferred-ideas list — now promoted into scope.)
  - **D-10 mechanism refinement (locked 2026-07-24, post-research).** The original "likely K8s NetworkPolicy" premise is **refuted**: stock NetworkPolicy is L3/L4 only and cannot express hostname/FQDN allowlisting (NPEP-133 still in-progress), and CNI-specific FQDN extensions (Cilium, GKE) would breach the arbitrary-cluster portability constraint. Research also confirmed **zero NetworkPolicy exists for dispatch pods today** — the two files under `config/network-policy/` are ingress-only and manager-scoped, so D-10 is greenfield, not an extension. Resolution: **the `allowedHosts` config surface is the contract; the enforcement backend is pluggable**, mirroring how this project already abstracts git host / LLM provider / auth model. This phase ships the **default backend only**: a project-owned pinned forward-proxy image (ACL templated from `subagent.egress.<class>.allowedHosts`-shaped chart values) plus a deny-all-except-{proxy, DNS, localhost-credproxy, API-server} NetworkPolicy on dispatch pods — zero cluster dependencies, works on plain kind. The plan **must name the backend seam explicitly** (e.g. `egress.backend`) and **document Istio (`ServiceEntry` + `outboundTrafficPolicy: REGISTRY_ONLY`) as the alternative renderer**, built when someone needs it — **not** this phase. Istio was evaluated and rejected as a default: it fits the shape well (and the usual Job-completion objection is already moot, since dispatch pods run credproxy as a K8s 1.33 native sidecar at `internal/dispatch/podjob/jobspec.go:421-439`), but requiring a mesh control plane to enforce egress for one pod class is the largest hidden host dependency the project could take on and would break its own kind-based test and dogfood loops.
  - **D-10 scope fence.** Egress control is scoped to the **bash/gate-command subprocess network path**, NOT the LLM call path — that traffic already terminates at the localhost credproxy sidecar and never leaves the pod. An egress rule for `api.anthropic.com` on the dispatch pod is a no-op and a tell that the credproxy topology was misread.

### Child-CRD emission (MIG-02)

- **D-12: Pydantic models GENERATED from the CRD `openAPIV3Schema`.** Build-time codegen (datamodel-code-generator or equivalent) from the controller-gen output already in `config/crd/bases/`, so Milestone/Phase/Plan/Task specs are fully typed with **zero hand-mirror drift** — a CRD change regenerates automatically and a breaking change fails the build, not a live run. Fully closes the Phase-10 malformed-child cascade class. Accepted costs: a new codegen step in the Python build; CEL rules do not translate and remain server-side validation.
- **D-13: A structured-output miss routes through the plan-level loop for a bounded re-emit.** Model never calls the emission tool / `structured_response` unset → fail-closed rejection returned as evaluator feedback for a bounded re-emit (the Phase-56 D-10 pattern: "requested N=8, ceiling is 5 — re-emit within bounds"), then `Failed` on exhaustion per Phase 33's zero-children rule. Reuses the existing loop; a transient miss does not burn the whole dispatch.
- **D-14: The image writes `children/*.json` to the PVC IN ADDITION to structured emission.** `out.json` carries the structurally-emitted `childCRDs`, AND the same validated children are persisted to the children dir so `SourcePath` stays meaningful and every downstream consumer behaves identically for CLI- and LangGraph-authored levels. The files are a **serialization of validated output, never a parse source** — that is the distinction from prompt-and-parse.
- **Author-vs-orchestrator field split is preserved** (settled, not re-decided): the image emits `Kind`/`Name`/`Spec` only. `SourcePath` and `SharedContext` are subagent/orchestrator-stamped; the reporter still owns parentRef stamping (defect #17), ownerRef, and the project label.

### Claude's Discretion

- Exact per-sibling override field shape on `TidepoolSpec` (D-01) — whether it carries image only or image+vendor+model; follow house precedence-chain patterns.
- Floor criteria wording and how they render into the comparative judge template (D-03/D-04) — must be concrete and checkable, not "is it good".
- Fixture design per rung (D-06/D-07): which repo/prompt each rung's shadow-pair runs against, cheap-tier model choice, cluster naming; constrained-VM recipe + one-heavy-run-at-a-time discipline apply. No kind clusters are currently up — stand up fresh.
- Codegen toolchain choice and where generated models live in the Python package (D-12); `make verify-langgraph-pins` patch-exact pinning applies to any new dep.
- Unified image naming / chart key collapse mechanics (D-09), and whether the verify tier keeps a distinct image tag during transition.
- NetworkPolicy shape and config surface for D-10; mirror the existing `subagent.defaults`/`subagent.levels` block idiom.
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) must be wired into this phase's verification per the standing v1.0.8/v1.0.9 lesson.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` — Phase 57 goal + SC1–SC3 (structured emission w/ byte-identical CLI reporter path; rung promotes on shadow-pair + human approval w/ per-rung rollback; shadow-pair is a real N=2 fan-out consumer).
- `.planning/REQUIREMENTS.md` — MIG-01, MIG-02, MIG-04, SYS-02 (this phase); MIG-05/MIG-06/PROV-01..04 (Phase 60/63 boundaries this must not pre-build); FAN-03 (the diversity scope D-01 deliberately stops short of).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (nothing new at the dispatch spine; live-billable-proof rule; "wired but never ran the shipped path" defect class; System loop precedes the rungs that consume it).
- `.planning/PROJECT.md` §Key Decisions + §CACHE-01 decision record — the structural CLI limitations motivating D-04's floor framing (the `cch` nonce is unfixable on the CLI path).
- `.planning/notes/langgraph-successor-runtime-strategy.md` — the ladder framing; §"What consolidates onto this one track" names child-CRD emission via structured output as the MIG-02 win.
- `.planning/notes/five-loop-model.md` — loop vocabulary for the D-13 re-emit loop.

### Prior-phase context this phase is bound by
- `.planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-CONTEXT.md` — **D-09 (one generic image, role as config) is binding on this phase**; D-01 (LangGraph is a framework, never a Vendor); D-03 (the image IS the framework selector); D-04 (vendor/model as init args); the deferred CMA-style env config D-10 now promotes into scope.
- `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-CONTEXT.md` — D-01/D-02/D-03 (tidepool materialization + reduce-as-DAG-node), D-07 (branch-per-sibling isolation — shadow-pair siblings each commit to their own branch), D-10 (reject-never-clamp + re-emit-as-evaluator-feedback, the pattern D-13 reuses), D-13 (whole-shape up-front reservation).

### Code touchpoints — emission & reporter path (MIG-02)
- `pkg/dispatch/childcrd.go:44-76` — `ChildCRDSpec` (`Spec` is `runtime.RawExtension`; `SourcePath`/`SharedContext` are NOT model-authored).
- `pkg/dispatch/envelope.go` — `EnvelopeOut.ChildCRDs` (:365), `ChildCount` (:382), `IsEnvelopeComplete` (:445-450), `NewTerminationStub`/`expandedChildCount` (:722-773).
- `internal/subagent/anthropic/subagent.go:250-257` (template render), `:268-296` (CLI invocation), `:431-448` + `readChildCRDs` (:514) — **the prompt-and-parse seam MIG-02 replaces**; `childKindAllowlist` (:490-496).
- `internal/reporter/materialize.go:263` `MaterializeChildCRDs`, `ChildKindAllowlist` (:66-72), `stampParentRef` (:231-244), `buildChildMembers` (:355-419) — the path that stays byte-identical.
- `cmd/tide-reporter/main.go:355-392` — reads `out.json`, resolves parent, idempotency-checks, materializes.

### Code touchpoints — image & tools
- `cmd/tide-langgraph-verifier/verifier/envelope.py:140` `write_envelope_out` — **the exact function to extend with `childCRDs`** (its docstring notes it omits `git`/`childCRDs` today); `write_findings` (:212) idiom.
- `cmd/tide-langgraph-verifier/verifier/agent.py:37-55` — `create_agent` + `ToolStrategy(GateDecision)`, the structured-output wiring MIG-02 points at `ChildCRDSpec`; `RECURSION_LIMIT` (:32) sizing lesson.
- `cmd/tide-langgraph-verifier/verifier/tools.py` — `ALLOWED_GIT_SUBCOMMANDS`/`FORBIDDEN_GIT_OPTIONS` confinement guards (:22-49), `run_gate_command` CR-01 orchestrator-declared-command invariant (:156-215) — **the pattern D-08's allowlisted bash follows**.
- `cmd/tide-langgraph-verifier/verifier/verdict.py`, `redact.py`, `tracing.py` — Go↔Python mirror + shared-golden-fixture house pattern; `Dockerfile`, `requirements.in` (patch-exact pins, `make verify-langgraph-pins`).

### Code touchpoints — dispatch seam, config chain, fan-out
- `pkg/dispatch/subagent.go:33-42` — the `Subagent` interface (unchanged by this phase).
- `internal/subagent/common/prompt_templates.go:93` `LoadPromptTemplate(role, level)`, `PromptTemplateVersion` (:52, bump on template change); `templates/{project,milestone,phase,plan}_planner.tmpl` — the four rungs.
- `internal/controller/dispatch_helpers.go` — `resolveImage` (:901-924), `ResolveProvider` (:449-496), `resolveVendor` (:408), **`levelOverrideKey` (:376-393 — load-bearing: levels are keyed by the artifact PRODUCED, `project→milestone`, `phase→plan`)**, `BuildPlannerEnvelope` (:852-880).
- `api/v1alpha3/project_types.go:194-280` — `SubagentConfig`/`LevelOverrides`/`LevelConfig` (`Image` = framework selector; `Vendor` enum never carries "langgraph").
- `api/v1alpha3/task_types.go:189-227` — `TidepoolSpec`/`ReduceSpec`; `internal/reporter/materialize.go:444-479` `ExpandTidepool` (**D-01's extension point**; its doc already names Phase 57's shadow-pair as the caller); `internal/controller/task_controller.go:344-393` config-declared expansion, `:2854-2886` `buildReduceEnvelopeIn`/`ReduceDispatchContext`; `templates/task_reduce.tmpl`.

### Code touchpoints — promotion machinery (MIG-04 rides unchanged)
- `api/v1alpha3/system_candidate_types.go:51-121` — `SystemCandidate`, `PromotionTarget` (**`Field` already includes `image`; `Level` includes all four planner slots — per-rung promotion needs NO schema change**), `ChangedPaths` (SYS-03 manifest).
- `api/v1alpha3/system_experiment_types.go:29-40` — `BaselineSnapshot` (**a git-committed ref + prose, deliberately NOT a rolling telemetry query** — D-02 is reconciled to this).
- `internal/systemloop/promotion.go:56-144` `ApplyPromotion`/`setLevelField` (:310), `ApplyRollback` (:200-262, restores exact recorded `PreviousValue`), record-before-apply ordering (:48-55).
- `internal/controller/experiment_controller.go:404-455` (evaluator dispatch), `:576-685` (approval park, promotion, rollback annotation); `cmd/tide/approve.go:77-108` `tide approve --system`.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **`verifier/envelope.py:write_envelope_out`** — the concrete MIG-02 shape: a Python image already writes a spec-conformant `EnvelopeOut`; extend it with `childCRDs` and everything downstream is unchanged.
- **`ToolStrategy(GateDecision)` wiring** (`agent.py:50-55`) — the structured-output mechanism, re-pointed at `ChildCRDSpec`. Its live-proven failure mode (unset `structured_response` → prose → fail-closed) is exactly what D-13 handles.
- **`run_gate_command`'s orchestrator-declared-command invariant** — the security shape D-08's allowlisted bash copies verbatim (env-sourced, model-supplied arg discarded, no code path from tool arg to subprocess).
- **`ExpandTidepool`** — already the declared entry point for "Phase 57's shadow-pair (literal N=2)"; D-01 extends it rather than adding a parallel mechanism.
- **`PromotionTarget{Level, Field:"image", Value}` + `ApplyRollback`** — per-rung flip and exact rollback are expressible today with zero schema change.
- **Go↔Python mirror + shared golden fixture** (`verdict.py`, `RunEvidence`) — the parity discipline; D-12 supersedes hand-mirroring for child specs via codegen but the fixture-parity habit still applies.

### Established Patterns
- **Materialize-then-rederive** — waves stay derived; the shadow-pair is materialization, not runtime DAG mutation.
- **Fail-closed everywhere** (verdicts, terminal reasons, config parsing, posture) — D-11's registry and D-13's miss handling both inherit this.
- **Reject-never-clamp + re-emit as evaluator feedback** (Phase 56 D-10) — D-13 is this loop with an emission-validity payload.
- **Benign park with a loud condition** (Phase 54 D-06 `UnsupportedVendor`) — the shape for config-level breaches.
- **Two-tier git model** (agent identity in pod; `tide-push` holds remote creds) + branch-per-sibling (Phase 56 D-07) — the authoring image's commit path needs no new credential surface.
- **Live-billable-proof rule** — every new loop-closing path gets a billable run attached to verification; D-07 applies it once per rung.

### Integration Points
- CRD schema: additive optional per-sibling override on `TidepoolSpec` (v1alpha3, `make manifests` zero-diff discipline, CEL for sanity).
- Chart: unified image key collapse (D-09) + egress/NetworkPolicy config block (D-10) — `charts/tide/values.yaml` is the FIXED contract; chart-first, binary catches up.
- Python build: CRD-schema → Pydantic codegen step (D-12); patch-exact pins for any new dep.
- Planner templates: emission directive changes for LangGraph-authored levels; `PromptTemplateVersion` + goldens + byte ratchets co-bumped in the same commit.

</code_context>

<specifics>
## Specific Ideas

- **The reframe that reset this phase's gate** (user): *"If our goal is to deprecate the CLI due to limitations (no custom caching, vendor lock-in, etc.), then why would we hold back a promotion? When would the LangGraph image work to ensure parity be done?"* — this converted MIG-04's gate from comparative ("match or beat the CLI") to an absolute floor (D-04), and converted the phase's definition of done from "machinery proven on one rung" to "all four rungs promoted" (D-05). The second half of the question exposed a real roadmap gap: **no phase owned the work of making rungs promotable** — Phase 57 now does, explicitly and without an escape hatch.
- The user rejected an iteration-budget escape hatch outright — a stalled rung is to be iterated, not recorded as "stays CLI."
- Consistent thoroughness signal across every fork in this discussion: unify the image now rather than later, full declarative egress config rather than a minimal rule, generated schemas rather than hand mirrors.

</specifics>

<deferred>
## Deferred Ideas

- **FAN-03 general per-sibling diversity** (distinct prompts/lenses/model seats for judge panels) — D-01 builds only the divergent-image override the shadow-pair needs; the general mechanism is Phase 58.
- **Task-executor rung** (MIG-05) and its new agent-loop-quality eval dimensions — Phase 60, explicitly last in the ladder.
- **Multi-provider `init_chat_model`, provider-aware credproxy, CLI-deprecation decision** — Phase 63. Note: with all four planner rungs on LangGraph at this phase's close, Phase 63's decision inherits substantially more evidence for the planner half.
- **CACHE-F1 (cross-pod prompt caching via `cache_control` breakpoints)** — the LangGraph runtime is the expected fix vehicle, but realizing the cache benefit is not scoped here; re-point the todo once the authoring image ships.
- **Default MCP servers in the authoring image** (carried from Phase 54's deferred list) — token efficiency / execution efficacy; still unscheduled.
- **Custom-image contract documentation** (carried from Phase 54) — what a third-party image must read/write.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` (score 0.6, keyword-only match on "phase/subagent") — explicitly deferred in REQUIREMENTS.md Future Requirements; no v1.0.10 requirement touches it. Related to this phase's runtime but not in scope.
- `2026-07-03-signed-commits-verified-badge.md` (score 0.4) — GPG scope (SIGN-02/03/04), Future Requirements; weak match.

</deferred>

---

*Phase: 57-Write-Capable LangGraph Authoring Image — Planner Rung Migration*
*Context gathered: 2026-07-24*
