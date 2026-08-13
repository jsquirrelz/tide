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

// tidepool_test.go — Phase 56 Plan 06 coverage for tidepool.go's convergence
// semantics:
//
//	Part A: plain Go unit tests (fake client, no envtest) for
//	computeTidepoolReadiness, countQuorumApprovals, failTidepoolGroup,
//	succeedTidepoolQuorum, and the D-09 setFailureHaltIfNeeded absorption
//	guard — mirroring artifact_push_test.go / task_controller_extracted_test.go's
//	fast pure-function style.
//
//	Part B: Ginkgo envtest coverage (real Reconcile) for the
//	checkReadinessGates wiring, the quorum in-controller completion (zero
//	Jobs), group-failure's OQ-1 BoundaryDetected denial, the judge-strategy
//	park, and the conservative FailureProfile absorption/halt-raise pair —
//	mirroring tidepool_rails_test.go's Part B shape.
package controller

import (
	"context"
	"fmt"
	"testing"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
)

// ============================================================
// Part A: plain Go unit tests (fake client / pure functions)
// ============================================================

// ---------- computeTidepoolReadiness (Task 1, D-08) ----------

func tidepoolSiblingPhase(phase string) tideprojectv1alpha3.Task {
	return tideprojectv1alpha3.Task{Status: tideprojectv1alpha3.TaskStatus{Phase: phase}}
}

func TestComputeTidepoolReadiness_NotAllTerminal_OrdinaryRequeue(t *testing.T) {
	r := &TaskReconciler{}
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseRunning),
	}
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	if ready {
		t.Error("expected ready=false: not every sibling has reached a terminal phase")
	}
	if groupFailed {
		t.Error("expected groupFailed=false: not-all-terminal is an ordinary requeue, never a failure")
	}
}

func TestComputeTidepoolReadiness_FailedButTolerated_DispatchesReduce(t *testing.T) {
	r := &TaskReconciler{}
	// computeGlobalIndegree's Succeeded-only + permanent-on-Failed rule would
	// deadlock forever on this exact shape — the anti-deadlock case D-08
	// exists to fix.
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseFailed),
	}
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	if !ready {
		t.Error("expected ready=true: 2 succeeded >= minSuccess=2, the Failed sibling is tolerated")
	}
	if groupFailed {
		t.Error("expected groupFailed=false")
	}
}

func TestComputeTidepoolReadiness_BelowMinSuccess_GroupFailed(t *testing.T) {
	r := &TaskReconciler{}
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseFailed),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseFailed),
	}
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	if ready {
		t.Error("expected ready=false: 1 succeeded < minSuccess=2")
	}
	if !groupFailed {
		t.Error("expected groupFailed=true")
	}
}

func TestComputeTidepoolReadiness_EmptySiblings_ChildlessContract(t *testing.T) {
	r := &TaskReconciler{}
	ready, groupFailed := r.computeTidepoolReadiness(nil, 2)
	if ready || groupFailed {
		t.Errorf("expected (false, false) for a vacuous (empty) group; got (%v, %v)", ready, groupFailed)
	}
}

func TestComputeTidepoolReadiness_Culled_CountsAsTerminal_NeverSucceeded(t *testing.T) {
	r := &TaskReconciler{}
	// F2: a culled sibling (OVR-01 human-decided terminal) must count toward
	// terminal so the group's reduce CR reaches a decision instead of
	// requeueing on the ordinary 10s park forever — but never toward
	// succeeded, since the operator explicitly stopped that candidate.
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseCulled),
	}
	if got := tidepoolTerminalCount(siblings); got != 3 {
		t.Errorf("expected tidepoolTerminalCount=3 (Culled counts as terminal for the D-15 log line); got %d", got)
	}
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	if !ready {
		t.Error("expected ready=true: 2 succeeded >= minSuccess=2, the Culled sibling is terminal and tolerated")
	}
	if groupFailed {
		t.Error("expected groupFailed=false")
	}
}

func TestComputeTidepoolReadiness_CulledBelowMinSuccess_GroupFailed(t *testing.T) {
	r := &TaskReconciler{}
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseCulled),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseCulled),
	}
	ready, groupFailed := r.computeTidepoolReadiness(siblings, 2)
	if ready {
		t.Error("expected ready=false: 1 succeeded < minSuccess=2")
	}
	if !groupFailed {
		t.Error("expected groupFailed=true: a culled sibling is terminal but never satisfies minSuccess, so the group fails cleanly instead of spinning")
	}
}

// ---------- countQuorumApprovals (Task 2, D-05) ----------

func TestCountQuorumApprovals_NoRecordedVerdict_CountsAsApproval(t *testing.T) {
	siblings := []tideprojectv1alpha3.Task{tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded)}
	if got := countQuorumApprovals(siblings); got != 1 {
		t.Errorf("countQuorumApprovals = %d, want 1 (no recorded verdict counts as approval — D-14.1 stub compatibility)", got)
	}
}

func TestCountQuorumApprovals_ApprovedVerdict_Counts(t *testing.T) {
	s := tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded)
	s.Status.LoopStatus.LastEvaluation = &tideprojectv1alpha3.EvaluationSummary{Decision: "APPROVED"}
	if got := countQuorumApprovals([]tideprojectv1alpha3.Task{s}); got != 1 {
		t.Errorf("countQuorumApprovals = %d, want 1", got)
	}
}

func TestCountQuorumApprovals_RepairableVerdict_DoesNotCount(t *testing.T) {
	s := tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded)
	s.Status.LoopStatus.LastEvaluation = &tideprojectv1alpha3.EvaluationSummary{Decision: "REPAIRABLE"}
	if got := countQuorumApprovals([]tideprojectv1alpha3.Task{s}); got != 0 {
		t.Errorf("countQuorumApprovals = %d, want 0 (an operator override that Succeeded a REPAIRABLE-verdicted sibling does not retroactively count as approval)", got)
	}
}

func TestCountQuorumApprovals_NonSucceeded_NeverCounts(t *testing.T) {
	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseFailed),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseRunning),
	}
	if got := countQuorumApprovals(siblings); got != 0 {
		t.Errorf("countQuorumApprovals = %d, want 0", got)
	}
}

// ---------- failTidepoolGroup / succeedTidepoolQuorum (Task 2) ----------

func newTidepoolReduceFixture(name, strategy string, minSuccess int32) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: types.UID(name + "-uid")},
		Spec: tideprojectv1alpha3.TaskSpec{
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      2,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: strategy, MinSuccess: minSuccess},
			},
		},
	}
}

