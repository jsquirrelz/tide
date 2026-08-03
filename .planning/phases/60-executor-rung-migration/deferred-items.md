# Phase 60 — Deferred Items

## Pre-existing, out-of-scope build failure (60-03)

`go build ./...` at the repo root fails on `cmd/tide-demo-init/main.go:112:12: pattern
all:fixture: no matching files found` — a `go:embed all:fixture` directive whose
`fixture/` directory is absent from this worktree checkout. Confirmed pre-existing and
unrelated to plan 60-03's diff:

- `cmd/tide-demo-init/main.go` was last touched by commit `25fce55c` ("fix(15): enable
  anonymous http receive-pack on the demo git server"), unrelated to Phase 60.
- Plan 60-03 touches only `internal/subagent/common/{prompt_templates.go,templates/system_shadow_executor.tmpl}`
  and `internal/systemloop/{evaluator_prompt.go,evaluator_prompt_test.go}`.
- Scoped build (`go build ./internal/... ./api/... ./pkg/...`) succeeds cleanly (exit 0),
  satisfying this plan's own task-level `go build ./internal/...` verification.

Not fixed per the executor's scope boundary (out-of-scope discovery, pre-existing in an
unrelated file). Left for the phase's overall `<verification>` step or a future plan to
address if it blocks a full `go build ./...` gate.

## Pre-existing envtest infra gap (60-03)

`go test ./internal/systemloop/...` (the Ginkgo `TestSystemloop` suite, distinct from the
plain `go test` `TestRenderExecutorShadowFloorPrompt` this plan adds) fails its
`BeforeSuite` with `fork/exec /usr/local/kubebuilder/bin/etcd: no such file or directory`
— the envtest binary bundle is not installed in this sandbox/worktree. Confirmed
unrelated to plan 60-03's diff (the plain, non-Ginkgo
`TestRenderExecutorShadowFloorPrompt` this plan adds passes standalone via
`go test ./internal/systemloop/... -run TestRenderExecutorShadowFloorPrompt`). Not
fixed — installing envtest binaries is an environment-provisioning concern outside this
plan's file scope.
