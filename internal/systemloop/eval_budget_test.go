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

// Plan 55-02 Task 2 — table-driven and fake-client tests for eval_budget.go
// (SYS-04): pool math, derived spend summation, experiment-scoped halt
// helpers.
package systemloop

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// fakeSchemeForSystemloop returns a fake controller-runtime client with the
// TIDE v1alpha3 scheme registered (mirrors internal/gates/boundary_test.go's
// fakeClientForGatesTest).
func fakeSchemeForSystemloop(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return s
}

func mkExperiment(name, namespace, projectLabel string, costCents int64) *tideprojectv1alpha3.SystemExperiment {
	exp := &tideprojectv1alpha3.SystemExperiment{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: namespace,
		},
		Spec: tideprojectv1alpha3.SystemExperimentSpec{
			ProjectRef:   projectLabel,
			CandidateRef: name + "-candidate",
			Baseline:     tideprojectv1alpha3.BaselineSnapshot{Ref: "v0"},
		},
		Status: tideprojectv1alpha3.SystemExperimentStatus{
			CostCents: costCents,
		},
	}
	if projectLabel != "" {
		owner.StampProjectLabel(exp, projectLabel)
	}
	return exp
}

// ---------- EvalHeadroom ----------

func TestEvalHeadroom(t *testing.T) {
	tests := []struct {
		name     string
		cap      int64
		spent    int64
		reserved int64
		estimate int64
		wantTrue bool
	}{
		{
			name:     "headroom exists: spent+reserved+estimate strictly under cap",
			cap:      1000,
			spent:    400,
			reserved: 300,
			estimate: 299,
			wantTrue: true,
		},
		{
			name:     "equality blocks: spent+reserved+estimate equals cap",
			cap:      1000,
			spent:    400,
			reserved: 300,
			estimate: 300,
			wantTrue: false,
		},
		{
			name:     "fail-closed: unset (zero) cap with estimate 1",
			cap:      0,
			spent:    0,
			reserved: 0,
			estimate: 1,
			wantTrue: false,
		},
		{
			name:     "fail-closed: negative cap",
			cap:      -1,
			spent:    0,
			reserved: 0,
			estimate: 0,
			wantTrue: false,
		},
		{
			name:     "fail-closed: zero cap even with all-zero spend/reserve/estimate",
			cap:      0,
			spent:    0,
			reserved: 0,
			estimate: 0,
			wantTrue: false,
		},
		{
			name:     "headroom exists: all-zero spend/reserve/estimate under a positive cap",
			cap:      1,
			spent:    0,
			reserved: 0,
			estimate: 0,
			wantTrue: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := EvalHeadroom(tt.cap, tt.spent, tt.reserved, tt.estimate)
			if got != tt.wantTrue {
				t.Errorf("EvalHeadroom(%d, %d, %d, %d) = %v, want %v", tt.cap, tt.spent, tt.reserved, tt.estimate, got, tt.wantTrue)
			}
		})
	}
}

// TestEvalHeadroom_UnsetCapFailClosed_ExplicitCase is the acceptance-criteria
// named case: EvalHeadroom(0, 0, 0, 1) must return false.
func TestEvalHeadroom_UnsetCapFailClosed_ExplicitCase(t *testing.T) {
	if EvalHeadroom(0, 0, 0, 1) {
		t.Error("expected EvalHeadroom(0, 0, 0, 1) = false (unset cap fail-closes)")
	}
}

// ---------- SumSettledEvalSpend ----------

