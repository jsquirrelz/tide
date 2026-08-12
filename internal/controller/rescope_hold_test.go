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

// Plan 62-08 Tasks 1-2 — pure Go tests (fake controller-runtime client, no
// envtest/Ginkgo — mirrors billing_halt_test.go's/cull_cascade_test.go's
// conventions) for checkRescopeHold, rescopeForcesApprovalPark, and
// reconcileRescope's hold/kill/stamp/push/dispatch-clear sequence, plus the
// unconditional descent-gate park override.
package controller

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
)

// ---------- fixture builders ----------

func newRescopeProject(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID("uid-" + name)},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git"},
	}
}

func newRescopeMilestone(name, projectRef string) *tideprojectv1alpha3.Milestone {
	return &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID("uid-" + name)},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectRef},
		Status:     tideprojectv1alpha3.MilestoneStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
}

// newRescopePhase builds a genuinely planner-materialized Phase (Status.Phase
// reached Succeeded through normal reconciliation, so PhaseReporterSpawnedUID
// is set too — plan 63-10's collectStageEnvelopes fix requires both before
// staging a level's planning artifact; this file's rescope/cull scenarios
// all model ordinary planner-decomposed levels, never the hand-authored
// edge case).
func newRescopePhase(name, msRef string) *tideprojectv1alpha3.Phase {
	uid := "uid-" + name
	return &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(uid)},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msRef},
		Status: tideprojectv1alpha3.PhaseStatus{
			Phase:                   tideprojectv1alpha3.LevelPhaseSucceeded,
			PhaseReporterSpawnedUID: uid,
		},
	}
}

// newRescopePlan mirrors newRescopePhase's reporter-spawned-marker discipline.
func newRescopePlan(name, phaseRef string) *tideprojectv1alpha3.Plan {
	uid := "uid-" + name
	return &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(uid)},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phaseRef},
		Status: tideprojectv1alpha3.PlanStatus{
			Phase:                  tideprojectv1alpha3.LevelPhaseSucceeded,
			PlanReporterSpawnedUID: uid,
		},
	}
}

func newRescopeTask(name, planRef string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "default", UID: types.UID("uid-" + name),
			Labels: map[string]string{owner.LabelProject: "proj"},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
		},
	}
}

// newRescopeFakeClient reuses cull_cascade_test.go's newCullFakeClient
// (same TIDE-type scheme + status-subresource registration this package's
// tests already share).
func newRescopeFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	return newCullFakeClient(t, objs...)
}

// activeJob returns a batchv1.Job with Status.Active=1, owned by owner, so
// killSubtreeJobs' Active>0 guard (cull_cascade.go) treats it as in-flight.
func activeJob(name string, ownerObj client.Object, project *tideprojectv1alpha3.Project) *batchv1.Job {
	controllerTrue := true
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name: name, Namespace: "default",
			Labels: map[string]string{"tideproject.k8s/project": project.Name},
			OwnerReferences: []metav1.OwnerReference{{
				APIVersion: "tideproject.k8s/v1alpha3",
				Kind:       ownerKind(ownerObj),
				Name:       ownerObj.GetName(),
				UID:        ownerObj.GetUID(),
				Controller: &controllerTrue,
			}},
		},
		Status: batchv1.JobStatus{Active: 1},
	}
}

func ownerKind(obj client.Object) string {
	switch obj.(type) {
	case *tideprojectv1alpha3.Milestone:
		return "Milestone"
	case *tideprojectv1alpha3.Phase:
		return "Phase"
	case *tideprojectv1alpha3.Plan:
		return "Plan"
	case *tideprojectv1alpha3.Task:
		return "Task"
	case *tideprojectv1alpha3.Project:
		return "Project"
	default:
		return ""
	}
}

// ---------- checkRescopeHold ----------

func TestCheckRescopeHold_FalseForNilNode(t *testing.T) {
	if checkRescopeHold(nil) {
		t.Error("expected checkRescopeHold=false for nil node")
	}
}

