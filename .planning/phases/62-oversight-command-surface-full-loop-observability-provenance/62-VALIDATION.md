---
phase: 62
slug: oversight-command-surface-full-loop-observability-provenance
status: planned
nyquist_compliant: true
wave_0_complete: true
created: 2026-08-06
updated: 2026-08-07
---

# Phase 62 — Validation Strategy

> Per-phase validation contract for feedback sampling during execution.

---

## Test Infrastructure

| Property | Value |
|----------|-------|
| **Framework** | go test (envtest via Ginkgo v2 + gomega); vitest for the dashboard SPA; pytest for the Python verifier mirror; kind for Layer B integration |
| **Config file** | Makefile targets (`test`, `test-int`, `test-langgraph-verifier`, `lint`, `verify-dashboard-freshness`) |
| **Quick run command** | `go test ./internal/controller/ ./internal/budget/ ./pkg/dag/ ./pkg/otelai/ ./cmd/tide/ -count=1` (scope to touched packages per task) |
| **Full suite command** | `make test-int` (cite MAKE_EXIT + `grep -nE '^--- FAIL\|^FAIL\s'`, never Ginkgo-SUCCESS-only) |
| **Estimated runtime** | quick ~60s; SPA vitest ~40s; full test-int ~15-25 min (kind Layer B) |
| **CI-only gates** | `make lint`, `make verify-dashboard-freshness`, `make verify-no-aggregates`, `make verify-no-rbac-wildcards`, `make verify-rbac-marker-discipline`, `make verify-dag-imports`, `make verify-import-firewall`, kind image-pin tests — swept and recorded by plan 62-14 Task 1 per the v1.0.10 binding constraint |

---

## Sampling Rate

- **After every task commit:** Run the touched-package `go test` scope (or the filtered `npm run test` for SPA tasks, or `make test-langgraph-verifier` for the Go↔Python golden co-bump task)
- **After every plan wave:** Run `make test` (Layer A) + `make lint`
- **Before `/gsd-verify-work`:** Full `make test-int` green in MAKE_EXIT + zero-FAIL form, plus the 62-14 Task 1 ci-gate sweep
- **Max feedback latency:** 120 seconds (quick scope)

---

## Per-Task Verification Map

