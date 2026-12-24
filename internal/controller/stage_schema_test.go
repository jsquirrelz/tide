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
	"strings"
	"time"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// These test CRD validation only. Referential admission and runtime are separate gates.
func newStageSchemaFixture() *tidev1alpha3.Stage {
	project := tidev1alpha3.ScopeRef{Kind: "Project", Name: "project.example", UID: "project-uid"}
	return &tidev1alpha3.Stage{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-schema-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}},
		Spec: tidev1alpha3.StageSpec{ProjectRef: project, ParentRef: project,
			ParentAdmission: tidev1alpha3.StageParentAdmission{Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "root"},
			Title:           "Ship a verified outcome", Goal: "Produce and check the requested result"}}
}

var _ = Describe("Stage identity and authored policy schema", Label("envtest", "stage-schema"), func() {
	ctx := context.Background()
	It("preserves explicit false, zero, and empty replacement arrays", func() {
		stage := newStageSchemaFixture()
		empty := []string{}
		stage.Spec.Policy = &tidev1alpha3.StagePolicy{
			Planning:     &tidev1alpha3.StagePlanningPolicy{Enabled: new(false)},
			Verification: &tidev1alpha3.StageVerificationPolicy{Enabled: new(false), MaxRepairAttempts: new(int32(0)), BudgetCents: new(int64(0)), Commands: &empty, RequiredArtifacts: &empty},
		}
		Expect(k8sClient.Create(ctx, stage)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, stage)).To(Succeed()) })
		var got tidev1alpha3.Stage
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(stage), &got)).To(Succeed())
		Expect(got.Spec.Policy.Planning.Enabled).To(Equal(new(false)))
		Expect(got.Spec.Policy.Verification.BudgetCents).To(Equal(new(int64(0))))
		Expect(got.Spec.Policy.Verification.MaxRepairAttempts).To(Equal(new(int32(0))))
		Expect(got.Spec.Policy.Verification.Commands).NotTo(BeNil())
		Expect(*got.Spec.Policy.Verification.Commands).To(BeEmpty())
		Expect(got.Spec.Policy.Verification.RequiredArtifacts).NotTo(BeNil())
		Expect(got.Spec.Policy.Approval).To(BeNil())
	})
	It("allows a display title rename without changing identity", func() {
		stage := newStageSchemaFixture()
		Expect(k8sClient.Create(ctx, stage)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, stage)).To(Succeed()) })
		stage.Spec.Title = "Renamed outcome"
		Expect(k8sClient.Update(ctx, stage)).To(Succeed())
	})
	DescribeTable("rejects immutable membership changes", func(change func(*tidev1alpha3.Stage)) {
		stage := newStageSchemaFixture()
		Expect(k8sClient.Create(ctx, stage)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, stage)).To(Succeed()) })
		change(stage)
		Expect(apierrors.IsInvalid(k8sClient.Update(ctx, stage))).To(BeTrue())
	},
		Entry("Project incarnation", func(s *tidev1alpha3.Stage) {
			s.Spec.ProjectRef.UID = "replacement"
			s.Spec.ParentRef.UID = "replacement"
		}),
		Entry("parent incarnation", func(s *tidev1alpha3.Stage) {
			s.Spec.ParentRef = tidev1alpha3.ScopeRef{Kind: "Stage", Name: "other", UID: "other-uid"}
		}),
		Entry("parent revision", func(s *tidev1alpha3.Stage) { s.Spec.ParentAdmission.Revision++ }),
		Entry("child membership key", func(s *tidev1alpha3.Stage) { s.Spec.ParentAdmission.ChildKey = "different" }),
	)
	DescribeTable("refuses a removed failure setting by name", func(object client.Object, value any, field ...string) {
		raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(object)
		Expect(err).NotTo(HaveOccurred())
		Expect(unstructured.SetNestedField(raw, value, field...)).To(Succeed())
		manifest := &unstructured.Unstructured{Object: raw}
		kind := "Stage"
		if _, ok := object.(*tidev1alpha3.Project); ok {
			kind = "Project"
		}
		manifest.SetGroupVersionKind(tidev1alpha3.GroupVersion.WithKind(kind))
		err = client.WithFieldValidation(k8sClient, metav1.FieldValidationStrict).Create(ctx, manifest)
		if err == nil {
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, manifest)).To(Succeed()) })
		}
		Expect(err).To(MatchError(ContainSubstring("unknown field \"" + strings.Join(field, ".") + "\"")))
	},
		Entry("Project failureProfile", newVendorCELProject("removed-failure-profile", "", ""), "conservative", "spec", "failureProfile"),
		Entry("Project stageDefaults failure", newVendorCELProject("removed-default-failure", "", ""), map[string]any{"profile": "strict"}, "spec", "stageDefaults", "failure"),
		Entry("Stage policy failure", newStageSchemaFixture(), map[string]any{"profile": "strict"}, "spec", "policy", "failure"),
	)
	DescribeTable("rejects invalid identity or bounded policy", func(change func(*tidev1alpha3.Stage)) {
		stage := newStageSchemaFixture()
		change(stage)
		err := k8sClient.Create(ctx, stage)
		if err == nil {
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, stage)).To(Succeed()) })
		}
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected admission error, got %v", err)
	},
		Entry("root belongs to another Project", func(s *tidev1alpha3.Stage) { s.Spec.ParentRef.UID = "other" }),
		Entry("Task parent", func(s *tidev1alpha3.Stage) { s.Spec.ParentRef.Kind = "Task" }),
		Entry("empty UID", func(s *tidev1alpha3.Stage) { s.Spec.ProjectRef.UID = ""; s.Spec.ParentRef.UID = "" }),
		Entry("six additional repairs", func(s *tidev1alpha3.Stage) {
			s.Spec.Policy = &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{MaxRepairAttempts: new(int32(6))}}
		}),
		Entry("duration over one day", func(s *tidev1alpha3.Stage) {
			s.Spec.Policy = &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{MaxDuration: &metav1.Duration{Duration: 25 * time.Hour}}}
		}),
		Entry("zero duration", func(s *tidev1alpha3.Stage) {
			s.Spec.Policy = &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{MaxDuration: &metav1.Duration{}}}
		}),
		Entry("empty command", func(s *tidev1alpha3.Stage) {
			commands := []string{""}
			s.Spec.Policy = &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{Commands: &commands}}
		}),
		Entry("execution waits only for a plan", func(s *tidev1alpha3.Stage) {
			s.Spec.ExecutionDependencies = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "other", UID: "other"}, Revision: 1, Evidence: "plan"}}
		}),
	)
})

