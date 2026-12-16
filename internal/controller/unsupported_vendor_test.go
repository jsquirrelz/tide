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

	batchv1 "k8s.io/api/batch/v1"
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
// recognized-but-not-enabled vendor ("amazon") resolves to that vendor,
// vendorGate reports it not enabled, and the resulting message names both
// the vendor and the level for operator remediation. (Phase 63 PROV-03
// enabled "openai" — this test's own subject is the recognized-but-not-
// enabled park, so it moved to a vendor that remains unenabled rather than
// proving nothing.)
func TestUnsupportedVendor_DispatchPath_RecognizedNotEnabledVendor_ParksBenignly(t *testing.T) {
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{Vendor: "amazon"},
		},
	}

	vendor := resolveVendor(project, "task", ProviderDefaults{})
	if vendor != "amazon" {
		t.Fatalf("resolveVendor = %q, want %q", vendor, "amazon")
	}
	if vendorGate(vendor) {
		t.Error("vendorGate(amazon) = true, want false (recognized but not enabled — no conformance record)")
	}

	msg := unsupportedVendorMessage(vendor, "task")
	for _, enabled := range []string{"anthropic", "openai"} {
		if !vendorGate(enabled) || !containsStr(msg, enabled) {
			t.Errorf("dispatch hold %q must name enabled vendor %q", msg, enabled)
		}
	}
	if !containsStr(msg, "amazon") {
		t.Errorf("unsupportedVendorMessage = %q, want it to name the vendor (amazon)", msg)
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
		t.Error("vendorGate(anthropic) = false, want true (compiled fallback)")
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

// ---------- vendorDispatchGate D-06 wiring (Phase 63 PROV-01 gap-closure) ----------
//
// checkVendorOverrideRequiresModel (dispatch_helpers.go) was implemented and
// unit-tested in plan 63-07 but had ZERO call sites outside its own tests —
// a vendor override with no explicit model dispatched unchecked. These three
// tests drive vendorDispatchGate, the shared chokepoint every one of the
// five primary dispatch sites (Milestone/Phase/Plan/Task/Project) now calls
// in place of the former resolveVendor+vendorGateCheck pair, so D-06 rides
// every one of those five call sites by construction.

// TestUnsupportedVendor_DispatchGate_NonDefaultVendorNoModel_ParksWithD06Reason is the
// RED-first regression for the wiring gap: a Project carrying a non-default
// vendor override ("openai") with NO explicit model at any tier must park
// with ConditionUnsupportedVendor carrying the DISTINCT D-06 reason
// (VendorOverrideRequiresModel — never the D-05 UnsupportedVendor reason),
// persisted through a real Status().Patch, and no Job may exist afterward.
func TestUnsupportedVendor_DispatchGate_NonDefaultVendorNoModel_ParksWithD06Reason(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{Vendor: "openai"}, // no Model set anywhere
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	parked, res, err := vendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, project, "task", ProviderDefaults{})
	if err != nil {
		t.Fatalf("vendorDispatchGate: %v", err)
	}
	if !parked {
		t.Fatal("expected parked=true for a non-default vendor override with no explicit model (D-06)")
	}
	if res.RequeueAfter <= 0 {
		t.Errorf("expected a benign RequeueAfter (park-not-fail), never a hard fail; got %+v", res)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-task"}, &got); err != nil {
		t.Fatalf("get task: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil {
		t.Fatal("expected UnsupportedVendor condition to be set")
	}
	if cond.Status != metav1.ConditionTrue {
		t.Errorf("expected UnsupportedVendor=True; got %q", cond.Status)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonVendorOverrideRequiresModel {
		t.Errorf("expected the DISTINCT D-06 reason %q, not the D-05 UnsupportedVendor reason; got %q",
			tideprojectv1alpha3.ReasonVendorOverrideRequiresModel, cond.Reason)
	}
	if !containsStr(cond.Message, "task") || !containsStr(cond.Message, "openai") {
		t.Errorf("expected condition Message to name the level and vendor; got %q", cond.Message)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 0 {
		t.Errorf("expected no Job to be created when D-06 parks the dispatch; got %d", len(jobs.Items))
	}
}

// TestUnsupportedVendor_DispatchGate_DefaultVendor_NeverTripsD06 proves the anthropic-
// default happy path is untouched: no vendor override anywhere never trips
// D-06, regardless of whether a model is configured.
func TestUnsupportedVendor_DispatchGate_DefaultVendor_NeverTripsD06(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	parked, _, err := vendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, nil, "task", ProviderDefaults{})
	if err != nil {
		t.Fatalf("vendorDispatchGate: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false for the compiled-default anthropic vendor with no override")
	}
	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond != nil && cond.Status == metav1.ConditionTrue {
		t.Errorf("expected no UnsupportedVendor condition for the default vendor; got %+v", cond)
	}
}

// ---------- verifierVendorDispatchGate D-06 wiring (Phase 63 code review WR-01) ----------
//
// The five PRIMARY dispatch sites ride vendorDispatchGate (above), but every
// verifier-tier dispatch (dispatchVerifier, dispatchVerifyPanel,
// dispatchOneFilterVerifier, dispatchTournamentPanel, plan-check,
// level-verify) resolves its vendor through the DIFFERENT
// resolveVerifierVendor/resolveVerifierModel chains and called bare
// vendorGateCheck (D-05 only) — so a chart TIDE_VERIFIER_VENDOR=openai with
// no verifier model dispatched the doomed openai:claude-<executor-borrow>
// pair instead of parking. These tests drive verifierVendorDispatchGate /
// verifierSeatVendorGate, the verifier-chain siblings of vendorDispatchGate.

// TestUnsupportedVendor_VerifierGate_ChartVerifierVendorNoModel_ParksWithD06Reason
// is the WR-01 RED-first regression: TIDE_VERIFIER_VENDOR=openai (chart tier)
// with NO verifier model anywhere — resolveVerifierModel would borrow the
// level executor's chart-default Claude model — must park with the SAME
// distinct D-06 reason the primary sites use, persisted through a real
// Status().Patch, and no Job may exist afterward. It must NEVER dispatch
// openai:claude-*.
func TestUnsupportedVendor_VerifierGate_ChartVerifierVendorNoModel_ParksWithD06Reason(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	verifyDefaults := VerifyDefaults{Vendor: "openai"} // no Model — the exact WR-01 hole
	helmDefaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}

	// Fixture invariant: the pre-fix chain really would have dispatched the
	// doomed cross-vendor pair — proving the park below is load-bearing.
	if v := resolveVerifierVendor(nil, "task", verifyDefaults, helmDefaults); v != "openai" {
		t.Fatalf("fixture invariant: resolveVerifierVendor = %q, want openai", v)
	}
	if m := resolveVerifierModel(nil, "task", verifyDefaults, helmDefaults); m != "claude-haiku-4-5" {
		t.Fatalf("fixture invariant: resolveVerifierModel = %q, want the borrowed executor Claude model", m)
	}

	parked, res, err := verifierVendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, nil, "task", verifyDefaults, helmDefaults)
	if err != nil {
		t.Fatalf("verifierVendorDispatchGate: %v", err)
	}
	if !parked {
		t.Fatal("expected parked=true: a non-default verifier vendor with no explicit verifier model must park (D-06), never dispatch openai:claude-*")
	}
	if res.RequeueAfter <= 0 {
		t.Errorf("expected a benign RequeueAfter (park-not-fail); got %+v", res)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "my-task"}, &got); err != nil {
		t.Fatalf("get task: %v", err)
	}
	cond := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil {
		t.Fatal("expected UnsupportedVendor condition to be set")
	}
	if cond.Status != metav1.ConditionTrue {
		t.Errorf("expected UnsupportedVendor=True; got %q", cond.Status)
	}
	if cond.Reason != tideprojectv1alpha3.ReasonVendorOverrideRequiresModel {
		t.Errorf("expected the DISTINCT D-06 reason %q; got %q",
			tideprojectv1alpha3.ReasonVendorOverrideRequiresModel, cond.Reason)
	}
	if !containsStr(cond.Message, "task") || !containsStr(cond.Message, "openai") {
		t.Errorf("expected condition Message to name the level and vendor; got %q", cond.Message)
	}

	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil {
		t.Fatalf("list jobs: %v", err)
	}
	if len(jobs.Items) != 0 {
		t.Errorf("expected no Job when D-06 parks the verifier dispatch; got %d", len(jobs.Items))
	}
}

