---
phase: 63-multi-provider-endgame-cli-deprecation-decision
plan: 07
subsystem: infra
tags: [kubernetes, credproxy, multi-provider, secrets, vendor-resolution, billing-halt]

requires:
  - phase: 63-04
    provides: "credproxy provider route table (prefix→upstream/key/allowlist/classifier lookup, D-09), the openai billing-quota classifier, and the shared project-wide billingHalted latch"
provides:
  - "ProviderConfig.SecretRef (v1alpha3, additive) — per-provider Secret name merged into the credproxy sidecar's EnvFrom, deduplicated against the singular ProviderSecretRef"
  - "credproxyEnabled extended to fire on either the singular ref or any per-provider ref"
  - "marshalAllowedRoutes now tags each extra-route row with its owning ProviderConfig.Name so credproxy binds it to exactly one provider's allowlist"
  - "ANTHROPIC_BASE_URL (now /anthropic-suffixed) and OPENAI_BASE_URL both stamped unconditionally on every credproxy-enabled dispatch, no vendor branch in BuildOptions"
  - "checkVendorOverrideRequiresModel — a pure D-06 resolution-time check: a non-default vendor with no explicit model at the level or project tier (chart-default tier never counts) is a violation. CORRECTED: this plan landed the check with zero call sites (a gap, not an intentional scoping); it was wired post-merge via vendorDispatchGate (commits a5c61c83/9c1a493c, see key-decisions and Deviations from Plan) into all five primary dispatch chokepoints, parking on ConditionUnsupportedVendor with the distinct ReasonVendorOverrideRequiresModel reason."
  - "D-11 provider-neutral proof: an OpenAI-origin billing-exhaustion reason stamps the byte-identical ConditionBillingHalt as an Anthropic-origin one"
affects: [63-10, credproxy, subagent-dispatch, dashboard-provider-config]

tech-stack:
  added: []
  patterns:
    - "credproxy env-wiring extraction pattern: buildCredproxyEnvFrom/anyProviderSecretRef mirror the file's existing buildOTLPEnv/buildShadowEnv extraction discipline to keep BuildJobSpec's gocyclo down"
    - "resolution-time D-06 check mirrors vendorGateCheck's park-not-fail SHAPE (a pure function returning ok+message); CORRECTED: shipping it without touching the condition-setting call sites was a gap, not a deliberate scoping choice — closed post-merge by vendorDispatchGate (see key-decisions)"

key-files:
  created: []
  modified:
    - api/v1alpha3/project_types.go
    - config/crd/bases/tideproject.k8s_projects.yaml
    - charts/tide-crds/templates/project-crd.yaml
    - internal/dispatch/podjob/jobspec.go
    - internal/dispatch/podjob/jobspec_test.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/dispatch_helpers_test.go
    - internal/controller/billing_halt_test.go

key-decisions:
  - "CORRECTED post-merge: D-06 check (checkVendorOverrideRequiresModel) was implemented and unit-tested by this plan but landed with ZERO call sites outside its own tests — the wiring gap was NOT plan-permitted scoping; it was caught by the orchestrator's post-merge D-06 coverage check and closed by two follow-up commits (a5c61c83 RED, 9c1a493c GREEN) that add vendorDispatchGate, wired at all five primary dispatch chokepoints (Milestone/Phase/Plan/Task/Project), parking on ConditionUnsupportedVendor with the distinct ReasonVendorOverrideRequiresModel reason. See 'Deviations from Plan' below for the full record."
  - "Chart CRD file is actually charts/tide-crds/templates/project-crd.yaml, not tideproject.k8s_projects.yaml as named in the plan frontmatter — helmify's real output filename; regenerated via make manifests generate && make helm-crds, drift scoped to exactly this file plus config/crd/bases/tideproject.k8s_projects.yaml (which IS the correct config/ path)."

requirements-completed: [PROV-02, PROV-01]

duration: ~45min
completed: 2026-08-09
---

# Phase 63 Plan 07: Per-Provider Secrets, Prefixed Base URLs, D-06 Vendor Gate, D-11 Provider-Neutral Halt Summary

**Wires the controller/CRD half of PROV-02 on top of plan 63-04's credproxy route table: per-provider `secretRef` merges into the credproxy sidecar only, both providers' base URLs point at the prefixed credproxy routes unconditionally, a pure D-06 fail-closed vendor-override-requires-model check is implemented and tested, and D-11's project-wide billing-halt semantics are proven provider-neutral.**

