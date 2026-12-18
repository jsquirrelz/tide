/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

// Package v1alpha3 contains TIDE's v1alpha3 CRD types.
//
// shared_types.go declares the status-condition vocabulary used uniformly
// across all six Kinds (Project, Milestone, Phase, Plan, Task, Wave) per
// CONTEXT.md "Claude's Discretion". Reconcilers call meta.SetStatusCondition
// with these constants.
package v1alpha3

const (
	// ConditionPending — initial state, awaiting first reconcile.
	ConditionPending = "Pending"
	// ConditionReady — object reached its terminal "OK" state.
	ConditionReady = "Ready"
	// ConditionReconciling — actively being processed by a reconciler.
	ConditionReconciling = "Reconciling"
	// ConditionFailed — terminal failure; surface via Status.Conditions message.
	ConditionFailed = "Failed"

	// Common Reasons used with meta.SetStatusCondition.
	ReasonInitialized            = "Initialized"
	ReasonAwaitingDispatch       = "AwaitingDispatch"
	ReasonFinalizerTimedOut      = "FinalizerTimedOut"
	ReasonSubagentDispatchFailed = "SubagentDispatchFailed"
)

// Phase 2 condition and reason constants — dispatch, validation, budget, and
// rate-limiting vocabulary used by the innermost reconcilers and the Plan
// admission webhook (Plans 07, 09, 10, 11).
const (
	// ConditionValidated — Plan admission webhook has accepted the Plan's DAG
	// and file-touch declarations (Plan 11 sets; Plan 09 reads).
	ConditionValidated = "Validated"
	// ConditionBudgetExceeded — Project absolute cost cap has been hit
	// (Plan 10 sets; TaskReconciler halts on this condition).
	ConditionBudgetExceeded = "BudgetExceeded"
	// ConditionRunning — task/wave/plan is actively executing.
	ConditionRunning = "Running"
	// ConditionSucceeded — task/wave/plan reached terminal success.
	ConditionSucceeded = "Succeeded"

	// ReasonCycleDetected — Plan DAG contains a dependency cycle; set on
	// Plan.Status.ValidationState=CycleDetected by the admission webhook.
	ReasonCycleDetected = "CycleDetected"
	// ReasonFileTouchMismatch — Task declares file touches not matching
	// PlanAdmission.FileTouchMode expectations.
	ReasonFileTouchMismatch = "FileTouchMismatch"
	// ReasonCapHit — a Task or Project cap (tokens, iterations, wall-clock) was
	// reached; TaskReconciler marks the Task failed with this reason.
	ReasonCapHit = "CapHit"
	// ReasonRateLimitHit — the provider rate-limiter was saturated; dispatcher
	// retries with backoff, eventually failing with this reason.
	ReasonRateLimitHit = "RateLimitHit"
	// ReasonBypassApplied — a gate bypass was explicitly applied by an operator;
	// used in Conditions.Message to surface the override.
	ReasonBypassApplied = "BypassApplied"
)

// Phase 3 condition vocabulary additions — up-stack reconcilers + push Job
// signaling (Plans 03-04, 03-05, 03-06, 03-07, 03-08). All three are set/
// cleared by Phase 3 reconcilers; the existing Pending/Ready/Reconciling/
// Failed/Validated/Running/Succeeded vocabulary remains the cross-Kind base.
const (
	// ConditionCloned — Project's per-run branch has been cloned + worktrees
	// initialized by the clone Job (Phase 3 D-B6 / ProjectReconciler extension).
	ConditionCloned = "Cloned"

	// ConditionAuthoringPlanner — a planner Job (Milestone/Phase/Plan) has been
	// dispatched and is still running. Cleared when the Job reaches a terminal
	// state and the child CRDs (Phase 3 D-A1 envelope childCRDs) have been
	// materialized. Reflects the "planning fans out wide" phase of dispatch.
	ConditionAuthoringPlanner = "AuthoringPlanner"

	// ConditionPushLeaseFailed — push Job rejected by --force-with-lease
	// (Phase 3 D-B6). Cleared by either a successful subsequent push or the
	// tideproject.k8s/bypass-push-lease=true annotation.
	ConditionPushLeaseFailed = "PushLeaseFailed"

	// ConditionPushLeakBlocked — push Job blocked by gitleaks (exit code 10,
	// envelope.reason=leak-detected). Phase 4 W-1 follow-up — distinct from
	// ConditionPushLeaseFailed so the operator-visible reason is unambiguous
	// (a secret was detected; no bypass annotation exists for this — the
	// only path forward is removing the secret from the staged artifacts and
	// re-running the boundary). Set by the ProjectReconciler push-result
	// envelope handler (plan 04-06 task 1).
	ConditionPushLeakBlocked = "PushLeakBlocked"

	// ConditionCloneFailed — the clone Job reached terminal-Failed (Failed>0,
	// Succeeded==0) after exhausting its BackoffLimit (Phase 27 WR-03). The
	// ProjectReconciler deletes the failed Job to fast-path a re-dispatch
	// instead of stalling on the clone Job's 300s TTL; this condition surfaces
	// the failure+recovery so an operator can see the clone stall window.
	ConditionCloneFailed = "CloneFailed"

	// ReasonBaseRefUnresolvable — the ConditionCloneFailed Reason for a clone
	// Job that terminal-failed with envelope reason "baseref-unresolvable"
	// (Phase 35 BASE-02, D-06/D-07). Unlike the existing "CloneJobFailed" reason
	// — which keeps its delete-and-re-dispatch meaning for transient/other clone
	// failures — this reason HALTS re-dispatch for the current generation
	// (classify-don't-retry): the condition is stamped with ObservedGeneration =
	// project.Generation and the dispatch guard skips clone dispatch while the
	// condition is True for that generation. An operator edit to spec.git.baseRef
	// bumps metadata.generation and releases the halt (recovery = one kubectl edit).
	ReasonBaseRefUnresolvable = "BaseRefUnresolvable"
)

