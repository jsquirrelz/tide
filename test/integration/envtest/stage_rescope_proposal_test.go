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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	pkggit "github.com/jsquirrelz/tide/pkg/git"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The operator authors the replacement on a branch of the Project remote.
// The manager retains it by reference and never moves the integration branch.
var _ = Describe("Stage rescope proposal retention", Label("envtest", "stage-rescope-proposal"), func() {
	It("replaces a revision from a retained remote branch without moving the integration branch", Label("heavy"), func() {
		p := topologyProject("retained-proposal", nil)
		repo, save := stageHistory(stageRepositoryPath(p), p)
		goal := "Prepare left"
		prompt := save("left.json", goal)
		task := &stage.TaskProposal{PromptPath: prompt.Path, FilesTouched: []string{"left.txt"}, DeclaredOutputPaths: []string{"left.txt"}, Verification: tidev1.VerificationSpec{Commands: []string{"test -s left.txt"}}}
		tasks := &stage.ChildManifest[stage.TaskProposal]{ManifestVersion: 1, ChildMode: "tasks", Children: []stage.ManifestChild[stage.TaskProposal]{{ChildKey: "write", Spec: task}}}
		original := &stage.StageProposal{Title: "left", Goal: goal, Plan: suppliedPlan(save, goal, tasks)}
		bindTopologyRoots(p, save("roots.json", stage.ChildManifest[stage.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stage.ManifestChild[stage.StageProposal]{{ChildKey: "left", Spec: original}}}))
		integration := plumbing.NewBranchReferenceName(p.Status.Git.BranchName)
		Expect(repo.Storer.SetReference(plumbing.NewHashReference(integration, plumbing.NewHash(p.Status.Git.BaseSHA)))).To(Succeed())
		Expect(admitTopologyRoots(repo, p, "retained-proposal", nil)).To(Succeed())
		awaitRootObservation(p)
		roots := projectRoots(p)
		Expect(roots).To(HaveLen(1))
		left := roots[0].DeepCopy()
		Expect(reconcileSuppliedAfterContention(ctx, k8sClient, left)).To(Succeed())
		refresh := func() {
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(left), left)).To(Succeed())
		}
		refresh()
		Expect(left.Status.AdmittedRevision).NotTo(BeNil())
		prior := left.DeepCopy()

		// The replacement exists only on the operator's remote branch.
		originDir := filepath.Join(GinkgoT().TempDir(), "origin")
		origin, err := gogit.PlainClone(originDir, false, &gogit.CloneOptions{URL: stageRepositoryPath(p)})
		Expect(err).NotTo(HaveOccurred())
		proposal := *original
		proposal.Plan = original.Plan.DeepCopy()
		proposal.Plan.Revision = 2
		proposal.Goal = "left revision 2"
		var digestErr error
		proposal.Plan.Digest, digestErr = stage.ManifestPlanDigest(&tidev1.Stage{Spec: tidev1.StageSpec{Goal: proposal.Goal, Plan: proposal.Plan}}, tasks, stage.ResolvePolicy())
		Expect(digestErr).NotTo(HaveOccurred())
		raw, err := json.Marshal(proposal)
		Expect(err).NotTo(HaveOccurred())
		Expect(os.WriteFile(filepath.Join(originDir, "review-left.json"), raw, 0600)).To(Succeed())
		tree, err := origin.Worktree()
		Expect(err).NotTo(HaveOccurred())
		_, err = tree.Add("review-left.json")
		Expect(err).NotTo(HaveOccurred())
		commit, err := tree.Commit("review left", &gogit.CommitOptions{Author: &object.Signature{Name: "Operator", Email: "operator@example.invalid", When: time.Unix(2, 0)}})
		Expect(err).NotTo(HaveOccurred())
		const remoteRef = "refs/heads/operator/replace-left"
		Expect(origin.Storer.SetReference(plumbing.NewHashReference(remoteRef, commit))).To(Succeed())
		ref := tidev1.StageArtifactRef{Path: "review-left.json", Commit: commit.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), SourceUID: string(p.UID)}
		_, err = repo.CommitObject(commit)
		Expect(err).To(MatchError(plumbing.ErrObjectNotFound))

		request := func(flag string) (string, error) {
			refresh()
			replacement, err := json.Marshal(ref)
			Expect(err).NotTo(HaveOccurred())
			out, err := runStageCLI("rescope", "stage/"+left.Name, "--expected-uid", string(left.UID), "--project-uid", string(p.UID), "--generation", fmt.Sprint(left.Generation),
				"--revision", "1", "--digest", prior.Spec.Plan.Digest, "--to-revision", "2", "--request-id", "retained-left", "--mode", "drain",
				"--reason", "replace left from a reviewed branch", "--replacement", string(replacement), flag)
			return string(out), err
		}
		// Without retention the manager cannot read the replacement at all.
		output, err := request("--dry-run")
		Expect(err).To(HaveOccurred(), output)
		Expect(output).To(ContainSubstring("not found"))

		// The tide-push fetch-proposal Job runs this against the Project remote.
		_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{originDir}})
		Expect(err).NotTo(HaveOccurred())
		Expect(pkggit.RetainRescopeProposal(ctx, repo, "", string(p.UID), remoteRef, commit.String(), p.Status.Git.BaseSHA)).To(Succeed())
		Expect(pkggit.VerifyRescopeProposal(ctx, repo, string(p.UID), commit.String(), p.Status.Git.BaseSHA)).To(Succeed())

		output, err = request("--dry-run")
		Expect(err).NotTo(HaveOccurred(), output)
		output, err = request("--force")
		Expect(err).NotTo(HaveOccurred(), output)
		Eventually(func() (bool, error) {
			if _, err := reconcileSuppliedOnce(ctx, k8sClient, left); err != nil {
				return false, StopTrying("replacement failed").Wrap(err)
			}
			refresh()
			return left.Status.Rescope != nil && left.Status.Rescope.State == "Complete" && left.Status.AdmittedRevision != nil && left.Status.AdmittedRevision.Key.Revision == 2, nil
		}, "60s", "200ms").Should(BeTrue())
		Expect(left.Spec.Goal).To(Equal(proposal.Goal))
		Expect(left.Spec.Rescope.Replacement).To(Equal(ref))
		Expect(left.Status.Superseded).To(HaveLen(1))
		Expect(left.Status.Superseded[0].Admission).To(Equal(*prior.Status.AdmittedRevision))
		branch, err := repo.Reference(integration, false)
		Expect(err).NotTo(HaveOccurred())
		Expect(branch.Hash().String()).To(Equal(p.Status.Git.BaseSHA))
	})
})
