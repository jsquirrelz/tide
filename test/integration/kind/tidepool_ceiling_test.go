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

// tidepool_ceiling_test.go — Layer B kind integration test for Phase 56
// FAN-02's D-14.1 ceiling-load scenario.
//
// Coverage: FAN-02's own "proven under load on kind before any second shape
// ships" text, and SC4's zero-spend prong. Two config-declared tidepool
// groups (n=3 quorum minSuccess=2, and n=2 quorum minSuccess=2) share a
// Project whose Spec.Fanout.AggregateCap is configured LOW (4) — below the
// combined 3+2=5 sibling width the two groups would otherwise occupy
// simultaneously. The scenario drives the full mechanical path on a real
// kind cluster with the stub-subagent image (zero API spend):
//
//  1. group-a's 3 siblings dispatch (occupying 3 of the 4 cap slots).
//  2. group-b's 2 siblings HOLD with ConditionTidepoolWaveCapHeld=True and
//     create ZERO Jobs, because 3 (group-a, still non-terminal) + 2
//     (group-b's own width) = 5 > 4.
//  3. Releasing group-a (wait-for-signal siblings) drives it to terminal;
//     group-b's hold clears and its siblings dispatch.
//  4. Both groups' quorum reduces converge Succeeded with NO billable Job
//     ever created for either reduce CR (D-04's deterministic class).
//  5. The parent Plan succeeds only once both reduces are terminal.
//  6. Sibling/reduce tidepool labels (group/role/index) are present on the
//     live CRs, and each group stamps exactly one quorum winner.
//
// Uses the "wait-for-signal" stub-subagent test mode (cmd/stub-subagent/
// main.go:dispatchWaitForSignal, the chaos_resume_test.go precedent) so
// group-a's non-terminal occupancy — and therefore group-b's hold — is
// driven deterministically by an explicit release signal, never by
// incidental completion timing.
//
// Parent-Plan succession (step 6) rides the per-wave winner-only integration
// gate (D-07): once the winning sibling of each group is stamped, its tide/wt-*
// branch is pushed into the run branch and the Plan reaches Succeeded only after
// that push lands. So this spec stands up a REAL in-cluster git remote
// (git-http-server + demo-remote-pvc, the medium_http pattern) rather than a
// fake URL — anonymous smart-HTTP, still ZERO API spend (the stub subagent
// drives the siblings; only git traffic hits the remote). A fake remote leaves
// the Plan stalled at the integration gate forever.
//
// Deviation from the plan's illustrative fixture text: the low aggregate
// cap is set via the Project's own Spec.Fanout.AggregateCap (D-12's
// documented per-Project override, internal/controller/dispatch_helpers.go
// ResolveTidepoolRails) rather than a second `helm --set
// fanout.defaults.aggregateCap=4` release. This reaches the identical
// TidepoolRails.AggregateCap=4 the reconciler resolves, without a second
// helm install/upgrade against the shared suite cluster (the chart-level
// default stays 10 for every other spec sharing the "tide" release).

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

const (
	ceilingNS      = "tidepool-ceiling-test"
	ceilingProject = "ceiling-project"
	ceilingPlan    = "ceiling-plan"
	ceilingMS      = "ceiling-milestone"
	ceilingPhase   = "ceiling-phase"
	ceilingCap     = 4 // aggregate cap: below group-a(3) + group-b(2) = 5

	ceilingGroupA = "group-a" // n=3, quorum minSuccess=2
	ceilingGroupB = "group-b" // n=2, quorum minSuccess=2

	// ceilingTargetRepo is a REAL in-cluster git remote (git-http-server serving
	// a bootstrapped bare repo on demo-remote-pvc), NOT a fake URL. The parent
	// Plan only reaches Succeeded once the per-wave winner-only integration
	// (D-07) pushes the winning sibling's tide/wt-* branch into the run branch —
	// that push needs a reachable remote. Anonymous smart-HTTP: zero API spend
	// (git push is not LLM spend). Mirrors medium_http_test.go's remote.
	ceilingTargetRepo = "http://git-http-server." + ceilingNS + ".svc.cluster.local/demo-remote.git"

	// taskUIDLabel mirrors internal/dispatch/podjob's executor Job label
	// (no exported constant there — the production code itself uses this
	// literal, e.g. jobspec.go:366 and backend.go:160/218).
	taskUIDLabel = "tideproject.k8s/task-uid"
)

