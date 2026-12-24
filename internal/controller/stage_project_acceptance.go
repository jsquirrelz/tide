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
	accepted, current := r.stageProjectAcceptanceCurrent(ctx, project)
	if !current {
		var err error
		if accepted, err = r.publishStageProjectAcceptance(ctx, project); err != nil || accepted == nil {
			return result, err
		}
	}
	// Delivery follows acceptance and never feeds back into it.
	if accepted == nil {
		return result, nil
	}
	return result, r.reconcileStageDelivery(ctx, project, accepted.Commit)
}

// publishStageProjectAcceptance repeats the acceptance proof under the Project
// Lease and publishes it. It returns the acceptance only when proven.
func (r *ProjectReconciler) publishStageProjectAcceptance(ctx context.Context, project *tidev1.Project) (*stageadmission.ProjectAcceptance, error) {
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.SettlementReader, Writer: r.Client, Site: "project-acceptance"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return nil, stageadmission.Wait("LeaseContended", time.Second, err)
	}
	if err != nil {
		return nil, err
	}
	var accepted *stageadmission.ProjectAcceptance
	err = lease.Run(ctx, func(ctx context.Context) error {
		held, err := stageadmission.RepairVerificationHalt(ctx, r.SettlementReader, r.Status(), lease, project)
		if err != nil {
			return err
		}
		if held {
			return r.observeStageVerificationHold(ctx, project, lease)
		}
		repo, proofErr := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
		var acceptance *stageadmission.ProjectAcceptance
		if proofErr == nil {
			acceptance, proofErr = stageadmission.ObserveAcceptedProject(ctx, r.SettlementReader, repo, project)
		}
		var current tidev1.Project
		if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
			return err
		}
		if err := stageadmission.FenceVersion("project changed during acceptance observation", project, &current, current.DeletionTimestamp.IsZero() && current.Status.Budget.PendingUsage == nil); err != nil {
			return err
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
		if proofErr == nil {
			accepted = acceptance
		}
		return proofErr
	})
	if err != nil {
		return nil, err
	}
	return accepted, nil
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
func (r *ProjectReconciler) stageProjectAcceptanceCurrent(ctx context.Context, project *tidev1.Project) (*stageadmission.ProjectAcceptance, bool) {
	if held, err := stageadmission.VerificationHaltPending(ctx, r.SettlementReader, project); err != nil || held {
		return nil, false
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return nil, false
	}
	accepted, proofErr := stageadmission.ObserveAcceptedProject(ctx, r.SettlementReader, repo, project)
	if proofErr != nil && !errors.Is(proofErr, stageadmission.ErrProjectAcceptancePending) {
		return nil, false
	}
	var current tidev1.Project
	if err := r.SettlementReader.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		return nil, false
	}
	if current.UID != project.UID || current.ResourceVersion != project.ResourceVersion || !current.DeletionTimestamp.IsZero() || current.Status.Budget.PendingUsage != nil {
		return nil, false
	}
	if r.setStageProjectConditions(&current, stageProjectReadiness(&current, proofErr)) {
		return nil, false
	}
	return accepted, true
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
