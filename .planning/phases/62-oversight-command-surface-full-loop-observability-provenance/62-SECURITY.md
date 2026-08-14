---
phase: 62
slug: oversight-command-surface-full-loop-observability-provenance
status: verified
threats_open: 0
asvs_level: 1
created: 2026-08-13
---

# Phase 62 — Security

> Per-phase security contract: threat register, accepted risks, and audit trail.
>
> Register authored at plan time across all 18 plans' `<threat_model>` blocks
> (62-01 … 62-18). This audit verifies each declared mitigation exists in the
> implementation at current HEAD (`main`, post code-review fix pass). Where a
> mitigation moved or was hardened by a later review fix (WR-01, IN-07,
> 62-13/62-17 gap closures), the row is CLOSED against where the protection
> lives now, with the move noted.

---

## Trust Boundaries

Union of the boundaries declared across the 18 plan threat models.

| Boundary | Description | Data Crossing |
|----------|-------------|---------------|
| operator kubectl/CLI → apiserver | Marker values (cull/rescope/budget), reason text, revisions, money ceilings enter cluster state; K8s RBAC is the sole authorization layer | operator free text, int64 cents, revisions |
| apiserver → controllers | Stored spec values drive reconcilers that kill Jobs/Pods and move money ceilings | markers, budget envelopes |
| cull/rescope cascade → batch/v1 Jobs + budget envelopes | Controller deletes workloads it does not own directly and writes ceilings on operator-owned objects | Job deletion, spec.budget patches |
| controller → OTLP collector → self-hosted Phoenix | Span attributes leave the cluster into an observability store that ships auth-off in the dev recipe | verbs, kind/name, machine reasons, refund cents |
| tide CLI → project PVC (writer Pod) | Operator-supplied goal-file bytes land in the workspace a paid agent reads as its prompt | artifact bytes (base64, capped) |
| dashboard SA → apiserver; browser → dashboard API | Unauthenticated GET-only read surface; SA read grant widened to batch/jobs | per-node spend figures, condition messages |
| dashboard SPA → operator clipboard | UI hands the operator commands pasted into an authenticated shell | tide CLI command strings |
| test/proof clusters → LLM provider; evidence bundles → repository | A misconfigured fixture could spend real money; captured output could carry secrets | provider keys, signing keys, spend |

---

## Threat Register

Dispositions: 86 mitigate · 28 accept · 1 transfer. All 115 CLOSED.

### 62-01 — Oversight marker schema (CRD types + CEL)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-01-01 | Tampering | `spec.culled` immutability | mitigate | CEL `!has(oldSelf.culled) \|\| (has(self.culled) && self.culled == oldSelf.culled)` on all four kinds: `api/v1alpha3/milestone_types.go:23`, `phase_types.go:23`, `plan_types.go:23`, `task_types.go:369` | closed |
| T-62-01-02 | Tampering | `spec.rescope.revision` replay | mitigate | CEL `self.rescope.revision >= oldSelf.rescope.revision` on milestone/phase/plan/project: `milestone_types.go:24`, `phase_types.go:24`, `plan_types.go:24`, `project_types.go:522` | closed |
| T-62-01-03 | DoS | negative/absurd `allocatedCents` | mitigate | `+kubebuilder:validation:Minimum=0` at `api/v1alpha3/oversight_types.go:130`; ceiling-only semantics (D-12b) | closed |
| T-62-01-04 | Info Disclosure | operator note text → span attributes | mitigate | `oversightEvent` structurally has no free-text field (`internal/controller/oversight_span.go:51-70`); all five construction sites audited — every `Reason:` is a machine constant (`cull_refund.go:566` via `cullSeedSpanReason`, `budget_envelope.go:203`, `rescope_supersede.go:154`, `rescope_hold.go:305`, `oversight_resume_span.go:135`); pinned by `TestSynthesizeOversightSpanNoFreeTextField` (`oversight_span_test.go:187`) | closed |
| T-62-01-SC | Tampering | supply chain | accept | Zero new packages — see Accepted Risks AR-62-SC | closed |