// Debug defect #13b — boundary-push observability + bounded auto-retry.
//
// ConditionBoundaryPushed is a NON-TERMINAL condition on the Project that
// surfaces whether the already-integrated run branch has landed on the remote.
// Complete is NEVER gated on this condition: the Project reaches Complete on the
// control-plane succession roll-up (all Milestones Succeeded) independent of the
// boundary push, and this condition tracks the push outcome separately so a
// failed/never-landed push is observable without blocking succession.
const (
	// ConditionBoundaryPushed — True when the run branch is confirmed pushed
	// (boundary push Job Complete); False while a push attempt is in flight /
	// pending retry (Reason=Pushing) or once the bounded retry budget is
	// exhausted (Reason=PushFailed).
	ConditionBoundaryPushed = "BoundaryPushed"

	// ReasonPushed — the run branch is confirmed on the remote.
	ReasonPushed = "Pushed"
	// ReasonPushing — a boundary push attempt is in flight or pending retry.
	ReasonPushing = "Pushing"
	// ReasonPushFailed — the bounded boundary-push retry budget is exhausted;
	// the controller stops dispatching push Jobs and emits a Warning Event.
	ReasonPushFailed = "PushFailed"
)

// Phase 4 condition + reason vocabulary additions — gate-policy seam at every
// level boundary (plans 04-04, 04-05, 04-06). All four up-stack reconcilers
// (Milestone/Phase/Plan/Task) set ConditionWaveOrLevelPaused with one of the
// four Reasons below when the gate-policy hook trips; the annotation-driven
// approve/reject path (D-G3 / D-G4) flips the Reason in place rather than
// adding new condition types.
const (
	// ConditionWaveOrLevelPaused — set when a reconciler observes a gate-policy
	// value of "approve" or "pause" at a level boundary, OR when the Plan-level
	// Spec.Gates.PauseBetweenWaves check trips between consecutive waves
	// (D-G2). Cleared by the matching approve / resume annotation (D-G3 / D-G4).
	ConditionWaveOrLevelPaused = "WaveOrLevelPaused"

	// ReasonAwaitingApproval — gate=approve at this boundary and no
	// tideproject.k8s/approve-* annotation has been observed yet (D-G2).
	ReasonAwaitingApproval = "AwaitingApproval"
	// ReasonPausedAtBoundary — gate=pause OR PauseBetweenWaves=true halts the
	// dispatch without polling for an approval annotation; requires explicit
	// `tide resume` (D-G2).
	ReasonPausedAtBoundary = "PausedAtBoundary"
	// ReasonRejectedByUser — `tide reject` set the tideproject.k8s/reject
	// annotation; reconciler halts dispatch and leaves resources in place
	// for human inspection (D-G4).
	ReasonRejectedByUser = "RejectedByUser"
	// ReasonResumedByUser — `tide resume` cleared the reject annotation and
	// reconciliation has re-entered the normal advance path (D-G4).
	ReasonResumedByUser = "ResumedByUser"
	// ReasonApprovedByUser — operator ran `tide approve`; the level's
	// AwaitingApproval park is lifted (Status=ConditionFalse indicates pause
	// cleared). Mirrors ReasonResumedByUser; no new Status.Phase enum — the
	// level returns to Running and Succeeded fires only via ChildCount-gated
	// succession after all children complete. Phase 12 D-04.
	ReasonApprovedByUser = "ApprovedByUser"
)

// Phase 04.1 P1.4 condition + reason vocabulary — parent-resolution failure
// surfaces when a Task or Plan cannot find its owning Project via the
// `tideproject.k8s/project` label fast-path OR via an owner-ref chain walk
// (Task→Plan→Phase→Milestone→Project, bounded depth 5). Distinct from
// ConditionFailed because the resource is not terminally failed — it's
// awaiting either a label stamp from PlanReconciler (Task case) or an
// owner-ref addition (Plan case). Caller requeues after 30s and tries again.
const (
	// ConditionParentUnresolved is set on a Task or Plan when its parent
	// Project cannot be resolved by label or owner-chain walk; also set on a
	// Phase or Milestone (defect #17) when its direct parent-ref resolves to
	// NotFound.
	ConditionParentUnresolved = "ParentUnresolved"

	// ReasonNoProjectLabel — no tideproject.k8s/project label on the resource.
	ReasonNoProjectLabel = "NoProjectLabel"

	// ReasonNoOwnerRef — no Project owner ref in the (bounded) owner-ref chain.
	ReasonNoOwnerRef = "NoOwnerRef"

	// ReasonParentRefNotFound — the resource's direct parent-ref (defect #17:
	// Phase.spec.milestoneRef / Milestone.spec.projectRef) names a parent that
	// does not exist in the namespace. Surfaced (condition True — D-04, Phase
	// 41: True == parent unresolved — + Warning Event) before requeuing so the
	// stall is observable rather than silent.
	ReasonParentRefNotFound = "ParentRefNotFound"

	// ReasonParentResolved — set with Status=False once a previously-missing
	// parent-ref resolves successfully (D-04, Phase 41: the clear-on-resolve
	// counterpart to ReasonParentRefNotFound).
	ReasonParentResolved = "ParentResolved"
)

// Phase 11 condition + reason vocabulary — per-wave integration failure.
const (
	// ReasonWaveIntegrationFailed — a per-wave integration Job (BackoffLimit
	// exhausted) failed before wave k+1 could be dispatched. Plan is marked
	// terminal Failed; subsequent reconcile cycles see Phase=="Failed" and
	// exit early without requeueing.
	ReasonWaveIntegrationFailed = "WaveIntegrationFailed"
)

