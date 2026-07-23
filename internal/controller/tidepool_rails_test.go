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

// tidepool_rails_test.go — Phase 56 Plan 56-05 Task 1: unit coverage for the
// three tidepool_rails.go gates (plain Go tests against a fake client,
// mirroring unsupported_vendor_test.go/budget_blocked_test.go's
// Set/Idempotent/Clear/NilSafe shape). Task 2 appends Ginkgo envtest
// coverage for the task_controller.go wiring to this same file (both test
// styles coexist in one file per this package's established convention —
// task_controller_test.go itself mixes Ginkgo Describe blocks with plain
// func Test... at the bottom).
package controller

import (
	"context"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
)

// ---------- tidepoolShapeGateCheck ----------

func TestSetTidepoolShapeParkedCondition_Set(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}
	rails := TidepoolRails{MaxShape: 5}

	changed := setTidepoolShapeParkedCondition(&task.Status.Conditions, 8, rails)
	if !changed {
		t.Fatal("expected a change on first set")
	}
	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected TidepoolShapeParked=True; got %v", cond)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonTidepoolOverMaxShape {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonTidepoolOverMaxShape, cond.Reason)
	}
	if !containsStr(cond.Message, "8") || !containsStr(cond.Message, "5") {
		t.Errorf("expected message to name n and ceiling; got %q", cond.Message)
	}
}

func TestSetTidepoolShapeParkedCondition_Idempotent(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}
	rails := TidepoolRails{MaxShape: 5}
	setTidepoolShapeParkedCondition(&task.Status.Conditions, 8, rails)

	changed := setTidepoolShapeParkedCondition(&task.Status.Conditions, 8, rails)
	if changed {
		t.Error("expected no change on repeat set (idempotent)")
	}
}

func TestClearTidepoolShapeParkedCondition_WhenTrue(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}
	rails := TidepoolRails{MaxShape: 5}
	setTidepoolShapeParkedCondition(&task.Status.Conditions, 8, rails)

	changed := clearTidepoolShapeParkedCondition(&task.Status.Conditions)
	if !changed {
		t.Fatal("expected a change clearing True->False")
	}
	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if cond == nil || cond.Status != metav1.ConditionFalse {
		t.Fatalf("expected TidepoolShapeParked=False; got %v", cond)
	}
	if cond.Reason != reasonTidepoolShapeCleared {
		t.Errorf("expected Reason=%q; got %q", reasonTidepoolShapeCleared, cond.Reason)
	}
}

func TestClearTidepoolShapeParkedCondition_NilSafe(t *testing.T) {
	var conditions []metav1.Condition
	if clearTidepoolShapeParkedCondition(&conditions) {
		t.Error("expected no change clearing an absent condition")
	}
	if len(conditions) != 0 {
		t.Errorf("expected conditions to stay empty; got %+v", conditions)
	}
}

func TestTidepoolShapeGateCheck_OverCeiling_ParksWithRequeueAndZeroCreates(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "shape-over", Namespace: "default"},
		Spec:       tideprojectv1alpha3.TaskSpec{Tidepool: &tideprojectv1alpha3.TidepoolSpec{N: 8}},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(task).WithStatusSubresource(task).Build()

	parked, res, err := tidepoolShapeGateCheck(context.Background(), c, nil, task, &task.Status.Conditions, 8, TidepoolRails{MaxShape: 5})
	if err != nil {
		t.Fatalf("tidepoolShapeGateCheck: %v", err)
	}
	if !parked {
		t.Fatal("expected parked=true for n=8 over maxShape=5")
	}
	if res.RequeueAfter != 30*time.Second {
		t.Errorf("expected 30s requeue; got %v", res.RequeueAfter)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "shape-over", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected persisted TidepoolShapeParked=True; got %v", cond)
	}
}

func TestTidepoolShapeGateCheck_WithinCeiling_ClearsStaleConditionAndProceeds(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "shape-clear", Namespace: "default"},
	}
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionTidepoolShapeParked, Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonTidepoolOverMaxShape, Message: "was parked", LastTransitionTime: metav1.Now(),
	})
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(task).WithStatusSubresource(task).Build()

	parked, _, err := tidepoolShapeGateCheck(context.Background(), c, nil, task, &task.Status.Conditions, 3, TidepoolRails{MaxShape: 5})
	if err != nil {
		t.Fatalf("tidepoolShapeGateCheck: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false for n=3 within maxShape=5")
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "shape-clear", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)
	if cond == nil || cond.Status != metav1.ConditionFalse {
		t.Fatalf("expected persisted TidepoolShapeParked=False after clear; got %v", cond)
	}
}

