/*
Copyright 2026 TIDE Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0
*/

package reporter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// ---------- MaterializeChildCRDs tests (use fake client) ----------

type disappearingMaterializationClient struct{ client.Client }

func (c disappearingMaterializationClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	err := c.Client.Create(ctx, obj, opts...)
	if apierrors.IsAlreadyExists(err) {
		if deleteErr := c.Delete(ctx, obj); deleteErr != nil {
			return deleteErr
		}
	}
	return err
}

func TestMaterializeChildCRDsRetriesDisappearingOccupant(t *testing.T) {
	c := fakeClientForTest(t)
	parent := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "target", Namespace: "default", UID: "target-uid"}}
	raw, _ := json.Marshal(tideprojectv1alpha3.MilestoneSpec{ProjectRef: parent.Name})
	children := []pkgdispatch.ChildCRDSpec{{Kind: "Milestone", Name: "child", Spec: runtime.RawExtension{Raw: raw}}}
	if err := MaterializeChildCRDs(context.Background(), c, c.Scheme(), parent, children); err != nil {
		t.Fatal(err)
	}
	err := MaterializeChildCRDs(context.Background(), disappearingMaterializationClient{c}, c.Scheme(), parent, children)
	if !apierrors.IsNotFound(err) {
		t.Fatalf("missing occupant must require retry, got %v", err)
	}
	if err := MaterializeChildCRDs(context.Background(), c, c.Scheme(), parent, children); err != nil {
		t.Fatal(err)
	}
	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "child"}, &got); err != nil {
		t.Fatal(err)
	}
	if !metav1.IsControlledBy(&got, parent) {
		t.Fatal("retry lost intended ownership")
	}
}

func TestMaterializeChildCRDsRejectsForeignOccupant(t *testing.T) {
	for _, tc := range []struct {
		name, ownerName string
		ownerUID        types.UID
		controller      bool
	}{
		{"another Project", "other", "other-uid", true},
		{"recreated Project", "target", "deleted-uid", true},
		{"non-controller reference", "target", "target-uid", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeClientForTest(t)
			scheme := c.Scheme()
			parent := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "target", Namespace: "default", UID: "target-uid"}}
			existing := &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{Name: "shared-child", Namespace: "default", UID: "retained-child", OwnerReferences: []metav1.OwnerReference{{APIVersion: "tideproject.k8s/v1alpha3", Kind: "Project", Name: tc.ownerName, UID: tc.ownerUID, Controller: &tc.controller}}}, Spec: tideprojectv1alpha3.MilestoneSpec{ProjectRef: tc.ownerName}}
			if err := c.Create(context.Background(), existing); err != nil {
				t.Fatal(err)
			}
			raw, _ := json.Marshal(tideprojectv1alpha3.MilestoneSpec{ProjectRef: parent.Name})
			err := MaterializeChildCRDs(context.Background(), c, scheme, parent, []pkgdispatch.ChildCRDSpec{{Kind: "Milestone", Name: existing.Name, Spec: runtime.RawExtension{Raw: raw}}})
			if !errors.Is(err, ErrChildOwnershipCollision) {
				t.Fatalf("wanted ownership collision, got %v", err)
			}
			var got tideprojectv1alpha3.Milestone
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(existing), &got); err != nil {
				t.Fatal(err)
			}
			if got.UID != existing.UID || got.OwnerReferences[0].UID != tc.ownerUID || got.Spec.ProjectRef != tc.ownerName {
				t.Fatal("foreign occupant was modified")
			}
		})
	}
}

// fakeClientForTest returns a fake controller-runtime client with TIDE schema registered.
func fakeClientForTest(t *testing.T) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	return fake.NewClientBuilder().WithScheme(s).Build()
}

// Test 1: happy path — parent=Milestone creates Phase children with OwnerRef set.
func TestMaterializeChildCRDsHappyPath(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("milestone-uid-002"),
			Name:      "parent-milestone",
			Namespace: "default",
		},
	}

	phaseSpec := tideprojectv1alpha3.PhaseSpec{MilestoneRef: "parent-milestone"}
	rawSpec, err := json.Marshal(phaseSpec)
	if err != nil {
		t.Fatalf("Marshal phase spec: %v", err)
	}

	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Phase", Name: "child-phase-1", Spec: runtime.RawExtension{Raw: rawSpec}},
		{Kind: "Phase", Name: "child-phase-2", Spec: runtime.RawExtension{Raw: rawSpec}},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, milestone, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	// Verify both Phase CRDs were created.
	for _, name := range []string{"child-phase-1", "child-phase-2"} {
		var got tideprojectv1alpha3.Phase
		if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: name}, &got); err != nil {
			t.Errorf("Get %q: %v", name, err)
			continue
		}
		// Owner ref set, controller=true, points at milestone.
		refs := got.GetOwnerReferences()
		if len(refs) == 0 {
			t.Errorf("%q has no owner refs", name)
			continue
		}
		var found bool
		for _, r := range refs {
			if r.Kind == "Milestone" && r.UID == milestone.UID {
				if r.Controller == nil || !*r.Controller {
					t.Errorf("%q owner ref Controller not true", name)
				}
				found = true
			}
		}
		if !found {
			t.Errorf("%q missing Milestone owner ref", name)
		}
	}
}

// Test 2: unknown Kind rejected — Kind allowlist enforced (T-308 mitigation).
func TestMaterializeChildCRDsRejectsUnknownKind(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("milestone-uid-003"),
			Name:      "parent-milestone",
			Namespace: "default",
		},
	}

	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Pod", Name: "evil-pod", Spec: runtime.RawExtension{Raw: []byte(`{}`)}},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, milestone, children)
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted Kind=Pod; expected error")
	}
	if !strings.Contains(err.Error(), "allowlist") && !strings.Contains(err.Error(), "not allowed") {
		t.Errorf("error %q should mention allowlist or not-allowed", err.Error())
	}

	// Verify the Pod was NOT created (no get-by-name; check nothing leaked).
	var phases tideprojectv1alpha3.PhaseList
	if err := c.List(context.Background(), &phases, client.InNamespace("default")); err != nil {
		t.Fatalf("List phases: %v", err)
	}
	if len(phases.Items) != 0 {
		t.Errorf("Unexpected Phase items created: %d", len(phases.Items))
	}
}

// Test 3: idempotent on AlreadyExists — pre-create the Phase, then re-call MaterializeChildCRDs.
func TestMaterializeChildCRDsIdempotent(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("milestone-uid-004"),
			Name:      "parent-milestone",
			Namespace: "default",
		},
	}

	// Pre-create the Phase.
	existing := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "pre-existing-phase",
			Namespace: "default",
		},
		Spec: tideprojectv1alpha3.PhaseSpec{MilestoneRef: "parent-milestone"},
	}
	if err := owner.EnsureOwnerRef(existing, milestone, scheme); err != nil {
		t.Fatal(err)
	}
	if err := c.Create(context.Background(), existing); err != nil {
		t.Fatalf("pre-create Phase: %v", err)
	}

	phaseSpec := tideprojectv1alpha3.PhaseSpec{MilestoneRef: "parent-milestone"}
	rawSpec, _ := json.Marshal(phaseSpec)

	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Phase", Name: "pre-existing-phase", Spec: runtime.RawExtension{Raw: rawSpec}},
	}

	// Should succeed (idempotent on AlreadyExists).
	err := MaterializeChildCRDs(context.Background(), c, scheme, milestone, children)
	if err != nil {
		t.Errorf("MaterializeChildCRDs on pre-existing Phase: %v (want nil — idempotent)", err)
	}

	// And the original Phase is still there.
	var got tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "pre-existing-phase"}, &got); err != nil {
		t.Errorf("Get pre-existing Phase: %v", err)
	}
	if got.UID != existing.UID && !apierrors.IsNotFound(err) {
		// fake client may regenerate UIDs; just verify the object still exists.
		// (The acceptance contract is "no error returned", not "same UID").
		_ = got
	}
}

// TestMaterializeChildCRDs_SupersededNameCollisionRejected is CR-04's
// regression lock. The 62-15 fix let the reporter BATCH proceed when only
// superseded children exist, but per-object collisions still fell through to
// the blanket AlreadyExists-is-success swallow. Superseded children are
// deliberately never deleted ("visible, inert" — D-01), so a fresh re-plan
// emitting a child with the same name silently created nothing: the old
// object then satisfied the parent's idempotency guards AS IF it were the
// fresh child, until approval culled it by label. That unit of re-planned
// work was permanently lost, its name occupied forever (a later reporter
// re-run hits the same AlreadyExists), and nothing surfaced the loss.
// Collision is likely at the Plan level, where task names follow a
// deterministic task-NN convention.
func TestMaterializeChildCRDs_SupersededNameCollisionRejected(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	parent := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			UID: types.UID("phase-uid-cr04"), Name: "anchor-phase", Namespace: "default",
		},
	}
	// The OLD, rescope-superseded Plan still occupying the name.
	old := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name: "plan-01", Namespace: "default",
			Labels: map[string]string{owner.LabelSupersededByRescope: "1"},
		},
		Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: "anchor-phase"},
	}
	if err := c.Create(context.Background(), old); err != nil {
		t.Fatalf("create superseded plan: %v", err)
	}

	rawSpec, _ := json.Marshal(tideprojectv1alpha3.PlanSpec{PhaseRef: "anchor-phase"})
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Plan", Name: "plan-01", Spec: runtime.RawExtension{Raw: rawSpec}},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, parent, children)
	if err == nil {
		t.Fatal("expected an error: a fresh re-plan child colliding with a still-present superseded child must never be swallowed as idempotent success")
	}
	if !errors.Is(err, ErrSupersededNameCollision) {
		t.Errorf("error = %v; want it to wrap ErrSupersededNameCollision so the reporter can relay it distinctly", err)
	}
	if !strings.Contains(err.Error(), "plan-01") {
		t.Errorf("error = %v; want it to name the colliding child so the operator can act", err)
	}
}