func TestFailTidepoolGroup_StampsFailedConditionEventAndReleasesReservation(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newTidepoolReduceFixture("reduce-fail1", "quorum", 2)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce).WithStatusSubresource(reduce).Build()

	recorder := record.NewFakeRecorder(10)
	reservations := budget.NewReservationStore()
	reservations.Reserve("reduce-fail1-uid", 300) // non-zero sentinel so Release is observable

	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{Recorder: recorder, Reservations: reservations}}

	siblings := []tideprojectv1alpha3.Task{
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded),
		tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseFailed),
	}
	if err := r.failTidepoolGroup(context.Background(), reduce, siblings); err != nil {
		t.Fatalf("failTidepoolGroup: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-fail1", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseFailed {
		t.Errorf("Phase = %q, want Failed", got.Status.Phase)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
	if cond == nil || cond.Status != metav1.ConditionTrue || cond.Reason != tideprojectv1alpha3.ReasonTidepoolGroupFailed {
		t.Fatalf("expected Failed condition with Reason=%q; got %v", tideprojectv1alpha3.ReasonTidepoolGroupFailed, cond)
	}
	select {
	case ev := <-recorder.Events:
		if !containsStr(ev, "Warning") {
			t.Errorf("expected a Warning event; got %q", ev)
		}
	default:
		t.Error("expected a recorded event")
	}
	if got := reservations.ReservedFor("reduce-fail1-uid"); got != 0 {
		t.Errorf("expected the reduce's reservation released (D-13 close-out); ReservedFor = %d", got)
	}
}

func TestSucceedTidepoolQuorum_StampsSucceededAndReleasesReservation(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newTidepoolReduceFixture("reduce-ok1", "quorum", 2)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(reduce).WithStatusSubresource(reduce).Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve("reduce-ok1-uid", 0) // quorum reserved 0 at admission (56-05)

	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{Reservations: reservations}}

	carry, winner, err := r.succeedTidepoolQuorum(context.Background(), reduce, nil, nil)
	if err != nil {
		t.Fatalf("succeedTidepoolQuorum: %v", err)
	}
	if carry != carryViaBranch {
		t.Errorf("carry = %v, want carryViaBranch (no siblings supplied, no rung product to evaluate)", carry)
	}
	if winner != nil {
		t.Errorf("winner = %+v, want nil (no siblings supplied)", winner)
	}
	if err := r.finalizeTidepoolQuorumSucceeded(context.Background(), reduce); err != nil {
		t.Fatalf("finalizeTidepoolQuorumSucceeded: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-ok1", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseSucceeded {
		t.Errorf("Phase = %q, want Succeeded", got.Status.Phase)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionSucceeded)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Fatalf("expected Succeeded condition; got %v", cond)
	}
	if got.Status.CompletedAt == nil {
		t.Error("expected CompletedAt to be stamped")
	}
	if reservations.TotalReserved() != 0 {
		t.Errorf("expected zero total reservations after release; got %d", reservations.TotalReserved())
	}
}

// ---------- pickQuorumWinner / winner stamping (Phase 56 Plan 07 D-07) ----------

// TestPickQuorumWinner_PicksLexicographicallyFirstApprover asserts the
// deterministic tie-break: among Succeeded siblings countQuorumApprovals
// would count as approvals, the lexicographically-first NAME wins — a
// Failed sibling is never a candidate.
func TestPickQuorumWinner_PicksLexicographicallyFirstApprover(t *testing.T) {
	siblings := []tideprojectv1alpha3.Task{
		{ObjectMeta: metav1.ObjectMeta{Name: "b"}, Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded}},
		{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded}},
		{ObjectMeta: metav1.ObjectMeta{Name: "c"}, Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseFailed}},
	}
	got := pickQuorumWinner(siblings)
	if got == nil || got.Name != "a" {
		t.Fatalf("pickQuorumWinner: got %+v, want sibling named %q", got, "a")
	}
}

// TestPickQuorumWinner_NoApprovingSibling_ReturnsNil asserts the defensive
// nil return when no sibling approves (unreachable from
// succeedTidepoolQuorum's own call site, which only runs once approvals >=
// minSuccess >= 1, but guarded rather than assumed).
func TestPickQuorumWinner_NoApprovingSibling_ReturnsNil(t *testing.T) {
	siblings := []tideprojectv1alpha3.Task{
		{ObjectMeta: metav1.ObjectMeta{Name: "a"}, Status: tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseFailed}},
	}
	if got := pickQuorumWinner(siblings); got != nil {
		t.Errorf("pickQuorumWinner: got %+v, want nil", got)
	}
}

// TestPickQuorumWinner_RepairableVerdict_NotChosen asserts that a Succeeded
// sibling carrying a REPAIRABLE verdict (an operator override) is never
// chosen as the winner — mirrors countQuorumApprovals' own non-counting
// treatment of a REPAIRABLE/BLOCKED-verdicted Succeeded sibling.
func TestPickQuorumWinner_RepairableVerdict_NotChosen(t *testing.T) {
	s := tidepoolSiblingPhase(tideprojectv1alpha3.LevelPhaseSucceeded)
	s.Name = "repairable-sib"
	s.Status.LoopStatus.LastEvaluation = &tideprojectv1alpha3.EvaluationSummary{Decision: "REPAIRABLE"}
	if got := pickQuorumWinner([]tideprojectv1alpha3.Task{s}); got != nil {
		t.Errorf("pickQuorumWinner: got %+v, want nil (REPAIRABLE verdict never counts as an approval)", got)
	}
}

// TestSucceedTidepoolQuorum_StampsWinnerOnFirstApprovingSibling asserts the
// D-07 fix this plan makes: succeedTidepoolQuorum stamps LabelTidepoolWinner
// on pickQuorumWinner's deterministic selection BEFORE marking the reduce CR
// Succeeded — without this stamp, git_writer.go's winner-only
// succeededTaskBranches filter would exclude EVERY quorum group's Succeeded
// siblings from the run branch (Assumption A2: "the integration rule stays
// uniform" across both reduce classes).
func TestSucceedTidepoolQuorum_StampsWinnerOnFirstApprovingSibling(t *testing.T) {
	s := fakeSchemeWithAll(t)
	reduce := newTidepoolReduceFixture("reduce-ok2", "quorum", 1)
	sibS0 := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "reduce-ok2-s0", Namespace: "default", UID: types.UID("s0-uid")},
		Status:     tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
	sibS1 := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "reduce-ok2-s1", Namespace: "default", UID: types.UID("s1-uid")},
		Status:     tideprojectv1alpha3.TaskStatus{Phase: tideprojectv1alpha3.LevelPhaseSucceeded},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(reduce, sibS0, sibS1).
		WithStatusSubresource(reduce, sibS0, sibS1).
		Build()

	reservations := budget.NewReservationStore()
	reservations.Reserve("reduce-ok2-uid", 0)

	r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{Reservations: reservations}}

	siblings := []tideprojectv1alpha3.Task{*sibS1, *sibS0} // deliberately out of name order
	carry, winner, err := r.succeedTidepoolQuorum(context.Background(), reduce, nil, siblings)
	if err != nil {
		t.Fatalf("succeedTidepoolQuorum: %v", err)
	}
	if carry != carryViaBranch {
		t.Errorf("carry = %v, want carryViaBranch (neither sibling carries a rung — D-A4 executor path)", carry)
	}
	if winner == nil || winner.Name != "reduce-ok2-s0" {
		t.Errorf("winner = %+v, want the lexicographically-first sibling reduce-ok2-s0", winner)
	}

	var gotWinner tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-ok2-s0", Namespace: "default"}, &gotWinner); err != nil {
		t.Fatalf("get winner: %v", err)
	}
	if gotWinner.Labels[owner.LabelTidepoolWinner] != "true" {
		t.Errorf("expected LabelTidepoolWinner=true on the lexicographically-first sibling; got labels %v", gotWinner.Labels)
	}

	var gotOther tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Name: "reduce-ok2-s1", Namespace: "default"}, &gotOther); err != nil {
		t.Fatalf("get non-winner: %v", err)
	}
	if gotOther.Labels[owner.LabelTidepoolWinner] == "true" {
		t.Errorf("expected the non-selected sibling to carry no winner label; got labels %v", gotOther.Labels)
	}
}

