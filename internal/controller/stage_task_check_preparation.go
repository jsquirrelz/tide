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
	"reflect"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *TaskReconciler) prepareStageTaskCheckWithLease(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*tidev1.Task, error) {
	if stageadmission.CurrentTaskCheck(task) != nil {
		return task, nil
	}
	attempt := int32(1)
	if previous := task.Status.StageCheckExecution; previous != nil {
		attempt = previous.Attempt + 1
	}
	requested := metav1.NewTime(r.stageTaskCheckNow().UTC().Truncate(time.Second))
	input, project, err := r.stageTaskCheckPreparationInputForBase(ctx, repo, task, lease, false, requested.Time)
	if err != nil {
		return nil, err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	writer := stageadmission.TaskCheckIntentWriter{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, current *tidev1.Task, expected *stageadmission.TaskCheckInput) error {
			actual, _, err := r.stageTaskCheckPreparationInputForBase(ctx, repo, current, lease, false, requested.Time)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actual, expected) {
				return fmt.Errorf("task check preparation input changed")
			}
			return lease.Check(ctx)
		},
	}
	return writer.Ensure(ctx, task, input, attempt, requested)
}

// Current executor admission and independent runtime are resolved afresh before
// check intent and every later write. Executor coverage does not fund verifier
// work; its separate reservation is checked against all-role Project headroom.
func (r *TaskReconciler) stageTaskCheckPreparationInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*stageadmission.TaskCheckInput, *tidev1.Project, error) {
	return r.stageTaskCheckPreparationInputForBase(ctx, repo, task, lease, false, time.Time{})
}

// Replacement selects the observed advanced base. Its requested time pins caps
// before retention; ordinary retries continue validating their retained base.
func (r *TaskReconciler) stageTaskCheckPreparationInputForBase(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease, replacement bool, requested time.Time) (*stageadmission.TaskCheckInput, *tidev1.Project, error) {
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
	executorProvider, executorImage, executorCaps, err := r.resolveStageTaskExecutorRuntime(ctx, repo, project, task, time.Time{})
	if err != nil {
		return nil, nil, err
	}
	objects := []client.Object{task, project}
	for _, scope := range ancestry.Stages {
		objects = append(objects, scope)
	}
	fence := func() error {
		return (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, objects...)
	}
	// Initial intent publication checks the same executor at each guard.
	// Share only the immutable input comparison within this write-free
	// interval. Capacity, clocks, holds and the check itself stay live.
	verify := func() (bool, error) {
		_, err := stageadmission.MeasureAdmission(ctx, "preparation-input", func() (*stageadmission.TaskInput, error) {
			return stageadmission.VerifyCurrentTaskInput(ctx, r.Deps.CompletionReader, repo, task, executorProvider, executorImage, executorCaps)
		})
		return err == nil, err
	}
	if !replacement && stageadmission.CurrentTaskCheck(task) == nil && !requested.IsZero() {
		key := []any{task, project, ancestry.Stages, executorProvider, executorImage, executorCaps}
		_, err = stageadmission.ReuseVerifiedInput(ctx, repo, "check-preparation", key, fence, verify)
	} else {
		_, err = verify()
	}
	if err != nil {
		return nil, nil, err
	}
	if err := r.checkStageTaskCheckPreparationGates(ctx, task, project); err != nil {
		return nil, nil, err
	}
	provider, image, caps, err := r.resolveStageTaskCheckRuntime(project, task)
	if err != nil {
		return nil, nil, err
	}
	checkBase, caps, err := r.stageTaskCheckBaseAndCaps(ctx, repo, task, project, caps, replacement, requested)
	if err != nil {
		return nil, nil, err
	}
	input, err := stageadmission.NewTaskCheckInput(ctx, repo, task, checkBase, provider, image, caps)
	if err != nil {
		return nil, nil, err
	}
	if check := stageadmission.CurrentTaskCheck(task); check != nil {
		if err := input.BindCheckReview(ctx, repo, task, replacement); err != nil {
			return nil, nil, err
		}
	} else {
		if requested.IsZero() {
			return nil, nil, fmt.Errorf("initial Task check requires its requested clock")
		}
		window := &stageTaskCheckWindow{started: requested, attempts: 1}
		if err := window.applyPolicy(input); err != nil {
			return nil, nil, err
		}
		input.Caps, err = r.stageTaskCheckRuntimeCaps(ctx, repo, task, window, caps, requested)
		if err != nil {
			return nil, nil, err
		}
		estimate := r.Deps.ReserveEstimateCents
		if endpoint := input.Provider.Endpoint; endpoint != nil {
			estimate = max(estimate, endpoint.ReserveCents)
		}
		if err := window.checkAdmission(r.stageTaskCheckNow(), input.Caps, estimate, false); err != nil {
			return nil, nil, err
		}
	}
	if err := fence(); err != nil {
		return nil, nil, err
	}
	return input, project, lease.CheckProject(ctx, project)
}

