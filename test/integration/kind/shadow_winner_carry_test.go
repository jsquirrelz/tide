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

package kind_integration

// shadow_winner_carry_test.go — Layer B kind integration test for Plan
// 57-22 DEFECT 2
// (.planning/debug/tidepool-winner-reporter-jobname-collision-57-15-lap3.md):
// the deterministic, non-billable full-path proof that a tidepool rung
// winner's real decomposition materializes under the target Plan even when
// a stale, colliding reporter Job for the SAME parent Plan already exists.
//
// Mirrors tidepool_ceiling_test.go's shape (real in-cluster git remote,
// config-declared tidepool, stub-subagent zero-spend dispatch) but drives a
// single Rung="plan" quorum group rather than a two-group cap scenario. The
// stub subagent's planner-mode dispatch (dispatchPlannerSuccess) emits a
// single fixed child Task "stub-task-1" — the ground-truth artifact this
// spec asserts lands owned by the Plan.
//
// NON-billable: the stub subagent + reporter/push Jobs run; no LLM is
// dispatched (the floor evaluator's LLM judge is a SEPARATE, deliberately
// NOT-dispatched concern here — its evidence-correctness is proven
// deterministically by Plan 57-22 Task 1's systemloop envtest).

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/owner"
)

const (
	winnerCarryNS      = "shadow-winner-carry-test"
	winnerCarryProject = "wc-project"
	winnerCarryMS      = "wc-milestone"
	winnerCarryPhase   = "wc-phase"
	winnerCarryPlan    = "wc-plan"
	winnerCarryGroup   = "wc-group"

	// winnerCarryTargetRepo is a REAL in-cluster git remote (git-http-server
	// serving a bootstrapped bare repo on demo-remote-pvc) — the parent
	// Plan's boundary integration push must reach a remote even though the
	// Rung="plan" winner's own tide/wt-* branch is deliberately excluded
	// from that push (merges 0 branches; D-A4/succeededTaskBranches). Mirrors
	// tidepool_ceiling_test.go's ceilingTargetRepo.
	winnerCarryTargetRepo = "http://git-http-server." + winnerCarryNS + ".svc.cluster.local/demo-remote.git"
)

