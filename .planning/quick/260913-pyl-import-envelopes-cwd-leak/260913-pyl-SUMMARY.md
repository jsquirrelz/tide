---
quick: 260913-pyl
title: Stop the kind import specs leaking project.yaml into the repo tree
status: complete
---

# What happened

An untracked `test/integration/kind/project.yaml` kept reappearing after
integration laps, and during 260912-att it nearly rode into a commit via a
`git add -A -- test/` sweep. The first read dismissed it as a skipped
cleanup on a failed run; it was structural.

`tide import-envelopes` writes `project.yaml` to its CWD by design — D-05:
the CLI never applies the Project, the operator does
(cmd/tide/import_envelopes_run.go:251). Four kind specs exec the real CLI
with CWD = the test package directory, and only the round-trip spec
registered an `os.Remove` cleanup. Every suite run therefore left the LAST
import's manifest in the repo tree, one `git add` away from being committed
as a source file.

# The fix (commit b716654a)

Harness-only — the CLI contract is correct and stays untouched.
`runImportEnvelopes(dir, bundle, namespace)` execs the binary with
`cmd.Dir = dir` (a fresh `GinkgoT().TempDir()` per spec). Because `cmd.Dir`
changes what relative paths resolve against, the helper absolutizes the
kubeconfig and the bundle, and the binary too unless it is a bare name
(which must stay a PATH lookup). All four call sites — Tier a small fixture,
round-trip 4c, Tier b salvage, Tier c partial — route through it. The
round-trip applies the manifest from its own temp dir and drops the deferred
cleanup, since nothing can land in the repo anymore.

# Verification

`make test-int` lap 6: MAKE_EXIT=0, heavy 62/62, kind 37/37, zero FAIL
lines. All four import invocations ran; no `project.yaml` in the repo tree
afterward (laps 4 and 5 both left one). `go vet` and the pinned
golangci-lint clean on the package.