var _ = Describe("Tidepool ceiling load — wave-cap hold + quorum reduce (FAN-02 D-14.1)", Label("kind"), func() {
	BeforeEach(func() {
		skipIfCRDsOnlyMode()
		createNamespace(ceilingNS)
		ensureProviderSecret(ceilingNS)

		// Stand up a REAL in-cluster git remote so the per-wave winner-only
		// integration push (D-07) can land the winning sibling's tide/wt-*
		// branch — the parent Plan gates its Succeeded on that integration. The
		// tide-push integration Jobs run in this namespace, so they need the
		// tide-push SA/RBAC the chart only installs in tide-system. All of this
		// is git-only: ZERO API spend (the stub subagent drives the siblings).
		ensurePushSARBAC(ceilingNS)
		loadRequiredImage(mediumHTTPDemoInitImage)
		loadRequiredImage(mediumHTTPServerImage)

		By("Provisioning the demo-remote PVC + bootstrapping the bare repo (demo-remote-init Job)")
		Expect(applyYAML(mediumDemoRemotePVCYAML(ceilingNS))).To(Succeed(),
			"demo-remote-pvc must be created in "+ceilingNS)
		Expect(applyYAML(mediumDemoRemoteInitJobYAML(ceilingNS))).To(Succeed(),
			"demo-remote-init Job must be applied into "+ceilingNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Complete",
				"job/demo-remote-init", "-n", ceilingNS, "--timeout=10s")
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("demo-remote-init Job not yet Complete: %w\n%s", err, out)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"demo-remote-init Job must reach Complete within 2 minutes")

		By("Applying the git-http-server Deployment + Service and waiting for Available")
		Expect(applyYAML(mediumGitHTTPServerYAML(ceilingNS))).To(Succeed(),
			"git-http-server Deployment+Service must be applied into "+ceilingNS)
		Eventually(func() error {
			cmd := exec.CommandContext(ctx, "kubectl", "--kubeconfig", kubeconfigPath,
				"wait", "--for=condition=Available",
				"deployment/git-http-server", "-n", ceilingNS, "--timeout=10s")
			out, err := cmd.CombinedOutput()
			if err != nil {
				return fmt.Errorf("git-http-server Deployment not yet Available: %w\n%s", err, out)
			}
			return nil
		}, 2*time.Minute, 5*time.Second).Should(Succeed(),
			"git-http-server Deployment must reach Available within 2 minutes")

		parents := []client.Object{
			newStubProject(ceilingNS, ceilingProject,
				withTargetRepo(ceilingTargetRepo),
				withProviderSecret("tide-provider-secret"),
				withBudget(100000),
				withFanoutAggregateCap(ceilingCap)),
			newStubMilestone(ceilingNS, ceilingMS, ceilingProject),
			newStubPhase(ceilingNS, ceilingPhase, ceilingMS),
			newStubPlan(ceilingNS, ceilingPlan, ceilingPhase, withPlanProjectLabel(ceilingProject)),
		}
		for _, o := range parents {
			Expect(createFixture(ctx, o)).To(Succeed())
		}

		// A directly-applied stub Plan never runs a planner Job, so it never
		// gets ValidationState=Validated stamped — that stamp is
		// handlePlannerJobCompletion's job (plan_controller.go:938), the
		// real planner-completion seam. Without it, reconcileWaveMaterialization
		// no-ops at its ValidationState gate (plan_controller.go:2385) and the
		// parent-Plan succession path never runs, even though the tidepool Tasks
		// converge via the Project-driven global wave DAG. Stamp it directly —
		// the precondition a real validated, running Plan carries before its
		// child Tasks converge. Mirrors integration_miss_test.go's stub-Plan stamp.
		Eventually(func() error {
			var pl tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: ceilingPlan, Namespace: ceilingNS}, &pl); err != nil {
				return err
			}
			if pl.Status.ValidationState == "Validated" {
				return nil
			}
			patch := client.MergeFrom(pl.DeepCopy())
			pl.Status.ValidationState = "Validated"
			return k8sClient.Status().Patch(ctx, &pl, patch)
		}, 30*time.Second, time.Second).Should(Succeed(),
			"stub ceiling-plan must accept the ValidationState=Validated stamp")
	})

	AfterEach(func() {
		// Dump CR/Job/Pod/Event state BEFORE deleting the namespace — otherwise
		// the failure diagnostics are unrecoverable (the medium_http precedent).
		if CurrentSpecReport().Failed() {
			dumpNamespaceState(ceilingNS)
			dumpCtx, cancel := context.WithTimeout(context.Background(), time.Minute)
			cmd := exec.CommandContext(dumpCtx, "kubectl", "--kubeconfig", kubeconfigPath,
				"get", "task", "-n", ceilingNS, "-o", "yaml")
			out, _ := cmd.CombinedOutput()
			cancel()
			GinkgoWriter.Printf("--- kubectl get task -o yaml (%s) ---\n%s", ceilingNS, string(out))
			exportKindLogs()
		}
		deleteNamespaceAndWait(ceilingNS)
	})

	It("D-14.1: group-a dispatches under the cap; group-b holds; the hold clears once group-a is terminal; both quorum reduces converge with zero reduce Jobs", func() {
		groupASiblings := ceilingSiblingNames(ceilingGroupA, 3)
		groupBSiblings := ceilingSiblingNames(ceilingGroupB, 2)

		By("Creating group-a's config-declared tidepool (n=3, quorum minSuccess=2)")
		Expect(createFixture(ctx, newStubTask(ceilingNS, ceilingGroupA, ceilingPlan,
			withTaskProjectLabel(ceilingProject),
			withTestMode("wait-for-signal"),
			withWallClockCap(300),
			withTidepool(3, "quorum", 2),
		))).To(Succeed())

		By("Waiting for group-a's 3 siblings to materialize with sibling labels")
		ceilingAwaitMaterialized(groupASiblings)
		ceilingAssertSiblingLabels(ceilingGroupA, groupASiblings)
		ceilingAssertReduceLabels(ceilingGroupA, groupASiblings)

		By("Waiting for group-a's 3 siblings to dispatch (Running) — occupying 3 of the 4 cap slots")
		for _, name := range groupASiblings {
			n := name
			Eventually(func() string { return ceilingTaskPhase(n) }, 90*time.Second, 2*time.Second).
				Should(Equal(tideprojectv1alpha3.LevelPhaseRunning), "group-a sibling %s should dispatch under the cap", n)
		}

		By("Creating group-b's config-declared tidepool (n=2, quorum minSuccess=2) while group-a occupies the cap")
		Expect(createFixture(ctx, newStubTask(ceilingNS, ceilingGroupB, ceilingPlan,
			withTaskProjectLabel(ceilingProject),
			withTestMode("wait-for-signal"),
			withWallClockCap(300),
			withTidepool(2, "quorum", 2),
		))).To(Succeed())

		By("Waiting for group-b's 2 siblings to materialize with sibling labels")
		ceilingAwaitMaterialized(groupBSiblings)
		ceilingAssertSiblingLabels(ceilingGroupB, groupBSiblings)
		ceilingAssertReduceLabels(ceilingGroupB, groupBSiblings)

		By("Asserting group-b HOLDS: ConditionTidepoolWaveCapHeld=True (3 + 2 > cap 4)")
		for _, name := range groupBSiblings {
			n := name
			Eventually(func() string { return ceilingWaveCapHeldCondition(n) }, 60*time.Second, 2*time.Second).
				Should(Equal("True"), "group-b sibling %s must be held by the wave-cap gate", n)
		}

		groupBUIDs := ceilingTaskUIDs(groupBSiblings)

		By("Asserting zero Jobs exist for group-b's siblings while held (not just the end state)")
		Consistently(func() int {
			return ceilingJobCountForUIDs(groupBUIDs)
		}, 15*time.Second, 2*time.Second).Should(Equal(0),
			"no Job should be created for any group-b sibling while the wave cap holds the group")
		for _, name := range groupBSiblings {
			Expect(ceilingTaskPhase(name)).NotTo(Equal(tideprojectv1alpha3.LevelPhaseRunning),
				"group-b sibling %s must not dispatch while held", name)
		}

		By("Resolving the Project UID for the release-signal PVC subPath")
		var proj tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: ceilingProject, Namespace: ceilingNS}, &proj)).To(Succeed())
		projectUID := string(proj.UID)

		By("Releasing group-a's siblings so the group goes terminal")
		groupAUIDs := ceilingTaskUIDs(groupASiblings)
		ceilingWriteReleaseSignals("ceiling-release-a", projectUID, groupAUIDs)

		for _, name := range groupASiblings {
			n := name
			Eventually(func() string { return ceilingTaskPhase(n) }, 90*time.Second, 2*time.Second).
				Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "group-a sibling %s should succeed once released", n)
		}

		By("Asserting group-a's quorum reduce converges Succeeded with NO reduce Job")
		var reduceA tideprojectv1alpha3.Task
		Eventually(func() string {
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: ceilingGroupA, Namespace: ceilingNS}, &reduceA); err != nil {
				return ""
			}
			return reduceA.Status.Phase
		}, 60*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"group-a quorum reduce should converge Succeeded")
		Expect(ceilingJobCountForUIDs([]string{string(reduceA.UID)})).To(Equal(0),
			"quorum reduce must complete with NO billable Job (D-04 deterministic class)")

		By("Asserting group-b's hold clears once group-a is terminal, and group-b dispatches")
		for _, name := range groupBSiblings {
			n := name
			Eventually(func() string { return ceilingWaveCapHeldCondition(n) }, 60*time.Second, 2*time.Second).
				Should(Equal("False"), "group-b sibling %s hold should clear once group-a is terminal", n)
			Eventually(func() string { return ceilingTaskPhase(n) }, 90*time.Second, 2*time.Second).
				Should(Equal(tideprojectv1alpha3.LevelPhaseRunning), "group-b sibling %s should dispatch once the cap frees", n)
		}

		By("Releasing group-b's siblings so its quorum reduce converges")
		ceilingWriteReleaseSignals("ceiling-release-b", projectUID, groupBUIDs)

		for _, name := range groupBSiblings {
			n := name
			Eventually(func() string { return ceilingTaskPhase(n) }, 90*time.Second, 2*time.Second).
				Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded), "group-b sibling %s should succeed once released", n)
		}

		By("Asserting group-b's quorum reduce converges Succeeded with NO reduce Job")
		var reduceB tideprojectv1alpha3.Task
		Eventually(func() string {
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: ceilingGroupB, Namespace: ceilingNS}, &reduceB); err != nil {
				return ""
			}
			return reduceB.Status.Phase
		}, 60*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"group-b quorum reduce should converge Succeeded")
		Expect(ceilingJobCountForUIDs([]string{string(reduceB.UID)})).To(Equal(0),
			"quorum reduce must complete with NO billable Job (D-04 deterministic class)")

		By("Asserting each group stamped exactly one quorum winner")
		Expect(ceilingWinnerCount(groupASiblings)).To(Equal(1), "group-a must stamp exactly one quorum winner")
		Expect(ceilingWinnerCount(groupBSiblings)).To(Equal(1), "group-b must stamp exactly one quorum winner")

		By("Asserting the parent Plan succeeds only once both tidepool reduces are terminal")
		Eventually(func() string {
			var p tideprojectv1alpha3.Plan
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: ceilingPlan, Namespace: ceilingNS}, &p); err != nil {
				return ""
			}
			return p.Status.Phase
		}, 90*time.Second, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseSucceeded),
			"ceiling-plan should succeed once both tidepool groups converge")

		GinkgoWriter.Println("D-14.1: ceiling scenario verified — group-a dispatched, group-b held then dispatched, both quorum reduces converged with zero reduce Jobs, ceiling-plan succeeded")
	})
})

