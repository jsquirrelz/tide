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
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func batchFixture(t *testing.T) (PendingChildStore, *pendingTestWriter, []PendingChildIntent) {
	t.Helper()
	store, writer, first := pendingStoreFixture(t)
	second := first.DeepCopy()
	second.Name += "-second"
	second.Spec.StageRef.ChildKey = "after"
	intents := make([]PendingChildIntent, 0, 2)
	for _, desired := range []*tidev1alpha3.Task{first, second} {
		observed, err := store.Ensure(context.Background(), desired)
		if err != nil {
			t.Fatal(err)
		}
		intents = append(intents, PendingChildIntent{Pending: desired, UID: observed.GetUID()})
	}
	intents[1].Execution = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Task", Name: first.Name, UID: string(intents[0].UID)}, Revision: 7, Evidence: "accepted"}}
	return store, writer, intents
}

func TestVerifyPendingBatchRequiresFinalizedCompleteReadSet(t *testing.T) {
	t.Parallel()
	store, writer, intents := batchFixture(t)
	if got, err := store.VerifyPendingBatch(context.Background(), intents); err == nil || got != nil {
		t.Fatalf("unfinalized batch accepted: %+v %v", got, err)
	}
	child := intents[1]
	if _, err := store.FinalizeDependencies(context.Background(), child.Pending, child.UID, nil, child.Execution); err != nil {
		t.Fatal(err)
	}
	store.Writer = nil // Verification must remain read-only.
	got, err := store.VerifyPendingBatch(context.Background(), intents)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Binding.ChildKey != "after" || got[1].Binding.ChildKey != "work" || got[0].Binding.Scope.UID != string(child.UID) || got[0].ResourceVersion == "" || got[1].ResourceVersion == "" || writer.creates != 2 {
		t.Fatalf("incorrect batch read set: %+v", got)
	}
	if intents[0].Pending.GetUID() != "" || intents[1].Pending.(*tidev1alpha3.Task).Spec.ExecutionDependencies != nil {
		t.Fatal("verification mutated original intent")
	}
	if err := writer.Delete(context.Background(), child.Pending); err != nil {
		t.Fatal(err)
	}
	if got, err = store.VerifyPendingBatch(context.Background(), intents); err == nil || got != nil {
		t.Fatalf("missing child accepted: %+v %v", got, err)
	}
}

func TestVerifyPendingBatchRejectsChangedIncarnations(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"uid", "material", "owner"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			store, writer, desired, uid := dependencyFixture(t)
			var current tidev1alpha3.Task
			if err := writer.Get(context.Background(), client.ObjectKeyFromObject(desired), &current); err != nil {
				t.Fatal(err)
			}
			switch mutation {
			case "uid":
				current.UID = "replacement"
			case "material":
				current.Spec.PromptPath = "changed.json"
			case "owner":
				current.OwnerReferences[0].UID = "replacement-parent"
			}
			if err := writer.Update(context.Background(), &current); err != nil {
				t.Fatal(err)
			}
			if got, err := store.VerifyPendingBatch(context.Background(), []PendingChildIntent{{Pending: desired, UID: uid}}); err == nil || got != nil {
				t.Fatalf("changed %s accepted: %+v %v", mutation, got, err)
			}
		})
	}
}

func TestVerifyPendingBatchPreflightsIdentityAndCycles(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"parent", "revision", "project", "namespace", "duplicate UID", "duplicate key", "cycle", "task planning", "empty", "limit"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			store, _, intents := batchFixture(t)
			second := intents[1].Pending.(*tidev1alpha3.Task)
			switch mutation {
			case "parent":
				second.Spec.StageRef.UID = "foreign-parent"
			case "revision":
				second.Spec.StageRef.Revision++
			case "project":
				second.Spec.ProjectRef.UID = "foreign-project"
			case "namespace":
				second.Namespace = "foreign"
			case "duplicate UID":
				intents[1].UID = intents[0].UID
			case "duplicate key":
				second.Spec.StageRef.ChildKey = intents[0].Pending.(*tidev1alpha3.Task).Spec.StageRef.ChildKey
			case "cycle":
				intents[0].Execution = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Task", Name: second.Name, UID: string(intents[1].UID)}, Revision: 7, Evidence: "accepted"}}
			case "task planning":
				intents[1].Planning = intents[1].Execution
			case "empty":
				intents = nil
			case "limit":
				intents = make([]PendingChildIntent, 17)
			}
			guards := 0
			store.CheckPending = func(context.Context, client.Object) error { guards++; return nil }
			if got, err := store.VerifyPendingBatch(context.Background(), intents); err == nil || got != nil || guards != 0 {
				t.Fatalf("invalid batch reached reads: %+v %v guards=%d", got, err, guards)
			}
		})
	}
}

func TestVerifyPendingBatchRechecksAdmissionAfterReads(t *testing.T) {
	t.Parallel()
	store, _, desired, uid := dependencyFixture(t)
	changed := errors.New("admission lease changed")
	calls := 0
	store.CheckPending = func(context.Context, client.Object) error {
		calls++
		if calls == 2 {
			return changed
		}
		return nil
	}
	got, err := store.VerifyPendingBatch(context.Background(), []PendingChildIntent{{Pending: desired, UID: uid}})
	if got != nil || !errors.Is(err, changed) || calls != 2 {
		t.Fatalf("final admission change ignored: %+v %v calls=%d", got, err, calls)
	}
}

func TestPendingBatchStageTargetsOwnPlanRevision(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, "stages")
	desired, err := BuildPendingStage(project, parent, key, ManifestChild[StageProposal]{ChildKey: "work", Spec: &StageProposal{Title: "Work", Goal: "Deliver"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, revision := range []int64{1, 3} {
		if revision == 3 {
			desired.Spec.Plan = &tidev1alpha3.StagePlanBinding{Revision: revision}
		}
		prepared, err := preparePendingBatch([]PendingChildIntent{{Pending: desired, UID: "observed-stage"}})
		if err != nil {
			t.Fatal(err)
		}
		if prepared[0].binding.Revision != revision || desired.Spec.ParentAdmission.Revision != 7 {
			t.Fatalf("Stage own revision confused with parent: %+v", prepared)
		}
	}
}
