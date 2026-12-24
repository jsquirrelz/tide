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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var unstartedOutcome outcomeFixture

// These cuts begin after the same committed reservation, before Job creation.
// Re-read the input from each private copy so later file mutations stay local.
func unstartedSyntheticOutcome(t *testing.T) (*StageReconciler, *tidev1.Stage, *tidev1.Project, *stageadmission.OutcomeCheckInput) {
	t.Helper()
	r, project, scope, _ := unstartedOutcome.restore(t, func(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
		t.Helper()
		seed, s, p, _ := stageOutcomeJobFixture(t)
		return seed, p, s, nil
	})
	repo, err := r.stageRepository(scope)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadOutcomeExecutionInput(context.Background(), repo, scope)
	if err != nil {
		t.Fatal(err)
	}
	return r, scope, project, input
}

func TestStageOutcomeUnstartedExpiryArchivesZeroCharge(t *testing.T) {
	t.Parallel()
	for _, offset := range []time.Duration{-time.Second, 0, time.Second} {
		t.Run(offset.String(), func(t *testing.T) {
			t.Parallel()
			r, s, p, input := unstartedSyntheticOutcome(t)
			ctx := context.Background()
			original := s.DeepCopy()
			spent, unknown := p.Status.Budget.CostSpentCents, p.Status.Budget.UnknownCostDispatches
			now := s.Status.VerificationExecution.RequestedAt.Add(input.Subject.Policy.Policy.Verification.MaxDuration.Duration + offset)
			r.OutcomeNow = func() time.Time { return now }
			r.OutcomeDispatchEnabled = false
			handled, _, err := r.reconcileStageOutcomeCompletion(ctx, s)
			if err != nil || handled != (offset >= 0) {
				t.Fatalf("original unstarted expiry was not routed to completion: handled=%v err=%v", handled, err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if offset < 0 {
				if !reflect.DeepEqual(original, s) || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
					t.Fatal("live unstarted intent changed or lost its reservation")
				}
				return
			}
			for range 2 {
				if _, _, err := r.reconcileStageOutcomeCompletion(ctx, s); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
			}
			e, prior := s.Status.VerificationExecution, original.Status.VerificationExecution
			if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 0 || e.State != stageExecutionFailed || e.FinishedAt == nil || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil || !s.DeletionTimestamp.IsZero() || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
				t.Fatal("positive original absence did not settle expired unstarted intent without acceptance or deletion")
			}
			if e.ID != prior.ID || e.Input != prior.Input || !e.RequestedAt.Equal(&prior.RequestedAt) || !reflect.DeepEqual(e.Reservation, prior.Reservation) || !reflect.DeepEqual(s.Spec, original.Spec) || !reflect.DeepEqual(s.Status.PlannerExecution, original.Status.PlannerExecution) {
				t.Fatal("unstarted expiry rewrote original authority")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil || p.Status.Budget.CostSpentCents != spent || p.Status.Budget.UnknownCostDispatches != unknown || p.Status.Budget.PendingUsage != nil {
				t.Fatal("positive absence invented cost or retained accounting", err)
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			_, archive, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s)
			if err != nil || !reflect.DeepEqual(archive.Execution, *e) || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
				t.Fatal("expired unstarted recovery lacked exact archive or retained reservation", err)
			}
		})
	}
}

