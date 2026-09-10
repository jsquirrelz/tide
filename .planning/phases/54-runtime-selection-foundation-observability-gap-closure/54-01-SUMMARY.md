---
phase: 54-runtime-selection-foundation-observability-gap-closure
plan: 01
subsystem: api
tags: [crd, kubebuilder-enum, vendor-resolution, envtest, dispatch, manager-startup]

# Dependency graph
requires: []
provides:
  - "SubagentConfig.Vendor / LevelConfig.Vendor CRD fields with kubebuilder Enum admission (anthropic|openai|amazon|google|xai)"
  - "pkg/dispatch vendor registry (IsRecognizedVendor/IsEnabledVendor/ValidateVendor) — D-05 tier 3 resolution-time gate"
  - "resolveVendor three-tier precedence resolver + ResolveProvider.Vendor now resolves through the chain instead of a hardcoded literal"
  - "ProviderDefaults.PerLevelVendors + VerifyDefaults.Vendor chart-tier carriers"
  - "cmd/manager fail-closed startup validation of chart-supplied vendor values (D-05 tier 2)"
affects: [54-02, 54-03, 54-04, 54-05, 65-multi-provider-cli-deprecation]

# Tech tracking
tech-stack:
  added: []
  patterns:
    - "Compiled two-tier vendor registry (recognized vs enabled) mirroring verifyLevelKeys' closed-set map[string]bool shape"
    - "resolveVendor structural mirror of resolveImage, with the ONE divergence being a compiled fallback literal instead of empty-string config-error surfacing"

key-files:
  created:
    - pkg/dispatch/vendor_registry.go
    - pkg/dispatch/vendor_registry_test.go
    - internal/controller/project_vendor_cel_test.go
  modified:
    - api/v1alpha3/project_types.go
    - config/crd/bases/tideproject.k8s_projects.yaml
    - charts/tide-crds/templates/project-crd.yaml
    - pkg/dispatch/provider.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/dispatch_helpers_test.go
    - cmd/manager/env.go
    - cmd/manager/env_test.go
    - cmd/manager/main.go

key-decisions:
  - "ValidateVendor fails closed on recognized-but-not-enabled values too (not just unrecognized) — a chart default of an as-yet-disabled vendor (e.g. openai before Phase 65) exits the manager at startup rather than silently parking every dispatch at that level."
  - "PerLevelVendors uses the D-02 flat-anthropic-fallback shape (unlike Models, which differs by level) since Vendor had no prior default to preserve beyond 'anthropic everywhere'."

requirements-completed: [MIG-03]

# Metrics
duration: 55min
completed: 2026-07-22
---

# Phase 54 Plan 01: Runtime Selection Foundation Summary

**Vendor axis added as the sixth precedence-chain resolver — CRD enum schema, compiled recognized/enabled registry, `resolveVendor` mirroring `resolveImage`, and fail-closed manager startup validation, replacing `ResolveProvider`'s `Vendor: "anthropic"` hardcode.**

## Performance

- **Duration:** 55 min
- **Started:** 2026-07-21T23:15:00Z (approx.)
- **Completed:** 2026-07-22T00:09:51Z
- **Tasks:** 3 (Task 2 executed TDD: RED test commit → GREEN implementation commit)
- **Files modified:** 10 (3 created, 7 modified) across 4 task commits

## Accomplishments
- `SubagentConfig.Vendor` and `LevelConfig.Vendor` CRD fields ship with a `kubebuilder:validation:Enum` admission gate (D-05 tier 1); the stale `LevelConfig.Image` "schema-present-but-not-enforced" doc comment (dead since v1.0.1 Phase 13) is corrected in the same edit.
- `pkg/dispatch/vendor_registry.go` provides the D-05 tier-3 compiled registry: `recognizedVendors` (5 entities) vs `enabledVendors` (anthropic only), with `ValidateVendor` producing a mechanically-fixable error string mirroring `ParseVerifyLevelDefaults`.
- `pkg/dispatch/provider.go`'s `ProviderSpec.Vendor` doc comment no longer lists "langgraph" as a canonical vendor value — framework/runtime selection is explicitly the resolved image, an orthogonal axis (D-01/D-03).
- `resolveVendor` (structural copy of `resolveImage`) resolves `Levels.<level>.Vendor → Spec.Subagent.Vendor → helmDefaults.PerLevelVendors[key] → "anthropic"`; `ResolveProvider`'s `Vendor: "anthropic"` literal is gone — replaced with `Vendor: resolveVendor(...)`. Existing Projects resolve byte-identically since every tier defaults to `"anthropic"`.
- `cmd/manager/env.go`'s `resolvePerLevelVendors()` reads the four `TIDE_DEFAULT_VENDOR_*` env vars (flat `"anthropic"` fallback per D-02); `cmd/manager/main.go` reads `TIDE_VERIFIER_VENDOR` into `VerifyDefaults.Vendor` and fails closed (`os.Exit(1)`) via `pkgdispatch.ValidateVendor` on any chart-supplied per-level default or verifier vendor that the registry does not enable (D-05 tier 2 / T-54-02).

