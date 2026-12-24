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

package controller

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ = Describe("Supplied Stage plan", Label("envtest", "stage-supplied-plan"), func() {
	It("resumes a reviewed root after admission rollback without dispatching a planner", func() {
		ctx := context.Background()
		p := heldAPIProject(ctx)
		source, err := gogit.PlainInit(GinkgoT().TempDir(), false)
		Expect(err).NotTo(HaveOccurred())
		tree, err := source.Worktree()
		Expect(err).NotTo(HaveOccurred())
		commit := func(path string, data []byte) tidev1.StageArtifactRef {
			Expect(os.WriteFile(filepath.Join(tree.Filesystem.Root(), path), data, 0600)).To(Succeed())
			_, err := tree.Add(path)
			Expect(err).NotTo(HaveOccurred())
			hash, err := tree.Commit(path, &gogit.CommitOptions{Author: &object.Signature{Name: "Author", Email: "fixture@example.invalid", When: time.Unix(1, 0)}})
			Expect(err).NotTo(HaveOccurred())
			sum := sha256.Sum256(data)
			return tidev1.StageArtifactRef{Path: path, Commit: hash.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(p.UID)}
		}
		children := &stageadmission.ChildManifest[stageadmission.StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []stageadmission.ManifestChild[stageadmission.StageProposal]{
			{ChildKey: "work", Spec: &stageadmission.StageProposal{Title: "Work", Goal: "Complete the reviewed work"}},
		}}
		raw, err := json.Marshal(children)
		Expect(err).NotTo(HaveOccurred())
		artifact := commit("plan.md", []byte("Reviewed scope"))
		manifest := commit("children.json", raw)
		artifact.Commit = manifest.Commit
		plan := &tidev1.StagePlanBinding{Revision: 1, ChildMode: "stages", Artifact: artifact, ChildrenManifest: manifest, Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "done", Description: "Check the complete outcome"}}}
		plan.Digest, err = stageadmission.ManifestPlanDigest(&tidev1.Stage{Spec: tidev1.StageSpec{Goal: p.Spec.OutcomePrompt, Plan: plan}}, children, stageadmission.ResolvePolicy())
		Expect(err).NotTo(HaveOccurred())
		roots, err := stageadmission.DefaultRootManifest(p)
		Expect(err).NotTo(HaveOccurred())
		roots.Children[0].Spec.Plan = plan
		raw, err = json.Marshal(roots)
		Expect(err).NotTo(HaveOccurred())
		base := commit("roots.json", raw)
		p.Spec.StageRootManifest = &base
		Expect(k8sClient.Update(ctx, p)).To(Succeed())
		p.Status.Git.CloneComplete, p.Status.Git.BaseSHA, p.Status.Git.BranchName = true, base.Commit, "tide/reviewed"
		Expect(k8sClient.Status().Update(ctx, p)).To(Succeed())
		workspace := GinkgoT().TempDir()
		path := filepath.Join(workspace, string(p.UID), "workspace", "repo.git")
		Expect(os.MkdirAll(filepath.Dir(path), 0700)).To(Succeed())
		repo, err := gogit.PlainInit(path, true)
		Expect(err).NotTo(HaveOccurred())
		objects, err := source.Storer.IterEncodedObjects(plumbing.AnyObject)
		Expect(err).NotTo(HaveOccurred())
		Expect(objects.ForEach(func(obj plumbing.EncodedObject) error { _, err := repo.Storer.SetEncodedObject(obj); return err })).To(Succeed())
		c := heldSchemaOnlyClient{Client: k8sClient}
		deps := PlannerReconcilerDeps{Reservations: budget.NewReservationStore()}
		projects := ProjectReconciler{Client: c, SettlementReader: k8sClient, StageWorkspaceRoot: workspace, StageAdmissionEnabled: true, Deps: deps}
		_, err = projects.reconcileStageRootIntent(ctx, p)
		Expect(err).NotTo(HaveOccurred())
		var scopes tidev1.StageList
		Expect(k8sClient.List(ctx, &scopes, client.InNamespace(p.Namespace))).To(Succeed())
		Expect(scopes.Items).To(HaveLen(1))
		root := scopes.Items[0].DeepCopy()
		DeferCleanup(func() { heldAPIDelete(ctx, root) })
		r := StageReconciler{Client: c, APIReader: k8sClient, WorkspaceRoot: workspace, Deps: deps}
		req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(root)}
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, req.NamespacedName, root)).To(Succeed())
		Expect(root.Status.PendingRevision).To(BeNil())
		r.StageAdmissionEnabled = true
		_, err = r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, req.NamespacedName, root)).To(Succeed())
		Expect(root.Status.PlannerExecution).To(BeNil())
		Expect(root.Status.AdmittedRevision).NotTo(BeNil())
		Expect(root.Status.AdmittedRevision.Key.PlanDigest).To(Equal(plan.Digest))
		Expect(k8sClient.List(ctx, &scopes, client.InNamespace(p.Namespace))).To(Succeed())
		Expect(scopes.Items).To(HaveLen(2))
		for i := range scopes.Items {
			child := &scopes.Items[i]
			if child.UID == root.UID {
				continue
			}
			DeferCleanup(func() { heldAPIDelete(ctx, child) })
			Expect(stageadmission.VerifyContainingAdmission(ctx, k8sClient, repo, child)).To(Succeed())
		}
	})
})
