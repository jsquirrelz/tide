---
phase: 54-runtime-selection-foundation-observability-gap-closure
plan: 03
subsystem: dispatch
tags: [vendor-resolution, provider-spec, langgraph, opentelemetry, condition-machinery, go, python]

# Dependency graph
requires:
  - phase: 54-01
    provides: resolveVendor + ProviderDefaults/VerifyDefaults.Vendor precedence chain, pkg/dispatch/vendor_registry.go (IsRecognizedVendor/IsEnabledVendor/ValidateVendor)
  - phase: 54-02
    provides: cmd/tide-langgraph-verifier tracing/redaction module (untouched by this plan)
provides:
  - "SelfInstruments(image string) bool — re-keyed from vendor to resolved image with an A1 anti-false-positive basename-exact-match guard"
  - "resolveVerifierVendor(project, level, chartDefaults, helmDefaults) string — mirrors resolveVerifierModel's two-tier precedence (D-07/D-08)"
  - "Zero Vendor: \"langgraph\" literals in Go; Python SUPPORTED_VENDORS = frozenset({\"anthropic\"}) — the atomic Go+Python vendor flip landed in one commit"
  - "internal/controller/unsupported_vendor.go — UnsupportedVendor bidirectional condition + vendorGateCheck, wired at all 8 dispatch chokepoints"
affects: [58-unified-authoring-image, 65-multi-provider-cli-deprecation]

# Tech tracking
tech-stack:
  added: []
  patterns: ["image-basename-exact-match capability lookup (not vendor-keyed)", "per-object benign-park condition (not project-wide hold)", "atomic cross-language wire-contract flip in one commit"]

key-files:
  created:
    - internal/controller/unsupported_vendor.go
    - internal/controller/unsupported_vendor_test.go
  modified:
    - pkg/dispatch/vendor_capabilities.go
    - pkg/dispatch/vendor_capabilities_test.go
    - internal/controller/dispatch_helpers.go
    - internal/controller/task_controller.go
    - internal/controller/plan_controller.go
    - internal/controller/level_verify.go
    - internal/controller/project_controller.go
    - internal/controller/milestone_controller.go
    - internal/controller/phase_controller.go
    - internal/controller/span_emission.go
    - internal/controller/reporter_jobspec.go
    - internal/controller/task_verify_dispatch_test.go
    - internal/controller/level_verify_unit_test.go
    - api/v1alpha3/shared_types.go
    - cmd/tide-langgraph-verifier/verifier/__main__.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
    - cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py

key-decisions:
  - "SelfInstruments re-key uses basename-exact-match after stripping digest/tag/path (not substring containment) so \"ghcr.io/langgraph-tools/other-image\" never false-positives on the literal \"langgraph\" — the A1 guard from CONTEXT.md, proven by a dedicated test."
  - "vendorGateCheck (unsupported_vendor.go) is a single client.Object-typed helper (not Go generics) shared by all 8 dispatch chokepoints — DeepCopyObject().(client.Object) type-asserts back after a generic runtime.Object return, letting one function serve Milestone/Phase/Plan/Task/Project without a common conditions-accessor interface."
  - "PlannerReconcilerDeps gained a nil-safe Recorder field (mirrors every other reconciler's r.Recorder != nil convention) because PlanReconciler has no top-level Recorder of its own and level_verify.go's shared dispatchLevelVerifier has no reconciler receiver — routed both through deps.Recorder rather than restructuring 11 call sites of maybeRunLevelVerify."
  - "Two pre-existing Go tests (task_verify_dispatch_test.go, level_verify_unit_test.go) pinned the old Vendor==\"langgraph\" literal and were directly broken by Task 2's flip — fixed in the SAME commit as the flip (Rule 1) since an intermediate broken-test state would violate the plan's atomicity invariant in spirit even though it's test-only."

requirements-completed: [MIG-03]

# Metrics
duration: ~43min
completed: 2026-07-21
---

# Phase 54 Plan 03: Vendor Flip + UnsupportedVendor Benign Park Summary

**LangGraph stops masquerading as a vendor — SelfInstruments re-keys to resolved image, three inline `Vendor: "langgraph"` sites flip to `resolveVerifierVendor` atomically with the Python `SUPPORTED_VENDORS` sentinel, and a recognized-but-not-enabled vendor now parks benignly at all 8 dispatch chokepoints instead of silently no-op'ing.**

## Performance

