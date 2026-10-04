package stage

import (
	"context"
	"reflect"
	"testing"

	billy "github.com/go-git/go-billy/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage"
)

type nestedInputReadCounter struct {
	storage.Storer
	fs     billy.Filesystem
	inputs map[plumbing.Hash]string
	counts map[string]int
}

func (s *nestedInputReadCounter) Filesystem() billy.Filesystem { return s.fs }

func (s *nestedInputReadCounter) EncodedObject(kind plumbing.ObjectType, hash plumbing.Hash) (plumbing.EncodedObject, error) {
	if uid := s.inputs[hash]; uid != "" {
		s.counts[uid]++
	}
	return s.Storer.EncodedObject(kind, hash)
}

// A small three-level fixture must not amplify one grandchild's input beyond
// this validation-read budget. Count calls through the original object storer,
// excluding the independent uncached final authentication pass. This measures
// repeated graph traversal rather than total filesystem I/O or elapsed time.
// Every observation still authenticates fresh evidence, even in a shared context.
func TestNestedOutcomeLimitsRepeatedNativeInputReads(t *testing.T) {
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