// ---------- tidepoolWaveCapCheck ----------

func TestSetTidepoolWaveCapHeldCondition_SetAndIdempotent(t *testing.T) {
	var conditions []metav1.Condition
	if !setTidepoolWaveCapHeldCondition(&conditions, 8, 3, 10) {
		t.Fatal("expected a change on first set")
	}
	if setTidepoolWaveCapHeldCondition(&conditions, 8, 3, 10) {
		t.Error("expected no change on repeat set (idempotent)")
	}
	cond := meta.FindStatusCondition(conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonTidepoolWaveCapExceeded {
		t.Fatalf("expected ReasonTidepoolWaveCapExceeded; got %v", cond)
	}
}

func TestClearTidepoolWaveCapHeldCondition_WhenTrue_NilSafe(t *testing.T) {
	var conditions []metav1.Condition
	if clearTidepoolWaveCapHeldCondition(&conditions) {
		t.Error("expected no change clearing an absent condition")
	}
	setTidepoolWaveCapHeldCondition(&conditions, 8, 3, 10)
	if !clearTidepoolWaveCapHeldCondition(&conditions) {
		t.Fatal("expected a change clearing True->False")
	}
	cond := meta.FindStatusCondition(conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if cond == nil || cond.Status != metav1.ConditionFalse || cond.Reason != reasonTidepoolWaveCapCleared {
		t.Fatalf("expected cleared condition; got %v", cond)
	}
}

// tidepoolSibling builds a minimal sibling-role Task for tidepoolWaveCapCheck
// fixtures: group/role/project labels + an optional terminal phase.
func tidepoolSibling(name, groupID, projectName, phase string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelTidepoolGroup: groupID,
				owner.LabelTidepoolRole:  "sibling",
				owner.LabelProject:       projectName,
			},
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: phase},
	}
}

func TestTidepoolWaveCapCheck_OverCap_HoldsWholeGroup(t *testing.T) {
	s := fakeSchemeWithAll(t)
	sibA0 := tidepoolSibling("reduce-a-s0", "reduce-a", "proj-x", "")
	sibA1 := tidepoolSibling("reduce-a-s1", "reduce-a", "proj-x", "")
	sibB0 := tidepoolSibling("reduce-b-s0", "reduce-b", "proj-x", tideprojectv1alpha3.LevelPhasePending)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(sibA0, sibA1, sibB0).WithStatusSubresource(sibA0).Build()

	// groupN=2 (reduce-a's own 2 siblings) + otherNonTerminal=1 (reduce-b's
	// pending sibling) = 3 > AggregateCap=2 -> hold the WHOLE group.
	held, res, err := tidepoolWaveCapCheck(context.Background(), c, sibA0, &sibA0.Status.Conditions, TidepoolRails{AggregateCap: 2})
	if err != nil {
		t.Fatalf("tidepoolWaveCapCheck: %v", err)
	}
	if !held {
		t.Fatal("expected held=true")
	}
	if res.RequeueAfter != 30*time.Second {
		t.Errorf("expected 30s requeue; got %v", res.RequeueAfter)
	}
	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-a-s0", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected persisted TidepoolWaveCapHeld=True; got %v", cond)
	}
}

func TestTidepoolWaveCapCheck_UnderCap_Clears(t *testing.T) {
	s := fakeSchemeWithAll(t)
	sibA0 := tidepoolSibling("reduce-a2-s0", "reduce-a2", "proj-y", "")
	meta.SetStatusCondition(&sibA0.Status.Conditions, metav1.Condition{
		Type: tideprojectv1alpha3.ConditionTidepoolWaveCapHeld, Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonTidepoolWaveCapExceeded, Message: "was held", LastTransitionTime: metav1.Now(),
	})
	// Other group's sibling is now terminal (Succeeded) -- does not count.
	sibB0 := tidepoolSibling("reduce-b2-s0", "reduce-b2", "proj-y", tideprojectv1alpha3.LevelPhaseSucceeded)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(sibA0, sibB0).WithStatusSubresource(sibA0).Build()

	held, _, err := tidepoolWaveCapCheck(context.Background(), c, sibA0, &sibA0.Status.Conditions, TidepoolRails{AggregateCap: 2})
	if err != nil {
		t.Fatalf("tidepoolWaveCapCheck: %v", err)
	}
	if held {
		t.Fatal("expected held=false (groupN=1 + otherNonTerminal=0 <= cap=2)")
	}
	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-a2-s0", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if cond == nil || cond.Status != metav1.ConditionFalse {
		t.Fatalf("expected persisted TidepoolWaveCapHeld=False after clear; got %v", cond)
	}
}

// ---------- ensureTidepoolGroupReservation ----------

