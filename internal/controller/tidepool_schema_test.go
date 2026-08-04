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

// tidepool_schema_test.go — Phase 56 Plan 56-01 Task 2: envtest-backed
// admission proof for the TaskSpec.Tidepool/ReduceSpec CEL rules and the
// ProjectSpec.Fanout Minimum validation. Mirrors
// verification_immutability_test.go and project_vendor_cel_test.go's
// harness shape — CEL XValidation and enum/Minimum OpenAPI-schema
// validation do NOT run under the fake client (RESEARCH Pitfall 2), so
// these specs run against the real API server envtest.Environment spins up
// in suite_test.go's shared BeforeSuite, using k8sClient (the direct,
// uncached client). Struct-shape/round-trip coverage for the same types
// lives in api/v1alpha3/schema_test.go — this file carries ONLY the
// admission-level cases per the house split.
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

// newTidepoolTask builds a minimal, otherwise-admission-valid Task carrying
// the given TidepoolSpec, honoring every required TaskSpec field (mirrors
// newVerificationImmutabilityTask's required-field shape).
func newTidepoolTask(name string, tidepool *tideprojectv1alpha3.TidepoolSpec) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
		},
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             "tidepool-schema-plan",
			FilesTouched:        []string{"src/main.go"},
			DeclaredOutputPaths: []string{"artifacts/out.txt"},
			PromptPath:          "envelopes/test/children/" + name + ".json",
			Tidepool:            tidepool,
		},
	}
}

// newFanoutProject builds a minimal, otherwise-admission-valid Project
// carrying the given FanoutConfig.
func newFanoutProject(name string, fanout *tideprojectv1alpha3.FanoutConfig) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://github.com/example/tide.git",
			Fanout:         fanout,
		},
	}
}

// newTournamentPlan builds a minimal, otherwise-admission-valid Plan
// carrying the given TournamentRequest — Plan is the smallest spec that
// carries the field (PlanSpec.PhaseRef is its only other required field).
func newTournamentPlan(name string, tournament *tideprojectv1alpha3.TournamentRequest) *tideprojectv1alpha3.Plan {
	return &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.PlanSpec{
			PhaseRef:   "tournament-schema-phase",
			Tournament: tournament,
		},
	}
}

var _ = Describe("Task.Spec.Tidepool — CEL/enum admission (Phase 56 FAN-01)", Label("envtest", "phase56", "tidepool-schema"), func() {
	ctx := context.Background()

	It("accepts a valid tidepool shape (n:3, reduce:{quorum,2})", func() {
		task := newTidepoolTask("tidepool-accept-valid", &tideprojectv1alpha3.TidepoolSpec{
			N: 3,
			Reduce: &tideprojectv1alpha3.ReduceSpec{
				Strategy:   "quorum",
				MinSuccess: 2,
			},
		})
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	})

	It("accepts a Task with no tidepool block (optional field, no regression for ordinary Tasks)", func() {
		task := newTidepoolTask("tidepool-accept-absent", nil)
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	})

	It("rejects reduce.minSuccess exceeding tidepool n", func() {
		task := newTidepoolTask("tidepool-reject-oversuccess", &tideprojectv1alpha3.TidepoolSpec{
			N: 3,
			Reduce: &tideprojectv1alpha3.ReduceSpec{
				Strategy:   "quorum",
				MinSuccess: 4,
			},
		})
		err := k8sClient.Create(ctx, task)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected CEL XValidation rejection of reduce.minSuccess > n, got: %v", err)
	})

	It("accepts a tournament reduce.strategy value (Phase 61 FAN-05)", func() {
		task := newTidepoolTask("tidepool-accept-tournament", &tideprojectv1alpha3.TidepoolSpec{
			N: 3,
			Reduce: &tideprojectv1alpha3.ReduceSpec{
				Strategy:   "tournament",
				MinSuccess: 2,
			},
		})
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	})

	It("rejects a non-enum reduce.strategy value", func() {
		task := newTidepoolTask("tidepool-reject-badstrategy", &tideprojectv1alpha3.TidepoolSpec{
			N: 3,
			Reduce: &tideprojectv1alpha3.ReduceSpec{
				Strategy:   "bogus",
				MinSuccess: 2,
			},
		})
		err := k8sClient.Create(ctx, task)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected enum-validation rejection of an unrecognized reduce.strategy, got: %v", err)
	})

	It("rejects tidepool n below the Minimum=2 floor", func() {
		task := newTidepoolTask("tidepool-reject-n1", &tideprojectv1alpha3.TidepoolSpec{N: 1})
		err := k8sClient.Create(ctx, task)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected Minimum=2 rejection of tidepool.n=1, got: %v", err)
	})

	It("rejects mutating an existing Task's tidepool n (immutable once set)", func() {
		task := newTidepoolTask("tidepool-reject-mutate-n", &tideprojectv1alpha3.TidepoolSpec{
			N: 3,
			Reduce: &tideprojectv1alpha3.ReduceSpec{
				Strategy:   "quorum",
				MinSuccess: 2,
			},
		})
		Expect(k8sClient.Create(ctx, task)).To(Succeed())

		var current tideprojectv1alpha3.Task
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), &current)).To(Succeed())
		current.Spec.Tidepool.N = 4

		err := k8sClient.Update(ctx, &current)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected CEL transition-rule rejection of a post-set tidepool.n mutation, got: %v", err)

		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	})

	// Phase 57 D-01: siblingOverrides is index-aligned to n — a mismatched
	// count is a shape error CEL must catch at admission, before expansion
	// ever runs.
	It("rejects siblingOverrides declaring a different count than n", func() {
		task := newTidepoolTask("tidepool-reject-override-count", &tideprojectv1alpha3.TidepoolSpec{
			N: 2,
			SiblingOverrides: []tideprojectv1alpha3.DispatchOverride{
				{Image: "ghcr.io/tide/cli-executor:test"},
				{Image: "ghcr.io/tide/langgraph-planner:test"},
				{Image: "ghcr.io/tide/third:test"},
			},
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
		})
		err := k8sClient.Create(ctx, task)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected CEL XValidation rejection of siblingOverrides must declare exactly n entries when present, got: %v", err)
	})

	It("accepts siblingOverrides declaring exactly n entries", func() {
		task := newTidepoolTask("tidepool-accept-override-count", &tideprojectv1alpha3.TidepoolSpec{
			N: 2,
			SiblingOverrides: []tideprojectv1alpha3.DispatchOverride{
				{Image: "ghcr.io/tide/cli-executor:test"},
				{Image: "ghcr.io/tide/langgraph-planner:test"},
			},
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
		})
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	})
})