// Phase 34 condition + reason vocabulary — run-integrity integration-miss
// gate (INTEG-01..05). ConditionIntegrationIncomplete lives on the Project
// (D-11 — beside ConditionBoundaryPushed, since it's a push-gate outcome and
// the Project is what operators watch) and is set sticky (True) once the
// bounded boundary-push retry budget is exhausted on a completeness miss
// (D-08) OR immediately on a same-wave merge conflict surfacing at the
// project-boundary push (D-09). ReasonMergeConflict is also used on the
// PLAN's own Failed condition when a wave-integration merge conflict fails
// the Plan (D-10 — conflicting parallel tasks were not actually independent).
const (
	// ConditionIntegrationIncomplete — sticky push-gate-outcome condition on
	// the Project. True means the run branch is missing at least one
	// Succeeded task's worktree branch (a completeness miss, ReasonIntegrationIncomplete)
	// or hit a genuine merge conflict integrating a task branch
	// (ReasonMergeConflict). Cleared automatically the next time a verify+push
	// succeeds, or explicitly via `tide resume` (D-13).
	ConditionIntegrationIncomplete = "IntegrationIncomplete"

	// ConditionSuccessionBlocked — this level cannot advance because at least
	// one of its own children reached a terminal Failed phase. Succession
	// waits for every child to satisfy the boundary (Succeeded or Culled), so
	// a Failed child parks the parent indefinitely; before this condition the
	// only trace was a V(1) log line, leaving the run apparently Running while
	// it could never progress. Planner-level failures raise no FailureHalt
	// (setFailureHaltIfNeeded is Task-scoped), so this is the sole
	// operator-visible signal for that class.
	//
	// The condition is diagnostic, never a terminal: the level stays in its
	// current phase and keeps requeueing, so `tide resume --retry-failed`
	// (which resets Failed levels at all four kinds) clears the failure and
	// succession proceeds. Cleared automatically once no child is Failed.
	ConditionSuccessionBlocked = "SuccessionBlocked"

	// ReasonChildFailed — at least one child named in the condition message
	// has Status.Phase=Failed. Recovery is `tide resume --retry-failed`.
	ReasonChildFailed = "ChildFailed"

	// ReasonChildrenProgressing — no child is Failed; succession is merely
	// waiting on children still in flight. Used to clear ConditionSuccessionBlocked.
	ReasonChildrenProgressing = "ChildrenProgressing"

	// ReasonReporterFailed — the tide-reporter Job that materializes this
	// level's children reached Failed with no retry in flight, so the children
	// the envelope promised will never appear and succession waits forever on a
	// count that cannot be reached. Distinct from ReasonChildFailed, where the
	// children exist and one of them failed. Recovery is operator-driven: read
	// the named Job's logs, then re-drive the level (`tide resume
	// --retry-failed`, or re-plan) once the cause is fixed.
	ReasonReporterFailed = "ReporterFailed"

	// ReasonIntegrationIncomplete — the in-Job verify gate (`git merge-base
	// --is-ancestor` per expected branch, D-06) found at least one Succeeded
	// task's branch missing from the run branch after the bounded retry
	// budget (maxBoundaryPushAttempts) was exhausted (D-08). The condition
	// message names each missing task + branch (truncated, D-12).
	ReasonIntegrationIncomplete = "IntegrationIncomplete"

	// ReasonMergeConflict — a genuine git merge conflict (not a transient
	// infra failure) was hit integrating a task branch into the run branch.
	// Distinguished from ReasonIntegrationIncomplete because it is a content
	// problem requiring a human (D-09) — retries are NOT burned on a
	// conflict; the push/wave-integration Job parks/fails immediately.
	ReasonMergeConflict = "MergeConflict"
)

// Phase 33 condition + reason vocabulary — planner failure semantics (D4).
const (
	// ReasonPlannerFailed — phase or milestone planner exited nonzero with zero
	// children, preventing false-leaf succession. Level is marked terminal Failed;
	// run `tide resume --retry-failed` to reset and re-dispatch.
	ReasonPlannerFailed = "PlannerFailed"
)

// Phase 13 condition + reason vocabulary — provider billing halt (HALT-01).
const (
	// ConditionBillingHalt — provider returned a credit-exhaustion 400;
	// new dispatch is halted project-wide until the operator refills credits
	// and runs `tide resume`. Set by reconciler billing classifier on Project;
	// read by all five dispatch gates; cleared by tide resume. Phase 13 HALT-01.
	ConditionBillingHalt = "BillingHalt"

	// ReasonCreditBalanceTooLow — Anthropic API returned HTTP 400 with
	// "credit balance" in the error body. Set on Project by the reconciler
	// billing classifier.
	ReasonCreditBalanceTooLow = "CreditBalanceTooLow"

	// AnnotationBillingResumedAt — RFC3339 timestamp stamped by `tide resume`
	// when clearing the BillingHalt condition. Consumed by the reconciler
	// backstop (setBillingHaltIfNeeded) to ignore billing evidence from Jobs
	// created before the resume timestamp.
	AnnotationBillingResumedAt = "tideproject.k8s/billing-resumed-at"
)

// Phase 38 condition + reason vocabulary — unknown-model pricing fallback (COST-02).
const (
	// ConditionPricingFallbackActive — informational condition: a dispatch was
	// priced at the conservative (most-expensive) fallback tier because its
	// model was absent from the pricing table. Unlike BillingHalt it gates
	// NOTHING — dispatch continues; the condition exists so the fallback
	// survives pod GC and shows on Prometheus-less installs (Phase 38 COST-02
	// / D-02). Sticky for the run's lifetime (no clearer in v1.0.7).
	ConditionPricingFallbackActive = "PricingFallbackActive"

	// ReasonUnknownModelPriced — the dispatch's model missed the effective
	// price table even after date-suffix normalization; tokens were billed at
	// the conservative tier. Set on Project by setPricingFallbackIfNeeded.
	ReasonUnknownModelPriced = "UnknownModelPriced"
)

// Phase 14 condition + reason vocabulary — operator budget cap blocked (BUDGET-02).
const (
	// ConditionBudgetBlocked — operator's budget cap has been reached; new dispatch
	// is halted project-wide until the cap is raised (Spec.Budget.AbsoluteCapCents)
	// or the bypass annotation is applied. Set and cleared by the TaskReconciler
	// dispatch gate via setBudgetBlockedIfNeeded. Phase 14 BUDGET-02.
	ConditionBudgetBlocked = "BudgetBlocked"

	// ReasonBudgetCapReached — the project's absolute cost cap (or rolling cap) was
	// exceeded; set by the TaskReconciler dispatch gate via setBudgetBlockedIfNeeded.
	ReasonBudgetCapReached = "BudgetCapReached"

	// ReasonBudgetCapCleared — the project's cost cap is no longer exceeded (e.g.
	// the operator raised Spec.Budget.AbsoluteCapCents); the BudgetBlocked condition
	// is flipped to False so dispatch can resume. Phase 14 BUDGET-02.
	ReasonBudgetCapCleared = "BudgetCapCleared"
)

// Phase 25 condition + reason vocabulary — task failure halt (DISP-02 conservative).
const (
	// ConditionFailureHalt — a task failed under conservative FailureProfile;
	// new dispatch is halted project-wide until the operator runs
	// `tide resume --retry-failed`. Set by TaskReconciler.handleJobCompletion;
	// read by all four execution dispatch gates; cleared by tide resume. Phase 25 DISP-02.
	ConditionFailureHalt = "FailureHalt"

	// ReasonTaskFailedHalt — a member task failed and the Project's
	// FailureProfile is conservative; halt is set project-wide.
	ReasonTaskFailedHalt = "TaskFailedHalt"

	// AnnotationFailureResumedAt — RFC3339 timestamp stamped by
	// `tide resume --retry-failed` when clearing the FailureHalt condition.
	// Mirrors AnnotationBillingResumedAt. Optional: only needed if the
	// reconciler gates re-stamping FailureHalt against this timestamp.
	AnnotationFailureResumedAt = "tideproject.k8s/failure-resumed-at"
)

