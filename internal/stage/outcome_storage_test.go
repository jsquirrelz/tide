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
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func outcomeStorageFixture(t *testing.T) (client.Client, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput, OutcomeCheckInputWriter) {
	t.Helper()
	api, repo, _, scope, tasks := outcomeSubjectFixture(t)
	runtime, err := ReadTaskCheckExecutionInput(context.Background(), repo, tasks[0])
	if err != nil {
		t.Fatal(err)
	}
	input, err := NewOutcomeCheckInput(context.Background(), api, repo, scope, runtime.Provider, runtime.Image, runtime.Caps)
	if err != nil {
		t.Fatal(err)
	}
	writer := OutcomeCheckInputWriter{Reader: api, Repository: repo, AuthorName: "Tide outcome storage test", AuthorEmail: "outcome@example.invalid", Check: func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error { return nil }}
	return api, repo, scope, input, writer
}

func TestOutcomeInputCheckFencesGitDuringAuthorityCallback(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, repo, scope, input, writer := outcomeStorageFixture(t)
	child := input.Subject.Children[0]
	ref := taskAcceptanceReference(child.Binding.Scope.UID, child.Acceptance.ExecutionID)
	writer.Check = func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error {
		return repo.Storer.RemoveReference(ref)
	}
	if err := writer.check(ctx, scope, input); !errors.Is(err, ErrNativeReferencesChanged) {
		t.Fatal("Git evidence changed during the publication check", err)
	}
}

func TestOutcomeInputRetainsExactSnapshotAndHistoricalEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, writer := outcomeStorageFixture(t)
	before := scope.DeepCopy()
	branch, err := repo.Reference(plumbing.NewBranchReferenceName(input.Subject.Branch), false)
	if err != nil {
		t.Fatal(err)
	}
	ref, err := writer.Persist(ctx, scope, input)
	if err != nil {
		t.Fatal(err)
	}
	again, err := writer.Persist(ctx, scope, input)
	if err != nil || ref != again {
		t.Fatal("exact retry changed retained input", err)
	}
	after, err := repo.Reference(branch.Name(), false)
	if err != nil || after.Hash() != branch.Hash() {
		t.Fatal("input publication changed integration", err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil || !reflect.DeepEqual(before, scope) {
		t.Fatal("input publication changed Stage status", err)
	}
	actual, err := ReadOutcomeCheckInputArtifact(ctx, repo, input.Subject.Stage, ref)
	if err != nil || !reflect.DeepEqual(actual, input) {
		t.Fatal("exact retained input differs", err)
	}
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	scope.Status.VerificationExecution = e
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	scope.Spec.Plan.Revision++ // Mutable rescope does not discard original completion/accounting input.
	scope.Spec.Plan.Digest = strings.Repeat("e", 64)
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	actual, err = ReadOutcomeExecutionInput(ctx, repo, scope)
	if err != nil || !reflect.DeepEqual(actual, input) {
		t.Fatal("rescope blocked original historical input", err)
	}
	if _, err := writer.Persist(ctx, scope, input); err == nil {
		t.Fatal("rescope authorized fresh old-revision input")
	}
}

func TestOutcomeInputRejectsChangedProvenanceAndPublicationCuts(t *testing.T) {
	t.Parallel()
	seed, original, parent, input, base := outcomeStorageFixture(t)
	published, err := base.Persist(context.Background(), parent, input)
	if err != nil {
		t.Fatal(err)
	}
	fixture := prepareOutcomeCopies(t, seed, original, parent)
	for _, fault := range []string{"hash", "commit", "owner", "path", "execution", "indirect ref", "missing child ref", "stale version", "lost lease"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			api, repo, scope := fixture(t)
			writer, ref := base, published
			writer.Reader, writer.Repository = api, repo
			switch fault {
			case "hash":
				ref.SHA256 = strings.Repeat("f", 64)
			case "commit":
				ref.Commit = input.Subject.BaseCommit
			case "owner":
				ref.SourceUID = "foreign"
			case "path":
				ref.Path = "input.json"
			case "execution":
				ref.ExecutionID = "foreign"
			case "indirect ref":
				name := outcomeCheckInputReference(input.Subject.Stage.UID, ref.SHA256)
				if err := repo.Storer.SetReference(plumbing.NewSymbolicReference(name, plumbing.NewBranchReferenceName(input.Subject.Branch))); err != nil {
					t.Fatal(err)
				}
			case "missing child ref":
				child := input.Subject.Children[0]
				if err := repo.Storer.RemoveReference(taskAcceptanceReference(child.Binding.Scope.UID, child.Acceptance.ExecutionID)); err != nil {
					t.Fatal(err)
				}
			case "stale version":
				changed := scope.DeepCopy()
				changed.Spec.Title += " display change"
				if err := api.Update(ctx, changed); err != nil {
					t.Fatal(err)
				}
			case "lost lease":
				calls := 0
				writer.Check = func(context.Context, *gogit.Repository, *tidev1.Stage, *OutcomeCheckInput) error {
					calls++
					if calls >= 2 {
						return errors.New("original Project Lease lost")
					}
					return nil
				}
			}
			if fault == "stale version" || fault == "lost lease" {
				if _, err := writer.Persist(ctx, scope, input); err == nil {
					t.Fatal("publication passed changed authority")
				}
			} else if _, err := ReadOutcomeCheckInputArtifact(ctx, repo, input.Subject.Stage, ref); err == nil {
				t.Fatal("changed provenance supplied historical input")
			}
		})
	}
}

