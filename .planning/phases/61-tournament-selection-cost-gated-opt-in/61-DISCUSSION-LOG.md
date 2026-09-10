# Phase 61: Tournament Selection (Cost-Gated Opt-In) - Discussion Log

> **Audit trail only.** Do not use as input to planning, research, or execution agents.
> Decisions are captured in CONTEXT.md — this log preserves the alternatives considered.

**Date:** 2026-08-04
**Phase:** 61-Tournament Selection (Cost-Gated Opt-In)
**Areas discussed:** Bracket mechanics & judging, The '+1' merge stage, Trigger surface & seam scope, Budget math & live proof

---

## Bracket mechanics & judging

| Option | Description | Selected |
|--------|-------------|----------|
| Score-seeded bracket | N candidates × K verifier verdicts (58 panel per-candidate) → severity-weighted scores → deterministic bracket advance; matches N·(1+K)+1 exactly, O(n), zero new judge surface | ✓ |
| Head-to-head LLM matches | Pairwise comparative judge Jobs in single-elimination rounds; literal bracket but novel machinery, latency, anchoring risk | |
| Hybrid: filter then duel | Verdict floor filter first, then comparative duels among survivors; most machinery | |

**User's choice:** Score-seeded bracket (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Deterministic key chain | Score → fewer blockers → fewer findings → lowest sibling index; recorded in the reduce record | ✓ |
| Sibling index only (59 parity) | Carry 59 D-06 verbatim; discards panel signal | |
| Merge stage breaks ties | Escalate ties to the +1 judge; non-deterministic pick | |

**User's choice:** Deterministic key chain (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Floor + loop routing | Only floor-clearers advance; zero-clear routes through ResolveLoopPolicy (59 D-07 carried) | ✓ |
| Best score always wins | No floor; always a winner, even defective | |
| Floor + hard park | Zero-clear parks immediately at requireApproval, no re-lap | |

**User's choice:** Floor + loop routing (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Reuse 58 seat config | Per-candidate panel IS Phase 58's diversity-aware seat machinery; K from seam panel config | ✓ |
| K identical verifiers | K clones of one verifier prompt; forks a second panel mechanism | |
| K=1 like Phase 59 | Single verdict per candidate; K in the formula goes dead | |

**User's choice:** Reuse 58 seat config (Recommended)

---

## The '+1' merge stage

| Option | Description | Selected |
|--------|-------------|----------|
| Real graft merge Job | Merge-role Job grafts floor-clearing runner-ups' best ideas onto the winner's base; the formula's +1 is load-bearing | ✓ |
| Deterministic pick only | No merge Job; tournament collapses into FAN-04-with-K | |
| Graft as opt-in within opt-in | Config flag adds the graft; two behavior modes to prove | |

**User's choice:** Real graft merge Job (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Re-enter ordinary verify loop | Graft forfeits 59 D-08 substitution; merged artifact judged by the standing verify tier; formula stays N·(1+K)+1 | ✓ |
| In-tournament verdict + fallback | Extra verifier inside the tournament + ungrafted-winner fallback; extends the shape | |
| Winner's verdict carries | Merged output rides the pre-graft verdict; fail-open on the emitted artifact | |

**User's choice:** Re-enter ordinary verify loop (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Round record, floor-clearers only | Winner + floor-clearing runner-ups' artifacts/findings/scores from the 59 salvage staging path; bounded, redacted | ✓ |
| Winner + findings only | No runner-up artifacts; can't graft ideas it can't see | |
| All N artifacts including non-clearers | Grafting from defective candidates invites regressions | |

**User's choice:** Round record, floor-clearers only (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Yes, extended record | All N candidates + bracket scores + tie-break keys + graft provenance, same RAG-ready format; prune per 59 D-11 | ✓ |
| Winner-only record | Discards winner-vs-losers signal; graft unauditable | |
| No record for tournaments | Inconsistent with FAN-04 posture | |

