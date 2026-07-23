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

	if err := r.succeedTidepoolQuorum(context.Background(), reduce); err != nil {
		t.Fatalf("succeedTidepoolQuorum: %v", err)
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

	Describe("judge strategy parks awaiting Plan 56-07's dispatch path", func() {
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

		It("parks Pending with a bounded requeue instead of falling through to executor dispatch", func() {
			reduce := makeTidepoolGroup(reduceName, planRef, projectName, "judge", 2, 2)
			markTaskSucceeded(reduceName + "-s0")
			markTaskSucceeded(reduceName + "-s1")

			r := newTaskReconciler(newMapEnvReader())
			reduceKey := types.NamespacedName{Name: reduceName, Namespace: "default"}
			result, err := reconcileWithRetryResult(r.Reconcile, reduceKey, 3)
			Expect(err).NotTo(HaveOccurred())
			Expect(result.RequeueAfter).To(Equal(10 * time.Second))

			var got tideprojectv1alpha3.Task
			Expect(k8sClient.Get(ctx, reduceKey, &got)).To(Succeed())
			Expect(got.Status.Phase).NotTo(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
			Expect(got.Status.Phase).NotTo(Equal(tideprojectv1alpha3.LevelPhaseFailed))
			Expect(got.Status.Phase).NotTo(Equal(tideprojectv1alpha3.LevelPhaseRunning))

			var job batchv1.Job
			jobErr := k8sClient.Get(ctx, types.NamespacedName{Name: podjob.JobName(reduce.UID, 1), Namespace: "default"}, &job)
			Expect(apierrors.IsNotFound(jobErr)).To(BeTrue())
		})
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
