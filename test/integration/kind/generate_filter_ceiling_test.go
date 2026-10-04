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

// generate_filter_ceiling_test.go — Layer B kind integration test for Phase
// 59 FAN-04 plan 59-11: the zero-spend, stub-image mechanics prong proving
// the WHOLE generate-and-filter round end-to-end at EACH of the four
// planner seams (plan/phase/milestone/project), at that level's configured
// maxShape ceiling — mirrors tidepool_ceiling_test.go's Describe/It shape
// (feature + guarantee in the description, Label("kind")); verify_panel_
// ceiling_test.go (58-05) is the second directly-comparable shape (a
// mutate-the-shared-release-in-place helm upgrade for the duration of the
// spec, reverted in AfterEach).
//
// Per seam, this spec drives the FULL path on a live single-node kind
// cluster, zero API spend:
//   - N=2 candidate planner siblings dispatch (config-declared via BOTH the
//     chart-tier generateFilter.levels.<level> gate/default AND — at the
//     plan/phase/milestone seams — an explicit spec.generateFilter.n:2
//     request authored directly on the target CR, testdata/generate-
//     filter-ceiling-fixture/hierarchy.yaml).
//   - Each candidate lands its own independent K=1 filter-verifier verdict
//     (dispatchOneFilterVerifier, zero judge Job — D-06).
//   - pickFilterWinner's deterministic severity-weighted pick selects a
//     winner (a tie among identical stub verdicts breaks to the LOWEST
//     LabelTidepoolIndex — sibling s0 — deterministically, D-06).
//   - ONLY the winner's real child materializes (the loser's ChildCRDs are
//     never touched by MaterializeChildCRDs — there is structurally
//     nothing to assert "absent" beyond the winner's child being the ONLY
//     one of its kind ever created in the namespace for that seam).
//   - The round's salvage record stages via a dedicated tide-push Job
//     (D-09), and the non-winner branch prune Job dispatches (D-11) —
//     GenerateFilterSalvagePruned flips True on the round's own reduce
//     Task once both steps have been attempted.
//   - The phase/milestone/project seams additionally exercise
//     ensureRungHostingChain's scratch Plan/Phase anchor synthesis (59-07)
//     live: the scratch anchor(s) are created under the REAL target,
//     carry owner.LabelGenerateFilterHost, and are NEVER themselves
//     dispatched as planners (T-59-07-02's scratch-host self-guard) — the
//     winner's real child lands owned by the REAL target, never the
//     scratch anchor.
//
// The lower seams use N=2; the Project seam uses N=3. Hosting Projects
// keep their Project rail at 2, parking unwanted root rounds before any
// dispatch. The Project-seam target alone permits N=3.
// All four seams run CONCURRENTLY from ONE shared namespace + hierarchy
// apply (testdata/generate-filter-ceiling-fixture/hierarchy.yaml's four
// DISJOINT Project trees) — cheaper than a per-seam namespace lifecycle
// (constrained-VM recipe, CLAUDE.md) and a stronger proof that the four
// seams' rounds don't interfere with each other when the SAME manager
// reconciles them in parallel. A single It asserts all four seams via
// separate By() sections, mirroring tidepool_ceiling_test.go's own
// single-It/multiple-By() shape for its two concurrent tidepool groups.
//
// Non-winner branch prune (D-11) is asserted as ATTEMPTED, not as
// "branches actually deleted": the stub-subagent's dispatchPlannerSuccess
// (cmd/stub-subagent/main.go) is checked FIRST on Role=="planner" and
// returns before ever touching a worktree — planner-role candidates (real
// OR stub) never commit a tide/wt-<uid> branch in the first place (only an
// EXECUTOR dispatch does, per that function's own doc comment), so a
// zero-spend candidate genuinely has no branch to delete. This is honest
// per the codebase's own documented-limitation convention (verify_panel_
// ceiling_test.go's own "KNOWN LIMITATION" comment block is the direct
// precedent for disclosing a structural asymmetry between the zero-spend
// stub path and the real dispatch path rather than silently asserting
// around it): stageAndPruneGenerateFilterRound treats a prune-Job FAILURE
// as non-fatal (an Event, not a block — task_controller.go/generate_
// filter_salvage.go), so this spec asserts the prune Job was DISPATCHED
// and the round's own GenerateFilterSalvagePruned marker still reaches
// True regardless of the prune Job's own outcome.

