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
	"strings"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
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

	done, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase")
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

	done, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase")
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

	done, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase")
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

	if _, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase"); err != nil {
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

	done, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase")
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

// TestRescopeSupersedeOnApproval_SupersededNodesReadSuperseded is WR-04's
// regression lock. Supersede seeds land in the cascade's seedKeySet, so
// describeCull classified them as operator-direct: their terminal
// ConditionCulled carried ReasonCulledByOperator and the message "culled
// directly by operator", and cullCascadeOpts.Reason (set to
// ReasonSupersededByRescope by the supersede caller) was never read anywhere.
// Conditions and spans are the ONLY record of an oversight decision (D-16),
// so the permanent record of every superseded node misstated what ended it.
func TestRescopeSupersedeOnApproval_SupersededNodesReadSuperseded(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")
	oldTask := newRescopeTask("t-old", "pl-old")

	c := newRescopeFakeClient(t, project, ph, oldPlan, oldTask)

	if _, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase"); err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}

	var gotPlan tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldPlan), &gotPlan); err != nil {
		t.Fatalf("get old plan: %v", err)
	}
	cond := meta.FindStatusCondition(gotPlan.Status.Conditions, tideprojectv1alpha3.ConditionCulled)
	if cond == nil {
		t.Fatal("superseded Plan carries no Culled condition")
	}
	if cond.Reason != tideprojectv1alpha3.ReasonSupersededByRescope {
		t.Errorf("superseded Plan Culled reason = %q; want %q — the audit record must not say the operator culled it directly",
			cond.Reason, tideprojectv1alpha3.ReasonSupersededByRescope)
	}
	if strings.Contains(cond.Message, "culled directly by operator") {
		t.Errorf("superseded Plan Culled message = %q; want supersede wording", cond.Message)
	}

	// The transitively-culled descendant keeps the upstream vocabulary — it
	// was neither operator-culled nor itself superseded.
	var gotTask tideprojectv1alpha3.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldTask), &gotTask); err != nil {
		t.Fatalf("get old task: %v", err)
	}
	taskCond := meta.FindStatusCondition(gotTask.Status.Conditions, tideprojectv1alpha3.ConditionCulled)
	if taskCond == nil || taskCond.Reason != tideprojectv1alpha3.ReasonCulledUpstream {
		t.Errorf("descendant Task Culled reason = %v; want %q", taskCond, tideprojectv1alpha3.ReasonCulledUpstream)
	}
}

// TestCullCascade_OperatorMarkerStillReadsOperator pins the preserved half:
// a node the operator genuinely culled keeps ReasonCulledByOperator even when
// the same pass also carries supersede seeds.
func TestCullCascade_OperatorMarkerStillReadsOperator(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")
	ph := withApprovePhase(rescopeParkedPhase("ph", "ms"))
	oldPlan := oldSupersededPlan("pl-old", "ph", "1")
	// An unrelated Plan the operator culled directly — collectCullSeeds picks
	// up every spec.culled node in the namespace, whatever triggered the pass.
	marked := newRescopePlan("pl-marked", "ph-other")
	marked.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}

	c := newRescopeFakeClient(t, project, ph, oldPlan, marked)

	if _, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase"); err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}

	var gotMarked tideprojectv1alpha3.Plan
	if err := c.Get(ctx, client.ObjectKeyFromObject(marked), &gotMarked); err != nil {
		t.Fatalf("get operator-culled plan: %v", err)
	}
	cond := meta.FindStatusCondition(gotMarked.Status.Conditions, tideprojectv1alpha3.ConditionCulled)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonCulledByOperator {
		t.Errorf("operator-marked Plan Culled reason = %v; want %q", cond, tideprojectv1alpha3.ReasonCulledByOperator)
	}
}

