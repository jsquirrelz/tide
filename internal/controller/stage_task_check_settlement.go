package controller

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

func readStageTaskCheckSettlement(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	_, record, err := (stageadmission.ReadTaskCheckSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, task.Status.StageCheckExecution.ID))
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(&record.Execution, task.Status.StageCheckExecution) {
		return fmt.Errorf("retained Task settlement differs from current receipt")
	}
	return nil
}

func (r *TaskReconciler) archiveStageTaskCheckSettlement(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err := (stageadmission.TaskCheckSettlementWriter{Reader: r.Deps.CompletionReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Task) error {
		if !slices.Contains(current.Finalizers, budget.StageTaskAccountingFinalizer) {
			return fmt.Errorf("task check settlement lacks accounting protection")
		}
		owner, err := r.stageTaskCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if owner.Status.Budget.PendingUsage != nil {
			return fmt.Errorf("task check settlement requires cleared Project transaction")
		}
		return lease.CheckProject(ctx, owner)
	}}).Persist(ctx, task)
	if err != nil {
		return err
	}
	if err := lease.Check(ctx); err != nil {
		return err
	}
	if err := budget.ReleaseStageTaskCheckBypassClaim(ctx, r.Deps.CompletionReader, r.Client, task); err != nil {
		return err
	}
	r.Deps.Reservations.Release(task.Status.StageCheckExecution.ID)
	return nil
}