import (
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	genFilterNS = "generate-filter-ceiling-test"

	// genFilterCeilingN is the shared ceiling: every seam's chart default
	// (n:2) AND every Project's spec.fanout.maxShape (2) AND the
	// plan/phase/milestone targets' own spec.generateFilter.n (2) all
	// agree — the round requests EXACTLY the resolved ceiling, never over
	// it (must_have: "at that level's configured maxShape ceiling").
	genFilterCeilingN = 2
	// Hosting Projects retain maxShape=2; a chart N=3 parks their unrelated
	// root planning. Only the Project-seam target opts into project maxShape=3.
	genFilterProjectN = 3

	// GenerateFilterSalvagePruned mirrors internal/controller/generate_
	// filter_salvage.go's package-local conditionGenerateFilterSalvagePruned
	// constant — a literal string copy (that package is not importable
	// from this test package; the constant's own doc comment states it is
	// deliberately package-local, mirroring hosting_chain.go's identical
	// GenerateFilterRoundParked precedent).
	genFilterSalvagePrunedCondition = "GenerateFilterSalvagePruned"
)

// genFilterFixtureDir resolves testdata/generate-filter-ceiling-fixture/,
// mirroring verifyPanelChartDir's own filepath.Join convention.
func genFilterFixtureDir(name string) string {
	return filepath.Join("testdata", "generate-filter-ceiling-fixture", name)
}

