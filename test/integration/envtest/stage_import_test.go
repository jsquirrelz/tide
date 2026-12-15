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
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stage "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/clientcmd"
	configapi "k8s.io/client-go/tools/clientcmd/api"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageImportNamespace = "stage-import-test"

// The compiled operator CLI uses only this suite's temporary API server.
var _ = Describe("Stage import", Label("envtest", "stage-import"), func() {
	It("reviews before create and retains the legacy source and financial history", func() {
		dir := GinkgoT().TempDir()
		binary := filepath.Join(dir, "tide")
		build := exec.CommandContext(ctx, "go", "build", "-o", binary, "../../../cmd/tide")
		output, err := build.CombinedOutput()
		Expect(err).NotTo(HaveOccurred(), string(output))
		kubeconfig := filepath.Join(dir, "kubeconfig")
		Expect(clientcmd.WriteToFile(configapi.Config{
			Clusters:       map[string]*configapi.Cluster{"test": {Server: cfg.Host, CertificateAuthorityData: cfg.CAData}},
			AuthInfos:      map[string]*configapi.AuthInfo{"test": {ClientCertificateData: cfg.CertData, ClientKeyData: cfg.KeyData}},
			Contexts:       map[string]*configapi.Context{"test": {Cluster: "test", AuthInfo: "test", Namespace: stageImportNamespace}},
			CurrentContext: "test"}, kubeconfig)).To(Succeed())
		ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: stageImportNamespace}}
		Expect(k8sClient.Create(ctx, ns)).To(Succeed())
		source := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "existing", Namespace: ns.Name}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.invalid/code.git"}}
		Expect(k8sClient.Create(ctx, source)).To(Succeed())
		checkout := filepath.Join(dir, "history")
		repo, err := gogit.PlainInit(checkout, false)
		Expect(err).NotTo(HaveOccurred())
		tree, err := repo.Worktree()
		Expect(err).NotTo(HaveOccurred())
		save := func(path string, value any) tidev1.StageArtifactRef {
			raw, err := json.Marshal(value)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.WriteFile(filepath.Join(checkout, path), raw, 0600)).To(Succeed())
			_, err = tree.Add(path)
			Expect(err).NotTo(HaveOccurred())
			hash, err := tree.Commit(path, &gogit.CommitOptions{Author: &object.Signature{Name: "Test", Email: "fixture@example.invalid", When: time.Unix(1, 0)}})
			Expect(err).NotTo(HaveOccurred())
			return tidev1.StageArtifactRef{Path: path, Commit: hash.String(), SHA256: fmt.Sprintf("%x", sha256.Sum256(raw)), SourceUID: string(source.UID)}
		}
		artifact := save("candidate.json", map[string]int{"answer": 42})
		roots := save("roots.json", json.RawMessage(`{"manifestVersion":1,"childMode":"stages","children":[{"childKey":"review","spec":{"title":"Review","goal":"Verify the candidate independently"}}]}`))
		sourceKey := client.ObjectKeyFromObject(source)
		Eventually(func() error {
			var current tidev1.Project
			if err := k8sClient.Get(ctx, sourceKey, &current); err != nil {
				return err
			}
			current.Status.Budget.CostSpentCents = 39
			current.Status.Git = tidev1.GitStatus{CloneComplete: true, BaseSHA: artifact.Commit, BranchName: "existing"}
			return k8sClient.Status().Update(ctx, &current)
		}, "10s", "100ms").Should(Succeed())
		target := &tidev1.Project{TypeMeta: metav1.TypeMeta{APIVersion: tidev1.GroupVersion.String(), Kind: "Project"}, ObjectMeta: metav1.ObjectMeta{Name: "fresh", Namespace: ns.Name}, Spec: tidev1.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: source.Spec.TargetRepo, OutcomePrompt: "Verify", Git: &tidev1.GitConfig{RepoURL: source.Spec.TargetRepo, CredsSecretRef: "destination"}}}
		review := save("review.json", map[string]any{"apiVersion": "tide.stage-import/v1", "sourceProject": map[string]any{"name": source.Name, "namespace": ns.Name, "uid": source.UID}, "sourceCommit": artifact.Commit, "artifacts": []any{artifact}, "target": map[string]any{"name": target.Name, "namespace": ns.Name, "goal": target.Spec.OutcomePrompt}, "rootProposals": []any{roots}, "mapping": []any{map[string]any{"source": artifact, "targetChildKey": "review", "use": "candidateOutput"}}})
		target.Spec.StageRootManifest = &review
		path := filepath.Join(dir, "target.json")
		writeProject := func() {
			raw, err := json.Marshal(target)
			Expect(err).NotTo(HaveOccurred())
			Expect(os.WriteFile(path, raw, 0600)).To(Succeed())
		}
		writeProject()
		run := func(extra ...string) ([]byte, error) {
			timeout, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			args := make([]string, 0, 7+len(extra))
			args = append(args, "stage-import", "--kubeconfig", kubeconfig, "-f", path, "--repository", checkout)
			return exec.CommandContext(timeout, binary, append(args, extra...)...).CombinedOutput()
		}
		output, err = run()
		Expect(err).NotTo(HaveOccurred(), string(output))
		var proposal struct {
			ReviewSHA256 string `json:"reviewSHA256"`
		}
		Expect(json.Unmarshal(output, &proposal)).To(Succeed())
		Expect(proposal.ReviewSHA256).To(HaveLen(64))
		targetKey := client.ObjectKeyFromObject(target)
		var fresh, existing tidev1.Project
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, targetKey, &fresh))).To(BeTrue())
		target.Spec.Git.CredsSecretRef = "changed"
		writeProject()
		_, err = run("--create", proposal.ReviewSHA256)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsNotFound(k8sClient.Get(ctx, targetKey, &fresh))).To(BeTrue())
		target.Spec.Git.CredsSecretRef = "destination"
		writeProject()
		output, err = run("--create", proposal.ReviewSHA256)
		Expect(err).NotTo(HaveOccurred(), string(output))
		Expect(k8sClient.Get(ctx, targetKey, &fresh)).To(Succeed())
		Expect(fresh.UID).NotTo(BeEmpty())
		Expect(fresh.UID).NotTo(Equal(source.UID))
		Expect(fresh.Spec.TopologyMode).To(Equal(tidev1.TopologyModeStages))
		Expect(fresh.Spec.StageRootManifest).To(Equal(&review))
		Expect(fresh.Status.Budget.CostSpentCents).To(BeZero())
		Expect(fresh.Status.StageRootAdmission).To(BeNil())
		_, err = run("--create", proposal.ReviewSHA256)
		Expect(err).To(HaveOccurred())
		verifyImportedRoot(repo, &fresh, artifact, review.Commit)
		Expect(k8sClient.Get(ctx, sourceKey, &existing)).To(Succeed())
		Expect(existing.UID).To(Equal(source.UID))
		Expect(existing.Status.Budget.CostSpentCents).To(Equal(int64(39)))
		Expect(existing.Status.Git.BaseSHA).To(Equal(artifact.Commit))
	})
})