// TestMaterializeChildCRDs_OrdinaryAlreadyExistsStillIdempotent pins the
// preserved half of CR-04: a collision with an ORDINARY (non-superseded)
// occupant stays idempotent success — the SUB-03 / Pitfall F watch-lag race
// handling and every expanded tidepool member depend on it.
func TestMaterializeChildCRDs_OrdinaryAlreadyExistsStillIdempotent(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	parent := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{
			UID: types.UID("phase-uid-cr04b"), Name: "anchor-phase", Namespace: "default",
		},
	}
	existing := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "plan-01", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "anchor-phase"},
	}
	if err := owner.EnsureOwnerRef(existing, parent, scheme); err != nil {
		t.Fatal(err)
	}
	if err := c.Create(context.Background(), existing); err != nil {
		t.Fatalf("create existing plan: %v", err)
	}

	rawSpec, _ := json.Marshal(tideprojectv1alpha3.PlanSpec{PhaseRef: "anchor-phase"})
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Plan", Name: "plan-01", Spec: runtime.RawExtension{Raw: rawSpec}},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, parent, children); err != nil {
		t.Errorf("MaterializeChildCRDs on an ordinary pre-existing child: %v (want nil — idempotent)", err)
	}
}

// TestChildrenAlreadyMaterialized_RescopeSupersededChildExcluded is a 62-15
// regression, found live during 62-15 Task 2's own re-lap: a Phase's fresh
// re-plan could never materialize its own child Plan, because the anchor's
// OLD (rescope-superseded) Plan was still visible with a matching
// Spec.PhaseRef, and ChildrenAlreadyMaterialized's cascade-11 idempotency
// guard read that as "already materialized" — permanently starving every
// rescope-triggered re-plan of its own children. This is the
// materialization-side twin of rescope_hold.go's rescopeChildExcluded (the
// reconciler-side dispatch guard), which this package deliberately does not
// import (file doc comment: "no internal/controller back-edge") — the
// exclusion is duplicated here against the same owner.LabelSupersededByRescope
// label rather than shared via an import.
func TestChildrenAlreadyMaterialized_RescopeSupersededChildExcluded(t *testing.T) {
	c := fakeClientForTest(t)

	anchor := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "anchor-phase", Namespace: "default"},
	}
	oldPlan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			Name: "old-plan", Namespace: "default",
			Labels: map[string]string{owner.LabelSupersededByRescope: "1"},
		},
		Spec: tideprojectv1alpha3.PlanSpec{PhaseRef: "anchor-phase"},
	}
	if err := c.Create(context.Background(), oldPlan); err != nil {
		t.Fatalf("create old plan: %v", err)
	}

	already, err := ChildrenAlreadyMaterialized(context.Background(), c, anchor, []string{"fresh-plan"})
	if err != nil {
		t.Fatalf("ChildrenAlreadyMaterialized: %v", err)
	}
	if already {
		t.Error("ChildrenAlreadyMaterialized = true with only a rescope-superseded child present; want false — a fresh re-plan must be able to materialize its own child")
	}
}

// TestChildrenAlreadyMaterialized_OrdinaryChildStillGuards pins the
// preserved half: an ORDINARY (non-superseded) existing child still counts
// as "already materialized" — the exclusion above must not blanket-disable
// the cascade-11 idempotency guard entirely.
func TestChildrenAlreadyMaterialized_OrdinaryChildStillGuards(t *testing.T) {
	c := fakeClientForTest(t)

	anchor := &tideprojectv1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: "anchor-phase", Namespace: "default"},
	}
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: "ordinary-plan", Namespace: "default"},
		Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "anchor-phase"},
	}
	if err := c.Create(context.Background(), plan); err != nil {
		t.Fatalf("create plan: %v", err)
	}

	// The envelope wants to author DIFFERENT children — the cascade-11 shape:
	// the parent's real child arrived out-of-band, so materializing would
	// create a spurious stub subtree on top of it.
	already, err := ChildrenAlreadyMaterialized(context.Background(), c, anchor, []string{"stub-plan-1"})
	if err != nil {
		t.Fatalf("ChildrenAlreadyMaterialized: %v", err)
	}
	if !already {
		t.Error("ChildrenAlreadyMaterialized = false with an ordinary existing child present; want true")
	}
}

// TestMaterializeChildCRDsTaskPromptPath covers defect #10b: a Task child's
// PromptPath is wired from ChildCRDSpec.SourcePath at materialization, even
// though the model-authored spec carries no promptPath. The prompt itself stays
// in the children file (read fresh at dispatch), not inline on the Task spec.
func TestMaterializeChildCRDsTaskPromptPath(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("plan-uid-010b"),
			Name:      "parent-plan",
			Namespace: "default",
		},
	}

	// Model-authored Task spec — note: NO promptPath here (the controller injects it).
	taskSpec := tideprojectv1alpha3.TaskSpec{
		PlanRef:             "parent-plan",
		FilesTouched:        []string{"main.go"},
		DeclaredOutputPaths: []string{"main.go"},
	}
	rawSpec, err := json.Marshal(taskSpec)
	if err != nil {
		t.Fatalf("Marshal task spec: %v", err)
	}

	const wantPath = "envelopes/plan-uid-010b/children/task-01.json"
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Task", Name: "task-01-impl", Spec: runtime.RawExtension{Raw: rawSpec}, SourcePath: wantPath},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "task-01-impl"}, &got); err != nil {
		t.Fatalf("Get task: %v", err)
	}
	if got.Spec.PromptPath != wantPath {
		t.Errorf("Task.Spec.PromptPath = %q, want %q (wired from SourcePath)", got.Spec.PromptPath, wantPath)
	}
}

// TestMaterializeChildCRDsStampsParentRef covers defect #17: the planner LLM can
// author a MISMATCHED parent-ref (observed live: a Phase authored under
// Milestone/milestone-01 carried spec.milestoneRef="milestone-02"). The
// materializer must STAMP the parent-ref field from the ACTUAL parent it creates
// the child under (the same parent it sets the ownerRef to), overriding whatever
// the LLM wrote — so the level controller resolves the parent and the cascade
// does not silently wedge. One row per parent->child relationship.
func TestMaterializeChildCRDsStampsParentRef(t *testing.T) {
	tests := []struct {
		name       string
		parent     client.Object
		childKind  string
		childName  string
		rawSpec    []byte // authored spec carrying the WRONG ref
		wantRefOf  func(obj client.Object) string
		realParent string
	}{
		{
			name:       "project->milestone",
			parent:     &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{UID: "proj-uid", Name: "project-01", Namespace: "default"}},
			childKind:  "Milestone",
			childName:  "milestone-01",
			rawSpec:    mustJSON(t, tideprojectv1alpha3.MilestoneSpec{ProjectRef: "project-99-wrong"}),
			wantRefOf:  func(o client.Object) string { return o.(*tideprojectv1alpha3.Milestone).Spec.ProjectRef },
			realParent: "project-01",
		},
		{
			name:       "milestone->phase",
			parent:     &tideprojectv1alpha3.Milestone{ObjectMeta: metav1.ObjectMeta{UID: "ms-uid", Name: "milestone-01-time-formatting", Namespace: "default"}},
			childKind:  "Phase",
			childName:  "phase-01",
			rawSpec:    mustJSON(t, tideprojectv1alpha3.PhaseSpec{MilestoneRef: "milestone-02-time-formatting"}),
			wantRefOf:  func(o client.Object) string { return o.(*tideprojectv1alpha3.Phase).Spec.MilestoneRef },
			realParent: "milestone-01-time-formatting",
		},
		{
			name:       "phase->plan",
			parent:     &tideprojectv1alpha3.Phase{ObjectMeta: metav1.ObjectMeta{UID: "ph-uid", Name: "phase-01", Namespace: "default"}},
			childKind:  "Plan",
			childName:  "plan-01",
			rawSpec:    mustJSON(t, tideprojectv1alpha3.PlanSpec{PhaseRef: "phase-77-wrong"}),
			wantRefOf:  func(o client.Object) string { return o.(*tideprojectv1alpha3.Plan).Spec.PhaseRef },
			realParent: "phase-01",
		},
		{
			name:       "plan->task",
			parent:     &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{UID: "pl-uid", Name: "plan-01", Namespace: "default"}},
			childKind:  "Task",
			childName:  "task-01",
			rawSpec:    mustJSON(t, tideprojectv1alpha3.TaskSpec{PlanRef: "plan-42-wrong", FilesTouched: []string{"main.go"}, DeclaredOutputPaths: []string{"main.go"}}),
			wantRefOf:  func(o client.Object) string { return o.(*tideprojectv1alpha3.Task).Spec.PlanRef },
			realParent: "plan-01",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeClientForTest(t)
			scheme := runtime.NewScheme()
			if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
				t.Fatalf("AddToScheme: %v", err)
			}

			children := []pkgdispatch.ChildCRDSpec{
				{Kind: tc.childKind, Name: tc.childName, Spec: runtime.RawExtension{Raw: tc.rawSpec}, SourcePath: "envelopes/x/children/" + tc.childName + ".json"},
			}
			if err := MaterializeChildCRDs(context.Background(), c, scheme, tc.parent, children); err != nil {
				t.Fatalf("MaterializeChildCRDs: %v", err)
			}

			var got client.Object
			switch tc.childKind {
			case "Milestone":
				got = &tideprojectv1alpha3.Milestone{}
			case "Phase":
				got = &tideprojectv1alpha3.Phase{}
			case "Plan":
				got = &tideprojectv1alpha3.Plan{}
			case "Task":
				got = &tideprojectv1alpha3.Task{}
			}
			if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: tc.childName}, got); err != nil {
				t.Fatalf("Get %s/%s: %v", tc.childKind, tc.childName, err)
			}

			if ref := tc.wantRefOf(got); ref != tc.realParent {
				t.Errorf("parent-ref = %q, want %q (must be stamped from the ACTUAL parent, not the LLM-authored wrong value)", ref, tc.realParent)
			}
		})
	}
}

