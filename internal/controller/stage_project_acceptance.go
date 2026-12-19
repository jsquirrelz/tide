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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/event"
)

// Member events can arrive before the root seal is written. Observe that
// status transition without feeding readiness and accounting writes back
// into Project acceptance.
func stageRootAdmissionChanged(e event.UpdateEvent) bool {
	before, oldOK := e.ObjectOld.(*tidev1.Project)
	after, newOK := e.ObjectNew.(*tidev1.Project)
	return oldOK && newOK && after.Spec.TopologyMode == tidev1.TopologyModeStages &&
		!reflect.DeepEqual(before.Status.StageRootAdmission, after.Status.StageRootAdmission)
}

const stageProjectAcceptedReason = "StageProjectAccepted"
const stageRuntimeUnavailableReason = "StageRuntimeUnavailable"

// Publish both switches alongside readiness, including on retained runs.
// These observations never authorize work or substitute for acceptance.
func (r *ProjectReconciler) setStageProjectConditions(project *tidev1.Project, ready metav1.Condition) bool {
	conditions := &project.Status.Conditions
	changed := meta.SetStatusCondition(conditions, ready)
	for _, gate := range []struct {
		name, operation string
		enabled         bool
	}{
		{"StageAdmissionEnabled", "Stage Project creation and revision admission", r.StageAdmissionEnabled},
		{"StageDispatchEnabled", "new Stage Job dispatch", r.StageDispatchEnabled},
	} {
		status, reason, action := metav1.ConditionFalse, "DisabledByManager", "This manager blocks "
		if gate.enabled {
			status, reason, action = metav1.ConditionTrue, "EnabledByManager", "This manager permits "
		}
		if meta.SetStatusCondition(conditions, metav1.Condition{
			Type: gate.name, Status: status, Reason: reason, ObservedGeneration: project.Generation,
			Message: action + gate.operation,
		}) {
			changed = true
		}
	}
	return changed
}

// Observation continues after dispatch rollback. Accounting recovery precedes
// this path; the original Project Lease serializes publication with writers.
func (r *ProjectReconciler) reconcileStageProjectAcceptance(ctx context.Context, project *tidev1.Project) (ctrl.Result, error) {
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	if r.stageProjectAcceptanceCurrent(ctx, project) {
		return result, nil
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.SettlementReader, Writer: r.Client}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		held, err := stageadmission.RepairVerificationHalt(ctx, r.SettlementReader, r.Status(), lease, project)
		if err != nil {
			return err
		}
		if held {
			return r.observeStageVerificationHold(ctx, project, lease)
		}
		repo, proofErr := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
		if proofErr == nil {
			_, proofErr = stageadmission.ObserveAcceptedProject(ctx, r.SettlementReader, repo, project)
		}
		var current tidev1.Project
		if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
			return err
		}
		if current.UID != project.UID || current.ResourceVersion != project.ResourceVersion || !current.DeletionTimestamp.IsZero() || current.Status.Budget.PendingUsage != nil {
			return fmt.Errorf("project changed during acceptance observation")
		}
		if err := lease.CheckProject(ctx, &current); err != nil {
			return err
		}
		before := current.DeepCopy()
		if r.setStageProjectConditions(&current, stageProjectReadiness(&current, proofErr)) {
			if err := r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
				return err
			}
		}
		if errors.Is(proofErr, stageadmission.ErrProjectAcceptancePending) {
			return nil
		}
		return proofErr
	})
	return result, err
}

func stageProjectReadiness(project *tidev1.Project, proofErr error) metav1.Condition {
	condition := metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: stageProjectAcceptedReason, Message: "Every authored root Stage has current sealed membership, accepted children, independent outcome and original archived charge", ObservedGeneration: project.Generation}
	if errors.Is(proofErr, stageadmission.ErrProjectAcceptancePending) {
		condition.Status, condition.Reason, condition.Message = metav1.ConditionFalse, "RootStagesPending", "Root Stage independent acceptance is pending"
	} else if proofErr != nil {
		condition.Status, condition.Reason, condition.Message = metav1.ConditionFalse, "StageProjectAcceptanceUnverified", "Current root membership and retained acceptance could not be verified; original work and charges remain retained"
	}
	return condition
}

// An observation whose published conditions already match needs no
// publication authority, so it must not contend with new work for the Project
// Lease. Any halt, read failure, unverified proof or change takes the leased
// path, which repeats every read before writing.
func (r *ProjectReconciler) stageProjectAcceptanceCurrent(ctx context.Context, project *tidev1.Project) bool {
	if held, err := stageadmission.VerificationHaltPending(ctx, r.SettlementReader, project); err != nil || held {
		return false
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return false
	}
	_, proofErr := stageadmission.ObserveAcceptedProject(ctx, r.SettlementReader, repo, project)
	if proofErr != nil && !errors.Is(proofErr, stageadmission.ErrProjectAcceptancePending) {
		return false
	}
	var current tidev1.Project
	if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		return false
	}
	if current.UID != project.UID || current.ResourceVersion != project.ResourceVersion || !current.DeletionTimestamp.IsZero() || current.Status.Budget.PendingUsage != nil {
		return false
	}
	return !r.setStageProjectConditions(&current, stageProjectReadiness(&current, proofErr))
}

// A held Project still observes both runtime switches after a manager restart.
func (r *ProjectReconciler) observeStageVerificationHold(ctx context.Context, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	var current tidev1.Project
	if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		return err
	}
	if err := lease.CheckProject(ctx, &current); err != nil {
		return err
	}
	halt := meta.FindStatusCondition(current.Status.Conditions, tidev1.ConditionVerifyHalt)
	if halt == nil || halt.Status == metav1.ConditionFalse || !current.DeletionTimestamp.IsZero() {
		return nil
	}
	before := current.DeepCopy()
	ready := metav1.Condition{Type: "StageReady", Status: metav1.ConditionFalse, ObservedGeneration: current.Generation, Reason: halt.Reason, Message: halt.Message}
	if !r.setStageProjectConditions(&current, ready) {
		return nil
	}
	return r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}
