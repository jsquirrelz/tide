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

// tournament_plan_verify_reachability_test.go — Phase 61 Plan 61-11 Task 2
// (Defect B) regression: a plan-rung tournament winner's host Plan must
// reach Phase==Verifying through the STANDING, enablement-gated
// reconcileWaveMaterialization seam (plan_controller.go:2530) once its
// merge member has carried — that seam's own Phase==Running precondition is
// never driven by the tidepool/reduce Task status machinery today, so a
// plan-seam tournament round's winner-carried artifact never reaches the
// standing plan-check verify tier (61-VERIFICATION.md "proven live"
// gap, Defect B).
//
// Mirrors two existing fixture idioms rather than forking a third:
//   - tournament_merge_test.go's merge-member/winner-carry construction
//     technique (pre-create the merge member Succeeded + its prompt-writer
//     and winner-carry reporter Jobs already-Succeeded, so a single
//     ensureTournamentMerge call reaches carryDone directly — this spec is
//     not re-exercising the staging/carry Job dispatch mechanics, already
//     covered there).
//   - plan_verify_dispatch_test.go's Locked-contract Plan fixture
//     (VerificationSpec{Phase:"Locked",...} + VerifyDefaults{Levels:
//     {"plan": {Enabled:true}}}) and its real PlanReconciler.Reconcile
//     drive.
//
// Uses envtest (k8sClient/mgrClient), not the fake-client harness most of
// tournament_merge_test.go uses, because reconcileWaveMaterialization reads
// child Tasks via the manager's .spec.planRef field indexer
// (taskPlanRefIndexKey) — not available on a bare fake client — and this
// spec drives a REAL PlanReconciler.Reconcile pass to observe the
// transition, not just the isolated function.
package controller

import (
	"context"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// stubTournamentJobSpec is the minimal PodSpec the real apiserver requires
// (spec.template.spec.containers + restartPolicy) — the fake-client harness
// most of tournament_merge_test.go uses skips schema validation entirely, so
// its bare &batchv1.Job{ObjectMeta:...} stubs don't need this; envtest's
// real apiserver does. Mirrors git_writer_test.go's makeGitWriterJob stub.
func stubTournamentJobSpec() batchv1.JobSpec {
	return batchv1.JobSpec{
		Template: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{
				RestartPolicy: corev1.RestartPolicyNever,
				Containers:    []corev1.Container{{Name: "stub", Image: "ghcr.io/jsquirrelz/tide-reporter:test"}},
			},
		},
	}
}

// makeTournamentPlanVerifyHostPlan creates a real Plan CR carrying a
// resolved+Locked plan-check verification contract (mirrors
// plan_verify_dispatch_test.go's makeVerifyPlan) and immediately stamps
// ValidationState="Validated" — the standing reconcileWaveMaterialization
// seam's own Step 1 precondition, independent of Defect B's own fix.
func makeTournamentPlanVerifyHostPlan(name, projectName string) *tideprojectv1alpha3.Plan {
	p := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
		Spec: tideprojectv1alpha3.PlanSpec{
			PhaseRef: name + "-no-such-phase",
			Verification: tideprojectv1alpha3.VerificationSpec{
				Phase: "Locked", Version: 1, GateCommand: "make plan-check",
			},
		},
	}
	Expect(k8sClient.Create(context.Background(), p)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Plan{})

	var got tideprojectv1alpha3.Plan
	Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &got)).To(Succeed())
	patch := client.MergeFrom(got.DeepCopy())
	got.Status.ValidationState = "Validated"
	Expect(k8sClient.Status().Patch(context.Background(), &got, patch)).To(Succeed())
	return &got
}

// makeTournamentPlanVerifyReduce creates a real, minimal tournament-strategy
// reduce Task under planRef — mirrors tidepool_test.go's makeCarryReduce,
// scoped to the tournament strategy. finalizeTidepoolQuorumSucceeded
// Status().Patches this object directly, so it must exist for real (unlike
// winner/graftMaterial, which ensureTournamentMerge never Gets).
func makeTournamentPlanVerifyReduce(name, planRef, projectName string) *tideprojectv1alpha3.Task {
	reduce := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: projectName},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/tpv/children/" + name + ".json",
			Tidepool: &tideprojectv1alpha3.TidepoolSpec{
				N:      2,
				Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: reduceStrategyTournament, MinSuccess: 1},
			},
		},
	}
	Expect(k8sClient.Create(context.Background(), reduce)).To(Succeed())
	waitForCacheSync(name, "default", &tideprojectv1alpha3.Task{})
	return reduce
}