// TestMaterializeChildCRDsStampsProjectLabel is the CUTS-01 run-1 finding-6
// regression test: reporter-created Milestone/Phase CRs carried zero labels,
// so `tide approve` label-filtered discovery reported "no level awaiting
// approval" despite a parked CR.
//
// After D-01 (Phase 15), MaterializeChildCRDs MUST stamp
// tideproject.k8s/project on every child CR it creates.
func TestMaterializeChildCRDsStampsProjectLabel(t *testing.T) {
	tests := []struct {
		name         string
		parentLabels map[string]string
		wantLabel    string // empty = label must be absent (fail-open)
		wantUIDLabel string // empty = anchor must be absent (fail-open)
	}{
		{
			name:         "parent labeled tideproject.k8s/project=demo — child inherits label (finding-6 fix)",
			parentLabels: map[string]string{"tideproject.k8s/project": "demo"},
			wantLabel:    "demo",
		},
		{
			name:         "parent has no project label — child created without label (fail-open)",
			parentLabels: nil,
			wantLabel:    "",
		},
		{
			name:         "parent carries the project-uid identity anchor — child inherits it (historical-attribution fence)",
			parentLabels: map[string]string{"tideproject.k8s/project": "demo", "tideproject.k8s/project-uid": "demo-project-uid"},
			wantLabel:    "demo",
			wantUIDLabel: "demo-project-uid",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeClientForTest(t)
			scheme := runtime.NewScheme()
			if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
				t.Fatalf("AddToScheme: %v", err)
			}

			milestone := &tideprojectv1alpha3.Milestone{
				ObjectMeta: metav1.ObjectMeta{
					UID:       types.UID("ms-uid-cuts01"),
					Name:      "parent-milestone",
					Namespace: "default",
					Labels:    tc.parentLabels,
				},
			}

			phaseSpec := tideprojectv1alpha3.PhaseSpec{MilestoneRef: "parent-milestone"}
			rawSpec, err := json.Marshal(phaseSpec)
			if err != nil {
				t.Fatalf("Marshal phase spec: %v", err)
			}
			children := []pkgdispatch.ChildCRDSpec{
				{Kind: "Phase", Name: "child-phase-cuts01", Spec: runtime.RawExtension{Raw: rawSpec}},
			}

			if err := MaterializeChildCRDs(context.Background(), c, scheme, milestone, children); err != nil {
				t.Fatalf("MaterializeChildCRDs: %v", err)
			}

			var got tideprojectv1alpha3.Phase
			if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "child-phase-cuts01"}, &got); err != nil {
				t.Fatalf("Get Phase: %v", err)
			}

			gotLabel := got.GetLabels()["tideproject.k8s/project"]
			if gotLabel != tc.wantLabel {
				t.Errorf("labels[tideproject.k8s/project] = %q; want %q (CUTS-01 finding-6 regression)", gotLabel, tc.wantLabel)
			}
			gotUID := got.GetLabels()["tideproject.k8s/project-uid"]
			if gotUID != tc.wantUIDLabel {
				t.Errorf("labels[tideproject.k8s/project-uid] = %q; want %q (identity anchor inheritance)", gotUID, tc.wantUIDLabel)
			}
		})
	}
}

// TestMaterializeChildCRDsProjectParentStampsLabelAtCreateSite is the 15-WR-03
// regression test: when MaterializeChildCRDs is called with a *Project parent,
// the materialized Milestone child must carry tideproject.k8s/project ==
// project.GetName() AT CREATE TIME — before any backfill reconcile runs.
//
// Previously the create-site stamp resolved the label from
// parent.GetLabels()[owner.LabelProject], but a Project does not carry
// tideproject.k8s/project pointing at itself, so the child Milestone was
// created unlabeled and only healed later by the D-03 milestone backfill.
func TestMaterializeChildCRDsProjectParentStampsLabelAtCreateSite(t *testing.T) {
	const projectName = "test-project-create-site"

	project := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("proj-uid-create-site"),
			Name:      projectName,
			Namespace: "default",
			// Deliberately NO tideproject.k8s/project label — a Project does not
			// carry a label pointing at itself.
		},
	}

	msSpec := tideprojectv1alpha3.MilestoneSpec{ProjectRef: projectName}
	rawSpec, err := json.Marshal(msSpec)
	if err != nil {
		t.Fatalf("Marshal milestone spec: %v", err)
	}
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Milestone", Name: "child-ms-create-site", Spec: runtime.RawExtension{Raw: rawSpec}},
	}

	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, project, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	var got tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "child-ms-create-site"}, &got); err != nil {
		t.Fatalf("Get Milestone: %v", err)
	}

	gotLabel := got.GetLabels()["tideproject.k8s/project"]
	if gotLabel != projectName {
		t.Errorf("labels[tideproject.k8s/project] = %q; want %q (15-WR-03: Project→Milestone edge must stamp label at create-site from parent.GetName())", gotLabel, projectName)
	}
	if gotUID := got.GetLabels()["tideproject.k8s/project-uid"]; gotUID != "proj-uid-create-site" {
		t.Errorf("labels[tideproject.k8s/project-uid] = %q; want the Project's own UID (identity-anchor create-site stamp)", gotUID)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return b
}

// ---------- SharedContext stamp tests (Phase 20 CACHE-02/D-04/D-05) ----------

// TestMaterializeChildCRDsSharedContextIdentity verifies that MaterializeChildCRDs
// stamps ChildCRDSpec.SharedContext byte-identically onto every child's
// Spec.SharedContext across all four supported kinds (Milestone, Phase, Plan, Task).
// D-03/D-05: one parent-curated blob → N identical child specs.
func TestMaterializeChildCRDsSharedContextIdentity(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	parent := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("proj-uid-sc-identity"),
			Name:      "project-sc-identity",
			Namespace: "default",
		},
	}

	blob := "Parent goal: build the API layer.\nLoad-bearing constraints: use REST.\nSiblings: [01 auth, 02 api, 03 db]"

	// Build children across all four kinds, each carrying the same blob.
	msSpec := tideprojectv1alpha3.MilestoneSpec{}
	rawMS, _ := json.Marshal(msSpec)

	phSpec := tideprojectv1alpha3.PhaseSpec{MilestoneRef: "project-sc-identity"}
	rawPh, _ := json.Marshal(phSpec)

	plSpec := tideprojectv1alpha3.PlanSpec{PhaseRef: "project-sc-identity"}
	rawPl, _ := json.Marshal(plSpec)

	tkSpec := tideprojectv1alpha3.TaskSpec{PlanRef: "project-sc-identity", FilesTouched: []string{"main.go"}}
	rawTk, _ := json.Marshal(tkSpec)

	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Milestone", Name: "sc-ms-a", Spec: runtime.RawExtension{Raw: rawMS}, SharedContext: blob},
		{Kind: "Phase", Name: "sc-ph-a", Spec: runtime.RawExtension{Raw: rawPh}, SharedContext: blob},
		{Kind: "Plan", Name: "sc-pl-a", Spec: runtime.RawExtension{Raw: rawPl}, SharedContext: blob},
		{Kind: "Task", Name: "sc-tk-a", Spec: runtime.RawExtension{Raw: rawTk}, SourcePath: "children/task-01.json", SharedContext: blob},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, parent, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	// Verify every child got the blob stamped byte-identically.
	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "sc-ms-a"}, &gotMS); err != nil {
		t.Fatalf("Get Milestone: %v", err)
	}
	if gotMS.Spec.SharedContext != blob {
		t.Errorf("Milestone.Spec.SharedContext = %q, want %q", gotMS.Spec.SharedContext, blob)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "sc-ph-a"}, &gotPh); err != nil {
		t.Fatalf("Get Phase: %v", err)
	}
	if gotPh.Spec.SharedContext != blob {
		t.Errorf("Phase.Spec.SharedContext = %q, want %q", gotPh.Spec.SharedContext, blob)
	}

	var gotPl tideprojectv1alpha3.Plan
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "sc-pl-a"}, &gotPl); err != nil {
		t.Fatalf("Get Plan: %v", err)
	}
	if gotPl.Spec.SharedContext != blob {
		t.Errorf("Plan.Spec.SharedContext = %q, want %q", gotPl.Spec.SharedContext, blob)
	}

	var gotTk tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "sc-tk-a"}, &gotTk); err != nil {
		t.Fatalf("Get Task: %v", err)
	}
	if gotTk.Spec.SharedContext != blob {
		t.Errorf("Task.Spec.SharedContext = %q, want %q", gotTk.Spec.SharedContext, blob)
	}
}

// TestMaterializeChildCRDsSharedContextSizeCap verifies the etcd DoS guard (T-20-03-01):
// a ChildCRDSpec.SharedContext exceeding maxSharedContextBytes is rejected with an
// error before any Create is attempted — fail-closed behavior.
func TestMaterializeChildCRDsSharedContextSizeCap(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	parent := &tideprojectv1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("proj-uid-sc-cap"),
			Name:      "project-sc-cap",
			Namespace: "default",
		},
	}

	// Construct a blob that exceeds the cap.
	oversized := make([]byte, maxSharedContextBytes+1)
	for i := range oversized {
		oversized[i] = 'x'
	}

	msSpec := tideprojectv1alpha3.MilestoneSpec{}
	rawMS, _ := json.Marshal(msSpec)

	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Milestone", Name: "sc-ms-oversized", Spec: runtime.RawExtension{Raw: rawMS}, SharedContext: string(oversized)},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, parent, children)
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted oversized SharedContext; expected error")
	}
	if !strings.Contains(err.Error(), "SharedContext") && !strings.Contains(err.Error(), "size") && !strings.Contains(err.Error(), "exceeds") {
		t.Errorf("error %q should mention SharedContext size/exceeds cap", err.Error())
	}

	// Verify the Milestone was NOT created (fail-closed).
	var ms tideprojectv1alpha3.Milestone
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "sc-ms-oversized"}, &ms); err == nil {
		t.Error("Milestone was created despite oversized SharedContext (fail-closed violated)")
	}
}

// TestMaterializeChildCRDsTaskPromptPathNoRegression verifies that the existing
// Task SourcePath → PromptPath stamp still works alongside the new SharedContext stamp.
func TestMaterializeChildCRDsTaskPromptPathNoRegression(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("plan-uid-sc-nreg"),
			Name:      "parent-plan-sc-nreg",
			Namespace: "default",
		},
	}

	taskSpec := tideprojectv1alpha3.TaskSpec{
		PlanRef:             "parent-plan-sc-nreg",
		FilesTouched:        []string{"main.go"},
		DeclaredOutputPaths: []string{"main.go"},
	}
	rawSpec, _ := json.Marshal(taskSpec)

	const wantPath = "envelopes/plan-uid-nreg/children/task-01.json"
	const wantCtx = "wave-scoped context blob"

	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Task", Name: "task-nreg-01", Spec: runtime.RawExtension{Raw: rawSpec}, SourcePath: wantPath, SharedContext: wantCtx},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "task-nreg-01"}, &got); err != nil {
		t.Fatalf("Get task: %v", err)
	}
	// PromptPath stamped from SourcePath (existing behavior, no regression).
	if got.Spec.PromptPath != wantPath {
		t.Errorf("Task.Spec.PromptPath = %q, want %q (no regression)", got.Spec.PromptPath, wantPath)
	}
	// SharedContext stamped from ChildCRDSpec.SharedContext (new Phase 20 behavior).
	if got.Spec.SharedContext != wantCtx {
		t.Errorf("Task.Spec.SharedContext = %q, want %q", got.Spec.SharedContext, wantCtx)
	}
}

// ---------- Phase 63 plan 63-14: inline ChildCRDSpec.Prompt tests ----------

