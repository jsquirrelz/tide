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

// Plan 62-04 Task 1 — pure Go tests (fake controller-runtime client, no
// envtest/Ginkgo — mirrors billing_halt_test.go's/task_controller_extracted_test.go's
// conventions) for runCullCascade's seed resolution, dual transitive
// closure, roll-up, and idempotent terminal marking.
package controller

import (
	"context"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// ---------- fixture builders ----------

func newCullProject(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git"},
	}
}

func newCullMilestone(name string) *tideprojectv1alpha3.Milestone {
	return &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID("uid-" + name)},
	}
}

func newCullPhase(name, msRef string, dependsOn ...string) *tideprojectv1alpha3.Phase {
	return &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID("uid-" + name)},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msRef, DependsOn: dependsOn},
	}
}

func newCullPlan(name, phaseRef string, dependsOn ...string) *tideprojectv1alpha3.Plan {
	return &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID("uid-" + name)},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phaseRef, DependsOn: dependsOn},
	}
}

func newCullTask(name, planRef string, dependsOn ...string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID("uid-" + name),
			Labels:    map[string]string{owner.LabelProject: "proj"},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			DependsOn:           dependsOn,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
		},
	}
}

func newCullFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := fakeSchemeWithAll(t)
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).
		WithStatusSubresource(
			&tideprojectv1alpha3.Project{},
			&tideprojectv1alpha3.Milestone{},
			&tideprojectv1alpha3.Phase{},
			&tideprojectv1alpha3.Plan{},
			&tideprojectv1alpha3.Task{},
		).
		Build()
}

// ---------- behavior tests ----------

// TestCullCascade_MultiHopTransitiveMarking: Task C depending on Task B
// depending on a Task in the culled Phase is marked Culled (multi-hop, not
// one hop).
func TestCullCascade_MultiHopTransitiveMarking(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")

	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	otherPhase := newCullPhase("other-phase", "ms")
	otherPlan := newCullPlan("other-plan", "other-phase")
	taskB1 := newCullTask("task-b1", "other-plan", "task-seed")
	taskB2 := newCullTask("task-b2", "other-plan", "task-b1")

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, otherPhase, otherPlan, taskB1, taskB2)

	result, err := runCullCascade(ctx, c, project, cullCascadeOpts{})
	if err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}
	if len(result.Seeds) != 1 || result.Seeds[0].Name != "seed-phase" {
		t.Fatalf("unexpected seeds: %+v", result.Seeds)
	}

	var gotB2 tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(taskB2), &gotB2); err != nil {
		t.Fatalf("get task-b2: %v", err)
	}
	if gotB2.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("task-b2 (2 hops from seed) Phase = %q; want Culled", gotB2.Status.Phase)
	}
	cond := meta.FindStatusCondition(gotB2.Status.Conditions, tideprojectv1alpha3.ConditionCulled)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonCulledUpstream {
		t.Errorf("task-b2 ConditionCulled = %v; want reason ReasonCulledUpstream", cond)
	}
}

// TestCullCascade_SiblingUntouched: a Task in the same Plan as a directly
// culled Task, but with no dependency edge to it, keeps its phase
// unchanged.
func TestCullCascade_SiblingUntouched(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	phase := newCullPhase("phase", "ms")
	plan := newCullPlan("plan", "phase")

	culledTask := newCullTask("task-culled", "plan")
	culledTask.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	dependentTask := newCullTask("task-dependent", "plan", "task-culled")
	siblingTask := newCullTask("task-sibling", "plan") // no dependency edge

	c := newCullFakeClient(t, project, ms, phase, plan, culledTask, dependentTask, siblingTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var gotSibling tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(siblingTask), &gotSibling); err != nil {
		t.Fatalf("get task-sibling: %v", err)
	}
	if gotSibling.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("sibling Task with no dependency edge was marked Culled; want unchanged")
	}
	if meta.FindStatusCondition(gotSibling.Status.Conditions, tideprojectv1alpha3.ConditionCulled) != nil {
		t.Error("sibling Task carries a ConditionCulled; want none")
	}

	var gotDependent tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(dependentTask), &gotDependent); err != nil {
		t.Fatalf("get task-dependent: %v", err)
	}
	if gotDependent.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("task-dependent Phase = %q; want Culled", gotDependent.Status.Phase)
	}
}

