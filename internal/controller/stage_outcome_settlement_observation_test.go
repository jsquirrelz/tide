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

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type outcomeSettlementObservationCounter struct {
	*outcomeDispatchObservationCounter
	onObject func(plumbing.Hash) error
}

func (s *outcomeSettlementObservationCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	if s.onObject != nil {
		if err := s.onObject(hash); err != nil {
			return nil, err
		}
	}
	return s.outcomeDispatchObservationCounter.EncodedObject(kind, hash)
}

// The synthetic API fixture retains a real Git filesystem and an acknowledged
// unstarted zero settlement. This tests historical read proof, not dispatch or
// publication authority. All financial and status observations must stay exact.
func TestStageOutcomeCompletionSettlementReadObservation(t *testing.T) {
	t.Parallel()
	r, scope, project, _ := stageOutcomeJobFixture(t)
	ctx := context.Background()
	if err := r.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	r.OutcomeDispatchEnabled = false
	if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if e := scope.Status.VerificationExecution; e == nil || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != 0 || e.DispatchStartedAt != nil {
		t.Fatal("fixture must retain acknowledged original unstarted zero charge")
	}
	originalScope, originalProject := scope.DeepCopy(), project.DeepCopy()
	reserved := r.Deps.Reservations.TotalReservedForProject(project)
	repo, err := r.stageRepository(scope)
	if err != nil {
		t.Fatal(err)
	}
	disk, ok := repo.Storer.(interface{ Filesystem() billy.Filesystem })
	if !ok {
		t.Fatal("fixture must retain independent filesystem authority")
	}
	ref, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, repo, scope)
	if err != nil {
		t.Fatal(err)
	}
	counter := &outcomeSettlementObservationCounter{outcomeDispatchObservationCounter: &outcomeDispatchObservationCounter{Storer: repo.Storer, fs: disk.Filesystem(), reads: make(map[plumbing.Hash]int)}}
	observed := *repo
	observed.Storer = counter
	input := plumbing.NewHash(scope.Status.VerificationExecution.Input.Commit)
	for n := range 2 {
		before := counter.reads[input]
		if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, &observed, scope); err != nil {
			t.Fatal(err)
		}
		reads := counter.reads[input] - before
		t.Logf("settlement observation %d: initial original-input commit reads=%d", n+1, reads)
		if reads != 1 {
			t.Fatalf("one historical settlement observation must share input proof; got %d reads", reads)
		}
	}
	// Change an unrelated catalog reference after input authentication, while
	// reading the archive. Separate inner observations could each accept a
	// different catalog; one complete read must reject the change before return.
	boundary := plumbing.ReferenceName("refs/tide/observation/outcome-settlement-boundary")
	before := counter.reads[input]
	fired := false
	counter.onObject = func(hash plumbing.Hash) error {
		if hash == plumbing.NewHash(ref.Commit) && !fired && counter.reads[input] > before {
			fired = true
			return repo.Storer.SetReference(plumbing.NewHashReference(boundary, input))
		}
		return nil
	}
	_, _, err = stageadmission.ReadOutcomeExecutionSettlement(ctx, &observed, scope)
	counter.onObject = nil
	if removeErr := repo.Storer.RemoveReference(boundary); removeErr != nil {
		t.Fatal(removeErr)
	}
	if !fired || !errors.Is(err, stageadmission.ErrNativeReferencesChanged) {
		t.Fatalf("complete settlement read must reject post-input catalog change: fired=%v err=%v", fired, err)
	}
	if _, _, err := stageadmission.ReadOutcomeExecutionSettlement(ctx, &observed, scope); err != nil {
		t.Fatalf("later observation must obtain fresh proof: %v", err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if err := r.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(scope, originalScope) || !reflect.DeepEqual(project, originalProject) || r.Deps.Reservations.TotalReservedForProject(project) != reserved {
		t.Fatal("historical observation changed status or financial authority")
	}
}
