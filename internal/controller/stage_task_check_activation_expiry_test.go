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
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageTaskCheckExpiredSuspendedAttemptRecoversOriginalCharge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckCompletionFixture(t, false, "running")
	e := f.task.Status.StageCheckExecution
	job := suspendedStageTaskCheckTestJob(f.task)
	job.UID = "original-suspended-check"
	job.Labels["tideproject.k8s/estimated-cost"] = "100"
	if err := f.api.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	e.JobUID, e.State = string(job.UID), stageExecutionRunning
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	f.r.StageTaskDispatchEnabled = true
	if handled, _, err := f.r.reconcileStageTaskCheckDispatch(ctx, f.task); handled || err != nil {
		t.Fatal("expired checker tried to redispatch before cleanup")
	}
	f.r.StageTaskDispatchEnabled = false
	original := e.DeepCopy()
	executor := f.task.Status.StageExecution.DeepCopy()
	f.r.Deps.Reservations.ReserveNonExecutorForProject(f.project, e.ID, 100)
	// No current parent or dispatch authority: completion owns cleanup only.
	for range 4 {
		if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); err != nil {
			t.Fatal(err)
		}
		if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
			t.Fatal(err)
		}
	}
	e = f.task.Status.StageCheckExecution
	if e.State != stageExecutionUnknown || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 100 || e.Output != nil || e.FinishedAt == nil {
		t.Fatal("expired suspended attempt did not settle conservatively", e)
	}
	if !checkTransportProof(f.task) {
		t.Fatal("missing atomic check expiry proof")
	}
	stale := f.task.DeepCopy()
	stale.Status.StageCheckExecution.JobUID = "different"
	if checkTransportProof(stale) {
		t.Fatal("accepted proof for another Job")
	}
	stale = f.task.DeepCopy()
	stale.Status.Conditions = nil
	if checkTransportProof(stale) {
		t.Fatal("unproven Unknown triggered recheck")
	}
	if e.ID != original.ID || e.JobUID != original.JobUID || e.Input != original.Input || !e.RequestedAt.Equal(&original.RequestedAt) || !e.DispatchStartedAt.Equal(original.DispatchStartedAt) || !reflect.DeepEqual(e.Reservation, original.Reservation) || !reflect.DeepEqual(f.task.Status.StageExecution, executor) {
		t.Fatal("cleanup rewrote original attempt or executor evidence")
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}); !apierrors.IsNotFound(err) {
		t.Fatal("expired Job was not stopped", err)
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 137 || f.project.Status.Budget.PendingUsage != nil {
		t.Fatal("original charge was duplicated or lost", err, f.project.Status.Budget)
	}
	_, record, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, f.task.Namespace, *f.task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: f.task.Name, UID: string(f.task.UID)}, e.ID)
	if err != nil || !reflect.DeepEqual(record.Execution, *e) {
		t.Fatal("original Unknown archive differs", err)
	}
	if f.r.Deps.Reservations.TotalReservedForProject(f.project) != 0 {
		t.Fatal("archived charge retained local reservation")
	}
	// A proven unstarted check has no worker envelope. It must reach policy
	// evaluation without touching worker-only evidence or changing the candidate.
	f.r.StageTaskDispatchEnabled = false
	if _, err := f.r.reconcileStageTaskCheckFailure(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(f.task.Status.StageExecution, executor) || !checkTransportProof(f.task) {
		t.Fatal("policy check changed candidate or proof")
	}
	seen := false
	for _, c := range f.task.Status.Conditions {
		if c.Type == "StageCheckReady" && (c.Reason == "StageDispatchDisabled" || c.Reason == stageadmission.TaskInfrastructureExhaustedReason) {
			seen = true
		}
	}
	if !seen {
		t.Fatal("missing check retry decision")
	}
}