// ---------- setFailureHaltIfNeeded D-09 tidepool guard ----------

func newConservativeProjectFixture(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
			FailureProfile: tideprojectv1alpha3.FailureProfileConservative,
		},
	}
}

func TestSetFailureHaltIfNeeded_TidepoolSibling_Absorbed(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newConservativeProjectFixture("tp-sib-proj")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project).WithStatusSubresource(project).Build()

	sibling := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name: "sib-task", Namespace: "default",
			Labels: map[string]string{owner.LabelTidepoolRole: "sibling"},
		},
	}

	if err := setFailureHaltIfNeeded(context.Background(), c, project, sibling, time.Time{}); err != nil {
		t.Fatalf("setFailureHaltIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: "tp-sib-proj", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if meta.IsStatusConditionTrue(got.Status.Conditions, tideprojectv1alpha3.ConditionFailureHalt) {
		t.Error("expected NO FailureHalt for a tolerated tidepool sibling death (D-09 absorption)")
	}
}

func TestSetFailureHaltIfNeeded_TidepoolReduce_NotAbsorbed(t *testing.T) {
	s := fakeSchemeWithAll(t)
	project := newConservativeProjectFixture("tp-reduce-proj")
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(project).WithStatusSubresource(project).Build()

	reduce := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name: "reduce-task", Namespace: "default",
			Labels: map[string]string{owner.LabelTidepoolRole: "reduce"},
		},
	}

	if err := setFailureHaltIfNeeded(context.Background(), c, project, reduce, time.Time{}); err != nil {
		t.Fatalf("setFailureHaltIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Name: "tp-reduce-proj", Namespace: "default"}, &got); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if !meta.IsStatusConditionTrue(got.Status.Conditions, tideprojectv1alpha3.ConditionFailureHalt) {
		t.Error("expected FailureHalt raised for a reduce CR's own group failure (D-09: the group outcome halts exactly like an ordinary task failure)")
	}
}

// ============================================================
// Part B: Ginkgo envtest coverage (real Reconcile)
// ============================================================

// makeTidepoolGroup creates an ALREADY-EXPANDED tidepool group directly — a
// reduce CR + N sibling CRs, labels/dependsOn stamped exactly as
// reporter.ExpandTidepool would produce — so these specs exercise
// checkReadinessGates' readiness wiring and Task 2's quorum/failure
// execution without re-exercising the config-declared expansion path
// (already covered by tidepool_rails_test.go's Part B).
func makeTidepoolGroup(reduceName, planRef, projectName, strategy string, n, minSuccess int32) *tideprojectv1alpha3.Task {
	siblingNames := make([]string, n)
	for i := range n {
		siblingNames[i] = fmt.Sprintf("%s-s%d", reduceName, i)
	}
	for i, sn := range siblingNames {
		makeTidepoolSiblingTask(sn, planRef, projectName, reduceName, i)
	}

	reduce := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      reduceName,
			Namespace: "default",
			Labels: map[string]string{
				owner.LabelProject:       projectName,
				owner.LabelTidepoolGroup: reduceName,
				owner.LabelTidepoolRole:  "reduce",
			},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/test/children/" + reduceName + ".json",
			DependsOn:           siblingNames,
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      n,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: strategy, MinSuccess: minSuccess},
			},
		},
	}
	Expect(k8sClient.Create(context.Background(), reduce)).To(Succeed())
	waitForCacheSync(reduceName, "default", &tideprojectv1alpha3.Task{})
	return reduce
}

// setTidepoolTaskPhase patches a Task's status Phase directly (mirrors
// markTaskSucceeded's shape, generalized to any phase) and waits for the
// manager cache to reflect it.
func setTidepoolTaskPhase(name, phase string) {
	task := &tideprojectv1alpha3.Task{}
	Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, task)).To(Succeed())
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.Phase = phase
	Expect(k8sClient.Status().Patch(context.Background(), task, patch)).To(Succeed())
	Eventually(func() string {
		var got tideprojectv1alpha3.Task
		if err := mgrClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &got); err != nil {
			return ""
		}
		return got.Status.Phase
	}, 5*time.Second, 50*time.Millisecond).Should(Equal(phase))
}

// setTidepoolTaskVerdict patches a Task's LoopStatus.LastEvaluation.Decision
// directly (simulating a recorded verify-loop verdict without driving the
// full verify dispatch machinery) and waits for cache sync.
func setTidepoolTaskVerdict(name, decision string) {
	task := &tideprojectv1alpha3.Task{}
	Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, task)).To(Succeed())
	patch := client.MergeFrom(task.DeepCopy())
	task.Status.LoopStatus.LastEvaluation = &tideprojectv1alpha3.EvaluationSummary{Decision: decision}
	Expect(k8sClient.Status().Patch(context.Background(), task, patch)).To(Succeed())
	Eventually(func() string {
		var got tideprojectv1alpha3.Task
		if err := mgrClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &got); err != nil {
			return ""
		}
		if got.Status.LoopStatus.LastEvaluation == nil {
			return ""
		}
		return got.Status.LoopStatus.LastEvaluation.Decision
	}, 5*time.Second, 50*time.Millisecond).Should(Equal(decision))
}

func cleanupTidepoolGroup(reduceName string, n int32) {
	cleanupTask(reduceName)
	for i := range n {
		cleanupTask(fmt.Sprintf("%s-s%d", reduceName, i))
	}
}

