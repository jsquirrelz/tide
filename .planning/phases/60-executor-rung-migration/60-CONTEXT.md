# Phase 60: Executor Rung Migration - Context

**Gathered:** 2026-08-03 (auto mode — recommended option selected at every fork; decisions carried from Phases 56/57/57.1/59 where already locked)
**Status:** Ready for planning

<domain>
## Phase Boundary

The task-executor rung — the last rung of the ladder and "the hardest parity bet" (MIG-05) — migrates to the LangGraph runtime, gated on NEW agent-loop-quality eval dimensions built for it BEFORE it is judged. Three success criteria (ROADMAP):

1. **New eval dimensions exist in the harness first** — tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery — a scheduled build item, not assumed to fall out of the planner rungs (research-flagged: these dimensions don't exist in any form today).
2. **The LangGraph executor writes a real git commit inside the pod** via the existing two-tier git model (agent identity in pod; `tide-push` keeps remote creds), unchanged from the CLI executor's contract (`task_executor.tmpl`: worktree-confined, DeclaredOutputPaths write-scoping, commit-no-push, EnvelopeOut with result/usage/git.headSHA/artifacts).
3. **The rung promotes only through the Phase-55 promotion machinery** — evidence plus human approval per SYS-01, with a tested rollback to the CLI executor.

All four planner rungs already run on LangGraph (Phase 57 + 57.1, closed 2026-08-01) — this phase completes the authoring-stack migration ahead of Phase 63's CLI-deprecation decision.

Not in scope: multi-provider `init_chat_model` / provider-aware credproxy / the CLI-deprecation decision itself (Phase 63, PROV-01..04 + MIG-06), tournament (Phase 61), Oversight verbs + OBS-06 provenance (Phase 62), enriching the standing per-Task verify tier with the new dimensions (deferred — see below), CACHE-F1 cache realization, GPG signing.

</domain>

<decisions>
## Implementation Decisions

### Shadow-pair mechanism at the task rung
- **D-01: Extend the existing rung tidepool machinery — no bespoke experiment mechanism.** `TidepoolSpec.Rung` gains `task` (enum currently `project;milestone;phase;plan`); a task-rung sibling dispatches with envelope `Role="executor"`, `Level="task"`, executor caps, resolving through `Levels.Task` (`levelOverrideKey("task")=="task"` already; `PromotionTarget.Level` enum already includes `task` — promotion needs NO schema change). SYS-02's one-mechanism claim holds: the executor shadow-pair is the same N=2 tidepool the planner rungs rode. The `agent.py` ROLE_REGISTRY comment explicitly reserves the executor entry for this phase.
- **D-02: Rung→Role mapping becomes rung-typed, not hardcoded planner.** The current Rung doc comment ("EVERY sibling dispatches as a PLANNER") predates this phase — a `task` rung dispatches Role="executor" so the shadow-pair exercises the SHIPPED executor path (template, harness contract, caps), never an executor look-alike. Planner rungs keep Role="planner" byte-identically.
- **D-03: Evidence-only experiment (57 D-02 carried).** Both runtimes execute the SAME task fixture fresh; sibling artifacts are throwaway; the fixture diff never integrates into a production line. `succeededTaskBranches`' existing `Rung != ""` exclusion (57-19) already delivers this for free. An approved promotion flips live `Levels.Task.Image` for FUTURE real dispatches.
- **D-04: The winner-carry leg is planner-rung-only — gate it OFF for the task rung, explicitly.** `ensureRungWinnerCarried` → `--require-children` reporter → `failTidepoolWinnerCarriedNothing` is child-CRD machinery; an executor sibling emits ZERO children (its product is a branch diff), so an ungated task-rung winner would structurally hard-fail `WinnerCarriedNothing` on every run. This is a known seam hazard to be handled at design time, not discovered live (the 57-15 cascade class). Same for `siblingChildEvidence`: child-count evidence doesn't apply to the executor rung — see D-06.

### Agent-loop eval dimensions (SC1 — build BEFORE judging)
- **D-05: The four MIG-05 dimensions are the locked set** — tool-loop behavior, commit-protocol fidelity, diff correctness, tool-error recovery — each rendered as concrete, checkable floor criteria (the 57 D-04 house style: "concrete and checkable, not 'is it good'"), with the standing coverage-not-conservatism directive.
- **D-06: Hybrid deterministic-dominant evaluation.** Deterministic sub-checks are computed harness-side and injected as evidence; the v1.0.9 rule carries: **a deterministic failure dominates the LLM judge's approval**. Deterministic half: commit-protocol fidelity (a real commit exists on the sibling's `tide/wt-<uid>` branch; `git.headSHA` matches the branch head; diff paths ⊆ DeclaredOutputPaths; no push attempted) and diff correctness's mechanical half (the fixture's gate command/tests pass against the candidate's worktree). LLM-judged half: tool-loop behavior and tool-error recovery (inherently qualitative), plus diff-correctness intent review — via a NEW executor floor template (the `system_shadow.tmpl` analog for this rung), pinned by render tests not byte ratchets (recorded decision: ratchets cover the five planner/executor templates only).
- **D-07: The floor evaluator judges from a REAL evidence packet, never declared summaries alone.** The planner floor's zero-evidence posture does not transfer (diff correctness needs the diff; tool-loop behavior needs the trace). Evidence per sibling, read from the channel it used (the 57-22 precedent): the branch diff (bounded + redacted via the existing chokepoint), `RunEvidence` + `TerminalReason` off the envelope, and a tool-loop trace summary derived from the per-Task `events.jsonl` / loop-native span data. Delivery follows the pod-side shadow-evidence pattern (260729-lge2 evaluator PVC pre-step) — no manager cross-ns reads.
- **D-08: "The harness" = the promotion machinery's evaluator surface** (`internal/systemloop` evaluator prompts + deterministic evidence builders), extended with the executor dimensions — the same harness that judged the planner rungs, per SYS-02's one-mechanism rule. `internal/eval`'s render/replay tests pin the new template. SC1's ordering is explicit: dimensions land + are render/unit-tested in an earlier plan than any billable rung lap.

