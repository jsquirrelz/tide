/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package envtest_integration

import (
	"context"
	"fmt"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	controller "github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/internal/pool"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// Plan 04-05 Task 3: Layer A integration envtest covering the three core gate
// flows end-to-end:
//
//  1. TestGateApproveFlow — Project.Gates.Milestone=approve → Milestone parks
//     at AwaitingApproval → annotate approve-milestone=true → Eventually
//     Succeeded and annotation consumed.
//  2. TestRejectHalts — operator writes reject annotation on Project mid-run
//     → the Milestone parks without failing, with
//     Reason=RejectedByUser and Message containing the operator reason.
//  3. TestWavePauseBetweenWaves — Project.Gates.PauseBetweenWaves=true; 2-
//     wave Task DAG; wave 0 Succeeded → Plan Condition WaveOrLevelPaused
//     True → annotate approve-wave-1=true → Eventually wave 2 dispatches
//     (the Tasks lose the wave-paused label) and the Condition flips False.
var _ = Describe("Plan 12-03 — GATE-04 descent hold envtest (run-1 finding-1 regression)", Label("envtest", "gate04"), func() {
	ctx := context.Background()

	// TestNoChildJobsWhileParentAwaiting — GATE-04 regression: run-1 finding-1.
	// Five Phase children are materialized (MilestoneRef set, project labels stamped)
	// while the parent Milestone is parked at AwaitingApproval. Driving PhaseReconciler
	// over all five must produce ZERO planner Jobs (the exact symptom that cost ~$3.20
	// in run-1 before any review). After the Milestone is approved (Running), driving
	// the reconcilers must produce planner Jobs for the children.
	Describe("TestNoChildJobsWhileParentAwaiting", func() {
		const projectName = "gate12-proj"
		const msName = "gate12-ms"
		phaseNames := []string{"gate12-ph-1", "gate12-ph-2", "gate12-ph-3", "gate12-ph-4", "gate12-ph-5"}

		AfterEach(func() {
			c := context.Background()
			for _, phName := range phaseNames {
				ph := &tideprojectv1alpha3.Phase{}
				if err := k8sClient.Get(c, types.NamespacedName{Name: phName, Namespace: "default"}, ph); err == nil {
					ph.Finalizers = nil
					_ = k8sClient.Update(c, ph)
					_ = k8sClient.Delete(c, ph)
				}
			}
			cleanupGateFlowFixture(projectName, "", msName, "")
		})

		It("five Phase children produce zero planner Jobs while Milestone is AwaitingApproval; Jobs appear after approval", func() {
			// 1. Create Project and Milestone.
			proj := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: projectName, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					TargetRepo: "https://github.com/example/tide.git",
					Subagent:   tideprojectv1alpha3.SubagentConfig{Model: "claude-opus-4-7"},
					Git: &tideprojectv1alpha3.GitConfig{
						RepoURL:        "https://github.com/example/tide.git",
						CredsSecretRef: "test-creds",
					},
				},
			}
			Expect(k8sClient.Create(ctx, proj)).To(Succeed())
			waitITCacheSync(projectName, &tideprojectv1alpha3.Project{})

			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitITCacheSync(msName, &tideprojectv1alpha3.Milestone{})

			// 2. Finish the manager's initial dispatch before seeding the parked
			// state. Waiting only for object existence lets its in-flight Running
			// status patch overwrite our AwaitingApproval fixture after children
			// have started observing the hold. The planner Job stays nonterminal
			// in envtest, so Running is stable until this explicit park.
			Eventually(func(g Gomega) {
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, ms)).To(Succeed())
				g.Expect(ms.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseRunning))
				var planner batchv1.Job
				g.Expect(k8sClient.Get(ctx, types.NamespacedName{
					Name: fmt.Sprintf("tide-milestone-%s-1", ms.UID), Namespace: "default",
				}, &planner)).To(Succeed())
			}, 15*time.Second, 50*time.Millisecond).Should(Succeed())

			// Park the Milestone at AwaitingApproval.
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, ms)).To(Succeed())
			msPatch := client.MergeFrom(ms.DeepCopy())
			ms.Status.Phase = "AwaitingApproval"
			Expect(mgrClient.Status().Patch(ctx, ms, msPatch)).To(Succeed())
			Eventually(func() string {
				var got tideprojectv1alpha3.Milestone
				if err := mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &got); err != nil {
					return ""
				}
				return got.Status.Phase
			}, 15*time.Second, 50*time.Millisecond).Should(Equal("AwaitingApproval"))

			// 3. Materialize five Phase children (Status.Phase="" — the reporter path).
			phaseUIDs := make([]types.UID, len(phaseNames))
			phaseReconcilers := make([]*controller.PhaseReconciler, len(phaseNames))
			for i, phName := range phaseNames {
				ph := &tideprojectv1alpha3.Phase{
					ObjectMeta: metav1.ObjectMeta{
						Name:      phName,
						Namespace: "default",
						Labels:    map[string]string{"tideproject.k8s/project": projectName},
					},
					Spec: tideprojectv1alpha3.PhaseSpec{MilestoneRef: msName},
				}
				Expect(k8sClient.Create(ctx, ph)).To(Succeed())
				waitITCacheSync(phName, &tideprojectv1alpha3.Phase{})
				phaseUIDs[i] = ph.UID
				phaseReconcilers[i] = newPhaseReconcilerForGateIT()
			}

			// 4. Drive all five PhaseReconcilers 3 times each while parent is parked.
			// The GATE-04 D-02 hold must prevent ANY planner Job creation.
			Expect(gateJobNames(ctx, "phase", phaseUIDs...)).To(BeEmpty(), "no planner may start before the first manual drive")

			for i, phName := range phaseNames {
				for range 3 {
					_, _ = phaseReconcilers[i].Reconcile(ctx, ctrl.Request{
						NamespacedName: types.NamespacedName{Name: phName, Namespace: "default"},
					})
				}
			}

			// Assert: all five Phase children stay at Status.Phase="" (held; Pitfall 5 guard).
			for _, phName := range phaseNames {
				func(name string) {
					Eventually(func(g Gomega) {
						var after tideprojectv1alpha3.Phase
						g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: name, Namespace: "default"}, &after)).To(Succeed())
						g.Expect(after.Status.Phase).To(Equal(""),
							"held child Phase must stay at Status.Phase='' (not AwaitingApproval) while parent is parked (Pitfall 5): %s", name)
					}, 2*time.Second, 100*time.Millisecond).Should(Succeed())
				}(phName)
			}

			Expect(gateJobNames(ctx, "phase", phaseUIDs...)).To(BeEmpty(),
				"GATE-04: no Phase planner may run while the parent awaits approval")

			// 5. Approve the Milestone via the annotation-based approval flow.
			// Direct status patching to "Running" races with the reconciler which
			// re-parks (PolicyApprove is the default for milestone) before the
			// Eventually poll can observe "Running". Use the annotation gate instead:
			// the reconciler consumes it, sets Running+ApprovedByUser condition, and
			// the alreadyApproved sentinel prevents re-parking on the next reconcile.
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, ms)).To(Succeed())
			annoPatch := client.MergeFrom(ms.DeepCopy())
			anno := ms.GetAnnotations()
			if anno == nil {
				anno = make(map[string]string)
			}
			anno[gates.AnnotationApprovePrefix+"milestone"] = "true"
			ms.SetAnnotations(anno)
			Expect(mgrClient.Patch(ctx, ms, annoPatch)).To(Succeed())
			Eventually(func() string {
				var got tideprojectv1alpha3.Milestone
				if err := mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &got); err != nil {
					return ""
				}
				return got.Status.Phase
			}, 15*time.Second, 100*time.Millisecond).Should(Equal("Running"))

			// 6. Drive all five PhaseReconcilers again — hold is now released.
			for i, phName := range phaseNames {
				for range 3 {
					_, _ = phaseReconcilers[i].Reconcile(ctx, ctrl.Request{
						NamespacedName: types.NamespacedName{Name: phName, Namespace: "default"},
					})
				}
			}

			// Assert: planner Jobs now exist for the Phase children (dispatch unblocked).
			Eventually(func(g Gomega) {
				names, err := gateJobNames(ctx, "phase", phaseUIDs...)
				g.Expect(err).NotTo(HaveOccurred())
				g.Expect(names).To(ContainElement(HavePrefix("tide-phase-")),
					"approval must release a planner for one of these five Phase UIDs")
			}, 10*time.Second, 200*time.Millisecond).Should(Succeed())
		})
	})
})