// Phase 51/52 condition + reason vocabulary — verification-loop halt
// (ESC-02/ESC-03). Third generation of the BillingHalt → FailureHalt →
// VerifyHalt halt-condition mirror. Originally scoped to the Task loop
// alone (Phase 51); Phase 52 generalizes it to every level's verification
// loop (plan-check re-plan exhaustion, Phase/Milestone/Project level-verify
// escalation) — still ONE halt class, never a per-level sibling family.
//
// What SETS it — setVerifyHaltIfNeeded (verify_halt.go) stamps
// ConditionVerifyHalt=True when a level's verification loop exhausts its
// resolved LoopPolicy.MaxIterations without an APPROVED evaluator verdict,
// OR (D-08) when a level's EscalationPolicy is "escalate" on exhaustion.
// Call sites: the Task loop's repairOrHalt (task_controller.go, Phase 51),
// the plan-check loop's re-plan-exhaustion/stall-detection path
// (plan_controller.go, Phase 52 D-05/D-06), and the Phase/Milestone/Project
// level-verify pre-Succeeded hook (level_status.go, Phase 52 D-07 —
// MaxIterations:0 means the first non-APPROVED verdict IS exhaustion).
//
// What READS it — checkVerifyHalt is wired into BOTH dispatch chains: the
// planner-tier checkDispatchHolds AND the Task-tier gateChecks (D-09) —
// because a BLOCKED verify means the artifact tree the next dispatch would
// build on is suspect, at every level.
//
// What CLEARS it — `tide resume` stamps AnnotationVerifyResumedAt when
// clearing the condition; mirrors AnnotationFailureResumedAt's CR-02
// resume time-fence so a straggler reconcile predating the resume cannot
// re-freeze the project.
//
// VerifyHalt is a DISTINCT halt class — never a reinterpretation of Failed
// wave semantics. A VerifyHalt leaves phase/wave-siblings/conservative-
// profile propagation untouched (ESC-03).
const (
	// ConditionVerifyHalt — the Task loop's verification exhausted
	// LoopPolicy.MaxIterations without an APPROVED evaluator verdict; new
	// dispatch is halted project-wide until the operator runs `tide resume`.
	ConditionVerifyHalt = "VerifyHalt"

	// ReasonVerifyExhausted — the Task loop reached MaxIterations without
	// an APPROVED evaluation; set on Project by setVerifyHaltIfNeeded.
	ReasonVerifyExhausted = "VerifyExhausted"

	// AnnotationVerifyResumedAt — RFC3339 timestamp stamped by `tide resume`
	// when clearing the VerifyHalt condition. Mirrors
	// AnnotationFailureResumedAt; consumed by setVerifyHaltIfNeeded's
	// resume time-fence to ignore verify-exhaustion evidence predating the
	// resume timestamp.
	AnnotationVerifyResumedAt = "tideproject.k8s/verify-resumed-at"
)

// Phase 28 condition + reason vocabulary — envelope import (IMPORT-01..05).
const (
	// ConditionImportComplete — the one-shot UID-rewrite import Job has
	// completed successfully; planner-dispatch holds clear at all 5 sites.
	// Set by ImportController on Project.Status.Conditions.
	ConditionImportComplete = "ImportComplete"

	// ReasonImportSucceeded — tide-import Job exited 0; all envelopes copied
	// and schema-converted to new-UID paths.
	ReasonImportSucceeded = "ImportSucceeded"

	// ReasonImportFailed — tide-import Job exited non-zero, or envelope
	// validation failed (ChildCount mismatch, Kind not allowlisted).
	// Operator must investigate and optionally apply AnnotationRetryImport.
	ReasonImportFailed = "ImportFailed"

	// ReasonCyclicPlanDetected — dag.ComputeWaves found a cycle in the
	// imported seed's dependency graph (Plan/Phase/Milestone dependsOn, run
	// BEFORE any client.Create). Distinct reason so the operator can tell a
	// cyclic plan apart from a generic import failure. Set by ImportController.
	ReasonCyclicPlanDetected = "CyclicPlanDetected"

	// AnnotationRetryImport — applied by operator to trigger an import retry
	// after ImportFailed; consumed by ImportController to reset import state.
	// Mirrors AnnotationBillingResumedAt pattern.
	AnnotationRetryImport = "tideproject.k8s/retry-import"
)

// Stage rescope proposal retention vocabulary.
const (
	// AnnotationStageRescopeProposal — applied by an operator (normally via
	// `tide rescope --replacement-ref`) to a Stage Project. Its JSON value
	// {"remoteRef":"refs/heads/...","commit":"<40-hex>"} asks the controller
	// to fetch that one remote branch in a tide-push Job and retain the exact
	// commit under a create-only Project reference. The integration branch
	// never moves. Retention grants no rescope; the Stage webhook still
	// authenticates the complete replacement.
	AnnotationStageRescopeProposal = "tideproject.k8s/stage-rescope-proposal"

	// ConditionStageProposalRetained — True when Git holds the annotated
	// commit under the Project's retained proposal reference, False with the
	// fetch outcome otherwise. The message names the commit it describes.
	ConditionStageProposalRetained = "StageProposalRetained"
)

// Phase 31 condition + reason vocabulary — project-planner adoption suppression (ADOPT-01 / D-01).
const (
	// ConditionProjectPlannerSuppressed — durable .status condition that permanently
	// suppresses project-planner re-dispatch on an adopted/imported Project once the
	// import tree is confirmed present (ConditionImportComplete=True and all child
	// Milestones exist). Survives manager restart because it lives in .status and is
	// self-documenting in `kubectl describe`. Read by reconcileProjectPlannerDispatch
	// as a short-circuit before the live List of owned Milestones, preventing a
	// cache-miss re-dispatch on cold restart (P-D2a pitfall). Phase 31 ADOPT-01 / D-01.
	ConditionProjectPlannerSuppressed = "ProjectPlannerSuppressed"

	// ReasonAdoptionComplete — the project-planner suppression was stamped because
	// the Project was imported (ConditionImportComplete=True) and its adoption tree
	// was confirmed present; the project-planner will not be re-dispatched.
	ReasonAdoptionComplete = "AdoptionComplete"
)

