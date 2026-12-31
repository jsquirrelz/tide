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

package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

// Accounting and stopped-work recovery precede acceptance. New publication
// uses the development outcome gate; rollback can observe retained acceptance.
func (r *StageReconciler) reconcileStageAcceptance(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project) (bool, ctrl.Result, error) {
	e := scope.Status.VerificationExecution
	if e == nil || e.State != stageExecutionCompleted || !e.Settled || e.Output == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
	if ready != nil && ready.Status == metav1.ConditionTrue && ready.Reason == stageAcceptedReason && ready.ObservedGeneration == scope.Generation {
		// An existing current observation grants no publication authority.
		// Revalidate its original proof without taking a new writer's Lease.
		err := retryNativeObservation(ctx, func() error {
			_, err := r.observeStageAcceptedCondition(ctx, repo, scope, stageStoppedProven(ctx, scope))
			return err
		})
		if err == nil && meta.FindStatusCondition(scope.Status.Conditions, "Accepted") == nil {
			current := scope.DeepCopy()
			rememberAcceptance(current)
			if !reflect.DeepEqual(scope.Status, current.Status) {
				err = r.Status().Patch(ctx, current, client.MergeFromWithOptions(scope, client.MergeFromWithOptimisticLock{}))
				if err != nil { // The native proof succeeded. Retry only the optional status backfill.
					return true, ctrl.Result{RequeueAfter: time.Second}, nil
				}
			}
		}
		return true, ctrl.Result{RequeueAfter: acceptedRevalidationBackstop}, err
	}
	out, err := stageadmission.ReadOutcomeOutput(ctx, repo, scope, *e.Output)
	if err != nil {
		return true, result, err
	}
	if out.Verdict != nil && out.Verdict.Verdict == dispatch.VerdictRepairable {
		result, err := r.reconcileStageRepair(ctx, repo, scope, project, out)
		return true, result, err
	}
	if out.Verdict == nil || out.Verdict.Verdict != dispatch.VerdictApproved {
		return false, ctrl.Result{}, nil
	}
	owner := tidev1.ScopeRef{Kind: stageKind, Name: scope.Name, UID: string(scope.UID)}
	_, _, err = stageadmission.ReadStageAcceptance(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, e.ID)
	missing := errors.Is(err, stageadmission.ErrStageAcceptanceMissing)
	if err != nil && !missing {
		return true, result, err
	}
	if missing && !r.OutcomeDispatchEnabled {
		return false, ctrl.Result{}, nil
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "stage-acceptance"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		current, err := r.stageOutcomeObservedIdentity(ctx, scope)
		if err != nil {
			return err
		}
		if missing {
			name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
			_, err := (stageadmission.StageAcceptanceWriter{Reader: r.APIReader, Repository: repo, AuthorName: name, AuthorEmail: email,
				Check: func(ctx context.Context, stage *tidev1.Stage, _ *stageadmission.StageAcceptance) error {
					return r.checkStageAcceptanceAuthority(ctx, repo, stage, lease)
				},
			}).Persist(ctx, current)
			if err != nil {
				return err
			}
		}
		return r.recordStageAcceptance(ctx, repo, current, lease)
	})
	// Parents and dependents consume the retained receipt, not the Ready
	// observation, which can lag it when a later check in this session fails.
	if missing {
		if _, _, readErr := stageadmission.ReadStageAcceptance(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, e.ID); readErr == nil {
			r.wakeAcceptanceDependents(scope)
		}
	}
	return true, result, err
}

const stageAcceptedReason = "StageAccepted"

// Acceptance is historical. Ready continues to gate current eligibility and
// all publication paths still authenticate the native receipt independently.
func rememberAcceptance(scope *tidev1.Stage) {
	e := scope.Status.VerificationExecution
	if e == nil || e.ID == "" || !e.Settled || e.Output == nil || e.State != stageExecutionCompleted {
		return
	}
	meta.SetStatusCondition(&scope.Status.Conditions, metav1.Condition{
		Type: "Accepted", Status: metav1.ConditionTrue, Reason: "RevisionAccepted", ObservedGeneration: scope.Generation,
		Message: fmt.Sprintf("Revision %d accepted by %s with output %s", e.TargetRevision, e.ID, e.Output.SHA256),
	})
}