// withFanoutAggregateCap sets Spec.Fanout.AggregateCap — the D-12 per-Project
// override ResolveTidepoolRails resolves ahead of the chart-default env var
// (internal/controller/dispatch_helpers.go). Lazily initialises Spec.Fanout
// so it composes regardless of option order.
func withFanoutAggregateCap(cap int32) projectOpt {
	return func(p *tideprojectv1alpha3.Project) {
		if p.Spec.Fanout == nil {
			p.Spec.Fanout = &tideprojectv1alpha3.FanoutConfig{}
		}
		p.Spec.Fanout.AggregateCap = &cap
	}
}

// withTidepool sets Spec.Tidepool — the Phase 56 FAN-01/FAN-02 config-declared
// fan-out/reduce shape. n is the sibling width; strategy/minSuccess populate
// the reduce policy (ReduceSpec).
func withTidepool(n int32, strategy string, minSuccess int32) taskOpt {
	return func(t *tideprojectv1alpha3.Task) {
		t.Spec.Tidepool = &tideprojectv1alpha3.TidepoolSpec{
			N: n,
			Reduce: &tideprojectv1alpha3.ReduceSpec{
				Strategy:   strategy,
				MinSuccess: minSuccess,
			},
		}
	}
}

// ceilingSiblingNames mirrors reporter.ExpandTidepool's deterministic sibling
// naming ("<logicalName>-s<i>", i in [0, n)).
func ceilingSiblingNames(group string, n int) []string {
	names := make([]string, n)
	for i := range n {
		names[i] = fmt.Sprintf("%s-s%d", group, i)
	}
	return names
}