| Task ID | Plan | Wave | Requirement | Threat Ref | Secure Behavior | Test Type | Automated Command | File Exists | Status |
|---------|------|------|-------------|------------|-----------------|-----------|-------------------|-------------|--------|
| T1 marker types | 62-01 | 1 | OVR-01/02/03 | T-62-01-03 | Negative allocation rejected at admission | unit | `go test ./api/v1alpha3/... -run 'TestCullMarker\|TestRescopeMarker\|TestBudgetEnvelope'` | ✅ new | ⬜ |
| T2 spec fields + vocabulary | 62-01 | 1 | OVR-01/02/03/04 | T-62-01-01/02 | CEL guards authored with the markers | unit | `go build ./... && go test ./api/v1alpha3/... ./internal/owner/...` | ✅ | ⬜ |
| T3 regen + CEL envtest | 62-01 | 1 | OVR-01/02 | T-62-01-01/02 | Un-cull and revision-rollback rejected by a live apiserver | envtest | `go test ./internal/controller/... -run 'TestOversightCEL\|CullMarkerImmutab'` | ✅ new | ⬜ |
| T1 ForwardReachable | 62-02 | 1 | OVR-01 | T-62-02-01 | Cyclic input terminates, never hangs a reconcile | unit | `go test ./pkg/dag/... && make verify-dag-imports` | ✅ new | ⬜ |
| T2 TotalReservedFor | 62-02 | 1 | OVR-03 | T-62-02-02 | Duplicate UIDs counted once | unit | `go test ./internal/budget/... -run TestReservationStore` | ✅ | ⬜ |
| T3 otelai attrs | 62-02 | 1 | OBS-06 | T-62-02-03/04 | Emitter cannot carry operator free text; zero refund omitted | unit | `go test ./pkg/otelai/...` | ✅ | ⬜ |
| T1 LoopPolicy removal | 62-03 | 2 | OVR-04 | T-62-03-03/04 | Structural field guard preserved unweakened | unit | `go test ./api/v1alpha3/... ./internal/controller/... -run 'LoopPolicy\|LoopStatus\|ResolveLoopPolicy'` | ✅ | ⬜ |
| T2 envelope + Python parity | 62-03 | 2 | OVR-04 | T-62-03-02 | Go↔Python seam re-proven in one commit | unit + pytest | `go test ./pkg/dispatch/... && make test-langgraph-verifier` | ✅ | ⬜ |
| T3 VerificationSpec.Evaluator + regen | 62-03 | 2 | OVR-04 | T-62-03-01 | Removed field prunes on apply, never 422s | unit + gate | `make manifests generate && git diff --exit-code -- api config && make lint` | ✅ | ⬜ |
| T1 cull cascade | 62-04 | 2 | OVR-01 | T-62-04-02/03/06 | Optimistic-locked marking; idempotent; bounded walk | envtest | `go test ./internal/controller/... -run CullCascade` | ✅ new | ⬜ |
| T2 in-flight Job kill | 62-04 | 2 | OVR-01 | T-62-04-01 | Sibling and completed Jobs survive | envtest (regression) | `go test ./internal/controller/... -run CullCascade` | ✅ new | ⬜ |
| T3 CullReconciler + RBAC | 62-04 | 2 | OVR-01 | T-62-04-04/05 | Predicate-gated watch; no wildcard RBAC | envtest + gate | `go test ./internal/controller/... -run 'CullController' && make verify-no-rbac-wildcards && make verify-rbac-marker-discipline` | ✅ new | ⬜ |
| T1 oversight span | 62-05 | 2 | OBS-06 | T-62-05-01/05 | No free text; nil project and TraceID error skip emission | unit | `go test ./internal/controller/... -run OversightSpan` | ✅ new | ⬜ |
| T2 tidepool enrichment | 62-05 | 2 | OBS-06 | T-62-05-02 | Existing enrichment assertions unmodified | unit | `go test ./internal/controller/... -run 'Enrichment\|SpanEmission'` | ✅ | ⬜ |
| T3 promotion spans + recipes | 62-05 | 2 | OBS-06 | T-62-05-03/04 | Emission gated on the transition edge; never blocks reconcile | unit | `go test ./internal/systemloop/...` | ✅ new | ⬜ |
| T1 ParseKindName | 62-06 | 2 | OVR-01/04 | T-62-06-01/02 | 8+ rejection cases before any apiserver call | unit | `go test ./cmd/tide/... -run 'ParseKindName\|GetNode'` | ✅ new | ⬜ |
| T2 cull preview + force gate | 62-06 | 2 | OVR-01 | T-62-06-03/04 | Refuses without --force; List errors surfaced | unit | `go test ./cmd/tide/... -run Cull` | ✅ new | ⬜ |
| T3 cull patch + authoritative echo | 62-06 | 2 | OVR-01 | T-62-06-03 | Admission message surfaced verbatim | unit | `go test ./cmd/tide/...` | ✅ new | ⬜ |
| T1 Task leaf cost | 62-07 | 3 | OVR-03 | T-62-07-05 | Written at the existing once-only terminal commit point | envtest | `go test ./internal/controller/... -run 'CostCents\|RollUp'` | ✅ | ⬜ |
| T2 subtree derivation | 62-07 | 3 | OVR-03 | — | No cached aggregate introduced | unit + gate | `go test ./internal/budget/... && make verify-no-aggregates` | ✅ new | ⬜ |
| T3 cull refund | 62-07 | 3 | OVR-01/03 | T-62-07-01/02/03/04/06 | Marker-before-side-effect; measure-before-release; floored at zero | envtest (RED-first) | `go test ./internal/controller/... -run 'CullRefund\|CullCascade'` | ✅ new | ⬜ |
| T1 rescope hold | 62-08 | 3 | OVR-02 | T-62-08-02/05 | Artifact pushed before re-dispatch; per-revision idempotency | envtest | `go test ./internal/controller/... -run Rescope` | ✅ new | ⬜ |
| T2 unconditional park | 62-08 | 3 | OVR-02 | T-62-08-03/04 | Gate resolver untouched; no-regression case pinned | envtest | `go test ./internal/controller/... -run 'Rescope\|Gate\|Park'` | ✅ | ⬜ |
| T3 supersede on approval | 62-08 | 3 | OVR-02 | T-62-08-01 | Hold released only after the cascade completes | envtest (RED-first) | `go test ./internal/controller/... -run 'RescopeSupersede\|Rescope'` | ✅ new | ⬜ |
| T1 tide rescope | 62-09 | 3 | OVR-02/04 | T-62-09-01/02/03/04 | Path validated, size capped, marker after write success | unit | `go test ./cmd/tide/... -run Rescope` | ✅ new | ⬜ |
| T2 tide budget set/move | 62-09 | 3 | OVR-03/04 | T-62-09-05/06 | Validation before both patches; crash under-allocates | unit | `go test ./cmd/tide/... -run Budget` | ✅ new | ⬜ |
| T3 describe-budget + register | 62-09 | 3 | OVR-03 | — | Existing project block byte-identical | unit | `go test ./cmd/tide/...` | ✅ | ⬜ |
| T1 scoped BudgetExhausted | 62-10 | 4 | OVR-03 | T-62-10-02/03 | Sticky across an envelope raise; fail-closed time fence | envtest (RED-first) | `go test ./internal/controller/... -run BudgetEnvelope` | ✅ new | ⬜ |
| T2 checkOversightHolds | 62-10 | 4 | OVR-01/02/03 | T-62-10-01/04/05/06 | Fail-closed ancestor Get; terminal before recoverable | envtest + gate | `go test ./internal/controller/... -run 'OversightHolds\|DispatchHolds' && make verify-no-rbac-wildcards` | ✅ new | ⬜ |
| T3 node-scoped resume | 62-10 | 4 | OVR-03 | T-62-10-03 | Fence stamped only when the condition was present | unit | `go test ./cmd/tide/... -run Resume` | ✅ | ⬜ |
| T1 SubtreeSpendIndex | 62-11 | 4 | OVR-03 | T-62-11-04 | Bounded List count; shared Job filter, no drift | unit | `go test ./internal/budget/...` | ✅ | ⬜ |
| T2 dashboard payload | 62-11 | 4 | OVR-01/02/03 | T-62-11-01/05 | GET-only invariant untouched; no refund field | unit | `go test ./cmd/dashboard/...` | ✅ | ⬜ |
| T1 SPA vocabulary + node dim | 62-12 | 5 | OVR-01/02/03 | — | Culled precedence over stale conditions | vitest | `cd dashboard/web && npm run test -- --run StatusBadge ConditionBadge TideNodeShell` | ✅ | ⬜ |
| T2 gauge + oversight section | 62-12 | 5 | OVR-01/02/03 | T-62-12-01/02 | Zero fetch handlers; copied commands match shipped flags | vitest | `cd dashboard/web && npm run test -- --run BudgetEnvelopeSection OversightSection NodeDetailPanel` | ✅ new | ⬜ |
| T3 strip + drawer + embed | 62-12 | 5 | OVR-01/02 | T-62-12-03/04/SC | Freshness gate green; zero new npm packages | vitest + gate | `cd dashboard/web && npm run test -- --run ApproveStrip TaskDetailDrawer && make verify-dashboard-freshness` | ✅ | ⬜ |
| T1 kind fixtures + cull kill | 62-13 | 5 | OVR-01/05 | T-62-13-01/04 | Sibling pod asserted alongside the killed one | kind (Layer B) | `go test ./test/integration/kind/... -run TestOversightCullKillsInFlightPod` | ✅ new | ⬜ |
| T2 kind budget + rescope holds | 62-13 | 5 | OVR-01/05 | T-62-13-01/02 | Sticky park asserted; sibling dispatch asserted | kind (Layer B) | `go test ./test/integration/kind/... -run TestOversight` | ✅ new | ⬜ |
| T1 ci-gate sweep | 62-14 | 6 | OVR-05/OBS-06 | — | Every ci.yaml-only gate run inside the phase | gate sweep | `make lint && make verify-dashboard-freshness && make verify-no-aggregates && make verify-no-rbac-wildcards && make verify-rbac-marker-discipline && make verify-dag-imports && make verify-import-firewall` | ✅ | ⬜ |
| T2 live three-verb + Phoenix | 62-14 | 6 | OVR-05/OBS-06 | T-62-14-01..05 | Credential scan; stub-only; teardown recorded | manual (see Manual-Only) | — (human-check) | ❌ manual | ⬜ |
| T3 operator review | 62-14 | 6 | OVR-05/OBS-06 | T-62-14-04 | No self-approval | checkpoint | — (human-check) | ❌ manual | ⬜ |

