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
	"io/fs"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (r *StageReconciler) checkUnstartedStageOutcomeAbsent(ctx context.Context, expected *tidev1.Stage) error {
	scope, err := r.stageOutcomeObservedIdentity(ctx, expected)
	if err != nil {
		return err
	}
	e := scope.Status.VerificationExecution
	if e.Reservation == nil && !scope.DeletionTimestamp.IsZero() || e.Reservation != nil && e.Reservation.Cents < 1 || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil || e.State != stageExecutionRequested && e.State != stageExecutionFailed || e.SettledCostCents != nil && *e.SettledCostCents != 0 {
		return fmt.Errorf("unstarted cleanup requires protected reserved identity")
	}
	if scope.DeletionTimestamp.IsZero() {
		repo, err := r.stageRepository(scope)
		if err != nil {
			return err
		}
		expired, err := r.stageOutcomeOriginalActivationExpired(ctx, repo, scope)
		if err != nil {
			return err
		}
		if !expired || e.Reservation == nil {
			if err := r.verifyStageOutcomeCull(ctx, repo, scope); err != nil {
				return fmt.Errorf("unstarted cleanup requires deletion or original loop expiry or a sealed cull: %w", err)
			}
		}
	}
	return r.checkUnstartedStageWorkAbsent(ctx, scope, &e.StagePlannerExecution, "planner")
}

// Before the original deadline only a current sealed cull can close a
// non-deleting Stage. Check membership again at each settlement boundary.
func (r *StageReconciler) verifyStageOutcomeCull(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) error {
	ancestry, err := stageadmission.ReadAncestry(ctx, r.APIReader, scope)
	if err != nil {
		return err
	}
	for _, ancestor := range ancestry.Stages {
		target := ancestor.Spec.Cull
		if stageadmission.RescopeInProgress(ancestor) {
			target = stageadmission.RescopeTermination(ancestor.Spec.Rescope)
		}
		if target == nil {
			continue
		}
		targets, err := stageadmission.CullTargets(ctx, r.APIReader, ancestor, target)
		if err != nil {
			return err
		}
		for i := range targets.Stages {
			member := &targets.Stages[i]
			if member.UID == scope.UID && member.ResourceVersion == scope.ResourceVersion {
				return stageadmission.VerifyContainingAdmission(ctx, r.APIReader, repo, scope)
			}
		}
	}
	return fmt.Errorf("outcome is outside the selected branch")
}

func (r *StageReconciler) checkUnstartedStageWorkAbsent(ctx context.Context, scope *tidev1.Stage, e *tidev1.StagePlannerExecution, excludedRole string) error {
	absent := func() error {
		var job batchv1.Job
		err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job)
		if apierrors.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("unstarted outcome has a Job without creation authority")
	}
	if err := absent(); err != nil {
		return err
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return fmt.Errorf("unstarted outcome Pod inventory is incomplete or exceeds bound")
	}
	for i := range pods.Items {
		_, candidate, err := stageAccountingPod(scope, e, &pods.Items[i], "", excludedRole)
		if candidate || err != nil {
			return fmt.Errorf("unstarted outcome Pod requires original identity recovery")
		}
	}
	if err := r.fenceStageOutcomeObject(ctx, scope); err != nil {
		return err
	}
	if err := r.fenceStageAccountingPodInventory(ctx, scope, e, &pods, "", excludedRole); err != nil {
		return err
	}
	if err := absent(); err != nil {
		return err
	}
	return ctx.Err()
}

// Zero applies only after positive absence under the original cleanup Lease.
// A creation intent or uncertain worker instead retains conservative coverage.
func (r *StageReconciler) finishUnstartedStageOutcome(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	check := func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StageOutcomeExecution) error {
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
		if _, _, err := stageadmission.RecoverOutcomeOutput(ctx, repo, current); !errors.Is(err, stageadmission.ErrOutcomeOutputMissing) {
			if err != nil {
				return err
			}
			return fmt.Errorf("unstarted outcome has retained output")
		}
		if err := r.checkUnstartedStageOutcomeAbsent(ctx, current); err != nil {
			return err
		}
		if _, err := stageadmission.ReadRuntimeOutcomeOutput(ctx, r.WorkspaceRoot, repo, current); !errors.Is(err, fs.ErrNotExist) {
			if err != nil {
				return err
			}
			return fmt.Errorf("unstarted outcome has runtime output")
		}
		return nil
	}
	e := scope.Status.VerificationExecution
	if err := check(ctx, scope, e); err != nil {
		return err
	}
	if e.Settled {
		return r.archiveStageOutcomeSettlement(ctx, repo, scope, project, lease)
	}
	next := e.DeepCopy()
	next.State = stageExecutionFailed
	if next.FinishedAt == nil {
		next.FinishedAt = cullFinishedAt(e.RequestedAt, e.Reservation)
	}
	if e.Reservation == nil {
		next.Settled = true
		next.SettledCostCents = new(int64)
	}
	terminal, err := (stageadmission.OutcomeExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(ctx, scope, next)
	if err != nil {
		return err
	}
	if next.Reservation == nil {
		return nil
	}
	if err := check(ctx, terminal, next); err != nil {
		return err
	}
	if err := budget.RollUpVerifierUsage(ctx, r.Client, project, terminal, dispatch.Usage{}, e.ID); err != nil {
		return err
	}
	return r.archiveStageOutcomeSettlement(ctx, repo, terminal, project, lease)
}
