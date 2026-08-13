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

// tidepool_rails_test.go — Phase 56 Plan 56-05: Task 1 unit coverage for the
// three tidepool_rails.go gates (plain Go tests against a fake client,
// mirroring unsupported_vendor_test.go/budget_blocked_test.go's
// Set/Idempotent/Clear/NilSafe shape) plus Task 2 Ginkgo envtest coverage
// for the task_controller.go wiring (config-declared expansion + sibling
// dispatch-admission rails), mirroring task_controller_test.go's Ginkgo/
// real-envtest shape. Both test styles coexist in one file per this
// package's established convention (task_controller_test.go itself mixes
// Ginkgo Describe blocks with plain func Test... at the bottom).
package controller

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ============================================================
// Part A: plain Go unit tests (fake client) for tidepool_rails.go
// ============================================================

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

// TestTidepoolWaveCapCheck_OtherGroupCulledSibling_DoesNotHoldCapacity is
// F2's RED-first regression: a Culled sibling in ANOTHER group must not
// occupy wave capacity, same as Succeeded/Failed. Before the fix, Culled
// fails the otherNonTerminal skip's `== Succeeded || == Failed` check, so
// it counts as live occupancy and starves an unrelated group.
func TestTidepoolWaveCapCheck_OtherGroupCulledSibling_DoesNotHoldCapacity(t *testing.T) {
	s := fakeSchemeWithAll(t)
	sibA0 := tidepoolSibling("reduce-a3-s0", "reduce-a3", "proj-z", "")
	sibA1 := tidepoolSibling("reduce-a3-s1", "reduce-a3", "proj-z", "")
	sibB0 := tidepoolSibling("reduce-b3-s0", "reduce-b3", "proj-z", tideprojectv1alpha3.LevelPhaseCulled)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(sibA0, sibA1, sibB0).WithStatusSubresource(sibA0).Build()

	// groupN=2 (reduce-a3's own 2 siblings) + otherNonTerminal=0 (reduce-b3's
	// Culled sibling is terminal) = 2, not > AggregateCap=2 -> held=false.
	held, _, err := tidepoolWaveCapCheck(context.Background(), c, sibA0, &sibA0.Status.Conditions, TidepoolRails{AggregateCap: 2})
	if err != nil {
		t.Fatalf("tidepoolWaveCapCheck: %v", err)
	}
	if held {
		t.Fatal("expected held=false: a Culled sibling in another group must not occupy wave capacity")
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-a3-s0", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld); cond != nil && cond.Status == metav1.ConditionTrue {
		t.Fatalf("expected no persisted TidepoolWaveCapHeld=True; got %+v", cond)
	}
}

// tournamentMergeMemberSibling builds a Task matching
// createTournamentMergeMember's real output shape (tournament_merge.go:
// 351-383): labels carry ONLY owner.LabelProject and
// owner.LabelTidepoolRole=sibling — the owner.LabelTidepoolGroup KEY is
// absent (not present-and-empty), which is exactly what makes
// tidepoolWaveCapCheck's `groupID == ""` partition match every OTHER
// group-less merge member in the project. Spec shape mirrors the real merge
// member closely enough for isTournamentMergeMemberTask to return true
// (Spec.Rung != "", Spec.Tidepool == nil, PromptPath under
// tournamentPromptPathPrefix + ".../merge/prompt.md").
func tournamentMergeMemberSibling(name, projectName, phase string) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID(name + "-uid"),
			Labels: map[string]string{
				owner.LabelProject:      projectName,
				owner.LabelTidepoolRole: tidepoolRoleSibling,
			},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			Rung:       "plan",
			PlanRef:    "host-plan-" + name,
			PromptPath: tournamentPromptPathPrefix + name + "-round/merge/prompt.md",
		},
		Status: tideprojectv1alpha3.TaskStatus{Phase: phase},
	}
}

// TestTidepoolWaveCapCheck_GroupLessMergeMembers_TerminalNeverConsumeCapacity
// is the 61-VERIFICATION.md gap 1 / truth 10 RED-first regression: 10
// Succeeded (terminal) group-less tournament merge members plus one fresh
// member, at the shipped chart default AggregateCap=10
// (charts/tide/values.yaml:600). Pre-fix, tidepoolWaveCapCheck's groupN
// partition `continue`s (tidepool_rails.go:255-257) BEFORE the terminal-phase
// skip that lives only on the otherNonTerminal branch, so all 10 terminal
// merge members are counted as live capacity: held=true, RequeueAfter=30s,
// ConditionTidepoolWaveCapHeld/TidepoolWaveCapExceeded stamped with message
// "tidepool group of 11 sibling(s) would push the project's in-flight
// fanned-sibling count to 11, exceeding the resolved aggregate cap 10" — the
// 11th round's merge stage then parks forever. Post-fix: terminal group-less
// siblings occupy no capacity, held=false.
func TestTidepoolWaveCapCheck_GroupLessMergeMembers_TerminalNeverConsumeCapacity(t *testing.T) {
	s := fakeSchemeWithAll(t)
	const projectName = "tourn-cap-proj"

	objs := make([]client.Object, 0, 11)
	for i := range 10 {
		objs = append(objs, tournamentMergeMemberSibling(
			fmt.Sprintf("merge-succeeded-%d", i), projectName, tideprojectv1alpha3.LevelPhaseSucceeded))
	}
	fresh := tournamentMergeMemberSibling("merge-fresh", projectName, "")
	objs = append(objs, fresh)

	if _, ok := fresh.Labels[owner.LabelTidepoolGroup]; ok {
		t.Fatal("fixture bug: tournamentMergeMemberSibling must not carry the LabelTidepoolGroup key at all")
	}
	if !isTournamentMergeMemberTask(fresh) {
		t.Fatal("fixture bug: tournamentMergeMemberSibling must satisfy isTournamentMergeMemberTask")
	}

	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).WithStatusSubresource(fresh).Build()

	held, res, err := tidepoolWaveCapCheck(context.Background(), c, fresh, &fresh.Status.Conditions, TidepoolRails{AggregateCap: 10})
	if err != nil {
		t.Fatalf("tidepoolWaveCapCheck: %v", err)
	}
	if held {
		t.Fatalf("61-VERIFICATION.md gap 1 / truth 10: held=true — 10 Succeeded group-less tournament merge members were counted as live wave capacity against the shipped default AggregateCap=10, permanently wedging the 11th round's merge stage at TidepoolWaveCapHeld (30s requeue forever); want held=false (a terminal group-less sibling must not occupy capacity)")
	}
	if res.RequeueAfter != 0 {
		t.Errorf("expected RequeueAfter=0 when not held; got %v", res.RequeueAfter)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: fresh.Name, Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld); cond != nil && cond.Status == metav1.ConditionTrue {
		t.Fatalf("expected no persisted TidepoolWaveCapHeld=True on the fresh merge member; got %+v", cond)
	}
}

