---
phase: 54-runtime-selection-foundation-observability-gap-closure
verified: 2026-07-22T05:10:00Z
status: passed
score: 3/3 roadmap success criteria verified (16/16 plan-level truths verified)
overrides_applied: 0
re_verification:
  previous_status: none
  note: "Initial verification. Post-phase gsd-code-review (54-REVIEW.md) found 1 Critical + 3 Warnings; all fixed with regression tests (54-REVIEW-FIX.md), commits confirmed on main."
---

# Phase 54: Runtime Selection Foundation + Observability Gap Closure — Verification Report

**Phase Goal:** Per-level runtime/vendor selection resolves through the existing config chain, and both LangGraph images (verifier + the forthcoming authoring image) emit real, correctly-parented OpenInference spans.
**Verified:** 2026-07-22T05:10:00Z
**Status:** passed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths (ROADMAP Success Criteria)

| # | Truth | Status | Evidence |
|---|-------|--------|----------|
| SC1 | Operator can set `Levels.<level>.Vendor` and resolved dispatch uses it; 3 inline `Vendor: "langgraph"` sites gone, replaced by generalized `ResolveProvider` | ✓ VERIFIED | `grep 'Vendor:\s*"langgraph"'` across `internal/ pkg/ cmd/ api/` returns 0. `ResolveProvider` (dispatch_helpers.go:407) assigns `Vendor: resolveVendor(...)` (line 450); verifier sites use `resolveVerifierVendor` (level_verify.go:435, task_controller.go:2449, plan_controller.go:1311). `Vendor` field + `+kubebuilder:validation:Enum=anthropic;openai;amazon;google;xai` on SubagentConfig (project_types.go:202) and LevelConfig (:256). Chart forwards `TIDE_DEFAULT_VENDOR_{MILESTONE,PHASE,PLAN,TASK}` (deployment.yaml:115-121) → `resolvePerLevelVendors()` (env.go:103). Unit tests green. |
| SC2 | Unsupported vendor fails fast at resolution time, not silently at dispatch | ✓ VERIFIED | `ValidateVendor` wired into manager startup (main.go:289, 295) — exits non-zero on unrecognized chart vendor. CRD `Enum` rejects unknown vendors at `kubectl apply` admission (config/crd/bases/...projects.yaml:404-408). `vendorGate`/`vendorGateCheck` (unsupported_vendor.go:59,132) park recognized-but-not-enabled vendors via `ConditionUnsupportedVendor` (shared_types.go:450) with set/clear helpers + event — never Failed, never silent. |
| SC3 | Live LangGraph dispatch produces OpenInference spans in Phoenix, correctly parented under W3C traceparent; `SelfInstruments("langgraph")` zero-spans gap closed | ✓ VERIFIED | Python `tracing.py`: `LangChainInstrumentor().instrument(...)` + `RedactingOTLPSpanExporter(OTLPSpanExporter)` + `TraceContextTextMapPropagator().extract` of `TRACEPARENT`, no-ops when endpoint unset (setup:173). `SelfInstruments(image string)` now image-keyed (vendor_capabilities.go:63), called `SelfInstruments(resolveImage(...))` at all 5 controller sites. OTLP env plumbed (podjob/jobspec.go OTLPEndpoint/OTLPHeadersSecret; task/plan/level_verify pass `r.Deps.OTLPEndpoint`). **Live billable proof:** 54-SC3-evidence/EVIDENCE.md — trace `5da7208961164ec6857973d103523168`, 53 native spans queried live from Phoenix, sibling EVALUATOR + native LangGraph CHAIN spans, `[REDACTED]` (29 occurrences) confirmed, operator sign-off APPROVED recorded in 54-05-SUMMARY.md ("SC3 CLOSED"). |

**Score:** 3/3 ROADMAP success criteria verified.

### Plan-Level Truths (supporting detail)

