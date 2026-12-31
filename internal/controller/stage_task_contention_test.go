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
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A suspended Job routes through both admission and completion. Neither path
// may turn cooperative Lease contention into exponential failure backoff, or
// hide a separate authoritative read/cleanup failure.
func TestStageTaskAdmissionRetriesSuspendedLeaseContention(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{"executor", "verifier"} {
		for _, joined := range []bool{false, true} {
			t.Run(lane+"/"+map[bool]string{false: "busy", true: "joined failure"}[joined], func(t *testing.T) {
				t.Parallel()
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
				lease, err := testAdmissionLeaseStore(s.APIReader, s.Client).Acquire(ctx, project, "sibling-admission")
				if err != nil {
					t.Fatal(err)
				}
				defer func() { _ = lease.Release(ctx) }()
				r := &TaskReconciler{Client: s.Client, StageWorkspaceRoot: s.WorkspaceRoot, StageTaskDispatchEnabled: true,
					Deps: TaskReconcilerDeps{CompletionReader: s.APIReader, Reservations: s.Deps.Reservations, ReserveEstimateCents: 10,
						EndpointAdmission: &podjob.EndpointAdmission{ExecutorCapacity: 2, ReadyForDispatch: func() bool { return true }}}}
				// Exercise contention during the activation window. These retained
				// fixture times would otherwise take the expired Job cleanup path.
				if lane == "verifier" {
					at := task.Status.StageCheckExecution.DispatchStartedAt.Time
					r.StageTaskCheckNow = func() time.Time { return at }
				}
				failure := errors.New("authoritative cleanup read failed")
				if joined {
					r.Deps.CompletionReader = stageContentionReadFailure{Reader: s.APIReader, cause: errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure)}
				}
				before := task.DeepCopy()
				for range 3 {
					result, err := reconcileExit(r.reconcileStageTaskAdmission(ctx, task))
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

func TestStageTaskHeldConditionChurn(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{"executor", "independent check"} {
		t.Run(lane, func(t *testing.T) {
			t.Parallel()
			s, _, project, _, tasks := configuredOutcomePreparation(t)
			ctx := context.Background()
			task := tasks[0].DeepCopy()
			task.Status.StageCheckExecution = nil
			task.Status.Conditions = nil
			if lane == "executor" {
				// An unprepared executor uses the same genuine containing UID seal.
				task.Status.StageExecution = nil
			}
			if err := s.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			observed := &heldConditionClient{Client: s.Client}
			r := &TaskReconciler{Client: observed, StageWorkspaceRoot: s.WorkspaceRoot, StageTaskDispatchEnabled: true,
				Deps: TaskReconcilerDeps{CompletionReader: s.APIReader, Reservations: s.Deps.Reservations, ReserveEstimateCents: 10,
					EndpointAdmission: &podjob.EndpointAdmission{ExecutorCapacity: 2, ReadyForDispatch: func() bool { return true }}}}
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
			kind := "StageDispatchReady"
			if lane != "executor" {
				kind = "StageCheckReady"
			}
			_, err := r.Reconcile(ctx, req)
			if err == nil {
				t.Fatal("fixture should retain substantive native admission hold")
			}
			if err := s.Get(ctx, req.NamespacedName, task); err != nil {
				t.Fatal(err)
			}
			hold := meta.FindStatusCondition(task.Status.Conditions, kind)
			if hold == nil || hold.Status != metav1.ConditionFalse || hold.Message == "" || hold.Message == stageadmission.ErrAdmissionLeaseBusy.Error() {
				t.Fatalf("wrong full public owner: %+v", task.Status.Conditions)
			}
			before := task.DeepCopy()
			observed.writes = nil
			lease, err := testAdmissionLeaseStore(s.APIReader, s.Client).Acquire(ctx, project, "condition-churn-competitor")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Release(ctx) }()
			for range 3 {
				result, err := r.Reconcile(ctx, req)
				if err != nil || result.RequeueAfter != time.Second {
					t.Fatalf("cooperative retry lost: %+v %v", result, err)
				}
			}
			if err := lease.Release(ctx); err != nil {
				t.Fatal(err)
			}
			if _, err := r.Reconcile(ctx, req); err == nil {
				t.Fatal("released Lease lost substantive native hold")
			}
			if err := s.Get(ctx, req.NamespacedName, task); err != nil {
				t.Fatal(err)
			}
			for _, write := range observed.writes {
				t.Logf("status %s UID=%s generation=%d RV=%s -> %s conditions=%+v -> %+v", write.Method, write.Before.GetUID(), write.Before.GetGeneration(), write.Before.GetResourceVersion(), write.After.GetResourceVersion(), write.Before.(*tidev1.Task).Status.Conditions, write.After.(*tidev1.Task).Status.Conditions)
			}
			if len(observed.writes) != 0 || !reflect.DeepEqual(before.Status, task.Status) || before.ResourceVersion != task.ResourceVersion {
				t.Errorf("unchanged %s hold/BUSY/hold churned: %d status writes, RV %s -> %s", lane, len(observed.writes), before.ResourceVersion, task.ResourceVersion)
			}
			if r.Deps.Reservations.TotalReserved() != 0 {
				t.Fatal("held observation reserved work")
			}
			for _, control := range []string{"first", "stale operation", "stale readiness", "unsafe false", "previous true", "native invalidation", "empty hold", "changed error", "wrapped busy", "joined failure", "success", "generation fence", "UID fence", "deletion fence", "write failure"} {
				t.Run(control, func(t *testing.T) {
					if err := s.Get(ctx, req.NamespacedName, task); err != nil {
						t.Fatal(err)
					}
					task.Status = *before.Status.DeepCopy()
					op := meta.FindStatusCondition(task.Status.Conditions, kind)
					ready := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
					switch control {
					case "first":
						task.Status.Conditions = nil
					case "stale operation", "write failure":
						op.ObservedGeneration--
					case "stale readiness":
						ready.ObservedGeneration--
					case "unsafe false":
						ready.Reason = "InconsistentObservation"
					case "previous true":
						ready.Status, ready.Reason = metav1.ConditionTrue, stageTaskAcceptedReason
					case "native invalidation":
						ready.Status, ready.Reason = metav1.ConditionTrue, stageTaskAcceptedReason
						if task.Status.StageExecution != nil {
							task.Status.StageExecution.Output.SHA256 = strings.Repeat("0", 64)
						}
					case "empty hold":
						op.Message = ""
					}
					if err := s.Status().Update(ctx, task); err != nil {
						t.Fatal(err)
					}
					expected := task.DeepCopy()
					workErr := stageadmission.ErrAdmissionLeaseBusy
					failure := errors.New("independent cleanup failed")
					switch control {
					case "changed error":
						workErr = failure
					case "wrapped busy":
						workErr = fmt.Errorf("independent wrapper: %w", stageadmission.ErrAdmissionLeaseBusy)
					case "joined failure":
						workErr = errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure)
					case "success":
						workErr = nil
					case "generation fence":
						expected.Generation--
					case "UID fence":
						expected.UID = "replaced-task-uid"
					case "deletion fence":
						r.Deps.CompletionReader = heldDeletingTaskReader{Reader: s.APIReader}
					case "write failure":
						r.Client = nativeDependentPatchFailure{Client: s.Client, cause: failure}
					}
					defer func() { r.Client, r.Deps.CompletionReader = observed, s.APIReader }()
					observed.writes = nil
					var err error
					if lane == "executor" {
						err = r.recordStageTaskDispatchCondition(ctx, expected, workErr)
					} else {
						err = r.recordStageTaskCheckCondition(ctx, expected, workErr)
					}
					if control == "generation fence" || control == "UID fence" || control == "deletion fence" {
						if err == nil || len(observed.writes) != 0 {
							t.Fatal("changed identity/generation must fence observation")
						}
						return
					}
					if control == "write failure" {
						if !errors.Is(err, failure) {
							t.Fatal("required first/current observation write failure hidden", err)
						}
						return
					}
					if err != nil {
						t.Fatal(err)
					}
					if err := s.Get(ctx, req.NamespacedName, task); err != nil {
						t.Fatal(err)
					}
					condition := meta.FindStatusCondition(task.Status.Conditions, kind)
					if len(observed.writes) == 0 || condition == nil || condition.ObservedGeneration != task.Generation {
						t.Fatal("meaningful transition suppressed")
					}
					if workErr == nil {
						if condition.Status != metav1.ConditionTrue {
							t.Fatal("success was hidden")
						}
					} else if condition.Message != workErr.Error() || condition.Status != metav1.ConditionFalse {
						t.Fatal("real or first held error was hidden", condition)
					}
					if control == "previous true" && lane == "independent check" {
						if !meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady") {
							t.Fatal("fresh native accepted evidence was hidden")
						}
					} else if meta.IsStatusConditionTrue(task.Status.Conditions, "StageReady") {
						t.Fatal("prior TRUE without valid fresh native proof granted acceptance")
					}
				})
			}
		})
	}
}

type heldDeletingTaskReader struct{ client.Reader }

func (r heldDeletingTaskReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if err := r.Reader.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if task, ok := obj.(*tidev1.Task); ok {
		stamp := metav1.Now()
		task.DeletionTimestamp = &stamp
	}
	return nil
}
