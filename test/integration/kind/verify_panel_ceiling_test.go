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

// verify_panel_ceiling_test.go — Layer B kind integration spec for Phase 58
// FAN-03 plan 58-05 Task 2 (D-14.1-shaped): the cheap-tier mechanics lap
// that must clear at ZERO API spend before the billable proof (58-06), per
// the project's "cheap-tier laps shake out mechanics first" convention.
//
// Coverage: FAN-03 SC1 (a real K=3 panel dispatches/consumes/reduces on a
// live cluster, not just envtest) and RESEARCH's Pitfall 1 (whole-panel
// atomic admission — a K=3 panel must never seat-3-starve under the
// effectiveVerifierConcurrencyCap(K) raise, 58-03) and Pitfall 3 (findings
// loss on convergence — reduceGateDecisions always unions every seat's
// Findings, 58-01/58-04).
//
// This spec temporarily reconfigures the shared "tide" Helm release
// (verify_posture_sticky_test.go / verifier_concurrency_test.go's own
// mutate-in-place precedent, mirrored from egress_policy_test.go's
// TestEgressPolicyBoundary): subagent.verify.levels.task gets a k=3
// dominance panel and images.tideLanggraphVerifier is repointed at the
// ALREADY kind-loaded tide-stub-subagent:test image (58-05 Task 1 taught
// the stub a Role=="verifier" branch), so the whole dispatch/consume/reduce
// path runs against a deterministic, zero-spend stub judge panel rather
// than a real LangGraph verifier. AfterEach reverts the release to its
// baseline config before the next spec in the shared, sequential
// (--procs=1) suite runs — a SEPARATE isolated Helm release was considered
// and rejected: both the shared and an isolated release's managers default
// to watchNamespace="" (cluster-wide watch, values.yaml:36), so two live
// managers would race to reconcile every namespace in the cluster
// simultaneously. Mutating the ONE shared release in place, fully
// serialized within this Describe's BeforeEach/AfterEach, avoids that
// entirely.
//
// Each of the 3 seats carries a distinct, deterministic token (in
// Provider.Model, per resolveVerifyPanelSeats' chart-seat resolution) that
// the stub's dispatchVerifierSuccess (58-05 Task 1) maps to a distinct
// verdict — seat 0 APPROVED, seat 1 REPAIRABLE, seat 2 BLOCKED — so the
// dominance reduce strategy's "any BLOCKED seat wins outright" rule (58-01
// dominanceVerdict) has a real, planted case to resolve.
//
// KNOWN LIMITATION discovered authoring this spec (pre-existing Phase 51
// architecture, NOT introduced by 58-01..58-05, out of this plan's file
// scope — internal/dispatch/podjob/backend.go and internal/controller are
// not in 58-05's files_modified): PodStatusEnvelopeReader.ReadVerifierOut /
// ReadVerifierPanelOut read a verifier Job's verdict from the terminated
// Pod's termination MESSAGE only (the manager has no cross-namespace PVC
// mount to read out.json directly) — and the termination message carries
// only the tiny TerminationStub (GateDecision string + FindingsCount/
// HighSeverityCount as bounded integers), never the Findings[] array
// itself. So Task.Status.LoopStatus.LastEvaluation.FindingsCount is
// STRUCTURALLY always 0 for a live (real-Pod) verify dispatch, panel or
// not — reduceGateDecisions' real Findings-union behavior is exercised and
// unit-tested at the Go level (58-01) with in-hand GateDecision values, but
// is not observable from the Task CRD's `.status` in a live cluster. This
// spec instead reads each seat's OWN termination message directly (the
// channel that DOES carry FindingsCount/HighSeverityCount per seat) to
// prove per-seat diversity and finding generation, and asserts the
// REDUCED, CRD-level verdict is BLOCKED (dominance) — the two live-
// observable halves of "the finding survives the reduce". Logged to
// deferred-items.md; not fixed (out of scope for this plan).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"time"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

const (
	// verifyPanelNS is this spec's dedicated fixture namespace (namespace.yaml).
	verifyPanelNS          = "verify-panel-ceiling-test"
	verifyPanelProjectName = "verify-panel-project"
	verifyPanelPlanName    = "verify-panel-plan"
	verifyPanelTaskName    = "verify-panel-task"

	// verifyPanelSeatCount is K — the panel width this spec drives (matches
	// the k:3 chart-JSON override below).
	verifyPanelSeatCount = 3

	// Seat token convention (cmd/stub-subagent/main.go verifierSeatVerdict,
	// 58-05 Task 1): a case-insensitive substring of Provider.Model or
	// Verify.Lens selects the seat's deterministic verdict.
	verifyPanelSeatApproveModel    = "stub-verifier-approve"
	verifyPanelSeatRepairableModel = "stub-verifier-repairable"
	verifyPanelSeatBlockedModel    = "stub-verifier-blocked"
)

