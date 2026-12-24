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
	"net/http"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/storage/memory"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type verifiedInputFixture struct {
	t       *testing.T
	ctx     context.Context
	rt      http.RoundTripper
	repo    *gogit.Repository
	task    *tidev1.Task
	project *tidev1.Project
	runs    int
	fences  int
	fenced  error
}

func newVerifiedInputFixture(t *testing.T) *verifiedInputFixture {
	t.Helper()
	repo, err := gogit.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/a", plumbing.NewHash("1111111111111111111111111111111111111111"))); err != nil {
		t.Fatal(err)
	}
	_, rt := newReadSessionAPI()
	return &verifiedInputFixture{t: t, ctx: WithReadSession(context.Background()), rt: rt, repo: repo,
		task:    &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "t", Namespace: "ns", UID: "task-uid", ResourceVersion: "1"}},
		project: &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "p", Namespace: "ns", UID: "project-uid", ResourceVersion: "1"}}}
}

type verifiedInputAnswer struct {
	Value    string
	Children []string
}

func (f *verifiedInputFixture) fence() error {
	f.fences++
	return f.fenced
}

func (f *verifiedInputFixture) verify(lane string, failure error) (*verifiedInputAnswer, error) {
	f.t.Helper()
	return ReuseVerifiedInput(f.ctx, f.repo, lane, []any{f.task, f.project}, f.fence, func() (*verifiedInputAnswer, error) {
		f.runs++
		if failure != nil {
			return nil, failure
		}
		return &verifiedInputAnswer{Value: "verified", Children: []string{"a"}}, nil
	})
}

func (f *verifiedInputFixture) expectRuns(want int, step string) {
	f.t.Helper()
	if f.runs != want {
		f.t.Fatalf("%s: full verification ran %d times, want %d", step, f.runs, want)
	}
}

// One admission's guards ask the same question several times between two
// writes. Only an identical, successful verification in the same read session,
// with the same caller objects and the same native reference catalog, answers
// a later guard; anything else verifies again in full.
func TestReuseVerifiedInputAnswersIdenticalGuardsOnce(t *testing.T) {
	t.Parallel()
	f := newVerifiedInputFixture(t)
	for n := range 3 {
		answer, err := f.verify("executor", nil)
		if err != nil || answer == nil || answer.Value != "verified" || len(answer.Children) != 1 || answer.Children[0] != "a" {
			t.Fatalf("verification = %+v, %v", answer, err)
		}
		answer.Value, answer.Children[0] = "caller mutation", "caller mutation"
		if f.fences != n {
			t.Fatalf("reused answers ran %d fences, want %d", f.fences, n)
		}
	}
	f.expectRuns(1, "identical guards")
	if _, err := f.verify("check", nil); err != nil {
		t.Fatal(err)
	}
	f.expectRuns(2, "another lane")
}

func TestReuseVerifiedInputVerifiesAgainAfterAnyChange(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		change func(*verifiedInputFixture)
	}{
		{"caller object version", func(f *verifiedInputFixture) { f.task = f.task.DeepCopy(); f.task.ResourceVersion = "2" }},
		{"caller object content", func(f *verifiedInputFixture) {
			f.project = f.project.DeepCopy()
			f.project.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
		}},
		{"native reference", func(f *verifiedInputFixture) {
			if err := f.repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/a", plumbing.NewHash("2222222222222222222222222222222222222222"))); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"new native reference", func(f *verifiedInputFixture) {
			if err := f.repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/b", plumbing.NewHash("1111111111111111111111111111111111111111"))); err != nil {
				f.t.Fatal(err)
			}
		}},
		{"session write", func(f *verifiedInputFixture) {
			sessionRequest(f.t, f.ctx, f.rt, http.MethodPatch, sessionTasks+"/t/status")
		}},
		{"unrelated session write", func(f *verifiedInputFixture) {
			sessionRequest(f.t, f.ctx, f.rt, http.MethodPost, "/apis/batch/v1/namespaces/ns/jobs")
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			f := newVerifiedInputFixture(t)
			if _, err := f.verify("executor", nil); err != nil {
				t.Fatal(err)
			}
			test.change(f)
			if _, err := f.verify("executor", nil); err != nil {
				t.Fatal(err)
			}
			f.expectRuns(2, test.name)
		})
	}
}