// TestTidepoolWaveCapCheck_GroupLessCulledMember_TerminalNeverConsumesCapacity
// is F2's group-less-branch RED-first regression: the groupID=="" partition
// (61-17's own bucket) must skip a Culled member the same way it already
// skips Succeeded/Failed, or a culled group-less sibling wedges capacity
// forever exactly like the pre-fix Succeeded case did.
func TestTidepoolWaveCapCheck_GroupLessCulledMember_TerminalNeverConsumesCapacity(t *testing.T) {
	s := fakeSchemeWithAll(t)
	const projectName = "tourn-cap-culled-proj"

	culled := tournamentMergeMemberSibling("merge-culled-0", projectName, tideprojectv1alpha3.LevelPhaseCulled)
	fresh := tournamentMergeMemberSibling("merge-culled-fresh", projectName, "")

	c := fake.NewClientBuilder().WithScheme(s).WithObjects(culled, fresh).WithStatusSubresource(fresh).Build()

	held, _, err := tidepoolWaveCapCheck(context.Background(), c, fresh, &fresh.Status.Conditions, TidepoolRails{AggregateCap: 1})
	if err != nil {
		t.Fatalf("tidepoolWaveCapCheck: %v", err)
	}
	if held {
		t.Fatal("expected held=false: a Culled group-less sibling must not occupy wave capacity")
	}
}

// TestGateChecksTidepoolSibling_MergeMember_SkipsGroupRails is the
// gate-level half of gap 1 / truth 10: the same 10-Succeeded-plus-1-fresh
// fixture, driven through the REAL dispatch-admission entry point
// (gateChecksTidepoolSibling) rather than tidepoolWaveCapCheck directly.
// Pre-fix, the merge member reaches tidepoolWaveCapCheck unconditionally and
// the wedge condition is stamped on it; post-fix, the group-less early
// return routes it straight to checkReadinessGates and
// ConditionTidepoolWaveCapHeld is never touched. Per the plan's acceptance
// criteria, this test does NOT assert on the downstream readiness verdict
// (indegree/wave-pause behavior is out of this gap's scope) — the
// condition-absence assertion is the sole discriminator.
func TestGateChecksTidepoolSibling_MergeMember_SkipsGroupRails(t *testing.T) {
	s := fakeSchemeWithAll(t)
	const projectName = "tourn-cap-gate-proj"
	project := newTournamentTestProject(projectName)

	objs := make([]client.Object, 1, 13)
	objs[0] = project
	for i := range 10 {
		objs = append(objs, tournamentMergeMemberSibling(
			fmt.Sprintf("gate-merge-succeeded-%d", i), projectName, tideprojectv1alpha3.LevelPhaseSucceeded))
	}
	fresh := tournamentMergeMemberSibling("gate-merge-fresh", projectName, "")
	objs = append(objs, fresh)

	writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(fresh.UID), Namespace: "default"}}
	objs = append(objs, writerJob)

	c := fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).WithStatusSubresource(fresh, writerJob).Build()
	markJobComplete(t, c, writerJob.Name)

	r := newTournamentTestReconciler(c, s, nil)

	if _, err := r.gateChecksTidepoolSibling(context.Background(), fresh, project); err != nil {
		t.Fatalf("gateChecksTidepoolSibling: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: fresh.Name, Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld); cond != nil && cond.Status == metav1.ConditionTrue {
		t.Fatalf("61-VERIFICATION.md gap 1 / truth 10: gateChecksTidepoolSibling stamped TidepoolWaveCapHeld=True on a group-less tournament merge member — the group rails must never be consulted for it at all; got %+v", cond)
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
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil)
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
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil)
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
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, project, sib0, 100, nil)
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
		if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil); err != nil {
			t.Fatalf("ensureTidepoolGroupReservation: %v", err)
		}
	}
	if got := reservations.ReservedFor("idem-sib0-uid"); got != 100 {
		t.Errorf("expected idempotent overwrite (100), got %d", got)
	}
}

