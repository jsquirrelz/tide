# Phase 59: Generate-and-Filter at Planner Seams - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-08-01
**Phase:** 59-Generate-and-Filter at Planner Seams
**Areas discussed:** Seam scope + trigger surface, Judge shape on verdict schema, Runner-up salvage, Diversity/N/default posture, Verify-loop interaction, Emission schema placement, Round cost accounting, Production hosting mechanics

---

## Seam scope + trigger surface

| Option | Description | Selected |
|--------|-------------|----------|
| All four levels (Recommended) | Config surface for plan/phase/milestone/project; machinery already level-generic; live proof at one seam | ✓ |
| Plan seam only | Tightest scope; other levels later | |
| Plan + phase seams | The two high-frequency seams now | |

**User's choice:** All four levels.

| Option | Description | Selected |
|--------|-------------|----------|
| Config-only (Recommended) | Operator declares per level via precedence chain | |
| Config + planner-emitted | Phase 56 D-01 extended — parent planner can request candidate fan-out, rails-bounded | ✓ |
| Project-spec only | No chart-wide default at all | |

**User's choice:** Config + planner-emitted.

| Option | Description | Selected |
|--------|-------------|----------|
| Park/hold, never degrade (Recommended) | Existing D-10 postures unchanged; never silently fall back to a single planner | ✓ |
| Degrade loudly to N=1 | Dispatch ordinary planner + visible condition | |
| Degrade to largest affordable N≥2 | Fit-what-fits, order-dependent | |

**User's choice:** Park/hold, never degrade.

| Option | Description | Selected |
|--------|-------------|----------|
| Config gates, planner requests (Recommended) | Per-level enablement gate; planner-emitted fires only where open | ✓ |
| Independent sources, rails bound both | Phase 56 D-01 verbatim; model-initiated spend without opt-in | |
| Planner-emitted needs explicit allow-flag | Distinct allowPlannerRequested toggle | |

**User's choice:** Config gates, planner requests.

---

## Judge shape on verdict schema

| Option | Description | Selected |
|--------|-------------|----------|
| Filter, then pick (Recommended) | N independent per-candidate GateDecisions (blind), deterministic pick among floor-clearers | ✓ |
| Filter, then comparative pick | Same filter; one comparative judge picks among survivors (N+1 dispatches) | |
| One comparative judge | Single dispatch emits per-candidate verdicts + winner | |

**User's choice:** Filter, then pick.

| Option | Description | Selected |
|--------|-------------|----------|
| Severity-weighted findings (Recommended) | Lowest weighted finding score wins; ties → lowest index | ✓ |
| APPROVED-first, then findings | Two-tier: clean beats fixable explicitly | |
| First floor-clearer by index | Sibling order decides among clears | |

**User's choice:** Severity-weighted findings.

| Option | Description | Selected |
|--------|-------------|----------|
| Route through the level's loop (Recommended) | Zero-clear = failed verification iteration; ResolveLoopPolicy decides re-lap vs onExhaustion | ✓ |
| Immediate VerifyHalt park | No re-generation lap ever | |
| Group-fail like below-minSuccess | D-08 group failure semantics | |

**User's choice:** Route through the level's loop.

| Option | Description | Selected |
|--------|-------------|----------|
| Single verifier per candidate (Recommended) | K=1 this phase; panel composition deferred | ✓ |
| Panel-per-candidate now, default K=1 | Wire Phase 58 composition now | |
| Reuse the level's existing verify config | Whatever verify tier resolves applies unchanged | |

**User's choice:** Single verifier per candidate.

---

## Runner-up salvage

| Option | Description | Selected |
|--------|-------------|----------|
| Full staged artifact (Recommended) | Structured per-candidate record staged on run branch | |
| Pointer record (refs + verdict) | Content stays where it landed | |
| Reduce-record only | Bounded status summary + traces | |
| Other (chosen) | User reframe: defer to project-wide memory/RAG | ✓ |

**User's choice:** Freeform — "I'm wondering if this makes more sense to defer as part of project-wide memory accessible RAG."
**Notes:** Reconciled and confirmed verbatim: "Yes — minimal durable salvage record now, RAG-ready format, defer retrieval." The phase ships the durable raw record (SC2 satisfied, RAG-ingestable format); retrieval/memory is a deferred future capability.

