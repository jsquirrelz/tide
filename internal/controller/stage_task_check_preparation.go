package controller

import (
	"context"
	"fmt"
	"reflect"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *TaskReconciler) prepareStageTaskCheckWithLease(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*tidev1.Task, error) {
	if task.Status.StageCheckExecution != nil {
		return task, nil
	}
	input, project, err := r.stageTaskCheckPreparationInput(ctx, repo, task, lease)
	if err != nil {
		return nil, err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	writer := stageadmission.TaskCheckIntentWriter{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, current *tidev1.Task, expected *stageadmission.TaskCheckInput) error {
			actual, _, err := r.stageTaskCheckPreparationInput(ctx, repo, current, lease)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actual, expected) {
				return fmt.Errorf("task check preparation input changed")
			}
			return lease.Check(ctx)
		},
	}
	return writer.Ensure(ctx, task, input, 1, metav1.Now())
}

// Current executor admission and independent runtime are resolved afresh before
// check intent and every later write. Executor coverage does not fund verifier
// work; its separate reservation is checked against all-role Project headroom.
func (r *TaskReconciler) stageTaskCheckPreparationInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*stageadmission.TaskCheckInput, *tidev1.Project, error) {
	if r.Deps.CompletionReader == nil || r.Deps.Reservations == nil || lease == nil || repo == nil || task == nil {
		return nil, nil, fmt.Errorf("task check preparation requires authoritative recovered dependencies")
	}
	ancestry, err := stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, task)
	if err != nil {
		return nil, nil, err
	}
	project := ancestry.Project
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, nil, err
	}
	if !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil || !r.Deps.Reservations.RecoveryReady() {
		return nil, nil, fmt.Errorf("task check preparation requires recovered Project and Task accounting protection")
	}
	executorProvider, executorImage, executorCaps, err := resolveStageTaskRuntime(project, task, r.Deps.HelmProviderDefaults)
	if err != nil {
		return nil, nil, err
	}
	if _, err := stageadmission.VerifyCurrentTaskInput(ctx, r.Deps.CompletionReader, repo, task, executorProvider, executorImage, executorCaps); err != nil {
		return nil, nil, err
	}
	if err := r.checkStageTaskCheckPreparationGates(ctx, task, project); err != nil {
		return nil, nil, err
	}
	provider, image, caps, err := r.resolveStageTaskCheckRuntime(project, task)
	if err != nil {
		return nil, nil, err
	}
	branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	if project.Status.Git.BranchName == "" || branch.Validate() != nil {
		return nil, nil, fmt.Errorf("task check requires a valid original Project integration branch")
	}
	base, err := repo.Reference(branch, false)
	if err != nil || base.Type() != plumbing.HashReference {
		return nil, nil, fmt.Errorf("task check Project integration branch is unavailable or indirect")
	}
	checkBase := base.Hash().String()
	if task.Status.StageCheckExecution != nil {
		stored, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
		if err != nil {
			return nil, nil, err
		}
		if err := stageadmission.VerifyTaskCheckBase(ctx, repo, stored, checkBase); err != nil {
			return nil, nil, err
		}
		checkBase = stored.BaseCommit
	}
	input, err := stageadmission.NewTaskCheckInput(ctx, repo, task, checkBase, provider, image, caps)
	if err != nil {
		return nil, nil, err
	}
	objects := []client.Object{task, project}
	for _, scope := range ancestry.Stages {
		objects = append(objects, scope)
	}
	if err := (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, objects...); err != nil {
		return nil, nil, err
	}
	return input, project, lease.CheckProject(ctx, project)
}

func (r *TaskReconciler) checkStageTaskCheckPreparationGates(ctx context.Context, task *tidev1.Task, project *tidev1.Project) error {
	if err := stageadmission.VerifyTaskExecutionHolds(ctx, r.Deps.CompletionReader, task); err != nil {
		return err
	}
	if err := stageadmission.VerifyTaskCheckCapacity(ctx, r.Deps.CompletionReader, task, defaultVerifierConcurrencyCap); err != nil {
		return err
	}
	if err := verifyNativeVerifierWorkers(ctx, r.Deps.CompletionReader, project); err != nil {
		return err
	}
	if project.Spec.MCP != nil || project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return fmt.Errorf("task check MCP and memory authority remain unqualified")
	}
	provider, _, _, err := r.resolveStageTaskCheckRuntime(project, task)
	if err != nil {
		return err
	}
	if _, err := r.jobAuthority().stageCredentialRefsForProvider(ctx, project, provider); err != nil {
		return err
	}
	_, err = r.jobAuthority().stageDispatchWorkspace(ctx, task.Namespace, r.sharedPVCName())
	return err
}

func (r *TaskReconciler) verifyStageTaskCheckDispatchInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease, estimate int64) (*stageadmission.TaskCheckInput, error) {
	if project == nil {
		return nil, fmt.Errorf("task check dispatch requires original Project")
	}
	stored, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return nil, err
	}
	fresh, owner, err := r.stageTaskCheckPreparationInput(ctx, repo, task, lease)
	if err != nil {
		return nil, err
	}
	if !reflect.DeepEqual(stored, fresh) || owner.UID != project.UID || owner.ResourceVersion != project.ResourceVersion {
		return nil, fmt.Errorf("task check current input or Project differs from retained admission")
	}
	if err := (budget.StageTaskCheckReservationAdmission{Reader: r.Deps.CompletionReader, Store: r.Deps.Reservations}).CheckProjectHeadroom(ctx, task, project, estimate); err != nil {
		return nil, err
	}
	return stored, lease.CheckProject(ctx, project)
}
