# Cost — Plan 57-15 Task 1 (plan-rung billable shadow-pair)

**Source:** `Project.Status.Budget.costSpentCents` (settled reservation record),
cross-checked against each dispatch's own termination-message `usage` block
(`termination-messages.txt`, `envelopes-in-out.txt`).

## Total tracked

**27 cents ($0.27)**, per `Project.Status.Budget.costSpentCents = 27`
(`crd-state-and-budget.txt`). Cap `absoluteCapCents: 500` never approached;
`evalCapCents: 200` never approached.

## Per-dispatch breakdown

| Dispatch | Image | Result | Tracked cost |
|---|---|---|---|
| s0 (CLI reference, `84028ad2...`) | `tide-claude-subagent:57-18` | Succeeded, 4 files changed (PLAN.md + 3 children) | 27 cents (`usage.estimatedCostCents: 27`; in=137, out=10547, cacheRead=164082, cacheCreation=16386) |
| s1 (LangGraph candidate, `4f73566d...`) | `tide-langgraph-verifier:test` | **Failed** (exitCode 1, `agent-error: Recursion limit of 100 reached`) | **Not reflected in the tracked total** — the LangGraph verifier image does not populate `EnvelopeOut.Usage` (pre-existing, already-deferred gap, `deferred-items.md` D-1). This is a FLOOR, not the true total: s1 ran for ~139s of real API traffic (credproxy active `20:26:07`–`20:28:28`) before crashing, which is real, uncounted spend. |
| System evaluator (floor judge, `05e95860...`) | `tide-langgraph-verifier:test`, model `claude-haiku-4-5` | Succeeded, verdict BLOCKED | **Not reflected in the tracked total** — same D-1 gap (the evaluator dispatch runs the same verifier image). Real API traffic occurred (`20:36:04`–`20:36:17`, ~13s). |

## Note on the deleted rogue Job

An ordinary (non-tidepool) Plan-level planner Job (`tide-plan-d21e8df6...-1`,
`role=planner`, `level=plan`, empty prompt) was auto-dispatched by the
reconciler against the hand-authored Plan immediately upon its creation —
before either tidepool sibling ran, and before any of this Job's real API
calls could be observed in the budget. This is the SAME rogue-dispatch shape
plan 57-14's mechanics lap documented and defused (`57-14-rung1-mechanics/run.log`
lines 27-38: "the reconciler's ordinary (non-rung) Plan/Milestone/Phase-level
planner dispatch on the fixture's hand-authored Plan"). It was deleted
(`kubectl delete job ...`) within seconds of being observed — the pod had
been Running ~2 minutes with an EMPTY prompt when caught; whether any real
API call completed before deletion could not be confirmed or ruled out from
the evidence available (no cost was posted to `Project.Status.Budget` from
it, and it never appears in `crd-state-and-budget.txt`'s final Job list —
consistent with either zero spend or a spend the credproxy sidecar's own
short-lived TLS session never surfaced to `.status`). Flagged here for
transparency; not folded into the "27 cents" tracked figure since no
budget delta was ever attributed to it.

## Real total (transparent floor)

**27 cents is a floor, not the true total.** The true total also includes
whatever s1's ~139s of real Claude API traffic before its recursion-limit
crash cost, and the ~13s the floor evaluator's real Claude API traffic cost
— both real, both unrecorded by the manager's budget ledger due to the
pre-existing D-1 gap. Both are believed to be small (single-digit cents
each, consistent with s0's per-dispatch cost and the evaluator's short
13-second runtime), but this is not independently verified against the
Anthropic console for this run.
