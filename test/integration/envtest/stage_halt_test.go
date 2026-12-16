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

package envtest_integration

import (
	"bufio"
	"context"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage verification recovery", Label("envtest", "stage-halt"), func() {
	It("repairs a missing Project hold and requires the exact CLI target before sibling planning", func() {
		p := topologyProject("verification-halt", nil)
		repo, save := stageHistory(stageRepositoryPath(p), p)
		const goal = "Review the source"
		plan := suppliedTaskPlan(save, goal)
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{
			ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
				{ChildKey: "source", Spec: &stage.StageProposal{Title: "Source", Goal: goal, Plan: plan}},
				{ChildKey: "sibling", Spec: &stage.StageProposal{Title: "Sibling", Goal: "Plan independent work"}},
			},
		})
		bindTopologyRoots(p, roots)
		Expect(admitTopologyRoots(repo, p, "prepare", nil)).To(Succeed())
		awaitRootObservation(p)
		parents := projectRoots(p)
		Expect(parents).To(HaveLen(2))
		source, sibling := &parents[0], &parents[1]
		if source.Spec.Plan == nil {
			source, sibling = sibling, source
		}
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, source)).To(Succeed())
		refresh := func(o client.Object) {
			GinkgoHelper()
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(o), o)).To(Succeed())
		}
		refresh(source)
		Expect(source.Status.AdmittedRevision).NotTo(BeNil())
		// Inject persisted state after the local terminal write. Controller tests
		// exercise publication from a retained verdict and exact charge recovery.
		input := save("stage-outcome-input.json", map[string]string{"fixture": "interruption"})
		input.SourceUID = string(source.UID)
		e, err := stage.NewOutcomeExecution(source, input, source.Status.AdmittedRevision.Key, 1, metav1.Now())
		Expect(err).NotTo(HaveOccurred())
		output := save("out.json", map[string]string{"verdict": "BLOCKED"})
		output.SourceUID, output.ExecutionID = string(source.UID), e.ID
		now := metav1.Now()
		persist := func() {
			GinkgoHelper()
			source.Status.VerificationExecution = e.DeepCopy()
			Expect(k8sClient.Status().Update(ctx, source)).To(Succeed())
		}
		persist()
		e.Reservation = &tidev1.StagePlannerReservation{Cents: 13, ReservedAt: now}
		persist()
		e.DispatchStartedAt = &now
		persist()
		e.JobUID, e.State = "check-job", "Running"
		persist()
		e.State, e.FinishedAt, e.Output = "Completed", &now, &output
		meta.SetStatusCondition(&source.Status.Conditions, metav1.Condition{Type: tidev1.ConditionVerifyHalt, Status: metav1.ConditionTrue, Reason: stage.VerificationBlocked, ObservedGeneration: source.Generation, Message: "Interrupted before Project write"})
		persist()
		e.Settled, e.SettledCostCents = true, new(int64)
		persist()
		refresh(source)
		original := source.Status.VerificationExecution.DeepCopy()
		observe := func() string {
			GinkgoHelper()
			Expect(reconcileSuppliedAfterContention(ctx, k8sClient, sibling)).To(Succeed())
			refresh(sibling)
			observed := meta.FindStatusCondition(sibling.Status.Conditions, "PlannerIntentReady")
			Expect(observed).NotTo(BeNil())
			return observed.Message
		}
		Eventually(observe, "15s", "1s").Should(ContainSubstring("verification halt"))
		Expect(sibling.Status.PlannerExecution).To(BeNil())
		refresh(p)
		Expect(meta.IsStatusConditionTrue(p.Status.Conditions, tidev1.ConditionVerifyHalt)).To(BeTrue())
		Expect(meta.IsStatusConditionFalse(p.Status.Conditions, "StageReady")).To(BeTrue())
		line := watchStageHalt(p.Name)
		_, command, ok := strings.Cut(line, "before running tide ")
		Expect(ok).To(BeTrue(), line)
		args := strings.Fields(command)
		Expect(args).To(Equal([]string{"resume", "stage/" + source.Name, "--namespace", p.Namespace, "--project-uid", string(p.UID), "--expected-uid", string(source.UID), "--stage-uid", string(source.UID), "--revision", "1", "--digest", plan.Digest, "--execution-id", e.ID}))
		out, err := runStageCLI("resume", p.Name, "--retry-failed")
		Expect(err).To(HaveOccurred())
		Expect(string(out)).To(ContainSubstring("exact verification target"))
		for _, index := range []int{5, 7, 9, 11, 13, 15} {
			stale := append([]string(nil), args...)
			stale[index] += "2"
			out, err = runStageCLI(stale...)
			Expect(err).To(HaveOccurred())
			Expect(string(out)).To(ContainSubstring("verification identity or revision changed"))
		}
		refresh(p)
		Expect(p.Annotations).NotTo(HaveKey(tidev1.AnnotationVerifyResumedAt))
		Expect(meta.IsStatusConditionTrue(p.Status.Conditions, tidev1.ConditionVerifyHalt)).To(BeTrue())
		var fence string
		for attempt := range 2 {
			out, err = runStageCLI(args...)
			Expect(err).NotTo(HaveOccurred(), string(out))
			Expect(string(out)).To(ContainSubstring("Independent acceptance remains required"))
			refresh(p)
			refresh(source)
			Expect(meta.IsStatusConditionFalse(p.Status.Conditions, tidev1.ConditionVerifyHalt)).To(BeTrue())
			Expect(meta.IsStatusConditionFalse(source.Status.Conditions, tidev1.ConditionVerifyHalt)).To(BeTrue())
			Expect(meta.IsStatusConditionTrue(p.Status.Conditions, "StageReady")).To(BeFalse())
			Expect(meta.IsStatusConditionTrue(source.Status.Conditions, "Ready")).To(BeFalse())
			Expect(source.Status.VerificationExecution).To(Equal(original))
			if attempt == 0 {
				fence = p.Annotations[tidev1.AnnotationVerifyResumedAt]
			}
			Expect(fence).NotTo(BeEmpty())
			Expect(p.Annotations[tidev1.AnnotationVerifyResumedAt]).To(Equal(fence))
		}
		Eventually(func() bool { observe(); return sibling.Status.PlannerExecution != nil }, "15s", "1s").Should(BeTrue())
		Expect(meta.IsStatusConditionTrue(sibling.Status.Conditions, "PlannerIntentReady")).To(BeTrue())
	})
})

func watchStageHalt(name string) string {
	GinkgoHelper()
	binary, err := stageCLI()
	Expect(err).NotTo(HaveOccurred())
	work, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	cmd := exec.CommandContext(work, binary, "watch", name, "--kubeconfig", filepath.Join(stageWorkspaceRoot, "kubeconfig"))
	stdout, err := cmd.StdoutPipe()
	Expect(err).NotTo(HaveOccurred())
	Expect(cmd.Start()).To(Succeed())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	cancel()
	_ = cmd.Wait()
	Expect(err).NotTo(HaveOccurred())
	return line
}