// verifyPanelTaskLevelJSON is the chart-tier subagent.verify.levels.task
// override this spec applies via `helm upgrade --set-json` — a k=3
// dominance panel with 3 seats carrying distinct model tokens (SC1 "not K
// clones": vendor is identical across seats deliberately, model/lens are
// the diversity axis under test). onExhaustion=escalate (rather than the
// chart default requireApproval) so a BLOCKED verdict resolves to the
// unambiguous, non-approval-gated LevelPhaseVerifyHalted terminal this
// spec asserts on — matches VerdictBlocked's own "escalation terminal,
// never a retry" semantics (pkg/dispatch/verdict.go) regardless of
// maxIterations.
const verifyPanelTaskLevelJSON = `{"enabled":true,"maxIterations":3,"onExhaustion":"escalate","panel":{"k":3,"seats":[` +
	`{"vendor":"anthropic","model":"` + verifyPanelSeatApproveModel + `","lens":"style-and-docs"},` +
	`{"vendor":"anthropic","model":"` + verifyPanelSeatRepairableModel + `","lens":"test-coverage"},` +
	`{"vendor":"anthropic","model":"` + verifyPanelSeatBlockedModel + `","lens":"security-and-secrets"}` +
	`],"reduce":{"strategy":"dominance","minSuccess":1}}}`