var _ = Describe("Generate-and-filter round — zero-spend ceiling mechanics across all four planner seams (FAN-04)", Label("kind"), Serial, func() {
	BeforeEach(func() {
		skipIfCRDsOnlyMode()

		By("Reconfiguring the shared \"tide\" release: generateFilter enabled at all four levels (n:2) + filter-verifier repointed to the stub image")
		out, err := runHelm(genFilterHelmArgs(true)...)
		Expect(err).NotTo(HaveOccurred(), "helm upgrade (generate-filter enabled) failed: %s", out)
		waitForControllerReady()

		createNamespace(genFilterNS)

		By("Applying the fixture Namespace + tide-secrets Secret")
		Expect(applyFile(genFilterFixtureDir("namespace.yaml"))).To(Succeed())

		By("Provisioning a REAL in-cluster git remote (git-http-server + demo-remote-pvc) — salvage staging/prune need a real push target")
		loadRequiredImage(mediumHTTPDemoInitImage)
		loadRequiredImage(mediumHTTPServerImage)
		Expect(applyYAML(mediumDemoRemotePVCYAML(genFilterNS))).To(Succeed(),
			"demo-remote-pvc must be created in "+genFilterNS)
		Expect(applyYAML(mediumDemoRemoteInitJobYAML(genFilterNS))).To(Succeed(),
			"demo-remote-init Job must be applied into "+genFilterNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Complete",
				"job/demo-remote-init", "-n", genFilterNS, "--timeout=10s")
			cmdOut, cmdErr := cmd.CombinedOutput()
			if cmdErr != nil {
				return fmt.Errorf("demo-remote-init Job not yet Complete: %w\n%s", cmdErr, cmdOut)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"demo-remote-init Job must reach Complete within 2 minutes")

		Expect(applyYAML(mediumGitHTTPServerYAML(genFilterNS))).To(Succeed(),
			"git-http-server Deployment+Service must be applied into "+genFilterNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Available",
				"deployment/git-http-server", "-n", genFilterNS, "--timeout=10s")
			cmdOut, cmdErr := cmd.CombinedOutput()
			if cmdErr != nil {
				return fmt.Errorf("git-http-server Deployment not yet Available: %w\n%s", cmdErr, cmdOut)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"git-http-server Deployment must reach Available within 2 minutes")

		By("Applying the four disjoint seam hierarchies (plan/phase/milestone/project)")
		Expect(applyFile(genFilterFixtureDir("hierarchy.yaml"))).To(Succeed())

		// The plan-seam target is a real Plan: reconcileWaveMaterialization's
		// own convergence (which the round's winner-carried Task child needs
		// to make the Plan itself reach Succeeded) is gated on
		// ValidationState=Validated — stamped by handlePlannerJobCompletion
		// in a REAL planner flow, but this fixture bypasses the planner
		// entirely (config-declared), so it needs the direct stamp.
		// Mirrors tidepool_ceiling_test.go / shadow_winner_carry_test.go's
		// identical precondition setup.
		Eventually(func() error {
			var pl tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: "gf-plan-plan", Namespace: genFilterNS}, &pl); err != nil {
				return err
			}
			if pl.Status.ValidationState == "Validated" {
				return nil
			}
			patch := client.MergeFrom(pl.DeepCopy())
			pl.Status.ValidationState = "Validated"
			return k8sClient.Status().Patch(ctx, &pl, patch)
		}, 30*time.Second, time.Second).Should(Succeed(),
			"gf-plan-plan must accept the ValidationState=Validated stamp")
	})

	AfterEach(func() {
		if CurrentSpecReport().Failed() {
			dumpNamespaceState(genFilterNS)
			dumpCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
			cmd := exec.CommandContext(dumpCtx, "kubectl", "--kubeconfig", kubeconfigPath,
				"get", "task,plan,phase,milestone,project", "-n", genFilterNS, "-o", "yaml")
			cmdOut, _ := cmd.CombinedOutput()
			cancel()
			GinkgoWriter.Printf("--- kubectl get task,plan,phase,milestone,project -o yaml (%s) ---\n%s", genFilterNS, string(cmdOut))
			exportKindLogs()
		}
		deleteNamespaceAndWait(genFilterNS)

		By("Restoring the shared \"tide\" release to its baseline generate-filter config")
		out, err := runHelm(genFilterHelmArgs(false)...)
		Expect(err).NotTo(HaveOccurred(), "helm upgrade (generate-filter reverted) failed: %s", out)
		waitForControllerReady()
	})

	It("drives real bounded generate-filter rounds to winner-only materialization + salvage + prune at all four seams, exercising the scratch hosting-chain for phase/milestone/project", func() {
		By("=== plan seam: gf-plan-plan (rung=plan, no hosting-chain scratch needed) ===")
		var planTarget tideprojectv1alpha3.Plan
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "gf-plan-plan", Namespace: genFilterNS}, &planTarget)).To(Succeed())
		planRound := genFilterRoundName("plan", string(planTarget.UID))
		genFilterAssertRoundConverges(planRound, "plan", genFilterCeilingN)
		genFilterAssertWinnerChildMaterialized("stub-task-1", string(planTarget.UID), "plan gf-plan-plan target")
		genFilterAssertSalvageAndPrune(planRound)

		By("=== phase seam: gf-phase-phase (rung=phase, ONE scratch Plan hosting anchor) ===")
		var phaseTarget tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "gf-phase-phase", Namespace: genFilterNS}, &phaseTarget)).To(Succeed())
		phaseRound := genFilterRoundName("phase", string(phaseTarget.UID))
		genFilterAssertRoundConverges(phaseRound, "phase", genFilterCeilingN)
		genFilterAssertScratchHostNeverDispatchedPlan(phaseRound + "-host-plan")
		genFilterAssertWinnerChildMaterialized("stub-plan-1", string(phaseTarget.UID), "phase gf-phase-phase target")
		genFilterAssertSalvageAndPrune(phaseRound)

		By("=== milestone seam: gf-milestone-milestone (rung=milestone, scratch Phase + scratch Plan hosting anchors) ===")
		var msTarget tideprojectv1alpha3.Milestone
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "gf-milestone-milestone", Namespace: genFilterNS}, &msTarget)).To(Succeed())
		msRound := genFilterRoundName("milestone", string(msTarget.UID))
		genFilterAssertRoundConverges(msRound, "milestone", genFilterCeilingN)
		genFilterAssertScratchHostNeverDispatchedPhase(msRound + "-host-phase")
		genFilterAssertScratchHostNeverDispatchedPlan(msRound + "-host-plan")
		genFilterAssertWinnerChildMaterialized("stub-phase-1", string(msTarget.UID), "milestone gf-milestone-milestone target")
		genFilterAssertSalvageAndPrune(msRound)

		By("=== project seam: gf-project-project (rung=project, chart-default-N only, ONE scratch Plan hosting anchor) ===")
		var projTarget tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: "gf-project-project", Namespace: genFilterNS}, &projTarget)).To(Succeed())
		projRound := genFilterRoundName("project", string(projTarget.UID))
		genFilterAssertRoundConverges(projRound, "project", genFilterProjectN)
		genFilterAssertScratchHostNeverDispatchedPlan(projRound + "-host-plan")
		genFilterAssertWinnerChildMaterialized("stub-milestone-1", string(projTarget.UID), "project gf-project-project target")
		genFilterAssertSalvageAndPrune(projRound)

		By("Proving hosting Projects parked unrelated root rounds while their selected lower seams completed")
		for _, name := range []string{"gf-plan-project", "gf-phase-project", "gf-milestone-project"} {
			var hosting tideprojectv1alpha3.Project
			Eventually(func() bool {
				if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, &hosting); err != nil {
					return false
				}
				return meta.IsStatusConditionTrue(hosting.Status.Conditions, "GenerateFilterRoundParked")
			}, time.Minute, time.Second).Should(BeTrue(), "hosting Project %s must park its N=3 root round at maxShape=2", name)
			var seed tideprojectv1alpha3.Task
			err := k8sClient.Get(ctx, client.ObjectKey{Name: genFilterRoundName("project", string(hosting.UID)), Namespace: genFilterNS}, &seed)
			Expect(apierrors.IsNotFound(err)).To(BeTrue(), "hosting Project %s must not create an unrelated root seed", name)
		}

		GinkgoWriter.Println("FAN-04: zero-spend generate-and-filter round verified live at all four seams — N=2 lower-level / N=3 Project siblings, N verdicts, deterministic winner, winner-only materialization, salvage staged, prune attempted, scratch hosting-chain never dispatched")
	})
})