func TestEnsureTidepoolGroupReservation_ReEntrant_AdmitsAllSiblingsUnderTightCap(t *testing.T) {
	// Regression for the D-13 double-count deadlock surfaced live by the
	// D-14.2 billable proof. TestEnsureTidepoolGroupReservation_Idempotent
	// above uses a nil (unlimited) project, so it never exercises the
	// HasHeadroom gate — the bug lives THERE. With a real cap, once the first
	// sibling admits the whole group, a SECOND sibling reconciling through the
	// gate must NOT re-check the full group total against TotalReserved()
	// (which already holds this group's own reservation) or every sibling
	// after the first blocks permanently, making minSuccess unreachable and
	// deadlocking the tidepool at one dispatched sibling. Cap 500, judge group
	// of 3 siblings + reduce = 400 total: fits once (400 < 500), but the naive
	// re-check computes 400 (reserved) + 400 (re-estimate) = 800 > 500.
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r5", "judge")
	reduce.Spec.Tidepool.N = 3
	sib0 := tidepoolSibling("reduce-r5-s0", "reduce-r5", "", "")
	sib0.UID = types.UID("d13-sib0-uid")
	sib1 := tidepoolSibling("reduce-r5-s1", "reduce-r5", "", "")
	sib1.UID = types.UID("d13-sib1-uid")
	sib2 := tidepoolSibling("reduce-r5-s2", "reduce-r5", "", "")
	sib2.UID = types.UID("d13-sib2-uid")
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-d13", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			Budget:         tideprojectv1alpha3.BudgetConfig{AbsoluteCapCents: 500},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(reduce, sib0, sib1, sib2, project).WithStatusSubresource(project).Build()

	reservations := budget.NewReservationStore()

	// First sibling admits the whole group: 3*100 + judge 100 = 400 < 500.
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, project, sib0, 100, nil)
	if err != nil {
		t.Fatalf("first sibling: %v", err)
	}
	if blocked {
		t.Fatal("first sibling: expected blocked=false (400 total < 500 cap)")
	}
	if got := reservations.TotalReserved(); got != 400 {
		t.Fatalf("after first admission TotalReserved = %d, want 400", got)
	}

	// Re-entrant siblings (incl. sib0 re-reconciling) must all pass: the group
	// is already admitted, so the gate charges only the zero incremental,
	// never the full total again.
	for _, sib := range []*tideprojectv1alpha3.Task{sib1, sib2, sib0} {
		blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, project, sib, 100, nil)
		if err != nil {
			t.Fatalf("re-entrant sibling %s: %v", sib.Name, err)
		}
		if blocked {
			t.Fatalf("re-entrant sibling %s: blocked=true — D-13 double-count regression "+
				"(a group already reserved must not re-gate the full total)", sib.Name)
		}
	}
	if got := reservations.TotalReserved(); got != 400 {
		t.Errorf("TotalReserved after re-entrant admissions = %d, want 400 (idempotent, never accumulated)", got)
	}
}

// ---------- ensureTidepoolGroupReservation: filter strategy (Phase 59 FAN-04) ----------

func TestEnsureTidepoolGroupReservation_Filter_ReservesTwoSlotsPerSibling(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r6", "filter")
	reduce.Spec.Tidepool.N = 3
	sib0 := tidepoolSibling("reduce-r6-s0", "reduce-r6", "", "")
	sib0.UID = types.UID("f-sib0-uid")
	sib1 := tidepoolSibling("reduce-r6-s1", "reduce-r6", "", "")
	sib1.UID = types.UID("f-sib1-uid")
	sib2 := tidepoolSibling("reduce-r6-s2", "reduce-r6", "", "")
	sib2.UID = types.UID("f-sib2-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1, sib2).Build()

	reservations := budget.NewReservationStore()
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil)
	if err != nil {
		t.Fatalf("ensureTidepoolGroupReservation: %v", err)
	}
	if blocked {
		t.Fatal("expected blocked=false with unlimited headroom (nil project)")
	}
	// N=3 filter: each sibling's own planner Job PLUS its K=1 filter-verifier
	// Job (dispatchOneFilterVerifier stamps the verifier Job with the
	// candidate's own UID as task-uid) — 2 slots per sibling on DISTINCT
	// store keys (Phase 59 code review WR-06: the verifier slot must survive
	// the candidate's own completion settle, so it can never share the
	// candidate's UID entry), zero extra reduce slot (the filter reduce
	// dispatches no judge Job of its own).
	for _, uid := range []string{"f-sib0-uid", "f-sib1-uid", "f-sib2-uid"} {
		if got := reservations.ReservedFor(uid); got != 100 {
			t.Errorf("sibling %s planner reservation = %d, want 100", uid, got)
		}
		if got := reservations.ReservedFor(uid + "-filter"); got != 100 {
			t.Errorf("sibling %s filter-verifier reservation = %d, want 100 (a distinct key, WR-06)", uid, got)
		}
	}
	if got := reservations.ReservedFor("reduce-r6-uid"); got != 0 {
		t.Errorf("filter reduce reservation = %d, want 0 (no judge Job)", got)
	}
	if got := reservations.TotalReserved(); got != 600 {
		t.Errorf("TotalReserved = %d, want 600 (2N=6 estimate slots at 100 cents)", got)
	}
}

func TestEnsureTidepoolGroupReservation_Filter_ReEntrant_AddsZeroIncremental(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r7", "filter")
	sib0 := tidepoolSibling("reduce-r7-s0", "reduce-r7", "", "")
	sib0.UID = types.UID("fr-sib0-uid")
	sib1 := tidepoolSibling("reduce-r7-s1", "reduce-r7", "", "")
	sib1.UID = types.UID("fr-sib1-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1).Build()

	reservations := budget.NewReservationStore()
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil); err != nil {
		t.Fatalf("first admission: %v", err)
	}
	firstTotal := reservations.TotalReserved()
	if firstTotal != 400 {
		t.Fatalf("TotalReserved after first admission = %d, want 400 (2N=4 slots at 100 cents)", firstTotal)
	}

	// A re-reconcile of an already-reserved filter round (incl. a different
	// sibling of the same group observing it for the first time) must add
	// ZERO incremental — the double-count guard the D-14.2 billable proof
	// fixed must hold for the filter strategy's 2N total too.
	for _, sib := range []*tideprojectv1alpha3.Task{sib0, sib1} {
		blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib, 100, nil)
		if err != nil {
			t.Fatalf("re-entrant %s: %v", sib.Name, err)
		}
		if blocked {
			t.Fatalf("re-entrant %s: blocked=true unexpected with unlimited headroom", sib.Name)
		}
	}
	if got := reservations.TotalReserved(); got != firstTotal {
		t.Errorf("TotalReserved after re-entrant admissions = %d, want unchanged %d (zero incremental)", got, firstTotal)
	}
}

