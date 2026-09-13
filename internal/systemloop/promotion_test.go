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

// Plan 55-06 Task 1 — unit tests (fake client, v1alpha3 scheme) for
// ApplyPromotion/ApplyRollback: the by-kind mechanism split, the
// record-before-apply ordering, and the exact-tier recorded-lookup
// round trip (SC2).
//
// Plan 55-06 Task 2 appends a second, Ginkgo-style block below the plain
// stdlib-testing block above (both styles already coexist across this
// package's other test files — mirroring, not duplicating, that split
// within a single file here since this is where the plan's own <files>
// list keeps ApplyPromotion/ApplyRollback's full coverage together):
// envtest specs proving the AwaitingApproval/Succeeded human-decision arms
// (experiment_controller.go) end to end — approve-consumes-and-promotes,
// reject-consumes-and-terminates, rollback-consumes-and-reverts, the
// no-annotation permanent park, and the approval-replay no-op.
package systemloop

import (
	"context"
	"errors"
	"reflect"
	"testing"

	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
)

// promotionTestScheme mirrors billing_halt_test.go's fakeSchemeWithAll
// shape, scoped to what this file's fake client needs.
func promotionTestScheme(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

// metav1ObjectMeta is a one-line ObjectMeta builder to keep this file's
// fixture constructors compact.
func metav1ObjectMeta(name, namespace string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Name: name, Namespace: namespace}
}

func newPromotionTestProject(name string) *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1ObjectMeta(name, "default"),
		Spec: tideprojectv1alpha3.ProjectSpec{
			SchemaRevision: "v1alpha3",
			TargetRepo:     "https://example.com/repo.git",
		},
	}
}

func newPromotionTestExperiment(name string) *tideprojectv1alpha3.SystemExperiment {
	return &tideprojectv1alpha3.SystemExperiment{
		ObjectMeta: metav1ObjectMeta(name, "default"),
		Spec: tideprojectv1alpha3.SystemExperimentSpec{
			ProjectRef:   "proj",
			CandidateRef: "cand",
			Baseline:     tideprojectv1alpha3.BaselineSnapshot{Ref: "v0"},
		},
	}
}

func newPromotionTestCandidate(kind string, target *tideprojectv1alpha3.PromotionTarget) *tideprojectv1alpha3.SystemCandidate {
	return &tideprojectv1alpha3.SystemCandidate{
		ObjectMeta: metav1ObjectMeta("cand", "default"),
		Spec: tideprojectv1alpha3.SystemCandidateSpec{
			ProjectRef:   "proj",
			Kind:         kind,
			Version:      "v1",
			ChangedPaths: []string{"internal/systemloop/promotion.go"},
			Target:       target,
		},
	}
}

func newPromotionFakeClient(t *testing.T, exp *tideprojectv1alpha3.SystemExperiment, project *tideprojectv1alpha3.Project) client.Client {
	t.Helper()
	return fake.NewClientBuilder().WithScheme(promotionTestScheme(t)).
		WithObjects(exp, project).
		WithStatusSubresource(exp).
		Build()
}

// ---------- ApplyPromotion: config/runtime kind, levelsPatch mechanism ----------

func TestPromotion_ConfigKind_NilLevelCreatesConfigAndRecordsNilPrevious(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "task", Field: "model", Value: "claude-sonnet-4-6",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}

	if project.Spec.Subagent.Levels.Task == nil {
		t.Fatal("expected Levels.Task to be allocated")
	}
	if got := project.Spec.Subagent.Levels.Task.Model; got != "claude-sonnet-4-6" {
		t.Errorf("Levels.Task.Model = %q, want claude-sonnet-4-6", got)
	}

	if exp.Status.Promotion == nil {
		t.Fatal("expected Status.Promotion to be recorded")
	}
	if exp.Status.Promotion.Mechanism != promotionMechanismLevelsPatch {
		t.Errorf("Mechanism = %q, want levelsPatch", exp.Status.Promotion.Mechanism)
	}
	if exp.Status.Promotion.PreviousValue != nil {
		t.Errorf("PreviousValue = %v, want nil (field was unset pre-promotion)", *exp.Status.Promotion.PreviousValue)
	}
	if exp.Status.Promotion.AppliedAt == nil {
		t.Error("expected AppliedAt to be stamped")
	}

	// Persisted, not just in-memory.
	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "proj"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProject.Spec.Subagent.Levels.Task == nil || gotProject.Spec.Subagent.Levels.Task.Model != "claude-sonnet-4-6" {
		t.Errorf("persisted project Levels.Task.Model = %+v, want claude-sonnet-4-6", gotProject.Spec.Subagent.Levels.Task)
	}
}

