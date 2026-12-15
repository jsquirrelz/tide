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
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type nestedInputReadCounter struct {
	storage.Storer
	fs     billy.Filesystem
	inputs map[plumbing.Hash]string
	counts map[string]int
}

type taskInputNativeChangeReader struct {
	client.Client
	repo      *gogit.Repository
	task      client.ObjectKey
	accepted  string
	reference plumbing.ReferenceName
	fired     bool
}

func (r *taskInputNativeChangeReader) Get(ctx context.Context, key client.ObjectKey, out client.Object, opts ...client.GetOption) error {
	reads, _ := ctx.Value(acceptanceReadsKey{}).(*acceptanceReads)
	if !r.fired && key == r.task && reads != nil && reads.objects[r.accepted] != nil {
		r.fired = true
		if err := r.repo.Storer.RemoveReference(r.reference); err != nil {
			return err
		}
	}
	return r.Client.Get(ctx, key, out, opts...)
}

func TestTaskInputFencesNativeReferenceAfterBaseSelection(t *testing.T) {
	t.Parallel()
	api, repo, _, stages, task := stagePrerequisiteTaskFixture(t, true)
	ref := stages[3].Status.VerificationExecution.Input
	r := &taskInputNativeChangeReader{Client: api, repo: repo, task: client.ObjectKeyFromObject(task), accepted: string(stages[1].UID), reference: outcomeCheckInputReference(string(stages[3].UID), ref.SHA256)}
	runtime := syntheticNestedRuntime()
	input, err := NewTaskInput(context.Background(), r, repo, task, runtime.Provider, runtime.Image, runtime.Caps)
	if !r.fired || err == nil || input != nil {
		t.Fatal("native prerequisite reference changed after selection but stale Task input escaped", err, r.fired)
	}
}

// A dependent Task's single read-only input observation must share native
// authentication across its accepted Stage proof and current membership read.
// Independent calls still reread the original objects; the final uncached
// authentication pass is outside this counter.
func TestTaskInputLimitsRepeatedNativeInputReads(t *testing.T) {
	t.Parallel()
	api, repo, _, stages, task := stagePrerequisiteTaskFixture(t, true)
	counter := &nestedInputReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), inputs: make(map[plumbing.Hash]string)}
	for _, scope := range stages {
		if scope.Status.VerificationExecution == nil {
			continue
		}
		ref := scope.Status.VerificationExecution.Input
		commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
		if err != nil {
			t.Fatal(err)
		}
		file, err := commit.File(ref.Path)
		if err != nil {
			t.Fatal(err)
		}
		counter.inputs[file.Hash] = string(scope.UID)
	}
	repo.Storer = counter
	ctx := context.Background()
	runtime := syntheticNestedRuntime()
	var baseline map[string]int
	for n := range 2 {
		counter.counts = make(map[string]int)
		input, err := NewTaskInput(ctx, api, repo, task, runtime.Provider, runtime.Image, runtime.Caps)
		if err != nil || input == nil {
			t.Fatal("dependent input observation failed", err)
		}
		t.Logf("observation %d retained input reads: %v", n, counter.counts)
		if len(counter.counts) < 2 {
			t.Fatal("accepted Stage and nested child input reads were not exercised")
		}
		for uid, count := range counter.counts {
			if count != 1 {
				t.Errorf("one Task input observation reread native input %s: %d times", uid, count)
			}
		}
		if n == 0 {
			baseline = counter.counts
		} else if !reflect.DeepEqual(baseline, counter.counts) {
			t.Fatal("independent observation reused prior native proof")
		}
	}
	ref := stages[3].Status.VerificationExecution.Input
	name := outcomeCheckInputReference(string(stages[3].UID), ref.SHA256)
	retained, err := repo.Reference(name, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	if input, err := NewTaskInput(ctx, api, repo, task, runtime.Provider, runtime.Image, runtime.Caps); err == nil || input != nil {
		t.Fatal("prior observation concealed missing nested input")
	}
	if err := repo.Storer.SetReference(retained); err != nil {
		t.Fatal(err)
	}
	counter.counts = make(map[string]int)
	if _, err := NewTaskInput(ctx, api, repo, task, runtime.Provider, runtime.Image, runtime.Caps); err != nil {
		t.Fatal("restored proof failed fresh observation", err)
	}
	if !reflect.DeepEqual(baseline, counter.counts) {
		t.Fatal("restored proof skipped native authentication")
	}
}

func (s *nestedInputReadCounter) Filesystem() billy.Filesystem { return s.fs }

func (s *nestedInputReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	if uid := s.inputs[hash]; uid != "" {
		s.counts[uid]++
	}
	return s.Storer.EncodedObject(kind, hash)
}

