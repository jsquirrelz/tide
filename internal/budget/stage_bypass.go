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

package budget

import (
	"context"
	"fmt"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// StageBypassClaimAnnotation holds one bounded current dispatch grant, not a
// history. It is written atomically with consuming the one-shot annotation.
const StageBypassClaimAnnotation = "tideproject.k8s/stage-budget-bypass"

func stageLaneBypassClaim(project *tidev1.Project, scope *tidev1.Stage, lane string) string {
	if project == nil || scope == nil || project.UID == "" || scope.UID == "" || scope.Namespace != project.Namespace || scope.Spec.ProjectRef.UID != string(project.UID) {
		return ""
	}
	e := stageLaneExecution(scope, lane)
	if e == nil || e.OwnerUID != string(scope.UID) || e.ID == "" || e.Settled || e.Reservation == nil || e.Reservation.Cents < 1 || e.State != stageRequestedState && e.State != "Running" {
		return ""
	}
	return string(project.UID) + "/" + string(scope.UID) + "/" + e.ID
}

// IsStageBudgetBypassed retains a consumed grant only for its exact active
// reserved attempt. TTL and newly issued one-shot annotations retain their
// existing semantics. This waives financial caps only, never other admission.
func IsStageBudgetBypassed(project *tidev1.Project, scope *tidev1.Stage, now time.Time) bool {
	return isStageLaneBudgetBypassed(project, scope, now, "")
}

func isStageLaneBudgetBypassed(project *tidev1.Project, scope *tidev1.Stage, now time.Time, lane string) bool {
	if IsBypassed(project, now) {
		return true
	}
	claim := stageLaneBypassClaim(project, scope, lane)
	return claim != "" && project.Annotations[StageBypassClaimAnnotation] == claim
}

// ClaimBypass binds a one-shot grant before Job creation under the caller's
// renewable Project admission Lease. Lost responses return to the caller; a
// retry observes the committed claim and neither consumes a new grant nor
// rewrites timestamps/status. A cancelled attempt does not refund the grant.
func (a StageReservationAdmission) ClaimBypass(ctx context.Context, expected *tidev1.Stage) (*tidev1.Project, error) {
	if a.Reader == nil || a.Client == nil || a.Store == nil || !a.Store.RecoveryReady() || a.Check == nil || expected == nil || a.execution(expected) == nil {
		return nil, fmt.Errorf("stage bypass claim requires recovered accounting and admission authority")
	}
	current, project, err := a.readOwner(ctx, expected)
	if err != nil {
		return nil, err
	}
	claim := stageLaneBypassClaim(project, current, a.lane)
	if claim == "" || current.ResourceVersion != expected.ResourceVersion || project.Status.Budget.PendingUsage != nil {
		return nil, fmt.Errorf("stage bypass claim requires current protected reserved attempt")
	}
	if err := a.Check(ctx, project.DeepCopy(), current.DeepCopy()); err != nil {
		return nil, err
	}
	if project.Annotations[StageBypassClaimAnnotation] == claim || project.Annotations["tideproject.k8s/bypass-budget"] != "true" {
		return project, nil
	}
	if project.Annotations[StageBypassClaimAnnotation] != "" {
		project, err = releasePreviousStageBypass(ctx, a.Reader, a.Client, project)
		if err != nil {
			return nil, err
		}
		if project.Annotations["tideproject.k8s/bypass-budget"] != "true" {
			return nil, fmt.Errorf("one-shot bypass changed during turnover")
		}
		if err := a.Check(ctx, project.DeepCopy(), current.DeepCopy()); err != nil {
			return nil, err
		}
	}
	e := a.execution(current)
	if e.State != stageRequestedState || e.DispatchStartedAt != nil || e.JobUID != "" {
		return nil, fmt.Errorf("stage bypass must be claimed before dispatch starts")
	}
	fresh, observedProject, err := a.readOwner(ctx, current)
	if err != nil {
		return nil, err
	}
	if fresh.ResourceVersion != current.ResourceVersion || observedProject.ResourceVersion != project.ResourceVersion {
		return nil, fmt.Errorf("stage bypass authority changed before claim")
	}
	before := project.DeepCopy()
	project.Annotations = ConsumeBypass(project)
	project.Annotations[StageBypassClaimAnnotation] = claim
	if err := a.Client.Patch(ctx, project, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return nil, err
	}
	var observed tidev1.Project
	if err := a.Reader.Get(ctx, client.ObjectKeyFromObject(project), &observed); err != nil {
		return nil, err
	}
	if observed.UID != project.UID || observed.Annotations[StageBypassClaimAnnotation] != claim || !observed.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("stage bypass claim readback changed")
	}
	return &observed, nil
}
