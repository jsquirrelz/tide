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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// New-work holds and the development gate must not strand an unstarted recheck
// reservation. Zero cost requires authoritative absence of every original Job
// and Pod; attempted work continues through ordinary conservative completion.
func (r *TaskReconciler) reconcileExpiredUnstartedStageTaskCheck(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	e := task.Status.StageCheckExecution
	if e == nil || e.DispatchStartedAt != nil || e.Reservation == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: time.Second}
	if r.Deps.CompletionReader == nil || r.Deps.Reservations == nil {
		return true, result, fmt.Errorf("task check window cleanup requires authoritative accounting")
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return true, result, err
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return true, result, err
	}
	window, err := readStageTaskCheckWindowWithRecovery(ctx, repo, task, true)
	if err != nil {
		return true, result, err
	}
	if r.stageTaskCheckNow().Before(window.deadline) && e.State != stageExecutionFailed {
		return false, ctrl.Result{}, nil
	}
	if e.Settled && project.Status.Budget.PendingUsage == nil {
		if err := readStageTaskCheckSettlement(ctx, repo, task); err == nil && project.Annotations[budget.StageBypassClaimAnnotation] != string(project.UID)+"/"+string(task.UID)+"/"+e.ID {
			r.Deps.Reservations.Release(e.ID)
			return false, ctrl.Result{}, nil
		} else if err != nil && !errors.Is(err, stageadmission.ErrTaskCheckSettlementMissing) {
			return true, result, err
		}
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, result, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		if err := budget.FinishPendingUsage(ctx, r.Client, r.Deps.CompletionReader, project); err != nil {
			return err
		}
		var current tidev1.Task
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
			return err
		}
		if current.UID != task.UID || current.Status.StageCheckExecution == nil || current.Status.StageCheckExecution.ID != e.ID {
			return fmt.Errorf("task changed before expired check cleanup")
		}
		return r.finishExpiredUnstartedStageTaskCheck(ctx, repo, &current, project, lease)
	})
	return true, result, err
}

func (r *TaskReconciler) finishExpiredUnstartedStageTaskCheck(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	check := func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskCheckExecution) error {
		e := current.Status.StageCheckExecution
		if !current.DeletionTimestamp.IsZero() || !slices.Contains(current.Finalizers, budget.StageTaskAccountingFinalizer) || e == nil || e.Reservation == nil || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil || e.State != stageExecutionRequested && e.State != stageExecutionFailed {
			return fmt.Errorf("expired Task check cleanup requires protected unstarted identity")
		}
		owner, err := r.stageTaskCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if owner.Status.Budget.PendingUsage != nil {
			return fmt.Errorf("expired Task check cleanup waits for cleared Project transaction")
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		window, err := readStageTaskCheckWindowWithRecovery(ctx, repo, current, true)
		if err != nil {
			return err
		}
		if r.stageTaskCheckNow().Before(window.deadline) {
			return fmt.Errorf("original Task check window has not expired")
		}
		_, err = r.deletedStageTaskCheckWork(ctx, current)
		if err != nil {
			return err
		}
		return lease.CheckProject(ctx, owner)
	}
	if err := check(ctx, task, nil); err != nil {
		return err
	}
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	if !task.Status.StageCheckExecution.Settled {
		next := task.Status.StageCheckExecution.DeepCopy()
		next.State = stageExecutionFailed
		if next.FinishedAt == nil {
			next.FinishedAt = new(metav1.NewTime(r.stageTaskCheckNow().UTC().Truncate(time.Second)))
		}
		terminal, err := (stageadmission.TaskCheckExecutionStore{Reader: r.Deps.CompletionReader, Status: r.Status(), Check: check}).Write(ctx, task, next)
		if err != nil {
			return err
		}
		if err := check(ctx, terminal, nil); err != nil {
			return err
		}
		usage := dispatch.Usage{CostSource: "unstarted-check-window-expired"}
		if endpoint := input.Provider.Endpoint; endpoint != nil {
			usage.EndpointName, usage.EndpointDigest = endpoint.Name, endpoint.Digest
		}
		if err := budget.RollUpTaskVerifierUsage(ctx, r.Client, project, terminal, usage, next.ID); err != nil {
			return err
		}
		task = terminal
	}
	name, email := resolveAgentIdentity(project, r.Deps.HelmProviderDefaults)
	_, err = (stageadmission.TaskCheckSettlementWriter{Reader: r.Deps.CompletionReader, Repository: repo, AuthorName: name, AuthorEmail: email, Check: func(ctx context.Context, current *tidev1.Task) error { return check(ctx, current, nil) }}).Persist(ctx, task)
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