// Exercise the same Lease, Git publication and API readback used by the
// controller. The clone result is supplied by the test's local Git checkout.
func verifyImportedRoot(repo *gogit.Repository, project *tidev1.Project, artifact tidev1.StageArtifactRef, base string) {
	key := client.ObjectKeyFromObject(project)
	Eventually(func() error {
		if err := k8sClient.Get(ctx, key, project); err != nil {
			return err
		}
		project.Status.Git = tidev1.GitStatus{CloneComplete: true, BaseSHA: base, BranchName: "fresh"}
		return k8sClient.Status().Update(ctx, project)
	}, "10s", "100ms").Should(Succeed())
	store := stage.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}
	var sealed *tidev1.StageAdmissionRecord
	for _, holder := range []string{"import", "restart"} {
		lease, err := store.Acquire(ctx, project, holder)
		Expect(err).NotTo(HaveOccurred())
		Expect(lease.Run(ctx, func(work context.Context) error {
			intent := stage.RootIntentWriter{
				Reader: k8sClient, Status: k8sClient.Status(), Repository: repo, CheckExclusive: lease.Check,
				Author: func(*tidev1.Project) (string, string) { return "Test", "fixture@example.invalid" },
				Policy: func(context.Context, *tidev1.Project) (stage.ResolvedPolicy, error) {
					return stage.ResolvePolicy(), nil
				},
			}
			_, err := (stage.DefaultRootAdmission{Intent: intent, Children: k8sClient}).Admit(work, project)
			return err
		})).To(Succeed())
		Expect(k8sClient.Get(ctx, key, project)).To(Succeed())
		Expect(project.Status.StageRootAdmission).NotTo(BeNil())
		if sealed == nil {
			sealed = project.Status.StageRootAdmission.DeepCopy()
		} else {
			Expect(project.Status.StageRootAdmission).To(Equal(sealed))
		}
		Expect(project.Status.Budget.CostSpentCents).To(BeZero())
	}
	var roots tidev1.StageList
	Expect(k8sClient.List(ctx, &roots, client.InNamespace(key.Namespace))).To(Succeed())
	Expect(roots.Items).To(HaveLen(1))
	root := &roots.Items[0]
	Expect(root.UID).NotTo(BeEmpty())
	Expect(root.Spec.ProjectRef.UID).To(Equal(string(project.UID)))
	Expect(root.Spec.ContextRefs).To(Equal([]tidev1.StageArtifactRef{artifact}))
	Expect(root.Status.PlannerExecution).To(BeNil())
	Expect(root.Status.AdmittedRevision).To(BeNil())
	Expect(stage.VerifyContainingAdmission(ctx, k8sClient, repo, root)).To(Succeed())
}
