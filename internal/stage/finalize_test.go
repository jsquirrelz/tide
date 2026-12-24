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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type dependencyTestWriter struct {
	client.Client
	updates      int
	lostResponse error
	raceMetadata bool
}

func (w *dependencyTestWriter) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	w.updates++
	if w.raceMetadata {
		w.raceMetadata = false
		concurrent := obj.DeepCopyObject().(client.Object)
		if err := w.Get(ctx, client.ObjectKeyFromObject(obj), concurrent); err != nil {
			return err
		}
		concurrent.SetAnnotations(map[string]string{"concurrent": "preserved"})
		if err := w.Client.Update(ctx, concurrent); err != nil {
			return err
		}
	}
	if err := w.Client.Update(ctx, obj, opts...); err != nil {
		return err
	}
	return w.lostResponse
}

func dependencyFixture(t *testing.T) (PendingChildStore, *dependencyTestWriter, *tidev1alpha3.Task, types.UID) {
	t.Helper()
	store, creator, desired := pendingStoreFixture(t)
	observed, err := store.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	writer := &dependencyTestWriter{Client: creator.Client}
	store.Writer = writer
	return store, writer, desired, observed.GetUID()
}

func dependencyRef(name string) tidev1alpha3.StagePrerequisite {
	return tidev1alpha3.StagePrerequisite{Target: tidev1alpha3.ScopeRef{Kind: "Task", Name: name, UID: name + "-uid"}, Revision: 7, Evidence: "accepted"}
}

func TestFinalizePendingDependenciesIsIdempotent(t *testing.T) {
	t.Parallel()
	store, writer, desired, uid := dependencyFixture(t)
	refs := []tidev1alpha3.StagePrerequisite{dependencyRef("z"), dependencyRef("a")}
	got, err := store.FinalizeDependencies(context.Background(), desired, uid, nil, refs)
	if err != nil {
		t.Fatal(err)
	}
	task := got.(*tidev1alpha3.Task)
	if len(task.Spec.ExecutionDependencies) != 2 || task.Spec.ExecutionDependencies[0].Target.Name != "a" || refs[0].Target.Name != "z" || len(desired.Spec.ExecutionDependencies) != 0 {
		t.Fatal("dependency finalization changed authored input or failed normalization")
	}
	if _, err = store.FinalizeDependencies(context.Background(), desired, uid, nil, refs); err != nil {
		t.Fatal(err)
	}
	if writer.updates != 1 {
		t.Fatalf("unchanged retry wrote %d times", writer.updates)
	}
}

func TestFinalizePendingDependenciesRecoversLostResponse(t *testing.T) {
	t.Parallel()
	store, writer, desired, uid := dependencyFixture(t)
	lost := errors.New("update response lost")
	writer.lostResponse = lost
	refs := []tidev1alpha3.StagePrerequisite{dependencyRef("other")}
	if got, err := store.FinalizeDependencies(context.Background(), desired, uid, nil, refs); got != nil || !errors.Is(err, lost) {
		t.Fatalf("lost update response: %+v %v", got, err)
	}
	recovered := PendingChildStore{Writer: writer, Reader: writer.Client, CheckPending: store.CheckPending}
	got, err := recovered.FinalizeDependencies(context.Background(), desired, uid, nil, refs)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetUID() != uid || writer.updates != 1 {
		t.Fatal("restart duplicated a committed dependency update")
	}
}

func TestFinalizePendingDependenciesFencesConcurrentChanges(t *testing.T) {
	t.Parallel()
	store, writer, desired, uid := dependencyFixture(t)
	writer.raceMetadata = true
	refs := []tidev1alpha3.StagePrerequisite{dependencyRef("other")}
	if got, err := store.FinalizeDependencies(context.Background(), desired, uid, nil, refs); got != nil || !apierrors.IsConflict(err) {
		t.Fatalf("expected resourceVersion conflict: %+v %v", got, err)
	}
	if writer.updates != 1 {
		t.Fatal("conflict retried stale intent automatically")
	}
	got, err := store.FinalizeDependencies(context.Background(), desired, uid, nil, refs)
	if err != nil {
		t.Fatal(err)
	}
	if got.GetAnnotations()["concurrent"] != "preserved" || writer.updates != 2 {
		t.Fatal("retry lost concurrent metadata")
	}
}

