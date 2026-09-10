# Deferred Items — Phase 64

Out-of-scope issues discovered during execution, not fixed (scope boundary: only
auto-fix issues directly caused by the current task's changes).

## Plan 64-01

- **`cmd/tide-demo-init/main.go:112: pattern all:fixture: no matching files found`**
  fails `go build ./...` and `go vet ./...` at the repo root. Confirmed PRE-EXISTING
  and unrelated to this plan's diff: reproduced identically on a clean worktree
  before any 64-01 changes were applied (verified via a scoped `git stash`/`stash pop`
  round-trip that touched no other state). `cmd/tide-demo-init/` is untouched by any
  of this plan's three files (`internal/dispatch/podjob/backend.go`,
  `internal/controller/verify_panel.go`, `api/v1alpha3/project_types.go` +
  regenerated CRD YAMLs). This plan's verification instead scoped `go build`/`go vet`
  to `./internal/... ./pkg/... ./api/...`, which are clean.

## Plan 64-07

- **Boundary-push starvation via single-flight Job-name collision** —
  `internal/controller/artifact_push.go`'s `triggerArtifactPush` (stages
  planning-artifact `.md` docs, `StageEnvelopes`) and
  `internal/controller/boundary_push.go`'s `triggerBoundaryPush` (merges real
  task code branches, `IntegrateTaskBranches`) both create a Job under the SAME
  deterministic name `tide-push-<project.UID>` and both single-flight-skip if a
  Job by that name already exists. On the plan's first live conformance lap
  (attempt 1, 2026-08-13), `triggerArtifactPush` won the slot twice in a row
  and `triggerBoundaryPush` never created its own Job at all (zero
  `"triggered boundary push"` log lines) — so a real, verifier-APPROVED task's
  commit (`conform.go`) was never merged into the pushed run branch, even
  though the `BoundaryPushed=True` condition was satisfied (by the
  artifact-stage-only push). Full evidence and root-cause trail in
  `64-usage-live-proof.md`'s "LEG 3 root cause" section. Confirmed pre-existing
  relative to phase 64 (predates plan 64-01 by one day; zero phase-64 commits
  touch `internal/controller/{artifact_push,boundary_push}.go`) and confirmed
  timing-dependent, not deterministic (a clean retry with identical images
  cleared cleanly). Not fixed here — Rule 4, architectural (needs a design
  decision on distinct Job names per push class, or a merge-then-supersede
  strategy that can't starve). Recommend a dedicated debug/fix plan; the
  `BoundaryPushed` condition's semantics (implies task integration completed,
  but can be satisfied by an artifact-stage-only push) are also worth
  revisiting in that plan.
