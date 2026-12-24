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
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func pendingGuardFixture(t *testing.T) (PendingAdmissionGuard, client.Client, *tidev1alpha3.Task) {
	t.Helper()
	project, parent, key := pendingObjectFixture(t, "tasks")
	desired, err := BuildPendingTask(project, parent, key, ManifestChild[TaskProposal]{ChildKey: "work", Spec: &TaskProposal{PromptPath: "work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"out/result.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	scheme := runtime.NewScheme()
	if err := tidev1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, parent).Build()
	guard := PendingAdmissionGuard{Reader: c, Namespace: project.Namespace, Project: projectScope(project), Parent: tidev1alpha3.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Key: key, ChildMode: "tasks", CheckExclusive: func(context.Context) error { return nil }}
	return guard, c, desired
}

func TestPendingAdmissionGuardDrivesChildStore(t *testing.T) {
	t.Parallel()
	guard, c, desired := pendingGuardFixture(t)
	writer := &pendingTestWriter{Client: c}
	store := PendingChildStore{Reader: c, Writer: writer, CheckPending: guard.Check}
	got, err := store.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetUID() == "" || writer.creates != 1 || desired.UID != "" {
		t.Fatal("guarded store failed to create exact pending child")
	}
	project, parent, err := guard.Read(context.Background())
	if err != nil || project == nil || parent == nil || string(parent.GetUID()) != guard.Parent.UID {
		t.Fatalf("guarded snapshots: %+v %+v %v", project, parent, err)
	}
}

func TestPendingAdmissionGuardRejectsChangedParentState(t *testing.T) {
	t.Parallel()
	for _, change := range []string{"Project UID", "parent UID", "proposal", "pending", "admitted", "ancestry"} {
		t.Run(change, func(t *testing.T) {
			t.Parallel()
			guard, c, desired := pendingGuardFixture(t)
			if change == "Project UID" {
				var project tidev1alpha3.Project
				if err := c.Get(context.Background(), client.ObjectKey{Namespace: guard.Namespace, Name: guard.Project.Name}, &project); err != nil {
					t.Fatal(err)
				}
				project.UID = "replacement"
				if err := c.Update(context.Background(), &project); err != nil {
					t.Fatal(err)
				}
			} else {
				var parent tidev1alpha3.Stage
				if err := c.Get(context.Background(), client.ObjectKey{Namespace: guard.Namespace, Name: guard.Parent.Name}, &parent); err != nil {
					t.Fatal(err)
				}
				switch change {
				case "parent UID":
					parent.UID = "replacement"
				case "proposal":
					parent.Spec.Plan.Revision++
				case "pending":
					parent.Status.PendingRevision.Key.Revision++
				case "admitted":
					parent.Status.AdmittedRevision = parent.Status.PendingRevision.DeepCopy()
				case "ancestry":
					parent.Spec.ParentRef.UID = "foreign-project"
				}
				if err := c.Update(context.Background(), &parent); err != nil {
					t.Fatal(err)
				}
			}
			if err := guard.Check(context.Background(), desired); err == nil {
				t.Fatal("changed pending admission accepted")
			}
		})
	}
}

func TestPendingAdmissionGuardRejectsWrongBatchBeforeReads(t *testing.T) {
	t.Parallel()
	guard, _, desired := pendingGuardFixture(t)
	calls := 0
	guard.CheckExclusive = func(context.Context) error { calls++; return nil }
	desired.Spec.StageRef.Revision++
	if err := guard.Check(context.Background(), desired); err == nil || calls != 0 {
		t.Fatalf("wrong batch entered guarded API reads: %v calls=%d", err, calls)
	}
}

func TestPendingAdmissionGuardRechecksExclusiveOwnership(t *testing.T) {
	t.Parallel()
	guard, _, desired := pendingGuardFixture(t)
	lost := errors.New("Project admission ownership lost")
	calls := 0
	guard.CheckExclusive = func(context.Context) error {
		calls++
		if calls == 2 {
			return lost
		}
		return nil
	}
	if err := guard.Check(context.Background(), desired); !errors.Is(err, lost) || calls != 2 {
		t.Fatalf("lost ownership ignored: %v calls=%d", err, calls)
	}
	guard.CheckExclusive = nil
	if _, _, err := guard.Read(context.Background()); err == nil {
		t.Fatal("missing serialization check accepted")
	}
}

func TestPendingAdmissionGuardSupportsProjectRoot(t *testing.T) {
	t.Parallel()
	guard, c, _ := pendingGuardFixture(t)
	var project tidev1alpha3.Project
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: guard.Namespace, Name: guard.Project.Name}, &project); err != nil {
		t.Fatal(err)
	}
	project.Status.StageRootPending = &tidev1alpha3.StageAdmissionRecord{Key: guard.Key, ChildMode: "stages"}
	if err := c.Update(context.Background(), &project); err != nil {
		t.Fatal(err)
	}
	guard.Parent, guard.ChildMode = guard.Project, "stages"
	child, err := BuildPendingStage(&project, &project, guard.Key, ManifestChild[StageProposal]{ChildKey: "root", Spec: &StageProposal{Title: "Root", Goal: "Deliver"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := guard.Check(context.Background(), child); err != nil {
		t.Fatal(err)
	}
	project.Status.StageRootAdmission = project.Status.StageRootPending.DeepCopy()
	if err := c.Update(context.Background(), &project); err != nil {
		t.Fatal(err)
	}
	if err := guard.Check(context.Background(), child); err == nil {
		t.Fatal("admitted root accepted as pending")
	}
}
