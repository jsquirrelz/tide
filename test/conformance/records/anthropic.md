# Conformance record: anthropic

This is the D-13 same-commit evidence record `pkg/dispatch.TestEnabledVendorsHaveConformanceRecord`
reads. Format: one `LEG:`/`RESULT:` pair per D-14 leg, each with a one-line
evidence pointer, plus the run's vendor/model/date/cluster/spend.

**Provenance note (plan 63-09, Task 2):** this initial record is populated
from prior REAL live Anthropic runs already committed to this repository's
history — the project's own accumulated rung evidence, not a template.
Task 3 of this same plan supersedes it with a fresh run driven directly
through `hack/scripts/conformance-provider.sh` (the harness this record
format exists to gate), proving the NEW driver end-to-end before it is
trusted to gate a second vendor.

vendor: anthropic
model: claude-sonnet-4-6 / claude-haiku-4-5 (see per-leg evidence)
date: 2026-08-09
cluster: kind-tide-test (historical, per cited evidence below)
spend: see per-leg evidence (cited runs' own recorded spend)

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: Phase 49 golden verdict fixture (pkg/dispatch/testdata/gate_decision_golden.json)
defines the contract; Phase 51's live billable proof exercised a REAL
independent verifier dispatch against Anthropic producing a parsed
GateDecision on both the red (REPAIRABLE -> repair -> exhaust ->
VerifyHalted) and green (APPROVED -> Succeeded) legs
(.planning/phases/51-the-task-loop/*-SUMMARY.md).

LEG: planner-child-crd-roundtrip
RESULT: PASS
EVIDENCE: Plan 57.1-08's project-rung billable proof — real Anthropic
planner dispatch materialized `childCount: 1` via the reporter's real
child-CRD path (.planning/phases/57.1-planner-rung-ladder-completion-phase-milestone-project/57.1-08-project-rung-billable-proof/RESULT.md,
commit `0b10a168`).

LEG: executor-smoke
RESULT: PASS
EVIDENCE: Phase 60's executor rung migration billable arc (6 laps, ~$1.76)
proved the real Anthropic-backed executor tool loop plus the deterministic
DeclaredOutputPaths commit chokepoint end-to-end
(.planning/phases/60-executor-rung-migration/60-12-SUMMARY.md, confirmation
lap APPROVED with 0 findings).
