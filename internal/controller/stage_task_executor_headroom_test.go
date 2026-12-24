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
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskExecutorHeadroom(t *testing.T, reader reservationCostReader, repo *gogit.Repository, store *budget.ReservationStore, project *tidev1.Project, task *tidev1.Task) {
	t.Helper()
	ctx := context.Background()
	input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		t.Fatal(err)
	}
	scopes := make([]*tidev1.Stage, 0, len(input.Ancestry))
	for _, ancestor := range input.Ancestry {
		scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: ancestor.Stage.Name, Namespace: task.Namespace, UID: types.UID(ancestor.Stage.UID)}, Spec: tidev1.StageSpec{ProjectRef: *task.Spec.ProjectRef, ParentRef: ancestor.Parent, Budget: &tidev1.BudgetEnvelope{AllocatedCents: 250}}}
		if ancestor.Stage.UID == task.Spec.StageRef.UID {
			scope.Spec.Plan = input.ParentPlan.DeepCopy()
		}
		if err := reader.Create(ctx, scope); err != nil {
			t.Fatal(err)
		}
		scopes = append(scopes, scope)
	}
	check := func(estimate int64, wantError bool) {
		t.Helper()
		err := budget.CheckStageTaskExecutorHeadroom(ctx, reader, repo, store, task, project, estimate)
		if (err != nil) != wantError {
			t.Fatalf("estimate %d: %v, want error %v", estimate, err, wantError)
		}
	}
	check(0, false) // Exactly 250 committed, no duplicate candidate estimate.
	check(250, true)
	for _, scope := range scopes {
		scope.Spec.Budget.AllocatedCents = 249
		if err := reader.Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		err := budget.CheckStageTaskExecutorHeadroom(ctx, reader, repo, store, task, project, 0)
		if err == nil || !strings.Contains(err.Error(), "stage "+scope.Name+" executor budget") {
			t.Fatal("ancestor ceiling did not bind", err)
		}
		scope.Spec.Budget.AllocatedCents = 250
		if err := reader.Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
	}
	task.Status.StageExecution.Reservation = nil
	if err := reader.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	check(250, false)
	check(251, true)
	check(0, true)
	check(-1, true)
	task.Status.LoopStatus.CostCents = 1
	if err := reader.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	check(250, true) // An unexplained historical cent cannot imply zero spend.

	// Archive a fully acknowledged first attempt, then admit a second. The
	// current execution no longer carries its predecessor's exact charge.
	e := task.Status.StageExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}
	e.State = "Unknown"
	e.FinishedAt = new(metav1.NewTime(time.Unix(1002, 0)))
	e.Settled = true
	e.SettledCostCents = new(int64(250))
	task.Status.LoopStatus.CostCents = 250
	if err := reader.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	if _, err := (stageadmission.TaskSettlementWriter{Reader: reader, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, task); err != nil {
		t.Fatal(err)
	}
	next, err := stageadmission.NewTaskExecution(task, e.Input, 2, metav1.NewTime(time.Unix(1003, 0)))
	if err != nil {
		t.Fatal(err)
	}
	task.Status.StageExecution = next
	if err := reader.Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	check(1, true)
	for _, scope := range scopes {
		scope.Spec.Budget.AllocatedCents = 251
		if err := reader.Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
	}
	check(1, false)
	refs, err := repo.References()
	if err != nil {
		t.Fatal(err)
	}
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), "refs/tide/task-settlements/") {
			return repo.Storer.RemoveReference(ref.Name())
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	check(1, true)
}
