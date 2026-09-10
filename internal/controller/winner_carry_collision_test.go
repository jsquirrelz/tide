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

// winner_carry_collision_test.go — Plan 57-22 DEFECT 2 controller unit
// regression
// (.planning/debug/tidepool-winner-reporter-jobname-collision-57-15-lap3.md):
// a stale reporter Job for the SAME parent Plan, spawned by an ordinary
// ancestor-planner dispatch (never the winner-carrier), must never be
// mistaken for the winner-carrier's own materialization result just
// because the two happened to compute the same name. Fake-client style
// mirrors Part A of tidepool_test.go (fakeSchemeWithAll + fake client, no
// envtest).
package controller

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// TestEnsureRungWinnerCarried_NoFalsePositiveFromCollidingReporterJob is the
// DEFECT 2 regression: ReporterJobNameFor(planUID, 0) collapses attempts 0
// and 1 to the SAME bare "tide-reporter-<planUID>" name that an ordinary
// ancestor-planner dispatch's OWN trace-only reporter Job (for the very
// same parent Plan) also uses. At HEAD, ensureRungWinnerCarried computes
// that identical colliding name for its winner-carry existence Get, finds
// the stale ancestor-planner Job already Succeeded, and returns carryDone
// without ever spawning its own materializing (--require-children)
// reporter — a false positive that silently drops the winner's real
// children. After the fix, the winner-carry Job is named off the winner
// SIBLING's own UID (WinnerCarryReporterJobNameFor), a namespace the
// collision can never reach.
func TestEnsureRungWinnerCarried_NoFalsePositiveFromCollidingReporterJob(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-collision", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name: "plan-wc-collision", Namespace: "default",
			UID: types.UID("plan-wc-collision-uid"),
		},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name: "task-wc-winner", Namespace: "default",
			UID: types.UID("winner-sib-uid"),
		},
		Spec: tideprojectv1alpha3.TaskSpec{PlanRef: plan.Name, Rung: "plan"},
	}
	reduce := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-reduce", Namespace: "default"},
	}

	// The stale collision: an ordinary ancestor-planner's own trace-only
	// reporter for the SAME parent Plan, already Succeeded, at the OLD
	// name ReporterJobNameFor(plan.UID, 0) — NOT invoked with
	// --require-children, and NOT the winner-carrier's own Job.
	oldCollidingJobName := ReporterJobNameFor(plan.UID, 0)
	staleJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: oldCollidingJobName, Namespace: "default"},
		Status: batchv1.JobStatus{
			Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}},
		},
	}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, plan, winnerSibling, reduce, staleJob).
		Build()

	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried: %v", err)
	}
	if carry == carryDone {
		t.Fatalf("carry = carryDone, want carryPending — the stale colliding Job %q (an ordinary ancestor-planner's own reporter, never the winner-carrier's) must NEVER short-circuit a real materialization", oldCollidingJobName)
	}
	if carry != carryPending {
		t.Errorf("carry = %v, want carryPending (a fresh winner-carry Job was just spawned and has not yet reached terminal)", carry)
	}

	winnerJobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	var spawned batchv1.Job
	if err := c.Get(context.Background(), types.NamespacedName{Name: winnerJobName, Namespace: "default"}, &spawned); err != nil {
		t.Fatalf("expected a winner-carry reporter Job named %q to have been created (get: %v)", winnerJobName, err)
	}
	if spawned.Name == oldCollidingJobName {
		t.Fatal("winner-carry Job must NOT reuse the colliding ordinary-planner reporter name")
	}
}
