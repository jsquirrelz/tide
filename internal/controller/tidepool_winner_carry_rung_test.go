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

// tidepool_winner_carry_rung_test.go — Plan 57.1-01 (MIG-04/SYS-02):
// generalizes ensureRungWinnerCarried's parent resolver beyond the
// plan-only case Plan 57-19 shipped. Fake-client harness mirrors
// winner_carry_collision_test.go exactly (fakeSchemeWithAll,
// TaskReconcilerDeps{ReporterImage:...}, a direct
// r.ensureRungWinnerCarried(ctx, winner, reduce, project) call) — no
// envtest, no real reporter binary. Covers the happy path per new rung
// (phase/milestone/project) plus one fail-closed case per broken hop.
package controller

import (
	"context"
	"slices"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestEnsureRungWinnerCarried_PhaseRung(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-phase", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	targetPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase-wc-target", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: "milestone-wc-unused"},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan-wc-host", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: targetPhase.Name},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-phase-winner", Namespace: "default", UID: types.UID("phase-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: hostPlan.Name, Rung: "phase"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-phase-reduce", Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, targetPhase, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried: %v", err)
	}
	if carry != carryPending {
		t.Fatalf("carry = %v, want carryPending (a fresh winner-carry Job was just spawned)", carry)
	}

	var job batchv1.Job
	jobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	if err := c.Get(context.Background(), types.NamespacedName{Name: jobName, Namespace: "default"}, &job); err != nil {
		t.Fatalf("expected winner-carry reporter Job %q to have been created: %v", jobName, err)
	}
	args := job.Spec.Template.Spec.Containers[0].Args
	assertContainsArg(t, args, "--parent-kind=Phase")
	assertContainsArg(t, args, "--parent-name="+targetPhase.Name)
}

func TestEnsureRungWinnerCarried_MilestoneRung(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-milestone", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	targetMilestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "milestone-wc-target", Namespace: "default"},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
	}
	hostPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase-wc-host", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: targetMilestone.Name},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan-wc-host-ms", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: hostPhase.Name},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-milestone-winner", Namespace: "default", UID: types.UID("milestone-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: hostPlan.Name, Rung: "milestone"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-milestone-reduce", Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, hostPhase, targetMilestone, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried: %v", err)
	}
	if carry != carryPending {
		t.Fatalf("carry = %v, want carryPending (a fresh winner-carry Job was just spawned)", carry)
	}

	var job batchv1.Job
	jobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	if err := c.Get(context.Background(), types.NamespacedName{Name: jobName, Namespace: "default"}, &job); err != nil {
		t.Fatalf("expected winner-carry reporter Job %q to have been created: %v", jobName, err)
	}
	args := job.Spec.Template.Spec.Containers[0].Args
	assertContainsArg(t, args, "--parent-kind=Milestone")
	assertContainsArg(t, args, "--parent-name="+targetMilestone.Name)
}

// TestEnsureRungWinnerCarried_ProjectRung asserts the project rung resolves
// with ZERO Plan/Phase/Milestone objects seeded beyond the Project function
// parameter itself — the walk must not attempt a single client.Get for this
// rung.
func TestEnsureRungWinnerCarried_ProjectRung(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-project", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-project-winner", Namespace: "default", UID: types.UID("project-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{Rung: "project"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-project-reduce", Namespace: "default"}}

	// Deliberately no Plan/Phase/Milestone object in the fake client — the
	// project rung must resolve without ever attempting to fetch one.
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried: %v", err)
	}
	if carry != carryPending {
		t.Fatalf("carry = %v, want carryPending (a fresh winner-carry Job was just spawned)", carry)
	}

	var job batchv1.Job
	jobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	if err := c.Get(context.Background(), types.NamespacedName{Name: jobName, Namespace: "default"}, &job); err != nil {
		t.Fatalf("expected winner-carry reporter Job %q to have been created: %v", jobName, err)
	}
	args := job.Spec.Template.Spec.Containers[0].Args
	assertContainsArg(t, args, "--parent-kind=Project")
	assertContainsArg(t, args, "--parent-name="+project.Name)
}

