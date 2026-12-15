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
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertTaskInputArtifactRecovery(t *testing.T, reader client.Reader, repo *gogit.Repository, task *tidev1.Task, input *TaskInput) {
	t.Helper()
	ctx := context.Background()
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	interrupted := errors.New("interrupted after input retention")
	fail := true
	writer := TaskInputWriter{Reader: reader, Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(ctx context.Context, current *tidev1.Task, snapshot *TaskInput) error {
		calls++
		actual, err := NewTaskInput(ctx, reader, repo, current, input.Provider, input.Image, input.Caps)
		if err != nil {
			return err
		}
		a, err := encodeTaskInput(actual)
		if err != nil {
			return err
		}
		b, err := encodeTaskInput(snapshot)
		if err != nil {
			return err
		}
		if !bytes.Equal(a, b) {
			return errors.New("current input changed")
		}
		snapshot.Provider.Params["temperature"] = "callback mutation"
		snapshot.Ancestry[0].Stage.Name = "callback mutation"
		if fail && calls == 3 {
			return interrupted
		}
		return nil
	}}
	ref, err := writer.Persist(ctx, task, input)
	if !errors.Is(err, interrupted) || ref != (tidev1.StageArtifactRef{}) {
		t.Fatal("post-retention interruption not surfaced", err)
	}
	refs, err := repo.References()
	if err != nil {
		t.Fatal(err)
	}
	var retained plumbing.Hash
	count := 0
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if strings.HasPrefix(ref.Name().String(), "refs/tide/task-inputs/") {
			count++
			retained = ref.Hash()
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("retained Task input refs = %d", count)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	reopened, err := gogit.PlainOpen(worktree.Filesystem.Root())
	if err != nil {
		t.Fatal(err)
	}
	writer.Repository = reopened
	fail = false
	for range 2 {
		ref, err = writer.Persist(ctx, task, input)
		if err != nil || ref.Commit != retained.String() {
			t.Fatal("retry did not recover retained input", ref, err)
		}
	}
	after, err := reopened.Head()
	if err != nil || after.Hash() != head.Hash() {
		t.Fatal("input publication moved work branch", err)
	}
	stored, err := ReadTaskInputArtifact(ctx, reopened, input.Task, ref)
	if err != nil || stored.Provider.Params["temperature"] != "0" {
		t.Fatal("callback mutation changed durable input", err)
	}
	if !reflect.DeepEqual(stored.Ancestry, input.Ancestry) {
		t.Fatal("retained ancestry changed across callback mutation and repository reopen")
	}
	assertTaskOutputInput(t, reopened, task, input, ref)
	assertTaskSettlementInventory(t, reopened, task, input, ref)
	assertTaskSettlementArtifact(t, reopened, task, ref)
	assertTaskReplacementArchive(t, reopened, task, input, ref)
	assertTaskInputArtifactBindings(t, reopened, input, ref)
	stale := task.DeepCopy()
	stale.ResourceVersion = "outdated"
	if _, err := writer.Persist(ctx, stale, input); err == nil {
		t.Fatal("stale Task input publication allowed")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := writer.Persist(cancelled, task, input); !errors.Is(err, context.Canceled) {
		t.Fatal("cancelled publication allowed", err)
	}
}

func assertTaskInputArtifactBindings(t *testing.T, repo *gogit.Repository, input *TaskInput, ref tidev1.StageArtifactRef) {
	t.Helper()
	for _, mutation := range []string{"hash", "source", "path", "owner", "lineage"} {
		t.Run(mutation, func(t *testing.T) {
			changed := ref
			owner := input.Task
			switch mutation {
			case "hash":
				changed.SHA256 = strings.Repeat("f", 64)
			case "source":
				changed.SourceUID = "another-task"
			case "path":
				changed.Path = "planner-input.json"
			case "owner":
				owner.Name = "another-task"
			case "lineage":
				commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
				if err != nil {
					t.Fatal(err)
				}
				commit.ParentHashes = nil
				hash, err := storeRootObject(context.Background(), repo, commit)
				if err != nil {
					t.Fatal(err)
				}
				changed.Commit = hash.String()
			}
			if _, err := ReadTaskInputArtifact(context.Background(), repo, owner, changed); err == nil {
				t.Fatal("invalid stored input accepted")
			}
		})
	}
}
