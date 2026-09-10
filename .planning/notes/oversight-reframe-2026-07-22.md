# The Oversight Reframe — Phase 55 Rejection + v1.0.10 Concept Audit

**Status:** Adopted 2026-07-22 during the `/gsd-discuss-phase 55` session. Phase 55 as scoped is REJECTED; the Oversight arc (Phases 55 + 64) is to be rethought from scratch via `/gsd:explore`, seeded by this note. No roadmap/requirements surgery has been performed yet — this note records the decisions and the audit that must drive it.
**Source:** operator correction during phase-55 discussion, grounded in re-reading Arize's "What is a loop in AI engineering, anyway?" (arize.com/blog/what-is-a-loop-in-ai-engineering-anyway) — the canonical source text behind [five-loop-model.md](five-loop-model.md).
**Relationship to prior notes:** corrects the OVR requirement cluster's drift AWAY from five-loop-model.md; the five-loop note itself remains sound (its own tables assign the human roles this note restores). [sounding-dynamic-orchestration-design.md](sounding-dynamic-orchestration-design.md) is unaffected (orchestration shape, not loop closure).

---

## The reframe (operator's thesis, verbatim intent)

> **"The Oversight loop is me. It's where goals get set, budgets get allocated, and work gets culled. That belongs in project creation, editing, and milestone/phase approval."**

This is the article's own definition — the oversight loop is *"where goals get set, budgets get allocated, and work gets culled, and it's the one ring where a human should live."* Somewhere between the five-loop note (which preserves this: "Human-owned … **Not another autonomous optimizer**") and the v1.0.10 OVR requirements, Oversight drifted from *the human's command surface* into *a system that adjusts gates automatically from track record*. Phase 55 (classifier feature schema + labeled-record corpus) was scaffolding for that drift.

**The drift pattern, named:** "evidence-gated" quietly became "evidence-DECIDED." Evidence informing a human decision turned into machinery making the decision. This pattern appears in three places in v1.0.10 (see audit below).

## Decisions locked in the 55-discussion session

1. **Phase 55 is rejected as scoped.** OVR-05 (per-CRD classifier feature fields) and OVR-06 (training-ready labeled-record corpus) serve a classifier that nothing trains this milestone and a resolver whose premise (adaptive gate policy) is itself rejected. Building the corpus ahead of any consumer violates the project's own grow-per-consumer rule (Phase 49 D-06).
2. **Gates stay a human dial.** Evidence may *inform* the human (display at approval time is fine); it never *moves* the dial. "Manual vs evidence-driven" is a both — the human adjusts, evidence informs — but no ML classifier is being trained by Phase 64, and no heuristic auto-adjusts policy.
3. **`LoopPolicy.Autonomy` is REMOVED, not consumed.** Derivation:
   - A loop's iterations are always autonomous — definitionally. The loop closes on its evaluator's signal (the v1.0.9 reframe). A human pause mid-iteration makes the human the closing signal — that is a work queue, not a loop.
   - The human sits at the loop's *boundaries*, and TIDE already covers both with **consumed** config: the approval gate at descent (Gates, per level) and the exhaustion exit (`EscalationPolicy: requireApproval | escalate` — both routes reach the human, differing only in mechanism).
   - Therefore "autonomous vs supervised" is *derived* from gate + escalation config, never stored. A stored third field is the dead-config-that-can-disagree class (the v1.0.0 `spec.subagent.image` stub bug). The redundancy is textual: `AutonomySupervised`'s own doc comment ("pauses for human confirmation at its bounded exit/escalation point") *is* `EscalationPolicy: requireApproval`.
   - Grep-verified 2026-07-22: `Autonomy` has **zero consumers** outside `loop_types.go`/deepcopy. Pure speculative schema.
   - The article's "autonomy is a dial that exists separately on every one of the four loops" = the human, living in Oversight, sets the per-loop dials — and TIDE's dials are gate policy + escalation policy, which already exist.
4. **`LoopPolicy.EvaluatorRef` flagged for the same audit** — it is threaded into envelopes (from `VerificationSpec.Evaluator`) but per the code's own comment (`dispatch_helpers.go:554`) "never resolved to an image/model anywhere." Carried-but-never-resolved; decide in the rethink whether it earns a consumer or gets removed.
5. **What the Oversight rethink is actually about** — strengthening the human's three functions at the boundaries that already exist:
   - **Goal setting/revision:** project creation exists; a real mid-flight goal-edit/re-scope surface does not.
   - **Budget allocation:** a per-project cap exists; *allocation* (per-milestone/phase envelopes, reallocation verbs) does not.
   - **Culling:** essentially unbuilt — no first-class "kill this subtree / mark superseded / free its budget" verb; the five-loop note's `killSwitch` and `protectedPaths`/`highRiskChanges` were never built.
   - **Approval:** well-built (gates, parks, `tide approve`) — stays exactly the mechanism it is.

## Minimal-record fallback (recorded, not adopted)

If any future phase wants decision history, the 55-discussion converged on a shape before the phase was rejected outright: an ~11-key JSONL decision diary (identity + `verifiability` derived from gate-command presence + planner-authored `riskTier` + `confidenceBucket` from the verdict + decision/decidedBy/outcome), written to the run branch via the existing findings-push path, never etcd, no CRD changes. Operator-override records are the gold labels. This lands ONLY with a real consumer, per D-06.

---

## Audit — did other v1.0.10 concepts get misconstrued? (2026-07-22)

Lens: the article's per-loop human positions + the five-loop note's own table ("Human role" column) + the drift pattern above. Full phase-by-phase pass over Phases 56–65 (ROADMAP.md) and all 30 requirements.

### Misconstrued

