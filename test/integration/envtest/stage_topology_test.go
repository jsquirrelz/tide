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
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/controller"
	"github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Stage dependency admission", Label("envtest", "stage-topology"), func() {
	It("prepares an independent check for supplied no-work with pinned Project evidence", func() {
		project := topologyProject("supplied-proof", nil)
		repo, save := stageHistory(stageRepositoryPath(project), project)
		const goal = "Confirm the shipped result"
		proof := save("proof.json", "the shipped result")
		children := &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stage.ManifestChild[stage.TaskProposal]{}}
		plan := suppliedPlan(save, goal, children)
		plan.NoWork = &tidev1.StageNoWork{Reason: "The shipped result is already present", EvidenceRefs: []tidev1.StageArtifactRef{proof}}
		var err error
		plan.Digest, err = stage.ManifestPlanDigest(&tidev1.Stage{Spec: tidev1.StageSpec{Goal: goal, Plan: plan}}, children, stage.ResolvePolicy())
		Expect(err).NotTo(HaveOccurred())
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{{ChildKey: "verify", Spec: &stage.StageProposal{Title: "Check", Goal: goal, Plan: plan}}}})
		bindTopologyRoots(project, roots)
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(project.Status.Git.BaseSHA)))).To(Succeed())
		Expect(admitTopologyRoots(repo, project, "supplied-proof", nil)).To(Succeed())
		awaitRootObservation(project)
		members := projectRoots(project)
		Expect(members).To(HaveLen(1))
		scope := &members[0]
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, scope)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
		Expect(scope.Status.AdmittedRevision).NotTo(BeNil(), "%+v", scope.Status.Conditions)
		Expect(scope.Status.PlannerExecution).To(BeNil())
		Expect(projectTasks(scope)).To(BeEmpty())
		subject, err := stage.ReadOutcomeSubject(ctx, k8sClient, repo, scope)
		Expect(err).NotTo(HaveOccurred())
		Expect(subject.Evidence).To(HaveLen(1))
		Expect(subject.Evidence[0].Artifact).To(Equal(proof))
		Expect(string(subject.Evidence[0].Bytes)).To(Equal(`"the shipped result"`))
		Expect(subject.Children).To(BeEmpty())
		_, _, err = stage.VerifyAcceptedStage(ctx, k8sClient, repo, scope)
		Expect(err).To(HaveOccurred(), "a no-work proposal cannot accept itself")
	})

	It("requires the current child seal for a sibling plan before recording a planner attempt", func() {
		project := topologyProject("required-plan", nil)
		repo, save := stageHistory(stageRepositoryPath(project), project)
		const goal = "Describe both outputs"
		plan := suppliedTaskPlan(save, goal)
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{
			ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
				{ChildKey: "source", Spec: &stage.StageProposal{Title: "Source", Goal: goal, Plan: plan}},
				{ChildKey: "consumer", Spec: &stage.StageProposal{Title: "Consumer", Goal: "Use the published plan",
					PlanningPrerequisites: []stage.ProposalPrerequisite{{ChildKey: "source", Evidence: "plan"}}}},
			},
		})
		bindTopologyRoots(project, roots)
		Expect(admitTopologyRoots(repo, project, "prepare", nil)).To(Succeed())
		awaitRootObservation(project)
		parents := projectRoots(project)
		Expect(parents).To(HaveLen(2))
		source, consumer := &parents[0], &parents[1]
		if source.Spec.Plan == nil {
			source, consumer = consumer, source
		}
		Expect(consumer.Spec.PlanningPrerequisites).To(HaveLen(1))
		Expect(consumer.Spec.PlanningPrerequisites[0].Target.UID).To(Equal(string(source.UID)))
		observe := func() *metav1.Condition {
			GinkgoHelper()
			var observed *metav1.Condition
			Eventually(func() string {
				Expect(reconcileSuppliedAfterContention(ctx, k8sClient, consumer)).To(Succeed())
				Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(consumer), consumer)).To(Succeed())
				observed = meta.FindStatusCondition(consumer.Status.Conditions, "PlannerIntentReady")
				Expect(observed).NotTo(BeNil())
				return observed.Message
			}, "10s", "1s").ShouldNot(Equal(stage.ErrAdmissionLeaseBusy.Error()))
			return observed
		}
		Expect(observe().Message).To(ContainSubstring("required plan lacks matching admission"))
		Expect(consumer.Status.PlannerExecution).To(BeNil())
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, source)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(source), source)).To(Succeed())
		Expect(source.Status.AdmittedRevision).NotTo(BeNil())
		seal := source.Status.AdmittedRevision.Seal
		source.Status.AdmittedRevision.Seal = strings.Repeat("f", 64)
		Expect(source.Status.AdmittedRevision.Seal).NotTo(Equal(seal))
		Expect(k8sClient.Status().Update(ctx, source)).To(Succeed())
		Expect(observe().Message).To(ContainSubstring("materialization seal changed"))
		Expect(consumer.Status.PlannerExecution).To(BeNil())
		source.Status.AdmittedRevision.Seal = seal
		Expect(k8sClient.Status().Update(ctx, source)).To(Succeed())
		Expect(observe().Reason).To(Equal("PlannerIntentRecorded"))
		Expect(consumer.Status.PlannerExecution).NotTo(BeNil())
		original := consumer.Status.PlannerExecution.DeepCopy()
		input, err := stage.ReadPlannerExecutionInput(ctx, repo, consumer)
		Expect(err).NotTo(HaveOccurred())
		Expect(input.Scope.PlanningPrerequisites).To(Equal(consumer.Spec.PlanningPrerequisites))
		Expect(observe().Reason).To(Equal("PlannerIntentRecorded"))
		Expect(consumer.Status.PlannerExecution).To(Equal(original))
		verifyOnlySelectedBatch(repo, project, source)
	})

	It("refuses an actual replaced UID while allowing the new target at the same name", func() {
		project, _, original := interruptedRoot("replaced-target")
		Expect(k8sClient.Delete(ctx, original)).To(Succeed())
		replacement := &tidev1.Stage{
			ObjectMeta: metav1.ObjectMeta{Name: original.Name, Namespace: original.Namespace, OwnerReferences: original.OwnerReferences},
			Spec:       original.Spec,
		}
		Expect(k8sClient.Create(ctx, replacement)).To(Succeed())
		Expect(replacement.UID).NotTo(Equal(original.UID))

		probe, err := stage.BuildPendingStage(project, project, project.Status.StageRootPending.Key,
			stage.ManifestChild[stage.StageProposal]{ChildKey: "consumer", Spec: &stage.StageProposal{Title: "Consumer", Goal: "Review the output"}})
		Expect(err).NotTo(HaveOccurred())
		probe.Spec.PlanningPrerequisites = []tidev1.StagePrerequisite{{
			Target:   tidev1.ScopeRef{Kind: "Stage", Name: original.Name, UID: string(original.UID)},
			Revision: 1, Evidence: "accepted",
		}}
		Expect(k8sClient.Create(ctx, probe.DeepCopy(), client.DryRunAll)).To(MatchError(ContainSubstring("dependency target identity")))
		probe.Spec.PlanningPrerequisites[0].Target.UID = string(replacement.UID)
		Expect(k8sClient.Create(ctx, probe, client.DryRunAll)).To(Succeed())
		Expect(projectRoots(project)).To(HaveLen(1))
		assertPendingRoot(project)
	})

	It("does not adopt or overwrite another Project's same-name child on replay", func() {
		project, repo, original := interruptedRoot("replay-owner")
		foreign, _, _ := interruptedRoot("other-owner")
		collision, err := stage.BuildPendingStage(foreign, foreign, foreign.Status.StageRootPending.Key,
			stage.ManifestChild[stage.StageProposal]{ChildKey: "collision", Spec: &stage.StageProposal{Title: "Unrelated", Goal: "Separate output"}})
		Expect(err).NotTo(HaveOccurred())
		collision.Name = original.Name
		Expect(k8sClient.Delete(ctx, original)).To(Succeed())
		Expect(k8sClient.Create(ctx, collision)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(admitTopologyRoots(repo, project, "retry", nil)).To(MatchError(ContainSubstring("identity or ownership collision")))
		var retained tidev1.Stage
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(collision), &retained)).To(Succeed())
		Expect(retained.UID).To(Equal(collision.UID))
		Expect(retained.ResourceVersion).To(Equal(collision.ResourceVersion))
		Expect(retained.Spec).To(Equal(collision.Spec))
		Expect(projectRoots(project)).To(BeEmpty())
		assertPendingRoot(project)
	})

	It("rejects an expanded cycle in a pending explicit root batch and seals the original edges on restart", func() {
		project := topologyProject("dependency-graph", nil)
		repo, save := stageHistory(stageRepositoryPath(project), project)
		const goal = "Deliver the first branch"
		plan := suppliedTaskPlan(save, goal)
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{
			ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
				{ChildKey: "left", Spec: &stage.StageProposal{Title: "Left", Goal: goal, Plan: plan}},
				{ChildKey: "right", Spec: &stage.StageProposal{Title: "Right", Goal: "Use the first branch",
					ExecutionDependencies: []stage.ProposalPrerequisite{{ChildKey: "left", Evidence: "accepted"}}}},
			},
		})
		bindTopologyRoots(project, roots)
		key := client.ObjectKeyFromObject(project)
		stop := errors.New("interrupt after finalizing dependencies")
		Expect(admitTopologyRoots(repo, project, "prepare", stop)).To(MatchError(stop))
		Expect(k8sClient.Get(ctx, key, project)).To(Succeed())
		Expect(project.Status.StageRootAdmission).To(BeNil())
		children := projectRoots(project)
		Expect(children).To(HaveLen(2))
		left, right := &children[0], &children[1]
		if left.Spec.ParentAdmission.ChildKey == "right" {
			left, right = right, left
		}
		requires := func(target *tidev1.Stage) []tidev1.StagePrerequisite {
			return []tidev1.StagePrerequisite{{
				Target:   tidev1.ScopeRef{Kind: "Stage", Name: target.Name, UID: string(target.UID)},
				Revision: 1, Evidence: "accepted",
			}}
		}
		Expect(right.Spec.ExecutionDependencies).To(Equal(requires(left)))
		self := left.DeepCopy()
		self.Spec.ExecutionDependencies = requires(left)
		Expect(k8sClient.Update(ctx, self, client.DryRunAll)).To(MatchError(ContainSubstring("child cannot depend on itself")))
		cycle := left.DeepCopy()
		cycle.Spec.PlanningPrerequisites = requires(right)
		Expect(k8sClient.Update(ctx, cycle)).To(MatchError(ContainSubstring("dependency barrier cycle")))
		By("checking dependency-bearing Create against the proposed Project inventory")
		extra, err := stage.BuildPendingStage(project, project, project.Status.StageRootPending.Key,
			stage.ManifestChild[stage.StageProposal]{ChildKey: "probe", Spec: &stage.StageProposal{Title: "Probe", Goal: "Inspect the first branch"}})
		Expect(err).NotTo(HaveOccurred())
		extra.Spec.ExecutionDependencies = requires(left)
		Expect(k8sClient.Create(ctx, extra.DeepCopy(), client.DryRunAll)).To(Succeed())
		outside := extra.DeepCopy()
		outside.Namespace = "default"
		Expect(k8sClient.Create(ctx, outside, client.DryRunAll)).To(MatchError(ContainSubstring("stage admission is disabled")))
		foreign := topologyProject("other-graph", nil)
		otherRepo, otherSave := stageHistory(stageRepositoryPath(foreign), foreign)
		bindStageWorkspace(foreign, otherSave("base.json", "Independent repository").Commit)
		Expect(admitTopologyRoots(otherRepo, foreign, "other", nil)).To(Succeed())
		otherRoots := projectRoots(foreign)
		Expect(otherRoots).To(HaveLen(1))
		extra.Spec.ExecutionDependencies = requires(&otherRoots[0])
		Expect(k8sClient.Create(ctx, extra.DeepCopy(), client.DryRunAll)).To(MatchError(ContainSubstring("dependency target identity")))
		otherEdge := left.DeepCopy()
		otherEdge.Spec.ExecutionDependencies = requires(&otherRoots[0])
		Expect(k8sClient.Update(ctx, otherEdge, client.DryRunAll)).To(MatchError(ContainSubstring("dependency target identity")))
		assertPendingRoot(project)
		Expect(admitTopologyRoots(repo, project, "recover", nil)).To(Succeed())
		Expect(k8sClient.Get(ctx, key, project)).To(Succeed())
		Expect(project.Status.StageRootAdmission).NotTo(BeNil())
		Expect(project.Status.Budget.CostSpentCents).To(BeZero())
		Expect(projectRoots(project)).To(HaveLen(2))
		extra.Spec.ExecutionDependencies = nil
		Expect(k8sClient.Create(ctx, extra, client.DryRunAll)).To(MatchError(ContainSubstring("sealed Stage batch")))
		for _, original := range children {
			var current tidev1.Stage
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&original), &current)).To(Succeed())
			Expect(current.UID).To(Equal(original.UID))
			Expect(current.Spec).To(Equal(original.Spec))
			Expect(current.Status.PlannerExecution).To(BeNil())
			Expect(stage.VerifyContainingAdmission(ctx, k8sClient, repo, &current)).To(Succeed())
		}
		awaitRootObservation(project)
		checkTaskRecovery(repo, left)
		By("refusing a borrowed plan without a settled planner")
		proposed := right.DeepCopy()
		proposed.Spec.Plan = plan
		Expect(k8sClient.Update(ctx, proposed, client.DryRunAll)).To(MatchError(ContainSubstring("settled producer")))
	})
})