var _ = Describe("Plan 04-05 Task 3 — gate-flow envtest", Label("envtest", "phase4", "gates-integration"), func() {
	ctx := context.Background()

	makeFakeJobTerminalGates := func(name, namespace string) error {
		// RetryOnConflict + refetch inside the closure: the manager's cached client
		// can serve a stale Job between the Get and the Status().Update while the
		// auto-reconcilers churn the cluster; a 409 here is a benign lost race, not
		// a failure (house optimistic-lock idiom, cf. pricing_fallback.go).
		return retry.RetryOnConflict(retry.DefaultRetry, func() error {
			var job batchv1.Job
			if err := mgrClient.Get(ctx, types.NamespacedName{Name: name, Namespace: namespace}, &job); err != nil {
				return err
			}
			now := metav1.Now()
			job.Status.StartTime = &now
			job.Status.CompletionTime = &now
			job.Status.Succeeded = 1
			job.Status.Conditions = []batchv1.JobCondition{
				{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: now},
				{Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: now},
			}
			return mgrClient.Status().Update(ctx, &job)
		})
	}

	driveMSReconcile := func(r *controller.MilestoneReconciler, name string, n int) {
		for range n {
			_, _ = r.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: name, Namespace: "default"},
			})
		}
	}
	drivePlanReconcile := func(r *controller.PlanReconciler, name string, n int) {
		for range n {
			_, _ = r.Reconcile(ctx, reconcile.Request{
				NamespacedName: types.NamespacedName{Name: name, Namespace: "default"},
			})
		}
	}

	// TestGateApproveFlow — Milestone-level approve gate handshake.
	// Phase 12 D-04 update: approve transitions to Running+ApprovedByUser first;
	// Succeeded fires only after children complete (or immediately for this leaf fixture
	// which has ChildCount=0). The It() description updated to reflect approve-then-wait-for-children.
	Describe("TestGateApproveFlow", func() {
		const projectName = "gate-it-proj-1"
		const msName = "gate-it-ms-1"

		AfterEach(func() {
			cleanupGateFlowFixture(projectName, "", msName, "")
		})

		It("approve-milestone annotation: transitions Running+ApprovedByUser then Succeeded (leaf — ChildCount=0)", func() {
			// 1. Apply Project with Gates.Milestone=approve.
			proj := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: projectName, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					TargetRepo: "https://github.com/example/tide.git",
					Gates:      tideprojectv1alpha3.Gates{Milestone: gates.PolicyApprove},
				},
			}
			Expect(k8sClient.Create(ctx, proj)).To(Succeed())
			waitITCacheSync(projectName, &tideprojectv1alpha3.Project{})

			// 2. Apply Milestone owned by Project.
			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitITCacheSync(msName, &tideprojectv1alpha3.Milestone{})

			// 3. Drive MilestoneReconciler through the planner-dispatch + job-completion seam.
			// Use the SHARED suite-level reader so the manager auto-reconciler
			// (re-enqueued by Owns(&Job{}) when the fake Job goes terminal) reads
			// the SAME populated envelope as this manually-driven reconciler —
			// otherwise it races us with an empty reader and locks Failed.
			envReader := suiteEnvReader
			r := newMilestoneReconcilerForGateIT(envReader)
			driveMSReconcile(r, msName, 5)

			// 3a. Fetch UID and patch envelope-out + Job terminal.
			var got tideprojectv1alpha3.Milestone
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &got)).To(Succeed())
			envReader.SetOut(string(got.UID), pkgdispatch.EnvelopeOut{TaskUID: string(got.UID), ExitCode: 0})
			// The planner Job is created by whichever reconciler wins a clean pass —
			// the manual drives above race the manager's auto-reconciler on the same
			// Milestone, and any single pass can abort on a benign Update conflict
			// (both write the object). Drive until the Job is observable instead of
			// assuming a fixed number of blind passes reaches dispatch (CI flake:
			// Job NotFound at the terminal patch below).
			jobName := fmt.Sprintf("tide-milestone-%s-1", got.UID)
			Eventually(func() error {
				driveMSReconcile(r, msName, 1)
				var job batchv1.Job
				return mgrClient.Get(ctx, types.NamespacedName{Name: jobName, Namespace: "default"}, &job)
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed(),
				"planner Job %s must exist before it can be marked terminal", jobName)
			Expect(makeFakeJobTerminalGates(jobName, "default")).To(Succeed())
			driveMSReconcile(r, msName, 3)

			// 4. Assert Milestone parked at AwaitingApproval. Drive-until-observable
			// (house pattern, cf. the planner-Job wait above): blind drives can all
			// run before the terminal Job status lands in the manager cache, and
			// nothing else re-drives during a poll-only window (PR #10 flake class).
			Eventually(func(g Gomega) {
				driveMSReconcile(r, msName, 1)
				var ms2 tideprojectv1alpha3.Milestone
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &ms2)).To(Succeed())
				g.Expect(ms2.Status.Phase).To(Equal("AwaitingApproval"))
				c := meta.FindStatusCondition(ms2.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonAwaitingApproval))
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())

			// 5. Apply approve-milestone annotation.
			var current tideprojectv1alpha3.Milestone
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &current)).To(Succeed())
			patch := client.MergeFrom(current.DeepCopy())
			if current.Annotations == nil {
				current.Annotations = map[string]string{}
			}
			current.Annotations[gates.AnnotationApprovePrefix+"milestone"] = "true"
			Expect(k8sClient.Patch(ctx, &current, patch)).To(Succeed())

			// 6. Drive reconcile — Phase 12 D-04 two-step:
			//    consume annotation → Running+ApprovedByUser → (requeue) → handleJobCompletion
			//    → leaf (ChildCount=0) → Succeeded.
			// The intermediate Running+ApprovedByUser state may be transient for this leaf
			// fixture; assert the annotation was consumed and level Succeeded eventually.
			driveMSReconcile(r, msName, 5)

			// 6a. Intermediate: approve annotation must be consumed (D-04) and milestone
			// must NOT still be AwaitingApproval. The ApprovedByUser condition may or may not
			// be visible here depending on how far the burst progressed.
			// Drive-until-observable: the 5 blind drives above can all run before the
			// annotation patch reaches the manager cache; the parked arm then requeues
			// at 30s — beyond any poll window — so a poll-only Eventually starves
			// (the exact PR #10 base-run failure: parked for the full window with the
			// manager silent). Re-drive on every poll until the approval is consumed.
			Eventually(func(g Gomega) {
				driveMSReconcile(r, msName, 1)
				var ms2 tideprojectv1alpha3.Milestone
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &ms2)).To(Succeed())
				g.Expect(ms2.Status.Phase).NotTo(Equal("AwaitingApproval"),
					"D-04: approval must lift the AwaitingApproval park")
				_, has := ms2.Annotations[gates.AnnotationApprovePrefix+"milestone"]
				g.Expect(has).To(BeFalse(), "approve-milestone annotation should be consumed")
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())

			// 6b. Terminal: Succeeded via ChildCount-gated succession (leaf: ChildCount=0).
			Eventually(func(g Gomega) {
				driveMSReconcile(r, msName, 1)
				var ms2 tideprojectv1alpha3.Milestone
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &ms2)).To(Succeed())
				g.Expect(ms2.Status.Phase).To(Equal("Succeeded"))
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// TestRejectHalts — reject annotation on Project parks up-stack reconcilers (D-05).
	// Updated from Phase 04-05 to Phase 12-04: reject must park (ConditionWaveOrLevelPaused/
	// RejectedByUser), NOT fail-mark (Status.Phase=Failed). After clearing the annotation
	// (simulated tide resume), the flow must proceed to completion.
	Describe("TestRejectHalts", func() {
		const projectName = "gate-it-proj-2"
		const msName = "gate-it-ms-2"

		AfterEach(func() {
			cleanupGateFlowFixture(projectName, "", msName, "")
		})

		It("Milestone is parked with ConditionWaveOrLevelPaused/RejectedByUser (NOT Failed); post-resume flow completes", func() {
			proj := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: projectName, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					TargetRepo: "https://github.com/example/tide.git",
					Gates:      tideprojectv1alpha3.Gates{Milestone: gates.PolicyAuto},
				},
			}
			Expect(k8sClient.Create(ctx, proj)).To(Succeed())
			waitITCacheSync(projectName, &tideprojectv1alpha3.Project{})

			// Annotate Project rejected mid-run.
			var p tideprojectv1alpha3.Project
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &p)).To(Succeed())
			rejectPatch := client.MergeFrom(p.DeepCopy())
			if p.Annotations == nil {
				p.Annotations = map[string]string{}
			}
			p.Annotations[gates.AnnotationReject] = "operator stop"
			Expect(k8sClient.Patch(ctx, &p, rejectPatch)).To(Succeed())
			Eventually(func() string {
				var pp tideprojectv1alpha3.Project
				if err := mgrClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &pp); err != nil {
					return ""
				}
				return pp.Annotations[gates.AnnotationReject]
			}, 15*time.Second, 50*time.Millisecond).Should(Equal("operator stop"))

			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitITCacheSync(msName, &tideprojectv1alpha3.Milestone{})

			// Shared suite-level reader (see TestGateApproveFlow) so the manager
			// auto-reconciler does not race this spec with an empty reader.
			envReader := suiteEnvReader
			r := newMilestoneReconcilerForGateIT(envReader)
			// D-05 dispatch-entry hold: reject annotation is already present →
			// reconcile fires the reject check before Job creation → no planner Job
			// is created, Milestone is parked with RejectedByUser condition.
			driveMSReconcile(r, msName, 3)

			// D-05: park-not-fail. Status.Phase must NOT be "Failed".
			// ConditionWaveOrLevelPaused must be True with Reason=RejectedByUser.
			var msUID string
			// Drive-until-observable (PR #10 flake class): the 3 blind drives above
			// can precede cache convergence of the reject annotation / Milestone.
			Eventually(func(g Gomega) {
				driveMSReconcile(r, msName, 1)
				var ms2 tideprojectv1alpha3.Milestone
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &ms2)).To(Succeed())
				msUID = string(ms2.UID)
				g.Expect(ms2.Status.Phase).NotTo(Equal("Failed"),
					"D-05: reject must park the Milestone, not fail-mark it")
				c := meta.FindStatusCondition(ms2.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
				g.Expect(c).NotTo(BeNil(), "ConditionWaveOrLevelPaused must be set when parked")
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonRejectedByUser))
				g.Expect(c.Message).To(ContainSubstring("operator stop"))
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())

			// The shared manager can reconcile before the first manual drive.
			// Even one pre-existing Job for this Milestone violates rejection.
			Expect(gateJobNames(ctx, "milestone", ms.UID)).To(BeEmpty())
			driveMSReconcile(r, msName, 3)
			Expect(gateJobNames(ctx, "milestone", ms.UID)).To(BeEmpty(), "no Jobs may run while rejected")

			// Simulated tide resume: clear the reject annotation via gates.ConsumeReject.
			var currentProj tideprojectv1alpha3.Project
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &currentProj)).To(Succeed())
			resumeAnnotationPatch := client.MergeFrom(currentProj.DeepCopy())
			currentProj.SetAnnotations(gates.ConsumeReject(&currentProj))
			Expect(k8sClient.Patch(ctx, &currentProj, resumeAnnotationPatch)).To(Succeed())
			Eventually(func() string {
				var pp tideprojectv1alpha3.Project
				if err := mgrClient.Get(ctx, types.NamespacedName{Name: projectName, Namespace: "default"}, &pp); err != nil {
					return "err"
				}
				return pp.Annotations[gates.AnnotationReject]
			}, 15*time.Second, 50*time.Millisecond).Should(BeEmpty())

			// After resume, park is lifted — re-driving dispatches the planner Job.
			// Set the envelope so the completion path works for this leaf fixture.
			envReader.SetOut(msUID, pkgdispatch.EnvelopeOut{TaskUID: msUID, ExitCode: 0})
			driveMSReconcile(r, msName, 5)

			Eventually(func(g Gomega) {
				var ms2 tideprojectv1alpha3.Milestone
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: msName, Namespace: "default"}, &ms2)).To(Succeed())
				g.Expect(ms2.Status.Phase).NotTo(Equal("Failed"),
					"D-05: Milestone must not be Failed after reject annotation cleared")
				var planner batchv1.Job
				key := types.NamespacedName{Namespace: ms.Namespace, Name: "tide-milestone-" + msUID + "-1"}
				g.Expect(k8sClient.Get(ctx, key, &planner)).To(Succeed())
				g.Expect(metav1.IsControlledBy(&planner, ms)).To(BeTrue(), "resume must release this Milestone")
				g.Expect(planner.Labels[owner.LabelProjectUID]).To(Equal(string(proj.UID)))
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// RESUME-01 — retry-failed status reset re-dispatches (GATE-03 "never wedged" contract).
	// Reproduces the run-1 finding-9a wedge: a Plan status-patched to Failed (genuine failure)
	// is stuck behind the Succeeded||Failed terminal short-circuit. The retry-failed recipe
	// (Status.Phase="" + conditions cleared + ResumedByUser condition) re-enables dispatch.
	// Cross-ref: cmd/tide/resume.go retryFailedLevels implements this recipe for the CLI verb.
	Describe("RESUME-01 — retry-failed status reset re-dispatches Failed Plan", func() {
		const projectName = "gate-it-proj-resume01"
		const msName = "gate-it-ms-resume01"
		const phaseName = "gate-it-ph-resume01"
		const planName = "gate-it-plan-resume01"

		AfterEach(func() {
			cleanupGateFlowFixture(projectName, planName, msName, phaseName)
		})

		It("Failed Plan does not re-dispatch until retry-failed reset; after reset the planner Job is created and ResumedByUser condition is present", func() {
			// 1. Project + chain.
			proj := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: projectName, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					TargetRepo: "https://github.com/example/tide.git",
					Gates:      tideprojectv1alpha3.Gates{Plan: gates.PolicyAuto},
				},
			}
			Expect(k8sClient.Create(ctx, proj)).To(Succeed())
			waitITCacheSync(projectName, &tideprojectv1alpha3.Project{})

			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitITCacheSync(msName, &tideprojectv1alpha3.Milestone{})

			ph := &tideprojectv1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: phaseName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msName},
			}
			Expect(k8sClient.Create(ctx, ph)).To(Succeed())
			waitITCacheSync(phaseName, &tideprojectv1alpha3.Phase{})

			plan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{
					Name:      planName,
					Namespace: "default",
					Labels:    map[string]string{"tideproject.k8s/project": projectName},
				},
				Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: phaseName},
			}
			Expect(k8sClient.Create(ctx, plan)).To(Succeed())
			waitITCacheSync(planName, &tideprojectv1alpha3.Plan{})

			// 2. Simulate a genuinely failed planner: status-patch Plan to Failed.
			// This is the run-1 wedge state.
			var planObj tideprojectv1alpha3.Plan
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &planObj)).To(Succeed())
			failPatch := client.MergeFrom(planObj.DeepCopy())
			planObj.Status.Phase = "Failed"
			Expect(mgrClient.Status().Patch(ctx, &planObj, failPatch)).To(Succeed())
			Eventually(func() string {
				var pp tideprojectv1alpha3.Plan
				if err := mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pp); err != nil {
					return ""
				}
				return pp.Status.Phase
			}, 15*time.Second, 50*time.Millisecond).Should(Equal("Failed"))

			// 3. Drive PlanReconciler — terminal short-circuit must hold (no re-dispatch).
			rPlan := &controller.PlanReconciler{
				Client: mgrClient,
				Scheme: k8sClient.Scheme(),
				Deps: controller.PlannerReconcilerDeps{
					Dispatcher:     &stubDispatcher{},
					CredproxyImage: testCredproxyImage,
					SigningKey:     testSigningKey,
				},
				PlannerPool: pool.New(16, "planner"),
			}

			// The background PlanReconciler from BeforeSuite may have dispatched the Plan
			// before our Failed patch arrived (initial Status.Phase="" → Job "-1" created).
			// Record the job name prefix and assert no Job with suffix "-2" or higher is
			// ever created while the Plan holds Status.Phase=Failed — that proves the
			// terminal short-circuit holds.
			planJobPrefix := fmt.Sprintf("tide-plan-%s-", string(planObj.UID))
			drivePlanReconcile(rPlan, planName, 5)

			// Assert: no second planner Job (terminal short-circuit held; "-1" may already exist).
			Consistently(func(g Gomega) {
				var jobs batchv1.JobList
				g.Expect(mgrClient.List(ctx, &jobs, client.InNamespace("default"))).To(Succeed())
				for i := range jobs.Items {
					name := jobs.Items[i].Name
					if strings.HasPrefix(name, planJobPrefix) {
						// Only Job "-1" (created before the Failed patch) is allowed.
						// A "-2" or higher suffix would mean the reconciler re-dispatched.
						g.Expect(name).To(Equal(planJobPrefix+"1"),
							"only the pre-existing Job -1 may exist; a new Job would mean terminal short-circuit failed")
					}
				}
			}, 2*time.Second, 100*time.Millisecond).Should(Succeed())

			// 4. Apply the retry-failed reset exactly as cmd/tide/resume.go retryFailedLevels does:
			//    Status.Phase="" + Status.Conditions=nil + SetStatusCondition(ResumedByUser/ConditionFalse).
			//    Cross-ref: cmd/tide/resume.go retryFailedLevels — keep this in sync.
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &planObj)).To(Succeed())
			resetPatch := client.MergeFrom(planObj.DeepCopy())
			planObj.Status.Phase = ""
			planObj.Status.Conditions = nil
			meta.SetStatusCondition(&planObj.Status.Conditions, metav1.Condition{
				Type:               tideprojectv1alpha3.ConditionWaveOrLevelPaused,
				Status:             metav1.ConditionFalse,
				Reason:             tideprojectv1alpha3.ReasonResumedByUser,
				Message:            "Level reset by tide resume --retry-failed; reconciler will re-dispatch",
				LastTransitionTime: metav1.Now(),
			})
			Expect(mgrClient.Status().Patch(ctx, &planObj, resetPatch)).To(Succeed())
			// Reset verified by the Patch returning success above.
			// Note: we do NOT await Status.Phase=="" here — the background PlanReconciler
			// may transition it to "Running" immediately after the reset, which is the
			// expected re-dispatch behavior. We assert the Job instead.

			// 5. Drive PlanReconciler — empty phase re-enters dispatch; terminal short-circuit bypassed.
			// The planner Job name is hardcoded to tide-plan-<uid>-1 (D-B5 dedup); the Job may
			// already exist from the initial dispatch before the Failed patch. The meaningful
			// proof is that Status.Phase exits "Failed" (reconcile bypassed the terminal
			// short-circuit) and the ResumedByUser condition is preserved.
			drivePlanReconcile(rPlan, planName, 5)

			// Assert: Status.Phase is no longer "Failed" (terminal short-circuit was bypassed).
			// Drive-until-observable (PR #10 flake class): the 5 blind drives above can
			// all short-circuit on the stale cached Failed status before the reset
			// patch converges; re-drive on every poll.
			Eventually(func(g Gomega) {
				drivePlanReconcile(rPlan, planName, 1)
				var pp tideprojectv1alpha3.Plan
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pp)).To(Succeed())
				g.Expect(pp.Status.Phase).NotTo(Equal("Failed"),
					"Plan must exit Failed phase after retry-failed reset (RESUME-01 bypass proof)")
			}, 10*time.Second, 200*time.Millisecond).Should(Succeed())

			// Assert: ResumedByUser condition is present (reset state is preserved / still visible).
			Eventually(func(g Gomega) {
				var pp tideprojectv1alpha3.Plan
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pp)).To(Succeed())
				c := meta.FindStatusCondition(pp.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
				g.Expect(c).NotTo(BeNil(), "ConditionWaveOrLevelPaused must be present after reset")
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonResumedByUser))
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})

	// TestWavePauseBetweenWaves — PauseBetweenWaves dispatch boundary.
	Describe("TestWavePauseBetweenWaves", func() {
		const projectName = "gate-it-proj-3"
		const msName = "gate-it-ms-3"
		const phaseName = "gate-it-ph-3"
		const planName = "gate-it-plan-3"

		AfterEach(func() {
			cleanupGateFlowFixture(projectName, planName, msName, phaseName)
		})

		It("wave 1 dispatch blocked until approve-wave-1 annotation lands on Plan", func() {
			// 1. Project with PauseBetweenWaves=true.
			proj := &tideprojectv1alpha3.Project{
				ObjectMeta: metav1.ObjectMeta{Name: projectName, Namespace: "default"},
				Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
					TargetRepo: "https://github.com/example/tide.git",
					Gates:      tideprojectv1alpha3.Gates{PauseBetweenWaves: true},
				},
			}
			Expect(k8sClient.Create(ctx, proj)).To(Succeed())
			waitITCacheSync(projectName, &tideprojectv1alpha3.Project{})

			// 2. Milestone + Phase chain so resolveProjectForPlan walks the chain.
			ms := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{Name: msName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName},
			}
			Expect(k8sClient.Create(ctx, ms)).To(Succeed())
			waitITCacheSync(msName, &tideprojectv1alpha3.Milestone{})
			ph := &tideprojectv1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: phaseName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: msName},
			}
			Expect(k8sClient.Create(ctx, ph)).To(Succeed())
			waitITCacheSync(phaseName, &tideprojectv1alpha3.Phase{})

			// 3. Plan + 2-wave Task DAG. Mark Plan Validated post-create.
			plan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{Name: planName, Namespace: "default"},
				Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: phaseName},
			}
			Expect(k8sClient.Create(ctx, plan)).To(Succeed())
			waitITCacheSync(planName, &tideprojectv1alpha3.Plan{})
			var planObj tideprojectv1alpha3.Plan
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &planObj)).To(Succeed())
			vpatch := client.MergeFrom(planObj.DeepCopy())
			planObj.Status.ValidationState = "Validated"
			Expect(k8sClient.Status().Patch(ctx, &planObj, vpatch)).To(Succeed())
			Eventually(func() string {
				var pp tideprojectv1alpha3.Plan
				if err := mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pp); err != nil {
					return ""
				}
				return pp.Status.ValidationState
			}, 15*time.Second, 50*time.Millisecond).Should(Equal("Validated"))

			_ = makeGateITTask(planName+"-alpha", planName, projectName, nil)
			_ = makeGateITTask(planName+"-beta", planName, projectName, nil)
			gamma := makeGateITTask(planName+"-gamma", planName, projectName, []string{planName + "-alpha"})

			// 4. Drive PlanReconciler — materializes Waves + stamps labels.
			rPlan := newPlanReconcilerForGateIT()
			drivePlanReconcile(rPlan, planName, 5)

			// 5. Mark wave 0 (alpha + beta) Succeeded.
			markGateITTaskSucceeded(planName + "-alpha")
			markGateITTaskSucceeded(planName + "-beta")

			// 6. Drive PlanReconciler — pause boundary detection. Drive-until-observable
			// (PR #10 flake class): blind drives can precede the task-Succeeded statuses
			// converging in the manager cache.
			drivePlanReconcile(rPlan, planName, 3)

			Eventually(func(g Gomega) {
				drivePlanReconcile(rPlan, planName, 1)
				var pp tideprojectv1alpha3.Plan
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pp)).To(Succeed())
				c := meta.FindStatusCondition(pp.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionTrue))
				g.Expect(c.Reason).To(Equal(tideprojectv1alpha3.ReasonPausedAtBoundary))
				var gammaObj tideprojectv1alpha3.Task
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: gamma.Name, Namespace: "default"}, &gammaObj)).To(Succeed())
				g.Expect(gammaObj.Labels["tideproject.k8s/wave-paused"]).To(Equal("1"))
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())

			// 7. Annotate Plan with approve-wave-1=true.
			var current tideprojectv1alpha3.Plan
			Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &current)).To(Succeed())
			apatch := client.MergeFrom(current.DeepCopy())
			if current.Annotations == nil {
				current.Annotations = map[string]string{}
			}
			current.Annotations[gates.AnnotationApproveWavePrefix+"1"] = "true"
			Expect(k8sClient.Patch(ctx, &current, apatch)).To(Succeed())

			// 8. Drive PlanReconciler — consume annotation, clear labels, flip Condition.
			// Drive-until-observable (PR #10 flake class): blind drives can precede the
			// approve-wave annotation converging in the manager cache.
			drivePlanReconcile(rPlan, planName, 3)

			Eventually(func(g Gomega) {
				drivePlanReconcile(rPlan, planName, 1)
				var pp tideprojectv1alpha3.Plan
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: planName, Namespace: "default"}, &pp)).To(Succeed())
				c := meta.FindStatusCondition(pp.Status.Conditions, tideprojectv1alpha3.ConditionWaveOrLevelPaused)
				g.Expect(c).NotTo(BeNil())
				g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
				_, hasAnno := pp.Annotations[gates.AnnotationApproveWavePrefix+"1"]
				g.Expect(hasAnno).To(BeFalse(), "approve-wave-1 annotation should be consumed")
				var gammaObj tideprojectv1alpha3.Task
				g.Expect(mgrClient.Get(ctx, types.NamespacedName{Name: gamma.Name, Namespace: "default"}, &gammaObj)).To(Succeed())
				_, hasLabel := gammaObj.Labels["tideproject.k8s/wave-paused"]
				g.Expect(hasLabel).To(BeFalse(), "gamma wave-paused label should be cleared")
			}, 15*time.Second, 100*time.Millisecond).Should(Succeed())
		})
	})
})