### Executor role in the unified image
- **D-09: New fail-closed ROLE_REGISTRY entry `"executor"`.** The role string matches what the Go side already gates on (`IsRepoWriteCapable()`: `Role=="executor" || Rung != ""`) and what `commit.py`'s D-A4 guard already anticipates. Registry resolution stays fail-closed at process start (57 D-11); a verify-role dispatch still cannot instantiate a write tool.
- **D-10: Executor tools = planner's authoring set + a real command-execution capability, bounded structurally.** `git_read`/`read_file`/`write_file`/`edit_file` (worktree-confined) plus command execution for build/test — an executor cannot do real coding work on orchestrator-declared commands alone (the `TIDE_GATE_COMMAND` invariant stays for the verifier role, unchanged). The bounds are structural, not allowlist-based: worktree cwd, the 57 D-10 egress rails (deny-all-except-{proxy, DNS, credproxy, API-server} + forward-proxy backend), execution caps, no ambient credentials. Research should confirm the exact tool mechanics; the structural bounds are the contract.
- **D-11: DeclaredOutputPaths parity is enforced at the commit chokepoint.** The CLI contract ("writes outside that set are rejected by the in-pod harness") must hold identically. Tool-layer rejection on `write_file`/`edit_file` is the early-feedback layer, but the enforcing chokepoint is commit-time: diff paths ⊆ DeclaredOutputPaths verified before the commit lands, fail-closed — bash writes can't route around it.
- **D-12: Commit is deterministic, in-pod, via the image's existing `commit_worktree` machinery — never model-invoked** (the Phase 57 lesson: model-invoked git commit is forbidden; the deterministic Go/Python post-step is the pattern). `git.headSHA` + `artifacts` stamped into EnvelopeOut; two-tier git model unchanged (no push from pod) — SC2 satisfied by construction.
- **D-13: No ChildCRDEmission for the executor role.** Executors produce diffs, not children. EnvelopeOut carries result/usage/git.headSHA/artifacts + `TerminalReason` + `RunEvidence` per the existing executor envelope contract, fail-closed terminal reasons preserved (never a silent success). Whether a typed completion-record response_format is used is discretion.