func interruptedRoot(name string) (*tidev1.Project, *gogit.Repository, *tidev1.Stage) {
	GinkgoHelper()
	project := topologyProject(name, nil)
	repo, save := stageHistory(stageRepositoryPath(project), project)
	bindStageWorkspace(project, save("base.json", name).Commit)
	stop := errors.New("interrupt before root seal")
	Expect(admitTopologyRoots(repo, project, "prepare", stop)).To(MatchError(stop))
	assertPendingRoot(project)
	roots := projectRoots(project)
	Expect(roots).To(HaveLen(1))
	return project, repo, &roots[0]
}

func assertPendingRoot(project *tidev1.Project) {
	GinkgoHelper()
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.StageRootPending).NotTo(BeNil())
	Expect(project.Status.StageRootAdmission).To(BeNil())
	Expect(project.Status.Budget.CostSpentCents).To(BeZero())
	var jobs batchv1.JobList
	Expect(k8sClient.List(ctx, &jobs, client.InNamespace(project.Namespace))).To(Succeed())
	Expect(jobs.Items).To(BeEmpty())
}

func suppliedTaskPlan(save func(string, any) tidev1.StageArtifactRef, goal string) *tidev1.StagePlanBinding {
	GinkgoHelper()
	tasks := &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks"}
	for _, name := range []string{"write", "review"} {
		prompt := save(name+".json", "Produce "+name+".txt")
		spec := &stage.TaskProposal{PromptPath: prompt.Path, FilesTouched: []string{name + ".txt"}, DeclaredOutputPaths: []string{name + ".txt"},
			Verification: tidev1.VerificationSpec{Commands: []string{"test -s " + name + ".txt"}}}
		if name == "review" {
			spec.ExecutionDependencies = []stage.ProposalPrerequisite{{ChildKey: "write", Evidence: "accepted"}}
		}
		tasks.Children = append(tasks.Children, stage.ManifestChild[stage.TaskProposal]{ChildKey: name, Spec: spec})
	}
	return suppliedPlan(save, goal, tasks)
}

