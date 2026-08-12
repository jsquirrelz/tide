---
phase: 63-multi-provider-endgame-cli-deprecation-decision
reviewed: 2026-08-12T22:22:14Z
depth: standard
files_reviewed: 40
files_reviewed_list:
  - internal/credproxy/providers.go
  - internal/credproxy/server.go
  - internal/credproxy/billing_openai.go
  - cmd/credproxy/main.go
  - internal/reporter/materialize.go
  - internal/reporter/tracesynth.go
  - cmd/tide-reporter/main.go
  - pkg/dispatch/envelope.go
  - pkg/dispatch/childcrd.go
  - pkg/dispatch/provider.go
  - pkg/dispatch/vendor_registry.go
  - pkg/dispatch/pricing.go
  - pkg/dispatch/testdata/envelope_in_golden.json
  - pkg/dispatch/testdata/envelope_out_golden.json
  - internal/pricing/pricing.go
  - internal/controller/pricing_fallback.go
  - internal/controller/dispatch_helpers.go
  - internal/controller/unsupported_vendor.go
  - internal/controller/task_controller.go
  - internal/controller/artifact_push.go
  - internal/dispatch/podjob/jobspec.go
  - internal/subagent/common/stream_reader.go
  - tools/analyzers/providerfirewall/analyzer.go
  - cmd/manager/main.go
  - cmd/tide-langgraph-verifier/verifier/__main__.py
  - cmd/tide-langgraph-verifier/verifier/agent.py
  - cmd/tide-langgraph-verifier/verifier/params.py
  - cmd/tide-langgraph-verifier/verifier/envelope.py
  - cmd/tide-langgraph-verifier/verifier/childcrd.py
  - cmd/tide-langgraph-verifier/verifier/reduce_prompt.py
  - cmd/tide-langgraph-verifier/verifier/planner_prompt.py
  - cmd/tide-langgraph-verifier/verifier/tools.py
  - cmd/tide-langgraph-verifier/requirements.in
  - cmd/tide-langgraph-verifier/requirements.txt
  - hack/check-pricing-drift-openai.sh
  - hack/check-pricing-drift.sh
  - charts/tide/values.yaml
  - charts/tide/templates/deployment.yaml
  - hack/helm/tide-values.yaml
  - .github/workflows/release.yaml
findings:
  critical: 0
  warning: 4
  info: 5
  total: 9
status: issues_found
fix_status: all_fixed
fixed_at: 2026-08-12T23:59:00Z
fix:
  fixed: 8
  tracked_no_code_change: 1
  skipped: 0
---

# Phase 63: Code Review Report

**Reviewed:** 2026-08-12T22:22:14Z
**Depth:** standard
**Files Reviewed:** 40 (of 114 in scope; concentrated on the priority surfaces named in the task — credproxy routing/key-injection/billing, reporter PVC writes, D-06 gate wiring, removal completeness, Go↔Python envelope parity, init_chat_model plumbing)
**Status:** issues_found

## Summary

Phase 63's multi-provider work is well-constructed on its highest-risk surfaces. The
credproxy provider route table (`providers.go`/`server.go`) correctly binds
upstream+key+allowlist+billing-classifier together in a single `lookupRoute`, so a
request can never attach the wrong key to the wrong upstream (each reverse proxy's
`Director` closure captures its own route key at construction — no cross-provider
leak). The reporter's new PVC-write paths (inline `Prompt` + `PlanningArtifact`) are
bounded (64 KiB), DNS-1123-name-validated, and traversal-defended at two layers. The
Go↔Python envelope contract stays in lockstep and the goldens carry the new fields.
CLI-runtime removal is complete: no dangling imports, Makefile targets, chart keys, or
release-matrix entries reference the deleted `internal/subagent/anthropic/`,
`cmd/claude-subagent/`, `cmd/tide-spike/`, or `images/claude-subagent/` (only comments
and dogfood/example project prose, which are out of scope). The planner signed-token
ordering fix — the live-observed "Missing credentials" defect for OpenAI — is applied
consistently at all four `BuildPlannerEnvelope` call sites.