**User's choice:** Yes, extended record (Recommended)

---

## Trigger surface & seam scope

| Option | Description | Selected |
|--------|-------------|----------|
| All four planner seams | Plan/phase/milestone/project (59 D-01 parity); billable proof at one seam, kind coverage for the rest | ✓ |
| Plan seam only this phase | Contradicts no-partial-surface posture | |
| Planner seams + task seam | Executor tournament on code diffs; scope risk | |

**User's choice:** All four planner seams (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Both legs, config gates | Config-declared AND planner-emitted request, 59 D-02 authority rule; both legs proven live | ✓ |
| Config-declared only | Forks the FAN-04/FAN-05 trigger model | |
| Planner-emitted only | Contradicts the standing-operator-grant posture | |

**User's choice:** Both legs, config gates (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| N=3, K=2 chart defaults | 10 Jobs; mirrors generateFilter config style; rails still gate | ✓ |
| N=3, K=1 lean default | Panel collapses to 59's filter by default | |
| No defaults — explicit N and K required | Maximally cost-conscious; diverges from config precedent | |

**User's choice:** N=3, K=2 chart defaults (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Mutually exclusive, fail loudly | Both gates open at one level = config error, parks at admission | ✓ |
| Tournament takes precedence | Silent precedence rule; fail-open class | |
| Request-level choice | Hands the model a spend-shape choice the operator didn't arbitrate | |

**User's choice:** Mutually exclusive, fail loudly (Recommended)

---

## Budget math & live proof

| Option | Description | Selected |
|--------|-------------|----------|
| Per-role component estimates | N·gen + N·K·ver + merge via existing estimate machinery; one atomic reservation | ✓ |
| Flat worst-case × shape | Over-reserves; refuses affordable rounds | |
| Operator-declared per-stage estimates | New knobs, drift risk | |

**User's choice:** Per-role component estimates (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Fresh round, fresh reservation | Failed round settles + refunds; re-lap pre-flights a new full reservation; unaffordable re-lap → sticky budget-halt | ✓ |
| Carry residual into the re-lap | Reservation lifecycle stops being per-round atomic | |
| Re-laps exempt from pre-flight | The partial-fan-out-orphan hazard | |

**User's choice:** Fresh round, fresh reservation (Recommended)

| Option | Description | Selected |
|--------|-------------|----------|
| Plan seam, both legs, full asserts | Cheap laps first (incl. rails park/hold legs), then billable proof of both trigger legs with reservation/concurrency/spend/record/winner-carry assertions | ✓ |
| One billable leg only | Emitted leg is the "wired but never ran" risk class | |
| Minimal budget-focused proof | Graft path is a new loop-closing path; needs live proof | |

**User's choice:** Plan seam, both legs, full asserts (Recommended)

---

## Claude's Discretion

- Tournament config block + request-block field shapes; whether the bracket is a new `ReduceSpec.Strategy` value.
- Score formula weights, bracket record format, reduce-record representation.
- Merge-role template mechanics + render-test pinning; merge failure semantics.
- Stage-sequenced concurrency mechanics (gen → verify → merge).
- Mutual-exclusion enforcement site + condition/reason vocabulary.
- Fixture design, cluster naming, cheap-tier model for proof laps.
- ci.yaml-only gates in verification; MAKE_EXIT + FAIL-grep discipline.

## Deferred Ideas

- Task-seam (executor) tournament over code diffs.
- RAG/retrieval over the round-record corpus (carried from Phase 59).
- Panel-per-candidate composition beyond Phase 58 seat reuse.
- Collapsible tidepool super-node in the dashboard (carried from 56/59).
- Active GC/TTL for round CRs (carried from 59 D-17).
- Reviewed-not-folded todos: cache-f1-direct-sdk-cross-pod-caching (locked deferral), signed-commits-verified-badge (SIGN-02/03/04 Future Requirements).