func suppliedPlan[T stage.StageProposal | stage.TaskProposal](save func(string, any) tidev1.StageArtifactRef, goal string, children *stage.ChildManifest[T], layers ...stage.PolicyLayer) *tidev1.StagePlanBinding {
	GinkgoHelper()
	artifact := save("plan.json", goal)
	manifest := save("children.json", children)
	artifact.Commit = manifest.Commit
	plan := &tidev1.StagePlanBinding{Revision: 1, ChildMode: children.ChildMode, Artifact: artifact, ChildrenManifest: manifest,
		Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "verified", Description: "Verify the two outputs"}}}
	digest, err := stage.ManifestPlanDigest(&tidev1.Stage{Spec: tidev1.StageSpec{Goal: goal, Plan: plan}}, children, stage.ResolvePolicy(layers...))
	Expect(err).NotTo(HaveOccurred())
	plan.Digest = digest
	return plan
}

func checkTaskRecovery(repo *gogit.Repository, parent *tidev1.Stage) {
	GinkgoHelper()
	key := client.ObjectKeyFromObject(parent)
	ids := map[string]string{}
	var sealed *tidev1.StageAdmissionRecord
	stop := errors.New("interrupted Task materialization")
	before := interruptedChildCreate{Client: k8sClient, before: true, fault: stop}
	after := interruptedChildCreate{Client: k8sClient, fault: stop}
	for _, step := range []struct {
		name     string
		writer   client.Client
		count    int
		admitted bool
		want     error
	}{
		{"before first Create", before, 0, false, stop},
		{"lost first Create response", after, 1, false, stop},
		{"before second Create", before, 1, false, stop},
		{"lost second Create response", after, 2, false, stop},
		{"before seal", interruptedStageStatus{k8sClient, true, stop}, 2, false, stop},
		{"lost seal response", interruptedStageStatus{k8sClient, false, stop}, 2, true, stop},
		{"restart", k8sClient, 2, true, nil},
	} {
		By("reconciling the supplied plan with " + step.name)
		err := reconcileSuppliedAfterContention(ctx, step.writer, parent)
		Expect(k8sClient.Get(ctx, key, parent)).To(Succeed())
		if step.want != nil {
			Expect(err).To(MatchError(step.want), "conditions=%v", parent.Status.Conditions)
		} else {
			Expect(err).NotTo(HaveOccurred())
		}
		Expect(parent.Status.PlannerExecution).To(BeNil())
		tasks := projectTasks(parent)
		Expect(tasks).To(HaveLen(step.count))
		if !step.admitted {
			Expect(parent.Status.PendingRevision).NotTo(BeNil())
			Expect(parent.Status.AdmittedRevision).To(BeNil())
		} else {
			Expect(parent.Status.AdmittedRevision).NotTo(BeNil())
			Expect(parent.Status.AdmittedRevision.Key.PlanDigest).To(Equal(parent.Spec.Plan.Digest))
			if sealed == nil {
				sealed = parent.Status.AdmittedRevision.DeepCopy()
			} else {
				Expect(parent.Status.AdmittedRevision).To(Equal(sealed))
			}
		}
		for n := range tasks {
			task := &tasks[n]
			name := task.Spec.StageRef.ChildKey
			Expect(task.Status.StageExecution).To(BeNil())
			if id, ok := ids[name]; ok {
				Expect(string(task.UID)).To(Equal(id))
			}
			ids[name] = string(task.UID)
			changed := task.DeepCopy()
			if !step.admitted {
				changed.Spec.ExecutionDependencies = []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Revision: 1, Evidence: "accepted"}}
				Expect(k8sClient.Update(ctx, changed, client.DryRunAll)).To(MatchError(ContainSubstring("ancestors and descendants")))
			} else {
				Expect(stage.VerifyTaskContainingAdmission(ctx, k8sClient, repo, task)).To(Succeed())
				changed.Spec.PromptPath = "changed.json"
				Expect(k8sClient.Update(ctx, changed, client.DryRunAll)).To(MatchError(ContainSubstring("admitted task proposal is immutable")))
			}
		}
		var jobs batchv1.JobList
		Expect(k8sClient.List(ctx, &jobs, client.InNamespace(parent.Namespace))).To(Succeed())
		Expect(jobs.Items).To(BeEmpty())
	}
	Expect(ids).To(HaveKey("write"))
	Expect(ids).To(HaveKey("review"))
}