// Phase 54 condition + reason vocabulary — recognized-but-not-enabled
// vendor benign park (MIG-03 D-06).
//
// UnsupportedVendor is a PER-OBJECT condition on the DISPATCHING CR
// (Milestone/Phase/Plan/Task/Project — never a project-wide
// checkDispatchHolds entry, unlike BillingHalt/FailureHalt/VerifyHalt/
// BudgetBlocked): an unsupported vendor is one level's config error, not a
// project-wide spend/safety hold. A recognized-but-not-enabled vendor
// (pkg/dispatch.IsRecognizedVendor true, IsEnabledVendor false — e.g.
// "openai" until Phase 65 PROV-03) parks the dispatching CR benignly —
// no error, no Failed transition, no Job — and re-resolves on the next
// reconcile once the operator fixes the Project's vendor config. Set and
// cleared by setUnsupportedVendorCondition/clearUnsupportedVendorCondition
// (unsupported_vendor.go), gated at every dispatch chokepoint via
// vendorGate before any Job/envelope is built.
const (
	// ConditionUnsupportedVendor — the resolved vendor for this dispatch is
	// recognized (CRD-enum-valid, not a typo) but not enabled to dispatch
	// today; new dispatch for THIS object is parked until the operator
	// fixes the Project's vendor config. Never a Failed transition.
	ConditionUnsupportedVendor = "UnsupportedVendor"

	// ReasonUnsupportedVendor — the resolved vendor is recognized but not
	// in pkg/dispatch's enabled-vendor set; set by
	// setUnsupportedVendorCondition.
	ReasonUnsupportedVendor = "UnsupportedVendor"

	// ReasonVendorEnabled — the resolved vendor is now enabled (the
	// operator fixed the Project's vendor config, or Phase 65 grew the
	// enabled set); the condition is cleared to False by
	// clearUnsupportedVendorCondition.
	ReasonVendorEnabled = "VendorEnabled"

	// ReasonVendorOverrideRequiresModel — the resolved vendor is a
	// NON-default override (D-06, Phase 63 PROV-01) with no explicit model
	// set at the level or project tier; the chart's own per-level model
	// default never counts for a non-default vendor (it would silently
	// send an Anthropic model id to a different vendor's dispatch). Set by
	// vendorDispatchGate's D-06 check, which runs before the D-05
	// enabled-vendor check — same ConditionUnsupportedVendor type as
	// ReasonUnsupportedVendor, a DISTINCT reason so an operator can tell
	// "vendor not enabled yet" apart from "vendor override needs a model."
	ReasonVendorOverrideRequiresModel = "VendorOverrideRequiresModel"
)

// Phase 56 condition + reason vocabulary — tidepool fan-out rails (FAN-02
// D-10). TWO DISTINCT condition types, never one combined "tidepool
// blocked" condition (Pitfall 8): ConditionTidepoolShapeParked is a benign
// per-object park (config-declared shape over maxShape — mirrors Phase 54's
// UnsupportedVendor pattern); ConditionTidepoolWaveCapHeld is a dispatch-
// admission hold (per-wave aggregate cap breach — one more entry in
// checkDispatchHolds' ordered chain, independent of budget headroom).
const (
	// ConditionTidepoolShapeParked — a config-declared tidepool shape
	// exceeds the resolved per-shape maxShape rail; dispatch for THIS
	// object is parked (benign — no error, no Failed transition, no Job —
	// and re-resolves on the next reconcile once the operator edits the
	// Project's fanout config). D-10 leg 2.
	ConditionTidepoolShapeParked = "TidepoolShapeParked"

	// ReasonTidepoolOverMaxShape — the resolved shape N exceeds the
	// resolved maxShape rail; set by the tidepool rails gate.
	ReasonTidepoolOverMaxShape = "TidepoolOverMaxShape"

	// ConditionTidepoolWaveCapHeld — dispatching this tidepool group would
	// exceed the resolved per-wave aggregate cap (D-12); dispatch is held
	// until wave capacity frees. Capacity backpressure, not an authoring
	// error — never clamped, never re-planned. D-10 leg 3.
	ConditionTidepoolWaveCapHeld = "TidepoolWaveCapHeld"

	// ReasonTidepoolWaveCapExceeded — the wave's fanned-sibling count would
	// exceed the resolved aggregate cap; set by the wave-cap hold check.
	ReasonTidepoolWaveCapExceeded = "TidepoolWaveCapExceeded"

	// ReasonTidepoolGroupFailed — the group's terminal-succeeded sibling
	// count fell below reduce.minSuccess (D-08); stamped on the reduce CR,
	// which then fails normally like any ordinary Task failure — every
	// parent reconciler's existing BoundaryDetected succession check
	// already denies advancement on a non-Succeeded child, so no new
	// failure-propagation code path is needed.
	ReasonTidepoolGroupFailed = "TidepoolGroupFailed"

	// ReasonWinnerCarriedNothing (Plan 57-19 winner-integration guardrail) —
	// a VALID tidepool winner (a real group member, itself Succeeded) whose
	// product never landed: neither a non-empty tide/wt-<uid> branch nor
	// materialized child CRDs. Stamped on the reduce CR instead of the
	// ordinary TidepoolQuorumApproved/TidepoolJudgeApproved Succeeded
	// condition — distinct from ReasonTidepoolGroupFailed (that Reason means
	// "below reduce.minSuccess votes"; this one means "a valid winner carried
	// no product"). Closes the 57-18 false-green: a rung-planner winner's
	// empty worktree branch used to merge as a silent "Already up to date"
	// no-op and report green having promoted nothing.
	ReasonWinnerCarriedNothing = "WinnerCarriedNothing"
)

