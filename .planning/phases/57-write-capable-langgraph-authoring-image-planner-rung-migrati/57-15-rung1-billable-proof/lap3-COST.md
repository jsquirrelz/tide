# Plan 57-15 Task 1 — Lap 3 — Cost

**Tracked: 23 cents** (`Project.Status.Budget.costSpentCents`, sourced live
from the cluster — `kubectl get project shadow-pair-plan-rung-project -n
tide-shadow-pair-plan-rung -o jsonpath='{.status.budget}'`).

This is a **floor**, not the full spend, for the same reason every prior
lap of this fixture has recorded a floor: the LangGraph verifier image
(used by BOTH the candidate sibling s1 and the floor evaluator Job) does
not populate `EnvelopeOut.Usage`, so neither s1's dispatch cost nor the
evaluator's dispatch cost roll up into `Project.Status.Budget` (deferred
gap D-1, tracked since Phase 55/56). Only s0's (CLI) cost is reflected:

| Dispatch | Model | Tracked cost |
|---|---|---|
| s0 (CLI, reference) — plan-level decomposition | claude-sonnet-4-6 | 23 cents (`estimatedCostCents` in its own termination message) |
| s1 (LangGraph, candidate) — plan-level decomposition | claude-sonnet-4-6 | not populated (D-1) — real spend, unlogged |
| Floor evaluator | claude-haiku-4-5 | not populated (D-1) — real spend, unlogged |
| Rogue ordinary planner Job (deleted ~91s in, before completion) | claude-sonnet-4-6 | 0 (deleted before any terminal state; no cost roll-up attributed — confirmed via `Project.Status.Budget` immediately after deletion) |

Both this fixture's caps were never approached:
- `absoluteCapCents: 500` (project dispatch budget)
- `evalCapCents: 200` (system-loop eval budget)

No `BillingHalt`/`FailureHalt` condition was raised at any point in this
lap (`Project.Status.Conditions` — checked live, see
`lap3-crd-state-and-budget.txt`).
