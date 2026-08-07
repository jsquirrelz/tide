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

// Plan 62-10 Task 2 — tests for checkOversightHolds, the node-scoped sibling
// of checkDispatchHolds. Plain Go tests against a fake client (mirrors
// co_occurring_holds_test.go's convention) so `-run 'OversightHolds'`
// genuinely executes.
package controller

import (
	"context"
	"fmt"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// oversightChain is a fully-linked Task -> Plan -> Phase -> Milestone
// fixture. Each level's name is unique per test call to avoid cross-test
// fake-client collisions.
type oversightChain struct {
	task      *tideprojectv1alpha3.Task
	plan      *tideprojectv1alpha3.Plan
	phase     *tideprojectv1alpha3.Phase
	milestone *tideprojectv1alpha3.Milestone
}

func makeOversightChain(suffix string) oversightChain {
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "ms-" + suffix, Namespace: "default"},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: "proj-" + suffix},
	}
	ph := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "ph-" + suffix, Namespace: "default"},
		Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: ms.Name},
	}
	pl := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "pl-" + suffix, Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: ph.Name},
	}
	tk := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "tk-" + suffix, Namespace: "default"},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: pl.Name},
	}
	return oversightChain{task: tk, plan: pl, phase: ph, milestone: ms}
}

func stampBudgetExhausted(conditions *[]metav1.Condition) {
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetExhausted,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
		LastTransitionTime: metav1.Now(),
	})
}

func stampRescopeHold(conditions *[]metav1.Condition) {
	meta.SetStatusCondition(conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionRescopeHold,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonRescopeInProgress,
		LastTransitionTime: metav1.Now(),
	})
}

// ---------- budget-exhausted ancestor hold ----------

func TestOversightHolds_TaskHeldByAncestorPhaseBudgetExhausted(t *testing.T) {
	chain := makeOversightChain("budget")
	stampBudgetExhausted(&chain.phase.Status.Conditions)

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, result, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if !held {
		t.Fatal("expected held=true when the ancestor Phase carries BudgetExhausted")
	}
	if result.RequeueAfter != 30*time.Second {
		t.Errorf("RequeueAfter = %s; want 30s", result.RequeueAfter)
	}
}

// ---------- sibling keeps flowing (the OVR-03 contract made executable) ----------

func TestOversightHolds_SiblingKeepsFlowing(t *testing.T) {
	breached := makeOversightChain("sib-breached")
	stampBudgetExhausted(&breached.phase.Status.Conditions)
	headroom := makeOversightChain("sib-headroom")

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(
			breached.task, breached.plan, breached.phase, breached.milestone,
			headroom.task, headroom.plan, headroom.phase, headroom.milestone,
		).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	heldBreached, _, err := checkOversightHolds(context.Background(), c, nil, "task", breached.task.Name, breached.task)
	if err != nil {
		t.Fatalf("checkOversightHolds(breached): %v", err)
	}
	if !heldBreached {
		t.Error("expected the task under the breached Phase to be held")
	}

	heldHeadroom, _, err := checkOversightHolds(context.Background(), c, nil, "task", headroom.task.Name, headroom.task)
	if err != nil {
		t.Fatalf("checkOversightHolds(headroom): %v", err)
	}
	if heldHeadroom {
		t.Error("expected the sibling task under the headroom Phase to keep flowing (not held)")
	}
}

// ---------- culled: terminal, no requeue ----------

func TestOversightHolds_TaskCulledBySpecMarker_Terminal(t *testing.T) {
	chain := makeOversightChain("culled-spec")
	chain.task.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, result, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if !held {
		t.Fatal("expected held=true for a spec.culled Task")
	}
	if result.RequeueAfter != 0 {
		t.Errorf("RequeueAfter = %s; want 0 (culled is terminal — nothing to poll for)", result.RequeueAfter)
	}
}

func TestOversightHolds_TaskCulledByStatusPhase_Terminal(t *testing.T) {
	chain := makeOversightChain("culled-status")
	chain.task.Status.Phase = tideprojectv1alpha3.LevelPhaseCulled

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, result, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if !held {
		t.Fatal("expected held=true for a Status.Phase=Culled Task")
	}
	if result.RequeueAfter != 0 {
		t.Errorf("RequeueAfter = %s; want 0 (culled is terminal)", result.RequeueAfter)
	}
}

// ---------- rescope-held ancestor ----------

func TestOversightHolds_AncestorPhaseRescopeHold_HoldsTask(t *testing.T) {
	chain := makeOversightChain("rescope")
	stampRescopeHold(&chain.phase.Status.Conditions)

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, result, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if !held {
		t.Fatal("expected held=true when the ancestor Phase carries RescopeHold")
	}
	if result.RequeueAfter != 30*time.Second {
		t.Errorf("RequeueAfter = %s; want 30s", result.RequeueAfter)
	}
}