// Historical validation of one acceptance is a read-only observation. Its
// repeated settlement, output and loop proofs must share bounded object reads;
// each separate validation must authenticate the original evidence again.
func TestStageAcceptanceLimitsRepeatedNativeInputReads(t *testing.T) {
	t.Parallel()
	_, repo, _, scopes := nestedOutcomeFixture(t, true)
	scope := scopes[1]
	ctx, _ := withAcceptanceReads(context.Background())
	owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
	_, record, err := ReadStageAcceptance(ctx, repo, scope.Namespace, scope.Spec.ProjectRef, owner, scope.Status.VerificationExecution.ID)
	if err != nil {
		t.Fatal(err)
	}
	counter := &nestedInputReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), inputs: make(map[plumbing.Hash]string)}
	for _, child := range []*tidev1.Stage{scope, scopes[3]} {
		input := child.Status.VerificationExecution.Input
		commit, err := repo.CommitObject(plumbing.NewHash(input.Commit))
		if err != nil {
			t.Fatal(err)
		}
		file, err := commit.File(input.Path)
		if err != nil {
			t.Fatal(err)
		}
		counter.inputs[file.Hash] = string(child.UID)
	}
	grandchild := scopes[3]
	inputRef := grandchild.Status.VerificationExecution.Input
	repo.Storer = counter
	var baseline map[string]int
	for n := range 2 {
		counter.counts = make(map[string]int)
		if _, err := validateStageAcceptance(ctx, repo, record); err != nil {
			t.Fatal(err)
		}
		t.Logf("observation %d retained input reads: %v", n, counter.counts)
		if len(counter.counts) != 2 {
			t.Fatal("accepted parent and grandchild input proofs were not exercised")
		}
		for uid, count := range counter.counts {
			if count != 1 {
				t.Errorf("one Stage acceptance validation reread native input %s: %d times", uid, count)
			}
		}
		if n == 0 {
			baseline = counter.counts
		} else if !reflect.DeepEqual(counter.counts, baseline) {
			t.Fatal("independent validation reused previous proof")
		}
	}
	name := outcomeCheckInputReference(string(grandchild.UID), inputRef.SHA256)
	retained, err := repo.Reference(name, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	if input, err := validateStageAcceptance(ctx, repo, record); err == nil || input != nil {
		t.Fatal("previous validation concealed missing grandchild input")
	}
	if err := repo.Storer.SetReference(retained); err != nil {
		t.Fatal(err)
	}
	counter.counts = make(map[string]int)
	if _, err := validateStageAcceptance(ctx, repo, record); err != nil || !reflect.DeepEqual(counter.counts, baseline) {
		t.Fatal("restored evidence skipped fresh validation", err)
	}
}

// A small three-level fixture must not amplify one grandchild's input beyond
// this validation-read budget. Count calls through the original object storer,
// excluding the independent uncached final authentication pass. This measures
// repeated graph traversal rather than total filesystem I/O or elapsed time.
// Every observation still authenticates fresh evidence, even in a shared context.
func TestNestedOutcomeLimitsRepeatedNativeInputReads(t *testing.T) {
	t.Parallel()
	api, repo, _, scopes := nestedOutcomeFixture(t, true)
	counter := &nestedInputReadCounter{Storer: repo.Storer, fs: repo.Storer.(interface{ Filesystem() billy.Filesystem }).Filesystem(), inputs: make(map[plumbing.Hash]string)}
	for _, scope := range scopes[1:] {
		ref := scope.Status.VerificationExecution.Input
		commit, err := repo.CommitObject(plumbing.NewHash(ref.Commit))
		if err != nil {
			t.Fatal(err)
		}
		file, err := commit.File(ref.Path)
		if err != nil {
			t.Fatal(err)
		}
		counter.inputs[file.Hash] = string(scope.UID)
	}
	repo.Storer = counter
	ctx, _ := withAcceptanceReads(context.Background())
	var baseline map[string]int
	for n := range 2 {
		counter.counts = make(map[string]int)
		if _, err := ReadOutcomeSubject(ctx, api, repo, scopes[0]); err != nil {
			t.Fatal(err)
		}
		t.Logf("observation %d retained input reads: %v", n, counter.counts)
		for uid, reads := range counter.counts {
			if reads > 4 {
				t.Errorf("nested input %s exceeded validation-read budget: %d > 4", uid, reads)
			}
		}
		if n == 0 {
			baseline = counter.counts
		} else if !reflect.DeepEqual(counter.counts, baseline) {
			t.Fatal("shared context skipped fresh native validation")
		}
	}
	grandchild := scopes[3]
	ref := grandchild.Status.VerificationExecution.Input
	name := outcomeCheckInputReference(string(grandchild.UID), ref.SHA256)
	retained, err := repo.Reference(name, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.RemoveReference(name); err != nil {
		t.Fatal(err)
	}
	if subject, err := ReadOutcomeSubject(ctx, api, repo, scopes[0]); err == nil || subject != nil {
		t.Fatal("previous observation concealed missing grandchild input")
	}
	if err := repo.Storer.SetReference(retained); err != nil {
		t.Fatal(err)
	}
	counter.counts = make(map[string]int)
	if _, err := ReadOutcomeSubject(ctx, api, repo, scopes[0]); err != nil {
		t.Fatal("exact restored evidence failed fresh authentication", err)
	}
	if !reflect.DeepEqual(counter.counts, baseline) {
		t.Fatal("restored evidence reused stale proof")
	}
}