// memPromptWriter returns a PromptWriter backed by an in-memory map (rather
// than FilesystemPromptWriter's disk root) so tests can assert exact written
// content and call counts without touching the filesystem.
func memPromptWriter(store map[string]string) PromptWriter {
	return func(path, content string) error {
		store[path] = content
		return nil
	}
}

func inlinePromptTaskSpec(t *testing.T, planRef string) []byte {
	t.Helper()
	spec := tideprojectv1alpha3.TaskSpec{
		PlanRef:             planRef,
		FilesTouched:        []string{"main.go"},
		DeclaredOutputPaths: []string{"main.go"},
	}
	return mustJSON(t, spec)
}

// TestMaterializeChildCRDsInlinePromptWritesArtifactAndStampsPath covers the
// core Phase 63-14 fix: a Task ChildCRDSpec with an EMPTY SourcePath and a
// NON-EMPTY inline Prompt, materialized with a prompt writer and a child-
// prompt directory configured, produces a Task whose Spec.PromptPath is the
// deterministic artifact path (childPromptDir/child.Name + ".json") and
// whose content at that path is readable as the promptArtifact shape
// ({"spec":{"prompt":...}}).
func TestMaterializeChildCRDsInlinePromptWritesArtifactAndStampsPath(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-inline-prompt"), Name: "parent-plan-inline-prompt", Namespace: "default"},
	}
	const wantPrompt = "implement the salute function exactly as described"
	children := []pkgdispatch.ChildCRDSpec{
		{
			Kind:   "Task",
			Name:   "task-inline-prompt",
			Spec:   runtime.RawExtension{Raw: inlinePromptTaskSpec(t, "parent-plan-inline-prompt")},
			Prompt: wantPrompt,
		},
	}
	store := map[string]string{}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children,
		WithPromptWriter(memPromptWriter(store)), WithChildPromptDir("prompts/planner-uid")); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	var got tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "task-inline-prompt"}, &got); err != nil {
		t.Fatalf("Get task: %v", err)
	}
	const wantPath = "prompts/planner-uid/task-inline-prompt.json"
	if got.Spec.PromptPath != wantPath {
		t.Errorf("Task.Spec.PromptPath = %q, want %q (deterministic artifact path)", got.Spec.PromptPath, wantPath)
	}

	written, ok := store[wantPath]
	if !ok {
		t.Fatalf("no artifact written at %q; wrote to: %v", wantPath, store)
	}
	var artifact promptArtifactFile
	if err := json.Unmarshal([]byte(written), &artifact); err != nil {
		t.Fatalf("unmarshal written artifact %q: %v", written, err)
	}
	if artifact.Spec.Prompt != wantPrompt {
		t.Errorf("written .spec.prompt = %q, want %q", artifact.Spec.Prompt, wantPrompt)
	}
}

// TestMaterializeChildCRDsInlinePromptAndSourcePathBothSetRejected covers
// T-63-14-04: a Task carrying BOTH SourcePath and Prompt has an ambiguous
// origin (neither shipped producer emits both) and is rejected by the
// pre-flight, before any Create.
func TestMaterializeChildCRDsInlinePromptAndSourcePathBothSetRejected(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-both-origin"), Name: "parent-plan-both-origin", Namespace: "default"},
	}
	children := []pkgdispatch.ChildCRDSpec{
		{
			Kind:       "Task",
			Name:       "task-both-origin",
			Spec:       runtime.RawExtension{Raw: inlinePromptTaskSpec(t, "parent-plan-both-origin")},
			SourcePath: "envelopes/planner-uid/children/task-both-origin.json",
			Prompt:     "an inline prompt that should never coexist with SourcePath",
		},
	}
	store := map[string]string{}

	err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children,
		WithPromptWriter(memPromptWriter(store)), WithChildPromptDir("prompts/planner-uid"))
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted a Task with BOTH SourcePath and Prompt set; expected rejection")
	}
	if !strings.Contains(err.Error(), "SourcePath") || !strings.Contains(err.Error(), "Prompt") {
		t.Errorf("error %q should name both SourcePath and Prompt as the ambiguous-origin cause", err.Error())
	}
	if len(store) != 0 {
		t.Errorf("promptWriter was invoked (%d artifacts) despite pre-flight rejection", len(store))
	}
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("List tasks: %v", err)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("materialized %d Task CRs after ambiguous-origin rejection, want 0", len(tasks.Items))
	}
}

// TestMaterializeChildCRDsInlinePromptNoWriterConfiguredRejected covers
// T-63-14-05: a Task carrying an inline Prompt but no configured
// writer/directory returns an error — never a Task created with an empty
// PromptPath and never a silently dropped prompt.
func TestMaterializeChildCRDsInlinePromptNoWriterConfiguredRejected(t *testing.T) {
	tests := []struct {
		name string
		opts []ExpandTidepoolOption
	}{
		{name: "no opts at all"},
		{name: "writer but no directory", opts: []ExpandTidepoolOption{WithPromptWriter(memPromptWriter(map[string]string{}))}},
		{name: "directory but no writer", opts: []ExpandTidepoolOption{WithChildPromptDir("prompts/planner-uid")}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeClientForTest(t)
			scheme := runtime.NewScheme()
			if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
				t.Fatalf("AddToScheme: %v", err)
			}
			plan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-no-writer"), Name: "parent-plan-no-writer", Namespace: "default"},
			}
			children := []pkgdispatch.ChildCRDSpec{
				{
					Kind:   "Task",
					Name:   "task-no-writer",
					Spec:   runtime.RawExtension{Raw: inlinePromptTaskSpec(t, "parent-plan-no-writer")},
					Prompt: "a prompt with nowhere configured to land",
				},
			}

			err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children, tc.opts...)
			if err == nil {
				t.Fatal("MaterializeChildCRDs accepted an inline Prompt with no writer/directory configured; expected rejection")
			}

			var tk tideprojectv1alpha3.Task
			getErr := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "task-no-writer"}, &tk)
			if getErr == nil {
				t.Error("a Task was created despite the unwritten-prompt rejection (fail-closed violated)")
			}
		})
	}
}

// TestMaterializeChildCRDsInlinePromptUnsafeNameRejected covers T-63-14-01:
// a Task carrying an inline Prompt whose child Name is not a safe DNS-1123
// subdomain (a "../" traversal attempt and an absolute-path attempt) is
// rejected before any write.
func TestMaterializeChildCRDsInlinePromptUnsafeNameRejected(t *testing.T) {
	tests := []struct {
		name      string
		childName string
	}{
		{name: "traversal attempt", childName: "../../etc/passwd"},
		{name: "absolute path attempt", childName: "/etc/passwd"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeClientForTest(t)
			scheme := runtime.NewScheme()
			if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
				t.Fatalf("AddToScheme: %v", err)
			}
			plan := &tideprojectv1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-unsafe-name"), Name: "parent-plan-unsafe-name", Namespace: "default"},
			}
			children := []pkgdispatch.ChildCRDSpec{
				{
					Kind:   "Task",
					Name:   tc.childName,
					Spec:   runtime.RawExtension{Raw: inlinePromptTaskSpec(t, "parent-plan-unsafe-name")},
					Prompt: "a prompt on an unsafe child name",
				},
			}
			store := map[string]string{}

			err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children,
				WithPromptWriter(memPromptWriter(store)), WithChildPromptDir("prompts/planner-uid"))
			if err == nil {
				t.Fatalf("MaterializeChildCRDs accepted unsafe child name %q for an inline-prompt Task; expected rejection", tc.childName)
			}
			if len(store) != 0 {
				t.Errorf("promptWriter was invoked (%d artifacts) despite the unsafe-name rejection", len(store))
			}
		})
	}
}

// TestMaterializeChildCRDsInlinePromptNonTaskKindRejected covers
// T-63-14-04: a non-Task Kind carrying a non-empty inline Prompt is rejected
// by the pre-flight (mirrors the existing tidepool-on-non-Task rejection).
func TestMaterializeChildCRDsInlinePromptNonTaskKindRejected(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("ms-uid-prompt-nontask"), Name: "parent-milestone-prompt-nontask", Namespace: "default"},
	}
	rawSpec := []byte(`{"milestoneRef":"parent-milestone-prompt-nontask"}`)
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Phase", Name: "phase-with-prompt", Spec: runtime.RawExtension{Raw: rawSpec}, Prompt: "a prompt on a non-Task kind"},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, milestone, children)
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted a non-empty Prompt on Kind=Phase; expected rejection")
	}
	if !strings.Contains(err.Error(), "Prompt") {
		t.Errorf("error %q should mention Prompt rejection", err.Error())
	}
	var phases tideprojectv1alpha3.PhaseList
	if err := c.List(context.Background(), &phases, client.InNamespace("default")); err != nil {
		t.Fatalf("List phases: %v", err)
	}
	if len(phases.Items) != 0 {
		t.Errorf("materialized %d Phase CRs after non-Task Prompt rejection, want 0", len(phases.Items))
	}
}

// TestMaterializeChildCRDsInlinePromptOverByteCeilingRejected covers
// T-63-14-02: an inline Prompt exceeding the byte ceiling is rejected
// before any write or Create.
func TestMaterializeChildCRDsInlinePromptOverByteCeilingRejected(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-prompt-oversized"), Name: "parent-plan-prompt-oversized", Namespace: "default"},
	}
	oversized := make([]byte, maxSharedContextBytes+1)
	for i := range oversized {
		oversized[i] = 'x'
	}
	children := []pkgdispatch.ChildCRDSpec{
		{
			Kind:   "Task",
			Name:   "task-oversized-prompt",
			Spec:   runtime.RawExtension{Raw: inlinePromptTaskSpec(t, "parent-plan-prompt-oversized")},
			Prompt: string(oversized),
		},
	}
	store := map[string]string{}

	err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children,
		WithPromptWriter(memPromptWriter(store)), WithChildPromptDir("prompts/planner-uid"))
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted an oversized inline Prompt; expected rejection")
	}
	if !strings.Contains(err.Error(), "Prompt") {
		t.Errorf("error %q should mention Prompt size/exceeds cap", err.Error())
	}
	if len(store) != 0 {
		t.Errorf("promptWriter was invoked (%d artifacts) despite the oversized-Prompt rejection", len(store))
	}
	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("List tasks: %v", err)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("materialized %d Task CRs after oversized-Prompt rejection, want 0", len(tasks.Items))
	}
}

// ---------- 63-14 relap gap-closure: WritePlanningArtifact ----------

