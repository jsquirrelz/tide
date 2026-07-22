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
package systemloop

import (
	"context"
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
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
