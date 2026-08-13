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