func TestReuseVerifiedInputNeverReusesFailureOrOutsideASession(t *testing.T) {
	t.Parallel()
	f := newVerifiedInputFixture(t)
	failure := errors.New("hold")
	for range 2 {
		if _, err := f.verify("executor", failure); !errors.Is(err, failure) {
			t.Fatalf("failure was not returned: %v", err)
		}
	}
	f.expectRuns(2, "failed verification")

	f = newVerifiedInputFixture(t)
	f.ctx = context.Background()
	for range 2 {
		if _, err := f.verify("executor", nil); err != nil {
			t.Fatal(err)
		}
	}
	f.expectRuns(2, "without a read session")
}

// A write sent while the verification ran may have changed what it read.
func TestReuseVerifiedInputDoesNotKeepAVerificationOverlappingAWrite(t *testing.T) {
	t.Parallel()
	f := newVerifiedInputFixture(t)
	verify := func() (string, error) {
		f.runs++
		sessionRequest(t, f.ctx, f.rt, http.MethodPatch, sessionTasks+"/t/status")
		return "verified", nil
	}
	for range 2 {
		if _, err := ReuseVerifiedInput(f.ctx, f.repo, "executor", []any{f.task, f.project}, f.fence, verify); err != nil {
			t.Fatal(err)
		}
	}
	f.expectRuns(2, "overlapping write")
}

// A reused answer is only as current as its API objects: a fence failure, such
// as a changed resourceVersion, is the guard's answer.
func TestReuseVerifiedInputFencesTheCallerObjects(t *testing.T) {
	t.Parallel()
	f := newVerifiedInputFixture(t)
	if _, err := f.verify("executor", nil); err != nil {
		t.Fatal(err)
	}
	f.fenced = ObservationChanged("task changed")
	if _, err := f.verify("executor", nil); !errors.Is(err, ErrObservationChanged) {
		t.Fatalf("reuse ignored a failed fence: %v", err)
	}
	f.expectRuns(1, "fenced reuse")
	if f.fences != 1 {
		t.Fatalf("fence ran %d times, want 1", f.fences)
	}
}

// A catalog that changed since the kept verification, including during the
// API fence of a reuse, is verified again in full.
func TestReuseVerifiedInputRevalidatesTheCatalogAfterItsFence(t *testing.T) {
	t.Parallel()
	f := newVerifiedInputFixture(t)
	if _, err := f.verify("executor", nil); err != nil {
		t.Fatal(err)
	}
	fence := func() error {
		return f.repo.Storer.SetReference(plumbing.NewHashReference("refs/tide/drift", plumbing.NewHash("1111111111111111111111111111111111111111")))
	}
	full := errors.New("full verification")
	_, err := ReuseVerifiedInput(f.ctx, f.repo, "executor", []any{f.task, f.project}, fence, func() (*verifiedInputAnswer, error) {
		f.runs++
		return nil, full
	})
	if !errors.Is(err, full) {
		t.Fatalf("reuse ignored a catalog change during its fence: %v", err)
	}
	f.expectRuns(2, "catalog drift")
	if _, err := f.verify("executor", nil); err != nil {
		t.Fatal(err)
	}
	f.expectRuns(3, "after a drifted reuse")
}

// An answer whose encoding loses information is never reused.
func TestReuseVerifiedInputKeepsOnlyExactAnswers(t *testing.T) {
	t.Parallel()
	type lossy struct {
		Visible string
		hidden  string
	}
	f := newVerifiedInputFixture(t)
	for range 2 {
		answer, err := ReuseVerifiedInput(f.ctx, f.repo, "executor", []any{f.task, f.project}, f.fence, func() (lossy, error) {
			f.runs++
			return lossy{Visible: "v", hidden: "h"}, nil
		})
		if err != nil || answer.hidden != "h" {
			t.Fatalf("answer = %+v, %v", answer, err)
		}
	}
	f.expectRuns(2, "lossy answer")
}
