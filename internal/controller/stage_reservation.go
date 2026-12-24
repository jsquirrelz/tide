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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// reserveStagePlannerIntent is the monetary admission step for the upcoming
// dispatcher. Normal preparation does not call it or consume budget headroom.
func (r *StageReconciler) reserveStagePlannerIntent(ctx context.Context, scope *tidev1.Stage) (*tidev1.Stage, error) {
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return nil, err
	}
	lease, err := acquireStageWork(ctx, "planner-reservation", r.APIReader, r.Client, ancestry.Project)
	if err != nil {
		return nil, err
	}
	var result *tidev1.Stage
	err = lease.Run(ctx, func(workCtx context.Context) error {
		admission := budget.StageReservationAdmission{Reader: r.APIReader, Client: r.Client, Store: r.Deps.Reservations, Check: func(checkCtx context.Context, project *tidev1.Project, current *tidev1.Stage) error {
			_, err := r.verifyStageDispatchInput(checkCtx, current, project, lease)
			return err
		}}
		result, err = admission.Reserve(workCtx, scope, r.Deps.ReserveEstimateCents)
		return err
	})
	return result, err
}

// verifyStageDispatchInput recovers and verifies the exact retained Git input,
// with fresh ancestry, policy, holds, capacity and financial admission checks.
func (r *StageReconciler) verifyStageDispatchInput(checkCtx context.Context, current *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) (*stageadmission.PlannerInput, error) {
	if err := lease.CheckProject(checkCtx, project); err != nil {
		return nil, err
	}
	repo, err := r.stageRepository(current)
	if err != nil {
		return nil, err
	}
	// Guards between two writes of one admission share a full verification.
	fence := func() error { return (stagePlannerJobStarter{Reader: r.APIReader}).fence(checkCtx, current, project) }
	return stageadmission.ReuseVerifiedInput(checkCtx, repo, "planner", []any{current, project, r.Deps.Reservations.Version(), r.Deps.Reservations.RecoveryReady()}, fence, func() (*stageadmission.PlannerInput, error) {
		return r.verifyStageDispatchInputOnce(checkCtx, repo, current, project, lease)
	})
}

func (r *StageReconciler) verifyStageDispatchInputOnce(checkCtx context.Context, repo *gogit.Repository, current *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) (*stageadmission.PlannerInput, error) {
	// Dispatch recovers an existing intent. Start from its authenticated Git
	// bytes. Ensure independently resolves and fences all current inputs both
	// before and after reading that intent, including Project identity.
	input, err := stageadmission.ReadPlannerExecutionInput(checkCtx, repo, current)
	if err != nil {
		return nil, err
	}
	requested := current.Status.PlannerExecution.RequestedAt
	writer := r.stageIntentWriter(repo, project, lease, requested.Time)
	observed, err := writer.Ensure(checkCtx, current, input, current.Status.PlannerExecution.Attempt, requested)
	if err != nil {
		return nil, err
	}
	if observed.ResourceVersion != current.ResourceVersion {
		return nil, stageadmission.ObservationChanged("stage changed during reservation checks")
	}
	if input.Repair != nil {
		if err := r.checkStageRepairAdmission(checkCtx, repo, current, project, input, lease); err != nil {
			return nil, err
		}
	}
	return input, lease.CheckProject(checkCtx, project)
}
