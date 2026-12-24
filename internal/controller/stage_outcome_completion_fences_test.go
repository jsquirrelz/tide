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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type outcomePodInventoryRace struct {
	client.Client
	fired         bool
	podLists      int
	afterPodLists int
	mutate        func(context.Context) error
}

func stagePodInventoryFixture(t *testing.T, proof string) (*StageReconciler, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	ctx := context.Background()
	switch proof {
	case "accepted observation":
		return approvedSyntheticStageOutcome(t)
	case "planner archive":
		r, p, s := missingPlannerArchiveFixture(t)
		if handled, err := r.recoverMissingStageJob(ctx, s); !handled || err != nil {
			t.Fatal("planner fixture did not recover its original settlement", err)
		}
		for _, obj := range []client.Object{s, p} {
			if err := r.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
				t.Fatal(err)
			}
		}
		return r, p, s, nil
	case "unstarted absence":
		r, s, p, _ := stageOutcomeJobFixture(t)
		if err := r.Delete(ctx, s); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
			t.Fatal(err)
		}
		return r, p, s, nil
	default:
		return terminalSyntheticOutcome(t)
	}
}

func TestStageOutcomeCompletionIgnoresUnrelatedPodVersionChange(t *testing.T) {
	t.Parallel()
	for _, proof := range []string{"stopped", "cleanup", "unbound absence", "accepted observation", "planner archive", "unstarted absence"} {
		t.Run(proof, func(t *testing.T) {
			t.Parallel()
			r, p, s, job := stagePodInventoryFixture(t, proof)
			ctx := context.Background()
			if proof == "accepted observation" {
				for range 2 {
					if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
						t.Fatal(err)
					}
					if err := r.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if !meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
					t.Fatal("fixture did not reach native acceptance")
				}
			}
			base := r.Client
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
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "unrelated-seed", UID: types.UID("unrelated-seed-pod")}}
			if err := base.Create(ctx, pod); err != nil {
				t.Fatal(err)
			}
			beforeScope, beforeProject := s.DeepCopy(), p.DeepCopy()
			race := &outcomePodInventoryRace{Client: base, mutate: func(ctx context.Context) error {
				pod.Status.InitContainerStatuses = []corev1.ContainerStatus{{Name: "seed", RestartCount: 72, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}}}
				return base.Status().Update(ctx, pod)
			}}
			if proof == "planner archive" {
				race.afterPodLists = 2
			}
			r.APIReader = race
			var err error
			switch proof {
			case "stopped":
				err = r.checkStageOutcomeOutputStopped(ctx, s)
			case "cleanup":
				_, err = r.stageOutcomeAccountingWork(ctx, s)
			case "unbound absence":
				err = r.checkUnboundStageOutcomeAbsent(ctx, s)
			case "accepted observation":
				_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)})
			case "planner archive":
				err = r.checkStagePlannerSettlementStopped(ctx, s)
			case "unstarted absence":
				err = r.checkUnstartedStageOutcomeAbsent(ctx, s)
			}
			if !race.fired || err != nil {
				t.Fatalf("unrelated seed status invalidated original %s authority: %v", proof, err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(beforeScope, s) || !reflect.DeepEqual(beforeProject, p) {
				t.Fatal("unrelated status update changed original Stage or Project receipt, accounting or accepted condition")
			}
		})
	}
}

func (r *outcomePodInventoryRace) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	if err := r.Client.List(ctx, list, opts...); err != nil {
		return err
	}
	if _, ok := list.(*corev1.PodList); ok {
		r.podLists++
		if !r.fired && r.podLists >= max(1, r.afterPodLists) {
			r.fired = true
			return r.mutate(ctx)
		}
	}
	return nil
}

func TestStageOutcomeCompletionFencesPodInventoryMembership(t *testing.T) {
	t.Parallel()
	for _, proof := range []string{"stopped", "cleanup", "unbound absence", "planner archive"} {
		t.Run(proof, func(t *testing.T) {
			t.Parallel()
			r, _, s, job := stagePodInventoryFixture(t, proof)
			ctx := context.Background()
			base := r.Client
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "appearing-outcome-pod", UID: types.UID("appearing-pod"), OwnerReferences: []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Controller: new(true)}}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			if proof == "planner archive" {
				pod.OwnerReferences[0].Name = s.Status.PlannerExecution.JobName
				pod.OwnerReferences[0].UID = "inferred-original-planner-job"
			} else {
				pod.OwnerReferences[0].Name = job.Name
				pod.OwnerReferences[0].UID = job.UID
			}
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
			if proof == "planner archive" {
				race.afterPodLists = 2
			}
			r.APIReader = race
			var err error
			switch proof {
			case "stopped":
				err = r.checkStageOutcomeOutputStopped(ctx, s)
			case "cleanup":
				_, err = r.stageOutcomeAccountingWork(ctx, s)
			case "unbound absence":
				err = r.checkUnboundStageOutcomeAbsent(ctx, s)
			case "planner archive":
				err = r.checkStagePlannerSettlementStopped(ctx, s)
			}
			if !race.fired || err == nil {
				t.Fatal("Pod appeared after inventory without invalidating authority")
			}
		})
	}
}

func TestStageOutcomeCompletionFencesPodReclassification(t *testing.T) {
	t.Parallel()
	for _, proof := range []string{"stopped", "cleanup", "unbound absence"} {
		for _, change := range []string{"owner claimed", "ambiguous claim", "conflicting claim", "owned status", "owned deletion", "owner removed", "owned replacement"} {
			owned := change == "owned status" || change == "owned deletion" || change == "owner removed" || change == "owned replacement"
			if proof == "unbound absence" && owned {
				continue // An original Pod already forbids the initial absence proof.
			}
			t.Run(proof+"/"+change, func(t *testing.T) {
				t.Parallel()
				r, p, s, job := terminalSyntheticOutcome(t)
				ctx := context.Background()
				base := r.Client
				owner := []metav1.OwnerReference{{APIVersion: "batch/v1", Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: s.Namespace, Name: "changing-pod", UID: "changing-pod"}, Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
				if owned {
					pod.OwnerReferences = owner
				}
				if err := base.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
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
				beforeScope, beforeProject := s.DeepCopy(), p.DeepCopy()
				race := &outcomePodInventoryRace{Client: base, mutate: func(ctx context.Context) error {
					switch change {
					case "owner claimed":
						pod.OwnerReferences = owner
					case "ambiguous claim":
						pod.Labels = map[string]string{"tideproject.k8s/task-uid": string(s.UID)}
					case "conflicting claim":
						pod.OwnerReferences = owner
						pod.Labels = map[string]string{"controller-uid": "foreign-job"}
					case "owned status":
						pod.Status.Phase = corev1.PodRunning
						return base.Status().Update(ctx, pod)
					case "owned deletion":
						return base.Delete(ctx, pod)
					case "owner removed":
						pod.OwnerReferences = nil
					case "owned replacement":
						if err := base.Delete(ctx, pod); err != nil {
							return err
						}
						pod.UID, pod.ResourceVersion = "replacement-pod", ""
						return base.Create(ctx, pod)
					}
					return base.Update(ctx, pod)
				}}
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
					t.Fatalf("%s failed to invalidate %s authority", change, proof)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(s), s); err != nil {
					t.Fatal(err)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(beforeScope, s) || !reflect.DeepEqual(beforeProject, p) {
					t.Fatal("held observation changed original receipt or accounting")
				}
			})
		}
	}
}