## Task Commits

Each task was committed atomically:

1. **Task 1: CRD Vendor fields + CEL enum + vendor registry + doc corrections** - `0aeefa38` (feat)
2. **Task 2: resolveVendor precedence walk + ResolveProvider hardcode replacement** - `4496fc52` (test, RED) → `3fdb56bd` (feat, GREEN)
3. **Task 3: Manager env wiring + fail-closed startup validation** - `91181606` (feat)

**Plan metadata:** committed with this SUMMARY (worktree mode — orchestrator merges + tags the metadata commit).

_Task 2 is a TDD task: RED (`4496fc52`, compile-failing tests referencing not-yet-existing `resolveVendor`/`PerLevelVendors`) → GREEN (`3fdb56bd`, implementation, all 11 new tests + full pre-existing `internal/controller` envtest suite green)._

## Files Created/Modified
- `pkg/dispatch/vendor_registry.go` - Compiled `recognizedVendors`/`enabledVendors` registry + `IsRecognizedVendor`/`IsEnabledVendor`/`ValidateVendor`
- `pkg/dispatch/vendor_registry_test.go` - Registry unit tests (anthropic enabled, openai/amazon/google/xai recognized-not-enabled, langgraph/empty-string not recognized)
- `internal/controller/project_vendor_cel_test.go` - envtest admission proof (unrecognized rejected at both subagent- and level-tier, recognized-but-not-enabled admitted, unset admitted)
- `api/v1alpha3/project_types.go` - `SubagentConfig.Vendor` + `LevelConfig.Vendor` fields; `LevelConfig.Image` doc-comment correction
- `config/crd/bases/tideproject.k8s_projects.yaml` + `charts/tide-crds/templates/project-crd.yaml` - regenerated (`make manifests generate` + `make helm`, zero-diff on re-run)
- `pkg/dispatch/provider.go` - `ProviderSpec.Vendor` doc comment corrected (5 recognized entities, no "langgraph")
- `internal/controller/dispatch_helpers.go` - `resolveVendor` function; `ProviderDefaults.PerLevelVendors`; `VerifyDefaults.Vendor`; `ResolveProvider` hardcode replaced
- `internal/controller/dispatch_helpers_test.go` - 7 `TestResolveVendor_*` + `TestResolveProvider_VendorResolvesThroughChain`
- `cmd/manager/env.go` - `resolvePerLevelVendors()`; wired into `tideHelmProviderDefaults`
- `cmd/manager/env_test.go` - `TestResolvePerLevelVendors_Defaults` + `_EnvOverride`
- `cmd/manager/main.go` - `TIDE_VERIFIER_VENDOR` read; fail-closed `ValidateVendor` loop over per-level defaults + verifier vendor; `verifyDefaults.Vendor` wired at the single construction site

