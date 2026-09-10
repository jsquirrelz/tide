---
phase: 54-runtime-selection-foundation-observability-gap-closure
reviewed: 2026-07-22T00:00:00Z
depth: standard
files_reviewed: 46
files_reviewed_list:
  - api/v1alpha3/project_types.go
  - api/v1alpha3/shared_types.go
  - charts/tide-crds/templates/project-crd.yaml
  - charts/tide/templates/deployment.yaml
  - charts/tide/values.yaml
  - cmd/manager/env_test.go
  - cmd/manager/env.go
  - cmd/manager/main.go
  - cmd/tide-langgraph-verifier/requirements.in
  - cmd/tide-langgraph-verifier/requirements.txt
  - cmd/tide-langgraph-verifier/verifier/__main__.py
  - cmd/tide-langgraph-verifier/verifier/redact.py
  - cmd/tide-langgraph-verifier/verifier/tests/conftest.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_agent.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_findings_artifact.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py
  - cmd/tide-langgraph-verifier/verifier/tests/test_verdict.py
  - cmd/tide-langgraph-verifier/verifier/tracing.py
  - config/crd/bases/tideproject.k8s_projects.yaml
  - hack/helm/augment-tide-chart.sh
  - hack/helm/tide-values.yaml
  - internal/controller/dispatch_helpers_test.go
  - internal/controller/dispatch_helpers.go
  - internal/controller/level_verify_unit_test.go
  - internal/controller/level_verify.go
  - internal/controller/milestone_controller.go
  - internal/controller/phase_controller.go
  - internal/controller/plan_controller.go
  - internal/controller/project_controller.go
  - internal/controller/project_vendor_cel_test.go
  - internal/controller/reporter_jobspec.go
  - internal/controller/span_emission.go
  - internal/controller/task_controller.go
  - internal/controller/task_verify_dispatch_test.go
  - internal/controller/unsupported_vendor_test.go
  - internal/controller/unsupported_vendor.go
  - internal/dispatch/podjob/jobspec_test.go
  - internal/dispatch/podjob/jobspec.go
  - internal/reporter/tracesynth_test.go
  - pkg/dispatch/provider.go
  - pkg/dispatch/testdata/message_redaction_golden.json
  - pkg/dispatch/vendor_capabilities_test.go
  - pkg/dispatch/vendor_capabilities.go
  - pkg/dispatch/vendor_registry_test.go
  - pkg/dispatch/vendor_registry.go
  - test/integration/kind/verify_chart_config_test.go
findings:
  critical: 1
  warning: 3
  info: 3
  total: 7
status: issues_found
fix_status: partial
fixed_at: 2026-07-22T04:30:00Z
fix_scope: critical_warning
findings_fixed:
  CR-01: fixed
  WR-01: fixed
  WR-02: fixed
  WR-03: fixed
  IN-01: deferred
  IN-02: deferred
  IN-03: deferred
fix_commits:
  CR-01: 679edc16
  WR-01: [10d94da2, e3ff724c]
  WR-02: 07d50053
  WR-03: cf2fbb11
---

# Phase 54: Code Review Report

**Reviewed:** 2026-07-22T00:00:00Z
**Depth:** standard
**Files Reviewed:** 46
**Status:** issues_found

## Summary

Reviewed the full Phase 54 diff: the Vendor three-tier resolution chain (CRD enum → chart → compiled fallback), the D-05/D-06 recognized/enabled registry + `UnsupportedVendor` benign-park gate wired at all 8 dispatch chokepoints, the `SelfInstruments` re-key from vendor to resolved image, the OpenInference/LangChain instrumentation + redact-then-truncate parity module in the verifier image, and the OTLP/TraceParent Job-env wiring. The vendor-resolution precedence chain, the CEL enum + registry defense-in-depth, the Go↔Python redaction golden-fixture parity, and the `SelfInstruments` basename anti-false-positive guard are all implemented correctly and match their design decisions (D-01 through D-11) — I could not break any of these with adversarial inputs I traced by hand (nil project, empty vendor, port-and-digest image refs, straddling-secret truncation boundary).

