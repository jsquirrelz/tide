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
