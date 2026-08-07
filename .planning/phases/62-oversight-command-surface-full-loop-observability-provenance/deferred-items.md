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

## 62-03

- **`make verify-no-legacy-api-refs` fails on `cmd/tide-langgraph-verifier/verifier/tests/test_envelope.py:56,60`**
  — both lines are Python test fixtures deliberately exercising a REJECTED legacy
  `v1alpha2`/`v1alpha1` apiVersion (`envelope_in_dict(apiVersion="dispatch.tideproject.k8s/v1alpha2")`,
  asserting `EnvelopeError` on it). Pre-existing (confirmed via `git log` — the file was last
  touched by `ba66d7e7`/`98c7ce51`/`ac1ec2da`, all pre-Phase-62 commits; this plan's `<files>`
  never lists it). `make lint` and `make verify-rbac-marker-discipline` both exit 0. Not
  fixed — the test file is out of this plan's scope (LoopPolicy/VerifyContext/VerificationSpec
  removal), and the flagged lines are intentionally-legacy fixture literals, not a real schema
  drift this plan introduced.

## debug13b boundary-push load-race — 4th occurrence (Wave 1 post-merge gate, 2026-08-06)
`project_boundary_push_test.go:685` Test 9 timed out under full-suite CPU contention during the
Phase 62 Wave 1 post-merge gate; all 9 debug13b specs pass in isolation immediately after
(`--ginkgo.label-filter=debug13b` → ok, 14.9s). Wave 1 diff touches zero boundary-push code
(api/v1alpha3 markers + pkg/dag + internal/budget + pkg/otelai only). Same `layer-a-envtest-flakes-pr9`
class tracked in Phase 61 deferred-items.

## debug13b boundary-push load-race — 5th occurrence (62-03 Task 3 full-suite verify, 2026-08-06)
`project_boundary_push_test.go:685` Test 9 timed out again — `go test ./internal/controller/...
-count=1` (350 specs, 160.9s) reported 349/350 passed, the sole failure this same debug13b Test 9.
git-archaeologied per CLAUDE.md's dismissal-is-a-claim rule: `git log -1 -- project_boundary_push_test.go
project_boundary_push.go` → last touched by Phase-41 commit `7e864173`, and `git diff --name-only
28aa1a35..HEAD` plus `git status --short` confirm 62-03's entire diff (LoopPolicy/VerifyContext/
VerificationSpec removal + CRD/chart regen) never touches boundary-push code. Re-ran isolated
(`--ginkgo.label-filter=debug13b`) → ok, 14.6s, all 9 specs green. Same CPU-contention class, 5th
occurrence.
