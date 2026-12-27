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
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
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

// Both workers have durable reservations before the operator changes the
// left branch. A separate Stage pins both accepted work and planning evidence.
var _ = Describe("Stage rescope", Label("envtest", "stage-rescope"), func() {
	DescribeTable("replaces one running branch while preserving its sibling and blocking a pinned join", func(mode string) {
		p := topologyProject("revise-left-"+mode, nil)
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
		branch := func(key string) *stage.StageProposal {
			goal := "Produce " + key
			prompt := save(key+".json", goal)
			file := key + ".txt"
			task := &stage.TaskProposal{PromptPath: prompt.Path, FilesTouched: []string{file}, DeclaredOutputPaths: []string{file}, Verification: tidev1.VerificationSpec{Commands: []string{"test -s " + file}}}
			plan := suppliedPlan(save, goal, &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stage.ManifestChild[stage.TaskProposal]{{ChildKey: "write", Spec: task}}})
			return &stage.StageProposal{Title: key, Goal: goal, Plan: plan}
		}
		replacement := branch("revised")
		replacement.Plan.Revision = 2
		ref := save("replacement.json", replacement)
		// Valid Git and digest bindings cannot legitimize an accidental empty batch.
		empty := &stage.StageProposal{Title: "empty", Goal: "no declared work"}
		empty.Plan = suppliedPlan(save, empty.Goal, &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stage.ManifestChild[stage.TaskProposal]{}})
		empty.Plan.Revision = 2
		emptyRef := save("empty.json", empty)
		join := &stage.StageProposal{Title: "Join", Goal: "Combine both branches", PlanningPrerequisites: []stage.ProposalPrerequisite{{ChildKey: "left", Evidence: "plan"}}, ExecutionDependencies: []stage.ProposalPrerequisite{{ChildKey: "left", Evidence: "accepted"}, {ChildKey: "right", Evidence: "accepted"}}}
		batch := &stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{
			{ChildKey: "left", Spec: branch("left")}, {ChildKey: "right", Spec: branch("right")}, {ChildKey: "join", Spec: join},
		}}
		if mode == "drain" {
			const goal = "Deliver and combine the branches"
			parent := &stage.StageProposal{Title: "All", Goal: goal, Plan: suppliedPlan(save, goal, batch)}
			batch = &stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{{ChildKey: "all", Spec: parent}}}
		}
		roots := save("roots.json", batch)
		bindTopologyRoots(p, roots)
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(p.Status.Git.BranchName), plumbing.NewHash(p.Status.Git.BaseSHA)))).To(Succeed())
		Expect(admitTopologyRoots(repo, p, "rescope-fixture", nil)).To(Succeed())
		awaitRootObservation(p)
		stages := map[string]*tidev1.Stage{}
		var containing *tidev1.Stage
		members := projectRoots(p)
		if mode == "drain" {
			Expect(members).To(HaveLen(1))
			containing = members[0].DeepCopy()
			Expect(reconcileSuppliedAfterContention(ctx, k8sClient, containing)).To(Succeed())
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(containing), containing)).To(Succeed())
			Expect(containing.Status.AdmittedRevision).NotTo(BeNil())
			var children tidev1.StageList
			Expect(k8sClient.List(ctx, &children, client.InNamespace(p.Namespace))).To(Succeed())
			members = nil
			for _, child := range children.Items {
				if child.Spec.ParentRef.UID == string(containing.UID) {
					members = append(members, child)
				}
			}
		}
		for _, member := range members {
			stages[member.Spec.ParentAdmission.ChildKey] = member.DeepCopy()
		}
		Expect(stages).To(HaveLen(3))
		left, right, consumer := stages["left"], stages["right"], stages["join"]
		refresh := func(obj client.Object) {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj)).To(Succeed())
		}
		for _, scope := range []*tidev1.Stage{left, right} {
			Expect(reconcileSuppliedAfterContention(ctx, k8sClient, scope)).To(Succeed())
			refresh(scope)
			Expect(scope.Status.AdmittedRevision).NotTo(BeNil())
		}
		prior := left.DeepCopy()
		pinned := consumer.DeepCopy()
		Expect(pinned.Spec.PlanningPrerequisites).To(HaveLen(1))
		Expect(pinned.Spec.PlanningPrerequisites[0].Target.UID).To(Equal(string(left.UID)))
		request := func(digest string, artifact tidev1.StageArtifactRef, flag string) (string, error) {
			raw, err := json.Marshal(artifact)
			Expect(err).NotTo(HaveOccurred())
			output, err := runStageCLI("rescope", "stage/"+prior.Name, "--expected-uid", string(prior.UID), "--project-uid", string(p.UID), "--generation", fmt.Sprint(prior.Generation), "--revision", fmt.Sprint(prior.Spec.Plan.Revision), "--digest", digest, "--to-revision", "2", "--request-id", "replace-left", "--mode", mode, "--reason", "replace left only", "--replacement", string(raw), flag)
			return string(output), err
		}
		digest := prior.Spec.Plan.Digest
		output, err := request(digest, ref, "--dry-run")
		Expect(err).NotTo(HaveOccurred(), output)
		Expect(output).To(ContainSubstring(consumer.Name + " has no plan yet and plans from the new revision"))
		_, err = request(strings.Repeat("b", 64), ref, "--force")
		Expect(err).To(HaveOccurred())
		bad := ref
		bad.SHA256 = strings.Repeat("c", 64)
		_, err = request(digest, bad, "--force")
		Expect(err).To(HaveOccurred())
		refresh(left)
		Expect(left.Spec).To(Equal(prior.Spec))
		start := capacityRuntime(p)
		r := start()
		DeferCleanup(func() {
			var jobs batchv1.JobList
			Expect(k8sClient.List(ctx, &jobs, client.InNamespace(p.Namespace), client.MatchingLabels{"tideproject.k8s/project-uid": string(p.UID)})).To(Succeed())
			for _, job := range jobs.Items {
				Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, &job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
			}
		})
		byStage := map[string]*tidev1.Task{}
		for _, task := range projectTasks(left) {
			byStage[task.Spec.StageRef.Name] = task.DeepCopy()
		}
		Expect(byStage).To(HaveLen(2))
		old, sibling := byStage[left.Name], byStage[right.Name]
		for _, task := range []*tidev1.Task{old, sibling} {
			Eventually(func() (bool, error) {
				_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
				if err != nil {
					return false, StopTrying("dispatch failed").Wrap(err)
				}
				refresh(task)
				return task.Status.StageExecution != nil && task.Status.StageExecution.JobUID != "", nil
			}, "60s", "200ms").Should(BeTrue())
		}
		refresh(left)
		prior = left.DeepCopy()
		output, err = request(digest, emptyRef, "--force")
		Expect(err).To(HaveOccurred(), output)
		Expect(output).To(ContainSubstring("no-work"))
		refresh(left)
		Expect(left.ResourceVersion).To(Equal(prior.ResourceVersion))
		Expect(stage.VerifyTaskExecutionHolds(ctx, k8sClient, old)).To(Succeed())
		output, err = request(digest, ref, "--force")
		Expect(err).NotTo(HaveOccurred(), output)
		refresh(left)
		Expect(left.Spec.Rescope).NotTo(BeNil())
		requestVersion := left.ResourceVersion
		output, err = request(digest, ref, "--force")
		Expect(err).NotTo(HaveOccurred(), output)
		refresh(left)
		Expect(left.ResourceVersion).To(Equal(requestVersion))
		altered := left.DeepCopy()
		altered.Spec.Rescope.Reason = "replace with different input"
		Expect(k8sClient.Update(ctx, altered)).To(HaveOccurred())
		Expect(stage.VerifyTaskExecutionHolds(ctx, k8sClient, old)).To(MatchError(ContainSubstring("PrerequisiteRevisionChanged")))
		Expect(stage.VerifyTaskExecutionHolds(ctx, k8sClient, sibling)).To(Succeed())
		oldUID, oldJob := old.UID, old.Status.StageExecution.DeepCopy()
		live := sibling.Status.StageExecution.DeepCopy()
		sr := controller.StageReconciler{Client: k8sClient, APIReader: k8sClient, WorkspaceRoot: stageWorkspaceRoot, StageAdmissionEnabled: true, Deps: controller.PlannerReconcilerDeps{Reservations: r.Deps.Reservations}}
		if mode == "drain" {
			Eventually(func() (bool, error) {
				if _, err := sr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(left)}); err != nil {
					return false, StopTrying("drain failed").Wrap(err)
				}
				refresh(left)
				return left.Status.Rescope != nil && left.Status.Rescope.State == "Draining", nil
			}, "30s", "200ms").Should(BeTrue())
			var active batchv1.Job
			Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: oldJob.JobName}, &active)).To(Succeed())
			Expect(active.DeletionTimestamp).To(BeNil())
			Expect(string(active.UID)).To(Equal(oldJob.JobUID))
			Expect(left.Status.AdmittedRevision).To(Equal(prior.Status.AdmittedRevision))
			Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(500)))
			// Independently lose the Job during drain. Recovery must account for
			// the outstanding obligation before the replacement can be admitted.
			Expect(k8sClient.Delete(ctx, &active, client.Preconditions{UID: &active.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
		}
		Eventually(func() (bool, error) {
			if _, err := sr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(left)}); err != nil {
				return false, StopTrying("rescope failed").Wrap(err)
			}
			refresh(old)
			if !old.Status.StageExecution.Settled {
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(old)}); err != nil {
					return false, StopTrying("settlement failed").Wrap(err)
				}
			}
			refresh(left)
			return left.Status.AdmittedRevision != nil && left.Status.AdmittedRevision.Key.Revision == 2 && left.Status.Rescope != nil && left.Status.Rescope.State == "Complete", nil
		}, "60s", "200ms").Should(BeTrue())
		Expect(left.Status.Rescope.CompletedAt).NotTo(BeNil())
		Expect(left.Status.Superseded).To(HaveLen(1))
		Expect(left.Status.Superseded[0].Admission).To(Equal(*prior.Status.AdmittedRevision))
		Expect(left.Status.Superseded[0].Request).To(Equal(*left.Spec.Rescope))
		Expect(left.UID).To(Equal(prior.UID))
		Expect(left.Spec.Goal).To(Equal(replacement.Goal))
		Expect(left.Status.AdmittedRevision.Key.PlanDigest).To(Equal(replacement.Plan.Digest))
		refresh(old)
		Expect(old.UID).To(Equal(oldUID))
		Expect(old.Status.StageExecution.ID).To(Equal(oldJob.ID))
		Expect(old.Status.StageExecution.Settled).To(BeTrue())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: oldJob.JobName}, &batchv1.Job{}))).To(BeTrue())
		Expect(stage.VerifyTaskContainingAdmission(ctx, k8sClient, repo, old)).To(HaveOccurred())
		_, err = stage.ReadGitManifest(ctx, repo, prior.Spec.Plan.ChildrenManifest, nil)
		Expect(err).NotTo(HaveOccurred())
		var next *tidev1.Task
		for _, task := range projectTasks(left) {
			if task.Spec.StageRef.Name == left.Name && task.Spec.StageRef.Revision == 2 {
				next = task.DeepCopy()
			}
		}
		Expect(next).NotTo(BeNil())
		Expect(next.UID).NotTo(Equal(oldUID))
		Expect(stage.VerifyTaskContainingAdmission(ctx, k8sClient, repo, next)).To(Succeed())
		refresh(sibling)
		Expect(sibling.Status.StageExecution).To(Equal(live))
		var job batchv1.Job
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: live.JobName}, &job)).To(Succeed())
		Expect(string(job.UID)).To(Equal(live.JobUID))
		Expect(job.DeletionTimestamp).To(BeNil())
		Expect(job.Spec.Suspend).To(HaveValue(BeFalse()))
		Expect(stage.VerifyTaskContainingAdmission(ctx, k8sClient, repo, sibling)).To(Succeed())
		// The join was never planned, so its pins follow left to the new revision
		// and it plans from that. Only the installed webhook can admit the move.
		Eventually(func() (string, error) {
			_, err := sr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(consumer)})
			if err != nil {
				return "", StopTrying("join failed").Wrap(err)
			}
			refresh(consumer)
			if c := meta.FindStatusCondition(consumer.Status.Conditions, "PlannerIntentReady"); c != nil {
				return c.Reason, nil
			}
			return "", nil
		}, "20s", "200ms").Should(Equal("PlannerIntentRecorded"))
		moved := pinned.Spec.DeepCopy()
		for _, pins := range [][]tidev1.StagePrerequisite{moved.PlanningPrerequisites, moved.ExecutionDependencies} {
			for i := range pins {
				if pins[i].Target.UID == string(left.UID) {
					pins[i].Revision = 2
				}
			}
		}
		Expect(consumer.Spec.PlanningPrerequisites).To(ConsistOf(moved.PlanningPrerequisites))
		Expect(consumer.Spec.ExecutionDependencies).To(ConsistOf(moved.ExecutionDependencies))
		planned, err := stage.ReadPlannerExecutionInput(ctx, repo, consumer)
		Expect(err).NotTo(HaveOccurred())
		Expect(planned.Scope.PlanningPrerequisites).To(Equal(consumer.Spec.PlanningPrerequisites))
		for _, forged := range []func(*tidev1.Stage){
			func(s *tidev1.Stage) { s.Spec.PlanningPrerequisites[0].Revision = 1 },
			func(s *tidev1.Stage) { s.Spec.PlanningPrerequisites = nil },
			func(s *tidev1.Stage) { s.Spec.ExecutionDependencies = s.Spec.ExecutionDependencies[:1] },
		} {
			changed := consumer.DeepCopy()
			forged(changed)
			Expect(k8sClient.Update(ctx, changed)).To(MatchError(ContainSubstring("prerequisites move only")))
		}
		Expect(consumer.Status.AdmittedRevision).To(BeNil())
		Expect(r.Deps.Reservations.TotalReservedForProject(p)).To(Equal(int64(250)))
		refresh(p)
		Expect(p.Status.Budget.CostSpentCents).To(Equal(int64(250)))
		Expect(p.Status.Budget.PendingUsage).To(BeNil())
		if containing != nil {
			original := containing.Status.AdmittedRevision.DeepCopy()
			refresh(containing)
			Expect(containing.Status.AdmittedRevision).To(Equal(original))
			seal, members, err := stage.VerifyStageMaterialization(ctx, k8sClient, repo, containing)
			Expect(err).NotTo(HaveOccurred())
			Expect(seal).To(Equal(original.Seal))
			Expect(members).To(HaveLen(3))
			for _, member := range members {
				if member.Binding.ChildKey == "left" {
					Expect(member.Binding.Scope.UID).To(Equal(string(left.UID)))
					Expect(member.Binding.Revision).To(Equal(int64(2)))
				} else {
					Expect(member.Binding.Revision).To(Equal(int64(1)))
				}
			}
		}
	}, Entry("culls the selected Job", "cull"), Entry("waits for the admitted Job to finish or disappear", Label("heavy"), "drain"))
})