func TestCheckRescopeHold_FalseForNonRescopableKind(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}
	if checkRescopeHold(task) {
		t.Error("expected checkRescopeHold=false for a Task (D-05: not rescopable)")
	}
}

func TestCheckRescopeHold_TrueWhenConditionPresent(t *testing.T) {
	ph := newRescopePhase("ph", "ms")
	meta.SetStatusCondition(&ph.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionRescopeHold, Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonRescopeInProgress, LastTransitionTime: metav1.Now(),
	})
	if !checkRescopeHold(ph) {
		t.Error("expected checkRescopeHold=true when ConditionRescopeHold=True")
	}
}

// ---------- rescopeForcesApprovalPark ----------

func TestRescopeForcesApprovalPark_NoMarker_False(t *testing.T) {
	ph := newRescopePhase("ph", "ms")
	if rescopeForcesApprovalPark(ph) {
		t.Error("expected false with no Spec.Rescope marker")
	}
}

func TestRescopeForcesApprovalPark_PendingRevision_True(t *testing.T) {
	ph := newRescopePhase("ph", "ms")
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	if !rescopeForcesApprovalPark(ph) {
		t.Error("expected true: Revision(1) > RescopeSupersededRevision(0)")
	}
}

func TestRescopeForcesApprovalPark_AlreadySuperseded_False(t *testing.T) {
	ph := newRescopePhase("ph", "ms")
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	ph.Status.RescopeSupersededRevision = 1
	if rescopeForcesApprovalPark(ph) {
		t.Error("expected false: Revision(1) not > RescopeSupersededRevision(1)")
	}
}

func TestRescopeForcesApprovalPark_NoRegressionOnOrdinaryLevel(t *testing.T) {
	// An auto-profile level with NO pending rescope must not be forced to
	// park — no regression for ordinary runs (Task 2 behavior).
	ph := newRescopePhase("ph", "ms")
	if rescopeForcesApprovalPark(ph) {
		t.Error("expected false for an ordinary Phase carrying no rescope marker")
	}
}

// ---------- reconcileRescope ----------

func TestReconcileRescope_NilMarker_NoOp(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := newRescopePhase("ph", "ms")
	c := newRescopeFakeClient(t, project, ph)

	held, _, err := reconcileRescope(ctx, c, nil, project, ph, "phase", PlannerReconcilerDeps{}, "")
	if err != nil {
		t.Fatalf("reconcileRescope: %v", err)
	}
	if held {
		t.Error("expected held=false with no Spec.Rescope marker")
	}
}

func TestReconcileRescope_StampsHoldAndLabelsDirectChildrenOnly(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ms := newRescopeMilestone("ms", "proj")
	ms.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}

	ph := newRescopePhase("ph1", "ms")
	pl := newRescopePlan("pl1", "ph1")
	task := newRescopeTask("t1", "pl1")

	c := newRescopeFakeClient(t, project, ms, ph, pl, task)

	held, res, err := reconcileRescope(ctx, c, nil, project, ms, "milestone", PlannerReconcilerDeps{}, "")
	if err != nil {
		t.Fatalf("reconcileRescope: %v", err)
	}
	if !held {
		t.Error("expected held=true while actively processing a not-yet-applied revision")
	}
	if res.RequeueAfter == 0 {
		t.Errorf("expected a requeue (RequeueAfter > 0), got %+v", res)
	}

	var gotMs tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(ms), &gotMs); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	if !meta.IsStatusConditionTrue(gotMs.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("expected ConditionRescopeHold=True on the rescoped Milestone")
	}
	if gotMs.Status.RescopeAppliedRevision != 1 {
		t.Errorf("RescopeAppliedRevision = %d; want 1", gotMs.Status.RescopeAppliedRevision)
	}
	if gotMs.Status.Phase != "" {
		t.Errorf("Status.Phase = %q; want empty (cleared for re-dispatch)", gotMs.Status.Phase)
	}

	// Direct child (Phase) is labeled superseded.
	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &gotPh); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if gotPh.Labels[owner.LabelSupersededByRescope] != "1" {
		t.Errorf("phase LabelSupersededByRescope = %q; want %q", gotPh.Labels[owner.LabelSupersededByRescope], "1")
	}

	// Grandchild (Plan) is NOT directly labeled — only DIRECT children get
	// the supersede label (D-62-08b); it stays reachable via the ownership
	// subtree kill, not the label.
	var gotPl tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(pl), &gotPl); err != nil {
		t.Fatalf("get plan: %v", err)
	}
	if _, has := gotPl.Labels[owner.LabelSupersededByRescope]; has {
		t.Error("expected the Plan (grandchild) to NOT carry LabelSupersededByRescope — only direct children are stamped")
	}
}

