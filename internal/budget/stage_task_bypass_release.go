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
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ReleaseStageTaskBypassClaim retires only this terminal, settled attempt's grant.
// Caller holds the renewable Project admission/cleanup Lease. Lost responses
// escape; retry recognizes an absent or different claim without another write.
// New one-shot/TTL grants are preserved and consumed grants are not refunded.
func ReleaseStageTaskBypassClaim(ctx context.Context, reader client.Reader, writer client.Writer, expected *tidev1.Task) error {
	return releaseStageTaskLaneBypassClaim(ctx, reader, writer, expected, "executor")
}

// ReleaseStageTaskCheckBypassClaim retires the independently settled check grant.
// Caller must retain its settlement archive and hold the original Project Lease.
func ReleaseStageTaskCheckBypassClaim(ctx context.Context, reader client.Reader, writer client.Writer, expected *tidev1.Task) error {
	return releaseStageTaskLaneBypassClaim(ctx, reader, writer, expected, "verifier")
}

func releaseStageTaskLaneBypassClaim(ctx context.Context, reader client.Reader, writer client.Writer, expected *tidev1.Task, lane string) error {
	if reader == nil || writer == nil || expected == nil || expected.UID == "" || stageTaskLaneExecution(expected, lane) == nil {
		return fmt.Errorf("stage Task bypass release requires authoritative attempt identity")
	}
	var scope tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return err
	}
	e := stageTaskLaneExecution(&scope, lane)
	if scope.UID != expected.UID || scope.Spec.ProjectRef == nil || expected.Spec.ProjectRef == nil || *scope.Spec.ProjectRef != *expected.Spec.ProjectRef || scope.Spec.StageRef == nil || scope.Spec.PlanRef != "" || e == nil || e.Parent != *scope.Spec.StageRef || e.ID != stageTaskLaneExecution(expected, lane).ID || e.OwnerUID != string(scope.UID) {
		return fmt.Errorf("stage Task bypass release owner changed")
	}
	var project tidev1.Project
	if err := reader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return err
	}
	if err := validateStageSettlementProject(&scope, &project); err != nil {
		return err
	}
	claim := string(project.UID) + "/" + string(scope.UID) + "/" + e.ID
	if project.Annotations[StageBypassClaimAnnotation] != claim {
		return nil
	}
	if err := validateStageTaskLaneBypassSettlement(&scope, &project, lane); err != nil {
		return err
	}

	var fresh tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(&scope), &fresh); err != nil {
		return err
	}
	if err := stage.FenceVersion("task changed during bypass release", &scope, &fresh, true); err != nil {
		return err
	}
	before := project.DeepCopy()
	delete(project.Annotations, StageBypassClaimAnnotation)
	if err := writer.Patch(ctx, &project, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		return err
	}
	var observed tidev1.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(&project), &observed); err != nil {
		return err
	}
	if observed.UID != project.UID || observed.Annotations[StageBypassClaimAnnotation] == claim {
		return fmt.Errorf("stage Task bypass release readback changed")
	}
	return nil
}

func validateStageTaskLaneBypassSettlement(scope *tidev1.Task, project *tidev1.Project, lane string) error {
	e := stageTaskLaneExecution(scope, lane)
	if e.SettledCostCents == nil || *e.SettledCostCents < 0 || !e.Settled || e.State != stageCompletedState && e.State != stageFailedState && e.State != stageUnknownState || e.FinishedAt == nil || e.Reservation == nil || e.Reservation.Cents < 1 || project.Status.Budget.PendingUsage != nil || !slices.Contains(scope.Finalizers, StageTaskAccountingFinalizer) || !slices.Contains(project.Finalizers, ProjectAccountingFinalizer) {
		return fmt.Errorf("stage Task bypass release requires protected completed settlement")
	}
	return nil
}