// TestUnsupportedVendor_VerifierGate_ChartVerifierVendorWithVerifierModel_PassesD06
// proves the happy pair: TIDE_VERIFIER_VENDOR=openai WITH TIDE_VERIFIER_MODEL
// set (the D-08 verify-tier knobs configured together) passes D-06 and D-05
// cleanly — the self-consistent verify-tier pair dispatches.
func TestUnsupportedVendor_VerifierGate_ChartVerifierVendorWithVerifierModel_PassesD06(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	verifyDefaults := VerifyDefaults{Vendor: "openai", Model: "gpt-5.4-mini"}
	helmDefaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}

	parked, _, err := verifierVendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, nil, "task", verifyDefaults, helmDefaults)
	if err != nil {
		t.Fatalf("verifierVendorDispatchGate: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false: verify-tier vendor+model configured together is a valid explicit pair")
	}
	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond != nil && cond.Status == metav1.ConditionTrue {
		t.Errorf("expected no UnsupportedVendor condition; got %+v", cond)
	}
}

// TestUnsupportedVendor_VerifierGate_DefaultVendor_NeverTripsD06 proves the
// untouched happy path: no verifier vendor override anywhere resolves to the
// borrowed anthropic default and never trips D-06.
func TestUnsupportedVendor_VerifierGate_DefaultVendor_NeverTripsD06(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	parked, _, err := verifierVendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, nil, "task", VerifyDefaults{}, ProviderDefaults{})
	if err != nil {
		t.Fatalf("verifierVendorDispatchGate: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false for the borrowed anthropic default verifier vendor")
	}
}

