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
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageTaskCheckActivationExpired(e *tidev1.StageTaskCheckExecution, now time.Time) bool {
	return e != nil && e.DispatchStartedAt != nil && !now.Before(e.DispatchStartedAt.Add(stageJobActivationWindow))
}

// Suspended Jobs have no Kubernetes active deadline. Retain an Unknown decision
// under the original cleanup Lease once the original activation window expires,
// then stop exact original work before conservative accounting. Retries neither
// renew transport nor reset the attempt's clock, and late output cannot revoke
// this durable decision. An already activated Job keeps ordinary completion.
func (r *TaskReconciler) expireStageTaskCheckActivation(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) (bool, error) {
	e := task.Status.StageCheckExecution
	if e == nil || e.State != stageExecutionRunning || e.JobUID == "" || e.Settled || e.Output != nil {
		return false, nil
	}
	expired, err := r.stageTaskCheckOriginalActivationExpired(ctx, repo, task)
	if err != nil || !expired {
		return false, err
	}
	var job batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job); err != nil {
		return false, client.IgnoreNotFound(err)
	}
	if !stageTaskCheckNeverActivated(&job) {
		return false, nil
	}
	if _, _, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, task); !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
		return false, err
	}
	if err := r.checkStageTaskCheckRecoveryJob(ctx, task, &job); err != nil {
		return true, err
	}
	check := func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskCheckExecution) error {
		if err := lease.CheckProject(ctx, project); err != nil {
			return err
		}
		if _, err := r.stageTaskCheckDispatchedIdentity(ctx, current); err != nil {
			return err
		}
		if _, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, current); err != nil {
			return err
		}
		expired, err := r.stageTaskCheckOriginalActivationExpired(ctx, repo, current)
		if err != nil {
			return err
		}
		if !expired {
			return fmt.Errorf("task check activation window changed during expiry recovery")
		}
		var fresh batchv1.Job
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(&job), &fresh); err != nil {
			return err
		}
		if err := checkStageTaskCheckAccountingJobIdentity(current, &fresh); err != nil {
			return err
		}
		if err := stageadmission.FenceVersion("task check Job changed during activation expiry recovery", &job, &fresh, stageTaskCheckNeverActivated(&fresh)); err != nil {
			return err
		}
		if err := r.noTaskTransportPods(ctx, current, true); err != nil {
			return err
		}
		if _, _, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, current); !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
			if err != nil {
				return err
			}
			return fmt.Errorf("check output appeared before expiry")
		}
		return r.fenceStageTaskRecoveryJob(ctx, &fresh)
	}
	next := e.DeepCopy()
	next.State = stageExecutionUnknown
	finished := metav1.NewTime(r.stageTaskCheckNow().UTC().Truncate(time.Second))
	next.FinishedAt = &finished
	terminal, err := (stageadmission.TaskCheckExecutionStore{Unstarted: true, Reader: r.Deps.CompletionReader, Status: r.Status(), Check: check}).Write(ctx, task, next)
	if err != nil {
		return true, err
	}
	err = r.stopStageTaskCheckUnknownWork(ctx, terminal, func(ctx context.Context) error { return lease.CheckProject(ctx, project) })
	return true, err
}

func (r *TaskReconciler) stageTaskCheckOriginalActivationExpired(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (bool, error) {
	if stageTaskCheckActivationExpired(task.Status.StageCheckExecution, r.stageTaskCheckNow()) {
		return true, nil
	}
	window, err := readStageTaskCheckWindow(ctx, repo, task)
	if err != nil {
		return false, err
	}
	return !r.stageTaskCheckNow().Before(window.deadline), nil
}

func stageTaskCheckNeverActivated(job *batchv1.Job) bool {
	return job.Spec.Suspend != nil && *job.Spec.Suspend && job.Annotations[stageJobActivatedAnnotation] == "" && job.Status.StartTime == nil && job.Status.CompletionTime == nil && job.Status.Active == 0 && job.Status.Succeeded == 0 && job.Status.Failed == 0 && !isJobSucceeded(job) && !isJobFailed(job)
}