### 62-02 — Reachability + reservation primitives + span attrs

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-02-01 | DoS | `ForwardReachable` on cyclic edges | mitigate | Visited-set guard, each node enqueued at most once: `pkg/dag/reachability.go:48-65`; `CycleTerminates` case in `reachability_test.go:68` | closed |
| T-62-02-02 | Tampering | double-counted reservation via dup UIDs | mitigate | `seen` dedup map in `TotalReservedFor` (`internal/budget/reservation.go:220-229`); test table at `reservation_test.go:266+` | closed |
| T-62-02-03 | Info Disclosure | operator free text → spans | transfer | Transferred to 62-05's emitter design; transfer target implemented: `oversightEvent` carries only kind/name, verb enum, machine reason, int64 (`oversight_span.go:51-70`, D-62-05a doc comment) | closed |
| T-62-02-04 | Repudiation | fabricated zero refund on spans | mitigate | `otelai.OversightEvent` appends refund attr only when `refundCents > 0` (`pkg/otelai/attrs.go:590-592`); `TestSynthesizeOversightSpanRefundOmittedAtZero` (`oversight_span_test.go:132`) | closed |
| T-62-02-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-03 — LoopPolicy field removal (evaluator/autonomy)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-03-01 | DoS | old manifests still setting removed keys | accept | Apiserver prunes unknown fields on structural-schema CRDs — AR-62-03-01 | closed |
| T-62-03-02 | Tampering | Go↔Python envelope desync | mitigate | Python side never typed the field (zero grep hits under `cmd/tide-langgraph-verifier/`), `envelope_in_golden.json` unchanged, `make test-langgraph-verifier` green (287 passed) — recorded 62-03-SUMMARY.md:75; zero `EvaluatorRef` residue at HEAD (verified this audit) | closed |
| T-62-03-03 | Repudiation | weakened test hiding blast radius | mitigate | `TestLoopStatus_NoForbiddenFields` preserved at `api/v1alpha3/loop_types_test.go:147` | closed |
| T-62-03-04 | EoP | removing a field a gate silently depended on | mitigate | Grep-verified zero resolvers pre-removal (62-03-SUMMARY.md:77); `gates.EvaluatePolicy` intact at `internal/gates/policy.go:71` | closed |
| T-62-03-SC | Tampering | supply chain | accept | AR-62-SC (venv rebuilt from existing pinned lockfiles) | closed |

