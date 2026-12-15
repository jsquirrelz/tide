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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *StageReconciler) stageOutcomeAwaitingActivation(ctx context.Context, scope *tidev1.Stage) (bool, error) {
	e := scope.Status.VerificationExecution
	if !scope.DeletionTimestamp.IsZero() || e.Settled || e.State != stageExecutionRequested && e.State != stageExecutionRunning {
		return false, nil
	}
	var job batchv1.Job
	err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)
	if apierrors.IsNotFound(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	awaiting := job.DeletionTimestamp.IsZero() && job.Spec.Suspend != nil && *job.Spec.Suspend && job.Annotations[stageJobActivatedAnnotation] == "" && job.Status.Active == 0 && !isJobTerminal(&job)
	if !awaiting || !stageOutcomeNeverActivated(&job) {
		return awaiting, nil
	}
	repo, err := r.stageRepository(scope)
	if err != nil {
		return false, err
	}
	expired, err := r.stageOutcomeOriginalActivationExpired(ctx, repo, scope)
	return !expired, err
}

func (r *StageReconciler) readStageOutcomeCompletionIdentity(ctx context.Context, repo *gogit.Repository, expected *tidev1.Stage) (*tidev1.Stage, error) {
	var current tidev1.Stage
	if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.Spec.ProjectRef != expected.Spec.ProjectRef || current.Spec.ParentRef != expected.Spec.ParentRef || current.Spec.ParentAdmission != expected.Spec.ParentAdmission || current.Status.VerificationExecution == nil || current.Status.VerificationExecution.ID != expected.Status.VerificationExecution.ID {
		return nil, fmt.Errorf("stage changed before outcome completion")
	}
	if _, err := r.stageOutcomeObservedIdentity(ctx, &current); err != nil {
		return nil, err
	}
	if _, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, &current); err != nil {
		return nil, err
	}
	if out := current.Status.VerificationExecution.Output; out != nil {
		if _, err := stageadmission.ReadOutcomeOutput(ctx, repo, &current, *out); err != nil {
			return nil, err
		}
	}
	return &current, nil
}

func (r *StageReconciler) finishStageOutcomeCompletion(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	if err := lease.CheckProject(ctx, project); err != nil {
		return err
	}
	// Pending transaction recovery also requires the original retained authority.
	// A committed debit cannot authorize acknowledging a now-unreadable source.
	if _, err := r.readStageOutcomeCompletionIdentity(ctx, repo, scope); err != nil {
		return err
	}
	if err := budget.FinishPendingUsage(ctx, r.Client, r.APIReader, project); err != nil {
		return err
	}
	current, err := r.readStageOutcomeCompletionIdentity(ctx, repo, scope)
	if err != nil {
		return err
	}
	if current.Status.VerificationExecution.DispatchStartedAt == nil {
		return r.finishUnstartedStageOutcome(ctx, repo, current, project, lease)
	}
	if current.Status.VerificationExecution.State == stageExecutionUnknown || !current.DeletionTimestamp.IsZero() {
		if err := r.stopStageOutcomeAccountingWork(ctx, repo, current, lease); err != nil {
			return err
		}
	}
	if current.Status.VerificationExecution.Settled {
		return r.archiveStageOutcomeSettlement(ctx, repo, current, project, lease)
	}
	if found, err := r.recoverStageOutcomeJobIdentity(ctx, repo, current, lease); found || err != nil {
		return err
	}
	if expired, err := r.expireStageOutcomeActivation(ctx, repo, current, project, lease); expired || err != nil {
		return err
	}
	return r.completeStageOutcomeOutput(ctx, repo, current, project, lease)
}