func TestFinalizePendingDependenciesRejectsReplacement(t *testing.T) {
	t.Parallel()
	store, writer, desired, uid := dependencyFixture(t)
	var old tidev1alpha3.Task
	if err := writer.Get(context.Background(), client.ObjectKeyFromObject(desired), &old); err != nil {
		t.Fatal(err)
	}
	if err := writer.Delete(context.Background(), &old); err != nil {
		t.Fatal(err)
	}
	replacement := desired.DeepCopy()
	replacement.UID = "replacement-child"
	if err := writer.Create(context.Background(), replacement); err != nil {
		t.Fatal(err)
	}
	if got, err := store.FinalizeDependencies(context.Background(), desired, uid, nil, []tidev1alpha3.StagePrerequisite{dependencyRef("other")}); got != nil || err == nil {
		t.Fatal("adopted a replacement child")
	}
	if writer.updates != 0 {
		t.Fatal("wrote replacement child")
	}
}

func TestFinalizePendingDependenciesChecksAdmissionBeforeWrite(t *testing.T) {
	t.Parallel()
	store, writer, desired, uid := dependencyFixture(t)
	changed := errors.New("pending revision changed")
	checks := 0
	store.CheckPending = func(context.Context, client.Object) error {
		checks++
		if checks == 2 {
			return changed
		}
		return nil
	}
	if got, err := store.FinalizeDependencies(context.Background(), desired, uid, nil, []tidev1alpha3.StagePrerequisite{dependencyRef("other")}); got != nil || !errors.Is(err, changed) {
		t.Fatalf("ignored admission change: %+v %v", got, err)
	}
	if writer.updates != 0 || checks != 2 {
		t.Fatal("wrote after admission changed")
	}
}

func TestFinalizePendingDependenciesRejectsInvalidReferences(t *testing.T) {
	t.Parallel()
	for _, which := range []string{"self", "duplicate", "planning on Task", "plan execution", "missing observed UID"} {
		t.Run(which, func(t *testing.T) {
			t.Parallel()
			store, writer, desired, uid := dependencyFixture(t)
			refs := []tidev1alpha3.StagePrerequisite{dependencyRef("other")}
			var planning []tidev1alpha3.StagePrerequisite
			switch which {
			case "self":
				refs[0].Target.UID = string(uid)
			case "duplicate":
				refs = append(refs, refs[0])
			case "planning on Task":
				planning = refs
				refs = nil
			case "plan execution":
				refs[0].Evidence = "plan"
			case "missing observed UID":
				uid = ""
			}
			if got, err := store.FinalizeDependencies(context.Background(), desired, uid, planning, refs); got != nil || err == nil {
				t.Fatal("accepted invalid dependency finalization")
			}
			if writer.updates != 0 {
				t.Fatal("invalid references caused writes")
			}
		})
	}
}

func TestFinalizeStageKeepsPlanningAndExecutionSeparate(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, "stages")
	desired, err := BuildPendingStage(project, parent, key, ManifestChild[StageProposal]{ChildKey: "nested", Spec: &StageProposal{Title: "Outcome", Goal: "Verify result"}})
	if err != nil {
		t.Fatal(err)
	}
	store, creator, _ := pendingStoreFixture(t)
	observed, err := store.Ensure(context.Background(), desired)
	if err != nil {
		t.Fatal(err)
	}
	writer := &dependencyTestWriter{Client: creator.Client}
	store.Writer = writer
	target := tidev1alpha3.ScopeRef{Kind: "Stage", Name: "other", UID: "other-stage-uid"}
	planning := []tidev1alpha3.StagePrerequisite{{Target: target, Revision: 3, Evidence: "plan"}}
	execution := []tidev1alpha3.StagePrerequisite{{Target: target, Revision: 3, Evidence: "accepted"}}
	got, err := store.FinalizeDependencies(context.Background(), desired, observed.GetUID(), planning, execution)
	if err != nil {
		t.Fatal(err)
	}
	stage := got.(*tidev1alpha3.Stage)
	if len(stage.Spec.PlanningPrerequisites) != 1 || stage.Spec.PlanningPrerequisites[0].Evidence != "plan" || len(stage.Spec.ExecutionDependencies) != 1 || stage.Spec.ExecutionDependencies[0].Evidence != "accepted" {
		t.Fatal("planning and execution prerequisites collapsed")
	}
	if _, err := store.FinalizeDependencies(context.Background(), desired, observed.GetUID(), planning, execution); err != nil {
		t.Fatal(err)
	}
	if writer.updates != 1 {
		t.Fatal("Stage dependency retry was not idempotent")
	}
}