func topologyProject(name string, limits *tidev1.StageLimits) *tidev1.Project {
	GinkgoHelper()
	project := &tidev1.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: stageTestNamespace().Name},
		Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TopologyMode: tidev1.TopologyModeStages, StageLimits: limits,
			TargetRepo: "https://example.invalid/graph.git", OutcomePrompt: "Verify both branches"},
	}
	project.Spec.Git = &tidev1.GitConfig{RepoURL: project.Spec.TargetRepo}
	project.Spec.Subagent.Model = "fixture"
	project.Spec.Subagent.Levels.Stage = &tidev1.LevelConfig{Vendor: "openai", Model: "fixture-stage", Image: "example.invalid/planner@sha256:" + strings.Repeat("a", 64)}
	Expect(k8sClient.Create(ctx, project)).To(Succeed())
	if testEnv.ControlPlane.Etcd != nil {
		DeferCleanup(removeTopologyFixture, project.DeepCopy())
	}
	return project
}

// All Stage specs share the webhook namespace. Envtest has no garbage
// collector and no manager watching its Stage or Task fixtures. After the
// spec's Job cleanup, retire only this Project's children so namespace-wide
// admission scans do not keep reloading every previous graph.
func removeTopologyFixture(project *tidev1.Project) {
	GinkgoHelper()
	Expect(testEnv.ControlPlane.Etcd).NotTo(BeNil())
	Expect(project.Namespace).To(Equal(stageImportNamespace))
	Expect(project.UID).NotTo(BeEmpty())
	project.ResourceVersion = ""
	inventory := readInventory(project)
	remove := func(child client.Object, accounting string) {
		GinkgoHelper()
		if len(child.GetFinalizers()) != 0 {
			Expect(child.GetFinalizers()).To(ConsistOf(accounting))
			child.SetFinalizers(nil)
			Expect(k8sClient.Update(ctx, child)).To(Succeed())
		}
		uid, rv := child.GetUID(), child.GetResourceVersion()
		err := k8sClient.Delete(ctx, child, client.Preconditions{UID: &uid, ResourceVersion: &rv})
		Expect(client.IgnoreNotFound(err)).To(Succeed())
	}
	for i := range inventory.Tasks {
		remove(&inventory.Tasks[i], budget.StageTaskAccountingFinalizer)
	}
	for i := range inventory.Stages {
		remove(&inventory.Stages[i], budget.StageAccountingFinalizer)
	}
	Expect(k8sClient.Delete(ctx, project, client.Preconditions{UID: &project.UID})).To(Succeed())
}