func (r *TaskReconciler) stageTaskCheckBaseAndCaps(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, caps dispatch.Caps, replacement bool, requested time.Time) (string, dispatch.Caps, error) {
	branch := plumbing.NewBranchReferenceName(project.Status.Git.BranchName)
	if project.Status.Git.BranchName == "" || branch.Validate() != nil {
		return "", caps, fmt.Errorf("task check requires a valid original Project integration branch")
	}
	base, err := repo.Reference(branch, false)
	if err != nil || base.Type() != plumbing.HashReference {
		return "", caps, fmt.Errorf("task check Project integration branch is unavailable or indirect")
	}
	checkBase := base.Hash().String()
	if stageadmission.CurrentTaskCheck(task) == nil {
		return checkBase, caps, nil
	}
	stored, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return "", caps, err
	}
	if err := stageadmission.VerifyTaskCheckBase(ctx, repo, stored, checkBase); err != nil {
		return "", caps, err
	}
	window, err := readStageTaskCheckWindow(ctx, repo, task)
	if err != nil {
		return "", caps, err
	}
	if replacement {
		caps, err = r.stageTaskCheckRuntimeCaps(ctx, repo, task, window, caps, requested)
	} else {
		checkBase = stored.BaseCommit
		caps, err = r.stageTaskCheckRetainedCaps(ctx, repo, task, window, caps, stored)
	}
	return checkBase, caps, err
}

func (r *TaskReconciler) checkStageTaskCheckPreparationGates(ctx context.Context, task *tidev1.Task, project *tidev1.Project) error {
	if err := stageadmission.VerifyTaskExecutionHolds(ctx, r.Deps.CompletionReader, task); err != nil {
		return err
	}
	if err := stageadmission.VerifyTaskCheckCapacity(ctx, r.Deps.CompletionReader, task, defaultVerifierConcurrencyCap, r.stageTaskCheckNow()); err != nil {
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
	if project == nil || lease == nil {
		return nil, fmt.Errorf("task check dispatch requires original Project")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, err
	}
	// Guards between two writes of one admission share a full verification.
	fence := func() error {
		return (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, task, project)
	}
	return stageadmission.ReuseVerifiedInput(ctx, repo, "check", []any{task, project, estimate, r.Deps.Reservations.Version(), r.Deps.Reservations.RecoveryReady()}, fence, func() (*stageadmission.TaskCheckInput, error) {
		return r.verifyStageTaskCheckDispatchInputOnce(ctx, repo, task, project, lease, estimate)
	})
}

func (r *TaskReconciler) verifyStageTaskCheckDispatchInputOnce(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease, estimate int64) (*stageadmission.TaskCheckInput, error) {
	// Share native proof only within this synchronous read. The final uncached
	// object and catalog fences precede independent financial and Lease checks.
	stored, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (*stageadmission.TaskCheckInput, error) {
		stored, err := stageadmission.ReadTaskCheckExecutionInput(ctx, observed, task)
		if err != nil {
			return nil, err
		}
		fresh, owner, err := r.stageTaskCheckPreparationInput(ctx, observed, task, lease)
		if err != nil {
			return nil, err
		}
		if !fresh.MatchesRetained(stored) || owner.UID != project.UID || owner.ResourceVersion != project.ResourceVersion {
			return nil, fmt.Errorf("task check current input or Project differs from retained admission")
		}
		{
			window, err := readStageTaskCheckWindow(ctx, observed, task)
			if err != nil {
				return nil, err
			}
			coverage := estimate
			if receipt := task.Status.StageCheckExecution.Reservation; receipt != nil {
				coverage = receipt.Cents
			}
			if window.settled > project.Status.Budget.CostSpentCents {
				return nil, fmt.Errorf("task check window charges exceed acknowledged Project usage")
			}
			if err := window.checkAdmission(r.stageTaskCheckNow(), stored.Caps, coverage, false); err != nil {
				return nil, err
			}
		}
		return stored, nil
	})
	if err != nil {
		return nil, err
	}
	if err := r.stageTaskRepairAdmission(ctx, repo, task, project, lease, stored.Subject.ParentPlan, true, false, estimate); err != nil {
		return nil, err
	}
	if err := (budget.StageTaskCheckReservationAdmission{Reader: r.Deps.CompletionReader, Store: r.Deps.Reservations}).CheckProjectHeadroom(ctx, task, project, estimate); err != nil {
		return nil, err
	}
	return stored, lease.CheckProject(ctx, project)
}