### Gate framing, promotion & proof
- **D-14: Absolute floor, carried from 57 D-04 — not a contest against the CLI baseline.** The CLI sibling is the reference for spotting regressions only; "the reference artifact is better" is never a failure reason. The roadmap's "against the CLI baseline" wording reads as the reference posture (the same wording arc as MIG-04, which shipped floor-framed after the operator's recorded reframe). The structural CLI disqualifiers (cch nonce, vendor lock-in, dead Provider.Params) are invisible to a quality judge. Every outcome parks at SYS-01 — evidence informs, the human approves.
- **D-15: No escape hatch (57 D-05 carried).** The phase closes when the executor rung is promoted and running on LangGraph. A resisting rung is iterated until it clears the floor — no "stays CLI" recorded outcome, no auto-fallback.
- **D-16: Iterate cheap, promote billable (57 D-07 carried).** Cheap-tier/stub laps shake out mechanics (rung dispatch, evidence plumbing, winner semantics) first; ONE real billable shadow-pair on the production tier is the promotion evidence, attached to the verification record per the live-billable-proof rule.
- **D-17: The full 57.1 proof shape applies:** billable floor lap → SYS-01 operator approval → `tide approve --system` flips `Levels.Task.Image` live → a real post-promotion task-level dispatch proves the transition → exact-`PreviousValue` rollback proven (nil-vs-empty distinguished) → restore. Fresh kind cluster per the constrained-VM recipe; torn down after.
- **D-18: The fixture must exercise all four dimensions.** A real small coding task with a gate command (tests) so tool-loop, commit-protocol, diff-correctness, and error-recovery all produce real signal — a doc-edit fixture would leave half the floor vacuous. Fixture specifics are discretion (Phase 51's red/green task fixtures are the raw material).

### Claude's Discretion
- Exact CRD/enum mechanics for `Rung: task` (CEL, doc-comment updates, `make manifests` zero-diff discipline) and how Rung→Role typing lands in the dispatch helpers.
- Executor floor template wording (concrete checkable criteria + coverage-plus-severity directive; explicit per-item scope per the Opus literal-instruction guidance) and its render-test pinning.
- Evidence-packet format, size discipline, and staging paths (redaction chokepoint applies; bounded diff excerpting for large diffs).
- Command-execution tool mechanics for the executor role (research-informed within D-10's structural bounds); whether a typed completion record ships as response_format.
- Fixture design, cluster naming, cheap-tier model choice for iteration laps (one-heavy-run-at-a-time discipline; no kind clusters are currently up — stand up fresh).
- ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into this phase's verification per the standing v1.0.8/v1.0.9 lesson.
- `make test-int` gates cited in MAKE_EXIT + `^--- FAIL|^FAIL\s` form, never Ginkgo-SUCCESS-only.

</decisions>

<canonical_refs>
## Canonical References

**Downstream agents MUST read these before planning or implementing.**

### Milestone & requirements
- `.planning/ROADMAP.md` §Phase 60 — goal + SC1–SC3 (dimensions-before-judgment; real in-pod commit on the unchanged contract; SYS-01 promotion + tested rollback).
- `.planning/REQUIREMENTS.md` — MIG-05 (this phase); MIG-06/PROV-01..04 (Phase 63 boundary — do not pre-build); SYS-01/SYS-02 (one promotion mechanism; the human park).
- `.planning/STATE.md` §Accumulated Context — v1.0.10 binding constraints (live-billable-proof rule; "wired but never ran the shipped path" defect class; deterministic-dominates-judge; verifier pods count against the Phase-32 concurrency gate; D-G1 `Rung`-in-envelope + `IsRepoWriteCapable` decisions).
- `.planning/PROJECT.md` §Key Decisions + §CACHE-01 record — the structural CLI limitations motivating D-14's floor framing.
- `.planning/notes/langgraph-successor-runtime-strategy.md` — the ladder framing (executor-last).
- `.planning/notes/five-loop-model.md` — loop vocabulary.

### Prior-phase context this phase is bound by
- `.planning/phases/57-write-capable-langgraph-authoring-image-planner-rung-migrati/57-CONTEXT.md` — D-04 floor framing, D-05 no-escape-hatch, D-07 iterate-cheap/promote-billable, D-08 tool posture + `TIDE_GATE_COMMAND` invariant, D-09 unified role-gated image, D-10 egress rails + scope fence, D-11 fail-closed registry, D-12..14 emission split — all carried or extended here.
- `.planning/phases/56-shared-fan-out-reduce-primitive-cost-oom-rails/56-CONTEXT.md` — tidepool primitive (D-02/03 siblings-as-real-CRs, D-07 branch-per-sibling, D-08/09 group failure semantics, D-13 whole-shape reservation).
- `.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/` — the per-rung proof shape D-17 replays (billable floor lap → approval → live flip → post-promotion dispatch → exact rollback); `57.1-08-*/RESULT.md` is the freshest exemplar.
- `.planning/phases/59-generate-and-filter-at-planner-seams/59-CONTEXT.md` — the planner-seam boundary (generate-filter/FAN-04 is NOT this phase's mechanism; the executor rung is a shadow-pair, Phase 57 pattern).

### Code touchpoints — rung/tidepool seams (D-01..D-04 hazards live here)
- `api/v1alpha3/task_types.go` — `TidepoolSpec.Rung` (enum + the "dispatch as a PLANNER" doc comment D-02 revises; materialized `Rung` at :437), `SiblingOverrides`, `ReduceSpec`.
- `internal/controller/tidepool.go` — `ensureRungWinnerCarried`, `failTidepoolWinnerCarriedNothing`, `resolveRungWinnerParent`, `stampTidepoolWinner` (D-04's gate lands in this family).
- `pkg/git/integrate.go` — `succeededTaskBranches` `Rung != ""` exclusion (D-03 relies on it).
- `internal/controller/dispatch_helpers.go` — `levelOverrideKey` (task→task confirmed), `ResolveProvider`/`resolveImage`, `BuildPlannerEnvelope` (the rung-envelope builder to generalize), `IsRepoWriteCapable` gate.
- `internal/controller/experiment_controller.go` — `siblingChildEvidence` (child-count evidence D-07 replaces for this rung) + evaluator dispatch + approval park/promotion/rollback sites.

### Code touchpoints — executor contract & image
- `internal/subagent/common/templates/task_executor.tmpl` — the CLI executor contract SC2 preserves verbatim (worktree, DeclaredOutputPaths, commit-no-push, EnvelopeOut fields).
- `internal/harness/` — the in-pod git harness (worktrees, write-scoping, redaction) whose contract D-11 mirrors.
- `cmd/tide-langgraph-verifier/verifier/agent.py` — `ROLE_REGISTRY` (:82-108, the reserved executor entry + fail-closed doctrine), `build_agent_for_role`.
- `cmd/tide-langgraph-verifier/verifier/tools.py` — worktree-confined write tools + `run_gate_command`'s orchestrator-declared invariant (verifier keeps it; D-10 goes beyond it for the executor).
- `cmd/tide-langgraph-verifier/verifier/commit.py` — `ensure_worktree`/commit machinery + the D-A4 executor-role guard D-12 rides.
- `cmd/tide-langgraph-verifier/verifier/envelope.py` — `write_envelope_out` (headSHA/artifacts/TerminalReason stamping for D-13).
- `pkg/dispatch/envelope.go` — `RunEvidence`, `TerminalReason`, `EnvelopeIn.Rung` (D-G1) — the evidence surfaces D-06/D-07 consume; Go↔Python goldens co-bump on any change.

### Code touchpoints — eval harness & promotion machinery
- `internal/systemloop/evaluator_prompt.go` (+ `_test.go`) — `RenderShadowFloorPrompt`/`ShadowFloorContext`, the surface D-08 extends with the executor floor.
- `internal/subagent/common/templates/system_shadow.tmpl` — the planner floor exemplar (structure, reference-not-contest framing, coverage directive) the executor template mirrors with different criteria + a real evidence packet.
- `internal/systemloop/promotion.go` — `ApplyPromotion`/`ApplyRollback` (exact `PreviousValue`, record-before-apply); `api/v1alpha3/system_candidate_types.go` — `PromotionTarget` (`Level` enum already has `task`; `Field` has `image`).
- `cmd/tide/approve.go` — `tide approve --system` (the SYS-01 verb D-17 exercises).
- `internal/eval/` — render/replay test harness that pins the new template.
- Phase 51 fixtures (red/green task-loop proofs) — raw material for D-18's fixture.

</canonical_refs>

<code_context>
## Existing Code Insights

### Reusable Assets
- **The whole rung ladder apparatus is proven** — N=2 rung tidepool, `SiblingOverrides` divergent images, branch-per-sibling, shadow-floor evaluator dispatch, SYS-01 park, `tide approve --system`, exact rollback: four planner rungs cleared it live (57/57.1). This phase adds a rung value, an image role, and a new floor — not new machinery.
- **`PromotionTarget.Level` already enumerates `task`** and `levelOverrideKey("task")=="task"` — the promotion/config chain reaches the executor slot with zero schema change.
- **The unified image's role registry** is the single extension point for the executor tool set (fail-closed by construction); `commit.py` already carries the executor-role guard.
- **`RunEvidence`/`TerminalReason`/`events.jsonl`/loop-native spans** (Phase 50) — the executor's process evidence already exists on every dispatch; D-06/D-07 consume it, they don't build it.
- **The in-pod harness + `task_executor.tmpl`** define the executor contract precisely — parity is checkable, not aspirational.

### Established Patterns
- Fail-closed everywhere (registry, verdicts, terminal reasons); deterministic failure dominates LLM approval.
- Read the sibling's REAL product from the channel it used (57-22); pod-side evidence reads, no manager cross-ns access (260729-lge2).
- Evidence informs, the human decides — every promotion parks at SYS-01.
- Iterate cheap / promote billable; every new loop-closing path gets one live billable proof.
- Defect fixes land RED-first; extend existing test tables; `make manifests` zero-diff; goldens + ratchets co-bumped in the same commit.
- Seam hazards named at design time (D-04) — the 57-15 six-defect cascade came from exercising an untested path live.

### Integration Points
- CRD: `Rung` enum + doc-comment revision (v1alpha3, additive).
- Image: ROLE_REGISTRY entry + executor tools + commit chokepoint (Python; patch-exact pins; Dockerfile COPY/import-guard — the 57-20 image-build-break lesson).
- Controller: rung→role envelope typing, winner-carry gate, executor floor evidence builder + evaluator dispatch.
- Templates: new executor floor template (render-test-pinned); `task_executor.tmpl` itself is NOT rewritten this phase (the LangGraph executor consumes the same rendered prompt contract).
- Chart: only if a new config surface emerges (chart is the FIXED contract; binary catches up).

</code_context>

<specifics>
## Specific Ideas

- Auto-mode session: the recommended option was selected at every fork; the load-bearing carries are 57 D-04 (absolute floor — the operator's own recorded reframe: "why would we hold back a promotion?"), 57 D-05 (no escape hatch), and SYS-02's one-mechanism rule. Any operator disagreement should surface at plan checkpoint or the SYS-01 park — both remain human gates.
- The ROLE_REGISTRY comment deliberately avoided spelling the executor role string "so a blunt grep stays a true negative" — Phase 60 is the phase that comment names; honor its intent by designing the entry, not just adding it.

</specifics>

<deferred>
## Deferred Ideas

- **Feeding the agent-loop dimensions into the standing per-Task verify tier** (`task_verifier.tmpl`) — the rung gate and the verify tier are distinct surfaces; enriching everyday task verification with tool-loop/commit-fidelity checks is its own future item.
- **CLI-deprecation decision + multi-provider endgame** — Phase 63 (MIG-06, PROV-01..04); this phase's evidence feeds it.
- **CACHE-F1 cross-pod cache realization** — the LangGraph executor completes the direct-SDK substrate at the last remaining level, but realizing `cache_control` prefix caching stays Future Requirements; re-point the todo once the executor rung is live.
- **Default MCP servers in the authoring image / custom-image contract doc** — carried from Phase 54/57 deferred lists, still unscheduled.

### Reviewed Todos (not folded)
- `cache-f1-direct-sdk-cross-pod-caching.md` (score 0.6) — carried decision from Phases 56/57/59: explicitly deferred in REQUIREMENTS.md Future Requirements, "no v1.0.10 requirement touches it"; keyword-only match. Noted above as a natural post-Phase-60 follow-up, not scope.
- `2026-07-03-signed-commits-verified-badge.md` (score 0.9, keyword match on tide/git/harness/commit/push) — carried decision from Phases 56/57/59: GPG scope formally tracked as SIGN-02/03/04 in Future Requirements; folding it would re-litigate a locked deferral. The auto-mode fold-at-≥0.4 rule was deliberately overridden for both todos to honor the locked prior decisions; logged for audit.

</deferred>

---

*Phase: 60-Executor Rung Migration*
*Context gathered: 2026-08-03*