func TestEnsureTidepoolGroupReservation_Filter_InsufficientHeadroom_BlocksBeforeAnySpend(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r8", "filter")
	sib0 := tidepoolSibling("reduce-r8-s0", "reduce-r8", "", "")
	sib0.UID = types.UID("fhr-sib0-uid")
	sib1 := tidepoolSibling("reduce-r8-s1", "reduce-r8", "", "")
	sib1.UID = types.UID("fhr-sib1-uid")
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "proj-filter-headroom", Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			// filter total = 2*2*100 = 400 > cap 300 -> insufficient headroom
			// (quorum/judge would have fit at 200/300 respectively — the new
			// term is what pushes this over).
			Budget: tideprojectv1alpha3.BudgetConfig{AbsoluteCapCents: 300},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1, project).WithStatusSubresource(project).Build()

	reservations := budget.NewReservationStore()
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, project, sib0, 100, nil)
	if err != nil {
		t.Fatalf("ensureTidepoolGroupReservation: %v", err)
	}
	if !blocked {
		t.Fatal("expected blocked=true when the filter round's 2N total would exceed the cap")
	}
	if reservations.TotalReserved() != 0 {
		t.Errorf("expected zero reservations on refusal (refuse BEFORE any dispatch); got %d", reservations.TotalReserved())
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: "proj-filter-headroom", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetBlocked)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected the EXISTING ConditionBudgetBlocked=True; got %v", cond)
	}
}

// TestEnsureTidepoolGroupReservation_Filter_VerifierSlotSurvivesCandidateSettle
// pins the Phase 59 code review WR-06 core: a candidate's filter-verifier
// dispatches only AFTER the candidate reaches Succeeded, and the candidate's
// own completion path settles its UID entry — so the verifier's reserved
// headroom must live on a DISTINCT store key that the candidate's settle
// cannot free early ("whole-round 2N reservation holds until the verifiers
// run").
func TestEnsureTidepoolGroupReservation_Filter_VerifierSlotSurvivesCandidateSettle(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r10", "filter")
	sib0 := tidepoolSibling("reduce-r10-s0", "reduce-r10", "", "")
	sib0.UID = types.UID("fs-sib0-uid")
	sib1 := tidepoolSibling("reduce-r10-s1", "reduce-r10", "", "")
	sib1.UID = types.UID("fs-sib1-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1).Build()

	reservations := budget.NewReservationStore()
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil); err != nil {
		t.Fatalf("admission: %v", err)
	}

	// Candidate s0 completes: its own task-completion path settles ITS key.
	reservations.Settle("fs-sib0-uid")

	if got := reservations.ReservedFor("fs-sib0-uid-filter"); got != 100 {
		t.Errorf("s0 filter-verifier reservation after the candidate's settle = %d, want 100 (must survive — the verifier has not dispatched yet, WR-06)", got)
	}
}

// TestEnsureTidepoolGroupReservation_Filter_NoReinflationAfterCandidateSettle
// pins WR-06's second half: once a sibling has completed and settled, a
// LATER idempotent-admission re-run (another sibling still passing the
// dispatch gate) must NOT re-reserve the completed sibling's settled planner
// slot — pre-fix, `incremental = total - groupAlreadyReserved` re-inflated
// it via ReserveGroup, permanently leaking headroom (nothing ever settles a
// terminal sibling's slot a second time).
func TestEnsureTidepoolGroupReservation_Filter_NoReinflationAfterCandidateSettle(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-r11", "filter")
	sib0 := tidepoolSibling("reduce-r11-s0", "reduce-r11", "", "")
	sib0.UID = types.UID("fn-sib0-uid")
	sib1 := tidepoolSibling("reduce-r11-s1", "reduce-r11", "", "")
	sib1.UID = types.UID("fn-sib1-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1).
		WithStatusSubresource(sib0, sib1).Build()

	reservations := budget.NewReservationStore()
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil); err != nil {
		t.Fatalf("first admission: %v", err)
	}
	if got := reservations.TotalReserved(); got != 400 {
		t.Fatalf("TotalReserved after first admission = %d, want 400 (2N=4 slots)", got)
	}

	// s0 reaches Succeeded and its completion path settles its planner slot.
	var s0Latest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-r11-s0", Namespace: "default"}, &s0Latest); err != nil {
		t.Fatalf("get s0: %v", err)
	}
	base := s0Latest.DeepCopy()
	s0Latest.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
	if err := c.Status().Patch(context.Background(), &s0Latest, client.MergeFrom(base)); err != nil {
		t.Fatalf("patch s0 Succeeded: %v", err)
	}
	reservations.Settle("fn-sib0-uid")

	// A still-Pending sibling re-runs the idempotent admission.
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib1, 100, nil); err != nil {
		t.Fatalf("re-entrant admission: %v", err)
	}

	if got := reservations.ReservedFor("fn-sib0-uid"); got != 0 {
		t.Errorf("terminal s0's settled planner slot re-inflated to %d, want 0 (WR-06: nothing ever settles it again — a permanent leak)", got)
	}
	// s0's verifier slot legitimately stays held (its verifier has not run);
	// s1's two slots stay held; the reduce holds 0.
	if got := reservations.TotalReserved(); got != 300 {
		t.Errorf("TotalReserved after re-entrant admission = %d, want 300 (s0 verifier 100 + s1 planner 100 + s1 verifier 100)", got)
	}
}

// TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfBareOrDerivedKeys
// is F2's T-64-29 RED-first regression: a culled sibling's bare AND derived
// (filter-verifier) reservation keys must not be re-added by a co-sibling's
// admission reconcile after the cull refund releases them — pre-fix,
// `!terminal` (Culled failed the Succeeded||Failed check) re-adds the bare
// key, and `phase != LevelPhaseFailed` (true for Culled) re-adds the filter
// key, silently reversing plan 64-03's refundSeed release on the very next
// co-sibling reconcile.
func TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfBareOrDerivedKeys(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-culled-filter", "filter")
	sib0 := tidepoolSibling("reduce-culled-filter-s0", "reduce-culled-filter", "", "")
	sib0.UID = types.UID("cf-sib0-uid")
	sib1 := tidepoolSibling("reduce-culled-filter-s1", "reduce-culled-filter", "", "")
	sib1.UID = types.UID("cf-sib1-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1).
		WithStatusSubresource(sib0, sib1).Build()

	reservations := budget.NewReservationStore()
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil); err != nil {
		t.Fatalf("first admission: %v", err)
	}
	if got := reservations.TotalReserved(); got != 400 {
		t.Fatalf("TotalReserved after first admission = %d, want 400 (2N=4 slots)", got)
	}

	// s1 is culled; the cull refund's release runs (simulated directly here —
	// refundSeed itself is exercised by cull_refund_test.go).
	var s1Latest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-culled-filter-s1", Namespace: "default"}, &s1Latest); err != nil {
		t.Fatalf("get s1: %v", err)
	}
	base := s1Latest.DeepCopy()
	s1Latest.Status.Phase = tideprojectv1alpha3.LevelPhaseCulled
	if err := c.Status().Patch(context.Background(), &s1Latest, client.MergeFrom(base)); err != nil {
		t.Fatalf("patch s1 Culled: %v", err)
	}
	reservations.Release("cf-sib1-uid")
	reservations.Release("cf-sib1-uid-filter")
	if got := reservations.TotalReserved(); got != 200 {
		t.Fatalf("TotalReserved after cull refund's release = %d, want 200 (s0 planner 100 + s0 filter 100)", got)
	}

	// The still-Pending sibling s0 re-runs the idempotent admission.
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, nil); err != nil {
		t.Fatalf("re-entrant admission: %v", err)
	}

	if got := reservations.ReservedFor("cf-sib1-uid"); got != 0 {
		t.Errorf("culled s1's released bare key re-inflated to %d, want 0 (T-64-29: a co-sibling's admission must never re-add it)", got)
	}
	if got := reservations.ReservedFor("cf-sib1-uid-filter"); got != 0 {
		t.Errorf("culled s1's released filter-verifier key re-inflated to %d, want 0 (T-64-29: never verified, must stay released)", got)
	}
	if got := reservations.TotalReserved(); got != 200 {
		t.Errorf("TotalReserved after re-entrant admission = %d, want unchanged 200 (the cull refund's release must hold)", got)
	}
}

// TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfTournamentSeats is
// the tournament-strategy sibling of the test above: a culled candidate's K
// panel-seat reservation keys must not be re-added either. reduceIsFilter is
// false on a tournament reduce, so there is no bare "<uid>-filter" key here —
// only the seat keys.
func TestEnsureTidepoolGroupReservation_Culled_NoReinflationOfTournamentSeats(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newReduceTaskForReservation("reduce-culled-tournament", "tournament")
	reduce.Spec.Tidepool.Rung = "plan"
	sib0 := tidepoolSibling("reduce-culled-tournament-s0", "reduce-culled-tournament", "", "")
	sib0.UID = types.UID("ct-sib0-uid")
	sib1 := tidepoolSibling("reduce-culled-tournament-s1", "reduce-culled-tournament", "", "")
	sib1.UID = types.UID("ct-sib1-uid")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce, sib0, sib1).
		WithStatusSubresource(sib0, sib1).Build()

	tournamentDefaults := map[string]pkgdispatch.TournamentLevelDefault{
		"plan": {Enabled: true, N: 2, Panel: &pkgdispatch.VerifyPanel{K: 2}},
	}

	reservations := budget.NewReservationStore()
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, tournamentDefaults); err != nil {
		t.Fatalf("first admission: %v", err)
	}
	// N*(1+K)+1 = 2*(1+2)+1 = 7 slots x 100 = 700 -- proves resolvedK
	// genuinely resolved to 2, not the defensive fallback of 1.
	if got := reservations.TotalReserved(); got != 700 {
		t.Fatalf("TotalReserved after first admission = %d, want 700 (N*(1+K)+1=7 slots at 100 cents, K=2)", got)
	}

	var s1Latest tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-culled-tournament-s1", Namespace: "default"}, &s1Latest); err != nil {
		t.Fatalf("get s1: %v", err)
	}
	base := s1Latest.DeepCopy()
	s1Latest.Status.Phase = tideprojectv1alpha3.LevelPhaseCulled
	if err := c.Status().Patch(context.Background(), &s1Latest, client.MergeFrom(base)); err != nil {
		t.Fatalf("patch s1 Culled: %v", err)
	}
	reservations.Release("ct-sib1-uid")
	reservations.Release("ct-sib1-uid-filter-seat0")
	reservations.Release("ct-sib1-uid-filter-seat1")
	if got := reservations.TotalReserved(); got != 400 {
		t.Fatalf("TotalReserved after cull refund's release = %d, want 400 (s0 planner 100 + s0 seat0 100 + s0 seat1 100 + reduce merge slot 100)", got)
	}

	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, sib0, 100, tournamentDefaults); err != nil {
		t.Fatalf("re-entrant admission: %v", err)
	}

	if got := reservations.ReservedFor("ct-sib1-uid"); got != 0 {
		t.Errorf("culled s1's released bare key re-inflated to %d, want 0", got)
	}
	if got := reservations.ReservedFor("ct-sib1-uid-filter-seat0"); got != 0 {
		t.Errorf("culled s1's released seat0 key re-inflated to %d, want 0", got)
	}
	if got := reservations.ReservedFor("ct-sib1-uid-filter-seat1"); got != 0 {
		t.Errorf("culled s1's released seat1 key re-inflated to %d, want 0", got)
	}
	if got := reservations.TotalReserved(); got != 400 {
		t.Errorf("TotalReserved after re-entrant admission = %d, want unchanged 400 (the cull refund's release must hold)", got)
	}
}

