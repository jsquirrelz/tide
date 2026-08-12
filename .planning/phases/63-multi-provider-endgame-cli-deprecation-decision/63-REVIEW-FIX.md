---
phase: 63-multi-provider-endgame-cli-deprecation-decision
fixed_at: 2026-08-12T23:59:00Z
review_path: .planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-REVIEW.md
iteration: 1
findings_in_scope: 9
fixed: 8
skipped: 0
status: all_fixed
---

# Phase 63: Code Review Fix Report

**Fixed at:** 2026-08-12T23:59:00Z
**Source review:** .planning/phases/63-multi-provider-endgame-cli-deprecation-decision/63-REVIEW.md
**Iteration:** 1

**Summary:**
- Findings in scope: 9 (4 Warning, 5 Info)
- Fixed: 8 (WR-04 tracked per its own "no code change required now" — counted here as fixed-by-tracking)
- Skipped: 0

**Verification after fixes:** `go build ./...` clean; full test runs green for
`internal/controller` (incl. envtest), `internal/credproxy`,
`internal/dispatch/podjob`, `pkg/dispatch`, `internal/pricing`;
`make test-langgraph-verifier` 389 passed; `make lint` 0 issues;
`make verify-chart-reproducible` OK (chart source touched by WR-03).

## Fixed Issues

### WR-01: D-06 explicit-model gate extended to the verifier/panel/filter/tournament dispatch chain

**Files modified:** `internal/controller/dispatch_helpers.go`, `internal/controller/unsupported_vendor.go`, `internal/controller/unsupported_vendor_test.go`, `internal/controller/task_controller.go`, `internal/controller/plan_controller.go`, `internal/controller/level_verify.go`, `internal/controller/tournament.go`
**Commit:** 0bf81150
**Applied fix:** RED-first (behavioral RED recorded against a bug-preserving first cut). New `checkVerifierVendorOverrideRequiresModel` / `checkVerifierSeatVendorRequiresModel` + `verifierVendorDispatchGate` / `verifierSeatVendorGate` wired into all six verifier-chain sites. A chart `TIDE_VERIFIER_VENDOR=openai` with no verifier model now parks with the same `ConditionUnsupportedVendor` + `ReasonVendorOverrideRequiresModel` park-not-fail pattern as the 5 primary sites — never dispatches `openai:claude-*`. Panel/tournament seats gate per-seat with borrowed-vs-explicit model provenance.

### WR-02: `thinking_budget` translated to ChatAnthropic's `thinking` object

**Files modified:** `cmd/tide-langgraph-verifier/verifier/params.py`, `cmd/tide-langgraph-verifier/verifier/tests/test_params.py`
**Commit:** 038c351c
**Applied fix:** RED-first (pre-fix run showed the exact langchain-core "transferred to model_kwargs" shunt the review predicted, verified live against pinned langchain-anthropic 1.4.8). `validate_provider_params` now returns `thinking={"type":"enabled","budget_tokens":N}`; OpenAI rejection unchanged (allowlist scoping). New constructor-contract tests for BOTH vendors splat validated params into `init_chat_model` with warnings-as-errors and assert `model_kwargs == {}` — the test that would have caught the kwarg-shape break. `top_k` verified to be a real ChatAnthropic field (no change needed).

### WR-03: coherent chart-tier vendor+model pairs admitted through D-06 (fix shape (a))

**Files modified:** `internal/controller/dispatch_helpers.go`, `internal/controller/dispatch_helpers_test.go`, `hack/helm/tide-values.yaml`, `charts/tide/values.yaml`
**Commit:** b012fb28
**Applied fix:** RED-first. The chart model tier now satisfies D-06 when the model is a known model of the resolved vendor's compiled price table (`internal/pricing` exact or `-YYYYMMDD` dated-alias hit — never prefix guessing; fail-closed on unknown ids). The incoherent split (non-default vendor riding the baked Claude chart model) still parks. Verifier chain inherits the admission via the shared walk. values.yaml's D-06 example documents the pairing rule, including the "defaults.vendor alone parks every level" footgun. Extended the existing D-06 test table (coherent pair, dated alias, unknown-model fail-closed).

### IN-01: dead legacy allowlist duplicate deleted

**Files modified:** `internal/credproxy/server.go`, `internal/credproxy/server_test.go`, `internal/credproxy/providers.go`
**Commits:** ae3bde5f, cde007cc
**Applied fix:** Deleted `allowedRoutes` + `(*Proxy).isAllowedRoute` (no production caller); repointed the three tests at `isAllowedForRoute(anthropicRoute, ...)` — the one production path, killing the drift risk. Follow-up cde007cc hoisted `/v1/messages` to `anthropicMessagesPath` (goconst fired once the package-level var stopped absorbing the literal).

### IN-02: billing-latch scope comments corrected

**Files modified:** `internal/credproxy/server.go`
**Commit:** ae3bde5f
**Applied fix:** Both comments now state the `billingHalted` latch is per-credproxy-process (one sidecar per Task pod, cross-ROUTE not cross-pod) and that the project-wide `BillingHalt` condition is the controller's separate mechanism (billing_halt.go).

### IN-03: envelope_out golden's parity-only role documented

**Files modified:** `pkg/dispatch/testdata/README.md` (new)
**Commit:** fbbf966f
**Applied fix:** README documents all four goldens and pins that `envelope_out_golden.json` is a read-only field-parity fixture (exitCode 1, no `childCount` — inert only because `IsEnvelopeComplete` short-circuits), steering completeness testing to a distinct golden. Claims verified against the fixture content.

### IN-05: OpenAI no-env-fallback invariant pinned at the jobspec env block

**Files modified:** `internal/dispatch/podjob/jobspec.go`
**Commit:** fbbf966f
**Applied fix:** Comment on the subagent env block pins the load-bearing asymmetry: anthropic-only token env fallbacks; the OpenAI path hard-depends on a non-empty envelope `signedToken` (plan-63-10 fix) — an empty-token path breaks only OpenAI, invisibly.

### WR-04 + IN-04: tracked, no code change (by design)

**Files modified:** `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md`
**Commit:** b5f81e8a
**Applied fix:** WR-04 restates the recorded D-12/D-15 accepted residuals — per the review's own "no code change required now", the calibration follow-up (widen `openAIQuotaExhaustionCodes` / status check + replay-verify OpenAI price rows on first live incident; weekly `hack/check-pricing-drift-openai.sh` as standing guard) is now tracked in deferred-items.md, which previously had no such entry. IN-04's dormant `tracesynth.go` is recorded as a conscious carry (intentional ADAPT-01 adapter contract; removal candidate if no adapter materializes).

## Skipped Issues

None — all findings were fixed or tracked as their review text directs.

---

_Fixed: 2026-08-12T23:59:00Z_
_Fixer: Claude (gsd-code-fixer)_
_Iteration: 1_
