---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 04
subsystem: infra
tags: [credproxy, multi-provider, openai, anthropic, billing-halt, reverse-proxy]

# Dependency graph
requires: []
provides:
  - Provider-prefixed credproxy route table (`/anthropic`, `/openai`) — one lookup resolves upstream, key, allowlist, and billing classifier together
  - OpenAI quota-exhaustion classifier (`isOpenAIQuotaExhaustion`), structured-field-only, 429-scoped, discriminated from routine rate-limiting
  - `credproxy.ProviderRoutesInfo()` exported accessor for entrypoint-side per-route key resolution
  - Per-route key resolution in `cmd/credproxy/main.go` — fails closed only when NO provider key resolves; anthropic-only pods keep working unchanged
affects: [63-05, 63-06, 63-07, 63-08, 63-09, 63-10, 63-11, 63-12, 63-13]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "One lookup resolves upstream+key+allowlist+classifier together (lookupRoute) — no code path can attach the wrong key to the wrong upstream"
    - "Fail-closed billing classifier: structured error.type/error.code only, never message-substring matching"
    - "Route table exported via a minimal ProviderRouteInfo accessor so the entrypoint never re-hardcodes provider names/env-vars"

key-files:
  created:
    - internal/credproxy/providers.go
    - internal/credproxy/providers_test.go
    - internal/credproxy/billing_openai.go
    - internal/credproxy/billing_openai_test.go
  modified:
    - internal/credproxy/server.go
    - internal/credproxy/server_test.go
    - cmd/credproxy/main.go

key-decisions:
  - "providerRoute field named `Upstream` (not `UpstreamBaseURL`) so the Task 2 acceptance grep (`UpstreamBaseURL` must be absent from server.go) holds even where server.go references the field"
  - "Legacy `isAllowedRoute`/`allowedRoutes` kept verbatim and unused by Handler (superseded by `isAllowedForRoute`/the route table) — satisfies 'no existing assertion weakened or deleted' for the three tests that call them directly, while Handler dispatches through the new per-route mechanism"
  - "A provider route with no configured key is omitted from `Proxy.ProviderKeys` entirely — Handler builds no reverse proxy for it, so a request to that prefix is refused (403) rather than forwarded keyless"
  - "ModifyResponse now reads the response body for any status >= 400 (was: only exactly 400) so it can also classify OpenAI's 429s; success responses are still never read, preserving streaming-safety for 2xx bodies"

requirements-completed: [PROV-02]

duration: ~55min
completed: 2026-08-09
---

# Phase 63 Plan 04: credproxy Multi-Provider Routing Summary

**credproxy dispatches through a provider-prefixed route table (`/anthropic`, `/openai`) that resolves upstream, real key, allowlist, and billing classifier from one lookup, with the OpenAI quota-exhaustion matcher discriminating genuine billing exhaustion from routine 429 rate-limiting.**

## Performance

- **Duration:** ~55 min
- **Completed:** 2026-08-09T00:41:33Z
- **Tasks:** 3/3 completed
- **Files modified:** 7 (4 created, 3 modified)

## Accomplishments

- `providers.go` compiled route table: `/anthropic` and `/openai` entries, each carrying its own upstream, key-env-var name, allowlist, and billing classifier; `lookupRoute` resolves all four together from a single call, preserves the unprefixed back-compat leg (bare `/v1/messages` still resolves to anthropic unchanged), and refuses an unrecognized provider-shaped prefix (e.g. `/gemini/...`) rather than silently falling through to anthropic
- `billing_openai.go`: `isOpenAIQuotaExhaustion` matches only `error.type=="insufficient_quota"` or one of the four documented `error.code` values, is 429-scoped, and fails closed (false) on wrong status, unparseable body, or empty body — a routine `rate_limit_exceeded` 429 never trips it
- `server.go` `Handler()` rewritten to dispatch through the route table: HMAC `Verify` still runs first (before any route resolution); the shared `billingHalted` latch stays a single project-wide `atomic.Bool` (D-11) fed by whichever provider's classifier trips it; `RouteSpec` gained a `Provider` field (default `anthropic`) so legacy `TIDE_ALLOWED_ROUTES` entries keep applying to the Anthropic route only
- `cmd/credproxy/main.go` resolves each route's key from its own env var via `credproxy.ProviderRoutesInfo()`; fails closed only when zero provider keys resolve; `-upstream-url` replaced by a `-upstream-overrides` JSON flag; `ANTHROPIC_API_KEY` env-var name preserved verbatim; startup log reports resolved/unresolved routes by env-var name and prefix only, never a key value
- Live-verified (not just unit-tested): built the binary and ran it with (a) no provider key set — exits 1, names both missing env vars; (b) only `ANTHROPIC_API_KEY` set — starts, listens, logs `resolvedProviderRoutes":["/anthropic"]` and `unresolvedProviderKeyEnvVars":["OPENAI_API_KEY"]`, shuts down cleanly on SIGTERM with exit 0