No Critical findings. Four Warnings concern fail-closed/robustness gaps at the edges of
the D-06 explicit-model gate and the `provider.params` plumbing, plus two
docs-sourced-but-unvalidated data surfaces (OpenAI pricing rows and the OpenAI
quota-exhaustion classifier) that carry mis-billing risk until a live incident
calibrates them. Info items are duplication/dead-code and a misleading comment.

## Warnings

### WR-01: D-06 explicit-model gate does not cover the verifier / panel / filter / tournament dispatch resolution chain

**File:** `internal/controller/dispatch_helpers.go:848-852` (`resolveVerifierVendor`), `internal/controller/unsupported_vendor.go:222-229`, `internal/controller/task_controller.go:3039-3040`
**Confidence:** medium

`vendorDispatchGate` (which composes the new D-06 `checkVendorOverrideRequiresModel`
check with the D-05 enabled-vendor gate) is wired only into the five PRIMARY dispatch
sites (Milestone/Phase/Plan/Project/Task). Every verifier-tier dispatch
(`dispatchVerifier`, `dispatchVerifyPanel`, `dispatchOneFilterVerifier`,
`tournament.go`) resolves its vendor through the DIFFERENT
`resolveVerifierVendor`/`resolveVerifierModel` chains and calls bare `vendorGateCheck`
(D-05 only). `unsupported_vendor.go:222-229` documents this exclusion as intentional
"out of scope," but the consequence is a real fail-closed hole relative to D-06's stated
goal: if an operator sets `TIDE_VERIFIER_VENDOR=openai` (chart tier) with no
`TIDE_VERIFIER_MODEL`, `resolveVerifierVendor` returns `openai` while
`resolveVerifierModel` falls through to the level executor's Claude model id — the
verifier then dispatches `openai:claude-<...>`, which the LangGraph image's
`init_chat_model` rejects. D-05 passes (openai is enabled), so nothing parks; the Task
loops through repeated doomed verifier Jobs, each producing a fail-closed BLOCKED
verdict, until it exhausts and `VerifyHalted`. This is the exact "burn a doomed dispatch
instead of parking" failure the WR-03 per-seat gate (visible at task_controller.go:3201)
was added to prevent for D-05 — but D-06's model-pairing half never reaches it.

**Fix:** Extend the verifier/seat resolution paths with a D-06-equivalent check, or
gate `resolveVerifierModel`'s fallthrough so a non-default verifier vendor with a
non-matching (executor-borrowed) model parks with the same
`ReasonVendorOverrideRequiresModel` condition. Concretely, before dispatching, when
`resolveVerifierVendor(...) != "anthropic"` assert the resolved model came from a
verifier-tier or explicit tier, not the borrowed executor Claude default:
```go
vendor := resolveVerifierVendor(project, level, chartDefaults, helmDefaults)
if vendor != "anthropic" && chartDefaults.Model == "" &&
   /* no explicit level/project model */ {
    // park with ReasonVendorOverrideRequiresModel, mirroring vendorDispatchGate
}
```

### WR-02: `thinking_budget` (and `top_k`) are allowlisted and forwarded as constructor kwargs `init_chat_model`/ChatAnthropic do not accept under that name

**File:** `cmd/tide-langgraph-verifier/verifier/params.py:36-46`, `cmd/tide-langgraph-verifier/verifier/__main__.py:564-570`
**Confidence:** medium (verify against the pinned `langchain-anthropic==1.4.8` constructor surface)

