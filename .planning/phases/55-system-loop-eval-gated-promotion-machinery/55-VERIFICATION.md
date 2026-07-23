---
phase: 55-system-loop-eval-gated-promotion-machinery
verified: 2026-07-23T00:00:00Z
status: passed
score: 7/7 must-haves verified
overrides_applied: 0
re_verification:
  previous_status: none
  previous_score: n/a
requirements_verified: [SYS-01, SYS-03, SYS-04]
documented_limitations:
  - item: "SystemExperiment.Status.CostCents settles to 0 for every dispatch — SumSettledEvalSpend (the SYS-04 cumulative real-dollar tally) is therefore inert"
    root_cause: "tide-langgraph-verifier's EnvelopeOut.Usage has never been populated by the Python image (pre-existing, predates Phase 55, also affects the Task loop's verify-completion cost rollup)"
    disposition: "Documented in deferred-items.md D-1; operator-reviewed and accepted during live-proof sign-off 2026-07-22; the reserve/settle/cap/halt machinery itself is complete and envtest-proven (injected CostCents=42 → SumSettledEvalSpend=42). Not a Phase 55 stub — an upstream image data gap."
---

# Phase 55: System Loop — Eval-Gated Promotion Machinery — Verification Report

**Phase Goal:** A generic candidate (template/prompt/runtime/config change) can be dispatched through the eval harness, compared against a trailing baseline, and parked for human promotion approval with the eval evidence as review context — evidence is necessary, human approval is sufficient — leaving a recorded, rollback-tested artifact trail; the mechanism every subsequent migration rung rides.

**Verified:** 2026-07-23
**Status:** passed
**Re-verification:** No — initial verification

## Goal Achievement

### Observable Truths

