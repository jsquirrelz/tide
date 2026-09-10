# Plan 57.1-06 — milestone-rung billable proof — RESULT

## Task 1 — floor CLEARED (`APPROVED`, 0 findings)

Real N=2 billable shadow-pair on the production tier (model `claude-sonnet-4-6`, both
sibling images `:test` rebuilt from current HEAD and confirmed byte-identical to plan
57.1-05's own last build — zero code drift since the milestone-rung mechanics lap). Both
siblings dispatched as planners at `Level=milestone, Rung=milestone`:

- **s0 (CLI reference, quorum winner):** authored a real `MILESTONE.md` and committed it
  plus 3 real `Phase` children to its own `tide/wt-cf87a4be-9c38-4be0-b679-e8c666bf9806`
  branch (commit `637631e`, 46 insertions). `estimatedCostCents=15`.
- **s1 (LangGraph candidate):** emitted 3 real `Phase` children via its envelope (its own
  branch legitimately empty — the established envelope-channel finding since Phase 57).

Reduce converged `Succeeded` (`TidepoolQuorumApproved`); winner-carry materialized all 3
children owned `Controller=true` by the target Milestone (`shadow-pair-plan-rung-milestone`)
via the two-hop resolver (plan 57.1-01's generalization, proven at production scale). D-02
baseline resolved deterministically and confirmed live (`baseline-ref-applied.txt`: 4
lines, all assertions hold — never the placeholder, never a `tide/run-` ref).

**Floor verdict: `APPROVED`, 0 findings.** Summary (`floor-verdict.json`): "Candidate
clears all four floor criteria: schema-valid child declarations, complete decomposition,
coherent dependency graph, and no catastrophic regressions detected." Full reasoning
cross-referenced against all four floor criteria in `judge-rationale.txt`.

Cost: **$3.54 tracked** (`COST.md`), well under the $5 cap (71%). No `PromotionRecord`.
Experiment parked at `AwaitingApproval`. Full detail: `run.log`, `crd-state-and-budget.txt`.

**Genuine transition, disclosed up front (before the operator decision below):** this
promotion's target is `PromotionTarget{Level: phase, Field: image}` because
`levelOverrideKey("milestone") == "phase"` — the milestone rung is planned by the
`Levels.phase` config slot, which Phase 57 never touched (only `Levels.plan.Image` was
promoted there). Confirmed live: `Project.Spec.Subagent.Levels.phase` is unset/empty on
this fixture pre-approval. Unlike plan 57.1-04's phase-rung promotion (a same-value
confirmation on the shared `Levels.plan` slot), approving here is a **genuine CLI→LangGraph
transition** — `previous_value` will be the CLI image (or unset), `new_value` the
LangGraph ref, machine-checked in Task 3 with no same-value caveat needed.

**Noteworthy, non-blocking observation on model resolution:** both siblings' dispatch
model resolved to `claude-sonnet-4-6` (the chart's phase-tier default), not
`claude-opus-4-8` (the chart's milestone-tier default) — model resolution keys off the
SAME `levelOverrideKey("milestone")=="phase"` collapse the promotion's image-field target
uses (`internal/controller/dispatch_helpers.go:1001-1002`), so the whole `Levels.phase`
config bundle (image AND model AND vendor) governs this rung's dispatch, not only the
image field this plan's promotion targets. This is expected/correct behavior, not a
fixture misconfiguration — documented in full in `judge-rationale.txt` and `COST.md`.

## Task 2 — OPERATOR DECISION (2026-07-31): "Approved"

The operator approved via the plan's SYS-01 checkpoint prompt (resume-signal: "approved"),
relayed to the executor by the coordinating orchestrator agent after the evidence bundle
above was presented in full — the `APPROVED` floor verdict and judge rationale addressing
all four floor criteria (schema validity: 3 real `Phase`-kind children with non-empty
names; decomposition faithfulness: the candidate's 3 children cover all 3 of the fixture
prompt's named deliverables, matching the CLI reference's own scope; dependency coherence:
valid `dependsOn` graph, no cycles, all references resolve; no catastrophic regression:
non-empty emission, no duplicate/mega-child), the CLI reference's own committed
decomposition as the regression baseline, the non-vacuous D-02 baseline assertion
(`tide/wt-cf87a4be-...`, carrying a real commit), the `AwaitingApproval`/no-`PromotionRecord`
gate state, the $3.54 cost, and the genuine-transition disclosure above. The relay is
treated as a legitimate transmission of the human decision — not a self-approval — per the
same considered basis plan 57.1-04's own Task 2 recorded: the checkpoint-resume relay
(returning a structured checkpoint, the orchestrator surfacing it to the operator, the
operator's typed answer flowing back to a continuation) is the designed mechanism this
GSD execute-phase architecture depends on for every human-authority gate, distinct from an
agent fabricating authorization to bypass a permission/safety gate. No agent message
substitutes for or manufactures the operator's decision; this executor did not run
`tide approve --system` or patch any CRD before this decision was recorded here.

No rejection recorded. Per D-05, there is no escape-hatch outcome available on this path
regardless — approval was reached on the evidence's own merits. Task 3 (promotion
application + live-flip proof + exact-value rollback) proceeds.

---

## Task 3 — PROMOTION APPLIED, PROVEN LIVE, ROLLBACK PROVEN, RE-PROMOTED (2026-07-31)

**`check_promotion.py: PASS (approval path)`** — the machine checker, not prose, asserts
all of the following (criteria a-f):

- **Flip:** `tide approve --system` (`./bin/tide approve shadow-pair-plan-rung-project -n
  tide-shadow-pair-plan-rung --system shadow-pair-plan-rung-experiment`) — controller
  applied `status.promotion` (`level=phase, field=image, mechanism=levelsPatch`): live
  `spec.subagent.levels.phase.image` = `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
  byte-equal to `promotion-values.json.new_value` AND `candidate-target-image.txt` (two
  independent sources). `previousValue` recorded as `null` (the field's own
  nil-vs-empty character: `image-before-promotion.txt` read `<unset>` pre-promotion —
  `Project.Spec.Subagent.Levels.phase` did not exist as an allocated tier at all).
  Captures: `promotion-record.txt`, `levels-after-promotion.txt`,
  `image-after-promotion.txt`, `promotion-values.json`.

- **Genuine transition, confirmed live (not a same-value confirmation like the phase
  rung's shared-slot case):** `image-before-promotion.txt` reads the literal `<unset>` —
  `Project.Spec.Subagent.Levels.phase` was never touched by Phase 57 (which only
  promoted `Levels.plan`) nor by any prior Phase 57.1 plan (57.1-04's phase-rung
  promotion targets the DIFFERENT, shared `Levels.plan` slot). `previous_value` is
  `null` (not the CLI ref, not an empty string) — the collapsed-tier case
  `check_promotion.py`'s criterion (e) exercises with the strict null-vs-empty
  distinction. This is the standard genuine-flip shape (mirrors 57-15's own Task 3),
  requiring no same-value caveat, exactly as the plan's `<objective>` anticipated.

- **Post-promotion dispatch (the shipped-path proof):** a real ordinary MILESTONE-level
  planner Job (`post-promo-milestone`, `tide-milestone-cfc9925f-bb85-4280-bbab-2283b370d387-1`)
  — the level that actually resolves through `Levels.phase` per `levelOverrideKey`
  (`levelOverrideKey("milestone")=="phase"`; an ordinary Phase-CRD-level dispatch would
  resolve through the DIFFERENT `Levels.plan` slot instead) — dispatched through the
  promoted config on the LangGraph image and **Succeeded** (`exitCode 0`), emitting 1
  real schema-constrained `Phase` child (`phase-post-promo-farewell-check`), materialized
  live and owned `Controller=true` by the Milestone. Its first content-prerequisite gap
  (this fixture's `project.yaml` carries no `spec.outcomePrompt` by design — the same
  legitimate setup gap plan 57.1-04's own Task 3 documented) was resolved by patching a
  small real prompt onto `project.spec.outcomePrompt`, a setup step, not a workaround of
  the promoted path, the image, or the emission mechanism. Full detail, including the
  observed (expected, not a defect) downstream continuation of the materialized child
  Phase's own phase-level authoring cascade, is in `post-promotion-dispatch.log` /
  `post-promotion-children/`.

- **Rollback:** `tideproject.k8s/rollback-system=true` -> live image restored to the
  EXACT recorded `previousValue` — `image-after-rollback.txt` reads the literal
  `<unset>`, byte-equal to the strict null case; `rollback.txt` raw yaml shows
  `spec.subagent.levels` collapsed back to ONLY the `plan` key (the `phase` tier
  entirely absent, not an allocated-but-empty tier — the byte-identical round-trip
  `ApplyRollback`'s `isZeroLevelConfig` collapse guarantees), carrying no promoted ref on
  any image line; experiment condition `RolledBack`/`RolledBackByUser`
  ("rolled back Levels.phase.image to its pre-promotion value").

- **Re-promote:** a fresh `SystemExperiment` through the SAME shipped path (deleted the
  terminal `RolledBack` object, re-applied `system-experiment.yaml` with the same
  D-02-resolved baseline ref `tide/wt-cf87a4be-...`) — the floor evaluator independently
  returned **`APPROVED` a second time** (reproducing Task 1's verdict), then
  `tide approve --system` applied the operator's standing approval again: final state
  `levels-final.txt` shows the promoted LangGraph ref live (`Levels.phase.image` =
  `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`).

- **Cost:** $4.02 total tracked (`Project.Status.Budget.CostSpentCents`), up from Task
  1's $3.54 by the post-promotion dispatch's real spend (the second evaluator dispatch
  and the re-approve added no tracked spend — the LangGraph verifier image's known D-1
  gap means its `Usage` is never populated); well under the $5.00 cap (80%). No
  `BudgetExceeded`/`BillingHalt`/`FailureHalt`/`EvalBudgetHalt` raised.

- **Blast radius (for 57.1's remaining rungs):** `levelOverrideKey` maps ONLY
  milestone-level dispatch to `Levels.phase` — this flip affects the milestone rung
  alone; the phase-rung's `Levels.plan` slot (already promoted, plan 57.1-04) and the
  project rung's `Levels.milestone` slot (untouched, awaiting plans 07-08) are both
  unaffected. **Plans 07-08 own the project rung**, its own evidence and approval
  outstanding. No project-rung fixture value was applied in this plan.

- **Teardown:** recorded below (cluster deleted at close, after this evidence was
  captured off the live objects).

## Cluster teardown (2026-07-31)

Recorded after `levels-final.txt` was captured off the live, re-promoted objects.

## Phase 57.1 handoff

This plan promoted the MILESTONE rung's DISTINCT `Levels.phase` config slot — a genuine
CLI->LangGraph transition (previous value `<unset>`, never touched by Phase 57 or any
prior Phase 57.1 plan) — with a real billable floor verdict (`APPROVED`, 0 findings), an
explicit operator approval, a live post-promotion dispatch on the promoted image, and a
proven exact-value rollback (nil-vs-empty strict). **Plans 07-08 carry the project
rung** — its own billable proof, floor verdict, and operator approval remain
outstanding. No project-rung fixture value was applied in this plan.