// wakeAcceptanceDependents notifies, without blocking, the Stages that wait on
// this Stage's acceptance receipt. A notification carries no authority; a full
// buffer or an unwired reconciler leaves the waiters to their polling backstop.
func (r *StageReconciler) wakeAcceptanceDependents(scope *tidev1.Stage) {
	if r.acceptanceWakes == nil {
		return
	}
	select {
	case r.acceptanceWakes <- event.GenericEvent{Object: scope.DeepCopy()}:
	default:
	}
}

// A sibling can publish a new reference while an already accepted branch
// revalidates its proof. Discard that entire observation and read once more
// from the original repository. Never retry a write or a mixed failure.
func retryNativeObservation(ctx context.Context, observe func() error) error {
	err := observe()
	if ctx.Err() != nil || !onlyNativeReferencesChanged(err) {
		return err
	}
	return observe()
}

func (r *StageReconciler) recordStageAcceptance(ctx context.Context, repo *gogit.Repository, expected *tidev1.Stage, lease *stageadmission.AdmissionLease) error {
	current, err := r.stageOutcomeObservedIdentity(ctx, expected)
	if err != nil {
		return err
	}
	project, err := r.observeStageAcceptedCondition(ctx, repo, current, false)
	if err != nil {
		return err
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	before := current.DeepCopy()
	if status := current.Status.LoopStatus; status != nil {
		status.ExitReason = tidev1.ExitApproved
	}
	conditions := []metav1.Condition{
		{Type: "OutcomeIntentReady", Status: metav1.ConditionTrue, Reason: "OutcomeIntentRecorded", Message: "Original independent outcome input and attempt are retained"},
		{Type: "OutcomeDispatchReady", Status: metav1.ConditionTrue, Reason: "OutcomeAttemptCompleted", Message: "Original outcome attempt is terminal; its exact charge is archived and its work has stopped"},
		{Type: "OutcomeSettlementReady", Status: metav1.ConditionTrue, Reason: "OutcomeChargeArchived", Message: "Native charge matches the settled receipt and the Project has no pending usage"},
		{Type: "Ready", Status: metav1.ConditionTrue, Reason: stageAcceptedReason, Message: "Current sealed revision, accepted children, integration, independent outcome and exact charge are accepted"},
	}
	for _, condition := range conditions {
		condition.ObservedGeneration = current.Generation
		meta.SetStatusCondition(&current.Status.Conditions, condition)
	}
	rememberAcceptance(current)
	current.Status.ObservedGeneration = current.Generation
	if reflect.DeepEqual(before.Status, current.Status) {
		return nil
	}
	return r.Status().Patch(ctx, current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

// An unsuccessful observation cannot leave an old success claim current. This
// optimistic status-only write grants no work authority and preserves receipts.
func (r *StageReconciler) invalidateUnverifiedStageAcceptance(ctx context.Context, expected *tidev1.Stage) error {
	ready := meta.FindStatusCondition(expected.Status.Conditions, "Ready")
	if ready == nil || ready.Status != metav1.ConditionTrue || ready.Reason != stageAcceptedReason {
		return nil
	}
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion {
		return fmt.Errorf("stage changed before acceptance invalidation")
	}
	before := current.DeepCopy()
	if ready.ObservedGeneration == current.Generation && meta.FindStatusCondition(current.Status.Conditions, "Accepted") == nil {
		rememberAcceptance(&current)
	}
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Ready", Status: metav1.ConditionFalse, Reason: "StageAcceptanceUnverified", Message: "Current accepted membership and retained evidence could not be verified; original outcome and charge remain retained", ObservedGeneration: current.Generation})
	current.Status.ObservedGeneration = current.Generation
	return r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}