### 62-04 — Cull cascade controller

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-04-01 | Tampering | over-broad Job deletion | mitigate | **Mitigation evolved (WR-01 + 62-13 gap closure), protection stronger at HEAD:** kill filter = namespace-scoped List (namespace-per-project tenancy) + controller-owner-UID membership in culled set + terminal-CONDITION skip (`jobIsTerminal`, replacing the ambiguous `Status.Active > 0`); `internal/controller/cull_cascade.go:643-673,678-692`. The declared `owner.LabelProject` filter was deliberately removed — production dispatch Jobs never carry it and a label filter silently matched zero Jobs (caught live by `TestOversightCullKillsInFlightPod`). Regression-pinned: `TestCullCascade_KillSubtreeJobs_SiblingJobSurvives` (:70), `_CompletedJobSurvives` (:116), `_FailedJobSurvives` (:142), `_NotYetScheduledJobIsKilled` (:168), `TestCullCascade_KillsRealisticExecutorJob` (`cull_cascade_test.go:665`) | closed |
| T-62-04-02 | Tampering | unlocked status patch vs concurrent approve/resume | mitigate | `client.MergeFromWithOptimisticLock{}` on every status write: `cull_cascade.go:581`, `cull_refund.go:170-194`, `rescope_supersede.go:142`; `TestCullCascade_ConcurrentWriteReturnsConflict` (`cull_cascade_test.go:394`) | closed |
| T-62-04-03 | Repudiation | cascade/kill firing twice on replay | mitigate | Durable `Status.CullCascadeKey` = `<nodeUID>-<requestedAt RFC3339>` (`milestone_types.go:156-162` et al., stamped via `markCulled` `cull_cascade.go:455`); `TestCullCascade_SecondCallIdempotent` (:343), `_KillSubtreeJobs_IdempotentSecondPass` (regression_test.go:276) | closed |
| T-62-04-04 | DoS | unfiltered child watch re-running cascade | mitigate | `cullMarkerChangedPredicate` fires only on nil→set `Spec.Culled` or delete (`cull_controller.go:110-127`); six predicate tests (`cull_controller_test.go:36-92`) | closed |
| T-62-04-05 | EoP | cross-kind status RBAC widening | mitigate | Explicit per-resource markers, no wildcards (`cull_controller.go:70-79`); gated by `verify-no-rbac-wildcards` (Makefile:714) + `verify-rbac-marker-discipline` (Makefile:725); zero wildcards in `config/rbac/role.yaml`. Note: the refund path (62-07) additionally requires `patch` on milestone/phase SPEC for ancestor envelope credit — still explicit, still wildcard-free | closed |
| T-62-04-06 | DoS | cyclic dependsOn unbounded walk | mitigate | Cascade closures use `dag.ForwardReachable` (`cull_cascade.go:324,368`) with the visited-set bound (T-62-02-01) | closed |
| T-62-04-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-05 — Oversight span emission

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-05-01 | Info Disclosure | cull reason / rescope note → Phoenix span | mitigate | No free-text field on `oversightEvent` (`oversight_span.go:47-70`, D-62-05a); `TestSynthesizeOversightSpanNoFreeTextField` (:187) | closed |
| T-62-05-02 | Info Disclosure | tidepool group/role/index naming | accept | K8s object names already visible on every span — AR-62-05-02 | closed |
| T-62-05-03 | Repudiation | duplicate/missing oversight spans | mitigate | Emission gated on state-transition edges: exactly-once markers `CullRefundKey` (`cull_refund.go:513,556`), `BudgetResumeSpanKey` (`oversight_resume_span.go:76-78`), supersede stamp (`rescope_supersede.go:143-145`); second-terminalization pinned at `internal/systemloop/promotion_span_test.go:387` and `TestEmitBudgetResumeSpan_SecondReconcileIsNoOp` (:132) | closed |
| T-62-05-04 | DoS | span emission failure blocking reconcile | mitigate | `synthesizeOversightSpan` returns bool, logs and skips on every failure path; tracing-dark guard returns false (`oversight_span.go:129-138`); `TestSynthesizeOversightSpanTracingDarkReturnsFalse` (:158) | closed |
| T-62-05-05 | Tampering | fabricated/random TraceID orphaning spans | mitigate | Nil project and `TraceIDFromUID` error both skip emission (`oversight_span.go:88-96`); tests at `oversight_span_test.go:33,50` | closed |
| T-62-05-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-06 — `tide cull` CLI + kind/name grammar

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-06-01 | Spoofing | ambiguous target resolving to wrong Kind | mitigate | Explicit `<kind>/<name>` grammar, anchored regex over the five-kind vocabulary, per-verb allow-list, no kind inference (`cmd/tide/kindname.go:52-71,104-110`) | closed |
| T-62-06-02 | Tampering | malformed name reaching apiserver as 422 | mitigate | **Moved (IN-07):** `IsDNS1123Subdomain` (not Label — the label check wrongly rejected legal CR names) validated client-side before any client call (`kindname.go:92-102`); 15-case parser test table (`kindname_test.go`) | closed |
| T-62-06-03 | Tampering | accidental irreversible cull | mitigate | `--force` required with consequence-naming refusal (`cull.go:92-94`), `--dry-run` preview (:88, :512), post-patch authoritative echo (:348-472) — three layers | closed |
| T-62-06-04 | Repudiation | preview understating blast radius | mitigate | Explicit caveat naming the Task-level dependsOn omission (`cull.go:324-325`, D-62-06b); post-patch echo reports server truth (:472) | closed |
| T-62-06-05 | EoP | CLI performing authorization | accept | K8s RBAC is the sole gate — AR-62-06-05 | closed |
| T-62-06-06 | Info Disclosure | `--reason` text persisted to etcd | accept | Stored on operator-controlled spec, never routed to spans — AR-62-06-06 | closed |
| T-62-06-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-07 — Cull refund + reservation release

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-07-01 | Tampering | refund double-fire | mitigate | Durable `Status.CullRefundKey` stamped under optimistic lock BEFORE side effects (`cull_refund.go:56-69,156-196,513`); `TestCullRefund_SecondRunIsNoOp` (:253) | closed |
| T-62-07-02 | Tampering | refund inflated by measuring after Release | mitigate | Committed measured before any Release (`cull_refund.go:58` ordering doc, `:605`); `TestCullRefund_MeasureBeforeRelease` (:96) | closed |
| T-62-07-03 | EoP | negative refund raising ancestor ceiling | mitigate | `refund := max(node.allocatedCents-committed, 0)` (`cull_refund.go:614`); `TestCullRefund_NegativeFlooredToZero` (:205) | closed |
| T-62-07-04 | DoS | stranded reservations shrinking headroom | mitigate | Every `res.CulledTaskUIDs` UID Released including no-envelope path (`cull_refund.go:533`); `TestCullRefund_NoEnvelopeStillReleases` (:133), `_TidepoolDerivedKeys_ReleasedAndMeasured` (:474); `RederiveReservations` restart backstop | closed |
| T-62-07-05 | Info Disclosure | per-Task cost in CR status | accept | Same class already exposed project-wide — AR-62-07-05 | closed |
| T-62-07-06 | Repudiation | money moved with no record | mitigate | One `synthesizeOversightSpan` per seed carrying the actually-moved amount (`cull_refund.go:561-567`); `TestCullRefund_EmitsOversightSpanWithMovedAmount` (:396) | closed |
| T-62-07-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-08 — Rescope hold + supersede-on-approval

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-08-01 | Tampering | new children dispatching mid-kill | mitigate | `runCullCascade` (:95) strictly precedes `RescopeSupersededRevision` stamp + `ConditionRescopeHold` removal (:143-145); cascade error keeps the hold (`rescope_supersede.go:121-125`); ordering tests `TestRescopeSupersedeOnApproval_*` (`rescope_supersede_test.go:86-304`) | closed |
| T-62-08-02 | Tampering | rescope revision replay re-triggering kill | mitigate | CEL monotonicity (T-62-01-02) + `RescopeAppliedRevision` no-op; `TestReconcileRescope_SecondReconcileIsNoOp` (`rescope_hold_test.go:331`) | closed |
| T-62-08-03 | EoP | gate config bypassing human gate on re-plan | mitigate | `rescopeForcesApprovalPark` at all four planner-completion sites (`milestone_controller.go:988`, `phase_controller.go:927`, `plan_controller.go:1127`, `project_controller.go:2346`); `gates.EvaluatePolicy` untouched (`policy.go:71`); `TestGates_AutoProfileWithPendingRescope_Parks` (:628) | closed |
| T-62-08-04 | Repudiation | approving without knowing it destroys old subtree | mitigate | `rescopeParkMessage` states the consequence verbatim (`rescope_hold.go:59-60`); ApproveStrip mirrors it (`ApproveStrip.tsx:55-56`) | closed |
| T-62-08-05 | Tampering | planner re-running against pre-edit artifact | mitigate | `triggerArtifactPush` awaited before re-dispatch (`rescope_hold.go:245`); `TestReconcileRescope_ArtifactPushedBeforeDispatch_NonProjectLevel` (:503) | closed |
| T-62-08-06 | DoS | held node never released after rejected re-plan | accept | Locked semantic (D-01/D-62-08d): nothing destroyed, waits for a human — AR-62-08-06 | closed |
| T-62-08-07 | Info Disclosure | goal text / note reaching a span | mitigate | Structural (T-62-05-01); supersede emitter passes only machine constants (`rescope_supersede.go:149-154`) | closed |
| T-62-08-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-09 — `tide rescope --goal-file` + `tide budget move`

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-09-01 | Tampering | path traversal outside artifact dir | mitigate | `validateArtifactPath` before writer-Pod create (`rescope.go:127`); path derived from `ParseKindName`-validated kind/name, never operator path text; `TestRescopeArtifactFilenamePerKind` (:313) | closed |
| T-62-09-02 | Tampering | command injection via goal-file bytes | mitigate | Content base64-encoded into env var `CONTENT_B64`, fixed shell command, zero content concatenation (`rescope.go:321-329`) | closed |
| T-62-09-03 | DoS | enormous goal file filling PVC | mitigate | `maxGoalFileBytes` cap rejected client-side (`rescope.go:56,150-165`); `TestRescopeOversizedGoalFileRejected` (:141) | closed |
| T-62-09-04 | Tampering | rescope firing against unedited text | mitigate | Marker patch strictly after writer-Pod success (`rescope.go:136-142,251-254`); `TestRescopeWriterPodFailureLeavesMarkerUnset` (:189) | closed |
| T-62-09-05 | EoP | budget move over-allocating past headroom | mitigate | `committed = settled + reserved` from the enforcement path's own derivation, refuses when short (`budget.go:180-203`); shrink-then-grow ordering (D-11); `TestBudgetMove_FailedValidationIssuesZeroPatches` (:203), `_ValidationAccountsForReservedFromJobs` (:266) | closed |
| T-62-09-06 | Repudiation | half-completed move | mitigate | Failure path reports the landed patch, direction (smaller), completing command (`budget.go:223-225,345-347`); `TestBudgetMove_SecondPatchFailureReportsLandedPatchAndCompletingCommand` (:227) | closed |
| T-62-09-07 | EoP | CLI performing authorization | accept | K8s RBAC sole gate; writer Pod runs with operator credentials — AR-62-09-07 | closed |
| T-62-09-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-10 — Oversight dispatch holds

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-10-01 | EoP | unreadable ancestor treated as "no hold" | mitigate | Non-NotFound ancestor Get errors returned, caller requeues (`oversight_holds.go:132-163,263,300`); `TestOversightHolds_FailClosedAncestorGet` (:453), `_FailClosedProjectGet` (:375) | closed |
| T-62-10-02 | EoP | auto-clearing the budget park | mitigate | Zero `RemoveStatusCondition` in `budget_envelope.go`/`budget_blocked.go` (grep clean, comment :122-123); only `tide resume` clears; `TestBudgetEnvelopeRegression_StickyAfterRaise` (:42) — D-12a | closed |
| T-62-10-03 | Tampering | replayed stale evidence / forged future fence | mitigate | RFC3339 resume fence mirroring `billing_halt.go`, fails CLOSED on zero/unparseable (`budget_envelope.go:128-132`); `TestBudgetEnvelopeRegression_UnparseableAnnotationFailsClosed` (:82), `_ZeroObservedAtFailsClosed` (:110) | closed |
| T-62-10-04 | DoS | culled node spinning on 30s requeue | mitigate | Terminal culled check first, returns no requeue (`oversight_holds.go:274-276`, D-62-10d); `TestOversightHolds_CulledBeatsBudget` (:407), `_TaskCulledBySpecMarker_Terminal` (:146) | closed |
| T-62-10-05 | EoP | widening manager RBAC beyond ancestor reads | mitigate | Only `get;list;watch` on phases/milestones (`task_controller.go:353-354`); zero wildcards in `config/rbac/role.yaml`; Makefile gates :714/:725 | closed |
| T-62-10-06 | Tampering | altering the existing project-wide spend gate | mitigate | `checkDispatchHolds` signature unchanged (`dispatch_helpers.go:1555`); documented as untouched (`oversight_holds.go:26`) | closed |
| T-62-10-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-11 — Dashboard detail payload (per-node spend/conditions)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-11-01 | EoP | mutation endpoint sneaking in | mitigate | GET-only executable invariant intact (`cmd/dashboard/router_test.go:58-84`, `TestZeroMutationRoutes`) — D-13 | closed |
| T-62-11-02 | Info Disclosure | per-node cost on unauthenticated dashboard | accept | Same class as existing project-wide budgetSummary — AR-62-11-02 | closed |
| T-62-11-03 | Info Disclosure | condition messages leaking internals | accept | Controller-authored operator-facing recovery text — AR-62-11-03 | closed |
| T-62-11-04 | DoS | N+1 List storm from per-node spend | mitigate | `budget.SubtreeSpendIndex` built exactly once per detail request (`cmd/dashboard/api/projects.go:347-352`) | closed |
| T-62-11-05 | Repudiation | fabricated refund figure in UI | mitigate | Zero `refund` occurrences in `cmd/dashboard/` (grep clean; only consequence copy in SPA components) — D-16 keeps spans the sole refund record | closed |
| T-62-11-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-12 — Dashboard oversight affordances (clipboard-copy UI)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-12-01 | EoP | mutation path entering the UI | mitigate | Zero `fetch(` in `OversightSection.tsx`/`ConditionBadge.tsx` (grep clean); every action a `ClipboardCopyAction` (`OversightSection.tsx:1,75-91`); `router_test.go` untouched | closed |
| T-62-12-02 | Tampering | copied command diverging from shipped CLI | mitigate | `--force` and `--goal-file` present in component source (`OversightSection.tsx:14-15,78,94`) matching shipped flags (`cull.go:511`, `rescope.go`) — D-62-12a | closed |
| T-62-12-03 | Repudiation | approving rescope-park without knowing consequence | mitigate | ApproveStrip rescope-park copy states the supersede consequence (`ApproveStrip.tsx:55-56`), matching `rescopeParkMessage` (`rescope_hold.go:59-60`) | closed |
| T-62-12-04 | Tampering | stale embedded bundle | mitigate | `make verify-dashboard-freshness` PASSED in-plan (62-12-SUMMARY.md:87,152); target live at Makefile:350 | closed |
| T-62-12-05 | Info Disclosure | cost figures on unauthenticated dashboard | accept | Inherited from T-62-11-02 — AR-62-11-02 | closed |
| T-62-12-SC | Tampering | npm installs | mitigate | Zero new packages; glyphs from already-pinned `lucide-react@^1.16.0` (`dashboard/web/package.json:19`); no package.json/lockfile commits in the phase window (git log verified) | closed |