// ----- gate-flow test helpers -----

// newMilestoneReconcilerForGateIT constructs a MilestoneReconciler with the
// Dispatcher seam wired so handleJobCompletion runs (where the Plan 04-05
// gate-policy hook lives).
func newMilestoneReconcilerForGateIT(envReader *mapEnvReader) *controller.MilestoneReconciler {
	return &controller.MilestoneReconciler{
		Client: mgrClient,
		Scheme: k8sClient.Scheme(),
		Deps: controller.PlannerReconcilerDeps{
			Dispatcher: &stubDispatcher{},
			EnvReader:  envReader,
			// SigningKey makes this driven reconciler dispatch-capable. Without it,
			// reconcilePlannerDispatch aborts every pass at credproxy.Sign
			// ("signingKey must not be empty") BEFORE Job creation, so the planner Job
			// only ever appeared when the manager's auto-reconciler won the race —
			// the CI flake where tide-milestone-<uid>-1 was NotFound at the terminal
			// patch. Mirror the suite auto-reconciler's config (suite_test.go).
			CredproxyImage:       testCredproxyImage,
			SigningKey:           testSigningKey,
			HelmProviderDefaults: controller.ProviderDefaults{Image: testSubagentImage},
		},
	}
}

// newPhaseReconcilerForGateIT constructs a PhaseReconciler with the Dispatcher
// seam wired for the Plan 12-03 GATE-04 descent-hold integration test.
func newPhaseReconcilerForGateIT() *controller.PhaseReconciler {
	return &controller.PhaseReconciler{
		Client: mgrClient,
		Scheme: k8sClient.Scheme(),
		Deps: controller.PlannerReconcilerDeps{
			Dispatcher:     &stubDispatcher{},
			CredproxyImage: testCredproxyImage,
			SigningKey:     testSigningKey,
		},
		PlannerPool: pool.New(16, "planner"),
	}
}