func TestReconcileRescope_SiblingUntouched(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	msA := newRescopeMilestone("ms-a", "proj")
	msA.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	msB := newRescopeMilestone("ms-b", "proj") // sibling — untouched

	phA := newRescopePhase("ph-a", "ms-a")
	phB := newRescopePhase("ph-b", "ms-b")

	jobA := activeJob("job-a", phA, project)
	jobB := activeJob("job-b", phB, project)

	c := newRescopeFakeClient(t, project, msA, msB, phA, phB, jobA, jobB)

	if _, _, err := reconcileRescope(ctx, c, nil, project, msA, "milestone", PlannerReconcilerDeps{}, ""); err != nil {
		t.Fatalf("reconcileRescope: %v", err)
	}

	// Sibling Milestone untouched.
	var gotMsB tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(msB), &gotMsB); err != nil {
		t.Fatalf("get ms-b: %v", err)
	}
	if meta.IsStatusConditionTrue(gotMsB.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("sibling Milestone must not carry ConditionRescopeHold")
	}

	// Sibling's child Phase not labeled.
	var gotPhB tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(phB), &gotPhB); err != nil {
		t.Fatalf("get ph-b: %v", err)
	}
	if _, has := gotPhB.Labels[owner.LabelSupersededByRescope]; has {
		t.Error("sibling's child Phase must not be labeled superseded")
	}

	// Sibling's in-flight Job survives; the rescoped Milestone's own subtree Job is killed.
	var gotJobB batchv1.Job
	if err := c.Get(ctx, client.ObjectKeyFromObject(jobB), &gotJobB); err != nil {
		t.Errorf("sibling's Job must survive the cascade: %v", err)
	}
	var gotJobA batchv1.Job
	getErr := c.Get(ctx, client.ObjectKeyFromObject(jobA), &gotJobA)
	if getErr == nil && gotJobA.DeletionTimestamp.IsZero() {
		t.Error("the rescoped Milestone's own subtree Job should be deleted (or carry a deletion timestamp)")
	}
}

func TestReconcileRescope_SecondReconcileIsNoOp(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := newRescopePhase("ph", "ms")
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	pl := newRescopePlan("pl", "ph")

	c := newRescopeFakeClient(t, project, ph, pl)

	held1, _, err := reconcileRescope(ctx, c, nil, project, ph, "phase", PlannerReconcilerDeps{}, "")
	if err != nil {
		t.Fatalf("first reconcileRescope: %v", err)
	}
	if !held1 {
		t.Fatal("expected held=true on the first (active) pass")
	}

	var afterFirst tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterFirst); err != nil {
		t.Fatalf("get phase after first call: %v", err)
	}

	held2, res2, err := reconcileRescope(ctx, c, nil, project, &afterFirst, "phase", PlannerReconcilerDeps{}, "")
	if err != nil {
		t.Fatalf("second reconcileRescope: %v", err)
	}
	if held2 {
		t.Error("expected held=false on the second reconcile at the same, already-applied revision (complete no-op)")
	}
	if !res2.IsZero() {
		t.Errorf("expected an empty ctrl.Result on the no-op pass, got %+v", res2)
	}

	var afterSecond tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterSecond); err != nil {
		t.Fatalf("get phase after second call: %v", err)
	}
	if afterSecond.Status.RescopeAppliedRevision != afterFirst.Status.RescopeAppliedRevision {
		t.Error("expected no re-stamp of RescopeAppliedRevision on the no-op pass")
	}
	if afterSecond.ResourceVersion != afterFirst.ResourceVersion {
		t.Error("expected NO further writes (no second kill/re-stamp/dispatch) on the no-op pass")
	}
}

