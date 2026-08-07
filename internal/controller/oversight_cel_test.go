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

// oversight_cel_test.go — Plan 62-01 Task 3 envtest proving the Oversight
// command surface's CEL x-kubernetes-validations transition rules (Phase 62
// OVR-01/OVR-02): cull-marker immutability and rescope-revision
// monotonicity.
//
// CEL admission does NOT run under the fake client (RESEARCH Pitfall 2) —
// this suite runs against the real API server envtest.Environment spins up
// in suite_test.go's shared BeforeSuite, using k8sClient (the direct,
// uncached client), exactly like project_vendor_cel_test.go and
// verification_immutability_test.go.
package controller

import (
	"context"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// newOversightCELPhase builds a minimal, otherwise-admission-valid Phase
// honoring the only required PhaseSpec field (MilestoneRef).
func newOversightCELPhase(name string) *tideprojectv1alpha3.Phase {
	return &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.PhaseSpec{
			MilestoneRef: "oversight-cel-milestone",
		},
	}
}

var _ = Describe("Oversight command surface — CEL transition rules (Phase 62 OVR-01/OVR-02)", Label("envtest", "phase62", "oversight-cel"), func() {
	ctx := context.Background()

	It("allows setting spec.culled on a Phase", func() {
		phase := newOversightCELPhase("oversight-cel-cull-set")
		phase.Spec.Culled = &tideprojectv1alpha3.CullMarker{
			Reason:      "duplicate scope",
			RequestedAt: metav1.Now(),
		}
		Expect(k8sClient.Create(ctx, phase)).To(Succeed())
		Expect(k8sClient.Delete(ctx, phase)).To(Succeed())
	})

	It("rejects clearing spec.culled once set", func() {
		phase := newOversightCELPhase("oversight-cel-cull-clear-reject")
		phase.Spec.Culled = &tideprojectv1alpha3.CullMarker{
			Reason:      "duplicate scope",
			RequestedAt: metav1.Now(),
		}
		Expect(k8sClient.Create(ctx, phase)).To(Succeed())

		var current tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(phase), &current)).To(Succeed())
		current.Spec.Culled = nil

		err := k8sClient.Update(ctx, &current)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected CEL rejection of clearing a set cull marker, got: %v", err)
		Expect(err.Error()).To(ContainSubstring("cull marker is immutable once set"))

		Expect(k8sClient.Delete(ctx, phase)).To(Succeed())
	})

	It("rejects mutating spec.culled.reason once set", func() {
		phase := newOversightCELPhase("oversight-cel-cull-mutate-reject")
		phase.Spec.Culled = &tideprojectv1alpha3.CullMarker{
			Reason:      "duplicate scope",
			RequestedAt: metav1.Now(),
		}
		Expect(k8sClient.Create(ctx, phase)).To(Succeed())

		var current tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(phase), &current)).To(Succeed())
		current.Spec.Culled.Reason = "mutated reason"

		err := k8sClient.Update(ctx, &current)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected CEL rejection of mutating a set cull marker, got: %v", err)
		Expect(err.Error()).To(ContainSubstring("cull marker is immutable once set"))

		Expect(k8sClient.Delete(ctx, phase)).To(Succeed())
	})

	It("rejects a spec.rescope patch lowering the revision", func() {
		phase := newOversightCELPhase("oversight-cel-rescope-decrease-reject")
		phase.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{
			Revision:    3,
			RequestedAt: metav1.Now(),
		}
		Expect(k8sClient.Create(ctx, phase)).To(Succeed())

		var current tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(phase), &current)).To(Succeed())
		current.Spec.Rescope.Revision = 2

		err := k8sClient.Update(ctx, &current)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected CEL rejection of a decreasing rescope revision, got: %v", err)
		Expect(err.Error()).To(ContainSubstring("rescope revision must not move backwards"))

		Expect(k8sClient.Delete(ctx, phase)).To(Succeed())
	})

	It("allows a spec.rescope patch raising the revision", func() {
		phase := newOversightCELPhase("oversight-cel-rescope-increase-accept")
		phase.Spec.Rescope = &tideprojectv1alpha3.RescopeMarker{
			Revision:    1,
			RequestedAt: metav1.Now(),
		}
		Expect(k8sClient.Create(ctx, phase)).To(Succeed())

		var current tideprojectv1alpha3.Phase
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(phase), &current)).To(Succeed())
		current.Spec.Rescope.Revision = 2

		Expect(k8sClient.Update(ctx, &current)).To(Succeed())

		Expect(k8sClient.Delete(ctx, phase)).To(Succeed())
	})
})