// genFilterHelmArgs builds the full `helm upgrade --install tide <chart>`
// argument list for the shared release (mirrors helmControllerArgs'
// baseline exactly — duplicated per this codebase's own established
// per-file convention, verifyPanelHelmArgs' own doc comment).
// enable=true additionally opens the generateFilter gate at n:2 for all
// four levels and repoints the verify-role dispatch image at the ALREADY
// kind-loaded stub-subagent, so BOTH the candidate planner dispatches and
// their filter-verifier judges resolve to a deterministic, zero-spend stub
// path. enable=false omits both, restoring the chart's own defaults
// (generateFilter OFF at every level, D-15; a real, unreachable-in-kind
// tide-langgraph-verifier image).
func genFilterHelmArgs(enable bool) []string {
	nonce := fmt.Sprintf("%d", time.Now().UnixNano())
	args := []string{
		"upgrade", "--install", "tide", genFilterChartDir(),
		"--create-namespace", "-n", kindControllerNamespace,
		"--kubeconfig", kubeconfigPath,
		"--set", "controllerManager.manager.image.repository=controller",
		"--set", "controllerManager.manager.image.tag=test",
		"--set", "controllerManager.manager.image.pullPolicy=IfNotPresent",
		"--set", "images.stubSubagent.tag=test",
		"--set", "images.stubSubagent.pullPolicy=IfNotPresent",
		"--set", "subagent.defaults.image=ghcr.io/jsquirrelz/tide-stub-subagent:test",
		"--set", "images.credProxy.tag=test",
		"--set", "images.credProxy.pullPolicy=IfNotPresent",
		"--set", "images.tideReporter.tag=test",
		"--set", "images.tideReporter.pullPolicy=IfNotPresent",
		"--set", "images.tideImport.tag=test",
		"--set", "images.tideImport.pullPolicy=IfNotPresent",
		"--set", "images.tideLanggraphVerifier.tag=test",
		"--set", "images.tideLanggraphVerifier.pullPolicy=IfNotPresent",
		"--set", "images.tidePush.tag=test",
		"--set", "images.tidePush.pullPolicy=IfNotPresent",
		"--set-string", "controllerManager.manager.podAnnotations.tideproject\\.k8s/restart-nonce=" + nonce,
		"--set", "workspaces.pvc.accessModes={ReadWriteOnce}",
		"--set", "dashboard.enabled=false",
	}
	if enable {
		args = append(args,
			// D-15: generateFilter is OFF by default at every level on every
			// fresh install. Lower seams use N=2; the root uses N=3 so
			// hosting Projects with maxShape=2 park their unrelated root
			// rounds. The Project-seam target explicitly permits N=3.
			"--set-json", fmt.Sprintf(`subagent.generateFilter.levels.plan={"enabled":true,"n":%d}`, genFilterCeilingN),
			"--set-json", fmt.Sprintf(`subagent.generateFilter.levels.phase={"enabled":true,"n":%d}`, genFilterCeilingN),
			"--set-json", fmt.Sprintf(`subagent.generateFilter.levels.milestone={"enabled":true,"n":%d}`, genFilterCeilingN),
			"--set-json", fmt.Sprintf(`subagent.generateFilter.levels.project={"enabled":true,"n":%d}`, genFilterProjectN),
			// 58-05 Task 1 precedent: repoint the verify-role dispatch image
			// at the ALREADY kind-loaded stub-subagent so dispatchOneFilter
			// Verifier's K=1 filter-verifier Jobs resolve to a deterministic,
			// zero-spend verdict per candidate instead of a real (and here,
			// unreachable/unauthenticated) LangGraph call.
			"--set", "images.tideLanggraphVerifier.repository=ghcr.io/jsquirrelz/tide-stub-subagent",
		)
	}
	args = append(args, "--wait", "--timeout", "5m")
	return args
}