func bindTopologyRoots(project *tidev1.Project, roots tidev1.StageArtifactRef) {
	GinkgoHelper()
	key := client.ObjectKeyFromObject(project)
	Eventually(func() error {
		if err := k8sClient.Get(ctx, key, project); err != nil {
			return err
		}
		project.Spec.StageRootManifest = &roots
		return k8sClient.Update(ctx, project)
	}, "10s", "100ms").Should(Succeed())
	bindStageWorkspace(project, roots.Commit)
}

// testAdmissionLeaseStore is the store a spec holds a Project admission Lease
// through. Its clock is frozen at construction, so the holder's own ownership
// checks never see its claim expire however slowly the host runs, and its
// duration is the maximum, so a reconciler on the wall clock observes the
// claim live for five minutes. Only Release frees the Lease.
func testAdmissionLeaseStore() stage.AdmissionLeaseStore {
	now := time.Now()
	return stage.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient, Duration: 300 * time.Second, Now: func() time.Time { return now }}
}

func admitTopologyRoots(repo *gogit.Repository, project *tidev1.Project, holder string, stop error) error {
	store := testAdmissionLeaseStore()
	lease, err := store.Acquire(ctx, project, holder)
	if err != nil {
		return err
	}
	return lease.Run(ctx, func(work context.Context) error {
		intent := rootIntent(repo, lease)
		if stop != nil {
			intent.Status = interruptedSeal{SubResourceWriter: k8sClient.Status(), before: true, fault: stop}
		}
		_, err := (stage.DefaultRootAdmission{Intent: intent, Children: k8sClient}).Admit(work, project)
		return err
	})
}

func projectTasks(parent *tidev1.Stage) []tidev1.Task {
	GinkgoHelper()
	var tasks tidev1.TaskList
	Expect(k8sClient.List(ctx, &tasks, client.InNamespace(parent.Namespace))).To(Succeed())
	var members []tidev1.Task
	for _, task := range tasks.Items {
		if task.Spec.ProjectRef != nil && *task.Spec.ProjectRef == parent.Spec.ProjectRef {
			members = append(members, task)
		}
	}
	return members
}

func reconcileSuppliedOnce(work context.Context, writer client.Client, parent *tidev1.Stage) (ctrl.Result, error) {
	r := controller.StageReconciler{Client: writer, APIReader: k8sClient, WorkspaceRoot: stageWorkspaceRoot, StageAdmissionEnabled: true,
		Deps: controller.PlannerReconcilerDeps{Reservations: budget.NewReservationStore()}}
	return r.Reconcile(work, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(parent)})
}

// The manager also observes Project acceptance on each member write.
// Follow only the busy requeue and the Lease acquisition CAS conflict.
// A child or seal write failure must surface on the same attempt.
func reconcileSuppliedAfterContention(work context.Context, writer client.Client, parent *tidev1.Stage) error {
	_, err := reconcileSuppliedPastContention(work, writer, parent)
	return err
}

// reconcileSuppliedPastContention also returns the result that ended the
// contention, so a caller can tell a declared hold from progress.
func reconcileSuppliedPastContention(work context.Context, writer client.Client, parent *tidev1.Stage) (ctrl.Result, error) {
	for range 10 {
		result, err := reconcileSuppliedOnce(work, writer, parent)
		if err != nil {
			var status *apierrors.StatusError
			if !apierrors.IsConflict(err) || !errors.As(err, &status) || status.ErrStatus.Details == nil || status.ErrStatus.Details.Kind != "leases" {
				return result, err
			}
		} else if result.RequeueAfter != time.Second {
			return result, nil
		}
		select {
		case <-work.Done():
			return ctrl.Result{}, work.Err()
		case <-time.After(time.Second):
		}
	}
	return ctrl.Result{}, stage.ErrAdmissionLeaseBusy
}