func TestEnsureTidepoolGroupReservation_QuorumJudge_UnaffectedByFilterTerm(t *testing.T) {
	s := fakeSchemeWithAll(t)

	quorumReduce := newReduceTaskForReservation("reduce-r9-quorum", "quorum")
	qSib := tidepoolSibling("reduce-r9-quorum-s0", "reduce-r9-quorum", "", "")
	qSib.UID = types.UID("qterm-sib0-uid")

	judgeReduce := newReduceTaskForReservation("reduce-r9-judge", "judge")
	jSib := tidepoolSibling("reduce-r9-judge-s0", "reduce-r9-judge", "", "")
	jSib.UID = types.UID("jterm-sib0-uid")

	c := fake.NewClientBuilder().WithScheme(s).WithObjects(quorumReduce, qSib, judgeReduce, jSib).Build()

	reservations := budget.NewReservationStore()
	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, qSib, 100, nil); err != nil {
		t.Fatalf("quorum: %v", err)
	}
	// quorum group N=2: total stays N*estimate = 200, untouched by the new
	// filter term (reduceIsFilter is false for a quorum reduce).
	if got := reservations.ReservedFor("qterm-sib0-uid"); got != 100 {
		t.Errorf("quorum sibling reservation = %d, want 100 (unaffected by the filter term)", got)
	}

	if _, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, jSib, 100, nil); err != nil {
		t.Fatalf("judge: %v", err)
	}
	// judge group N=2: total stays N*estimate + 1*estimate = 300, untouched
	// by the new filter term (reduceIsFilter is false for a judge reduce).
	if got := reservations.ReservedFor("jterm-sib0-uid"); got != 100 {
		t.Errorf("judge sibling reservation = %d, want 100 (unaffected by the filter term)", got)
	}
	if got := reservations.ReservedFor("reduce-r9-judge-uid"); got != 100 {
		t.Errorf("judge reduce reservation = %d, want 100 (unaffected by the filter term)", got)
	}
}

func TestEnsureTidepoolGroupReservation_NonMember_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "plain-task", Namespace: "default"}}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(task).Build()

	reservations := budget.NewReservationStore()
	blocked, err := ensureTidepoolGroupReservation(context.Background(), c, reservations, nil, task, 100, nil)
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

// ---------- releaseTournamentVerifierReservations (Phase 61 61-12 CR-01) ----------

// TestReleaseTournamentVerifierReservations_ReleasesEverySeatAcrossSiblings
// proves the tournament analog of releaseFilterVerifierReservations (WR-06):
// every sibling's K seat slots (filterVerifierReservationKey(uid)+"-seat"+i,
// seats 0..K-1 — the exact shape ensureTidepoolGroupReservation reserves at
// tidepool_rails.go:425-429) are released, while a slot OUTSIDE the K range
// and the reduce's own merge-stage slot (keyed on the bare reduce UID) are
// left untouched — the merge stage's slot releases elsewhere (61-14).
func TestReleaseTournamentVerifierReservations_ReleasesEverySeatAcrossSiblings(t *testing.T) {
	reservations := budget.NewReservationStore()
	sib0 := tidepoolSibling("reduce-tr1-s0", "reduce-tr1", "", "")
	sib0.UID = types.UID("tr-sib0-uid")
	sib1 := tidepoolSibling("reduce-tr1-s1", "reduce-tr1", "", "")
	sib1.UID = types.UID("tr-sib1-uid")
	siblings := []tideprojectv1alpha3.Task{*sib0, *sib1}

	const k = 2
	for _, sib := range siblings {
		for seat := range k {
			reservations.Reserve(filterVerifierReservationKey(string(sib.UID))+"-seat"+strconv.Itoa(seat), 100)
		}
	}
	// A slot outside the K=2 range and the reduce's own merge-stage slot must
	// be left untouched by a K=2 release.
	reservations.Reserve(filterVerifierReservationKey(string(sib0.UID))+"-seat2", 100)
	reservations.Reserve("reduce-tr1-uid", 100)

	releaseTournamentVerifierReservations(reservations, siblings, k)

	for _, sib := range siblings {
		for seat := range k {
			key := filterVerifierReservationKey(string(sib.UID)) + "-seat" + strconv.Itoa(seat)
			if got := reservations.ReservedFor(key); got != 0 {
				t.Errorf("sibling %s seat %d reservation = %d after release, want 0", sib.Name, seat, got)
			}
		}
	}
	if got := reservations.ReservedFor(filterVerifierReservationKey(string(sib0.UID)) + "-seat2"); got != 100 {
		t.Errorf("out-of-range seat2 reservation = %d, want 100 (untouched — K=2 releases only seats 0..1)", got)
	}
	if got := reservations.ReservedFor("reduce-tr1-uid"); got != 100 {
		t.Errorf("reduce merge-stage slot = %d, want 100 (untouched — the merge stage's own slot releases elsewhere)", got)
	}
}