| Plan | Truth | Status | Evidence |
|------|-------|--------|----------|
| 54-01 | ResolveProvider returns vendor across 3 tiers | ✓ | `resolveVendor` three-tier walk + `Vendor: resolveVendor` in ResolveProvider |
| 54-01 | Unknown vendor rejected at CRD admission | ✓ | CEL Enum in generated CRD yaml |
| 54-01 | Manager exits non-zero on bad chart vendor | ✓ | `ValidateVendor` at main.go:289/295 |
| 54-01 | No vendor set resolves to 'anthropic' | ✓ | Compiled anthropic fallback in resolveVendor; unit tests pass |
| 54-02 | Verifier registers instrumentor + OTLP when endpoint set, dark when unset | ✓ | tracing.py setup(); `__main__.py:196` passes `OTEL_EXPORTER_OTLP_ENDPOINT` (empty → no-op) |
| 54-02 | Native spans parent under TRACEPARENT | ✓ | TraceContextTextMapPropagator extract of TRACEPARENT env |
| 54-02 | redact-FIRST-truncate-SECOND, byte-identical to Go golden | ✓ | redact.py `redact_truncate`, 32KiB/512KiB constants, golden fixture + Go consumer (tracesynth_test.go:1070) |
| 54-02 | Secret split by truncation cannot leak (order-proof) | ✓ | Shared golden fixture consumed both languages |
| 54-03 | Zero `Vendor: "langgraph"` literals; verifier sites use resolveVerifierVendor | ✓ | 0 literals; resolveVerifierVendor at 3 sites |
| 54-03 | Python accepts 'anthropic', rejects others loudly; flipped in one commit | ✓ | `SUPPORTED_VENDORS = frozenset({"anthropic"})`, membership check __main__.py:198 |
| 54-03 | SelfInstruments image-keyed, default-false | ✓ | vendor_capabilities.go:63; 5 call sites with resolveImage |
| 54-03 | Recognized-but-not-enabled parks benignly, clears on fix | ✓ | unsupported_vendor.go set/clear helpers (CR-01 no-op fixed) |
| 54-04 | Verifier Job carries OTLP env when tracing-enabled, none when dark | ✓ | podjob OTLPEndpoint conditional wiring; deps passthrough |
| 54-04 | Chart vendor knobs render TIDE_DEFAULT_VENDOR_*/TIDE_VERIFIER_VENDOR | ✓ | deployment.yaml:115-156; values.yaml vendor blocks |
| 54-04 | Default install byte-identical to today (anthropic, verifier unset) | ✓ | values.yaml default `vendor: anthropic`; compiled fallback |
| 54-05 | Live proof: native spans, siblings, [REDACTED], no unsupported-vendor stubs | ✓ | 54-SC3-evidence/ + operator APPROVED sign-off |

### Required Artifacts

| Artifact | Expected | Status | Details |
|----------|----------|--------|---------|
| `pkg/dispatch/vendor_registry.go` | IsRecognizedVendor/IsEnabledVendor/ValidateVendor | ✓ VERIFIED | All 3 exported (lines 55/61/70), wired into main.go |
| `pkg/dispatch/vendor_capabilities.go` | `SelfInstruments(image string)` image-keyed | ✓ VERIFIED | Line 63; 5 wired call sites |
| `api/v1alpha3/project_types.go` | Vendor field + CEL Enum on Subagent/LevelConfig | ✓ VERIFIED | Enum at :202/:256; propagated to CRD yaml |
| `internal/controller/dispatch_helpers.go` | resolveVendor + resolveVerifierVendor | ✓ VERIFIED | :366, :407 (ResolveProvider), :582 |
| `internal/controller/unsupported_vendor.go` | vendorGate + set/clear condition helpers | ✓ VERIFIED | Present; CR-01 no-op patch fixed |
| `cmd/manager/env.go` | resolvePerLevelVendors | ✓ VERIFIED | :103, wired at :125 |
| `cmd/tide-langgraph-verifier/verifier/tracing.py` | setup + instrumentor + OTLP + TRACEPARENT | ✓ VERIFIED | Full module; list/tuple redact gap (WR-03) fixed |
| `cmd/tide-langgraph-verifier/verifier/redact.py` | sk-ant port + redact_truncate + Go constants | ✓ VERIFIED | Patterns + 32KiB/512KiB constants |
| `pkg/dispatch/testdata/message_redaction_golden.json` | shared cross-language golden | ✓ VERIFIED | 143KB fixture; Go consumer in tracesynth_test.go |
| `internal/dispatch/podjob/jobspec.go` | OTLPEndpoint/OTLPHeadersSecret env wiring | ✓ VERIFIED | BuildOptions fields + conditional env |
| `charts/tide/{values.yaml,templates/deployment.yaml}` | vendor knobs + env forwarding | ✓ VERIFIED | vendor blocks + TIDE_DEFAULT_VENDOR_* env |
| `54-SC3-evidence/` | live-proof span capture + logs + Phoenix query | ✓ VERIFIED | 7 files incl. phoenix-trace-spans.json (630KB), EVIDENCE.md, sign-off |

### Key Link Verification

| From | To | Via | Status |
|------|----|----|--------|
| ResolveProvider | resolveVendor | `Vendor: resolveVendor(...)` dispatch_helpers.go:450 | ✓ WIRED |
| verifier dispatch sites | resolveVerifierVendor | Vendor assignment (level_verify/task/plan) | ✓ WIRED |
| cmd/manager/main.go | ValidateVendor | fail-closed startup (:289/:295) | ✓ WIRED |
| chart deployment | resolvePerLevelVendors | TIDE_DEFAULT_VENDOR_* env | ✓ WIRED |
| 5 controller sites | SelfInstruments(resolveImage(...)) | image-keyed lookup | ✓ WIRED |
| __main__.py | tracing.setup() | before agent run (:196) | ✓ WIRED |
| tracing.py exporter | redact_truncate | RedactingOTLPSpanExporter | ✓ WIRED |
| tracesynth_test.go | golden fixture | Go-side golden consumer (:1070/:1098) | ✓ WIRED |
| verifier Job env | OTEL_EXPORTER_OTLP_ENDPOINT | task/plan/level_verify OTLPEndpoint passthrough | ✓ WIRED |
| TRACEPARENT Job env | native span parent | traceparentForLevel stamped at all 3 verifier sites (e316b2b4) | ✓ WIRED |

