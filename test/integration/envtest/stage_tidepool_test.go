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
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	"github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage Tidepool admission", Label("envtest", "stage-tidepool"), func() {
	It("seals candidates and keeps the reducer and dependent out of executor dispatch", func() {
		p := topologyProject("quorum", nil)
		Eventually(func() error {
			if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				return err
			}
			p.Spec.ProviderSecretRef = "capacity-provider"
			p.Spec.Subagent.Vendor = "anthropic"
			p.Spec.Budget.AbsoluteCapCents = 2000
			return k8sClient.Update(ctx, p)
		}, "10s", "100ms").Should(Succeed())
		repo, save := stageHistory(stageRepositoryPath(p), p)
		const goal = "Select one result and verify it"
		tasks := &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks"}
		for _, key := range []string{"write", "join"} {
			filename := key + ".txt"
			spec := &stage.TaskProposal{PromptPath: save(key+".json", goal).Path, FilesTouched: []string{filename}, DeclaredOutputPaths: []string{filename}, Verification: tidev1.VerificationSpec{Commands: []string{"test -s " + filename}}}
			if key == "write" {
				spec.Tidepool = &tidev1.TidepoolSpec{N: 2, Reduce: &tidev1.ReduceSpec{Strategy: "quorum", MinSuccess: 1}, SiblingOverrides: []tidev1.DispatchOverride{{Model: "fixture-a"}, {Model: "fixture-b"}}}
			} else {
				spec.ExecutionDependencies = []stage.ProposalPrerequisite{{ChildKey: "write", Evidence: "accepted"}}
			}
			tasks.Children = append(tasks.Children, stage.ManifestChild[stage.TaskProposal]{ChildKey: key, Spec: spec})
		}
		plan := suppliedPlan(save, goal, tasks)
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{{ChildKey: "pick", Spec: &stage.StageProposal{Goal: goal, Title: "Decision", Plan: plan, Concurrency: &tidev1.StageConcurrency{Executor: new(int32(2))}}}}})
		bindTopologyRoots(p, roots)
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(p.Status.Git.BranchName), plumbing.NewHash(p.Status.Git.BaseSHA)))).To(Succeed())
		Expect(admitTopologyRoots(repo, p, "pool", nil)).To(Succeed())
		awaitRootObservation(p)
		scopes := projectRoots(p)
		Expect(scopes).To(HaveLen(1))
		parent := &scopes[0]
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, parent)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), parent)).To(Succeed())
		Expect(parent.Status.AdmittedRevision).NotTo(BeNil(), "%v", parent.Status.Conditions)
		members := projectTasks(parent)
		Expect(members).To(HaveLen(4))
		var reducer, join *tidev1.Task
		var candidates []*tidev1.Task
		for i := range members {
			task := &members[i]
			Expect(stage.VerifyTaskContainingAdmission(ctx, k8sClient, repo, task)).To(Succeed())
			switch task.Labels[owner.LabelTidepoolRole] {
			case "sibling":
				candidates = append(candidates, task)
			case "reduce":
				reducer = task
			default:
				join = task
			}
		}
		Expect(candidates).To(HaveLen(2))
		Expect(reducer).NotTo(BeNil())
		Expect(join).NotTo(BeNil())
		Expect(reducer.Spec.ExecutionDependencies).To(HaveLen(2))
		Expect(join.Spec.ExecutionDependencies).To(HaveLen(1))
		Expect(join.Spec.ExecutionDependencies[0].Target.UID).To(Equal(string(reducer.UID)))
		start := capacityRuntime(p)
		jobs := func() []batchv1.Job {
			var list batchv1.JobList
			Expect(k8sClient.List(ctx, &list, client.InNamespace(p.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(p.UID)})).To(Succeed())
			return list.Items
		}
		DeferCleanup(func() {
			for _, job := range jobs() {
				Expect(k8sClient.Delete(ctx, &job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
			}
		})
		reconcile := func(task *tidev1.Task) {
			GinkgoHelper()
			key := client.ObjectKeyFromObject(task)
			for range 10 {
				result, err := start().Reconcile(ctx, ctrl.Request{NamespacedName: key})
				Expect(err).NotTo(HaveOccurred())
				Expect(k8sClient.Get(ctx, key, task)).To(Succeed())
				if result.RequeueAfter != time.Second || task.Status.StageExecution != nil && task.Status.StageExecution.JobUID != "" {
					return
				}
				time.Sleep(100 * time.Millisecond)
			}
			Fail("Task did not progress past the admission lease")
		}
		reconcile(reducer)
		reconcile(join)
		Expect(meta.FindStatusCondition(reducer.Status.Conditions, "StageReady")).To(HaveField("Reason", "TidepoolPending"))
		Expect(jobs()).To(BeEmpty())
		models := make([]string, 0, len(candidates))
		for _, candidate := range candidates {
			reconcile(candidate)
			Expect(candidate.Status.StageExecution).NotTo(BeNil(), "%v", candidate.Status.Conditions)
			input, err := stage.ReadTaskExecutionInput(ctx, repo, candidate)
			Expect(err).NotTo(HaveOccurred())
			Expect(input.Provider.Model).To(Equal(candidate.Spec.DispatchOverride.Model))
			models = append(models, input.Provider.Model)
		}
		Expect(models).To(ConsistOf("fixture-a", "fixture-b"))
		Expect(jobs()).To(HaveLen(2))
		reconcile(reducer)
		reconcile(join)
		Expect(reducer.Status.StageExecution).To(BeNil())
		Expect(join.Status.StageExecution).To(BeNil())
		Expect(jobs()).To(HaveLen(2))
	})
})