// TestReleaseTournamentVerifierReservations_AbsentKeyIsNoOp proves releasing
// an already-absent (or never-reserved) seat key is a safe no-op — mirrors
// releaseFilterVerifierReservations' identical overlap-safe contract, so the
// once-only settlement path and the group hard-fail path may both call it on
// the SAME round without either erroring on the other's prior release.
func TestReleaseTournamentVerifierReservations_AbsentKeyIsNoOp(t *testing.T) {
	reservations := budget.NewReservationStore()
	sib0 := tidepoolSibling("reduce-tr2-s0", "reduce-tr2", "", "")
	sib0.UID = types.UID("tr2-sib0-uid")
	siblings := []tideprojectv1alpha3.Task{*sib0}

	releaseTournamentVerifierReservations(reservations, siblings, 2) // never reserved — must not panic

	if got := reservations.TotalReserved(); got != 0 {
		t.Errorf("TotalReserved = %d, want 0", got)
	}
}

// ============================================================
// Part B: Ginkgo envtest coverage for task_controller.go wiring
// ============================================================

// makePlanForTidepool creates a minimal Plan CR (PhaseRef only) so
// expandConfigDeclaredTidepool can set a valid owner ref on every sibling.
func makePlanForTidepool(name, projectName string) *tideprojectv1alpha3.Plan {
	p := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
		Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: "tidepool-rails-phase"},
	}
	Expect(k8sClient.Create(context.Background(), p)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Plan{})
	return p
}

func cleanupPlanForTidepool(name string) {
	_ = k8sClient.Delete(context.Background(), &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
	})
}

// makeTidepoolReduceTask creates a config-declared tidepool Task (the
// authored node that becomes the reduce once expanded).
func makeTidepoolReduceTask(name, planRef, projectName string, tidepool *tideprojectv1alpha3.TidepoolSpec) *tideprojectv1alpha3.Task {
	tk := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/test/children/" + name + ".json",
			Tidepool:            tidepool,
		},
	}
	Expect(k8sClient.Create(context.Background(), tk)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
	return tk
}

// makeTidepoolSiblingTask creates an already-materialized sibling Task
// directly (bypassing expansion), used to simulate an "other group" sharing
// aggregate-cap capacity.
func makeTidepoolSiblingTask(name, planRef, projectName, groupID string, index int) *tideprojectv1alpha3.Task {
	tk := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelProject:       projectName,
				owner.LabelTidepoolGroup: groupID,
				owner.LabelTidepoolRole:  "sibling",
				owner.LabelTidepoolIndex: strconv.Itoa(index),
			},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/test/children/" + name + ".json",
		},
	}
	Expect(k8sClient.Create(context.Background(), tk)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
	return tk
}

// waitForProjectMaxShapeSync polls the manager's cached client until
// Project.Spec.Fanout.MaxShape reflects want, so a subsequent Reconcile call
// is guaranteed to observe the raised ceiling rather than a stale cache read.
func waitForProjectMaxShapeSync(name string, want int32) {
	Eventually(func() int32 {
		var p tideprojectv1alpha3.Project
		if err := mgrClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &p); err != nil {
			return -1
		}
		if p.Spec.Fanout == nil || p.Spec.Fanout.MaxShape == nil {
			return -1
		}
		return *p.Spec.Fanout.MaxShape
	}, 5*time.Second, 50*time.Millisecond).Should(Equal(want))
}

// waitForProjectAggregateCapSync mirrors waitForProjectMaxShapeSync for the
// aggregate-cap field.
func waitForProjectAggregateCapSync(name string, want int32) {
	Eventually(func() int32 {
		var p tideprojectv1alpha3.Project
		if err := mgrClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &p); err != nil {
			return -1
		}
		if p.Spec.Fanout == nil || p.Spec.Fanout.AggregateCap == nil {
			return -1
		}
		return *p.Spec.Fanout.AggregateCap
	}, 5*time.Second, 50*time.Millisecond).Should(Equal(want))
}