// genFilterChartDir resolves charts/tide the same way applyController()/
// verifyPanelChartDir()/postureChartDir() do — duplicated per this
// codebase's own established per-file convention.
func genFilterChartDir() string {
	chartDirRel := filepath.Join("..", "..", "..", "charts", "tide")
	chartDir, err := filepath.Abs(chartDirRel)
	Expect(err).NotTo(HaveOccurred(), "resolve charts/tide dir")
	return chartDir
}

// genFilterRoundName mirrors internal/controller/hosting_chain.go's
// generateFilterRoundName exactly (a literal reconstruction — that function
// is unexported and this test package cannot import internal/controller
// without creating an import cycle risk across the kind suite's own
// established package boundary).
func genFilterRoundName(level, targetUID string) string {
	return fmt.Sprintf("tide-genfilter-%s-%s", level, targetUID)
}

// genFilterSiblingName mirrors reporter.ExpandTidepool's deterministic
// sibling naming ("<logicalName>-s<i>"), matching ceilingSiblingNames'
// identical precedent (tidepool_ceiling_test.go).
func genFilterSiblingName(round string, i int) string {
	return fmt.Sprintf("%s-s%d", round, i)
}

// genFilterTaskPhase reads a Task's Status.Phase in genFilterNS ("" if not
// found yet) — mirrors ceilingTaskPhase's identical precedent.
func genFilterTaskPhase(name string) string {
	t := &tideprojectv1alpha3.Task{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, t); err != nil {
		return ""
	}
	return t.Status.Phase
}