func stagePlanSchemaFixture() *tidev1alpha3.StagePlanBinding {
	artifact := tidev1alpha3.StageArtifactRef{Path: "plans/result.md", Commit: strings.Repeat("c", 40), SHA256: strings.Repeat("d", 64), SourceUID: "producer"}
	manifest := artifact
	manifest.Path = "plans/children.json"
	manifest.SHA256 = strings.Repeat("e", 64)
	return &tidev1alpha3.StagePlanBinding{Revision: 1, Digest: strings.Repeat("a", 64), Artifact: artifact, ChildrenManifest: manifest, ChildMode: "tasks", Acceptance: []tidev1alpha3.StageAcceptanceCriterion{{ID: "checked", Description: "Output passes its required checks"}}}
}

var _ = Describe("Stage plan and admission record schema", Label("envtest", "stage-schema"), func() {
	ctx := context.Background()
	DescribeTable("rejects invalid plan contracts", func(change func(*tidev1alpha3.StagePlanBinding)) {
		stage := newStageSchemaFixture()
		stage.Spec.Plan = stagePlanSchemaFixture()
		change(stage.Spec.Plan)
		err := k8sClient.Create(ctx, stage)
		if err == nil {
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, stage)).To(Succeed()) })
		}
		Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected invalid plan, got %v", err)
	},
		Entry("zero revision", func(p *tidev1alpha3.StagePlanBinding) { p.Revision = 0 }),
		Entry("no acceptance criteria", func(p *tidev1alpha3.StagePlanBinding) { p.Acceptance = []tidev1alpha3.StageAcceptanceCriterion{} }),
		Entry("duplicate criterion identity", func(p *tidev1alpha3.StagePlanBinding) { p.Acceptance = append(p.Acceptance, p.Acceptance[0]) }),
		Entry("unproven no-work", func(p *tidev1alpha3.StagePlanBinding) {
			p.NoWork = &tidev1alpha3.StageNoWork{Reason: "Nothing remains", EvidenceRefs: []tidev1alpha3.StageArtifactRef{}}
		}),
	)
	DescribeTable("publishes admission seals only as complete admitted records", func(pending, seal, timestamp, valid bool) {
		stage := newStageSchemaFixture()
		stage.Spec.Plan = stagePlanSchemaFixture()
		Expect(k8sClient.Create(ctx, stage)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, stage)).To(Succeed()) })
		plan := stage.Spec.Plan
		record := &tidev1alpha3.StageAdmissionRecord{Key: tidev1alpha3.StageRevisionKey{Revision: plan.Revision, PlanDigest: plan.Digest}, Artifact: plan.Artifact, Manifest: plan.ChildrenManifest, ManifestDigest: plan.ChildrenManifest.SHA256, EffectivePolicyDigest: strings.Repeat("b", 64), ChildMode: plan.ChildMode}
		if seal {
			record.Seal = strings.Repeat("f", 64)
		}
		if timestamp {
			now := metav1.Now()
			record.AdmittedAt = &now
		}
		if pending {
			stage.Status.PendingRevision = record
		} else {
			stage.Status.AdmittedRevision = record
		}
		err := k8sClient.Status().Update(ctx, stage)
		if valid {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected invalid seal publication, got %v", err)
		}
	},
		Entry("pending without a seal", true, false, false, true),
		Entry("admitted with seal and timestamp", false, true, true, true),
		Entry("seal without timestamp", false, true, false, false),
		Entry("timestamp without seal", false, false, true, false),
		Entry("unsealed admitted record", false, false, false, false),
		Entry("sealed pending record", true, true, true, false),
	)
})

