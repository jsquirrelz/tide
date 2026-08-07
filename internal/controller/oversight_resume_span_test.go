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

// Phase 62 Plan 16 Task 2: tests (TDD RED) for emitBudgetResumeSpanIfNeeded,
// the D-16 gap-closure emitter that finally makes `tide resume` produce an
// oversight.resume span. Mirrors oversight_span_test.go's in-memory exporter
// harness and span_emission_unit_test.go's shared fixtures
// (setupSpanExporter, mustTime, attrValue, testProjectUID). Plain testing.T
// functions over a fake client — no envtest needed.
package controller

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel/attribute"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// resumeTestNodeUID is a canonical, hyphenated K8s-UID-shaped fixture UID for
// the resumed node itself (distinct from testProjectUID, the owning
// Project's UID) — the key format is "<nodeUID>-<annotation value>", so
// tests need both identities to be independently recognizable in assertions.
const resumeTestNodeUID = "22222222-2222-2222-2222-222222222222"

// makeResumePhase builds a Phase owned by "resume-project" (via
// owner.LabelProject), optionally carrying AnnotationBudgetEnvelopeResumedAt
// when resumedAt is non-empty — mirrors makeEnvelopePhase's shape
// (budget_envelope_test.go) plus the resume annotation and project label
// emitBudgetResumeSpanIfNeeded needs to resolve a Project.
func makeResumePhase(name, resumedAt string) *tideprojectv1alpha3.Phase {
	ph := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
			UID:       types.UID(resumeTestNodeUID),
			Labels:    map[string]string{owner.LabelProject: "resume-project"},
		},
		Spec: tideprojectv1alpha3.PhaseSpec{MilestoneRef: "some-milestone"},
	}
	if resumedAt != "" {
		ph.Annotations = map[string]string{
			tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt: resumedAt,
		}
	}
	return ph
}

// makeResumeProject builds the "resume-project" Project fixture that
// makeResumePhase's owner.LabelProject label points at, with a
// valid-UID-shaped identity so synthesizeOversightSpan can derive a
// deterministic TraceID.
func makeResumeProject() *tideprojectv1alpha3.Project {
	return &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{Name: "resume-project", Namespace: "default", UID: types.UID(testProjectUID)},
		Spec:       tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3", TargetRepo: "https://example.com/repo.git"},
	}
}

func TestEmitBudgetResumeSpan_EmitsOnceAfterResume(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	resumedAt := "2026-08-06T10:00:00Z"
	ph := makeResumePhase("ph-resume-1", resumedAt)
	project := makeResumeProject()
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph, project).WithStatusSubresource(ph).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, ph)

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans, want exactly 1", len(spans))
	}
	span := spans[0]
	if span.Name != "oversight.resume" {
		t.Errorf("span.Name = %q, want %q", span.Name, "oversight.resume")
	}

	wantStringAttrs := map[attribute.Key]string{
		"tide.oversight.verb": "resume",
		"tide.oversight.node": "phase/ph-resume-1",
	}
	for key, want := range wantStringAttrs {
		val, ok := attrValue(span.Attributes, key)
		if !ok {
			t.Errorf("span missing attribute %q", key)
			continue
		}
		if val.AsString() != want {
			t.Errorf("attribute %q = %q, want %q", key, val.AsString(), want)
		}
	}

	humanIntervention, ok := attrValue(span.Attributes, "human_intervention")
	if !ok || !humanIntervention.AsBool() {
		t.Errorf("human_intervention attribute = %v (found=%v), want true", humanIntervention, ok)
	}
	if _, found := attrValue(span.Attributes, "tide.oversight.refund_cents"); found {
		t.Errorf("resume span unexpectedly carries tide.oversight.refund_cents (resume never refunds)")
	}

	var got tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-resume-1"}, &got); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	wantKey := resumeTestNodeUID + "-" + resumedAt
	if got.Status.BudgetResumeSpanKey != wantKey {
		t.Errorf("BudgetResumeSpanKey = %q, want %q", got.Status.BudgetResumeSpanKey, wantKey)
	}
}

func TestEmitBudgetResumeSpan_SecondReconcileIsNoOp(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	resumedAt := "2026-08-06T10:00:00Z"
	ph := makeResumePhase("ph-resume-2", resumedAt)
	project := makeResumeProject()
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph, project).WithStatusSubresource(ph).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, ph)
	if len(exp.GetSpans()) != 1 {
		t.Fatalf("setup: recorded %d spans after first call, want exactly 1", len(exp.GetSpans()))
	}

	var latest tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-resume-2"}, &latest); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	emitBudgetResumeSpanIfNeeded(context.Background(), c, &latest)

	if len(exp.GetSpans()) != 1 {
		t.Errorf("recorded %d spans after second call, want still exactly 1 (no re-emission)", len(exp.GetSpans()))
	}
}