// TestCullCascade_UnmaterializedDependentMarked: a Phase whose
// spec.dependsOn names the culled Phase, holding zero Plans and zero Tasks,
// is still marked Culled — the CR-level closure (D-62-04b), not the
// task-level closure alone, is what finds it.
func TestCullCascade_UnmaterializedDependentMarked(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	dependentPhase := newCullPhase("dependent-phase", "ms", "seed-phase")

	c := newCullFakeClient(t, project, ms, seedPhase, dependentPhase)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var got tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(dependentPhase), &got); err != nil {
		t.Fatalf("get dependent-phase: %v", err)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("unmaterialized dependent Phase = %q; want Culled (zero Plans/Tasks must not hide it)", got.Status.Phase)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionCulled)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonCulledUpstream {
		t.Errorf("unexpected ConditionCulled: %v", cond)
	}
}

// TestCullCascade_PartialPlanNotRolledUp: a Plan every one of whose member
// Tasks is Culled is itself marked Culled — but a Plan with one surviving
// Task is NOT (D-62-04c). The surviving sibling is what keeps the plan (and
// its owning Phase) flowing.
func TestCullCascade_PartialPlanNotRolledUp(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	mixedPhase := newCullPhase("mixed-phase", "ms")
	mixedPlan := newCullPlan("mixed-plan", "mixed-phase")
	dependentTask := newCullTask("task-dependent", "mixed-plan", "task-seed") // culled transitively
	survivorTask := newCullTask("task-survivor", "mixed-plan")                // no edge — survives

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, mixedPhase, mixedPlan, dependentTask, survivorTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(mixedPlan), &gotPlan); err != nil {
		t.Fatalf("get mixed-plan: %v", err)
	}
	if gotPlan.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("mixed-plan (one surviving Task) was rolled up to Culled; want NOT rolled up")
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(mixedPhase), &gotPhase); err != nil {
		t.Fatalf("get mixed-phase: %v", err)
	}
	if gotPhase.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("mixed-phase (partial plan beneath it) was rolled up to Culled; want NOT rolled up")
	}

	var gotSurvivor tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(survivorTask), &gotSurvivor); err != nil {
		t.Fatalf("get task-survivor: %v", err)
	}
	if gotSurvivor.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("task-survivor (no dependency edge) was marked Culled; want unchanged")
	}

	// The dependent Task itself IS still culled — the plan/phase skip above
	// is a roll-up decision, not a failure to compute the closure.
	var gotDependent tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(dependentTask), &gotDependent); err != nil {
		t.Fatalf("get task-dependent: %v", err)
	}
	if gotDependent.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("task-dependent Phase = %q; want Culled", gotDependent.Status.Phase)
	}
}

// TestCullCascade_FailedNotOverwritten: an already-Failed dependent keeps
// Failed and is not overwritten (D-62-04d) — Failed is already terminal.
func TestCullCascade_FailedNotOverwritten(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	otherPhase := newCullPhase("other-phase", "ms")
	otherPlan := newCullPlan("other-plan", "other-phase")
	failedTask := newCullTask("task-failed", "other-plan", "task-seed")
	failedTask.Status.Phase = tideprojectv1alpha3.LevelPhaseFailed

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, otherPhase, otherPlan, failedTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(failedTask), &got); err != nil {
		t.Fatalf("get task-failed: %v", err)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("already-Failed dependent Phase = %q; want unchanged Failed (D-62-04d)", got.Status.Phase)
	}
	if meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionCulled) != nil {
		t.Error("already-Failed dependent carries a ConditionCulled; want none — never overwritten")
	}
}

// TestCullCascade_SucceededMarked: an already-Succeeded dependent IS marked
// Culled — D-08's retroactive supersede is the cull verb's headline case.
func TestCullCascade_SucceededMarked(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	otherPhase := newCullPhase("other-phase", "ms")
	otherPlan := newCullPlan("other-plan", "other-phase")
	succeededTask := newCullTask("task-succeeded", "other-plan", "task-seed")
	succeededTask.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, otherPhase, otherPlan, succeededTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(succeededTask), &got); err != nil {
		t.Fatalf("get task-succeeded: %v", err)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("already-Succeeded dependent Phase = %q; want Culled (D-08 retroactive supersede)", got.Status.Phase)
	}
}

