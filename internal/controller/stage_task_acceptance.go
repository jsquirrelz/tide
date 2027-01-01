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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/util/uuid"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Acceptance follows accounting recovery. New publication uses the development
// dispatch gate; existing immutable acceptance remains observable during rollback.
func (r *TaskReconciler) reconcileStageTaskAcceptance(ctx context.Context, task *tidev1.Task) (bool, ctrl.Result, error) {
	e := stageadmission.CurrentTaskCheck(task)
	if e == nil || e.State != stageExecutionCompleted || !e.Settled || e.Output == nil {
		return false, ctrl.Result{}, nil
	}
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	if r.Deps.CompletionReader == nil {
		return true, result, fmt.Errorf("task acceptance requires authoritative reads")
	}
	project, err := r.observedStageTaskProject(ctx, task)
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
	if currentTaskAcceptedCondition(task) != nil {
		return true, ctrl.Result{RequeueAfter: acceptedRevalidationBackstop}, r.refreshAcceptedTaskCheck(ctx, repo, task)
	}
	out, err := stageadmission.ReadTaskCheckOutput(ctx, repo, task, *e.Output)
	if err != nil {
		return true, result, err
	}
	if out.Verdict == nil {
		return false, ctrl.Result{}, nil
	}
	review := false
	switch out.Verdict.Verdict {
	case dispatch.VerdictBlocked:
		if r.StageTaskDispatchEnabled {
			review, err = stageadmission.ReviewRequested(repo, e)
			review = review || stageadmission.ChallengeRequested(task)
			if err != nil {
				return true, result, err
			}
		}
		if !review {
			return true, result, r.observeStageTaskAdmission(ctx, task, out.Verdict.Verdict, stageadmission.UnstatedValue(out))
		}
	case dispatch.VerdictRepairable:
		return true, result, r.observeStageTaskAdmission(ctx, task, out.Verdict.Verdict, stageadmission.UnstatedValue(out))
	case dispatch.VerdictApproved:
		if held, err := r.observeStageTidepoolCandidate(ctx, repo, task); held {
			return true, result, err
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
	// A previous hold is only a hint to check for a replaced revision. A
	// confirmed replacement can stay parked even while another worker holds
	// the Lease. All other cases still go through leased acceptance recovery.
	if meta.IsStatusConditionFalse(task.Status.Conditions, "StageCheckReady") {
		if _, err := stageadmission.ReadTaskAncestry(ctx, r.Deps.CompletionReader, task); errors.Is(err, stageadmission.ErrTaskRevisionSuperseded) {
			return true, ctrl.Result{}, err
		}
	}
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.Deps.CompletionReader, Writer: r.Client, Site: "task-acceptance"}).AcquireForCleanup(ctx, project, string(uuid.NewUUID()))
	if errors.Is(err, stageadmission.ErrAdmissionLeaseBusy) {
		return true, ctrl.Result{RequeueAfter: time.Second}, nil
	}
	if err != nil {
		return true, result, err
	}
	return r.finishStageTaskVerdict(ctx, task, project, repo, lease, review, result)
}

// The Lease fences both decisions. Reconsideration can only start another
// independent check and cannot reach the acceptance writer.
func (r *TaskReconciler) finishStageTaskVerdict(ctx context.Context, task *tidev1.Task, project *tidev1.Project, repo *gogit.Repository, lease *stageadmission.AdmissionLease, review bool, result ctrl.Result) (bool, ctrl.Result, error) {
	err := lease.Run(ctx, func(ctx context.Context) error {
		var current tidev1.Task
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
			return err
		}
		if current.UID != task.UID || current.ResourceVersion != task.ResourceVersion {
			return fmt.Errorf("task changed before acceptance")
		}
		if review {
			if err := r.checkStageTaskCheckOutputStopped(ctx, &current); err != nil {
				return err
			}
			_, err := r.prepareStageTaskRecheck(ctx, repo, &current, lease)
			if err == nil {
				result.RequeueAfter = time.Second
			}
			return err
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