// TestWritePlanningArtifactWritesPerKindFilename proves the level->filename
// mapping (mirrors each *_planner.tmpl's own "Author ___.md" convention) and
// the workspace-root-level planning/<uid>/ destination
// cmd/tide-push/main.go's stageEnvelopeArtifacts checks as its third
// fallback.
func TestWritePlanningArtifactWritesPerKindFilename(t *testing.T) {
	tests := []struct {
		parentKind   string
		wantFilename string
	}{
		{"Project", "MILESTONES.md"},
		{"Milestone", "MILESTONE.md"},
		{"Phase", "PHASE-BRIEF.md"},
		{"Plan", "PLAN.md"},
	}
	for _, tt := range tests {
		t.Run(tt.parentKind, func(t *testing.T) {
			store := map[string]string{}
			const content = "# authored inline by an ordinary LangGraph planner\n"
			if err := WritePlanningArtifact("uid-1", tt.parentKind, content, memPromptWriter(store)); err != nil {
				t.Fatalf("WritePlanningArtifact: %v", err)
			}
			wantPath := "planning/uid-1/" + tt.wantFilename
			got, ok := store[wantPath]
			if !ok {
				t.Fatalf("no artifact written at %q; wrote to: %v", wantPath, store)
			}
			if got != content {
				t.Errorf("written content = %q, want %q", got, content)
			}
		})
	}
}

// TestWritePlanningArtifactEmptyContentNoOp covers the CLI-dispatched
// planner and rung-marked write-capable sibling shapes, both of which never
// populate EnvelopeOut.PlanningArtifact — this must stay a pure no-op so
// their out.json documents (and this write step) are byte-for-byte
// unaffected by the 63-14 relap fix.
func TestWritePlanningArtifactEmptyContentNoOp(t *testing.T) {
	store := map[string]string{}
	if err := WritePlanningArtifact("uid-1", "Plan", "", memPromptWriter(store)); err != nil {
		t.Fatalf("WritePlanningArtifact: %v", err)
	}
	if len(store) != 0 {
		t.Errorf("promptWriter was invoked (%d artifacts) for empty content, want none", len(store))
	}
}

// TestWritePlanningArtifactNilWriterNoOp covers a caller with no PVC access
// (mirrors WriteRoundPrompt's own zero-opts no-op) — never a panic, never an
// error.
func TestWritePlanningArtifactNilWriterNoOp(t *testing.T) {
	if err := WritePlanningArtifact("uid-1", "Plan", "# content\n", nil); err != nil {
		t.Fatalf("WritePlanningArtifact with nil writer: %v", err)
	}
}

// TestWritePlanningArtifactOverByteCeilingRejected mirrors
// TestMaterializeChildCRDsInlinePromptOverByteCeilingRejected's shape: an
// oversized planning artifact is rejected loud, before any write is
// attempted — the same "bound the field; never unbounded" discipline.
func TestWritePlanningArtifactOverByteCeilingRejected(t *testing.T) {
	oversized := make([]byte, maxPlanningArtifactBytes+1)
	for i := range oversized {
		oversized[i] = 'x'
	}
	store := map[string]string{}
	err := WritePlanningArtifact("uid-1", "Plan", string(oversized), memPromptWriter(store))
	if err == nil {
		t.Fatal("WritePlanningArtifact accepted oversized content; expected rejection")
	}
	if !strings.Contains(err.Error(), "maxPlanningArtifactBytes") {
		t.Errorf("error %q should mention maxPlanningArtifactBytes", err.Error())
	}
	if len(store) != 0 {
		t.Errorf("promptWriter was invoked (%d artifacts) despite the oversized-content rejection", len(store))
	}
}

// TestWritePlanningArtifactUnknownParentKindRejected fails closed rather
// than guessing a filename for a Kind outside the four
// cmd/tide-reporter/main.go's resolveParent supports.
func TestWritePlanningArtifactUnknownParentKindRejected(t *testing.T) {
	store := map[string]string{}
	err := WritePlanningArtifact("uid-1", "Task", "# content\n", memPromptWriter(store))
	if err == nil {
		t.Fatal("WritePlanningArtifact accepted parentKind \"Task\"; expected rejection")
	}
	if !strings.Contains(err.Error(), "parentKind") {
		t.Errorf("error %q should mention parentKind", err.Error())
	}
	if len(store) != 0 {
		t.Errorf("promptWriter was invoked (%d artifacts) despite the unrecognized-parentKind rejection", len(store))
	}
}

// ---------- Phase 56 FAN-01/FAN-02: tidepool pre-flight + expansion tests ----------

// tidepoolTaskSpec builds a raw-JSON Task spec carrying a tidepool block with
// the given n/reduce — the common fixture shape across the tidepool tests
// below.
func tidepoolTaskSpec(t *testing.T, planRef string, tidepool *tideprojectv1alpha3.TidepoolSpec) []byte {
	t.Helper()
	spec := tideprojectv1alpha3.TaskSpec{
		PlanRef:             planRef,
		FilesTouched:        []string{"main.go"},
		DeclaredOutputPaths: []string{"main.go"},
		Tidepool:            tidepool,
	}
	return mustJSON(t, spec)
}

func TestMaterializeChildCRDsTidepoolExpansion(t *testing.T) {
	orig := MaxShapeCeilingTask
	MaxShapeCeilingTask = DefaultMaxShapeCeilingTask
	t.Cleanup(func() { MaxShapeCeilingTask = orig })

	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("plan-uid-tidepool"),
			Name:      "parent-plan-tidepool",
			Namespace: "default",
		},
	}

	rawSpec := tidepoolTaskSpec(t, "parent-plan-tidepool", &tideprojectv1alpha3.TidepoolSpec{
		N: 3,
		Reduce: &tideprojectv1alpha3.ReduceSpec{
			Strategy:   "quorum",
			MinSuccess: 2,
		},
	})
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Task", Name: "gen", Spec: runtime.RawExtension{Raw: rawSpec}, SourcePath: "envelopes/x/children/gen.json"},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("List tasks: %v", err)
	}
	if len(tasks.Items) != 4 {
		t.Fatalf("materialized %d Task CRs, want 4 (3 siblings + 1 reduce)", len(tasks.Items))
	}

	for i := range 3 {
		name := fmt.Sprintf("gen-s%d", i)
		var got tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: name}, &got); err != nil {
			t.Fatalf("Get sibling %q: %v", name, err)
		}
		if got.Labels[owner.LabelTidepoolGroup] != "gen" {
			t.Errorf("sibling %q group label = %q, want %q", name, got.Labels[owner.LabelTidepoolGroup], "gen")
		}
		if got.Labels[owner.LabelTidepoolRole] != "sibling" {
			t.Errorf("sibling %q role label = %q, want %q", name, got.Labels[owner.LabelTidepoolRole], "sibling")
		}
		if got.Labels[owner.LabelTidepoolIndex] != strconv.Itoa(i) {
			t.Errorf("sibling %q index label = %q, want %q", name, got.Labels[owner.LabelTidepoolIndex], strconv.Itoa(i))
		}
		if got.Spec.Tidepool != nil {
			t.Errorf("sibling %q Spec.Tidepool = %+v, want nil (stripped)", name, got.Spec.Tidepool)
		}
		if got.Spec.PlanRef != "parent-plan-tidepool" {
			t.Errorf("sibling %q Spec.PlanRef = %q, want stamped parent-plan-tidepool", name, got.Spec.PlanRef)
		}
	}

	var reduce tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "gen"}, &reduce); err != nil {
		t.Fatalf("Get reduce %q: %v", "gen", err)
	}
	if reduce.Labels[owner.LabelTidepoolGroup] != "gen" {
		t.Errorf("reduce group label = %q, want %q", reduce.Labels[owner.LabelTidepoolGroup], "gen")
	}
	if reduce.Labels[owner.LabelTidepoolRole] != "reduce" {
		t.Errorf("reduce role label = %q, want %q", reduce.Labels[owner.LabelTidepoolRole], "reduce")
	}
	if reduce.Spec.Tidepool == nil {
		t.Fatal("reduce Spec.Tidepool = nil, want the full tidepool spec retained")
	}
	if reduce.Spec.Tidepool.N != 3 || reduce.Spec.Tidepool.Reduce == nil || reduce.Spec.Tidepool.Reduce.Strategy != "quorum" {
		t.Errorf("reduce Spec.Tidepool = %+v, want n=3/reduce.strategy=quorum retained", reduce.Spec.Tidepool)
	}
	wantDeps := []string{"gen-s0", "gen-s1", "gen-s2"}
	if len(reduce.Spec.DependsOn) != len(wantDeps) {
		t.Fatalf("reduce Spec.DependsOn = %v, want %v", reduce.Spec.DependsOn, wantDeps)
	}
	for i, dep := range wantDeps {
		if reduce.Spec.DependsOn[i] != dep {
			t.Errorf("reduce Spec.DependsOn[%d] = %q, want %q", i, reduce.Spec.DependsOn[i], dep)
		}
	}
}

// TestMaterializeChildCRDsTidepoolOverCeilingRejected proves D-10 leg 1:
// reject-before-create, whole batch aborted, zero CRs materialized.
func TestMaterializeChildCRDsTidepoolOverCeilingRejected(t *testing.T) {
	orig := MaxShapeCeilingTask
	MaxShapeCeilingTask = 5
	t.Cleanup(func() { MaxShapeCeilingTask = orig })

	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-overceiling"), Name: "parent-plan-overceiling", Namespace: "default"},
	}
	rawSpec := tidepoolTaskSpec(t, "parent-plan-overceiling", &tideprojectv1alpha3.TidepoolSpec{
		N:      8,
		Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 5},
	})
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Task", Name: "gen-over", Spec: runtime.RawExtension{Raw: rawSpec}, SourcePath: "envelopes/x/children/gen-over.json"},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children)
	if !errors.Is(err, ErrTidepoolShapeRejected) {
		t.Fatalf("MaterializeChildCRDs err = %v, want errors.Is match against ErrTidepoolShapeRejected", err)
	}
	var shapeErr *TidepoolShapeRejectedError
	if !errors.As(err, &shapeErr) {
		t.Fatalf("errors.As(err, *TidepoolShapeRejectedError) failed for err = %v", err)
	}
	if shapeErr.ChildName != "gen-over" || shapeErr.RequestedN != 8 || shapeErr.Ceiling != 5 {
		t.Errorf("shapeErr = %+v, want {gen-over 8 5}", shapeErr)
	}

	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("List tasks: %v", err)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("materialized %d Task CRs after over-ceiling rejection, want 0 (reject-before-create)", len(tasks.Items))
	}
}

