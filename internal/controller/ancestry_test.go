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

package controller

import (
	"context"
	"testing"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func ancestryScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	scheme := runtime.NewScheme()
	if err := tide.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	return scheme
}

func ancestryOwnerRef(kind, name string, uid types.UID) metav1.OwnerReference {
	return metav1.OwnerReference{
		APIVersion: tide.GroupVersion.String(),
		Kind:       kind,
		Name:       name,
		UID:        uid,
	}
}

// A deleted-and-recreated ancestor keeps its name but never its UID. The
// ownerRef pins the original identity; a walk that Gets by name and skips
// the UID comparison hands every downstream decision (gates, budget, git
// push target) to the imposter. 260910-jvl open finding: historical Project
// attribution under mutable ancestor references.
func TestOwnerChainWalkRefusesRecreatedAncestor(t *testing.T) {
	for _, scenario := range []string{"direct_project", "intermediate_plan"} {
		t.Run(scenario, func(t *testing.T) {
			scheme := ancestryScheme(t)
			imposter := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "imposter-project-uid"}}
			objects := []client.Object{imposter}
			task := &tide.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "test", UID: "task-uid"}}
			switch scenario {
			case "direct_project":
				task.OwnerReferences = []metav1.OwnerReference{ancestryOwnerRef("Project", "project", "original-project-uid")}
			case "intermediate_plan":
				// The Plan hop itself was recreated: the Task's ownerRef pins the
				// original Plan UID, the API object carries a new one whose own
				// chain leads to the imposter Project.
				plan := &tide.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "test", UID: "imposter-plan-uid",
					OwnerReferences: []metav1.OwnerReference{ancestryOwnerRef("Project", "project", imposter.UID)}}}
				objects = append(objects, plan)
				task.OwnerReferences = []metav1.OwnerReference{ancestryOwnerRef("Plan", "plan", "original-plan-uid")}
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			r := &TaskReconciler{Client: c}

			got, err := r.walkOwnerChainToProject(context.Background(), task)
			if err != nil {
				t.Fatal(err)
			}
			if got != nil {
				t.Fatalf("walk resolved a recreated ancestor as the original: got Project UID %s", got.UID)
			}
		})
	}
}

// The task-level fast path resolves the Project by NAME label alone. With
// the project-uid anchor present (same key the dispatch Jobs carry), a
// name-matching Project with a different UID must be refused, not returned.
func TestTaskResolveProjectRefusesImposterByUIDLabel(t *testing.T) {
	scheme := ancestryScheme(t)
	imposter := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "imposter-project-uid"}}
	task := &tide.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "test", UID: "task-uid",
		Labels: map[string]string{owner.LabelProject: "project", owner.LabelProjectUID: "original-project-uid"}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(imposter, task).Build()
	r := &TaskReconciler{Client: c}

	got, err := r.resolveProject(context.Background(), task)
	if err == nil || got != nil {
		t.Fatalf("label fast path resolved an imposter Project: got=%v err=%v", got, err)
	}
}

// The planner-level name walks (Phase→Milestone→Project and the Plan/
// Milestone equivalents) must refuse a resolved Project whose UID
// contradicts the child's own project-uid anchor.
func TestLevelResolversRefuseImposterProject(t *testing.T) {
	scheme := ancestryScheme(t)
	build := func() (client.Client, *tide.Project) {
		imposter := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "imposter-project-uid"}}
		ms := &tide.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "test", UID: "milestone-uid"}, Spec: tide.MilestoneSpec{ProjectRef: "project"}}
		ph := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "test", UID: "phase-uid"}, Spec: tide.PhaseSpec{MilestoneRef: "milestone"}}
		c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(imposter, ms, ph).Build()
		return c, imposter
	}
	anchored := map[string]string{owner.LabelProjectUID: "original-project-uid"}

	t.Run("phase", func(t *testing.T) {
		c, _ := build()
		ph := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "test", UID: "phase-uid", Labels: anchored},
			Spec: tide.PhaseSpec{MilestoneRef: "milestone"}}
		r := &PhaseReconciler{Client: c}
		if got := r.resolveProject(context.Background(), ph); got != nil {
			t.Fatalf("phase resolver returned an imposter Project: UID %s", got.UID)
		}
	})
	t.Run("plan", func(t *testing.T) {
		c, _ := build()
		plan := &tide.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan", Namespace: "test", UID: "plan-uid", Labels: anchored},
			Spec: tide.PlanSpec{PhaseRef: "phase"}}
		r := &PlanReconciler{Client: c}
		if got := r.resolveProjectForPlan(context.Background(), plan); got != nil {
			t.Fatalf("plan resolver returned an imposter Project: UID %s", got.UID)
		}
	})
	t.Run("milestone", func(t *testing.T) {
		c, _ := build()
		ms := &tide.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "test", UID: "milestone-uid", Labels: anchored},
			Spec: tide.MilestoneSpec{ProjectRef: "project"}}
		r := &MilestoneReconciler{Client: c}
		if got := r.resolveProject(context.Background(), ms); got != nil {
			t.Fatalf("milestone resolver returned an imposter Project: UID %s", got.UID)
		}
	})
}

// The anchor must keep resolving the ORIGINAL project — the fence refuses
// imposters, never the true parent.
func TestLevelResolversAcceptMatchingAnchor(t *testing.T) {
	scheme := ancestryScheme(t)
	p := &tide.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "original-project-uid"}}
	ms := &tide.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone", Namespace: "test", UID: "milestone-uid"}, Spec: tide.MilestoneSpec{ProjectRef: "project"}}
	ph := &tide.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase", Namespace: "test", UID: "phase-uid",
		Labels: map[string]string{owner.LabelProjectUID: "original-project-uid"}},
		Spec: tide.PhaseSpec{MilestoneRef: "milestone"}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(p, ms, ph).Build()
	r := &PhaseReconciler{Client: c}
	got := r.resolveProject(context.Background(), ph)
	if got == nil || got.UID != p.UID {
		t.Fatalf("fence must not refuse the original Project: got %v", got)
	}
}

func TestStampProjectUIDLabel(t *testing.T) {
	obj := &tide.Task{}
	owner.StampProjectUIDLabel(obj, "project-uid")
	if obj.Labels[owner.LabelProjectUID] != "project-uid" {
		t.Fatalf("missing stamped anchor: %+v", obj.Labels)
	}
	owner.StampProjectUIDLabel(obj, "")
	if obj.Labels[owner.LabelProjectUID] != "project-uid" {
		t.Fatal("empty UID must be a no-op, not an erase")
	}
}