`params.validate_provider_params` allowlists `thinking_budget` for anthropic, coerces it
to `int`, and `__main__._build_default_model` splats the returned kwargs directly into
`init_chat_model(f"{vendor}:{model}", api_key=..., **kwargs)`. langchain-anthropic
configures extended thinking via a `thinking={"type":"enabled","budget_tokens":N}`
object, not a scalar `thinking_budget=N` constructor argument — so a Project that sets
`provider.params.thinking_budget` will either raise a `TypeError` (caught by main()'s
`except` → `agent-error` fail-closed exit) or get the key shunted into `model_kwargs`
and forwarded to the API as a top-level `thinking_budget` request field the Anthropic
API rejects with a 400. Either way the budget is never applied and every such dispatch
fails closed. `test_params.py:45-48` only asserts the coercion output
(`{"thinking_budget": 1024}`); nothing tests that the kwarg is actually accepted by the
constructor, so the plumbing gap is untested. The historical CLAUDE.md note that these
four params "cannot be plumbed" on the CLI surface is a strong prior here. `top_k` has
the same risk if ChatAnthropic exposes it only via `model_kwargs`.

**Fix:** Either translate `thinking_budget` at the construction site into the shape the
SDK accepts, or drop it from the anthropic allowlist until the translation exists:
```python
# in _build_default_model, after validate_provider_params:
if "thinking_budget" in kwargs:
    kwargs["thinking"] = {"type": "enabled", "budget_tokens": kwargs.pop("thinking_budget")}
```
Add an integration test (or a stubbed init_chat_model contract test) that a
`thinking_budget` param produces a constructible model, not just a validated dict.

### WR-03: a fully-consistent chart-level OpenAI default (`subagent.defaults.vendor=openai` + `subagent.defaults.model=<openai>`) still parks every dispatch under D-06

**File:** `internal/controller/dispatch_helpers.go:584-616` (`checkVendorOverrideRequiresModel`)
**Confidence:** medium

`checkVendorOverrideRequiresModel` counts ONLY the level-model and project-model tiers
as satisfying the explicit-model requirement (`hasExplicitModel` at line 605-606); the
comment at 570-573 states the chart-default tier "NEVER counts here." That is correct
for the anthropic-default-model ambiguity it was written for, but it also means an
operator who configures OpenAI *entirely* at the chart tier — `subagent.defaults.vendor:
openai` together with a matching `subagent.defaults.model: gpt-5.4-mini` — has a
self-consistent, valid configuration that nonetheless parks EVERY dispatch with an
`UnsupportedVendor`/`ReasonVendorOverrideRequiresModel` condition, because the check
cannot see the chart model. OpenAI is effectively unusable as a pure chart default; it
must be set at the project or per-level tier. `values.yaml`'s own D-06 example only shows
the per-level form and never states this as a hard constraint, so an operator will hit a
silent, permanent park with no obvious cause.

**Fix:** Either (a) let the chart *model* tier count when its resolved vendor matches the
resolved model's vendor family, or (b) document explicitly in `values.yaml` that
`subagent.defaults.vendor` must remain `anthropic` and a non-default vendor is only
selectable at the project/level tier. If (a), thread the chart model resolution into
`checkVendorOverrideRequiresModel` so a chart `vendor+model` pair that agrees is admitted.

### WR-04: OpenAI billing-halt classifier and price rows are documentation-guesses with no live calibration — mis-billing risk until a real incident

**File:** `internal/credproxy/billing_openai.go:42-71`, `internal/pricing/pricing.go:186-253`
**Confidence:** low

`isOpenAIQuotaExhaustion` only classifies quota exhaustion on HTTP 429 with
`error.type == "insufficient_quota"` or one of four documented `error.code` values
(`credit_balance_exhausted`, `organization_spend_limit_exceeded`, …). The code comment
concedes these are "sourced from documentation pending a first live incident." If OpenAI
surfaces genuine quota exhaustion under a status other than 429 (some org-level hard
blocks return 403), or under a `type`/`code` outside the set, the credproxy latch never
trips for OpenAI and the reconciler backstop + budget cap are the only guard against a
retry storm burning real spend. Separately, every OpenAI price row (`pricing.go:186-253`)
is docs-transcribed 2026-08-08 with no console-verified replay (D-15 acknowledged), so
`EstimatedCostCents`/`CacheSavingsCents` for OpenAI dispatches are unverified against
real invoices. Fail-closed posture is correct (a false-positive halt is worse than a
false-negative, and the conservative-tier fallback never under-costs an unknown model),
so this is not a defect per se — but it is a live mis-billing exposure that should be
tracked until the first real OpenAI billing/quota event calibrates both.