var _ = Describe("K=3 stub judge panel — atomic dispatch, dominance reduce, findings union (FAN-03 SC1, Pitfall 1/3)", Label("kind"), Serial, func() {
	BeforeEach(func() {
		skipIfCRDsOnlyMode()

		By("Reconfiguring the shared \"tide\" release: VerifierImage -> stub-subagent, task-level k=3 dominance panel")
		out, err := runHelm(verifyPanelHelmArgs(true)...)
		Expect(err).NotTo(HaveOccurred(), "helm upgrade (panel enabled) failed: %s", out)
		waitForControllerReady()
	})

	AfterEach(func() {
		if CurrentSpecReport().Failed() {
			dumpNamespaceState(verifyPanelNS)
			exportKindLogs()
		}
		deleteNamespaceAndWait(verifyPanelNS)

		By("Restoring the shared \"tide\" release to its baseline verify-tier config")
		out, err := runHelm(verifyPanelHelmArgs(false)...)
		Expect(err).NotTo(HaveOccurred(), "helm upgrade (panel reverted) failed: %s", out)
		waitForControllerReady()
	})

	It("dispatches all K=3 seats atomically, converges through the dominance reduce, and preserves per-seat findings", func() {
		By("Applying the fixture namespace, per-namespace resources, the cluster signing key, and the hierarchy")
		Expect(applyFile(filepath.Join("testdata", "verify-panel-ceiling-fixture", "namespace.yaml"))).To(Succeed())
		Expect(applyFile(filepath.Join("testdata", "verify-panel-ceiling-fixture", "per-namespace-resources.yaml"))).To(Succeed())
		ensureSigningKeySecret(verifyPanelNS)
		pvcPrewarmPod(verifyPanelNS)
		Expect(applyFile(filepath.Join("testdata", "verify-panel-ceiling-fixture", "hierarchy.yaml"))).To(Succeed())

		By("Waiting for the Task to reach Verifying or a terminal phase past it (executor complete, verifier dispatch attempted)")
		Eventually(func() string {
			t := &tideprojectv1alpha3.Task{}
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: verifyPanelTaskName, Namespace: verifyPanelNS}, t); err != nil {
				return ""
			}
			return t.Status.Phase
		}, 3*time.Minute, 3*time.Second).Should(BeElementOf(
			tideprojectv1alpha3.LevelPhaseVerifying,
			tideprojectv1alpha3.LevelPhaseVerifyHalted,
			tideprojectv1alpha3.LevelPhaseSucceeded,
			tideprojectv1alpha3.LevelPhaseFailed,
		), "Task should reach Verifying or a terminal phase past it")

		By("Resolving the Task UID (the verify-seat Jobs/Pods key on it)")
		var taskUID string
		Eventually(func() string {
			t := &tideprojectv1alpha3.Task{}
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: verifyPanelTaskName, Namespace: verifyPanelNS}, t); err != nil {
				return ""
			}
			taskUID = string(t.UID)
			return taskUID
		}, 30*time.Second, time.Second).ShouldNot(BeEmpty())

		By("Asserting exactly 3 distinct verify-seat Jobs (0/1/2) dispatched atomically under the raised effective cap (Pitfall 1)")
		var seatJobs []batchv1.Job
		Eventually(func() (int, error) {
			var jobs batchv1.JobList
			if err := k8sClient.List(ctx, &jobs, client.InNamespace(verifyPanelNS), client.MatchingLabels{
				verifierRoleLabel: verifierRoleValue,
				taskUIDLabel:      taskUID,
			}); err != nil {
				return 0, err
			}
			seatJobs = jobs.Items
			return len(jobs.Items), nil
		}, 90*time.Second, 2*time.Second).Should(Equal(verifyPanelSeatCount), "exactly K=3 verify-seat Jobs should dispatch")

		seatLabels := map[string]bool{}
		var minCreated, maxCreated time.Time
		for i, j := range seatJobs {
			seatLabels[j.Labels[owner.LabelVerifySeat]] = true
			ct := j.CreationTimestamp.Time
			if i == 0 || ct.Before(minCreated) {
				minCreated = ct
			}
			if i == 0 || ct.After(maxCreated) {
				maxCreated = ct
			}
		}
		Expect(seatLabels).To(HaveKey("0"), "seat 0 (approve) Job must be present")
		Expect(seatLabels).To(HaveKey("1"), "seat 1 (repairable) Job must be present")
		Expect(seatLabels).To(HaveKey("2"), "seat 2 (blocked) Job must be present — no seat-3 starvation")
		Expect(maxCreated.Sub(minCreated)).To(BeNumerically("<", 5*time.Second),
			"all K=3 seats must be created within the SAME dispatchVerifyPanel reconcile pass (atomic admission, Pitfall 1) — a starved seat would appear much later, if at all")

		By("Waiting for all 3 verify-seat Jobs to reach terminal")
		Eventually(func() (int, error) {
			var jobs batchv1.JobList
			if err := k8sClient.List(ctx, &jobs, client.InNamespace(verifyPanelNS), client.MatchingLabels{
				verifierRoleLabel: verifierRoleValue,
				taskUIDLabel:      taskUID,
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
		}, 3*time.Minute, 2*time.Second).Should(Equal(verifyPanelSeatCount), "all K=3 verify-seat Jobs must reach terminal")

		By("Reading each seat's OWN termination message: distinct, deterministic, finding-bearing verdicts, and no OOM")
		pods := verifyPanelListSeatPods(taskUID)
		Expect(pods).NotTo(BeEmpty(), "verify-seat Pods must exist once their Jobs are terminal")
		seatStubs := map[string]pkgdispatch.TerminationStub{}
		for _, p := range pods {
			seat, ok := p.Labels[owner.LabelVerifySeat]
			Expect(ok).To(BeTrue(), "verify-seat pod %s must carry the verify-seat label", p.Name)
			for _, cs := range p.Status.ContainerStatuses {
				if cs.Name != podjob.ContainerNameSubagent {
					continue
				}
				Expect(cs.State.Terminated).NotTo(BeNil(), "verify-seat pod %s subagent container must be terminated", p.Name)
				Expect(cs.State.Terminated.Reason).NotTo(Equal("OOMKilled"), "verify-seat pod %s must not OOM (T-58-03)", p.Name)
				var stub pkgdispatch.TerminationStub
				Expect(json.Unmarshal([]byte(cs.State.Terminated.Message), &stub)).To(Succeed(),
					"verify-seat pod %s termination message must decode as a TerminationStub", p.Name)
				seatStubs[seat] = stub
			}
		}
		Expect(seatStubs).To(HaveLen(verifyPanelSeatCount), "every seat's termination message must be readable")

		Expect(seatStubs["0"].GateDecision).To(Equal("APPROVED"), "seat 0 (approve token) must report APPROVED")
		Expect(seatStubs["0"].FindingsCount).To(Equal(1), "seat 0 must attach exactly one finding")
		Expect(seatStubs["1"].GateDecision).To(Equal("REPAIRABLE"), "seat 1 (repairable token) must report REPAIRABLE")
		Expect(seatStubs["1"].FindingsCount).To(Equal(1), "seat 1 must attach exactly one finding")
		Expect(seatStubs["2"].GateDecision).To(Equal("BLOCKED"), "seat 2 (blocked token) must report BLOCKED — the planted dominance case")
		Expect(seatStubs["2"].FindingsCount).To(Equal(1), "seat 2 must attach exactly one finding")
		Expect(seatStubs["2"].HighSeverityCount).To(Equal(1), "seat 2's finding must be high-severity (\"blocker\") — the dominance-forcing signal")

		By("Asserting the Task's reduced, CRD-recorded verdict is BLOCKED (dominance: the planted blocked seat wins outright)")
		var task tideprojectv1alpha3.Task
		Eventually(func() string {
			if err := k8sClient.Get(ctx, client.ObjectKey{Name: verifyPanelTaskName, Namespace: verifyPanelNS}, &task); err != nil {
				return ""
			}
			return task.Status.Phase
		}, 2*time.Minute, 2*time.Second).Should(Equal(tideprojectv1alpha3.LevelPhaseVerifyHalted),
			"the Task should escalate to VerifyHalted once the reduced BLOCKED verdict is classified (VerdictBlocked is an escalation terminal — never a retry)")

		Expect(task.Status.LoopStatus.LastEvaluation).NotTo(BeNil(), "Task must carry a recorded verify evaluation")
		Expect(task.Status.LoopStatus.LastEvaluation.Decision).To(Equal("BLOCKED"),
			"dominance reduce must report the Task-level verdict as BLOCKED: any planted BLOCKED seat dominates outright (58-01 dominanceVerdict)")

		for _, c := range task.Status.Conditions {
			if c.Type == tideprojectv1alpha3.ConditionFailed {
				Expect(c.Reason).To(Equal("VerifyBlocked"))
				Expect(c.Message).To(ContainSubstring("dominance"),
					"the halt condition message should carry the reduce strategy that produced BLOCKED (panel reduce (dominance): ...)")
			}
		}

		GinkgoWriter.Println("FAN-03 K=3 stub judge panel verified live: atomic K=3 dispatch, dominance reduce -> BLOCKED, per-seat findings generated, no OOM")
	})
})

