# DEFECTS.md — Phase 57.1 Plan 05 (milestone-rung cheap-tier mechanics lap)

## Summary

Lap count: **1** (clean on the first live exercise — no re-lap needed).
Cumulative cheap-tier spend: **$3.02** (`Project.Status.Budget.CostSpentCents
= 302`), well under the fixture's `budget.absoluteCapCents: 500` /
`evalCapCents: 200` caps; no `BudgetExceeded` ever hit. Zero promotions
applied, zero images flipped.

This is the first rung whose own first live exercise found **zero**
mechanism-blocking defects. Plan 57.1-03's generalized
`render_planner_system_prompt()` level-keyed emission-contract table
(`_LEVEL_CONTRACT["milestone"] = ("Phase", "milestoneRef")`) and plan
57.1-01's generalized `resolveRungWinnerParent` two-hop `milestone` case both
worked correctly on their FIRST live exercise at this rung — exactly the
"pay down the defect class once for the whole ladder" outcome plan 57.1-03's
own SUMMARY predicted for plans 05/07.

## Assumption A3 resolution — the milestone-rung prompt is answerable by
milestone_planner.tmpl

**Confirmed live, no defect.** The CLI (reference) sibling authored a real
`MILESTONE.md` (36 lines) via the Write tool, correctly interpreting
`milestone_planner.tmpl`'s "Author MILESTONE.md... Decompose the milestone
into Phase child-CRD specs" directive against `fixture-prompt.md`'s
milestone-rung prompt, and emitted exactly 3 `kind: "Phase"` children under
`children/` with correct `milestoneRef`/`dependsOn` shape
(`phase-01-add-farewell-function` -> `[phase-02-wire-farewell-into-main,
phase-03-add-farewell-test]`, matching the prompt's declared DAG). No prompt
rewrite was needed beyond the one-time re-pointing this plan's Task 1 already
did.

## Assumption — the LangGraph sibling emits schema-constrained Phase children
at the milestone rung

**Confirmed live, no defect (plan 57.1-03's fix generalizes cleanly).** The
LangGraph candidate sibling emitted exactly 3 `kind: "Phase"` children
through the structured `ChildCRDEmission` response (never the Write tool,
never a `kind: "Task"` or `kind: "Plan"` mismatch), each carrying the single
required `milestoneRef` field plus `dependsOn` — byte-matching
`_LEVEL_CONTRACT["milestone"]`'s `(child_kind="Phase",
parent_ref_field="milestoneRef")` contract shipped in plan 57.1-03. No code
change was needed in `cmd/tide-langgraph-verifier/` for this rung.

## Assumption — the two-hop baseline/winner-carry walk resolves the target
Milestone correctly

**Confirmed live, no defect (plan 57.1-01's generalized resolver, live for
the first time at this rung).** `resolveRungWinnerParent`'s `case
"milestone":` branch walked winner Task -> `Spec.PlanRef` (hosting Plan) ->
`Plan.Spec.PhaseRef` (hosting Phase) -> `Phase.Spec.MilestoneRef` (target
Milestone) and materialized the winner's 3 Phase children owned
(`Controller=true`) by `shadow-pair-plan-rung-milestone`
(`uid=b3eb8892-4455-4155-b8c3-273cc70bb751`) — see `winner-carry.txt`. This
is the FIRST live exercise of this rung's specific two-hop case (plan
57.1-02's kind proof exercised it structurally; this is the first real
shadow-pair dispatch to walk it end-to-end).

## Non-blocking observation — both siblings self-declare a `milestoneRef`
that does not match the real target Milestone's name

**Found:** the floor evaluator's one `major`-severity finding
(`decomposition-faithfulness`, see `floor-verdict.json`) — the CLI reference
authored `milestoneRef: "add-farewell-feature"` (an invented slug) and the
LangGraph candidate authored `milestoneRef: "shadow-pair-plan-rung-project"`
(the Project's name, not the Milestone's). Neither matches the real
Milestone's name (`shadow-pair-plan-rung-milestone`).

**Why this is NOT a defect:** neither `milestone_planner.tmpl` (the CLI's
rendered prompt) nor `fixture-prompt.md` (the shared prompt content) ever
tells either sibling the real Milestone object's `metadata.name` — both
siblings are inventing a plausible-looking value from the prompt's own
prose, which is expected given the information they're given. Critically,
the self-declared `milestoneRef` is NOT what ownership is derived from:
`ensureRungWinnerCarried` resolves the target Milestone independently via
the two-hop walk (above) and the reporter's `BuildReporterJob(parentObj,
...)` / `EnsureOwnerRef` stamps the REAL name onto the materialized objects
regardless of what the child JSON self-declared — confirmed live:
`kubectl get phase ... -o json` shows `spec.milestoneRef:
shadow-pair-plan-rung-milestone` on every materialized Phase (the correct,
reporter-overwritten value), not either sibling's invented string. This is
the exact same shape as plan 57.1-03's Defect #2 (an accurate-but-misleading
floor finding against non-authoritative self-declared metadata) — REPAIRABLE
with a real, reasoned finding still satisfies this plan's must_have that
`Status.Evaluation` be genuinely populated. Not fixed; not blocking.

## Rogue-Job handling (documented pattern, not a new defect) — see
`deferred-items.md` for one operational side effect this lap surfaced

Both the plan-level scaffold Plan's rogue ordinary-hierarchy planner Job
(README step 5 pattern, present at every rung) and the Project's own
project-level authoring-planner Job (dispatched automatically on Project
creation, using the chart-default stub-subagent image — zero cost, zero
manual intervention needed) appeared during this lap. The plan-level rogue
Job was caught (within its first ~50s window) and deleted per the documented
selector before it could spend against the real key. Deleting it left the
Project's own top-level boundary-push Job in a `Failed`/`PushFailed`
condition (root-caused, logged to `deferred-items.md` — out of this plan's
file scope, does not affect any must_have; `crd-state.txt` deliberately
excludes `Project`).

## Downstream continuation spend (observed, not a defect)

Once the winner's 3 Phase children materialized owned by the target
Milestone (a REAL materialization, not a stub), the ordinary hierarchy
machinery correctly continued the pipeline exactly as plan 57.1-03 observed
one rung down: each new (non-`Validated`) Phase dispatched its own real
phase-level planner Job (`Levels.plan.image` — the shared slot, real CLI
image), decomposing into real Plan children, which then dispatched their own
real plan-level planner Jobs, decomposing into real Task children, which
dispatched stub-image Task executors — all settled to `Succeeded` before
evidence capture. This is expected, correct continuation of a genuinely
materialized artifact tree (proof the winner-carry target is REAL), not a
runaway loop; it is accounted for in the `$3.02` total, which stayed well
under the fixture's $5 cap throughout.
