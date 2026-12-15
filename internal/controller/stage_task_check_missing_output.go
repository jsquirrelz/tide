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
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A bound original Job may have been removed before transport was retained.
// Record uncertainty, not a fabricated output. The durable Unknown decision is
// immutable; a later original Job must stop before its accounting can finish.
func (r *TaskReconciler) settleMissingStageTaskCheckOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, project *tidev1.Project, lease *stageadmission.AdmissionLease) error {
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, task)
	if err != nil {
		return err
	}
	e := task.Status.StageCheckExecution
	wasUnknown := e.State == stageExecutionUnknown
	check := func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskCheckExecution) error {
		owner, err := r.stageTaskCompletionProject(ctx, current)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, owner); err != nil {
			return err
		}
		if current.Status.StageCheckExecution.Output != nil {
			return fmt.Errorf("missing Task check output recovery cannot replace published evidence")
		}
		if _, err := stageadmission.ReadTaskCheckExecutionInput(ctx, repo, current); err != nil {
			return err
		}
		if !wasUnknown {
			if _, _, err := stageadmission.RecoverTaskCheckOutput(ctx, repo, current); !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
				if err != nil {
					return err
				}
				return fmt.Errorf("task check output appeared during unknown recovery")
			}
			if current.Status.StageCheckExecution.JobUID == "" {
				return r.checkUnboundStageTaskCheckAbsent(ctx, current)
			}
			return r.checkBoundStageTaskCheckJobAbsent(ctx, current)
		}
		if current.Status.StageCheckExecution.JobUID == "" {
			return r.checkStageTaskCheckUnknownStopped(ctx, current)
		}
		return r.checkStageTaskCheckOutputStopped(ctx, current)
	}
	next := e.DeepCopy()
	if !wasUnknown {
		next.State = stageExecutionUnknown
		finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
		for _, lower := range []*metav1.Time{&e.RequestedAt, &e.Reservation.ReservedAt, e.DispatchStartedAt} {
			if lower != nil && finished.Before(lower) {
				finished = *lower
			}
		}
		next.FinishedAt = &finished
	}
	terminal, err := (stageadmission.TaskCheckExecutionStore{Reader: r.Deps.CompletionReader, Status: r.Status(), Check: check}).Write(ctx, task, next)
	if err != nil {
		return err
	}
	if err := check(ctx, terminal, next); err != nil {
		return err
	}
	usage := dispatch.Usage{CostUnknown: true, CostSource: "reservation-unsettled", EstimatedCostCents: e.Reservation.Cents}
	if endpoint := input.Provider.Endpoint; endpoint != nil {
		usage.EndpointName, usage.EndpointDigest = endpoint.Name, endpoint.Digest
		usage.EstimatedCostCents = max(usage.EstimatedCostCents, endpoint.ReserveCents)
	}
	if err := budget.RollUpTaskVerifierUsage(ctx, r.Client, project, terminal, usage, e.ID); err != nil {
		return err
	}
	return r.archiveStageTaskCheckSettlement(ctx, repo, terminal, project, lease)
}

func (r *TaskReconciler) checkBoundStageTaskCheckJobAbsent(ctx context.Context, task *tidev1.Task) error {
	if err := r.checkStageTaskCheckOutputStopped(ctx, task); err != nil {
		return err
	}
	// The stopped proof also fences Task identity and checks original Pod owners.
	// Require Job absence again: a newly observed terminal Job has its own usage
	// provenance and must go through the normal completion reader on retry.
	var job batchv1.Job
	err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Status.StageCheckExecution.JobName}, &job)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return fmt.Errorf("task Job appeared during missing output recovery")
}
