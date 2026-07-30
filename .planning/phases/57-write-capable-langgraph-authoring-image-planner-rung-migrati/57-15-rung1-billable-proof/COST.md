# Plan 57-15 — cost record (lap 5, the clearing lap — 2026-07-30)

**Tracked spend (`Project.Status.Budget.costSpentCents`): 29 cents** for the full
lap-5 run: both production-tier siblings (`claude-sonnet-4-6`), the quorum reduce
(deterministic, no Job), the winner-carry reporter (no LLM), the two materialized
child Tasks (stub image, $0), and two floor-evaluator dispatches (haiku; the first
BLOCKED on the pre-fix evidence gap, the second APPROVED post-fix).

Source: the settled reservation record on the live Project CR (captured in
`crd-state-and-budget.txt`), not an estimate. This is a FLOOR: the LangGraph
verifier image (s1 + both evaluator runs) never populates `EnvelopeOut.Usage`
(tracked gap, deferred-items.md D-1), so its real token spend is not reflected.

Prior non-clearing laps on this fixture: lap 1-3 $0.27+$0.23 (recorded in laps'
sections), lap 4 38¢ (winner-carrier defect, evidence `lap4-*`). Well under
`absoluteCapCents: 500` and `evalCapCents: 200` at every point.
