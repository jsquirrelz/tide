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