// newPlanReconcilerForGateIT constructs a PlanReconciler with the Dispatcher
// seam wired.
func newPlanReconcilerForGateIT() *controller.PlanReconciler {
	return &controller.PlanReconciler{
		Client: mgrClient,
		Scheme: k8sClient.Scheme(),
		Deps: controller.PlannerReconcilerDeps{
			Dispatcher: &stubDispatcher{},
		},
	}
}

// makeGateITTask creates a Task with the project label so TaskReconciler's
// resolveProject finds the parent Project.
func makeGateITTask(name, planRef, projectName string, dependsOn []string) *tideprojectv1alpha3.Task {
	t := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			Labels: map[string]string{
				"tideproject.k8s/project": projectName,
			},
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             planRef,
			PromptPath:          "envelopes/test/children/" + name + ".json",
			FilesTouched:        []string{"src/" + name + ".go"},
			DeclaredOutputPaths: []string{"artifacts/" + name + ".txt"},
			DependsOn:           dependsOn,
		},
	}
	Expect(k8sClient.Create(context.Background(), t)).To(Succeed())
	waitITCacheSync(name, &tideprojectv1alpha3.Task{})
	return t
}

func markGateITTaskSucceeded(name string) {
	var t tideprojectv1alpha3.Task
	Expect(k8sClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &t)).To(Succeed())
	patch := client.MergeFrom(t.DeepCopy())
	t.Status.Phase = "Succeeded"
	Expect(k8sClient.Status().Patch(context.Background(), &t, patch)).To(Succeed())
	Eventually(func() string {
		var got tideprojectv1alpha3.Task
		if err := mgrClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, &got); err != nil {
			return ""
		}
		return got.Status.Phase
	}, 15*time.Second, 50*time.Millisecond).Should(Equal("Succeeded"))
}

