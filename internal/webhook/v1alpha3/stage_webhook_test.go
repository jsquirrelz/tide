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
	"strings"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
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
})
