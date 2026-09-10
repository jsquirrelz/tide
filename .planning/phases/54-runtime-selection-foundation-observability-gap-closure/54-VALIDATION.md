---
phase: 54
slug: runtime-selection-foundation-observability-gap-closure
status: approved
nyquist_compliant: true
wave_0_complete: false
created: 2026-07-21
---

# Phase 54 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | Go stdlib `testing` + Ginkgo v2.28/Gomega (kind suite) · pytest 9.1.1 (`cmd/tide-langgraph-verifier/pyproject.toml`, `testpaths = ["verifier/tests"]`) |
| **Config file** | existing — `internal/controller/dispatch_helpers_test.go` table-test pattern (`TestResolveImage_*`) is the Go template; `verifier/tests/` is the Python home |
| **Quick run command** | `go test ./internal/controller/... ./pkg/dispatch/... -run TestResolveVendor` · `cd cmd/tide-langgraph-verifier && .venv/bin/python -m pytest verifier/tests/test_tracing.py -x -q` |
| **Full suite command** | `make test` (envtest) + `make test-langgraph-verifier` + `make verify-langgraph-pins` + `make lint` |
| **Estimated runtime** | ~120 seconds (quick subsets <15s) |

---

## Sampling Rate

- **After every task commit:** Run `go test ./internal/controller/... ./pkg/dispatch/...` (fast subset) + `pytest verifier/tests/ -x -q`
- **After every plan wave:** Run `make test` + `make test-langgraph-verifier` + `make verify-langgraph-pins` + `make lint`
- **Before `/gsd:verify-work`:** Full suite green + `make manifests generate` zero-diff + SC3 live-proof checkpoint signed off
- **Max feedback latency:** 120 seconds

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| TBD | — | — | MIG-03 | T-V5 | CEL enum rejects unrecognized Vendor at admission | envtest | `go test ./internal/controller/... -run 'TestProject.*VendorCEL'` | ❌ W0 | ⬜ pending |
| TBD | — | — | MIG-03 | T-V1 | Manager exits fail-closed on unrecognized `TIDE_DEFAULT_VENDOR_*`/`TIDE_VERIFIER_VENDOR` | unit | `go test ./cmd/manager/... -run TestParseVendorDefaults` | ❌ W0 | ⬜ pending |
| TBD | — | — | MIG-03 | — | 3-tier vendor precedence resolves at every tier | unit | `go test ./internal/controller/... -run TestResolveVendor -v` | ❌ W0 | ⬜ pending |
| TBD | — | — | MIG-03 | T-DoS | Recognized-but-not-enabled vendor parks benignly with `UnsupportedVendor` condition, never `Failed` | envtest | `go test ./internal/controller/... -run TestUnsupportedVendor` | ❌ W0 | ⬜ pending |
| TBD | — | — | MIG-03 | — | `SelfInstruments` re-keyed off image/framework; existing suite updated | unit | `go test ./pkg/dispatch/... -run TestSelfInstruments -v` | ✅ (edit) | ⬜ pending |
| TBD | — | — | OBS-05 | T-V8 | Go+Python redact-then-truncate byte-identical vs shared golden fixture | unit ×2 | `go test ./internal/reporter/... -run TestRedactTruncateGolden` + `pytest verifier/tests/test_tracing.py::test_redact_truncate_golden -x -q` | ❌ W0 | ⬜ pending |
| TBD | — | — | OBS-05 | — | Instrumentor registered; TRACEPARENT extracted; spans parent correctly | unit (mock exporter) | `pytest verifier/tests/test_tracing.py::test_instrumentor_parents_under_traceparent -x -q` | ❌ W0 | ⬜ pending |
| TBD | — | — | OBS-05 | — | ADAPT-01 seam stays green (no double emission) | unit | `go test ./cmd/tide-reporter/... -run TestAdapterSeam_SelfInstrumentingRuntimeNoDuplicateSpans` | ✅ | ⬜ pending |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

All Wave 0 gaps are satisfied **inline by plan tasks** (no separate Wave 0 plan needed — assignment verified by plan-checker):

- [x] `internal/controller/dispatch_helpers_test.go` — `TestResolveVendor_*` table tests mirroring `TestResolveImage_*` → 54-01 Task 2
- [x] `internal/controller/unsupported_vendor_test.go` — bidirectional set/clear coverage mirroring `budget_blocked_test.go` → 54-03 Task 3
- [x] `pkg/dispatch/vendor_registry.go` + `vendor_registry_test.go` — enabled-vendor registry → 54-01 Task 1
- [x] `pkg/dispatch/testdata/message_redaction_golden.json` — shared golden fixture (D-10 cross-language proof, `gate_decision_golden.json` shape) → 54-02 Task 1
- [x] `internal/reporter/tracesynth_test.go` — Go-side golden-fixture consumer → 54-02 Task 1
- [x] `cmd/tide-langgraph-verifier/verifier/tests/test_tracing.py` — Python-side golden consumer + instrumentor/propagation tests → 54-02 Tasks 1–2
- [x] `cmd/manager/env_test.go` — vendor-defaults parsing coverage → 54-01 Task 3
- [x] Framework install: none — pytest/Ginkgo/envtest present; 4 new Python runtime deps land via `uv pip compile` → 54-02 Task 2

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live LangGraph dispatch produces Phoenix-visible, correctly-parented spans (SC3) | OBS-05 | Billable live run + visual Phoenix query; mirrors Phase 51 `51-HUMAN-UAT.md` shape | Build+load instrumented verifier image into kind; deploy self-hosted Phoenix (Phase 47 recipe); apply live-proof fixture Task; watch verifier dispatch; query Phoenix for spans under the dispatch trace ID |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or Wave 0 dependencies
- [x] Sampling continuity: no 3 consecutive tasks without automated verify
- [x] Wave 0 covers all MISSING references (satisfied inline by plan tasks)
- [x] No watch-mode flags
- [x] Feedback latency < 120s
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** approved 2026-07-21 (plan-checker verified checks 8a–8d pass; warnings W1/W2 advisory, recorded in plan set)
