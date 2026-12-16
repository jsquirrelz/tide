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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Acceptance follows accounting recovery. New publication uses the development
// dispatch gate; existing immutable acceptance remains observable during rollback.
func (r *TaskReconciler) reconcileStageTaskAcceptance(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	e := task.Status.StageCheckExecution
	if e == nil || e.State != stageExecutionCompleted || !e.Settled || e.Output == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	if r.Deps.CompletionReader == nil {
		return true, result, fmt.Errorf("task acceptance requires authoritative reads")
	}
	project, err := r.stageTaskCompletionProject(ctx, task)
	if err != nil {
		return true, result, err
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, string(project.UID))
	if err != nil {
		return true, result, err
	}
	// An already published condition selects a read, never publication
	// authority. Revalidate native proof and the exact independent check without
	// contending with new work for its Project Lease. Missing/stale conditions
	// still require the leased publication path below.
	accepted := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	if accepted != nil && accepted.Status == metav1.ConditionTrue && accepted.Reason == stageTaskAcceptedReason && accepted.ObservedGeneration == task.Generation {
		return true, result, r.refreshAcceptedTaskCheck(ctx, repo, task)
	}
	out, err := stageadmission.ReadTaskCheckOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return true, result, err
	}
	if out.Verdict == nil {
		return false, ctrl.Result{}, nil
	}
	switch out.Verdict.Verdict {
	case dispatch.VerdictBlocked, dispatch.VerdictRepairable:
		return true, result, r.observeStageTaskAdmission(ctx, task, out.Verdict.Verdict)
	case dispatch.VerdictApproved:
		// An independently approved candidate is still private until
		// all siblings settle. The publisher revalidates under the Lease.
		decision, err := stageadmission.TaskTidepoolDecision(ctx, r.Deps.CompletionReader, repo, task)
		if stageTaskPrerequisitePending(err) {
			return true, result, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "TidepoolPending", "Waiting for independent sibling checks and settlement")
		}
		if err != nil {
			return true, result, err
		}
		if decision != nil && decision.Winner.UID != string(task.UID) {
			return true, result, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "TidepoolNotSelected", "Quorum selected Task UID "+decision.Winner.UID)
		}
	default:
		return false, ctrl.Result{}, nil
	}
	if !r.StageTaskDispatchEnabled {
		_, _, err := stageadmission.ReadTaskAcceptance(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.ID)
		if errors.Is(err, stageadmission.ErrTaskAcceptanceMissing) {
			return false, ctrl.Result{}, nil
		}
		if err != nil {
			return true, result, err
		}
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return true, result, err
	}
	err = lease.Run(ctx, func(ctx context.Context) error {
		var current tidev1.Task
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
			return err
		}
		if current.UID != task.UID || current.ResourceVersion != task.ResourceVersion {
			return fmt.Errorf("task changed before acceptance")
		}
		observed, err := r.observeStageTaskAcceptance(ctx, repo, &current, project, lease)
		if err != nil {
			return err
		}
		if !observed && r.StageTaskDispatchEnabled {
			if err := r.publishStageTaskAcceptance(ctx, repo, &current, project, lease); err != nil {
				if err == stageadmission.ErrTaskIntegrationHeadChanged { //nolint:errorlint // mixed authority failures never authorize replacement
					_, err := r.prepareStageTaskRecheck(ctx, repo, &current, lease)
					result.RequeueAfter = time.Second
					return err
				}
				return err
			}
		} else if !observed {
			return stageadmission.ErrTaskAcceptanceMissing
		}
		return r.recordStageTaskAcceptance(ctx, &current, lease)
	})
	return true, result, err
}
