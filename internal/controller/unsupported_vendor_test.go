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

// Plan 54-03 Task 3 — unit tests for UnsupportedVendor condition helpers.
// Mirrors budget_blocked_test.go's four shapes: Set, Idempotent, Clear,
// NilSafe — plus one dispatch-path assertion tying vendorGate + resolveVendor
// together end to end. All test names carry the TestUnsupportedVendor
// prefix so `go test -run TestUnsupportedVendor` selects the full set.
package controller

import (
	"context"
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- setUnsupportedVendorCondition ----------

func TestUnsupportedVendor_Set_SetsCondition(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}

	changed := setUnsupportedVendorCondition(&task.Status.Conditions, "openai", "task")
	if !changed {
		t.Fatal("expected setUnsupportedVendorCondition to report a change on first set")
	}

	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil {
		t.Fatal("expected UnsupportedVendor condition to be set; got nil")
	}
	if cond.Status != metav1.ConditionTrue {
		t.Errorf("expected UnsupportedVendor=True; got %q", cond.Status)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonUnsupportedVendor {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonUnsupportedVendor, cond.Reason)
	}
	if !containsStr(cond.Message, "openai") {
		t.Errorf("expected condition Message to name the vendor (openai); got %q", cond.Message)
	}
	if !containsStr(cond.Message, "task") {
		t.Errorf("expected condition Message to name the level (task); got %q", cond.Message)
	}
}

func TestUnsupportedVendor_Set_Idempotent(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionUnsupportedVendor,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonUnsupportedVendor,
		Message:            "already set",
		LastTransitionTime: metav1.Now(),
	})

	changed := setUnsupportedVendorCondition(&task.Status.Conditions, "openai", "task")
	if changed {
		t.Error("expected setUnsupportedVendorCondition to report no change when already True (idempotent)")
	}

	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil || cond.Status != metav1.ConditionTrue {
		t.Errorf("expected UnsupportedVendor=True after idempotent call; got %v", cond)
	}
}

// ---------- clearUnsupportedVendorCondition ----------

func TestUnsupportedVendor_Clear_WhenTrue(t *testing.T) {
	task := &tideprojectv1alpha3.Task{}
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionUnsupportedVendor,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonUnsupportedVendor,
		Message:            "was unsupported",
		LastTransitionTime: metav1.Now(),
	})

	changed := clearUnsupportedVendorCondition(&task.Status.Conditions)
	if !changed {
		t.Fatal("expected clearUnsupportedVendorCondition to report a change when clearing True->False")
	}

	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil {
		t.Fatal("expected UnsupportedVendor condition to remain present after clear; got nil")
	}
	if cond.Status != metav1.ConditionFalse {
		t.Errorf("expected UnsupportedVendor=False after clear; got %q", cond.Status)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonVendorEnabled {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonVendorEnabled, cond.Reason)
	}
}

// TestUnsupportedVendor_NilSafe mirrors budget_blocked_test.go's nil-project
// shape: an absent (nil-slice) conditions set must not panic and must
// report no change — the caller skips the Status().Patch entirely.
func TestUnsupportedVendor_NilSafe(t *testing.T) {
	var conditions []metav1.Condition

	changed := clearUnsupportedVendorCondition(&conditions)
	if changed {
		t.Error("expected clearUnsupportedVendorCondition to report no change on an absent condition")
	}
	if len(conditions) != 0 {
		t.Errorf("expected conditions to stay empty; got %+v", conditions)
	}
}

// ---------- vendorGate dispatch-path assertion ----------

// TestUnsupportedVendor_DispatchPath_RecognizedNotEnabledVendor_ParksBenignly
// ties resolveVendor (dispatch_helpers.go) and vendorGate together the way a
// real dispatch chokepoint does: a Project configured with a
// recognized-but-not-enabled vendor ("openai") resolves to that vendor,
// vendorGate reports it not enabled, and the resulting message names both
// the vendor and the level for operator remediation.
func TestUnsupportedVendor_DispatchPath_RecognizedNotEnabledVendor_ParksBenignly(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{Vendor: "openai"},
		},
	}

	vendor := resolveVendor(project, "task", ProviderDefaults{})
	if vendor != "openai" {
		t.Fatalf("resolveVendor = %q, want %q", vendor, "openai")
	}
	if vendorGate(vendor) {
		t.Error("vendorGate(openai) = true, want false (recognized but not enabled until Phase 65 PROV-03)")
	}

	msg := unsupportedVendorMessage(vendor, "task")
	if !containsStr(msg, "openai") {
		t.Errorf("unsupportedVendorMessage = %q, want it to name the vendor (openai)", msg)
	}
	if !containsStr(msg, "task") {
		t.Errorf("unsupportedVendorMessage = %q, want it to name the level (task)", msg)
	}
}

// TestUnsupportedVendor_DispatchPath_EnabledVendor_PassesGate proves the
// happy path: the default-resolved "anthropic" vendor passes vendorGate
// cleanly.
func TestUnsupportedVendor_DispatchPath_EnabledVendor_PassesGate(t *testing.T) {
	vendor := resolveVendor(nil, "task", ProviderDefaults{})
	if vendor != "anthropic" {
		t.Fatalf("resolveVendor(nil project) = %q, want %q (D-02 compiled fallback)", vendor, "anthropic")
	}
	if !vendorGate(vendor) {
		t.Error("vendorGate(anthropic) = false, want true (the one enabled vendor today)")
	}
}

// ---------- vendorGateCheck real-Patch-path regression (CR-01) ----------

// TestVendorGateCheck_ClearPath_PersistsThroughRealPatch is the CR-01
// regression: proves clearUnsupportedVendorCondition's caller-visible
// change is actually persisted by Status().Patch against a real client,
// not just mutated on the in-memory obj. A bare-struct assertion (as the
// tests above use) cannot catch the before-snapshot-taken-after-mutation
// ordering bug — this test routes through vendorGateCheck's enabled-vendor
// (recover) branch against a fake client with a status subresource and
// re-Gets the object, mirroring budget_blocked_test.go's
// TestSetBudgetBlockedIfNeeded_CapRaised_ClearsCondition shape.
func TestVendorGateCheck_ClearPath_PersistsThroughRealPatch(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	// Pre-stamp the condition as True (was previously parked on an
	// unsupported vendor).
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionUnsupportedVendor,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonUnsupportedVendor,
		Message:            "was unsupported",
		LastTransitionTime: metav1.Now(),
	})
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	parked, _, err := vendorGateCheck(context.Background(), c, nil, task, &task.Status.Conditions, "anthropic", "task")
	if err != nil {
		t.Fatalf("vendorGateCheck: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false for an enabled vendor")
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-task"}, &got); err != nil {
		t.Fatalf("get task: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil {
		t.Fatal("expected UnsupportedVendor condition to remain present after clear; got nil")
	}
	if cond.Status != metav1.ConditionFalse {
		t.Errorf("CR-01 regression: expected UnsupportedVendor=False persisted via real Patch; got %q", cond.Status)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonVendorEnabled {
		t.Errorf("expected Reason=%q; got %q", tideprojectv1alpha3.ReasonVendorEnabled, cond.Reason)
	}
}