var _ = Describe("Project.Spec.Fanout — Minimum admission (Phase 56 FAN-02)", Label("envtest", "phase56", "fanout-schema"), func() {
	ctx := context.Background()

	It("accepts a FanoutConfig with all-nil pointers", func() {
		project := newFanoutProject("fanout-accept-empty", &tideprojectv1alpha3.FanoutConfig{})
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		Expect(k8sClient.Delete(ctx, project)).To(Succeed())
	})

	It("accepts a Project with fanout omitted entirely", func() {
		project := newFanoutProject("fanout-accept-unset", nil)
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		Expect(k8sClient.Delete(ctx, project)).To(Succeed())
	})

	It("rejects maxShape=1 (Minimum=2)", func() {
		badShape := int32(1)
		project := newFanoutProject("fanout-reject-maxshape1", &tideprojectv1alpha3.FanoutConfig{
			MaxShape: &badShape,
		})
		err := k8sClient.Create(ctx, project)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected Minimum=2 rejection of fanout.maxShape=1, got: %v", err)
	})
})

var _ = Describe("Plan.Spec.Tournament — CEL floor admission (Phase 61 FAN-05)", Label("envtest", "phase61", "tournament-schema"), func() {
	ctx := context.Background()

	It("rejects Tournament.N below the Minimum=2 floor", func() {
		plan := newTournamentPlan("tournament-reject-n1", &tideprojectv1alpha3.TournamentRequest{N: 1})
		err := k8sClient.Create(ctx, plan)
		Expect(err).To(HaveOccurred())
		Expect(apierrors.IsInvalid(err)).To(BeTrue(),
			"expected Minimum=2 rejection of tournament.n=1, got: %v", err)
	})

	It("accepts Tournament.N at the floor", func() {
		plan := newTournamentPlan("tournament-accept-n3", &tideprojectv1alpha3.TournamentRequest{N: 3})
		Expect(k8sClient.Create(ctx, plan)).To(Succeed())
		Expect(k8sClient.Delete(ctx, plan)).To(Succeed())
	})

	// T-61-01 (DoS mitigation): no CEL ceiling exists on N — the
	// maxShape rail (plan 61-05) is the real ceiling, enforced at
	// dispatch admission, never CEL. This proves the deliberate absence.
	It("accepts a large Tournament.N with no CEL ceiling", func() {
		plan := newTournamentPlan("tournament-accept-n999", &tideprojectv1alpha3.TournamentRequest{N: 999})
		Expect(k8sClient.Create(ctx, plan)).To(Succeed())
		Expect(k8sClient.Delete(ctx, plan)).To(Succeed())
	})
})
