---
id: 260912-jgn
status: complete
gate_decision: APPROVED
production_gate: BLOCKED
---

# Ascent-wedge fix verified — 2026-09-12

`make test-int` lap 4 (/tmp/tide-testint-4.log): MAKE_EXIT=0, zero
`^--- FAIL|^FAIL\s` lines, heavy envtest tier 58/58, kind tier 37/37 —
the first fully green integration run since the 260910-jvl settlement arc
landed. The three specs the wedge had frozen (integ-miss single-wave,
import-resume Tier a, Tier c) all drain to Complete; kind wall time dropped
from 3535s (wedged, lap 2) to ~2200s now that levels ascend immediately.

Fix chain, all RED-first:

- `1f66c156` — heavy-tier repairs (span spec dispatch-identity materialization
  + SuccessCriteriaMet; trace-reporter uncached read; flake proven
  pre-existing via clean-tree probes).
- `d96cf2b4` — the root fix: `podjob.ErrCompletionJobGone` classifies
  authoritative completion-Job absence (caller-side nil after TTL-GC/stub/
  import; uncached-reader NotFound) as terminal; `retryableReceiptRead`
  returns false for it, letting each caller's designed no-receipt fallback
  fire (children-based succession at planner levels, synthesized
  missing-usage settlement at task/verifier, job-less degraded synthesis at
  the level-verify bound arm). Identity mismatches and API failures stay
  retryable/fail-closed as the settlement arc pinned. Production exposure
  closed: a manager outage longer than a Job TTL no longer wedges in-flight
  completions permanently.
- `9211df9a` — push-lease helper: forced-Failed Job status now zeroes
  active/ready/terminating in the same merge patch (k8s ≥1.31 rejects a
  finished Job with terminating>0; latent race since July, first hit lap 3).

Unit/table coverage: `missing_job`/`nil_job` × 5 kinds × single/verifier in
completed_receipt_test.go, TestNilJobCompletionStillAscends (reconciler-level
incident reproduction), TestHigherVerifierBoundReceiptGone (stale-label debit
fence), TestPanelCompletionRequiresOriginalJob reclassified. Fast tier
MAKE_EXIT=0 (45 packages), lint 0 issues.

gate_decision APPROVED refers to this task's own verification only;
production remains BLOCKED behind the live M3 lap (explicit paid-call
authorization) and the deployment-environment gates.