var _ = Describe("TaskReconciler config-declared tidepool expansion", Label("envtest", "phase56", "tidepool-rails"), func() {
	ctx := context.Background()

	Describe("within-ceiling shape expands into siblings + reduce", func() {
		const planRef = "plan-tidepool-expand"
		const reduceName = "task-tidepool-expand"
		const projectName = "proj-tidepool-expand"

		BeforeEach(func() {
			makeProjectForTask(projectName)
			makePlanForTidepool(planRef, projectName)
		})
		AfterEach(func() {
			cleanupTask(reduceName)
			cleanupTask(reduceName + "-s0")
			cleanupTask(reduceName + "-s1")
			cleanupTask(reduceName + "-s2")
			cleanupPlanForTidepool(planRef)
			cleanupProject(projectName)
		})

		It("creates 3 sibling Tasks and labels the original as reduce with dependsOn", func() {
			makeTidepoolReduceTask(reduceName, planRef, projectName, &tideprojectv1alpha3.TidepoolSpec{
				N:      3,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
			})

			r := newTaskReconciler(newMapEnvReader())
			name := types.NamespacedName{Name: reduceName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())

			var reduce tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, name, &reduce)).To(Succeed())
			Expect(reduce.Labels[owner.LabelTidepoolRole]).To(Equal("reduce"))
			Expect(reduce.Labels[owner.LabelTidepoolGroup]).To(Equal(reduceName))
			Expect(reduce.Spec.DependsOn).To(ConsistOf(reduceName+"-s0", reduceName+"-s1", reduceName+"-s2"))

			for i := range 3 {
				var sib tideprojectv1alpha3.Task
				sibName := fmt.Sprintf("%s-s%d", reduceName, i)
				Expect(k8sClient.Get(ctx, types.NamespacedName{Name: sibName, Namespace: "default"}, &sib)).To(Succeed())
				Expect(sib.Labels[owner.LabelTidepoolRole]).To(Equal("sibling"))
				Expect(sib.Labels[owner.LabelTidepoolGroup]).To(Equal(reduceName))
				Expect(sib.Spec.Tidepool).To(BeNil())
			}
		})
	})

	Describe("over-ceiling shape parks; raising maxShape clears the park", func() {
		const planRef = "plan-tidepool-park"
		const reduceName = "task-tidepool-park"
		const projectName = "proj-tidepool-park"

		BeforeEach(func() {
			makeProjectForTask(projectName)
			makePlanForTidepool(planRef, projectName)
		})
		AfterEach(func() {
			cleanupTask(reduceName)
			for i := range 8 {
				cleanupTask(fmt.Sprintf("%s-s%d", reduceName, i))
			}
			cleanupPlanForTidepool(planRef)
			cleanupProject(projectName)
		})

		It("parks with TidepoolShapeParked and zero sibling CRs; raising the ceiling proceeds", func() {
			makeTidepoolReduceTask(reduceName, planRef, projectName, &tideprojectv1alpha3.TidepoolSpec{
				N:      8,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
			})

			r := newTaskReconciler(newMapEnvReader())
			name := types.NamespacedName{Name: reduceName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())

			var task tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, name, &task)).To(Succeed())
			Expect(meta.IsStatusConditionTrue(task.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)).To(BeTrue())
			Expect(task.Labels[owner.LabelTidepoolGroup]).To(BeEmpty())

			for i := range 8 {
				var sib tideprojectv1alpha3.Task
				sibErr := k8sClient.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("%s-s%d", reduceName, i), Namespace: "default"}, &sib)
				Expect(apierrors.IsNotFound(sibErr)).To(BeTrue())
			}

			// Raise the Project's fanout.maxShape from the compiled default (5) to 8.
			var project tideprojectv1alpha3.Project
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
			patch := client.MergeFrom(project.DeepCopy())
			newCeiling := int32(8)
			project.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{MaxShape: &newCeiling}
			Expect(k8sClient.Patch(ctx, &project, patch)).To(Succeed())
			waitForProjectMaxShapeSync(projectName, 8)

			Expect(reconcileWithRetry(r.Reconcile, name, 4)).To(Succeed())

			Expect(k8sClient.Get(ctx, name, &task)).To(Succeed())
			Expect(meta.IsStatusConditionFalse(task.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolShapeParked)).To(BeTrue())
			Expect(task.Labels[owner.LabelTidepoolGroup]).To(Equal(reduceName))

			for i := range 8 {
				var sib tideprojectv1alpha3.Task
				Expect(k8sClient.Get(ctx, types.NamespacedName{Name: fmt.Sprintf("%s-s%d", reduceName, i), Namespace: "default"}, &sib)).To(Succeed())
			}
		})
	})
})

var _ = Describe("TaskReconciler sibling dispatch admission — wave-cap hold", Label("envtest", "phase56", "tidepool-rails"), func() {
	ctx := context.Background()

	const planRef = "plan-tidepool-cap"
	const reduceName = "task-tidepool-cap"
	const otherGroup = "task-tidepool-cap-other"
	const projectName = "proj-tidepool-cap"

	BeforeEach(func() {
		makeProjectForTask(projectName)
		makePlanForTidepool(planRef, projectName)
	})
	AfterEach(func() {
		cleanupTask(reduceName)
		cleanupTask(reduceName + "-s0")
		cleanupTask(reduceName + "-s1")
		cleanupTask(otherGroup + "-s0")
		cleanupTask(otherGroup + "-s1")
		cleanupPlanForTidepool(planRef)
		cleanupProject(projectName)
	})

	It("holds sibling dispatch at the aggregate cap and clears once other-group siblings drain", func() {
		// Lower the aggregate cap to 2 for a tight, deterministic test.
		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
		patch := client.MergeFrom(project.DeepCopy())
		cap2 := int32(2)
		project.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{AggregateCap: &cap2}
		Expect(k8sClient.Patch(ctx, &project, patch)).To(Succeed())
		waitForProjectAggregateCapSync(projectName, 2)

		// Other group: 2 already-materialized, non-terminal siblings.
		makeTidepoolSiblingTask(otherGroup+"-s0", planRef, projectName, otherGroup, 0)
		makeTidepoolSiblingTask(otherGroup+"-s1", planRef, projectName, otherGroup, 1)

		// Target group: 2 siblings via config-declared expansion.
		makeTidepoolReduceTask(reduceName, planRef, projectName, &tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 1},
		})
		r := newTaskReconciler(newMapEnvReader())
		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed()) // expands into 2 siblings

		sib0Key := types.NamespacedName{Name: reduceName + "-s0", Namespace: "default"}
		_, err := reconcileWithRetryResult(r.Reconcile, sib0Key, 4)
		Expect(err).NotTo(HaveOccurred())

		var sib0 tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, sib0Key, &sib0)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(sib0.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)).To(BeTrue())

		var job batchv1.Job
		jobErr := k8sClient.Get(ctx, types.NamespacedName{Name: podjob.JobName(sib0.UID, 1), Namespace: "default"}, &job)
		Expect(apierrors.IsNotFound(jobErr)).To(BeTrue())

		// Drain the other group's siblings to terminal.
		markTaskSucceeded(otherGroup + "-s0")
		markTaskSucceeded(otherGroup + "-s1")

		_, err = reconcileWithRetryResult(r.Reconcile, sib0Key, 4)
		Expect(err).NotTo(HaveOccurred())

		Expect(k8sClient.Get(ctx, sib0Key, &sib0)).To(Succeed())
		Expect(meta.IsStatusConditionFalse(sib0.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)).To(BeTrue())
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: podjob.JobName(sib0.UID, sib0.Status.Attempt), Namespace: "default"}, &job)).To(Succeed())
	})
})
