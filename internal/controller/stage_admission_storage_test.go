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
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitobject "github.com/go-git/go-git/v5/plumbing/object"
	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	coordinationv1 "k8s.io/api/coordination/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type admissionStorageWriter struct {
	client.SubResourceWriter
	updates int
	lost    error
	race    bool
}

func (w *admissionStorageWriter) Update(ctx context.Context, object client.Object, opts ...client.SubResourceUpdateOption) error {
	w.updates++
	if w.race {
		current := object.DeepCopyObject().(client.Object)
		if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(object), current); err != nil {
			return err
		}
		current.SetAnnotations(map[string]string{"test.tideproject.k8s/concurrent": "preserved"})
		if err := k8sClient.Update(ctx, current); err != nil {
			return err
		}
	}
	if err := w.SubResourceWriter.Update(ctx, object, opts...); err != nil {
		return err
	}
	return w.lost
}

// This fixture exercises real CRD storage, child UID assignment, dependency
// finalization, canonical sealing and status conflict/recovery. Its explicit
// schema-only labels bypass referential webhooks; Project/Stage/Task identity
// reads, Lease ownership and full proposed graph checks are real. Other semantic checks remain stubbed. It is not
// production admission or dispatch qualification.
func runAdmissionStorageFixture(ctx context.Context, work func(context.Context, *tidev1alpha3.Stage, []stageadmission.VerifiedPendingChild, string, stageadmission.PendingAdmissionGuard, func(context.Context) error) error) error {
	cleanupCtx := context.WithoutCancel(ctx)
	project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "admission-storage-project-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://github.com/example/repo.git", TopologyMode: tidev1alpha3.TopologyModeStages}}
	Expect(k8sClient.Create(ctx, project)).To(Succeed())
	DeferCleanup(func() { Expect(k8sClient.Delete(cleanupCtx, project)).To(Succeed()) })
	leaseStore := stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient, Duration: time.Minute}
	lease, leaseErr := leaseStore.Acquire(ctx, project, "storage-worker-a")
	Expect(leaseErr).NotTo(HaveOccurred())
	other, busyErr := leaseStore.Acquire(ctx, project, "storage-worker-b")
	Expect(other).To(BeNil())
	Expect(errors.Is(busyErr, stageadmission.ErrAdmissionLeaseBusy)).To(BeTrue())
	DeferCleanup(func() {
		var leases coordinationv1.LeaseList
		Expect(k8sClient.List(cleanupCtx, &leases, client.InNamespace(project.Namespace))).To(Succeed())
		for n := range leases.Items {
			if metav1.IsControlledBy(&leases.Items[n], project) {
				Expect(k8sClient.Delete(cleanupCtx, &leases.Items[n])).To(Succeed())
			}
		}
	})
	runErr := lease.Run(ctx, func(ctx context.Context) error {
		parent := newStageSchemaFixture()
		parent.Spec.ProjectRef = tidev1alpha3.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
		parent.Spec.ParentRef = parent.Spec.ProjectRef
		authored := []byte(`{"manifestVersion":1,"childMode":"tasks","children":[{"childKey":"a","spec":{"promptPath":"envelopes/a.json","filesTouched":["src/a.go"],"declaredOutputPaths":["out/a.txt"]}},{"childKey":"b","spec":{"promptPath":"envelopes/b.json","filesTouched":["src/b.go"],"declaredOutputPaths":["out/b.txt"],"executionDependencies":[{"childKey":"a","evidence":"accepted"}]}}]}`)
		repository, manifestRef := admissionManifestRepository(project, authored)
		parent.Spec.Policy = &tidev1alpha3.StagePolicy{Approval: &tidev1alpha3.StageApprovalPolicy{Mode: new("required")}}
		parent.Spec.Plan = stagePlanSchemaFixture()
		parent.Spec.Plan.ChildrenManifest = manifestRef
		raw, readErr := stageadmission.ReadGitManifest(ctx, repository, parent.Spec.Plan.ChildrenManifest, project.Spec.StageLimits)
		Expect(readErr).NotTo(HaveOccurred())
		manifest, err := stageadmission.DecodeTaskProposalsWithLimits(raw, nil, func(*stageadmission.TaskProposal) error { return nil })
		Expect(err).NotTo(HaveOccurred())
		resolved := stageadmission.ResolvePolicy(stageadmission.PolicyLayer{Policy: project.Spec.StageDefaults}, stageadmission.PolicyLayer{Policy: parent.Spec.Policy})
		parent.Spec.Plan.Digest, err = stageadmission.ManifestPlanDigest(parent, manifest, resolved)
		Expect(err).NotTo(HaveOccurred())
		policyDigest, err := stageadmission.PolicyDigest(resolved)
		Expect(err).NotTo(HaveOccurred())
		controller, block := true, true
		parent.OwnerReferences = []metav1.OwnerReference{{APIVersion: tidev1alpha3.GroupVersion.String(), Kind: "Project", Name: project.Name, UID: project.UID, Controller: &controller, BlockOwnerDeletion: &block}}
		rootPlan := parent.Spec.Plan
		project.Status.StageRootPending = &tidev1alpha3.StageAdmissionRecord{Key: tidev1alpha3.StageRevisionKey{Revision: parent.Spec.ParentAdmission.Revision, PlanDigest: parent.Spec.ParentAdmission.PlanDigest}, Artifact: rootPlan.Artifact, Manifest: rootPlan.ChildrenManifest, ManifestDigest: rootPlan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: "stages"}
		Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
		Expect(k8sClient.Create(ctx, parent)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(cleanupCtx, parent)).To(Succeed()) })
		plan := parent.Spec.Plan
		key := tidev1alpha3.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}
		parent.Status.PendingRevision = &tidev1alpha3.StageAdmissionRecord{Key: key, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: policyDigest, ChildMode: plan.ChildMode}
		Expect(k8sClient.Status().Update(ctx, parent)).To(Succeed())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), parent)).To(Succeed())
		proposals := make([]stageadmission.PendingChildProposal, 0, len(manifest.Children))
		for _, child := range manifest.Children {
			task, buildErr := stageadmission.BuildPendingTask(project, parent, key, child)
			Expect(buildErr).NotTo(HaveOccurred())
			task.Labels = map[string]string{"test.tideproject.k8s/schema-only": "true"}
			proposals = append(proposals, stageadmission.PendingChildProposal{Pending: task, Execution: child.Spec.ExecutionDependencies})
			DeferCleanup(func() { Expect(client.IgnoreNotFound(k8sClient.Delete(cleanupCtx, task))).To(Succeed()) })
		}
		guard := stageadmission.PendingAdmissionGuard{Reader: k8sClient, Namespace: parent.Namespace, Project: parent.Spec.ProjectRef, Parent: tidev1alpha3.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Key: key, ChildMode: "tasks", CheckExclusive: lease.Check}

		validateContent := func(ctx context.Context) error {
			_, current, err := guard.Read(ctx)
			if err != nil {
				return err
			}
			stage := current.(*tidev1alpha3.Stage)
			ancestry, err := stageadmission.ReadAncestry(ctx, k8sClient, stage)
			if err != nil {
				return err
			}
			effective := stageadmission.ResolvePolicy(ancestry.PolicyLayers()...)
			pinned, err := stageadmission.ReadGitManifest(ctx, repository, stage.Spec.Plan.ChildrenManifest, ancestry.Project.Spec.StageLimits)
			if err != nil {
				return err
			}
			decoded, err := stageadmission.DecodeTaskProposalsWithLimits(pinned, ancestry.Project.Spec.StageLimits, func(*stageadmission.TaskProposal) error { return nil })
			if err != nil {
				return err
			}
			digest, err := stageadmission.ManifestPlanDigest(stage, decoded, effective)
			if err != nil {
				return err
			}
			policy, err := stageadmission.PolicyDigest(effective)
			if err != nil {
				return err
			}
			if digest != stage.Spec.Plan.Digest || policy != stage.Status.PendingRevision.EffectivePolicyDigest {
				return fmt.Errorf("pinned plan behavior or effective policy changed")
			}
			return nil
		}
		validateGraph := func(ctx context.Context, batch []stageadmission.PendingChildProposal) error {
			if err := validateContent(ctx); err != nil {
				return err
			}
			fresh, _, err := guard.Read(ctx)
			if err != nil {
				return err
			}
			inventory, err := stageadmission.ReadProjectInventory(ctx, k8sClient, fresh)
			if err != nil {
				return err
			}
			return inventory.ValidateProposedGraph(batch)
		}
		materializer := stageadmission.PendingBatchMaterializer{
			Store:            stageadmission.PendingChildStore{Reader: k8sClient, Writer: k8sClient, CheckPending: guard.Check},
			ValidateProposal: validateGraph,
			ValidateResolved: func(ctx context.Context, _ []stageadmission.PendingChildIntent) error {
				return validateGraph(ctx, proposals)
			},
		}
		originalGoal := parent.Spec.Goal
		parent.Spec.Goal += " with changed behavior"
		Expect(k8sClient.Update(ctx, parent)).To(Succeed())
		stale, staleErr := materializer.Materialize(ctx, proposals)
		Expect(stale).To(BeNil())
		Expect(staleErr).To(MatchError(ContainSubstring("pinned plan behavior")))
		for _, proposal := range proposals {
			var absent tidev1alpha3.Task
			Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(proposal.Pending), &absent))).To(BeTrue())
		}
		parent.Spec.Goal = originalGoal
		Expect(k8sClient.Update(ctx, parent)).To(Succeed())
		invalid := append([]stageadmission.PendingChildProposal(nil), proposals...)
		invalid[1].Execution = []stageadmission.ProposalPrerequisite{{Target: &tidev1alpha3.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Revision: key.Revision, Evidence: "accepted"}}
		rejected, rejectErr := materializer.Materialize(ctx, invalid)
		Expect(rejected).To(BeNil())
		Expect(rejectErr).To(MatchError(ContainSubstring("ancestor")))
		for _, proposal := range proposals {
			var absent tidev1alpha3.Task
			Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(proposal.Pending), &absent))).To(BeTrue())
		}
		verified, err := materializer.Materialize(ctx, proposals)
		Expect(err).NotTo(HaveOccurred())
		Expect(verified).To(HaveLen(2))
		var after tidev1alpha3.Task
		Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: parent.Namespace, Name: verified[1].Binding.Scope.Name}, &after)).To(Succeed())
		Expect(after.Spec.ExecutionDependencies).To(HaveLen(1))
		Expect(after.Spec.ExecutionDependencies[0].Target.UID).To(Equal(verified[0].Binding.Scope.UID))
		bindings := make([]stageadmission.ChildBinding, 0, len(verified))
		for _, child := range verified {
			bindings = append(bindings, child.Binding)
		}
		seal, err := stageadmission.MaterializationSeal(parent.Spec.ProjectRef, tidev1alpha3.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, key, manifest, bindings)
		Expect(err).NotTo(HaveOccurred())
		return work(ctx, parent, verified, seal, guard, validateContent)
	})
	if runErr != nil {
		return runErr
	}
	successor, err := leaseStore.Acquire(ctx, project, "storage-worker-b")
	if err != nil {
		return err
	}
	return successor.Release(ctx)
}

