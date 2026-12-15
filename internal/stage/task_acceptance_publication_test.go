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
	"strconv"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Publication uses an isolated API/Git copy of a settled executor fixture.
// Its authority callback is synthetic; this is not check-worker qualification.
func assertTaskIntegrationPublication(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskInput, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) {
	t.Helper()
	t.Run("verified checkpoint publication", func(t *testing.T) {
		api, repo := isolateTaskAcceptanceFixture(t, api, repo, input)
		ctx := context.Background()
		current := task.DeepCopy()
		if err := api.Get(ctx, client.ObjectKeyFromObject(current), current); err != nil {
			t.Fatal(err)
		}
		branchName := plumbing.NewBranchReferenceName(input.Branch)
		if err := repo.Storer.SetReference(plumbing.NewHashReference(branchName, plumbing.NewHash(integration.BaseCommit))); err != nil {
			t.Fatal(err)
		}
		writer := TaskAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskAcceptance) error { return nil }}
		publisher := TaskAcceptancePublisher{Writer: writer}
		ref, err := publisher.Ensure(ctx, current, integration, verification)
		if err != nil || ref == nil {
			t.Fatal("verified checkpoint did not reach retained acceptance", err)
		}
		branch, err := repo.Reference(branchName, false)
		if err != nil || branch.Hash().String() != integration.IntegratedCommit {
			t.Fatal("verified checkpoint did not become Project integration head", err)
		}
		if _, _, err := VerifyAcceptedTask(ctx, api, repo, current); err != nil {
			t.Fatal("published checkpoint lacks current accepted evidence", err)
		}
		again, err := publisher.Ensure(ctx, current, integration, verification)
		if err != nil || !reflect.DeepEqual(ref, again) {
			t.Fatal("publication retry changed accepted identity", err)
		}
	})
	assertTaskPublicationHolds(t, api, repo, task, input, integration, verification)
	assertTaskPublicationRecovery(t, api, repo, task, input, integration, verification)
}

type taskPublicationFixture struct {
	api          client.Client
	repo         *gogit.Repository
	task         *tidev1.Task
	publisher    TaskAcceptancePublisher
	integration  TaskIntegrationEvidence
	verification TaskVerificationEvidence
	branch       plumbing.ReferenceName
}

func newTaskPublicationFixture(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskInput, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) *taskPublicationFixture {
	t.Helper()
	api, repo = isolateTaskAcceptanceFixture(t, api, repo, input)
	current := task.DeepCopy()
	if err := api.Get(context.Background(), client.ObjectKeyFromObject(current), current); err != nil {
		t.Fatal(err)
	}
	// Each rejection case owns its slices and retained repository.
	record, err := copyTaskAcceptanceFixture(current, integration, verification)
	if err != nil {
		t.Fatal(err)
	}
	f := &taskPublicationFixture{api: api, repo: repo, task: current, integration: integration, verification: record.Verification, branch: plumbing.NewBranchReferenceName(input.Branch)}
	f.setHead(t, integration.BaseCommit)
	f.publisher.Writer = TaskAcceptanceWriter{Reader: api, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *TaskAcceptance) error { return nil }}
	return f
}

func copyTaskAcceptanceFixture(task *tidev1.Task, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) (*TaskAcceptance, error) {
	raw, err := canonicalJSON(&TaskAcceptance{Version: 1, Namespace: task.Namespace, Project: *task.Spec.ProjectRef, Task: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, Execution: *task.Status.StageExecution.DeepCopy(), Integration: integration, Verification: verification})
	if err != nil {
		return nil, err
	}
	return decodeTaskAcceptance(raw)
}

func (f *taskPublicationFixture) setHead(t *testing.T, commit string) {
	t.Helper()
	if err := f.repo.Storer.SetReference(plumbing.NewHashReference(f.branch, plumbing.NewHash(commit))); err != nil {
		t.Fatal(err)
	}
}

func (f *taskPublicationFixture) assertHead(t *testing.T, commit string) {
	t.Helper()
	actual, err := f.repo.Reference(f.branch, false)
	if err != nil || actual.Hash().String() != commit {
		t.Fatal("Project integration head changed unexpectedly", actual, err)
	}
}

func (f *taskPublicationFixture) assertMissing(t *testing.T) {
	t.Helper()
	_, _, err := ReadTaskAcceptance(context.Background(), f.repo, f.task.Namespace, *f.task.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: f.task.Name, UID: string(f.task.UID)}, f.task.Status.StageExecution.ID)
	if !errors.Is(err, ErrTaskAcceptanceMissing) {
		t.Fatal("held publication unexpectedly retained acceptance", err)
	}
}

