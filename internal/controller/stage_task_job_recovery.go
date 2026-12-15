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

// Recover only accounting identity after a lost Job-create response, including
// started, terminal and deleting Jobs. Binding does not authorize activation.
// Resumed dispatch must verify the full spec, credentials and current gates.
func (r *TaskReconciler) recoverStageTaskJobIdentity(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, lease *stageadmission.AdmissionLease) (bool, error) {
	e := task.Status.StageExecution
	if e == nil || e.JobUID != "" || e.State != stageExecutionRequested {
		return false, nil
	}
	var job batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return false, nil
		}
		return true, err
	}
	check := func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskExecution) error {
		owner, err := r.stageTaskCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		if _, err := stageadmission.ReadTaskExecutionInput(ctx, repo, current); err != nil {
			return err
		}
		if err := r.checkStageTaskRecoveryJob(ctx, current, &job); err != nil {
			return err
		}
		return r.fenceStageTaskRecoveryJob(ctx, &job)
	}
	next := e.DeepCopy()
	next.JobUID, next.State = string(job.UID), stageExecutionRunning
	_, err := (stageadmission.TaskExecutionStore{Reader: r.Deps.CompletionReader, Status: r.Status(), Check: check}).Write(ctx, task, next)
	return true, err
}

func (r *TaskReconciler) checkStageTaskRecoveryJob(ctx context.Context, task *tidev1.Task, job *batchv1.Job) error {
	current, err := r.stageTaskDispatchedIdentity(ctx, task)
	if err != nil {
		return err
	}
	e := current.Status.StageExecution
	if err := checkStageTaskAccountingJobIdentity(current, job); err != nil {
		return err
	}
	if e.State != stageExecutionRequested && e.State != stageExecutionRunning || e.Settled || e.Output != nil || e.FinishedAt != nil {
		return fmt.Errorf("unbound Task Job recovery cannot change terminal execution")
	}

	obligations, err := budget.OutstandingObligations(ctx, r.Deps.CompletionReader, []batchv1.Job{*job})
	if err != nil {
		return err
	}
	if len(obligations) != 1 || obligations[0].DispatchID != e.ID || obligations[0].ProjectUID != current.Spec.ProjectRef.UID {
		return fmt.Errorf("unbound Task Job lacks matching accounting provenance")
	}
	return nil
}

// Cleanup needs stable identity, including a stable deletion observation. The
// activation fence separately rejects deletion; accounting must retain it.
func (r *TaskReconciler) fenceStageTaskRecoveryJob(ctx context.Context, observed *batchv1.Job) error {
	var current batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(observed), &current); err != nil {
		return err
	}
	if current.UID != observed.UID || current.ResourceVersion != observed.ResourceVersion {
		return fmt.Errorf("task Job accounting fence changed")
	}
	return nil
}
