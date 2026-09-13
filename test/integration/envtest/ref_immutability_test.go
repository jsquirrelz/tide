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

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// Parent reference fields are the name half of the ancestor-identity
// contract (260910-jvl historical-attribution finding): the project-uid
// label anchors WHO the ancestor was, and these CEL rules pin WHERE the
// child points — a persisted child can never be re-pointed at a different
// parent tree. Production only ever sets these at creation (reporter
// materialization, wave controller, hosting chains); rescope and import
// flows create fresh subtrees rather than mutating refs.
var _ = Describe("Parent reference immutability (CEL)", Label("envtest"), func() {
	const ns = "ref-immutability-test"
	ctx := context.Background()

	BeforeEach(func() {
		namespace := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns}}
		if err := k8sClient.Create(ctx, namespace); err != nil {
			Expect(client.IgnoreAlreadyExists(err)).To(Succeed())
		}
	})

	type refCase struct {
		name   string
		object func() client.Object
		mutate func(client.Object)
	}

	cases := []refCase{
		{
			name: "milestone-projectref",
			object: func() client.Object {
				return &tideprojectv1alpha3.Milestone{
					ObjectMeta: metav1.ObjectMeta{Name: "immut-ms", Namespace: ns},
					Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: "project-a"},
				}
			},
			mutate: func(o client.Object) { o.(*tideprojectv1alpha3.Milestone).Spec.ProjectRef = "project-b" },
		},
		{
			name: "phase-milestoneref",
			object: func() client.Object {
				return &tideprojectv1alpha3.Phase{
					ObjectMeta: metav1.ObjectMeta{Name: "immut-ph", Namespace: ns},
					Spec:       tideprojectv1alpha3.PhaseSpec{MilestoneRef: "milestone-a"},
				}
			},
			mutate: func(o client.Object) { o.(*tideprojectv1alpha3.Phase).Spec.MilestoneRef = "milestone-b" },
		},
		{
			name: "plan-phaseref",
			object: func() client.Object {
				return &tideprojectv1alpha3.Plan{
					ObjectMeta: metav1.ObjectMeta{Name: "immut-plan", Namespace: ns},
					Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "phase-a"},
				}
			},
			mutate: func(o client.Object) { o.(*tideprojectv1alpha3.Plan).Spec.PhaseRef = "phase-b" },
		},
		{
			name: "task-planref",
			object: func() client.Object {
				return &tideprojectv1alpha3.Task{
					ObjectMeta: metav1.ObjectMeta{Name: "immut-task", Namespace: ns},
					Spec: tideprojectv1alpha3.TaskSpec{
						PlanRef:             "plan-a",
						PromptPath:          "envelopes/immut/task.json",
						FilesTouched:        []string{"immut.go"},
						DeclaredOutputPaths: []string{"immut.go"},
					},
				}
			},
			mutate: func(o client.Object) { o.(*tideprojectv1alpha3.Task).Spec.PlanRef = "plan-b" },
		},
		// Wave.Spec.ProjectRef carries the same CEL rule, but the D-B1 webhook
		// already rejects every client-applied Wave outright ("the
		// WaveReconciler is the sole producer"), so no client Update can ever
		// reach the CEL layer to exercise it here — the rule stays as
		// defense-in-depth behind the webhook.
	}

	for i := range cases {
		tc := cases[i]
		It("rejects a post-create mutation of "+tc.name, func() {
			obj := tc.object()
			Expect(client.IgnoreAlreadyExists(k8sClient.Create(ctx, obj))).To(Succeed())
			// Live reconcilers write these objects concurrently (conditions,
			// label backfills) — retry past resourceVersion conflicts until the
			// API's verdict on the re-point itself is unambiguous.
			Eventually(func(g Gomega) {
				fresh := tc.object()
				g.Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(fresh), fresh)).To(Succeed())
				tc.mutate(fresh)
				err := k8sClient.Update(ctx, fresh)
				g.Expect(err).To(HaveOccurred(), "re-pointed parent ref must be rejected by CEL")
				g.Expect(err.Error()).To(ContainSubstring("immutable"))
			}, "10s", "200ms").Should(Succeed())
		})
	}
})
