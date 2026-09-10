# Cost — plan 57-18 Task 1 live laps

**Source:** `Project.Status.Budget.CostSpentCents` on
`shadow-pair-plan-rung-project` (namespace `tide-shadow-pair-plan-rung`),
read via
`kubectl get project shadow-pair-plan-rung-project -n tide-shadow-pair-plan-rung -o jsonpath='{.status.budget.costSpentCents}'`.

## Lap 5 (2026-07-27, the resume lap — the one that produced this bundle's evidence)

**Tracked spend: 46 cents ($0.46)**, on a fresh Project in the warm
`tide-shadow-rung-18b` cluster. Comfortably inside the plan's "one to two
dollars" target and far under the fixture's `absoluteCapCents: 500` ($5).

That figure covers, in one uninterrupted run:

- one ordinary plan-level planner dispatch (Task UID `37293968-…`) that the
  reconciler fired before the fixture's `Validated` stamp landed — it supplied
  this lap's own D-A4 live evidence at no extra effort (`d-a4-live.txt`),
- both tidepool siblings (`…-reduce-s0` CLI, `…-reduce-s1` LangGraph), each
  reaching `Succeeded`, and the reduce group Task reaching `Succeeded`.

**Floor, not an exact total.** The LangGraph verifier image still never
populates `EnvelopeOut.Usage` (pre-existing gap, `deferred-items.md` D-1, the
same caveat 57-14's RUN-INFO.md recorded), so sibling s1's real provider spend
is not reflected in the tracked figure.

**No `SystemExperiment` was applied and no promotion was run** — this lap's
spend contains no evaluator dispatch. `evalCapCents: 200` went entirely unused.

## Prior laps in this plan (superseded, recorded for the total)

An earlier session (same plan, before the fixes were committed) spent a tracked
**273 cents ($2.73)** across four dispatch attempts that root-caused three real
product defects and then hit an external Anthropic credit exhaustion. That
session's detail is in this plan's SUMMARY.md Deviations section; its
`BLOCKER.md` is HISTORICAL — the account was re-probed and funded before lap 5.

**Running tracked total for plan 57-18: 319 cents ($3.19)** across two sessions.