- **Duration:** ~43 min
- **Started:** 2026-07-22T00:15:28Z (base commit `1dce8167`)
- **Completed:** 2026-07-22T00:58:35Z
- **Tasks:** 3
- **Files modified:** 20 (18 plan-scoped + 2 pre-existing tests fixed as a direct-regression deviation)

## Accomplishments
- `SelfInstruments` re-keyed from `vendor string` to `image string`, exact-basename-matched against a compiled registry (`tide-langgraph-verifier`), with an A1 anti-false-positive guard proven by test; all 5 call sites switched to `resolveImage(...)`
- The atomic Go+Python vendor flip: `resolveVerifierVendor` mirrors `resolveVerifierModel`'s precedence, all 3 inline verifier-dispatch sites flip in the same commit as the Python `SUPPORTED_VENDOR` → `SUPPORTED_VENDORS = frozenset({"anthropic"})` re-key — zero live-broken intermediate state
- `UnsupportedVendor` bidirectional condition (`unsupported_vendor.go`) + a uniform `vendorGateCheck` helper wired at all 8 dispatch chokepoints (4 planner + 1 executor + 3 verifier) — a recognized-but-not-enabled vendor (e.g. `openai` today) parks the dispatching CR with a 30s requeue, never Failed, never silent, and auto-clears once the operator fixes the Project's vendor config

## Task Commits

Each task was committed atomically:

1. **Task 1: Re-key SelfInstruments to resolved image + update 5 call sites + doc corrections** - `4c997f45` (feat)
2. **Task 2: Atomic vendor flip — resolveVerifierVendor + 3 inline sites + Python sentinel + fixtures (ONE commit)** - `ec410848` (feat)
3. **Task 3: UnsupportedVendor benign park — condition helpers + dispatch-site gates (D-06)** - `23ffb939` (feat)

_No separate plan-metadata commit — SUMMARY.md and this final doc commit land together per the worktree parallel-executor protocol (orchestrator merges and updates STATE.md/ROADMAP.md centrally)._

## Files Created/Modified
- `pkg/dispatch/vendor_capabilities.go` - `SelfInstruments(image string) bool`, basename-normalize + exact-match against a compiled self-instrumenting-image set
- `pkg/dispatch/vendor_capabilities_test.go` - image-keyed test rewrite incl. the A1 non-basename-path-segment guard case
- `internal/controller/dispatch_helpers.go` - new `resolveVerifierVendor` (mirrors `resolveVerifierModel`); `PlannerReconcilerDeps.Recorder` field added
- `internal/controller/task_controller.go` - vendor gate wired at the Task executor dispatch (`checkReadinessGates`) and Task verifier dispatch (`dispatchVerifier`); `Vendor: resolveVerifierVendor(...)` flip; `SelfInstruments(resolveImage(...))` call site
- `internal/controller/plan_controller.go` - vendor gate wired at the Plan planner dispatch (`reconcilePlannerDispatch`) and plan-check verifier dispatch (`dispatchPlanVerifier`); vendor flip; `SelfInstruments` call site
- `internal/controller/level_verify.go` - vendor gate wired in the shared `dispatchLevelVerifier` (covers Phase/Milestone/Project level-verify); vendor flip
- `internal/controller/project_controller.go` - vendor gate wired at the project-level planner dispatch; `SelfInstruments` call site
- `internal/controller/milestone_controller.go` / `phase_controller.go` - vendor gate wired at their planner dispatch sites; `SelfInstruments` call sites
- `internal/controller/span_emission.go` / `reporter_jobspec.go` - doc comments corrected from vendor-keyed to image-keyed `SelfInstruments` language
- `internal/controller/task_verify_dispatch_test.go` / `level_verify_unit_test.go` - Rule 1 fix: two pre-existing tests pinned `Vendor == "langgraph"`, updated to the resolved `"anthropic"` default
- `internal/controller/unsupported_vendor.go` (NEW) - `setUnsupportedVendorCondition`/`clearUnsupportedVendorCondition`/`vendorGate`/`vendorGateCheck`
- `internal/controller/unsupported_vendor_test.go` (NEW) - set/idempotent/clear/nil-safe + dispatch-path coverage
- `api/v1alpha3/shared_types.go` - `ConditionUnsupportedVendor`/`ReasonUnsupportedVendor`/`ReasonVendorEnabled`
- `cmd/tide-langgraph-verifier/verifier/__main__.py` - `SUPPORTED_VENDOR` → `SUPPORTED_VENDORS` frozenset membership check
- `cmd/tide-langgraph-verifier/verifier/tests/{test_agent,test_verdict,test_findings_artifact}.py` - every VENDOR-semantic `"langgraph"` fixture re-keyed to `"anthropic"`; the inverted wrong-vendor test in `test_verdict.py` renamed and now asserts `"openai"` is refused

