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

// A VerifyHalt is a distinct halt class (ESC-03): it never touches
// Project.Status.Phase and never touches a sibling Task's phase.
package controller

import (
	"context"
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// TestVerifyHalt_DistinctClass_LeavesSiblingPhaseUntouched proves
// ESC-03: stamping VerifyHalt never reinterprets Failed wave semantics.
// setVerifyHaltIfNeeded only ever patches the Project's Conditions — it never
// touches Project.Status.Phase and never touches any Task object.
func TestVerifyHalt_DistinctClass_LeavesSiblingPhaseUntouched(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-esc03", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	sibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "sibling-task", Namespace: "default"},
		Status:     tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhasePending},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, sibling).
		WithStatusSubresource(&tideprojectv1alpha3.Project{}, &tideprojectv1alpha3.Task{}).
		Build()

	if err := setVerifyHaltIfNeeded(context.Background(), c, project, time.Time{}); err != nil {
		t.Fatalf("setVerifyHaltIfNeeded: %v", err)
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "proj-esc03"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if !checkVerifyHalt(&gotProject) {
		t.Fatal("expected VerifyHalt=True to be stamped")
	}
	if gotProject.Status.Phase != "" {
		t.Errorf("Project.Status.Phase = %q; want untouched", gotProject.Status.Phase)
	}

	var gotSibling tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "sibling-task"}, &gotSibling); err != nil {
		t.Fatalf("get sibling task: %v", err)
	}
	if gotSibling.Status.Phase != tideprojectv1alpha3.LevelPhasePending {
		t.Errorf("wave-sibling Task.Status.Phase = %q; want untouched %q — a VerifyHalt stamp must never reach a sibling Task",
			gotSibling.Status.Phase, tideprojectv1alpha3.LevelPhasePending)
	}
}