**Fix:** No code change required now; ensure the weekly `pricing-drift.yaml` OpenAI job
is actually scheduled and monitored, and add a follow-up task to widen
`openAIQuotaExhaustionCodes`/the status check the first time a real 429/403 quota body is
captured live (mirror how the Anthropic "credit balance" string earned its match).

## Info

### IN-01: dead-in-production duplicate of the anthropic allowlist retained in `server.go`

**File:** `internal/credproxy/server.go:159-189` (`allowedRoutes`, `isAllowedRoute`)
**Confidence:** high

`Handler` now dispatches allow-list checks exclusively through
`isAllowedForRoute`/`route.isAllowed` (`providers.go`), so the legacy package-level
`allowedRoutes` slice and the `(*Proxy).isAllowedRoute` method have no production caller —
only `TestProxy_IsAllowedRoute_*` still exercises them. The anthropic allowlist now
exists in two places (`allowedRoutes` and `anthropicRoute.Allowlist`); a future edit to
one will silently drift the other, and the stale copy is only guarded by tests, not by
runtime behavior. Consider deleting `allowedRoutes`/`isAllowedRoute` (and repointing
those tests at `anthropicRoute`), or add a test asserting the two lists stay equal.

### IN-02: `server.go` billing-halt comment overstates the latch as "project-wide (D-11)"

**File:** `internal/credproxy/server.go:305-310, 383-388`
**Confidence:** high