var _ = Describe("TaskReconciler tidepool reduce readiness wiring (D-08/D-04/D-05)", Label("envtest", "phase56", "tidepool"), func() {
	ctx := context.Background()

	Describe("not-all-terminal parks Pending with AwaitingDispatch", func() {
		const planRef = "plan-tp-notall"
		const reduceName = "task-tp-notall"
		const projectName = "proj-tp-notall"

		BeforeEach(func() {
			makeProjectForTask(projectName)
			makePlanForTidepool(planRef, projectName)
		})
		AfterEach(func() {
			cleanupTidepoolGroup(reduceName, 3)
			cleanupPlanForTidepool(planRef)
			cleanupProject(projectName)
		})

		It("stays Pending on a bounded 10s requeue while one sibling is still non-terminal", func() {
			makeTidepoolGroup(reduceName, planRef, projectName, "quorum", 3, 2)
			markTaskSucceeded(reduceName + "-s0")
			markTaskSucceeded(reduceName + "-s1")
			// s2 stays at its initial "" (non-terminal) phase.

			r := newTaskReconciler(newMapEnvReader())
			reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
			result, err := reconcileWithRetryResult(r.Reconcile, reduceKey, 3)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(Equal(10 * time.Second))

			var reduce tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &reduce)).To(Succeed())
			Expect(reduce.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending))
			cond := meta.FindStatusCondition(reduce.Status.Conditions, tideprojectv1alpha3.ConditionReconciling)
			Expect(cond).NotTo(BeNil())
			Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonAwaitingDispatch))
		})
	})

	Describe("Failed-but-tolerated sibling converges the quorum reduce with zero Jobs", func() {
		const planRef = "plan-tp-quorum"
		const reduceName = "task-tp-quorum"
		const projectName = "proj-tp-quorum"

		BeforeEach(func() {
			makeProjectForTask(projectName)
			makePlanForTidepool(planRef, projectName)
		})
		AfterEach(func() {
			cleanupTidepoolGroup(reduceName, 3)
			cleanupPlanForTidepool(planRef)
			cleanupProject(projectName)
		})

		It("stamps the reduce Succeeded in-controller — the anti-deadlock case computeGlobalIndegree would never dispatch", func() {
			reduce := makeTidepoolGroup(reduceName, planRef, projectName, "quorum", 3, 2)
			markTaskSucceeded(reduceName + "-s0")
			markTaskSucceeded(reduceName + "-s1")
			setTidepoolTaskPhase(reduceName+"-s2", tideprojectv1alpha3.LevelPhaseFailed)

			r := newTaskReconciler(newMapEnvReader())
			r.Deps.Reservations = budget.NewReservationStore()
			r.Deps.Reservations.Reserve(string(reduce.UID), 0)

			reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
			cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionSucceeded)
			Expect(cond).NotTo(BeNil())

			// D-04: the deterministic quorum reduce completes with NO billable Job.
			var job batchv1.Job
			jobErr := k8sClient.Get(ctx, types.NamespacedName{Name: podjob.JobName(got.UID, 1), Namespace: "default"}, &job)
			Expect(apierrors.IsNotFound(jobErr)).To(BeTrue())

			Expect(r.Deps.Reservations.ReservedFor(string(got.UID))).To(Equal(int64(0)))
		})
	})

	Describe("group failure rides the EXISTING BoundaryDetected denial (OQ-1)", func() {
		const planRef = "plan-tp-groupfail"
		const reduceName = "task-tp-groupfail"
		const projectName = "proj-tp-groupfail"

		BeforeEach(func() {
			makeProjectForTask(projectName)
			makePlanForTidepool(planRef, projectName)
		})
		AfterEach(func() {
			cleanupTidepoolGroup(reduceName, 3)
			cleanupPlanForTidepool(planRef)
			cleanupProject(projectName)
		})

		It("stamps ReasonTidepoolGroupFailed and the owning Plan never reaches Succeeded", func() {
			reduce := makeTidepoolGroup(reduceName, planRef, projectName, "quorum", 3, 2)

			var plan tideprojectv1alpha3.Plan
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: planRef, Namespace: "default"}, &plan)).To(Succeed())
			patch := client.MergeFrom(reduce.DeepCopy())
			Expect(owner.EnsureOwnerRef(reduce, &plan, k8sClient.Scheme())).To(Succeed())
			Expect(k8sClient.Patch(ctx, reduce, patch)).To(Succeed())
			waitForCacheSync(reduceName, "default", &tideprojectv1alpha3.Task{})

			markTaskSucceeded(reduceName + "-s0")
			setTidepoolTaskPhase(reduceName+"-s1", tideprojectv1alpha3.LevelPhaseFailed)
			setTidepoolTaskPhase(reduceName+"-s2", tideprojectv1alpha3.LevelPhaseFailed)

			r := newTaskReconciler(newMapEnvReader())
			reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
			cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
			Expect(cond).NotTo(BeNil())
			Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonTidepoolGroupFailed))

			// OQ-1: zero new propagation code — the EXISTING BoundaryDetected
			// denies succession while the reduce (now one of the Plan's owned
			// Task children) is non-Succeeded. git diff internal/gates/ is empty.
			boundaryOK, bErr := gates.BoundaryDetected(ctx, k8sClient, &plan, "Task")
			Expect(bErr).NotTo(HaveOccurred())
			Expect(boundaryOK).To(BeFalse())
		})

		It("fails the quorum vote when recorded verdicts fall below minSuccess even though raw succeeded meets it", func() {
			makeTidepoolGroup(reduceName, planRef, projectName, "quorum", 3, 2)
			markTaskSucceeded(reduceName + "-s0")
			// An operator override Succeeded a REPAIRABLE-verdicted sibling — it
			// does not retroactively count as a quorum approval.
			setTidepoolTaskVerdict(reduceName+"-s0", "REPAIRABLE")
			markTaskSucceeded(reduceName + "-s1")
			setTidepoolTaskPhase(reduceName+"-s2", tideprojectv1alpha3.LevelPhaseFailed)
			// Readiness: succeeded=2 >= minSuccess=2 -> ready=true, groupFailed=false.
			// Quorum: approvals=1 (only s1, no recorded verdict) < minSuccess=2 -> fails.

			r := newTaskReconciler(newMapEnvReader())
			reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
			cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
			Expect(cond).NotTo(BeNil())
			Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonTidepoolGroupFailed))
		})
	})

	Describe("judge strategy dispatches a normal subagent Job (Phase 56 Plan 07 D-04)", func() {
		const planRef = "plan-tp-judge"
		const reduceName = "task-tp-judge"
		const projectName = "proj-tp-judge"

		BeforeEach(func() {
			makeProjectForTask(projectName)
			makePlanForTidepool(planRef, projectName)
		})
		AfterEach(func() {
			cleanupTidepoolGroup(reduceName, 2)
			cleanupPlanForTidepool(planRef)
			cleanupProject(projectName)
		})

		It("dispatches ONE Job through the existing envelope seam and transitions to Running instead of parking", func() {
			reduce := makeTidepoolGroup(reduceName, planRef, projectName, "judge", 2, 2)
			markTaskSucceeded(reduceName + "-s0")
			markTaskSucceeded(reduceName + "-s1")

			r := newTaskReconciler(newMapEnvReader())
			r.Deps.Reservations = budget.NewReservationStore()
			r.Deps.Reservations.Reserve(string(reduce.UID), 0)

			reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning),
				"the judge dispatch must transition Running, not park Pending")

			// D-04: exactly ONE normal subagent Job — the SAME JobName(uid,
			// attempt) function/Kind an ordinary executor dispatch uses (no
			// new dispatch machinery), and Role=="reduce" on its envelope.
			var job batchv1.Job
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: podjob.JobName(got.UID, 1), Namespace: "default"}, &job)).To(Succeed())
			Expect(job.Labels).To(HaveKeyWithValue("tideproject.k8s/role", "executor"))
		})

		// dispatchAndComplete drives the judge reduce through both reconcile
		// passes: the first dispatches the Job and transitions Running; the
		// second (after the Job is faked terminal and envReader carries the
		// judge's EnvelopeOut) consumes the completion via
		// handleTidepoolJudgeCompletion.
		dispatchAndComplete := func(reduce *tideprojectv1alpha3.Task, out pkgdispatch.EnvelopeOut) *TaskReconciler {
			envReader := newMapEnvReader()
			r := newTaskReconciler(envReader)
			r.Deps.Reservations = budget.NewReservationStore()
			r.Deps.Reservations.Reserve(string(reduce.UID), 0)

			reduceKey := types.NamespacedName{Name: reduce.Name, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

			var running tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &running)).To(Succeed())
			Expect(running.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

			Expect(makeFakeJobTerminal(ctx, k8sClient, podjob.JobName(running.UID, 1), "default", true)).To(Succeed())
			envReader.SetOut(string(running.UID), out)

			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())
			return r
		}

		It("stamps exactly one LabelTidepoolWinner and the reduce goes Succeeded on a valid winner", func() {
			reduce := makeTidepoolGroup(reduceName, planRef, projectName, "judge", 2, 2)
			markTaskSucceeded(reduceName + "-s0")
			markTaskSucceeded(reduceName + "-s1")

			dispatchAndComplete(reduce, pkgdispatch.EnvelopeOut{
				ExitCode:       0,
				TerminalReason: pkgdispatch.TerminalReasonCompleted,
				CompletedAt:    time.Now().UTC(),
				Reduce:         &pkgdispatch.ReduceOutcome{Winner: reduceName + "-s0"},
			})

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: reduceName, Namespace: "default"}, &got)).To(Succeed())
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

			var winner tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: reduceName + "-s0", Namespace: "default"}, &winner)).To(Succeed())
			Expect(winner.Labels).To(HaveKeyWithValue(owner.LabelTidepoolWinner, "true"))

			var loser tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: reduceName + "-s1", Namespace: "default"}, &loser)).To(Succeed())
			Expect(loser.Labels).NotTo(HaveKeyWithValue(owner.LabelTidepoolWinner, "true"))
		})

		DescribeTable("fails the group with zero winner labels stamped on an invalid winner (D-08/D-09 fail-closed)",
			func(winner string) {
				// minSuccess=1 (not 2): readiness only requires the ONE
				// Succeeded sibling to reach the judge dispatch at all — a
				// higher threshold would fail the group at the READINESS
				// gate (computeTidepoolReadiness), before the judge Job (and
				// its own independent winner-validation fail-closed path
				// this test exercises) ever dispatches.
				reduce := makeTidepoolGroup(reduceName, planRef, projectName, "judge", 2, 1)
				markTaskSucceeded(reduceName + "-s0")
				setTidepoolTaskPhase(reduceName+"-s1", tideprojectv1alpha3.LevelPhaseFailed)

				dispatchAndComplete(reduce, pkgdispatch.EnvelopeOut{
					ExitCode:       0,
					TerminalReason: pkgdispatch.TerminalReasonCompleted,
					CompletedAt:    time.Now().UTC(),
					Reduce:         &pkgdispatch.ReduceOutcome{Winner: winner},
				})

				var got tideprojectv1alpha3.Task
				Expect(k8sClient.Get(ctx, types.NamespacedName{Name: reduceName, Namespace: "default"}, &got)).To(Succeed())
				Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
				cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
				Expect(cond).NotTo(BeNil())
				Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonTidepoolGroupFailed))

				for _, name := range []string{reduceName + "-s0", reduceName + "-s1"} {
					var sib tideprojectv1alpha3.Task
					Expect(k8sClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &sib)).To(Succeed())
					Expect(sib.Labels).NotTo(HaveKeyWithValue(owner.LabelTidepoolWinner, "true"),
						"no sibling may carry the winner label when the winner relay is invalid")
				}
			},
			Entry("empty winner", ""),
			Entry("non-member winner", "task-tp-judge-nonexistent"),
			Entry("Failed-sibling winner", reduceName+"-s1"),
		)
	})
})

