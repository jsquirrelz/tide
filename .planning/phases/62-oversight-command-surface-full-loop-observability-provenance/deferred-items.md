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

## 62-13

- **`go vet`-clean but leftover `test/integration/kind/project.yaml` after a full `make
  test-int` run.** `import_resume_test.go:234`'s round-trip fixture writes
  `project.yaml` into the package's own working directory (the `tide import-envelopes`
  CLI's output path) and attempts `defer os.Remove("project.yaml")`, but the file was
  still present after this plan's own `make test-int` run completed 0 failures. Pre-existing
  (confirmed via `git log -- test/integration/kind/import_resume_test.go` — this plan's diff
  is `fixtures_test.go` + the new `oversight_verbs_test.go` only, zero touches to
  `import_resume_test.go`). Not fixed — the stray file was deleted (not committed); the
  cleanup-ordering edge case in a pre-existing test's `defer` is out of this plan's scope.
- **Cosmetic: `[controller-runtime] log.SetLogger(...) was never called` one-time stack-trace
  dump** on `oversight_verbs_test.go`'s first `client.New(...).Create(...)` call per standalone
  `TestOversight*` function. Benign (a K8s API deprecation-warning handler with no configured
  logr sink prints its own call stack once); does not affect correctness or the MAKE_EXIT
  result. Not fixed — `egress_policy_test.go` (the file's own structural precedent) has the
  identical characteristic and leaves it unaddressed for the same reason: a standalone Test
  function must not call `log.SetLogger` in a way that could race Ginkgo's own
  `logf.SetLogger` call in `TestIntegrationKind`'s `BeforeSuite` within the same process.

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
