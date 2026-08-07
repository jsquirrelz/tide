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

// Plan 62-04 Task 3 — pure Go tests for CullReconciler's watch predicate and
// child-to-project mapper: an update that does not touch spec.culled
// enqueues nothing; setting spec.culled enqueues the owning Project exactly
// once.
package controller

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/event"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// ---------- cullMarkerChangedPredicate ----------

func TestCullController_MarkerChangedPredicate_NoOpUpdate_NoEnqueue(t *testing.T) {
	pred := cullMarkerChangedPredicate()
	oldTask := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"}}
	newTask := oldTask.DeepCopy()
	newTask.Status.Phase = "Running" // unrelated field change; spec.culled untouched

	if pred.Update(event.UpdateEvent{ObjectOld: oldTask, ObjectNew: newTask}) {
		t.Error("expected an update that does not touch spec.culled to NOT match the predicate")
	}
}

func TestCullController_MarkerChangedPredicate_NilToSetCulled_Enqueues(t *testing.T) {
	pred := cullMarkerChangedPredicate()
	oldTask := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"}}
	newTask := oldTask.DeepCopy()
	newTask.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}

	if !pred.Update(event.UpdateEvent{ObjectOld: oldTask, ObjectNew: newTask}) {
		t.Error("expected a nil->set spec.culled transition to match the predicate")
	}
}

func TestCullController_MarkerChangedPredicate_AlreadySetToAlreadySet_NoEnqueue(t *testing.T) {
	pred := cullMarkerChangedPredicate()
	marker := &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	oldTask := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"},
		Spec:       tideprojectv1alpha3.TaskSpec{Culled: marker},
	}
	newTask := oldTask.DeepCopy()
	newTask.Status.Phase = "Culled" // an already-cascaded reconcile stamping status

	if pred.Update(event.UpdateEvent{ObjectOld: oldTask, ObjectNew: newTask}) {
		t.Error("expected an already-set-to-already-set spec.culled to NOT re-match the predicate")
	}
}

func TestCullController_MarkerChangedPredicate_Delete_AlwaysEnqueues(t *testing.T) {
	pred := cullMarkerChangedPredicate()
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"}}
	if !pred.Delete(event.DeleteEvent{Object: task}) {
		t.Error("expected any deletion to match the predicate")
	}
}

func TestCullController_MarkerChangedPredicate_CreateWithMarkerSet_Enqueues(t *testing.T) {
	pred := cullMarkerChangedPredicate()
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"},
		Spec:       tideprojectv1alpha3.TaskSpec{Culled: &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}},
	}
	if !pred.Create(event.CreateEvent{Object: task}) {
		t.Error("expected a Create already carrying spec.culled to match the predicate")
	}
}

func TestCullController_MarkerChangedPredicate_CreateWithoutMarker_NoEnqueue(t *testing.T) {
	pred := cullMarkerChangedPredicate()
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"}}
	if pred.Create(event.CreateEvent{Object: task}) {
		t.Error("expected an ordinary Create with no spec.culled to NOT match the predicate")
	}
}

// ---------- childToProjectMapper ----------

func TestCullController_ChildToProjectMapper_EnqueuesOwningProjectExactlyOnce(t *testing.T) {
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "t1",
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: "proj1"},
		},
	}
	reqs := childToProjectMapper(context.Background(), task)
	if len(reqs) != 1 {
		t.Fatalf("expected exactly 1 request; got %d: %v", len(reqs), reqs)
	}
	if reqs[0].Name != "proj1" || reqs[0].Namespace != "default" {
		t.Errorf("unexpected request: %+v", reqs[0])
	}
}

func TestCullController_ChildToProjectMapper_NoLabel_EnqueuesNothing(t *testing.T) {
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "t1", Namespace: "default"}}
	reqs := childToProjectMapper(context.Background(), task)
	if len(reqs) != 0 {
		t.Errorf("expected no requests for an unlabeled child; got %v", reqs)
	}
}

// ---------- cullMarkerSet ----------

func TestCullController_MarkerSet_AllFourKinds(t *testing.T) {
	marker := &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}

	if !cullMarkerSet(&tideprojectv1alpha3.Milestone{Spec: tideprojectv1alpha3.MilestoneSpec{Culled: marker}}) {
		t.Error("Milestone with Culled set: expected true")
	}
	if !cullMarkerSet(&tideprojectv1alpha3.Phase{Spec: tideprojectv1alpha3.PhaseSpec{Culled: marker}}) {
		t.Error("Phase with Culled set: expected true")
	}
	if !cullMarkerSet(&tideprojectv1alpha3.Plan{Spec: tideprojectv1alpha3.PlanSpec{Culled: marker}}) {
		t.Error("Plan with Culled set: expected true")
	}
	if !cullMarkerSet(&tideprojectv1alpha3.Task{Spec: tideprojectv1alpha3.TaskSpec{Culled: marker}}) {
		t.Error("Task with Culled set: expected true")
	}
	if cullMarkerSet(&tideprojectv1alpha3.Project{}) {
		t.Error("Project (not a watched kind): expected false")
	}
}
