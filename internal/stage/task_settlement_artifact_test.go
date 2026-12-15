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
	"reflect"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func assertTaskSettlementArtifact(t *testing.T, repo *gogit.Repository, original *tidev1.Task, ref tidev1.StageArtifactRef) {
	t.Helper()
	for n, scenario := range []string{"valid", "lost retention response", "conflicting charge", "missing amount", "stale owner", "missing authority", "deleting owner", "missing archive object"} {
		t.Run("settlement archive/"+scenario, func(t *testing.T) {
			ctx := context.Background()
			task := original.DeepCopy()
			e, err := NewTaskExecution(task, ref, int32(n+1), metav1.NewTime(time.Unix(1000, 0)))
			if err != nil {
				t.Fatal(err)
			}
			task.Status.StageExecution = e
			e.State = plannerUnknown
			e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
			e.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
			e.Settled = true
			e.SettledCostCents = new(int64(250))
			task.Finalizers = []string{"fixture.example/protection"}
			if scenario == "missing amount" {
				e.SettledCostCents = nil
			}
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			api := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(&tidev1.Task{}).WithObjects(task).Build()
			if scenario == "deleting owner" {
				if err := api.Delete(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			head, err := repo.Head()
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			lost := errors.New("lost post-retention response")
			writer := TaskSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(_ context.Context, current *tidev1.Task) error {
				calls++
				*current.Status.StageExecution.SettledCostCents = 999
				if scenario == "lost retention response" && calls == 3 {
					return lost
				}
				return nil
			}}
			if scenario == "stale owner" {
				task.ResourceVersion = "stale"
			}
			if scenario == "missing authority" {
				writer.Check = nil
			}
			archived, err := writer.Persist(ctx, task)
			if scenario == "missing amount" || scenario == "stale owner" || scenario == "missing authority" {
				if err == nil {
					t.Fatal("invalid archive accepted")
				}
				return
			}
			if scenario == "lost retention response" {
				if !errors.Is(err, lost) || archived != nil {
					t.Fatal("lost retention result not exposed", err)
				}
				archived, err = writer.Persist(ctx, task)
			}
			if err != nil {
				t.Fatal(err)
			}
			writer.AuthorName = "Changed configuration"
			again, err := writer.Persist(ctx, task)
			if err != nil || !reflect.DeepEqual(again, archived) {
				t.Fatal("archive retry changed receipt", err)
			}
			if scenario == "conflicting charge" {
				task.Status.StageExecution.SettledCostCents = new(int64(251))
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
				if _, err := writer.Persist(ctx, task); err == nil {
					t.Fatal("archive conflict overwritten")
				}
			}
			// Archive reads require no live Task or Stage. Remove the owner completely.
			task.Finalizers = nil
			if err := api.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if scenario != "deleting owner" {
				if err := api.Delete(ctx, task); err != nil {
					t.Fatal(err)
				}
			}
			worktree, err := repo.Worktree()
			if err != nil {
				t.Fatal(err)
			}
			reopened, err := gogit.PlainOpen(worktree.Filesystem.Root())
			if err != nil {
				t.Fatal(err)
			}
			owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
			saved, record, err := ReadTaskSettlement(ctx, reopened, task.Namespace, *task.Spec.ProjectRef, owner, e.ID)
			if err != nil || !reflect.DeepEqual(saved, archived) {
				t.Fatal("archive did not survive owner deletion/reopen", err)
			}
			if *record.Execution.SettledCostCents != 250 || len(record.Ancestry) != 2 {
				t.Fatal("archive lost original charge/ancestry")
			}
			if scenario == "missing archive object" {
				if err := reopened.Storer.SetReference(plumbing.NewHashReference(taskSettlementReference(owner.UID, e.ID), plumbing.ZeroHash)); err != nil {
					t.Fatal(err)
				}
				if _, _, err := ReadTaskSettlement(ctx, reopened, task.Namespace, *task.Spec.ProjectRef, owner, e.ID); err == nil || errors.Is(err, ErrTaskSettlementMissing) {
					t.Fatal("corrupt retained archive was treated as absent", err)
				}
			}
			wrong := *task.Spec.ProjectRef
			wrong.UID = "replacement"
			if _, _, err := ReadTaskSettlement(ctx, reopened, task.Namespace, wrong, owner, e.ID); err == nil {
				t.Fatal("replacement Project read old charge")
			}
			after, err := repo.Head()
			if err != nil || after.Hash() != head.Hash() {
				t.Fatal("archive moved work branch", err)
			}
		})
	}
}