// ceilingAwaitMaterialized waits for every named Task to exist in ceilingNS —
// the config-declared expansion (expandConfigDeclaredTidepool) creating the
// group's sibling CRs.
func ceilingAwaitMaterialized(names []string) {
	GinkgoHelper()
	for _, name := range names {
		n := name
		Eventually(func() error {
			return k8sClient.Get(ctx, client.ObjectKey{Name: n, Namespace: ceilingNS}, &tideprojectv1alpha3.Task{})
		}, 30*time.Second, time.Second).Should(Succeed(), "sibling %s must materialize", n)
	}
}

// ceilingAssertSiblingLabels asserts the D-15 tidepool label triple
// (group/role/index) on every sibling in the group.
func ceilingAssertSiblingLabels(group string, siblings []string) {
	GinkgoHelper()
	for i, name := range siblings {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ceilingNS}, t)).To(Succeed())
		Expect(t.Labels[owner.LabelTidepoolGroup]).To(Equal(group), "sibling %s tidepool-group label", name)
		Expect(t.Labels[owner.LabelTidepoolRole]).To(Equal("sibling"), "sibling %s tidepool-role label", name)
		Expect(t.Labels[owner.LabelTidepoolIndex]).To(Equal(strconv.Itoa(i)), "sibling %s tidepool-index label", name)
	}
}