### 62-13 — Layer B kind integration specs

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-13-01 | Repudiation | one-sided assertion masking global destruction | mitigate | Every spec asserts affected subtree AND unaffected sibling (`test/integration/kind/oversight_verbs_test.go:21,667,769,800,844,870`) | closed |
| T-62-13-02 | Repudiation | green Ginkgo masking failing go-test | mitigate | SUMMARY cites `MAKE_EXIT=0` + `grep -nE '^--- FAIL\|^FAIL\s'` zero matches (62-13-SUMMARY.md:82-83) | closed |
| T-62-13-03 | DoS | heavy specs OOMing the constrained VM | mitigate | Constrained-VM recipe followed: fresh single cluster, local-ctx bootstrap, cleanup (62-13-SUMMARY.md:103,141) | closed |
| T-62-13-04 | Tampering | flaky raw-sleep timing | mitigate | Zero `time.Sleep` in `oversight_verbs_test.go` (grep clean); bounded poll helpers throughout | closed |
| T-62-13-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-14 — Oversight live proof (kind + Phoenix)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-14-01 | Info Disclosure | secrets/tokens committed in evidence | mitigate | Credential scan for `ANTHROPIC`/`Bearer`/`signedToken`/`TIDE_SIGNING_KEY` recorded clean (`62-14-oversight-live-proof/RESULT.md:517-519`) | closed |
| T-62-14-02 | EoP | unauthenticated LAN-reachable Phoenix | mitigate | `service.type=ClusterIP`, `ingress.enabled=false`, port-forward only, torn down with cluster (RESULT.md:28-30) | closed |
| T-62-14-03 | DoS | two heavy clusters OOMing the VM | mitigate | One fresh cluster; teardown recorded at end of `run.log` (`CLUSTER TORN DOWN: 2026-08-07T08:40:54Z`) | closed |
| T-62-14-04 | Repudiation | summarized evidence hiding partial failure | mitigate | 60 quoted-output blocks in RESULT.md; blocking human checkpoint held (62-HUMAN-UAT, operator-approved) | closed |
| T-62-14-05 | Tampering | unexpected billable dispatch | mitigate | Stub subagents throughout; **Total spend: $0.00** recorded explicitly (RESULT.md:33,512-516); no real key ever configured | closed |
| T-62-14-SC | Tampering | supply chain | accept | AR-62-SC (Phoenix = already-pinned OCI chart, throwaway cluster only) | closed |

