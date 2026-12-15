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

package stage

import (
	"context"
	"errors"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func assertTaskReplacementArchive(t *testing.T, repo *gogit.Repository, original *tidev1.Task, input *TaskInput, ref tidev1.StageArtifactRef) {
	t.Helper()
	for n, scenario := range []string{"valid", "lost status response", "missing repository", "missing archive", "changed charge", "archive removed during check", "stale owner", "historical missing amount", "intent replacement", "intent lost response", "unsettled independent check", "unarchived settled check"} {
		t.Run("replacement archive/"+scenario, func(t *testing.T) {
			ctx := context.Background()
			task := original.DeepCopy()
			e, err := NewTaskExecution(task, ref, int32(20+n), metav1.NewTime(time.Unix(1000, 0)))
			if err != nil {
				t.Fatal(err)
			}
			task.Status.StageExecution = e
			e.State = plannerUnknown
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
			e.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
			e.Settled = true
			e.SettledCostCents = new(int64(250))
			if scenario == "historical missing amount" {
				e.SettledCostCents = nil
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(task).Build()
			if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			if scenario != "missing archive" && scenario != "historical missing amount" {
				_, err := (TaskSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task)
				if err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "unsettled independent check" || scenario == "unarchived settled check" {
				task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ID: "check-fixture", ExecutorID: e.ID, Settled: scenario == "unarchived settled check", SettledCostCents: new(int64(13))}
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "changed charge" {
				task.Status.StageExecution.SettledCostCents = new(int64(251))
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			next, err := NewTaskExecution(task, ref, e.Attempt+1, metav1.NewTime(time.Unix(1003, 0)))
			if err != nil {
				t.Fatal(err)
			}
			fault := &taskExecutionStatusFault{SubResourceWriter: api.Status()}
			lost := errors.New("lost replacement response")
			if scenario == "lost status response" || scenario == "intent lost response" {
				fault.lost = lost
			}
			calls := 0
			store := TaskExecutionStore{Repository: repo, Reader: api, Status: fault, Check: func(context.Context, *tidev1.Task, *tidev1.StageTaskExecution) error {
				calls++
				if scenario == "archive removed during check" && calls == 2 {
					return repo.Storer.RemoveReference(taskSettlementReference(string(task.UID), e.ID))
				}
				return nil
			}}
			if scenario == "missing repository" {
				store.Repository = nil
			}
			if scenario == "stale owner" {
				task.ResourceVersion = "stale"
			}
			var observed *tidev1.Task
			if scenario == "intent replacement" || scenario == "intent lost response" {
				writer := TaskIntentWriter{Reader: api, Status: fault, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskInput) error { return nil }}
				observed, err = writer.Ensure(ctx, task, input, next.Attempt, next.RequestedAt)
				if scenario == "intent lost response" {
					if !errors.Is(err, lost) {
						t.Fatal("lost intent response not exposed", err)
					}
					fault.lost = nil
					observed, err = writer.Ensure(ctx, task, input, next.Attempt, next.RequestedAt)
				}
			} else {
				observed, err = store.Write(ctx, task, next)
				if scenario == "lost status response" {
					if !errors.Is(err, lost) {
						t.Fatal("lost replacement response not exposed", err)
					}
					fault.lost = nil
					observed, err = store.Write(ctx, task, next)
				}
			}
			valid := scenario == "valid" || scenario == "lost status response" || scenario == "intent replacement" || scenario == "intent lost response"
			if !valid {
				if err == nil || fault.writes != 0 {
					t.Fatal("unproven replacement wrote status", err, fault.writes)
				}
				var current tidev1.Task
				if err := api.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
					t.Fatal(err)
				}
				if current.Status.StageExecution.ID != e.ID {
					t.Fatal("predecessor was discarded")
				}
				return
			}
			if err != nil || fault.writes != 1 || observed.Status.StageExecution.Attempt != next.Attempt || observed.Status.StageExecution.SettledCostCents != nil {
				t.Fatal("replacement recovery failed", err, fault.writes)
			}
			owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
			_, retained, err := ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, owner, e.ID)
			if err != nil || *retained.Execution.SettledCostCents != 250 {
				t.Fatal("replacement lost predecessor charge", err)
			}
		})
	}
}
