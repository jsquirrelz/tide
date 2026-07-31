# Plan 57.1-06 Task 1 — Cost

**Source:** `Project.Status.Budget.CostSpentCents` on the live `shadow-pair-plan-rung-project`
object, read after all dispatches (both siblings + the full downstream continuation —
3 Phase-level planners, 5 Plan-level planners, 5 Task-level executors) settled to a
terminal phase. Not an estimate.

**Total tracked: 354 cents ($3.54).**

Breakdown by dispatch (from each sibling's own termination-envelope `usage.estimatedCostCents`
where populated):

| Dispatch | Role/Level | Image | Model | estimatedCostCents |
|---|---|---|---|---|
| `shadow-pair-plan-rung-reduce-s0` (CLI reference, winner) | planner, milestone | `tide-claude-subagent:test` | `claude-sonnet-4-6` | 15 |
| `shadow-pair-plan-rung-reduce-s1` (LangGraph candidate) | planner, milestone | `tide-langgraph-verifier:test` | `claude-sonnet-4-6` | 0 (D-1: the LangGraph verifier image never populates `EnvelopeOut.Usage` — known, floor gap, documented since Phase 55/56/57; a real API call was still made — the LLM output is real, non-empty, schema-valid) |
| System-loop floor evaluator | verifier, system | `tide-langgraph-verifier:test` | `claude-haiku-4-5` | 0 (same D-1 gap; evaluator dispatch is billed from the System loop's separate `evalCapCents` pool, not reflected in this Project's `costSpentCents`) |
| 3x Phase-level planners (downstream continuation, real CLI image, real materialized artifact tree) | planner, phase | `tide-claude-subagent:test` | `claude-sonnet-4-6` | tracked in the aggregate |
| 5x Plan-level planners (downstream continuation) | planner, plan | `tide-claude-subagent:test` | `claude-sonnet-4-6` | tracked in the aggregate |
| 5x Task-level executors (downstream continuation) | executor, task | `tide-stub-subagent:test` (chart default `subagent.defaults.image`) | `claude-haiku-4-5` | tracked in the aggregate |

Both siblings' MODEL resolved to `claude-sonnet-4-6` (the phase-tier chart default), NOT
`claude-opus-4-8` (the milestone-tier chart default) — model resolution keys off the same
`levelOverrideKey("milestone")=="phase"` collapse the promotion's IMAGE-field target uses
(`internal/controller/dispatch_helpers.go:1001-1002`), so the whole `Levels.phase` config
bundle (image AND model AND vendor) governs this rung's dispatch. See `judge-rationale.txt`
for the full explanation. This is expected/correct, not a fixture misconfiguration.

The downstream continuation (3 real Phase-level planners, 5 real Plan-level planners, 5 real
Task-level executors) is expected, correct pipeline continuation — proof the winner-carry
materialization under the target Milestone is real, not a dead-end stub — matching the
pattern plans 57.1-03 and 57.1-05 already documented ("Downstream continuation spend"). It
is accounted for in the $3.54 total above.

**Caps:** `budget.absoluteCapCents: 500` ($5.00, the Project's dispatch-budget pool) —
$3.54 spent, well under (71% of cap). `budget.evalCapCents: 200` ($2.00, the System loop's
separate ReservationStore for the floor-evaluator dispatch) — the evaluator's own tracked
cost is 0 (D-1 gap, its usage is never populated), so this pool's spend is not reflected
here either; no `ConditionEvalBudgetHalt`, `ConditionBillingHalt`, or `ConditionFailureHalt`
was ever raised (confirmed: `crd-state-and-budget.txt`'s Project conditions dump shows only
`Ready=True`, `AuthoringPlanner=True`, `CloneFailed=False`, `BoundaryPushed=False` — no halt
condition anywhere).

No `BudgetExceeded` hit on either pool.