### 62-15 — Rescope-supersede re-lap (gap closure)

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-15-01 | DoS | roll-up marking a live anchor Culled | mitigate | Supersede seeds excluded from roll-up evidence; `TestRescopeSupersedeOnApproval_UnmaterializedReplanSparesAnchor` (`rescope_supersede_test.go:238`), `TestCullCascade_SupersedeSeedsNotRollUpEvidence` (`cull_cascade_test.go:500`); Layer B `TestOversightRescopeSupersedeSparesAnchor` PASS (62-15 RESULT.md:225) | closed |
| T-62-15-02 | Tampering | over-correcting exclusion into the closure | mitigate | Exclusion computed from supersede seeds only, explicitly no `dag.ForwardReachable` (`cull_cascade.go:191`); `TestCullCascade_SupersedeSeedsStillCullDependentsAndRollUpElsewhere` (:555), `_OrdinaryRollUpStillMarksFullyCulledAncestors` (:606) | closed |
| T-62-15-03 | EoP | test-fixture RBAC broadening dispatch pods | mitigate | `ensurePushSARBAC`/`ensureReporterSARBAC` mirror `failure_test.go` verbatim in scope, throwaway namespace only (`oversight_verbs_test.go:217-263`) | closed |
| T-62-15-04 | Info Disclosure | signing key/token in evidence bundle | mitigate | Credential scan recorded clean (`62-15-rescope-supersede-relap/RESULT.md:250-255`) | closed |
| T-62-15-05 | Repudiation | green claim on zero-match `-run` filter | mitigate | Numeric exit statuses + FAIL grep + exact `--- PASS:` lines recorded (RESULT.md §4, :221-240) | closed |
| T-62-15-06 | Tampering | unexpected billable dispatch | mitigate | Stub image throughout; **Total spend: $0.00** recorded (RESULT.md:24-33) | closed |
| T-62-15-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-16 — Budget-resume oversight span

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-16-01 | Repudiation | spend gate lifted with no record | mitigate | `emitBudgetResumeSpanIfNeeded` at the resume edge, mark-then-emit (`oversight_resume_span.go:58-139`); `TestEmitBudgetResumeSpan_EmitsOnceAfterResume` (:80) | closed |
| T-62-16-02 | Info Disclosure | operator free text → Phoenix | mitigate | `Reason` is the machine constant `ReasonSubtreeBudgetExhausted` (`oversight_resume_span.go:135`); struct structurally prose-free (D-62-05a) | closed |
| T-62-16-03 | Spoofing | span claiming a resume that never happened | mitigate | Requires CLI-stamped annotation AND condition absent AND resolvable Project (`oversight_resume_span.go:66-86`); deterministic TraceID from Project UID via `synthesizeOversightSpan` | closed |
| T-62-16-04 | DoS | per-reconcile span flood / hot patch loop | mitigate | `BudgetResumeSpanKey` exactly-once, already-stamped early return (:76-78); `TestEmitBudgetResumeSpan_SecondReconcileIsNoOp` (:132) | closed |
| T-62-16-05 | Tampering | clearing/re-stamping `ConditionBudgetExhausted` | mitigate | Emitter writes only the span key (:124); `setBudgetExhaustedIfNeeded` unmodified with its own test suite; `TestEmitBudgetResumeSpan_StillParkedEmitsNothing` (:156) | closed |
| T-62-16-06 | EoP | OTLP exporter creds in the CLI binary | mitigate | Zero `go.opentelemetry.io` imports under `cmd/tide/` (grep clean) — D-62-16a | closed |
| T-62-16-SC | Tampering | supply chain | accept | AR-62-SC | closed |