var _ = Describe("TaskReconciler tidepool conservative FailureProfile absorption (D-09)", Label("envtest", "phase56", "tidepool"), func() {
	ctx := context.Background()

	const planRef = "plan-tp-halt"
	const reduceName = "task-tp-halt"
	const projectName = "proj-tp-halt"

	BeforeEach(func() {
		proj := newConservativeProjectFixture(projectName)
		Expect(k8sClient.Create(ctx, proj)).To(Succeed())
		waitForCacheSync(projectName, "default", &tideprojectv1alpha3.Project{})
		makePlanForTidepool(planRef, projectName)
	})
	AfterEach(func() {
		cleanupTidepoolGroup(reduceName, 3)
		cleanupPlanForTidepool(planRef)
		cleanupProject(projectName)
	})

	It("absorbs a tolerated sibling failure but raises FailureHalt once the group itself fails", func() {
		makeTidepoolGroup(reduceName, planRef, projectName, "quorum", 3, 2)

		// Tolerated sibling death: minSuccess=2 is still reachable by the other two.
		setTidepoolTaskPhase(reduceName+"-s2", tideprojectv1alpha3.LevelPhaseFailed)

		r := newTaskReconciler(newMapEnvReader())
		sibKey := types.NamespacedName{Name: reduceName + "-s2", Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, sibKey, 2)).To(Succeed())

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionFailureHalt)).To(BeFalse(),
			"D-09: a tolerated tidepool sibling death must not halt the project")

		// Now the group itself fails: only 1 of 3 ever succeeds (< minSuccess=2).
		markTaskSucceeded(reduceName + "-s0")
		setTidepoolTaskPhase(reduceName+"-s1", tideprojectv1alpha3.LevelPhaseFailed)

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var reduce tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &reduce)).To(Succeed())
		Expect(reduce.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))

		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionFailureHalt)).To(BeTrue(),
			"D-09: the group's own failure halts the project exactly like an ordinary task failure")
	})
})

// Phase 57 D-01: a shadow-pair group (Rung="plan", per-sibling
// SiblingOverrides) dispatches each sibling as a genuine planner at the
// rung, on its own overridden image — the dispatch half of SC3. Mirrors
// tidepool_rails_test.go's "within-ceiling shape expands into siblings +
// reduce" shape, extended with the rung/override assertions this plan adds.
var _ = Describe("TaskReconciler tidepool shadow-pair dispatch (Phase 57 D-01)", Label("envtest", "phase57", "tidepool"), func() {
	ctx := context.Background()

	const planRef = "plan-tp-shadow"
	const reduceName = "task-tp-shadow"
	const projectName = "proj-tp-shadow"
	const cliRef = "ghcr.io/tide/cli-executor:test"
	const lgRef = "ghcr.io/tide/langgraph-planner:test"

	BeforeEach(func() {
		makeProjectForTask(projectName)
		makePlanForTidepool(planRef, projectName)
	})
	AfterEach(func() {
		cleanupTidepoolGroup(reduceName, 2)
		cleanupPlanForTidepool(planRef)
		cleanupProject(projectName)
	})

	It("expands into two rung-marked siblings carrying their own image override, and leaves the reduce CR untouched", func() {
		makeTidepoolReduceTask(reduceName, planRef, projectName, &tideprojectv1alpha3.TidepoolSpec{
			N:    2,
			Rung: "plan",
			SiblingOverrides: []tideprojectv1alpha3.DispatchOverride{
				{Image: cliRef},
				{Image: lgRef},
			},
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
		})

		r := newTaskReconciler(newMapEnvReader())
		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		// The reduce CR never inherits a sibling override or the group's rung
		// (plan 57-03 invariant, reasserted here on the LIVE expanded object).
		var reduce tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &reduce)).To(Succeed())
		Expect(reduce.Spec.DispatchOverride).To(BeNil())
		Expect(reduce.Spec.Rung).To(BeEmpty())

		wantImages := []string{cliRef, lgRef}
		for i, wantImage := range wantImages {
			sibName := fmt.Sprintf("%s-s%d", reduceName, i)
			var sib tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: sibName, Namespace: "default"}, &sib)).To(Succeed())
			Expect(sib.Spec.Rung).To(Equal("plan"))
			Expect(sib.Spec.DispatchOverride).NotTo(BeNil())
			Expect(sib.Spec.DispatchOverride.Image).To(Equal(wantImage))

			// Dispatch the sibling and assert the LIVE Job/envelope, not just
			// the resolver's return value (per this plan's own acceptance
			// criteria — the Job's container image and the envelope's
			// role/level are the ground truth).
			sibKey := types.NamespacedName{Name: sibName, Namespace: "default"}
			Expect(reconcileWithRetry(r.Reconcile, sibKey, 4)).To(Succeed())

			var dispatched tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, sibKey, &dispatched)).To(Succeed())
			Expect(dispatched.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

			var job batchv1.Job
			jobName := podjob.JobName(dispatched.UID, dispatched.Status.Attempt)
			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)).To(Succeed())
			Expect(job.Spec.Template.Spec.Containers).NotTo(BeEmpty())
			Expect(job.Spec.Template.Spec.Containers[0].Image).To(Equal(wantImage),
				"the sibling's dispatch Job must reference its OWN overridden image")

			envIn := decodeEnvelopeIn(&job)
			Expect(envIn.Role).To(Equal("planner"))
			Expect(envIn.Level).To(Equal("plan"))
		}

		// Plan 57-19 winner-integration guardrail: with both siblings
		// carrying Rung="plan", the winner is now a write-capable rung
		// planner — the reduce no longer converges synchronously the moment
		// both siblings Succeed (that was the exact false-green 57-18
		// found: an empty-branch rung winner reporting a green integration
		// of nothing). It parks Pending awaiting the winner-carrier
		// reporter Job (this fixture's reconciler carries no ReporterImage,
		// so ensureRungWinnerCarried returns carryPending rather than
		// spawning one — never guessing success). The full carry-to-
		// Succeeded path (a configured ReporterImage + a completed
		// materializing reporter Job) is covered by the "winner-carrier
		// guardrail" Describe block below.
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		Expect(k8sClient.Get(ctx, reduceKey, &reduce)).To(Succeed())
		Expect(reduce.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending))
		var reduceJob batchv1.Job
		reduceJobErr := k8sClient.Get(ctx, types.NamespacedName{Name: podjob.JobName(reduce.UID, 1), Namespace: "default"}, &reduceJob)
		Expect(apierrors.IsNotFound(reduceJobErr)).To(BeTrue())
	})
})

