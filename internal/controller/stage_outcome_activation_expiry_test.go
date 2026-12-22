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
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeCompletionExpiredSuspendedAttemptRecoversOriginalCharge(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, p, scope, job := expiredSyntheticOutcome(t)
	original := scope.Status.VerificationExecution.DeepCopy()
	planner := scope.Status.PlannerExecution.DeepCopy()
	meta.SetStatusCondition(&p.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold new work"})
	if err := r.Status().Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	spent := p.Status.Budget.CostSpentCents
	for range 4 {
		if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
	}
	e := scope.Status.VerificationExecution
	if e.State != stageExecutionUnknown || !e.Settled || e.Output != nil || e.FinishedAt == nil || e.SettledCostCents == nil || *e.SettledCostCents != original.Reservation.Cents {
		t.Fatal("expired suspended outcome did not settle its original reservation conservatively")
	}
	if e.ID != original.ID || e.JobUID != original.JobUID || e.Input != original.Input || !e.RequestedAt.Equal(&original.RequestedAt) || !e.DispatchStartedAt.Equal(original.DispatchStartedAt) || !reflect.DeepEqual(e.Reservation, original.Reservation) || !reflect.DeepEqual(scope.Status.PlannerExecution, planner) || meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
		t.Fatal("expiry recovery rewrote original evidence or accepted Stage")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}); !apierrors.IsNotFound(err) {
		t.Fatal("expired suspended original Job was not stopped", err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent+original.Reservation.Cents || p.Status.Budget.PendingUsage != nil {
		t.Fatal("expiry recovery lost or duplicated original charge", err)
	}
	repo, err := r.stageRepository(scope)
	if err != nil {
		t.Fatal(err)
	}
	_, record, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
	if err != nil || !reflect.DeepEqual(record.Execution, *e) || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("expiry recovery lacked exact immutable archive or retained reservation", err)
	}
}

func expiredSyntheticOutcome(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	ctx := context.Background()
	r, p, scope, job := dispatchedOutcome.restore(t, func(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
		t.Helper()
		seed, project, current, _ := configuredSyntheticOutcomeDispatch(t)
		bound, original, err := seed.dispatchStageOutcome(ctx, current)
		if err != nil {
			t.Fatal(err)
		}
		return seed, project, bound, original
	})
	// Model a lost activation boundary, with no Pod or worker output. Only the
	// test clock advances; the original retained intent, input and caps remain.
	delete(job.Annotations, stageJobActivatedAnnotation)
	job.Spec.Suspend = new(true)
	if err := r.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	now := scope.Status.VerificationExecution.DispatchStartedAt.Add(stageJobActivationWindow + time.Second)
	r.OutcomeNow = func() time.Time { return now }
	r.OutcomeDispatchEnabled = false
	r.Deps.EndpointAdmission.ReadyForDispatch = func() bool { return false }
	return r, p, scope, job
}