*Status: ⬜ pending · ✅ green · ❌ red · ⚠️ flaky*

---

## Wave 0 Requirements

- [x] No separate Wave 0 needed. Every phase requirement is covered by existing infrastructure (envtest Ginkgo suites, the kind Layer B harness, the SPA vitest suite, the pytest parity suite, and the Go-emitted golden pair). Each plan authors its own new test file as part of the task that needs it, RED-first for every defect-class guard (settlement-once markers, measure-before-release ordering, optimistic-lock patches, sticky park, hold-before-release ordering) per house convention.

*Existing infrastructure covers all phase requirements.*

---

## Manual-Only Verifications

| Behavior | Requirement | Why Manual | Test Instructions |
|----------|-------------|------------|-------------------|
| Live stub-subagent proof: mid-flight cull (kills + refunds), rescope re-plan parks under an `auto` gate profile, envelope breach parks only its subtree | OVR-05 | Needs a live cluster with in-flight pods, a real planner re-run, and cross-milestone dependents (D-14: stub subagents, live kind) | Plan 62-14 Task 2: fresh single-node kind cluster per the constrained-VM recipe; two-Milestone fixture with a cross-branch dependency and an unrelated sibling; exercise the three verbs; capture quoted `kubectl` output; tear down |
| Phoenix query recipes return the three provenance shapes | OBS-06 | Queryability needs a live Phoenix instance (D-15: fed by the SAME proof cluster) | Plan 62-14 Task 2: deploy Phoenix per `docs/observability.md`, port-forward, run each documented recipe verbatim, capture returned span attributes; fix the recipe in-place if it does not work as written |
| Dashboard oversight rendering and copy-command correctness | OVR-01/02/03 | Visual glance treatment and clipboard behavior are not assertable in vitest alone | Plan 62-14 Task 2: load the dashboard against the proof cluster, capture the dimmed culled subtree, the envelope gauge, and the Oversight buttons; paste one copied command and confirm it runs as pasted |
| Operator sign-off on the evidence bundle | OVR-05 | Human authority: evidence informs, the human decides | Plan 62-14 Task 3 (blocking checkpoint) |

---

## Validation Sign-Off

- [x] All tasks have `<automated>` verify or are listed under Manual-Only with a live-proof owner
- [x] Sampling continuity: no 3 consecutive tasks without an automated verify (the only manual pair is 62-14 T2/T3, immediately preceded by T1's automated gate sweep)
- [x] Wave 0 covers all MISSING references (none — existing infrastructure suffices)
- [x] No watch-mode flags (`npm run test -- --run` is single-shot)
- [x] Feedback latency < 120s for the quick scope
- [x] `nyquist_compliant: true` set in frontmatter

**Approval:** planned 2026-08-07