## Performance

- **Duration:** ~45 min
- **Completed:** 2026-08-09
- **Tasks:** 3/3 completed
- **Files modified:** 8

## Accomplishments

- Each `ProviderConfig` entry can now carry its own `secretRef`; every distinct non-empty ref (per-provider or the legacy singular `ProviderSecretRef`) lands in the credproxy sidecar's `EnvFrom` only, deduplicated by Secret name — the subagent container never sees any of them (D-C4 preserved, positively tested).
- `credproxyEnabled` fires on either the singular ref or any per-provider ref, so a Project migrating a second provider's key in via its own Secret gets credproxy injected without ever touching the legacy field.
- `marshalAllowedRoutes` now tags each extra-route row with its owning provider name, completing the credproxy-side `RouteSpec.Provider`/`effectiveProvider()` contract plan 63-04 already expected.
- Both `ANTHROPIC_BASE_URL` (now `/anthropic`-suffixed) and `OPENAI_BASE_URL` are stamped unconditionally whenever credproxy is enabled — no vendor field threaded through `BuildOptions`, matching 63-RESEARCH's anti-pattern guidance.
- `checkVendorOverrideRequiresModel` implements D-06: a non-default vendor with no explicit model at the level-or-project tier is a violation (the chart-default tier never counts, even though `ResolveProvider` itself happily falls through to it) — five unit tests cover the default-vendor, explicit-level-model, explicit-project-model, no-model-anywhere, and only-chart-default-model cases.
- D-11 proven provider-neutral: an OpenAI-origin billing-exhaustion reason (matching credproxy's own shared-latch log vocabulary) stamps the byte-identical `ConditionBillingHalt` type and reason as an Anthropic-origin one; `grep -c 'ConditionBillingHalt' internal/controller/*.go` shows exactly one constant, no provider-scoped variant.

## Task Commits

Each task was committed atomically:

1. **Task 1: Add ProviderConfig.SecretRef and merge every named Secret into the credproxy sidecar** - `f42ff426` (feat)
2. **Task 2: Point both base-URL env vars at the prefixed credproxy routes** - `f59d34f1` (feat)
3. **Task 3: D-06 fail-closed vendor-override-requires-model check, and D-11 project-wide halt coverage** - `59dc4e93` (feat)

_Note: Tasks 1 and 2 both touch `internal/dispatch/podjob/jobspec.go`/`jobspec_test.go` in adjacent code regions. To keep each commit genuinely atomic (buildable + green independently), Task 2's specific hunks were staged out of Task 1's commit, verified, then re-applied and committed separately — `git diff f42ff426..f59d34f1` shows exactly Task 2's own scope (14/60 lines in jobspec.go/jobspec_test.go respectively)._

## Files Created/Modified

- `api/v1alpha3/project_types.go` - `ProviderConfig.SecretRef` field (additive, optional)
- `config/crd/bases/tideproject.k8s_projects.yaml` - regenerated CRD schema (`make manifests generate`)
- `charts/tide-crds/templates/project-crd.yaml` - regenerated CRD subchart (`make helm-crds`)
- `internal/dispatch/podjob/jobspec.go` - `anyProviderSecretRef`, `buildCredproxyEnvFrom`, `routeJSON.Provider`, dual base-URL env stamping
- `internal/dispatch/podjob/jobspec_test.go` - 11 new tests covering per-provider secretRef merge/dedup, D-C4 subagent-isolation, credproxy enablement, dual base-URL presence/absence/prefix, and provider-tagged route marshalling
- `internal/controller/dispatch_helpers.go` - `checkVendorOverrideRequiresModel` (D-06)
- `internal/controller/dispatch_helpers_test.go` - 5 new tests for the D-06 check
- `internal/controller/billing_halt_test.go` - 1 new test proving D-11 provider-neutrality

## Decisions Made

- **CORRECTED (post-merge gap-closure): the D-06 check was NOT plan-permitted to ship unwired.** This section originally claimed the plan text itself offered "standalone pure function, not wired into any dispatch chokepoint" as an in-scope option. That was a misreading: 63-07-PLAN.md line 190 offers exactly TWO wiring options — wire at each of the five `vendorGateCheck` call sites directly, OR (if that exceeds scope) wire at a SHARED site that still reaches all five chokepoints and surfaces the violation through `ConditionUnsupportedVendor` with a distinct reason. Neither option is "leave it unwired with zero call sites." The gap was caught post-merge by the orchestrator's D-06 coverage check (`checkVendorOverrideRequiresModel` had no callers outside `dispatch_helpers_test.go`) and closed RED-first by two follow-up commits: `a5c61c83` (failing test proving the gap) and `9c1a493c` (the fix). The fix adds `vendorDispatchGate` (`internal/controller/unsupported_vendor.go`), the shared chokepoint the fallback option describes — it runs D-06 before D-05's `vendorGateCheck` and parks on `ConditionUnsupportedVendor` with the distinct `ReasonVendorOverrideRequiresModel` reason, never a second condition type. All five reconcilers (`milestone_controller.go`, `phase_controller.go`, `plan_controller.go`, `task_controller.go`, `project_controller.go`) now call this gate in place of the former `resolveVendor`+`vendorGateCheck` pair, so D-06 rides every one of the five primary dispatch chokepoints by construction.
- **Chart CRD file naming corrected against the plan's frontmatter.** The plan's `files_modified` names `charts/tide-crds/templates/tideproject.k8s_projects.yaml`; the actual helmify-generated filename is `charts/tide-crds/templates/project-crd.yaml` (confirmed via `make helm-crds` — drift landed exactly there, no other chart template touched). Documented here rather than treated as a defect since it's a plan-authoring detail, not a code gap.

## Deviations from Plan

### Post-merge gap-closure

**0. [Execution gap] D-06 check landed unwired — zero call sites outside its own tests**
- **Found during:** Post-merge orchestrator D-06 coverage check (not caught by this plan's own `make lint`/`go test` acceptance criteria, since `checkVendorOverrideRequiresModel` was itself fully tested — the gap was the absence of a *caller*, which no test in this plan's scope exercised).
- **Issue:** The original version of this SUMMARY (see git history) claimed the unwired state was explicitly plan-permitted ("the plan text explicitly permits this scoping"). That was incorrect: 63-07-PLAN.md line 190 offers wiring at each of the five `vendorGateCheck` call sites as the PRIMARY option, and wiring at a shared site that still reaches all five chokepoints as the fallback — it never offers "ship the check with zero callers" as a valid scoping choice. As implemented, a per-level vendor override with no explicit model would dispatch unchecked at every one of the five primary chokepoints.
- **Fix:** RED-first gap closure. `a5c61c83` adds `TestUnsupportedVendor_DispatchGate_*` (three tests) against a not-yet-existing `vendorDispatchGate`, proving the gap via build failure. `9c1a493c` adds `vendorDispatchGate` (`internal/controller/unsupported_vendor.go`) — the shared-site fallback the plan describes — running D-06 (`checkVendorOverrideRequiresModel`) before D-05 (`vendorGateCheck`), parking on `ConditionUnsupportedVendor` with the distinct `ReasonVendorOverrideRequiresModel` reason (added to `api/v1alpha3/shared_types.go`), never a second condition type. All five reconcilers now call `vendorDispatchGate` in place of the former `resolveVendor`+`vendorGateCheck` pair. Also made `setUnsupportedVendorCondition`'s idempotency check reason-aware, since introducing a second Reason under the shared condition Type exposed a latent staleness bug (a D-06 park's message could survive an unrelated D-05 transition, or vice versa, without this).
- **Files modified:** `api/v1alpha3/shared_types.go`, `internal/controller/unsupported_vendor.go`, `internal/controller/unsupported_vendor_test.go`, `internal/controller/milestone_controller.go`, `internal/controller/phase_controller.go`, `internal/controller/plan_controller.go`, `internal/controller/project_controller.go`, `internal/controller/task_controller.go`.
- **Verification:** `go test ./internal/controller/... -run 'TestResolveVendor|TestResolveProvider|VendorOverride|UnsupportedVendor' -count=1` exits 0 (includes the 3 new wiring tests); full `go test ./internal/controller/... -count=1` is 350/351 green, the 1 failure being the pre-existing documented load-sensitive flake (`project_boundary_push_test.go` Test 9, `.planning/todos/pending/2026-08-07-boundary-push-test9-flake.md`, zero diff overlap, passes in isolation); `go build ./internal/... ./api/... ./pkg/...` and `./bin/golangci-lint run ./internal/controller/... ./api/...` are both clean.
- **Committed in:** `a5c61c83` (RED), `9c1a493c` (GREEN).

