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
	"fmt"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// verifyStageTaskDispatchInput composes current input, holds, executor capacity and envelopes
// and Project headroom under the caller's renewable Lease. Prerequisite
// integration, global worker limits and Job authority remain separate gates.
// Guards between two writes of one admission share a full verification
// (ReuseVerifiedInput); the Lease is checked at every guard.
func (r *TaskReconciler) verifyStageTaskDispatchInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease, estimate int64) (*stageadmission.TaskInput, error) {
	if r.Deps.CompletionReader == nil || project == nil || lease == nil {
		return nil, fmt.Errorf("stage Task dispatch input requires authoritative reads and Project ownership")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, err
	}
	fence := func() error {
		return (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, task, project)
	}
	return stageadmission.ReuseVerifiedInput(ctx, repo, "executor", []any{task, project, estimate, r.Deps.Reservations.Version(), r.Deps.Reservations.RecoveryReady()}, fence, func() (*stageadmission.TaskInput, error) {
		return stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*stageadmission.TaskInput, error) {
			return r.verifyStageTaskDispatchInputOnce(ctx, observed, task, project, lease, estimate)
		})
	})
}

func (r *TaskReconciler) verifyStageTaskDispatchInputOnce(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease, estimate int64) (*stageadmission.TaskInput, error) {
	ancestry, err := stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, task)
	if err != nil {
		return nil, err
	}
	if err := stageadmission.FenceVersion("project changed during Task runtime resolution", project, ancestry.Project, true); err != nil {
		return nil, err
	}
	provider, image, caps, err := r.resolveStageTaskExecutorRuntime(ctx, repo, ancestry.Project, task, time.Time{})
	if err != nil {
		return nil, err
	}
	input, err := stageadmission.VerifyTaskExecutorInput(ctx, r.Deps.CompletionReader, repo, task, provider, image, caps)
	if err != nil {
		return nil, err
	}
	if err := budget.CheckStageTaskExecutorHeadroom(ctx, r.Deps.CompletionReader, repo, r.Deps.Reservations, task, project, estimate); err != nil {
		return nil, err
	}
	if err := r.stageTaskRepairAdmission(ctx, repo, task, project, lease, input.ParentPlan, false, false, estimate); err != nil {
		return nil, err
	}
	if err := (budget.StageTaskReservationAdmission{Reader: r.Deps.CompletionReader, Store: r.Deps.Reservations}).CheckProjectHeadroom(ctx, task, project, estimate); err != nil {
		return nil, err
	}
	objects := []client.Object{task, ancestry.Project}
	for _, scope := range ancestry.Stages {
		objects = append(objects, scope)
	}
	if err := (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, objects...); err != nil {
		return nil, err
	}
	return input, lease.CheckProject(ctx, project)
}
