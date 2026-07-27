# Cost — plan 57-18 Task 1 live lap

**Source:** `Project.Status.Budget.CostSpentCents` on
`shadow-pair-plan-rung-project` (tide-shadow-pair-plan-rung namespace),
read via `kubectl get project shadow-pair-plan-rung-project -n
tide-shadow-pair-plan-rung -o jsonpath='{.status.budget.costSpentCents}'`.

**Tracked spend at session end: 273 cents ($2.73).** This is a FLOOR, not
an exact total — the LangGraph verifier image never populates
`EnvelopeOut.Usage` (pre-existing gap, `deferred-items.md` D-1, same caveat
57-14's RUN-INFO.md recorded), so none of the four LangGraph-sibling
attempts' real spend is reflected in this tracked figure.

**Why this exceeds the plan's "one to two dollars" target:** the live lap
required FOUR dispatch attempts (not one) to chase down and root-fix three
real product defects (see SUMMARY.md Deviations):
1. Attempt 1 — baseline lap, surfaced "CLI sibling succeeds but never
   commits."
2. Attempt 2 — after fix 1 (literal git-command prompt directive),
   surfaced the same non-commit outcome (fix insufficient) plus a
   reproducible LangGraph recursion-limit failure.
3. Attempt 3 — after fix 2 (RECURSION_LIMIT 50->100), surfaced that fix 1's
   literal git-command directive was actively unsafe (`claude exit 1` when
   the model's own Bash git-commit attempt is denied under
   `--permission-mode acceptEdits`).
4. Attempt 4 — after fix 3 (deterministic commit gated on
   `env.IsRepoWriteCapable()`, template directive corrected to NOT ask the
   model to run git itself) — both siblings failed INSTANTLY with zero
   tokens spent: `Project.Status.Conditions` now carries `BillingHalt:
   CreditBalanceTooLow` — the Anthropic account backing
   `~/.tide/anthropic.key` ran out of credit mid-session. See BLOCKER.md.

**Budget cap:** `absoluteCapCents: 500` ($5) was never exceeded; the
BillingHalt is a provider-account-balance condition, unrelated to this
Project's own cap.

**Real, unavoidable cost of the 8 dispatched sibling attempts plus the one
naturally-occurring ordinary-planner dispatch (D-A4 evidence, $0.25) that
fired before the fixture's Plan was stamped Validated.**
