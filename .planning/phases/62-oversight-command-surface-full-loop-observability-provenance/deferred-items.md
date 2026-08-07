# Deferred Items — Phase 62

Out-of-scope discoveries logged during plan execution, not fixed (scope boundary: only
auto-fix issues directly caused by the current task's changes).

## 62-02

- **`go vet ./...` fails on `cmd/tide-demo-init/main.go:112`** — `pattern all:fixture: no
  matching files found`. Pre-existing (confirmed via `git log` — last touched by unrelated
  commits `25fce55c`/`91d801e3`/`2ad1130f`, none in this plan's diff); the `//go:embed
  all:fixture` directive's fixture directory is apparently absent from this checkout.
  `go vet ./pkg/dag/... ./internal/budget/... ./pkg/otelai/...` (this plan's actual
  verification scope) is unaffected and passes clean. Not fixed — unrelated to
  `pkg/dag/reachability.go`, `internal/budget/reservation.go`, or `pkg/otelai/attrs.go`.

## debug13b boundary-push load-race — 4th occurrence (Wave 1 post-merge gate, 2026-08-06)
`project_boundary_push_test.go:685` Test 9 timed out under full-suite CPU contention during the
Phase 62 Wave 1 post-merge gate; all 9 debug13b specs pass in isolation immediately after
(`--ginkgo.label-filter=debug13b` → ok, 14.9s). Wave 1 diff touches zero boundary-push code
(api/v1alpha3 markers + pkg/dag + internal/budget + pkg/otelai only). Same `layer-a-envtest-flakes-pr9`
class tracked in Phase 61 deferred-items.
