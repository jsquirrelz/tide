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

package v1alpha3

import (
	"context"
	"fmt"
	"strings"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

var _ = Describe("Stage admission boundary", func() {
	fixture := func() *tideprojectv1alpha3.Stage {
		ref := tideprojectv1alpha3.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}
		return &tideprojectv1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default"}, Spec: tideprojectv1alpha3.StageSpec{ProjectRef: ref, ParentRef: ref, ParentAdmission: tideprojectv1alpha3.StageParentAdmission{Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "root"}, Title: "Outcome", Goal: "Verify the outcome"}}
	}
	It("rejects new Stage creation through the installed API webhook", func() {
		err := k8sClient.Create(ctx, fixture())
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("stage admission is disabled"))
	})
	It("preserves authored absence and explicit policy values", func() {
		obj := fixture()
		obj.Spec.Policy = &tideprojectv1alpha3.StagePolicy{Planning: &tideprojectv1alpha3.StagePlanningPolicy{Enabled: new(false)}, Verification: &tideprojectv1alpha3.StageVerificationPolicy{MaxRepairAttempts: new(int32(0))}}
		before := obj.DeepCopy()
		Expect((&StageCustomDefaulter{}).Default(ctx, obj)).To(Succeed())
		Expect(obj).To(Equal(before))
	})
	It("allows recovery and display writes while rejecting new seals and material edits", func() {
		old := fixture()
		old.UID = "stage-uid"
		validator := &StageCustomValidator{}
		updated := old.DeepCopy()
		updated.Spec.Title = "Renamed outcome"
		updated.Status.ObservedGeneration = 3
		_, err := validator.ValidateUpdate(ctx, old, updated)
		Expect(err).NotTo(HaveOccurred())
		updated.Spec.Goal = "different outcome"
		_, err = validator.ValidateUpdate(ctx, old, updated)
		Expect(err).To(MatchError("stage admission is disabled"))
		updated = old.DeepCopy()
		updated.Status.AdmittedRevision = &tideprojectv1alpha3.StageAdmissionRecord{}
		_, err = validator.ValidateUpdate(ctx, old, updated)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("new revision seal"))
		updated = old.DeepCopy()
		updated.Spec.ParentAdmission.Revision++
		_, err = validator.ValidateUpdate(ctx, old, updated)
		Expect(err).To(MatchError("stage identity and parent membership are immutable"))
	})
	It("uses authoritative Project identity when admission is enabled in a validator test", func() {
		obj := fixture()
		obj.UID = "assigned-before-create-admission"
		scheme := runtime.NewScheme()
		Expect(tideprojectv1alpha3.AddToScheme(scheme)).To(Succeed())
		project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: tideprojectv1alpha3.TopologyModeStages}}
		reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project).Build()
		validator := &StageCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: "default"}
		before := obj.DeepCopy()
		_, err := validator.ValidateCreate(ctx, obj)
		Expect(err).NotTo(HaveOccurred())
		Expect(obj).To(Equal(before))
		updated := obj.DeepCopy()
		updated.Spec.Goal = "changed goal"
		_, err = validator.ValidateUpdate(ctx, obj, updated)
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("read current Stage"))
		obj.Spec.ProjectRef.UID = "replaced"
		obj.Spec.ParentRef.UID = "replaced"
		_, err = validator.ValidateCreate(ctx, obj)
		Expect(err).To(MatchError("project identity changed"))
	})
	It("answers a stale old object with a conflict so a writer rereads instead of being denied", func() {
		scheme := runtime.NewScheme()
		Expect(tideprojectv1alpha3.AddToScheme(scheme)).To(Succeed())
		project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: tideprojectv1alpha3.TopologyModeStages}}
		stored := fixture()
		stored.UID = "stage-uid"
		reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, stored).WithStatusSubresource(stored).Build()
		validator := &StageCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: "default"}
		var old tideprojectv1alpha3.Stage
		Expect(reader.Get(ctx, client.ObjectKeyFromObject(stored), &old)).To(Succeed())
		cull := func(from *tideprojectv1alpha3.Stage) *tideprojectv1alpha3.Stage {
			next := from.DeepCopy()
			next.Spec.Cull = &tideprojectv1alpha3.StageCull{Target: tideprojectv1alpha3.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("b", 64)}, Reason: "withdrawn", RequestedAt: metav1.Now()}
			return next
		}
		// The API server's old object is current: an unadmitted Stage is denied outright.
		_, err := validator.ValidateUpdate(ctx, &old, cull(&old))
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsConflict(err)).To(BeFalse(), "%v", err)
		// A controller status write lands while this admission reads.
		running := old.DeepCopy()
		running.Status.ObservedGeneration = 7
		Expect(reader.Status().Update(ctx, running)).To(Succeed())
		_, err = validator.ValidateUpdate(ctx, &old, cull(&old))
		Expect(apierrors.IsConflict(err)).To(BeTrue(), "%v", err)
		Expect(err.Error()).To(ContainSubstring("stages.tideproject.k8s"))
	})
	DescribeTable("rereads a Project inventory a Project status write raced instead of denying the write",
		func(writes int, replace bool, want string) {
			scheme := runtime.NewScheme()
			Expect(tideprojectv1alpha3.AddToScheme(scheme)).To(Succeed())
			digest := func(c byte) string { return strings.Repeat(string(c), 64) }
			now := metav1.Now()
			project := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: tideprojectv1alpha3.TopologyModeStages}}
			project.Status.StageRootAdmission = &tideprojectv1alpha3.StageAdmissionRecord{Key: tideprojectv1alpha3.StageRevisionKey{Revision: 1, PlanDigest: digest('a')}, ChildMode: "stages", Seal: digest('2'), AdmittedAt: &now}
			stored := fixture()
			stored.UID = "stage-uid"
			stored.OwnerReferences = []metav1.OwnerReference{{APIVersion: tideprojectv1alpha3.GroupVersion.String(), Kind: "Project", Name: project.Name, UID: project.UID, Controller: new(true)}}
			stored.Spec.Plan = &tideprojectv1alpha3.StagePlanBinding{Revision: 1, Digest: digest('3'), ChildMode: "tasks",
				Artifact:         tideprojectv1alpha3.StageArtifactRef{Path: "plan.json", Commit: strings.Repeat("c", 40), SHA256: digest('4'), SourceUID: string(project.UID)},
				ChildrenManifest: tideprojectv1alpha3.StageArtifactRef{Path: "children.json", Commit: strings.Repeat("c", 40), SHA256: digest('5'), SourceUID: string(project.UID)}}
			chain := stage.Ancestry{Project: project, Stages: []*tideprojectv1alpha3.Stage{stored}}
			policy, err := stage.PolicyDigest(stage.ResolvePolicy(chain.PolicyLayers()...))
			Expect(err).NotTo(HaveOccurred())
			pending := tideprojectv1alpha3.StageAdmissionRecord{Key: tideprojectv1alpha3.StageRevisionKey{Revision: 1, PlanDigest: digest('3')}, Artifact: stored.Spec.Plan.Artifact, Manifest: stored.Spec.Plan.ChildrenManifest, ManifestDigest: digest('5'), EffectivePolicyDigest: policy, ChildMode: "tasks"}
			admitted := pending
			admitted.Seal, admitted.AdmittedAt = digest('6'), &now
			stored.Status.PendingRevision, stored.Status.AdmittedRevision = &pending, &admitted
			raced := 0
			// A Project controller writes status, or the Project is replaced,
			// between the inventory's first and final Project reads.
			reader := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, stored).WithStatusSubresource(project, stored).
				WithInterceptorFuncs(interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if err := c.List(ctx, list, opts...); err != nil {
						return err
					}
					list.SetResourceVersion("1")
					if _, ok := list.(*tideprojectv1alpha3.StageList); !ok || raced >= writes {
						return nil
					}
					raced++
					var current tideprojectv1alpha3.Project
					if err := c.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
						return err
					}
					if replace {
						if err := c.Delete(ctx, &current); err != nil {
							return err
						}
						return c.Create(ctx, &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: current.Name, Namespace: current.Namespace, UID: "replacement-project-uid"}, Spec: current.Spec, Status: current.Status})
					}
					meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "Progress", Status: metav1.ConditionTrue, Reason: "Running", Message: fmt.Sprintf("observation %d", raced)})
					return c.Status().Update(ctx, &current)
				}}).Build()
			validator := &StageCustomValidator{Reader: reader, StageAdmissionEnabled: true, StageAdmissionNamespace: "default"}
			var old tideprojectv1alpha3.Stage
			Expect(reader.Get(ctx, client.ObjectKeyFromObject(stored), &old)).To(Succeed())
			culled := old.DeepCopy()
			culled.Spec.Cull = &tideprojectv1alpha3.StageCull{Target: admitted.Key, Reason: "withdrawn", RequestedAt: metav1.Now()}
			_, err = validator.ValidateUpdate(ctx, &old, culled)
			if want == "" {
				Expect(err).NotTo(HaveOccurred())
				Expect(raced).To(Equal(writes))
				return
			}
			Expect(err).To(HaveOccurred())
			Expect(err.Error()).To(ContainSubstring(want))
			Expect(apierrors.IsConflict(err)).To(BeFalse(), "%v", err)
		},
		Entry("no concurrent write", 0, false, ""),
		Entry("one Project status write", 1, false, ""),
		Entry("Project status writes during two reads", 2, false, ""),
		Entry("Project status never settles", 100, false, stage.ErrInventoryVersionChanged.Error()),
		Entry("Project replaced", 1, true, "project changed during inventory read"),
	)
})
