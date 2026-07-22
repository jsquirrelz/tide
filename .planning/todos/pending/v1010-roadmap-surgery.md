---
status: pending
created: 2026-07-22
area: planning
source: /gsd:explore Oversight command-surface session (notes/oversight-command-surface-design.md)
relates_to: OVR-01..06, SYS-01, PROD-01..03, OBS-06, MIG-04, MIG-05
---

# v1.0.10 roadmap + requirements surgery (post-Oversight-rethink)

Execute via `/gsd:phase` + REQUIREMENTS.md edit, then traceability re-check. Inputs:
[oversight-reframe-2026-07-22.md](../../notes/oversight-reframe-2026-07-22.md) (audit) and
[oversight-command-surface-design.md](../../notes/oversight-command-surface-design.md) (adopted design).

## ROADMAP.md

- [ ] Remove Phase 55 (classifier feature schema + labeled corpus) — rejected.
- [ ] Replace Phase 64's OVR content with the Oversight command-surface arc: cull (cascade,
      refunding), rescope (human-named radius, parks at descent gate), budget (sparse envelopes,
      subtree `BudgetExhausted` parks). Four verbs total — approve stays as-is.
- [ ] Defer Phase 63 entirely — project-outcome verification AND external-signal Product loop
      both to Future Requirements under their true names.
- [ ] Amend Phase 56 SC1: promotion parks at the approval gate, eval evidence is review
      context (evidence necessary, human approval sufficient). MIG-04/05 "promotes only on
      evidence" language inherits the same fix (Phases 58/61).
- [ ] Re-home OBS-06 (observability provenance) out of Phase 64.

## REQUIREMENTS.md

- [ ] Rewrite/retire OVR-01..06 → new OVR cluster for the four-verb surface.
- [ ] Reword SYS-01 SC ("promoted or rejected" → parks for approval with evidence as context).
- [ ] Move PROD-01..03 to Future Requirements; reserve "Product loop" naming.
- [ ] Traceability re-check after edits.

## Schema (route through a phase, not direct edits)

- [ ] Remove `LoopPolicy.Autonomy` — zero consumers (grep-verified 2026-07-22).
- [ ] Remove `LoopPolicy.EvaluatorRef` — carried-but-never-resolved; envelope Go↔Python
      golden co-bump.

## STATE.md

- [ ] Supersede stale "v1.0.10 binding constraints" lines (classifier-schema-lands-early;
      Autonomy-consumed-in-Phase-64) with the two notes above.
