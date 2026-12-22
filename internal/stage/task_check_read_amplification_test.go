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
	"reflect"
	"testing"

	billy "github.com/go-git/go-billy/v5"
	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// A historical check input reconstructs its executor from input, output and
// settlement. Count repeated object reads, excluding final uncached filesystem
// authentication, and require independent calls to authenticate afresh.
func TestTaskCheckInputLimitsRepeatedNativeInputReads(t *testing.T) {
	t.Parallel()
	_, repo, _, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	ref := task.Status.StageCheckExecution.Input
	owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	counter := &nestedInputReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), inputs: make(map[plumbing.Hash]string)}
	for label, input := range map[string]tidev1.StageArtifactRef{"check": ref, "executor": task.Status.StageExecution.Input} {
		commit, err := repo.CommitObject(plumbing.NewHash(input.Commit))
		if err != nil {
			t.Fatal(err)
		}
		file, err := commit.File(input.Path)
		if err != nil {
			t.Fatal(err)
		}
		counter.inputs[file.Hash] = label
	}
	repo.Storer = counter
	ctx := context.Background()
	var baseline map[string]int
	for n := range 2 {
		counter.counts = make(map[string]int)
		input, err := ReadTaskCheckInputArtifact(ctx, repo, owner, ref)
		if err != nil || input == nil {
			t.Fatal("historical check input failed", err)
		}
		t.Logf("observation %d input reads: %v", n, counter.counts)
		if counter.counts["check"] != 1 || counter.counts["executor"] != 1 {
			t.Errorf("historical check input repeated original object reads: %v", counter.counts)
		}
		if n == 0 {
			baseline = counter.counts
		} else if !reflect.DeepEqual(baseline, counter.counts) {
			t.Fatal("independent read reused previous proof")
		}
	}
	name := taskCheckInputReference(owner.UID, ref.SHA256)
	retained, err := repo.Reference(name, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	if input, err := ReadTaskCheckInputArtifact(ctx, repo, owner, ref); err == nil || input != nil {
		t.Fatal("previous read concealed missing check input")
	}
	if err := repo.Storer.SetReference(retained); err != nil {
		t.Fatal(err)
	}
	counter.counts = make(map[string]int)
	if _, err := ReadTaskCheckInputArtifact(ctx, repo, owner, ref); err != nil || !reflect.DeepEqual(baseline, counter.counts) {
		t.Fatal("restored evidence skipped fresh authentication", err)
	}
}

type taskCheckInputChangeStorer struct {
	storage.Storer
	fs        billy.Filesystem
	trigger   plumbing.Hash
	reference plumbing.ReferenceName
	fired     bool
}

func (s *taskCheckInputChangeStorer) Filesystem() billy.Filesystem { return s.fs }

func (s *taskCheckInputChangeStorer) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	obj, err := s.Storer.EncodedObject(kind, hash)
	if err == nil && hash == s.trigger && !s.fired {
		s.fired = true
		err = s.RemoveReference(s.reference)
	}
	return obj, err
}

func TestTaskCheckInputFencesReferenceDuringExecutorValidation(t *testing.T) {
	t.Parallel()
	_, repo, _, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	ref := task.Status.StageCheckExecution.Input
	commit, err := repo.CommitObject(plumbing.NewHash(task.Status.StageExecution.Input.Commit))
	if err != nil {
		t.Fatal(err)
	}
	file, err := commit.File(task.Status.StageExecution.Input.Path)
	if err != nil {
		t.Fatal(err)
	}
	changer := &taskCheckInputChangeStorer{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), trigger: file.Hash, reference: taskCheckInputReference(string(task.UID), ref.SHA256)}
	repo.Storer = changer
	input, err := ReadTaskCheckInputArtifact(context.Background(), repo, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, ref)
	if !changer.fired || err == nil || input != nil {
		t.Fatal("check input reference disappeared during executor validation but proof escaped", changer.fired, err)
	}
}

// Complete historical input reads in one synchronous observation should reuse
// their authenticated subtree, while returning independent mutable values.
func TestTaskCheckInputReusesProofWithinObservation(t *testing.T) {
	t.Parallel()
	_, repo, _, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	ref := task.Status.StageCheckExecution.Input
	owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	for range 2 {
		_, err := ObserveNativeRead(context.Background(), repo, func(view *gogit.Repository) (bool, error) {
			counter := &nativeAcceptanceReadCounter{Storer: view.Storer, state: view.Storer.(interface{ nativeObjectObservation() *nativeObservation }).nativeObjectObservation(), fs: view.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem()}
			counted := *view
			counted.Storer = counter
			first, err := ReadTaskCheckInputArtifact(context.Background(), &counted, owner, ref)
			if err != nil {
				return false, err
			}
			raw, err := encodeTaskCheckInput(first)
			if err != nil {
				return false, err
			}
			original, err := DecodeTaskCheckInput(raw)
			if err != nil {
				return false, err
			}
			first.Executor.JobUID = "caller mutation"
			first.Executor.Reservation.Cents++
			first.Subject.Prompt = "caller mutation"
			first.Subject.Spec.StageRef.UID = "caller mutation"
			first.Subject.Ancestry[0].Stage.UID = "caller mutation"
			initial := counter.reads
			second, err := ReadTaskCheckInputArtifact(context.Background(), &counted, owner, ref)
			if err != nil {
				return false, err
			}
			t.Logf("first traversal %d; repeated traversal %d", initial, counter.reads-initial)
			if initial == 0 || counter.reads != initial {
				t.Error("one observation repeated authenticated executor traversal")
			}
			if !reflect.DeepEqual(second, original) {
				t.Fatal("returned input aliases authenticated proof")
			}
			cancelled, cancel := context.WithCancel(context.Background())
			cancel()
			if input, err := ReadTaskCheckInputArtifact(cancelled, &counted, owner, ref); err == nil || input != nil {
				t.Fatal("cancelled caller reused historical proof")
			}
			return true, nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Production settlement validation makes several complete input reads. It must
// retain their observation across the entire historical proof, even when the
// caller has not supplied an outer native observation.
func TestTaskCheckSettlementLimitsRepeatedNativeInputReads(t *testing.T) {
	t.Parallel()
	_, repo, project, _, tasks := outcomeSubjectFixture(t)
	task := tasks[0]
	owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	counter := &nestedInputReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), inputs: make(map[plumbing.Hash]string)}
	for label, input := range map[string]tidev1.StageArtifactRef{"check": task.Status.StageCheckExecution.Input, "executor": task.Status.StageExecution.Input} {
		commit, err := repo.CommitObject(plumbing.NewHash(input.Commit))
		if err != nil {
			t.Fatal(err)
		}
		file, err := commit.File(input.Path)
		if err != nil {
			t.Fatal(err)
		}
		counter.inputs[file.Hash] = label
	}
	repo.Storer = counter
	for n := range 2 {
		counter.counts = make(map[string]int)
		_, record, err := ReadTaskCheckSettlement(context.Background(), repo, task.Namespace, projectScope(project), owner, task.Status.StageCheckExecution.ID)
		if err != nil || record == nil {
			t.Fatal("historical settlement read failed", err)
		}
		t.Logf("observation %d settlement input reads: %v", n, counter.counts)
		if counter.counts["check"] != 1 || counter.counts["executor"] != 1 {
			t.Errorf("one settlement validation repeated authenticated input reads: %v", counter.counts)
		}
	}
}
