---
phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-
plan: 07
subsystem: infra
tags: [langgraph, conformance-suite, kind, live-billable-proof, cost-rollup, usage-metadata]

# Dependency graph
requires:
  - phase: 64 (plan 64-04)
    provides: verifier/pricing.py's in-pod cost computation the live dispatch actually exercised
  - phase: 64 (plan 64-05)
    provides: agent.run_agent's usage_sink aggregation and envelope.py's wire emission the live dispatch actually exercised
  - phase: 64 (plan 64-06)
    provides: _assemble_usage's single assembly site and the fourteen terminal-write call sites the live dispatch actually exercised
provides:
  - "64-usage-live-proof.md — two live cheap-tier conformance laps proving D-1's cost loop closes end to end: real, non-zero Task.Status.LoopStatus.CostCents and Project.Status.Budget.CostSpentCents, sourced from real usage blocks on the wire"
  - "Root-cause record for a pre-existing boundary-push starvation defect (triggerArtifactPush/triggerBoundaryPush single-flight Job-name collision), discovered live, routed to inserted Phase 64.1"
affects: [64.1 (inserted fix phase for the boundary-push starvation defect)]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Live billable proof via the existing make conformance-provider harness, cheap tier, fresh kind cluster per constrained-VM recipe (delete/recreate/one-heavy-run-at-a-time) — no new harness authored"
    - "Retry-once-from-a-clean-cluster on a leg regression, recording both attempts rather than silently discarding the first — the second attempt's identical image digests isolate whether a failure is a timing race or a deterministic regression"

key-files:
  created:
    - .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-usage-live-proof.md
  modified:
    - .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/deferred-items.md

key-decisions:
  - "Treated attempt 1's LEG 3 (executor-smoke) regression as requiring root-cause investigation before sign-off, per the plan's own interpretation rules, rather than accepting a partial pass or silently retrying without recording the failure"
  - "Operator disposition on the LEG 3 finding: NOT deferred-only — a dedicated fix phase (64.1) is inserted immediately after this phase closes to resolve the triggerArtifactPush/triggerBoundaryPush single-flight Job-name collision"

requirements-completed: [D-1]

# Metrics
duration: ~55min
completed: 2026-08-13
---

# Phase 64 Plan 07: D-1 Live Billable Proof + Operator Sign-off Summary

**Two live cheap-tier conformance laps on a fresh kind cluster prove D-1's cost loop closes end to end (non-zero settled cost at both Task and Project level, real usage blocks on the wire), and root-cause a pre-existing boundary-push starvation defect the first lap surfaced — routed to an inserted Phase 64.1 rather than left as a bare deferred item.**

## Performance

- **Duration:** ~55 min (including two full kind cluster builds/teardowns)
- **Completed:** 2026-08-13
- **Tasks:** 2/2 completed (Task 1 automated evidence-gathering + commit; Task 2 blocking human-verify checkpoint, operator approved)
- **Files modified:** 2 (1 created, 1 modified)

