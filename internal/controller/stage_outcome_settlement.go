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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

func (r *StageReconciler) stageOutcomeSettlementRecoveryNeeded(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project) (bool, error) {
	e := scope.Status.VerificationExecution
	claim := string(project.UID) + "/" + string(scope.UID) + "/" + e.ID
	if !e.Settled || project.Status.Budget.PendingUsage != nil || project.Annotations[budget.StageBypassClaimAnnotation] == claim {
		return true, nil
	}
	err := retryNativeObservation(ctx, func() error {
		_, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
		return err
	})
	if errors.Is(err, stageadmission.ErrOutcomeSettlementMissing) {
		return true, nil
	}
	if err != nil {
		return true, err
	}
	if e.State == stageExecutionUnknown {
		work, err := r.stageOutcomeAccountingWork(ctx, scope)
		if err != nil {
			return true, err
		}
		if len(work) != 0 {
			return true, nil
		}
	}
	if err := r.checkStageOutcomeSettlementStopped(ctx, scope); err != nil {
		return true, err
	}
	r.Deps.Reservations.Release(e.ID)
	return false, nil
}

func (r *StageReconciler) archiveStageOutcomeSettlement(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err := (stageadmission.OutcomeSettlementWriter{Reader: r.APIReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Stage) error {
		owner, err := r.stageOutcomeCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if owner.Status.Budget.PendingUsage != nil {
			return fmt.Errorf("outcome archive requires cleared Project transaction")
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		return r.checkStageOutcomeSettlementStopped(ctx, current)
	}}).Persist(ctx, scope)
	if err != nil {
		return err
	}
	if err := lease.Check(ctx); err != nil {
		return err
	}
	if err := budget.ReleaseStageOutcomeBypassClaim(ctx, r.APIReader, r.Client, scope); err != nil {
		return err
	}
	r.Deps.Reservations.Release(scope.Status.VerificationExecution.ID)
	if verificationBlocked(scope.Status.Conditions) {
		_, err = stageadmission.RepairVerificationHalt(ctx, r.APIReader, r.Status(), lease, project)
	}
	return err
}

func (r *StageReconciler) checkStageOutcomeSettlementStopped(ctx context.Context, scope *tidev1.Stage) error {
	if scope.Status.VerificationExecution.DispatchStartedAt == nil {
		return r.checkUnstartedStageOutcomeAbsent(ctx, scope)
	}
	if scope.Status.VerificationExecution.State == stageExecutionUnknown {
		work, err := r.stageOutcomeAccountingWork(ctx, scope)
		if err != nil {
			return err
		}
		if len(work) != 0 {
			return errStageOutcomeExecutionActive
		}
		return nil
	}
	if scope.Status.VerificationExecution.JobUID == "" {
		return r.checkUnboundStageOutcomeAbsent(ctx, scope)
	}
	return r.checkStageOutcomeOutputStopped(ctx, scope)
}
