---
phase: 62-oversight-command-surface-full-loop-observability-provenance
reviewed: 2026-08-07T10:48:01Z
depth: standard
files_reviewed: 92
files_reviewed_list:
  - api/v1alpha3/loop_types.go
  - api/v1alpha3/loop_types_test.go
  - api/v1alpha3/milestone_types.go
  - api/v1alpha3/oversight_types.go
  - api/v1alpha3/oversight_types_test.go
  - api/v1alpha3/phase_types.go
  - api/v1alpha3/plan_types.go
  - api/v1alpha3/project_types.go
  - api/v1alpha3/shared_types.go
  - api/v1alpha3/task_types.go
  - cmd/dashboard/api/projects.go
  - cmd/dashboard/api/projects_test.go
  - cmd/manager/main.go
  - cmd/tide/budget.go
  - cmd/tide/budget_test.go
  - cmd/tide/describe_budget.go
  - cmd/tide/describe_budget_run.go
  - cmd/tide/describe_budget_test.go
  - cmd/tide/rescope.go
  - cmd/tide/rescope_test.go
  - cmd/tide/resume.go
  - cmd/tide/resume_test.go
  - cmd/tide/subcommands.go
  - dashboard/web/src/App.tsx
  - dashboard/web/src/components/ApproveStrip.tsx
  - dashboard/web/src/components/BudgetEnvelopeSection.test.tsx
  - dashboard/web/src/components/BudgetEnvelopeSection.tsx
  - dashboard/web/src/components/ConditionBadge.tsx
  - dashboard/web/src/components/MilestoneNode.tsx
  - dashboard/web/src/components/OversightSection.test.tsx
  - dashboard/web/src/components/OversightSection.tsx
  - dashboard/web/src/components/PhaseNode.tsx
  - dashboard/web/src/components/PlanNode.tsx
  - dashboard/web/src/components/PlanningDAGView.tsx
  - dashboard/web/src/components/StatusBadge.tsx
  - dashboard/web/src/components/TaskDetailDrawer.tsx
  - dashboard/web/src/components/TideNodeShell.tsx
  - dashboard/web/src/lib/api.ts
  - docs/observability.md
  - internal/budget/reservation.go
  - internal/budget/reservation_test.go
  - internal/budget/subtree.go
  - internal/budget/subtree_test.go
  - internal/controller/budget_envelope.go
  - internal/controller/budget_envelope_regression_test.go
  - internal/controller/budget_envelope_test.go
  - internal/controller/cull_cascade.go
  - internal/controller/cull_cascade_regression_test.go
  - internal/controller/cull_cascade_test.go
  - internal/controller/cull_controller.go
  - internal/controller/cull_controller_test.go
  - internal/controller/cull_refund.go
  - internal/controller/cull_refund_test.go
  - internal/controller/dispatch_helpers.go
  - internal/controller/level_verify.go
  - internal/controller/level_verify_unit_test.go
  - internal/controller/milestone_controller.go
  - internal/controller/oversight_cel_test.go
  - internal/controller/oversight_holds.go
  - internal/controller/oversight_holds_test.go
  - internal/controller/oversight_resume_span.go
  - internal/controller/oversight_resume_span_test.go
  - internal/controller/oversight_span.go
  - internal/controller/oversight_span_test.go
  - internal/controller/phase_controller.go
  - internal/controller/plan_controller.go
  - internal/controller/project_controller.go
  - internal/controller/rescope_hold.go
  - internal/controller/rescope_hold_test.go
  - internal/controller/rescope_supersede.go
  - internal/controller/rescope_supersede_test.go
  - internal/controller/span_emission.go
  - internal/controller/span_emission_unit_test.go
  - internal/controller/task_controller.go
  - internal/controller/task_controller_test.go
  - internal/controller/task_verify_dispatch_test.go
  - internal/dispatch/podjob/jobspec.go
  - internal/owner/label.go
  - internal/reporter/materialize.go
  - internal/reporter/materialize_test.go
  - internal/systemloop/experiment_completion.go
  - internal/systemloop/promotion.go
  - internal/systemloop/promotion_span.go
  - internal/systemloop/promotion_span_test.go
  - pkg/dag/reachability.go
  - pkg/dag/reachability_test.go
  - pkg/dispatch/envelope.go
  - pkg/dispatch/envelope_test.go
  - test/integration/kind/fixtures_test.go
  - test/integration/kind/oversight_verbs_test.go
  - pkg/otelai/attrs.go
  - pkg/otelai/attrs_test.go
findings:
  critical: 4
  warning: 9
  info: 7
  total: 20
status: fixed
fixed_count: 20
fixed_at: 2026-08-07
fixed_scope: all
skipped_count: 0
---

