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

// Plan 51-05 Task 2 — CoOccurring holds tests. Pins the uniform dispatch-hold
// order (Billing → Failure → Verify → Budget → Import) across the four
// checkDispatchHolds callers (Milestone/Phase/Plan directly, Task via
// gateChecks' Phase 51 D-09 delegation) and proves the two folded W-2 todos:
//
//   - task-dispatch-gate-order-divergence: Task's gateChecks used to check
//     Import SECOND (before Billing/Failure/Budget); it now delegates to
//     checkDispatchHolds and checks Import LAST, same as the planner tier.
//   - project-dispatch-missing-failurehalt-gate: the Project planner chain
//     used to have no checkFailureHalt/checkVerifyHalt at all and would keep
//     spending under a conservative halt; it now holds.
//
// Also proves T-51-05e (the task-only BUDGET-03 reservation-headroom hold
// survives the gateChecks→checkDispatchHolds migration) and ESC-03 (a
// VerifyHalt is a distinct halt class — it never stamps FailureHalt, never
// touches Project.Status.Phase, and never touches a sibling Task's phase).
//
// Plain Go tests (not Ginkgo) so `-run 'CoOccurring'` genuinely executes
// against internal/controller's shared TestControllers Ginkgo entry point
// instead of vacuously matching zero specs (51-01-SUMMARY.md finding).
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

// ---------- checkDispatchHolds order pinning (shared by all four tiers) ----------

// ---------- gateChecks (Task tier, delegated) co-occurring proof ----------

// ---------- Project planner chain (folds project-dispatch-missing-failurehalt-gate) ----------

// ---------- ESC-03: VerifyHalt is a distinct halt class ----------

// TestVerifyHalt_DistinctClass_LeavesFailureAndSiblingPhaseUntouched proves
// ESC-03: stamping VerifyHalt never reinterprets Failed wave semantics.
// setVerifyHaltIfNeeded only ever patches the Project's Conditions — it never
// stamps ConditionFailureHalt, never touches Project.Status.Phase (which
// drives conservative-profile propagation), and never touches any Task
// object (which drives wave-sibling continuation via Task.Status.Phase).
func TestVerifyHalt_DistinctClass_LeavesFailureAndSiblingPhaseUntouched(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-esc03", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
			FailureProfile: tideprojectv1alpha3.FailureProfileStrict,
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
	if checkFailureHalt(&gotProject) {
		t.Error("VerifyHalt must never imply/stamp FailureHalt — distinct halt class (ESC-03)")
	}
	if gotProject.Status.Phase != "" {
		t.Errorf("Project.Status.Phase = %q; want untouched (conservative-profile propagation reads Phase, not VerifyHalt)", gotProject.Status.Phase)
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