// TestCullCascade_SecondCallIdempotent: a second call with the same inputs
// marks nothing new and leaves CullCascadeKey unchanged.
func TestCullCascade_SecondCallIdempotent(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask)

	firstResult, err := runCullCascade(ctx, c, project, cullCascadeOpts{})
	if err != nil {
		t.Fatalf("first runCullCascade: %v", err)
	}
	if len(firstResult.MarkedNodes) == 0 {
		t.Fatal("expected the first pass to mark at least the seed Phase")
	}

	var firstPass tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(seedPhase), &firstPass); err != nil {
		t.Fatalf("get seed-phase after first pass: %v", err)
	}
	firstKey := firstPass.Status.CullCascadeKey
	if firstKey == "" {
		t.Fatal("expected CullCascadeKey to be stamped after the first cascade pass")
	}

	secondResult, err := runCullCascade(ctx, c, project, cullCascadeOpts{})
	if err != nil {
		t.Fatalf("second runCullCascade: %v", err)
	}
	if len(secondResult.MarkedNodes) != 0 {
		t.Errorf("second call MarkedNodes = %+v; want empty (idempotent)", secondResult.MarkedNodes)
	}

	var secondPass tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(seedPhase), &secondPass); err != nil {
		t.Fatalf("get seed-phase after second pass: %v", err)
	}
	if secondPass.Status.CullCascadeKey != firstKey {
		t.Errorf("CullCascadeKey changed on second call: %q -> %q; want unchanged", firstKey, secondPass.Status.CullCascadeKey)
	}
}

// TestCullCascade_ConcurrentWriteReturnsConflict: the status patch uses
// optimistic locking, so a conflicting concurrent write (e.g. `tide
// approve`/`tide resume` racing the cascade) returns a Conflict error the
// caller requeues on, rather than silently discarding the other write
// (T-62-04-02). Mirrors task_dispatch_attempt_race_test.go's
// interceptor.Funcs concurrent-bump pattern.
func TestCullCascade_ConcurrentWriteReturnsConflict(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}

	s := fakeSchemeWithAll(t)
	bumped := false
	fakeC := fake.NewClientBuilder().WithScheme(s).
		WithObjects(project, ms, seedPhase).
		WithStatusSubresource(
			&tideprojectv1alpha3.Project{},
			&tideprojectv1alpha3.Milestone{},
			&tideprojectv1alpha3.Phase{},
			&tideprojectv1alpha3.Plan{},
			&tideprojectv1alpha3.Task{},
		).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if !bumped {
					bumped = true
					// Simulate a concurrent `tide approve`/`tide resume`
					// write bumping seed-phase's resourceVersion between
					// runCullCascade's List and its own status patch.
					other := &tideprojectv1alpha3.Phase{}
					if err := cl.Get(ctx, client.ObjectKeyFromObject(seedPhase), other); err != nil {
						return err
					}
					base := client.MergeFrom(other.DeepCopy())
					meta.SetStatusCondition(&other.Status.Conditions, metav1.Condition{
						Type:               "ConcurrentWriter",
						Status:             metav1.ConditionTrue,
						Reason:             "SimulatedConcurrentWrite",
						Message:            "unrelated concurrent status write bumping resourceVersion",
						LastTransitionTime: metav1.Now(),
					})
					if err := cl.Status().Patch(ctx, other, base); err != nil {
						return err
					}
				}
				return cl.SubResource(subResourceName).Patch(ctx, obj, patch, opts...)
			},
		}).
		Build()

	_, err := runCullCascade(ctx, fakeC, project, cullCascadeOpts{})
	if err == nil {
		t.Fatal("expected a Conflict error from the concurrent write; got nil")
	}
	if !apierrors.IsConflict(err) {
		t.Errorf("expected apierrors.IsConflict(err) == true; got %v", err)
	}
}

// TestCullCascade_ExtraSeedsCascade: the 62-08 seam contract — a node with
// NO spec.culled marker is culled purely via opts.ExtraSeeds (the
// rescope-superseded-old-children path) and still cascades to its
// transitive dependents.
func TestCullCascade_ExtraSeedsCascade(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")

	seedPhase := newCullPhase("seed-phase", "ms")
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	otherPhase := newCullPhase("other-phase", "ms")
	otherPlan := newCullPlan("other-plan", "other-phase")
	depTask := newCullTask("task-dep", "other-plan", "task-seed")

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, otherPhase, otherPlan, depTask)

	result, err := runCullCascade(ctx, c, project, cullCascadeOpts{
		ExtraSeeds: []cullSeed{{Kind: "Phase", Name: "seed-phase", UID: seedPhase.UID}},
	})
	if err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}
	if len(result.Seeds) != 1 || result.Seeds[0].Name != "seed-phase" {
		t.Fatalf("unexpected seeds: %+v", result.Seeds)
	}

	var gotSeed tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(seedPhase), &gotSeed); err != nil {
		t.Fatalf("get seed-phase: %v", err)
	}
	if gotSeed.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("extra-seed phase Phase = %q; want Culled", gotSeed.Status.Phase)
	}
	var gotDep tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(depTask), &gotDep); err != nil {
		t.Fatalf("get task-dep: %v", err)
	}
	if gotDep.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("task-dep (dependent of extra-seed subtree) Phase = %q; want Culled", gotDep.Status.Phase)
	}
}