func TestStageOutcomeUnstartedExpiryHoldsUncertainWork(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"suspended Job", "terminal Pod", "appearing Pod", "clock becomes live"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			r, s, p, input := unstartedSyntheticOutcome(t)
			ctx := context.Background()
			original := s.DeepCopy()
			spent := p.Status.Budget.CostSpentCents
			now := s.Status.VerificationExecution.RequestedAt.Add(input.Subject.Policy.Policy.Verification.MaxDuration.Duration)
			r.OutcomeNow = func() time.Time { return now }
			r.OutcomeDispatchEnabled = false
			job, err := r.buildStageOutcomeJobWithCredentials(ctx, s, p, input, r.SharedPVCName)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "suspended Job" {
				if err := createSyntheticOutcomeJob(ctx, r.Client, job); err != nil {
					t.Fatal(err)
				}
			} else {
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "expired-unstarted-pod", UID: "expired-unstarted-pod", Labels: map[string]string{"batch.kubernetes.io/job-name": job.Name}}, Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
				base := r.Client
				switch scenario {
				case "appearing Pod":
					// The second inventory must detect a Pod arriving after the
					// first complete absence observation.
					r.APIReader = &outcomePodInventoryRace{Client: base, afterPodLists: 1, mutate: func(ctx context.Context) error { return base.Create(ctx, pod) }}
				case "clock becomes live":
					r.APIReader = &outcomePodInventoryRace{Client: base, mutate: func(context.Context) error {
						now = now.Add(-time.Second)
						return nil
					}}
				default:
					if err := base.Create(ctx, pod); err != nil {
						t.Fatal(err)
					}
				}
			}
			if _, _, err := r.reconcileStageOutcomeCompletion(ctx, s); err == nil {
				t.Fatal("uncertain work or changed expiry allowed zero settlement")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(original, s) || p.Status.Budget.CostSpentCents != spent || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
				t.Fatal("held expired intent rewrote its owner or accounting")
			}
		})
	}
}

func TestStageOutcomeUnstartedExpiryWriteCuts(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"terminal", "pending", "settlement", "clear"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			r, s, p, input := unstartedSyntheticOutcome(t)
			ctx := context.Background()
			original := s.DeepCopy()
			spent := p.Status.Budget.CostSpentCents
			now := s.Status.VerificationExecution.RequestedAt.Add(input.Subject.Policy.Policy.Verification.MaxDuration.Duration)
			r.OutcomeNow = func() time.Time { return now }
			r.OutcomeDispatchEnabled = false
			base := r.Client
			fault := &outcomeCompletionFault{Client: base, boundary: boundary, after: boundary != "terminal", failure: errors.New("lost expired unstarted settlement response")}
			r.Client, r.APIReader = fault, fault
			if _, _, err := r.reconcileStageOutcomeCompletion(ctx, s); !errors.Is(err, fault.failure) || !fault.fired {
				t.Fatal("expired unstarted write cut was not exercised", err)
			}
			r.Client, r.APIReader = base, base
			for range 3 {
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
				if _, _, err := r.reconcileStageOutcomeCompletion(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			e := s.Status.VerificationExecution
			if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 0 || e.State != stageExecutionFailed || e.DispatchStartedAt != nil || e.JobUID != "" || e.ID != original.Status.VerificationExecution.ID || e.Input != original.Status.VerificationExecution.Input || !s.DeletionTimestamp.IsZero() || !reflect.DeepEqual(s.Spec, original.Spec) || !reflect.DeepEqual(s.Status.PlannerExecution, original.Status.PlannerExecution) || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") || p.Status.Budget.CostSpentCents != spent || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
				t.Fatal("expired unstarted write recovery lost original authority or accounting")
			}
			repo, err := r.stageRepository(s)
			if err != nil {
				t.Fatal(err)
			}
			_, archive, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s)
			if err != nil || !reflect.DeepEqual(archive.Execution, *e) {
				t.Fatal("write recovery lacked exact immutable settlement", err)
			}
		})
	}
}

