---
id: 260913-pyl
status: complete
gate_decision: APPROVED
production_gate: BLOCKED
---

# Import CWD leak closed — 2026-09-13

`make test-int` lap 6 (/tmp/tide-testint-6.log): MAKE_EXIT=0, zero
`^--- FAIL|^FAIL\s` lines, heavy 62/62, kind 37/37.

Direct behavioral evidence for this fix: all four `tide import-envelopes`
invocations ran in the lap (Tier a small fixture, the export→import
round-trip, Tier b salvage, Tier c partial — each logged its
"importing bundle (live mode)" line), and `test/integration/kind/project.yaml`
does not exist afterward. Laps 4 and 5 left it behind every time; the
working tree after lap 6 shows only the three pre-existing untracked
user-owned entries (`.prompts/`, `.worktrees/`, `minttoken`).

Fix commit `b716654a`: the CLI's CWD write of project.yaml is its documented
D-05 contract (the operator applies the file), so the harness moved rather
than the product — `runImportEnvelopes` execs with `cmd.Dir` set to a
per-spec `GinkgoT().TempDir()` and absolutizes binary, kubeconfig and bundle
paths (cmd.Dir changes what relative paths resolve against). The round-trip
spec applies `filepath.Join(importRTDir, "project.yaml")` and no longer needs
its `os.Remove` deferred cleanup — the repo tree is never a write target.

gate_decision APPROVED refers to this task's own verification only;
production remains BLOCKED behind the live M3 lap and the
deployment-environment gates.
