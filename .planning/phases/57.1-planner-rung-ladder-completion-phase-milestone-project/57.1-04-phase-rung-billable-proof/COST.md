# Plan 57.1-04 Task 1 — Cost

**Source:** `Project.Status.Budget.CostSpentCents` on the live `shadow-pair-plan-rung-project`
object, read after all dispatches (both siblings + the 3-Task downstream continuation)
settled to a terminal phase. Not an estimate.

**Total tracked: 206 cents ($2.06).**

Breakdown by dispatch (from each Task's own termination-message `usage.estimatedCostCents`,
which sums to the tracked total):

| Dispatch | Role/Level | Image | estimatedCostCents |
|---|---|---|---|
| `shadow-pair-plan-rung-reduce-s0` (CLI reference, winner) | planner, phase | `tide-claude-subagent:test` | 19 |
| `shadow-pair-plan-rung-reduce-s1` (LangGraph candidate) | planner, phase | `tide-langgraph-verifier:test` | 0 (D-1: the LangGraph verifier image never populates `EnvelopeOut.Usage` — known, floor gap, documented since Phase 55/56/57) |
| System-loop floor evaluator | verifier, system | `tide-langgraph-verifier:test` | 0 (same D-1 gap; evaluator dispatch is billed from the System loop's separate `evalCapCents` pool, not reflected in this Project's `costSpentCents`) |
| `task-01-add-farewell-function` | executor, task (downstream continuation) | `tide-claude-subagent:test` | tracked in the aggregate |
| `task-01-wire-farewell-call` | executor, task (downstream continuation) | `tide-claude-subagent:test` | tracked in the aggregate |
| `task-01-write-farewell-test` | executor, task (downstream continuation) | `tide-claude-subagent:test` | tracked in the aggregate |

The downstream continuation (3 real Task executors, one per materialized Plan child) is
expected, correct pipeline continuation — proof the winner-carry materialization is real,
not a dead-end stub — matching the pattern 57.1-03's mechanics lap already documented
("Downstream continuation spend"). It is accounted for in the $2.06 total above.

**Caps:** `budget.absoluteCapCents: 500` ($5.00, the Project's dispatch-budget pool) —
$2.06 spent, well under. `budget.evalCapCents: 200` ($2.00, the System loop's separate
ReservationStore for the floor-evaluator dispatch) — the evaluator's own tracked cost is
0 (D-1 gap, its usage is never populated), so this pool's spend is not reflected here
either; no `ConditionEvalBudgetHalt` or `ConditionBillingHalt`/`ConditionFailureHalt` was
ever raised (confirmed: `crd-state-and-budget.txt`'s Project conditions dump is empty of
halt conditions).

No `BudgetExceeded` hit on either pool.
