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

// Plan 62-10 Task 1 — tests for checkBudgetExhausted / setBudgetExhaustedIfNeeded.
package controller

import (
	"context"
	"strings"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

func makeEnvelopeMilestone(name string, allocatedCents int64) *tideprojectv1alpha3.Milestone {
	return &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.MilestoneSpec{
			ProjectRef: "my-project",
			Budget:     &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: allocatedCents},
		},
	}
}

func makeEnvelopePhase(name string, allocatedCents int64) *tideprojectv1alpha3.Phase {
	return &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec: tideprojectv1alpha3.PhaseSpec{
			MilestoneRef: "some-milestone",
			Budget:       &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: allocatedCents},
		},
	}
}

// ---------- checkBudgetExhausted ----------

func TestBudgetEnvelope_CheckBudgetExhausted_TrueWhenConditionPresent(t *testing.T) {
	ms := makeEnvelopeMilestone("ms-1", 1000)
	meta.SetStatusCondition(&ms.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetExhausted,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
		LastTransitionTime: metav1.Now(),
	})
	if !checkBudgetExhausted(ms) {
		t.Error("expected checkBudgetExhausted=true when condition present")
	}
}

func TestBudgetEnvelope_CheckBudgetExhausted_FalseWhenConditionAbsent(t *testing.T) {
	ms := makeEnvelopeMilestone("ms-1", 1000)
	if checkBudgetExhausted(ms) {
		t.Error("expected checkBudgetExhausted=false when no condition")
	}
}

func TestBudgetEnvelope_CheckBudgetExhausted_FalseForNilNode(t *testing.T) {
	if checkBudgetExhausted(nil) {
		t.Error("expected checkBudgetExhausted=false for nil node")
	}
}

func TestBudgetEnvelope_CheckBudgetExhausted_FalseForUnsupportedKind(t *testing.T) {
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "pl-1", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	meta.SetStatusCondition(&plan.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetExhausted,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
		LastTransitionTime: metav1.Now(),
	})
	if checkBudgetExhausted(plan) {
		t.Error("expected checkBudgetExhausted=false for a Plan (envelopes are Milestone/Phase only)")
	}
}

// ---------- setBudgetExhaustedIfNeeded ----------

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_BoundaryBlocks(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-boundary", 1000)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	// committed == allocated: the boundary blocks (strict-less-than framing,
	// matching HasHeadroom).
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-boundary"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if cond == nil {
		t.Fatal("expected BudgetExhausted condition to be set at the boundary; got nil")
	}
	if cond.Status != metav1.ConditionTrue {
		t.Errorf("expected BudgetExhausted=True; got %q", cond.Status)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonSubtreeBudgetExhausted {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonSubtreeBudgetExhausted, cond.Reason)
	}
	if !strings.Contains(cond.Message, "tide budget set") || !strings.Contains(cond.Message, "tide resume") {
		t.Errorf("expected condition Message to name both recovery commands; got %q", cond.Message)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_JustBelowBoundary_NoCondition(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-below", 1000)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	// committed == allocated - 1: no breach.
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 999, 1000, time.Now()); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-below"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted); cond != nil {
		t.Errorf("expected no BudgetExhausted condition below the boundary; got %+v", cond)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_NoEnvelope_NeverGetsCondition(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: "ms-no-envelope", Namespace: "default"},
		Spec:       tideprojectv1alpha3.MilestoneSpec{ProjectRef: "my-project"}, // no Budget
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 999999, 0, time.Now()); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-no-envelope"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted); cond != nil {
		t.Errorf("expected no BudgetExhausted condition when no envelope is configured; got %+v", cond)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_Idempotent_NoSecondPatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-idempotent", 1000)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("first setBudgetExhaustedIfNeeded: %v", err)
	}
	var afterFirst tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-idempotent"}, &afterFirst); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	rvAfterFirst := afterFirst.ResourceVersion

	// Second reconcile at the same state must NOT issue a second status patch —
	// pass a fresh copy (mirrors a fresh reconciler Get) so the object identity
	// difference cannot mask a stale-object false negative.
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, &afterFirst, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("second setBudgetExhaustedIfNeeded: %v", err)
	}
	var afterSecond tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-idempotent"}, &afterSecond); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	if afterSecond.ResourceVersion != rvAfterFirst {
		t.Errorf("expected no second patch (ResourceVersion unchanged); got %q, want %q",
			afterSecond.ResourceVersion, rvAfterFirst)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_UnsupportedKind_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "pl-1", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan).WithStatusSubresource(plan).Build()

	if err := setBudgetExhaustedIfNeeded(context.Background(), c, plan, 999999, 0, time.Now()); err != nil {
		t.Fatalf("expected nil error for unsupported kind; got %v", err)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_NilNode_NoOp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	c := fake.NewClientBuilder().WithScheme(s).Build()
	// Must not panic.
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, nil, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("expected nil error for nil node; got %v", err)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_PhaseLevel(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ph := makeEnvelopePhase("ph-1", 500)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph).WithStatusSubresource(ph).Build()

	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ph, 500, 500, time.Now()); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}
	var got tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-1"}, &got); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("expected BudgetExhausted=True on Phase; got %v", cond)
	}
	if !strings.Contains(cond.Message, "phase/ph-1") {
		t.Errorf("expected condition Message to name phase/ph-1; got %q", cond.Message)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_SpanEmission_NoProjectLabel_NoPanic(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-no-label", 1000)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	// ms carries no owner.LabelProject label — span resolution must degrade
	// gracefully (span loss) without panicking or erroring the status write.
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_SpanEmission_WithProjectLabel_NoPanic(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-with-label", 1000)
	ms.Labels = map[string]string{owner.LabelProject: "my-project"}
	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "my-project", Namespace: "default"},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git"},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms, project).WithStatusSubresource(ms).Build()

	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}
}

// ---------- resume time-fence ----------

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_PreResumeStraggler_NoStamp(t *testing.T) {
	s := fakeSchemeWithAll(t)
	resumedAt := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ms := makeEnvelopeMilestone("ms-pre-resume", 1000)
	ms.Annotations = map[string]string{
		tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt: resumedAt.Format(time.RFC3339),
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	observedAt := resumedAt.Add(-5 * time.Minute) // evidence predates the resume
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, observedAt); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-pre-resume"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	if cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted); cond != nil && cond.Status == metav1.ConditionTrue {
		t.Errorf("pre-resume straggler must NOT stamp BudgetExhausted; got %+v", cond)
	}
}

func TestBudgetEnvelope_SetBudgetExhaustedIfNeeded_PostResumeFreshBreach_Stamps(t *testing.T) {
	s := fakeSchemeWithAll(t)
	resumedAt := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ms := makeEnvelopeMilestone("ms-post-resume", 1000)
	ms.Annotations = map[string]string{
		tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt: resumedAt.Format(time.RFC3339),
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	observedAt := resumedAt.Add(5 * time.Minute) // evidence postdates the resume
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, observedAt); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-post-resume"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("fresh post-resume breach must stamp BudgetExhausted; got %v", cond)
	}
}
