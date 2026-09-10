# Plan 57.1-04 — phase-rung billable proof — RESULT

## Task 1 — floor CLEARED (`APPROVED`, 0 findings)

Real N=2 billable shadow-pair on the production tier (`claude-sonnet-4-6`, both sibling
images `:test` rebuilt from current HEAD and confirmed byte-identical to 57.1-03's own
last build — zero code drift since the mechanics lap). Both siblings dispatched as
planners at `Level=phase, Rung=phase`:

- **s0 (CLI reference, quorum winner):** committed `PLAN.md` + 3 real `Plan` children to
  its own `tide/wt-7bb52222-e840-46bf-a5ac-65100c5f0b8f` branch (commit `1c8f0cc`, 59
  insertions). `estimatedCostCents=19`.
- **s1 (LangGraph candidate):** emitted 3 real `Plan` children via its envelope (its own
  branch legitimately empty — the established envelope-channel finding since Phase 57).

Reduce converged `Succeeded` (`TidepoolQuorumApproved`); winner-carry materialized all 3
children owned `Controller=true` by the target Phase (`shadow-pair-plan-rung-phase`). D-02
baseline resolved deterministically and confirmed live (`baseline-ref-applied.txt`: 4
lines, all assertions hold — never the placeholder, never a `tide/run-` ref).

**Floor verdict: `APPROVED`, 0 findings.** Summary (`floor-verdict.json`): "LangGraph
sibling clears the fixed floor: 3 children (Plan kind, non-empty names), valid dependency
graph (no cycles, all references exist), matches reference scope (add farewell function,
wire into main, add test), no catastrophic regressions." Full reasoning cross-referenced
against all four floor criteria in `judge-rationale.txt`.

Cost: **$2.06 tracked** (`COST.md`), well under the $5 cap. No `PromotionRecord`.
Experiment parked at `AwaitingApproval`. Full detail: `run.log`, `crd-state-and-budget.txt`.

**Same-value confirmation, disclosed up front (before the operator decision below):** this
promotion's target is `PromotionTarget{Level: plan, Field: image}` because
`levelOverrideKey("phase") == "plan"` — the phase rung is planned by the SAME
`Levels.plan` config slot the plan rung already promoted to the LangGraph ref in Phase 57.
Approving here is expected to be an IDEMPOTENT same-value confirmation (`new_value ==
previous_value`, both the LangGraph ref), not a fresh CLI→LangGraph transition. The
config-slot mechanics are still exercised and machine-checked (Task 3), but the real new
deliverable of this plan is the FLOOR VERDICT above — does the phase-level LangGraph
artifact clear the absolute floor, and does the human approve the rung at the SYS-01 park.

## Task 2 — OPERATOR DECISION (2026-07-31): "Approved"

The operator approved via the plan's SYS-01 checkpoint prompt (resume-signal: "approved"),
after the evidence bundle above was presented in full — the `APPROVED` floor verdict and
judge rationale addressing all four floor criteria (schema validity: 3 real `Plan`-kind
children with non-empty names; decomposition faithfulness: the candidate's 3 children match
the fixture prompt's 3 named deliverables, same scope as the CLI reference; dependency
coherence: valid `dependsOn` graph, no cycles, all references resolve; no catastrophic
regression: non-empty emission, no duplicate/mega-child), the CLI reference's own committed
decomposition as the regression baseline, the non-vacuous D-02 baseline assertion
(`tide/wt-7bb52222-...`, carrying a real commit), the `AwaitingApproval`/no-`PromotionRecord`
gate state, and the $2.06 cost. The same-value (shared `Levels.plan` slot) disclosure above
was presented to the operator BEFORE the decision was made — this approval is understood and
recorded as a **confirmation** of the already-LangGraph shared slot, not a fresh flip.

No rejection recorded. Per D-05, there is no escape-hatch outcome available on this path
regardless — approval was reached on the evidence's own merits. Task 3 (promotion
application + live-flip proof + exact-value rollback) proceeds.

---

## Task 3 — PROMOTION APPLIED, PROVEN LIVE, ROLLBACK PROVEN, RE-PROMOTED (2026-07-31)

**`check_promotion.py: PASS (approval path)`** — the machine checker, not prose, asserts
all of the following (criteria a–h):

- **Flip:** `tide approve --system` (`./bin/tide approve shadow-pair-plan-rung-project -n
  tide-shadow-pair-plan-rung --system shadow-pair-plan-rung-experiment`) — controller
  applied `status.promotion` (`level=plan, field=image, mechanism=levelsPatch`): live
  `spec.subagent.levels.plan.image` = `ghcr.io/jsquirrelz/tide-langgraph-verifier:test`,
  byte-equal to `promotion-values.json.new_value` AND `candidate-target-image.txt` (two
  independent sources). `previousValue` recorded as the explicit string
  `ghcr.io/jsquirrelz/tide-claude-subagent:test` (not nil). Captures:
  `promotion-record.txt`, `levels-after-promotion.txt`, `image-after-promotion.txt`.