func TestStageTaskCheckStartRejectsExpiredActivationWindow(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	starter, c, task, job := stageTaskCheckStartFixture(t)
	task.Status.StageCheckExecution.DispatchStartedAt = task.Status.StageCheckExecution.Reservation.ReservedAt.DeepCopy()
	if err := c.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if _, err := starter.Start(ctx, task, job); err == nil {
		t.Fatal("expired original activation clock was renewed")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.Spec.Suspend == nil || !*job.Spec.Suspend {
		t.Fatal("expired Job was activated", err)
	}
}

// A committed deletion whose response was lost must recover the same terminal
// decision and charge, without issuing new verifier work.
type stageTaskCheckExpiryDeleteFault struct {
	client.Client
	lost error
	once bool
}

func (f *stageTaskCheckExpiryDeleteFault) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	if err := f.Client.Delete(ctx, obj, opts...); err != nil {
		return err
	}
	if !f.once {
		f.once = true
		return f.lost
	}
	return nil
}
func TestStageTaskCheckExpiredDeletionLostResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckCompletionFixture(t, false, "running")
	job := suspendedStageTaskCheckTestJob(f.task)
	job.UID = "expired-delete-cut"
	job.Labels["tideproject.k8s/estimated-cost"] = "100"
	if err := f.api.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	e := f.task.Status.StageCheckExecution
	e.JobUID, e.State = string(job.UID), stageExecutionRunning
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	lost := errors.New("lost expired Job deletion response")
	fault := &stageTaskCheckExpiryDeleteFault{Client: f.api, lost: lost}
	f.r.Client = fault
	if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); !errors.Is(err, lost) {
		t.Fatal("deletion write cut was not exercised", err)
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil || f.task.Status.StageCheckExecution.State != stageExecutionUnknown || f.task.Status.StageCheckExecution.Settled {
		t.Fatal("lost deletion did not preserve unsettled Unknown decision", err)
	}
	f.r.Client = f.api
	for range 3 {
		if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); err != nil {
			t.Fatal(err)
		}
		if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 137 || f.project.Status.Budget.PendingUsage != nil {
		t.Fatal("delete recovery lost exact original debit", err)
	}
	if err := readStageTaskCheckSettlement(ctx, f.repo, f.task); err != nil {
		t.Fatal(err)
	}
}

