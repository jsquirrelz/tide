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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Preparation and dispatch share one renewable original Project Lease. No
// dependent Task gets an intent before accepted prerequisites select its base.
func (r *TaskReconciler) prepareStageTaskWithLease(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (*tidev1.Task, error) {
	if task.Status.StageExecution != nil {
		return task, nil
	}
	requested := metav1.NewTime(time.Now().Truncate(time.Second))
	input, project, err := r.stageTaskPreparationInput(ctx, repo, task, lease, requested.Time, nil)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) {
		protected := task.DeepCopy()
		protected.Finalizers = append(protected.Finalizers, budget.StageTaskAccountingFinalizer)
		if err := lease.CheckProject(ctx, project); err != nil {
			return nil, err
		}
		if err := r.Update(ctx, protected); err != nil {
			return nil, err
		}
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), protected); err != nil {
			return nil, err
		}
		if protected.UID != task.UID || !reflect.DeepEqual(protected.Spec, task.Spec) || !protected.DeletionTimestamp.IsZero() {
			return nil, fmt.Errorf("task changed during accounting protection")
		}
		task = protected
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	writer := stageadmission.TaskIntentWriter{Reader: r.Deps.CompletionReader, Status: r.Status(), Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, current *tidev1.Task, expected *stageadmission.TaskInput) error {
			actual, _, err := r.stageTaskPreparationInput(ctx, repo, current, lease, requested.Time, nil)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actual, expected) {
				return fmt.Errorf("task preparation input changed")
			}
			return lease.Check(ctx)
		},
	}
	return writer.Ensure(ctx, task, input, 1, requested)
}

func (r *TaskReconciler) stageTaskPreparationInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease, requested time.Time, source *stageadmission.TaskRepairSource) (*stageadmission.TaskInput, *tidev1.Project, error) {
	ancestry, err := stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, task)
	if err != nil {
		return nil, nil, err
	}
	project := ancestry.Project
	if err := lease.CheckProject(ctx, project); err != nil {
		return nil, nil, err
	}
	if !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) || project.Status.Budget.PendingUsage != nil || !r.Deps.Reservations.RecoveryReady() {
		return nil, nil, fmt.Errorf("task preparation requires recovered Project accounting protection")
	}
	provider, image, caps, err := r.resolveStageTaskExecutorRuntime(ctx, repo, project, task, requested)
	if err != nil {
		return nil, nil, err
	}
	var input *stageadmission.TaskInput
	if source == nil {
		input, err = stageadmission.NewTaskExecutorInput(ctx, r.Deps.CompletionReader, repo, task, provider, image, caps)
	} else {
		input, err = stageadmission.NewTaskRepairInput(ctx, r.Deps.CompletionReader, repo, task, provider, image, caps, *source)
	}
	if err != nil {
		return nil, nil, err
	}
	if _, err := repo.CommitObject(plumbing.NewHash(input.StartCommit())); err != nil {
		return nil, nil, fmt.Errorf("task preparation start commit is unavailable: %w", err)
	}
	if project.Spec.MCP != nil || project.Spec.Memory != nil && project.Spec.Memory.Mode != stageMemoryDisabled {
		return nil, nil, fmt.Errorf("task preparation MCP and memory authority remain unqualified")
	}
	if _, err := r.jobAuthority().stageCredentialRefsForProvider(ctx, project, input.Provider); err != nil {
		return nil, nil, err
	}
	if _, err := r.jobAuthority().stageDispatchWorkspace(ctx, task.Namespace, r.sharedPVCName()); err != nil {
		return nil, nil, err
	}
	return input, project, lease.CheckProject(ctx, project)
}