### 62-17 — Dashboard batch/jobs read + RBAC floor

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-17-01 | Info Disclosure | dashboard SA cluster-wide batch/jobs read | mitigate | **Mitigation evolved (WR-01), protection stronger at HEAD:** the Jobs informer was removed entirely — Jobs are read via `mgr.GetAPIReader()` direct label-filtered LIST (`cmd/dashboard/main.go:108-120,173`; `internal/budget/subtree.go:403` `client.HasLabels{reservedCostLabel}`); verbs stay in the read-only ceiling (`helm-rbac-assert`); no handler serializes a Job — `SubtreeSpendIndex` reduces each to one int64 | closed |
| T-62-17-02 | DoS | unsyncable-informer List blocking forever | mitigate | `SpendIndexTimeout` bounds the build (`projects.go:42-82,347-352`); `TestGetProjectDetail_JobsInformerStalled_ReturnsWithinBudget` (:1335), `_DegradesToEnvelopesOmitted` (:1275), `TestGetProjectDetail_JobsReaderBypassesStalledInformerCache` (:1371); the direct APIReader removes the informer-sync failure mode entirely | closed |
| T-62-17-03 | DoS | caching every Job exhausting dashboard memory | mitigate | **Evolved:** no Jobs cache exists at HEAD (direct reads); the label filter applies at List time (`subtree.go:403`), pinned by `TestReservedCostJobSelectorMatchesLabelFilter` (`subtree_test.go:722`) | closed |
| T-62-17-04 | EoP | future PR widening the role past read-only | mitigate | `ALLOWED_VERBS = {get, list, watch}` ceiling enforced (`hack/helm/assert-dashboard-rbac.py:47,138`) in the same `make helm-rbac-assert` (Makefile:747) | closed |
| T-62-17-05 | Tampering | chart drifting behind the binary again | mitigate | `REQUIRED_RULES` floor incl. `("batch","jobs")` (`assert-dashboard-rbac.py:59-69,152-157`); floor proven load-bearing by the recorded negative test (62-17-SUMMARY.md:100-103) | closed |
| T-62-17-06 | Repudiation | budget figures silently absent | accept | Pre-existing deliberate partial-result contract, logged server-side — AR-62-17-06 | closed |
| T-62-17-SC | Tampering | supply chain | accept | AR-62-SC (all existing direct dependencies) | closed |