func TestEnsureRungWinnerCarried_PhaseRung_MissingHostPlan(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-phase-missing", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	// hostPlan is deliberately NOT seeded.
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-phase-missing-winner", Namespace: "default", UID: types.UID("phase-missing-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: "plan-wc-does-not-exist", Rung: "phase"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-phase-missing-reduce", Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err == nil {
		t.Fatal("ensureRungWinnerCarried: want a non-nil error for a missing hosting Plan, got nil")
	}
	if carry == carryDone {
		t.Fatalf("carry = carryDone, want carryFailedEmpty or carryPending — a missing hosting Plan must never resolve as a successful carry")
	}
}

func TestEnsureRungWinnerCarried_PhaseRung_EmptyPhaseRef(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-phase-empty", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	// hostPlan exists but its PhaseRef is empty — a broken hop, not a
	// missing object.
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan-wc-empty-phaseref", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: ""},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-phase-empty-winner", Namespace: "default", UID: types.UID("phase-empty-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: hostPlan.Name, Rung: "phase"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-phase-empty-reduce", Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err == nil {
		t.Fatal("ensureRungWinnerCarried: want a non-nil error naming the empty phaseRef, got nil")
	}
	if carry != carryFailedEmpty {
		t.Fatalf("carry = %v, want carryFailedEmpty — an empty intermediate ref is a structural break, never a transient one", carry)
	}
}

func TestEnsureRungWinnerCarried_MilestoneRung_EmptyMilestoneRef(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-milestone-empty", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	// The walked Phase exists but its MilestoneRef is empty — a broken hop
	// one level deeper than the phase-rung's own empty-ref case.
	hostPhase := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "phase-wc-empty-msref", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: ""},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan-wc-empty-msref-host", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: hostPhase.Name},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-milestone-empty-winner", Namespace: "default", UID: types.UID("milestone-empty-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: hostPlan.Name, Rung: "milestone"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-milestone-empty-reduce", Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, hostPhase, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err == nil {
		t.Fatal("ensureRungWinnerCarried: want a non-nil error naming the empty milestoneRef, got nil")
	}
	if carry != carryFailedEmpty {
		t.Fatalf("carry = %v, want carryFailedEmpty — an empty intermediate ref is a structural break, never a transient one", carry)
	}
}

// TestEnsureRungWinnerCarried_TaskRung is the Phase 60 Pattern-2 RED-first
// proof: a Rung=="task" winner must return carryViaBranch (nil error)
// WITHOUT ever calling resolveRungWinnerParent — no reporter Job gets
// created, and deliberately zero Plan/Phase/Milestone objects are seeded
// beyond the winner/reduce/project trio, so any accidental fall-through
// into resolveRungWinnerParent's walk would surface as a Get error instead
// of silently passing. carryViaBranch is semantically correct for an
// executor winner (SC2): it commits real work, so its product IS its
// branch — D-03's separate "throwaway, never integrates" exclusion lives
// in succeededTaskBranches, not here.
func TestEnsureRungWinnerCarried_TaskRung(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-task", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-task-winner", Namespace: "default", UID: types.UID("task-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: "plan-wc-task-host", Rung: "task"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-task-reduce", Namespace: "default"}}

	// Deliberately no Plan/Phase/Milestone object in the fake client — a
	// task-rung winner must resolve via the early-return, never attempting
	// resolveRungWinnerParent's hierarchy walk.
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried: %v", err)
	}
	if carry != carryViaBranch {
		t.Fatalf("carry = %v, want carryViaBranch (a task-rung winner's product is its branch, SC2)", carry)
	}

	// No winner-carry reporter Job should ever have been created for the
	// task rung — carryViaBranch means the branch itself is the product,
	// not a materialization Job.
	var job batchv1.Job
	jobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: jobName, Namespace: "default"}, &job); getErr == nil {
		t.Fatalf("expected no winner-carry reporter Job for the task rung, but found %q", jobName)
	}
}

// TestEnsureRungWinnerCarried_UnknownRung_FailsClosed proves the Pattern-2
// fix does not weaken resolveRungWinnerParent's fail-closed default: an
// unrecognized rung value still falls through to the default case and
// returns carryFailedEmpty with a non-nil error — the fix adds ONLY the
// "task" early-return, no permissive fallback.
func TestEnsureRungWinnerCarried_UnknownRung_FailsClosed(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-bogus", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-bogus-winner", Namespace: "default", UID: types.UID("bogus-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: "plan-wc-bogus-host", Rung: "bogus"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-bogus-reduce", Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, winnerSibling, reduce).
		Build()
	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err == nil {
		t.Fatal("ensureRungWinnerCarried: want a non-nil error for an unrecognized rung value, got nil")
	}
	if carry != carryFailedEmpty {
		t.Fatalf("carry = %v, want carryFailedEmpty — an unrecognized rung must fail closed, never a permissive default", carry)
	}
}

