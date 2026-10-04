package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeUnstartedDeletionArchivesZeroCharge(t *testing.T) {
	r, s, p, _ := stageOutcomeJobFixture(t)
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
	for _, scenario := range []string{"suspended Job", "terminal Job", "live Pod", "terminal Pod", "appearing Pod"} {
		t.Run(scenario, func(t *testing.T) {
			r, s, p, input := stageOutcomeJobFixture(t)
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
	for _, boundary := range []string{"terminal", "pending", "settlement", "clear"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s after=%v", boundary, after), func(t *testing.T) {
				r, s, p, _ := stageOutcomeJobFixture(t)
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