### 62-18 — Node-panel live refresh + fresh embed

| Threat ID | Category | Component | Disposition | Mitigation / Evidence | Status |
|-----------|----------|-----------|-------------|------------------------|--------|
| T-62-18-01 | Tampering | stale open panel misrepresenting the cluster | mitigate | `onPlanningRefresh` fired from the settled debounce (`PlanningDAGView.tsx:307-314`), wired in App (`App.tsx:598`); App.test.tsx pins the second namespace-qualified detail call after `phase.update` (:467) | closed |
| T-62-18-02 | DoS | event-driven refetch storm | mitigate | Callback fires inside the existing 250ms debounce (`PlanningDAGView.tsx:236,307-314`), never per-event; burst-collapses-to-one pinned (App.test.tsx:446 context) | closed |
| T-62-18-03 | DoS | render loop hammering the API | mitigate | Ref-held callback (`PlanningDAGView.tsx:266-269`), excluded from `runFetch` deps (:264); App's bumper is `useCallback` with empty dep array (`App.tsx:501-505`, D-62-18c) | closed |
| T-62-18-04 | Spoofing | panel showing same-named Project from another namespace | mitigate | App's own namespace-qualified fetch stays authoritative (D-62-18a); "exactly one namespace=default detail call" pinned (App.test.tsx:455) | closed |
| T-62-18-05 | Tampering | published image shipping a pre-fix bundle | mitigate | `make dashboard-frontend` + `make verify-dashboard-freshness` held in-plan (62-18-SUMMARY.md:65,72) | closed |
| T-62-18-SC | Tampering | supply chain | accept | AR-62-SC (`npm ci` from committed lockfile) | closed |

