# Phase 62: Oversight Command Surface + Full-Loop Observability Provenance - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-08-06
**Phase:** 62-Oversight Command Surface + Full-Loop Observability Provenance
**Areas discussed:** Rescope semantics, Cull semantics, Budget envelopes, Dashboard + proof

---

## Rescope semantics

| Option | Description | Selected |
|--------|-------------|----------|
| Supersede on approval | Old children held while re-plan parks; approval atomically culls old subtree + materializes new | ✓ |
| Cull immediately at rescope | Old subtree culled up front before re-plan runs | |
| Planner diffs and adopts | Re-run planner decides what survives (evidence-decided drift class) | |

**User's choice:** Supersede on approval (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Kill now | Same posture as cull — running pods spend on a declared-invalid premise | ✓ |
| Drain | Running pods finish current attempt; only new dispatch holds | |
| Flag with kill default | `--drain` opt-in | |

**User's choice:** Kill now (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Field on each child CRD | Optional goal-text field on Milestone/Phase/Plan specs, set by rescope | |
| Override map on Project spec | Per-node goal-override map on Project.Spec | |
| Artifact edit + revision marker | Goal text edited in the artifact; spec carries only a revision marker | ✓ (via free text) |

**User's choice:** Free-text override: "Ignore strict requirements due to words, think concepts. Does artifact make more sense here?" — resolved to: goal text lives in the ARTIFACT; spec carries a thin declarative rescope marker (trigger + radius). Rationale: avoids two-sources-of-truth (the dead-config class this phase removes with Autonomy); the gate already reviews artifacts; OVR-04's concept (declarative model) holds, its letter narrows to the marker.
**Notes:** This is the one fork where the operator overrode the recommended option — concept-over-letter reading of OVR-04.

| Option | Description | Selected |
|--------|-------------|----------|
| CLI carries the edit | `tide rescope <node> --goal-file` writes artifact via staging path + sets marker in one invocation | ✓ |
| Human edits git, verb triggers | Two-step: commit to run branch, then rescope verb | |
| Both from day one | `--goal-file` + `--no-edit` | |

**User's choice:** CLI carries the edit (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Project through Plan | All planner-parent levels rescopable; Tasks excluded | ✓ |
| Milestone + Phase only | Minimal surface matching envelope scope | |
| All five incl. Task | Task rescope = spec edit + fresh attempt | |

**User's choice:** Project through Plan (recommended)

---

## Cull semantics

| Option | Description | Selected |
|--------|-------------|----------|
| Irreversible terminal | Marker removal rejected (CEL) or ignored; recovery = rescope the parent | ✓ |
| Reversible before terminal-ization | Abort window while cascade reconciles | |
| Fully reversible (un-cull) | Marker removal resurrects subtree | |

**User's choice:** Irreversible terminal (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| All four child levels | Milestone/Phase/Plan/Task; Project stays `tide cancel` | ✓ |
| Milestone + Phase only | Coarse-grained strategic levels only | |
| All five incl. Project | Project-cull = supersede without delete | |

**User's choice:** All four child levels (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Yes — retroactive supersede | Marker + cascade on a Succeeded node; history stays visible; refund ~0 for node itself | ✓ |
| No — only non-terminal nodes | Reject Succeeded targets | |

**User's choice:** Yes — retroactive supersede (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| kind/name argument | `tide cull phase/23-foo`; one grammar for all three verbs; -n for namespace | ✓ |
| Project arg + level flags | `tide cull <project> --phase 23-foo` (approve style) | |
| Bare name with kind inference | Cross-kind lookup by name | |

**User's choice:** kind/name argument (recommended)

---

## Budget envelopes

| Option | Description | Selected |
|--------|-------------|----------|
| Reserve/settle, same store | Envelope checks ride the existing ReservationStore; settled+reserved must fit | ✓ |
| Settled-only | Compare recorded tallies only (reintroduces overshoot class) | |

**User's choice:** Reserve/settle, same store (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Decrease-then-increase | Two ordered patches; crash-safe (total only shrinks); envelopes stay node-local | ✓ |
| Centralize envelopes on Project spec | One atomic map patch; second home for per-node config | |
| Move via annotation intent | Controller-executed intent record (stored-decision class) | |

**User's choice:** Decrease-then-increase (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Sticky + explicit resume | budget set/move necessary but not sufficient; `tide resume` lifts the park (halt-class mirror) | ✓ |
| Auto-clear on headroom | Park lifts the moment headroom exists | |

**User's choice:** Sticky + explicit resume (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Ceilings, overcommit fine | Independent ceilings; full-chain check at dispatch; tightest binds first | ✓ |
| Reject overcommit | Cross-CR sum validation on set/move | |

**User's choice:** Ceilings, overcommit fine (recommended)

---

## Dashboard + proof

| Option | Description | Selected |
|--------|-------------|----------|
| Display + copy-command | Oversight state visible + copy-CLI-command affordances; GET-only invariant preserved | ✓ |
| Mutation endpoints now | Amend DASH-05, add POST/PATCH (unauthenticated write surface) | |
| Kubectl-proxy posture | Buttons use viewer's own K8s creds (architecture change) | |

**User's choice:** Display + copy-command (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Stub subagents, live kind | Control-plane machinery needs real pods/cluster, not real LLM output | ✓ |
| One billable leg for rescope | Real planner on the edited goal text | |
| Fully billable proof | All three verbs against real dispatches | |

**User's choice:** Stub subagents, live kind (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Tests + live Phoenix leg | Deterministic span tests + documented query recipe verified against live Phoenix once | ✓ |
| Span tests only | Trust Phoenix renders standard OpenInference | |
| Live Phoenix only | No regression guard | |

**User's choice:** Tests + live Phoenix leg (recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Yes — spans are the record | Oversight events emit spans populating human_intervention; nothing in etcd/run branch | ✓ |
| Spans + run-branch JSONL diary | Also adopt the reframe note's fallback (no consumer) | |
| No oversight spans | Only state changes observable (leaves OBS-06 clause unmet) | |

**User's choice:** Yes — spans are the record (recommended)

---

## Claude's Discretion

- Exact spec field names/shapes (cull marker, rescope marker, budget envelope); condition/reason vocabulary (tide metaphor where natural).
- Controller ownership of envelope enforcement + cascade marking; depgraph walk mechanics.
- Refund arithmetic edge cases; units/currency representation; `describe_budget` integration.
- CLI flag ergonomics beyond the locked grammar; cull cascade-scope echo (dry-run style).
- Span attribute naming within existing families; sibling-group provenance shape; promotion span placement.
- Fixture/cluster design for the stub proof run; whether Project rescope shares the marker mechanics or a Project-spec variant.

## Deferred Ideas

- Freeze/thaw verb + protectedPaths rails (stay seeded, not built).
- Dashboard mutation actions (need an auth story first).
- Run-branch JSONL decision diary (recorded-not-adopted; no consumer).
- Un-cull/resurrection machinery (rescope-the-parent covers it).
- Product loop external-signal ingestion (Future Requirements).