func TestPromotion_ConfigKind_ExistingValueRecordsPreviousValue(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	project.Spec.Subagent.Levels.Task = &tideprojectv1alpha3.LevelConfig{Model: "claude-haiku-4-5"}
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "task", Field: "model", Value: "claude-sonnet-4-6",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}

	if got := project.Spec.Subagent.Levels.Task.Model; got != "claude-sonnet-4-6" {
		t.Errorf("Levels.Task.Model = %q, want claude-sonnet-4-6", got)
	}
	if exp.Status.Promotion.PreviousValue == nil || *exp.Status.Promotion.PreviousValue != "claude-haiku-4-5" {
		t.Errorf("PreviousValue = %v, want pointer to claude-haiku-4-5", exp.Status.Promotion.PreviousValue)
	}
}

func TestPromotion_FieldRouting_VendorAndImage(t *testing.T) {
	for _, tc := range []struct {
		field string
		value string
		get   func(*tideprojectv1alpha3.LevelConfig) string
	}{
		{"vendor", "openai", func(l *tideprojectv1alpha3.LevelConfig) string { return l.Vendor }},
		{"image", "ghcr.io/example/subagent:v2", func(l *tideprojectv1alpha3.LevelConfig) string { return l.Image }},
	} {
		t.Run(tc.field, func(t *testing.T) {
			exp := newPromotionTestExperiment("exp")
			project := newPromotionTestProject("proj")
			candidate := newPromotionTestCandidate("runtime", &tideprojectv1alpha3.PromotionTarget{
				Level: "plan", Field: tc.field, Value: tc.value,
			})
			c := newPromotionFakeClient(t, exp, project)

			if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
				t.Fatalf("ApplyPromotion: %v", err)
			}
			if got := tc.get(project.Spec.Subagent.Levels.Plan); got != tc.value {
				t.Errorf("Levels.Plan.%s = %q, want %q", tc.field, got, tc.value)
			}
			if exp.Status.Promotion.Field != tc.field {
				t.Errorf("Promotion.Field = %q, want %q", exp.Status.Promotion.Field, tc.field)
			}
		})
	}
}

func TestPromotion_UnknownField_ReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "task", Field: "bogus", Value: "x",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err == nil {
		t.Fatal("expected an error for an unknown Target.Field, got nil")
	}
}

func TestPromotion_UnknownLevel_ReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "bogus", Field: "model", Value: "x",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err == nil {
		t.Fatal("expected an error for an unknown Target.Level, got nil")
	}
}

// ---------- ApplyPromotion: template/prompt kind, git mechanism ----------

func TestPromotion_TemplateKind_RecordsGitMechanismNoProjectWrite(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	preSpec := project.Spec.DeepCopy()
	candidate := newPromotionTestCandidate("template", nil)
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}

	if exp.Status.Promotion == nil || exp.Status.Promotion.Mechanism != promotionMechanismGit {
		t.Fatalf("Promotion = %+v, want Mechanism=git", exp.Status.Promotion)
	}
	if exp.Status.Promotion.AppliedAt == nil {
		t.Error("expected AppliedAt to be stamped")
	}
	if !reflect.DeepEqual(*preSpec, project.Spec) {
		t.Errorf("project.Spec mutated by a template-kind promotion: before=%+v after=%+v", *preSpec, project.Spec)
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "proj"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if !reflect.DeepEqual(*preSpec, gotProject.Spec) {
		t.Errorf("persisted project.Spec mutated by a template-kind promotion: before=%+v after=%+v", *preSpec, gotProject.Spec)
	}
}

func TestPromotion_PromptKind_RecordsGitMechanism(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("prompt", nil)
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}
	if exp.Status.Promotion == nil || exp.Status.Promotion.Mechanism != promotionMechanismGit {
		t.Fatalf("Promotion = %+v, want Mechanism=git", exp.Status.Promotion)
	}
}