---

## Accepted Risks Log

| Risk ID | Threat Ref | Rationale | Accepted By | Date |
|---------|------------|-----------|-------------|------|
| AR-62-SC | T-62-{01..18}-SC (17 plans, accept-disposition) | Zero new npm/pip/cargo packages in any Phase 62 plan (62-RESEARCH §Package Legitimacy Audit); verified at audit: no go.mod/go.sum/package.json/package-lock.json/requirements changes in the phase commit window (2026-08-05→08-07; the sole nearby dep commit `0849a642` is Phase 63, 2026-08-08). 62-12-SC was `mitigate` and is closed on evidence, not accepted. | gsd-security-auditor (plan-time register) | 2026-08-13 |
| AR-62-03-01 | T-62-03-01 | Apiserver prunes unknown fields on structural-schema CRDs — an apply carrying a removed key succeeds with the key dropped, never a 422; no `x-kubernetes-preserve-unknown-fields` on these subtrees | gsd-security-auditor | 2026-08-13 |
| AR-62-05-02 | T-62-05-02 | Tidepool group/role/index are K8s object names already visible on every existing span's `metadata.name`; no new value class exposed | gsd-security-auditor | 2026-08-13 |
| AR-62-06-05 | T-62-06-05, T-62-09-07 | CLI adds no authorization code; K8s RBAC on the CRD spec subresource is the sole gate, identical to `tide approve`/`tide cancel`; unauthorized operators get an apiserver 403 | gsd-security-auditor | 2026-08-13 |
| AR-62-06-06 | T-62-06-06 | `--reason` text is stored on the operator-controlled CR spec and structurally never routed to a span (D-62-05a); no new exposure surface | gsd-security-auditor | 2026-08-13 |
| AR-62-07-05 | T-62-07-05 | `Status.LoopStatus.CostCents` is an integer of a class already exposed project-wide via `Project.Status.Budget`; the dashboard already renders spend | gsd-security-auditor | 2026-08-13 |
| AR-62-08-06 | T-62-08-06 | Held node after a rejected re-plan is the locked semantic (D-01/D-62-08d): nothing destroyed, waits for a human; condition message names both exits | gsd-security-auditor | 2026-08-13 |
| AR-62-11-02 | T-62-11-02, T-62-12-05 | Per-node cost granularity of a value class already on the unauthenticated payload (project budgetSummary). **A dashboard auth story remains a separately tracked future phase** — this accept does not extend to new value classes | gsd-security-auditor | 2026-08-13 |
| AR-62-11-03 | T-62-11-03 | Node condition messages are this phase's own controller-authored operator recovery instructions, per the existing verbatim-message contract | gsd-security-auditor | 2026-08-13 |
| AR-62-17-06 | T-62-17-06 | Partial-result (envelopes-omitted) contract is pre-existing and deliberate (`buildDetail` doc comment); omission logged at error level; shipped chart no longer triggers it; client-side affordance is future UI scope | gsd-security-auditor | 2026-08-13 |

---

## Unregistered Threat Flags

None. No Phase 62 SUMMARY contains a `## Threat Flags` section (verified across all 18 SUMMARYs).

---

## Security Audit Trail

| Audit Date | Threats Total | Closed | Open | Run By |
|------------|---------------|--------|------|--------|
| 2026-08-13 | 115 | 115 | 0 | gsd-security-auditor (State-B audit, /gsd-secure-phase 62) |

Audit notes:
- Register authored at plan time; this audit verified mitigations only (no blind scan).
- Three mitigations verified in EVOLVED form at HEAD, all strictly stronger than declared: T-62-04-01 (Job-kill filter: terminal-conditions + owner-UID, label filter deliberately removed after a live kind proof showed it matched zero production Jobs), T-62-06-02 (DNS-1123 subdomain, not label — IN-07), T-62-17-01/02/03 (Jobs informer replaced by direct label-filtered APIReader — WR-01).
- One declared-mitigation nuance recorded, non-blocking: T-62-04-05's plan text said "never spec write," but the 62-07 refund design requires `patch` on milestone/phase spec for ancestor envelope credit; the actual control (explicit per-resource grants, zero wildcards, two Makefile gates) is intact.
- ASVS level 1, block_on high: no high-severity open findings.

---

## Sign-Off

- [x] All threats have a disposition (mitigate / accept / transfer)
- [x] Accepted risks documented in Accepted Risks Log
- [x] `threats_open: 0` confirmed
- [x] `status: verified` set in frontmatter

**Approval:** verified 2026-08-13
