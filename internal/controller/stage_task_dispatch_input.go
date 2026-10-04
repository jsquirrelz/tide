package controller

import (
	"context"
	"fmt"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// verifyStageTaskDispatchInput composes current input, holds, executor capacity and envelopes
// and Project headroom under the caller's renewable Lease. Prerequisite
// integration, global worker limits and Job authority remain separate gates.
func (r *TaskReconciler) verifyStageTaskDispatchInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease, estimate int64) (*stageadmission.TaskInput, error) {
	if r.Deps.CompletionReader == nil || project == nil || lease == nil {
		return nil, fmt.Errorf("stage Task dispatch input requires authoritative reads and Project ownership")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, err
	}
	ancestry, err := stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, task)
	if err != nil {
		return nil, err
	}
	if ancestry.Project.UID != project.UID || ancestry.Project.ResourceVersion != project.ResourceVersion {
		return nil, fmt.Errorf("project changed during Task runtime resolution")
	}
	provider, image, caps, err := resolveStageTaskRuntime(ancestry.Project, task, r.Deps.HelmProviderDefaults)
	if err != nil {
		return nil, err
	}
	input, err := stageadmission.VerifyCurrentTaskInput(ctx, r.Deps.CompletionReader, repo, task, provider, image, caps)
	if err != nil {
		return nil, err
	}
	if err := stageadmission.VerifyTaskExecutionHolds(ctx, r.Deps.CompletionReader, task); err != nil {
		return nil, err
	}
	if err := stageadmission.VerifyTaskExecutorCapacity(ctx, r.Deps.CompletionReader, task); err != nil {
		return nil, err
	}
	if err := budget.CheckStageTaskExecutorHeadroom(ctx, r.Deps.CompletionReader, repo, r.Deps.Reservations, task, project, estimate); err != nil {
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