// TestMaterializeChildCRDsTidepoolNonTaskKindRejected proves T-56-03-02: a
// tidepool block on a non-Task Kind is rejected even though PhaseSpec has no
// Tidepool Go field (the generic probe must still catch it).
func TestMaterializeChildCRDsTidepoolNonTaskKindRejected(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	milestone := &tideprojectv1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("ms-uid-tidepool-nontask"), Name: "parent-milestone-tidepool", Namespace: "default"},
	}
	rawSpec := []byte(`{"milestoneRef":"parent-milestone-tidepool","tidepool":{"n":3,"reduce":{"strategy":"quorum","minSuccess":2}}}`)
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Phase", Name: "phase-with-tidepool", Spec: runtime.RawExtension{Raw: rawSpec}},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, milestone, children)
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted a tidepool block on Kind=Phase; expected rejection")
	}
	if !strings.Contains(err.Error(), "non-Task") {
		t.Errorf("error %q should mention non-Task kind rejection", err.Error())
	}

	var phases tideprojectv1alpha3.PhaseList
	if err := c.List(context.Background(), &phases, client.InNamespace("default")); err != nil {
		t.Fatalf("List phases: %v", err)
	}
	if len(phases.Items) != 0 {
		t.Errorf("materialized %d Phase CRs after non-Task tidepool rejection, want 0", len(phases.Items))
	}
}

// TestMaterializeChildCRDsTidepoolNilReduceRejected proves an unreducible
// group (tidepool block with no reduce) is rejected before any Create.
func TestMaterializeChildCRDsTidepoolNilReduceRejected(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-nilreduce"), Name: "parent-plan-nilreduce", Namespace: "default"},
	}
	rawSpec := tidepoolTaskSpec(t, "parent-plan-nilreduce", &tideprojectv1alpha3.TidepoolSpec{N: 3})
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Task", Name: "gen-nilreduce", Spec: runtime.RawExtension{Raw: rawSpec}, SourcePath: "envelopes/x/children/gen-nilreduce.json"},
	}

	err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children)
	if err == nil {
		t.Fatal("MaterializeChildCRDs accepted a tidepool block with nil reduce; expected rejection")
	}
	if !strings.Contains(err.Error(), "nil reduce") {
		t.Errorf("error %q should mention nil reduce rejection", err.Error())
	}

	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("List tasks: %v", err)
	}
	if len(tasks.Items) != 0 {
		t.Errorf("materialized %d Task CRs after nil-reduce rejection, want 0", len(tasks.Items))
	}
}

// TestMaterializeChildCRDsTidepoolIdempotent proves the existing
// AlreadyExists-is-success posture covers every expanded member (siblings +
// reduce): re-running the same tidepool batch is a no-op success.
func TestMaterializeChildCRDsTidepoolIdempotent(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	plan := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{UID: types.UID("plan-uid-idem-tidepool"), Name: "parent-plan-idem-tidepool", Namespace: "default"},
	}
	rawSpec := tidepoolTaskSpec(t, "parent-plan-idem-tidepool", &tideprojectv1alpha3.TidepoolSpec{
		N:      3,
		Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 2},
	})
	children := []pkgdispatch.ChildCRDSpec{
		{Kind: "Task", Name: "gen-idem", Spec: runtime.RawExtension{Raw: rawSpec}, SourcePath: "envelopes/x/children/gen-idem.json"},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children); err != nil {
		t.Fatalf("first MaterializeChildCRDs: %v", err)
	}
	// Re-run the exact same batch — every member (3 siblings + 1 reduce)
	// already exists; AlreadyExists must be treated as idempotent success.
	if err := MaterializeChildCRDs(context.Background(), c, scheme, plan, children); err != nil {
		t.Errorf("second MaterializeChildCRDs (idempotent re-run): %v, want nil", err)
	}

	var tasks tideprojectv1alpha3.TaskList
	if err := c.List(context.Background(), &tasks, client.InNamespace("default")); err != nil {
		t.Fatalf("List tasks: %v", err)
	}
	if len(tasks.Items) != 4 {
		t.Errorf("materialized %d Task CRs after idempotent re-run, want 4 (no duplicates)", len(tasks.Items))
	}
}

// ---------- Phase 57 D-01: ExpandTidepool per-sibling override + rung tests ----------

// expandTidepoolBaseTask builds a Task carrying only the given Tidepool
// block — ExpandTidepool is a pure function, so these tests call it
// directly rather than round-tripping through MaterializeChildCRDs.
func expandTidepoolBaseTask(tidepool *tideprojectv1alpha3.TidepoolSpec) *tideprojectv1alpha3.Task {
	return &tideprojectv1alpha3.Task{
		Spec: tideprojectv1alpha3.TaskSpec{
			PlanRef:             "parent-plan",
			FilesTouched:        []string{"main.go"},
			DeclaredOutputPaths: []string{"main.go"},
			Tidepool:            tidepool,
		},
	}
}

func TestExpandTidepool(t *testing.T) {
	t.Run("divergent N=2 sibling overrides plus uniform rung", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "judge", MinSuccess: 1},
			SiblingOverrides: []tideprojectv1alpha3.DispatchOverride{
				{Image: "ghcr.io/jsquirrelz/tide-claude-subagent:test"},
				{Image: "ghcr.io/jsquirrelz/tide-langgraph-verifier:test"},
			},
		})

		members, err := ExpandTidepool("shadow", base)
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		if len(members) != 3 {
			t.Fatalf("len(members) = %d, want 3 (2 siblings + 1 reduce)", len(members))
		}
		s0 := members[0].(*tideprojectv1alpha3.Task)
		s1 := members[1].(*tideprojectv1alpha3.Task)
		reduce := members[2].(*tideprojectv1alpha3.Task)

		if s0.Spec.DispatchOverride == nil || s0.Spec.DispatchOverride.Image != "ghcr.io/jsquirrelz/tide-claude-subagent:test" {
			t.Errorf("s0 DispatchOverride = %+v, want CLI image", s0.Spec.DispatchOverride)
		}
		if s1.Spec.DispatchOverride == nil || s1.Spec.DispatchOverride.Image != "ghcr.io/jsquirrelz/tide-langgraph-verifier:test" {
			t.Errorf("s1 DispatchOverride = %+v, want LangGraph image", s1.Spec.DispatchOverride)
		}
		if s0.Spec.Rung != "plan" || s1.Spec.Rung != "plan" {
			t.Errorf("sibling Rung = %q/%q, want both %q (group value, uniform by construction)", s0.Spec.Rung, s1.Spec.Rung, "plan")
		}
		if reduce.Spec.DispatchOverride != nil {
			t.Errorf("reduce DispatchOverride = %+v, want nil", reduce.Spec.DispatchOverride)
		}
		if reduce.Spec.Rung != "" {
			t.Errorf("reduce Rung = %q, want empty", reduce.Spec.Rung)
		}
	})

	t.Run("aliasing guard: mutating a returned sibling override does not leak", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "judge", MinSuccess: 1},
			SiblingOverrides: []tideprojectv1alpha3.DispatchOverride{
				{Image: "image-a"},
				{Image: "image-b"},
			},
		})

		members, err := ExpandTidepool("alias", base)
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		s0 := members[0].(*tideprojectv1alpha3.Task)
		s1 := members[1].(*tideprojectv1alpha3.Task)

		s0.Spec.DispatchOverride.Image = "mutated-after-expand"

		if s1.Spec.DispatchOverride.Image != "image-b" {
			t.Errorf("s1 image after mutating s0 = %q, want unchanged %q (proves deep-copy, not shared pointer)", s1.Spec.DispatchOverride.Image, "image-b")
		}
		if base.Spec.Tidepool.SiblingOverrides[0].Image != "image-a" {
			t.Errorf("base.SiblingOverrides[0] after mutating s0 = %q, want unchanged %q (caller's live object untouched)", base.Spec.Tidepool.SiblingOverrides[0].Image, "image-a")
		}
	})

	t.Run("backward compatibility: neither overrides nor rung declared", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 1},
		})

		members, err := ExpandTidepool("plain", base)
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		if len(members) != 3 {
			t.Fatalf("len(members) = %d, want 3", len(members))
		}
		for i, m := range members[:2] {
			tk := m.(*tideprojectv1alpha3.Task)
			if tk.Spec.DispatchOverride != nil {
				t.Errorf("sibling %d DispatchOverride = %+v, want nil", i, tk.Spec.DispatchOverride)
			}
			if tk.Spec.Rung != "" {
				t.Errorf("sibling %d Rung = %q, want empty", i, tk.Spec.Rung)
			}
		}
		reduce := members[2].(*tideprojectv1alpha3.Task)
		if reduce.Spec.DispatchOverride != nil || reduce.Spec.Rung != "" {
			t.Errorf("reduce override/rung = %+v/%q, want nil/empty", reduce.Spec.DispatchOverride, reduce.Spec.Rung)
		}
	})

	t.Run("rung declared without sibling overrides — mechanisms are independent", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 1},
		})

		members, err := ExpandTidepool("rung-only", base)
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		for i, m := range members[:2] {
			tk := m.(*tideprojectv1alpha3.Task)
			if tk.Spec.Rung != "plan" {
				t.Errorf("sibling %d Rung = %q, want %q", i, tk.Spec.Rung, "plan")
			}
			if tk.Spec.DispatchOverride != nil {
				t.Errorf("sibling %d DispatchOverride = %+v, want nil", i, tk.Spec.DispatchOverride)
			}
		}
	})

	t.Run("short SiblingOverrides slice tolerated, unmatched siblings still get rung", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      3,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "quorum", MinSuccess: 1},
			SiblingOverrides: []tideprojectv1alpha3.DispatchOverride{
				{Image: "only-one"},
			},
		})

		members, err := ExpandTidepool("short", base)
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		if len(members) != 4 {
			t.Fatalf("len(members) = %d, want 4 (3 siblings + 1 reduce)", len(members))
		}
		s0 := members[0].(*tideprojectv1alpha3.Task)
		if s0.Spec.DispatchOverride == nil || s0.Spec.DispatchOverride.Image != "only-one" {
			t.Errorf("s0 DispatchOverride = %+v, want image %q", s0.Spec.DispatchOverride, "only-one")
		}
		for i, m := range members[1:3] {
			tk := m.(*tideprojectv1alpha3.Task)
			if tk.Spec.DispatchOverride != nil {
				t.Errorf("sibling %d DispatchOverride = %+v, want nil (short slice, no panic)", i+1, tk.Spec.DispatchOverride)
			}
			if tk.Spec.Rung != "plan" {
				t.Errorf("sibling %d Rung = %q, want %q (independent of the short override slice)", i+1, tk.Spec.Rung, "plan")
			}
		}
	})

	// ---------- Phase 59 Plan 13: inline-prompt write site ----------

	t.Run("generate-filter round with a prompt writer writes the inline prompt to the workspace before returning", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "filter", MinSuccess: 1},
		})
		base.Spec.PromptPath = "generate-filter/tide-genfilter-plan-abc123/prompt.md"
		base.Spec.SharedContext = "add a Wave function to main.go"

		root := t.TempDir()
		members, err := ExpandTidepool("tide-genfilter-plan-abc123", base, WithPromptWriter(FilesystemPromptWriter(root)))
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		if len(members) != 3 {
			t.Fatalf("len(members) = %d, want 3 (2 siblings + 1 reduce)", len(members))
		}

		written, rErr := os.ReadFile(filepath.Join(root, "generate-filter", "tide-genfilter-plan-abc123", "prompt.md"))
		if rErr != nil {
			t.Fatalf("read written prompt file: %v", rErr)
		}
		var got promptArtifactFile
		if uErr := json.Unmarshal(written, &got); uErr != nil {
			t.Fatalf("unmarshal written prompt file %q: %v", written, uErr)
		}
		if got.Spec.Prompt != "add a Wave function to main.go" {
			t.Errorf("written .spec.prompt = %q, want the inline SharedContext content", got.Spec.Prompt)
		}
	})

	t.Run("no prompt writer supplied — pure no-op, matches every pre-59-13 (Manager, no PVC) caller", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      1,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "filter", MinSuccess: 1},
		})
		base.Spec.PromptPath = "generate-filter/tide-genfilter-plan-noop/prompt.md"
		base.Spec.SharedContext = "should never be written anywhere"

		members, err := ExpandTidepool("tide-genfilter-plan-noop", base)
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		if len(members) != 2 {
			t.Fatalf("len(members) = %d, want 2 (1 sibling + 1 reduce)", len(members))
		}
	})

	t.Run("scope guard: a non-generate-filter Rung-carrying group (Phase 57 shadow-pair) never triggers the write even with a writer supplied", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      2,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "judge", MinSuccess: 1},
		})
		base.Spec.PromptPath = "envelopes/some-uid/children/task-01.json" // a REAL, already-materialized prompt path
		base.Spec.SharedContext = "shadow-pair shared context, not a generate-filter prompt"

		root := t.TempDir()
		wrote := false
		spyWriter := func(path, content string) error {
			wrote = true
			return nil
		}
		members, err := ExpandTidepool("shadow-pair-group", base, WithPromptWriter(spyWriter))
		if err != nil {
			t.Fatalf("ExpandTidepool: %v", err)
		}
		if len(members) != 3 {
			t.Fatalf("len(members) = %d, want 3", len(members))
		}
		if wrote {
			t.Error("prompt writer was invoked for a non-generate-filter PromptPath — scope guard failed")
		}
		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("expected the scratch workspace to stay empty, found %d entries", len(entries))
		}
	})

	t.Run("generate-filter round with an oversized SharedContext is rejected before any write (T-59-14-01 etcd DoS guard)", func(t *testing.T) {
		base := expandTidepoolBaseTask(&tideprojectv1alpha3.TidepoolSpec{
			N:      1,
			Rung:   "plan",
			Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "filter", MinSuccess: 1},
		})
		base.Spec.PromptPath = "generate-filter/tide-genfilter-plan-oversized/prompt.md"
		base.Spec.SharedContext = string(make([]byte, maxSharedContextBytes+1))

		root := t.TempDir()
		if _, err := ExpandTidepool("tide-genfilter-plan-oversized", base, WithPromptWriter(FilesystemPromptWriter(root))); err == nil {
			t.Fatal("ExpandTidepool: expected an error for an oversized SharedContext, got nil")
		}
		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("expected the scratch workspace to stay empty on rejection, found %d entries", len(entries))
		}
	})
}