## Decisions Made

See `key-decisions` in frontmatter. In prose: the SelfInstruments re-key uses an exact-basename match (not substring) specifically to defeat the "langgraph-tools/other-image" false-positive class CONTEXT.md's A1 finding named; `vendorGateCheck` is one non-generic helper (`client.Object` interface + explicit `*[]metav1.Condition` param) shared across all five CR kinds rather than duplicating the set/patch/event dance at 8 call sites; `PlannerReconcilerDeps.Recorder` closes a real gap (PlanReconciler had no event recorder at all) with a nil-safe field rather than threading a new parameter through 11 existing `maybeRunLevelVerify` call sites.

## Deviations from Plan

### Auto-fixed Issues

**1. [Rule 1 - Bug] Two pre-existing tests pinned the old `Vendor == "langgraph"` literal, directly broken by Task 2's flip**
- **Found during:** Task 2, running the full `internal/controller` envtest suite after the vendor flip
- **Issue:** `task_verify_dispatch_test.go:397` and `level_verify_unit_test.go:214` both asserted `envIn.Provider.Vendor == "langgraph"` — a direct regression of Task 2's change, not a pre-existing unrelated failure
- **Fix:** Updated both assertions to expect the resolved `"anthropic"` default (the Project fixtures in both tests have no `Subagent.Vendor` configured, so `resolveVendor`'s D-02 compiled fallback applies); renamed the Ginkgo spec description in `task_verify_dispatch_test.go` from "langgraph vendor" to "resolved vendor"
- **Files modified:** `internal/controller/task_verify_dispatch_test.go`, `internal/controller/level_verify_unit_test.go`
- **Verification:** Full `go test ./internal/controller/...` (envtest, 284 specs) green
- **Committed in:** `ec410848` (Task 2 commit — landed in the SAME commit as the flip itself, consistent with the plan's atomicity invariant)

---

**Total deviations:** 1 auto-fixed (Rule 1 — bug fix)
**Impact on plan:** Necessary correctness fix directly caused by Task 2's changes; no scope creep. No other deviations — Task 1 and Task 3 executed as written.

## Issues Encountered
- `envtest` binaries were not pre-provisioned in this worktree (`/usr/local/kubebuilder/bin/etcd: no such file or directory`) — resolved with `make setup-envtest` before running the controller suite; not a plan defect, just first-run environment setup.
- `make lint`'s `demo-fixture` prerequisite failed with a missing `//go:embed all:fixture` pattern — resolved with `go generate ./cmd/tide-demo-init/...` (a pre-existing, gitignored generated-fixture requirement unrelated to this plan's files).

## User Setup Required

None - no external service configuration required.

## Next Phase Readiness

- SC1 and SC2 closed: the three hand-rolled inline `Vendor: "langgraph"` sites are gone, and a not-enabled vendor parks loudly at resolution with no resume machinery needed to recover.
- No landmine keyed on "langgraph"-as-vendor survives in Go (`grep -rn 'Vendor: "langgraph"' internal/` = 0) or Python (`grep -rn '"vendor": "langgraph"' cmd/tide-langgraph-verifier/` = 0) — Phase 58's migration ladder inherits a clean seam.
- `pkg/dispatch/vendor_registry.go`'s `enabledVendors` set (from 54-01) is the sole edit point for Phase 65 to grow beyond `anthropic` — no code at any of the 8 gated dispatch sites needs to change when that happens.
- ADAPT-01 seam (`SelfInstruments`) verified untouched at the reporter-consumer level (`TestAdapterSeam_SelfInstrumentingRuntimeNoDuplicateSpans` green with zero `cmd/tide-reporter` diffs) — Pitfall 3 avoided, no new duplicate-span guard was needed.

---
*Phase: 54-runtime-selection-foundation-observability-gap-closure*
*Completed: 2026-07-21*

## Self-Check: PASSED

All created/modified files verified present on disk; all 4 commits (`4c997f45`, `ec410848`, `23ffb939`, `2295ae92`) verified present in git history.