// Phase 61 condition + reason vocabulary — dynamic-workflow mutual exclusion
// (FAN-05 D-12): a tournament round and a generate-and-filter round must
// never both be enabled at the same level, and a single child must never
// author both request fields — either shape is a silent-precedence-pick
// hazard (T-61-09). ConditionDynamicWorkflowConflict parks loudly at
// admission (never a silent pick of one over the other) before either round
// fires.
const (
	// ConditionDynamicWorkflowConflict — both the tournament and
	// generate-and-filter config gates are enabled at the same level, OR a
	// single child authored both request fields; the seam's round dispatch
	// is parked (benign — no error, no Failed transition, no Job) until the
	// operator resolves the conflict. Never a silent precedence pick.
	ConditionDynamicWorkflowConflict = "DynamicWorkflowConflict"

	// ReasonTournamentGenerateFilterBothEnabled — both dynamic-workflow
	// gates (tournament + generateFilter) resolved open for the same round
	// trigger; set by the D-12 mutual-exclusion check at each seam's call
	// site.
	ReasonTournamentGenerateFilterBothEnabled = "TournamentGenerateFilterBothEnabled"

	// ReasonTournamentMergePromptWriteFailed (Plan 61-14 CR-04) — the
	// tournament merge member's own prompt-writer Job Failed.
	// ensureRoundPromptWritten returns an empty ctrl.Result{} on this
	// outcome (it has no per-Task condition/Event vocabulary of its own,
	// shared with the ordinary filter-round seed); tournamentMergePromptGate
	// stamps THIS Reconciling-typed Reason + a Warning Event on the merge
	// member itself so the failure is operator-visible and the Task keeps
	// requeuing until the reduce's own bounded merge-only retry
	// (retryOrExhaustTournamentMerge) re-drives it — never a silent,
	// unrequeued halt.
	ReasonTournamentMergePromptWriteFailed = "TournamentMergePromptWriteFailed"

	// ConditionTournamentPlanVerifyDrivePending (WR-05, 61-VERIFICATION.md
	// gap 5, Phase 61 Plan 61-20) — stamped on the tournament REDUCE Task by
	// driveTournamentPlanSeamVerifyReachable while a plan-rung winner's host
	// Plan has not yet validated. Status=True's LastTransitionTime is the
	// drive's durable "first parked at" clock (meta.SetStatusCondition only
	// refreshes it when Status actually changes, so re-stamping True on every
	// subsequent pending reconcile preserves the original instant); Status
	// flips to False once the drive gives up after
	// tournamentPlanSeamVerifyDriveBudget has elapsed. Regression for the
	// 61-16 live miss: the pre-fix one-shot drive silently left
	// Plan.Status.Phase empty forever whenever validation landed even one
	// reconcile after carryDone.
	ConditionTournamentPlanVerifyDrivePending = "TournamentPlanVerifyDrivePending"

	// ReasonTournamentPlanVerifyDriveWaiting — the host Plan has not yet
	// reached ValidationState Validated/FileTouchMismatch; the drive parks
	// the reduce on a bounded requeue and will re-check on the next
	// reconcile, within tournamentPlanSeamVerifyDriveBudget.
	ReasonTournamentPlanVerifyDriveWaiting = "TournamentPlanVerifyDriveWaiting"

	// ReasonTournamentPlanVerifyDriveMissed — the drive's bounded budget
	// elapsed with the host Plan still unvalidated: the round finalizes
	// anyway (never wedged), but the standing plan-check verify tier will
	// NOT run for it. Always paired with a Warning Event on the reduce (and,
	// best-effort, the host Plan) — a genuine miss must be loud, never a
	// silent V(0) log.
	ReasonTournamentPlanVerifyDriveMissed = "TournamentPlanVerifyDriveMissed"
)

// FailureProfileType is the failure-propagation policy for this Project.
// +kubebuilder:validation:Enum=strict;conservative
type FailureProfileType string

const (
	// FailureProfileStrict (default): non-dependent tasks in later waves
	// continue dispatching when an earlier task fails. The indegree model
	// enforces this automatically — only dependents are blocked.
	FailureProfileStrict FailureProfileType = "strict"

	// FailureProfileConservative: first task execution failure halts all
	// new dispatch project-wide (ConditionFailureHalt) until the operator
	// runs `tide resume --retry-failed`. In-flight Jobs complete naturally.
	FailureProfileConservative FailureProfileType = "conservative"
)

// Phase 23 condition + reason vocabulary — schema migration guard (SCHEMA-03),
// generalized in Phase 40 (D-04) to the current expectedSchemaRevision constant.
// ReasonRequiresReinstall is consumed by the Project reconciler old-object
// guard: any Project whose Spec.SchemaRevision != "v1alpha3" (i.e. it was
// authored under a prior schema revision and slipped into etcd before the CRD
// upgrade) is rejected with this reason and reconcile.TerminalError (no
// requeue). The operator must delete the old Project CR and re-apply it under
// the v1alpha3 shape.
//
// ReasonGlobalCycleDetected is consumed by the Phase-23 global cycle gate in the
// Project reconciler: when pkg/dag.ComputeWaves returns a CycleError over the
// assembled task-level dep graph, the Project's CycleDetected condition is set with
// this reason and the involved node names in the Message. Unlike RequiresReinstall,
// this is NOT a TerminalError — a subsequent plan edit may remove the cycle, so the
// reconciler requeues on Project changes.
const (
	// ReasonRequiresReinstall — Project was created under a prior schema
	// revision; the controller fail-closes with this reason and
	// reconcile.TerminalError. Reinstall: kubectl delete project <name> &&
	// kubectl apply -f <project.yaml> (with a v1alpha3-compliant manifest
	// including SchemaRevision: v1alpha3).
	ReasonRequiresReinstall = "RequiresReinstall"

	// ReasonGlobalCycleDetected — the assembled task-level dep graph for this
	// Project contains a cycle across plan/phase/milestone boundaries. Surfaced
	// as a CycleDetected status condition naming the involved nodes. Phase-24
	// fan-out of coarse scope deps may expose additional cycles; the Phase-23
	// gate catches task-level cycles only (conservative by construction).
	ReasonGlobalCycleDetected = "GlobalCycleDetected"
)