## Accomplishments
- Rebuilt every dispatch-path image (`tide-langgraph-verifier`, `controller`, `tide-reporter`, `tide-push`, `tide-credproxy`) at HEAD (`be30eec4`, carrying plans 64-01 through 64-06's diff) and ran `make conformance-provider PROVIDER=anthropic MODEL=claude-haiku-4-5` twice, real Anthropic API via credproxy.
- Proved D-1's core assertion on both attempts: `Task.Status.LoopStatus.CostCents` non-zero (4¢/2¢ then 6¢/3¢), `Project.Status.Budget.CostSpentCents` non-zero (22¢ then 18¢), and raw wire `usage` blocks from three distinct dispatch classes (executor, independent verifier, project-level planner) all carrying non-zero `inputTokens`/`outputTokens`/`estimatedCostCents`. No `PricingFallbackActive` on either attempt.
- Investigated a genuine leg regression (attempt 1's LEG 3 executor-smoke FAIL) rather than accepting it or silently retrying: root-caused via direct git-branch inspection (the pushed run branch was missing a verifier-APPROVED task's commit) and manager-log evidence (zero `"triggered boundary push"` log lines — the real task-branch-integrating push mechanism never fired, starved by a single-flight Job-name collision with the unrelated planning-artifact-staging push mechanism). Confirmed via git history that this predates phase 64's start and that none of plans 64-01 through 64-06 touch the implicated files.
- A clean retry (attempt 2, identical image digests, fresh cluster) cleared all three legs — isolating the finding as a timing-dependent race in a pre-existing mechanism, not a phase-64 regression.
- Presented the full evidence at the plan's blocking human-verify checkpoint; operator approved the D-1 evidence and directed that the LEG 3 finding be routed to a dedicated inserted fix phase (64.1) rather than left as a deferred-only item.

## Task Commits

Each task was committed atomically:

1. **Task 1: Run the cheap-tier live lap and capture cost evidence (D-1)** - `9b342f8b` (docs)
2. **Task 2: Operator sign-off on the live cost evidence** - committed together with this SUMMARY.md (docs, hash below)

_Task 2 is a `checkpoint:human-verify` gate; no code changes, only the sign-off record appended to the evidence file plus this SUMMARY, committed together as the plan-metadata commit._

## Files Created/Modified
- `.planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-usage-live-proof.md` - full evidence for both live conformance-suite attempts (provenance, per-attempt leg results, Task/Project status excerpts, raw wire usage blocks, LEG 3 root-cause investigation, contrast against the prior conformance record, interpretation against the plan's fixed-in-advance rules, cluster teardown confirmation, and the operator sign-off block recording the Phase 64.1 disposition)
- `.planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/deferred-items.md` - added the boundary-push starvation finding as a Plan 64-07 entry, cross-referencing the proof doc's root-cause section

## Decisions Made
- Followed the plan's explicit retry allowance ("retry once from a clean cluster and record both attempts") for the LEG 3 regression rather than treating it as an automatic hold — this produced the second data point that distinguished "timing race" from "deterministic regression" without indefinite retrying.
- Did not attempt to fix the boundary-push starvation defect in this plan (Rule 4 — architectural; the single-flight Job-name collision needs a real design decision, e.g. distinct Job names per push class or a merge-then-supersede strategy that can't starve). Logged it fully instead and let the operator decide disposition at the checkpoint, per "evidence informs, the human decides."
- Recorded the operator's Phase 64.1 disposition directly in the evidence file's sign-off block (not just in this SUMMARY) so the future Phase 64.1's context-gathering step can read the root-cause trail from a single, authoritative source.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] cert-manager was not installed on the fresh kind cluster, blocking the chart install**
- **Found during:** Task 1, first `helm upgrade --install tide charts/tide` attempt on the freshly created cluster.
- **Issue:** The chart's webhook `Certificate`/`Issuer`/`Certificate` resources (`cert-manager.io/v1`) have no matching CRDs on a bare kind cluster — `helm install` failed closed with "ensure CRDs are installed first" for all three resources. The conformance-fixture README's own documented prerequisites list does not mention cert-manager at all (it assumes an already-prepared cluster).
- **Fix:** Installed cert-manager v1.20.2 (the exact version pinned by `test/integration/kind/suite_test.go`'s own `certManagerVersion` constant) via `kubectl apply -f https://github.com/cert-manager/cert-manager/releases/download/v1.20.2/cert-manager.yaml`, waited for its three Deployments to roll out, then retried the chart install successfully. Repeated identically for the retry cluster.
- **Files modified:** None (cluster-side setup step only, no repo files touched).
- **Verification:** `helm upgrade --install` succeeded on the second attempt both times; `kubectl get deployment -n tide-system` showed `tide-controller-manager` 1/1 Ready both times.
- **Committed in:** N/A (no code change; documented in the proof doc's "Provenance" section instead).

---

**Total deviations:** 1 auto-fixed (Rule 3 — blocking cluster-setup gap, not a code change).
**Impact on plan:** Necessary to reach a chart-installed cluster at all; no repo files were touched, no test assertion was weakened.

## Issues Encountered
- Attempt 1's LEG 3 (executor-smoke) regressed FAIL against the prior conformance record (`test/conformance/records/anthropic.md`, all-PASS). This is documented at length as the plan's own required "investigate before sign-off" step, not glossed over — see `64-usage-live-proof.md`'s "LEG 3 root cause" section for the full evidence trail (manager logs, direct branch inspection, git-history diff-scope confirmation that this phase's plans never touch the implicated files). Resolved via a clean retry that cleared all three legs, and via the operator's Phase 64.1 disposition at the checkpoint.
- Could not directly observe which of the two usage-capture paths (`get_usage_metadata_callback()` vs. the message-sum fallback, per 64-05's carried-forward curiosity) fired live — the `subagent` container's stdout logs were empty (no verbose agent-loop instrumentation at the default log level). The end-to-end result (wire usage matching Task-level rollups exactly) confirms the aggregation worked correctly regardless of which internal mechanism populated it; documented as an open, non-blocking curiosity in the proof doc rather than claimed as resolved.

## User Setup Required
None - no external service configuration required. (The cert-manager install above is a one-time-per-cluster kind test-environment setup step, not a production user-facing requirement — the production chart install path via a real cluster's operator-managed cert-manager is unaffected.)

## Next Phase Readiness
- D-1 (usage population) is now proven end to end by live evidence, not just unit/pytest coverage — the phase's own headline audit item is closed.
- **Phase 64.1 is required before this milestone's tech-debt audit can be called fully clean**: the boundary-push starvation defect (`triggerArtifactPush`/`triggerBoundaryPush` single-flight Job-name collision in `internal/controller/{artifact_push,boundary_push}.go`) needs a dedicated fix. Full root-cause trail is in `64-usage-live-proof.md`'s "LEG 3 root cause" section and `deferred-items.md`'s Plan 64-07 entry — Phase 64.1's context-gathering step should start there.
- No blockers to closing phase 64 itself; the orchestrator creates Phase 64.1 as directed by the operator.

---
*Phase: 64-address-tech-debt-usage-population-integration-seams-d-1-f1-*
*Completed: 2026-08-13*

## Self-Check: PASSED

- FOUND: .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-usage-live-proof.md
- FOUND: .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/64-07-SUMMARY.md
- FOUND: .planning/phases/64-address-tech-debt-usage-population-integration-seams-d-1-f1-/deferred-items.md
- FOUND commit: 9b342f8b (Task 1)
- FOUND commit: 2937ca94 (Task 2 + SUMMARY.md)
- git status --short: clean (no uncommitted changes)
