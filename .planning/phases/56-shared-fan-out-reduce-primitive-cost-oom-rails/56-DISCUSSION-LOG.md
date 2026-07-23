# Phase 56: Shared Fan-Out + Reduce Primitive + Cost/OOM Rails - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-07-23
**Phase:** 56-Shared Fan-Out + Reduce Primitive + Cost/OOM Rails
**Areas discussed:** Shape declaration surface, Reduce step model, Sibling failure semantics, Rails config + breach behavior, Vocabulary & naming, Dashboard rendering, Billable proof seam

---

## Pre-discussion: matched todos

| Option | Description | Selected |
|--------|-------------|----------|
| Keep both deferred (Recommended) | CACHE-F1 direct-SDK caching + GPG signed-commits stay in Future Requirements | ✓ |
| Fold CACHE-F1 caching | score 0.6, generic-keyword match | |
| Fold signed-commits | score 0.2, weak match | |

**User's choice:** Keep both deferred

---

## Shape declaration surface

### Q1 — Where is a fan-out shape declared?

| Option | Description | Selected |
|--------|-------------|----------|
| Config-declared per seam (Recommended) | Chart → Project spec → per-level precedence chain declares shape; deterministic, replayable | |
| Planner-emitted per node | Planner LLM emits optional fan-out block per child CRD | |
| Internal Go API only | No config surface; consumers wire literal values | |

**User's choice:** Free-text: "Config and planner-emitted." — BOTH sources; config gives seam defaults, planners may emit per-node blocks, rails bound both.

### Q2 — What is a fanned sibling at runtime?

| Option | Description | Selected |
|--------|-------------|----------|
| N Jobs under one CRD (Recommended) | Node CRD stays singular; N sibling Jobs directly | |
| N child CRDs | Siblings are real child CRs, first-class in DAG/dashboard/budget | ✓ |
| Hybrid: group CR + N Jobs | Small group CR + plain Jobs under it | |

**User's choice:** N child CRDs (went against the recommendation — siblings first-class in the graph)

### Q3 — What Kind are the sibling CRs?

| Option | Description | Selected |
|--------|-------------|----------|
| Same Kind as the work (Recommended) | Ordinary CRs of the fanned level; label marks group membership | ✓ |
| New dedicated Kind | New CRD Kind for fan-out members | |
| Same Kind + group CR | Ordinary siblings plus a group-anchor CR | |

**User's choice:** Same Kind as the work

### Q4 — How is reduce convergence expressed?

| Option | Description | Selected |
|--------|-------------|----------|
| Reduce is a DAG node (Recommended) | Same-Kind CR with dependsOn = all N siblings; indegree handles convergence | ✓ |
| Controller-internal convergence | Controller watches completions, no reduce CR | |

**User's choice:** Reduce is a DAG node

---

## Reduce step model

### Q1 — What executes a reduce step?

| Option | Description | Selected |
|--------|-------------|----------|
| Pluggable: both (Recommended) | Deterministic in-controller + LLM via normal Job dispatch; strategy named on shape | ✓ |
| Always a subagent Job | Every reduce dispatches a Job | |
| Deterministic only this phase | LLM reduce waits for Phase 59 | |

**User's choice:** Pluggable: both

### Q2 — Which strategies ship in Phase 56?

| Option | Description | Selected |
|--------|-------------|----------|
| One of each class (Recommended) | One deterministic (quorum) + one LLM (merge/judge) | ✓ |
| Deterministic set only | LLM class ships untested ("wired but never ran" risk) | |
| Full menu now | Pre-builds later phases' policies | |

**User's choice:** One of each class

### Q3 — Where do sibling outputs land for the reducer?

| Option | Description | Selected |
|--------|-------------|----------|
| Existing channels, by size (Recommended) | Size×locality rule as-is; reducer gets refs, never blobs | ✓ |
| Dedicated fan-out output store | Per-group PVC layout | |
| CRs only, outputs must be small | Caps outputs to verdict-sized | |

**User's choice:** Existing channels, by size

### Q4 — How do committing siblings isolate?

| Option | Description | Selected |
|--------|-------------|----------|
| Branch-per-sibling (Recommended) | Each sibling commits to its own ref; winner's ref integrates | ✓ |
| Candidates stay uncommitted | Write-isolated workspaces, reduce commits once | |
| Defer to per-consumer phases | Phase 56 proves read-only work only | |

**User's choice:** Branch-per-sibling

---

## Sibling failure semantics

### Q1 — When does the reduce dispatch relative to sibling failures?

| Option | Description | Selected |
|--------|-------------|----------|
| All-terminal + minSuccess (Recommended) | Distinct edge class; reduce fires at all-terminal AND successes ≥ minSuccess; sacred contract untouched for ordinary edges | ✓ |
| All-or-nothing (contract-literal) | Any sibling failure starves the reduce | |
| Profile-dependent | strict/conservative pick the semantics | |

**User's choice:** All-terminal + minSuccess

### Q2 — Sibling retry semantics?

| Option | Description | Selected |
|--------|-------------|----------|
| Infra-retry only, no top-up (Recommended) | N fixed at materialization; minSuccess absorbs losses | ✓ |
| Top-up to N | Replacement siblings; runtime shape growth | |
| Per-sibling Task loop | Full repair loop per sibling; cost × iterations × N | |

**User's choice:** Infra-retry only, no top-up