var _ = Describe("Stage artifact path validation", Label("envtest", "stage-schema"), func() {
	DescribeTable("retains relative paths without traversal", func(path string, valid bool) {
		stage := newStageSchemaFixture()
		stage.Spec.Plan = stagePlanSchemaFixture()
		stage.Spec.Plan.Artifact.Path = path
		err := k8sClient.Create(context.Background(), stage)
		if err == nil {
			DeferCleanup(func() { Expect(k8sClient.Delete(context.Background(), stage)).To(Succeed()) })
		}
		if valid {
			Expect(err).NotTo(HaveOccurred())
		} else {
			Expect(apierrors.IsInvalid(err)).To(BeTrue(), "expected invalid path, got %v", err)
		}
	},
		Entry("ordinary path", "artifacts/result.md", true),
		Entry("dotfile directory", ".github/result.md", true),
		Entry("dot-prefixed name", "artifacts/..notes", true),
		Entry("absolute path", "/artifacts/result.md", false),
		Entry("parent traversal", "artifacts/../result.md", false),
		Entry("relative parent", "../result.md", false),
		Entry("dot segment", "artifacts/./result.md", false),
		Entry("trailing dot", "artifacts/.", false),
		Entry("empty segment", "artifacts//result.md", false),
		Entry("trailing slash", "artifacts/", false),
	)
})

