# Blocker — Anthropic account credit exhausted mid-lap

> **HISTORICAL — CLEARED 2026-07-27. Superseded by `RESULT.md`.**
> The account was re-funded and re-probed live (HTTP 200 with a real
> completion) before lap 5, which then ran end-to-end with real model
> responses and produced this bundle's evidence. Nothing below is a current
> condition; it is retained only as the record of why the earlier session
> stopped. Read `RESULT.md` for the live outcome and the one assertion that
> still fails (which is unrelated to billing).

**Discovered:** attempt 4 of the live cheap-tier lap (the attempt carrying
all three root-fixes: deterministic commit gate, corrected prompt
directive, bumped LangGraph recursion limit).

**Evidence (Observe First — raw, not inferred):**

- s0 (CLI) pod termination message:
  `{"exitCode":1,"reason":"claude exit 1: ","usage":{"inputTokens":0,
  "outputTokens":0,"estimatedCostCents":0,...},"terminalReason":"tool_failure"}`
  — zero tokens, the `claude` CLI never got a model response.

- s1 (LangGraph) pod termination message:
  `{"exitCode": 1, "reason": "agent-error: Error code: 400 -
  {'type': 'error', 'error': {'type': 'invalid_request_error',
  'message': 'Your credit balance is too low to access the Anthropic API.
  Please go to Plans & Billing to upgrade or purchase credits.'}, ...}"`

- `Project.Status.Conditions` (crd-state.txt) now carries:
  `{"type":"BillingHalt","reason":"CreditBalanceTooLow","status":"True",
  "message":"Provider billing 400: credit balance too low. New dispatch
  halted project-wide. Run \`tide resume\` after refilling credits."}`
  — the controller's own fail-closed billing gate fired correctly and
  halted the Project project-wide.

**This is an external, provider-account blocker, not a code defect.** It
cannot be fixed by any change in this repository. Per this repo's own
authentication-gate protocol, this is a gate, not a failure: the correct
next step is a human action (add credit to the Anthropic account backing
`~/.tide/anthropic.key`, or supply a different funded key), then re-run
this plan's Task 1 attempt-4 shape (all three fixes are already committed
and unit-tested; only a fresh live confirmation is needed).

**What this means for Task 1's required assertions:** the three root-cause
fixes (see SUMMARY.md) are committed and verified via Go/pytest unit tests,
and D-G2's WORKTREE/BRANCH mechanics (one branch per sibling) and D-G1's
`rung` wire contract are proven live across all four attempts (see
branches.txt / sibling-uids.txt / in-sibling-{0,1}.json / d-a4-live.txt).
The one assertion NOT yet proven live is "each sibling's branch carries at
least one real commit in a single coherent run" — attempt 4 was the first
attempt carrying every fix needed to produce that, and it never got a real
model response due to this blocker. A follow-up lap (once credit is
restored) should re-run attempt 4's exact shape and is expected to close
this cleanly given the unit-level proof already in place.