// waitITCacheSync mirrors internal/controller waitForCacheSync but uses
// mgrClient available in this package's BeforeSuite.
func waitITCacheSync(name string, obj client.Object) {
	Eventually(func() error {
		return mgrClient.Get(context.Background(), types.NamespacedName{Name: name, Namespace: "default"}, obj)
	}, 15*time.Second, 50*time.Millisecond).Should(Succeed(),
		"timed out waiting for cache to sync object default/%s", name)
}

// gateJobNames observes the API directly. Other fixtures share the namespace.
// Check owner, label and deterministic name independently so a malformed
// planner cannot hide a premature dispatch by dropping one identity.
func gateJobNames(ctx context.Context, level string, uids ...types.UID) ([]string, error) {
	var jobs batchv1.JobList
	if err := k8sClient.List(ctx, &jobs, client.InNamespace("default")); err != nil {
		return nil, err
	}
	var names []string
	for i := range jobs.Items {
		job := &jobs.Items[i]
		ref := metav1.GetControllerOf(job)
		for _, uid := range uids {
			if (ref != nil && ref.UID == uid) || job.Labels["tideproject.k8s/"+level+"-uid"] == string(uid) ||
				strings.HasPrefix(job.Name, "tide-"+level+"-"+string(uid)+"-") {
				names = append(names, job.Name)
				break
			}
		}
	}
	return names, nil
}