// TestWriteRoundPrompt exercises reporter.WriteRoundPrompt directly (Phase
// 61 FAN-05 generalization of the Phase 59-14 mechanism): a tournament round
// seed and a lone Spec.Rung-only merge-member-shaped Task (61-04's synthetic
// tidepool member, dispatched OUTSIDE the tidepool group labels — no
// Spec.Tidepool block at all) both stage their prompt (wrote=true); a
// non-round tidepool group stays a no-op (wrote=false); the pre-existing
// generate-filter cases (TestExpandTidepool's own "Phase 59 Plan 13" table
// above) stay green, unmodified.
func TestWriteRoundPrompt(t *testing.T) {
	t.Run("tournament round seed writes its inline prompt", func(t *testing.T) {
		seed := &tideprojectv1alpha3.Task{
			Spec: tideprojectv1alpha3.TaskSpec{
				PromptPath:    "tournament/tide-tourn-plan-abc123/prompt.md",
				SharedContext: "decompose X into N tournament candidates",
				Tidepool: &tideprojectv1alpha3.TidepoolSpec{
					N:      3,
					Rung:   "plan",
					Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "tournament", MinSuccess: 1},
				},
			},
		}
		root := t.TempDir()
		wrote, err := WriteRoundPrompt(seed, FilesystemPromptWriter(root))
		if err != nil {
			t.Fatalf("WriteRoundPrompt: %v", err)
		}
		if !wrote {
			t.Fatal("wrote = false, want true (a tournament round seed)")
		}
		written, rErr := os.ReadFile(filepath.Join(root, "tournament", "tide-tourn-plan-abc123", "prompt.md"))
		if rErr != nil {
			t.Fatalf("read written prompt file: %v", rErr)
		}
		var got promptArtifactFile
		if uErr := json.Unmarshal(written, &got); uErr != nil {
			t.Fatalf("unmarshal written prompt file %q: %v", written, uErr)
		}
		if got.Spec.Prompt != "decompose X into N tournament candidates" {
			t.Errorf("written .spec.prompt = %q, want the inline SharedContext content", got.Spec.Prompt)
		}
	})

	t.Run("a lone Spec.Rung-only merge-member Task (no Tidepool block) also writes", func(t *testing.T) {
		mergeMember := &tideprojectv1alpha3.Task{
			Spec: tideprojectv1alpha3.TaskSpec{
				Rung:          "plan",
				PromptPath:    "tournament/tide-tourn-plan-abc123/merge/prompt.md",
				SharedContext: "graft the winner + runner-up material",
				// Tidepool: deliberately nil — 61-04's merge member dispatches
				// as a synthetic tidepool member OUTSIDE the tidepool group
				// labels, carrying only the top-level Spec.Rung.
			},
		}
		root := t.TempDir()
		wrote, err := WriteRoundPrompt(mergeMember, FilesystemPromptWriter(root))
		if err != nil {
			t.Fatalf("WriteRoundPrompt: %v", err)
		}
		if !wrote {
			t.Fatal("wrote = false, want true (a lone Spec.Rung merge member)")
		}
		written, rErr := os.ReadFile(filepath.Join(root, "tournament", "tide-tourn-plan-abc123", "merge", "prompt.md"))
		if rErr != nil {
			t.Fatalf("read written prompt file: %v", rErr)
		}
		var got promptArtifactFile
		if uErr := json.Unmarshal(written, &got); uErr != nil {
			t.Fatalf("unmarshal written prompt file %q: %v", written, uErr)
		}
		if got.Spec.Prompt != "graft the winner + runner-up material" {
			t.Errorf("written .spec.prompt = %q, want the inline SharedContext content", got.Spec.Prompt)
		}
	})

	t.Run("a non-round tidepool group is a no-op", func(t *testing.T) {
		nonRound := &tideprojectv1alpha3.Task{
			Spec: tideprojectv1alpha3.TaskSpec{
				PromptPath:    "envelopes/some-uid/children/task-01.json",
				SharedContext: "shadow-pair shared context, not a round prompt",
				Tidepool: &tideprojectv1alpha3.TidepoolSpec{
					N:      2,
					Rung:   "plan",
					Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "judge", MinSuccess: 1},
				},
			},
		}
		root := t.TempDir()
		wroteFlag := false
		spyWriter := func(path, content string) error {
			wroteFlag = true
			return nil
		}
		wrote, err := WriteRoundPrompt(nonRound, spyWriter)
		if err != nil {
			t.Fatalf("WriteRoundPrompt: %v", err)
		}
		if wrote || wroteFlag {
			t.Errorf("wrote = %v, writer invoked = %v; want false/false (no round prefix)", wrote, wroteFlag)
		}
		if entries, _ := os.ReadDir(root); len(entries) != 0 {
			t.Errorf("expected the scratch workspace to stay empty, found %d entries", len(entries))
		}
	})

	t.Run("nil writer is a pure no-op regardless of round shape", func(t *testing.T) {
		seed := &tideprojectv1alpha3.Task{
			Spec: tideprojectv1alpha3.TaskSpec{
				PromptPath: "tournament/tide-tourn-plan-nilwriter/prompt.md",
				Tidepool: &tideprojectv1alpha3.TidepoolSpec{
					N:      2,
					Rung:   "plan",
					Reduce: &tideprojectv1alpha3.ReduceSpec{Strategy: "tournament", MinSuccess: 1},
				},
			},
		}
		wrote, err := WriteRoundPrompt(seed, nil)
		if err != nil {
			t.Fatalf("WriteRoundPrompt: %v", err)
		}
		if wrote {
			t.Error("wrote = true with a nil writer, want false")
		}
	})
}

