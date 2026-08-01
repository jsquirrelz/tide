# Plan 57.1-08 Task 1 — Cost

**Source:** `Project.Status.Budget.CostSpentCents`, read live off the `shadow-pair-plan-rung-project`
Project object after the full downstream continuation (3 Milestones -> phases -> plans ->
tasks) settled to a terminal state (all Jobs `Complete`, zero `Running`).

**Total spend: $1.20 (120 cents)**, against the fixture's `absoluteCapCents: 500` cap (24%).
No `BudgetExceeded`, `BillingHalt`, `FailureHalt`, or `EvalBudgetHalt` condition was raised
at any point (confirmed in `crd-state-and-budget.txt`'s Project conditions dump).

## Breakdown (by dispatch)

| Dispatch | Image | Real API call | Notes |
|---|---|---|---|
| Sibling s0 (CLI, project rung) | `tide-claude-subagent:test` | Yes | `estimatedCostCents: 27` (own envelope); model `claude-opus-4-8` |
| Sibling s1 (LangGraph, project rung) | `tide-langgraph-verifier:test` | Yes | Usage not populated on this image (known D-1 gap) — real call made, real non-empty output produced |
| Floor evaluator (system-level) | `tide-langgraph-verifier:test` | Yes | Usage not populated on this image either (same D-1 gap) |
| 3x Milestone-level ordinary planner | `tide-stub-subagent:test` (chart default; `Levels.milestone` unset pre-promotion) | No | Zero cost — stub image |
| 1x Phase-level ordinary planner | `tide-claude-subagent:test` (`Levels.plan.image` pin, shared plan/phase slot from Phase 57's own promotion) | Yes | Real cost, rolled into the total |
| 2x Plan-level ordinary planner | `tide-claude-subagent:test` (same `Levels.plan.image` pin) | Yes | Real cost, rolled into the total |
| 2x Task-level executor | `tide-stub-subagent:test` (chart default) | No | Zero cost — stub image |

The $1.20 total is the Project's own rolled-up cumulative spend across ALL of the above —
the shadow-pair siblings' own dispatch plus the entire downstream continuation the winner's
3 materialized Milestones triggered (matching the same "downstream continuation incurs real
cost at this rung" pattern plan 57.1-06/57.1-07 both documented, now realized at real
non-zero API-call scale for the first time on this specific rung — 57.1-07's own cheap-tier
lap never got tokens spent downstream because credproxy-readiness contention killed all 3
concurrent plan-level Jobs before any call was made). This run's downstream cascade
completed cleanly with NO credproxy-readiness contention (all Jobs `Complete`, no
`Failed`/`BackoffLimitExceeded`) — the 57.1-07-flagged resource-contention risk did not
recur here.

## Prior blocked attempt

The FIRST attempt at this plan's Task 1 (same day, prior session) failed at the Anthropic
account's own credit-balance boundary before either sibling produced any output —
**$0.00** was spent on that attempt (see `RESULT.md`'s "credit balance resolved" section).
The $1.20 above is entirely from this (successful) re-run, after the operator topped up the
account.