// Pause the first controller at an actual child Create. The other controller
// must yield its lease attempt, then count the first batch on the next pass.
type pausedChildCreate struct {
	client.Client
	started chan struct{}
	release chan struct{}
}

func (w *pausedChildCreate) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	switch obj.(type) {
	case *tidev1.Stage, *tidev1.Task:
		select {
		case <-w.started:
		default:
			close(w.started)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-w.release:
			}
		}
	}
	return w.Client.Create(ctx, obj, opts...)
}

var _ = DescribeTable("Concurrent Stage admission", Label("envtest", "stage-topology"),
	func(name string, limits *tidev1.StageLimits, reason, rejection string) {
		project := topologyProject(name, limits)
		repo, save := stageHistory(stageRepositoryPath(project), project)
		const goal = "Deliver both results"
		var plan *tidev1.StagePlanBinding
		if limits.MaxActiveStages != nil {
			children := &stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
				{ChildKey: "work", Spec: &stage.StageProposal{Title: "Work", Goal: "Prepare one result"}},
			}}
			plan = suppliedPlan(save, goal, children)
		} else {
			plan = suppliedTaskPlan(save, goal)
		}
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
			{ChildKey: "left", Spec: &stage.StageProposal{Title: "Left", Goal: goal, Plan: plan}},
			{ChildKey: "right", Spec: &stage.StageProposal{Title: "Right", Goal: goal, Plan: plan}},
		}})
		bindTopologyRoots(project, roots)
		Expect(admitTopologyRoots(repo, project, "roots", nil)).To(Succeed())
		awaitRootObservation(project)
		parents := projectRoots(project)
		Expect(parents).To(HaveLen(2))
		work, cancel := context.WithCancel(ctx)
		defer cancel()
		w := &pausedChildCreate{Client: k8sClient, started: make(chan struct{}), release: make(chan struct{})}
		done := make(chan error, 1)
		go func() {
			defer GinkgoRecover()
			err := reconcileSuppliedAfterContention(work, w, &parents[0])
			done <- err
		}()
		select {
		case <-w.started:
		case err := <-done:
			Fail("first controller returned before child creation: " + fmt.Sprint(err))
		case <-time.After(15 * time.Second):
			Fail("first controller did not reach child creation")
		}
		result, err := reconcileSuppliedOnce(ctx, k8sClient, &parents[1])
		close(w.release)
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(Equal(time.Second))
		Eventually(done, "20s").Should(Receive(BeNil()))
		// An exhausted Project bound parks the losing batch: a requeue with no
		// error, published as Waiting, never controller-runtime's error backoff.
		result, err = reconcileSuppliedPastContention(ctx, k8sClient, &parents[1])
		Expect(err).NotTo(HaveOccurred())
		Expect(result.RequeueAfter).To(BeNumerically(">", time.Second))
		for i := range parents {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(&parents[i]), &parents[i])).To(Succeed())
		}
		waiting := meta.FindStatusCondition(parents[1].Status.Conditions, "Waiting")
		Expect(waiting).NotTo(BeNil())
		Expect(waiting.Status).To(Equal(metav1.ConditionTrue))
		Expect(waiting.Reason).To(Equal(reason))
		Expect(waiting.Message).To(ContainSubstring(rejection))
		Expect(parents[0].Status.AdmittedRevision).NotTo(BeNil())
		Expect(parents[1].Status.AdmittedRevision).To(BeNil())
		Expect(parents[1].Status.PendingRevision).NotTo(BeNil())
		verifyOnlySelectedBatch(repo, project, &parents[0])
	},
	Entry("one remaining Stage slot", "stage-cap", &tidev1.StageLimits{MaxActiveStages: new(int32(3))}, "ProjectCapacityExceeded", "Stages 4/3"),
	Entry("two remaining Task slots", "task-cap", &tidev1.StageLimits{MaxActiveTasks: new(int32(2))}, "ProjectCapacityExceeded", "Tasks 4/2"),
	Entry("one expanded execution edge", "edge-cap", &tidev1.StageLimits{MaxExpandedEdges: new(int32(1))}, "ProjectGraphEdgeLimitExceeded", "expanded Project dependency graph exceeds"),
)

