# Phase 55 Deferred Items

## D-1: `tide-langgraph-verifier`'s EnvelopeOut never carries real token/cost Usage

**Discovered:** Plan 55-08, Task 2 (live billable SC1 proof), 2026-07-22.

**Scope boundary rationale:** out of scope for this plan/phase — pre-existing,
cross-cutting (affects the Task loop's own verify-completion cost rollup, not
just the System loop), and its correct fix is new infrastructure (LangChain
usage-metadata extraction + an Anthropic pricing table for the langgraph
runtime), not a contained bug fix. Not auto-fixed per the scope-boundary rule.

**Finding:** `cmd/tide-langgraph-verifier/verifier/envelope.py`'s
`write_envelope_out` has never accepted or written a `usage` field (confirmed:
zero references to `usage`/`EstimatedCostCents`/`cost_cents` anywhere in the
Python package). `pkg/dispatch.EnvelopeOut.Usage` therefore ALWAYS
zero-values for every langgraph-verifier dispatch — Task-loop verify
(`internal/controller/level_verify.go:settleLevelVerifierSpend` →
`budget.RollUpUsage(ctx, c, project, out.Usage)`) and System-loop evaluation
(`internal/systemloop/experiment_completion.go:189`,
`exp.Status.CostCents = out.Usage.EstimatedCostCents`) both read the same
always-zero field. This predates Phase 55 (Phase 48/50/51 shipped the image
without ever wiring token/cost extraction from LangChain's response object)
— it is not something any of plans 55-01..55-07 introduced.

**Live-proof consequence:** Task 2's `promotion-experiment` genuinely
dispatched a real, billable `claude-opus-4-8` call (confirmed via the
credproxy sidecar + the real Anthropic key) and produced a real APPROVED
verdict with 5 real findings, but `SystemExperiment.Status.CostCents`
recorded `0` post-settlement — not because nothing was spent, but because
the field the controller reads was never populated by the image. Captured
honestly in `55-LIVE-evidence/sys01-costcents-gap.txt` rather than
fabricated as nonzero.

**Operational impact:** `SumSettledEvalSpend` (the SYS-04 eval-pool spend
tally) will sum to `0` regardless of how many real System-loop experiments
dispatch — the pool's real-dollar exhaustion guarantee is currently inert;
only the flat per-dispatch `ReserveEstimateCents` in-flight reservation (plus
the namespace-wide concurrency-1 cap) bounds spend today. This is a real gap
worth closing, but it is a genuine feature addition (token-usage extraction +
a pricing table), not a same-session contained fix.

**Recommended follow-up:** A small dedicated plan/quick-task: (1) extract
`usage_metadata` from the LangChain response object in
`cmd/tide-langgraph-verifier/verifier/agent.py`/`__main__.py`, (2) build a
minimal per-model cents-per-token pricing table for the langgraph runtime
(mirroring whatever `cmd/claude-subagent`'s CLI-cost-parsing precedent
establishes, or a fresh table if the CLI path's "exact-ID pricing" doesn't
generalize), (3) populate `write_envelope_out(usage=...)`, (4) a shared
Go↔Python golden-fixture test proving `Usage` round-trips, (5) confirm
`settleLevelVerifierSpend`'s existing `budget.RollUpUsage` call starts
receiving real data (Task-loop regression benefit, not just System-loop).
