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
	"math"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// CheckStageTaskExecutorHeadroom enforces every current ancestor executor
// envelope. estimate is positive before reservation, or zero when rechecking
// an existing reservation. It never consumes bypass, writes money or grants
// dispatch permission. The caller owns the Project Lease and all other gates,
// including the separate Project total-spend check.
func CheckStageTaskExecutorHeadroom(ctx context.Context, reader client.Reader, repo *gogit.Repository, store *ReservationStore, task *tidev1.Task, project *tidev1.Project, estimate int64) error {
	if err := checkExecutorBudgetCandidate(task, project, estimate); err != nil {
		return err
	}
	e := task.Status.StageExecution
	ancestry, err := stage.ReadTaskAncestry(ctx, reader, task)
	if err != nil {
		return err
	}
	if ancestry.Project.UID != project.UID || ancestry.Project.ResourceVersion != project.ResourceVersion {
		return fmt.Errorf("executor headroom Project changed")
	}
	input, err := stage.ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	if err := checkExecutorBudgetAncestry(input, ancestry); err != nil {
		return err
	}
	charged, err := stage.ReadTaskAcknowledgedCosts(ctx, reader, repo, project, 4096)
	if err != nil {
		return err
	}
	if err := charged.VerifyCoverage(); err != nil {
		return err
	}
	reserved, err := ReadStageTaskExecutorReservations(ctx, reader, repo, store, project)
	if err != nil {
		return err
	}
	if e.Reservation != nil && (reserved.lanes[e.ID] || reserved.amounts[e.ID] < e.Reservation.Cents || e.Reservation.Cents < 1) {
		return fmt.Errorf("candidate is missing from executor reservation coverage")
	}
	if err := checkExecutorEnvelopes(ancestry, charged, reserved, estimate); err != nil {
		return err
	}
	if err := charged.Check(ctx, reader, repo); err != nil {
		return err
	}
	if err := reserved.Check(ctx, reader, repo, store); err != nil {
		return err
	}
	fresh, err := stage.ReadTaskAncestry(ctx, reader, task)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(ancestry, fresh) {
		return fmt.Errorf("executor budget ancestry changed")
	}
	return nil
}

func checkExecutorBudgetAncestry(input *stage.TaskInput, ancestry *stage.Ancestry) error {
	if len(input.Ancestry) != len(ancestry.Stages) {
		return fmt.Errorf("candidate retained budget ancestry is incomplete")
	}
	for n, scope := range ancestry.Stages {
		if input.Ancestry[n].Stage != (tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}) || input.Ancestry[n].Parent != scope.Spec.ParentRef {
			return fmt.Errorf("candidate retained budget ancestry changed")
		}
	}
	return nil
}

func checkExecutorEnvelopes(ancestry *stage.Ancestry, charged *stage.TaskAcknowledgedCosts, reserved *StageTaskExecutorReservations, estimate int64) error {
	for _, scope := range ancestry.Stages {
		if scope.Spec.Budget == nil {
			continue
		}
		ref := tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}
		spent, err := charged.ExecutorCost(ref)
		if err != nil {
			return err
		}
		outstanding, err := reserved.ReservedCents(ref)
		if err != nil {
			return err
		}
		if spent < 0 || outstanding < 0 || outstanding > math.MaxInt64-estimate || spent > math.MaxInt64-estimate-outstanding {
			return fmt.Errorf("ancestor executor commitment would overflow")
		}
		if scope.Spec.Budget.AllocatedCents < 0 || spent+outstanding+estimate > scope.Spec.Budget.AllocatedCents {
			return fmt.Errorf("stage %s executor budget has insufficient headroom", scope.Name)
		}
	}
	return nil
}

func checkExecutorBudgetCandidate(task *tidev1.Task, project *tidev1.Project, estimate int64) error {
	if task == nil || project == nil || task.UID == "" || task.ResourceVersion == "" || task.Status.StageExecution == nil || estimate < 0 {
		return fmt.Errorf("executor headroom requires observed candidate and nonnegative estimate")
	}
	e := task.Status.StageExecution
	if e.Settled || e.State != "Requested" && e.State != "Running" || e.Reservation == nil && estimate == 0 || e.Reservation != nil && estimate != 0 {
		return fmt.Errorf("executor headroom candidate must be active and counted exactly once")
	}
	return nil
}