var _ = Describe("Stage admission API storage", Label("envtest", "stage-admission-storage"), func() {
	It("recovers a lost seal response after complete child materialization", func() {
		ctx := context.Background()
		err := runAdmissionStorageFixture(ctx, func(ctx context.Context, parent *tidev1alpha3.Stage, children []stageadmission.VerifiedPendingChild, seal string, guard stageadmission.PendingAdmissionGuard, validateContent func(context.Context) error) error {
			lost := errors.New("response lost after real admission commit")
			writer := &admissionStorageWriter{SubResourceWriter: k8sClient.Status(), lost: lost}
			publisher := stageadmission.AdmissionPublisher{Reader: k8sClient, Status: writer, Policy: admissionStoragePolicy, Validate: func(ctx context.Context, _ client.Object, _ string, _ []stageadmission.VerifiedPendingChild) error {
				if err := validateContent(ctx); err != nil {
					return err
				}
				fresh, _, err := guard.Read(ctx)
				if err != nil {
					return err
				}
				inventory, err := stageadmission.ReadProjectInventory(ctx, k8sClient, fresh)
				if err != nil {
					return err
				}
				_, err = inventory.CurrentGraph()
				return err
			}}
			approveAdmissionStorageFixture(ctx, parent, publisher, seal, children)
			Expect(writer.updates).To(Equal(0))
			got, err := publisher.Publish(ctx, parent, seal, children)
			Expect(got).To(BeNil())
			Expect(errors.Is(err, lost)).To(BeTrue())
			var committed tidev1alpha3.Stage
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), &committed)).To(Succeed())
			Expect(committed.Status.AdmittedRevision.Seal).To(Equal(seal))
			Expect(committed.Status.AdmittedRevision.AdmittedAt).NotTo(BeNil())
			timestamp := committed.Status.AdmittedRevision.AdmittedAt.DeepCopy()
			recovered, err := publisher.Publish(ctx, parent, seal, children)
			Expect(err).NotTo(HaveOccurred())
			Expect(recovered.GetUID()).To(Equal(parent.UID))
			Expect(recovered.(*tidev1alpha3.Stage).Status.AdmittedRevision.AdmittedAt.Equal(timestamp)).To(BeTrue())
			Expect(writer.updates).To(Equal(1))
			Expect(parent.Status.AdmittedRevision).To(BeNil())
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
	})
	It("returns an API conflict without overwriting concurrent parent metadata", func() {
		ctx := context.Background()
		err := runAdmissionStorageFixture(ctx, func(ctx context.Context, parent *tidev1alpha3.Stage, children []stageadmission.VerifiedPendingChild, seal string, guard stageadmission.PendingAdmissionGuard, validateContent func(context.Context) error) error {
			writer := &admissionStorageWriter{SubResourceWriter: k8sClient.Status(), race: true}
			publisher := stageadmission.AdmissionPublisher{Reader: k8sClient, Status: writer, Policy: admissionStoragePolicy, Validate: func(ctx context.Context, _ client.Object, _ string, _ []stageadmission.VerifiedPendingChild) error {
				if err := validateContent(ctx); err != nil {
					return err
				}
				fresh, _, err := guard.Read(ctx)
				if err != nil {
					return err
				}
				inventory, err := stageadmission.ReadProjectInventory(ctx, k8sClient, fresh)
				if err != nil {
					return err
				}
				_, err = inventory.CurrentGraph()
				return err
			}}
			approveAdmissionStorageFixture(ctx, parent, publisher, seal, children)
			Expect(writer.updates).To(Equal(0))
			got, err := publisher.Publish(ctx, parent, seal, children)
			Expect(got).To(BeNil())
			Expect(apierrors.IsConflict(err)).To(BeTrue())
			Expect(writer.updates).To(Equal(1))
			var current tidev1alpha3.Stage
			Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), &current)).To(Succeed())
			Expect(current.Status.AdmittedRevision).To(BeNil())
			Expect(current.Annotations["test.tideproject.k8s/concurrent"]).To(Equal("preserved"))
			return nil
		})
		Expect(err).NotTo(HaveOccurred())
	})
})

