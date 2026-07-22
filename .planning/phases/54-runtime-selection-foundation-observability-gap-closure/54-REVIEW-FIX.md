---
phase: 54-runtime-selection-foundation-observability-gap-closure
fixed_at: 2026-07-22T04:42:00Z
review_path: .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-REVIEW.md
iteration: 1
findings_in_scope: 4
fixed: 4
skipped: 0
status: all_fixed
---

# Phase 54: Code Review Fix Report

**Fixed at:** 2026-07-22T04:42:00Z
**Source review:** .planning/phases/54-runtime-selection-foundation-observability-gap-closure/54-REVIEW.md
**Iteration:** 1

**Summary:**
- Findings in scope (critical + warning): 4
- Fixed: 4
- Skipped: 0
- Deferred (Info tier, out of scope per fix_context): IN-01, IN-02, IN-03

## Fixed Issues

### CR-01: `vendorGateCheck`'s recover-path `Status().Patch` is a structural no-op

**Files modified:** `internal/controller/unsupported_vendor.go`, `internal/controller/unsupported_vendor_test.go`
**Commit:** `679edc16`
**Applied fix:** Moved the `before := obj.DeepCopyObject()` snapshot to occur BEFORE calling `clearUnsupportedVendorCondition` (which mutates `obj.Status.Conditions` as an `if`-condition side effect), mirroring the set branch's existing shape. Previously the snapshot was taken after the mutation, so `client.MergeFrom(before)` computed an empty diff and `Status().Patch` sent a no-op — the condition never actually cleared past the in-memory object. Added `TestVendorGateCheck_ClearPath_PersistsThroughRealPatch`, a fake-client regression test that routes through the real `Status().Patch` path and re-`Get`s the object. Verified the new test fails on pre-fix code (`UnsupportedVendor` stuck at `True`) and passes post-fix.

### WR-01: `Recorder` field never wired to a real `EventRecorder` at 5 of 8 dispatch chokepoints

**Files modified:** `cmd/manager/main.go`, `cmd/manager/wiring_test.go`
**Commit:** `10d94da2` (wiring), `e3ff724c` (staticcheck SA1019 nolint follow-up)
**Applied fix:** Built one shared `dispatchRecorder` via `mgr.GetEventRecorderFor("tide-manager")` in `main.go` and assigned it onto both `PlannerReconcilerDeps.Recorder` and `TaskReconcilerDeps.Recorder` at construction time — closing all 5 previously-dark chokepoints (Plan planner/verifier dispatch, Task executor/verifier dispatch, shared Phase/Milestone/Project level-verify dispatch) in one construction site, per the review's option (a). Added `TestDispatchRecorderWired`, a text-assertion regression test guarding both the `GetEventRecorderFor` call and both `Recorder: dispatchRecorder,` assignments in `main.go`.

### WR-02: EVALUATOR span reports the executor's vendor/model instead of the verifier's own resolved vendor/model

**Files modified:** `internal/controller/span_emission.go`, `internal/controller/span_emission_unit_test.go`, `internal/controller/task_controller.go`, `internal/controller/plan_controller.go`, `internal/controller/level_verify.go`
**Commit:** `07d50053`
**Applied fix:** Threaded `VerifyDefaults` into `synthesizeEvaluatorSpan` (and the shared `emitLevelEvaluatorSpan`) and switched the span's `llm.provider`/`llm.model_name` attribute resolution from `ResolveProvider` (the executor's own resolver) to `resolveVerifierVendor`/`resolveVerifierModel` — matching every other verifier dispatch site's existing resolution. Updated the three call sites (Task, Plan, level-verify) to pass their `Deps.VerifyDefaults`. Added `TestSynthesizeEvaluatorSpanUsesVerifierOwnVendorModel`, asserting the span reports the verifier's own vendor/model even when `VerifyDefaults.Vendor`/`.Model` diverge from the executor's `Subagent.Model`.

### WR-03: `tracing.py`'s redacting exporter only sanitizes `str`-typed attributes; list/tuple values pass through unredacted

**Files modified:** `cmd/tide-langgraph-verifier/verifier/tracing.py`, `cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py`
**Commit:** `cf2fbb11`
**Applied fix:** Added `_sanitize_value`, applied recursively in `_sanitize_span` so every `str` element of a `list`/`tuple`-valued span attribute is redact-truncated individually, preserving the original container type; non-`str` scalars and non-`str` sequence elements pass through unchanged (fail-toward-redaction: no attribute value shape silently bypasses the sanitizer anymore). No golden-fixture or Go-consumer change was needed — `redact.redact_truncate` itself is untouched, and this is a Python-only attribute-shape gap (the Go reporter path avoids this class of gap structurally by walking explicit typed fields). Added `test_export_redacts_list_and_tuple_valued_attributes`. Verified the new test fails on pre-fix code (secret pattern survives unredacted in a list element) and passes post-fix.

## Skipped Issues

None — all 4 in-scope findings (CR-01, WR-01, WR-02, WR-03) were fixed cleanly against the current code state.

## Deferred (Out of Scope)

Per the fix task's explicit scope (`critical_warning`), the 3 Info findings were left unfixed and recorded in `54-REVIEW.md` as `Deferred`:

- **IN-01** — vendor gate positioned after `PlannerPool.Acquire()` at 4 planner dispatch sites (not a correctness bug — `defer Release()` prevents any slot leak — but inconsistent with the codebase's documented "before Acquire" discipline).
- **IN-02** — `ValidateVendor`'s error message hardcodes the enabled-vendor set as a string literal instead of deriving it from `enabledVendors`.
- **IN-03** — stale doc comment on `synthesizeEvaluatorSpan` claiming "no live call site exists yet" (three live call sites exist).

## Verification

All commands below were run against the fix worktree before merge and confirmed green:

- `go build ./internal/... ./pkg/... ./cmd/manager/...` — clean (the repo-wide `go build ./...` failure at `cmd/tide-demo-init/main.go:112` — `pattern all:fixture: no matching files found` — is a pre-existing, unrelated worktree-environment artifact: the `fixture/` directory is untracked/generated content absent from a fresh `git worktree add` checkout, confirmed identical on `main` pre-fix and unrelated to any file this pass touched)
- `go test ./internal/controller/ -run 'TestVerifierInFlightCount|TestControllers' -count=1 -short` (envtest, `KUBEBUILDER_ASSETS` pointed at `bin/k8s/1.36.2-darwin-amd64`) — PASS
- `go test ./pkg/dispatch/... ./internal/reporter/... ./cmd/manager/... -count=1` — PASS
- `make test-langgraph-verifier` — 94 passed
- `./bin/golangci-lint run ./...` — 0 issues (same pre-existing `cmd/tide-demo-init` typecheck error as above, unrelated to this pass)

---

_Fixed: 2026-07-22T04:42:00Z_
_Fixer: Claude (gsd-code-fixer)_
_Iteration: 1_
