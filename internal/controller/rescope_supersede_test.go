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

// Plan 62-08 Task 3 — pure Go tests (fake controller-runtime client, no
// envtest/Ginkgo — mirrors billing_halt_test.go's/cull_cascade_test.go's
// conventions) for rescopeSupersedeOnApproval: the D-01 supersede-on-approval
// composition of the cull cascade with the approve path.
package controller

import (
	"context"
	"errors"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// newCullFakeClientWithInterceptor mirrors newCullFakeClient/newRescopeFakeClient
// but installs interceptor.Funcs, for tests that inject a specific List/Patch
// failure (mirrors cull_cascade_regression_test.go's own precedent).
func newCullFakeClientWithInterceptor(t *testing.T, funcs interceptor.Funcs, objs ...client.Object) client.Client {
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
		WithInterceptorFuncs(funcs).
		Build()
}

// rescopeParkedPhase builds a Phase already fully through Task 1's sequence:
// ConditionRescopeHold=True, RescopeAppliedRevision=1, awaiting approval.
func rescopeParkedPhase(name, msRef string) *tideprojectv1alpha3.Phase {
	ph := newRescopePhase(name, msRef)
	ph.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	ph.Status.RescopeAppliedRevision = 1
	ph.Status.Phase = tideprojectv1alpha3.LevelPhaseAwaitingApproval
	meta.SetStatusCondition(&ph.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionRescopeHold, Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonRescopeInProgress, LastTransitionTime: metav1.Now(),
	})
	return ph
}

func withApprovePhase(ph *tideprojectv1alpha3.Phase) *tideprojectv1alpha3.Phase {
	ph.Annotations = map[string]string{"tideproject.k8s/approve-phase": "true"}
	return ph
}

// oldSupersededPlan is a direct child stamped by Task 1's hold sequence.
func oldSupersededPlan(name, phaseRef, revision string) *tideprojectv1alpha3.Plan {
	pl := newRescopePlan(name, phaseRef)
	pl.Labels = map[string]string{owner.LabelSupersededByRescope: revision}
	return pl
}

// ---------- rescopeSupersedeOnApproval: guard/no-op paths ----------

func TestRescopeSupersedeOnApproval_NoMarker_DoneNoOp(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := newRescopePhase("ph", "ms") // no Spec.Rescope
	c := newRescopeFakeClient(t, project, ph)

	done, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase")
	if err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}
	if !done {
		t.Error("expected done=true (no-op) when there is no pending rescope")
	}
}

func TestRescopeSupersedeOnApproval_NoApproveAnnotation_DoneNoOp(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := rescopeParkedPhase("ph", "ms") // parked, but NOT approved
	pl := oldSupersededPlan("pl-old", "ph", "1")
	c := newRescopeFakeClient(t, project, ph, pl)

	done, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase")
	if err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}
	if !done {
		t.Error("expected done=true (no-op) when the approve annotation is absent")
	}

	// Rejecting instead of approving culls nothing; the old subtree stays
	// intact and the hold remains.
	var gotPl tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(pl), &gotPl); err != nil {
		t.Fatalf("get plan: %v", err)
	}
	if gotPl.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("expected the old subtree to stay intact (not culled) when no approval has occurred")
	}
	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &gotPh); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if !meta.IsStatusConditionTrue(gotPh.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("expected the hold to remain in place absent approval")
	}
}

// ---------- rescopeSupersedeOnApproval: the approve path ----------

func TestRescopeSupersedeOnApproval_CullsSupersededChildren(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")
	oldTask := newRescopeTask("t-old", "pl-old")
	// The fresh re-plan's own output (D-62-08b: no supersede label) — by the
	// time approval is even possible, Task 2's park only fires AFTER the new
	// planner run materializes children, so this always coexists with the
	// old subtree at approval time.
	newPlan := newRescopePlan("pl-new", "ph")
	newTask := newRescopeTask("t-new", "pl-new")

	c := newRescopeFakeClient(t, project, ph, oldPlan, oldTask, newPlan, newTask)

	done, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase")
	if err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}
	if !done {
		t.Fatal("expected done=true after a successful cascade")
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldPlan), &gotPlan); err != nil {
		t.Fatalf("get old plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old plan Status.Phase = %q; want Culled", gotPlan.Status.Phase)
	}

	var gotTask tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldTask), &gotTask); err != nil {
		t.Fatalf("get old task: %v", err)
	}
	if gotTask.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old task (transitively under the superseded plan) Status.Phase = %q; want Culled", gotTask.Status.Phase)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &gotPh); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if gotPh.Status.RescopeSupersededRevision != 1 {
		t.Errorf("RescopeSupersededRevision = %d; want 1", gotPh.Status.RescopeSupersededRevision)
	}
	if meta.IsStatusConditionTrue(gotPh.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("expected ConditionRescopeHold removed AFTER the cascade completes")
	}
	if gotPh.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("the node being approved must never be culled by its own supersede cascade")
	}

	var gotNewPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(newPlan), &gotNewPlan); err != nil {
		t.Fatalf("get new plan: %v", err)
	}
	if gotNewPlan.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("the fresh re-plan's own new Plan must not be culled")
	}
}