func assertTaskPublicationHolds(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskInput, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) {
	t.Helper()
	for _, scenario := range []struct {
		name   string
		mutate func(*testing.T, *taskPublicationFixture)
	}{
		{"missing authority", func(_ *testing.T, f *taskPublicationFixture) { f.publisher.Writer.Check = nil }},
		{"invalid author", func(_ *testing.T, f *taskPublicationFixture) { f.publisher.Writer.AuthorName = "bad\nidentity" }},
		{"rejected authority", func(_ *testing.T, f *taskPublicationFixture) {
			f.publisher.Writer.Check = func(context.Context, *tidev1.Task, *TaskAcceptance) error { return errors.New("Lease lost") }
		}},
		{"failed command", func(_ *testing.T, f *taskPublicationFixture) { f.verification.Commands[0].ExitCode = 1 }},
		{"missing artifacts", func(_ *testing.T, f *taskPublicationFixture) { f.verification.Artifacts = nil }},
		{"executor reused as check", func(_ *testing.T, f *taskPublicationFixture) {
			f.verification.JobUID = f.task.Status.StageExecution.JobUID
		}},
		{"missing settlement", func(t *testing.T, f *taskPublicationFixture) {
			if err := f.repo.Storer.RemoveReference(taskSettlementReference(string(f.task.UID), f.task.Status.StageExecution.ID)); err != nil {
				t.Fatal(err)
			}
		}},
		{"Task changed in authority callback", func(t *testing.T, f *taskPublicationFixture) {
			f.publisher.Writer.Check = publicationChangeOwner(t, f, false)
		}},
		{"Project changed in authority callback", func(t *testing.T, f *taskPublicationFixture) {
			f.publisher.Writer.Check = publicationChangeOwner(t, f, true)
		}},
	} {
		t.Run("publication holds/"+scenario.name, func(t *testing.T) {
			f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
			scenario.mutate(t, f)
			if _, err := f.publisher.Ensure(context.Background(), f.task, f.integration, f.verification); err == nil {
				t.Fatal("invalid publication was admitted")
			}
			f.assertHead(t, integration.BaseCommit)
			f.assertMissing(t)
		})
	}
}

func publicationChangeOwner(t *testing.T, f *taskPublicationFixture, project bool) func(context.Context, *tidev1.Task, *TaskAcceptance) error {
	t.Helper()
	return func(ctx context.Context, _ *tidev1.Task, _ *TaskAcceptance) error {
		var obj client.Object = f.task.DeepCopy()
		if project {
			obj = &tidev1.Project{}
			obj.SetName(f.task.Spec.ProjectRef.Name)
			obj.SetNamespace(f.task.Namespace)
		}
		if err := f.api.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
			return err
		}
		obj.SetAnnotations(map[string]string{"fixture-changed": "true"})
		return f.api.Update(ctx, obj)
	}
}

func assertTaskPublicationRecovery(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskInput, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) {
	t.Helper()
	t.Run("publication recovery/lost promotion response", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		lost := errors.New("lost promotion response")
		calls := 0
		f.publisher.Writer.Check = func(context.Context, *tidev1.Task, *TaskAcceptance) error {
			calls++
			if calls == 3 {
				return lost
			}
			return nil
		}
		if _, err := f.publisher.Ensure(context.Background(), f.task, integration, verification); !errors.Is(err, lost) {
			t.Fatal("promotion interruption not observed", err)
		}
		f.assertHead(t, integration.IntegratedCommit)
		f.assertMissing(t)
		if _, _, err := VerifyAcceptedTask(context.Background(), api, f.repo, f.task); !errors.Is(err, ErrTaskAcceptanceMissing) {
			t.Fatal("promotion alone supplied accepted work", err)
		}
		if _, err := f.publisher.Ensure(context.Background(), f.task, integration, verification); err != nil {
			t.Fatal("promotion retry did not recover", err)
		}
	})
	t.Run("publication recovery/authority copies and descendant", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		descendant, _ := acceptanceCandidateFixture(t, f.repo, integration.IntegratedCommit)
		f.setHead(t, descendant)
		f.publisher.Writer.Check = func(_ context.Context, current *tidev1.Task, record *TaskAcceptance) error {
			record.Verification.Verdict = dispatch.VerdictBlocked
			current.Status.StageExecution.SettledCostCents = new(int64(999))
			return nil
		}
		if _, err := f.publisher.Ensure(context.Background(), f.task, integration, verification); err != nil {
			t.Fatal(err)
		}
		f.assertHead(t, descendant)
		_, accepted, err := VerifyAcceptedTask(context.Background(), f.api, f.repo, f.task)
		if err != nil || accepted.Verification.Verdict != dispatch.VerdictApproved || *accepted.Execution.SettledCostCents != 37 {
			t.Fatal("authority mutated retained bytes", err)
		}
	})
	for _, race := range []bool{false, true} {
		t.Run("publication recovery/changed head race="+strconv.FormatBool(race), func(t *testing.T) {
			f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
			other, _ := acceptanceCandidateFixture(t, f.repo, f.task.Status.StageExecution.Input.Commit)
			if !race {
				f.setHead(t, other)
			} else {
				calls := 0
				f.publisher.Writer.Check = func(context.Context, *tidev1.Task, *TaskAcceptance) error {
					calls++
					if calls == 2 {
						f.setHead(t, other)
					}
					return nil
				}
			}
			if _, err := f.publisher.Ensure(context.Background(), f.task, integration, verification); err == nil {
				t.Fatal("unrelated branch head was overwritten")
			}
			f.assertHead(t, other)
			f.assertMissing(t)
		})
	}
	assertTaskPublicationReceiptRecovery(t, api, repo, task, input, integration, verification)
}