// ceilingAssertReduceLabels asserts the group's reduce CR (named identically
// to the group ID) carries role=reduce and dependsOn extended over every
// sibling (reporter.ExpandTidepool's contract).
func ceilingAssertReduceLabels(group string, siblings []string) {
	GinkgoHelper()
	reduce := &tideprojectv1alpha3.Task{}
	Eventually(func() error {
		return k8sClient.Get(ctx, client.ObjectKey{Name: group, Namespace: ceilingNS}, reduce)
	}, 30*time.Second, time.Second).Should(Succeed())
	Expect(reduce.Labels[owner.LabelTidepoolGroup]).To(Equal(group), "reduce %s tidepool-group label", group)
	Expect(reduce.Labels[owner.LabelTidepoolRole]).To(Equal("reduce"), "reduce %s tidepool-role label", group)
	Expect(reduce.Spec.DependsOn).To(ConsistOf(siblings), "reduce %s dependsOn must extend over every sibling", group)
}

// ceilingTaskPhase reads a Task's Status.Phase in ceilingNS ("" if not found
// yet) — mirrors wave_test.go's taskPhase helper, scoped to this spec's own
// namespace.
func ceilingTaskPhase(name string) string {
	t := &tideprojectv1alpha3.Task{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ceilingNS}, t); err != nil {
		return ""
	}
	return t.Status.Phase
}

// ceilingWaveCapHeldCondition reads the ConditionTidepoolWaveCapHeld status
// ("" if the Task or condition is absent) off a live Task in ceilingNS.
func ceilingWaveCapHeldCondition(name string) string {
	t := &tideprojectv1alpha3.Task{}
	if err := k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ceilingNS}, t); err != nil {
		return ""
	}
	c := meta.FindStatusCondition(t.Status.Conditions, tideprojectv1alpha3.ConditionTidepoolWaveCapHeld)
	if c == nil {
		return ""
	}
	return string(c.Status)
}

// ceilingTaskUIDs resolves the live UID of every named Task in ceilingNS.
func ceilingTaskUIDs(names []string) []string {
	GinkgoHelper()
	uids := make([]string, len(names))
	for i, name := range names {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ceilingNS}, t)).To(Succeed())
		uids[i] = string(t.UID)
	}
	return uids
}

