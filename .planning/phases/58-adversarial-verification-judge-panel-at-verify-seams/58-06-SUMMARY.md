---
phase: 58-adversarial-verification-judge-panel-at-verify-seams
plan: 06
subsystem: verification
tags: [go, k8s-jobs, judge-panel, billable-proof, kind, langgraph-verifier]

# Dependency graph
requires:
  - phase: 58-05
    provides: "K=3 stub judge panel ceiling lap — mechanics proven at zero spend, fixture precedent"
provides:
  - "test/integration/kind/testdata/verify-panel-fixture/ — real billable K=3 diversity-panel fixture (budget-capped 600¢, documented 9-step apply order + full Task 2 procedure in namespace.yaml header)"
  - "58-06-billable-panel-proof/RESULT.md — TWO-lap live evidence: lap 1 BLOCKED on the ReadOut stale-envelope race, lap 2 PASSED post-fix with SC1+SC2 proven on real claude-sonnet-4-6 seats"
  - "internal/dispatch/podjob/backend.go ReadOut — attempt-scoped, highest-attempt-wins (root fix ad8f91af, RED-first b3be78ad), re-proven live when the identical race recurred in lap 2"
affects: [phase-58-verification, task-loop, budget-rollup]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Billable-proof lap discipline: lap 1 surfaces, root-fix lands RED-first on main, lap 2 re-proves the fix under the SAME live race — the fix's regression test (synthetic) and the live recurrence (organic) are two independent proofs of the same root cause."
    - "Live-proof continuation agents never record operator approval; evidence is committed, the orchestrator presents it, the human signs off (evidence informs, the human decides)."

key-files:
  created:
    - test/integration/kind/testdata/verify-panel-fixture/namespace.yaml
    - test/integration/kind/testdata/verify-panel-fixture/per-namespace-resources.yaml
    - test/integration/kind/testdata/verify-panel-fixture/hierarchy.yaml
    - test/integration/kind/testdata/verify-panel-fixture/demo-remote-pvc.yaml
    - test/integration/kind/testdata/verify-panel-fixture/demo-remote-init-job.yaml
    - test/integration/kind/testdata/verify-panel-fixture/git-http-server-deployment.yaml
    - test/integration/kind/testdata/verify-panel-fixture/seed-prompt-job.yaml
    - .planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/58-06-billable-panel-proof/RESULT.md
  modified:
    - internal/dispatch/podjob/backend.go
    - internal/dispatch/podjob/backend_test.go
    - .planning/phases/58-adversarial-verification-judge-panel-at-verify-seams/deferred-items.md

key-decisions:
  - "Live-spend Task 2 ran as an orchestrator-coordinated sequential continuation on main (not from the isolated parallel worktree) — image rebuilds, the single-kind-cluster constraint, and spend coordination all require main-tree visibility."
  - "Lap 1's failure was treated as a product defect to root-fix, not an environment to re-roll: ReadOut consumed a stale prior-attempt envelope (no attempt scoping) and marked a genuinely-succeeded Task Failed. Fix mirrors ReadVerifierOut's existing highest-attempt-wins idiom; budget under-count confirmed same root cause (single ReadOut feeds every RollUpUsage call in handleJobCompletion)."
  - "Operator sign-off: Approved + track anomalies (2026-08-01) — verifier-image Go-toolchain gap and the 8¢ exhausted-terminal rollup gap recorded as deferred-items #4/#5."

# Execution
executed_by: gsd-executor (worktree, Task 1) + two sequential continuations (Task 2 laps 1-2)
duration: ~13 min (Task 1) + ~40 min (lap 1) + ~37 min (lap 2) + root-fix ~14 min
deviations:
  - "Rule 1 (blocking bug): ReadOut stale-envelope race surfaced by lap 1 — root-fixed on main (b3be78ad RED + ad8f91af fix) before lap 2; not in plan files_modified, landed as its own RED-first commit pair per convention."

# Evidence
must_haves_evidence:
  - "SC1 (K distinct seats, documented reduce rule): lap 2 — 3 real claude-sonnet-4-6 seats, verify-seat labels 0/1/2, distinct lenses (security-focused/spec-fidelity/adversarial), all terminal, no OOMKilled, dominance reduce → REPAIRABLE with per-lens distinct findings. RESULT.md Lap 2 section, commit f5b2bd3d."
  - "SC2 (verdict rides existing schema unchanged): lap 2 — reduced GateDecision drove a normal repair dispatch (attempt 3) identical to single-verifier routing; ClassifyVerdict untouched (grep-verified single call site, 58-04)."
  - "Spend: 133¢ ground truth lap 2 (~204¢ cumulative both laps) vs 600¢ AbsoluteCapCents. Cluster torn down after each lap (kind get clusters → empty)."
  - "Operator sign-off: Approved + track anomalies — recorded 2026-08-01 via orchestrator checkpoint (this file + deferred-items #4/#5)."
---

## Self-Check: PASSED

- Fixture: all 7 files on disk and committed (3ac98a30, merged 114b6da3)
- Root fix: b3be78ad (RED, verified failing) + ad8f91af (GREEN); podjob + controller suites green
- Lap 2 evidence: f5b2bd3d, RESULT.md Lap 2 section present
- Operator approval: obtained at the orchestrator checkpoint (Approved + track anomalies), not self-recorded by any agent
