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
	"math"
	"reflect"
	"testing"
	"time"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func assertTaskSettlementInventory(t *testing.T, repo *gogit.Repository, original *tidev1.Task, input *TaskInput, ref tidev1.StageArtifactRef) {
	t.Helper()
	ctx := context.Background()
	project := *original.Spec.ProjectRef
	empty, err := ReadTaskSettlementInventory(ctx, repo, original.Namespace, project, 4)
	if err != nil || len(empty.Settlements()) != 0 {
		t.Fatal("empty archive inventory", err)
	}
	names := make([]plumbing.ReferenceName, 0, 2)
	var latest *tidev1.Task
	for n, cost := range []int64{37, 250} {
		task := original.DeepCopy()
		execution, err := NewTaskExecution(task, ref, int32(100+n), metav1.NewTime(time.Unix(1000, 0)))
		if err != nil {
			t.Fatal(err)
		}
		execution.State = plannerUnknown
		execution.Reservation = &tidev1.StagePlannerReservation{Cents: 1, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
		execution.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
		execution.Settled = true
		execution.SettledCostCents = new(cost)
		task.Status.StageExecution = execution
		scheme := runtime.NewScheme()
		if err := tidev1.AddToScheme(scheme); err != nil {
			t.Fatal(err)
		}
		api := fake.NewClientBuilder().WithScheme(scheme).WithObjects(task).Build()
		if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
		if _, err := (TaskSettlementWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task); err != nil {
			t.Fatal(err)
		}
		names = append(names, taskSettlementReference(string(task.UID), execution.ID))
		latest = task.DeepCopy()
		if err := api.Delete(ctx, task); err != nil {
			t.Fatal(err)
		}
	}
	if err := empty.Check(ctx, repo); err == nil {
		t.Fatal("new archives did not invalidate prior observation")
	}
	inventory, err := ReadTaskSettlementInventory(ctx, repo, original.Namespace, project, 4)
	if err != nil || len(inventory.Settlements()) != 2 {
		t.Fatal("archive inventory lost removed owners", err)
	}
	assertTaskAcknowledgedCosts(t, repo, original, latest, input, names[1])
	for _, ancestor := range input.Ancestry {
		cost, err := inventory.ExecutorCost(ancestor.Stage)
		if err != nil || cost != 287 {
			t.Fatal("ancestor cost lost or duplicated attempts", cost, err)
		}
	}
	detached := inventory.Settlements()
	*detached[0].Execution.SettledCostCents = 999
	detached[0].Ancestry[0].Stage.UID = "mutated"
	if cost, err := inventory.ExecutorCost(input.Ancestry[0].Stage); err != nil || cost != 287 {
		t.Fatal("caller mutated inventory", err)
	}
	unrelated := tidev1.ScopeRef{Kind: kindStage, Name: "unrelated", UID: "unrelated"}
	if cost, err := inventory.ExecutorCost(unrelated); err != nil || cost != 0 {
		t.Fatal("unrelated Stage inherited charges", err)
	}
	wrong := input.Ancestry[0].Stage
	wrong.Name = "reused-name"
	if _, err := inventory.ExecutorCost(wrong); err == nil {
		t.Fatal("Stage identity mismatch accepted")
	}
	again, err := ReadTaskSettlementInventory(ctx, repo, original.Namespace, project, 4)
	if err != nil || !reflect.DeepEqual(again.Settlements(), inventory.Settlements()) {
		t.Fatal("inventory order unstable", err)
	}
	for _, scenario := range []string{"receipt limit", "invalid limit", "wrong Project", "wrong namespace", "cancelled", "alias", "symbolic", "missing object", "changed during read"} {
		t.Run("settlement inventory/"+scenario, func(t *testing.T) {
			copyRepo := *repo
			namespace, owner, limit := original.Namespace, project, 4
			workCtx := ctx
			saved, err := repo.Reference(names[0], false)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := repo.Storer.SetReference(saved); err != nil {
					t.Fatal(err)
				}
			})
			switch scenario {
			case "receipt limit":
				limit = 1
			case "invalid limit":
				limit = taskSettlementInventoryMax + 1
			case "wrong Project":
				owner.UID = "replacement"
			case "wrong namespace":
				namespace = "other"
			case "cancelled":
				var cancel context.CancelFunc
				workCtx, cancel = context.WithCancel(ctx)
				cancel()
			case "alias":
				name := plumbing.ReferenceName("refs/tide/task-settlements/alias")
				if err := repo.Storer.SetReference(plumbing.NewHashReference(name, saved.Hash())); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := repo.Storer.RemoveReference(name); err != nil {
						t.Fatal(err)
					}
				})
			case "symbolic":
				if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(names[0], plumbing.HEAD)); err != nil {
					t.Fatal(err)
				}
			case "missing object":
				if err := repo.Storer.SetReference(plumbing.NewHashReference(names[0], plumbing.ZeroHash)); err != nil {
					t.Fatal(err)
				}
			case "changed during read":
				copyRepo.Storer = &settlementInventoryRaceStore{Storer: repo.Storer, remove: names[0], t: t}
			}
			observed, err := ReadTaskSettlementInventory(workCtx, &copyRepo, namespace, owner, limit)
			if err == nil || observed != nil {
				t.Fatal("unsafe partial inventory accepted", scenario, err)
			}
		})
	}
	if err := repo.Storer.RemoveReference(names[0]); err != nil {
		t.Fatal(err)
	}
	if err := inventory.Check(ctx, repo); err == nil {
		t.Fatal("removed archive did not invalidate observation")
	}
	// Leave this shared Git fixture clean for subsequent archive fault cases.
	for _, name := range names {
		if err := repo.Storer.RemoveReference(name); err != nil {
			t.Fatal(err)
		}
	}
}

type settlementInventoryRaceStore struct {
	storage.Storer
	calls  int
	remove plumbing.ReferenceName
	t      *testing.T
}

func (s *settlementInventoryRaceStore) Filesystem() billy.Filesystem {
	s.calls++
	if s.calls == 2 {
		if err := s.RemoveReference(s.remove); err != nil {
			s.t.Fatal(err)
		}
	}
	return s.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()
}

func TestTaskSettlementCostIncompleteOrOverflow(t *testing.T) {
	t.Parallel()
	scope := tidev1.ScopeRef{Kind: kindStage, Name: "stage", UID: "stage-uid"}
	record := TaskSettlement{Ancestry: []TaskInputAncestor{{Stage: scope}}, Execution: tidev1.StageTaskExecution{SettledCostCents: new(int64(math.MaxInt64))}}
	inventory := &TaskSettlementInventory{references: map[plumbing.ReferenceName]plumbing.Hash{}, entries: []TaskSettlement{record, record}}
	if cost, err := inventory.ExecutorCost(scope); err == nil || cost != 0 {
		t.Fatal("overflow returned partial cost")
	}
	inventory.entries[1].Ancestry = nil
	if cost, err := inventory.ExecutorCost(scope); !errors.Is(err, ErrTaskSettlementAncestryUnknown) || cost != 0 {
		t.Fatal("missing historical ancestry returned partial cost", err)
	}
}