// ---------- 62-14 live-proof finding: self rescope-hold must not deadlock the rescoped node's own re-dispatch ----------

// TestOversightHolds_SelfRescopeHold_DoesNotBlockOwnPlannerRedispatch reproduces
// the live 62-14 deadlock: reconcileRescope (rescope_hold.go) clears
// Status.Phase="" specifically so the CALLER's own dispatch path can
// re-enter and author a fresh planner Job for the SAME node — but
// ConditionRescopeHold stays True on that SAME node until operator approval
// (rescope_supersede.go). Every one of the four dispatch reconcilers
// (milestone/phase/plan/task) calls checkOversightHolds(level, node.Name,
// node) for its OWN node before dispatching, and resolveOversightAncestorChain
// seeds chain[0] with the node itself — so, before this fix, a rescoped
// Phase could never re-dispatch its own planner: its own not-yet-cleared
// RescopeHold condition held itself forever, and RescopeHold only clears on
// approval, which requires the very re-plan this deadlock prevents. Proven
// live on a real kind cluster (62-14-oversight-live-proof/RESULT.md Leg 2);
// this is the regression lock. The DESCENDANT hold (a Task under the SAME
// held Phase) must still be held — TestOversightHolds_AncestorPhaseRescopeHold_HoldsTask
// pins that unchanged.
func TestOversightHolds_SelfRescopeHold_DoesNotBlockOwnPlannerRedispatch(t *testing.T) {
	chain := makeOversightChain("self-rescope")
	stampRescopeHold(&chain.phase.Status.Conditions)

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, _, err := checkOversightHolds(context.Background(), c, nil, "phase", chain.phase.Name, chain.phase)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if held {
		t.Fatal("expected held=false: a Phase's own not-yet-cleared RescopeHold must not block its OWN planner re-dispatch (it would deadlock forever — RescopeHold only clears on operator approval, which requires this exact re-dispatch to happen first)")
	}

	// Paired assertion: the SAME held Phase must still hold a DESCENDANT
	// Task's dispatch — the fix must be scoped to self-exclusion only, never
	// weakening the ancestor-hold contract TestOversightHolds_AncestorPhaseRescopeHold_HoldsTask pins.
	taskHeld, taskResult, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds (descendant task): %v", err)
	}
	if !taskHeld {
		t.Fatal("expected held=true: a descendant Task under the SAME rescope-held Phase must still be held")
	}
	if taskResult.RequeueAfter != 30*time.Second {
		t.Errorf("descendant RequeueAfter = %s; want 30s", taskResult.RequeueAfter)
	}
}

// ---------- CR-01: a Project-level rescope holds its whole subtree ----------

// TestOversightHolds_ProjectRescopeHold_HoldsWholeSubtree pins the widest
// blast radius. Before this fix resolveOversightAncestorChain stopped at
// Milestone, so a `tide rescope project/<name>` held NOTHING: every killed
// executor was re-dispatched on the next reconcile, every old Milestone's
// descendants kept planning, and the fresh re-plan's own Milestones dispatched
// unheld before the operator ever approved the replacement. D-62-10e ("Milestone
// has no ancestor above it") is an ENVELOPE-placement decision (envelopes exist
// only at Milestone/Phase) that must not generalize to the rescope leg —
// Project does carry Spec.Rescope.
func TestOversightHolds_ProjectRescopeHold_HoldsWholeSubtree(t *testing.T) {
	chain := makeOversightChain("proj-rescope")
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: chain.milestone.Spec.ProjectRef, Namespace: "default"},
	}
	stampRescopeHold(&project.Status.Conditions)
	// The fresh re-plan's brand-new Milestone: materialized at planner
	// completion, BEFORE approval, and reachable only through the project
	// label (it carries the same ProjectRef).
	freshMS := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "ms-fresh-proj-rescope", Namespace: "default"},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: project.Name},
	}

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone, freshMS, project).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}, &tideprojectv1alpha3.Project{}).
		Build()

	// (1) a Task under an OLD Milestone — the executor the rescope killed must
	// not be re-dispatched on the next reconcile.
	taskHeld, taskResult, err := checkOversightHolds(context.Background(), c, project, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds(task): %v", err)
	}
	if !taskHeld {
		t.Fatal("expected held=true: a Task under a rescope-held Project must not dispatch")
	}
	if taskResult.RequeueAfter != 30*time.Second {
		t.Errorf("task RequeueAfter = %s; want 30s", taskResult.RequeueAfter)
	}

	// (2) the OLD Milestone's own planner — held (it is a descendant of the
	// rescoped Project, not the rescoped node itself).
	oldMSHeld, _, err := checkOversightHolds(context.Background(), c, project, "milestone", chain.milestone.Name, chain.milestone)
	if err != nil {
		t.Fatalf("checkOversightHolds(old milestone): %v", err)
	}
	if !oldMSHeld {
		t.Fatal("expected held=true: an old Milestone under a rescope-held Project must not keep planning")
	}

	// (3) the FRESH re-plan's Milestone — held until the operator approves the
	// replacement (D-01: nothing under the rescoped node flows before approval).
	freshHeld, _, err := checkOversightHolds(context.Background(), c, project, "milestone", freshMS.Name, freshMS)
	if err != nil {
		t.Fatalf("checkOversightHolds(fresh milestone): %v", err)
	}
	if !freshHeld {
		t.Fatal("expected held=true: the fresh re-plan's Milestone must park until approval, not dispatch")
	}

	// (4) ancestors-only still holds: the rescoped Project's OWN planner
	// re-dispatch stays unblocked, exactly like the 62-14 self-hold fix.
	selfHeld, _, err := checkOversightHolds(context.Background(), c, project, "project", project.Name, project)
	if err != nil {
		t.Fatalf("checkOversightHolds(project self): %v", err)
	}
	if selfHeld {
		t.Fatal("expected held=false: the rescoped Project's own planner re-dispatch must not be blocked by its own hold")
	}
}

