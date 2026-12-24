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

const stageCompletedState = "Completed"
const stageFailedState = "Failed"

// ReleaseStageBypassClaim retires only this terminal, settled attempt's grant.
// Caller holds the renewable Project admission/cleanup Lease. Lost responses
// escape; retry recognizes an absent or different claim without another write.
// New one-shot/TTL grants are preserved and consumed grants are not refunded.
func ReleaseStageBypassClaim(ctx context.Context, reader client.Reader, writer client.Writer, expected *tidev1.Stage) error {
	return releaseStageLaneBypassClaim(ctx, reader, writer, expected, "")
}

func releaseStageLaneBypassClaim(ctx context.Context, reader client.Reader, writer client.Writer, expected *tidev1.Stage, lane string) error {
	if reader == nil || writer == nil || expected == nil || expected.UID == "" || stageLaneExecution(expected, lane) == nil {
		return fmt.Errorf("stage bypass release requires authoritative attempt identity")
	}
	var scope tidev1.Stage
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &scope); err != nil {
		return err
	}
	e := stageLaneExecution(&scope, lane)
	if scope.UID != expected.UID || scope.Spec.ProjectRef != expected.Spec.ProjectRef || e == nil || e.ID != stageLaneExecution(expected, lane).ID || e.OwnerUID != string(scope.UID) {
		return fmt.Errorf("stage bypass release owner changed")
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
	if err := validateStageLaneBypassSettlement(&scope, &project, lane); err != nil {
		return err
	}

	var fresh tidev1.Stage
	if err := reader.Get(ctx, client.ObjectKeyFromObject(&scope), &fresh); err != nil {
		return err
	}
	if err := stage.FenceVersion("stage changed during bypass release", &scope, &fresh, true); err != nil {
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
		return fmt.Errorf("stage bypass release readback changed")
	}
	return nil
}

// releasePreviousStageBypass allows a new claimed grant after the prior owner's
// durable settlement. It never infers settlement from a missing/replaced owner.
func releasePreviousStageBypass(ctx context.Context, reader client.Reader, writer client.Writer, project *tidev1.Project) (*tidev1.Project, error) {
	claim := project.Annotations[StageBypassClaimAnnotation]
	var scopes tidev1.StageList
	if err := reader.List(ctx, &scopes, client.InNamespace(project.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(scopes.Items) > 4096 || scopes.Continue != "" {
		return nil, fmt.Errorf("stage bypass owner scan exceeds bound")
	}
	var owner client.Object
	ownerLane := ""
	for i := range scopes.Items {
		scope := &scopes.Items[i]
		for _, lane := range []string{"", "verifier"} {
			e := stageLaneExecution(scope, lane)
			if e != nil && string(project.UID)+"/"+string(scope.UID)+"/"+e.ID == claim {
				if owner != nil {
					return nil, fmt.Errorf("stage bypass owner is ambiguous")
				}
				owner, ownerLane = scope, lane
			}
		}
	}
	var tasks tidev1.TaskList
	if err := reader.List(ctx, &tasks, client.InNamespace(project.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(scopes.Items)+len(tasks.Items) > 4096 || tasks.Continue != "" {
		return nil, fmt.Errorf("stage bypass owner scan exceeds bound")
	}
	for i := range tasks.Items {
		task := &tasks.Items[i]
		for _, lane := range []string{"executor", "verifier"} {
			e := stageTaskLaneExecution(task, lane)
			if e != nil && string(project.UID)+"/"+string(task.UID)+"/"+e.ID == claim {
				if owner != nil {
					return nil, fmt.Errorf("stage bypass owner is ambiguous")
				}
				owner, ownerLane = task, lane
			}
		}
	}
	if owner == nil {
		return nil, fmt.Errorf("stage bypass owner is unavailable; settlement recovery required")
	}
	var err error
	switch scope := owner.(type) {
	case *tidev1.Stage:
		err = releaseStageLaneBypassClaim(ctx, reader, writer, scope, ownerLane)
	case *tidev1.Task:
		err = releaseStageTaskLaneBypassClaim(ctx, reader, writer, scope, ownerLane)
	}
	if err != nil {
		return nil, err
	}
	var fresh tidev1.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(project), &fresh); err != nil {
		return nil, err
	}
	if fresh.UID != project.UID || fresh.Annotations[StageBypassClaimAnnotation] != "" {
		return nil, fmt.Errorf("stage bypass slot changed during turnover")
	}
	return &fresh, nil
}

func validateStageLaneBypassSettlement(scope *tidev1.Stage, project *tidev1.Project, lane string) error {
	if err := validateStageOutcomeAccounting(scope, lane); err != nil {
		return err
	}
	e := stageLaneExecution(scope, lane)
	if e == nil || !e.Settled || e.State != stageCompletedState && e.State != stageFailedState && e.State != stageUnknownState || e.FinishedAt == nil || e.Reservation == nil || e.Reservation.Cents < 1 || project.Status.Budget.PendingUsage != nil || !slices.Contains(scope.Finalizers, StageAccountingFinalizer) || !slices.Contains(project.Finalizers, ProjectAccountingFinalizer) {
		return fmt.Errorf("stage bypass release requires protected completed settlement")
	}
	return nil
}