func TestOutcomeExecutionLostResponseLifecycleAndReplacementFence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, _, scope, input, inputWriter := outcomeStorageFixture(t)
	ref, err := inputWriter.Persist(ctx, scope, input)
	if err != nil {
		t.Fatal(err)
	}
	record, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	planner := scope.Status.PlannerExecution.DeepCopy()
	writer := &publicationTestWriter{SubResourceWriter: api.Status(), client: api}
	store := OutcomeExecutionStore{Reader: api, Status: writer, Check: func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }}
	lost := errors.New("outcome status response lost")
	writer.lost = lost
	if _, err := store.Write(ctx, scope, record); !errors.Is(err, lost) {
		t.Fatal("lost committed response hidden", err)
	}
	writer.lost = nil
	current, err := store.Write(ctx, scope, record)
	if err != nil || writer.updates != 1 {
		t.Fatal("retry rewrote exact committed intent", err)
	}
	for _, state := range []string{"Reserved", "Dispatched", "Running", "Unknown", "Settled"} {
		next := current.Status.VerificationExecution.DeepCopy()
		switch state {
		case "Reserved":
			next.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: next.RequestedAt}
		case "Dispatched":
			next.DispatchStartedAt = &next.RequestedAt
		case "Running":
			next.State, next.JobUID = plannerRunning, "independent-outcome-job"
		case "Unknown":
			next.State, next.FinishedAt = plannerUnknown, &metav1.Time{Time: next.RequestedAt.Add(time.Second)}
		case "Settled":
			next.Settled, next.SettledCostCents = true, new(int64(10))
		}
		current, err = store.Write(ctx, current, next)
		if err != nil {
			t.Fatal(state, err)
		}
	}
	if !reflect.DeepEqual(current.Status.PlannerExecution, planner) {
		t.Fatal("outcome overwrote original authoring receipt")
	}
	next, err := NewOutcomeExecution(current, ref, record.Revision, 2, metav1.NewTime(time.Unix(1002, 0)))
	if err != nil || next.ID == record.ID {
		t.Fatal("replacement identity reused", err)
	}
	if _, err := store.Write(ctx, current, next); err == nil {
		t.Fatal("replacement lost immutable predecessor charge")
	}
	store.CheckReplacement = func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error {
		return errors.New("predecessor charge conflicts")
	}
	if _, err := store.Write(ctx, current, next); err == nil {
		t.Fatal("conflicting archive authorized replacement")
	}
	// The callback is mandatory and owns archive provenance; this store-only
	// test does not claim real settlement/archive or late-Job qualification.
	store.CheckReplacement = func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }
	if _, err := store.Write(ctx, current, next); err != nil {
		t.Fatal("checked replacement failed", err)
	}
	if scope.Status.VerificationExecution != nil {
		t.Fatal("store mutated caller")
	}
}