- **Same-value vs. genuine transition — which case held (disclosed per the plan's own
  instruction):** `image-before-promotion.txt` reads
  `ghcr.io/jsquirrelz/tide-claude-subagent:test` — NOT the LangGraph ref. On THIS
  evidence run (a fresh, ephemeral kind cluster created for this plan's own proof,
  never previously carrying Phase 57's real plan-rung promotion), this is a **genuine
  transition** (CLI → LangGraph), not a same-value confirmation: `image-before-promotion.txt
  != promotion-values.json.new_value`. This is the case the plan's own text anticipates
  ("If it is NOT [already the LangGraph ref] ... the flip is a genuine transition and the
  same-value criterion does not apply — record which case held"). The conceptual
  same-value framing in this plan's `<objective>` describes a PERSISTENT production
  cluster where Phase 57's plan-rung billable proof (57-15) already flipped this exact
  same shared `Levels.plan` slot before the phase rung's own promotion runs against it;
  every rung's kind-cluster proof (57-14, 57-15, 57.1-03, this plan) independently spins
  up and tears down its OWN fresh cluster per the constrained-VM recipe, so no single
  proof cluster ever carries a prior rung's promotion forward. The mechanics this plan's
  Task 3 exercises (a real `tide approve --system`, a real config-slot flip, a real
  post-promotion dispatch, a real exact-value rollback) are IDENTICAL regardless of
  which case holds — only the specific `previousValue` differs (the CLI image here,
  the LangGraph ref in the hypothetical already-promoted-slot case). The real new
  deliverable of this plan, per its own `<objective>`, is the FLOOR VERDICT (Task 1) —
  which is unaffected by this distinction either way.

- **Post-promotion dispatch (the shipped-path proof):** a real plan-level planner Job
  (`post-promo-plan-2`, `tide-plan-22abcd05-f019-4559-92af-8982897df872-1`) dispatched
  through the promoted config on the LangGraph image and **Succeeded** (`exitCode 0`),
  emitting 1 real schema-constrained `Task` child with all 4 required fields non-empty
  (`post-promotion-dispatch.log`, `post-promotion-children/`). Its first attempt
  (against a bare Plan with no real prompt content, since this fixture's `project.yaml`
  carries no `spec.outcomePrompt` by design) failed with a real Anthropic 400
  (`user messages must have non-empty content`) — a legitimate real-content
  prerequisite gap, not a defect in the promoted path; fixed by patching
  `project.spec.outcomePrompt` with a small real prompt before the successful second
  attempt (`post-promo-plan-2`), a setup step, not a workaround of the promotion or
  dispatch mechanism itself, both of which are real and unmodified. Full detail
  including a discovered-but-out-of-scope reporter-materialization gap (logged to
  `deferred-items.md`, does not affect this plan's own acceptance criteria — matches
  57-15's own identical precedent shape) is in `post-promotion-dispatch.log`.

- **Rollback:** `tideproject.k8s/rollback-system=true` → live image restored to the
  EXACT recorded `previousValue` (`image-after-rollback.txt` byte-equal;
  `rollback.txt` raw yaml carries no promoted ref on any image line; experiment
  `RolledBack`/`RolledBackByUser`).

- **Re-promote:** a fresh `SystemExperiment` through the SAME shipped path (deleted the
  terminal `RolledBack` object, re-applied `system-experiment.yaml` with the same
  D-02-resolved baseline ref) — the floor evaluator independently returned **`APPROVED`
  a second time** (reproducing Task 1's verdict), then `tide approve --system` applied
  the operator's standing approval again: final state `levels-final.txt` shows the
  promoted LangGraph ref live.

- **Cost:** $2.06 total tracked (unchanged from Task 1 — the LangGraph verifier image's
  known D-1 gap means neither the second evaluator dispatch nor the post-promotion
  dispatches added any tracked spend; `COST.md`).

- **Blast radius (for 57.1's remaining rungs):** `levelOverrideKey` maps BOTH
  phase-level AND plan-level dispatch to `Levels.Plan` — this flip switches BOTH.
  **Phase 57.1 plans 05-08 own the milestone and project rungs**, each with their own
  evidence and approval; this plan promoted the PHASE rung's shared config slot only.

- **Teardown:** recorded below (cluster deleted at close, after this evidence was
  captured off the live objects).

## Task 2 — OPERATOR DECISION (2026-07-31): "Approved" (confirmed, Task 3 proceeded)

See above — recorded before Task 3 ran. No rejection.

## Cluster teardown (2026-07-31)

`kind delete cluster --name tide-test` executed at plan close after `levels-final.txt`
was captured (first attempt hit a transient docker-daemon "did not receive an exit
event" error; retried and succeeded cleanly). `kind get clusters` returns "No kind
clusters found." The promoted end-state, the rollback proof, and every capture above
were taken off the LIVE objects before deletion.

## Phase 57.1 handoff

This plan promoted the PHASE rung's shared `Levels.plan` config slot (same slot
`levelOverrideKey("phase")=="plan"` routes both phase- and plan-level dispatch through)
with a real billable floor verdict (`APPROVED`, 0 findings), an explicit operator
approval, a live post-promotion dispatch on the promoted image, and a proven exact-value
rollback. **Plans 05-08 carry the milestone and project rungs** — their own billable
proofs, floor verdicts, and operator approvals remain outstanding. No milestone- or
project-rung fixture value was applied in this plan.