func TestPromotion_UnknownCandidateKind_ReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("bogus", nil)
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err == nil {
		t.Fatal("expected an error for an unknown SystemCandidate.Spec.Kind, got nil")
	}
}

func TestPromotion_ConfigKind_NilTarget_ReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("config", nil)
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err == nil {
		t.Fatal("expected an error for a config-kind candidate with a nil Target, got nil")
	}
}

// ---------- ApplyRollback: levelsPatch mechanism ----------

func TestRollback_LevelsPatch_RestoresPreviousValue(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	project.Spec.Subagent.Levels.Task = &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"}
	previous := "claude-haiku-4-5"
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
		Mechanism: promotionMechanismLevelsPatch, Level: "task", Field: "model",
		Value: "claude-sonnet-4-6", PreviousValue: &previous,
	}
	c := newPromotionFakeClient(t, exp, project)

	msg, err := ApplyRollback(context.Background(), c, exp, project)
	if err != nil {
		t.Fatalf("ApplyRollback: %v", err)
	}
	if msg == "" {
		t.Error("expected a non-empty rollback message")
	}
	if project.Spec.Subagent.Levels.Task == nil || project.Spec.Subagent.Levels.Task.Model != "claude-haiku-4-5" {
		t.Errorf("Levels.Task = %+v, want Model=claude-haiku-4-5", project.Spec.Subagent.Levels.Task)
	}
	if exp.Status.RolledBackAt == nil {
		t.Error("expected RolledBackAt to be stamped")
	}
}

func TestRollback_LevelsPatch_NilPreviousClearsField(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	project.Spec.Subagent.Levels.Task = &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6"}
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
		Mechanism: promotionMechanismLevelsPatch, Level: "task", Field: "model",
		Value: "claude-sonnet-4-6", PreviousValue: nil,
	}
	c := newPromotionFakeClient(t, exp, project)

	if _, err := ApplyRollback(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ApplyRollback: %v", err)
	}
	// Every field on the LevelConfig was zero pre-promotion, so a full
	// clear collapses the tier back to nil (the round-trip requirement).
	if project.Spec.Subagent.Levels.Task != nil {
		t.Errorf("Levels.Task = %+v, want nil (collapsed after clearing the only set field)", project.Spec.Subagent.Levels.Task)
	}
}

func TestRollback_LevelsPatch_NilPreviousClearsFieldButKeepsOtherFields(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	project.Spec.Subagent.Levels.Task = &tideprojectv1alpha3.LevelConfig{Model: "claude-sonnet-4-6", Vendor: "anthropic"}
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
		Mechanism: promotionMechanismLevelsPatch, Level: "task", Field: "model",
		Value: "claude-sonnet-4-6", PreviousValue: nil,
	}
	c := newPromotionFakeClient(t, exp, project)

	if _, err := ApplyRollback(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ApplyRollback: %v", err)
	}
	if project.Spec.Subagent.Levels.Task == nil {
		t.Fatal("expected Levels.Task to remain allocated (Vendor is still set)")
	}
	if project.Spec.Subagent.Levels.Task.Model != "" {
		t.Errorf("Model = %q, want empty", project.Spec.Subagent.Levels.Task.Model)
	}
	if project.Spec.Subagent.Levels.Task.Vendor != "anthropic" {
		t.Errorf("Vendor = %q, want anthropic (untouched)", project.Spec.Subagent.Levels.Task.Vendor)
	}
}

func TestRollback_MissingPromotionRecord_ReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	c := newPromotionFakeClient(t, exp, project)

	if _, err := ApplyRollback(context.Background(), c, exp, project); err == nil {
		t.Fatal("expected an error when no Promotion record exists, got nil")
	}
}

// ---------- ApplyRollback: git mechanism ----------

func TestRollback_GitMechanism_NoClusterWriteAndMessageNamesGitRevert(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	exp.Status.CandidateVersion = "v3"
	project := newPromotionTestProject("proj")
	preSpec := project.Spec.DeepCopy()
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{Mechanism: promotionMechanismGit}
	c := newPromotionFakeClient(t, exp, project)

	msg, err := ApplyRollback(context.Background(), c, exp, project)
	if err != nil {
		t.Fatalf("ApplyRollback: %v", err)
	}
	if msg == "" {
		t.Fatal("expected a non-empty message naming the git-revert instruction")
	}
	if !reflect.DeepEqual(*preSpec, project.Spec) {
		t.Errorf("project.Spec mutated by a git-mechanism rollback: before=%+v after=%+v", *preSpec, project.Spec)
	}
	if exp.Status.RolledBackAt == nil {
		t.Error("expected RolledBackAt to be stamped")
	}
}