// LevelPhase constants for Status.Phase on the five level kinds (Milestone,
// Phase, Plan, Task, Wave). Distinct from Project's own Phase* vocabulary
// (project_types.go), which has a different value set entirely — the two
// namespaces are kept separate in this package rather than collapsed, so a
// per-kind duplicate block is not used. Field type stays string (no
// +kubebuilder:validation:Enum) — this is a non-breaking cleanup (Phase 41
// D-03): it closes the "typo compiles silently" failure class without
// changing the CRD schema.
const (
	// LevelPhasePending is the initial phase before any reconcile has run.
	LevelPhasePending = "Pending"
	// LevelPhaseRunning is set when dispatch is actively proceeding.
	LevelPhaseRunning = "Running"
	// LevelPhaseSucceeded is the terminal success phase.
	LevelPhaseSucceeded = "Succeeded"
	// LevelPhaseFailed is the terminal failure phase.
	LevelPhaseFailed = "Failed"
	// LevelPhaseAwaitingApproval is set when a gate-policy hook has parked
	// dispatch at this level pending an operator `tide approve`.
	LevelPhaseAwaitingApproval = "AwaitingApproval"
	// LevelPhaseZeroMembers is Wave-only: set by the wave aggregator when a
	// Wave's TaskRefs is empty (no member Tasks were ever assigned to it).
	LevelPhaseZeroMembers = "ZeroMembers"
	// LevelPhaseVerifying generalizes across every level's verification loop
	// (originally scoped to Task alone, Phase 51 TASK-01/EXEC-04;
	// generalized Phase 52 D-03/D-07). For a Task: set when the executor Job
	// exits 0 (belief-complete, never correctness) for a Task carrying a
	// locked verification contract, and an independent verifier Job has
	// been dispatched against it — the Execution loop never stamps
	// LevelPhaseSucceeded directly for a contract-bearing Task, only the
	// verifier's consumed verdict can (Plan 07); a Task with no contract
	// preserves the pre-Phase-51 exit-0 -> Succeeded path (OQ2). For a Plan:
	// set once the planner Job has completed and the reporter has finished
	// materializing child Tasks, gating child Task dispatch on an APPROVED
	// plan-check verdict (D-03). For Phase/Milestone/Project: set at the
	// moment the level would otherwise stamp Succeeded, when a resolved
	// verification contract exists — semantic verification of the
	// observable outcome runs alongside the existing mechanical merge-
	// ancestry completeness gate (D-07). A level with no resolved
	// verification contract skips Verifying entirely (absence of config is
	// the off-switch).
	LevelPhaseVerifying = "Verifying"
	// LevelPhaseVerifyHalted generalizes across every level's verification
	// loop (originally scoped to Task alone, Phase 51 ESC-03; generalized
	// Phase 52 D-07/D-08): the terminal state a verification loop reaches
	// when it exhausts its resolved LoopPolicy.MaxIterations, hits a
	// BLOCKED verdict, an unreadable verifier envelope, or an anti-gaming
	// escalation without an APPROVED verdict. At MaxIterations:0 levels
	// (Phase/Milestone/Project, D-07) any non-APPROVED verdict IS
	// exhaustion — there is no repair branch. It is a DISTINCT halt class
	// from LevelPhaseFailed — never a reinterpretation of Failed wave
	// semantics (ESC-03). Unlike a Failed level, a VerifyHalted level does
	// NOT trip the conservative-profile FailureHalt backstop (gateChecks)
	// and its recovery path is `tide resume` (clears ConditionVerifyHalt
	// project-wide), not `tide resume --retry-failed`. The project-wide
	// ConditionVerifyHalt that haltVerify stamps alongside this phase is
	// what freezes new dispatch; this phase keeps a halted level
	// grep-distinguishable from an execution failure at every phase
	// switch/== call site.
	LevelPhaseVerifyHalted = "VerifyHalted"

	// LevelPhaseCulled (Phase 62 OVR-01) is a human-decided terminal that
	// reuses the strict-profile failure contract's SHAPE — siblings
	// continue, dependents never dispatch — the wave-boundary contract is
	// NOT amended. It is a DISTINCT terminal from LevelPhaseFailed, never a
	// reinterpretation of it: Failed means the execution attempt itself
	// errored; Culled means a human ended the subtree on purpose (directly
	// via spec.culled, or cascaded from an ancestor's cull). Set by the
	// cull-cascade reconciler once ConditionCulled is stamped True.
	LevelPhaseCulled = "Culled"
)

// Phase 62 condition + reason vocabulary — Oversight command surface
// (OVR-01/OVR-02/OVR-03). ConditionBudgetExhausted is the fifth generation
// of the BillingHalt -> FailureHalt -> VerifyHalt -> EvalBudgetHalt
// halt-condition mirror, but PER-OBJECT scoped (mirrors UnsupportedVendor's
// per-object, not project-wide, park) — a breach parks exactly the affected
// subtree, never the whole project. ConditionCulled and ConditionRescopeHold
// are new per-object condition types with no prior halt-class analog.
//
// What SETS ConditionCulled — the cull-cascade reconciler stamps it True on
// every node the eager cascade marks Culled: the node the operator directly
// marked (spec.culled) gets ReasonCulledByOperator; every transitive
// dependent the cascade walks via globalDependentsMapper gets
// ReasonCulledUpstream. Terminal — never cleared (D-06); recovery is
// `tide rescope` on the parent, never an un-cull.
//
// What SETS ConditionRescopeHold — the rescope reconciler stamps it
// (ReasonRescopeInProgress) the moment spec.rescope carries a revision not
// yet reflected in RescopeAppliedRevision: dispatch under the node holds,
// in-flight pods are killed, and that level's planner re-runs on the edited
// artifact (D-03/D-04). Flips to ReasonSupersededByRescope once the
// re-planned artifact is approved at the descent gate and the old subtree
// is atomically culled (D-01 supersede-on-approval).
//
// What SETS ConditionBudgetExhausted — a dispatch-admission check finds the
// resolved envelope chain (this node's own envelope if set, and every set
// ancestor's, D-12b — the tightest binds first) would be breached by the
// next dispatch. STICKY like EvalBudgetHalt: headroom reappearing on a
// routine poll never clears it (D-12a) — only an explicit `tide resume`
// against the parked node lifts it.
//
// What CLEARS — `tide resume` stamps AnnotationBudgetEnvelopeResumedAt when
// lifting a scoped ConditionBudgetExhausted, mirroring
// AnnotationVerifyResumedAt's resume-time-fence discipline so a straggler
// reconcile predating the resume cannot re-freeze the node.
// ConditionRescopeHold has no resume fence and needs none: it is cleared
// only by rescopeSupersedeOnApproval, on the operator's own approval, never
// re-stamped by evidence — so there is no straggler to fence against. (IN-02:
// an AnnotationRescopeResumedAt constant describing a fence that does not
// exist was declared here with zero writers and zero readers, the exact
// dead-config class OVR-04 exists to delete. Removed rather than
// implemented.)
const (
	// ConditionCulled — this node's subtree has been permanently ended,
	// either by a direct operator cull marker or by cascading from an
	// ancestor's cull (OVR-01). Terminal, never cleared (D-06).
	ConditionCulled = "Culled"

	// ReasonCulledByOperator — spec.culled was set directly on this node by
	// the operator.
	ReasonCulledByOperator = "CulledByOperator"

	// ReasonCulledUpstream — this node was marked Culled by the eager
	// cascade walking an ancestor's direct cull, not by its own
	// spec.culled.
	ReasonCulledUpstream = "CulledUpstream"

	// ConditionRescopeHold — dispatch under this node is held while its
	// goal is being revised: the level's planner is re-running on the
	// edited artifact (OVR-02).
	ConditionRescopeHold = "RescopeHold"

	// ReasonRescopeInProgress — spec.rescope names a revision not yet
	// reflected in RescopeAppliedRevision; hold/kill has fired and the
	// re-plan is in flight.
	ReasonRescopeInProgress = "RescopeInProgress"

	// ReasonSupersededByRescope — the re-planned artifact was approved at
	// the descent gate; the old subtree was atomically culled and the new
	// children materialized (D-01).
	ReasonSupersededByRescope = "SupersededByRescope"

	// ConditionBudgetExhausted — the resolved budget-envelope chain for
	// this subtree has no headroom for the next dispatch (OVR-03); parks
	// exactly this subtree, mirroring BillingHalt/EvalBudgetHalt's sticky
	// park-until-resume shape but scoped to one node instead of
	// project-wide.
	ConditionBudgetExhausted = "BudgetExhausted"

	// ReasonSubtreeBudgetExhausted — the tightest-binding envelope in the
	// chain (this node's own, or a set ancestor's, D-12b) would be
	// breached by the next dispatch.
	ReasonSubtreeBudgetExhausted = "SubtreeBudgetExhausted"

	// AnnotationBudgetEnvelopeResumedAt — RFC3339 timestamp stamped by
	// `tide resume` when clearing a scoped ConditionBudgetExhausted.
	// Mirrors AnnotationVerifyResumedAt's resume-time-fence discipline.
	AnnotationBudgetEnvelopeResumedAt = "tideproject.k8s/budget-envelope-resumed-at"
)

