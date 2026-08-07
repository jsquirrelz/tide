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

// experiment_completion.go — the Running-phase half of ExperimentReconciler
// (55-05, the evidence-gate half of SYS-01): consumes a terminal evaluator
// Job's verdict, classifies it fail-closed, settles the eval reservation,
// records the evidence packet, and parks APPROVED evidence at
// AwaitingApproval for the human. Mirrors level_verify.go's
// handleLevelVerifierCompletion/exhaustLevelVerify shape (D-04 fail-closed
// classification, patch-then-settle ordering), generalized here to
// ExperimentDeps's own VerifierOutReader seam instead of the role-aware
// podjob.EnvelopeReader type assertion — Deps.VerifierOut already IS the
// verifier-specific reader, so no assertion dance is needed.
package systemloop

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	// exitReasonVerifierEnvelopeUnreadable mirrors level_verify.go's
	// identical exit-reason vocabulary (handleLevelVerifierCompletion) — an
	// unreadable verifier envelope (including a Job that never wrote a
	// verifier termination stub) fails closed under this reason, never a
	// silent park.
	exitReasonVerifierEnvelopeUnreadable = "VerifierEnvelopeUnreadable"

	// exitReasonEvidenceRejected is the System-loop-specific terminal for a
	// classified REPAIRABLE/BLOCKED verdict: the envelope WAS readable — the
	// evidence itself just didn't clear the bar. Evidence is the NECESSARY
	// condition; this experiment never reaches the approval park.
	exitReasonEvidenceRejected = "EvidenceRejected"

	// highSeverityFindingToken mirrors task_controller.go's unexported
	// gateCommandFindingSeverity constant, duplicated rather than shared —
	// this package cannot import internal/controller (RESEARCH.md Pitfall
	// 2). Documented at pkg/dispatch/verdict.go's Finding.Severity: "the
	// high-severity token 'blocker' is the value
	// [pkg/dispatch.TerminationStub]'s HighSeverityCount keys off."
	highSeverityFindingToken = "blocker"

	// evaluatorJobMissingGrace bounds how long a Running experiment
	// tolerates its evaluator Job being absent from the (possibly lagging)
	// informer cache before the absence is treated as a real deletion
	// (TTL-GC or external delete). Comfortably above informer lag, far
	// below jobspec.go's 600s DefaultTTLSecondsAfterFinished.
	evaluatorJobMissingGrace = 2 * time.Minute
)

// reconcileRunning consumes a terminal evaluator Job's verdict for a Running
// SystemExperiment. Idempotent by construction: exp.Status.Evaluation is
// written exactly once (guard below) — a second reconcile of an
// already-parked/failed experiment (the annotation self-watch re-triggering,
// or a routine requeue) is a pure no-op, never a double settle or a
// rewritten evidence packet.
func (r *ExperimentReconciler) reconcileRunning(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment) (ctrl.Result, error) {
	if exp.Status.Evaluation != nil {
		return ctrl.Result{}, nil
	}

	var project tideprojectv1alpha3.Project
	if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: exp.Spec.ProjectRef}, &project); err != nil {
		if apierrors.IsNotFound(err) {
			return r.patchParentUnresolved(ctx, exp, reasonProjectNotFound,
				fmt.Sprintf("Project %q not found", exp.Spec.ProjectRef))
		}
		return ctrl.Result{}, err
	}

	uid := string(exp.UID)
	jobName := podjob.VerifierJobName("system", uid, 1)
	var job batchv1.Job
	if err := r.Get(ctx, client.ObjectKey{Namespace: exp.Namespace, Name: jobName}, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return r.reconcileRunningJobMissing(ctx, exp, string(project.UID), jobName)
		}
		return ctrl.Result{}, err
	}
	if !isSystemVerifierJobTerminal(&job) {
		// Still running: nothing to do this reconcile.
		return ctrl.Result{}, nil
	}

	// Terminal (Complete or Failed either way — see below). Reading the
	// verifier envelope regardless of the Job's own success/failure is
	// deliberate: a Job that failed WITHOUT ever writing a verifier
	// termination stub surfaces as a read error here (backend.go's
	// ReadVerifierOut has no filesystem fallback for the verifier role), so
	// "Job terminal-failure with no stub" and "ReadVerifierOut returns an
	// error" collapse into the SAME fail-closed branch below.
	out, rErr := r.Deps.VerifierOut.ReadVerifierOut(ctx, string(project.UID), uid)
	if rErr != nil {
		return r.patchRunningFailed(ctx, exp, string(pkgdispatch.VerdictBlocked), exitReasonVerifierEnvelopeUnreadable, rErr.Error())
	}
	return r.patchRunningTerminal(ctx, exp, out)
}

