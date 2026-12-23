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
	"slices"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Completion precedes new admission. It settles one independent execution;
// even an APPROVED transport cannot independently establish Stage acceptance.
func (r *StageReconciler) reconcileStageOutcomeCompletion(ctx context.Context, scope *tidev1.Stage) (bool, ctrl.Result, error) {
	e := scope.Status.VerificationExecution
	if e == nil || e.Reservation == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: time.Second}
	if r.Client == nil || r.APIReader == nil || r.Deps.Reservations == nil {
		return true, result, fmt.Errorf("outcome completion requires authoritative accounting dependencies")
	}
	ctx = withStageStoppedProofs(ctx)
	// A reservation without creation intent still belongs to admission while
	// its original loop is live. Once that immutable window expires, recover
	// its charge before admission, even when the owner is not being deleted.
	if e.DispatchStartedAt == nil && scope.DeletionTimestamp.IsZero() {
		repo, err := r.stageRepository(scope)
		if err != nil {
			return true, result, err
		}
		expired, err := r.stageOutcomeOriginalActivationExpired(ctx, repo, scope)
		if err != nil {
			return true, result, err
		}
		if !expired {
			return false, ctrl.Result{}, nil
		}
	}
	// A suspended original Job still belongs to admission/activation. Completion
	// must not consume that path; the dispatcher rechecks all current authority.
	awaiting, err := r.stageOutcomeAwaitingActivation(ctx, scope)
	if err != nil {
		return true, result, err
	}
	if awaiting {
		return false, ctrl.Result{}, nil
	}
	project, err := r.stageOutcomeCompletionProject(ctx, scope)
	if err != nil {
		return true, result, err
	}
	repo, err := r.stageRepository(scope)
	if err != nil {
		return true, result, err
	}
	needed, err := r.stageOutcomeSettlementRecoveryNeeded(ctx, repo, scope, project)
	if err != nil {
		return true, result, err
	}
	if needed && stageAttemptAwaitsJob(ctx, r.APIReader, scope, stageKind, project, e.State, e.Settled, e.Output != nil || e.FinishedAt != nil, e.JobName, e.JobUID, stageOutcomeNeverActivated) {
		return true, ctrl.Result{RequeueAfter: stageBoundJobBackstop}, nil
	}
	if !needed {
		// The exact native charge and stopped original work were verified above.
		// Settled attempts must not fall through into endpoint admission again.
		// Deletion still proceeds through its protected finalizer cleanup.
		if !scope.DeletionTimestamp.IsZero() {
			return false, ctrl.Result{}, nil
		}
		if err := r.refreshStageRepairCost(ctx, repo, scope); err != nil {
			return true, result, err
		}
		if handled, acceptedResult, err := r.reconcileStageAcceptance(ctx, repo, scope, project); handled || err != nil {
			return true, acceptedResult, err
		}
		result, err := r.observeSettledStageOutcome(ctx, scope, project)
		return true, result, err
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client, Site: "outcome-completion"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, result, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		return r.finishStageOutcomeCompletion(ctx, repo, scope, project, lease)
	})
	if errors.Is(err, errStageOutcomeExecutionActive) {
		return true, result, nil
	}
	return true, result, err
}

func (r *StageReconciler) stageOutcomeCompletionProject(ctx context.Context, scope *tidev1.Stage) (*tidev1.Project, error) {
	if scope.Spec.ProjectRef.Kind != "Project" {
		return nil, fmt.Errorf("outcome completion requires original Project")
	}
	var project tidev1.Project
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &project); err != nil {
		return nil, err
	}
	if string(project.UID) != scope.Spec.ProjectRef.UID || project.Spec.TopologyMode != tidev1.TopologyModeStages || !slices.Contains(project.Finalizers, budget.ProjectAccountingFinalizer) {
		return nil, fmt.Errorf("outcome completion Project identity or protection changed")
	}
	return &project, ctx.Err()
}

func (r *StageReconciler) checkStageOutcomeCompletion(ctx context.Context, repo *gogit.Repository, current *tidev1.Stage, lease *stageadmission.AdmissionLease) error {
	owner, err := r.stageOutcomeCompletionProject(ctx, current)
	if err != nil {
		return err
	}
	if err := lease.CheckProject(ctx, owner); err != nil {
		return err
	}
	if _, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, current); err != nil {
		return err
	}
	return r.checkStageOutcomeOutputStopped(ctx, current)
}

func (r *StageReconciler) completeStageOutcomeOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	if scope.Status.VerificationExecution.JobUID == "" || scope.Status.VerificationExecution.State == stageExecutionUnknown && scope.Status.VerificationExecution.Output == nil {
		return r.settleMissingStageOutcomeOutput(ctx, repo, scope, project, lease)
	}
	check := func(ctx context.Context, current *tidev1.Stage, _ dispatch.EnvelopeOut) error {
		return r.checkStageOutcomeCompletion(ctx, repo, current, lease)
	}
	if err := check(ctx, scope, dispatch.EnvelopeOut{}); err != nil {
		return err
	}
	_, _, err := stageadmission.RecoverOutcomeOutput(ctx, repo, scope)
	if errors.Is(err, stageadmission.ErrOutcomeOutputMissing) && scope.Status.VerificationExecution.Output == nil {
		out, readErr := r.readStageOutcomeCompletionOutput(ctx, repo, scope)
		if errors.Is(readErr, errStageOutcomeOutputJobMissing) {
			return r.settleMissingStageOutcomeOutput(ctx, repo, scope, project, lease)
		}
		if readErr != nil {
			return readErr
		}
		name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
		_, err = (stageadmission.OutcomeOutputWriter{Repository: repo, Stage: scope, AuthorName: name, AuthorEmail: email, AllowDeleting: !scope.DeletionTimestamp.IsZero(), CheckCurrent: func(ctx context.Context) error { return check(ctx, scope, out) }}).Persist(ctx, out)
	}
	if err != nil {
		return err
	}
	terminal, out, err := (stageadmission.OutcomeOutputPublisher{Reader: r.APIReader, Status: r.Status(), Repository: repo, Check: check}).Ensure(ctx, scope)
	if err != nil {
		return err
	}
	if err := check(ctx, terminal, out); err != nil {
		return err
	}
	e := terminal.Status.VerificationExecution
	if err := haltProjectOnBillingExhaustion(ctx, r.APIReader, r.Status(), terminal.Namespace, terminal.Spec.ProjectRef, e.ID, e.DispatchStartedAt, out); err != nil {
		return err
	}
	if err := budget.RollUpVerifierUsage(ctx, r.Client, project, terminal, out.Usage, terminal.Status.VerificationExecution.ID); err != nil {
		return err
	}
	return r.archiveStageOutcomeSettlement(ctx, repo, terminal, project, lease)
}