// ============================================================
// Plan 57-19: winner-integration guardrail — ensureRungWinnerCarried +
// the async judge-path exactly-once settlement guard. Reproduces and closes
// the exact 57-18 false-green: a rung-planner winner's empty worktree
// branch used to merge as a silent "Already up to date" no-op and report
// green having promoted nothing.
// ============================================================

var _ = Describe("TaskReconciler tidepool winner-carrier guardrail (Plan 57-19)", Label("envtest", "phase57", "tidepool", "winnercarry"), func() {
	ctx := context.Background()

	const planRef = "plan-tp-carry"
	const projectName = "proj-tp-carry"
	const reporterImage = "ghcr.io/jsquirrelz/tide-reporter:test"

	BeforeEach(func() {
		makeProjectForTask(projectName)
		makePlanForTidepool(planRef, projectName)
	})
	AfterEach(func() {
		cleanupPlanForTidepool(planRef)
		cleanupProject(projectName)
	})

	// makeCarryReduce creates the reduce CR directly (already-expanded style,
	// mirrors makeTidepoolGroup) with the given reduce strategy.
	makeCarryReduce := func(reduceName, strategy string, minSuccess int32) *tideprojectv1alpha3.Task {
		reduce := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      reduceName,
				Namespace: "default",
				Labels: map[string]string{
					owner.LabelProject:       projectName,
					owner.LabelTidepoolGroup: reduceName,
					owner.LabelTidepoolRole:  "reduce",
				},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             planRef,
				FilesTouched:        []string{"src/main.go"},
				DeclaredOutputPaths: []string{"artifacts/out.txt"},
				PromptPath:          "envelopes/test/children/" + reduceName + ".json",
				DependsOn:           []string{reduceName + "-s0", reduceName + "-s1"},
				Tidepool: &tideprojectv1alpha3.TidepoolSpec{
					N:      2,
					Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: strategy, MinSuccess: minSuccess},
				},
			},
		}
		Expect(k8sClient.Create(ctx, reduce)).To(Succeed())
		waitForCacheSync(reduceName, "default", &tideprojectv1alpha3.Task{})
		return reduce
	}

	// makeCarrySibling creates a sibling Task carrying the given Rung value
	// directly (bypassing ExpandTidepool — this Describe block exercises
	// ensureRungWinnerCarried/handleTidepoolJudgeCompletion in isolation, not
	// materialization itself).
	makeCarrySibling := func(reduceName, name, rung string) *tideprojectv1alpha3.Task {
		tsk := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				Labels: map[string]string{
					owner.LabelProject:       projectName,
					owner.LabelTidepoolGroup: reduceName,
					owner.LabelTidepoolRole:  tidepoolRoleSibling,
				},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             planRef,
				FilesTouched:        []string{"src/main.go"},
				DeclaredOutputPaths: []string{"artifacts/out.txt"},
				PromptPath:          "envelopes/test/children/" + name + ".json",
				Rung:                rung,
			},
		}
		Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
		return tsk
	}

	cleanupCarryGroup := func(reduceName string) {
		cleanupTask(reduceName)
		cleanupTask(reduceName + "-s0")
		cleanupTask(reduceName + "-s1")
	}

	It("(a) HAPPY: a Rung==\"plan\" quorum winner materializes via a required-children reporter Job, is excluded from succeededTaskBranches, and the reduce Succeeds once that reporter Succeeds", func() {
		const reduceName = "task-tp-carry-happy"
		defer cleanupCarryGroup(reduceName)

		s0 := makeCarrySibling(reduceName, reduceName+"-s0", "plan")
		makeCarrySibling(reduceName, reduceName+"-s1", "plan")
		reduce := makeCarryReduce(reduceName, "quorum", 2)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		r := newTaskReconciler(newMapEnvReader())
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var pending tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &pending)).To(Succeed())
		Expect(pending.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending),
			"the reduce must park, not guess success, while the winner's materialization is in flight")

		// Job 57-22 DEFECT 2 fix: named off the winner sibling's own UID, never
		// ReporterJobNameFor(plan.UID, 0) — that name would collide with an
		// ordinary ancestor-planner's own reporter Job for the same Plan.
		reporterJobName := WinnerCarryReporterJobNameFor(s0.UID)
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: reporterJobName, Namespace: "default"}, &job)).To(Succeed())
		Expect(job.Spec.Template.Spec.Containers).NotTo(BeEmpty())
		args := job.Spec.Template.Spec.Containers[0].Args
		Expect(args).To(ContainElement("--task-uid=" + string(s0.UID)))
		Expect(args).To(ContainElement("--parent-kind=Plan"))
		Expect(args).To(ContainElement("--require-children"))
		Expect(args).NotTo(ContainElement("--trace-only"))

		branches, bErr := succeededTaskBranches(ctx, k8sClient, "default", projectName)
		Expect(bErr).NotTo(HaveOccurred())
		Expect(branches).NotTo(ContainElement(pkggit.TaskBranchName(string(s0.UID))),
			"the Rung!=\"\" winner's empty branch must never integrate — cross-check with Task 1's succeededTaskBranches exclusion")

		Expect(makeFakeJobTerminal(ctx, k8sClient, reporterJobName, "default", true)).To(Succeed())

		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())
		var done tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &done)).To(Succeed())
		Expect(done.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
	})

	It("(b) LOUD FAIL: a Failed winner-carrier reporter Job fails the reduce with ReasonWinnerCarriedNothing, never Succeeded", func() {
		const reduceName = "task-tp-carry-fail"
		defer cleanupCarryGroup(reduceName)

		s0 := makeCarrySibling(reduceName, reduceName+"-s0", "plan")
		makeCarrySibling(reduceName, reduceName+"-s1", "plan")
		reduce := makeCarryReduce(reduceName, "quorum", 2)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		r := newTaskReconciler(newMapEnvReader())
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		// Job 57-22 DEFECT 2 fix: named off the winner sibling's own UID.
		reporterJobName := WinnerCarryReporterJobNameFor(s0.UID)
		Expect(makeFakeJobTerminal(ctx, k8sClient, reporterJobName, "default", false)).To(Succeed())

		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())
		var got tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseFailed))
		cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionFailed)
		Expect(cond).NotTo(BeNil())
		Expect(cond.Reason).To(Equal(tideprojectv1alpha3.ReasonWinnerCarriedNothing),
			"a winner that carried nothing must fail with a DISTINCT reason from ReasonTidepoolGroupFailed — never a guessed green")
	})

	It("(c) D-A4: a Rung==\"\" (executor) winner opens no materializing reporter and still integrates via its own branch", func() {
		const reduceName = "task-tp-carry-da4"
		defer cleanupCarryGroup(reduceName)

		s0 := makeCarrySibling(reduceName, reduceName+"-s0", "")
		makeCarrySibling(reduceName, reduceName+"-s1", "")
		reduce := makeCarryReduce(reduceName, "quorum", 2)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		r := newTaskReconciler(newMapEnvReader())
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var got tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"a Rung==\"\" winner must converge synchronously exactly like before this plan (D-A4)")

		var noJob batchv1.Job
		jobErr := k8sClient.Get(ctx, types.NamespacedName{Name: WinnerCarryReporterJobNameFor(s0.UID), Namespace: "default"}, &noJob)
		Expect(apierrors.IsNotFound(jobErr)).To(BeTrue(), "a Rung==\"\" winner must never spawn a materializing reporter Job")

		branches, bErr := succeededTaskBranches(ctx, k8sClient, "default", projectName)
		Expect(bErr).NotTo(HaveOccurred())
		Expect(branches).To(ContainElement(pkggit.TaskBranchName(string(s0.UID))),
			"a Rung==\"\" (executor) winner's branch must still integrate")
	})

	It("(d) ASYNC JUDGE EXACTLY-ONCE: the winner-carrier pending wait settles budget/metrics exactly once across N re-entries (Blocker 1 — T-52-15 double-count class)", func() {
		const reduceName = "task-tp-carry-judge"
		defer cleanupCarryGroup(reduceName)

		s0 := makeCarrySibling(reduceName, reduceName+"-s0", "plan")
		makeCarrySibling(reduceName, reduceName+"-s1", "plan")
		reduce := makeCarryReduce(reduceName, "judge", 2)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		envReader := newMapEnvReader()
		r := newTaskReconciler(envReader)
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var running tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &running)).To(Succeed())
		Expect(running.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))

		Expect(makeFakeJobTerminal(ctx, k8sClient, podjob.JobName(running.UID, running.Status.Attempt), "default", true)).To(Succeed())
		const costCents int64 = 777
		envReader.SetOut(string(running.UID), pkgdispatch.EnvelopeOut{
			ExitCode:       0,
			TerminalReason: pkgdispatch.TerminalReasonCompleted,
			CompletedAt:    time.Now().UTC(),
			Reduce:         &pkgdispatch.ReduceOutcome{Winner: reduceName + "-s0"},
			Usage:          pkgdispatch.Usage{EstimatedCostCents: costCents},
		})

		var project tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
		startingCost := project.Status.Budget.CostSpentCents
		settleKey := fmt.Sprintf("%s-%d", running.UID, running.Status.Attempt)

		// Reconcile N>=3 times while the winner-carrier reporter Job stays
		// non-terminal (never marked terminal in this loop) — the settlement
		// must fire on the FIRST of these and never again.
		for i := range 3 {
			Expect(reconcileWithRetry(r.Reconcile, reduceKey, 1)).To(Succeed())

			Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
			Expect(project.Status.Budget.CostSpentCents-startingCost).To(Equal(costCents),
				fmt.Sprintf("reconcile #%d: CostSpentCents must increment by exactly %d ONCE, not per re-entry", i+1, costCents))

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
			Expect(got.Status.TidepoolWinnerSettledUID).To(Equal(settleKey))
			Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning),
				"the reduce must stay Running while the winner-carrier reporter is non-terminal")
		}

		reporterJobName := WinnerCarryReporterJobNameFor(s0.UID)
		Expect(makeFakeJobTerminal(ctx, k8sClient, reporterJobName, "default", true)).To(Succeed())

		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())
		var done tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &done)).To(Succeed())
		Expect(done.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents-startingCost).To(Equal(costCents),
			"the final convergence to Succeeded must NOT re-roll the budget")
	})
})

