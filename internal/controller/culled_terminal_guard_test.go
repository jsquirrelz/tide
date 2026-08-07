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

// culled_terminal_guard_test.go — regression for the Phase 62 WR-09
// succession fight the live oversight kind specs caught: Culled is a
// human-decided terminal (D-06), so a Culled Plan/Phase/Milestone must
// short-circuit reconcilePlannerDispatch exactly like Succeeded/Failed.
// Before the guard, a culled Plan whose children were all Culled re-entered
// succession, BoundaryDetected fired (WR-09: all-Culled satisfies the
// boundary), and patchPlanSucceeded re-stamped the node Succeeded —
// resurrecting a terminal the operator had already decided.
package controller

import (
	"context"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// culledChildOwnedBy returns a Culled Task owned (controller ref) by plan,
// so gates.BoundaryDetected's IsControlledBy filter matches it and the
// all-Culled boundary genuinely fires — the incident's precondition.
func culledTaskOwnedBy(plan *tideprojectv1alpha3.Plan) *tideprojectv1alpha3.Task {
	controllerTrue := true
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name: plan.Name + "-t1", Namespace: plan.Namespace, UID: types.UID("uid-" + plan.Name + "-t1"),
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: tideprojectv1alpha3.GroupVersion.String(), Kind: "Plan",
				Name: plan.Name, UID: plan.UID, Controller: &controllerTrue,
			}},
		},
		Spec:   tideprojectv1alpha3.TaskSpec{PlanRef: plan.Name},
		Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseCulled},
	}
}

func TestCulledPlanShortCircuitsPlannerDispatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "pl-culled", Namespace: "default", UID: "uid-pl-culled"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "ph"},
		Status:     tideprojectv1alpha3.PlanStatus{Phase: tideprojectv1alpha3.LevelPhaseCulled},
	}
	task := culledTaskOwnedBy(plan)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan, task).
		WithIndex(&tideprojectv1alpha3.Task{}, taskPlanRefIndexKey, func(obj client.Object) []string {
			return []string{obj.(*tideprojectv1alpha3.Task).Spec.PlanRef}
		}).
		WithStatusSubresource(&tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Task{}).Build()

	r := &PlanReconciler{Client: c, Scheme: s}
	_, handled, err := r.reconcilePlannerDispatch(context.Background(), plan)
	if err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}
	// handled=true suppresses reconcileWaveMaterialization — the succession
	// path whose BoundaryDetected (all-Culled satisfies, WR-09) would
	// otherwise re-stamp the culled Plan Succeeded.
	if !handled {
		t.Fatal("Culled plan did not short-circuit reconcilePlannerDispatch; succession can re-stamp it Succeeded (WR-09 fight)")
	}

	var got tideprojectv1alpha3.Plan
	if gerr := c.Get(context.Background(), client.ObjectKeyFromObject(plan), &got); gerr != nil {
		t.Fatalf("get plan: %v", gerr)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Fatalf("Culled plan phase mutated to %q; want Culled (terminal, D-06)", got.Status.Phase)
	}
}

func TestCulledPhaseShortCircuitsPlannerDispatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ph := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "ph-culled", Namespace: "default", UID: "uid-ph-culled"},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: "ms"},
		Status:     tideprojectv1alpha3.PhaseStatus{Phase: tideprojectv1alpha3.LevelPhaseCulled},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph).
		WithStatusSubresource(&tideprojectv1alpha3.Phase{}).Build()

	r := &PhaseReconciler{Client: c, Scheme: s}
	if _, err := r.reconcilePlannerDispatch(context.Background(), ph); err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}

	var got tideprojectv1alpha3.Phase
	if gerr := c.Get(context.Background(), client.ObjectKeyFromObject(ph), &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Fatalf("Culled phase mutated to %q; want Culled (terminal, D-06)", got.Status.Phase)
	}
}

func TestCulledMilestoneShortCircuitsPlannerDispatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "ms-culled", Namespace: "default", UID: "uid-ms-culled"},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: "proj"},
		Status:     tideprojectv1alpha3.MilestoneStatus{Phase: tideprojectv1alpha3.LevelPhaseCulled},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).
		WithStatusSubresource(&tideprojectv1alpha3.Milestone{}).Build()

	r := &MilestoneReconciler{Client: c, Scheme: s}
	if _, err := r.reconcilePlannerDispatch(context.Background(), ms); err != nil {
		t.Fatalf("reconcilePlannerDispatch: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if gerr := c.Get(context.Background(), client.ObjectKeyFromObject(ms), &got); gerr != nil {
		t.Fatalf("get milestone: %v", gerr)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Fatalf("Culled milestone mutated to %q; want Culled (terminal, D-06)", got.Status.Phase)
	}
}