## Decisions Made
- **ValidateVendor gates on "enabled," not just "recognized," at manager startup.** D-05 tier 2's text says "exits on an unrecognized vendor," but Task 3 explicitly directs calling the same `ValidateVendor` used for tier 3's dispatch-time gate. A chart default of a not-yet-enabled vendor (e.g. an operator sets `TIDE_DEFAULT_VENDOR_TASK=openai` before Phase 65) now fails the manager at boot rather than silently parking every Task-level dispatch — consistent with "fail-closed is worse-case-safe" and the Phase-53 config-parsing precedent this mirrors. Per-CRD Vendor values (D-06's benign-park path) are unaffected — that gate is resolution-time, per dispatching CR, and lands in plan 54-03.
- **`PerLevelVendors` defaults flat to `"anthropic"` at every level** (mirroring D-02's byte-identical-resolution requirement), unlike `Models`, which differs per level by design (opus for milestone, haiku for task). Vendor never had a prior default to preserve beyond "anthropic everywhere."

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 3 - Blocking] `strings` import added to cmd/manager/main.go**
- **Found during:** Task 3 implementation
- **Issue:** The fail-closed validation loop needed `strings.ToUpper(level)` to build the `TIDE_DEFAULT_VENDOR_<LEVEL>` env-var name in the error message; `strings` was not yet imported.
- **Fix:** Added `"strings"` to the import block.
- **Files modified:** cmd/manager/main.go
- **Verification:** `go build ./cmd/manager/...` clean.
- **Committed in:** `91181606` (Task 3 commit)

**2. [Rule 1 - Bug] `vendor_registry.go` line-length lint violation**
- **Found during:** Task 3's `make lint` acceptance-criteria run
- **Issue:** `ValidateVendor`'s recognized-but-not-enabled error string exceeded golangci-lint's 120-char `lll` limit (145 chars).
- **Fix:** Wrapped the string literal across two lines with Go string concatenation.
- **Files modified:** pkg/dispatch/vendor_registry.go
- **Verification:** `make lint` → 0 issues; `go test ./pkg/dispatch/... -run TestVendorRegistry -v` still green after the wrap.
- **Committed in:** `91181606` (Task 3 commit, since the fix was discovered during Task 3's lint gate)

**3. [Rule 3 - Blocking, out-of-scope pre-existing failure, NOT fixed] `cmd/tide-demo-init` embed pattern**
- **Found during:** Task 1's initial `go build ./...` sanity check
- **Issue:** `cmd/tide-demo-init/main.go:112` fails with `pattern all:fixture: no matching files found` — the gitignored fixture directory `//go:embed all:fixture` requires is materialized by `make demo-fixture` (`go generate ./cmd/tide-demo-init/...`), a step the plan's task list never runs.
- **Fix:** NOT modified — confirmed pre-existing via `git stash` (fails identically on the unmodified worktree base). Ran `make demo-fixture` locally to unblock full-repo build/lint verification for this plan's own gates; did not commit any fixture output (it is gitignored, confirmed via clean `git status` after generation).
- **Scope:** Out of this plan's `files_modified` list; no fix committed. Left for a future `make lint`/CI-wiring plan if it recurs as friction.

---

**Total deviations:** 3 (1 blocking import fix, 1 lint-length fix, 1 out-of-scope pre-existing issue confirmed-but-not-fixed)
**Impact on plan:** Both fixes were necessary for the plan's own build/lint gates to pass; no scope creep into vendor-capabilities re-keying (correctly deferred to plan 54-03) or verifier-vendor consumption (deferred to plan 54-03's `resolveVerifierVendor`).

## Issues Encountered
- The plan's literal Task 1 verify command `go test ./internal/controller/... -run TestProjectVendorCEL -v` does not match any Go test function (the suite is Ginkgo-based; the actual entry point is `TestControllers` in `suite_test.go`) — it runs 0 tests and passes vacuously. Verified for real via `-ginkgo.label-filter='vendor-cel'` against the envtest suite instead (4/4 specs passed), consistent with how the codebase's other envtest-backed admission tests (`verification_immutability_test.go`, `billing_halt_regression_test.go`) are actually invoked.
- `KUBEBUILDER_ASSETS` required `bin/setup-envtest use 1.36` (not 1.33 as initially guessed) — resolved by running `make setup-envtest` first, matching the Makefile's computed `ENVTEST_K8S_VERSION`.

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness
- Plan 54-02 (LangGraph verifier native-span instrumentation) and plan 54-03 (re-key `SelfInstruments`/three inline `Vendor: "langgraph"` sites off image, add `resolveVerifierVendor`) both depend on this plan's registry + resolver landing first — `vendor_capabilities.go` was deliberately left untouched here per the plan's file scope.
- `VerifyDefaults.Vendor` and `ProviderDefaults.PerLevelVendors` are wired end-to-end (chart env → manager → Deps structs) but have no consumer yet outside `ResolveProvider`; `resolveVerifierVendor` (54-03) is the first caller of `VerifyDefaults.Vendor`.
- No blockers. `go test ./internal/controller/... ./pkg/dispatch/... ./cmd/manager/...` green, `make manifests generate` zero-diff, `make lint` 0 issues.

---
*Phase: 54-runtime-selection-foundation-observability-gap-closure*
*Completed: 2026-07-22*

## Self-Check: PASSED

All created files confirmed present (`pkg/dispatch/vendor_registry.go`, `pkg/dispatch/vendor_registry_test.go`, `internal/controller/project_vendor_cel_test.go`, this SUMMARY). All 5 commit hashes (`0aeefa38`, `4496fc52`, `3fdb56bd`, `91181606`, `31b78dbc`) confirmed present in `git log --oneline --all`.