# Phase 62: Code Review Report

**Reviewed:** 2026-08-07T10:48:01Z
**Depth:** standard
**Files Reviewed:** 92
**Status:** fixed (20/20 — see the Resolution Log at the foot of this file)

## Summary

Phase 62's Oversight command surface was reviewed end-to-end: cull cascade + refund, rescope hold/kill/re-plan/supersede, budget envelopes + node-scoped resume, the three CLI verbs, the read-only dashboard surfaces, and the D-16/OBS-06 span emitters. `go build ./...` is clean. The three fixes found live during the phase were re-verified against the code: the `checkOversightHolds` self-deadlock fix (chain[1:] for the rescope leg) is sound and test-pinned; the `SupersedeSeeds` roll-up exclusion is sound and pinned by three cascade tests; the reporter `ChildrenAlreadyMaterialized` exclusion is correct as far as it goes — but it has an unfixed sibling one call deeper (CR-04).

The dominant defect cluster is the **rescope pipeline's edges**: the hold contract is void at the Project level (CR-01), the revision-labeling scheme leaks the original subtree on a re-revise (CR-02), the supersede path never wires the refund/release seam it documents (CR-03), and re-plan children can be silently swallowed by name collisions with the still-present superseded objects (CR-04). Cull, budget-envelope enforcement, spans, CLI parsing, and dashboard read-only surfaces are in materially better shape; their findings are Warning-tier.

Cross-cutting invariants checked: settlement/refund exactly-once markers (sound within the cull path; violated by omission in the supersede path — CR-03); optimistic-locked status writes (controller side honors it; the new CLI node-scoped resume does not — WR-08); wave-boundary contract not amended (confirmed — pass 4 roll-up preserves "siblings keep flowing", pinned by `TestCullCascade_PartialPlanNotRolledUp`); fail-closed ancestor Get in hold checks (confirmed + pinned by `TestOversightHolds_FailClosedAncestorGet`); one ledger (confirmed — `TotalReservedFor`/`SubtreeReservedFromJobs` both derive from the same source, no second accounting store); D-16 spans carry no operator free text (confirmed structurally — `oversightEvent` has no free-text field); CLI has no OTel exporter (confirmed — resume span is manager-side); iteration history never lands in CRD status (confirmed — all new status fields are bounded scalars/markers).

## Narrative Findings (AI reviewer)

## Critical Issues

### CR-01: Project-level rescope holds nothing — old AND new subtrees keep dispatching through the entire approval window

**File:** `internal/controller/oversight_holds.go:126-189` (also `internal/controller/rescope_hold.go`, `internal/controller/project_controller.go:282-295`)
**Confidence:** high (code-traced at every chokepoint; no test covers project-level rescope descendants)
**Issue:** `resolveOversightAncestorChain` stops at Milestone ("Milestone has no ancestor above it in this chain — D-62-10e") and `checkDispatchHolds` has no rescope entry, so the Project's `ConditionRescopeHold` is never consulted by any of the four dispatch chokepoints. After `tide rescope project/<name>`: (1) `reconcileRescope` kills in-flight Jobs once, but the TaskReconciler immediately re-dispatches each killed executor on the next reconcile — its hold chain is `[task, plan, phase, milestone]`, none of which carry a hold; (2) the old Milestones' descendants (phases/plans/tasks) keep planning and executing; (3) the fresh re-plan's new Milestones, materialized at planner completion (before approval), also dispatch unheld (`chain = [milestone]`). D-62-10e is an envelope-placement decision (envelopes exist only at Milestone/Phase) that was incorrectly generalized to the rescope leg — Project *does* carry `Spec.Rescope`. The OVR-02 contract "dispatch under the node holds" is void at the widest blast radius, and spend continues on a goal the operator has explicitly revised. The `LabelSupersededByRescope` stamped on old Milestones is only consumed by parent idempotency guards and the reporter — never as a dispatch hold.
**Fix:** Extend the rescope leg of `checkOversightHolds` to resolve and check the owning Project (via `owner.LabelProject` / the ref chain) as the outermost ancestor at all four chokepoints — ancestors-only semantics still apply, so the Project's own planner re-dispatch stays unblocked:

```go
// after the milestone hop in resolveOversightAncestorChain (rescope leg only,
// or add the Project to the chain and keep culled/budget checks nil-safe):
proj, found, err := getProject(ownerLabelOrRef(node))
if err != nil { return nil, err }
if found { chain = append(chain, proj) }
```

Add a kind-level (or envtest) regression: rescope a Project, assert a Task under an old Milestone and a fresh Milestone's planner are both held until approval.

