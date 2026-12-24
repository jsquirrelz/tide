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
	"fmt"
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

type pendingTestWriter struct {
	client.Client
	creates      int
	lostResponse error
}

func (w *pendingTestWriter) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	w.creates++
	obj.SetUID(types.UID(fmt.Sprintf("created-%d", w.creates)))
	if err := w.Client.Create(ctx, obj, opts...); err != nil {
		return err
	}
	return w.lostResponse
}

type hidePendingRead struct {
	client.Reader
	calls int
}

func (r *hidePendingRead) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	r.calls++
	if r.calls == 1 {
		return apierrors.NewNotFound(schema.GroupResource{Group: "tideproject.k8s", Resource: "tasks"}, key.Name)
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func pendingStoreFixture(t *testing.T, existing ...client.Object) (PendingChildStore, *pendingTestWriter, *tidev1alpha3.Task) {
	t.Helper()
	project, parent, key := pendingObjectFixture(t, "tasks")
	desired, err := BuildPendingTask(project, parent, key, ManifestChild[TaskProposal]{ChildKey: "work", Spec: &TaskProposal{PromptPath: "envelopes/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"out/result.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(existing...).Build()
	writer := &pendingTestWriter{Client: c}
	store := PendingChildStore{Writer: writer, Reader: c, CheckPending: func(context.Context, client.Object) error { return nil }}
	return store, writer, desired
}

func TestPendingStoreRecoversLostCreateResponse(t *testing.T) {
	t.Parallel()
	store, writer, desired := pendingStoreFixture(t)
	lost := errors.New("response lost after commit")
	writer.lostResponse = lost
	if got, err := store.Ensure(context.Background(), desired); got != nil || !errors.Is(err, lost) {
		t.Fatalf("lost response: %+v %v", got, err)
	}
	// A fresh store instance has no in-memory knowledge of the earlier attempt.
	recovered := PendingChildStore{Writer: writer, Reader: writer.Client, CheckPending: store.CheckPending}
	got, err := recovered.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetUID() != "created-1" || writer.creates != 1 || desired.UID != "" || desired.ResourceVersion != "" {
		t.Fatal("recovery duplicated or mutated the authored child")
	}
	var tasks tidev1alpha3.TaskList
	if err := writer.List(context.Background(), &tasks); err != nil {
		t.Fatal(err)
	}
	if len(tasks.Items) != 1 {
		t.Fatal("unexpected child count")
	}
}

func TestPendingStoreChecksAlreadyExistsRace(t *testing.T) {
	t.Parallel()
	_, _, desired := pendingStoreFixture(t)
	existing := desired.DeepCopy()
	existing.UID = "original-child"
	store, writer, _ := pendingStoreFixture(t, existing)
	store.Reader = &hidePendingRead{Reader: writer.Client}
	got, err := store.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetUID() != existing.UID || writer.creates != 1 {
		t.Fatal("AlreadyExists did not recover exact existing identity")
	}
}

func TestPendingStoreRejectsCollisionsWithoutWriting(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		change func(*tidev1alpha3.Task)
		// parked: the name is held by an object this parent does not control.
		parked bool
	}{
		{"owner", func(obj *tidev1alpha3.Task) { obj.OwnerReferences[0].UID = "foreign-parent" }, true},
		{"unowned", func(obj *tidev1alpha3.Task) { obj.OwnerReferences = nil }, true},
		{"Project", func(obj *tidev1alpha3.Task) { obj.Spec.ProjectRef.UID = "foreign-project" }, false},
		{"revision", func(obj *tidev1alpha3.Task) { obj.Spec.StageRef.Revision++ }, false},
		{"prompt", func(obj *tidev1alpha3.Task) { obj.Spec.PromptPath = "envelopes/unrelated.json" }, false},
		{"deleting", func(obj *tidev1alpha3.Task) {
			obj.DeletionTimestamp = new(metav1.Now())
			obj.Finalizers = []string{"test.tideproject.k8s/hold"}
		}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, _, desired := pendingStoreFixture(t)
			existing := desired.DeepCopy()
			existing.UID = "existing-child"
			tc.change(existing)
			store, writer, _ := pendingStoreFixture(t, existing)
			got, err := store.Ensure(context.Background(), desired)
			if got != nil || err == nil {
				t.Fatal("adopted unrelated child")
			}
			if writer.creates != 0 {
				t.Fatal("collision performed a write")
			}
			if tc.parked {
				owner := desired.OwnerReferences[0]
				assertPendingChildCollision(t, err, "Task "+existing.Name+" UID existing-child", "Stage "+owner.Name+" UID "+string(owner.UID))
			} else if o, ok := OutcomeOf(err); ok {
				t.Fatalf("content or lifecycle collision declared outcome %q", o.Reason)
			}
		})
	}
}

// assertPendingChildCollision requires a parked PendingChildCollision whose
// message names every given object, so an operator can find and remove it.
func assertPendingChildCollision(t *testing.T, err error, names ...string) {
	t.Helper()
	o, ok := OutcomeOf(err)
	if !ok || o.Reason != PendingChildCollisionReason || o.After != 0 {
		t.Fatalf("collision is not a parked %s outcome: %v", PendingChildCollisionReason, err)
	}
	for _, name := range names {
		if !strings.Contains(err.Error(), name) {
			t.Fatalf("collision message %q does not name %q", err.Error(), name)
		}
	}
}

func TestPendingStoreRechecksAdmissionBeforeCreate(t *testing.T) {
	t.Parallel()
	store, writer, desired := pendingStoreFixture(t)
	changed := errors.New("parent revision changed")
	checks := 0
	store.CheckPending = func(context.Context, client.Object) error {
		checks++
		if checks == 2 {
			return changed
		}
		return nil
	}
	if got, err := store.Ensure(context.Background(), desired); got != nil || !errors.Is(err, changed) {
		t.Fatalf("stale admission: %+v %v", got, err)
	}
	if writer.creates != 0 || checks != 2 {
		t.Fatal("created without immediate pending guard")
	}
	store.CheckPending = nil
	if got, err := store.Ensure(context.Background(), desired); got != nil || err == nil {
		t.Fatal("missing admission guard accepted")
	}
}

func TestPendingStorePreservesResolvedDependencies(t *testing.T) {
	t.Parallel()
	_, _, desired := pendingStoreFixture(t)
	existing := desired.DeepCopy()
	existing.UID = "existing-child"
	existing.Spec.ExecutionDependencies = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Task", Name: "other", UID: "other-uid"}, Revision: 7, Evidence: "accepted"}}
	store, writer, _ := pendingStoreFixture(t, existing)
	got, err := store.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.(*tidev1alpha3.Task).Spec.ExecutionDependencies) != 1 || writer.creates != 0 {
		t.Fatal("phase-one retry erased later dependency writes")
	}
	// This does not validate the dependency; phase two must recompute it from the
	// complete manifest and observed child bindings before any seal is published.
}

func TestPendingStorePreservesStageDisplayAndDependencyProgress(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, "stages")
	desired, err := BuildPendingStage(project, parent, key, ManifestChild[StageProposal]{ChildKey: "nested", Spec: &StageProposal{Title: "Authored title", Goal: "Verify outcome"}})
	if err != nil {
		t.Fatal(err)
	}
	existing := desired.DeepCopy()
	existing.UID = "stage-child"
	existing.Spec.Title = "Operator display title"
	existing.Spec.PlanningPrerequisites = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "other", UID: "other-uid"}, Revision: 1, Evidence: "plan"}}
	store, writer, _ := pendingStoreFixture(t, existing)
	got, err := store.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	observed := got.(*tidev1alpha3.Stage)
	if observed.Spec.Title != existing.Spec.Title || len(observed.Spec.PlanningPrerequisites) != 1 || writer.creates != 0 {
		t.Fatal("recovery erased display or dependency progress")
	}
}

func TestPendingStoreReadFailureDoesNotCreate(t *testing.T) {
	t.Parallel()
	store, writer, desired := pendingStoreFixture(t)
	cause := errors.New("authoritative read unavailable")
	store.Reader = failedAncestryReader{Reader: writer.Client, cause: cause}
	if got, err := store.Ensure(context.Background(), desired); got != nil || !errors.Is(err, cause) {
		t.Fatalf("read error lost: %+v %v", got, err)
	}
	if writer.creates != 0 {
		t.Fatal("read failure treated as absence")
	}
}
