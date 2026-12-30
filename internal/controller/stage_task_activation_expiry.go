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
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageTaskActivationExpired(e *tidev1.StageTaskExecution, now time.Time) bool {
	return e != nil && e.DispatchStartedAt != nil && !now.Before(e.DispatchStartedAt.Add(stageJobActivationWindow))
}

// Suspended Jobs have no active deadline. Cleanup uses the protected original
// clock, retained input and accounting identity under the cleanup Lease. Token
// metadata cannot grant cleanup authority. Unknown commits before stopping;
// later reconciliations require authoritative stopped-work proof to settle.
func (r *TaskReconciler) expireStageTaskActivation(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) (bool, error) {
	e := task.Status.StageExecution
	if e == nil || e.State != stageExecutionRunning || e.JobUID == "" || e.Settled || e.Output != nil || e.FinishedAt != nil || !stageTaskActivationExpired(e, time.Now()) {
		return false, nil
	}
	if _, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task); err != nil {
		return false, err
	}
	var job batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job); err != nil {
		return false, client.IgnoreNotFound(err)
	}
	if !stageTaskExecutorNeverActivated(&job) {
		return false, nil
	}
	if _, _, err := stageadmission.RecoverTaskOutput(ctx, repo, task); !errors.Is(err, stageadmission.ErrTaskOutputMissing) {
		return false, err
	}
	if err := r.checkStageTaskRecoveryJob(ctx, task, &job); err != nil {
		return true, err
	}
	check := func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskExecution) error {
		return r.checkStageTaskActivationExpiry(ctx, repo, current, project, &job, lease)
	}
	next := e.DeepCopy()
	next.State = stageExecutionUnknown
	next.ActivationExpired = true
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	next.FinishedAt = &finished
	terminal, err := (stageadmission.TaskExecutionStore{Reader: r.Deps.CompletionReader, Status: r.Status(), Check: check}).Write(ctx, task, next)
	if err != nil {
		return true, err
	}
	return true, r.stopStageTaskUnknownWork(ctx, terminal, func(ctx context.Context) error { return lease.CheckProject(ctx, project) })
}

func (r *TaskReconciler) checkStageTaskActivationExpiry(ctx context.Context, repo *gogit.Repository, current *tidev1.Task, project *tidev1.Project, job *batchv1.Job, lease *stageadmission.AdmissionLease) error {
	owner, err := r.stageTaskCompletionProject(ctx, current)
	if err != nil {
		return err
	}
	if owner.UID != project.UID {
		return fmt.Errorf("task Project changed during activation expiry recovery")
	}
	if err := lease.CheckProject(ctx, owner); err != nil {
		return err
	}
	if _, err := r.stageTaskDispatchedIdentity(ctx, current); err != nil {
		return err
	}
	if _, err := stageadmission.ReadTaskExecutionInput(ctx, repo, current); err != nil {
		return err
	}
	if !stageTaskActivationExpired(current.Status.StageExecution, time.Now()) {
		return fmt.Errorf("task activation window changed during expiry recovery")
	}
	if _, _, err := stageadmission.RecoverTaskOutput(ctx, repo, current); !errors.Is(err, stageadmission.ErrTaskOutputMissing) {
		if err != nil {
			return err
		}
		return fmt.Errorf("task output appeared during activation expiry recovery")
	}
	var fresh batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(job), &fresh); err != nil {
		return err
	}
	if err := checkStageTaskAccountingJobIdentity(current, &fresh); err != nil {
		return err
	}
	obligations, err := budget.OutstandingObligations(ctx, r.Deps.CompletionReader, []batchv1.Job{fresh})
	if err != nil {
		return err
	}
	if len(obligations) != 1 || obligations[0].DispatchID != current.Status.StageExecution.ID || obligations[0].ProjectUID != current.Spec.ProjectRef.UID {
		return fmt.Errorf("task activation expiry lost original financial obligation")
	}
	if err := stageadmission.FenceVersion("task Job changed during activation expiry recovery", job, &fresh, stageTaskExecutorNeverActivated(&fresh)); err != nil {
		return err
	}
	if err := r.checkStageTaskActivationPodsAbsent(ctx, current); err != nil {
		return err
	}
	if err := r.fenceStageTaskRecoveryJob(ctx, &fresh); err != nil {
		return err
	}
	return lease.CheckProject(ctx, owner)
}

func stageTaskExecutorNeverActivated(job *batchv1.Job) bool {
	return job.Spec.Suspend != nil && *job.Spec.Suspend && job.Annotations[stageJobActivatedAnnotation] == "" && job.Status.StartTime == nil && job.Status.CompletionTime == nil && job.Status.Active == 0 && job.Status.Succeeded == 0 && job.Status.Failed == 0 && !isJobSucceeded(job) && !isJobFailed(job)
}

// A Pod is evidence of work, even when Job counters have not caught up. An
// ambiguous or incomplete inventory cannot authorize a new Unknown decision.
// Pods appearing after that immutable decision use existing Unknown cleanup.
func (r *TaskReconciler) checkStageTaskActivationPodsAbsent(ctx context.Context, task *tidev1.Task) error {
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(task.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return fmt.Errorf("task activation Pod scan exceeds bound")
	}
	for i := range pods.Items {
		_, candidate, err := stageTaskUnknownPodIdentity(task, &pods.Items[i], task.Status.StageExecution.JobUID)
		if err != nil {
			return err
		}
		if candidate {
			return errStageTaskExecutionActive
		}
	}
	return nil
}