### Data-Flow Trace (Level 4)

| Artifact | Data Variable | Source | Produces Real Data | Status |
|----------|---------------|--------|--------------------|--------|
| Phoenix span tree (SC3) | native spans | Live verifier dispatch → OTLP :4317 | Yes — 53 real spans, trace `5da72089...`, real `claude-sonnet-4-6` APPROVED verdicts | ✓ FLOWING |
| EVALUATOR span vendor/model | llm.provider/model_name | resolveVerifierVendor/resolveVerifierModel (WR-02 fix) | Yes — reports verifier's own resolved vendor | ✓ FLOWING |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
|----------|---------|--------|--------|
| Vendor registry + SelfInstruments logic | `go test ./pkg/dispatch -run 'Vendor|SelfInstruments'` | ok 0.434s | ✓ PASS |
| OTLP/vendor jobspec wiring | `go test ./internal/dispatch/podjob -run 'OTLP|Vendor|JobSpec'` | ok 0.768s | ✓ PASS |

### Requirements Coverage

| Requirement | Source Plans | Description | Status | Evidence |
|-------------|--------------|-------------|--------|----------|
| MIG-03 | 54-01, 54-03, 54-04, 54-05 | Per-rung runtime selection via config chain; ResolveProvider generalizes; 3 inline langgraph sites replaced | ✓ SATISFIED | SC1 + SC2 verified above |
| OBS-05 | 54-02, 54-04, 54-05 | SelfInstruments zero-spans gap closed; OpenInference + OTLP on LangGraph images; spans verified live parenting under W3C traceparent | ✓ SATISFIED | SC3 verified above (live Phoenix proof) |

No orphaned requirements: REQUIREMENTS.md maps only MIG-03 and OBS-05 to Phase 54; both are claimed by plans and satisfied.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
|------|------|---------|----------|--------|
| (none) | — | No TBD/FIXME/XXX in any phase-touched code file | — | Clean |

Post-phase gsd-code-review (54-REVIEW.md) found 1 Critical + 3 Warnings + 3 Info. All 4 Critical/Warning findings fixed with regression tests (54-REVIEW-FIX.md), commits confirmed on main:
- CR-01 (`679edc16`) — vendorGateCheck clear-path Status().Patch no-op → snapshot-before-mutate + fake-client regression test
- WR-01 (`10d94da2`, `e3ff724c`) — EventRecorder wired at all 5 dark dispatch chokepoints
- WR-02 (`07d50053`) — EVALUATOR span now reports verifier's own vendor/model
- WR-03 (`cf2fbb11`) — list/tuple-valued span attributes now redacted
The 3 Info findings (IN-01/02/03) are documented non-blocking style items, appropriately deferred.

### Human Verification Required

None outstanding. The one item that would normally require human verification — SC3's live Phoenix span-tree observation — was already performed as an in-phase live billable checkpoint (plan 54-05) and operator-signed-off (54-05-SUMMARY.md "Operator Sign-off Record: APPROVED, SC3 CLOSED"), with the evidence captured in 54-SC3-evidence/ (independently re-queried by the orchestrator via the Phoenix API on trace `5da7208961164ec6857973d103523168`). No re-litigation required per verification scope.

### Gaps Summary

No gaps. All three ROADMAP success criteria are true in the codebase:
- SC1/SC2 (MIG-03): the three inline `Vendor: "langgraph"` literals are gone, replaced by the generalized `ResolveProvider` → `resolveVendor`/`resolveVerifierVendor` chain; unsupported vendors fail fast at three layers (CRD admission enum, manager startup `ValidateVendor`, and per-dispatch `vendorGate` benign park).
- SC3 (OBS-05): both LangGraph image paths carry OpenInference LangChain instrumentation + a redacting OTLP exporter that extracts the W3C TRACEPARENT; `SelfInstruments` is now image-keyed and correctly gates reporter synthesis; the live billable proof produced real, correctly-sibling-parented native spans with `[REDACTED]` content in Phoenix, operator-approved.

A live-found defect (verifier Jobs never stamped TraceParent → orphan-root spans) was surfaced by the actual dispatch and root-fixed mid-proof (`e316b2b4`), then re-proven green in Runs 2/3 — validating the plan's own lesson that a green unit suite is necessary but not sufficient for observability wiring.

---

_Verified: 2026-07-22T05:10:00Z_
_Verifier: Claude (gsd-verifier)_
