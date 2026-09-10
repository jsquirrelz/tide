# Conformance record: anthropic

This is the D-13 same-commit evidence record `pkg/dispatch.TestEnabledVendorsHaveConformanceRecord`
reads. Format: one `LEG:`/`RESULT:` pair per D-14 leg, each with a one-line
evidence pointer, plus the run's vendor/model/date/cluster/spend.

**Provenance (63-14-relap-3 — first genuine ALL-PASS record):** the two
prior 63-14-relap rounds each closed a real architectural defect
(ordinary-planner Task-child emission; the `plannerMaterialized`/
stage-envelopes gap) but both stayed stuck at 2/3 PASS because LEG 3 itself
(`hack/scripts/conformance-provider.sh`) asserted a contract the product's
two-tier git model never provides — `git ls-remote <remote> tide/wt-<uid>`
on a branch that is local to the shared bare repo by design and never
pushed (`pkg/git.IntegrateTaskBranches` merges it in place; only the
integrated RUN branch is ever pushed, gated on a real
`git merge-base --is-ancestor` check in
`internal/controller/artifact_push.go`'s `triggerBoundaryPush`). Git
archaeology across all three prior live runs (`2d9cf383`, `2b4b8080`, this
round's own predecessor) confirmed the underlying task work was correct
every single time; only the driver's own assertion was wrong.

This round rewrote LEG 3 to wait for
`Project.Status.Conditions[type=BoundaryPushed].status=True`, then assert
the product's ACTUAL contract: the pushed run branch's tree carries both
same-wave Tasks' declared output files (`conform.go`/`salute.go`) with the
exact instructed content, plus >=2 real `tide: task <uid> authored` commits
as ancestors of the pushed tip. A first live attempt under the new
assertion still recorded FAIL — but root-caused live as a SEPARATE,
narrower bug in the evidence-capture mechanism itself (`kubectl run --rm -i`
streaming attach dropped the container's real stdout, returning only
kubectl's own "commands are being logged" banner), confirmed via direct
`kubectl exec` against the same clone and a standalone re-run of the
identical command, both of which produced the correct output immediately.
Fixed by switching to the same create-pod → poll-phase → `kubectl logs` →
delete pattern LEG 1/LEG 2 already use, re-verified live against the
still-up cluster before re-running the full lap.

vendor: anthropic
model: claude-haiku-4-5
date: 2026-08-12
cluster: kind-tide-test (torn down post-run)
head commit: 96af0c04 (LEG 3 driver fix, this round)
image digests (all :test tags, unchanged from the prior 63-14-relap-2 round
  — no Go/Python source touched this round, only
  hack/scripts/conformance-provider.sh + docs):
  - controller: sha256:ad2bad73a9f0857304d77eed68e8bd3deaa8a0129f4dfcd30ad2c4036761d98e
  - credproxy: sha256:e1858da1a7a0830b7bb02140d2410cd6b601f3c8ded6cd706fc3e0a7edec24b5
  - tide-reporter: sha256:9f94c018102d4819e6de9114a77cac5a28e085616f5f03bf3c0549e38ba0eee2
  - tide-push: sha256:3b3037f223bf7629b0e26a8ab60e6cfe587f4c8d544da0c3c50bde5554a30c58
  - tide-langgraph-verifier (subagent image for all 3 legs, per D-14):
    sha256:11f3c53af88a158dd993d82cb4ede51e1c215a4ba4b52d6a090c4f14396c7d33
spend: 1 real plan-level planner dispatch (leg 2) + 1 executor attempt (leg
  3) + 1 independent verifier dispatch (leg 1), all cheap-tier
  claude-haiku-4-5 (`estimated-cost:100` cents per Job label), well within
  the fixture's 500-cent `absoluteCapCents`. No billing halt fired. The
  first (LEG-3-evidence-capture-bug) attempt spent identically (same 3
  dispatches) since the bug was purely in the driver's post-hoc evidence
  gathering, not the dispatched work itself — no wasted LLM spend from the
  retry, only a repeated namespace re-apply.

**All three legs now genuinely PASS, live, for the first time in this
fixture's history.** `go test ./pkg/dispatch/ -run
TestEnabledVendorsHaveConformanceRecord -count=1` confirmed GREEN for
anthropic.

LEG: verifier-golden-verdict
RESULT: PASS
EVIDENCE: task 2924aec6-b257-43b4-a8a8-8d1b2dac5f49 findings.json carries a parsed GateDecision ("verdict": "APPROVED")

LEG: planner-child-crd-roundtrip
RESULT: PASS
EVIDENCE: 1 child Task(s) materialized under conformance-fixture-planner-plan

LEG: executor-smoke
RESULT: PASS
EVIDENCE: run branch tide/run-conformance-fixture-project-1786554049 pushed tip carries conform.go (func Conform) + salute.go (func Salute), with 2 task-authored commits as ancestors