// ============================================================
// Plan 57.1-01: winner-carrier guardrail generalized to the phase/
// milestone/project rungs — the real reconcile loop (not the fake-client
// unit harness in tidepool_winner_carry_rung_test.go) is proven to spawn a
// winner-carry reporter Job whose --parent-kind/--parent-name args target
// the correct parent for each new rung, walked through a real Project->
// Milestone->Phase->Plan hierarchy.
// ============================================================

var _ = Describe("TaskReconciler tidepool winner-carrier guardrail — phase/milestone/project rungs (Plan 57.1-01)", Label("envtest", "phase571", "tidepool", "winnercarry"), func() {
	ctx := context.Background()
	const reporterImage = "ghcr.io/jsquirrelz/tide-reporter:test"

	// makePhase571/makeMilestone571/makePlan571 build the Project->
	// Milestone->Phase->Plan hierarchy each rung's walk traverses. Unlike
	// makePlanForTidepool (Plan 57-19's helper, which hardcodes a single
	// PhaseRef constant), these scenarios span THREE DIFFERENT hierarchies
	// — one per rung under test — so every ref is an explicit parameter.
	makeMilestone571 := func(name, projectName string) *tideprojectv1alpha3.Milestone {
		m := &tideprojectv1alpha3.Milestone{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
		}
		Expect(k8sClient.Create(ctx, m)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Milestone{})
		return m
	}
	makePhase571 := func(name, milestoneRef string) *tideprojectv1alpha3.Phase {
		p := &tideprojectv1alpha3.Phase{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: milestoneRef},
		}
		Expect(k8sClient.Create(ctx, p)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Phase{})
		return p
	}
	makePlan571 := func(name, phaseRef string) *tideprojectv1alpha3.Plan {
		p := &tideprojectv1alpha3.Plan{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
			Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phaseRef},
		}
		Expect(k8sClient.Create(ctx, p)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Plan{})
		return p
	}

	// makeCarryReduce571/makeCarrySibling571 mirror the Plan 57-19 Describe
	// block's own makeCarryReduce/makeCarrySibling but take an explicit
	// planRef parameter instead of a closured constant, since each rung
	// scenario here hosts its siblings under a DIFFERENT Plan.
	makeCarryReduce571 := func(reduceName, planRef, projectName string) *tideprojectv1alpha3.Task {
		reduce := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      reduceName,
				Namespace: "default",
				Labels: map[string]string{
					owner.LabelProject:       projectName,
					owner.LabelTidepoolGroup: reduceName,
					owner.LabelTidepoolRole:  "reduce",
				},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             planRef,
				FilesTouched:        []string{"src/main.go"},
				DeclaredOutputPaths: []string{"artifacts/out.txt"},
				PromptPath:          "envelopes/test/children/" + reduceName + ".json",
				DependsOn:           []string{reduceName + "-s0", reduceName + "-s1"},
				Tidepool: &tideprojectv1alpha3.TidepoolSpec{
					N:      2,
					Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
				},
			},
		}
		Expect(k8sClient.Create(ctx, reduce)).To(Succeed())
		waitForCacheSync(reduceName, "default", &tideprojectv1alpha3.Task{})
		return reduce
	}
	makeCarrySibling571 := func(reduceName, name, planRef, projectName, rung string) *tideprojectv1alpha3.Task {
		tsk := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      name,
				Namespace: "default",
				Labels: map[string]string{
					owner.LabelProject:       projectName,
					owner.LabelTidepoolGroup: reduceName,
					owner.LabelTidepoolRole:  tidepoolRoleSibling,
				},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             planRef,
				FilesTouched:        []string{"src/main.go"},
				DeclaredOutputPaths: []string{"artifacts/out.txt"},
				PromptPath:          "envelopes/test/children/" + name + ".json",
				Rung:                rung,
			},
		}
		Expect(k8sClient.Create(ctx, tsk)).To(Succeed())
		waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
		return tsk
	}
	cleanupCarryGroup571 := func(reduceName string) {
		cleanupTask(reduceName)
		cleanupTask(reduceName + "-s0")
		cleanupTask(reduceName + "-s1")
	}

	It("(a) PHASE RUNG: the winner-carry reporter Job targets the hosting Plan's Phase via a real reconcile loop", func() {
		const projectName = "proj-wc571-phase"
		const reduceName = "task-wc571-phase-reduce"
		defer cleanupProject(projectName)
		defer cleanupCarryGroup571(reduceName)
		defer func() {
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan-wc571-phase-host", Namespace: "default"}})
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase-wc571-phase-target", Namespace: "default"}})
		}()

		makeProjectForTask(projectName)
		targetPhase := makePhase571("phase-wc571-phase-target", "milestone-wc571-unused")
		hostPlan := makePlan571("plan-wc571-phase-host", targetPhase.Name)

		s0 := makeCarrySibling571(reduceName, reduceName+"-s0", hostPlan.Name, projectName, "phase")
		makeCarrySibling571(reduceName, reduceName+"-s1", hostPlan.Name, projectName, "phase")
		reduce := makeCarryReduce571(reduceName, hostPlan.Name, projectName)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		r := newTaskReconciler(newMapEnvReader())
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var pending tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &pending)).To(Succeed())
		Expect(pending.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending))

		var job batchv1.Job
		jobName := WinnerCarryReporterJobNameFor(s0.UID)
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)).To(Succeed())
		args := job.Spec.Template.Spec.Containers[0].Args
		Expect(args).To(ContainElement("--parent-kind=Phase"))
		Expect(args).To(ContainElement("--parent-name=" + targetPhase.Name))
	})

	It("(b) MILESTONE RUNG: the winner-carry reporter Job targets the hosting Plan's Phase's Milestone via a real reconcile loop", func() {
		const projectName = "proj-wc571-milestone"
		const reduceName = "task-wc571-milestone-reduce"
		defer cleanupProject(projectName)
		defer cleanupCarryGroup571(reduceName)
		defer func() {
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan-wc571-milestone-host", Namespace: "default"}})
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase-wc571-milestone-host", Namespace: "default"}})
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "milestone-wc571-target", Namespace: "default"}})
		}()

		makeProjectForTask(projectName)
		targetMilestone := makeMilestone571("milestone-wc571-target", projectName)
		hostPhase := makePhase571("phase-wc571-milestone-host", targetMilestone.Name)
		hostPlan := makePlan571("plan-wc571-milestone-host", hostPhase.Name)

		s0 := makeCarrySibling571(reduceName, reduceName+"-s0", hostPlan.Name, projectName, "milestone")
		makeCarrySibling571(reduceName, reduceName+"-s1", hostPlan.Name, projectName, "milestone")
		reduce := makeCarryReduce571(reduceName, hostPlan.Name, projectName)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		r := newTaskReconciler(newMapEnvReader())
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var pending tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &pending)).To(Succeed())
		Expect(pending.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending))

		var job batchv1.Job
		jobName := WinnerCarryReporterJobNameFor(s0.UID)
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)).To(Succeed())
		args := job.Spec.Template.Spec.Containers[0].Args
		Expect(args).To(ContainElement("--parent-kind=Milestone"))
		Expect(args).To(ContainElement("--parent-name=" + targetMilestone.Name))
	})

	It("(c) PROJECT RUNG: the winner-carry reporter Job targets the Project itself via a real reconcile loop", func() {
		const projectName = "proj-wc571-project"
		const reduceName = "task-wc571-project-reduce"
		defer cleanupProject(projectName)
		defer cleanupCarryGroup571(reduceName)
		defer func() {
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "plan-wc571-project-host", Namespace: "default"}})
			_ = k8sClient.Delete(ctx, &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{Name: "phase-wc571-project-host", Namespace: "default"}})
		}()

		makeProjectForTask(projectName)
		// A hosting Plan/Phase still exists (a real Task requires a
		// non-empty PlanRef), but the project rung's resolver must NEVER
		// traverse it — it resolves straight to the Project parameter.
		hostPhase := makePhase571("phase-wc571-project-host", "milestone-wc571-unused")
		hostPlan := makePlan571("plan-wc571-project-host", hostPhase.Name)

		s0 := makeCarrySibling571(reduceName, reduceName+"-s0", hostPlan.Name, projectName, "project")
		makeCarrySibling571(reduceName, reduceName+"-s1", hostPlan.Name, projectName, "project")
		reduce := makeCarryReduce571(reduceName, hostPlan.Name, projectName)
		markTaskSucceeded(reduceName + "-s0")
		markTaskSucceeded(reduceName + "-s1")

		r := newTaskReconciler(newMapEnvReader())
		r.Deps.Reservations = budget.NewReservationStore()
		r.Deps.Reservations.Reserve(string(reduce.UID), 0)
		r.Deps.ReporterImage = reporterImage

		reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
		Expect(reconcileWithRetry(r.Reconcile, reduceKey, 4)).To(Succeed())

		var pending tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, reduceKey, &pending)).To(Succeed())
		Expect(pending.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending))

		var job batchv1.Job
		jobName := WinnerCarryReporterJobNameFor(s0.UID)
		Expect(k8sClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)).To(Succeed())
		args := job.Spec.Template.Spec.Containers[0].Args
		Expect(args).To(ContainElement("--parent-kind=Project"))
		Expect(args).To(ContainElement("--parent-name=" + projectName))
	})
})
