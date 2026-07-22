# The Oversight Command Surface — Four Verbs, Declaratively

**Status:** Design adopted 2026-07-22 via `/gsd:explore`, seeded by [oversight-reframe-2026-07-22.md](oversight-reframe-2026-07-22.md). This note is the input to the v1.0.10 roadmap surgery (`/gsd:phase` + REQUIREMENTS rewrite — see `.planning/todos/pending/v1010-roadmap-surgery.md`). No code, CRD, or chart changes are authorized by this document; exact field names, CLI UX, and controller ownership are planning-time concerns.
**Thesis:** The Oversight loop is the human's command surface — where goals get set, budgets get allocated, and work gets culled. TIDE's job is to give those three functions first-class verbs at the boundaries that already exist, never to automate them.

---

## The surface

One coherent set of verbs over project creation, editing, and approval:

| Verb | Function | Status |
|---|---|---|
| `approve` | Approval at descent gates and exhaustion exits | Built (gates, parks, `tide approve`) — unchanged |
| `cull` | Kill a subtree, mark superseded, free its budget | New |
| `rescope` | Edit a goal mid-flight with a human-named blast radius | New |
| `budget` | Allocate/reallocate per-subtree spend envelopes | New |

**v1 is exactly these four.** Freeze/thaw (reversible dispatch hold) and protectedPaths (approval-park on high-risk path globs) were considered and deliberately seeded instead — see `.planning/seeds/freeze-thaw-verb.md` and `.planning/seeds/protected-paths-rails.md`.

## Command model: declarative, verbs are sugar

Culled markers, goal text, and budget envelopes are **spec fields on Project/child CRDs**. `tide` CLI verbs and dashboard actions are patch-sugar over the same fields; controllers reconcile. This follows the project's own precedent — autonomy is *derived* from gate + escalation config, never stored — and keeps resumability intact (everything re-derives from spec + status).

Rejected alternatives:
- **Imperative verbs + stored decision log** — stored-decision state is the dead-config-that-can-disagree class the `Autonomy` removal just rejected.
- **Hybrid (spec state + run-branch decision diary)** — declined for v1. The reframe note's minimal-record fallback stays recorded-not-adopted; a diary lands only with a real consumer (Phase 49 D-06).

## Cull — cascade, terminal, refunding

`tide cull <node>` sets a superseded marker on the target's spec. Semantics:

- **Cascade:** transitive dependents in the global execution DAG are eagerly marked Culled too — nothing lingers pending-blocked-forever with no visible cause.
- **In-flight work is killed now.** The verb exists for the run-2 moment: work proceeding on a bad premise, money burning.
- **Siblings and non-dependents flow on.** Same shape as the strict-profile failure contract — cull is a *new terminal reason*, not new DAG semantics. The sacred wave-boundary contract is reused, not amended.
- **Budget refunds:** the subtree's allocated-minus-spent returns to the parent envelope automatically.

## Rescope — the human names the radius

A goal edit is always scoped: `tide rescope <node>` pairs the goal-text edit with the subtree it invalidates.

1. Dispatch holds under the named node.
2. The human edits the goal artifact/spec text.
3. That level's planner re-runs against the new text.
4. Re-planned artifacts **park at the descent gate** — re-planning authors planning artifacts, and authoring goals is Oversight territory, so the output always crosses a human gate before it spends.
5. Everything outside the named radius never notices.

Rejected: controller diff-detects staleness and re-plans automatically (the machinery choosing the blast radius is the evidence-decided drift class wearing reconciler clothes); lazy adoption (wouldn't have bent Spring Tide's moment — wrong-premise plans would keep executing).

Composition is the payoff: **"cull 58, rescope milestone/7" is Spring Tide without the full stop.**

## Budget — sparse envelopes, subtree parks

- `spec.budget.allocatedUSD` (name illustrative) is **optional** per Milestone/Phase. Sparse by design — no full-partition accounting, no forced pricing of every subtree.
- Where set, dispatch checks subtree spend against the envelope. Breach parks **just that subtree** — a scoped `BudgetExhausted` mirroring the existing project-wide BillingHalt — and siblings keep flowing.
- The human answers a park with `tide budget set`, `tide budget move --from --to`, or `tide cull`.
- Unset children draw from the nearest ancestor's residual.
- Enforcement is not the evidence-decided drift class: a binding envelope is the human's own dial biting.

## Decisions closed alongside the arc

- **Phase 63: deferred entirely.** Not renamed-and-kept. Project-outcome verification and the external-signal Product loop both go to Future Requirements under their true names; "Product loop" stays reserved. If outcome verification returns, a machine-initiated new Milestone is a *rescope proposal* that parks unconditionally — never gate-config-dependent.
- **`LoopPolicy.EvaluatorRef`: remove now**, same verdict as `Autonomy` — zero resolvers, pure carried schema. Strip from LoopPolicy and the envelope (Go↔Python golden co-bump, the practiced pattern). If a MIG rung needs an evaluator selector, it lands with its resolver, shaped by actual need (D-06).
- **Phase 56 SC1** (from the reframe note, unchanged by this session): promotion parks at the approval gate with eval evidence as review context; MIG-04/05 language inherits.

## Deliberately open for planning time

Exact CRD field names and which spec each marker lives on; CLI verb UX; dashboard surface for the verbs; which controller owns envelope enforcement and cascade marking; how held-dispatch under rescope interacts with in-flight tasks (kill vs drain is decided for cull, not yet for rescope).