func assertTaskPublicationReceiptRecovery(t *testing.T, api client.Client, repo *gogit.Repository, task *tidev1.Task, input *TaskInput, integration TaskIntegrationEvidence, verification TaskVerificationEvidence) {
	t.Helper()
	t.Run("publication holds/receipt authority changes Project", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		f.setHead(t, integration.IntegratedCommit)
		f.publisher.Writer.Check = publicationChangeOwner(t, f, true)
		if _, err := f.publisher.Writer.Persist(context.Background(), f.task, integration, verification); err == nil {
			t.Fatal("receipt authority changed Project without a final ancestry fence")
		}
		f.assertHead(t, integration.IntegratedCommit)
		f.assertMissing(t)
	})
	t.Run("publication recovery/conflicting retained receipt", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		original, err := f.publisher.Ensure(context.Background(), f.task, integration, verification)
		if err != nil {
			t.Fatal(err)
		}
		f.setHead(t, integration.BaseCommit)
		f.verification.JobUID = "another-independent-job"
		if _, err := f.publisher.Ensure(context.Background(), f.task, integration, f.verification); err == nil {
			t.Fatal("retained receipt conflict did not hold promotion")
		}
		f.assertHead(t, integration.BaseCommit)
		retained, _, err := ReadTaskAcceptance(context.Background(), f.repo, f.task.Namespace, *f.task.Spec.ProjectRef, tidev1.ScopeRef{Kind: kindTask, Name: f.task.Name, UID: string(f.task.UID)}, f.task.Status.StageExecution.ID)
		if err != nil || !reflect.DeepEqual(original, retained) {
			t.Fatal("conflict replaced original acceptance", err)
		}
	})
	t.Run("publication recovery/lost receipt response", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		lost := errors.New("lost receipt write response")
		f.publisher.Writer.Check = func(context.Context, *tidev1.Task, *TaskAcceptance) error {
			if _, err := f.repo.Reference(taskAcceptanceReference(string(f.task.UID), f.task.Status.StageExecution.ID), false); err == nil {
				return lost
			}
			return nil
		}
		original, err := f.publisher.Ensure(context.Background(), f.task, integration, verification)
		if !errors.Is(err, lost) || original == nil {
			t.Fatal("lost receipt response was not observed", err)
		}
		f.assertHead(t, integration.IntegratedCommit)
		f.publisher.Writer.Check = func(context.Context, *tidev1.Task, *TaskAcceptance) error { return nil }
		again, err := f.publisher.Ensure(context.Background(), f.task, integration, verification)
		if err != nil || !reflect.DeepEqual(original, again) {
			t.Fatal("receipt retry replaced immutable identity", err)
		}
	})
	t.Run("publication holds/cancelled context", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := f.publisher.Ensure(ctx, f.task, integration, verification); !errors.Is(err, context.Canceled) {
			t.Fatal("cancelled publication did not hold", err)
		}
		f.assertHead(t, integration.BaseCommit)
		f.assertMissing(t)
	})
	t.Run("publication holds/symbolic branch", func(t *testing.T) {
		f := newTaskPublicationFixture(t, api, repo, task, input, integration, verification)
		if err := f.repo.Storer.SetReference(plumbing.NewSymbolicReference(f.branch, "refs/heads/another-branch")); err != nil {
			t.Fatal(err)
		}
		if _, err := f.publisher.Ensure(context.Background(), f.task, integration, verification); err == nil {
			t.Fatal("symbolic Project branch admitted promotion")
		}
		actual, err := f.repo.Reference(f.branch, false)
		if err != nil || actual.Type() != plumbing.SymbolicReference {
			t.Fatal("held symbolic branch changed", err)
		}
		f.assertMissing(t)
	})
}