I did find one confirmed logic bug in newly-added code (`vendorGateCheck`'s recover path never actually persists the condition clear — a stale-status bug, not a dispatch-blocking one), one confirmed dead-feature gap (the `Recorder` field the phase added specifically to power `UnsupportedVendor` Warning events is never wired to a real `EventRecorder` in production, at 5 of 8 dispatch chokepoints), and one pre-existing-but-phase-54-relevant observability accuracy bug (the coarse EVALUATOR span reports the executor's vendor/model, not the verifier's own resolved vendor/model, silently violating D-08's "verify tier gets its OWN vendor knob"). None of these are fail-open dispatch holes — every path I traced still correctly refuses to dispatch an unsupported vendor — but the first is a genuine data-correctness bug in status reporting and the second directly undercuts the "never silent" promise this phase repeatedly documents as load-bearing.

## Critical Issues

### CR-01: `vendorGateCheck`'s recover-path `Status().Patch` is a structural no-op — the UnsupportedVendor condition never actually clears once set

**Status:** Fixed — commit `679edc16`

**File:** `internal/controller/unsupported_vendor.go:156-163`
**Confidence:** High (traced precisely; Go `if`-condition side effects confirmed against `client.MergeFrom` semantics)

**Issue:** The "set" branch (lines 140-154) correctly snapshots `before` **before** mutating the object:
```go
before, ok := obj.DeepCopyObject().(client.Object)   // snapshot BEFORE mutation
...
patch := client.MergeFrom(before)
if setUnsupportedVendorCondition(conditions, vendor, level) {   // mutates obj.Status.Conditions AFTER the snapshot
    if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil { ... }
```
The "clear" branch does the opposite:
```go
if clearUnsupportedVendorCondition(conditions) {          // <-- mutates obj.Status.Conditions AS PART OF evaluating the if-condition
    before, ok := obj.DeepCopyObject().(client.Object)     // <-- snapshot taken AFTER the mutation already happened
    if ok {
        patch := client.MergeFrom(before)
        if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil { ... }
```
`clearUnsupportedVendorCondition(conditions)` mutates `*conditions` (which is `&obj.Status.Conditions`) in place as a side effect of being called in the `if` test — this happens *before* `before := obj.DeepCopyObject()` runs. By the time `before` is captured, `obj` and `before` already carry the identical (post-clear) condition state, so `client.MergeFrom(before)` computes an empty diff for the Conditions field. `c.Status().Patch(ctx, obj, patch)` sends a no-op patch; the API server's persisted object keeps `UnsupportedVendor: True` forever.

Dispatch itself is **not** blocked by this (the function unconditionally returns `parked=false` after the if-block, whether or not the patch did anything), so this is not a fail-open/fail-closed correctness issue for dispatch. But it directly breaks the phase's own documented guarantee: `clearUnsupportedVendorCondition`'s doc comment says "the recover path once the operator fixes the Project's vendor config... Returns true when a change occurred (caller should Status().Patch)" — the caller does call `Status().Patch`, but against a no-op diff. Every dispatching CR that ever parks on `UnsupportedVendor=True` (e.g., an operator briefly typos in `openai` before Phase 65 enables it, or Phase 65 lands and enables a previously-parked vendor) will show a permanently stale `UnsupportedVendor: True` condition in `kubectl get <cr> -o yaml` / any dashboard reading conditions, even though the CR is dispatching normally underneath. This is the opposite of the D-06 "never sticky" design intent, and is untested — no test in `unsupported_vendor_test.go` exercises `vendorGateCheck` end-to-end through a real/fake `client.Status().Patch` call (the existing tests operate on bare structs and never assert the persisted-after-Patch state), so this ordering bug would not be caught by the current suite.

**Fix:** Snapshot `before` before calling `clearUnsupportedVendorCondition`, mirroring the set branch's shape:
```go
before, ok := obj.DeepCopyObject().(client.Object)
if !ok {
    return false, ctrl.Result{}, nil // or surface an error, matching the set-branch convention
}
patch := client.MergeFrom(before)
if clearUnsupportedVendorCondition(conditions) {
    if pErr := c.Status().Patch(ctx, obj, patch); pErr != nil {
        logf.FromContext(ctx).Error(pErr, "could not clear UnsupportedVendor condition (non-fatal)")
    }
}
```
Add an envtest asserting that after a vendor transitions enabled→(simulate not-enabled)→enabled again, a fresh `k8sClient.Get` shows `UnsupportedVendor` actually flipped to `False`/absent, not just the in-memory `obj`.