func TestStageTaskCheckExpiryPreservesConflictingOrActivatedWork(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"current window", "activated", "resuspended activated", "wrong owner", "wrong estimate", "replacement Job", "retained output"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			fixtureMode := "running"
			if mode == "retained output" {
				fixtureMode = "retained output"
			}
			f := newStageTaskCheckCompletionFixture(t, false, fixtureMode)
			job := suspendedStageTaskCheckTestJob(f.task)
			job.UID = "independent-check-fixture"
			job.Labels["tideproject.k8s/estimated-cost"] = "100"
			e := f.task.Status.StageCheckExecution
			e.JobUID, e.State = string(job.UID), stageExecutionRunning
			switch mode {
			case "current window":
				// Keep the fixture's original retained clocks. A current
				// activation must also lie inside the first check's window.
				now := e.DispatchStartedAt.Add(time.Second)
				f.r.StageTaskCheckNow = func() time.Time { return now }
			case "activated":
				job.Spec.Suspend = new(false)
				job.Annotations = map[string]string{stageJobActivatedAnnotation: string(job.UID)}
			case "resuspended activated":
				job.Annotations = map[string]string{stageJobActivatedAnnotation: string(job.UID)}
			case "wrong owner":
				job.OwnerReferences[0].UID = "other-task"
			case "wrong estimate":
				job.Labels["tideproject.k8s/estimated-cost"] = "101"
			case "replacement Job":
				job.UID = "replacement"
			}
			if err := f.api.Status().Update(ctx, f.task); err != nil {
				t.Fatal(err)
			}
			if err := f.api.Create(ctx, job); err != nil {
				t.Fatal(err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
				t.Fatal(err)
			}
			original := f.task.Status.StageCheckExecution.DeepCopy()
			_, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task)
			conflict := mode == "wrong owner" || mode == "wrong estimate" || mode == "replacement Job"
			if (err != nil) != conflict {
				t.Fatal("unexpected expiry recovery result", err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil || !reflect.DeepEqual(f.task.Status.StageCheckExecution, original) {
				t.Fatal("expiry rewrote protected conflicting work", err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || !job.DeletionTimestamp.IsZero() {
				t.Fatal("expiry deleted work without authority", err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 37 {
				t.Fatal("held work was charged", err)
			}
		})
	}
}

func TestStageTaskCheckExpiryWaitsForDeletingWorkBeforeCharging(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckCompletionFixture(t, false, "running")
	job := suspendedStageTaskCheckTestJob(f.task)
	job.UID = "held-suspended-job"
	job.Finalizers = []string{"fixture/retain"}
	job.Labels["tideproject.k8s/estimated-cost"] = "100"
	if err := f.api.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	e := f.task.Status.StageCheckExecution
	e.JobUID, e.State = string(job.UID), stageExecutionRunning
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	f.r.Deps.Reservations.ReserveNonExecutorForProject(f.project, e.ID, 100)
	for range 2 {
		if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); err != nil {
			t.Fatal(err)
		}
		if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
			t.Fatal(err)
		}
	}
	if f.task.Status.StageCheckExecution.State != stageExecutionUnknown || f.task.Status.StageCheckExecution.Settled {
		t.Fatal("deleting original work did not retain unsettled Unknown decision")
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 37 || f.r.Deps.Reservations.TotalReservedForProject(f.project) != 100 {
		t.Fatal("deleting work released accounting early", err)
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.DeletionTimestamp.IsZero() {
		t.Fatal("original Job was not held for stopping", err)
	}
	job.Finalizers = nil
	if err := f.api.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); err != nil {
			t.Fatal(err)
		}
		if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 137 || f.r.Deps.Reservations.TotalReservedForProject(f.project) != 0 {
		t.Fatal("stopped work did not release exact original accounting", err)
	}
	if err := readStageTaskCheckSettlement(ctx, f.repo, f.task); err != nil {
		t.Fatal(err)
	}
}

type stageTaskCheckExpiryStatusFault struct {
	client.Client
	lost error
	once bool
}

func (f *stageTaskCheckExpiryStatusFault) Status() client.SubResourceWriter {
	return &stageTaskCheckExpiryStatusWriter{SubResourceWriter: f.Client.Status(), owner: f}
}

type stageTaskCheckExpiryStatusWriter struct {
	client.SubResourceWriter
	owner *stageTaskCheckExpiryStatusFault
}

func (w *stageTaskCheckExpiryStatusWriter) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
		return err
	}
	if task, ok := obj.(*tidev1.Task); ok && task.Status.StageCheckExecution != nil && task.Status.StageCheckExecution.State == stageExecutionUnknown && !w.owner.once {
		w.owner.once = true
		return w.owner.lost
	}
	return nil
}
func TestStageTaskCheckExpiryUnknownWriteLostResponse(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckCompletionFixture(t, false, "running")
	job := suspendedStageTaskCheckTestJob(f.task)
	job.UID = "expiry-status-cut"
	job.Labels["tideproject.k8s/estimated-cost"] = "100"
	if err := f.api.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	e := f.task.Status.StageCheckExecution
	e.JobUID, e.State = string(job.UID), stageExecutionRunning
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	lost := errors.New("lost committed expiry decision response")
	fault := &stageTaskCheckExpiryStatusFault{Client: f.api, lost: lost}
	f.r.Client = fault
	if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); !errors.Is(err, lost) {
		t.Fatal("Unknown write cut was not exercised", err)
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil || f.task.Status.StageCheckExecution.State != stageExecutionUnknown || f.task.Status.StageCheckExecution.Settled {
		t.Fatal("Unknown write cut lost original decision", err)
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || !job.DeletionTimestamp.IsZero() {
		t.Fatal("failed receipt write continued deletion", err)
	}
	f.r.Client = f.api
	for range 4 {
		if _, _, err := f.r.reconcileStageTaskCheckCompletion(ctx, f.task); err != nil {
			t.Fatal(err)
		}
		if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 137 || f.project.Status.Budget.PendingUsage != nil {
		t.Fatal("Unknown write recovery lost exact debit", err)
	}
	if err := readStageTaskCheckSettlement(ctx, f.repo, f.task); err != nil {
		t.Fatal(err)
	}
}