// Phase 55 condition + reason vocabulary — System-loop eval-budget halt
// (SYS-04). Fourth generation of the BillingHalt -> FailureHalt -> VerifyHalt
// halt-condition mirror — deliberately NOT the same chokepoint as the prior
// three.
//
// What SETS it — the internal/systemloop SystemExperiment controller's own
// dispatch path, when the eval-budget ReservationStore (a SECOND, wholly
// independent instance from the Project's production budget store) reports
// no headroom for a candidate-vs-baseline dispatch, or when
// Project.Spec.Budget.EvalCapCents is unset/zero (fail-closed: no allocated
// eval budget means System-loop experiments refuse to dispatch at all).
//
// What READS it — ONLY the System-loop's own dispatch call site.
// ConditionEvalBudgetHalt is deliberately NOT added to
// internal/controller/dispatch_helpers.go's checkDispatchHolds — that
// function is the shared chokepoint for Billing/Failure/Verify holds across
// every planner-tier reconciler AND TaskReconciler, and folding this
// condition in would halt PRODUCTION dispatch when the (unrelated) eval
// budget is exhausted, violating SC4's "exhausting it halts experiments
// without touching production dispatch." A future refactor that "cleans up"
// this divergence by moving ConditionEvalBudgetHalt into checkDispatchHolds
// is a regression, not a simplification (RESEARCH.md Pitfall 1).
const (
	// ConditionEvalBudgetHalt — the System-loop's eval-budget
	// ReservationStore has no headroom for a candidate-vs-baseline dispatch,
	// or no eval budget is allocated at all; new SystemExperiment dispatch
	// is halted. STICKY (55-08 hazard-fix, operator decision): once True on
	// an experiment, headroom reappearing on a routine poll is NEVER
	// sufficient to clear it — only an explicit
	// tideproject.k8s/resume-system=true annotation (AnnotationSystemResume)
	// re-derives the gate and may clear it. This closes the live incident
	// where raising Project.Spec.Budget.EvalCapCents to fund ONE experiment
	// implicitly re-authorized EVERY halted experiment on its next poll.
	// Scoped exclusively to System-loop dispatch — see the package doc
	// comment above for the "never in checkDispatchHolds" invariant.
	ConditionEvalBudgetHalt = "EvalBudgetHalt"

	// ReasonEvalBudgetExceeded — the eval-budget ReservationStore's
	// committed+reserved spend would exceed Project.Spec.Budget.EvalCapCents.
	ReasonEvalBudgetExceeded = "EvalBudgetExceeded"

	// ReasonEvalBudgetNotConfigured — Project.Spec.Budget.EvalCapCents is
	// unset or zero; the operator has not allocated an eval budget, so
	// System-loop experiments fail-closed rather than dispatching unbounded.
	ReasonEvalBudgetNotConfigured = "EvalBudgetNotConfigured"

	// ReasonManifestIntersection — a SystemCandidate's declared ChangedPaths
	// intersects the experiment's protected-path set (its own evaluator,
	// baseline, or fixtures); SYS-03's anti-gaming hard block, set BEFORE
	// any eval dispatch.
	ReasonManifestIntersection = "ManifestIntersection"

	// AnnotationSystemRollback — stamped by an operator to request rollback
	// of an already-promoted SystemExperiment's PromotionRecord, mirroring
	// the AnnotationApprovePrefix handshake shape used by the gates package.
	AnnotationSystemRollback = "tideproject.k8s/rollback-system"

	// AnnotationSystemResume — stamped by an operator (via `tide resume
	// <project> --system <experiment>`, or directly with kubectl as the
	// sanctioned escape hatch) to explicitly clear a sticky
	// ConditionEvalBudgetHalt on a SystemExperiment. One-shot: the
	// controller consumes it on the reconcile that re-derives the budget
	// gate fresh, regardless of outcome — a resume that still finds no
	// headroom re-halts (sticky again) rather than looping. Mirrors the
	// AnnotationApprovePrefix / AnnotationSystemRollback handshake shape.
	AnnotationSystemResume = "tideproject.k8s/resume-system"
)

// SystemExperiment-specific Status.Phase constants (SYS-01/SYS-03). The rest
// of the experiment lifecycle reuses the existing LevelPhasePending/Running/
// AwaitingApproval/Succeeded/Failed vocabulary above — these three cover the
// System-loop-specific terminal/park states that vocabulary has no analog
// for.
const (
	// SystemExperimentPhaseManifestBlocked is set when SYS-03's manifest
	// intersection finds the candidate's declared ChangedPaths overlaps the
	// experiment's protected-path set. Set BEFORE any eval dispatch.
	SystemExperimentPhaseManifestBlocked = "ManifestBlocked"

	// SystemExperimentPhaseRejected is set when the operator rejects the
	// experiment's evidence packet at the "system" approval gate — the
	// candidate's config is never applied.
	SystemExperimentPhaseRejected = "Rejected"

	// SystemExperimentPhaseRolledBack is set once a promoted experiment's
	// PromotionRecord has been reverted (RolledBackAt stamped).
	SystemExperimentPhaseRolledBack = "RolledBack"
)