// TestOversightHolds_ProjectResolvedByLabelWhenChainOrphaned pins the
// label fallback: a Task whose Plan ref dangles still resolves its owning
// Project through owner.LabelProject, so an orphaned mid-chain ref can never
// silently drop the widest hold.
func TestOversightHolds_ProjectResolvedByLabelWhenChainOrphaned(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-orphan", Namespace: "default"},
	}
	stampRescopeHold(&project.Status.Conditions)
	orphan := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "tk-orphan",
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: project.Name},
		},
		Spec: tideprojectv1alpha3.TaskSpec{PlanRef: "pl-does-not-exist"},
	}

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(orphan, project).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Project{}).
		Build()

	held, _, err := checkOversightHolds(context.Background(), c, project, "task", orphan.Name, orphan)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if !held {
		t.Fatal("expected held=true: an orphaned Task must still resolve its Project via owner.LabelProject")
	}
}

// TestOversightHolds_FailClosedProjectGet pins the fail-closed contract on the
// NEW outermost hop: an unreadable Project must never collapse to "no hold".
func TestOversightHolds_FailClosedProjectGet(t *testing.T) {
	chain := makeOversightChain("fail-closed-project")
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: chain.milestone.Spec.ProjectRef, Namespace: "default"},
	}
	transientErr := fmt.Errorf("simulated transient project read failure")

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone, project).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}, &tideprojectv1alpha3.Project{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, isProject := obj.(*tideprojectv1alpha3.Project); isProject {
					return transientErr
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).
		Build()

	held, _, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err == nil {
		t.Fatal("expected a non-nil error when the Project Get fails with a non-NotFound error")
	}
	if held {
		t.Error("expected held=false alongside the error — the caller requeues on the error")
	}
}

// ---------- D-62-10d order: culled beats budget ----------

func TestOversightHolds_CulledBeatsBudget(t *testing.T) {
	chain := makeOversightChain("culled-beats-budget")
	// The SAME ancestor Phase carries both a cull marker AND a budget breach.
	chain.phase.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: metav1.Now()}
	stampBudgetExhausted(&chain.phase.Status.Conditions)

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, result, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if !held {
		t.Fatal("expected held=true")
	}
	if result.RequeueAfter != 0 {
		t.Errorf("RequeueAfter = %s; want 0 — culled must win over budget-exhausted (D-62-10d order)", result.RequeueAfter)
	}
}

// ---------- no hold on a clean chain ----------

func TestOversightHolds_NoHold_CleanChain(t *testing.T) {
	chain := makeOversightChain("clean")

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		Build()

	held, result, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err != nil {
		t.Fatalf("checkOversightHolds: %v", err)
	}
	if held {
		t.Errorf("expected held=false for a clean ancestor chain; got result=%+v", result)
	}
}

// ---------- fail-closed on a non-NotFound ancestor Get error ----------

func TestOversightHolds_FailClosedAncestorGet(t *testing.T) {
	chain := makeOversightChain("fail-closed")
	transientErr := fmt.Errorf("simulated transient read failure")

	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(chain.task, chain.plan, chain.phase, chain.milestone).
		WithStatusSubresource(&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{}, &tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{}).
		WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if _, isPhase := obj.(*tideprojectv1alpha3.Phase); isPhase && key.Name == chain.phase.Name {
					return transientErr
				}
				return cl.Get(ctx, key, obj, opts...)
			},
		}).
		Build()

	held, _, err := checkOversightHolds(context.Background(), c, nil, "task", chain.task.Name, chain.task)
	if err == nil {
		t.Fatal("expected a non-nil error when an ancestor Get fails with a non-NotFound error " +
			"(T-62-10-01: an unreadable ancestor must never collapse to \"no hold\")")
	}
	if held {
		t.Error("expected held=false alongside the error — the caller (not this held bool) is what requeues on the error")
	}
}