// TestEnsureRungWinnerCarried_TTLGCdCarrier_DoesNotReopenGate is the Plan
// 61-19 (61-VERIFICATION.md gap 3) durable-marker proof: once a winner
// sibling's materializing carrier reporter Job has been observed Succeeded,
// a subsequent TTL-GC of that Job (reporter_jobspec.go
// TTLSecondsAfterFinished: 300) never re-opens the carry gate — the durable
// TidepoolWinnerCarriedUID marker on the reduce short-circuits the
// name-only Get before a second materializing reporter is ever spawned. A
// THIRD leg proves the marker also survives a re-created carrier's
// transient failure: a round that already carried must never be flipped to
// carryFailedEmpty.
func TestEnsureRungWinnerCarried_TTLGCdCarrier_DoesNotReopenGate(t *testing.T) {
	s := fakeSchemeWithAll(t)

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-wc-ttlgc", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
	hostPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan-wc-ttlgc-host", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase-wc-ttlgc"},
	}
	winnerSibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "task-wc-ttlgc-winner", Namespace: "default", UID: types.UID("wc-ttlgc-winner-uid")},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: hostPlan.Name, Rung: "plan"},
	}
	reduce := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "task-wc-ttlgc-reduce", Namespace: "default"}}

	carrierJobName := WinnerCarryReporterJobNameFor(winnerSibling.UID)
	carrierJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: carrierJobName, Namespace: "default"}}

	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, hostPlan, winnerSibling, reduce, carrierJob).
		WithStatusSubresource(winnerSibling, reduce, project, carrierJob).
		Build()
	markJobComplete(t, c, carrierJobName)

	r := &TaskReconciler{Client: c, Scheme: s, Deps: TaskReconcilerDeps{ReporterImage: "ghcr.io/example/tide-reporter:test"}}

	carry, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, reduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried (1st): %v", err)
	}
	if carry != carryDone {
		t.Fatalf("ensureRungWinnerCarried (1st) = %v, want carryDone", carry)
	}

	// TTL-GC: the carrier Job is deleted out from under the reduce.
	if err := c.Delete(context.Background(), carrierJob); err != nil {
		t.Fatalf("delete carrier job (simulating TTL-GC): %v", err)
	}

	var gotReduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce); err != nil {
		t.Fatalf("get reduce: %v", err)
	}

	carry2, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, &gotReduce, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried (2nd, post-TTL-GC): %v", err)
	}
	if carry2 != carryDone {
		t.Errorf("ensureRungWinnerCarried (2nd, post-TTL-GC) = %v, want carryDone — the durable marker must close the gate for good", carry2)
	}
	var reCreated batchv1.Job
	if getErr := c.Get(context.Background(), types.NamespacedName{Name: carrierJobName, Namespace: "default"}, &reCreated); getErr == nil {
		t.Errorf("a winner-carry reporter Job %q was re-Created after TTL-GC — want zero re-staging once the marker is durable", carrierJobName)
	}

	// Third leg: a FAILED replacement Job under the SAME name must never
	// flip an already-carried round to carryFailedEmpty.
	failedReplacement := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: carrierJobName, Namespace: "default"}}
	if err := c.Create(context.Background(), failedReplacement); err != nil {
		t.Fatalf("create failed replacement carrier job: %v", err)
	}
	markJobFailed(t, c, carrierJobName)

	var gotReduce2 tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: reduce.Name, Namespace: "default"}, &gotReduce2); err != nil {
		t.Fatalf("get reduce (2nd): %v", err)
	}
	carry3, err := r.ensureRungWinnerCarried(context.Background(), winnerSibling, &gotReduce2, project)
	if err != nil {
		t.Fatalf("ensureRungWinnerCarried (3rd, failed replacement): %v", err)
	}
	if carry3 != carryDone {
		t.Errorf("ensureRungWinnerCarried (3rd, failed replacement) = %v, want carryDone — a round that already carried must never be failed by a re-created carrier's transient failure", carry3)
	}
}

// assertContainsArg fails the test if want is not present in args.
func assertContainsArg(t *testing.T, args []string, want string) {
	t.Helper()
	if !slices.Contains(args, want) {
		t.Fatalf("job args %v: want to contain %q", args, want)
	}
}