// TestCullCascade_SupersedeSeedsNotRollUpEvidence (62-15) is the same
// invariant as TestRescopeSupersedeOnApproval_UnmaterializedReplanSparesAnchor
// at the runCullCascade seam directly, with no rescope marker in play: a
// SupersedeSeeds-only cascade culls the superseded Plan and its Task, but
// their owning Phase and Milestone — whose only materialized member IS that
// superseded Task — must NOT roll up.
func TestCullCascade_SupersedeSeedsNotRollUpEvidence(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	anchorPhase := newCullPhase("anchor-phase", "ms") // the surviving rescoped node — NOT a seed
	oldPlan := newCullPlan("old-plan", "anchor-phase")
	oldTask := newCullTask("old-task", "old-plan")

	c := newCullFakeClient(t, project, ms, anchorPhase, oldPlan, oldTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{
		SupersedeSeeds: []cullSeed{{Kind: "Plan", Name: "old-plan", UID: oldPlan.UID}},
	}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldPlan), &gotPlan); err != nil {
		t.Fatalf("get old-plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old-plan Status.Phase = %q; want Culled", gotPlan.Status.Phase)
	}

	var gotTask tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldTask), &gotTask); err != nil {
		t.Fatalf("get old-task: %v", err)
	}
	if gotTask.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old-task Status.Phase = %q; want Culled", gotTask.Status.Phase)
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(anchorPhase), &gotPhase); err != nil {
		t.Fatalf("get anchor-phase: %v", err)
	}
	if gotPhase.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("anchor-phase (owning the sole supersede-seeded Plan) was rolled up to Culled; want NOT rolled up — supersede seeds are not roll-up evidence")
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(ms), &gotMS); err != nil {
		t.Fatalf("get ms: %v", err)
	}
	if gotMS.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("ms (owning the anchor Phase) was rolled up to Culled; want NOT rolled up")
	}
}

// TestCullCascade_SupersedeSeedsStillCullDependentsAndRollUpElsewhere (62-15)
// is the preservation half: a Task in a DIFFERENT Plan under a DIFFERENT
// Phase that genuinely depends on the superseded Task is still culled, and
// ITS Plan and Phase still roll up — their whole membership died by a real
// dependency edge, not by supersede. Guards against over-correcting the
// exclusion into the forward-reachable closure.
func TestCullCascade_SupersedeSeedsStillCullDependentsAndRollUpElsewhere(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	anchorPhase := newCullPhase("anchor-phase", "ms")
	oldPlan := newCullPlan("old-plan", "anchor-phase")
	oldTask := newCullTask("old-task", "old-plan")

	depPhase := newCullPhase("dep-phase", "ms")
	depPlan := newCullPlan("dep-plan", "dep-phase")
	depTask := newCullTask("dep-task", "dep-plan", "old-task") // genuinely depends on the superseded Task

	c := newCullFakeClient(t, project, ms, anchorPhase, oldPlan, oldTask, depPhase, depPlan, depTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{
		SupersedeSeeds: []cullSeed{{Kind: "Plan", Name: "old-plan", UID: oldPlan.UID}},
	}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var gotDepTask tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(depTask), &gotDepTask); err != nil {
		t.Fatalf("get dep-task: %v", err)
	}
	if gotDepTask.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("dep-task (genuine transitive dependent of the superseded Task) Status.Phase = %q; want Culled", gotDepTask.Status.Phase)
	}

	var gotDepPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(depPlan), &gotDepPlan); err != nil {
		t.Fatalf("get dep-plan: %v", err)
	}
	if gotDepPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("dep-plan (entire membership died by a genuine dependency, not by supersede) Status.Phase = %q; want Culled", gotDepPlan.Status.Phase)
	}

	var gotDepPhase tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(depPhase), &gotDepPhase); err != nil {
		t.Fatalf("get dep-phase: %v", err)
	}
	if gotDepPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("dep-phase (entire membership died by a genuine dependency, not by supersede) Status.Phase = %q; want Culled", gotDepPhase.Status.Phase)
	}
}

