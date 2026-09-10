---
status: completed
created: 2026-07-22
completed: 2026-07-22
area: planning
source: /gsd:explore Oversight command-surface session (notes/oversight-command-surface-design.md)
relates_to: OVR-01..06, SYS-01, PROD-01..03, OBS-06, MIG-04, MIG-05
---

# v1.0.10 roadmap + requirements surgery (post-Oversight-rethink)

Executed 2026-07-22 via `/gsd:phase`. Inputs:
[oversight-reframe-2026-07-22.md](../../notes/oversight-reframe-2026-07-22.md) (audit) and
[oversight-command-surface-design.md](../../notes/oversight-command-surface-design.md) (adopted design).

Note: the `gsd-sdk query phase.remove` renumbering has a cascade bug (iterates high→low, so
every phase ≥ the removed number collapses to the same number). The surgery was applied by
hand-rewriting ROADMAP.md after a git restore. Final layout: 10 phases, 54–63.

## ROADMAP.md

- [x] Remove Phase 55 (classifier feature schema + labeled corpus) — rejected.
- [x] Replace old Phase 64 (now Phase 62) with the Oversight command-surface arc: cull (cascade,
      refunding), rescope (human-named radius, parks at descent gate), budget (sparse envelopes,
      subtree `BudgetExhausted` parks). Four verbs total — approve stays as-is.
- [x] Defer old Phase 63 (Product Loop) entirely — project-outcome verification AND external-signal
      Product loop both to Future Requirements under their true names.
- [x] Amend Phase 56→55 (System Loop) SC1: promotion parks at the approval gate, eval evidence is
      review context (evidence necessary, human approval sufficient). MIG-04/05 language inherited
      the same fix (now Phases 57/60).
- [x] Re-home OBS-06 (observability provenance) — bundled into the new Phase 62 with reduced scope
      (System promotions + fan-out sibling groups + Oversight command decisions).

## REQUIREMENTS.md

- [x] Rewrite/retire OVR-01..06 → new OVR-01..05 cluster for the four-verb surface.
- [x] Reword SYS-01 SC ("promoted or rejected" → parks for approval with evidence as context).
- [x] Move PROD-01..03 to Future Requirements; reserve "Product loop" naming.
- [x] Traceability re-check after edits — 26/26 mapped, 0 orphans.

## Schema (routed through a phase, not direct edits)

- [x] `LoopPolicy.Autonomy` removal — SCHEDULED as Phase 62 / OVR-04 (zero consumers,
      grep-verified 2026-07-22).
- [x] `LoopPolicy.EvaluatorRef` removal — SCHEDULED as Phase 62 / OVR-04 (carried-but-never-resolved;
      envelope Go↔Python golden co-bump).

## STATE.md

- [x] Superseded stale "v1.0.10 binding constraints" lines (classifier-schema-lands-early;
      Autonomy-consumed-in-Phase-64; Product-sequenced-last) with pointers to the two notes;
      renumbered live references; recorded the surgery in Roadmap Evolution.