func TestStageOutcomeUnstartedDeletionArchivesZeroCharge(t *testing.T) {
	t.Parallel()
	r, s, p, _ := unstartedSyntheticOutcome(t)
	ctx := context.Background()
	planner := s.Status.PlannerExecution.DeepCopy()
	spent, unknown := p.Status.Budget.CostSpentCents, p.Status.Budget.UnknownCostDispatches
	r.OutcomeDispatchEnabled = false
	if err := r.Delete(ctx, s); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
		t.Fatal(err)
	}
	e := s.Status.VerificationExecution
	if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 0 || e.State != stageExecutionFailed || e.DispatchStartedAt != nil || e.JobUID != "" || e.Output != nil || !reflect.DeepEqual(planner, s.Status.PlannerExecution) {
		t.Fatal("unstarted outcome did not retain exact zero-charge terminal receipt")
	}
	repo, err := r.stageRepository(s)
	if err != nil {
		t.Fatal(err)
	}
	_, archive, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(&archive.Execution, e) || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
		t.Fatal("unstarted cleanup lacked archive or retained reservation")
	}
	if _, err := r.Reconcile(ctx, request); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(s), &tidev1.Stage{}); !apierrors.IsNotFound(err) {
		t.Fatalf("settled deleting Stage remains: %v", err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	if p.Status.Budget.CostSpentCents != spent || p.Status.Budget.UnknownCostDispatches != unknown || p.Status.Budget.PendingUsage != nil {
		t.Fatal("positive absence invented cost or uncertainty")
	}
}

func TestStageOutcomeUnstartedDeletionHoldsUncertainWork(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"suspended Job", "terminal Job", "live Pod", "terminal Pod", "appearing Pod"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			r, s, p, input := unstartedSyntheticOutcome(t)
			ctx := context.Background()
			original := s.Status.VerificationExecution.DeepCopy()
			spent := p.Status.Budget.CostSpentCents
			job, err := r.buildStageOutcomeJobWithCredentials(ctx, s, p, input, r.SharedPVCName)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Delete(ctx, s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "suspended Job", "terminal Job":
				if scenario == "terminal Job" {
					job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				}
				if err := createSyntheticOutcomeJob(ctx, r.Client, job); err != nil {
					t.Fatal(err)
				}
			default:
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "unstarted-outcome-pod", UID: "synthetic-unstarted-pod", Labels: map[string]string{"batch.kubernetes.io/job-name": job.Name}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if scenario == "terminal Pod" {
					pod.Status.Phase = corev1.PodSucceeded
				}
				if scenario == "appearing Pod" {
					base := r.Client
					r.APIReader = &outcomePodInventoryRace{Client: base, mutate: func(ctx context.Context) error { return base.Create(ctx, pod) }}
				} else if err := r.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			r.OutcomeDispatchEnabled = false
			if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err == nil {
				t.Fatal("unstarted work uncertainty granted zero settlement")
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(original, s.Status.VerificationExecution) || p.Status.Budget.CostSpentCents != spent || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 10 {
				t.Fatal("held cleanup advanced accounting or released conservative reservation")
			}
		})
	}
}

func TestStageOutcomeUnstartedDeletionWriteCuts(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"terminal", "pending", "settlement", "clear"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s after=%v", boundary, after), func(t *testing.T) {
				t.Parallel()
				r, s, p, _ := unstartedSyntheticOutcome(t)
				ctx := context.Background()
				spent := p.Status.Budget.CostSpentCents
				if err := r.Delete(ctx, s); err != nil {
					t.Fatal(err)
				}
				fault := &outcomeCompletionFault{Client: r.Client, boundary: boundary, after: after, failure: errors.New("synthetic lost unstarted cleanup response")}
				r.Client, r.APIReader = fault, fault
				r.OutcomeDispatchEnabled = false
				request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
				if _, err := r.Reconcile(ctx, request); !errors.Is(err, fault.failure) || !fault.fired {
					t.Fatalf("unstarted cut not exercised: %v", err)
				}
				if _, err := r.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				e := s.Status.VerificationExecution
				if !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 0 || e.DispatchStartedAt != nil || p.Status.Budget.CostSpentCents != spent || p.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
					t.Fatal("unstarted recovery invented charge or retained transaction")
				}
				repo, err := r.stageRepository(s)
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, s); err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}