func TestRollback_UnknownMechanism_ReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{Mechanism: "bogus"}
	c := newPromotionFakeClient(t, exp, project)

	if _, err := ApplyRollback(context.Background(), c, exp, project); err == nil {
		t.Fatal("expected an error for an unknown PromotionRecord.Mechanism, got nil")
	}
}

// ---------- round trip: promote then rollback restores byte-identical spec ----------

func TestPromotionRollback_RoundTrip_NilTier(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	preSpec := project.Spec.DeepCopy()
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "milestone", Field: "model", Value: "claude-opus-5",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}
	if reflect.DeepEqual(*preSpec, project.Spec) {
		t.Fatal("expected project.Spec to differ after promotion")
	}

	if _, err := ApplyRollback(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ApplyRollback: %v", err)
	}
	if !reflect.DeepEqual(*preSpec, project.Spec) {
		t.Errorf("round trip mismatch (nil-tier): before=%+v after=%+v", *preSpec, project.Spec)
	}
}

func TestPromotionRollback_RoundTrip_SetTier(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	project.Spec.Subagent.Levels.Phase = &tideprojectv1alpha3.LevelConfig{
		Model: "claude-haiku-4-5", Vendor: "anthropic",
	}
	preSpec := project.Spec.DeepCopy()
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "phase", Field: "model", Value: "claude-sonnet-4-6",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}
	if reflect.DeepEqual(*preSpec, project.Spec) {
		t.Fatal("expected project.Spec to differ after promotion")
	}

	if _, err := ApplyRollback(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ApplyRollback: %v", err)
	}
	if !reflect.DeepEqual(*preSpec, project.Spec) {
		t.Errorf("round trip mismatch (set-tier): before=%+v after=%+v", *preSpec, project.Spec)
	}
}

// ---------- ReapplyPromotion: the record-landed/apply-lost retry half ----------

func TestReapplyPromotion_AppliesFromRecordWhenSpecPatchNeverLanded(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
		Mechanism: promotionMechanismLevelsPatch,
		Level:     "task",
		Field:     "model",
		Value:     "claude-sonnet-4-6",
	}
	// Project spec deliberately untouched — the crash-between-record-and-apply state.
	project := newPromotionTestProject("proj")
	c := newPromotionFakeClient(t, exp, project)

	if err := ReapplyPromotion(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ReapplyPromotion: %v", err)
	}

	var gotProject tideprojectv1alpha3.Project
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "proj"}, &gotProject); err != nil {
		t.Fatalf("get project: %v", err)
	}
	if gotProject.Spec.Subagent.Levels.Task == nil || gotProject.Spec.Subagent.Levels.Task.Model != "claude-sonnet-4-6" {
		t.Errorf("persisted Levels.Task = %+v, want Model=claude-sonnet-4-6 applied from the record", gotProject.Spec.Subagent.Levels.Task)
	}
}

func TestReapplyPromotion_IdempotentWhenFirstApplyLanded(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	candidate := newPromotionTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
		Level: "task", Field: "model", Value: "claude-sonnet-4-6",
	})
	c := newPromotionFakeClient(t, exp, project)

	if err := ApplyPromotion(context.Background(), c, exp, candidate, project); err != nil {
		t.Fatalf("ApplyPromotion: %v", err)
	}
	postApply := project.Spec.DeepCopy()

	if err := ReapplyPromotion(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ReapplyPromotion: %v", err)
	}
	if !reflect.DeepEqual(*postApply, project.Spec) {
		t.Errorf("re-apply after a landed apply must be a no-op: before=%+v after=%+v", *postApply, project.Spec)
	}
}