func TestReconcileRescope_RebumpedRevisionReenters(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := newRescopePhase("ph", "ms")
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	pl := newRescopePlan("pl", "ph")

	c := newRescopeFakeClient(t, project, ph, pl)

	if _, _, err := reconcileRescope(ctx, c, nil, project, ph, "phase", PlannerReconcilerDeps{}, ""); err != nil {
		t.Fatalf("first reconcileRescope: %v", err)
	}
	var afterFirst tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterFirst); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if afterFirst.Status.RescopeAppliedRevision != 1 {
		t.Fatalf("RescopeAppliedRevision = %d; want 1", afterFirst.Status.RescopeAppliedRevision)
	}

	// Operator bumps the revision again while the first re-plan is still parked.
	// Snapshot the pre-second-call iteration BEFORE the call: reconcileRescope's
	// Status().Patch mutates the passed-in pointer in place, so &afterFirst
	// itself changes across the call.
	iterationBeforeSecond := afterFirst.Status.LoopStatus.Iteration
	afterFirst.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 2, RequestedAt: metav1.Now()}
	held, _, err := reconcileRescope(ctx, c, nil, project, &afterFirst, "phase", PlannerReconcilerDeps{}, "")
	if err != nil {
		t.Fatalf("second reconcileRescope: %v", err)
	}
	if !held {
		t.Error("expected held=true: revision 2 re-enters the sequence")
	}

	var afterSecond tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterSecond); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if afterSecond.Status.RescopeAppliedRevision != 2 {
		t.Errorf("RescopeAppliedRevision = %d; want 2 (re-entered for the new revision)", afterSecond.Status.RescopeAppliedRevision)
	}
	if afterSecond.Status.LoopStatus.Iteration != iterationBeforeSecond+1 {
		t.Errorf("expected LoopStatus.Iteration to bump again on re-entry: got %d, was %d",
			afterSecond.Status.LoopStatus.Iteration, iterationBeforeSecond)
	}
}

