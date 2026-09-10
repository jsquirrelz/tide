---
phase: 61-tournament-selection-cost-gated-opt-in
plan: 08
subsystem: verification
tags: [billable-proof, tournament, kind, credproxy, langgraph-verifier, dispatch]

# Dependency graph
requires:
  - phase: 61-07
    provides: tournament-fixture shapes (re-pointed at real images for this lap) + cheap-tier mechanics proof
provides:
  - "test/integration/kind/testdata/tournament-billable-fixture/ — the real-image billable tournament fixture (both trigger legs), carrying both live-surfaced fixture/product fixes"
  - "61-08-billable-proof/RESULT.md — recorded live evidence: D-15 assertions 1-2 PROVEN, 3 partially observed, 4-5 NOT reached (blocked by the credproxy sidecar structural race)"
  - "IsRepoWriteCapable verifier-role exclusion (pkg/dispatch/envelope.go + Python mirror) — live-surfaced Phase-60 regression, RED-first fixed, live re-confirmed 10/10 panel seats"
  - ".planning/debug/credproxy-loopback-bind-readiness-probe-unreachable-61-08.md — precise root cause of the blocking race + two candidate fix shapes"
affects: [61-09, 61-10]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "A verifier envelope carrying the candidate's Rung for tracking must never be read as write-capability — role-qualified predicates (Role==executor || (Role==planner && Rung!=\"\")) on BOTH wire mirrors"
    - "The shared filter/system verifier floor rubric deterministically rejects single-mega-child prompts — billable fixtures must request >=2 dependsOn-linked Task children"

key-files:
  created:
    - .planning/phases/61-tournament-selection-cost-gated-opt-in/61-08-billable-proof/RESULT.md
    - .planning/debug/credproxy-loopback-bind-readiness-probe-unreachable-61-08.md
    - test/integration/kind/testdata/tournament-billable-fixture/
  modified:
    - pkg/dispatch/envelope.go
    - cmd/tide-langgraph-verifier/verifier/envelope.py

key-decisions:
  - "Defect 3 (credproxy sidecar startup race) root-caused precisely but deliberately NOT self-fixed: shared, security-sensitive, wide-blast-radius files (jobspec.go + cmd/credproxy/main.go) — routed to operator-directed gap closure per Rule 4"
  - "Operator disposition: routed /gsd-plan-phase 61 --gaps (2026-08-04) → 61-09 (root fix) + 61-10 (re-lap). The sign-off obligation on the tournament proof CARRIES FORWARD into 61-10's checkpoint — the evidence in this plan's RESULT.md was NOT approved as sufficient on its own"

patterns-established: []

# Metrics
duration: multi-lap live session (~90 min wall clock, 8 dispatch lap attempts)
completed: 2026-08-04
---

# Phase 61 Plan 08: SC4 Live Billable Plan-Seam Proof — Summary (PARTIAL, superseded by gap closure)

**Full evidence record:** `61-08-billable-proof/RESULT.md` (assertion-by-assertion status, cost accounting, defect writeups). This SUMMARY closes the plan administratively; it does not restate or upgrade the evidence.

## What happened

Task 1 ran the live billable plan-seam tournament on a fresh `tide-test` kind cluster with real images and real Anthropic dispatch, across 8 lap attempts (~$1.90 confirmed floor spend, ≈$2.00–$2.50 estimated total — well within the fixture cap):

- **D-15 assertions 1–2 PROVEN live** (atomic whole-shape `N*(1+K)+1` reservation before the first bracket Job, including a genuine budget-block-then-clear enforcement event; O(n) bracket judging — 10 real panel Jobs for 5 candidates × K=2, zero round-robin).
- **Assertion 3 partially observed** (peak concurrency stayed within the ceiling every lap; the dedicated breach probe was 61-07's cheap-tier proof).
- **Assertions 4–5 NOT reached** — every post-fix lap failed before the merge stage on a root-caused STRUCTURAL race in the shared credproxy sidecar wiring (loopback-only bind + node-dialed TCP readiness probe that can never succeed + no startup ordering gate).
- **Three real defects surfaced**: Defect 1 (`IsRepoWriteCapable` granted write-capability to verifier dispatches — Phase-60 regression, RED-first fixed both Go+Python, live re-confirmed 10/10 seats) and Defect 2 (single-mega-child floor trip — fixed in the fixture) landed in-scope; Defect 3 (the credproxy race) was root-caused but not self-fixed (shared/security-sensitive scope).

## Task 2 (operator sign-off checkpoint) disposition

The RESULT.md ended AWAITING sign-off with a recommended next step of routing a gap-closure plan. The operator answered by invoking `/gsd-plan-phase 61 --gaps` (2026-08-04), i.e. option (b) of the RESULT's sign-off menu: **fix the credproxy race properly, then re-lap**. That produced:

- **61-09** (wave 7): root-fix the sidecar race (exec-action probes + StartupProbe ordering gate + dead `TIDE_PROXY_LISTEN` removal), RED-first.
- **61-10** (wave 8, checkpoint): re-lap this plan's Task 1 with the race fixed, observe assertions 4–5 live, and take the consolidated operator sign-off.

**No approval was granted in this plan.** The human gate this plan's Task 2 defined is consolidated into 61-10's checkpoint, which reviews both this RESULT.md and the fresh re-lap evidence.

## Deviations

- The fixture directory (`tournament-billable-fixture/`) was a documented Rule-2 addition beyond the plan's declared `files_modified` (the plan only declared RESULT.md).
- The cluster was left UP per the plan's own instruction, pending the re-lap (61-10 rebuilds only the changed images).

## Self-Check: PASSED (as a partial close-out)

- RESULT.md exists and contains "reservation" (must_haves artifact check) ✓
- Commits on main: `6bd5eeca`, `ba66d7e7`, `e4f45554`, `b9a807d7`, `0b23210b`, `97171b07` ✓
- must_haves truths 1–3: satisfied with recorded evidence; truths 4–5 (merge/winner-carry observation + sign-off): explicitly NOT satisfied here — owned by 61-10 ✓ (honestly recorded, not claimed)
