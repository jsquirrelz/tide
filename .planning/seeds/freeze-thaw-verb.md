---
title: Freeze/thaw — reversible dispatch hold on a subtree or project
trigger_condition: The first live moment the operator wants to stop spend NOW without superseding work (the run-2 "stop the bleeding while I think" move), OR when planning Oversight arc v2
planted_date: 2026-07-22
---

# Freeze/thaw — reversible dispatch hold

`tide freeze [node]` / `tide thaw [node]` — a human-initiated, fully reversible dispatch
hold on a subtree or the whole project. Kills nothing, supersedes nothing, refunds nothing;
just stops new dispatch under the node while the human decides between cull, rescope, or
carry on.

Considered for the v1.0.10 Oversight command-surface arc
([oversight-command-surface-design.md](../notes/oversight-command-surface-design.md)) and
deliberately deferred — v1 is exactly cull/rescope/budget/approve. Cheap when it lands:
it is a human-initiated park in the machinery that already parks for billing, failure, and
verify (BillingHalt / FailureHalt / VerifyHalted / BudgetExhausted); rescope's
hold-dispatch-under-node step is the same primitive with a planner attached.

Distinction that earns it existence: cull is *terminal*; the run-2 moment's actual first
move was reversible. Until this lands, the workaround is scaling out the manager or leaning
on the project-wide cap.
