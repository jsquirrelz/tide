# Phase 57 — Deferred Items (out-of-scope discoveries)

## From Plan 57-04

- **`go build ./...` fails on `cmd/tide-demo-init` in a fresh worktree**: the
  package's `//go:embed all:fixture` directive requires
  `cmd/tide-demo-init/fixture/`, which is gitignored by design (comment at
  `.gitignore`: "materialized from `examples/tide-demo-fixture/` at build
  time via `go:generate`" / `make demo-fixture`). This is unrelated to any
  file `files_modified` by this plan and pre-dates it (last touched by
  commit `25fce55c`, an unrelated Phase 15 change). Scoped verification for
  this plan used `go build ./internal/... ./pkg/...` (exits 0) instead of
  the full `./...` glob. Not fixed here — out of scope per the executor's
  scope-boundary rule.
- **`go test ./internal/systemloop/...` `TestSystemloop` (the Ginkgo/envtest
  suite entry point) fails in this environment**: `unable to start control
  plane itself ... fork/exec /usr/local/kubebuilder/bin/etcd: no such file
  or directory`. `etcd`/envtest assets are not installed on this worktree's
  host. Pre-existing/environmental, unrelated to this plan's changes — the
  plain `Test*` render functions in the same package (including the new
  `TestRenderShadowFloorPrompt`) run and pass independently of the Ginkgo
  suite bootstrap. Not fixed here.