var _ = Describe("Stage approval", Label("envtest", "stage-approval"), func() {
	It("lists ambiguous candidates and authorizes only the reviewed Stage snapshot", func() {
		project := topologyProject("approval-snapshots", nil)
		repo, save := stageHistory(stageRepositoryPath(project), project)
		const goal = "Review the scoped proposal"
		policy := &tidev1.StagePolicy{Approval: &tidev1.StageApprovalPolicy{Mode: new("required")}}
		children := &stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
			{ChildKey: "work", Spec: &stage.StageProposal{Title: "Work", Goal: "Perform the reviewed work"}},
		}}
		plan := suppliedPlan(save, goal, children, stage.PolicyLayer{Policy: policy})
		// The replacement keeps the approval policy and changes the reviewed work.
		revised := &stage.StageProposal{Title: "First", Goal: "Review the revised proposal", Policy: policy}
		revised.Plan = suppliedPlan(save, revised.Goal, &stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
			{ChildKey: "work", Spec: &stage.StageProposal{Title: "Work", Goal: "Perform the revised work"}},
		}}, stage.PolicyLayer{Policy: policy})
		revised.Plan.Revision = 2
		replacement := save("revised.json", revised)
		// Identical digests must never make the two branches interchangeable.
		roots := save("roots.json", stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
			{ChildKey: "first", Spec: &stage.StageProposal{Title: "First", Goal: goal, Policy: policy, Plan: plan}},
			{ChildKey: "second", Spec: &stage.StageProposal{Title: "Second", Goal: goal, Policy: policy, Plan: plan}},
		}})
		bindTopologyRoots(project, roots)
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(project.Status.Git.BranchName), plumbing.NewHash(project.Status.Git.BaseSHA)))).To(Succeed())
		Expect(admitTopologyRoots(repo, project, "review", nil)).To(Succeed())
		awaitRootObservation(project)
		parents := projectRoots(project)
		Expect(parents).To(HaveLen(2))
		for i := range parents {
			parent := &parents[i]
			Expect(reconcileSuppliedAfterContention(ctx, k8sClient, parent)).To(Succeed())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), parent)).To(Succeed())
			Expect(parent.Status.PendingRevision).NotTo(BeNil())
			Expect(parent.Status.AdmittedRevision).To(BeNil())
			Expect(parent.Status.Approval).To(BeNil())
			Expect(parent.Status.Conditions).To(ContainElement(HaveField("Reason", "ApprovalRequired")))
		}
		output, err := runStageCLI("approve", project.Name)
		Expect(err).To(HaveOccurred())
		for i := range parents {
			parent := &parents[i]
			Expect(string(output)).To(ContainSubstring("stage/" + parent.Name))
			Expect(string(output)).To(ContainSubstring(string(parent.UID)))
		}
		selected, other := &parents[0], &parents[1]
		approve := func(uid, generation, revision, digest string) ([]byte, error) {
			return runStageCLI("approve", "stage/"+selected.Name, "--actor", "reviewer", "--expected-uid", uid,
				"--project-uid", string(project.UID), "--generation", generation, "--revision", revision, "--digest", digest)
		}
		uid := string(selected.UID)
		oldGeneration := fmt.Sprint(selected.Generation)
		selected.Spec.Title = "Updated display title"
		Expect(k8sClient.Update(ctx, selected)).To(Succeed())
		version, generation := selected.ResourceVersion, fmt.Sprint(selected.Generation)
		Expect(generation).NotTo(Equal(oldGeneration))
		for _, bad := range []struct{ uid, generation, revision, digest, reason string }{
			{string(other.UID), generation, "1", plan.Digest, "snapshot or Project identity changed"},
			{uid, oldGeneration, "1", plan.Digest, "snapshot or Project identity changed"},
			{uid, generation, "2", plan.Digest, "no matching pending revision"},
			{uid, generation, "1", selected.Spec.ParentAdmission.PlanDigest, "no matching pending revision"},
		} {
			output, err = approve(bad.uid, bad.generation, bad.revision, bad.digest)
			Expect(err).To(HaveOccurred())
			Expect(string(output)).To(ContainSubstring(bad.reason))
		}
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(selected), selected)).To(Succeed())
		Expect(selected.ResourceVersion).To(Equal(version))
		Expect(selected.Status.Approval).To(BeNil())
		// A status write after inspection moves the resourceVersion, not the
		// reviewed spec or pending revision; it must not refuse the decision.
		meta.SetStatusCondition(&selected.Status.Conditions, metav1.Condition{Type: "OperatorInspected",
			Status: metav1.ConditionTrue, Reason: "StatusChurn", Message: "status moved after inspection"})
		Expect(k8sClient.Status().Update(ctx, selected)).To(Succeed())
		Expect(selected.ResourceVersion).NotTo(Equal(version))
		Expect(fmt.Sprint(selected.Generation)).To(Equal(generation))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		held := readInventory(project)
		Expect(held.Stages).To(HaveLen(2))
		Expect(held.Tasks).To(BeEmpty())
		output, err = approve(uid, generation, "1", plan.Digest)
		Expect(err).NotTo(HaveOccurred(), string(output))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(selected), selected)).To(Succeed())
		Expect(stage.ApprovalMatches(selected, selected.Status.PendingRevision.EffectivePolicyDigest)).To(BeTrue())
		approved := selected.Status.Approval.DeepCopy()
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, selected)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(selected), selected)).To(Succeed())
		Expect(selected.Status.Approval).To(Equal(approved))
		Expect(selected.Status.AdmittedRevision).NotTo(BeNil())
		Expect(selected.Status.AdmittedRevision.Key).To(Equal(approved.Key))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(other), other)).To(Succeed())
		Expect(other.Status.Approval).To(BeNil())
		Expect(other.Status.AdmittedRevision).To(BeNil())
		verifyOnlySelectedBatch(repo, project, selected)

		By("publishing a material second revision under the first approval")
		first := selected.Status.AdmittedRevision.DeepCopy()
		raw, err := json.Marshal(replacement)
		Expect(err).NotTo(HaveOccurred())
		output, err = runStageCLI("rescope", "stage/"+selected.Name, "--expected-uid", uid, "--project-uid", string(project.UID), "--generation", fmt.Sprint(selected.Generation),
			"--revision", "1", "--digest", plan.Digest, "--to-revision", "2", "--request-id", "revise-first", "--mode", "drain", "--reason", "change the reviewed work", "--replacement", string(raw), "--force")
		Expect(err).NotTo(HaveOccurred(), string(output))
		advance := func(reached func() bool) {
			GinkgoHelper()
			Eventually(func() (bool, error) {
				if err := reconcileSuppliedAfterContention(ctx, k8sClient, selected); err != nil {
					return false, StopTrying("second revision failed").Wrap(err)
				}
				return reached(), k8sClient.Get(ctx, client.ObjectKeyFromObject(selected), selected)
			}, "60s", "200ms").Should(BeTrue())
		}
		advance(func() bool {
			ready := meta.FindStatusCondition(selected.Status.Conditions, "Ready")
			return selected.Status.PendingRevision != nil && selected.Status.PendingRevision.Key.Revision == 2 && ready != nil && ready.Reason == "ApprovalRequired"
		})
		Expect(selected.Status.AdmittedRevision).To(BeNil())
		Expect(selected.Status.Approval).To(Equal(approved), "the first decision remains recorded")
		Expect(stage.ApprovalMatches(selected, selected.Status.PendingRevision.EffectivePolicyDigest)).To(BeFalse())
		version, generation = selected.ResourceVersion, fmt.Sprint(selected.Generation)

		output, err = runStageCLI("approve", project.Name)
		Expect(err).To(HaveOccurred())
		Expect(string(output)).To(ContainSubstring("stage/" + selected.Name + " revision 2"))
		Expect(string(output)).To(ContainSubstring("stage/" + other.Name + " revision 1"))
		for _, stale := range []struct{ revision, digest string }{{"1", plan.Digest}, {"2", plan.Digest}, {"1", revised.Plan.Digest}} {
			output, err = approve(uid, generation, stale.revision, stale.digest)
			Expect(err).To(HaveOccurred())
			Expect(string(output)).To(ContainSubstring("no matching pending revision"))
		}
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, selected)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(selected), selected)).To(Succeed())
		Expect(selected.ResourceVersion).To(Equal(version), "stale decisions must leave revision two held")
		members := readInventory(project)
		Expect(members.Stages).To(HaveLen(3), "held revision two created a child")

		output, err = approve(uid, generation, "2", revised.Plan.Digest)
		Expect(err).NotTo(HaveOccurred(), string(output))
		advance(func() bool { return selected.Status.Rescope != nil && selected.Status.Rescope.State == "Complete" })
		Expect(selected.Status.AdmittedRevision.Key).To(Equal(tidev1.StageRevisionKey{Revision: 2, PlanDigest: revised.Plan.Digest}))
		Expect(selected.Status.Approval.Key).To(Equal(selected.Status.AdmittedRevision.Key))
		Expect(selected.Status.Approval.ArtifactHash).To(Equal(revised.Plan.Artifact.SHA256))
		Expect(selected.Status.Superseded).To(HaveLen(1))
		Expect(selected.Status.Superseded[0].Admission).To(Equal(*first))
		_, _, err = stage.VerifyStageMaterialization(ctx, k8sClient, repo, selected)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(other), other)).To(Succeed())
		Expect(other.Status.Approval).To(BeNil())
		Expect(other.Status.AdmittedRevision).To(BeNil())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
		Expect(project.Status.Budget.CostSpentCents).To(BeZero())
	})
})

