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

## From Plan 57-07

- **`golangci-lint run ./internal/controller/...` reports one `goconst`
  finding**: `span_emission.go:206:10: string \`planner\` has 3 occurrences,
  make it a constant`. Verified pre-existing at commit `d22ff49d` (before
  any 57-07 work) via `git show d22ff49d:internal/controller/{dispatch_helpers,span_emission}.go`
  — dispatch_helpers.go already carried 2 code-level `"planner"` literals
  and span_emission.go 1, totaling 3, matching the finding exactly. Plan
  57-07 Task 2 added a 4th literal (`task_controller.go`'s
  `envIn.Role = "planner"`) but golangci-lint's reported count/location is
  byte-identical before and after (verified via `git stash`), so goconst is
  not counting the new occurrence toward this finding. Not fixed here —
  pre-existing, out of scope, and not worsened by this plan's changes.