### CR-02: Re-revising a rescope before approval permanently leaks the original subtree (label-presence skip vs. revision-value match)

**File:** `internal/controller/rescope_hold.go:290-308` and `internal/controller/rescope_supersede.go:130-180`
**Confidence:** high (pure logic trace; `TestReconcileRescope_RebumpedRevisionReenters` covers hold re-entry but not the approval-time seed selection)
**Issue:** `stampRescopeSupersededChildren` skips any child that already carries `LabelSupersededByRescope` **regardless of value**, while `rescopeSupersededSeeds` selects only children whose label **equals the current revision string**. Sequence: rescope rev 1 → children stamped `"1"`; operator revises again before approving (the flow `ConditionRescopeHold`'s own message invites: "or issue a new rescope to revise again"; `tide rescope` freely increments the revision) → rev 2's stamp pass skips the `"1"`-labeled children; approval of rev 2 culls only `"2"`-labeled children. The original children keep the stale `"1"` label forever: never culled, never refunded, and — once the hold clears on supersede — **they resume dispatching** (nothing gates on the label itself). The old subtree the operator replaced twice is resurrected alongside the rev-2 subtree.
**Fix:** In `stampRescopeSupersededChildren`, re-stamp when the existing value differs:

```go
if existing, ok := obj.GetLabels()[owner.LabelSupersededByRescope]; ok && existing == revStr {
    return nil // already stamped for THIS revision
}
// fall through and (re-)stamp revStr
```

(Alternatively, match any label value in `rescopeSupersededSeeds`; the re-stamp is the narrower fix.) Add a test: rescope rev 1, rescope rev 2, approve rev 2, assert the rev-1-labeled child is culled.

### CR-03: Supersede-on-approval never releases reservations and never refunds — `RefundFn: nil` with a stale comment, contradicting shipped operator copy

**File:** `internal/controller/rescope_supersede.go:90-95` (also `internal/controller/cull_cascade.go:557-570`, `internal/budget/reservation.go:99-104`)
**Confidence:** high on the mechanism; high on impact for any rescope that kills in-flight work
**Issue:** `rescopeSupersedeOnApproval` runs the cull cascade with `RefundFn: nil`, with a comment claiming "same as every 62-04 cull-reconciler caller today — the 62-07 seam supplies it". That comment is stale: `CullReconciler.Reconcile` (cull_controller.go:87) wires `cullRefund(r.ReservationStore)` in production; the supersede path was never updated. Consequences: (1) **Reservation leak** — a task in-flight when the rescope killed its Job keeps its `ReservationStore` entry forever (the only release paths are Task deletion, the cull-refund path, and normal completion — none fire for a superseded-then-culled task; the CullReconciler cannot rescue it because superseded children never carry `spec.culled` and are never seeds). The phantom "reserved" cents permanently inflate `committed` at the project-wide `HasHeadroom` gate **and** at every enclosing budget envelope — including causing a **sticky `ConditionBudgetExhausted` that re-parks after every `tide resume`** (the re-evaluation still sees the phantom reservation and the post-resume fresh-breach path re-stamps), until a manager restart drops the in-memory entry. (2) **No refund / no envelope retirement** — an old superseded child's own `Spec.Budget` is never retired and allocated-minus-spent never moves to the ancestor, while `rescopeParkMessage`, the ApproveStrip copy, and `OversightSection`'s cull description all promise "its unspent budget refunded". (3) The rescope span reports `RefundCents: 0`, which is honest about what moved but documents the broken promise.
**Fix:** Plumb the production `ReservationStore` into the four reconcilers' supersede call sites (it already exists on `TaskReconcilerDeps`; Milestone/Phase/Plan/Project reconcilers have `Deps.Reservations` available) and pass `RefundFn: cullRefund(store)` — `refundSeed` already handles seeds with no `spec.culled` (zero-time key) idempotently. At minimum, release `res.CulledTaskUIDs` against the store inside `rescopeSupersedeOnApproval`. Add a regression: rescope with an in-flight reserved task, approve, assert `store.ReservedFor(uid) == 0`.

### CR-04: A re-plan child whose name collides with a superseded old child is silently swallowed, then culled at approval — the fresh work is permanently lost

**File:** `internal/reporter/materialize.go:380-386` (interacts with `internal/controller/rescope_supersede.go` and the 62-15 `ChildrenAlreadyMaterialized` fix at materialize.go:155-254)
**Confidence:** medium-high (mechanism certain; probability of collision is high at the Plan level where task names follow a deterministic `task-NN` convention, plausible at higher levels where a revision keeps most child names)
**Issue:** `MaterializeChildCRDs` treats `AlreadyExists` on `Create` as idempotent success. The 62-15 fix correctly lets the reporter *batch* proceed when only superseded children exist, but per-object collisions fall through to the old behavior: if the fresh re-plan emits a child with the same name as a still-present, `LabelSupersededByRescope`-carrying old child (superseded children are deliberately never deleted — "visible, inert"), the Create silently "succeeds" without creating anything. The old object then satisfies parent idempotency guards *as if it were the fresh child* — until approval, when the supersede cascade culls it by label match. Net: that unit of re-planned work is permanently lost, its name is occupied forever (a later reporter re-run hits the same `AlreadyExists`), and nothing surfaces the loss. The unit and kind tests all use distinct old/new names (`pl-old`/`pl-new`), so the collision path is unexercised.
**Fix:** On `AlreadyExists`, Get the existing object; if it carries `owner.LabelSupersededByRescope`, fail loudly (poisoned batch) or disambiguate — e.g. suffix re-plan child names with the rescope revision (`<name>-r<revision>`) at materialization when the parent has a pending rescope, mirroring how attempt-suffixed Job names solved the same class for dispatch. Pin with a test where old and new children share a name.

## Warnings

### WR-01: `killSubtreeJobs` skips Jobs with `Active <= 0` — a just-created or not-yet-scheduled Job survives the cull/rescope kill and runs to completion

**File:** `internal/controller/cull_cascade.go:591-620`
**Confidence:** high (mechanism), medium (window size)
**Issue:** The kill filter is `job.Status.Active > 0`. A dispatch Job created moments before the cascade (job controller hasn't created its pod yet, `Active == 0`) — or a suspended Job — is neither killed nor prevented from starting, so a culled subtree can still spend one full executor/planner session after the cull. The intent of the filter is "leave completed Jobs' evidence alone", but `Active <= 0` conflates "completed" with "not yet started".
**Fix:** Filter on terminal conditions instead: skip only Jobs with a `Complete` or `Failed` condition True; delete everything else owned by a culled UID.

### WR-02: A transient error after `stampCullRefundKey` permanently drops the refund and leaves the seed's envelope un-retired

**File:** `internal/controller/cull_refund.go:373-405`
**Confidence:** high
**Issue:** The durable marker is stamped before the ancestor credit and the envelope retirement. That closes the double-refund window (T-62-07-01), but the trade-off is broader than the documented crash window: any ordinary failure of `nearestAncestorEnvelope`'s Gets, `patchAllocatedCents`, or `retireOwnEnvelope` (a plain Conflict, a momentary apiserver error) returns an error *after* the marker landed — the requeued pass then no-ops on `node.cullRefundKey == expectedKey` and the refund/retirement never happens. Reservation release survives (it precedes the fallible patches), but the money movement is at-most-once against *any* transient error, not just a crash.
**Fix:** Keep the marker-first ordering for the release, but make the envelope movement retryable: either stamp a second marker only after the ancestor credit + retirement succeed, or perform the ancestor credit and retirement before returning the error path un-marked (release is idempotent, `Release` on a missing key is a no-op, and `patchAllocatedCents` can be made idempotent by recording the credited amount in the key).

### WR-03: Envelope "settled" spend systematically under-counts — verifier, judge-reduce, and tournament-panel spend never lands in `LoopStatus.CostCents`

**File:** `internal/controller/task_controller.go:2158-2350` (the three `+=` sites), `internal/controller/task_controller.go` judge intercept at ~2145, `internal/budget/subtree.go`
**Confidence:** high
**Issue:** The leaf-actual commit (`task.Status.LoopStatus.CostCents += out.Usage.EstimatedCostCents`) fires only on the three *executor* terminal branches. The judge-reduce path returns via `handleTidepoolJudgeCompletion` before reaching any of them; verifier Jobs, verify panels, and tournament panels roll their usage into `Project.Status.Budget.CostSpentCents` via `budget.RollUpUsage` but never into any Task leaf. Since `SubtreeSettledCents`/`SubtreeSpendIndex` sum only `LoopStatus.CostCents`, every budget-envelope headroom check (`committed = settled + reserved`) and every dashboard/`describe-budget` envelope row under-counts real subtree spend by the entire verify/panel/reduce tier — on a verify-heavy or tournament-heavy run, envelopes enforce against a fraction of actual spend, while the project-wide cap sees all of it. The two ledgers' figures visibly disagree.
**Fix:** Commit verifier/judge/panel usage to the owning Task's `LoopStatus.CostCents` at their own settlement points (the same optimistic-locked patches that already exist there, e.g. beside `TidepoolWinnerSettledUID` and the verifier-verdict consumption), or document the envelope as executor-spend-only in `oversight_types.go` and the dashboard — pick one; today the code and the "committed spend" language disagree silently.

### WR-04: Superseded children are marked `ReasonCulledByOperator` / "culled directly by operator" — misattributed audit record; `cullCascadeOpts.Reason` is dead

**File:** `internal/controller/cull_cascade.go:489-500` (`describeCull`), `internal/controller/rescope_supersede.go:92`
**Confidence:** high
**Issue:** Supersede seeds land in `seedKeySet`, so `describeCull` classifies them as operator-direct: their terminal `ConditionCulled` carries `ReasonCulledByOperator` and the message "culled directly by operator (kind/name)". The shared_types vocabulary says a supersede should read `SupersededByRescope`. `opts.Reason` (set to `ReasonSupersededByRescope` by the supersede caller) is never read anywhere in the cascade. Since spans and conditions are the *only* record of oversight decisions (D-16), the permanent record of every superseded node misstates who/what ended it.
**Fix:** Thread `opts.Reason` (or a per-seed origin flag distinguishing marker-seeds from supersede-seeds) into `describeCull` and stamp `ReasonSupersededByRescope` + an accurate message on supersede-seeded nodes.

### WR-05: System-loop evaluation span emitted BEFORE the status patch — a patch conflict duplicates the span

**File:** `internal/systemloop/experiment_completion.go:265-278`
**Confidence:** high
**Issue:** `synthesizeExperimentEvaluationSpan` fires immediately *before* `r.Status().Patch`. The once-only argument ("gated on reconcileRunning's pre-patch `exp.Status.Evaluation == nil`") holds only when the patch succeeds; on a Conflict or transient patch error the reconcile retries, re-enters `patchRunningTerminal`, and emits a second `system.evaluation` span. This inverts the codebase's own mark-then-emit discipline (`emitBudgetResumeSpanIfNeeded`, `PhaseSpanEmittedUID`), which explicitly chooses span loss over duplication.
**Fix:** Move the emission after a successful patch (matching `recordPromotion`'s patch-then-emit ordering in the same package), accepting the crash-loses-one-span trade every other emitter already accepts.

### WR-06: ApproveStrip's `rescopePark` destructive-consequence copy is dead — never passed at the sole call site

**File:** `dashboard/web/src/App.tsx:805` (component: `dashboard/web/src/components/ApproveStrip.tsx:23-63`)
**Confidence:** high
**Issue:** The 62-UI-SPEC Component Contract 4 copy ("Approving replaces the old subtree: it will be culled and its unspent budget refunded") only renders when `rescopePark` is true, and the single production `<ApproveStrip projectName={...} />` call site never passes it. Operators approving a rescope-parked node from the dashboard see the ordinary "Awaiting approval" copy for what is actually a destructive supersede. The component-level tests exercise the prop; nothing exercises the wiring, which is how it shipped dead.
**Fix:** Derive it in App.tsx from the selected node's conditions and pass it through:

```tsx
{gateParked && (
  <ApproveStrip
    projectName={selectedProject ?? ""}
    rescopePark={(nodeRef?.blockingConditions ?? []).some((c) => c.type === "RescopeHold")}
  />
)}
```

### WR-07: `tide budget move` with `--from` == `--to` mints allocation out of thin air

**File:** `cmd/tide/budget.go:126-224`
**Confidence:** high
**Issue:** There is no same-target guard. `tide budget move --from phase/a --to phase/a --amount N` passes validation, shrinks the envelope to `alloc-N`, then grows from the **stale pre-shrink snapshot** (`toObj` was fetched before the shrink) to `alloc+N` — the operator's envelope nets **+N** with zero validation, violating the command's own fail-safe framing ("can only under-allocate"). Relatedly, both patches are plain `client.MergeFrom` absolute-value writes computed from pre-read snapshots, so a concurrent envelope write (another `move`, a cull refund's ancestor credit) in the read-to-patch window is silently overwritten (lost update on money).
**Fix:** Reject `fromKN == toKN` up front; re-Get `toObj` after the shrink lands; use optimistic-locked patches (`MergeFromWithOptimisticLock`) on both writes so a concurrent envelope write surfaces as a Conflict instead of being clobbered.

### WR-08: `resumeNodeScoped`'s status patch is not optimistic-locked — a stale read clobbers concurrently-written conditions

**File:** `cmd/tide/resume.go:342-372`
**Confidence:** medium-high
**Issue:** The node-scoped resume clears `ConditionBudgetExhausted` via `client.MergeFrom` (JSON merge patch), which replaces the **entire** `status.conditions` array with the CLI's possibly-stale copy. Milestone/Phase conditions are now actively written by four Phase-62 writers (`markCulled`, `reconcileRescope`, `setBudgetExhaustedIfNeeded`, the resume-span marker) plus the pre-existing Ready machinery — a manager write landing between the CLI's Get and Patch (e.g. `ConditionCulled` from a concurrent cull, or a rescope hold) is silently erased. The phase's own cross-cutting invariant is optimistic-locked status writes, and every controller-side writer in this phase honors it; the new CLI path does not. (The older clearBillingHalt/clearVerifyHalt paths share the pattern, but they target Project conditions with fewer concurrent writers — this new path is on the busiest objects.)
**Fix:** Use `client.MergeFromWithOptions(orig, client.MergeFromWithOptimisticLock{})` and retry-on-conflict (the `retry.RetryOnConflict` idiom `emitBudgetResumeSpanIfNeeded` already uses), matching `markCulled`.

### WR-09: No succession path recognizes `LevelPhaseCulled` — a targeted cull permanently wedges every ancestor short of completion

**File:** `internal/controller/` (absence — `LevelPhaseCulled` appears only in `cull_cascade.go` and `oversight_holds.go`), `api/v1alpha3/shared_types.go:684-693`
**Confidence:** medium (mechanism certain; intent ambiguous — no decision, doc, or test addresses post-cull succession)
**Issue:** Every parent's ChildCount-gated succession requires all children `Succeeded`. A Culled child is never Succeeded and never Failed, so the parent of a culled node can neither succeed nor fail — it idles at Running forever, and so does every ancestor up to the Project. For the documented "duplicate scope" cull use case (kill the redundant Plan, let the rest complete), the run can never reach Complete after the cull unless the operator also rescopes the parent — which re-plans (and culls) the *surviving* siblings too. Neither behavior is pinned: there is no test asserting what a parent with a mix of Succeeded and Culled children does.
**Fix:** Make an explicit decision and pin it: either (a) succession treats Culled children as non-blocking (satisfied-by-operator-decision — consistent with "siblings keep flowing" and with a refund having settled the child's ledger), or (b) document that any cull requires a subsequent parent rescope to ever complete, and surface that on the parent (condition/message) instead of a silent forever-Running parent. Option (a) needs one predicate change at each parent's ChildCount succession gate plus tests.

## Info

### IN-01: `oversightEvent.Reason` is a dead field

**File:** `internal/controller/oversight_span.go:64-66`
**Issue:** Populated at all five call sites, never read — `synthesizeOversightSpan` emits only node/verb/refund. Either emit it (a `tide.oversight.reason` attribute would strengthen the D-16 audit trail; it is machine-vocabulary, not free text) or delete the field.

### IN-02: `AnnotationRescopeResumedAt` is declared vocabulary with zero writers and zero readers

**File:** `api/v1alpha3/shared_types.go:777-780`
**Issue:** The condition-block doc describes resume-time-fence behavior for rescope holds that does not exist anywhere in the codebase. Dead config vocabulary — the exact class OVR-04 existed to delete. Remove it or implement the fence.

### IN-03: `LabelSupersededByRescope` doc comment states the wrong stamp time

**File:** `internal/owner/label.go:99-105`
**Issue:** Says the label is stamped "once the re-planned artifact is approved"; it is actually stamped at rescope-trigger time (`reconcileRescope` Step 2), which is load-bearing for CR-02's analysis. Fix the comment.

### IN-04: Two unbounded retry/poll loops in the rescope path

**File:** `internal/controller/rescope_hold.go:242-247`; `cmd/tide/rescope.go:366-389`
**Issue:** (a) A persistently failing artifact push retries every 5s forever at Info verbosity — no backoff, no bound, no Warning Event; the operator sees a silent stall. (b) `waitForPodCompletion` polls with no absolute timeout — a writer Pod stuck Pending (unschedulable PVC) hangs `tide rescope` until Ctrl-C. Suggest a capped backoff + Warning Event for (a) and a flag-tunable deadline for (b).

### IN-05: Span-emitter drift in `internal/systemloop`

**File:** `internal/systemloop/promotion_span.go:124-165, 213-226`; `pkg/otelai/attrs.go:113-121`
**Issue:** (a) `system.evaluation` never calls `span.SetStatus` (every sibling emitter does). (b) Promotion spans widen `tide.oversight.verb` to `promote`/`rollback` while the attrs.go key doc still declares the enum as exactly `cull|rescope|budget|resume` — docs/observability.md documents the wider set; update the key comment so consumers filtering on the documented enum aren't surprised.

### IN-06: CullReconciler RBAC markers under-declare the verbs its wired code uses

**File:** `internal/controller/cull_controller.go:62-71`
**Issue:** `cullRefund` patches Milestone/Phase **spec** (`retireOwnEnvelope`, `patchAllocatedCents`) but the reconciler's markers grant only `get;list;watch` on the main resources. It works today solely because controller-gen unions all markers in the package (milestone/phase controllers grant patch). If the controllers are ever split into separate ServiceAccounts, refunds 403 silently. Declare `patch` on milestones/phases here.

### IN-07: `ParseKindName` validates names as DNS-1123 *labels*, but K8s object names are DNS-1123 *subdomains*

**File:** `cmd/tide/kindname.go:90-94` (helper shared by the three reviewed verbs)
**Issue:** A legal dotted CR name (e.g. `phase/v1.2-cleanup`) is rejected client-side with "not a valid DNS-1123 label" even though the apiserver would accept it. Use `validation.IsDNS1123Subdomain` (with the 253-char bound) unless TIDE deliberately restricts materialized names to labels — in which case say so in the error message.

---

_Reviewed: 2026-08-07T10:48:01Z_
_Reviewer: Claude (gsd-code-reviewer)_
_Depth: standard_

---

## Resolution Log

All 20 findings addressed; 0 skipped. Each fix is one atomic commit, RED-first
wherever the finding described reachable wrong behavior (the RED output is
quoted in each commit message). House invariants held throughout: the
wave-boundary contract is unamended, settlement/refund still fires exactly
once behind durable markers, status writes stay optimistic-locked, no second
budget ledger was introduced, error paths stay fail-closed, the dashboard
stays GET-only, and the CLI gained no OTel exporter.

### Critical

| ID | Outcome | Commit | What changed |
|----|---------|--------|--------------|
| CR-01 | fixed | `7f83d058` | `resolveOversightAncestorChain` gains a Project hop, appended OUTSIDE the ownership walk (now split into `resolveOversightOwnershipChain`) so a dangling mid-chain ref cannot drop the widest hold. Resolves via `Milestone.Spec.ProjectRef` with an `owner.LabelProject` fallback; ancestors-only semantics preserved, so the rescoped Project's own planner re-dispatch stays unblocked. `checkCulled`/`checkBudgetExhausted` are already false for `*Project`, so the hop adds only the rescope hold. |
| CR-02 | fixed | `7998c04f` | `stampRescopeSupersededChildren` skips on label VALUE, not presence — re-stamping every superseded generation to the current revision so the one approval that replaces them all can select them all. |
| CR-03 | fixed | `e2438a43` | `rescopeSupersedeOnApproval` takes the manager's single production `ReservationStore` (all four reconcilers already carry `Deps.Reservations`) and passes `RefundFn: cullRefund(store)`. Also re-reads the node before its optimistic-locked status patch — the refund's ancestor credit usually targets the rescoped node itself, so the pre-cascade base collided with its own refund. |
| CR-04 | fixed | `448ba9b6` | On `AlreadyExists`, the reporter inspects the occupant: a rescope-superseded one poisons the whole batch loudly via a new `ErrSupersededNameCollision` sentinel (mirroring `ErrTidepoolShapeRejected` and the Kind-allowlist/tidepool-shape rejections in the same function). Renaming behind the planner's back was rejected — every `spec.dependsOn` edge in the envelope references the original names. An ordinary occupant keeps SUB-03 idempotent success; a failed read of the occupant is surfaced. |

### Warning

| ID | Outcome | Commit | What changed |
|----|---------|--------|--------------|
| WR-01 | fixed | `9ed6a397` | `killSubtreeJobs` filters on terminal CONDITIONS (`JobComplete`/`JobFailed` True), not `Status.Active`. Completion evidence still survives; the completed-Job fixture now carries the condition a real completed Job carries. |
| WR-02 | fixed | `af64f45f` | Two-phase `CullRefundKey`: a PENDING value recording the movement as ABSOLUTE targets is stamped before any side effect, the plan is applied, then the marker collapses to the original terminal `<uid>-<ts>` form (byte-identical, so older stamps still no-op). Absolute targets make every post-marker step idempotent, so a resumed pass re-applies without double-crediting. A malformed pending plan errors rather than silently recomputing. |
| WR-03 | fixed (documentation branch, deliberately) | `35628a50` | The review offered two remedies and asked for one; the scope is now stated precisely at every surface where the number appears (`v1alpha3.BudgetEnvelope` with the full derivation, `budget.SubtreeSettledCents`, the `BudgetExhausted` condition message, `BudgetEnvelopeSection.tsx`). The code branch was rejected and the reasoning recorded in `deferred-items.md` with the shape of the real fix: it closes only the Task-scoped half (level planner spend has no leaf at all), `LoopStatus.CostCents` is gate-coupled to `LoopPolicy.BudgetCents`, and adding a leaf commit at each of the five-plus settlement sites is the double-count class that bit Phase 57 live. The 62-UI-SPEC-locked aria-label is untouched. |
| WR-04 | fixed | `a63fde2f` | Seed ORIGIN is tracked per seed on `cullCascadeResult` (a pass can carry both marker and supersede seeds); `describeCull` and the refund span both read it. `opts.Reason` is now live, defaulting to `ReasonSupersededByRescope`. |
| WR-05 | fixed | `3aacfa98` | `synthesizeExperimentEvaluationSpan` moved after a successful `Status().Patch`, matching `recordPromotion`'s ordering and the mark-then-emit discipline that chooses span loss over duplication. |
| WR-06 | fixed | `679b7090` | `rescopePark` derived in `App.tsx` from `nodeRef.blockingConditions`. Pinned at the APP level on purpose — the component's own tests already exercised the prop; the untested wiring is how it shipped dead. |
| WR-07 | fixed | `3308eb57`, `83ae10bc` | Same-target move rejected up front (zero patches); `--to` re-Got after the shrink lands; both patches optimistic-locked. Fail-safe ordering preserved. |
| WR-08 | fixed | `84804ee9` | `resumeNodeScoped` uses `MergeFromWithOptimisticLock` inside `retry.RetryOnConflict`, re-reading each attempt. A condition already cleared by someone else short-circuits. |
| WR-09 | fixed (explicit decision recorded) | `da070e42` | DECISION: a Culled child is SATISFIED-BY-OPERATOR-DECISION (the review's option (a)). Made at `gates.BoundaryDetected`, the single seam both the up-stack gate hooks and the mid-stack push triggers consume, so all four levels agree. Option (b) — a permanent "rescope the parent to complete" condition — was rejected as making the verb unusable on its own primary use case. Rationale and the all-Culled edge recorded on `boundarySatisfiedBy`. |

### Info

All seven fixed in `ed4512f9` (each a clean root-shaped change; none reopened a locked decision, so no skip rationales were needed).

| ID | Outcome | What changed |
|----|---------|--------------|
| IN-01 | fixed | `tide.oversight.reason` is emitted (omitted when empty). Promotion/rollback spans pass `""` — the verb already IS the classification. `docs/observability.md` recipe 1 updated. |
| IN-02 | fixed | `AnnotationRescopeResumedAt` removed; the condition-block doc now states why `ConditionRescopeHold` needs no resume fence (cleared only by operator approval, never re-stamped by evidence). |
| IN-03 | fixed | Doc corrected to rescope-TRIGGER time, with the label's three readers named. |
| IN-04 | fixed | (a) The artifact-push retry returns its error (controller-runtime's capped exponential backoff + reconcile-error metrics) and emits a Warning Event; still unbounded by design, since giving up would strand the hold with stale text. (b) `waitForPodCompletion` bounded by `--writer-timeout` (default 10m, 0 = unbounded) with a message naming the likely PVC cause. |
| IN-05 | fixed | (a) `system.evaluation` and `system.promote`/`rollback` now call `span.SetStatus`. (b) The `keyOversightVerb` doc declares the full `cull|rescope|budget|resume|promote|rollback` enum. |
| IN-06 | fixed | `CullReconciler` declares `patch` on milestones/phases. The generated `role.yaml` is unchanged — controller-gen unions the package's markers, which is exactly why the under-declaration was invisible. |
| IN-07 | fixed | `IsDNS1123Subdomain`, not `IsDNS1123Label` — client-side validation must never be stricter than the server it anticipates. |

### Gates

| Gate | Result |
|------|--------|
| `go build ./...` | PASS |
| Unit tier (`go test -short`, 44 packages, e2e + test/integration excluded) | PASS, exit 0 |
| `make lint` (golangci-lint + DAG/dispatch import firewalls) | PASS, 0 issues |
| `make manifests generate` + `make helm` | zero-diff after the committed regeneration |
| `npx vitest run` (dashboard) | PASS, 38 files / 388 tests |

Not run here: `make test-int` (Layer B needs Docker + a kind cluster) and the
ci-only `verify-dashboard-freshness` / kind image-pin gates.

Known-flaky, NOT caused by these fixes: `project_boundary_push_test.go:685`
(debug13b Test 9) timed out once during a full-suite run in this worktree and
passed in isolation immediately after — the 6th occurrence of the tracked
`layer-a-envtest-flakes-pr9` CPU-contention class (five prior occurrences
recorded in `deferred-items.md`). A baseline full-suite run on untouched
`main` was used as the control; the final `-short` full run above is green.

_Fixed: 2026-08-07_
_Fixer: Claude (gsd-code-fixer)_