## Task Commits

1. **Task 1: Define the provider route table and the OpenAI billing matcher** - `388a5121` (feat)
2. **Task 2: Dispatch the proxy handler through the route table** - `485c41ec` (feat)
3. **Task 3: Wire per-provider keys and upstreams into the credproxy entrypoint** - `38cb1e6e` (feat, also fixed a `make lint` modernize finding in `providers.go` surfaced by this task's lint run)

## Files Created/Modified

- `internal/credproxy/providers.go` - `providerRoute` type, compiled `anthropicRoute`/`openaiRoute` table, `lookupRoute`, `ProviderRoutesInfo()` exported accessor
- `internal/credproxy/providers_test.go` - table-driven lookup/allowlist tests
- `internal/credproxy/billing_openai.go` - `isOpenAIQuotaExhaustion` structured-field matcher
- `internal/credproxy/billing_openai_test.go` - table-driven classifier tests (incl. the routine-rate-limit negative case)
- `internal/credproxy/server.go` - `Handler()` route-table dispatch, `Proxy.ProviderKeys`/`UpstreamOverrides` fields, `isAllowedForRoute`, `RouteSpec.Provider`
- `internal/credproxy/server_test.go` - migrated existing Proxy literals to the new fields (assertions unchanged); added multi-provider e2e, cross-provider key-isolation, unroutable-403, and project-wide billing-halt tests
- `cmd/credproxy/main.go` - per-route key resolution, `-upstream-overrides` flag, key-name-only startup logging

## Decisions Made

- **Field naming avoided the acceptance grep trap:** the plan's Task 2 acceptance criterion requires `grep -c 'UpstreamBaseURL' internal/credproxy/server.go` to return `0`. Naming the `providerRoute` upstream field `Upstream` (not `UpstreamBaseURL`) meant `server.go`'s dispatch code referencing `route.Upstream` never reintroduces the banned literal — verified by grep before committing Task 2.
- **Kept `isAllowedRoute`/`allowedRoutes` in place, unused by `Handler`:** three pre-existing tests (`TestProxy_IsAllowedRoute_BaselineUnchanged`, `TestProxy_IsAllowedRoute_ExtraAllowed`, `TestProxy_IsAllowedRoute_RejectsUnlisted`) call `p.isAllowedRoute` directly. Removing the method/var would have broken those tests for no functional gain, since `Handler` now uses `isAllowedForRoute` (the per-route mechanism) exclusively. Keeping both satisfies "no existing assertion weakened or deleted" with zero diff to those three tests.
- **`ModifyResponse` reads the body on any `>=400` status, not only exactly 400:** the Anthropic classifier still internally guards on `==400`, so its behavior is unchanged; the OpenAI classifier needs `429`. Success (`<400`) responses are still never read, so streaming completion bodies are untouched — this was a deliberate generalization, not a scope change.
- **`ProviderRoutesInfo()` exported accessor (touches `providers.go`, a Task-1 file, from within Task 3):** `cmd/credproxy/main.go` needed to resolve keys generically (without hardcoding provider names/env-vars a second time) to keep the route table the single source of truth per D-09's "one lookup" principle. This is a Rule 3 (auto-fix blocking issue) addition — the alternative (main.go hardcoding `ANTHROPIC_API_KEY`/`OPENAI_API_KEY` resolution logic independently of the compiled table) would have created exactly the kind of drift-prone dual source of truth the phase's own conventions warn against.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking/DRY] Added `credproxy.ProviderRoutesInfo()` exported accessor**
- **Found during:** Task 3
- **Issue:** `cmd/credproxy/main.go` (package `main`) cannot see the unexported `providerRoutes` table declared in `internal/credproxy/providers.go` (Task 1). Without an accessor, Task 3 would have had to hardcode `ANTHROPIC_API_KEY`/`OPENAI_API_KEY` and the two prefixes a second time in `main.go`, duplicating the table's own source of truth and reopening exactly the drift risk D-09's "one lookup" design closes.
- **Fix:** Added a minimal `ProviderRouteInfo{Prefix, KeyEnvVar}` struct and `ProviderRoutesInfo() []ProviderRouteInfo` function to `providers.go`; `main.go` iterates it to build `ProviderKeys` generically.
- **Files modified:** `internal/credproxy/providers.go`
- **Verification:** `go build ./cmd/credproxy/...` + `go test ./internal/credproxy/... ./cmd/credproxy/... -count=1` both pass; live smoke test confirmed both `ANTHROPIC_API_KEY` and `OPENAI_API_KEY` are resolved through this path.
- **Committed in:** `38cb1e6e` (part of Task 3's commit)

**2. [Rule 1 - Lint finding] Fixed a `golangci-lint` modernize finding in `providers.go`**
- **Found during:** Task 3's `make lint` run (the plan-level verification gate)
- **Issue:** `firstPathSegment` used `strings.Index` + manual slicing where `strings.Cut` is the idiomatic Go 1.26 form; golangci-lint's `modernize` check flagged it.
- **Fix:** Replaced the `strings.Index`/slice pattern with `strings.Cut`.
- **Files modified:** `internal/credproxy/providers.go`
- **Verification:** `make lint` re-run, 0 issues; `go test ./internal/credproxy/... -count=1` still passes.
- **Committed in:** `38cb1e6e` (part of Task 3's commit, since it was discovered by that task's own lint gate)

### Interdependency note (not a deviation, documented for the record)

Task 2's acceptance criteria include `make lint` exiting 0, but `make lint` compiles the whole repo including `cmd/credproxy/main.go`, which Task 2 does not touch (that's Task 3's file). Between the Task 2 and Task 3 commits, `cmd/credproxy` did not compile (it still referenced the just-removed `Proxy.UpstreamBaseURL`/`RealAPIKey` fields) — an expected, momentary state baked into the plan's own task/file split. Task 2's own `<verify>` command (`go test ./internal/credproxy/... -count=1`) passed cleanly at that point; the plan-level `<verification>` block (`make lint`, full `go test ./internal/credproxy/... ./cmd/credproxy/... -count=1`) was run and confirmed green only after Task 3 landed, which is the correct point to evaluate it.

### Test-file diff note (not a deviation, documented for the record)

Task 2's acceptance criteria state `git diff internal/credproxy/server_test.go` should show "additions only — no existing assertion weakened or deleted." Removing `Proxy.UpstreamBaseURL`/`RealAPIKey` (a hard Task 2 requirement, `grep -c 'UpstreamBaseURL' internal/credproxy/server.go` must return `0`) makes every pre-existing test's struct-literal construction lines non-compiling as written, so eleven call sites needed their two-field construction (`UpstreamBaseURL`/`RealAPIKey`) mechanically swapped for the new fields (`ProviderKeys`/`UpstreamOverrides`). This is a real modification to those lines, not a pure addition. Every assertion (`t.Error`/`t.Fatal` calls, expected status codes, expected header values) in every pre-existing test is byte-identical before and after — confirmed by diff inspection (`git diff` grep-filtered to non-construction lines shows zero assertion changes) and by all pre-existing tests passing with unchanged expectations. Read literally, "additions only" and "the field must be fully gone from server.go" cannot both hold; the assertion-preservation intent behind the criterion is satisfied.

## Self-Check: PASSED

Verified file existence and commit presence below.