var _ = Describe("Tidepool winner-carry survives a colliding reporter Job name (Plan 57-22 DEFECT 2)", Label("kind"), func() {
	BeforeEach(func() {
		skipIfCRDsOnlyMode()
		createNamespace(winnerCarryNS)
		ensureProviderSecret(winnerCarryNS)

		loadRequiredImage(mediumHTTPDemoInitImage)
		loadRequiredImage(mediumHTTPServerImage)

		By("Provisioning the demo-remote PVC + bootstrapping the bare repo (demo-remote-init Job)")
		Expect(applyYAML(mediumDemoRemotePVCYAML(winnerCarryNS))).To(Succeed(),
			"demo-remote-pvc must be created in "+winnerCarryNS)
		Expect(applyYAML(mediumDemoRemoteInitJobYAML(winnerCarryNS))).To(Succeed(),
			"demo-remote-init Job must be applied into "+winnerCarryNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Complete",
				"job/demo-remote-init", "-n", winnerCarryNS, "--timeout=10s")
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("demo-remote-init Job not yet Complete: %w\n%s", err, out)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"demo-remote-init Job must reach Complete within 2 minutes")

		By("Applying the git-http-server Deployment + Service and waiting for Available")
		Expect(applyYAML(mediumGitHTTPServerYAML(winnerCarryNS))).To(Succeed(),
			"git-http-server Deployment+Service must be applied into "+winnerCarryNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Available",
				"deployment/git-http-server", "-n", winnerCarryNS, "--timeout=10s")
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("git-http-server Deployment not yet Available: %w\n%s", err, out)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"git-http-server Deployment must reach Available within 2 minutes")

		parents := []client.Object{
			newStubProject(winnerCarryNS, winnerCarryProject,
				withTargetRepo(winnerCarryTargetRepo),
				withProviderSecret("tide-provider-secret"),
				withBudget(100000)),
			newStubMilestone(winnerCarryNS, winnerCarryMS, winnerCarryProject),
			newStubPhase(winnerCarryNS, winnerCarryPhase, winnerCarryMS),
		}
		for _, o := range parents {
			Expect(createFixture(ctx, o)).To(Succeed())
		}
	})

	AfterEach(func() {
		if CurrentSpecReport().Failed() {
			dumpNamespaceState(winnerCarryNS)
			dumpCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
			cmd := exec.CommandContext(dumpCtx, "kubectl", "--kubeconfig", kubeconfigPath,
				"get", "task", "-n", winnerCarryNS, "-o", "yaml")
			out, _ := cmd.CombinedOutput()
			cancel()
			GinkgoWriter.Printf("--- kubectl get task -o yaml (%s) ---\n%s", winnerCarryNS, string(out))
			exportKindLogs()
		}
		deleteNamespaceAndWait(winnerCarryNS)
	})

	It("materializes the quorum winner's real child under the Plan even with a pre-existing colliding reporter Job", func() {
		plan := newStubPlan(winnerCarryNS, winnerCarryPlan, winnerCarryPhase, withPlanProjectLabel(winnerCarryProject))
		Expect(createFixture(ctx, plan)).To(Succeed())

		var planLive tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &planLive)).To(Succeed())

		// A directly-applied stub Plan never runs a planner Job, so it never
		// gets ValidationState=Validated stamped by handlePlannerJobCompletion
		// — stamp it directly, mirroring tidepool_ceiling_test.go's identical
		// precondition.
		Eventually(func() error {
			var pl tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &pl); err != nil {
				return err
			}
			if pl.Status.ValidationState == "Validated" {
				return nil
			}
			patch := client.MergeFrom(pl.DeepCopy())
			pl.Status.ValidationState = "Validated"
			return k8sClient.Status().Patch(ctx, &pl, patch)
		}, 30*time.Second, time.Second).Should(Succeed(),
			"stub wc-plan must accept the ValidationState=Validated stamp")

		By("Pre-seeding a REAL, Succeeded reporter Job at the OLD colliding name — reproduces an ordinary ancestor-planner's own trace-only reporter for this SAME Plan")
		collidingJobName := controller.ReporterJobNameFor(planLive.UID, 0)
		backoff := int32(1)
		collideJob := &batchv1.Job{
			ObjectMeta: metav1.ObjectMeta{
				Name:      collidingJobName,
				Namespace: winnerCarryNS,
				Labels:    map[string]string{"tideproject.k8s/role": controller.ReporterRoleLabel},
			},
			Spec: batchv1.JobSpec{
				BackoffLimit: &backoff,
				Template: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels: map[string]string{"tideproject.k8s/role": controller.ReporterRoleLabel},
					},
					Spec: corev1.PodSpec{
						RestartPolicy: corev1.RestartPolicyNever,
						Containers: []corev1.Container{
							{Name: "collide", Image: "busybox:1.36", Command: []string{"true"}},
						},
					},
				},
			},
		}
		Expect(k8sClient.Create(ctx, collideJob)).To(Succeed())
		Eventually(func() bool {
			var j batchv1.Job
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: collidingJobName, Namespace: winnerCarryNS}, &j); err != nil {
				return false
			}
			return isJobSucceededShort(&j)
		}, 2*time.Minute, 2*time.Second).Should(BeTrue(),
			"the colliding reporter Job must reach a REAL Complete before the tidepool group is created")

		By("Creating the config-declared quorum tidepool (n=2, minSuccess=2, Rung=plan)")
		Expect(createFixture(ctx, newStubTask(winnerCarryNS, winnerCarryGroup, winnerCarryPlan,
			withTaskProjectLabel(winnerCarryProject),
			withTidepool(2, "quorum", 2),
			withTidepoolRung("plan"),
		))).To(Succeed())

		s0 := winnerCarryGroup + "-s0"
		s1 := winnerCarryGroup + "-s1"

		By("Waiting for both siblings to materialize")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() error {
				return k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, &tideprojectv1alpha3.Task{})
			}, 30*time.Second, time.Second).Should(Succeed(), "sibling %s must materialize", n)
		}

		By("Waiting for both siblings to dispatch as PLANNER Jobs and succeed")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() string {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, t); err != nil {
					return ""
				}
				return t.Status.Phase
			}, 90*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
				"sibling %s should dispatch as a planner and succeed", n)
		}

		By("Asserting exactly one quorum winner was stamped")
		// Eventually-wrapped: winner-stamping is a SEPARATE reconcile pass after
		// both siblings reach Succeeded (the quorum/reduce controller logic runs
		// on its own reconcile, not synchronously with a sibling's own phase
		// transition) — a race invisible at normal reconcile latency but real
		// under host contention severe enough to delay that follow-up reconcile
		// past the moment this assertion first checks (observed live: a
		// synchronous check flaked 0-of-2 stamped under sustained CPU
		// starvation). Mirrors the reduce-Succeeded Eventually immediately below.
		Eventually(func() int {
			winners := 0
			for _, name := range []string{s0, s1} {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: winnerCarryNS}, t); err != nil {
					return -1
				}
				if t.Labels[owner.LabelTidepoolWinner] == "true" {
					winners++
				}
			}
			return winners
		}, 30*time.Second, time.Second).Should(Equal(1), "exactly one sibling must be stamped the quorum winner")

		By("Asserting the quorum reduce converges Succeeded — the winner-carry reporter must resolve on ITS OWN Job, never the stale colliding one")
		Eventually(func() string {
			var reduce tideprojectv1alpha3.Task
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryGroup, Namespace: winnerCarryNS}, &reduce); err != nil {
				return ""
			}
			return reduce.Status.Phase
		}, 3*time.Minute, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"the quorum reduce must converge Succeeded once the winner's OWN materializing reporter Job completes")

		By("Asserting the winner's real child ('stub-task-1') materialized as a Task CRD owned by the Plan — DEFECT 2's false-green silently produces ZERO children here")
		var child tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "stub-task-1", Namespace: winnerCarryNS}, &child)).To(Succeed(),
			"the quorum winner's decomposed child must exist — the reporter Job-name collision silently drops it")
		ownedByPlan := false
		for _, ref := range child.OwnerReferences {
			if ref.UID == planLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByPlan = true
			}
		}
		Expect(ownedByPlan).To(BeTrue(), "stub-task-1 must be owned (Controller=true) by the target Plan")

		By("Asserting a DISTINCT winner-carry reporter Job was created — the stale colliding Job was never mistaken for it")
		var jobs batchv1.JobList
		Expect(k8sClient.List(ctx, &jobs, client.InNamespace(winnerCarryNS),
			client.MatchingLabels{"tideproject.k8s/role": controller.ReporterRoleLabel})).To(Succeed())
		distinctNames := map[string]bool{}
		for _, j := range jobs.Items {
			distinctNames[j.Name] = true
		}
		Expect(distinctNames).To(HaveKey(collidingJobName), "the pre-seeded colliding Job must still be present, unmodified")
		Expect(len(distinctNames)).To(BeNumerically(">", 1),
			"a SECOND, distinct reporter Job (the real winner-carrier, named off the winner sibling's own UID) must have been created — not just the stale colliding one reused")

		GinkgoWriter.Println("Plan 57-22 DEFECT 2: winner-carry survived a colliding reporter Job name — winner's child materialized under the Plan, reduce converged Succeeded")
	})

	// The three It blocks below extend the 57-22 plan-rung proof to the
	// remaining rungs the generalized resolveRungWinnerParent walk added
	// (Plan 57.1-01, MIG-04/SYS-02). Each reuses the SAME hosting Plan
	// (winnerCarryPlan, referencing winnerCarryPhase) the plan-rung scenario
	// creates — per 57.1-PATTERNS.md's Architecture Patterns note, the
	// phase/milestone/project rungs' materialization TARGET is an ancestor of
	// the hosting Plan already present in this Describe's BeforeEach
	// hierarchy (winnerCarryProject -> winnerCarryMS -> winnerCarryPhase), so
	// no new fixture objects are needed — only the rung value, the expected
	// child Kind/Name (per the stub subagent's per-level emission table), and
	// the expected owner change. Each scenario also asserts the child is NOT
	// owned by the hosting Plan, so a resolver regression that flattens every
	// rung back to "Plan" fails here even if the plan-rung scenario above
	// happens to still pass (T-571-02-01).

	It("materializes a phase-rung winner's real child ('stub-plan-1', a Plan) under the target Phase, not the hosting Plan", func() {
		plan := newStubPlan(winnerCarryNS, winnerCarryPlan, winnerCarryPhase, withPlanProjectLabel(winnerCarryProject))
		Expect(createFixture(ctx, plan)).To(Succeed())

		var planLive tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &planLive)).To(Succeed())

		Eventually(func() error {
			var pl tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &pl); err != nil {
				return err
			}
			if pl.Status.ValidationState == "Validated" {
				return nil
			}
			patch := client.MergeFrom(pl.DeepCopy())
			pl.Status.ValidationState = "Validated"
			return k8sClient.Status().Patch(ctx, &pl, patch)
		}, 30*time.Second, time.Second).Should(Succeed(),
			"stub wc-plan must accept the ValidationState=Validated stamp")

		var phaseLive tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPhase, Namespace: winnerCarryNS}, &phaseLive)).To(Succeed())

		group := winnerCarryGroup + "-phase"
		Expect(createFixture(ctx, newStubTask(winnerCarryNS, group, winnerCarryPlan,
			withTaskProjectLabel(winnerCarryProject),
			withTidepool(2, "quorum", 2),
			withTidepoolRung("phase"),
		))).To(Succeed())

		s0, s1 := group+"-s0", group+"-s1"

		By("Waiting for both siblings to materialize")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() error {
				return k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, &tideprojectv1alpha3.Task{})
			}, 30*time.Second, time.Second).Should(Succeed(), "sibling %s must materialize", n)
		}

		By("Waiting for both siblings to dispatch as PLANNER Jobs at Level=phase and succeed")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() string {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, t); err != nil {
					return ""
				}
				return t.Status.Phase
			}, 90*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
				"sibling %s should dispatch as a phase-rung planner and succeed", n)
		}

		By("Asserting exactly one quorum winner was stamped")
		// Eventually-wrapped: winner-stamping is a SEPARATE reconcile pass after
		// both siblings reach Succeeded (the quorum/reduce controller logic runs
		// on its own reconcile, not synchronously with a sibling's own phase
		// transition) — a race invisible at normal reconcile latency but real
		// under host contention severe enough to delay that follow-up reconcile
		// past the moment this assertion first checks (observed live: a
		// synchronous check flaked 0-of-2 stamped under sustained CPU
		// starvation). Mirrors the reduce-Succeeded Eventually immediately below.
		Eventually(func() int {
			winners := 0
			for _, name := range []string{s0, s1} {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: winnerCarryNS}, t); err != nil {
					return -1
				}
				if t.Labels[owner.LabelTidepoolWinner] == "true" {
					winners++
				}
			}
			return winners
		}, 30*time.Second, time.Second).Should(Equal(1), "exactly one sibling must be stamped the quorum winner")

		By("Asserting the quorum reduce converges Succeeded once the phase-rung winner-carry reporter completes")
		Eventually(func() string {
			var reduce tideprojectv1alpha3.Task
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: group, Namespace: winnerCarryNS}, &reduce); err != nil {
				return ""
			}
			return reduce.Status.Phase
		}, 3*time.Minute, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"the quorum reduce must converge Succeeded once the phase-rung winner's materializing reporter Job completes")

		By("Asserting the winner's real child ('stub-plan-1') materialized as a Plan CRD owned by the target Phase, NOT the hosting Plan")
		var child tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "stub-plan-1", Namespace: winnerCarryNS}, &child)).To(Succeed(),
			"the phase-rung winner's decomposed child Plan must exist")
		ownedByPhase, ownedByHostingPlan := false, false
		for _, ref := range child.OwnerReferences {
			if ref.UID == phaseLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByPhase = true
			}
			if ref.UID == planLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByHostingPlan = true
			}
		}
		Expect(ownedByPhase).To(BeTrue(), "stub-plan-1 must be owned (Controller=true) by the target Phase")
		Expect(ownedByHostingPlan).To(BeFalse(), "stub-plan-1 must NOT be owned by the hosting Plan — a flattened resolver would fail this")

		GinkgoWriter.Println("Phase 57.1-02: phase-rung winner-carry — winner's child materialized under the target Phase, reduce converged Succeeded")
	})

	It("materializes a milestone-rung winner's real child ('stub-phase-1', a Phase) under the target Milestone, not the hosting Plan", func() {
		plan := newStubPlan(winnerCarryNS, winnerCarryPlan, winnerCarryPhase, withPlanProjectLabel(winnerCarryProject))
		Expect(createFixture(ctx, plan)).To(Succeed())

		var planLive tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &planLive)).To(Succeed())

		Eventually(func() error {
			var pl tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &pl); err != nil {
				return err
			}
			if pl.Status.ValidationState == "Validated" {
				return nil
			}
			patch := client.MergeFrom(pl.DeepCopy())
			pl.Status.ValidationState = "Validated"
			return k8sClient.Status().Patch(ctx, &pl, patch)
		}, 30*time.Second, time.Second).Should(Succeed(),
			"stub wc-plan must accept the ValidationState=Validated stamp")

		var msLive tideprojectv1alpha3.Milestone
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryMS, Namespace: winnerCarryNS}, &msLive)).To(Succeed())

		group := winnerCarryGroup + "-milestone"
		Expect(createFixture(ctx, newStubTask(winnerCarryNS, group, winnerCarryPlan,
			withTaskProjectLabel(winnerCarryProject),
			withTidepool(2, "quorum", 2),
			withTidepoolRung("milestone"),
		))).To(Succeed())

		s0, s1 := group+"-s0", group+"-s1"

		By("Waiting for both siblings to materialize")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() error {
				return k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, &tideprojectv1alpha3.Task{})
			}, 30*time.Second, time.Second).Should(Succeed(), "sibling %s must materialize", n)
		}

		By("Waiting for both siblings to dispatch as PLANNER Jobs at Level=milestone and succeed")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() string {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, t); err != nil {
					return ""
				}
				return t.Status.Phase
			}, 90*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
				"sibling %s should dispatch as a milestone-rung planner and succeed", n)
		}

		By("Asserting exactly one quorum winner was stamped")
		// Eventually-wrapped: winner-stamping is a SEPARATE reconcile pass after
		// both siblings reach Succeeded (the quorum/reduce controller logic runs
		// on its own reconcile, not synchronously with a sibling's own phase
		// transition) — a race invisible at normal reconcile latency but real
		// under host contention severe enough to delay that follow-up reconcile
		// past the moment this assertion first checks (observed live: a
		// synchronous check flaked 0-of-2 stamped under sustained CPU
		// starvation). Mirrors the reduce-Succeeded Eventually immediately below.
		Eventually(func() int {
			winners := 0
			for _, name := range []string{s0, s1} {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: winnerCarryNS}, t); err != nil {
					return -1
				}
				if t.Labels[owner.LabelTidepoolWinner] == "true" {
					winners++
				}
			}
			return winners
		}, 30*time.Second, time.Second).Should(Equal(1), "exactly one sibling must be stamped the quorum winner")

		By("Asserting the quorum reduce converges Succeeded once the milestone-rung winner-carry reporter completes")
		Eventually(func() string {
			var reduce tideprojectv1alpha3.Task
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: group, Namespace: winnerCarryNS}, &reduce); err != nil {
				return ""
			}
			return reduce.Status.Phase
		}, 3*time.Minute, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"the quorum reduce must converge Succeeded once the milestone-rung winner's materializing reporter Job completes")

		By("Asserting the winner's real child ('stub-phase-1') materialized as a Phase CRD owned by the target Milestone, NOT the hosting Plan")
		var child tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "stub-phase-1", Namespace: winnerCarryNS}, &child)).To(Succeed(),
			"the milestone-rung winner's decomposed child Phase must exist")
		ownedByMS, ownedByHostingPlan := false, false
		for _, ref := range child.OwnerReferences {
			if ref.UID == msLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByMS = true
			}
			if ref.UID == planLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByHostingPlan = true
			}
		}
		Expect(ownedByMS).To(BeTrue(), "stub-phase-1 must be owned (Controller=true) by the target Milestone")
		Expect(ownedByHostingPlan).To(BeFalse(), "stub-phase-1 must NOT be owned by the hosting Plan — a flattened resolver would fail this")

		GinkgoWriter.Println("Phase 57.1-02: milestone-rung winner-carry — winner's child materialized under the target Milestone, reduce converged Succeeded")
	})

	It("materializes a project-rung winner's real child ('stub-milestone-1', a Milestone) under the target Project, not the hosting Plan", func() {
		plan := newStubPlan(winnerCarryNS, winnerCarryPlan, winnerCarryPhase, withPlanProjectLabel(winnerCarryProject))
		Expect(createFixture(ctx, plan)).To(Succeed())

		var planLive tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &planLive)).To(Succeed())

		Eventually(func() error {
			var pl tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryPlan, Namespace: winnerCarryNS}, &pl); err != nil {
				return err
			}
			if pl.Status.ValidationState == "Validated" {
				return nil
			}
			patch := client.MergeFrom(pl.DeepCopy())
			pl.Status.ValidationState = "Validated"
			return k8sClient.Status().Patch(ctx, &pl, patch)
		}, 30*time.Second, time.Second).Should(Succeed(),
			"stub wc-plan must accept the ValidationState=Validated stamp")

		var projectLive tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: winnerCarryProject, Namespace: winnerCarryNS}, &projectLive)).To(Succeed())

		group := winnerCarryGroup + "-project"
		Expect(createFixture(ctx, newStubTask(winnerCarryNS, group, winnerCarryPlan,
			withTaskProjectLabel(winnerCarryProject),
			withTidepool(2, "quorum", 2),
			withTidepoolRung("project"),
		))).To(Succeed())

		s0, s1 := group+"-s0", group+"-s1"

		By("Waiting for both siblings to materialize")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() error {
				return k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, &tideprojectv1alpha3.Task{})
			}, 30*time.Second, time.Second).Should(Succeed(), "sibling %s must materialize", n)
		}

		By("Waiting for both siblings to dispatch as PLANNER Jobs at Level=project and succeed")
		for _, name := range []string{s0, s1} {
			n := name
			Eventually(func() string {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: winnerCarryNS}, t); err != nil {
					return ""
				}
				return t.Status.Phase
			}, 90*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
				"sibling %s should dispatch as a project-rung planner and succeed", n)
		}

		By("Asserting exactly one quorum winner was stamped")
		// Eventually-wrapped: winner-stamping is a SEPARATE reconcile pass after
		// both siblings reach Succeeded (the quorum/reduce controller logic runs
		// on its own reconcile, not synchronously with a sibling's own phase
		// transition) — a race invisible at normal reconcile latency but real
		// under host contention severe enough to delay that follow-up reconcile
		// past the moment this assertion first checks (observed live: a
		// synchronous check flaked 0-of-2 stamped under sustained CPU
		// starvation). Mirrors the reduce-Succeeded Eventually immediately below.
		Eventually(func() int {
			winners := 0
			for _, name := range []string{s0, s1} {
				t := &tideprojectv1alpha3.Task{}
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: winnerCarryNS}, t); err != nil {
					return -1
				}
				if t.Labels[owner.LabelTidepoolWinner] == "true" {
					winners++
				}
			}
			return winners
		}, 30*time.Second, time.Second).Should(Equal(1), "exactly one sibling must be stamped the quorum winner")

		By("Asserting the quorum reduce converges Succeeded once the project-rung winner-carry reporter completes")
		Eventually(func() string {
			var reduce tideprojectv1alpha3.Task
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: group, Namespace: winnerCarryNS}, &reduce); err != nil {
				return ""
			}
			return reduce.Status.Phase
		}, 3*time.Minute, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"the quorum reduce must converge Succeeded once the project-rung winner's materializing reporter Job completes")

		By("Asserting the winner's real child ('stub-milestone-1') materialized as a Milestone CRD owned by the target Project, NOT the hosting Plan")
		var child tideprojectv1alpha3.Milestone
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "stub-milestone-1", Namespace: winnerCarryNS}, &child)).To(Succeed(),
			"the project-rung winner's decomposed child Milestone must exist")
		ownedByProject, ownedByHostingPlan := false, false
		for _, ref := range child.OwnerReferences {
			if ref.UID == projectLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByProject = true
			}
			if ref.UID == planLive.UID && ref.Controller != nil && *ref.Controller {
				ownedByHostingPlan = true
			}
		}
		Expect(ownedByProject).To(BeTrue(), "stub-milestone-1 must be owned (Controller=true) by the target Project")
		Expect(ownedByHostingPlan).To(BeFalse(), "stub-milestone-1 must NOT be owned by the hosting Plan — a flattened resolver would fail this")

		GinkgoWriter.Println("Phase 57.1-02: project-rung winner-carry — winner's child materialized under the target Project, reduce converged Succeeded")
	})
})
