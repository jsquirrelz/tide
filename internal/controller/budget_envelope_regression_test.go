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

// Plan 62-10 Task 1 (RED-first regression) — the two ways
// setBudgetExhaustedIfNeeded could silently become an auto-clearing gate
// that lets spend through: (1) raising the envelope above committed spend
// clearing the sticky condition on its own, and (2) an unparseable resume
// fence being treated as "resumed" (fail-open) instead of fail-closed.
package controller

import (
	"context"
	"testing"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// TestBudgetEnvelopeRegression_StickyAfterRaise reproduces the
// budget_blocked.go auto-clear shape this setter must NOT have (D-12a):
// once ConditionBudgetExhausted is True, raising the envelope (making
// committed < allocated on a later reconcile, with no `tide resume` in
// between) must NOT clear the condition. Only cmd/tide/resume.go clears it.
func TestBudgetEnvelopeRegression_StickyAfterRaise(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-sticky", 1000)
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	// Breach: committed == allocated -> stamps True.
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, time.Now()); err != nil {
		t.Fatalf("initial breach: %v", err)
	}
	var breached tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-sticky"}, &breached); err != nil {
		t.Fatalf("get milestone after breach: %v", err)
	}
	if !checkBudgetExhausted(&breached) {
		t.Fatal("setup failed: expected BudgetExhausted=True after initial breach")
	}

	// Operator raises the envelope (simulated by passing a much lower
	// committed value against the same allocation) WITHOUT running
	// `tide resume` — the condition must remain True.
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, &breached, 10, 1000, time.Now()); err != nil {
		t.Fatalf("post-raise call: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-sticky"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("REGRESSION: raising the envelope must NOT auto-clear BudgetExhausted "+
			"(D-12a — only `tide resume` clears it); got condition %v", cond)
	}
}

// TestBudgetEnvelopeRegression_UnparseableAnnotationFailsClosed reproduces
// the WR-03-class hazard from billing_halt.go: an unparseable
// AnnotationBudgetEnvelopeResumedAt value must NOT be treated as "resumed"
// (which would fail OPEN and silently skip re-stamping a live breach) — it
// must fail CLOSED and stamp the condition.
func TestBudgetEnvelopeRegression_UnparseableAnnotationFailsClosed(t *testing.T) {
	s := fakeSchemeWithAll(t)
	ms := makeEnvelopeMilestone("ms-bad-annotation", 1000)
	ms.Annotations = map[string]string{
		tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt: "not-a-timestamp",
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	observedAt := time.Date(2010, 1, 1, 0, 0, 0, 0, time.UTC) // very old evidence
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, observedAt); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-bad-annotation"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("REGRESSION: unparseable resume annotation must fail CLOSED (stamp BudgetExhausted); got %v", cond)
	}
}

// TestBudgetEnvelopeRegression_ZeroObservedAtFailsClosed mirrors the
// billing_halt.go zero-jobStart fail-closed precedent: a zero observedAt
// must never be treated as "before the resume fence" (which would skip the
// stamp) — it must fail closed and stamp regardless of any resume
// annotation present.
func TestBudgetEnvelopeRegression_ZeroObservedAtFailsClosed(t *testing.T) {
	s := fakeSchemeWithAll(t)
	resumedAt := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	ms := makeEnvelopeMilestone("ms-zero-observed", 1000)
	ms.Annotations = map[string]string{
		tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt: resumedAt.Format(time.RFC3339),
	}
	c := fake.NewClientBuilder().WithScheme(s).WithObjects(ms).WithStatusSubresource(ms).Build()

	var zeroTime time.Time
	if err := setBudgetExhaustedIfNeeded(context.Background(), c, ms, 1000, 1000, zeroTime); err != nil {
		t.Fatalf("setBudgetExhaustedIfNeeded: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-zero-observed"}, &got); err != nil {
		t.Fatalf("get milestone: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("REGRESSION: zero observedAt must fail CLOSED (stamp BudgetExhausted); got %v", cond)
	}
}