// reconcileRunningJobMissing handles a Running experiment whose evaluator
// Job cannot be found. Two very different windows land here: (a) the Job
// was JUST created and the informer cache has not caught up yet, and (b)
// the Job completed and the TTL controller GC'd it (jobspec.go's 600s TTL)
// before this reconcile consumed the verdict — e.g. the manager was down
// across the TTL window. The delete event fires exactly one reconcile, so
// parking silently here would strand the experiment in Running forever with
// no sanctioned recovery (resume --system refuses: no halt condition).
//
// Order of operations: try the envelope FIRST — a completed-then-GC'd Job
// may have left a readable EnvelopeOut; readable means the verdict is
// consumable exactly as if the Job were still present. Otherwise requeue
// inside a short grace fence for (a); beyond the fence, fail closed as
// VerifierEnvelopeUnreadable — never a silent park.
func (r *ExperimentReconciler) reconcileRunningJobMissing(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, projectUID, jobName string) (ctrl.Result, error) {
	out, rErr := r.Deps.VerifierOut.ReadVerifierOut(ctx, projectUID, string(exp.UID))
	if rErr == nil {
		return r.patchRunningTerminal(ctx, exp, out)
	}
	running := meta.FindStatusCondition(exp.Status.Conditions, tideprojectv1alpha3.ConditionRunning)
	if running != nil && time.Since(running.LastTransitionTime.Time) < evaluatorJobMissingGrace {
		// (a) plausible informer lag after a fresh dispatch — give the
		// cache time; the Owns watch usually beats this timer anyway.
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}
	return r.patchRunningFailed(ctx, exp, string(pkgdispatch.VerdictBlocked), exitReasonVerifierEnvelopeUnreadable,
		fmt.Sprintf("evaluator job %s no longer exists (TTL-GC or external delete) and its envelope is unreadable: %v", jobName, rErr))
}

// patchRunningFailed records a fail-closed evidence packet (Decision=decision)
// and fails the experiment with exitReason. Settle happens AFTER the status
// patch lands — mirrors exhaustLevelVerify/settleLevelVerifierSpend's
// patch-then-settle ordering (level_verify.go): the evidence packet is the
// priority write, and budget.ReservationStore.Settle is idempotent (a
// crash between patch and settle just leaves a stale reservation entry,
// self-healing on the next RederiveReservations pass — never a
// silently-dropped evidence packet).
func (r *ExperimentReconciler) patchRunningFailed(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, decision, exitReason, message string) (ctrl.Result, error) {
	now := metav1.Now()
	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Evaluation = &tideprojectv1alpha3.EvaluationSummary{
		Decision:    decision,
		CompletedAt: &now,
	}
	exp.Status.ExitReason = exitReason
	exp.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:    tideprojectv1alpha3.ConditionFailed,
		Status:  metav1.ConditionTrue,
		Reason:  exitReason,
		Message: message,
	})
	if pErr := r.Status().Patch(ctx, exp, patch); pErr != nil {
		return ctrl.Result{}, pErr
	}
	r.Deps.EvalReservations.Settle(string(exp.UID))
	return ctrl.Result{}, nil
}