func TestEmitBudgetResumeSpan_StillParkedEmitsNothing(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	resumedAt := "2026-08-06T10:00:00Z"
	ph := makeResumePhase("ph-resume-parked", resumedAt)
	meta.SetStatusCondition(&ph.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetExhausted,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
		LastTransitionTime: metav1.Now(),
	})
	project := makeResumeProject()
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph, project).WithStatusSubresource(ph).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, ph)

	if len(exp.GetSpans()) != 0 {
		t.Errorf("recorded %d spans, want 0 (an interleaved re-park must not be reported as a resume)", len(exp.GetSpans()))
	}
	var got tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-resume-parked"}, &got); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if got.Status.BudgetResumeSpanKey != "" {
		t.Errorf("BudgetResumeSpanKey = %q, want empty (still parked, never stamped)", got.Status.BudgetResumeSpanKey)
	}
}

func TestEmitBudgetResumeSpan_NoAnnotationEmitsNothing(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	ph := makeResumePhase("ph-resume-never", "")
	project := makeResumeProject()
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph, project).WithStatusSubresource(ph).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, ph)

	if len(exp.GetSpans()) != 0 {
		t.Errorf("recorded %d spans, want 0 (a node that was never resumed emits nothing)", len(exp.GetSpans()))
	}
}

func TestEmitBudgetResumeSpan_FreshResumeAfterRepark(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	firstResumedAt := "2026-08-06T10:00:00Z"
	ph := makeResumePhase("ph-resume-repark", firstResumedAt)
	project := makeResumeProject()
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph, project).WithStatusSubresource(ph).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, ph)
	if len(exp.GetSpans()) != 1 {
		t.Fatalf("setup: recorded %d spans after first resume, want exactly 1", len(exp.GetSpans()))
	}

	// Simulate a genuine second park-and-resume cycle: a fresh annotation
	// timestamp against the already-stamped node.
	secondResumedAt := "2026-08-06T14:00:00Z"
	var latest tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-resume-repark"}, &latest); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	latest.Annotations[tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt] = secondResumedAt
	if err := c.Update(context.Background(), &latest); err != nil {
		t.Fatalf("update phase annotation: %v", err)
	}

	emitBudgetResumeSpanIfNeeded(context.Background(), c, &latest)

	if len(exp.GetSpans()) != 2 {
		t.Fatalf("recorded %d spans after second resume, want exactly 2 (one new span)", len(exp.GetSpans()))
	}

	var got tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-resume-repark"}, &got); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	wantKey := resumeTestNodeUID + "-" + secondResumedAt
	if got.Status.BudgetResumeSpanKey != wantKey {
		t.Errorf("BudgetResumeSpanKey = %q, want %q (advanced to the new resume instant)", got.Status.BudgetResumeSpanKey, wantKey)
	}
}

func TestEmitBudgetResumeSpan_UnsupportedKindNoOp(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pl-resume",
			Namespace: "default",
			UID:       types.UID(resumeTestNodeUID),
			Annotations: map[string]string{
				tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt: "2026-08-06T10:00:00Z",
			},
		},
		Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: "some-phase"},
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(plan).WithStatusSubresource(plan).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, plan)

	if len(exp.GetSpans()) != 0 {
		t.Errorf("recorded %d spans, want 0 (envelopes and their parks only exist at Milestone/Phase)", len(exp.GetSpans()))
	}
}

func TestEmitBudgetResumeSpan_UnresolvableProjectNoOp(t *testing.T) {
	exp := setupSpanExporter(t)
	s := fakeSchemeWithAll(t)
	ph := makeResumePhase("ph-resume-no-project", "2026-08-06T10:00:00Z")
	ph.Labels = nil // no owner.LabelProject label — Project unresolvable
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ph).WithStatusSubresource(ph).Build()

	emitBudgetResumeSpanIfNeeded(context.Background(), c, ph)

	if len(exp.GetSpans()) != 0 {
		t.Errorf("recorded %d spans, want 0 (span loss preferred over an unanchored span)", len(exp.GetSpans()))
	}
	var got tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-resume-no-project"}, &got); err != nil {
		t.Fatalf("get phase: %v", err)
	}
	if got.Status.BudgetResumeSpanKey != "" {
		t.Errorf("BudgetResumeSpanKey = %q, want empty (not stamped, so a later reconcile with a resolvable Project can still emit)", got.Status.BudgetResumeSpanKey)
	}
}