func TestReapplyPromotion_GitMechanismIsNoOp(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{Mechanism: promotionMechanismGit}
	project := newPromotionTestProject("proj")
	preSpec := project.Spec.DeepCopy()
	c := newPromotionFakeClient(t, exp, project)

	if err := ReapplyPromotion(context.Background(), c, exp, project); err != nil {
		t.Fatalf("ReapplyPromotion (git mechanism): %v", err)
	}
	if !reflect.DeepEqual(*preSpec, project.Spec) {
		t.Errorf("git-mechanism re-apply must never write the cluster: before=%+v after=%+v", *preSpec, project.Spec)
	}
}

func TestReapplyPromotion_MissingRecordReturnsError(t *testing.T) {
	exp := newPromotionTestExperiment("exp")
	project := newPromotionTestProject("proj")
	c := newPromotionFakeClient(t, exp, project)

	if err := ReapplyPromotion(context.Background(), c, exp, project); err == nil {
		t.Fatal("expected error when no Promotion record exists")
	}
}

// ---------- patchRejected: terminal-write-before-consume ordering ----------

func TestPatchRejected_DecisionSurvivesAnnotationConsumeFailure(t *testing.T) {
	// The terminal Rejected status write lands BEFORE the annotation
	// consume, so a failed consume patch (crash window) leaves the
	// operator's decision recorded — the retry finds a terminal phase,
	// never a silently-dropped reject.
	exp := newPromotionTestExperiment("exp")
	exp.Annotations = map[string]string{gates.AnnotationReject: "regressed"}
	project := newPromotionTestProject("proj")

	s := promotionTestScheme(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(exp, project).
		WithStatusSubresource(exp).
		WithInterceptorFuncs(interceptor.Funcs{
			// Intercepts main-resource patches only — Status().Patch routes
			// through SubResourcePatch and lands untouched.
			Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*tideprojectv1alpha3.SystemExperiment); ok {
					return errors.New("injected annotation-consume failure")
				}
				return cl.Patch(ctx, obj, patch, opts...)
			},
		}).
		Build()

	r := &ExperimentReconciler{Client: c, Scheme: s}
	if _, err := r.patchRejected(context.Background(), exp, "regressed"); err == nil {
		t.Fatal("expected the injected annotation-consume failure to surface")
	}

	var got tideprojectv1alpha3.SystemExperiment
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "exp"}, &got); err != nil {
		t.Fatalf("get experiment: %v", err)
	}
	if got.Status.Phase != tideprojectv1alpha3.SystemExperimentPhaseRejected {
		t.Fatalf("Status.Phase = %q, want Rejected — the decision must land before the consume", got.Status.Phase)
	}
	if got.Status.ExitReason != "regressed" {
		t.Errorf("ExitReason = %q, want regressed", got.Status.ExitReason)
	}
}

// ===========================================================================
// Plan 55-06 Task 2 — envtest specs for the AwaitingApproval/Succeeded
// human-decision arms (experiment_controller.go).
// ===========================================================================

// newApprovalTestCandidate builds a SystemCandidate for the specs below;
// ObjectMeta and ProjectRef are stamped by reachAwaitingApproval.
func newApprovalTestCandidate(kind string, target *tideprojectv1alpha3.PromotionTarget) *tideprojectv1alpha3.SystemCandidate {
	return &tideprojectv1alpha3.SystemCandidate{
		Spec: tideprojectv1alpha3.SystemCandidateSpec{
			Kind:         kind,
			Version:      "v1",
			ChangedPaths: []string{"internal/subagent/anthropic/subagent.go"},
			Target:       target,
		},
	}
}