### Auto-fixed Issues

**1. [Rule 1 - Bug] unparam lint finding on the new D-06 check's `level` parameter**
- **Found during:** Task 3, `make lint` run
- **Issue:** All test call sites originally passed `level="task"` literally, so golangci-lint's `unparam` flagged `checkVendorOverrideRequiresModel`'s `level` parameter as always receiving the same value.
- **Fix:** Varied the `level` argument across the five existing tests (`task`, `plan`, `milestone`, `phase`) — genuine coverage of the level-generic contract, not a lint workaround; each test's assertions (including violation-message level-naming) were re-verified against the new level value.
- **Files modified:** `internal/controller/dispatch_helpers_test.go`
- **Verification:** `go test ./internal/controller/... -run TestCheckVendorOverrideRequiresModel` passes; `./bin/golangci-lint run ./internal/controller/... ./internal/dispatch/podjob/... ./api/...` returns 0 issues.
- **Committed in:** `59dc4e93` (part of Task 3 commit)

### Out-of-scope pre-existing finding (logged, not fixed)

- **`internal/subagent/anthropic/subagent.go:471` goconst finding in repo-wide `make lint`.** Pre-existing at this plan's base commit (`300add98`), introduced by sibling wave-1 plan 63-05 (commit `4c6be75c`). Zero diff from this plan touches that file. `./bin/golangci-lint run` scoped to every package this plan modifies (`./internal/controller/... ./internal/dispatch/podjob/... ./api/...`) returns 0 issues — the plan's own lint acceptance criterion is satisfied at that scope. Logged to `.planning/phases/63-multi-provider-endgame-cli-deprecation-decision/deferred-items.md` per the scope-boundary rule (pre-existing issues in unrelated files are logged, not fixed).