// TestUnsupportedVendor_VerifierGate_ExplicitProjectModel_PassesD06 proves the
// executor-tier explicit model satisfies the verifier chain's D-06 too —
// mirroring the primary gate's own tier semantics (an explicit CR-tier model
// is operator intent, never the borrowed chart Claude default).
func TestUnsupportedVendor_VerifierGate_ExplicitProjectModel_PassesD06(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{Model: "o1-mini"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	parked, _, err := verifierVendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, project, "task", VerifyDefaults{Vendor: "openai"}, ProviderDefaults{})
	if err != nil {
		t.Fatalf("verifierVendorDispatchGate: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false: an explicit project-tier model satisfies D-06 for the verifier chain")
	}
}

// TestUnsupportedVendor_VerifierSeatGate_BorrowedModelSeat_ParksWithD06Reason
// covers the panel/tournament seat surface: a seat carrying a non-default
// vendor override whose model is the BORROWED fallback (seatExplicitModel="")
// must park with the D-06 reason; a seat with its own configured model is an
// explicit pair and passes.
func TestUnsupportedVendor_VerifierSeatGate_BorrowedModelSeat_ParksWithD06Reason(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()
	helmDefaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}

	parked, _, err := verifierSeatVendorGate(context.Background(), c, nil, task, &task.Status.Conditions, nil, "task", "openai", "", VerifyDefaults{}, helmDefaults)
	if err != nil {
		t.Fatalf("verifierSeatVendorGate: %v", err)
	}
	if !parked {
		t.Fatal("expected parked=true: a seat vendor override riding the borrowed executor Claude model must park (D-06)")
	}
	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonVendorOverrideRequiresModel {
		t.Errorf("expected the DISTINCT D-06 reason; got %+v", cond)
	}
}

func TestUnsupportedVendor_VerifierSeatGate_ExplicitSeatModel_PassesD06(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()
	helmDefaults := ProviderDefaults{Models: map[string]string{"task": "claude-haiku-4-5"}}

	parked, _, err := verifierSeatVendorGate(context.Background(), c, nil, task, &task.Status.Conditions, nil, "task", "openai", "gpt-5.4-mini", VerifyDefaults{}, helmDefaults)
	if err != nil {
		t.Fatalf("verifierSeatVendorGate: %v", err)
	}
	if parked {
		t.Fatal("expected parked=false: a seat's own configured model is an explicit vendor+model pair")
	}
}

// TestUnsupportedVendor_DispatchGate_NonDefaultVendorExplicitModel_D06PassesD05StillGates
// proves the second happy path: a vendor override WITH an explicit level-or-
// project model passes the D-06 gate cleanly. Dispatch then falls through to
// the pre-existing D-05 enabled-vendor gate UNCHANGED — amazon remains
// not-enabled (no conformance record), so it still parks, but with the
// ORIGINAL UnsupportedVendor reason, never the D-06 one. This is the proof
// that wiring D-06 in did not alter D-05's own behavior or reason. (Phase 63
// PROV-03 enabled "openai" — this test's own subject is D-05 still gating
// AFTER D-06 passes, so it moved to a vendor that remains unenabled rather
// than proving nothing.)
func TestUnsupportedVendor_DispatchGate_NonDefaultVendorExplicitModel_D06PassesD05StillGates(t *testing.T) {
	s := fakeSchemeWithAll(t)
	task := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "my-task", Namespace: "default"},
	}
	project := &tideprojectv1alpha3.Project{
		Spec: tideprojectv1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			Subagent: tideprojectv1alpha3.SubagentConfig{Vendor: "amazon", Model: "claude-3-via-bedrock"},
		},
	}
	c := fake.NewClientBuilder().WithScheme(s).
		WithObjects(task).
		WithStatusSubresource(task).
		Build()

	parked, _, err := vendorDispatchGate(context.Background(), c, nil, task, &task.Status.Conditions, project, "task", ProviderDefaults{})
	if err != nil {
		t.Fatalf("vendorDispatchGate: %v", err)
	}
	if !parked {
		t.Fatal("expected parked=true (D-05 still gates amazon — no conformance record) even though D-06 passes cleanly")
	}
	cond := meta.FindStatusCondition(task.Status.Conditions, tideprojectv1alpha3.ConditionUnsupportedVendor)
	if cond == nil || cond.Reason != tideprojectv1alpha3.ReasonUnsupportedVendor {
		t.Errorf("expected the ORIGINAL D-05 UnsupportedVendor reason (D-06 passed cleanly); got %+v", cond)
	}
}