// TestCullCascade_OrdinaryRollUpStillMarksFullyCulledAncestors (62-15) pins
// the Leg 1 roll-up shape for the first time: an ordinary spec.culled seed
// (no SupersedeSeeds in play) whose dependency closure kills every Task
// under another Phase's Plan still leaves that Plan, that Phase AND the
// owning Milestone at Culled. Must be GREEN before and after 62-15's fix —
// it pins the baseline the fix must not trade away.
func TestCullCascade_OrdinaryRollUpStillMarksFullyCulledAncestors(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	seedPhase := newCullPhase("seed-phase", "ms")
	seedPhase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	seedPlan := newCullPlan("seed-plan", "seed-phase")
	seedTask := newCullTask("task-seed", "seed-plan")

	otherMS := newCullMilestone("other-ms")
	otherPhase := newCullPhase("other-phase", "other-ms")
	otherPlan := newCullPlan("other-plan", "other-phase")
	dependentTask := newCullTask("task-dependent", "other-plan", "task-seed") // sole Task in other-plan/other-phase/other-ms

	c := newCullFakeClient(t, project, ms, seedPhase, seedPlan, seedTask, otherMS, otherPhase, otherPlan, dependentTask)

	if _, err := runCullCascade(ctx, c, project, cullCascadeOpts{}); err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(otherPlan), &gotPlan); err != nil {
		t.Fatalf("get other-plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("other-plan (fully culled membership) Status.Phase = %q; want Culled", gotPlan.Status.Phase)
	}

	var gotPhase tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(otherPhase), &gotPhase); err != nil {
		t.Fatalf("get other-phase: %v", err)
	}
	if gotPhase.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("other-phase (fully culled membership) Status.Phase = %q; want Culled", gotPhase.Status.Phase)
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(otherMS), &gotMS); err != nil {
		t.Fatalf("get other-ms: %v", err)
	}
	if gotMS.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("other-ms (fully culled membership) Status.Phase = %q; want Culled", gotMS.Status.Phase)
	}
}

// TestCullCascade_KillsRealisticExecutorJob is a Plan 62-13 gap-closure
// regression: the fixture builds the dispatch Job exactly the way
// createDispatchJob (task_controller.go) actually does in production —
// podjob.BuildJobSpec + owner.EnsureOwnerRef, and critically NO
// owner.LabelProject label, since BuildJobSpec's executor case never stamps
// it (only the verifier/filter-verifier call sites add it manually "at their
// own Job-create call site", per task_controller.go's own comment). A live
// kind proof (62-13's oversight_verbs_test.go) caught killSubtreeJobs
// filtering its List by that same never-stamped label, so it could NEVER
// find (and therefore never kill) a real executor Job — the cull cascade's
// "kill in-flight pods" contract was silently unreachable for the most
// common Job kind. This test pins the fix: killSubtreeJobs must find and
// delete the Job by owner-ref + namespace scope alone, independent of any
// project label on the Job itself.
func TestCullCascade_KillsRealisticExecutorJob(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	phase := newCullPhase("phase", "ms")
	plan := newCullPlan("plan", "phase")
	plan.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	task := newCullTask("task-a", "plan")

	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "tide-task-" + string(task.UID) + "-1", Namespace: "default"},
		Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{{Name: "subagent", Image: "busybox"}}},
		}},
	}
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := owner.EnsureOwnerRef(job, task, scheme); err != nil {
		t.Fatalf("EnsureOwnerRef: %v", err)
	}
	job.Status.Active = 1 // in-flight, matching a real Running dispatch Pod

	c := newCullFakeClient(t, project, ms, phase, plan, task, job)

	result, err := runCullCascade(ctx, c, project, cullCascadeOpts{})
	if err != nil {
		t.Fatalf("runCullCascade: %v", err)
	}
	if len(result.KilledJobs) != 1 || result.KilledJobs[0] != job.Name {
		t.Fatalf("KilledJobs = %v; want exactly [%q] — killSubtreeJobs must find the executor Job by owner-ref alone, not a project label it never carries", result.KilledJobs, job.Name)
	}
	var gotJob batchv1.Job
	err = c.Get(ctx, client.ObjectKeyFromObject(job), &gotJob)
	if !apierrors.IsNotFound(err) {
		t.Errorf("Job %s: want deleted (NotFound), got err=%v", job.Name, err)
	}
}