// TestRescopeSupersedeOnApproval_NewChildrenSurvive: children materialized
// by the FRESH re-plan (no supersede label) are NOT culled — only the old,
// labeled subtree is.
func TestRescopeSupersedeOnApproval_NewChildrenSurvive(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")
	newPlan := newRescopePlan("pl-new", "ph") // no supersede label — the re-plan's output

	c := newRescopeFakeClient(t, project, ph, oldPlan, newPlan)

	if _, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase"); err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}

	var gotOld tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldPlan), &gotOld); err != nil {
		t.Fatalf("get old plan: %v", err)
	}
	if gotOld.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old plan Status.Phase = %q; want Culled", gotOld.Status.Phase)
	}

	var gotNew tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(newPlan), &gotNew); err != nil {
		t.Fatalf("get new plan: %v", err)
	}
	if gotNew.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("the freshly re-planned child (no supersede label) must NOT be culled")
	}
}

// TestRescopeSupersedeOnApproval_UnmaterializedReplanSparesAnchor is the
// 62-14 RESULT.md §2c live incident shape (62-15): approve fires while the
// fresh re-plan's own children have NOT materialized yet (the reporter Job
// has not run), so the anchor's ONLY currently-visible member is its old,
// now-culled Task. The roll-up pass must not read that as "100% of my
// members are culled" and cull the anchor (or its owning Milestone) along
// with the superseded subtree it just approved.
func TestRescopeSupersedeOnApproval_UnmaterializedReplanSparesAnchor(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ms := newRescopeMilestone("ms", "proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")
	oldTask := newRescopeTask("t-old", "pl-old")
	// Deliberately NO fresh re-plan children — the reporter has not run yet.

	c := newRescopeFakeClient(t, project, ms, ph, oldPlan, oldTask)

	done, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase")
	if err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}
	if !done {
		t.Fatal("expected done=true after a successful cascade")
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldPlan), &gotPlan); err != nil {
		t.Fatalf("get old plan: %v", err)
	}
	if gotPlan.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old plan Status.Phase = %q; want Culled", gotPlan.Status.Phase)
	}

	var gotTask tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldTask), &gotTask); err != nil {
		t.Fatalf("get old task: %v", err)
	}
	if gotTask.Status.Phase != tideprojectv1alpha3.LevelPhaseCulled {
		t.Errorf("old task Status.Phase = %q; want Culled", gotTask.Status.Phase)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &gotPh); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if gotPh.Status.RescopeSupersededRevision != 1 {
		t.Errorf("RescopeSupersededRevision = %d; want 1", gotPh.Status.RescopeSupersededRevision)
	}
	if meta.IsStatusConditionTrue(gotPh.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("expected ConditionRescopeHold removed AFTER the cascade completes")
	}
	if gotPh.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("the anchor being approved must never be culled by its own supersede cascade, even with no fresh re-plan children materialized yet")
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(ms), &gotMS); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	if gotMS.Status.Phase == tideprojectv1alpha3.LevelPhaseCulled {
		t.Error("the anchor's owning Milestone must never be rolled up by the anchor's own supersede cascade")
	}
}

// TestRescopeSupersedeOnApproval_CascadeErrorKeepsHold is the RED-first
// ordering guarantee: a cull-cascade error must leave ConditionRescopeHold
// in place and must NOT stamp RescopeSupersededRevision — dispatch never
// resumes on a half-killed subtree.
func TestRescopeSupersedeOnApproval_CascadeErrorKeepsHold(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")

	injectedErr := errors.New("injected list failure")
	c := newCullFakeClientWithInterceptor(t, interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*tideprojectv1alpha3.TaskList); ok {
				return injectedErr
			}
			return cl.List(ctx, list, opts...)
		},
	}, project, ph, oldPlan)

	done, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase")
	if err == nil {
		t.Fatal("expected an error from the injected cascade failure")
	}
	if done {
		t.Error("expected done=false on a cascade error")
	}

	var gotPh tideprojectv1alpha3.Phase
	if gErr := c.Get(ctx, client.ObjectKeyFromObject(ph), &gotPh); gErr != nil {
		t.Fatalf("get phase: %v", gErr)
	}
	if !meta.IsStatusConditionTrue(gotPh.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("expected ConditionRescopeHold to remain True after a cascade error")
	}
	if gotPh.Status.RescopeSupersededRevision != 0 {
		t.Errorf("expected RescopeSupersededRevision to stay 0 after a cascade error, got %d", gotPh.Status.RescopeSupersededRevision)
	}
}

// TestRescopeSupersedeOnApproval_SecondApproveIsNoOp: RescopeSupersededRevision
// already matches — a second call must not re-run the cascade or error.
func TestRescopeSupersedeOnApproval_SecondApproveIsNoOp(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")
	c := newRescopeFakeClient(t, project, ph, oldPlan)

	if _, err := rescopeSupersedeOnApproval(ctx, c, project, ph, "phase"); err != nil {
		t.Fatalf("first rescopeSupersedeOnApproval: %v", err)
	}
	var afterFirst tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterFirst); err != nil {
		t.Fatalf("get phase: %v", err)
	}

	done, err := rescopeSupersedeOnApproval(ctx, c, project, &afterFirst, "phase")
	if err != nil {
		t.Fatalf("second rescopeSupersedeOnApproval: %v", err)
	}
	if !done {
		t.Error("expected done=true (no-op) on the second approve — RescopeSupersededRevision already matches")
	}

	var afterSecond tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterSecond); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if afterSecond.ResourceVersion != afterFirst.ResourceVersion {
		t.Error("expected no further status write on the no-op second approve")
	}
}
