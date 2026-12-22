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
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageDispatchObservesActivatedPlannerWithoutAdmission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, scenario := range []string{"running", "bad receipt", "missing obligation", "stale reservation"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			binder, c, scope := stageBindFixture(t)
			bound, job, err := binder.Ensure(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			starter := stagePlannerJobStarter{Reader: c, Writer: c, Check: binder.Check}
			active, err := starter.Start(ctx, bound, job)
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "bad receipt":
				active.Annotations[stageJobActivatedAnnotation] = "other-job"
				err = c.Update(ctx, active)
			case "missing obligation":
				delete(active.Labels, "tideproject.k8s/estimated-cost")
				err = c.Update(ctx, active)
			case "stale reservation":
				current := bound.DeepCopy()
				current.Status.PlannerExecution.Reservation = nil
				err = c.Status().Update(ctx, current)
			}
			if err != nil {
				t.Fatal(err)
			}
			// Only an authoritative reader is available. No lease, credential or
			// dispatch dependency is needed to observe an activated Job.
			r := StageReconciler{APIReader: c, PlannerDispatchEnabled: true}
			handled, result, err := r.reconcileStagePlannerDispatch(ctx, bound)
			if !handled || (err == nil) != (scenario == "running") || err == nil && result.RequeueAfter != 30*time.Second {
				t.Fatalf("activation observation handled=%v result=%v err=%v", handled, result, err)
			}
			var after batchv1.Job
			if err := c.Get(ctx, client.ObjectKeyFromObject(active), &after); err != nil || after.ResourceVersion != active.ResourceVersion {
				t.Fatalf("observation changed active job: %v", err)
			}
		})
	}
}

func TestStageDispatchRetriesOnlyPlainLeaseContention(t *testing.T) {
	t.Parallel()
	_, c, scope := stageBindFixture(t)
	scope.Spec.ParentRef = scope.Spec.ProjectRef
	if err := c.Update(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	r := StageReconciler{Client: c, PlannerDispatchEnabled: true, Deps: PlannerReconcilerDeps{
		Reservations:      budget.NewReservationStore(),
		EndpointAdmission: &podjob.EndpointAdmission{ReadyForDispatch: func() bool { return true }},
	}}
	failure := errors.New("independent lease read failure")
	for _, cause := range []error{stageadmission.ErrAdmissionLeaseBusy, errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure)} {
		r.APIReader = stageContentionReadFailure{Reader: c, cause: cause}
		handled, result, err := r.reconcileStagePlannerDispatch(context.Background(), scope)
		if errors.Is(cause, failure) {
			if !handled || !errors.Is(err, failure) {
				t.Fatalf("lost joined failure: %v", err)
			}
		} else if !handled || result.RequeueAfter != time.Second || err != nil {
			t.Fatalf("expected bounded contention retry: %v, %v", result, err)
		}
	}
}

func TestStageDispatchRoutingPreservesRecovery(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"disabled", "missing", "completed", "failed", "unknown", "captured", "successful Job", "failed Job", "live Job"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			_, c, scope := stageBindFixture(t)
			e := scope.Status.PlannerExecution
			e.DispatchStartedAt = &e.Reservation.ReservedAt
			r := &StageReconciler{Client: c, APIReader: c, PlannerDispatchEnabled: scenario != "disabled"}
			switch scenario {
			case "completed":
				e.State = stageExecutionCompleted
			case "failed":
				e.State = stageExecutionFailed
			case "unknown":
				e.State = stageExecutionUnknown
			case "captured":
				e.Output = &tidev1.StageArtifactRef{}
			case "successful Job", "failed Job", "live Job":
				job := suspendedStageTestJob(scope)
				job.UID = "original-job"
				if scenario != "live Job" {
					condition := batchv1.JobComplete
					if scenario == "failed Job" {
						condition = batchv1.JobFailed
					}
					job.Status.Conditions = []batchv1.JobCondition{{Type: condition, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
				}
				if err := c.Create(context.Background(), job); err != nil {
					t.Fatal(err)
				}
			}
			before := scope.DeepCopy()
			handled, _, err := r.reconcileStagePlannerDispatch(context.Background(), scope)
			if scenario == "live Job" {
				if !handled || err == nil {
					t.Fatal("live attempt did not require recovered dispatch dependencies")
				}
			} else if handled || err != nil {
				t.Fatalf("dispatch intercepted recovery: handled=%v err=%v", handled, err)
			}
			if !reflect.DeepEqual(before, scope) {
				t.Fatal("routing mutated attempt")
			}
		})
	}
}