// genFilterAssertRoundConverges drives round through the WHOLE mechanics
// path at the requested N and asserts every must_have truth this plan's acceptance
// criteria states, up to (but not including) the salvage/prune assertions
// (a separate helper, since they must run AFTER this function proves the
// round itself reached Succeeded — stageAndPruneGenerateFilterRound only
// fires from the carry-resolved branch of handleTidepoolFilterCompletion).
func genFilterAssertRoundConverges(round, level string, n int) {
	GinkgoHelper()
	s0 := genFilterSiblingName(round, 0)
	s1 := genFilterSiblingName(round, 1)
	siblings := make([]string, n)
	for i := range siblings {
		siblings[i] = genFilterSiblingName(round, i)
	}

	By(fmt.Sprintf("[%s] waiting for the seed Task %q to materialize (round-trigger fired)", level, round))
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: genFilterNS}, &tideprojectv1alpha3.Task{})
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "seed/reduce Task %s must materialize", round)

	By(fmt.Sprintf("[%s] waiting for N=%d siblings to materialize with the D-15 tidepool label triple", level, n))
	for _, name := range siblings {
		n := name
		Eventually(func() error {
			return k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: genFilterNS}, &tideprojectv1alpha3.Task{})
		}, 3*time.Minute, 2*time.Second).Should(Succeed(), "sibling %s must materialize", n)
	}
	for i, name := range siblings {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, t)).To(Succeed())
		Expect(t.Labels[owner.LabelTidepoolGroup]).To(Equal(round), "sibling %s tidepool-group label", name)
		Expect(t.Labels[owner.LabelTidepoolRole]).To(Equal("sibling"), "sibling %s tidepool-role label", name)
		Expect(t.Labels[owner.LabelTidepoolIndex]).To(Equal(fmt.Sprintf("%d", i)), "sibling %s tidepool-index label", name)
		Expect(t.Spec.Rung).To(Equal(level), "sibling %s must be dispatched at Rung=%s", name, level)
	}

	By(fmt.Sprintf("[%s] asserting the DAG is not multiplied by N: exactly %d Tasks carry this round's tidepool-group label (N siblings + 1 reduce)", level, n+1))
	var roundTasks tideprojectv1alpha3.TaskList
	Expect(k8sClient.List(ctx, &roundTasks, client.InNamespace(genFilterNS), client.MatchingLabels{owner.LabelTidepoolGroup: round})).To(Succeed())
	Expect(roundTasks.Items).To(HaveLen(n+1), "round %s must have exactly N siblings + 1 reduce Task, never more", round)

	By(fmt.Sprintf("[%s] waiting for both siblings to dispatch as PLANNER Jobs and Succeed (zero spend, stub image)", level))
	for _, name := range siblings {
		n := name
		Eventually(func() string { return genFilterTaskPhase(n) }, 4*time.Minute, 2*time.Second).
			Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "sibling %s should dispatch as a %s-rung planner and succeed", n, level)
	}

	siblingUIDs := make([]string, len(siblings))
	for i, name := range siblings {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, t)).To(Succeed())
		siblingUIDs[i] = string(t.UID)
	}

	By(fmt.Sprintf("[%s] asserting no OOM on any sibling's planner Pod", level))
	genFilterAssertNoOOMForTaskUIDs(siblingUIDs)

	By(fmt.Sprintf("[%s] waiting for all K=1 filter-verifier Jobs to reach terminal and land a real per-candidate GateDecision", level))
	stubs := genFilterAwaitFilterVerdicts(siblingUIDs)
	Expect(stubs).To(HaveLen(n), "every candidate must land its own filter-verifier verdict")
	for _, uid := range siblingUIDs {
		stub, ok := stubs[uid]
		Expect(ok).To(BeTrue(), "candidate %s must have a readable filter-verifier termination stub", uid)
		Expect(stub.GateDecision).To(Equal("APPROVED"), "the stub filter-verifier's default (untoken) verdict is APPROVED")
		Expect(stub.FindingsCount).To(Equal(1), "the stub filter-verifier always attaches exactly one Finding")
	}

	By(fmt.Sprintf("[%s] asserting the deterministic pick selected EXACTLY one winner (a tie among identical stub verdicts breaks to the lowest LabelTidepoolIndex — s0)", level))
	Eventually(func() int {
		winners := 0
		for _, name := range siblings {
			t := &tideprojectv1alpha3.Task{}
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, t); err != nil {
				return -1
			}
			if t.Labels[owner.LabelTidepoolWinner] == "true" {
				winners++
			}
		}
		return winners
	}, 2*time.Minute, 2*time.Second).Should(Equal(1), "exactly one sibling must be stamped the filter winner")
	var winner0 tideprojectv1alpha3.Task
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: s0, Namespace: genFilterNS}, &winner0)).To(Succeed())
	Expect(winner0.Labels[owner.LabelTidepoolWinner]).To(Equal("true"), "sibling s0 must be the deterministic tiebreak winner")
	var loser1 tideprojectv1alpha3.Task
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: s1, Namespace: genFilterNS}, &loser1)).To(Succeed())
	Expect(loser1.Labels[owner.LabelTidepoolWinner]).NotTo(Equal("true"), "sibling s1 must NOT be stamped a winner")

	By(fmt.Sprintf("[%s] asserting the round's own reduce Task converges Succeeded (winner-carry + salvage-stage + prune-attempt all complete)", level))
	Eventually(func() string { return genFilterTaskPhase(round) }, 10*time.Minute, 3*time.Second).
		Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "round %s's reduce Task should converge Succeeded", round)
}