| #   | Truth | Status | Evidence |
| --- | ----- | ------ | -------- |
| 1 | SC1 — A candidate is evaluated against a trailing baseline, produces an evidence packet that parks at the existing approval-gate machinery for the human promotion decision (never autonomous), with recorded candidate identity/version and experiment outcome | ✓ VERIFIED | `experiment_completion.go:patchRunningTerminal` classifies verdict fail-closed via shared `pkgdispatch.ClassifyVerdict`, records `Status.Evaluation` (EvaluationSummary embed) + `CostCents`, and on APPROVED parks at `LevelPhaseAwaitingApproval` with the literal `tide approve <proj> --system <exp>` message. Dispatch records `CandidateIdentity`/`CandidateVersion`/`CandidateKind`/`CandidateTarget` (controller L530-538). Promotion happens ONLY inside the `gates.CheckApprove(exp,"system")` branch (`experiment_controller.go:586-655`). Live-proven: `55-LIVE-evidence/sys01-park-awaiting-approval.yaml` (real APPROVED verdict, 5 findings) → `sys01-approve-transcript.txt` → `sys01-post-approve-succeeded.yaml`. |
| 2 | SC2 — Reverting a promoted candidate is a tested, one-step rollback | ✓ VERIFIED | `promotion.go:ApplyRollback` restores the exact recorded `Level/Field/PreviousValue` (never re-derived), including nil-tier collapse for byte-identical restore (L228-249). `reconcileSucceeded` fires on a single `tideproject.k8s/rollback-system=true` annotation. Envtest round-trip deep-equals pre-promotion `Spec.Subagent` for both nil-tier and set-tier cases; live diff `promotion-rollback-diff.txt` is empty (byte-identical restore). |
| 3 | SC3 — A candidate touching its own evaluator/baseline/fixtures is hard-blocked (structural, manifest intersection not prompt), never silently promoted | ✓ VERIFIED | `manifest_intersection.go` is a pure boundary-safe set/prefix check (`internal/eval/` never matches `internal/evalx/`), with WR-03 fail-closed on absolute/`..`-escaping paths (L97). Enforced at `reconcilePending` step 3 (L272-275) — TERMINAL `ManifestBlocked` BEFORE any Job/reservation. Live: `sys03-manifest-blocked.yaml` (candidate touching `internal/eval/render_test.go` → ManifestBlocked) + `sys03-sys04-zero-jobs.txt` (0 evaluator Jobs). CEL rule in CRD also requires a promotion target for config/runtime kinds. |
| 4 | SC4 — Eval spend reserves/settles against a capped eval budget distinct from production `BudgetCents`; exhausting it halts experiments without touching production dispatch | ✓ VERIFIED (see documented limitation) | Separate `BudgetConfig.EvalCapCents` field; second `budget.NewReservationStore()` in `main.go` (grep=2); `EvalHeadroom` fail-closes on cap≤0 (D-D). Halt (`ConditionEvalBudgetHalt`) stamped on the SystemExperiment only — `dispatch_helpers.go` has 0 references (isolation grep). Sticky-halt + explicit `tide resume --system` (post-plan operator-directed fix). Live: `sys04-eval-budget-not-configured.yaml` (halt on unset cap) + `sys04-production-isolation.txt` (project's own Task cascade reached Succeeded during the halt). CR-01 fix keeps eval Jobs out of the production store on restart. **Limitation:** settled `CostCents`=0 (see below) makes the cumulative real-dollar tally inert; the estimate-based reservation + concurrency-1 cap still bound live spend. |
| 5 | Structural isolation invariants hold on the assembled tree | ✓ VERIFIED | `grep` proven: `ConditionEvalBudgetHalt` in `dispatch_helpers.go` = 0; `internal/systemloop` imports neither `internal/eval` nor `internal/controller` (0/0); `internal/eval` does not import `internal/systemloop` (0); `"system"` never enters any `GatePolicy` vocabulary in `internal/gates`/`api/v1alpha3`. |
| 6 | Sticky eval-budget halt requires explicit operator resume (post-plan hazard fix) | ✓ VERIFIED | `reconcilePending` L294-358: a set halt never auto-clears on headroom; only `AnnotationSystemResume` (one-shot) resumes. `tide resume --system` CLI verb (`resume.go:resumeSystem`) refuses on a non-halted experiment, validates `Spec.ProjectRef`, mutually exclusive with `--retry-failed`. Envtest hazard-closure spec (cap raised → 3× reconcile → 0 Jobs, halt stays True) + live re-check `sys04-sticky-halt-no-autodispatch.txt` (95s / 18 samples, 0 dispatch). |
| 7 | Manager wiring: both reconcilers live with a structurally-separate eval pool | ✓ VERIFIED | `cmd/manager/main.go`: 2× `NewReservationStore()`, `systemloop.CandidateReconciler` + `systemloop.ExperimentReconciler` registered (grep=2), `ExperimentReconciler` serialized `MaxConcurrentReconciles:1` (WR-05). `go build ./...` exits 0. |

**Score:** 7/7 truths verified

### Required Artifacts

| Artifact | Expected | Status | Details |
| -------- | -------- | ------ | ------- |
| `api/v1alpha3/system_candidate_types.go` | SystemCandidate CRD, CEL target rule, CandidateIdentity | ✓ VERIFIED | Kind enum template;prompt;runtime;config, ChangedPaths MaxItems=100, Identity{Model,PromptVersion,RuntimeVersion} |
| `api/v1alpha3/system_experiment_types.go` | SystemExperiment CRD, EvaluationSummary embed, PromotionRecord + WR-02 snapshot | ✓ VERIFIED | `Evaluation *EvaluationSummary`, `PromotionRecord{...PreviousValue *string}`, `CandidateKind`/`CandidateTarget` snapshot, `CostCents` |
| `api/v1alpha3/project_types.go` BudgetConfig.EvalCapCents | Distinct capped eval pool field | ✓ VERIFIED | `EvalCapCents int64` json `evalCapCents,omitempty`, fail-closed docs |
| `internal/systemloop/manifest_intersection.go` | SYS-03 structural check | ✓ VERIFIED | boundary-safe + WR-03 fail-closed, pure functions |
| `internal/systemloop/eval_budget.go` | SYS-04 pool math + halt helpers | ✓ VERIFIED | EvalHeadroom (cap≤0 fail-closed), SumSettledEvalSpend, Set/Check/ClearEvalBudgetHalt on the experiment |
| `internal/systemloop/experiment_controller.go` | Pending→dispatch pipeline + approve/reject/rollback arms | ✓ VERIFIED | 42KB, full pipeline; block/halt precede dispatch; promotion behind approve gate |
| `internal/systemloop/experiment_completion.go` | Fail-closed verdict read + park | ✓ VERIFIED | ClassifyVerdict reuse, evidence packet, AwaitingApproval park, GC'd-Job recovery (WR-06) |
| `internal/systemloop/promotion.go` | ApplyPromotion/Rollback/Reapply/FromSnapshot | ✓ VERIFIED | record-before-apply, by-kind split (levelsPatch/git), exact-tier rollback |
| `internal/subagent/common/templates/system_verifier.tmpl` | Candidate-vs-baseline evaluator prompt | ✓ VERIFIED | verdict semantics + coverage findings + no-tool-access paragraph (live fix) + GateDecision output |
| `cmd/tide/approve.go` approveSystem + `cmd/tide/resume.go` resumeSystem | Explicit-target human write paths | ✓ VERIFIED | ProjectRef + phase/halt validation; patchApproveLevel / AnnotationSystemResume |
| `cmd/manager/main.go` | Reconciler + eval-store wiring | ✓ VERIFIED | 2 stores, 2 reconcilers, serial experiment reconciler |
| `config/crd/bases/` + `config/rbac/role.yaml` | Generated CRDs + RBAC | ✓ VERIFIED | 2 CRD yamls with CEL; 5 RBAC rule hits |

### Key Link Verification

| From | To | Via | Status | Details |
| ---- | -- | --- | ------ | ------- |
| experiment_controller.go | manifest_intersection.go | ComputeManifestIntersection before dispatch | ✓ WIRED | called at Pending step 3, precedes any BuildJobSpec |
| experiment_controller.go | podjob BuildJobSpec | JobKindVerifier seam | ✓ WIRED | dispatch() builds a JobKindVerifier Job (no estimated-cost label) |
| experiment_controller.go AwaitingApproval arm | internal/gates CheckApprove/ConsumeApprove | promotion only on human annotation | ✓ WIRED | ApplyPromotion(FromSnapshot) strictly inside the approve branch |
| promotion.go | Project.Spec.Subagent.Levels | MergeFrom spec patch on resolved tier | ✓ WIRED | levelConfigPointer + setLevelField, record-before-apply |
| system_experiment_types.go | loop_types.go EvaluationSummary | embedded Phase-49 contract | ✓ WIRED | `Evaluation *EvaluationSummary`, never a fork |
| main.go | ExperimentDeps | second ReservationStore + ResolveProvider closure | ✓ WIRED | eval store never handed to a production reconciler |

### Behavioral Spot-Checks

| Behavior | Command | Result | Status |
| -------- | ------- | ------ | ------ |
| Whole tree compiles | `go build ./...` | exit 0 | ✓ PASS |
| systemloop unit + envtest suite | `go test ./internal/systemloop/` (KUBEBUILDER_ASSETS set) | ok, 10.9s | ✓ PASS |
| CLI approve/resume | `go test ./cmd/tide/ -run 'TestApprove|TestResume'` | exit 0, ok | ✓ PASS |
| API schema (system types) | `go test ./api/v1alpha3/...` | exit 0, ok | ✓ PASS |
| Isolation: halt invisible to production dispatch | `grep -c ConditionEvalBudgetHalt internal/controller/dispatch_helpers.go` | 0 | ✓ PASS |
| Isolation: no eval/controller import in systemloop | grep import counts | 0 / 0 | ✓ PASS |
| langgraph verdict fix present | grep `parse_gate_decision` + `level=="system"` | present in verdict.py/__main__.py | ✓ PASS |

### Requirements Coverage

| Requirement | Source Plan | Description | Status | Evidence |
| ----------- | ----------- | ----------- | ------ | -------- |
| SYS-01 | 55-01/03/04/05/06/07/08 | Generic eval-gated promotion machinery, evidence packet parks for human, TESTED rollback, recorded identity/version | ✓ SATISFIED | Truths 1, 2; live SYS-01 proof; REQUIREMENTS.md marks Complete |
| SYS-03 | 55-01/02/04/08 | Structural anti-gaming via manifest intersection, never prompt | ✓ SATISFIED | Truth 3; live ManifestBlocked with 0 Jobs |
| SYS-04 | 55-01/02/04/07/08 | Capped eval budget via reservation accounting, halts experiments not production | ✓ SATISFIED (with documented limitation) | Truths 4, 5, 6; live isolation proof; CostCents=0 upstream gap documented (D-1) |

All three declared requirement IDs are accounted for. No orphaned requirements: REQUIREMENTS.md maps only SYS-01/03/04 to Phase 55 and all three appear across the plans' `requirements` frontmatter. SYS-02 (LangGraph rung consumer) is explicitly a later-phase consumer (Phase 57), not Phase 55 scope.

### Anti-Patterns Found

| File | Line | Pattern | Severity | Impact |
| ---- | ---- | ------- | -------- | ------ |
| (none) | — | No TBD/FIXME/XXX in any non-test systemloop or system_*_types.go file | — | Clean |
| (none) | — | No TODO/HACK/PLACEHOLDER/"not implemented" in non-test systemloop | — | Clean |
| (none) | — | No debt markers in langgraph-verifier modified files | — | Clean |

No blocker anti-patterns. Placeholder switch-arm doc-comments referenced follow-on plans during development but the arms are now fully implemented (approve/reject/rollback/completion all substantive).

### Documented Limitation (not a gap — pre-existing, accepted)

**`SystemExperiment.Status.CostCents` settles to 0 for real dispatches.** `cmd/tide-langgraph-verifier`'s `EnvelopeOut.Usage` has never been populated by the Python image — a pre-existing defect predating Phase 55 that also affects the Task loop's own verify-completion cost rollup. Consequence: `SumSettledEvalSpend` (the SYS-04 cumulative real-dollar tally) sums to 0 regardless of real spend, so the real-dollar exhaustion guarantee is currently inert; the flat per-dispatch `ReserveEstimateCents` reservation plus the concurrency-1 cap are what bound live spend today.

This is NOT a Phase 55 stub: the reserve/settle/cap/halt machinery is complete and envtest-proven (a spec injects `Usage.EstimatedCostCents=42` and asserts `SumSettledEvalSpend`→42 and the headroom math). The gap is entirely upstream data population. It was surfaced honestly in `55-LIVE-evidence/sys01-costcents-gap.txt`, written up in `deferred-items.md` D-1, and reviewed + accepted by the operator during live-proof sign-off (2026-07-22). No later roadmap phase (56–63) schedules the langgraph usage-extraction fix; the recommended follow-up remains an open, tracked quick-task. Surfaced here for continued visibility, not as a blocking gap.

### Human Verification Required

None outstanding. The phase's own blocking checkpoint (`55-08` Task 3, `checkpoint:human-verify`) executed the live billable proof on a `tide-test` kind cluster and the operator responded "Approved" on 2026-07-22, recorded in `55-LIVE-evidence/EVIDENCE.md` truth #4 and `55-08-SUMMARY.md`. All four roadmap success criteria were witnessed on the shipped path (evidence-parked human promotion, one-step rollback, structural anti-gaming block, eval-budget isolation), plus a fourth operator-directed root-cause fix (sticky halt) proven with a live re-check.

### Gaps Summary

No blocking gaps. All 7 observable truths VERIFIED; all 3 requirements SATISFIED; build and every relevant test suite green (systemloop unit+envtest, CLI, API schema); all four structural isolation invariants grep-proven on the assembled tree; the code-review pass (1 Critical + 8 Warnings) was fully root-fixed with tests (`8bad9009..74cfbb0e`); the operator-directed post-plan sticky-halt hazard was fixed and live-re-checked; and the operator signed off on the live billable proof. The single documented limitation (settled `CostCents`=0) is a pre-existing, cross-cutting, operator-accepted upstream image gap with a complete-and-tested machinery underneath — recorded for visibility, not blocking phase closure.

---

_Verified: 2026-07-23_
_Verifier: Claude (gsd-verifier)_