| Option | Description | Selected |
|--------|-------------|----------|
| All N candidates (Recommended) | Winner included; complete comparable corpus | ✓ |
| Non-winners only | Winner's work already materialized | |
| Runner-up only (#2) | SC2's literal minimum | |

**User's choice:** All N candidates.

| Option | Description | Selected |
|--------|-------------|----------|
| Self-contained record, prune branches (Recommended) | Stage artifact content into record, delete non-winner branches via tide-push | ✓ |
| Keep branches, record points at them | No deletion machinery | |
| Leave as-is, defer cleanup policy | Status quo | |

**User's choice:** Self-contained record, prune branches.

| Option | Description | Selected |
|--------|-------------|----------|
| Existing artifacts API only (Recommended) | .tide/ staging convention + gitfetch artifacts API; zero new UI | ✓ |
| Artifacts API + reduce-node link | Dashboard click-through | |
| CLI verb too | tide inspect-style read verb | |

**User's choice:** Existing artifacts API only.

---

## Diversity, N + default posture

| Option | Description | Selected |
|--------|-------------|----------|
| Clones OK, diversity optional (Recommended) | N samples of one strong config; SiblingOverrides for optional diversity | ✓ |
| Enforce distinct seats | Carry Phase 58's not-K-clones rule over | |
| Built-in prompt-lens diversity | Auto-inject distinct generation angles | |

**User's choice:** Clones OK, diversity optional.

| Option | Description | Selected |
|--------|-------------|----------|
| N=3 (Recommended) | Phase 56 proof's proven shape | ✓ |
| N=2 | Cheapest meaningful fan-out | |
| No default — N required | Fail-closed explicit declaration | |

**User's choice:** N=3.

| Option | Description | Selected |
|--------|-------------|----------|
| Opt-in everywhere (Recommended) | OFF by default at all levels incl. fresh installs | ✓ |
| Sticky install-ON at plan seam only | CFG-02 machinery reuse | |
| Milestone+project seams ON | Mirror verify tier's bounded scope | |

**User's choice:** Opt-in everywhere.

| Option | Description | Selected |
|--------|-------------|----------|
| Both legs live (Recommended) | One billable lap per trigger leg at the plan seam | ✓ |
| Config-declared live, emission stubbed | Halve proof spend | |
| One combined lap | Both legs in a single run | |

**User's choice:** Both legs live.

---

## Verify-loop interaction

| Option | Description | Selected |
|--------|-------------|----------|
| Substitute (Recommended) | Winner's filter verdict IS the verification iteration; no second identical dispatch | ✓ |
| Normal verify still runs | Independent check per its own posture | |
| Substitute only if configs match | Config-comparison rule | |

**User's choice:** Substitute.

---

## Emission schema placement

| Option | Description | Selected |
|--------|-------------|----------|
| Field in the child's spec (Recommended) | Small additive request block on Plan/Phase/Milestone specs, emitted inside ChildCRDSpec.Spec JSON | ✓ |
| Envelope-level request | New wire field on ChildCRDSpec | |
| Grow TidepoolSpec onto level specs | Full block planner-authorable | |

**User's choice:** Field in the child's spec.

---

## Round cost accounting

| Option | Description | Selected |
|--------|-------------|----------|
| One atomic round reservation (Recommended) | N×planner + N×verifier up-front; settle per dispatch; refund residual | ✓ |
| Two-stage reservation | Verifiers reserved after generation | |
| Reserve planners; verifiers ride verify-tier budget | Split accounting | |

**User's choice:** One atomic round reservation.

---

## Production hosting mechanics

| Option | Description | Selected |
|--------|-------------|----------|
| OwnerRef cascade, visible (Recommended) | Same lifecycle as every CR; tidepool hull/badge rendering; no new GC | ✓ |
| GC after round completes | Delete round CRs once record stages | |
| Visible but system-labeled/collapsed | Collapsed-group UI | |

**User's choice:** OwnerRef cascade, visible.

---

## Claude's Discretion

- Config block + child-spec request field names/shape; whether filter-then-pick is a new ReduceSpec.Strategy value.
- Salvage record schema, `.tide/` path naming, size/redaction discipline.
- Filter-verifier evidence surface (57-22 read-the-real-product precedent).
- Hosting-structure synthesis mechanics, condition/reason vocabulary, event strings.
- Fixture design, cluster naming, cheap-tier model for proof laps.
- Planner-template emission directive wording (ratchets/goldens co-bump).
- ci.yaml-only gates wired into verification.

## Deferred Ideas

- Project-wide memory / RAG over the salvage corpus (user-raised) — own phase/milestone; record format stays ingestion-friendly.
- Panel-per-candidate filter composition — future opt-in; schema must not preclude.
- Active GC/TTL for round CRs — revisit with OVR-01 cull machinery if pressure appears.
- Collapsible tidepool super-node (carried again from Phase 56).
- General branch-hygiene/TTL policy for ordinary task branches.