// Real Git object storage supplies the exact manifest bytes to admission. The
// producer source/execution authorization and plan artifact remain separate.
func admissionManifestRepository(project *tidev1alpha3.Project, raw []byte) (*gogit.Repository, tidev1alpha3.StageArtifactRef) {
	dir := GinkgoT().TempDir()
	repo, err := gogit.PlainInit(dir, false)
	Expect(err).NotTo(HaveOccurred())
	Expect(os.WriteFile(filepath.Join(dir, "children.json"), raw, 0600)).To(Succeed())
	wt, err := repo.Worktree()
	Expect(err).NotTo(HaveOccurred())
	_, err = wt.Add("children.json")
	Expect(err).NotTo(HaveOccurred())
	commit, err := wt.Commit("admission manifest", &gogit.CommitOptions{Author: &gitobject.Signature{Name: "Storage test", Email: "test@example.invalid", When: time.Unix(1, 0)}})
	Expect(err).NotTo(HaveOccurred())
	sum := sha256.Sum256(raw)
	return repo, tidev1alpha3.StageArtifactRef{Path: "children.json", Commit: commit.String(), SHA256: hex.EncodeToString(sum[:]), SourceUID: string(project.UID)}
}

func admissionStoragePolicy(ctx context.Context, parent *tidev1alpha3.Stage) (stageadmission.ResolvedPolicy, error) {
	ancestry, err := stageadmission.ReadAncestry(ctx, k8sClient, parent)
	if err != nil {
		return stageadmission.ResolvedPolicy{}, err
	}
	return stageadmission.ResolvePolicy(ancestry.PolicyLayers()...), nil
}