// TestReconcileRescope_RerevisionRestampsOldChildren is CR-02's regression
// lock. stampRescopeSupersededChildren used to skip any child that already
// carried LabelSupersededByRescope REGARDLESS of value, while
// rescopeSupersededSeeds selects only children whose label EQUALS the current
// revision. Re-revising before approving (which ConditionRescopeHold's own
// message explicitly invites) therefore stranded the rev-1 children on the
// stale "1" label forever: rev 2's approval culled only "2"-labeled children,
// so the original subtree was never culled, never refunded, and resumed
// dispatching the moment the hold cleared — the subtree the operator replaced
// twice, resurrected alongside its replacement.
func TestReconcileRescope_RerevisionRestampsOldChildren(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := newRescopePhase("ph", "ms")
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	original := newRescopePlan("pl-original", "ph")

	c := newRescopeFakeClient(t, project, ph, original)

	if _, _, err := reconcileRescope(ctx, c, nil, project, ph, "phase", PlannerReconcilerDeps{}, ""); err != nil {
		t.Fatalf("rev-1 reconcileRescope: %v", err)
	}
	var afterFirst tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(original), &afterFirst); err != nil {
		t.Fatalf("get original plan: %v", err)
	}
	if got := afterFirst.Labels[owner.LabelSupersededByRescope]; got != "1" {
		t.Fatalf("after rev 1 the original child's label = %q; want \"1\"", got)
	}

	// The rev-1 re-plan materializes its own fresh child, then the operator
	// revises again BEFORE approving.
	replan := newRescopePlan("pl-replan-1", "ph")
	if err := c.Create(ctx, replan); err != nil {
		t.Fatalf("create rev-1 re-plan child: %v", err)
	}
	var phAfterFirst tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &phAfterFirst); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	phAfterFirst.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 2, RequestedAt: metav1.Now()}
	if err := c.Update(ctx, &phAfterFirst); err != nil {
		t.Fatalf("bump rescope revision to 2: %v", err)
	}
	if _, _, err := reconcileRescope(ctx, c, nil, project, &phAfterFirst, "phase", PlannerReconcilerDeps{}, ""); err != nil {
		t.Fatalf("rev-2 reconcileRescope: %v", err)
	}

	// BOTH now-superseded generations must carry the CURRENT revision, or
	// rev 2's approval leaks whichever one it cannot select.
	for _, name := range []string{original.Name, replan.Name} {
		var got tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: name}, &got); err != nil {
			t.Fatalf("get %s: %v", name, err)
		}
		if lbl := got.Labels[owner.LabelSupersededByRescope]; lbl != "2" {
			t.Errorf("%s superseded-by-rescope label = %q; want \"2\" (rev-2 approval selects by exact revision match, so a stale value leaks the subtree forever)", name, lbl)
		}
	}

	// End-to-end: approving rev 2 must cull BOTH stranded generations.
	var phForApprove tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &phForApprove); err != nil {
		t.Fatalf("get phase for approve: %v", err)
	}
	phForApprove.Annotations = map[string]string{"tideproject.k8s/approve-phase": "true"}
	if _, err := rescopeSupersedeOnApproval(ctx, c, nil, project, &phForApprove, "phase"); err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}
	for _, name := range []string{original.Name, replan.Name} {
		var got tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: name}, &got); err != nil {
			t.Fatalf("get %s: %v", name, err)
		}
		if got.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
			t.Errorf("%s Status.Phase = %q; want Culled after approving revision 2", name, got.Status.Phase)
		}
	}
}

func TestReconcileRescope_ArtifactPushedBeforeDispatch_NonProjectLevel(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	project.Spec.Git = &tideprojectv1alpha3.GitConfig{RepoURL: "https://example.com/repo.git"}
	project.Status.Git.BranchName = "tide/run-x"

	ph := newRescopePhase("ph", "ms") // Status.Phase=Succeeded → plannerMaterialized
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}

	c := newRescopeFakeClient(t, project, ph)

	deps := PlannerReconcilerDeps{TidePushImage: "tide-push:test"}
	held, _, err := reconcileRescope(ctx, c, fakeSchemeWithAll(t), project, ph, "phase", deps, "tide-projects")
	if err != nil {
		t.Fatalf("reconcileRescope: %v", err)
	}
	if !held {
		t.Fatal("expected held=true")
	}

	pushJobName := "tide-push-" + string(project.UID)
	var pushJob batchv1.Job
	if err := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: pushJobName}, &pushJob); err != nil {
		t.Errorf("expected the artifact-stage push Job %q to exist for a non-Project rescope: %v", pushJobName, err)
	}

	// The sequence completed past the push step: RescopeAppliedRevision is
	// stamped, proving triggerArtifactPush ran (and did not error) BEFORE
	// the re-dispatch clear that follows it in source order.
	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &gotPh); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if gotPh.Status.RescopeAppliedRevision != 1 {
		t.Errorf("RescopeAppliedRevision = %d; want 1 (full sequence, including the push step, completed)", gotPh.Status.RescopeAppliedRevision)
	}
}