// TestMaterializeChildCRDsMixedFleetParity is 57-11 Task 3's mixed-fleet
// proof: MIG-02's SC1 claim ("LangGraph-sourced children materialize into
// byte-identical CRs to CLI-sourced children") made executable. Both source
// runtimes ultimately hand MaterializeChildCRDs the SAME
// []pkgdispatch.ChildCRDSpec wire shape — the CLI subagent reads children off
// children/*.json (SourcePath populated by the PVC read); the LangGraph
// planner branch (plan 57-08's childcrd.serialize_children) writes the
// identical children/*.json format from one serialization AND stamps
// SourcePath the same way. This test constructs one ChildCRDSpec shaped as
// each path produces it — semantically identical content, deliberately
// different Name/SourcePath (the one field a materialized sibling must
// legitimately differ on) — runs both through the SAME MaterializeChildCRDs
// call, and asserts on the RESULTING objects: the ONE materialization path
// treats both sources identically in every field it controls.
func TestMaterializeChildCRDsMixedFleetParity(t *testing.T) {
	c := fakeClientForTest(t)
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}

	parent := &tideprojectv1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{
			UID:       types.UID("plan-uid-mixed-fleet"),
			Name:      "parent-plan-mixed-fleet",
			Namespace: "default",
			Labels:    map[string]string{owner.LabelProject: "mixed-fleet-project"},
		},
	}

	const sharedBlob = "Parent goal: build the API layer.\nLoad-bearing constraints: use REST."

	// Semantically identical model-authored Task spec content for both
	// sources — including a deliberately WRONG planRef (defect #17), so
	// stampParentRef's override is proven identical across both paths too.
	// FilesTouched/DeclaredOutputPaths differ only in a per-sibling suffix
	// to keep names distinguishable; the materializer-controlled fields
	// under test never depend on these.
	cliSpec := tideprojectv1alpha3.TaskSpec{
		PlanRef:             "wrong-plan-ref",
		FilesTouched:        []string{"cli/main.go"},
		DeclaredOutputPaths: []string{"cli/main.go"},
	}
	rawCLI, err := json.Marshal(cliSpec)
	if err != nil {
		t.Fatalf("Marshal CLI task spec: %v", err)
	}
	lgSpec := tideprojectv1alpha3.TaskSpec{
		PlanRef:             "wrong-plan-ref",
		FilesTouched:        []string{"lg/main.go"},
		DeclaredOutputPaths: []string{"lg/main.go"},
	}
	rawLG, err := json.Marshal(lgSpec)
	if err != nil {
		t.Fatalf("Marshal LangGraph task spec: %v", err)
	}

	const cliSourcePath = "envelopes/plan-uid-mixed-fleet/children/task-cli.json"
	const lgSourcePath = "envelopes/plan-uid-mixed-fleet/children/task-lg.json"

	children := []pkgdispatch.ChildCRDSpec{
		// CLI-sourced shape: children read off children/*.json on the PVC,
		// SourcePath populated by that file read (plan 09-08's #10b wiring).
		{Kind: "Task", Name: "task-mixed-cli", Spec: runtime.RawExtension{Raw: rawCLI}, SourcePath: cliSourcePath, SharedContext: sharedBlob},
		// LangGraph-sourced shape: structured emission via
		// childcrd.serialize_children, SourcePath stamped by the subagent the
		// same way (plan 57-08's planner dispatch branch).
		{Kind: "Task", Name: "task-mixed-lg", Spec: runtime.RawExtension{Raw: rawLG}, SourcePath: lgSourcePath, SharedContext: sharedBlob},
	}

	if err := MaterializeChildCRDs(context.Background(), c, scheme, parent, children); err != nil {
		t.Fatalf("MaterializeChildCRDs: %v", err)
	}

	var gotCLI, gotLG tideprojectv1alpha3.Task
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "task-mixed-cli"}, &gotCLI); err != nil {
		t.Fatalf("Get CLI-sourced Task: %v", err)
	}
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: "default", Name: "task-mixed-lg"}, &gotLG); err != nil {
		t.Fatalf("Get LangGraph-sourced Task: %v", err)
	}

	// ownerRef: both point at the SAME parent, Controller=true, identically.
	for _, tc := range []struct {
		label string
		obj   tideprojectv1alpha3.Task
	}{{"CLI-sourced", gotCLI}, {"LangGraph-sourced", gotLG}} {
		refs := tc.obj.GetOwnerReferences()
		if len(refs) != 1 {
			t.Fatalf("%s Task ownerReferences len = %d, want 1", tc.label, len(refs))
		}
		if refs[0].Kind != "Plan" || refs[0].UID != parent.UID {
			t.Errorf("%s Task ownerRef = %+v, want Kind=Plan UID=%s", tc.label, refs[0], parent.UID)
		}
		if refs[0].Controller == nil || !*refs[0].Controller {
			t.Errorf("%s Task ownerRef Controller not true", tc.label)
		}
	}

	// project label: both inherit the SAME parent project label.
	if gotCLI.GetLabels()[owner.LabelProject] != "mixed-fleet-project" {
		t.Errorf("CLI-sourced Task project label = %q, want %q", gotCLI.GetLabels()[owner.LabelProject], "mixed-fleet-project")
	}
	if gotLG.GetLabels()[owner.LabelProject] != "mixed-fleet-project" {
		t.Errorf("LangGraph-sourced Task project label = %q, want %q", gotLG.GetLabels()[owner.LabelProject], "mixed-fleet-project")
	}

	// stamped parentRef (defect #17): both overridden to the REAL parent
	// name, identically — the deliberately-wrong authored planRef never survives.
	if gotCLI.Spec.PlanRef != parent.Name {
		t.Errorf("CLI-sourced Task.Spec.PlanRef = %q, want %q (stamped from real parent)", gotCLI.Spec.PlanRef, parent.Name)
	}
	if gotLG.Spec.PlanRef != parent.Name {
		t.Errorf("LangGraph-sourced Task.Spec.PlanRef = %q, want %q (stamped from real parent)", gotLG.Spec.PlanRef, parent.Name)
	}

	// SharedContext: byte-identical on both, stamped from the SAME blob.
	if gotCLI.Spec.SharedContext != sharedBlob {
		t.Errorf("CLI-sourced Task.Spec.SharedContext = %q, want %q", gotCLI.Spec.SharedContext, sharedBlob)
	}
	if gotLG.Spec.SharedContext != sharedBlob {
		t.Errorf("LangGraph-sourced Task.Spec.SharedContext = %q, want %q", gotLG.Spec.SharedContext, sharedBlob)
	}
	if gotCLI.Spec.SharedContext != gotLG.Spec.SharedContext {
		t.Errorf("SharedContext diverged between sources: CLI=%q LangGraph=%q", gotCLI.Spec.SharedContext, gotLG.Spec.SharedContext)
	}

	// Spec.PromptPath: each wired from its OWN SourcePath by the SAME
	// copy-from-SourcePath rule (defect #10b) — proving the rule applies
	// uniformly regardless of which runtime produced the ChildCRDSpec.
	if gotCLI.Spec.PromptPath != cliSourcePath {
		t.Errorf("CLI-sourced Task.Spec.PromptPath = %q, want %q (wired from SourcePath)", gotCLI.Spec.PromptPath, cliSourcePath)
	}
	if gotLG.Spec.PromptPath != lgSourcePath {
		t.Errorf("LangGraph-sourced Task.Spec.PromptPath = %q, want %q (wired from SourcePath)", gotLG.Spec.PromptPath, lgSourcePath)
	}
}

// A reporter that dies partway through its per-child Create loop used to be
// reported as complete: the pre-check returned true on the FIRST match, the
// reporter exited 0, children 2..N were never created, and the parent polled
// observed<expected forever. The discriminator is name provenance, not
// cardinality — a strict subset of the envelope's OWN names is a truncated
// run, while a child the envelope does not claim is the cascade-11 case and
// must still refuse.
func TestChildrenAlreadyMaterialized_TruncatedBatchIsNotComplete(t *testing.T) {
	intended := []string{"plan-a", "plan-b", "plan-c"}
	for _, tc := range []struct {
		name     string
		existing []string
		want     bool
	}{
		{name: "none_yet", existing: nil, want: false},
		{name: "truncated_after_first", existing: []string{"plan-a"}, want: false},
		{name: "truncated_before_last", existing: []string{"plan-a", "plan-b"}, want: false},
		{name: "complete", existing: []string{"plan-a", "plan-b", "plan-c"}, want: true},
		// cascade-11: an unrelated live child means the real children came
		// from elsewhere; authoring the envelope's stubs on top is the bug
		// this guard exists to prevent.
		{name: "unrelated_child_still_refuses", existing: []string{"applied-by-operator"}, want: true},
		{name: "unrelated_alongside_ours_still_refuses", existing: []string{"plan-a", "applied-by-operator"}, want: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := fakeClientForTest(t)
			anchor := &tideprojectv1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: "trunc-phase", Namespace: "default"},
			}
			for _, n := range tc.existing {
				plan := &tideprojectv1alpha3.Plan{
					ObjectMeta: metav1.ObjectMeta{Name: n, Namespace: "default"},
					Spec:       tideprojectv1alpha3.PlanSpec{PhaseRef: "trunc-phase"},
				}
				if err := c.Create(context.Background(), plan); err != nil {
					t.Fatalf("create %s: %v", n, err)
				}
			}
			got, err := ChildrenAlreadyMaterialized(context.Background(), c, anchor, intended)
			if err != nil {
				t.Fatalf("ChildrenAlreadyMaterialized: %v", err)
			}
			if got != tc.want {
				t.Errorf("ChildrenAlreadyMaterialized = %v, want %v (existing=%v)", got, tc.want, tc.existing)
			}
		})
	}
}

func TestLegacyMaterializerRejectsStageTopology(t *testing.T) {
	for _, empty := range []bool{false, true} {
		c := fakeClientForTest(t)
		parent := &tideprojectv1alpha3.Project{ObjectMeta: metav1.ObjectMeta{Name: "stage-project", Namespace: "default", UID: "stage-project-uid"}, Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: tideprojectv1alpha3.TopologyModeStages}}
		children := []pkgdispatch.ChildCRDSpec{{Kind: "Milestone", Name: "wrong-topology", Spec: runtime.RawExtension{Raw: []byte(`{}`)}}}
		if empty {
			children = nil
		}
		err := MaterializeChildCRDs(context.Background(), c, c.Scheme(), parent, children)
		if !errors.Is(err, ErrStageAdmissionRequired) {
			t.Fatalf("legacy materializer accepted Stage Project (empty=%t)", empty)
		}
		var milestones tideprojectv1alpha3.MilestoneList
		if err := c.List(context.Background(), &milestones); err != nil {
			t.Fatal(err)
		}
		if len(milestones.Items) != 0 {
			t.Fatal("legacy child created before Stage rejection")
		}
	}
}

func TestLegacyMaterializationParentPreservesLegacyAndRejectsStage(t *testing.T) {
	for _, mode := range []tideprojectv1alpha3.ProjectTopologyMode{"", tideprojectv1alpha3.TopologyModeLegacy} {
		if err := ValidateLegacyMaterializationParent(&tideprojectv1alpha3.Project{Spec: tideprojectv1alpha3.ProjectSpec{TopologyMode: mode}}); err != nil {
			t.Fatalf("legacy parent rejected: %v", err)
		}
	}
	if err := ValidateLegacyMaterializationParent(&tideprojectv1alpha3.Stage{}); !errors.Is(err, ErrStageAdmissionRequired) {
		t.Fatalf("Stage parent accepted by legacy materializer: %v", err)
	}
}
