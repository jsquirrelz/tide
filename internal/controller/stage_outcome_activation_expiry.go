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
	"os"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Kubernetes does not time out suspended Jobs. Expiry retains an Unknown
// decision under the original cleanup Lease, then stops exact original work.
// Ordinary completion subsequently archives the conservative original charge.
func (r *StageReconciler) expireStageOutcomeActivation(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, project *tidev1.Project, lease *stageadmission.AdmissionLease) (bool, error) {
	e := scope.Status.VerificationExecution
	if e.State != stageExecutionRunning || e.JobUID == "" || e.Settled || e.Output != nil {
		return false, nil
	}
	var job batchv1.Job
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job); err != nil {
		return false, client.IgnoreNotFound(err)
	}
	if !stageOutcomeNeverActivated(&job) {
		return false, nil
	}
	expired, err := r.stageOutcomeOriginalActivationExpired(ctx, repo, scope)
	if err != nil || !expired {
		return false, err
	}
	knownOutput, err := r.stageOutcomeExpiryOutputKnown(ctx, repo, scope)
	if err != nil {
		return true, err
	}
	check := func(ctx context.Context, current *tidev1.Stage, _ *tidev1.StageOutcomeExecution) error {
		if err := lease.CheckProject(ctx, project); err != nil {
			return err
		}
		if _, err := r.stageOutcomeAccountingIdentity(ctx, current); err != nil {
			return err
		}
		expired, err := r.stageOutcomeOriginalActivationExpired(ctx, repo, current)
		if err != nil {
			return err
		}
		if !expired {
			return fmt.Errorf("outcome activation window changed during expiry recovery")
		}
		currentOutput, err := r.stageOutcomeExpiryOutputKnown(ctx, repo, current)
		if err != nil {
			return err
		}
		if currentOutput != knownOutput {
			return fmt.Errorf("outcome output changed during activation expiry recovery")
		}
		var fresh batchv1.Job
		if err := r.APIReader.Get(ctx, client.ObjectKeyFromObject(&job), &fresh); err != nil {
			return err
		}
		if err := r.checkStageOutcomeJobIdentity(ctx, current, &fresh); err != nil {
			return err
		}
		if fresh.UID != job.UID || fresh.ResourceVersion != job.ResourceVersion || !stageOutcomeNeverActivated(&fresh) {
			return fmt.Errorf("outcome Job changed during activation expiry recovery")
		}
		if err := r.checkStageOutcomePodsStopped(ctx, current); err != nil {
			return err
		}
		return r.fenceStageOutcomeObject(ctx, &fresh)
	}
	if knownOutput {
		// A lost Job observation cannot replace usable original output with an
		// estimate. Stop the exact expired transport; ordinary completion then
		// recovers that output and its charge after proving all work stopped.
		if err := check(ctx, scope, nil); err != nil {
			return true, err
		}
		return true, r.stopStageOutcomeAccountingWork(ctx, repo, scope, lease)
	}
	next := e.DeepCopy()
	next.State = stageExecutionUnknown
	finished := metav1.NewTime(r.stageOutcomeNow().UTC().Truncate(time.Second))
	next.FinishedAt = &finished
	terminal, err := (stageadmission.OutcomeExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(ctx, scope, next)
	if err != nil {
		return true, err
	}
	return true, r.stopStageOutcomeAccountingWork(ctx, repo, terminal, lease)
}

func (r *StageReconciler) stageOutcomeExpiryOutputKnown(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (bool, error) {
	if _, _, err := stageadmission.RecoverOutcomeOutput(ctx, repo, scope); !errors.Is(err, stageadmission.ErrOutcomeOutputMissing) {
		return err == nil, err
	}
	_, err := stageadmission.ReadRuntimeOutcomeOutput(ctx, r.WorkspaceRoot, repo, scope)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, stageadmission.ErrRuntimeOutcomeOutputInvalid) {
		return false, nil
	}
	return false, err
}

func (r *StageReconciler) stageOutcomeOriginalActivationExpired(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (bool, error) {
	e := scope.Status.VerificationExecution
	input, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil {
		return false, err
	}
	owner := tidev1.ScopeRef{Kind: "Stage", Name: scope.Name, UID: string(scope.UID)}
	loop, err := stageadmission.ReadVerificationLoop(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, e.ID)
	if err != nil {
		return false, err
	}
	if err := loop.CheckInitialOutcome(scope); err != nil {
		return false, err
	}
	verification := input.Subject.Policy.Policy.Verification
	if verification == nil || verification.MaxDuration == nil || verification.MaxDuration.Duration <= 0 {
		return false, fmt.Errorf("outcome activation expiry requires original finite duration")
	}
	now := r.stageOutcomeNow()
	if now.Before(e.RequestedAt.Time) {
		return false, fmt.Errorf("outcome activation clock precedes original intent")
	}
	expired := !now.Before(e.RequestedAt.Add(verification.MaxDuration.Duration)) || e.DispatchStartedAt != nil && !now.Before(e.DispatchStartedAt.Add(stageJobActivationWindow))
	return expired, loop.Check(ctx, repo)
}

func stageOutcomeNeverActivated(job *batchv1.Job) bool {
	return job.Spec.Suspend != nil && *job.Spec.Suspend && job.Annotations[stageJobActivatedAnnotation] == "" && job.Status.StartTime == nil && job.Status.CompletionTime == nil && job.Status.Active == 0 && job.Status.Succeeded == 0 && job.Status.Failed == 0 && !isJobTerminal(job)
}
