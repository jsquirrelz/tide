package controller

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A suspended Job routes through both admission and completion. Neither path
// may turn cooperative Lease contention into exponential failure backoff, or
// hide a separate authoritative read/cleanup failure.
func TestStageTaskAdmissionRetriesSuspendedLeaseContention(t *testing.T) {
	for _, lane := range []string{"executor", "verifier"} {
		for _, joined := range []bool{false, true} {
			t.Run(lane+"/"+map[bool]string{false: "busy", true: "joined failure"}[joined], func(t *testing.T) {
				ctx := context.Background()
				s, _, project, _, tasks := configuredOutcomePreparation(t)
				task := tasks[0].DeepCopy()
				e := task.Status.StageExecution
				if lane == "executor" {
					e.Settled, e.SettledCostCents, e.Output, e.FinishedAt = false, nil, nil, nil
					e.State = stageExecutionRunning
				} else {
					input := e.Input
					input.Path = "task-check-input.json"
					check, err := stageadmission.NewTaskCheckExecution(task, input, 1, metav1.NewTime(e.FinishedAt.Add(time.Second)))
					if err != nil {
						t.Fatal(err)
					}
					check.State, check.JobUID = stageExecutionRunning, "suspended-check-job"
					check.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: check.RequestedAt}
					check.DispatchStartedAt = new(metav1.NewTime(check.RequestedAt.Add(time.Second)))
					task.Status.StageCheckExecution = check
				}
				if err := s.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
				job := suspendedStageTaskTestJob(task)
				if lane == "verifier" {
					job = suspendedStageTaskCheckTestJob(task)
				}
				job.UID = "suspended-job"
				if err := s.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
				lease, err := (stageadmission.AdmissionLeaseStore{Reader: s.APIReader, Writer: s.Client}).Acquire(ctx, project, "sibling-admission")
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = lease.Release(ctx) }()
				r := &TaskReconciler{Client: s.Client, StageWorkspaceRoot: s.WorkspaceRoot, StageTaskDispatchEnabled: true,
					Deps: TaskReconcilerDeps{CompletionReader: s.APIReader, Reservations: s.Deps.Reservations, ReserveEstimateCents: 10,
						EndpointAdmission: &podjob.EndpointAdmission{ExecutorCapacity: 2, ReadyForDispatch: func() bool { return true }}}}
				failure := errors.New("authoritative cleanup read failed")
				if joined {
					r.Deps.CompletionReader = stageContentionReadFailure{Reader: s.APIReader, cause: errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure)}
				}
				before := task.DeepCopy()
				for range 3 {
					result, err := r.reconcileStageTaskAdmission(ctx, task)
					if joined {
						if !errors.Is(err, failure) {
							t.Fatalf("joined cleanup failure was hidden: %v", err)
						}
					} else if err != nil || result.RequeueAfter <= 0 || result.RequeueAfter > time.Second {
						t.Fatalf("expected bounded contention retry; result=%+v error=%v", result, err)
					}
					if err := s.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
						t.Fatal(err)
					}
				}
				if !reflect.DeepEqual(before.Status.StageExecution, task.Status.StageExecution) || !reflect.DeepEqual(before.Status.StageCheckExecution, task.Status.StageCheckExecution) || r.Deps.Reservations.TotalReserved() != 0 {
					t.Fatal("contention changed execution evidence or created reservations")
				}
			})
		}
	}
}
