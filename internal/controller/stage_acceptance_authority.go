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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// Observation validates current native acceptance and original stopped work.
// It performs no Lease, status, reservation or native reference write. New
// publication and restoration of a missing current condition remain leased.
// stopped names a stopped proof this reconcile completed for the exact
// version; the closing identity read still fences that version.
func (r *StageReconciler) observeStageAcceptedCondition(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, stopped bool) (*tidev1.Project, error) {
	if _, _, err := stageadmission.VerifyAcceptedStage(ctx, r.APIReader, repo, scope); err != nil {
		return nil, err
	}
	project, err := r.stageOutcomeCompletionProject(ctx, scope)
	if err != nil {
		return nil, err
	}
	if project.Status.Budget.PendingUsage != nil || !project.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("stage acceptance observation requires cleared original Project accounting")
	}
	if !stopped {
		if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
			return nil, err
		}
	}
	if _, err := r.stageOutcomeObservedIdentity(ctx, scope); err != nil {
		return nil, err
	}
	return project, nil
}

// Completed-work authority excludes new endpoint capacity, credentials,
// headroom and remaining wall time. It still requires current revision gates,
// protected original owners and complete archived original-loop charges.
func (r *StageReconciler) checkStageAcceptanceAuthority(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, lease *stageadmission.AdmissionLease) error {
	project, err := r.stageOutcomeCompletionProject(ctx, scope)
	if err != nil {
		return err
	}
	if lease == nil || !project.DeletionTimestamp.IsZero() || !scope.DeletionTimestamp.IsZero() || project.Status.Budget.PendingUsage != nil || !slices.Contains(scope.Finalizers, budget.StageAccountingFinalizer) {
		return fmt.Errorf("stage acceptance requires protected owners and cleared Project accounting")
	}
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return err
	}
	provider, image, caps, err := r.resolveStageOutcomeRuntime(project, scope)
	if err != nil {
		return err
	}
	caps, err = stageOutcomeRuntimeCaps(caps, input.Subject.Policy)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(provider, input.Provider) || image != input.Image || !reflect.DeepEqual(caps, input.Caps) {
		return fmt.Errorf("stage acceptance runtime differs from original independent input")
	}
	accounting := budget.StageVerificationLoopAccounting{Reader: r.APIReader, Repository: repo, Store: r.Deps.Reservations, Now: r.stageOutcomeNow,
		Check: func(ctx context.Context, original *tidev1.Project, _ *tidev1.Stage) error {
			return lease.CheckProject(ctx, original)
		}}
	total, loopID, err := stageOutcomeCharges(ctx, repo, scope, input)
	if err != nil {
		return err
	}
	view, err := accounting.Read(ctx, scope, loopID)
	if err != nil {
		return err
	}
	e := scope.Status.VerificationExecution
	if view.ReservedCents != 0 || view.SettledCents != total || e.FinishedAt == nil || e.FinishedAt.After(view.Deadline) || view.BudgetCents != nil && view.SettledCents > *view.BudgetCents {
		return fmt.Errorf("stage acceptance lacks complete original-loop financial and deadline coverage")
	}
	if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
		return err
	}
	if err := r.checkStageAcceptedOutcomeJob(ctx, scope, input); err != nil {
		return err
	}
	return lease.CheckProject(ctx, project)
}