func approveAdmissionStorageFixture(ctx context.Context, parent *tidev1alpha3.Stage, publisher stageadmission.AdmissionPublisher, seal string, children []stageadmission.VerifiedPendingChild) {
	got, err := publisher.Publish(ctx, parent, seal, children)
	Expect(got).To(BeNil())
	Expect(errors.Is(err, stageadmission.ErrApprovalRequired)).To(BeTrue())
	pending := parent.Status.PendingRevision
	parent.Status.Approval = &tidev1alpha3.StageApprovalRecord{ProjectUID: parent.Spec.ProjectRef.UID, StageUID: string(parent.UID), Key: pending.Key, ArtifactHash: pending.Artifact.SHA256, EffectivePolicyDigest: pending.EffectivePolicyDigest, ApprovedAt: metav1.Now(), Actor: "api-storage-operator"}
	parent.Status.Approval.Key.Revision++
	Expect(k8sClient.Status().Update(ctx, parent)).To(Succeed())
	got, err = publisher.Publish(ctx, parent, seal, children)
	Expect(got).To(BeNil())
	Expect(errors.Is(err, stageadmission.ErrApprovalRequired)).To(BeTrue())
	parent.Status.Approval.Key = pending.Key
	Expect(k8sClient.Status().Update(ctx, parent)).To(Succeed())
}
