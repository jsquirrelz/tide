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
	"errors"
	"fmt"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The Project base exists before the API assigns sibling UIDs. A later
// reviewed join proposal must name those exact UIDs and their revisions.
var _ = Describe("Stage join revalidation", Label("envtest", "stage-join-rescope"), func() {
	It("requires a reviewed change to the join before adopting a replacement branch", func() {
		p := topologyProject("join-revalidation", nil)
		repo, save := stageHistory(stageRepositoryPath(p), p)
		stages := map[string]*tidev1.Stage{}
		proposals := map[string]*stage.StageProposal{}
		tasks := map[string]*stage.ChildManifest[stage.TaskProposal]{}
		batch := stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages"}
		for _, key := range []string{"left", "right", "join"} {
			goal := "Prepare " + key
			prompt := save(key+".json", goal)
			file := key + ".txt"
			task := &stage.TaskProposal{PromptPath: prompt.Path, FilesTouched: []string{file}, DeclaredOutputPaths: []string{file}, Verification: tidev1.VerificationSpec{Commands: []string{"test -s " + file}}}
			tasks[key] = &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stage.ManifestChild[stage.TaskProposal]{{ChildKey: "write", Spec: task}}}
			proposals[key] = &stage.StageProposal{Title: key, Goal: goal, Plan: suppliedPlan(save, goal, tasks[key])}
			batch.Children = append(batch.Children, stage.ManifestChild[stage.StageProposal]{ChildKey: key, Spec: proposals[key]})
		}
		bindTopologyRoots(p, save("roots.json", batch))
		publish := func(commit string) {
			Expect(repo.Storer.SetReference(plumbing.NewHashReference(plumbing.NewBranchReferenceName(p.Status.Git.BranchName), plumbing.NewHash(commit)))).To(Succeed())
		}
		publish(p.Status.Git.BaseSHA)
		Expect(admitTopologyRoots(repo, p, "join-revalidation", nil)).To(Succeed())
		awaitRootObservation(p)
		refresh := func(s *tidev1.Stage) {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(s), s)).To(Succeed())
		}
		for _, s := range projectRoots(p) {
			scope := s.DeepCopy()
			Expect(reconcileSuppliedAfterContention(ctx, k8sClient, scope)).To(Succeed())
			refresh(scope)
			Expect(scope.Status.AdmittedRevision).NotTo(BeNil())
			stages[scope.Spec.ParentAdmission.ChildKey] = scope
		}
		Expect(stages).To(HaveLen(3))
		left, right, join := stages["left"], stages["right"], stages["join"]
		pin := func(s *tidev1.Stage) tidev1.StagePrerequisite {
			return tidev1.StagePrerequisite{Target: tidev1.ScopeRef{Kind: "Stage", Name: s.Name, UID: string(s.UID)}, Revision: s.Spec.Plan.Revision, Evidence: "accepted"}
		}
		replacement := func(key string, deps ...tidev1.StagePrerequisite) tidev1.StageArtifactRef {
			current := stages[key]
			proposal := *proposals[key]
			proposal.Plan = proposal.Plan.DeepCopy()
			proposal.Plan.Revision = current.Spec.Plan.Revision + 1
			proposal.Goal = fmt.Sprintf("%s revision %d", key, proposal.Plan.Revision)
			for _, dep := range deps {
				proposal.ExecutionDependencies = append(proposal.ExecutionDependencies, stage.ProposalPrerequisite{Target: &dep.Target, Revision: dep.Revision, Evidence: dep.Evidence})
			}
			scope := &tidev1.Stage{Spec: tidev1.StageSpec{Goal: proposal.Goal, Plan: proposal.Plan, ExecutionDependencies: deps}}
			var err error
			proposal.Plan.Digest, err = stage.ManifestPlanDigest(scope, tasks[key], stage.ResolvePolicy())
			Expect(err).NotTo(HaveOccurred())
			return save("review-"+key+".json", proposal)
		}
		request := func(s *tidev1.Stage, ref tidev1.StageArtifactRef, flag string) (string, error) {
			refresh(s)
			raw, err := json.Marshal(ref)
			Expect(err).NotTo(HaveOccurred())
			plan := s.Spec.Plan
			out, err := runStageCLI("rescope", "stage/"+s.Name, "--expected-uid", string(s.UID), "--project-uid", string(p.UID), "--resource-version", s.ResourceVersion, "--revision", fmt.Sprint(plan.Revision), "--digest", plan.Digest, "--to-revision", fmt.Sprint(plan.Revision+1), "--request-id", fmt.Sprintf("review-%s-%d", s.Spec.ParentAdmission.ChildKey, plan.Revision), "--mode", "drain", "--reason", "review updated dependency pins", "--replacement", string(raw), flag)
			return string(out), err
		}
		apply := func(s *tidev1.Stage, ref tidev1.StageArtifactRef) {
			GinkgoHelper()
			original := s.Status.AdmittedRevision.DeepCopy()
			publish(ref.Commit)
			output, err := request(s, ref, "--force")
			Expect(err).NotTo(HaveOccurred(), output)
			Eventually(func() (bool, error) {
				// Recreate the reconciler after every durable write.
				if _, err := reconcileSuppliedOnce(ctx, k8sClient, s); err != nil {
					return false, StopTrying("replacement failed").Wrap(err)
				}
				refresh(s)
				return s.Status.Rescope != nil && s.Status.Rescope.State == "Complete" && s.Status.AdmittedRevision != nil && s.Status.AdmittedRevision.Key.Revision == original.Key.Revision+1, nil
			}, "60s", "200ms").Should(BeTrue())
			Expect(s.Status.Superseded[len(s.Status.Superseded)-1].Admission).To(Equal(*original))
		}
		pending := func() error {
			for _, task := range projectTasks(join) {
				if task.Spec.StageRef.Name != join.Name || task.Spec.StageRef.Revision != join.Spec.Plan.Revision {
					continue
				}
				Expect(task.Status.StageExecution).To(BeNil())
				chain, err := stage.ReadTaskAncestry(ctx, k8sClient, &task)
				Expect(err).NotTo(HaveOccurred())
				return stage.CheckPendingStagePrerequisites(ctx, k8sClient, &task, chain)
			}
			return fmt.Errorf("join task missing")
		}
		oldLeft := pin(left)
		first := replacement("join", oldLeft, pin(right))
		output, err := request(join, first, "--dry-run")
		Expect(err).To(HaveOccurred(), output)
		apply(join, first)
		Expect(errors.Is(pending(), stage.ErrStageAcceptancePending)).To(BeTrue())
		apply(left, replacement("left"))
		Expect(errors.Is(pending(), stage.ErrPrerequisiteRevisionChanged)).To(BeTrue())
		stale := replacement("join", oldLeft, pin(right))
		publish(stale.Commit)
		output, err = request(join, stale, "--force")
		Expect(err).To(HaveOccurred(), output)
		Expect(output).To(ContainSubstring("PrerequisiteRevisionChanged"))
		refresh(join)
		Expect(join.Spec.Plan.Revision).To(Equal(int64(2)))
		apply(join, replacement("join", pin(left), pin(right)))
		Expect(join.Spec.ExecutionDependencies).To(ConsistOf(pin(left), pin(right)))
		Expect(errors.Is(pending(), stage.ErrStageAcceptancePending)).To(BeTrue())
		Expect(join.Status.Superseded).To(HaveLen(2))
		Expect(right.Spec.Plan.Revision).To(Equal(int64(1)))
	})
})
