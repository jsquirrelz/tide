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

package budget

import (
	"context"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestExecutorEnvelopeConsumersAgreeAfterRecovery(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("m")
	ph := makePhaseForSubtreeTest("ph", "m")
	pl := makePlanForSubtreeTest("pl", "ph")
	executor := makeTaskForSubtreeTest("exec", "pl", "exec-uid", 500)
	verifier := makeTaskForSubtreeTest("verify", "pl", "verify-uid", 0)
	planner := makeTaskForSubtreeTest("planning", "pl", "planning-uid", 900)
	planner.Spec.Rung = "plan"
	objects := []client.Object{ms, ph, pl, executor, verifier, planner}
	for _, task := range []*tidev1.Task{executor, verifier, planner} {
		objects = append(objects, makeReservedJob("job", string(task.UID), "task", 1, "100"))
	}
	objects = reservationFixtureObjects(objects...)
	for _, obj := range objects {
		if job, ok := obj.(*batchv1.Job); ok && job.Labels[taskUIDLabel] != "verify-uid" {
			job.Labels["tideproject.k8s/role"] = "executor"
			delete(job.Labels, "tideproject.k8s/verify-seat")
			job.Name = "tide-task-" + job.Labels[taskUIDLabel] + "-1"
		}
	}
	c := newSubtreeFakeClient(t, objects...)
	ctx := context.Background()
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(ctx, c, store); err != nil {
		t.Fatal(err)
	}
	if store.TotalReserved() != 300 {
		t.Fatal("Project reservations changed")
	}
	index, err := ExecutorSubtreeSpendIndex(ctx, c, nil, "default")
	if err != nil {
		t.Fatal(err)
	}
	for _, scope := range [][2]string{{"Milestone", "m"}, {"Phase", "ph"}, {"Plan", "pl"}} {
		settled, reserved, err := ExecutorSubtreeCommittedCents(ctx, c, store, "default", scope[0], scope[1])
		if err != nil || settled != 500 || reserved != 100 {
			t.Fatalf("live %v: %d/%d %v", scope, settled, reserved, err)
		}
		s, r := index.For(scope[0], scope[1])
		if s != settled || r != reserved {
			t.Fatalf("index disagrees: %d/%d", s, r)
		}
		uids, err := ExecutorTaskUIDs(ctx, c, "default", scope[0], scope[1])
		if err != nil {
			t.Fatal(err)
		}
		r, err = ExecutorSubtreeReservedFromJobs(ctx, c, "default", uids)
		if err != nil || r != reserved {
			t.Fatalf("CLI view disagrees: %d %v", r, err)
		}
	}
}

func TestExecutorCoverageLiveLaneTransitions(t *testing.T) {
	store := NewReservationStore()
	project := makeProjectWithBudget(1000, 0)
	store.ReserveForProject(project, "task", 100)
	store.ReserveNonExecutorForProject(project, "verifier", 200)
	store.Reserve("task-filter", 300)
	if got := store.TotalLeafExecutorReservedFor([]string{"task", "verifier", "task"}); got != 100 {
		t.Fatalf("executor coverage=%d, want100", got)
	}
	if got := store.TotalReserved(); got != 600 {
		t.Fatalf("Project accounting lost charges: %d", got)
	}
	store.ReserveNonExecutorForProject(project, "task", 150)
	store.ReserveGroupForProject(project, map[string]int64{"task": 150})
	if got := store.TotalLeafExecutorReservedFor([]string{"task"}); got != 0 {
		t.Fatalf("verifier reused executor coverage: %d", got)
	}
	store.ReserveForProject(project, "task", 120)
	if got := store.TotalLeafExecutorReservedFor([]string{"task"}); got != 120 {
		t.Fatalf("repair executor inherited verifier exclusion: %d", got)
	}
	store.Release("task")
	if got := store.TotalLeafExecutorReservedFor([]string{"task"}); got != 0 {
		t.Fatalf("released entry retained: %d", got)
	}
}

func TestExecutorCoverageReconstructsFromJobAndSource(t *testing.T) {
	for _, scenario := range []string{"executor", "verifier", "planning candidate", "reducer"} {
		t.Run(scenario, func(t *testing.T) {
			objects := reservationFixtureObjects(makeReservedJob("j", "task-uid", "task", 1, "100"))
			for _, obj := range objects {
				switch v := obj.(type) {
				case *tidev1.Task:
					if scenario == "planning candidate" {
						v.Spec.Rung = "plan"
					}
					if scenario == "reducer" {
						v.Spec.Tidepool = &tidev1.TidepoolSpec{Reduce: &tidev1.ReduceSpec{}}
					}
				case *batchv1.Job:
					v.Labels["tideproject.k8s/role"] = "executor"
					delete(v.Labels, "tideproject.k8s/verify-seat")
					v.Name = "tide-task-task-uid-1"
					if scenario == "verifier" {
						v.Labels["tideproject.k8s/role"] = "verifier"
						v.Name = "tide-verifier-task-task-uid-1"
					}
				}
			}
			c := newSubtreeFakeClient(t, objects...)
			store := NewRecoveringReservationStore()
			if err := RederiveReservations(context.Background(), c, store); err != nil {
				t.Fatal(err)
			}
			want := int64(0)
			if scenario == "executor" {
				want = 100
			}
			if got := store.TotalLeafExecutorReservedFor([]string{"task-uid"}); got != want {
				t.Fatalf("coverage=%d want%d", got, want)
			}
			if got := store.TotalReserved(); got != 100 {
				t.Fatalf("Project reservation lost: %d", got)
			}
		})
	}
}