// TestRescopeSupersedeOnApproval_ReleasesReservationsAndRefunds is CR-03's
// regression lock. The supersede call site passed RefundFn: nil behind a
// comment claiming the 62-07 refund seam had not landed — it had, and only
// CullReconciler was wired. Two live consequences: a Task in-flight when the
// rescope killed its Job kept its ReservationStore entry FOREVER (no release
// path fires for a superseded-then-culled Task — it never carries
// spec.culled, so CullReconciler can never seed it), permanently inflating
// `committed` at the project-wide gate and at every enclosing envelope; and
// the superseded child's own envelope was never retired nor its unspent
// allocation returned, contradicting the "its unspent budget refunded"
// promise in rescopeParkMessage, ApproveStrip, and OversightSection.
func TestRescopeSupersedeOnApproval_ReleasesReservationsAndRefunds(t *testing.T) {
	ctx := context.Background()
	project := newRescopeProject("proj")

	// The rescoped anchor is a Milestone, so its superseded child (a Phase)
	// can own the envelope being retired and the anchor is the nearest
	// ancestor envelope the refund flows up into.
	msNode := newRescopeMilestone("ms-anchor", "proj")
	msNode.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 4000}
	msNode.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{Revision: 1, RequestedAt: metav1.Now()}
	msNode.Status.RescopeAppliedRevision = 1
	msNode.Status.Phase = tideprojectv1alpha3.LevelPhaseAwaitingApproval
	msNode.Annotations = map[string]string{"tideproject.k8s/approve-milestone": "true"}
	meta.SetStatusCondition(&msNode.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionRescopeHold, Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonRescopeInProgress, LastTransitionTime: metav1.Now(),
	})

	oldPhase := newRescopePhase("ph-old", "ms-anchor")
	oldPhase.Labels = map[string]string{owner.LabelSupersededByRescope: "1"}
	oldPhase.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 1000}
	oldPlan := newRescopePlan("pl-old", "ph-old")
	// The Task that was in flight when the rescope killed its Job.
	inFlight := newRescopeTask("t-inflight", "pl-old")
	inFlight.Status.Phase = tideprojectv1alpha3.LevelPhaseRunning

	store := budget.NewReservationStore()
	store.Reserve(string(inFlight.UID), 250)

	c := newRescopeFakeClient(t, project, msNode, oldPhase, oldPlan, inFlight)

	done, err := rescopeSupersedeOnApproval(ctx, c, store, project, msNode, "milestone")
	if err != nil {
		t.Fatalf("rescopeSupersedeOnApproval: %v", err)
	}
	if !done {
		t.Fatal("expected done=true after a successful cascade")
	}

	if got := store.ReservedFor(string(inFlight.UID)); got != 0 {
		t.Errorf("reservation for the killed in-flight Task = %d cents; want 0 — a superseded-then-culled Task has no other release path, so the cents leak forever and re-park BudgetExhausted after every `tide resume`", got)
	}

	// The superseded child's own envelope is retired to committed so it can
	// never authorize more spend. committed is measured BEFORE the release
	// (T-62-07-02), so it is the in-flight 250 here: 0 settled + 250 reserved.
	var gotOldPhase tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(oldPhase), &gotOldPhase); err != nil {
		t.Fatalf("get superseded phase: %v", err)
	}
	if gotOldPhase.Spec.Budget == nil || gotOldPhase.Spec.Budget.AllocatedCents != 250 {
		t.Errorf("superseded child envelope = %+v; want AllocatedCents retired to committed (250)", gotOldPhase.Spec.Budget)
	}

	// ...and its allocated-minus-committed lands on the nearest ancestor
	// envelope, which is the rescoped anchor itself.
	var gotAnchor tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKeyFromObject(msNode), &gotAnchor); err != nil {
		t.Fatalf("get anchor milestone: %v", err)
	}
	if gotAnchor.Spec.Budget == nil || gotAnchor.Spec.Budget.AllocatedCents != 4750 {
		t.Errorf("anchor Milestone envelope = %+v; want 4000 + the 750 (1000 allocated - 250 committed) refunded from the superseded Phase", gotAnchor.Spec.Budget)
	}

	// The hold is released and the revision stamped only after all of that.
	if gotAnchor.Status.RescopeSupersededRevision != 1 {
		t.Errorf("RescopeSupersededRevision = %d; want 1", gotAnchor.Status.RescopeSupersededRevision)
	}
	if meta.IsStatusConditionTrue(gotAnchor.Status.Conditions, tideprojectv1alpha3.ConditionRescopeHold) {
		t.Error("expected ConditionRescopeHold removed AFTER the cascade + refund complete")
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

	done, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase")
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

	if _, err := rescopeSupersedeOnApproval(ctx, c, nil, project, ph, "phase"); err != nil {
		t.Fatalf("first rescopeSupersedeOnApproval: %v", err)
	}
	var afterFirst tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKeyFromObject(ph), &afterFirst); err != nil {
		t.Fatalf("get phase: %v", err)
	}

	done, err := rescopeSupersedeOnApproval(ctx, c, nil, project, &afterFirst, "phase")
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
