package controller

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type outcomePodInventoryRace struct {
	client.Client
	fired  bool
	mutate func(context.Context) error
}

func (r *outcomePodInventoryRace) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := r.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	if _, ok := list.(*corev1.PodList); ok && !r.fired {
		r.fired = true
		return r.mutate(ctx)
	}
	return nil
}

func TestStageOutcomeCompletionFencesPodInventoryMembership(t *testing.T) {
	for _, proof := range []string{"stopped", "cleanup", "unbound absence"} {
		t.Run(proof, func(t *testing.T) {
			r, _, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			base := r.Client
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "appearing-outcome-pod", UID: types.UID("appearing-pod"), OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			if proof == "unbound absence" {
				if err := base.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
				s.Status.VerificationExecution.JobUID = ""
				s.Status.VerificationExecution.State = stageExecutionRequested
				if err := base.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			}
			race := &outcomePodInventoryRace{Client: base, mutate: func(ctx context.Context) error { return base.Create(ctx, pod) }}
			r.APIReader = race
			var err error
			switch proof {
			case "stopped":
				err = r.checkStageOutcomeOutputStopped(ctx, s)
			case "cleanup":
				_, err = r.stageOutcomeAccountingWork(ctx, s)
			case "unbound absence":
				err = r.checkUnboundStageOutcomeAbsent(ctx, s)
			}
			if !race.fired || err == nil {
				t.Fatal("Pod appeared after inventory without invalidating authority")
			}
		})
	}
}
