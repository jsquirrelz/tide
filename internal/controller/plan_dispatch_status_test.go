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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestPlanDispatchPreservesConcurrentSuccess(t *testing.T) {
	ctx := context.Background()
	initial := &tidev1.Plan{ObjectMeta: metav1.ObjectMeta{Namespace: "default", Name: "authored", UID: "child-plan"}}
	c := fake.NewClientBuilder().WithScheme(ancestryScheme(t)).WithStatusSubresource(initial).WithObjects(initial).Build()
	r := &PlanReconciler{Client: c}
	get := func() *tidev1.Plan {
		t.Helper()
		var got tidev1.Plan
		if err := c.Get(ctx, client.ObjectKeyFromObject(initial), &got); err != nil {
			t.Fatal(err)
		}
		return &got
	}
	stale := get()
	// A separate writer reports completion while dispatch is creating the Job.
	completed := get()
	completed.Status.Phase = tidev1.LevelPhaseSucceeded
	if err := c.Status().Update(ctx, completed); err != nil {
		t.Fatal(err)
	}
	err := r.markPlanPlannerRunning(ctx, stale, "tide-plan-child-plan-1")
	if got := get(); got.Status.Phase != tidev1.LevelPhaseSucceeded || len(got.Status.Conditions) != 0 {
		t.Fatalf("stale dispatch replaced the terminal status: %+v", got.Status)
	}
	if !apierrors.IsConflict(err) {
		t.Fatalf("expected the stale dispatch to conflict, got %v", err)
	}
}