| Where | Source says | v1.0.10 says | Verdict |
|---|---|---|---|
| **Phase 64 / OVR-01..04** (Oversight) | "The one ring where a human should live"; "Human decision; no autonomous terminal state"; human owns autonomy levels | Gate policy auto-resolves from risk + confidence + track record; autonomy adjusts itself (down-fast/up-slow) | **REJECTED** — the founding misconstrual. Phase 64's OVR content dissolves into the rethink. OBS-06 (bundled into Phase 64) is clean and needs a new home. |
| **Phase 55 / OVR-05..06** | (scaffolding for the above) | Classifier feature schema + ML training corpus, no consumer this milestone | **REJECTED** — see decisions above. |
| **Phase 56 / SYS-01** (System) | Five-loop table, human role: **"Approves promotion"**; note lists "promotion/merge authority" as HUMAN-owned; article: human is escalation point | "…compared against a trailing baseline, and **promoted or rejected** with a recorded … artifact trail"; SC1: "produces a pass/fail promotion decision" — evidence-gated **auto-promotion** | **PARTIAL — same drift class.** Evidence should *gate* promotion (necessary), the human *approves* it (sufficient). Fix is small: the promotion decision parks at the existing approval-gate machinery with the eval evidence as its review context; rollback/recording/budget machinery (SYS-03/04) is sound and unaffected. Phases 58/61 inherit whatever 56 decides (MIG-04/MIG-05 "promotes only on evidence" → "promotes only on evidence + human approval of the rung"). |
| **Phase 63 / PROD-01..03** (Product) | Article closing signal: "Issues, logs, **user feedback**, review outcomes" — real external signals; note: Product loop ⇔ SLICE/Signal, "closes on observable outcome"; ingest external signals → Signal records → Projects | An **LLM evaluator judges the artifact tree against the outcome prompt**; REPAIRABLE drives autonomous new-Milestone re-planning | **MISLABELED.** As scoped this is not the Product loop — it is *project-outcome verification* (the top of the existing verify tier, with re-plan instead of `maxIterations:0`). The real Product loop (external-signal ingestion) was explicitly deferred to Future Requirements ("Product-loop external-signal daemon"). The mechanism may still be wanted — but under its true name, and the operator decides whether authoring a NEW Milestone (goal-setting = Oversight territory) may ever proceed without an approval park. Mitigation as written: approve-at-descent is preserved and the default milestone gate is `approve`, so the human reviews the re-planned Milestone before it spends — but that protection is gate-config-dependent and should be made explicit if the mechanism survives. |

### Clean

| Where | Why it holds |
|---|---|
| **Phase 57 / FAN-01..02** (fan-out primitive + rails) | Pure dispatch mechanics below the loop layer; correctly NOT framed as a loop; rails-land-with-first-shape honors the run-2b lesson; REQUIREMENTS already hedges the Sounding doc as "fan-out/cost framing only — not pre-approved scope". |
| **Phase 59 / FAN-03** (judge panel) | Strengthens the evaluator signal at verify seams; verdict rides the existing schema into the existing human-boundary machinery. Displaces nothing human. |
| **Phase 60 / FAN-04** (generate-and-filter) | The judge does candidate *selection*, not approval — the winner still passes the normal descent gate. One explicitness fix if desired: state that the winner is gate-reviewed like any authored artifact. |
| **Phase 62 / FAN-05** (tournament) | Explicit cost-gated opt-in, off by default, budget reserved up front — this is the human setting the dial. Model posture. |
| **Phase 58 / 61 (MIG rungs)** | Engineering migration behind the unchanged seam; evidence-first sequencing (eval dimensions before judgment) is right. Only the inherited promotion-authority clause needs the Phase-56 fix. |
| **Phase 65 / MIG-06 + PROV** | MIG-06 is the correct posture stated exactly: "a recorded **decision doc** driven by the accumulated rung evidence" — evidence informs, human decides. PROV is engineering. |
| **OBS-06** | Observability provenance — clean; needs re-homing out of Phase 64. |

### Cross-cutting audit conclusions

1. **Three of five loops had their human role compiled out** (Oversight: gate adaptation; System: promotion approval; Product: closing signal + goal-setting authority). The FAN/MIG/PROV engineering held clean — the drift is specifically at the loop-closure/authority layer, exactly where the article warns "the checkpoint humans kept for themselves is now the constraint" cuts both ways: the answer to checkpoint burden is better-levered checkpoints, not their removal.
2. **Roadmap surgery required (via `/gsd:phase` + requirements edit, after the `/gsd:explore` rethink):**
   - Remove Phase 55; rewrite/retire OVR-01..06.
   - Amend Phase 56 SC1 (promotion parks at approval gate; evidence is context) — MIG-04/05 language inherits.
   - Rename/reframe Phase 63 as project-outcome verification (or defer); reserve "Product loop" for the external-signal arc; make the new-Milestone approval park explicit if kept.
   - Re-home OBS-06; replace Phase 64 with the Oversight command-surface arc (goal edit, budget allocation, cull/killSwitch, protectedPaths) as `/gsd:explore` shapes it.
   - Remove `LoopPolicy.Autonomy` (schema change, zero consumers); resolve `EvaluatorRef`'s carried-but-never-resolved status.
3. **STATE.md's "v1.0.10 binding constraints" contain now-stale lines** (classifier-schema-lands-early; `LoopPolicy.Autonomy` finally consumed in Phase 64) — supersede them with this note when state is next updated.

## Next steps

1. Fresh session: `/gsd:explore` seeded with this note — design the Oversight command-surface arc and the Phase 56/63 amendments.
2. Then `/gsd:phase` surgery + REQUIREMENTS.md rewrite of the OVR cluster (+ SYS-01 SC wording, PROD renaming), traceability re-check.
3. Do NOT plan Phase 55 as-is; STATE.md session record (2026-07-22) reflects this.