var _ = Describe("Project topology boundary", Label("envtest", "stage-schema"), func() {
	It("refuses absent and explicit legacy spelling and keeps Stage spelling immutable", func() {
		ctx := context.Background()
		for _, mode := range []tidev1alpha3.ProjectTopologyMode{"", tidev1alpha3.TopologyModeLegacy} {
			legacy := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "topology-", Namespace: filterAdmissionNamespace}, Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git", TopologyMode: mode}}
			err := k8sClient.Create(ctx, legacy)
			if err == nil {
				DeferCleanup(func() { Expect(k8sClient.Delete(ctx, legacy)).To(Succeed()) })
			}
			Expect(err).To(HaveOccurred(), "topology %q must be refused", mode)
			Expect(err.Error()).To(ContainSubstring(`spec.topologyMode must be "stages"`))
		}
		project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "topology-", Namespace: filterAdmissionNamespace}, Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git", TopologyMode: tidev1alpha3.TopologyModeStages}}
		Expect(k8sClient.Create(ctx, project)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, project)).To(Succeed()) })
		for _, mode := range []tidev1alpha3.ProjectTopologyMode{tidev1alpha3.TopologyModeLegacy, ""} {
			changed := project.DeepCopy()
			changed.Spec.TopologyMode = mode
			err := k8sClient.Update(ctx, changed)
			Expect(err).To(HaveOccurred(), "topology change to %q must be refused", mode)
			Expect(err.Error()).To(ContainSubstring("topology mode is immutable"))
		}
	})
	It("rejects new Stage-mode Projects while admission is disabled", func() {
		ctx := context.Background()
		project := &tidev1alpha3.Project{ObjectMeta: metav1.ObjectMeta{GenerateName: "closed-stage-", Namespace: "default"}, Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git", TopologyMode: tidev1alpha3.TopologyModeStages}}
		err := k8sClient.Create(ctx, project)
		if err == nil {
			DeferCleanup(func() { Expect(k8sClient.Delete(ctx, project)).To(Succeed()) })
		}
		Expect(err).To(HaveOccurred())
		Expect(err.Error()).To(ContainSubstring("stage admission is disabled"))
	})
})

// newStageTaskSchemaFixture is a Stage-owned Task for CRD validation only.
func newStageTaskSchemaFixture() *tidev1alpha3.Task {
	return &tidev1alpha3.Task{ObjectMeta: metav1.ObjectMeta{GenerateName: "stage-task-schema-", Namespace: "default", Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: tidev1alpha3.TaskSpec{
		StageRef:   &tidev1alpha3.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "task"},
		ProjectRef: &tidev1alpha3.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"},
		PromptPath: "envelopes/task.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"artifacts/result.txt"},
	}}
}

var _ = Describe("Stage-owned Task schema", Label("envtest", "stage-schema"), func() {
	ctx := context.Background()
	fixture := newStageTaskSchemaFixture
	It("accepts Stage revision ownership and rejects later reparenting", func() {
		task := fixture()
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, task)).To(Succeed()) })
		task.Spec.StageRef.Revision++
		Expect(apierrors.IsInvalid(k8sClient.Update(ctx, task))).To(BeTrue())
	})
	It("rejects switching a legacy Task into Stage ownership", func() {
		task := fixture()
		ref, project := task.Spec.StageRef, task.Spec.ProjectRef
		task.Spec.StageRef = nil
		task.Spec.ProjectRef = nil
		task.Spec.PlanRef = "legacy"
		Expect(k8sClient.Create(ctx, task)).To(Succeed())
		DeferCleanup(func() { Expect(k8sClient.Delete(ctx, task)).To(Succeed()) })
		task.Spec.PlanRef = ""
		task.Spec.StageRef = ref
		task.Spec.ProjectRef = project
		Expect(apierrors.IsInvalid(k8sClient.Update(ctx, task))).To(BeTrue())
	})
	DescribeTable("rejects invalid Task ownership", func(change func(*tidev1alpha3.Task)) {
		task := fixture()
		change(task)
		Expect(apierrors.IsInvalid(k8sClient.Create(ctx, task))).To(BeTrue())
	},
		Entry("both owners", func(t *tidev1alpha3.Task) { t.Spec.PlanRef = "legacy" }),
		Entry("no owner", func(t *tidev1alpha3.Task) { t.Spec.StageRef = nil; t.Spec.ProjectRef = nil }),
		Entry("missing Project", func(t *tidev1alpha3.Task) { t.Spec.ProjectRef = nil }),
		Entry("foreign Project kind", func(t *tidev1alpha3.Task) { t.Spec.ProjectRef.Kind = "Stage" }),
		Entry("missing Stage UID", func(t *tidev1alpha3.Task) { t.Spec.StageRef.UID = "" }),
		Entry("legacy name dependency", func(t *tidev1alpha3.Task) { t.Spec.DependsOn = []string{"other"} }),
		Entry("plan-only execution evidence", func(t *tidev1alpha3.Task) {
			t.Spec.ExecutionDependencies = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "other", UID: "other-uid"}, Revision: 1, Evidence: "plan"}}
		}),
	)
})