// genFilterAwaitFilterVerdicts waits for every candidate's K=1
// filter-verifier Job (labeled role=verifier + task-uid=<candidateUID>) to
// reach terminal, then reads its termination message directly (the SAME
// channel verify_panel_ceiling_test.go's verifyPanelListSeatPods reads —
// Task.Status.LoopStatus.LastEvaluation.FindingsCount is structurally
// always 0 for a live verify dispatch, PodStatusEnvelopeReader.
// ReadVerifierOut only ever decodes the bounded TerminationStub, never the
// full Findings[] array; see that file's own KNOWN LIMITATION comment).
// Returns a map keyed by candidate UID.
func genFilterAwaitFilterVerdicts(candidateUIDs []string) map[string]pkgdispatch.TerminationStub {
	GinkgoHelper()
	for _, uid := range candidateUIDs {
		u := uid
		Eventually(func() (int, error) {
			var jobs batchv1.JobList
			if err := k8sClient.List(ctx, &jobs, client.InNamespace(genFilterNS), client.MatchingLabels{
				verifierRoleLabel: verifierRoleValue,
				taskUIDLabel:      u,
			}); err != nil {
				return 0, err
			}
			n := 0
			for i := range jobs.Items {
				if isJobTerminalVerifier(&jobs.Items[i]) {
					n++
				}
			}
			return n, nil
		}, 4*time.Minute, 2*time.Second).Should(Equal(1), "candidate %s's filter-verifier Job must reach terminal", u)
	}

	out := make(map[string]pkgdispatch.TerminationStub, len(candidateUIDs))
	for _, uid := range candidateUIDs {
		var pods corev1.PodList
		Expect(k8sClient.List(ctx, &pods, client.InNamespace(genFilterNS), client.MatchingLabels{
			verifierRoleLabel: verifierRoleValue,
			taskUIDLabel:      uid,
		})).To(Succeed())
		Expect(pods.Items).NotTo(BeEmpty(), "filter-verifier Pod for candidate %s must exist once its Job is terminal", uid)
		for _, p := range pods.Items {
			for _, cs := range p.Status.ContainerStatuses {
				if cs.Name != podjob.ContainerNameSubagent {
					continue
				}
				Expect(cs.State.Terminated).NotTo(BeNil(), "filter-verifier pod %s subagent container must be terminated", p.Name)
				Expect(cs.State.Terminated.Reason).NotTo(Equal("OOMKilled"), "filter-verifier pod %s must not OOM", p.Name)
				var stub pkgdispatch.TerminationStub
				if json.Unmarshal([]byte(cs.State.Terminated.Message), &stub) == nil {
					out[uid] = stub
				}
			}
		}
	}
	return out
}

// genFilterAssertNoOOMForTaskUIDs asserts every named candidate's own
// dispatch Pod (role-agnostic: planner Jobs carry no verifier-role label)
// terminated WITHOUT an OOMKilled reason — mirrors verify_panel_ceiling_
// test.go's identical per-seat OOM check, generalized to the executor-Job
// task-uid label alone (T-59-11-01).
func genFilterAssertNoOOMForTaskUIDs(taskUIDs []string) {
	GinkgoHelper()
	for _, uid := range taskUIDs {
		var pods corev1.PodList
		Expect(k8sClient.List(ctx, &pods, client.InNamespace(genFilterNS), client.MatchingLabels{taskUIDLabel: uid})).To(Succeed())
		for _, p := range pods.Items {
			for _, cs := range p.Status.ContainerStatuses {
				if cs.Name != podjob.ContainerNameSubagent {
					continue
				}
				if cs.State.Terminated != nil {
					Expect(cs.State.Terminated.Reason).NotTo(Equal("OOMKilled"), "planner pod %s (task-uid %s) must not OOM", p.Name, uid)
				}
			}
		}
	}
}

// genFilterAssertWinnerChildMaterialized asserts the winner's real child
// (childName, keyed by the stub-subagent's own per-level naming table —
// see dispatchPlannerSuccess's doc comment) exists and is owned
// (Controller=true) by the REAL target object (targetUID) — never a
// scratch hosting anchor. Kind-agnostic: it walks every OwnerReference
// looking for a Controller=true ref matching targetUID, so it works
// identically whether childName names a Task/Plan/Phase/Milestone.
func genFilterAssertWinnerChildMaterialized(childName, targetUID, desc string) {
	GinkgoHelper()
	var unstructuredChild client.Object
	// The child's own Kind varies per rung (Task/Plan/Phase/Milestone); we
	// only need OwnerReferences, which every typed object exposes
	// identically via metav1.Object — probe each Kind in turn since this
	// helper is called once per seam with a caller-known Kind, but stays
	// generic here to avoid four near-identical copies.
	for _, probe := range []client.Object{
		&tideprojectv1alpha3.Task{}, &tideprojectv1alpha3.Plan{},
		&tideprojectv1alpha3.Phase{}, &tideprojectv1alpha3.Milestone{},
	} {
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: childName, Namespace: genFilterNS}, probe); err == nil {
			unstructuredChild = probe
			break
		}
	}
	Expect(unstructuredChild).NotTo(BeNil(), "winner's real child %q must exist (%s)", childName, desc)

	owned := false
	for _, ref := range unstructuredChild.GetOwnerReferences() {
		if string(ref.UID) == targetUID && ref.Controller != nil && *ref.Controller {
			owned = true
		}
	}
	Expect(owned).To(BeTrue(), "winner's real child %q must be owned (Controller=true) by the REAL target (%s), never a scratch hosting anchor", childName, desc)
}

