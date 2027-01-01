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
	"errors"
	"fmt"
	"reflect"
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Observation has no external effect. Native proof still validates live sealed
// membership, approvals, policy, holds and branch containment; current checker
// evidence must exactly match the retained receipt. A final Task version fence
// covers the independent evidence reads. Admission and condition publication
// retain their separate Project Lease requirements.
func (r *TaskReconciler) observeStageTaskAcceptedCondition(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	_, err := stageadmission.ObserveNativeRead(ctx, repo, func(observed *gogit.Repository) (bool, error) {
		return true, r.readStageTaskAcceptedCondition(ctx, observed, task)
	})
	return err
}

// Share immutable traversals only within this synchronous read. The outer
// observation authenticates every buffered object and the reference catalog
// after the independent checker and final API fence; nothing survives return.
func (r *TaskReconciler) readStageTaskAcceptedCondition(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	_, record, err := stageadmission.ObserveAcceptedTask(ctx, r.Deps.CompletionReader, repo, task)
	if err != nil {
		return err
	}
	integration, verification, err := r.stageTaskAcceptanceEvidence(ctx, repo, task)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(integration, record.Integration) || !reflect.DeepEqual(verification, record.Verification) {
		return fmt.Errorf("retained task acceptance differs from independent settled check")
	}
	var current tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
		return err
	}
	if err := stageadmission.FenceVersion("task changed during accepted condition observation", task, &current, true); err != nil {
		return err
	}
	return nil
}

func (r *TaskReconciler) observeStageTaskAcceptance(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) (bool, error) {
	if err := lease.CheckProject(ctx, project); err != nil {
		return false, err
	}
	_, record, err := stageadmission.VerifyAcceptedTask(ctx, r.Deps.CompletionReader, repo, task)
	if errors.Is(err, stageadmission.ErrTaskAcceptanceMissing) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	integration, verification, err := r.stageTaskAcceptanceEvidence(ctx, repo, task)
	if err != nil {
		return false, err
	}
	if !reflect.DeepEqual(integration, record.Integration) || !reflect.DeepEqual(verification, record.Verification) {
		return false, fmt.Errorf("retained task acceptance differs from independent settled check")
	}
	return true, lease.Check(ctx)
}

func (r *TaskReconciler) publishStageTaskAcceptance(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	integration, verification, err := r.stageTaskAcceptanceEvidence(ctx, repo, task)
	if err != nil {
		return err
	}
	decision, err := stageadmission.TaskTidepoolDecision(ctx, r.Deps.CompletionReader, repo, task)
	if err != nil {
		return err
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err = (stageadmission.TaskAcceptancePublisher{Writer: stageadmission.TaskAcceptanceWriter{
		Tidepool: decision, Reader: r.Deps.CompletionReader, Repository: repo, AuthorName: name, AuthorEmail: email,
		Check: func(ctx context.Context, current *tidev1.Task, record *stageadmission.TaskAcceptance) error {
			if err := r.checkStageTaskAcceptanceAuthority(ctx, repo, current, lease); err != nil {
				return err
			}
			actualIntegration, actualVerification, err := r.stageTaskAcceptanceEvidence(ctx, repo, current)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(actualIntegration, record.Integration) || !reflect.DeepEqual(actualVerification, record.Verification) {
				return fmt.Errorf("task acceptance differs from independent settled check")
			}
			return lease.Check(ctx)
		},
	}}).Ensure(ctx, task, integration, verification)
	return err
}

func (r *TaskReconciler) stageTaskAcceptanceEvidence(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (stageadmission.TaskIntegrationEvidence, stageadmission.TaskVerificationEvidence, error) {
	var integration stageadmission.TaskIntegrationEvidence
	var verification stageadmission.TaskVerificationEvidence
	e := task.Status.StageCheckExecution
	if e == nil || e.State != stageExecutionCompleted || !e.Settled || e.SettledCostCents == nil || e.Output == nil || e.JobUID == "" {
		return integration, verification, fmt.Errorf("task acceptance requires exact independent settled output")
	}
	if err := readStageTaskCheckSettlement(ctx, repo, task); err != nil {
		return integration, verification, err
	}
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return integration, verification, err
	}
	envelope, err := input.Envelope(e)
	if err != nil {
		return integration, verification, err
	}
	out, err := stageadmission.ReadTaskCheckOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return integration, verification, err
	}
	return stageadmission.TaskCheckEvidence(ctx, repo, task, *envelope.StageTaskCheck, e.JobUID, out)
}

// This checks completed-work authority, not new dispatch headroom or capacity.
// The retained base is explicit so a lost branch promotion response can recover;
// the publisher itself fences the actual branch before and after compare-and-set.
func (r *TaskReconciler) checkStageTaskAcceptanceAuthority(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return err
	}
	if lease == nil || !project.DeletionTimestamp.IsZero() || project.Status.Budget.PendingUsage != nil || !slices.Contains(task.Finalizers, budget.StageTaskAccountingFinalizer) {
		return fmt.Errorf("task acceptance requires protected owners and cleared Project accounting")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	if err := stageadmission.VerifyTaskExecutionHolds(ctx, r.Deps.CompletionReader, task); err != nil {
		return err
	}
	provider, image, caps, err := r.resolveStageTaskExecutorRuntime(ctx, repo, project, task, time.Time{})
	if err != nil {
		return err
	}
	if _, err := stageadmission.VerifyCurrentTaskInput(ctx, r.Deps.CompletionReader, repo, task, provider, image, caps); err != nil {
		return err
	}
	stored, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	provider, image, caps, err = r.resolveStageTaskCheckRuntime(project, task)
	if err != nil {
		return err
	}
	{
		window, err := readStageTaskCheckWindow(ctx, repo, task)
		if err != nil {
			return err
		}
		caps, err = r.stageTaskCheckRetainedCaps(ctx, repo, task, window, caps, stored)
		if err != nil {
			return err
		}
		finished := task.Status.StageCheckExecution.FinishedAt
		if finished == nil || finished.After(window.deadline) || window.attempts > window.maximum || window.budget != nil && window.settled > *window.budget {
			return fmt.Errorf("%w: completed recheck exceeds original acceptance limits", errStageTaskCheckWindowExhausted)
		}
		if window.settled > project.Status.Budget.CostSpentCents {
			return fmt.Errorf("task check window charges exceed acknowledged Project usage")
		}
	}
	fresh, err := stageadmission.NewTaskCheckInput(ctx, repo, task, stored.BaseCommit, provider, image, caps)
	if err != nil {
		return err
	}
	if stored.Review != nil {
		if err := fresh.RebuildReview(ctx, repo, task, stored.Review.CheckID); err != nil {
			return err
		}
	}
	if !fresh.MatchesRetained(stored) {
		return fmt.Errorf("task acceptance independent input differs from current authority")
	}
	if err := r.checkStageTaskCheckOutputStopped(ctx, task); err != nil {
		return err
	}
	if err := r.checkStageTaskAcceptedJob(ctx, task, stored); err != nil {
		return err
	}
	return lease.CheckProject(ctx, project)
}