## Verification Results

- `make manifests generate` — zero drift outside `api/v1alpha3/project_types.go`, `config/crd/bases/tideproject.k8s_projects.yaml`, and `charts/tide-crds/templates/project-crd.yaml` (the last being helmify's real filename for the plan's declared chart target).
- `go test ./internal/dispatch/podjob/... ./internal/controller/... ./api/... -count=1` — green on two of three runs during this session; one run hit the documented pre-existing load-sensitive flake `ProjectReconciler — boundary-push bounded auto-retry (debug #13b) Test 9` (`internal/controller/project_boundary_push_test.go:685`), tracked at `.planning/todos/pending/2026-08-07-boundary-push-test9-flake.md` — proven pre-existing/code-independent there (fails identically at pre-Phase-62-gap-wave base and at HEAD-equivalent trees under full-351-spec load; passes reliably in isolation). Re-verified in isolation here (`-ginkgo.focus` on just that spec passes) and confirmed zero diff overlap with `project_boundary_push_test.go` or its production code.
- `make test-int-fast` — exit 0 (Layer A envtest 56/56 + Layer A2 heavy-labeled controller specs green).
- `make lint` — 0 issues in every package this plan modifies; one pre-existing unrelated finding remains at repo scope (see Deviations above).
- `git diff internal/dispatch/podjob/jobspec_test.go internal/controller/billing_halt_test.go` — both files show additions plus the two necessarily-updated pre-existing `ANTHROPIC_BASE_URL` exact-value assertions (Task 2's own declared scope; `TestBuildJobSpec_CredproxySidecarHasEnvFromTwoSecrets`/`TestBuildJobSpec_Credproxy_PresentWhenProviderSecretRefSet`/`TestBuildJobSpec_Credproxy_AbsentWhenNoProviderSecretRef` pass unmodified per Task 1's own acceptance criterion).

## Known Stubs

None — this plan's deliverables are all directly exercised by the tests it adds; no placeholder/empty-value wiring introduced.

## Threat Flags

None — all new surface (per-provider Secret merge, provider-tagged routes, dual base URLs, D-06 check) is covered by this plan's own `<threat_model>` register (T-63-07-01 through T-63-07-SC), each with a corresponding test.

## Self-Check: PASSED

All 8 declared source files exist on disk (verified via `ls`). All 3 task commit hashes (`f42ff426`, `f59d34f1`, `59dc4e93`) confirmed present in `git log --oneline --all`.