// genFilterAssertScratchHostNeverDispatchedPlan asserts a scratch Plan
// hosting anchor carries owner.LabelGenerateFilterHost="true" and its own
// Status.Phase is Consistently empty (T-59-07-02's scratch-host self-guard:
// PlanReconciler.reconcilePlannerDispatch short-circuits BEFORE any
// state-transition logic when this label is present, so the scratch Plan's
// own Reconcile() never advances it off "").
func genFilterAssertScratchHostNeverDispatchedPlan(name string) {
	GinkgoHelper()
	var scratch tideprojectv1alpha3.Plan
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, &scratch)
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "scratch Plan %s must be synthesized by ensureRungHostingChain", name)
	Expect(scratch.Labels[owner.LabelGenerateFilterHost]).To(Equal("true"), "scratch Plan %s must carry the host-marker label", name)
	Consistently(func() string {
		var p tideprojectv1alpha3.Plan
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, &p); err != nil {
			return "<error>"
		}
		return p.Status.Phase
	}, 15*time.Second, 2*time.Second).Should(BeEmpty(), "scratch Plan %s must never be dispatched as a planner", name)
}

// genFilterAssertScratchHostNeverDispatchedPhase mirrors
// genFilterAssertScratchHostNeverDispatchedPlan for the milestone rung's
// scratch Phase anchor (PhaseReconciler.reconcilePlannerDispatch carries
// the identical self-guard).
func genFilterAssertScratchHostNeverDispatchedPhase(name string) {
	GinkgoHelper()
	var scratch tideprojectv1alpha3.Phase
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, &scratch)
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "scratch Phase %s must be synthesized by ensureRungHostingChain", name)
	Expect(scratch.Labels[owner.LabelGenerateFilterHost]).To(Equal("true"), "scratch Phase %s must carry the host-marker label", name)
	Consistently(func() string {
		var p tideprojectv1alpha3.Phase
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: genFilterNS}, &p); err != nil {
			return "<error>"
		}
		return p.Status.Phase
	}, 15*time.Second, 2*time.Second).Should(BeEmpty(), "scratch Phase %s must never be dispatched as a planner", name)
}

// genFilterAssertSalvageAndPrune asserts D-09/D-11's round-close
// orchestration ran to completion: the stage Job (the round's salvage
// record + every candidate's own already-committed content) reached
// Succeeded, the prune Job (non-winner tide/wt-<uid> branch deletion) was
// DISPATCHED (its own outcome is non-fatal by design —
// stageAndPruneGenerateFilterRound surfaces a prune failure as an Event,
// never a block, see this file's own header comment on why a zero-spend
// planner-role candidate has no real branch to delete), and the round's
// own GenerateFilterSalvagePruned once-only marker reached True.
func genFilterAssertSalvageAndPrune(round string) {
	GinkgoHelper()
	var reduce tideprojectv1alpha3.Task
	Expect(k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: genFilterNS}, &reduce)).To(Succeed())
	reduceUID := string(reduce.UID)

	stageJobName := fmt.Sprintf("tide-push-genfilter-stage-%s", reduceUID)
	var stageJob batchv1.Job
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: stageJobName, Namespace: genFilterNS}, &stageJob)
	}, 3*time.Minute, 2*time.Second).Should(Succeed(), "salvage-record stage Job %s must be dispatched", stageJobName)
	Eventually(func() bool {
		var j batchv1.Job
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: stageJobName, Namespace: genFilterNS}, &j); err != nil {
			return false
		}
		return isJobSucceededShort(&j)
	}, 4*time.Minute, 2*time.Second).Should(BeTrue(), "salvage-record stage Job %s must reach Complete (D-09)", stageJobName)

	pruneJobName := fmt.Sprintf("tide-push-genfilter-prune-%s", reduceUID)
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: pruneJobName, Namespace: genFilterNS}, &batchv1.Job{})
	}, 4*time.Minute, 2*time.Second).Should(Succeed(), "non-winner branch prune Job %s must be dispatched once the stage succeeds (D-11, T-59-10-01 ordering)", pruneJobName)

	Eventually(func() string {
		var t tideprojectv1alpha3.Task
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: round, Namespace: genFilterNS}, &t); err != nil {
			return ""
		}
		c := meta.FindStatusCondition(t.Status.Conditions, genFilterSalvagePrunedCondition)
		if c == nil {
			return ""
		}
		return string(c.Status)
	}, 4*time.Minute, 2*time.Second).Should(Equal("True"), "round %s's GenerateFilterSalvagePruned marker must reach True (T-59-10-04 once-only)", round)
}