func newReduceTaskForReservation(name, strategy string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.TaskSpec{
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      2,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: strategy, MinSuccess: 1},
			},
		},
	}
}

func TestEnsureTidepoolGroupReservation_Quorum_ReservesSiblingsOnly(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r1", "quorum")
	sib0 := tidepoolSibling("reduce-r1-s0", "reduce-r1", "", "")
	sib0.UID = types.UID("sib0-uid")
	sib1 := tidepoolSibling("reduce-r1-s1", "reduce-r1", "", "")
	sib1.UID = types.UID("sib1-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1).Build()

	reservations := budget.NewReservationStore()
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100)
	if err != nil {
		t.Fatalf("ensureTidepoolGroupReservation: %v", err)
	}
	if blocked {
		t.Fatal("expected blocked=false with unlimited headroom (nil project)")
	}
	if got := reservations.ReservedFor("sib0-uid"); got != 100 {
		t.Errorf("sib0 reservation = %d, want 100", got)
	}
	if got := reservations.ReservedFor("sib1-uid"); got != 100 {
		t.Errorf("sib1 reservation = %d, want 100", got)
	}
	if got := reservations.ReservedFor("reduce-r1-uid"); got != 0 {
		t.Errorf("quorum reduce reservation = %d, want 0 (deterministic, no billable Job)", got)
	}
}

func TestEnsureTidepoolGroupReservation_Judge_ReservesReduceToo(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r2", "judge")
	sib0 := tidepoolSibling("reduce-r2-s0", "reduce-r2", "", "")
	sib0.UID = types.UID("j-sib0-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0).Build()

	reservations := budget.NewReservationStore()
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100)
	if err != nil {
		t.Fatalf("ensureTidepoolGroupReservation: %v", err)
	}
	if blocked {
		t.Fatal("expected blocked=false")
	}
	if got := reservations.ReservedFor("reduce-r2-uid"); got != 100 {
		t.Errorf("judge reduce reservation = %d, want 100 (billable Job dispatch)", got)
	}
}

func TestEnsureTidepoolGroupReservation_InsufficientHeadroom_BlocksBeforeAnySpend(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r3", "quorum")
	sib0 := tidepoolSibling("reduce-r3-s0", "reduce-r3", "", "")
	sib0.UID = types.UID("hr-sib0-uid")
	sib1 := tidepoolSibling("reduce-r3-s1", "reduce-r3", "", "")
	sib1.UID = types.UID("hr-sib1-uid")
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-headroom", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			Budget:         tideprojectv1alpha3.BudgetConfig{AbsoluteCapCents: 150},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1, project).WithStatusSubresource(project).Build()

	reservations := budget.NewReservationStore()
	// total = 2 * 100 = 200 > cap 150 -> insufficient headroom.
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, project, sib0, 100)
	if err != nil {
		t.Fatalf("ensureTidepoolGroupReservation: %v", err)
	}
	if !blocked {
		t.Fatal("expected blocked=true when the whole-shape total would exceed the cap")
	}
	if reservations.TotalReserved() != 0 {
		t.Errorf("expected zero reservations on refusal (D-13: refuse before any spend); got %d", reservations.TotalReserved())
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: "proj-headroom", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected the EXISTING ConditionBudgetBlocked=True (not a new tidepool-specific condition); got %v", cond)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonBudgetCapReached {
		t.Errorf("expected Reason=%q (reused, not a new reason); got %q", tideprojectv1alpha3.ReasonBudgetCapReached, cond.Reason)
	}
}

func TestEnsureTidepoolGroupReservation_Idempotent(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r4", "quorum")
	sib0 := tidepoolSibling("reduce-r4-s0", "reduce-r4", "", "")
	sib0.UID = types.UID("idem-sib0-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0).Build()

	reservations := budget.NewReservationStore()
	for range 2 {
		if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100); err != nil {
			t.Fatalf("ensureTidepoolGroupReservation: %v", err)
		}
	}
	if got := reservations.ReservedFor("idem-sib0-uid"); got != 100 {
		t.Errorf("expected idempotent overwrite (100), got %d", got)
	}
}

func TestEnsureTidepoolGroupReservation_NonMember_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "plain-task", Namespace: "default"}}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(task).Build()

	reservations := budget.NewReservationStore()
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, task, 100)
	if err != nil {
		t.Fatalf("expected no error for a non-member Task; got %v", err)
	}
	if blocked {
		t.Fatal("expected blocked=false for a non-tidepool Task")
	}
	if reservations.TotalReserved() != 0 {
		t.Errorf("expected zero reservations for a non-member; got %d", reservations.TotalReserved())
	}
}
