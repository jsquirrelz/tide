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
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/gates"
)

// ValidationState=Validated ARMS reconcileWaveMaterialization; the
// AwaitingApproval park is what HOLDS it. When those were two separate status
// writes, a lost park left the Plan armed-but-unheld and its child Tasks
// dispatched billable executor Jobs with no operator approval — defeating the
// Phase 62 OVR-02 invariant, and unconditionally so for a rescoped re-plan.
// The consumer cannot compensate: checkParentApproval holds on the Plan's
// PHASE, which is precisely what the lost write never set.
func TestPlanParkArmsInTheSameWrite(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	plan := &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{
		Name: "plan", Namespace: "fixture", UID: "plan-uid"}}

	base := fake.NewClientBuilder().WithScheme(scheme).WithObjects(plan).
		WithStatusSubresource(plan).Build()

	// Every status write is inspected: the armed field must never reach the
	// API in a payload that does not also park the Plan.
	sawArmed := false
	c := interceptor.NewClient(base, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if p, ok := obj.(*tideprojectv1alpha3.Plan); ok && p.Status.ValidationState == "Validated" {
				sawArmed = true
				if p.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
					t.Errorf("armed the wave path in a write that does not park the Plan (phase %q) — child Tasks would dispatch unapproved", p.Status.Phase)
				}
			}
			return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})
	r := &PlanReconciler{Client: c, Scheme: scheme}

	if _, err := r.patchPlanAwaitingApproval(ctx, plan, gates.PolicyApprove, true); err != nil {
		t.Fatalf("park: %v", err)
	}
	if !sawArmed {
		t.Fatal("fixture never armed the wave path")
	}

	var got tideprojectv1alpha3.Plan
	if err := base.Get(ctx, client.ObjectKeyFromObject(plan), &got); err != nil {
		t.Fatal(err)
	}
	if got.Status.Phase != tideprojectv1alpha3.LevelPhaseAwaitingApproval {
		t.Errorf("phase = %q, want AwaitingApproval", got.Status.Phase)
	}
	if got.Status.ValidationState != "Validated" {
		t.Errorf("the park must carry the arming stamp; got %q", got.Status.ValidationState)
	}

	// A park that is NOT armed (envelope unreadable) must leave the field
	// alone — arming is never invented by the park itself.
	plan2 := &tideprojectv1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{
		Name: "plan2", Namespace: "fixture", UID: "plan2-uid"}}
	base2 := fake.NewClientBuilder().WithScheme(scheme).WithObjects(plan2).
		WithStatusSubresource(plan2).Build()
	r2 := &PlanReconciler{Client: base2, Scheme: scheme}
	if _, err := r2.patchPlanAwaitingApproval(ctx, plan2, gates.PolicyApprove, false); err != nil {
		t.Fatalf("park unarmed: %v", err)
	}
	var got2 tideprojectv1alpha3.Plan
	if err := base2.Get(ctx, client.ObjectKeyFromObject(plan2), &got2); err != nil {
		t.Fatal(err)
	}
	if got2.Status.ValidationState != "" {
		t.Errorf("unarmed park must not stamp ValidationState; got %q", got2.Status.ValidationState)
	}
}