func TestReconcileRescope_ProjectLevelSkipsArtifactStaging(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	project.Spec.Git = &tideprojectv1alpha3.GitConfig{RepoURL: "https://example.com/repo.git"}
	project.Status.Git.BranchName = "tide/run-x"
	project.Status.Phase = tideprojectv1alpha3.PhaseComplete // plannerMaterialized
	project.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}

	c := newRescopeFakeClient(t, project)

	deps := PlannerReconcilerDeps{TidePushImage: "tide-push:test"}
	held, _, err := reconcileRescope(ctx, c, nil, project, project, "project", deps, "tide-projects")
	if err != nil {
		t.Fatalf("reconcileRescope: %v", err)
	}
	if !held {
		t.Fatal("expected held=true")
	}

	pushJobName := "tide-push-" + string(project.UID)
	var pushJob batchv1.Job
	getErr := c.Get(ctx, client.ObjectKey{Namespace: "default", Name: pushJobName}, &pushJob)
	if getErr == nil {
		t.Error("expected NO artifact-stage push Job for a project-level rescope (D-62-08e: goal text is Spec.OutcomePrompt, no artifact staging)")
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(ctx, client.ObjectKeyFromObject(project), &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProject.Status.RescopeAppliedRevision != 1 {
		t.Errorf("RescopeAppliedRevision = %d; want 1 (project-level sequence still completes without staging)", gotProject.Status.RescopeAppliedRevision)
	}
}

func TestReconcileRescope_DeletesOwnPlannerJobForNonPlanLevels(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ms := newRescopeMilestone("ms", "proj")
	ms.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}

	staleJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name: "tide-milestone-" + string(ms.UID) + "-1", Namespace: "default",
		},
		Status: batchv1.JobStatus{Active: 0, Succeeded: 1}, // completed — killSubtreeJobs would NOT touch this
	}

	c := newRescopeFakeClient(t, project, ms, staleJob)

	if _, _, err := reconcileRescope(ctx, c, nil, project, ms, "milestone", PlannerReconcilerDeps{}, ""); err != nil {
		t.Fatalf("reconcileRescope: %v", err)
	}

	var got batchv1.Job
	getErr := c.Get(ctx, client.ObjectKeyFromObject(staleJob), &got)
	if getErr == nil {
		t.Error("expected the completed planner Job to be deleted so a fresh dispatch is not swallowed as AlreadyExists")
	}
}

func TestRescopeChildExcluded(t *testing.T) {
	pl := newRescopePlan("pl", "ph")
	if rescopeChildExcluded(pl) {
		t.Error("expected false: no LabelSupersededByRescope")
	}
	pl.Labels = map[string]string{owner.LabelSupersededByRescope: "1"}
	if !rescopeChildExcluded(pl) {
		t.Error("expected true: LabelSupersededByRescope present")
	}
}

// ---------- Task 2: unconditional descent-gate park ----------

func TestGates_AutoProfileNoRescope_StillAdvances(t *testing.T) {
	// No-regression case: an ordinary auto-profile Phase with no pending
	// rescope must resolve to PolicyAuto, unaffected by the override.
	ph := newRescopePhase("ph", "ms")
	policy := gates.EvaluatePolicy(tideprojectv1alpha3.Gates{}, "phase")
	if rescopeForcesApprovalPark(ph) {
		policy = gates.PolicyApprove
	}
	if policy != gates.PolicyAuto {
		t.Errorf("expected PolicyAuto for an ordinary Phase with no rescope, got %v", policy)
	}
}

func TestGates_AutoProfileWithPendingRescope_Parks(t *testing.T) {
	ph := newRescopePhase("ph", "ms")
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	policy := gates.EvaluatePolicy(tideprojectv1alpha3.Gates{}, "phase")
	if rescopeForcesApprovalPark(ph) {
		policy = gates.PolicyApprove
	}
	if policy != gates.PolicyApprove {
		t.Errorf("expected the override to force PolicyApprove for a pending rescope, got %v", policy)
	}
}
