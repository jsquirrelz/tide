# Phase 59: Generate-and-Filter at Planner Seams - Research

**Researched:** 2026-08-01
**Domain:** Kubernetes controller extension — N-way planner fan-out, deterministic verdict-based selection, git-backed salvage staging (TIDE's own `internal/controller`, `api/v1alpha3`, `pkg/dispatch`, `pkg/git`, `cmd/tide-push`, `internal/subagent/common/templates`)
**Confidence:** MEDIUM-HIGH — every claim below is grep/read-verified against the current `main` tree (2026-08-01); the two LOW-confidence items are explicitly flagged (go-git branch-delete refspec syntax, exact chart/CRD field naming, which CONTEXT.md leaves to Claude's Discretion)

## Summary

Phase 59 is almost entirely **composition of existing Phase 56/57/58 machinery**, not new mechanism invention, with exactly one genuinely novel piece: **hosting-structure synthesis** for the phase/milestone/project seams. The rung-tidepool primitive (`TidepoolSpec.Rung`, `resolveRungWinnerParent`, winner-carry), the verify tier (`verificationEnabledForLevel`, per-candidate `GateDecision` dispatch, `ClassifyVerdict`), and the git-as-artifact-store staging convention (`--stage-envelopes`, `.tide/planning/<kind>/<name>/`) are all live, tested, and directly reusable. What does not exist yet: (1) a controller-synthesized scratch hosting chain for phase/milestone/project-rung rounds (today every tidepool round is a Task-CR set anchored to a real, pre-existing Plan — `expandConfigDeclaredTidepool` requires `task.Spec.PlanRef` to resolve to an object that already exists); (2) a deterministic severity-weighted pick function (today's `pickQuorumWinner` is a boolean approve/lexicographic-first vote, not severity-weighted); (3) branch deletion (`pkg/git` has zero delete-branch code today); (4) the additive `generateFilter` request field on Plan/Phase/Milestone specs; and (5) the salvage record writer.

One critical, code-verified correction to CONTEXT.md's own framing: the "57-22 `siblingChildEvidence`/`Deps.SiblingOut`" precedent it cites was **deleted** by quick task 260729-lge2 because the manager-side cross-namespace PVC read it depended on doesn't work in a real multi-namespace deployment (silently scored every candidate 0/0). The **current, live mechanism** is pod-side: the evaluator pod itself reads `envelopes/<sibling-uid>/out.json` off its own already-mounted PVC and substitutes a `__CANDIDATE_CHILD_EVIDENCE__` token in the rendered prompt (`cmd/tide-langgraph-verifier/verifier/shadow_evidence.py`). D-05's filter-verifier evidence design should follow **this** pattern, not the deleted one CONTEXT.md names.

A second load-bearing finding for D-07: `ResolveLoopPolicy` (`internal/controller/dispatch_helpers.go:910`) **hardcodes `MaxIterations = 0` for phase/milestone/project** regardless of authored or chart config ("D-07: no repair branch at these levels — clamp unconditionally"). This means a zero-floor-clearing generate-filter round at the phase/milestone/project seams can **never** take a bounded re-generation lap under the existing resolver — it always routes straight to `onExhaustion` (park/escalate). Only the **plan** seam (chart default `maxIterations: 1`) has a structurally-possible re-generation lap. This is not a defect to fix; it is a real constraint the planner must design D-07 around (or explicitly change, which is itself a decision-worthy scope question).

**Primary recommendation:** Land this phase as a new `ReduceSpec.Strategy` value (e.g. `"filter"`) inside the existing `dispatchTidepoolReduce` switch — reusing the readiness gate, winner-carry, reservation, and rails machinery byte-for-byte — with three genuinely new subsystems built alongside it: (1) a hosting-chain synthesizer keyed on `Rung`, (2) a deterministic severity-weighted pick function, and (3) a salvage-record + branch-prune step riding the existing `tide-push --stage-envelopes` / `IntegrateTaskBranches` credential surface.

## Architectural Responsibility Map

| Capability | Primary Tier | Secondary Tier | Rationale |
|------------|-------------|----------------|-----------|
| Round trigger (config gate + planner-emitted request) | API / Backend (controller) | CRD schema (`api/v1alpha3`) | Dispatch-admission decision; the request itself is data carried on the CRD |
| Hosting-structure synthesis (scratch Plan/Phase chain) | API / Backend (controller) | — | New CRs, ownerRef cascade — pure controller-side K8s object creation |
| N candidate planner dispatch | API / Backend (controller → Job) | — | Reuses `ExpandTidepool`/`expandConfigDeclaredTidepool`, unchanged |
| Filter verdict per candidate | API / Backend (controller) dispatching read-only verifier pods | Pod (LangGraph verifier image) | Dispatch admission in Go; evidence substitution + judgment happens pod-side (Python) |
| Deterministic pick (severity-weighted) | API / Backend (controller, in-process) | — | Zero-Job, in-controller fold — mirrors `reduceGateDecisions`/`pickQuorumWinner`, no billable dispatch |
| Winner-carry materialization | API / Backend (controller + reporter Job) | Database/Storage (etcd via CRD create) | Unchanged existing path (`ensureRungWinnerCarried`) |
| Salvage record | Database/Storage (git run branch via `tide-push`) | API / Backend (staging-map computation) | Git-as-artifact-store is the existing persistence tier for planning artifacts; no new store |
| Branch pruning | Database/Storage (git remote, via `tide-push` credential surface) | — | Destructive git op; must ride the SAME credential boundary as every other push, never a new one |
| Salvage surfacing | CDN / Static (dashboard gitfetch-backed artifacts API) | — | Zero new UI (D-12) — existing `cmd/dashboard/api/artifacts.go` + `gitfetch` read path |

## Project Constraints (from CLAUDE.md)

- **Observe First**: every code path cited in a plan/task must be grep-confirmed to exist in the cited form before being relied on (this research already applies that discipline; the planner must re-verify at plan time if the tree has moved).
- **Chart is a FIXED contract**: `charts/tide/values.yaml` edits require the binary to catch up to the chart, never the reverse. Any new `subagent.generateFilter.*` (or equivalent) block is chart-first.
- **`make test-int` exit discipline**: read `MAKE_EXIT` + grep `^--- FAIL|^FAIL\s` — a Ginkgo "SUCCESS!" line is not sufficient; `test/integration/kind` bundles plain Go tests alongside Ginkgo specs.
- **STRICT prompt-template byte ratchets**: any edit to `{project,milestone,phase,plan}_planner.tmpl` for the D-04 emission directive must co-bump its ratchet constant in `internal/subagent/common/prompt_templates_test.go` in the SAME commit; ratchets cover only the five planner/executor templates (verifier/reduce/shadow templates are pinned by render tests instead).
- **Extend existing test tables and files; don't fork** — `tidepool_test.go`, `tidepool_rails_test.go`, `verify_panel_test.go` precedent.
- **Fail-closed everywhere** — unparseable verdict, missing envelope, unknown Rung, empty findings all resolve to the safe terminal (BLOCKED / park / hold), never a guessed success.
- **Every new loop-closing path gets ONE live billable proof** — D-18 already locks this in (two laps at the plan seam).
- **`gsd-code-review` / self-review**: prior phases (56, 57, 58) each had the plan-checker or code review catch a live defect the green test suite missed (double-count reservation, dropped winner relay, false-positive materialization idempotency) — budget for a review pass, not just green tests.
- **Subagent model tuning**: `--effort` is available but unused on the CLI dispatch path; not directly relevant to this phase's controller work, but any NEW filter-verifier prompt template should follow the literal-instruction-following guidance (explicit per-emission scope, positive examples over "don't" lists) already applied in `plan_planner.tmpl`'s `FanoutMaxShape` block.

## Standard Stack

This phase introduces **no new external dependencies**. It is a pure extension of TIDE's own `internal/controller`, `api/v1alpha3`, `pkg/dispatch`, `pkg/git`, `cmd/tide-push`, and `internal/subagent/common/templates` packages, using the SAME Go/Python toolchain, K8s client-go, go-git v5.19.0, and LangGraph verifier image already pinned project-wide (see `research/STACK.md`).

### Core (existing, reused — not new installs)
| Component | Location | Purpose | Why reused, not rebuilt |
|-----------|----------|---------|--------------------------|
| `TidepoolSpec`/`ReduceSpec` | `api/v1alpha3/task_types.go:190-293` | N-way fan-out declaration + reduce strategy enum | The exact schema Phase 56 built for this general shape; D-06's pick fits as a new `Strategy` enum value |
| `ExpandTidepool` | `internal/reporter/materialize.go:451` | Sibling/reduce Task CR materialization + labeling | Naming (`<logical>-s<i>`), labels (`LabelTidepoolGroup/Role/Index`) are byte-identical regardless of what dispatches the siblings |
| `resolveRungWinnerParent` | `internal/controller/tidepool.go:570` | Walks Rung → real parent object (Plan/Phase/Milestone/Project) | All four levels already implemented; this phase's siblings dispatch through the SAME walk |
| `ensureRungWinnerCarried` | `internal/controller/tidepool.go:490` | Spawns `--winner-carry --require-children` reporter against the resolved parent | Unmodified — the winner-carry chain is proven end-to-end (57-19/22/23) |
| `verificationEnabledForLevel` / verify dispatch chokepoints | `internal/controller/dispatch_helpers.go:667`, `level_verify.go` | Per-level verify-tier config resolution + dispatch | D-05's N filter verdicts are ordinary verifier dispatches through this SAME chokepoint, K=1 each |
| `ClassifyVerdict` | `pkg/dispatch/verdict.go:102` | Fail-closed `GateDecision` parsing | Unchanged — every filter verdict classifies through this |
| `--stage-envelopes` / `.tide/planning/<kind>/<name>/` | `cmd/tide-push/main.go:160-227`, `internal/controller/artifact_push.go` | Git-as-artifact-store staging convention | D-09's salvage record rides this EXACT mechanism (destPrefix regex is not closed to today's five kinds — verified by reading `destPrefixPattern`, which validates path shape only) |
| `shadow_evidence.py` pod-side substitution | `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` | Read a sibling's real `out.json` off the shared PVC, substitute a prompt token | THE precedent for D-05's "read each candidate's real product from the channel it used" — see Pitfall 1 below for why this supersedes CONTEXT.md's own citation |

### Package Legitimacy Audit

Not applicable — this phase adds zero new third-party packages (Go module or Python package). All work is internal-package extension. `go.mod`/`requirements.txt` diffs, if any appear during planning, should be treated as a red flag and investigated before being accepted.

## Architecture Patterns

### System flow (one generate-filter round, phase seam example)

```
Milestone planner (existing)
   │  emits Phase ChildCRDSpec carrying {"generateFilter":{"n":3}} in its Spec JSON  (D-04)
   ▼
PhaseReconciler materializes the Phase CR  (unchanged create path)
   │
   ▼
Phase dispatch-admission: would normally dispatch ONE phase-level planner Job
   │  NEW: checks config gate (chart/Project generateFilter.levels.phase.enabled) AND/OR
   │       the phase's own authored generateFilter request (D-02: config GATES, request fires only if gate open)
   ▼
 gate OPEN?  ──NO──▶ existing single-planner dispatch path, UNCHANGED
   │ YES
   ▼
NEW: hosting-chain synthesis (Pattern 1)
   │  creates a scratch Plan (PhaseRef = this real Phase), ownerRef-cascaded under the Phase
   ▼
N sibling Task CRs (Rung="phase", PlanRef=scratchPlan) + 1 reduce Task CR
   │  = existing ExpandTidepool/expandConfigDeclaredTidepool, unmodified
   ▼
N parallel phase-level planner Jobs dispatch  (existing rung dispatch path, unmodified)
   │  each produces its own tide/wt-<uid> branch (CLI) or EnvelopeOut.ChildCRDs (LangGraph)
   ▼
checkTidepoolReduceReadiness: park until all N siblings reach a terminal phase  (existing, unmodified)
   ▼
NEW reduce strategy "filter" (Pattern 2+3, replaces quorum/judge branch in dispatchTidepoolReduce)
   │  dispatch N K=1 verifier Jobs, one per succeeded sibling, each reading that
   │  ONE sibling's real product via pod-side substitution (Pattern 2)
   ▼
N GateDecision verdicts land (existing verify completion/ClassifyVerdict path)
   ▼
NEW: deterministic severity-weighted pick among floor-clearing candidates (Pattern 3)
   │  in-controller, zero Job — mirrors reduceGateDecisions's fold, not dispatchTidepoolJudge
   ▼
 zero floor-clearers? ──YES──▶ D-07: route through ResolveLoopPolicy for this level
   │ NO                              (plan seam: 1 re-gen lap possible; phase/milestone/
   │                                  project: MaxIterations hardcoded 0 → straight to
   │                                  onExhaustion park/escalate — see Pitfall 2)
   ▼
stampTidepoolWinner (existing) on the picked sibling
   ▼
ensureRungWinnerCarried (existing, UNMODIFIED) → materializes winner's real Plan children
   under the REAL target Phase (resolved via resolveRungWinnerParent's existing walk)
   ▼
NEW: D-08 substitutes the winner's filter verdict into the seam's OWN LoopStatus
   (applyLevelLoopStatus-equivalent stamp) — no second level-verify dispatch fires
   ▼
NEW: salvage staging (Pattern 4) — one structured record per round, ALL N candidates
   (winner included), staged via tide-push --stage-envelopes onto .tide/planning/round/<name>/
   ▼
NEW: non-winner branch pruning (Pattern 4) — tide-push deletes each loser's tide/wt-<uid>
   ▼
reduce CR Succeeded — Phase proceeds exactly as if one ordinary planner had run
```

### Pattern 1: Hosting-structure synthesis (the genuinely novel piece)

**What:** Every tidepool round today is a Task-CR set whose members carry a REQUIRED, non-empty `PlanRef` (`TaskSpec.PlanRef` — `+kubebuilder:validation:MinLength=1`, `api/v1alpha3/task_types.go:303`). `resolveRungWinnerParent`'s per-Rung walk (`internal/controller/tidepool.go:570-638`) determines what that `PlanRef` must resolve to, and how far the walk continues:

| Rung | Winner-parent resolution | What must exist BEFORE the round starts |
|------|---------------------------|-------------------------------------------|
| `plan` | `parentName = winnerSibling.Spec.PlanRef` directly — the real target Plan itself | The real Plan already exists (it's an ordinary child of the parent Phase's planner) — **no synthesis needed**, this is why D-18's live-billable-proof lap targets the plan seam first |
| `phase` | `PlanRef → hostPlan; hostPlan.Spec.PhaseRef → target Phase` | A Plan whose `PhaseRef` equals the real target Phase — **does not exist yet** (that's what the round is trying to generate) → must be synthesized |
| `milestone` | `PlanRef → hostPlan → hostPlan.PhaseRef → hostPhase → hostPhase.MilestoneRef → target Milestone` | A Phase (MilestoneRef = target) AND a Plan under it (PhaseRef = that Phase) — **two-level scratch chain** |
| `project` | Returns the `project` function parameter directly, no `Get` at all | Nothing semantically — but `PlanRef` is still schema-required, so a Plan must exist to satisfy CEL/API validation even though the walk never reads its `PhaseRef` |

**When to use:** Any phase/milestone/project-seam round. Never needed for the plan seam.

**Recommendation:** Build one small helper (e.g. `ensureRungHostingChain(ctx, rung, targetObj) (planRef string, err error)`) that, per Rung, creates the minimum scratch chain (0/1/2 levels), each new CR ownerRef-cascaded under the round's real target (D-17: "ownerRef-cascade lifecycle... live until it is deleted... the same lifecycle as every CR today"). Name these deterministically off the round's own logical name (e.g. `<round-name>-host-plan`, `<round-name>-host-phase`) so re-reconcile is idempotent via `AlreadyExists`-as-success (the existing `expandConfigDeclaredTidepool` idiom, `task_controller.go:416-421`). These scratch CRs should NEVER be dispatched as planners themselves (no `Spec.Verification` contract, and their own `Status.Phase` should short-circuit before any dispatch path — a guard clause mirroring how the reduce CR itself is excluded from ordinary dispatch).

**Open design question for the planner:** should the scratch chain be visibly distinguished from a "real" Plan/Phase in the dashboard (e.g. a label), or does D-17's "render as ordinary nodes with the existing tidepool hull/badge" mean they should look exactly like any other planning-DAG node? CONTEXT.md's Claude's Discretion list explicitly defers this ("Hosting-structure synthesis mechanics... condition/reason vocabulary... event strings") — this research surfaces the mechanism, not the label.

### Pattern 2: Filter dispatch — N per-candidate verifier reads (D-05)

**What:** Each of the N (terminal-Succeeded) siblings gets its OWN K=1 verifier Job — reusing `dispatchLevelVerifier`'s shape (cap-before-reserve, `VerifierJobName`, `AlreadyExists`-as-success, `ReadOnly: true`) but NOT `dispatchLevelVerifier` itself, because that function verifies the LEVEL's own artifact, not a specific sibling's. The evidence-reading precedent is `shadow_evidence.py`'s pod-side substitution (`cmd/tide-langgraph-verifier/verifier/shadow_evidence.py:57-114`):

```python
# Source: cmd/tide-langgraph-verifier/verifier/shadow_evidence.py
def _read_child_evidence(workspace_root: str, sibling_uid: str) -> str:
    out_path = os.path.join(workspace_root, "envelopes", sibling_uid, "out.json")
    try:
        with open(out_path, encoding="utf-8") as f:
            doc = json.load(f)
        children = doc.get("childCRDs") or []
        lines = [f"Child count: {len(children)}"]
        ...
    except (FileNotFoundError, OSError, json.JSONDecodeError, KeyError, TypeError) as exc:
        block = f"Child count: unavailable — envelope unreadable: {exc}"
    return _bound_text(block, MAX_EVIDENCE_BLOCK_BYTES)
```

Go-side wiring: `BuildOptions.ShadowCandidateUID`/`ShadowReferenceUID` (`internal/dispatch/podjob/jobspec.go:266-278`) stamp `TIDE_SHADOW_CANDIDATE_UID`/`TIDE_SHADOW_REFERENCE_UID` env vars (`jobspec.go:807-825`) on the verifier pod; the prompt template (`system_shadow.tmpl`) carries `__CANDIDATE_CHILD_EVIDENCE__`/`__REFERENCE_CHILD_EVIDENCE__` tokens the Python step substitutes BEFORE the agent loop starts.

**When to use:** For D-05's N filter dispatches, mirror this EXACTLY: a new `BuildOptions.FilterCandidateUID` (single UID, not a pair — there is no "reference" in generate-filter, only one candidate judged blind against the seam's spec) → a new env var → a new/extended Python substitution step → a new prompt template (or an extended `system_shadow.tmpl` if the shape is close enough) carrying one token. The candidate's real product may be `EnvelopeOut.ChildCRDs` (LangGraph sibling) OR a `tide/wt-<uid>` branch diff (CLI sibling) — CONTEXT.md's Claude's Discretion note ("envelope ChildCRDs and/or its tide/wt-<uid> branch") is consistent with this; the pod-side read only needs the PVC-mounted `out.json`, which both sibling runtimes write (the CLI sibling's `ChildCRDs` are lifted into its own `out.json` by the Phase 57 quick-task 260729-lge fix — `anthropic/subagent.go`'s planner child-handoff).

**Cost accounting:** each filter dispatch is a REAL K=1 verifier Job — reserved under D-16's whole-round reservation (below), and counted against the Phase-32 `defaultVerifierConcurrencyCap = 2` (`internal/controller/task_controller.go:2596`) via the SAME `verifierInFlightCount` chokepoint every other verifier dispatch uses.

### Pattern 3: Deterministic severity-weighted pick (D-06)

**What exists today (and is NOT what D-06 wants):** `pickQuorumWinner` (`internal/controller/tidepool.go:275-292`) is a **boolean** approve/reject vote (Succeeded + no-verdict-or-APPROVED counts as "approves") with a **lexicographic-first** tiebreak among approvers — no severity weighting at all. `severityScore` (`internal/controller/plan_controller.go:1785-1787`, `= highSeverityCount*10 + findingsCount`) is the closest existing precedent for "weighting," but it is a 2-tier (blocker vs. everything else) formula, not the 3-tier "blocker ≫ major ≫ minor" D-06 describes — the `Finding.Severity` field is a free string with only `"blocker"` currently having enforced meaning (`gateCommandFindingSeverity = "blocker"`, `task_controller.go:3167`; `highSeverityFindingToken = "blocker"`, `pkg/dispatch/envelope.go:740`). A genuine 3-tier weighting is new vocabulary this phase must define (or must reuse `"blocker"` as the sole enforced tier and treat all other severities as equal-weight "findings count," extending `severityScore`'s existing 2-tier formula rather than inventing a 3rd tier from nothing).

**Recommendation:** Write a new pick function (e.g. `pickFilterWinner(decisions map[siblingName]GateDecision) (winnerName string)`) that: (1) filters to "floor-clearing" candidates (verdict != BLOCKED, mirroring `dominanceVerdict`'s BLOCKED-dominates rule from Phase 58); (2) among floor-clearers, scores each via a formula in the `severityScore` family (extend, don't replace — e.g. `highSeverityCount*W1 + otherFindingsCount*W2`, weights TBD by planner); (3) picks the LOWEST score; (4) ties break to **lowest sibling index** (`LabelTidepoolIndex`, stamped by `ExpandTidepool` — already exists, unused for this purpose today) per D-06's explicit tiebreak rule, NOT lexicographic name order like `pickQuorumWinner`. This function is pure Go, zero I/O, mirrors `reduceGateDecisions`'s shape (`internal/controller/verify_panel.go:81`) more closely than `pickQuorumWinner`'s.

**Structural landing spot:** `dispatchTidepoolReduce`'s existing switch (`internal/controller/tidepool.go:200-241`) has exactly two cases today (`reduceStrategyQuorum`, `reduceStrategyJudge`). A third case (e.g. `reduceStrategyFilter = "filter"`) fits directly alongside them, reusing `stampTidepoolWinner`/`ensureRungWinnerCarried`/`parkTidepoolReduceCarryPending`/`failTidepoolWinnerCarriedNothing` UNCHANGED — only the winner-selection logic (steps that precede the `stampTidepoolWinner` call) differs from `quorum`'s.

### Pattern 4: Config gate + planner-emitted request (D-02/D-04)

**The exact precedent to mirror** is `plan_planner.tmpl`'s existing fan-out emission directive (`internal/subagent/common/templates/plan_planner.tmpl:99-111`):

```gotemplate
{{- /* WHY: fan-out ceiling injection (D-11) — the planner MUST know the
     per-shape rail before authoring a fan-out block... Guarded so a dark
     (zero) ceiling renders nothing — fan-out dark means this prompt stays
     byte-identical to pre-Phase-56 output. */ -}}
{{if .FanoutMaxShape}}
A Task child you emit MAY carry a fan-out block in its spec JSON:
"tidepool": {"n": <N>, "reduce": {"strategy": "quorum"|"judge", "minSuccess": <M>}}
...
{{end}}
```

This block is rendered ONLY when the controller populates `.FanoutMaxShape` (i.e., ONLY when the config gate is open) — a direct structural match for D-02's "config gates" rule. **D-04's implementation should add an analogous `{{if .GenerateFilterN}}` (or similar) guarded block** to each of `{project,milestone,phase,plan}_planner.tmpl`, instructing: "A Phase/Plan/Milestone child you emit MAY carry `\"generateFilter\": {\"n\": <N>}` in its spec JSON — requesting N-way generate-and-filter for that child's own descent." Note the asymmetry versus tidepool: tidepool's directive lives on `plan_planner.tmpl` ONLY (only the plan level emits Task children); D-04's directive must be added to the THREE levels that emit Plan/Phase/Milestone children respectively (`milestone_planner.tmpl` emits Phase children, `phase_planner.tmpl` emits Plan children — verify exact template names at plan time), never to `project_planner.tmpl` (Project has no parent planner to receive the request; D-01's "project" seam config-declared route is the ONLY trigger there, matching `resolveRungWinnerParent`'s "project" case needing no walk).

**ChildCRDSpec parse precedent:** the tidepool block already round-trips through `ChildCRDSpec.Spec` (`pkg/dispatch/childcrd.go:44-76`) as free-form JSON inside a `runtime.RawExtension` — `childExpansionCount` (`pkg/dispatch/envelope.go:762-771`) already demonstrates probing that JSON for a `tidepool` key via a local unmarshal-probe struct (`tidepoolNProbe`) without importing `api/v1alpha3`. D-04's `generateFilter` request needs the SAME shape: a probe struct, parsed where the materializer (`internal/reporter/materialize.go`) or the config-declared expansion path decodes the emitted child's spec into the typed CRD — landing as a genuinely new, additive field on `PlanSpec`/`PhaseSpec`/`MilestoneSpec` (confirmed via direct read: none of these three types carry ANY such field today — `api/v1alpha3/plan_types.go:24-58`, `phase_types.go:24-44`, `milestone_types.go:24-48`).

**Chart config surface — exact mirror to build from:** `subagent.verify.levels.<level>.panel` (`charts/tide/values.yaml:379-384`) is the closest existing precedent for a per-level opt-in sub-block with its own K/N-style parameter:

```yaml
# Source: charts/tide/values.yaml:355-396 (existing subagent.verify.levels precedent)
verify:
  levels:
    task:
      enabled: true
      panel:
        k: 1
        seats: []
        reduce: {strategy: dominance, minSuccess: 1}
    plan: {enabled: false, maxIterations: 1, onExhaustion: requireApproval}
    phase: {enabled: false}
    milestone: {enabled: true, onExhaustion: requireApproval}
    project: {enabled: true, onExhaustion: requireApproval}
```

A new `subagent.generateFilter.levels.{plan,phase,milestone,project}.{enabled,n}` block (D-15: **all OFF by default**, unlike verify's per-level mixed defaults) parsed via a NEW `ParseGenerateFilterLevelDefaults`-style function mirroring `pkg/dispatch.ParseVerifyLevelDefaults` (`pkg/dispatch/verify_defaults.go:125-160`) — same fail-closed validation doctrine (unknown level key rejected, `N < 2` rejected, manager `os.Exit(1)`s on malformed JSON at startup).

**Existing rails gap to close:** `FanoutLevelOverrides` (`api/v1alpha3/project_types.go:323-327`) is Task-only today, and its own doc comment says so explicitly: *"Task-only this phase (grow-per-consumer...) — Plan/Phase/Milestone entries are not added until a future phase actually fans out at those levels."* **That future phase is this one.** `ResolveTidepoolRails` (`dispatch_helpers.go:560-589`) already has a fallback path for non-task levels (`helmDefaults.MaxShapes[level]`), so D-14's "bounded by maxShape" ceiling is resolvable today WITHOUT a CRD change — but the CRD-level per-Project override for phase/milestone/project (`project.Spec.Fanout.Levels.Phase` etc.) does not exist and must be added if per-Project override is in scope (verify with the planner/CONTEXT — not explicitly locked either way).

### Pattern 5: Salvage record + branch pruning (D-09/D-10/D-11)

**Staging mechanism (exists, reusable):** `tide-push --stage-envelopes` (`cmd/tide-push/main.go:190-227`) copies `envelopes/<uid>/*.md` + `children/*.json` into `.tide/planning/<destPrefix>/` on the run branch, where `destPrefix` is validated by `destPrefixPattern` (a general `[a-z0-9][a-zA-Z0-9._/-]*` path-shape regex — NOT a closed enum at the `tide-push` binary level, despite the doc comment's `{project,milestone,phase,plan,task}` convention list). This means a NEW destPrefix convention (e.g. `round/<round-name>/candidate-<i>`) is directly usable without touching `tide-push`'s parsing — only the MANAGER-side staging-map computation (`collectStageEnvelopes`/`ensureTaskEntries`, `internal/controller/artifact_push.go`) needs a new code path to emit `<sibling-uid>:round/<round-name>/candidate-<i>` entries for all N candidates once the round converges.

**Branch pruning (genuinely new — verify before committing to this shape):** `pkg/git` has NO delete-branch function today (confirmed by exhaustive grep of `pkg/git/*.go` and `cmd/tide-push/main.go` — only `AddWorktree`/`TaskBranchName`/`IntegrateTaskBranches`/the ordinary push refspec `refs/heads/%s:refs/heads/%s`, `pkg/git/push.go:61`). go-git v5.19.0's wire protocol DOES support ref deletion (`packp.Command.Action()` returns `Delete` when the New hash is zero — confirmed via Context7 official docs, `plumbing/protocol/packp/updreq.go`), and the standard git idiom for a delete-push is an EMPTY-SOURCE refspec (`:refs/heads/<branch>`) — this exact syntax was NOT directly confirmed in the fetched go-git docs snippet (MEDIUM confidence, not HIGH; verify with a small go-git spike before committing a plan task to it). D-11's deletion should be a new `tide-push` mode/flag (e.g. `--delete-branches=<csv>`) executed AFTER the salvage record has staged successfully (D-11: "self-contained; non-winner branches are PRUNED after it stages... nothing is lost because the record carries the content") — sequencing matters: prune-before-stage would be a data-loss bug.

**Rails/posture (D-03, unchanged doctrine):** `tidepoolShapeGateCheck`/`tidepoolWaveCapCheck`/`setTidepoolGroupBudgetBlocked` (`internal/controller/tidepool_rails.go`) already implement the exact reject/park/hold-never-clamp posture D-03 re-asserts; no new posture code needed, only new call sites at the round's admission point.

### Pattern 6: Loop integration (D-07/D-08)

**D-08 (winner verdict substitutes for the seam's own verification iteration):** the stamping target is `applyLevelLoopStatus` (`internal/controller/level_verify.go:610-645`), which takes an `EnvelopeOut` (reads `.Verdict`) and sets `LoopStatus.Iteration/ParentRunID/ExitReason/LastEvaluation`. The winner's filter `GateDecision` is not naturally an `EnvelopeOut` — either wrap it in a synthetic one, or (cleaner) extract the shared stamping logic into a helper taking a bare `*pkgdispatch.GateDecision` that both `applyLevelLoopStatus` and the new generate-filter completion path call. This is the mechanism that satisfies "no second identical dispatch on the same artifact" — the round's convergence should SKIP `maybeRunLevelVerify`'s own dispatch entirely (its `levelVerifyDecision` gate already treats a non-empty `LoopStatus.ExitReason` as `levelVerifyConverged`, i.e. a no-op — `level_verify.go:157-158` — so stamping `ExitReason` from the round's own convergence is sufficient to make the EXISTING level-verify call site self-skip, requiring zero change to `maybeRunLevelVerify`'s own logic).

**D-07 (zero-floor-clearers routes through the loop) — critical constraint:** `ResolveLoopPolicy` (`dispatch_helpers.go:910-951`) hardcodes:
```go
// Source: internal/controller/dispatch_helpers.go:926-930
case "phase", "milestone", "project":
    // D-07: no repair branch at these levels — clamp unconditionally,
    // even when an authored contract OR the chart set MaxIterations > 0.
    maxIter = 0
```
This means, as the resolver stands today, a zero-floor-clearing round at phase/milestone/project ALWAYS has `MaxIterations == 0` and therefore ALWAYS routes straight to `onExhaustion` (park/escalate) — there is no structural path to "a bounded re-generation lap" at these three levels without also changing `ResolveLoopPolicy` itself (a change with blast radius on the EXISTING Phase 52 level-verify loop, not just this phase). Only the **plan** level has a real non-zero default (`maxIter = 1` when unset, `dispatch_helpers.go:920-925`). The planner must explicitly decide: (a) accept that phase/milestone/project generate-filter rounds NEVER re-generate on a zero-clear (immediate park/escalate, consistent with the pre-existing "no repair branch at these levels" doctrine), or (b) extend `ResolveLoopPolicy` to give generate-filter rounds their OWN iteration budget distinct from level-verify's. Option (a) requires zero resolver change and is consistent with D-07's own conditional wording ("if iterations remain" — which, read literally, is already always false at these three levels); option (b) is a larger, cross-cutting change this research does NOT recommend without explicit sign-off, since it touches the Phase 52 level-verify loop's own long-standing invariant.

### Anti-Patterns to Avoid

- **Don't dispatch an LLM judge Job for the pick step.** D-06 is explicit: zero judge spend. `dispatchTidepoolJudge`/`task_reduce.tmpl` (the existing "thin `{"winner"}` no-tools judge") is the pattern being REPLACED for this reduce strategy, not reused.
- **Don't reuse `Deps.SiblingOut`/a manager-side cross-namespace envelope read for filter evidence.** It was deleted (260729-lge2) because it doesn't work in a real multi-namespace deployment. Use the pod-side substitution pattern (Pattern 2).
- **Don't let the hosting-chain synthesis leak into the real Execution/Planning DAG as a dependency target.** Nothing should ever declare `dependsOn` against a scratch Plan/Phase — dependents target the REAL Phase/Milestone the round is generating for; the scratch chain is a materialization anchor only, never a graph node other artifacts depend on.
- **Don't prune losing branches before the salvage record has successfully staged.** Sequencing violation would be silent, permanent data loss — the exact class of bug the OBS-04 chain's fail-closed staging discipline exists to prevent (`taskFindingsProvenMissing`'s "must never be staged if unrecoverable" doctrine, applied in reverse: must never be pruned if not yet recoverable-elsewhere).
- **Don't give `PlanSpec`/`PhaseSpec`/`MilestoneSpec`'s new `generateFilter` field the FULL tidepool block shape.** D-04 is explicit: "NOT the full tidepool block" — keep it a minimal request (`{n: N}`), let the controller synthesize the rest at dispatch-admission time from config + rails, mirroring how `TaskSpec.Tidepool` carries the FULL shape only because Tasks are the terminal materialization target, not a request surface.

## Don't Hand-Roll

| Problem | Don't Build | Use Instead | Why |
|---------|-------------|-------------|-----|
| N-way parallel dispatch + convergence gating | A new fan-out primitive | `TidepoolSpec`/`ExpandTidepool`/`checkTidepoolReduceReadiness` | Exact mechanism already exists, tested, and IS the mechanism D-01 says to reuse |
| Verdict classification | A new parse/classify function | `pkg/dispatch.ClassifyVerdict` | Fail-closed by construction; reinventing risks reintroducing the 2026-07-03 silent-Complete class of bug |
| Severity-weighted findings scoring | A brand-new scoring system from scratch | Extend `severityScore`'s formula family (`plan_controller.go:1785`) | Same weighting doctrine already governs re-plan-stall detection; a second incompatible formula would be a second source of truth for "how bad is this verdict" |
| Whole-round cost reservation | A parallel reservation ledger | `budget.ReservationStore` + `ensureTidepoolGroupReservation`'s incremental-charge pattern (`tidepool_rails.go:330-398`) | The D-13 double-count bug (fixed live in Phase 56's billable proof) is exactly the trap a naive re-implementation would reintroduce |
| Evidence extraction from a candidate's real product | A new envelope-reading code path | `shadow_evidence.py`'s pod-side substitution | The manager-side alternative was tried, shipped, and found broken in production topology (260729-lge2) |
| Salvage persistence | A new object-store/DB write path | `tide-push --stage-envelopes` git-as-artifact-store | REQUIREMENTS.md's persistence constraint is CRD `.status` only + git for large/artifact content — no external DB, ever |

**Key insight:** almost every "how do I build X" question in this phase has the answer "X was built one phase ago for a structurally adjacent problem — read that code first." The genuinely novel 20% (hosting synthesis, severity-weighted pick, branch deletion, the CRD field, the salvage writer) is exactly what this research flags as new.

## Common Pitfalls

### Pitfall 1: Following CONTEXT.md's own citation of the deleted `Deps.SiblingOut` mechanism
**What goes wrong:** Building filter-verifier evidence-reading against `internal/systemloop`'s manager-side cross-namespace envelope read, because CONTEXT.md's canonical_refs literally names it ("57-22 `siblingChildEvidence`/`Deps.SiblingOut`").
**Why it happens:** CONTEXT.md was gathered before/without re-verifying that quick task 260729-lge2 deleted this exact code path.
**How to avoid:** Use `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py`'s pod-side substitution instead (Pattern 2). Grep-confirmed: `internal/systemloop/*.go` has zero `ChildCRDs`/`siblingChildEvidence` matches today; `shadow_evidence.py`'s own docstring explains the deletion and the reason.
**Warning signs:** Any design doc or plan referencing a Go-side `FilesystemEnvelopeReader` mounted at `/workspaces` inside `internal/systemloop` for cross-sibling evidence — that mount point is the MANAGER's namespace-local view, not the sibling's own project namespace.

### Pitfall 2: Assuming D-07's re-generation lap is available at every level
**What goes wrong:** Designing the zero-floor-clearers path assuming phase/milestone/project seams can take "a bounded re-generation lap... if iterations remain," per CONTEXT.md's literal wording.
**Why it happens:** `ResolveLoopPolicy`'s hardcoded `maxIter = 0` clamp for these three levels is a non-obvious, deeply-buried constraint (one switch case, no CRD/chart signal that it's unconditional).
**How to avoid:** Grep-confirm `ResolveLoopPolicy` before designing D-07's control flow; treat "iterations remain" as structurally false for phase/milestone/project unless the plan explicitly proposes (and gets sign-off for) changing the resolver.
**Warning signs:** A plan task that authors a re-generation lap test at the phase/milestone/project seam and expects it to fire — it will always park/escalate on iteration 1 under current code.

### Pitfall 3: Treating `pickQuorumWinner`'s tiebreak as the D-06 precedent
**What goes wrong:** Copying `pickQuorumWinner`'s lexicographic-name tiebreak instead of implementing D-06's explicit "ties break to lowest sibling index" rule.
**Why it happens:** `pickQuorumWinner` is the nearest-shaped existing function (same reduce-CR context, same winner-stamping call site) and looks like the template to copy.
<br>**How to avoid:** Use `LabelTidepoolIndex` (already stamped by `ExpandTidepool`, currently unused for tie-breaking anywhere) as the tiebreak key, not `sibling.Name` string comparison — although in practice `<logical>-s<i>` naming makes these equivalent for single-digit N, do not rely on that coincidence (N could theoretically exceed 10 within `maxShape`, e.g. maxShape default is 5 but is operator-configurable).
**Warning signs:** A pick function that sorts by `.Name` instead of parsing/comparing `LabelTidepoolIndex`.

### Pitfall 4: Building the hosting-chain synthesizer to duplicate `expandConfigDeclaredTidepool`'s expansion logic
**What goes wrong:** Writing a second, parallel "create N sibling Tasks" code path for phase/milestone/project rounds instead of reusing `ExpandTidepool`/`expandConfigDeclaredTidepool` UNCHANGED and ONLY adding the missing pre-step (creating the scratch Plan/Phase the Task set anchors to).
**Why it happens:** The novel need (hosting synthesis) is adjacent to, and easy to conflate with, the sibling-expansion step itself.
**How to avoid:** Keep hosting synthesis as a strictly PRIOR step that produces a valid `PlanRef` for `expandConfigDeclaredTidepool` to consume unmodified — don't touch `expandConfigDeclaredTidepool` itself.
**Warning signs:** A diff touching `task_controller.go`'s `expandConfigDeclaredTidepool` function body for phase/milestone/project-specific logic — that function should stay level-agnostic.

### Pitfall 5: Verifying "no clamps" (D-03) but forgetting the group reservation's incremental-charge discipline
**What goes wrong:** Reserving `N*plannerEstimate + N*verifierEstimate` per-member instead of once-per-group with the `groupAlreadyReserved` subtraction `ensureTidepoolGroupReservation` already implements (`tidepool_rails.go:380-397`) — reintroducing the exact D-14.2 double-count deadlock Phase 56's billable proof caught and fixed live.
**Why it happens:** D-16 describes the round reservation as new ("N×planner + N×verifier estimates reserved up-front"), which reads as "build a new reservation call," when the correct move is "extend the EXISTING `ensureTidepoolGroupReservation` total formula" (which already handles `judge`'s extra reduce-slot the same way).
**How to avoid:** Add the filter-verifier estimate to `ensureTidepoolGroupReservation`'s `total` computation (currently: `N*reserveEstimateCents [+ reserveEstimateCents if judge]`) rather than writing a second reservation call site.
**Warning signs:** A new function name like `ensureGenerateFilterReservation` that re-implements `HasHeadroom`/`ReserveGroup` calls instead of extending the existing one.

## Code Examples

### Existing tidepool reduce-strategy switch — the landing spot for a new `"filter"` case
```go
// Source: internal/controller/tidepool.go:197-241 (dispatchTidepoolReduce)
func (r *TaskReconciler) dispatchTidepoolReduce(ctx context.Context, task *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project, siblings []tideprojectv1alpha3.Task) (taskGateResult, error) {
	reduce := task.Spec.Tidepool.Reduce
	switch reduce.Strategy {
	case reduceStrategyQuorum:
		// ... in-controller, zero-Job path
	case reduceStrategyJudge:
		return r.dispatchTidepoolJudge(ctx, task, project, siblings) // billable LLM judge
	// NEW: case reduceStrategyFilter — dispatch N K=1 verifier Jobs (one per
	// sibling), gate on ALL N verdicts landing, then pick in-controller
	// (zero additional Job) and fall through to the SAME stampTidepoolWinner
	// / ensureRungWinnerCarried call sequence "quorum" already uses.
	default:
		return taskGateResult{}, fmt.Errorf("dispatchTidepoolReduce: unknown reduce strategy %q on task %q", reduce.Strategy, task.Name)
	}
}
```

### Existing fan-out-ceiling planner emission directive — the template to mirror for D-04
```gotemplate
{{/* Source: internal/subagent/common/templates/plan_planner.tmpl:99-111 */}}
{{if .FanoutMaxShape}}
A Task child you emit MAY carry a fan-out block in its spec JSON:
"tidepool": {"n": <N>, "reduce": {"strategy": "quorum"|"judge", "minSuccess": <M>}}
— N sibling Tasks run that child's prompt in parallel and a reduce step
converges them; minSuccess is the required success count. EVERY fan-out
block you emit — not just the first — must request N <= {{.FanoutMaxShape}}.
Exceeding this ceiling is rejected and costs you your one re-plan attempt.
{{end}}
```

### Existing severity-weighting formula family — the base D-06 extends
```go
// Source: internal/controller/plan_controller.go:1785-1787
func severityScore(findingsCount, highSeverityCount int32) int {
	return int(highSeverityCount)*10 + int(findingsCount)
}
```

### Existing tidepool sibling naming/labeling — unchanged for generate-filter siblings
```go
// Source: internal/reporter/materialize.go:451-486 (ExpandTidepool)
siblingName := fmt.Sprintf("%s-s%d", logicalName, i)
labels[owner.LabelTidepoolGroup] = logicalName
labels[owner.LabelTidepoolRole] = "sibling"
labels[owner.LabelTidepoolIndex] = strconv.Itoa(i)  // the D-06 tiebreak key
```

## State of the Art (internal evolution, not external ecosystem)

| Phase | Mechanism | What it added |
|-------|-----------|----------------|
| 56 | `TidepoolSpec`/`ReduceSpec` (quorum, judge) | N-way fan-out primitive, rails, whole-shape reservation |
| 57 / 57.1 | `TidepoolSpec.Rung` + `resolveRungWinnerParent` | Siblings dispatch AS planners at a named level; winner-carry to a real parent object |
| 58 | `VerifyPanel`/`reduceGateDecisions` | K independent verifier OPINIONS about ONE artifact, folded deterministically (dominance/quorum) |
| **59 (this phase)** | New `ReduceSpec.Strategy` (proposed `"filter"`) | N independent verifier opinions about N DIFFERENT candidate artifacts, deterministically picking ONE winning candidate (not folding opinions — selecting a branch), PLUS hosting synthesis for seams above "plan," PLUS salvage record + branch prune |

**Deprecated/superseded within this codebase (not external):**
- The manager-side `Deps.SiblingOut`/`siblingEnvelopeChildEvidence` cross-namespace evidence read — deleted 260729-lge2, superseded by pod-side `shadow_evidence.py`.
- `pickQuorumWinner`'s boolean/lexicographic pick logic is NOT deprecated (still correct for quorum's own semantics) but must NOT be reused as-is for D-06's severity-weighted requirement.

## Assumptions Log

| # | Claim | Section | Risk if Wrong |
|---|-------|---------|---------------|
| A1 | go-git v5.19.0 supports branch deletion via an empty-source push refspec (`:refs/heads/<branch>`) — the wire-level `Delete` action is Context7-confirmed, but the exact `config.RefSpec` string syntax for triggering it from `pkg/git`/`cmd/tide-push` was not directly demonstrated in the fetched docs. | Pattern 5 / D-11 | If the syntax differs, D-11's branch-prune task needs a small go-git spike before the plan can commit to an implementation shape; low risk (well-established git idiom, high probability correct) but not HIGH confidence without a spike |
| A2 | The exact severity vocabulary for D-06's "blocker ≫ major ≫ minor" 3-tier weighting is undefined in the codebase today (only `"blocker"` is an enforced token; everything else is an unweighted free string) — this research assumes the planner will either (a) define 2 new enforced tokens, or (b) reinterpret D-06's 3-tier language as "blocker weight ≫ everything-else count," extending `severityScore`'s existing 2-tier formula. | Pattern 3 | If the planner assumes a pre-existing 3-tier vocabulary exists somewhere in the verifier prompts, it does not — this must be authored fresh (prompt + parsing + scoring), a real scope item easy to under-budget |
| A3 | Milestone/Phase planner templates named `milestone_planner.tmpl`/`phase_planner.tmpl` exist with a structure directly analogous to `plan_planner.tmpl`'s `FanoutMaxShape` block, suitable for the SAME `{{if .GenerateFilterN}}`-style guard. | Pattern 4 | Not independently re-verified line-by-line in this session (only `plan_planner.tmpl` and `task_reduce.tmpl` were read in full) — the planner should confirm exact template names and structure via `ls internal/subagent/common/templates/` before authoring tasks |
| A4 | `FanoutLevelOverrides`'s doc comment ("Plan/Phase/Milestone entries are not added until a future phase actually fans out at those levels") refers to THIS phase, not a different, still-future one. | Pattern 4 | If wrong, the rails-CRD-extension work is out of scope and should be deferred again — low risk, the comment's context (Phase 56, written well before Phase 59 was scoped) strongly supports this reading |

**If this table is empty:** N/A — see above.

## Open Questions (RESOLVED)

1. **Does D-07's zero-floor-clearers re-generation lap require changing `ResolveLoopPolicy`'s phase/milestone/project `MaxIterations=0` clamp, or does the phase accept that only the plan seam can re-generate?**
   - RESOLVED (59-08 objective + Task 2): accept the clamp as-is (Option a) — `ResolveLoopPolicy` is NOT changed; only the plan seam re-generates, phase/milestone/project always park/escalate on a zero-clear.
   - What we know: the resolver hardcodes 0 for three of the four seams (grep-confirmed, `dispatch_helpers.go:926-930`), with an explicit "no repair branch at these levels" doctrine from Phase 52.
   - What's unclear: whether CONTEXT.md's D-07 wording ("if iterations remain") anticipated this clamp, or whether it implicitly expects the resolver to change.
   - Recommendation: flag as a discuss-phase-worthy decision fork if not already resolved; the SAFEST default (smallest blast radius) is to accept the clamp as-is and let phase/milestone/project rounds always park/escalate on a zero-clear, matching existing Phase 52 doctrine.

2. **Exact refspec syntax for go-git branch deletion via `pkg/git`.**
   - RESOLVED (59-04 Task 1): the go-git delete-refspec spike runs first — the empty-source `:refs/heads/<branch>` form is confirmed against a scratch remote before `DeleteBranch`'s shape is committed.
   - What we know: the wire protocol supports it (Context7-confirmed `Delete` action).
   - What's unclear: the precise `config.RefSpec` string TIDE's existing go-git v5.19.0 pin needs (empty-source `:refs/heads/<branch>` is the standard git idiom, but not directly demonstrated against this exact library version in the fetched docs).
   - Recommendation: a 30-minute go-git spike (or a `Remote.Push` call against a scratch local repo) at the start of the D-11 implementation task, before committing to the shape in a `PLAN.md`.

3. **Should the scratch hosting-chain CRs (Pattern 1) be visually/semantically distinguished from real planning-DAG nodes anywhere outside the dashboard render (e.g. in `dependsOn` validation, to REJECT a plan/task that accidentally targets one)?**
   - RESOLVED (59-07 Task 1): documented as an unenforced convention this phase — the ownerRef cascade plus the fact that no emission path names a scratch host as a `dependsOn` target makes an admission guard unnecessary now; revisit only if a real violation appears.
   - What we know: D-17 says they render as ordinary visible nodes; nothing in CONTEXT.md addresses whether other nodes could validly `dependsOn` a scratch node.
   - What's unclear: whether this needs a CEL/admission guard or is acceptable as an unenforced convention.
   - Recommendation: Claude's Discretion per CONTEXT.md's own framing — the planner should make an explicit, documented choice rather than leaving it silently undefined.

## Environment Availability

Not applicable in the usual sense — this phase has no NEW external tool/service dependency. The existing kind/envtest/go-git/LangGraph-verifier-image toolchain (already verified live through Phases 56-58) is the full dependency set. One operational note carried from STATE.md: **no kind clusters are currently up** (`tide-test`/dogfood both torn down as of the 57.1 close) — D-18's two live billable proof laps will need a fresh cluster per the constrained-VM recipe (delete → recreate → pre-warm, one heavy run at a time) already documented in CLAUDE.md's Operating Notes.

| Dependency | Required By | Available | Version | Fallback |
|------------|------------|-----------|---------|----------|
| go-git | Branch deletion (D-11) | ✓ (pinned) | v5.19.0 | Spike needed to confirm exact delete-refspec API surface (Open Question 2) — no fallback needed, just verification |
| kind cluster | D-18 live billable proofs | ✗ (none up) | — | Stand up fresh per the constrained-VM recipe; not a blocker, just a pre-step |
| LangGraph verifier image | N filter-verifier dispatches (Pattern 2) | ✓ (existing, built) | pinned per chart | — |

**Missing dependencies with no fallback:** none.
**Missing dependencies with fallback:** kind cluster (trivially provisioned; not a real gap).

## Validation Architecture

### Test Framework
| Property | Value |
|----------|-------|
| Framework | Go: `go test` (envtest for unit/controller tests, Ginkgo v2.28+Gomega for `test/integration/kind`); Python: `pytest` (`cmd/tide-langgraph-verifier/verifier/tests/`) — needed ONLY if the filter-verifier evidence substitution extends `shadow_evidence.py` |
| Config file | `Makefile` targets `make test` (envtest), `make test-int` (kind) |
| Quick run command | `go test ./internal/controller/... -run TestGenerateFilter -v` (new tests, exact names TBD by planner) |
| Full suite command | `make test-int` (MUST read `MAKE_EXIT` + grep `^--- FAIL\|^FAIL\s`, per CLAUDE.md's standing convention) |

### Phase Requirements → Test Map
| Req ID | Behavior | Test Type | Automated Command | File Exists? |
|--------|----------|-----------|-------------------|-------------|
| FAN-04 (SC1) | N candidates generated, only winner's children materialize, DAG not multiplied by N | unit (envtest) | `go test ./internal/controller/... -run TestDispatchTidepoolReduce_Filter` | ❌ Wave 0 |
| FAN-04 (SC1) | Hosting-chain synthesis creates the minimum scratch chain per Rung | unit (envtest) | `go test ./internal/controller/... -run TestEnsureRungHostingChain` | ❌ Wave 0 |
| FAN-04 (SC1) | Deterministic severity-weighted pick, ties break to lowest sibling index | unit (pure Go, no client) | `go test ./internal/controller/... -run TestPickFilterWinner` | ❌ Wave 0 |
| FAN-04 (SC2) | Runner-up salvage record staged for ALL N candidates (winner included) | unit (envtest) + integration | `go test ./internal/controller/... -run TestStageGenerateFilterRound`, plus a kind spec | ❌ Wave 0 |
| FAN-04 (SC2) | Non-winner branches pruned AFTER salvage stages, never before | unit (sequencing test, mocked git) | `go test ./cmd/tide-push/... -run TestDeleteBranches_SequencedAfterStage` | ❌ Wave 0 |
| FAN-04 (SC3) | Round bounded by `maxShape`/aggregate-cap rails, park never clamp | unit (envtest) | `go test ./internal/controller/... -run TestGenerateFilterRails_ParkNeverClamp` | ❌ Wave 0 |
| FAN-04 (D-07) | Zero floor-clearers routes through `ResolveLoopPolicy` correctly per level | unit (envtest) | `go test ./internal/controller/... -run TestGenerateFilterZeroClear` | ❌ Wave 0 |
| FAN-04 (D-16) | Whole-round reservation (N×planner+N×verifier) incremental, no double-count | unit (envtest, mirrors `TestEnsureTidepoolGroupReservation` table) | `go test ./internal/controller/... -run TestEnsureTidepoolGroupReservation_Filter` | ❌ Wave 0 |
| FAN-04 (D-18) | Live billable proof, both trigger legs, at the plan seam | manual + kind (billable) | `test/integration/kind/testdata/generate-filter-fixture/` + a live cluster run | ❌ Wave 0 |

### Sampling Rate
- **Per task commit:** `go test ./internal/controller/... ./pkg/dispatch/... ./cmd/tide-push/...`
- **Per wave merge:** `make test-int` (full kind suite, MAKE_EXIT + FAIL-grep discipline)
- **Phase gate:** Full suite green before `/gsd:verify-work`, PLUS the ci.yaml-only gates (`make lint`, `verify-dashboard-freshness`, kind image-pin tests) wired into phase verification per the standing v1.0.8/v1.0.9 lesson.

### Wave 0 Gaps
- [ ] `internal/controller/tidepool_filter_test.go` (or extend `tidepool_test.go`) — covers the new `"filter"` reduce strategy's dispatch/pick/completion logic
- [ ] `internal/controller/hosting_chain_test.go` — covers scratch Plan/Phase synthesis per Rung, idempotency, ownerRef cascade
- [ ] `internal/controller/tidepool_rails_test.go` extension — covers D-16's extended reservation formula
- [ ] `cmd/tide-push/main_test.go` extension — covers `--delete-branches` (or equivalent flag), sequencing-after-stage
- [ ] `test/integration/kind/generate_filter_ceiling_test.go` — zero-spend mechanics prong (stub-image candidates, no OOM, rails proven), mirrors `tidepool_ceiling_test.go`'s shape
- [ ] Billable fixture under `test/integration/kind/testdata/generate-filter-fixture/` — the D-18 two-leg live proof
- [ ] `charts/tide/values.yaml` schema/parse test for the new `generateFilter` block, mirroring `ParseVerifyLevelDefaults`'s test table

*(No pre-existing test infrastructure covers N-candidate generate-and-filter — every gap above is new, though every gap has a directly analogous EXISTING test to pattern-match against from Phases 56/57/58.)*

## Security Domain

### Applicable ASVS Categories

| ASVS Category | Applies | Standard Control |
|---------------|---------|-----------------|
| V2 Authentication | no | Filter-verifier pods reuse the existing credproxy-signed-token model (`credproxy.Sign`), one token per K=1 dispatch, no new auth surface |
| V3 Session Management | no | Not session-based |
| V4 Access Control | yes | Filter-verifier pods MUST stay `ReadOnly: true` (existing `dispatchLevelVerifier`/`dispatchVerifier` posture) — a candidate-reading verifier must never gain write access to a DIFFERENT candidate's worktree |
| V5 Input Validation | yes | `ClassifyVerdict`'s fail-closed parsing applies per-candidate verdict; additionally, the NEW `generateFilter` request field (planner-emitted, untrusted-model-authored JSON) must validate `n` against the SAME bounds `TidepoolSpec.N`'s CEL floor uses (Minimum=2) plus the rails-resolved ceiling, at admission — never trust the model's requested N directly |
| V6 Cryptography | no | No new crypto surface |
| V1 Architecture | yes | The hosting-chain scratch CRs must not become an unbounded-recursion vector — a malicious/buggy planner requesting `generateFilter` on EVERY child it emits, nested arbitrarily deep, must still be bounded by the SAME `maxShape`/aggregate-cap rails as ordinary tidepool fan-out (D-03), not a separate unbounded mechanism |

### Known Threat Patterns for this stack

| Pattern | STRIDE | Standard Mitigation |
|---------|--------|---------------------|
| A planner-emitted `generateFilter.n` request exceeding the configured ceiling, used to force a wide, costly round | Denial of Service | D-02's "config gates" rule already mitigates this structurally — the request only fires where the operator's config gate is open, AND is "then bounded by rails" (D-02) — enforce the SAME `tidepoolShapeGateCheck` admission gate the config-declared path already uses, never a separate/weaker check for the planner-emitted leg |
| A branch-deletion bug (D-11) deleting the WINNER's branch instead of a loser's, or deleting before the salvage record lands | Tampering / data loss | Explicit test asserting the deletion set is `siblings minus LabelTidepoolWinner`, and a sequencing test asserting deletion only fires after a successful stage-push (Anti-Pattern list, above) |
| A candidate's filter-verifier evidence read leaking cross-candidate content (e.g. reading the wrong sibling's `out.json` due to a UID mix-up in the K=1 dispatch loop) | Information Disclosure / Tampering (of the verdict) | Each filter-verifier Job's env var (`FilterCandidateUID`-equivalent) must be set from the SPECIFIC sibling being judged, index-aligned with the Job's own owner ref — mirror `shadow_evidence.py`'s "no-op unless env var set" fail-safe (an unset/wrong UID degrades to "envelope unreadable," never silently reads a different sibling) |
| Hosting-chain synthesis creating unbounded scratch CRs under a compromised/looping planner | Denial of Service (etcd/API-server pressure) | Same `maxShape`/aggregate-cap rails (V1 above); additionally, scratch CRs are ownerRef-cascaded (D-17) so a runaway round is bounded and garbage-collected with its real parent, never orphaned |

## Sources

### Primary (HIGH confidence — direct codebase reads, this session)
- `api/v1alpha3/task_types.go:166-412` — `TidepoolSpec`/`ReduceSpec`/`DispatchOverride`/`TaskSpec` (PlanRef required, Rung enum)
- `api/v1alpha3/plan_types.go:24-58`, `phase_types.go:24-63`, `milestone_types.go:24-64` — confirmed NO `generateFilter`-shaped field exists today on any of the three
- `api/v1alpha3/project_types.go:299-335, 493-601` — `FanoutConfig`/`FanoutLevelOverrides` (Task-only, doc comment flags "future phase"), `ProjectSpec.Fanout`
- `api/v1alpha3/loop_types.go` (full file) — `LoopPolicy`/`LoopStatus`/`EvaluationSummary`/`LoopLevel`/`ExitReason`
- `internal/controller/tidepool.go` (full file, ~683 lines) — readiness gate, quorum pick, winner stamp, `resolveRungWinnerParent` (all four Rung cases), `ensureRungWinnerCarried`
- `internal/controller/tidepool_rails.go` (full file, ~399 lines) — shape gate, wave-cap gate, `ensureTidepoolGroupReservation` (D-13 incremental reservation, the double-count fix)
- `internal/controller/task_controller.go:290-440, 3150-3530` — `expandConfigDeclaredTidepool`, `hasDeterministicFailure`/`gateCommandFindingSeverity`, `dispatchTidepoolJudge`/`handleTidepoolJudgeCompletion`
- `internal/controller/verify_panel.go` (full file) — `reduceGateDecisions`/`dominanceVerdict`/`quorumVerdict`/`mergePanel` (Phase 58 severity-fold precedent)
- `internal/controller/dispatch_helpers.go:560-951, 1088-1108` — `ResolveTidepoolRails`, `verificationEnabledForLevel`, `resolveVerifyPanelSeats`, `ResolveLoopPolicy` (the MaxIterations=0 clamp), `dispatchLevelForTask`
- `internal/controller/level_verify.go:153-401, 563-653` — `levelVerifyDecision`, `maybeRunLevelVerify`, `dispatchLevelVerifier`, `exhaustLevelVerify`, `applyLevelLoopStatus`
- `internal/controller/plan_controller.go:1785-1810` — `severityScore`/`replanStalled`
- `internal/controller/artifact_push.go` (full file) — `taskFindingsProvenMissing`, `plannerMaterialized`, `stageEntry`/`ensureTaskEntries`/`triggerArtifactPush`
- `internal/reporter/materialize.go:451-510` — `ExpandTidepool` (naming/labeling convention)
- `pkg/dispatch/verdict.go` (full file) — `Verdict`/`Finding`/`GateDecision`/`ClassifyVerdict`
- `pkg/dispatch/verify_defaults.go` (full file) — `LevelVerifyDefault`/`VerifyPanel`/`ParseVerifyLevelDefaults`/`validateVerifyPanel` (the config-parsing precedent to mirror)
- `pkg/dispatch/childcrd.go` (full file), `pkg/dispatch/envelope.go:762-832` — `ChildCRDSpec`, `expandedChildCount`/`childExpansionCount` (the tidepool-in-child-JSON probe precedent), `NewTerminationStub`
- `pkg/git/worktree.go:30-31`, `pkg/git/integrate.go`, `pkg/git/push.go:61` — `TaskBranchName`, `IntegrateTaskBranches`, confirmed NO delete-branch function exists
- `cmd/tide-push/main.go:150-370` — `EnvelopeStage`, `destPrefixPattern`, `parseStageEnvelopes`, full flag set (confirmed no `--delete-branches` flag exists today)
- `cmd/tide-langgraph-verifier/verifier/shadow_evidence.py` (full file) — the pod-side evidence-substitution mechanism, and its own docstring explaining the deleted manager-side predecessor
- `internal/dispatch/podjob/jobspec.go:266-278, 807-825` — `ShadowCandidateUID`/`ShadowReferenceUID` env wiring
- `internal/subagent/common/templates/plan_planner.tmpl:80-130`, `task_reduce.tmpl` (full file) — the fan-out emission directive precedent, the "thin no-tools judge" being replaced
- `charts/tide/values.yaml:297-537` — `subagent.levels`, `subagent.verify.levels` (full panel block), `fanout.defaults`/`fanout.levels.task`
- `internal/owner/label.go:55-69` — `LabelTidepoolGroup`/`Role`/`Winner`/`Index` constants
- `.planning/config.json` — `workflow.nyquist_validation: true` (Validation Architecture section required), no `security_enforcement` key (Security Domain section required, treated as enabled)
- `.planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/58-RESEARCH.md` — format/style precedent for this document's Validation Architecture and Security Domain sections

### Secondary (MEDIUM confidence)
- go-git v5.19.0 branch-deletion refspec syntax — Context7-confirmed the wire-level `Delete` action exists (`plumbing/protocol/packp/updreq.go`), but the exact `config.RefSpec` empty-source string was not directly demonstrated against a `Push()` call in the fetched docs (standard git idiom, high probability correct, not independently verified this session — see Assumption A1 / Open Question 2)

### Tertiary (LOW confidence)
- None — every claim in this document traces to either a direct codebase read (this session) or a Context7-fetched official doc; no unverified WebSearch-only claims were used.

## Metadata

**Confidence breakdown:**
- Standard stack / reusable machinery: HIGH — every cited function/type/file was read directly in this session against the current `main` tree
- Architecture (hosting synthesis, pick function, salvage staging): MEDIUM-HIGH — the REUSABLE pieces are HIGH confidence; the NOVEL design (exact hosting-chain shape, exact severity-weighting formula, exact branch-delete flag shape) is Claude's Discretion per CONTEXT.md and is presented here as a recommended pattern, not an asserted final design
- Pitfalls: HIGH — all five are drawn from direct code reads (the deleted evidence-read mechanism, the MaxIterations=0 clamp, the lexicographic tiebreak, the reservation double-count precedent) plus the OBS-04 staging discipline's own documented doctrine
- Security domain: MEDIUM — ASVS mapping is derived by direct analogy to Phase 58's own Security Domain section (a verified precedent) rather than a fresh independent threat-model session

**Research date:** 2026-08-01
**Valid until:** ~14 days (this is an actively-developed area of the codebase — Phase 60/61/62 land soon after and may touch shared code paths like `ResolveLoopPolicy`, `ensureTidepoolGroupReservation`, or `resolveRungWinnerParent`)
