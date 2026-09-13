---
quick: 260913-pyl
title: Stop the kind import specs leaking project.yaml into the repo tree
status: in-progress
mode: quick-inline
production_gate: BLOCKED
---

<objective>
`tide import-envelopes` writes `project.yaml` to CWD by design (D-05: the
operator applies it — cmd/tide/import_envelopes_run.go:251). Four kind specs
invoke the CLI with CWD = the test package dir, but only the round-trip spec
registers cleanup, so every suite run leaves the LAST import's project.yaml
untracked in test/integration/kind/ (observed after laps 4 and 5; the file
nearly rode into commit 6738e57b via a `git add -A -- test/` sweep). Fix the
harness, not the CLI contract.
</objective>

<tasks>
<task type="auto">
  <name>1. Run import-envelopes from a per-spec temp dir</name>
  <files>test/integration/kind/import_resume_test.go</files>
  <action>
    Helper that execs `tide import-envelopes` with cmd.Dir set to a
    GinkgoT().TempDir() and absolutized binary/kubeconfig/bundle paths
    (cmd.Dir changes relative resolution for all three). All four call
    sites (Tier a small, round-trip 4c, salvage, Tier c partial) use it.
    Round-trip applies filepath.Join(dir, "project.yaml") and drops the
    os.Remove defer. Delete the leaked repo file.
  </action>
  <verify>Kind package compiles + lint clean now; next full kind lap runs
  all four import specs and leaves no test/integration/kind/project.yaml
  behind.</verify>
</task>
</tasks>

<plan_validation>
Inline review: PASS. Harness-only; preserves the CLI's D-05 CWD-write
contract and the round-trip's import-writes/operator-applies shape.
</plan_validation>