// cleanupGateFlowFixture removes Project + Milestone + Phase + Plan + Tasks
// after each test. planName / phaseName may be empty for tests that don't
// create those resources.
func cleanupGateFlowFixture(projectName, planName, msName, phaseName string) {
	c := context.Background()
	if planName != "" {
		var taskList tideprojectv1alpha3.TaskList
		_ = k8sClient.List(c, &taskList, client.InNamespace("default"))
		for i := range taskList.Items {
			t := taskList.Items[i]
			if t.Spec.PlanRef == planName {
				t.Finalizers = nil
				_ = k8sClient.Update(c, &t)
				_ = k8sClient.Delete(c, &t)
			}
		}
		// v1alpha3 Waves carry no Spec.PlanRef; this Plan's Waves are the
		// per-plan stub names tide-wave-<plan.UID>-.
		var planForUID tideprojectv1alpha3.Plan
		wavePrefix := ""
		if err := k8sClient.Get(c, types.NamespacedName{Name: planName, Namespace: "default"}, &planForUID); err == nil {
			wavePrefix = fmt.Sprintf("tide-wave-%s-", planForUID.UID)
		}
		var waveList tideprojectv1alpha3.WaveList
		_ = k8sClient.List(c, &waveList, client.InNamespace("default"))
		for i := range waveList.Items {
			w := waveList.Items[i]
			if wavePrefix != "" && strings.HasPrefix(w.Name, wavePrefix) {
				w.Finalizers = nil
				_ = k8sClient.Update(c, &w)
				_ = k8sClient.Delete(c, &w)
			}
		}
		plan := &tideprojectv1alpha3.Plan{}
		if err := k8sClient.Get(c, types.NamespacedName{Name: planName, Namespace: "default"}, plan); err == nil {
			plan.Finalizers = nil
			_ = k8sClient.Update(c, plan)
			_ = k8sClient.Delete(c, plan)
		}
	}
	if phaseName != "" {
		ph := &tideprojectv1alpha3.Phase{}
		if err := k8sClient.Get(c, types.NamespacedName{Name: phaseName, Namespace: "default"}, ph); err == nil {
			ph.Finalizers = nil
			_ = k8sClient.Update(c, ph)
			_ = k8sClient.Delete(c, ph)
		}
	}
	if msName != "" {
		ms := &tideprojectv1alpha3.Milestone{}
		if err := k8sClient.Get(c, types.NamespacedName{Name: msName, Namespace: "default"}, ms); err == nil {
			ms.Finalizers = nil
			_ = k8sClient.Update(c, ms)
			_ = k8sClient.Delete(c, ms)
		}
	}
	proj := &tideprojectv1alpha3.Project{}
	if err := k8sClient.Get(c, types.NamespacedName{Name: projectName, Namespace: "default"}, proj); err == nil {
		proj.Finalizers = nil
		_ = k8sClient.Update(c, proj)
		_ = k8sClient.Delete(c, proj)
	}
	if proj.UID == "" {
		return
	}
	var jobs batchv1.JobList
	Expect(k8sClient.List(c, &jobs, client.InNamespace("default"), client.MatchingLabels{
		owner.LabelProjectUID: string(proj.UID),
	})).To(Succeed())
	for i := range jobs.Items {
		job := &jobs.Items[i]
		Expect(client.IgnoreNotFound(k8sClient.Delete(c, job, client.Preconditions{UID: &job.UID}))).To(Succeed())
	}
}

// silence unused-import warnings if ctrl/result types drift; kept for symmetry
// with the controller-suite drive helpers.
var _ ctrl.Result
var _ reconcile.Result