// reachAwaitingApproval creates a project/candidate/experiment triple (reusing
// experiment_controller_test.go's newTestExperimentProject/newTestExperiment
// fixtures — same package), adds the finalizer via one real Reconcile pass,
// then force-patches Status.Phase directly to AwaitingApproval — these specs
// test the approval/reject/rollback arms in isolation from the
// Pending-phase dispatch pipeline 55-04/55-05 already cover (no admission
// webhook exists on SystemExperiment to reject a direct phase patch, per
// suite_test.go's own doc comment).
func reachAwaitingApproval(candidate *tideprojectv1alpha3.SystemCandidate, expName string) (*ExperimentReconciler, *tideprojectv1alpha3.SystemExperiment, *tideprojectv1alpha3.Project) {
	project := newTestExperimentProject(expName+"-proj", 10000)
	Expect(k8sClient.Create(ctx, project)).To(Succeed())

	candidate.ObjectMeta = metav1.ObjectMeta{Name: expName + "-cand", Namespace: "default"}
	candidate.Spec.ProjectRef = project.Name
	Expect(k8sClient.Create(ctx, candidate)).To(Succeed())

	exp := newTestExperiment(expName, project.Name, candidate.Name)
	Expect(k8sClient.Create(ctx, exp)).To(Succeed())

	deps := newTestExperimentDeps("tide-verifier:test", 50)
	r := &ExperimentReconciler{Client: k8sClient, Scheme: k8sClient.Scheme(), Deps: deps}
	_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
	Expect(err).NotTo(HaveOccurred())

	var got tideprojectv1alpha3.SystemExperiment
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
	phasePatch := client.MergeFrom(got.DeepCopy())
	got.Status.Phase = tideprojectv1alpha3.LevelPhaseAwaitingApproval
	// Mirror what dispatch() records alongside the Running transition: the
	// promotable-surface snapshot the approve arm promotes from
	// (ApplyPromotionFromSnapshot — never a live-candidate re-read).
	got.Status.CandidateKind = candidate.Spec.Kind
	got.Status.CandidateTarget = candidate.Spec.Target.DeepCopy()
	got.Status.CandidateVersion = candidate.Spec.Version
	Expect(k8sClient.Status().Patch(ctx, &got, phasePatch)).To(Succeed())

	return r, &got, project
}