// readInventory reads again when the running manager writes the Project during
// the read: a declared one-second hold, not a failure. Any other error fails at once.
func readInventory(project *tidev1.Project) *stage.ProjectInventory {
	GinkgoHelper()
	expected := project.DeepCopy()
	var inventory *stage.ProjectInventory
	Eventually(func() (err error) {
		inventory, err = stage.ReadProjectInventory(ctx, k8sClient, expected)
		if err != nil && !errors.Is(err, stage.ErrObservationChanged) {
			return StopTrying("read the Project inventory").Wrap(err)
		}
		expected.ResourceVersion = ""
		return err
	}, "10s").Should(Succeed())
	return inventory
}

func verifyOnlySelectedBatch(repo *gogit.Repository, project *tidev1.Project, selected *tidev1.Stage) {
	GinkgoHelper()
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(BeZero())
	inventory := readInventory(project)
	if selected.Spec.Plan.ChildMode == "stages" {
		Expect(inventory.Stages).To(HaveLen(3))
		Expect(inventory.Tasks).To(BeEmpty())
		found := false
		for i := range inventory.Stages {
			child := &inventory.Stages[i]
			if child.Spec.ParentRef.Kind == "Stage" {
				Expect(found).To(BeFalse())
				found = true
				Expect(child.Spec.ParentRef.UID).To(Equal(string(selected.UID)))
				Expect(stage.VerifyContainingAdmission(ctx, k8sClient, repo, child)).To(Succeed())
			}
		}
		Expect(found).To(BeTrue())
	} else {
		Expect(inventory.Stages).To(HaveLen(2))
		Expect(inventory.Tasks).To(HaveLen(2))
		for i := range inventory.Tasks {
			task := &inventory.Tasks[i]
			Expect(task.Spec.StageRef.UID).To(Equal(string(selected.UID)))
			Expect(stage.VerifyTaskContainingAdmission(ctx, k8sClient, repo, task)).To(Succeed())
		}
	}
	var jobs batchv1.JobList
	Expect(k8sClient.List(ctx, &jobs, client.InNamespace(project.Namespace))).To(Succeed())
	Expect(jobs.Items).To(BeEmpty())
}