// waitForPlanPhaseCacheSync waits for the mgrClient cache to observe the
// GIVEN Plan.Status.Phase value — plain waitForCacheSync only confirms an
// object is visible by name, which is already true here (the Plan has
// existed since the top of the spec); it does NOT guarantee the cache has
// caught up to a LATER status-only mutation written via the direct k8sClient
// (waitForJobTerminalCacheSync's identical documented caveat, one level up).
// Required here because driveTournamentPlanSeamVerifyReachable patches
// Phase->Running via k8sClient directly, and PlanReconciler.Reconcile below
// reads through mgrClient's cache.
func waitForPlanPhaseCacheSync(ctx context.Context, name, phase string) {
	key := types.NamespacedName{Name: name, Namespace: "default"}
	EventuallyWithOffset(1, func() string {
		var pl tideprojectv1alpha3.Plan
		if err := mgrClient.Get(ctx, key, &pl); err != nil {
			return ""
		}
		return pl.Status.Phase
	}, 5*time.Second, 50*time.Millisecond).Should(Equal(phase),
		"timed out waiting for mgrClient's cache to observe Plan %s Status.Phase=%q", name, phase)
}

var _ = Describe("tournament plan-seam winner-carry re-enters the standing plan-check verify tier (Phase 61 Plan 61-11 Defect B)", Label("envtest", "phase61", "tournament-plan-verify"), func() {
	ctx := context.Background()

	// driveTournamentMergeToCarryDone builds a merge member for reduce
	// (createTournamentMergeMember, the real constructor — not a
	// hand-labeled fixture, same discipline as Task 1's regressions), then
	// pre-succeeds its prompt-writer and winner-carry reporter Jobs so a
	// SINGLE ensureTournamentMerge call reaches the carryDone branch
	// directly. Returns the created merge member.
	driveTournamentMergeToCarryDone := func(r *TaskReconciler, reduce, winner *tideprojectv1alpha3.Task, project *tideprojectv1alpha3.Project) *tideprojectv1alpha3.Task {
		mergeName := tournamentMergeMemberName(reduce)
		mergeMember, cErr := r.createTournamentMergeMember(ctx, reduce, project, winner, nil, nil, mergeName)
		ExpectWithOffset(1, cErr).NotTo(HaveOccurred())

		writerJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: RoundPromptWriterJobNameFor(mergeMember.UID), Namespace: "default"}, Spec: stubTournamentJobSpec()}
		ExpectWithOffset(1, k8sClient.Create(ctx, writerJob)).To(Succeed())
		ExpectWithOffset(1, makeFakeJobTerminal(ctx, k8sClient, writerJob.Name, "default", true)).To(Succeed())

		mmPatch := client.MergeFrom(mergeMember.DeepCopy())
		mergeMember.Status.Phase = tideprojectv1alpha3.LevelPhaseSucceeded
		ExpectWithOffset(1, k8sClient.Status().Patch(ctx, mergeMember, mmPatch)).To(Succeed())

		carryJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: WinnerCarryReporterJobNameFor(mergeMember.UID), Namespace: "default"}, Spec: stubTournamentJobSpec()}
		ExpectWithOffset(1, k8sClient.Create(ctx, carryJob)).To(Succeed())
		ExpectWithOffset(1, makeFakeJobTerminal(ctx, k8sClient, carryJob.Name, "default", true)).To(Succeed())

		gate, err := r.ensureTournamentMerge(ctx, reduce, project, winner, nil, []tideprojectv1alpha3.Task{*winner}, nil)
		ExpectWithOffset(1, err).NotTo(HaveOccurred())
		ExpectWithOffset(1, gate.shouldHalt).To(BeTrue())
		return mergeMember
	}

	It("drives a plan-rung tournament winner's host Plan to Phase=Verifying once its merge member carries (Defect B)", func() {
		const projName = "tpv-proj-b"
		const planName = "tpv-host-plan-b"
		const reduceName = "tpv-reduce-b"
		const winnerName = "tpv-winner-b"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		makeTournamentPlanVerifyHostPlan(planName, projName)
		defer cleanupPlanForTidepool(planName)

		// The winner's children materialized under hostPlan — this spec
		// simulates ensureRungWinnerCarried's real reporter Job OUTPUT
		// directly (the Job itself is mocked already-Succeeded below), so
		// it exercises Defect B in isolation from the winner-carry Job's
		// own dispatch mechanics (already covered by tidepool_test.go's
		// winner-carrier guardrail specs).
		childTask := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      planName + "-child-0",
				Namespace: "default",
				Labels:    map[string]string{owner.LabelProject: projName},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             planName,
				FilesTouched:        []string{"src/main.go"},
				DeclaredOutputPaths: []string{"artifacts/out.txt"},
				PromptPath:          "envelopes/tpv/children/child-0.json",
			},
		}
		Expect(k8sClient.Create(ctx, childTask)).To(Succeed())
		defer cleanupTask(childTask.Name)
		Eventually(func() int {
			var taskList tideprojectv1alpha3.TaskList
			if lErr := mgrClient.List(ctx, &taskList, client.InNamespace("default"), client.MatchingFields{taskPlanRefIndexKey: planName}); lErr != nil {
				return -1
			}
			return len(taskList.Items)
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(1),
			"the .spec.planRef field indexer must observe the winner-carried child before the PlanReconciler drive below")

		reduce := makeTournamentPlanVerifyReduce(reduceName, reduceName+"-origin-plan", projName)
		defer cleanupTask(reduceName)
		winner := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{Name: winnerName, Namespace: "default", UID: types.UID(winnerName + "-uid")},
			Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: planName, Rung: "plan"},
		}

		r := &TaskReconciler{
			Client: k8sClient,
			Scheme: k8sClient.Scheme(),
			Deps: TaskReconcilerDeps{
				ReporterImage: "ghcr.io/example/tide-reporter:test",
				EnvReader:     newMapEnvReader(),
				Reservations:  budget.NewReservationStore(),
			},
		}
		project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: projName, Namespace: "default"}}
		mergeMember := driveTournamentMergeToCarryDone(r, reduce, winner, project)
		defer cleanupTask(mergeMember.Name)

		// The Defect-B fix must drive hostPlan.Status.Phase from "" to
		// Running (idempotent, only-when-empty) as part of the SAME
		// carryDone branch that just finalized above — the standing
		// reconcileWaveMaterialization seam's own Phase==Running
		// precondition, otherwise never touched by the tidepool/reduce
		// Task status machinery (61-VERIFICATION.md, live-confirmed on
		// both 61-10 legs: hostPlan.Status.Phase stayed empty throughout).
		Eventually(func() string {
			var pl tideprojectv1alpha3.Plan
			if gErr := k8sClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pl); gErr != nil {
				return ""
			}
			return pl.Status.Phase
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(tideprojectv1alpha3.LevelPhaseRunning),
			"the host Plan's Phase must be driven empty->Running by the tournament winner-carry so the standing reconcileWaveMaterialization seam becomes reachable (Defect B)")

		// Drive the PlanReconciler's OWN reconcile — the STANDING,
		// byte-unchanged enablement-gated seam (plan_controller.go:2530)
		// must pick up Phase==Running && children>0 and transition to
		// Verifying, exactly as it already does for an ordinary planner
		// dispatch (plan_verify_dispatch_test.go's driveToPlanVerifying).
		pr := &PlanReconciler{
			Client: mgrClient,
			Scheme: k8sClient.Scheme(),
			Deps: PlannerReconcilerDeps{
				Dispatcher: &stubDispatcher{},
				VerifyDefaults: VerifyDefaults{Levels: map[string]pkgdispatch.LevelVerifyDefault{
					"plan": {Enabled: true},
				}},
			},
		}
		waitForPlanPhaseCacheSync(ctx, planName, tideprojectv1alpha3.LevelPhaseRunning)

		// reconcileWithRetry (>=2 passes): hostPlan was created directly via
		// k8sClient, so the FIRST-ever Reconcile is consumed entirely by
		// Reconcile()'s own Step 3 finalizer-add (returns immediately,
		// before the dispatcher seam ever runs) — mirrors
		// plan_verify_dispatch_test.go's dispatchPlanPlanner/driveToPlanVerifying
		// helpers, which drive the SAME reconciler through multiple passes
		// for the identical reason.
		Expect(reconcileWithRetry(pr.Reconcile, types.NamespacedName{Name: planName, Namespace: "default"}, 3)).To(Succeed())

		Eventually(func() string {
			var pl tideprojectv1alpha3.Plan
			if gErr := k8sClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pl); gErr != nil {
				return ""
			}
			return pl.Status.Phase
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(tideprojectv1alpha3.LevelPhaseVerifying),
			"a plan-rung tournament winner's host Plan must reach the standing plan-check verify tier via the EXISTING enablement-gated trigger (Defect B closed)")
	})

	It("leaves a plan-check-DISABLED level's host Plan undriven past Running — the enablement gate is preserved", func() {
		const projName = "tpv-proj-b-off"
		const planName = "tpv-host-plan-b-off"
		const reduceName = "tpv-reduce-b-off"
		const winnerName = "tpv-winner-b-off"

		makeProjectForTask(projName)
		defer cleanupProject(projName)

		makeTournamentPlanVerifyHostPlan(planName, projName)
		defer cleanupPlanForTidepool(planName)

		childTask := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{
				Name:      planName + "-child-0",
				Namespace: "default",
				Labels:    map[string]string{owner.LabelProject: projName},
			},
			Spec: tideprojectv1alpha3.TaskSpec{
				PlanRef:             planName,
				FilesTouched:        []string{"src/main.go"},
				DeclaredOutputPaths: []string{"artifacts/out.txt"},
				PromptPath:          "envelopes/tpv/children/child-0.json",
			},
		}
		Expect(k8sClient.Create(ctx, childTask)).To(Succeed())
		defer cleanupTask(childTask.Name)
		Eventually(func() int {
			var taskList tideprojectv1alpha3.TaskList
			if lErr := mgrClient.List(ctx, &taskList, client.InNamespace("default"), client.MatchingFields{taskPlanRefIndexKey: planName}); lErr != nil {
				return -1
			}
			return len(taskList.Items)
		}, 5*time.Second, 50*time.Millisecond).Should(Equal(1))

		reduce := makeTournamentPlanVerifyReduce(reduceName, reduceName+"-origin-plan", projName)
		defer cleanupTask(reduceName)
		winner := &tideprojectv1alpha3.Task{
			ObjectMeta: metav1.ObjectMeta{Name: winnerName, Namespace: "default", UID: types.UID(winnerName + "-uid")},
			Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: planName, Rung: "plan"},
		}

		r := &TaskReconciler{
			Client: k8sClient,
			Scheme: k8sClient.Scheme(),
			Deps: TaskReconcilerDeps{
				ReporterImage: "ghcr.io/example/tide-reporter:test",
				EnvReader:     newMapEnvReader(),
				Reservations:  budget.NewReservationStore(),
			},
		}
		project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: projName, Namespace: "default"}}
		mergeMember := driveTournamentMergeToCarryDone(r, reduce, winner, project)
		defer cleanupTask(mergeMember.Name)

		// Even with Phase driven to Running (the fix's own unconditional
		// half — it does not itself gate on enablement), the STANDING
		// seam's own verificationEnabledForLevel AND-gate must keep a
		// plan-check-disabled level from ever dispatching a verifier: no
		// VerifyDefaults entry for "plan" here means disabled.
		pr := &PlanReconciler{
			Client: mgrClient,
			Scheme: k8sClient.Scheme(),
			Deps:   PlannerReconcilerDeps{Dispatcher: &stubDispatcher{}},
		}
		waitForPlanPhaseCacheSync(ctx, planName, tideprojectv1alpha3.LevelPhaseRunning)
		Expect(reconcileWithRetry(pr.Reconcile, types.NamespacedName{Name: planName, Namespace: "default"}, 3)).To(Succeed())

		Consistently(func() string {
			var pl tideprojectv1alpha3.Plan
			if gErr := k8sClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pl); gErr != nil {
				return ""
			}
			return pl.Status.Phase
		}, 2*time.Second, 100*time.Millisecond).ShouldNot(Equal(tideprojectv1alpha3.LevelPhaseVerifying),
			"a plan-check-disabled level must never dispatch a verifier through this path — the enablement gate must stay intact")
	})
})