The `billingHalted` atomic is per-credproxy-process — one sidecar per Task pod — so the
latch's short-circuit is per-pod, not project-wide. The genuinely project-wide behavior
comes from the CONTROLLER setting the `BillingHalt` Project condition after it reads the
halt evidence (a separate mechanism entirely). The comments ("keeps BillingHalt
project-wide regardless of which provider tripped it") read as if the latch itself
propagates across pods, which it does not. Behavior is correct; the comment is
misleading and could send a future reader looking for cross-pod latch sharing that
doesn't exist.

### IN-03: `envelope_out_golden.json` is a read-only field-parity fixture but resembles a completeness fixture

**File:** `pkg/dispatch/testdata/envelope_out_golden.json:5-32`
**Confidence:** medium

The golden carries `childCRDs` (1 entry) with `exitCode: 1` and no `childCount` key. Because
`exitCode != 0`, `IsEnvelopeComplete` short-circuits before the
`len(ChildCRDs)==ChildCount` check, so the missing `childCount` is inert here — but the
Python writer (`write_envelope_out`) always emits `childCount` alongside `childCRDs`, so
this fixture is NOT representative of a real producer document. A future author
extending it to test round-trip completeness would trip over the missing field. A
one-line comment in the fixture directory README, or splitting a distinct
complete-envelope golden, would prevent the confusion.

### IN-04: `tracesynth.go` events.jsonl parser is now fully dormant (no in-tree producer)

**File:** `internal/reporter/tracesynth.go:22-38`
**Confidence:** high

With the CLI runtime removed, no shipped subagent image emits the events.jsonl
stream-json format this parser consumes (LangGraph self-instruments and skips via
`SelfInstruments`; the stub emits none). The file documents this as intentional
retention for a "future non-self-instrumenting Subagent implementation," and
`synthesizeSpans` tolerates a missing file silently, so this is dead-but-intentional
rather than a defect. Flagging only so it is a conscious carry, not an oversight — if no
future adapter is planned, this is a candidate for removal in a later cleanup.

### IN-05: OpenAI has no `OPENAI_API_KEY` env fallback in the subagent container — correct, but asymmetric and undocumented at the jobspec site

**File:** `internal/dispatch/podjob/jobspec.go:600-611`, `cmd/tide-langgraph-verifier/verifier/__main__.py:561-562`
**Confidence:** medium

The subagent container hardcodes `ANTHROPIC_API_KEY`/`ANTHROPIC_AUTH_TOKEN` to the
signed token but sets no `OPENAI_API_KEY`, so the OpenAI path depends ENTIRELY on
`env.raw.get("signedToken")` being populated (the WR-01/plan-63-10 token-ordering fix).
This is correct post-fix and is the reason the token-ordering bug was invisible for
anthropic (the env fallback masked it) but fatal for OpenAI. The asymmetry is load-bearing
and now correct, but the jobspec env block carries no comment noting that OpenAI has no
env fallback and therefore hard-depends on a non-empty envelope `signedToken` — a future
edit that reintroduces an empty-token dispatch path would silently break only OpenAI
again. A one-line comment at jobspec.go:600-611 pinning that invariant would harden it.

---

## Fix Status (2026-08-12, gsd-code-fixer)

All 9 findings dispositioned; every touched-package test, `make lint`, and
`make verify-chart-reproducible` green after fixes.

- **WR-01 FIXED** (`0bf81150`, RED-first): `verifierVendorDispatchGate` /
  `verifierSeatVendorGate` extend D-06 to all six verifier-chain dispatch
  sites (single verifier, verify panel, filter verifier, tournament panel,
  plan-check, level-verify) — a chart `TIDE_VERIFIER_VENDOR=openai` with no
  verifier model now parks with `ReasonVendorOverrideRequiresModel`.
- **WR-02 FIXED** (`038c351c`, RED-first): `validate_provider_params`
  translates `thinking_budget` to ChatAnthropic's
  `thinking={"type":"enabled","budget_tokens":N}` object; new constructor
  contract tests (both vendors, warnings-as-errors, empty-`model_kwargs`
  assert) pin the splat against the pinned langchain constructors.
- **WR-03 FIXED** (`b012fb28`, RED-first, fix shape (a)): the chart-tier
  model satisfies D-06 when it is a known model of the resolved vendor's
  compiled price table (`internal/pricing` exact/dated-alias hit,
  fail-closed on unknown ids); values.yaml documents the pairing rule.
- **WR-04 TRACKED, no code change** (`b5f81e8a`): restates the recorded
  D-12/D-15 accepted residuals; calibration follow-up now tracked in
  `deferred-items.md` (widen `openAIQuotaExhaustionCodes` + replay-verify
  price rows on first live incident; weekly drift job is standing guard).
- **IN-01 FIXED** (`ae3bde5f` + `cde007cc`): dead `allowedRoutes`/
  `isAllowedRoute` deleted; tests repointed at `isAllowedForRoute`
  (anthropicRoute); `/v1/messages` hoisted to `anthropicMessagesPath`.
- **IN-02 FIXED** (`ae3bde5f`): billing-latch comments now state the latch
  is per-credproxy-process; the project-wide condition is the controller's.
- **IN-03 FIXED** (`fbbf966f`): `pkg/dispatch/testdata/README.md` documents
  the parity-only role of `envelope_out_golden.json`.
- **IN-04 CONSCIOUS CARRY** (`b5f81e8a`): dormant `tracesynth.go` retention
  recorded in `deferred-items.md` (intentional ADAPT-01 adapter contract).
- **IN-05 FIXED** (`fbbf966f`): jobspec.go comment pins the
  anthropic-only-env-fallback invariant (OpenAI hard-depends on a non-empty
  envelope `signedToken`).

_Reviewed: 2026-08-12T22:22:14Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
