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

// Package budget unit tests for tally.go: RollUpUsage, MaybeResetWindow.
// Uses controller-runtime's fake client with WithStatusSubresource so Status
// patches actually persist.
package budget

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// newTallyFakeClient builds a fake client that honors Status subresource patches
// for Project objects.
func newTallyFakeClient(t *testing.T, objs ...client.Object) client.WithWatch {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	return fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(objs...).
		WithStatusSubresource(&tidev1alpha3.Stage{}, &tidev1alpha3.Project{}, &tidev1alpha3.Task{}).
		Build()
}

func makeProject(name string) *tidev1alpha3.Project {
	return &tidev1alpha3.Project{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "default",
		},
		Spec: tidev1alpha3.ProjectSpec{SchemaRevision: "v1alpha3",
			TargetRepo: "https://github.com/example/repo",
		},
	}
}

// TestMaybeResetWindow_TableDriven covers the window-reset cases:
//   - no rolling cap configured        → no-op
//   - rolling cap set but WindowStart nil → no-op (first roll-up sets it)
//   - window not yet elapsed           → no-op
//   - window elapsed, default duration → reset
//   - window elapsed, custom duration  → reset
//
// Uses the existing newTallyFakeClient + makeProject helpers (Phase 04.1 P4.1).
func TestMaybeResetWindow_TableDriven(t *testing.T) {
	baseTime := time.Date(2026, 5, 20, 12, 0, 0, 0, time.UTC)
	baseTimeMeta := metav1.NewTime(baseTime)

	cases := []struct {
		name            string
		rollingCapCents int64
		windowDuration  *metav1.Duration
		windowStart     *metav1.Time
		costSpent       int64
		now             time.Time
		wantReset       bool
		wantCostSpent   int64 // expected CostSpentCents AFTER MaybeResetWindow
	}{
		{
			name:            "no rolling cap → no-op",
			rollingCapCents: 0,
			windowStart:     &baseTimeMeta,
			costSpent:       50,
			now:             baseTime.Add(48 * time.Hour),
			wantReset:       false,
			wantCostSpent:   50,
		},
		{
			name:            "rolling cap set but WindowStart nil → no-op",
			rollingCapCents: 100,
			windowStart:     nil,
			costSpent:       50,
			now:             baseTime,
			wantReset:       false,
			wantCostSpent:   50,
		},
		{
			name:            "window not elapsed (default 24h) → no-op",
			rollingCapCents: 100,
			windowStart:     &baseTimeMeta,
			costSpent:       50,
			now:             baseTime.Add(23 * time.Hour),
			wantReset:       false,
			wantCostSpent:   50,
		},
		{
			name:            "window elapsed (default 24h) → reset",
			rollingCapCents: 100,
			windowStart:     &baseTimeMeta,
			costSpent:       95,
			now:             baseTime.Add(25 * time.Hour),
			wantReset:       true,
			wantCostSpent:   0,
		},
		{
			name:            "window elapsed (custom 1h duration) → reset",
			rollingCapCents: 100,
			windowDuration:  &metav1.Duration{Duration: 1 * time.Hour},
			windowStart:     &baseTimeMeta,
			costSpent:       95,
			now:             baseTime.Add(2 * time.Hour),
			wantReset:       true,
			wantCostSpent:   0,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := makeProject(fmt.Sprintf("test-%s", strings.ReplaceAll(tc.name, " ", "-")))
			p.Spec.Budget.RollingWindowCapCents = tc.rollingCapCents
			p.Spec.Budget.RollingWindowDuration = tc.windowDuration
			p.Status.Budget.WindowStart = tc.windowStart
			p.Status.Budget.CostSpentCents = tc.costSpent

			c := newTallyFakeClient(t, p)
			ctx := context.Background()

			reset, err := MaybeResetWindow(ctx, c, p, tc.now)
			if err != nil {
				t.Fatalf("MaybeResetWindow: %v", err)
			}
			if reset != tc.wantReset {
				t.Errorf("reset = %v; want %v", reset, tc.wantReset)
			}

			var updated tidev1alpha3.Project
			if err := c.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: p.Name}, &updated); err != nil {
				t.Fatalf("get project: %v", err)
			}
			if updated.Status.Budget.CostSpentCents != tc.wantCostSpent {
				t.Errorf("CostSpentCents = %d; want %d", updated.Status.Budget.CostSpentCents, tc.wantCostSpent)
			}
		})
	}
}

func TestMaybeResetWindowRejectsReplacedProject(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
	old := expiredWindowProject(now)
	replacement := old.DeepCopy()
	replacement.UID = "replacement-project"
	base := newTallyFakeClient(t, replacement)
	if reset, err := MaybeResetWindow(ctx, base, old, now); reset || err == nil {
		t.Fatalf("old reconcile reset replacement Project: reset=%v err=%v", reset, err)
	}
	var stored tidev1alpha3.Project
	if err := base.Get(ctx, client.ObjectKeyFromObject(replacement), &stored); err != nil {
		t.Fatal(err)
	}
	if !apiequality.Semantic.DeepEqual(stored.Status.Budget, replacement.Status.Budget) {
		t.Fatalf("replacement budget changed: %+v", stored.Status.Budget)
	}
}

func expiredWindowProject(now time.Time) *tidev1alpha3.Project {
	project := makeProject("expired-window")
	project.UID = "original-project"
	project.Spec.Budget.RollingWindowCapCents = 100
	start := metav1.NewTime(now.Add(-48 * time.Hour))
	project.Status.Budget = tidev1alpha3.BudgetStatus{
		CostSpentCents: 100, TokensSpent: 200, UnknownCostDispatches: 2,
		WindowStart: &start, BypassBaselineCents: 50, PlannerRolledUpUID: "old-window-planner",
	}
	return project
}