### Q3 — Does a tolerated sibling failure trip conservative ConditionFailureHalt?

| Option | Description | Selected |
|--------|-------------|----------|
| Only group failure counts (Recommended) | Halt keys off group outcome; sibling failures get conditions/events only | ✓ |
| Any sibling failure counts | Conservative + fan-out effectively unusable | |

**User's choice:** Only group failure counts

### Q4 — Short-circuit when the reduce could decide early?

| Option | Description | Selected |
|--------|-------------|----------|
| Run to completion (Recommended) | No early-cancel machinery; pod-kill is OVR-01 territory | ✓ |
| Short-circuit + kill stragglers | Saves spend, builds Phase-62 machinery early | |

**User's choice:** Run to completion

---

## Rails config + breach behavior

### Q1 — What happens when a shape exceeds maxShape or the aggregate cap?

Presented options (first round): Clamp planner park config (Recommended) / Always park / Always clamp.
User asked "Explain this question more." → explanation given (two rails, breach scenarios, three behaviors).
Re-presented → user asked "Will the planner be aware of the ceiling?" → answered: yes for the per-shape rail (orchestrator-side template render injects ceiling); no for the aggregate rail (depends on the derived wave).
Refined options: Refined hybrid (Recommended) / Always park both rails / Always clamp per-shape hold aggregate.

**User's choice:** Free-text reframe: "My fear is that clamping will prevent a plan from being implemented. This actually feels like a verification fail/retry scenario." → Confirmed and locked: NO clamping anywhere. Planner over-ask = fail-closed validation reject routed through the existing plan-level loop (re-emit within bounds; requireApproval on exhaustion). Config over-ask = D-06-style park. Aggregate breach = capacity hold.

### Q2 — What does the per-wave aggregate cap bound?

| Option | Description | Selected |
|--------|-------------|----------|
| Fanned Jobs per wave (Recommended) | Admission-time content cap; pool semaphore stays the pod-memory rail | ✓ |
| Concurrent fanned pods per wave | Duplicates the pool | |
| Reserved cost per wave | Budget-shaped; SYS-04/OVR-03 already own budget | |

**User's choice:** Fanned Jobs per wave

### Q3 — When does reservation reserve for a group?

| Option | Description | Selected |
|--------|-------------|----------|
| Whole shape up front (Recommended) | Atomic N × estimate + reduce at materialization; settle per sibling; refund residual | ✓ |
| Per-sibling at dispatch | Can die mid-group when budget dries | |

**User's choice:** Whole shape up front

### Q4 — What does the live proof look like?

| Option | Description | Selected |
|--------|-------------|----------|
| Two-pronged (Recommended) | Stub-image ceiling load (no OOM, zero spend) + small real billable fan-out through both reduce classes | ✓ |
| One billable run at ceiling | Pays LLM cost to prove a memory property | |
| Stub-only this phase | Reduce path ships "wired but never ran" | |

**User's choice:** Two-pronged

---

## Vocabulary & naming (second-round area)

### Q1 — Name for the fan-out group

| Option | Description | Selected |
|--------|-------------|----------|
| Tidepool (Recommended) | Spec's existing term: "sub-DAG developed in parallel isolation" | ✓ |
| Plain fanOut / FanOutGroup | No metaphor | |
| Braid + confluence | New coinage from braided rivers | |

**User's choice:** Tidepool

### Q2 — Name for the reduce step

| Option | Description | Selected |
|--------|-------------|----------|
| reduce (Recommended) | Matches FAN-01 wording + map-reduce vocabulary | ✓ |
| confluence | Metaphor-consistent but obscures mechanism | |
| ebb | Collides with the superseded "Ebb Tide" milestone name | |

**User's choice:** reduce

---

## Dashboard rendering (second-round area)

### Q1 — How does a tidepool render in the execution DAG view?

| Option | Description | Selected |
|--------|-------------|----------|
| Group-badged nodes (Recommended) | Ordinary nodes + hull/tint grouping + badge on the reduce node | ✓ |
| Plain nodes, zero dashboard work | Defer all tidepool UI | |
| Collapsible group node | Expandable super-node; UI-phase-worthy effort | |

**User's choice:** Group-badged nodes

---

## Billable proof seam (second-round area)

### Q1 — What work does the billable fan-out do?

| Option | Description | Selected |
|--------|-------------|----------|
| Committing generate shape (Recommended) | N=3 authoring siblings, branch-per-sibling, LLM reduce integrates winner | ✓ |
| Read-only verify panel | Cheaper; write path ships never-run; half-builds FAN-03 early | |
| Both mini-shapes billable | Double spend; deterministic class double-proven | |

**User's choice:** Committing generate shape

---

## Claude's Discretion

- CRD field names/layout for the tidepool block, label keys, condition/reason strings
- Chart value names, default ceilings, per-level override shape, CEL validation
- Which specific deterministic + LLM strategy ship as the one-of-each; reduce spec/prompt synthesis
- Billable-proof logistics (cluster, fixture repo, model tier) under the constrained-VM recipe
- Wiring ci.yaml-only gates into this phase's verification

## Deferred Ideas

- Short-circuit + straggler cancellation (pairs with OVR-01 cull machinery, Phase 62)
- Collapsible tidepool super-node in the dashboard
- Top-up/replacement siblings
- Per-sibling Task-loop iteration inside a tidepool