func TestOutcomeExecutionRejectsChangedReceiptAndAuthority(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"identity", "input", "revision", "early reservation", "early running", "early charge", "counter", "missing seal", "stale version", "changed owner", "cancelled", "changed charge"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			api, _, scope, input, inputWriter := outcomeStorageFixture(t)
			ref, err := inputWriter.Persist(ctx, scope, input)
			if err != nil {
				t.Fatal(err)
			}
			record, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
			if err != nil {
				t.Fatal(err)
			}
			writer := &publicationTestWriter{SubResourceWriter: api.Status(), client: api}
			store := OutcomeExecutionStore{Reader: api, Status: writer, Check: func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }}
			next := record.DeepCopy()
			switch fault {
			case "identity":
				next.ID = "tide-stage-plan-" + strings.Repeat("a", 40)
			case "input":
				next.Input.SHA256 = strings.Repeat("f", 64)
			case "revision":
				next.Revision.PlanDigest = strings.Repeat("f", 64)
			case "early reservation":
				next.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: next.RequestedAt}
			case "early running":
				next.State, next.JobUID = plannerRunning, "job"
			case "early charge":
				next.SettledCostCents = new(int64(1))
			case "counter":
				next, err = NewOutcomeExecution(scope, ref, record.Revision, 2, record.RequestedAt)
				if err != nil {
					t.Fatal(err)
				}
			case "missing seal":
				scope.Status.AdmittedRevision = nil
				if err := api.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "stale version":
				changed := scope.DeepCopy()
				changed.Spec.Title += " display"
				if err := api.Update(ctx, changed); err != nil {
					t.Fatal(err)
				}
			case "changed owner":
				changed := scope.DeepCopy()
				changed.Spec.ProjectRef.UID = "foreign"
				if err := api.Update(ctx, changed); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "changed charge":
				current, err := store.Write(ctx, scope, record)
				if err != nil {
					t.Fatal(err)
				}
				terminal := record.DeepCopy()
				terminal.State, terminal.FinishedAt = plannerUnknown, &terminal.RequestedAt
				terminal.Settled, terminal.SettledCostCents = true, new(int64(0))
				scope, err = store.Write(ctx, current, terminal)
				if err != nil {
					t.Fatal(err)
				}
				next = terminal.DeepCopy()
				next.SettledCostCents = new(int64(1))
			}
			updates := writer.updates
			if _, err := store.Write(ctx, scope, next); err == nil || writer.updates != updates {
				t.Fatal("unsafe write changed outcome status", err)
			}
		})
	}
}

func TestOutcomeExecutionRecoveryDuringRescopeAndDeletion(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, repo, scope, input, writer := outcomeStorageFixture(t)
	ref, err := writer.Persist(ctx, scope, input)
	if err != nil {
		t.Fatal(err)
	}
	e, err := NewOutcomeExecution(scope, ref, input.Subject.Admission.Key, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	store := OutcomeExecutionStore{Reader: api, Status: api.Status(), Check: func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }}
	scope, err = store.Write(ctx, scope, e)
	if err != nil {
		t.Fatal(err)
	}
	scope.Finalizers = []string{"test.tideproject.k8s/retain"}
	scope.Spec.Plan.Revision++
	scope.Spec.Plan.Digest = strings.Repeat("f", 64)
	if err := api.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadOutcomeExecutionInput(ctx, repo, scope); err != nil {
		t.Fatal("deleting owner lost original input", err)
	}
	terminal := e.DeepCopy()
	terminal.State, terminal.FinishedAt = plannerUnknown, &terminal.RequestedAt
	scope, err = store.Write(ctx, scope, terminal)
	if err != nil {
		t.Fatal("deletion blocked original terminal receipt", err)
	}
	settled := terminal.DeepCopy()
	settled.Settled, settled.SettledCostCents = true, new(int64(0))
	scope, err = store.Write(ctx, scope, settled)
	if err != nil {
		t.Fatal("deletion blocked original charge acknowledgment", err)
	}
	next, err := NewOutcomeExecution(scope, ref, e.Revision, 2, e.RequestedAt)
	if err != nil {
		t.Fatal(err)
	}
	store.CheckReplacement = func(context.Context, *tidev1.Stage, *tidev1.StageOutcomeExecution) error { return nil }
	if _, err := store.Write(ctx, scope, next); err == nil {
		t.Fatal("deleting owner admitted replacement work")
	}
}