var _ = Describe("ExperimentReconciler AwaitingApproval/Succeeded human-decision arms", func() {
	It("applies the promotion, consumes the approve annotation, and reaches Succeeded", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-approve")

		annoPatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, annoPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		Expect(got.Status.Promotion).NotTo(BeNil())
		Expect(got.Status.Promotion.Mechanism).To(Equal("levelsPatch"))
		Expect(got.Annotations).NotTo(HaveKey(gates.AnnotationApprovePrefix + "system"))

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Task).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Task.Model).To(Equal("claude-sonnet-4-6"))
	})

	It("promotes the dispatch-time snapshot, never a candidate mutated after the evidence was recorded (bait-and-switch defense)", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-baitswitch")

		// Mutate the LIVE candidate between the AwaitingApproval park and
		// the human approve — the evidence covered claude-sonnet-4-6; the
		// switched value was never evaluated and must never land.
		candPatch := client.MergeFrom(candidate.DeepCopy())
		candidate.Spec.Target.Value = "evil-unevaluated-model"
		Expect(k8sClient.Patch(ctx, candidate, candPatch)).To(Succeed())

		annoPatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, annoPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		Expect(got.Status.Promotion).NotTo(BeNil())
		Expect(got.Status.Promotion.Value).To(Equal("claude-sonnet-4-6"))

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Task).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Task.Model).To(Equal("claude-sonnet-4-6"))
	})

	It("falls back to resolving the live candidate for legacy experiments that predate the snapshot fields", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "plan", Field: "model", Value: "claude-haiku-4-5",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-legacy")

		// Strip the snapshot the helper stamped — a pre-snapshot object
		// parked at AwaitingApproval by an older manager.
		stripPatch := client.MergeFrom(exp.DeepCopy())
		exp.Status.CandidateKind = ""
		exp.Status.CandidateTarget = nil
		Expect(k8sClient.Status().Patch(ctx, exp, stripPatch)).To(Succeed())

		annoPatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, annoPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Plan).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Plan.Model).To(Equal("claude-haiku-4-5"))
	})

	It("re-applies a recorded-but-unapplied promotion FROM THE RECORD on approve retry (crash window between record and apply)", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-reapply")

		// Simulate ApplyPromotion's crash window: the PromotionRecord landed
		// on status, the Project spec patch never did.
		recordPatch := client.MergeFrom(exp.DeepCopy())
		exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
			Mechanism: "levelsPatch", Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		}
		Expect(k8sClient.Status().Patch(ctx, exp, recordPatch)).To(Succeed())

		annoPatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, annoPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

		// The miss is repaired: Project.Spec now carries the recorded value —
		// never a Succeeded stamp over an unmutated spec.
		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Task).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Task.Model).To(Equal("claude-sonnet-4-6"))
	})

	It("completes a crash-interrupted approve (promotion recorded, annotation already consumed) to Succeeded with no annotation at all", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-inflight")

		// Simulate the WR-04 crash window: the approve annotation was
		// consumed one-shot, the promotion was recorded (and possibly
		// applied), then the Succeeded status write failed. The retry
		// reconcile sees NO annotation — it must still finish the sequence,
		// never park the experiment at AwaitingApproval forever.
		recordPatch := client.MergeFrom(exp.DeepCopy())
		exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
			Mechanism: "levelsPatch", Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		}
		Expect(k8sClient.Status().Patch(ctx, exp, recordPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &gotProject)).To(Succeed())
		Expect(gotProject.Spec.Subagent.Levels.Task).NotTo(BeNil())
		Expect(gotProject.Spec.Subagent.Levels.Task.Model).To(Equal("claude-sonnet-4-6"))
	})

	It("does not let a late reject cancel an in-flight approve whose promotion is already recorded", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, _ := reachAwaitingApproval(candidate, "exp-latereject")

		recordPatch := client.MergeFrom(exp.DeepCopy())
		exp.Status.Promotion = &tideprojectv1alpha3.PromotionRecord{
			Mechanism: "levelsPatch", Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		}
		Expect(k8sClient.Status().Patch(ctx, exp, recordPatch)).To(Succeed())

		// A reject arriving inside the crash window must not win: the
		// promotion may already be applied to Project.Spec, and a Rejected
		// terminal has no rollback arm — completing the approve preserves
		// the sanctioned rollback path.
		annoPatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationReject: "too late"}
		Expect(k8sClient.Patch(ctx, exp, annoPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		// Ignored, not consumed — the annotation stays as a visible trace.
		Expect(got.Annotations).To(HaveKeyWithValue(gates.AnnotationReject, "too late"))
	})

	It("rejects with Phase=Rejected and ExitReason=reason, consumes the reject annotation, applies no promotion", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-reject")
		preProject := project.DeepCopy()

		annoPatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationReject: "candidate regressed cost"}
		Expect(k8sClient.Patch(ctx, exp, annoPatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.SystemExperimentPhaseRejected))
		Expect(got.Status.ExitReason).To(Equal("candidate regressed cost"))
		Expect(got.Status.Promotion).To(BeNil())
		Expect(got.Annotations).NotTo(HaveKey(gates.AnnotationReject))

		var gotProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &gotProject)).To(Succeed())
		Expect(reflect.DeepEqual(preProject.Spec, gotProject.Spec)).To(BeTrue())
	})

	It("stays parked with no requeue when no annotation is present", func() {
		candidate := newApprovalTestCandidate("prompt", nil)
		r, exp, _ := reachAwaitingApproval(candidate, "exp-noannotation")

		res, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())
		// RequeueAfter is the modern zero-value check for "no requeue
		// scheduled" — the deprecated boolean Requeue field (staticcheck
		// SA1019) is redundant with it and always false when RequeueAfter
		// is zero, so it is not separately asserted.
		Expect(res.RequeueAfter).To(BeZero())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseAwaitingApproval))
	})

	It("round trip: promote via annotation then rollback via annotation restores Project.Spec.Subagent", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "phase", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-roundtrip")

		var preProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &preProject)).To(Succeed())
		preSpec := preProject.Spec.DeepCopy()

		approvePatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, approvePatch)).To(Succeed())

		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var succeeded tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &succeeded)).To(Succeed())
		Expect(succeeded.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

		var midProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &midProject)).To(Succeed())
		Expect(reflect.DeepEqual(*preSpec, midProject.Spec)).To(BeFalse())

		rollbackPatch := client.MergeFrom(succeeded.DeepCopy())
		succeeded.Annotations = map[string]string{tideprojectv1alpha3.AnnotationSystemRollback: "true"}
		Expect(k8sClient.Patch(ctx, &succeeded, rollbackPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var rolledBack tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &rolledBack)).To(Succeed())
		Expect(rolledBack.Status.Phase).To(Equal(tideprojectv1alpha3.SystemExperimentPhaseRolledBack))
		Expect(rolledBack.Status.RolledBackAt).NotTo(BeNil())
		Expect(rolledBack.Annotations).NotTo(HaveKey(tideprojectv1alpha3.AnnotationSystemRollback))

		var postProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &postProject)).To(Succeed())
		Expect(reflect.DeepEqual(*preSpec, postProject.Spec)).To(BeTrue())
	})

	// ApplyRollback reverts the Project spec and persists RolledBackAt, then
	// the one-shot rollback annotation is consumed in its own patch, and only
	// then does the terminal status write land. reconcileSucceeded gated
	// solely on that annotation, so a failure between the consume and the
	// terminal write left the arm permanently unreachable: the Project is
	// really rolled back while the experiment reads Succeeded /
	// "promotion approved and applied" forever. Status.RolledBackAt is
	// persisted BEFORE the consume precisely so it can serve as the resume
	// detector — it just had no readers.
	It("completes a rollback whose terminal write was lost after the annotation was consumed", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "phase", Field: "model", Value: "claude-sonnet-4-6",
		})
		r, exp, project := reachAwaitingApproval(candidate, "exp-rollback-resume")

		var preProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &preProject)).To(Succeed())
		preSpec := preProject.Spec.DeepCopy()

		approvePatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, approvePatch)).To(Succeed())
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var succeeded tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &succeeded)).To(Succeed())
		Expect(succeeded.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))

		// Reproduce the interrupted state directly: the rollback was applied
		// (spec reverted, RolledBackAt stamped) and the annotation consumed,
		// but the terminal status patch never landed.
		var live tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &live)).To(Succeed())
		message, aErr := ApplyRollback(ctx, k8sClient, &succeeded, &live)
		Expect(aErr).NotTo(HaveOccurred())
		Expect(message).NotTo(BeEmpty())

		var interrupted tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &interrupted)).To(Succeed())
		Expect(interrupted.Status.RolledBackAt).NotTo(BeNil())
		Expect(interrupted.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		Expect(interrupted.Annotations).NotTo(HaveKey(tideprojectv1alpha3.AnnotationSystemRollback))

		// The Project really is reverted — the experiment must not keep
		// claiming the promotion is applied.
		var revertedProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &revertedProject)).To(Succeed())
		Expect(reflect.DeepEqual(*preSpec, revertedProject.Spec)).To(BeTrue())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.SystemExperimentPhaseRolledBack),
			"a reverted Project must not be reported as an applied promotion")

		// The recovery must not re-run the revert against a now-different spec.
		var finalProject tideprojectv1alpha3.Project
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), &finalProject)).To(Succeed())
		Expect(reflect.DeepEqual(*preSpec, finalProject.Spec)).To(BeTrue())
	})

	It("ignores a replayed approve annotation against an already-Succeeded experiment", func() {
		candidate := newApprovalTestCandidate("config", &tideprojectv1alpha3.PromotionTarget{
			Level: "task", Field: "vendor", Value: "openai",
		})
		r, exp, _ := reachAwaitingApproval(candidate, "exp-replay")

		approvePatch := client.MergeFrom(exp.DeepCopy())
		exp.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, exp, approvePatch)).To(Succeed())
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var succeeded tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &succeeded)).To(Succeed())
		Expect(succeeded.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		firstPromotion := succeeded.Status.Promotion.DeepCopy()

		// Replay: re-annotate approve-system=true against the now-Succeeded
		// experiment — reconcileSucceeded never inspects the approve
		// annotation at all, so this must be a true no-op (state unchanged,
		// annotation left untouched — proving it was ignored, not silently
		// consumed).
		replayPatch := client.MergeFrom(succeeded.DeepCopy())
		succeeded.Annotations = map[string]string{gates.AnnotationApprovePrefix + "system": "true"}
		Expect(k8sClient.Patch(ctx, &succeeded, replayPatch)).To(Succeed())

		_, err = r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(exp)})
		Expect(err).NotTo(HaveOccurred())

		var got tideprojectv1alpha3.SystemExperiment
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(exp), &got)).To(Succeed())
		Expect(got.Status.Phase).To(Equal(tideprojectv1alpha3.LevelPhaseSucceeded))
		Expect(got.Status.Promotion).To(Equal(firstPromotion))
		Expect(got.Annotations).To(HaveKeyWithValue(gates.AnnotationApprovePrefix+"system", "true"))
	})
})
