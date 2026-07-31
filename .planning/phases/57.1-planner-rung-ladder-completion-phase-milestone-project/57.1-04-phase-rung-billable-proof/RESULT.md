# Plan 57.1-04 — phase-rung billable proof — RESULT

## Task 1 — floor CLEARED (`APPROVED`, 0 findings)

Real N=2 billable shadow-pair on the production tier (`claude-sonnet-4-6`, both sibling
images `:test` rebuilt from current HEAD and confirmed byte-identical to 57.1-03's own
last build — zero code drift since the mechanics lap). Both siblings dispatched as
planners at `Level=phase, Rung=phase`:

- **s0 (CLI reference, quorum winner):** committed `PLAN.md` + 3 real `Plan` children to
  its own `tide/wt-7bb52222-e840-46bf-a5ac-65100c5f0b8f` branch (commit `1c8f0cc`, 59
  insertions). `estimatedCostCents=19`.
- **s1 (LangGraph candidate):** emitted 3 real `Plan` children via its envelope (its own
  branch legitimately empty — the established envelope-channel finding since Phase 57).

Reduce converged `Succeeded` (`TidepoolQuorumApproved`); winner-carry materialized all 3
children owned `Controller=true` by the target Phase (`shadow-pair-plan-rung-phase`). D-02
baseline resolved deterministically and confirmed live (`baseline-ref-applied.txt`: 4
lines, all assertions hold — never the placeholder, never a `tide/run-` ref).

**Floor verdict: `APPROVED`, 0 findings.** Summary (`floor-verdict.json`): "LangGraph
sibling clears the fixed floor: 3 children (Plan kind, non-empty names), valid dependency
graph (no cycles, all references exist), matches reference scope (add farewell function,
wire into main, add test), no catastrophic regressions." Full reasoning cross-referenced
against all four floor criteria in `judge-rationale.txt`.

Cost: **$2.06 tracked** (`COST.md`), well under the $5 cap. No `PromotionRecord`.
Experiment parked at `AwaitingApproval`. Full detail: `run.log`, `crd-state-and-budget.txt`.

**Same-value confirmation, disclosed up front (before the operator decision below):** this
promotion's target is `PromotionTarget{Level: plan, Field: image}` because
`levelOverrideKey("phase") == "plan"` — the phase rung is planned by the SAME
`Levels.plan` config slot the plan rung already promoted to the LangGraph ref in Phase 57.
Approving here is expected to be an IDEMPOTENT same-value confirmation (`new_value ==
previous_value`, both the LangGraph ref), not a fresh CLI→LangGraph transition. The
config-slot mechanics are still exercised and machine-checked (Task 3), but the real new
deliverable of this plan is the FLOOR VERDICT above — does the phase-level LangGraph
artifact clear the absolute floor, and does the human approve the rung at the SYS-01 park.

## Task 2 — OPERATOR DECISION (2026-07-31): "Approved"

The operator approved via the plan's SYS-01 checkpoint prompt (resume-signal: "approved"),
after the evidence bundle above was presented in full — the `APPROVED` floor verdict and
judge rationale addressing all four floor criteria (schema validity: 3 real `Plan`-kind
children with non-empty names; decomposition faithfulness: the candidate's 3 children match
the fixture prompt's 3 named deliverables, same scope as the CLI reference; dependency
coherence: valid `dependsOn` graph, no cycles, all references resolve; no catastrophic
regression: non-empty emission, no duplicate/mega-child), the CLI reference's own committed
decomposition as the regression baseline, the non-vacuous D-02 baseline assertion
(`tide/wt-7bb52222-...`, carrying a real commit), the `AwaitingApproval`/no-`PromotionRecord`
gate state, and the $2.06 cost. The same-value (shared `Levels.plan` slot) disclosure above
was presented to the operator BEFORE the decision was made — this approval is understood and
recorded as a **confirmation** of the already-LangGraph shared slot, not a fresh flip.

No rejection recorded. Per D-05, there is no escape-hatch outcome available on this path
regardless — approval was reached on the evidence's own merits. Task 3 (promotion
application + live-flip proof + exact-value rollback) proceeds.

---

Task 3 continuation appended below once run.