func TestSumSettledEvalSpend_CrossProjectFiltering(t *testing.T) {
	s := fakeSchemeForSystemloop(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(
			mkExperiment("exp-a1", "default", "proj-a", 100),
			mkExperiment("exp-a2", "default", "proj-a", 250),
			mkExperiment("exp-b1", "default", "proj-b", 9999),
			mkExperiment("exp-unlabeled", "default", "", 500),
		).
		Build()

	got, err := SumSettledEvalSpend(context.Background(), c, "default", "proj-a")
	if err != nil {
		t.Fatalf("SumSettledEvalSpend: %v", err)
	}
	if got != 350 {
		t.Errorf("SumSettledEvalSpend(proj-a) = %d, want 350 (ignoring proj-b and unlabeled experiments)", got)
	}
}

func TestSumSettledEvalSpend_NoMatchingExperiments(t *testing.T) {
	s := fakeSchemeForSystemloop(t)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(mkExperiment("exp-b1", "default", "proj-b", 9999)).
		Build()

	got, err := SumSettledEvalSpend(context.Background(), c, "default", "proj-a")
	if err != nil {
		t.Fatalf("SumSettledEvalSpend: %v", err)
	}
	if got != 0 {
		t.Errorf("SumSettledEvalSpend(proj-a) = %d, want 0", got)
	}
}

// ---------- CheckEvalBudgetHalt / SetEvalBudgetHalt / ClearEvalBudgetHalt ----------

func TestCheckEvalBudgetHalt_NilSafe(t *testing.T) {
	if CheckEvalBudgetHalt(nil) {
		t.Error("expected CheckEvalBudgetHalt(nil) = false")
	}
}

func TestCheckEvalBudgetHalt_FalseWhenConditionAbsent(t *testing.T) {
	exp := mkExperiment("exp1", "default", "proj-a", 0)
	if CheckEvalBudgetHalt(exp) {
		t.Error("expected CheckEvalBudgetHalt = false when no conditions present")
	}
}

func TestSetEvalBudgetHalt_NilExp_NoOp(t *testing.T) {
	s := fakeSchemeForSystemloop(t)
	c := fake.NewClientBuilder().WithScheme(s).Build()
	if err := SetEvalBudgetHalt(context.Background(), c, nil, tideprojectv1alpha3.ReasonEvalBudgetExceeded, "msg"); err != nil {
		t.Fatalf("expected nil error for nil exp; got %v", err)
	}
}

func TestClearEvalBudgetHalt_NilExp_NoOp(t *testing.T) {
	s := fakeSchemeForSystemloop(t)
	c := fake.NewClientBuilder().WithScheme(s).Build()
	if err := ClearEvalBudgetHalt(context.Background(), c, nil); err != nil {
		t.Fatalf("expected nil error for nil exp; got %v", err)
	}
}

// TestEvalBudgetHalt_SetCheckClearRoundTrip is the primary round-trip proof:
// Set stamps True on the EXPERIMENT, Check observes it, Clear sets False.
func TestEvalBudgetHalt_SetCheckClearRoundTrip(t *testing.T) {
	s := fakeSchemeForSystemloop(t)
	exp := mkExperiment("exp1", "default", "proj-a", 0)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(exp).
		WithStatusSubresource(exp).
		Build()

	ctx := context.Background()
	key := types.NamespacedName{Namespace: "default", Name: "exp1"}

	// Initially not halted.
	var got tideprojectv1alpha3.SystemExperiment
	if err := c.Get(ctx, key, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if CheckEvalBudgetHalt(&got) {
		t.Fatal("expected CheckEvalBudgetHalt = false before Set")
	}

	// Set the halt.
	if err := SetEvalBudgetHalt(ctx, c, &got, tideprojectv1alpha3.ReasonEvalBudgetExceeded, "eval pool exhausted"); err != nil {
		t.Fatalf("SetEvalBudgetHalt: %v", err)
	}
	if err := c.Get(ctx, key, &got); err != nil {
		t.Fatalf("get after set: %v", err)
	}
	if !CheckEvalBudgetHalt(&got) {
		t.Fatal("expected CheckEvalBudgetHalt = true after Set")
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
	if cond == nil {
		t.Fatal("expected ConditionEvalBudgetHalt to be present")
	}
	if cond.Reason != tideprojectv1alpha3.ReasonEvalBudgetExceeded {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonEvalBudgetExceeded, cond.Reason)
	}
	if cond.Message != "eval pool exhausted" {
		t.Errorf("expected Message=%q; got %q", "eval pool exhausted", cond.Message)
	}

	// Clear the halt.
	if err := ClearEvalBudgetHalt(ctx, c, &got); err != nil {
		t.Fatalf("ClearEvalBudgetHalt: %v", err)
	}
	if err := c.Get(ctx, key, &got); err != nil {
		t.Fatalf("get after clear: %v", err)
	}
	if CheckEvalBudgetHalt(&got) {
		t.Fatal("expected CheckEvalBudgetHalt = false after Clear")
	}
	cond = meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
	if cond == nil || cond.Status != metav1.ConditionFalse {
		t.Errorf("expected ConditionEvalBudgetHalt=False after Clear; got %+v", cond)
	}
}

// TestClearEvalBudgetHalt_AbsentCondition_NoOp asserts Clear is a no-op (and
// does not error) when the condition was never set.
func TestClearEvalBudgetHalt_AbsentCondition_NoOp(t *testing.T) {
	s := fakeSchemeForSystemloop(t)
	exp := mkExperiment("exp1", "default", "proj-a", 0)
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(exp).
		WithStatusSubresource(exp).
		Build()

	ctx := context.Background()
	key := types.NamespacedName{Namespace: "default", Name: "exp1"}

	var got tideprojectv1alpha3.SystemExperiment
	if err := c.Get(ctx, key, &got); err != nil {
		t.Fatalf("get: %v", err)
	}
	if err := ClearEvalBudgetHalt(ctx, c, &got); err != nil {
		t.Fatalf("ClearEvalBudgetHalt: %v", err)
	}
	if err := c.Get(ctx, key, &got); err != nil {
		t.Fatalf("get after clear: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
	if cond != nil {
		t.Errorf("expected no ConditionEvalBudgetHalt to be stamped by a no-op Clear; got %+v", cond)
	}
}