func TestStageOutcomeCompletionExpiryWriteCuts(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"decision before", "decision after", "deletion after"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, p, scope, job := expiredSyntheticOutcome(t)
			original := scope.Status.VerificationExecution.DeepCopy()
			spent := p.Status.Budget.CostSpentCents
			api := r.Client
			lost := errors.New("lost original outcome expiry response")
			if boundary == "deletion after" {
				r.Client = &stageOutcomeExpiryDeleteFault{Client: api, failure: lost}
			} else {
				r.Client = &outcomeCompletionFault{Client: api, boundary: "terminal", after: boundary == "decision after", failure: lost}
			}
			if _, _, err := r.reconcileStageOutcomeCompletion(ctx, scope); !errors.Is(err, lost) {
				t.Fatal("expiry write cut was not exercised", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			if scope.Status.VerificationExecution.Settled || (scope.Status.VerificationExecution.State == stageExecutionUnknown) != (boundary != "decision before") {
				t.Fatal("expiry write cut lost the original decision or settled early")
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(job), &batchv1.Job{}); (apierrors.IsNotFound(err)) != (boundary == "deletion after") || err != nil && !apierrors.IsNotFound(err) {
				t.Fatal("expiry write cut changed cleanup ordering", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent {
				t.Fatal("failed expiry write charged early", err)
			}
			r.Client = api
			for range 4 {
				if _, _, err := r.reconcileStageOutcomeCompletion(ctx, scope); unparkedOutcome(err) != nil {
					t.Fatal(err)
				}
				if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent+original.Reservation.Cents || p.Status.Budget.PendingUsage != nil || !scope.Status.VerificationExecution.Settled {
				t.Fatal("expiry write recovery lost or duplicated original charge", err)
			}
			repo, err := r.stageRepository(scope)
			if err != nil {
				t.Fatal(err)
			}
			_, record, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
			if err != nil || !reflect.DeepEqual(record.Execution, *scope.Status.VerificationExecution) {
				t.Fatal("expiry write recovery lacked original immutable settlement", err)
			}
		})
	}
}

type stageOutcomeExpiryDeleteFault struct {
	client.Client
	failure error
	fired   bool
}

func (f *stageOutcomeExpiryDeleteFault) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	if err := f.Client.Delete(ctx, obj, opts...); err != nil {
		return err
	}
	if !f.fired {
		f.fired = true
		return f.failure
	}
	return nil
}

func TestStageOutcomeCompletionExpiryPreservesCurrentOrConflictingWork(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"current window", "activated", "resuspended started", "wrong owner", "replacement Job", "wrong estimate", "active Pod", "appearing Pod"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, p, scope, job := expiredSyntheticOutcome(t)
			api := r.Client
			original := scope.Status.VerificationExecution.DeepCopy()
			spent := p.Status.Budget.CostSpentCents
			conflicting := false
			var race *outcomePodInventoryRace
			switch mode {
			case "current window":
				now := original.DispatchStartedAt.Add(time.Second)
				r.OutcomeNow = func() time.Time { return now }
			case "activated":
				job.Spec.Suspend = new(false)
				job.Annotations[stageJobActivatedAnnotation] = string(job.UID)
			case "resuspended started":
				job.Status.StartTime = original.DispatchStartedAt.DeepCopy()
				if err := api.Status().Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "wrong owner":
				job.OwnerReferences[0].UID = types.UID("unrelated-stage")
				conflicting = true
			case "replacement Job":
				scope.Status.VerificationExecution.JobUID = "another-incarnation"
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
				original = scope.Status.VerificationExecution.DeepCopy()
				conflicting = true
			case "wrong estimate":
				job.Labels["tideproject.k8s/estimated-cost"] = "11"
				conflicting = true
			case "active Pod", "appearing Pod":
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: scope.Namespace, Name: "outcome-expiry-pod", UID: types.UID("outcome-expiry-pod"), OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if mode == "active Pod" {
					if err := api.Create(ctx, pod); err != nil {
						t.Fatal(err)
					}
				} else {
					race = &outcomePodInventoryRace{Client: api, mutate: func(ctx context.Context) error { return api.Create(ctx, pod) }}
					r.APIReader = race
					conflicting = true
				}
			}
			if err := api.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			_, _, err := r.reconcileStageOutcomeCompletion(ctx, scope)
			if race != nil && !race.fired {
				t.Fatal("Pod inventory interruption was not exercised")
			}
			if conflicting && err == nil {
				t.Fatal("conflicting original identity or inventory permitted expiry")
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil || !reflect.DeepEqual(original, scope.Status.VerificationExecution) {
				t.Fatal("expiry changed held or conflicting work", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || !job.DeletionTimestamp.IsZero() {
				t.Fatal("expiry deleted held or conflicting work", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent {
				t.Fatal("expiry charged held or conflicting work", err)
			}
		})
	}
}

func TestStageOutcomeCompletionExpiryWaitsForOriginalDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r, p, scope, job := expiredSyntheticOutcome(t)
	job.Finalizers = []string{"fixture/retain"}
	if err := r.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	spent := p.Status.Budget.CostSpentCents
	for range 2 {
		if _, _, err := r.reconcileStageOutcomeCompletion(ctx, scope); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
	}
	if scope.Status.VerificationExecution.State != stageExecutionUnknown || scope.Status.VerificationExecution.Settled {
		t.Fatal("expiry did not retain unsettled Unknown while deletion remained")
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent || r.Deps.Reservations.TotalReservedForProject(p) != scope.Status.VerificationExecution.Reservation.Cents {
		t.Fatal("expiry released accounting before stopping original work", err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.DeletionTimestamp.IsZero() {
		t.Fatal("original Job deletion was not requested", err)
	}
	job.Finalizers = nil
	if err := r.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if _, _, err := r.reconcileStageOutcomeCompletion(ctx, scope); unparkedOutcome(err) != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent+scope.Status.VerificationExecution.Reservation.Cents || !scope.Status.VerificationExecution.Settled || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("stopped original work did not release exact conservative accounting", err)
	}
}

func TestStageOutcomeCompletionExpiryPreservesOriginalOutputCost(t *testing.T) {
	t.Parallel()
	for _, retained := range []bool{false, true} {
		t.Run(map[bool]string{false: "runtime output", true: "native output"}[retained], func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, p, scope, job := terminalSyntheticOutcome(t)
			repo, err := r.stageRepository(scope)
			if err != nil {
				t.Fatal(err)
			}
			if retained {
				out, err := stageadmission.ReadRuntimeOutcomeOutput(ctx, r.WorkspaceRoot, repo, scope)
				if err != nil {
					t.Fatal(err)
				}
				_, err = (stageadmission.OutcomeOutputWriter{Repository: repo, Stage: scope, AuthorName: "Expiry fixture", AuthorEmail: "expiry@example.invalid", CheckCurrent: func(ctx context.Context) error { return ctx.Err() }}).Persist(ctx, out)
				if err != nil {
					t.Fatal(err)
				}
			}
			// The worker's original output exists, but Job status/activation
			// observation was lost. Expiry must preserve the exact 13-cent usage.
			job.Status = batchv1.JobStatus{}
			if err := r.Status().Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			delete(job.Annotations, stageJobActivatedAnnotation)
			job.Spec.Suspend = new(true)
			if err := r.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			now := scope.Status.VerificationExecution.RequestedAt.Add(24 * time.Hour)
			r.OutcomeNow = func() time.Time { return now }
			r.OutcomeDispatchEnabled = false
			spent := p.Status.Budget.CostSpentCents
			for range 4 {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			}
			e := scope.Status.VerificationExecution
			if e.State != stageExecutionFailed || !e.Settled || e.Output == nil || e.SettledCostCents == nil || *e.SettledCostCents != 13 {
				t.Fatal("expiry replaced original usable output and exact usage with reservation uncertainty")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent+13 || p.Status.Budget.PendingUsage != nil {
				t.Fatal("expiry lost original reported cost", err)
			}
			_, record, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
			if err != nil || !reflect.DeepEqual(record.Execution, *e) {
				t.Fatal("original output cost lacks exact archive", err)
			}
		})
	}
}

// unparkedOutcome clears the parked hold a settled Unknown outcome declares;
// every other error stays a failure.
func unparkedOutcome(err error) error {
	if o, ok := stageadmission.OutcomeOf(err); ok && o.Reason == stageOutcomeUnknownReason {
		return nil
	}
	return err
}