// verifyPanelHelmArgs builds the full `helm upgrade --install tide <chart>`
// argument list for the shared release (mirrors helmControllerArgs'
// baseline exactly — duplicated per this codebase's own established
// per-file convention, postureImageSetArgs/egressHelmApply's own doc
// comments, rather than reaching into suite_test.go). enablePanel=true
// additionally repoints the verify-role dispatch image at the kind-loaded
// stub-subagent and sets the k=3 dominance panel chart override;
// enablePanel=false omits both, restoring the chart's own defaults (a
// real, if unreachable in kind, tide-langgraph-verifier image and k=1).
func verifyPanelHelmArgs(enablePanel bool) []string {
	nonce := fmt.Sprintf("%d", time.Now().UnixNano())
	args := []string{
		"upgrade", "--install", "tide", verifyPanelChartDir(),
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
	if enablePanel {
		args = append(args,
			// D-05 explicit override: force the verify tier ON regardless of
			// the sticky install-time posture marker's own state.
			"--set", "subagent.verify.posture=enabled",
			"--set-json", "subagent.verify.levels.task="+verifyPanelTaskLevelJSON,
			// 58-05 Task 1: repoint the verify-role dispatch image at the
			// ALREADY kind-loaded stub-subagent so the K=3 panel resolves to
			// a deterministic, zero-spend verdict per seat instead of a real
			// (and here, unreachable/unauthenticated) LangGraph call.
			"--set", "images.tideLanggraphVerifier.repository=ghcr.io/jsquirrelz/tide-stub-subagent",
		)
	}
	args = append(args, "--wait", "--timeout", "5m")
	return args
}

// verifyPanelChartDir resolves charts/tide the same way applyController()/
// postureChartDir()/egressChartDir() do — duplicated per this codebase's
// own established per-file convention rather than reaching into
// suite_test.go.
func verifyPanelChartDir() string {
	chartDirRel := filepath.Join("..", "..", "..", "charts", "tide")
	chartDir, err := filepath.Abs(chartDirRel)
	Expect(err).NotTo(HaveOccurred(), "resolve charts/tide dir")
	return chartDir
}

// verifyPanelListSeatPods lists every verify-seat Pod for taskUID in
// verifyPanelNS.
func verifyPanelListSeatPods(taskUID string) []corev1.Pod {
	var pods corev1.PodList
	_ = k8sClient.List(ctx, &pods, client.InNamespace(verifyPanelNS), client.MatchingLabels{
		verifierRoleLabel: verifierRoleValue,
		taskUIDLabel:      taskUID,
	})
	return pods.Items
}