## Warnings

### WR-01: The `Recorder` field this phase added to power `UnsupportedVendor` Warning events is never wired to a real `EventRecorder` — dead at 5 of 8 dispatch chokepoints

**Status:** Fixed — commits `10d94da2`, `e3ff724c`

**File:** `cmd/manager/main.go` (the `plannerDeps`/`TaskReconcilerDeps` construction, ~lines 505-526 and ~620-646); `internal/controller/plan_controller.go:421,1155`; `internal/controller/task_controller.go:748,2284`; `internal/controller/level_verify.go:281`
**Confidence:** High (verified by exhaustive grep: zero occurrences of `Recorder` anywhere in `cmd/manager/main.go`; `PlanReconciler.SetupWithManager` (plan_controller.go:2643-2669) and `TaskReconciler.SetupWithManager` (task_controller.go:3501+) never assign a `Recorder`, unlike `MilestoneReconciler`/`PhaseReconciler`/`ProjectReconciler`'s own `SetupWithManager`, which each lazily wire their **own top-level** `r.Recorder` field via `mgr.GetEventRecorderFor(...)`)

**Issue:** `vendorGateCheck` accepts a `recorder record.EventRecorder` and, per its own doc comment, is meant to make the config error "loud" via a Warning K8s Event in addition to the Status Condition. Tracing every call site:
- `milestone_controller.go:430`, `phase_controller.go:399`, `project_controller.go:1744` pass `r.Recorder` — the reconciler's own top-level field, which **is** correctly lazy-wired in each reconciler's `SetupWithManager` (`r.Recorder = mgr.GetEventRecorderFor(...)`). These three work.
- `plan_controller.go:421,1155` and `task_controller.go:748,2284` pass `r.Deps.Recorder` — a field on `PlannerReconcilerDeps`/`TaskReconcilerDeps` that is a **separate struct copied by value** from `cmd/manager/main.go`'s `plannerDeps`/`TaskReconcilerDeps{...}` literals. Neither literal sets `Recorder:`, and neither `PlanReconciler.SetupWithManager` nor `TaskReconciler.SetupWithManager` lazily wires `r.Deps.Recorder` the way the other three reconcilers wire their own top-level field. `r.Deps.Recorder` is therefore always `nil` in the running manager.
- `level_verify.go:281` (the **shared** Phase/Milestone/Project verifier dispatch, called from `phase_controller.go`, `milestone_controller.go`, `project_controller.go` via `maybeRunLevelVerify(ctx, r.Client, r.Scheme, r.Deps, ...)`) also passes `deps.Recorder` (i.e. `PlannerReconcilerDeps.Recorder`) — **not** the caller's correctly-wired `r.Recorder`. So even though Milestone/Phase/Project each have a working top-level `EventRecorder`, the level-verify vendor-park path never sees it, because it was handed the wrong struct's field.

Net effect: the `recorder.Event(...)` call inside `vendorGateCheck` is unreachable in production for the Plan planner dispatch, the Plan plan-check verifier dispatch, the Task executor dispatch, the Task verifier dispatch, and the shared Phase/Milestone/Project level-verify dispatch — 5 of the 8 gated chokepoints. Only the Milestone/Phase/Project **planner-tier** dispatch (not their verify-tier) actually emits the Warning event. No test in `unsupported_vendor_test.go` or the controller test suites constructs a `record.NewFakeRecorder` and asserts an event fired through `vendorGateCheck`, so this gap is currently invisible to CI.

This does not defeat "never silent" in the strict sense (the Status Condition patch — modulo CR-01 above — is the authoritative signal and is unaffected), but it does mean the phase's own stated UX ("the dispatching CR gets a loud config-error condition + event") is only half-true for the majority of dispatch sites, and `kubectl get events`/event-driven alerting will miss these parks entirely for Task and Plan.

**Fix:** Either (a) thread a real `record.EventRecorder` into `plannerDeps`/`TaskReconcilerDeps` at construction time in `main.go` (`mgr.GetEventRecorderFor("tide-manager")` once, reused everywhere), or (b) in each of Milestone/Phase/Project's dispatch call sites, override `deps.Recorder = r.Recorder` before calling `maybeRunLevelVerify`, and lazily wire `r.Deps.Recorder` in `PlanReconciler.SetupWithManager`/`TaskReconciler.SetupWithManager` the same way the other three reconcilers wire their own `r.Recorder`.

### WR-02: The coarse EVALUATOR span reports the executor's vendor/model, not the verifier's own resolved vendor/model — silently inaccurate once D-08's verify-tier vendor/model knobs diverge from the authoring tier

**Status:** Fixed — commit `07d50053`

**File:** `internal/controller/span_emission.go:370,376-377` (called from `task_controller.go:2671`, `plan_controller.go:1411`, `level_verify.go:682`)
**Confidence:** High on the code path, Medium on present-day impact (dormant while only "anthropic" is enabled and no divergent `TIDE_VERIFIER_MODEL`/`subagent.verify.vendor` is configured; concrete once either is set — `subagent.verify.model` has been independently configurable since Phase 53)

**Issue:** `synthesizeEvaluatorSpan` builds the `tide.dispatch.<level>.verify` EVALUATOR span's `llm.system`/`llm.model` attributes from:
```go
provider := ResolveProvider(project, level, helmDefaults)   // the EXECUTOR's resolved vendor/model
...
span.SetAttributes(otelai.EvaluatorInvocation(provider.Vendor, spanName, "verifier", level)...)
span.SetAttributes(otelai.LLMIdentity(provider.Vendor, provider.Model)...)
```
`role="verifier"` is stamped on this span, but the vendor/model values fed in are the **executor's** own resolved values (`ResolveProvider`), not the verifier's actual resolved values (`resolveVerifierVendor`/`resolveVerifierModel`, Phase 54 D-07/D-08). The function signature only receives `helmDefaults ProviderDefaults` — it has no access to `VerifyDefaults` (the chart-tier verify vendor/model knobs) at all, so it structurally cannot call the correct resolvers even if it wanted to.

D-08 explicitly ships "the verify tier gets its OWN vendor knob... verification can deliberately run on a different provider than authoring" as a first-class, chart-configurable feature this phase. Once an operator sets `subagent.verify.vendor` (post Phase 65 enabling a second vendor) or `subagent.verify.model`/`TIDE_VERIFIER_MODEL` (already possible today, Phase 53), the EVALUATOR span will report the wrong `llm.system`/`llm.model` for every verifier dispatch — actively misleading in Phoenix/any OpenInference consumer, and specifically undermines this phase's own OBS-05 correctness goal.

**Fix:** Thread `VerifyDefaults` into `synthesizeEvaluatorSpan` (all three call sites already have `r.Deps.VerifyDefaults`/`deps.VerifyDefaults` in scope) and resolve `provider.Vendor`/`provider.Model` via `resolveVerifierVendor`/`resolveVerifierModel` instead of `ResolveProvider`.

### WR-03: `tracing.py`'s redacting exporter only sanitizes `str`-typed span attribute values — non-string (e.g. list/tuple) attribute values pass through unredacted

**Status:** Fixed — commit `cf2fbb11`

**File:** `cmd/tide-langgraph-verifier/verifier/tracing.py:76-79`
**Confidence:** Medium (verified the code path; real-world trigger depends on future OpenInference/LangChain instrumentor attribute shapes, which are all scalar strings today)

**Issue:**
```python
attrs: dict[str, Any] = {
    key: (redact.redact_truncate(value) if isinstance(value, str) else value)
    for key, value in span.attributes.items()
}
```
Any attribute value that is not a Python `str` (OTel span attributes may legally be `bool`, `int`, `float`, or a homogeneous sequence of any of those, including `list[str]`/`tuple[str, ...]`) is passed through completely unredacted and untruncated. The Go reporter path (`tracesynth.go`'s `boundMessages`) avoids this class of gap structurally — it walks explicit `otelai.Message` fields (`Content`, `ToolCall.ArgumentsJSON`, reasoning `Text`/`Signature`) rather than pattern-matching on a generic attribute-value type, so it can never silently skip a string-shaped field. `tracing.py`'s exporter-wrapper approach is the correct mechanism (per the RESEARCH.md-driven design, span attributes are immutable post-end so a generic sanitize-by-type-check is a reasonable strategy), but the `isinstance(value, str)` branch is a silent skip for any non-`str` value, including `Sequence[str]`, which is a plausible shape for a future OpenInference semconv addition (e.g. multi-value fields).

Currently dormant: `LangChainInstrumentor`'s message/content/tool-call attributes are all scalar strings today (confirmed by the passing `test_export_redacts_and_truncates_attributes`/`test_joint_budget_degrades_larger_side_first` tests), so no live leak exists as shipped.

**Fix:** Extend the sanitize step to also redact-truncate each element of a `list`/`tuple` of strings (mirroring the scalar case), or at minimum add a regression test asserting the behavior is intentional/documented for non-string attribute values so a future instrumentor upgrade that introduces array-valued content attributes doesn't silently reopen a leak vector.

## Info

### IN-01: Vendor gate runs after `PlannerPool.Acquire()` at all 4 planner dispatch sites, inconsistent with the codebase's own stated "before Acquire" discipline for every other dispatch hold

**Status:** Deferred — out of `--fix` scope (Info tier); recorded for a future pass

**File:** `internal/controller/milestone_controller.go:394-434`, `phase_controller.go:387-399`, `plan_controller.go:387-425`, `project_controller.go:1732-1748`
**Confidence:** High

**Issue:** `checkDispatchHolds`, the D3 in-flight cap gate, and the import-pending hold are all explicitly positioned "BEFORE pool Acquire ... Pitfall 2: parking after acquire leaks a slot" per repeated comments throughout these same functions. The new `vendorGateCheck` call is positioned immediately **after** `r.PlannerPool.Acquire(ctx)` (with `defer r.PlannerPool.Release()` already registered), at all four planner-tier dispatch sites. Because `Release()` is deferred, no slot actually leaks — the defer fires on every return path, including the vendor-park early return — so this is not a correctness bug. It is, however, an inconsistency with the pattern the surrounding code explicitly documents and follows for every other hold, and it means a burst of dispatch attempts for an unsupported vendor briefly consumes real `PlannerPool` concurrency slots (for the duration of the K8s API round-trip in `vendorGateCheck`) that a correctly-ordered check would never touch.

**Fix:** Move the `resolveVendor`/`vendorGateCheck` call to before the `PlannerPool.Acquire()` block, matching the ordering of `checkDispatchHolds` immediately above it (both only need `project`, already resolved earlier in each function).

### IN-02: `ValidateVendor`'s error message hardcodes the enabled-set as a string literal, will silently go stale when Phase 65 grows `enabledVendors`

**Status:** Deferred — out of `--fix` scope (Info tier); recorded for a future pass

**File:** `pkg/dispatch/vendor_registry.go:74-79`
**Confidence:** High

**Issue:**
```go
return fmt.Errorf(
    "vendor %q is recognized but not enabled (must be one of anthropic; "+
        "enabled set grows via Phase 65 PROV-03 conformance, never a schema bump)",
    v)
```
"must be one of anthropic" is a hand-written literal, not derived from the `enabledVendors` map it describes. When Phase 65 adds `openai` to `enabledVendors`, this error string will keep saying "must be one of anthropic" unless someone remembers to also update this literal — a maintenance foot-gun for exactly the kind of drift this file's own doc comment (mirroring `ParseVerifyLevelDefaults`' "mechanically fixable from the error alone" discipline) is trying to avoid.

**Fix:** Derive the listed set from `enabledVendors`'s keys (sorted) at error-construction time instead of a literal.

### IN-03: Stale doc comment on `synthesizeEvaluatorSpan` claims "no live call site exists yet"

**Status:** Deferred — out of `--fix` scope (Info tier); recorded for a future pass

**File:** `internal/controller/span_emission.go:321-326`
**Confidence:** High

**Issue:** The doc comment reads: "This is the standalone emitter only: no live call site exists yet. Plan 07 (51-07) wires the verifier-completion call." In fact `synthesizeEvaluatorSpan` is called live from `task_controller.go:2671`, `plan_controller.go:1411`, and `level_verify.go:682` — this comment predates those wire-ups and was not updated. Pure documentation drift (not introduced by Phase 54, but present in a file this phase touched for other reasons), worth cleaning up while in the area, especially since the review scope directly interacts with this function's provider-resolution behavior (see WR-02).

**Fix:** Update or remove the stale "no live call site exists yet" sentence.

---

_Reviewed: 2026-07-22T00:00:00Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_
