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
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Dispatch cannot start without a persisted creation intent. A cull can
// interrupt the preceding reservation or even the preparation before it.
// Keep the original receipt and release occupancy only after proving absence.
func (r *StageReconciler) cullUnstartedTask(ctx context.Context, b *stageCullBatch, t *tidev1.Task) error {
	e := t.Status.StageExecution
	if e.Settled && e.Reservation == nil {
		return nil
	}
	if b.stopped >= 16 {
		b.pending = true
		return nil
	}
	if err := stageadmission.VerifyTaskContainingAdmission(ctx, r.APIReader, b.repo, t); err != nil {
		return err
	}
	tr := r.cullTaskReconciler()
	if e.Settled {
		if err := readStageTaskSettlement(ctx, b.repo, t); err == nil && b.project.Annotations[budget.StageBypassClaimAnnotation] != string(b.project.UID)+"/"+string(t.UID)+"/"+e.ID {
			r.Deps.Reservations.Release(e.ID)
			return nil
		} else if err != nil && !errors.Is(err, stageadmission.ErrTaskSettlementMissing) {
			return err
		}
	}
	input, err := stageadmission.ReadTaskExecutionInput(ctx, b.repo, t)
	if err != nil {
		return err
	}
	check := func(ctx context.Context, current *tidev1.Task, _ *tidev1.StageTaskExecution) error {
		return r.checkUnstartedExecutorCull(ctx, b, current, e.ID)
	}
	if err := check(ctx, t, e); err != nil {
		return err
	}
	b.stopped++
	b.pending = true
	if !e.Settled {
		next := e.DeepCopy()
		next.State = stageExecutionFailed
		if next.FinishedAt == nil {
			next.FinishedAt = cullFinishedAt(e.RequestedAt, e.Reservation)
		}
		// No reservation means no financial transaction exists to acknowledge.
		next.Settled = e.Reservation == nil
		t, err = (stageadmission.TaskExecutionStore{Reader: r.APIReader, Status: r.Status(), Check: check}).Write(ctx, t, next)
		if err != nil || next.Settled {
			return err
		}
		if err := check(ctx, t, next); err != nil {
			return err
		}
		usage := dispatch.Usage{CostSource: "unstarted-task-culled"}
		if endpoint := input.Provider.Endpoint; endpoint != nil {
			usage.EndpointName, usage.EndpointDigest = endpoint.Name, endpoint.Digest
		}
		if err := budget.RollUpExecutorUsage(ctx, r.Client, b.project, t, usage, e.ID); err != nil {
			return err
		}
	}
	return tr.archiveStageTaskSettlement(ctx, b.repo, t, b.project, b.lease)
}

func cullFinishedAt(requested metav1.Time, reservation *tidev1.StagePlannerReservation) *metav1.Time {
	stamp := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	if stamp.Before(&requested) {
		stamp = requested
	}
	if reservation != nil && stamp.Before(&reservation.ReservedAt) {
		stamp = reservation.ReservedAt
	}
	return &stamp
}

func (r *StageReconciler) cullTaskReconciler() *TaskReconciler {
	return &TaskReconciler{Client: r.Client, Scheme: r.Scheme, StageWorkspaceRoot: r.WorkspaceRoot, Deps: TaskReconcilerDeps{
		CompletionReader: r.APIReader, Reservations: r.Deps.Reservations, HelmProviderDefaults: r.Deps.HelmProviderDefaults,
	}}
}

func (r *StageReconciler) cullUnstartedCheck(ctx context.Context, b *stageCullBatch, t *tidev1.Task) error {
	e := t.Status.StageCheckExecution
	if e.Settled {
		if e.Reservation == nil {
			return nil
		}
		if err := readStageTaskCheckSettlement(ctx, b.repo, t); err == nil && b.project.Annotations[budget.StageBypassClaimAnnotation] != string(b.project.UID)+"/"+string(t.UID)+"/"+e.ID {
			r.Deps.Reservations.Release(e.ID)
			return nil
		} else if err != nil && !errors.Is(err, stageadmission.ErrTaskCheckSettlementMissing) {
			return err
		}
	}
	b.pending = true
	if b.stopped >= 16 {
		return nil
	}
	if err := stageadmission.VerifyTaskContainingAdmission(ctx, r.APIReader, b.repo, t); err != nil {
		return err
	}
	b.stopped++
	return r.cullTaskReconciler().finishUnstartedStageTaskCheck(ctx, b.repo, t, b.project, b.lease, func(ctx context.Context) error { return r.checkCullRequest(ctx, b) })
}

func (r *StageReconciler) checkUnstartedExecutorCull(ctx context.Context, b *stageCullBatch, current *tidev1.Task, id string) error {
	attempt := current.Status.StageExecution
	if attempt == nil || attempt.ID != id || attempt.DispatchStartedAt != nil || attempt.JobUID != "" || attempt.Output != nil || attempt.State != stageExecutionRequested && attempt.State != stageExecutionFailed || attempt.SettledCostCents != nil && *attempt.SettledCostCents != 0 {
		return fmt.Errorf("stage cull requires original unstarted Task")
	}
	if !slices.Contains(current.Finalizers, budget.StageTaskAccountingFinalizer) {
		return fmt.Errorf("unstarted Task lacks accounting protection")
	}
	if _, _, err := stageadmission.RecoverTaskOutput(ctx, b.repo, current); !errors.Is(err, stageadmission.ErrTaskOutputMissing) {
		if err != nil {
			return err
		}
		return fmt.Errorf("unstarted Task has retained output")
	}
	if err := r.cullTaskReconciler().checkStageTaskWorkAbsent(ctx, current); err != nil {
		return err
	}
	if _, err := stageadmission.ReadRuntimeTaskOutput(ctx, r.WorkspaceRoot, current); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return err
		}
		return fmt.Errorf("unstarted Task has runtime output")
	}
	return r.checkCullRequest(ctx, b)
}
