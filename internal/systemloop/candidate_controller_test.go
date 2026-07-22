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

// Plan 55-04 Task 1 — CandidateReconciler envtest specs.
package systemloop

import (
	"fmt"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// newTestCandidate builds a minimal, admission-valid SystemCandidate — Kind
// "prompt" so the CEL promotion-target rule (config/runtime kinds require
// Target) does not apply. ChangedPaths deliberately names a path OUTSIDE
// ProtectedPaths's compiled-in set (unlike a real prompt-candidate, which
// would legitimately touch internal/subagent/common/templates/) — this is
// the shared "clean" fixture both this file's and
// experiment_controller_test.go's non-manifest-blocked specs build on;
// SYS-03 manifest-intersection coverage lives in the dedicated
// ManifestBlocked spec, which overrides ChangedPaths explicitly.
func newTestCandidate(name, namespace, projectRef string) *tideprojectv1alpha3.SystemCandidate {
	return &tideprojectv1alpha3.SystemCandidate{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec: tideprojectv1alpha3.SystemCandidateSpec{
			ProjectRef:   projectRef,
			Kind:         "prompt",
			Version:      "v1",
			ChangedPaths: []string{"internal/subagent/anthropic/subagent.go"},
		},
	}
}

var _ = Describe("CandidateReconciler", func() {
	It("stamps owner.LabelProject and sets Ready=True on a valid candidate", func() {
		name := fmt.Sprintf("cand-%d", GinkgoParallelProcess())
		candidate := newTestCandidate(name, "default", "proj-cand-a")
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		r := &CandidateReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(candidate)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemCandidate
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(candidate), &got)).To(Succeed())
		Expect(got.Labels[owner.LabelProject]).To(Equal("proj-cand-a"))
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhasePending))

		readyCond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionReady)
		Expect(readyCond).NotTo(BeNil())
		Expect(readyCond.Status).To(Equal(metav1.ConditionTrue))
	})

	It("overwrites a pre-existing, mismatched project label with the authoritative Spec.ProjectRef", func() {
		name := fmt.Sprintf("cand-mismatch-%d", GinkgoParallelProcess())
		candidate := newTestCandidate(name, "default", "authoritative-project")
		candidate.Labels = map[string]string{owner.LabelProject: "stale-value"}
		Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

		r := &CandidateReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(candidate)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemCandidate
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(candidate), &got)).To(Succeed())
		Expect(got.Labels[owner.LabelProject]).To(Equal("authoritative-project"))
	})

	It("is a no-op on a NotFound request", func() {
		r := &CandidateReconciler{Client: k8sClient, Scheme: k8sClient.Scheme()}
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKey{Namespace: "default", Name: "does-not-exist"}})
		Expect(err).NotTo(HaveOccurred())
	})
})