// patchRunningTerminal classifies a readable verifier envelope fail-closed
// (via the shared pkgdispatch.ClassifyVerdict — reused, never reimplemented:
// a nil/empty/malformed out.Verdict marshals to "null"/"{}" and classifies
// to VerdictBlocked exactly like any other unparseable gate_decision, so no
// separate nil-Verdict branch is needed here), settles the reservation
// exactly once, records CostCents, and branches the terminal outcome:
// APPROVED parks at AwaitingApproval for the human (evidence is necessary,
// the human is sufficient — promotion never happens on this path);
// REPAIRABLE/BLOCKED fails the experiment with the full evidence packet
// still recorded on Status as the SYS-01 artifact trail.
func (r *ExperimentReconciler) patchRunningTerminal(ctx context.Context, exp *tideprojectv1alpha3.SystemExperiment, out pkgdispatch.EnvelopeOut) (ctrl.Result, error) {
	raw, mErr := json.Marshal(out.Verdict)
	if mErr != nil {
		return r.patchRunningFailed(ctx, exp, string(pkgdispatch.VerdictBlocked), exitReasonVerifierEnvelopeUnreadable, mErr.Error())
	}
	verdict := pkgdispatch.ClassifyVerdict(raw)

	var findingsCount, highSeverityCount int32
	message := "evaluator verdict rejected"
	if out.Verdict != nil {
		findingsCount = int32(len(out.Verdict.Findings))
		for _, f := range out.Verdict.Findings {
			if f.Severity == highSeverityFindingToken {
				highSeverityCount++
			}
		}
		if out.Verdict.Summary != "" {
			message = out.Verdict.Summary
		}
	}

	now := metav1.Now()
	patch := client.MergeFrom(exp.DeepCopy())
	exp.Status.Evaluation = &tideprojectv1alpha3.EvaluationSummary{
		Decision:          string(verdict),
		FindingsCount:     findingsCount,
		HighSeverityCount: highSeverityCount,
		CompletedAt:       &now,
	}
	exp.Status.CostCents = out.Usage.EstimatedCostCents

	switch {
	case verdict == pkgdispatch.VerdictApproved:
		exp.Status.Phase = tideprojectv1alpha3.LevelPhaseAwaitingApproval
		meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
			Type:   tideprojectv1alpha3.ConditionWaveOrLevelPaused,
			Status: metav1.ConditionTrue,
			Reason: tideprojectv1alpha3.ReasonAwaitingApproval,
			Message: fmt.Sprintf(
				"SystemExperiment awaiting operator promotion approval — run: tide approve %s --system %s (annotation tideproject.k8s/approve-system=true)",
				exp.Spec.ProjectRef, exp.Name,
			),
		})
	case exp.Spec.ShadowPair != nil:
		// Phase 57 D-03: a shadow-pair floor judgment is an absolute-floor
		// check, never a comparative gate — "every outcome parks at SYS-01
		// with both artifacts attached, no auto-promote, no auto-reject, no
		// pre-filter" (a match-or-beat pre-filter is exactly the
		// evidence-DECIDED pattern the 2026-07-22 Oversight reframe
		// rejected). Unlike the comparative candidate-vs-baseline path
		// below, a REPAIRABLE/BLOCKED floor verdict is still evidence for
		// the human, never an automatic termination — the human decides
		// whether to approve, reject, or iterate.
		exp.Status.Phase = tideprojectv1alpha3.LevelPhaseAwaitingApproval
		meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
			Type:   tideprojectv1alpha3.ConditionWaveOrLevelPaused,
			Status: metav1.ConditionTrue,
			Reason: tideprojectv1alpha3.ReasonAwaitingApproval,
			Message: fmt.Sprintf(
				"Shadow-pair floor verdict %s recorded — evidence informs, the human decides: run tide approve %s --system %s to promote (annotation tideproject.k8s/approve-system=true) or annotate tideproject.k8s/reject=<reason> to decline",
				verdict, exp.Spec.ProjectRef, exp.Name,
			),
		})
	default: // pkgdispatch.VerdictRepairable, pkgdispatch.VerdictBlocked (non-shadow) and ClassifyVerdict's own fail-closed default
		exp.Status.ExitReason = exitReasonEvidenceRejected
		exp.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed
		meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
			Type:    tideprojectv1alpha3.ConditionFailed,
			Status:  metav1.ConditionTrue,
			Reason:  exitReasonEvidenceRejected,
			Message: message,
		})
	}

	if pErr := r.Status().Patch(ctx, exp, patch); pErr != nil {
		return ctrl.Result{}, pErr
	}

	// OBS-06 D-15/D-62-05b: the evaluation span is emitted AFTER a successful
	// status patch (WR-05). The once-only argument — "gated on
	// reconcileRunning's pre-patch exp.Status.Evaluation == nil" — only holds
	// when the patch actually lands: on a Conflict or any transient patch
	// error the reconcile retries, re-enters patchRunningTerminal, and would
	// emit a SECOND system.evaluation span. Patch-then-emit matches
	// recordPromotion's ordering in this same package and the codebase's
	// mark-then-emit discipline generally (emitBudgetResumeSpanIfNeeded,
	// PhaseSpanEmittedUID), which deliberately chooses span loss over span
	// duplication. Emission never blocks or fails this reconcile —
	// synthesizeExperimentEvaluationSpan returns a bool, never an error, and
	// every skip path already logs internally. parkedForApproval covers both
	// branches above that leave the experiment at AwaitingApproval.
	parkedForApproval := verdict == pkgdispatch.VerdictApproved || exp.Spec.ShadowPair != nil
	synthesizeExperimentEvaluationSpan(ctx, r.Client, exp, out, verdict, parkedForApproval)

	r.Deps.EvalReservations.Settle(string(exp.UID))
	return ctrl.Result{}, nil
}
