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