// ceilingJobCountForUIDs counts executor Jobs in ceilingNS labeled with any
// of uids (the podjob executor-Job task-uid label) — used to assert "zero
// Jobs" for held siblings and for both reduce CRs (D-04's deterministic
// class never creates one).
func ceilingJobCountForUIDs(uids []string) int {
	total := 0
	for _, uid := range uids {
		jobs := &batchv1.JobList{}
		_ = k8sClient.List(ctx, jobs, client.InNamespace(ceilingNS), client.MatchingLabels{taskUIDLabel: uid})
		total += len(jobs.Items)
	}
	return total
}

// ceilingWinnerCount counts how many siblings in the group carry
// LabelTidepoolWinner="true" (stampTidepoolWinner's D-07 marker — exactly
// one per converged quorum group).
func ceilingWinnerCount(siblings []string) int {
	GinkgoHelper()
	winners := 0
	for _, name := range siblings {
		t := &tideprojectv1alpha3.Task{}
		Expect(k8sClient.Get(ctx, client.ObjectKey{Name: name, Namespace: ceilingNS}, t)).To(Succeed())
		if t.Labels[owner.LabelTidepoolWinner] == "true" {
			winners++
		}
	}
	return winners
}

// ceilingWriteReleaseSignals writes /workspace/envelopes/{uid}/release for
// every uid in taskUIDs via a throwaway busybox Job mounting the shared
// tide-projects PVC at the Project's subPath — mirrors
// writeChaosReleaseSignals (chaos_resume_test.go), generalized to an
// arbitrary UID set and a caller-supplied writer Job name so group-a and
// group-b can each be released independently in the same spec.
func ceilingWriteReleaseSignals(writerJobName, projectUID string, taskUIDs []string) {
	GinkgoHelper()
	subPath := fmt.Sprintf("%s/workspace", projectUID)

	dirs := make([]string, 0, len(taskUIDs))
	files := make([]string, 0, len(taskUIDs))
	for _, uid := range taskUIDs {
		dirs = append(dirs, fmt.Sprintf("/workspace/envelopes/%s", uid))
		files = append(files, fmt.Sprintf("/workspace/envelopes/%s/release", uid))
	}
	script := fmt.Sprintf("set -e; mkdir -p %s; touch %s; ls -la %s",
		strings.Join(dirs, " "), strings.Join(files, " "), strings.Join(files, " "))

	ttl := int32(60)
	backoff := int32(2)
	deadline := int64(60)
	fsGroup := int64(1000)
	runAsUser := int64(1000)
	allowPrivEsc := false

	writerJob := &batchv1.Job{}
	writerJob.Name = writerJobName
	writerJob.Namespace = ceilingNS
	writerJob.Spec.BackoffLimit = &backoff
	writerJob.Spec.TTLSecondsAfterFinished = &ttl
	writerJob.Spec.ActiveDeadlineSeconds = &deadline
	writerJob.Spec.Template.Spec = corev1.PodSpec{
		RestartPolicy:      corev1.RestartPolicyNever,
		ServiceAccountName: "tide-subagent",
		SecurityContext: &corev1.PodSecurityContext{
			FSGroup: &fsGroup,
		},
		Volumes: []corev1.Volume{
			{
				Name: "project-workspace",
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: "tide-projects",
					},
				},
			},
		},
		Containers: []corev1.Container{
			{
				Name:    "release",
				Image:   "busybox:1.36",
				Command: []string{"sh", "-c", script},
				SecurityContext: &corev1.SecurityContext{
					RunAsUser:                &runAsUser,
					AllowPrivilegeEscalation: &allowPrivEsc,
					Capabilities: &corev1.Capabilities{
						Drop: []corev1.Capability{"ALL"},
					},
				},
				VolumeMounts: []corev1.VolumeMount{
					{
						Name:      "project-workspace",
						MountPath: "/workspace",
						SubPath:   subPath,
					},
				},
			},
		},
	}

	Expect(k8sClient.Create(ctx, writerJob)).To(Succeed(), "create release-writer Job %s", writerJobName)

	Eventually(func() bool {
		var j batchv1.Job
		if err := k8sClient.Get(ctx, client.ObjectKey{Name: writerJobName, Namespace: ceilingNS}, &j); err != nil {
			return false
		}
		return isJobSucceededShort(&j)
	}, 2*time.Minute, 2*time.Second).Should(BeTrue(), "release-writer Job %s must succeed", writerJobName)
}
