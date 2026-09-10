# Run Info

- **Cluster name:** `tide-shadow-rung` (kind v0.31, kindest/node:v1.33.7)
- **Lap count:** 2 (attempt 1 surfaced fixture-materialization defects 3/4/5
  and the LangGraph worktree defect 1, all before/at the sibling dispatch;
  attempt 2, after fixes, ran both siblings to completion)
- **Cumulative cheap-tier spend:** `Project.Status.Budget.CostSpentCents =
  120` (tracked; CLI sibling's own `estimatedCostCents: 59` reported twice
  — once per attempt — accounts for it). This is a FLOOR, not an exact
  total: the LangGraph verifier image never populates `EnvelopeOut.Usage`
  (pre-existing, tracked gap, deferred-items.md D-1), so neither LangGraph
  attempt's real spend is reflected in the tracked figure. Both attempts
  stayed well under the fixture's `budget.absoluteCapCents: 500` cap; no
  `BudgetExceeded` was hit.
- **Teardown:** `kind delete cluster --name tide-shadow-rung` run at the end
  of this plan's execution — confirmed via `kind get clusters` returning
  "No kind clusters found" afterward.
