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
	"sync"
	"testing"
	"time"

	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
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
		WithStatusSubresource(&tidev1alpha3.Stage{}, &tidev1alpha3.Project{}, &tidev1alpha3.Milestone{}, &tidev1alpha3.Phase{}, &tidev1alpha3.Plan{}, &tidev1alpha3.Task{}).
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

// TestRollUpUsage_AccumulatesAcrossCalls verifies that two successive RollUpUsage
// calls accumulate TokensSpent and CostSpentCents additively.
func TestRollUpUsage_AccumulatesAcrossCalls(t *testing.T) {
	p := makeProject("test-project")
	c := newTallyFakeClient(t, p)

	usage1 := pkgdispatch.Usage{InputTokens: 1000, OutputTokens: 500, EstimatedCostCents: 25}
	usage2 := pkgdispatch.Usage{InputTokens: 800, OutputTokens: 200, EstimatedCostCents: 15}

	if err := RollUpUsage(context.Background(), c, p, usage1); err != nil {
		t.Fatalf("first RollUpUsage: %v", err)
	}

	// Fetch updated project after first patch.
	updated := &tidev1alpha3.Project{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), updated); err != nil {
		t.Fatalf("Get after first RollUpUsage: %v", err)
	}

	if err := RollUpUsage(context.Background(), c, updated, usage2); err != nil {
		t.Fatalf("second RollUpUsage: %v", err)
	}

	// Read final state.
	final := &tidev1alpha3.Project{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), final); err != nil {
		t.Fatalf("Get after second RollUpUsage: %v", err)
	}

	wantTokens := int64(1000 + 500 + 800 + 200) // 2500
	wantCents := int64(25 + 15)                 // 40

	if final.Status.Budget.TokensSpent != wantTokens {
		t.Errorf("TokensSpent: got %d; want %d", final.Status.Budget.TokensSpent, wantTokens)
	}
	if final.Status.Budget.CostSpentCents != wantCents {
		t.Errorf("CostSpentCents: got %d; want %d", final.Status.Budget.CostSpentCents, wantCents)
	}
}

// TestRollUpUsage_RetriesOnConflict verifies that a concurrent roll-up landing
// between RollUpUsage's read and patch does not get clobbered: the optimistic
// lock surfaces a Conflict, the retry re-fetches the newer tally, and BOTH
// completions' costs survive (WR-09 — last-write-wins silently dropped spend).
func TestRollUpUsage_RetriesOnConflict(t *testing.T) {
	p := makeProject("test-project-conflict")

	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}

	var injected sync.Once
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(p).
		WithStatusSubresource(&tidev1alpha3.Project{}).
		WithInterceptorFuncs(interceptor.Funcs{
			SubResourcePatch: func(ctx context.Context, cl client.Client, subResourceName string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				// Before the first patch lands, slip in a concurrent completion
				// that bumps resourceVersion — forcing a Conflict and a retry.
				injected.Do(func() {
					other := &tidev1alpha3.Project{}
					if err := cl.Get(ctx, client.ObjectKeyFromObject(p), other); err != nil {
						t.Errorf("interceptor Get: %v", err)
						return
					}
					base := client.MergeFrom(other.DeepCopy())
					other.Status.Budget.TokensSpent += 70
					other.Status.Budget.CostSpentCents += 7
					if err := cl.Status().Patch(ctx, other, base); err != nil {
						t.Errorf("interceptor concurrent patch: %v", err)
					}
				})
				return cl.SubResource(subResourceName).Patch(ctx, obj, patch, opts...)
			},
		}).
		Build()

	usage := pkgdispatch.Usage{InputTokens: 100, OutputTokens: 50, EstimatedCostCents: 25}
	if err := RollUpUsage(context.Background(), c, p, usage); err != nil {
		t.Fatalf("RollUpUsage: %v", err)
	}

	final := &tidev1alpha3.Project{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), final); err != nil {
		t.Fatalf("Get: %v", err)
	}

	// Both the injected concurrent roll-up (70 tokens / 7 cents) and this
	// call's usage (150 tokens / 25 cents) must survive.
	if got, want := final.Status.Budget.TokensSpent, int64(70+150); got != want {
		t.Errorf("TokensSpent: got %d; want %d (concurrent completion's tokens were clobbered)", got, want)
	}
	if got, want := final.Status.Budget.CostSpentCents, int64(7+25); got != want {
		t.Errorf("CostSpentCents: got %d; want %d (concurrent completion's cost was clobbered)", got, want)
	}
}

func TestProjectPlannerRollupUncertainWrite(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("write persisted=%v", persisted), func(t *testing.T) {
			ctx := context.Background()
			project := makeProject("uncertain-planner")
			base := newTallyFakeClient(t, project)
			failFirst := true
			c := interceptor.NewClient(base, interceptor.Funcs{
				SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					if failFirst {
						failFirst = false
						if persisted {
							if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
								return err
							}
						}
						return fmt.Errorf("fixture lost write response")
					}
					return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
				},
			})
			usage := pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true}
			if err := RollUpProjectPlannerUsage(ctx, c, project, usage, "planner-dispatch"); err == nil {
				t.Fatal("expected uncertain write to return an error")
			}
			var stored tidev1alpha3.Project
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), &stored); err != nil {
				t.Fatal(err)
			}
			// There must never be a stored tally without its matching marker.
			if (stored.Status.Budget.CostSpentCents == 10) != persisted ||
				(stored.Status.Budget.PlannerRolledUpUID == "planner-dispatch") != persisted {
				t.Fatalf("partial planner settlement: %+v", stored.Status.Budget)
			}
			if err := RollUpProjectPlannerUsage(ctx, c, project, usage, "planner-dispatch"); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), &stored); err != nil {
				t.Fatal(err)
			}
			if stored.Status.Budget.CostSpentCents != 10 || stored.Status.Budget.TokensSpent != 10 || stored.Status.Budget.UnknownCostDispatches != 1 {
				t.Fatalf("retry did not settle exactly once: %+v", stored.Status.Budget)
			}
		})
	}
}

// TestRollUpUsage_SetsWindowStartOnFirstCall verifies that WindowStart is set on
// the first RollUpUsage call when it was previously nil.
func TestRollUpUsage_SetsWindowStartOnFirstCall(t *testing.T) {
	p := makeProject("test-project-ws")
	c := newTallyFakeClient(t, p)

	if p.Status.Budget.WindowStart != nil {
		t.Fatal("expected nil WindowStart before first call")
	}

	usage := pkgdispatch.Usage{InputTokens: 100, OutputTokens: 50, EstimatedCostCents: 5}
	if err := RollUpUsage(context.Background(), c, p, usage); err != nil {
		t.Fatalf("RollUpUsage: %v", err)
	}

	updated := &tidev1alpha3.Project{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), updated); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if updated.Status.Budget.WindowStart == nil {
		t.Errorf("WindowStart should be set after first RollUpUsage call; got nil")
	}
}

// TestRollUpUsage_PreservesExistingWindowStart verifies that a pre-set WindowStart
// is not overwritten by subsequent RollUpUsage calls.
func TestRollUpUsage_PreservesExistingWindowStart(t *testing.T) {
	p := makeProject("test-project-pws")

	// Set a WindowStart before creating the client.
	existingTime := metav1.Now()
	p.Status.Budget.WindowStart = &existingTime
	c := newTallyFakeClient(t, p)

	usage := pkgdispatch.Usage{InputTokens: 100, OutputTokens: 50, EstimatedCostCents: 5}
	if err := RollUpUsage(context.Background(), c, p, usage); err != nil {
		t.Fatalf("RollUpUsage: %v", err)
	}

	updated := &tidev1alpha3.Project{}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(p), updated); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if updated.Status.Budget.WindowStart == nil {
		t.Errorf("WindowStart should be preserved; got nil")
	}
	// Compare with second-level truncation since metav1.Time is serialized to
	// JSON as RFC3339 (second precision) and the fake client round-trips through
	// JSON encoding, stripping sub-second precision and the monotonic clock reading.
	// WR-08: time.Second is the self-documenting form of the previous magic
	// `Truncate(1000000000)` (1e9 ns).
	if !updated.Status.Budget.WindowStart.Time.Truncate(time.Second).Equal(existingTime.Truncate(time.Second)) {
		t.Errorf("WindowStart changed: got %v; want %v", updated.Status.Budget.WindowStart, existingTime)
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

// Both orders occur in controller-runtime: a queued reconcile may already
// hold an expired snapshot, or another reset/charge may land after its Get.
func TestMaybeResetWindowPreservesNewWindowUsage(t *testing.T) {
	for _, betweenReadAndWrite := range []bool{false, true} {
		t.Run(fmt.Sprintf("interleaved=%v", betweenReadAndWrite), func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
			project := expiredWindowProject(now)
			base := newTallyFakeClient(t, project)
			concurrentResetAndCharge := func() {
				t.Helper()
				current := &tidev1alpha3.Project{}
				if err := base.Get(ctx, client.ObjectKeyFromObject(project), current); err != nil {
					t.Fatal(err)
				}
				if reset, err := MaybeResetWindow(ctx, base, current, now); err != nil || !reset {
					t.Fatalf("concurrent reset: reset=%v, err=%v", reset, err)
				}
				if err := RollUpProjectPlannerUsage(ctx, base, current, pkgdispatch.Usage{
					InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 7, CostUnknown: true,
				}, "new-window-planner"); err != nil {
					t.Fatal(err)
				}
			}
			var c client.Client = base
			if betweenReadAndWrite {
				var once sync.Once
				c = interceptor.NewClient(base, interceptor.Funcs{
					SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						once.Do(concurrentResetAndCharge)
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					},
				})
			} else {
				concurrentResetAndCharge()
			}
			reset, err := MaybeResetWindow(ctx, c, project, now.Add(time.Minute))
			if err != nil {
				t.Fatal(err)
			}
			if reset {
				t.Error("stale reset reset the new window again")
			}
			var stored tidev1alpha3.Project
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), &stored); err != nil {
				t.Fatal(err)
			}
			b := stored.Status.Budget
			if b.CostSpentCents != 7 || b.TokensSpent != 10 || b.UnknownCostDispatches != 3 ||
				b.BypassBaselineCents != 0 || b.PlannerRolledUpUID != "new-window-planner" ||
				!b.WindowStart.Time.Equal(now) {
				t.Errorf("reset erased or changed new-window settlement: %+v", b)
			}
			if !apiequality.Semantic.DeepEqual(project.Status.Budget, b) {
				t.Errorf("caller retained stale budget: %+v; stored: %+v", project.Status.Budget, b)
			}
		})
	}
}

func TestMaybeResetWindowUncertainWrite(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", persisted), func(t *testing.T) {
			ctx := context.Background()
			now := time.Date(2026, 9, 10, 12, 0, 0, 0, time.UTC)
			project := expiredWindowProject(now)
			base := newTallyFakeClient(t, project)
			before := project.DeepCopy()
			c := interceptor.NewClient(base, interceptor.Funcs{
				SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					if persisted {
						if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
							return err
						}
					}
					return fmt.Errorf("fixture lost reset response")
				},
			})
			if reset, err := MaybeResetWindow(ctx, c, project, now); reset || err == nil {
				t.Fatalf("uncertain reset: reset=%v, err=%v", reset, err)
			}
			if !apiequality.Semantic.DeepEqual(project, before) {
				t.Error("failed reset mutated the caller, making its next cap check appear cheaper")
			}
			var expectedCents int64
			if persisted {
				expectedCents = 9
				if err := RollUpUsage(ctx, base, project.DeepCopy(), pkgdispatch.Usage{EstimatedCostCents: expectedCents}); err != nil {
					t.Fatal(err)
				}
			}
			if reset, err := MaybeResetWindow(ctx, base, project, now.Add(time.Minute)); err != nil || reset == persisted {
				t.Fatalf("retry reset=%v, persisted=%v, err=%v", reset, persisted, err)
			}
			if project.Status.Budget.CostSpentCents != expectedCents ||
				project.Status.Budget.UnknownCostDispatches != 2 ||
				project.Status.Budget.PlannerRolledUpUID != "old-window-planner" {
				t.Fatalf("retry lost usage or durable markers: %+v", project.Status.Budget)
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

func newPlannerSettlementFixture(t *testing.T) (client.WithWatch, *tidev1alpha3.Project, *tidev1alpha3.Plan) {
	t.Helper()
	project := makeProject("settlement-project")
	project.UID = "settlement-project-uid"
	source := &tidev1alpha3.Plan{ObjectMeta: metav1.ObjectMeta{Name: "source", Namespace: project.Namespace, UID: "source-uid"}}
	base := newTallyFakeClient(t, project, source)
	if err := base.Get(context.Background(), client.ObjectKeyFromObject(source), source); err != nil {
		t.Fatal(err)
	}
	return base, project, source
}

func TestPlannerSettlementEveryWriteBoundary(t *testing.T) {
	// Source fence, Project charge, source ack, Project clear, then final
	// source and Project read-validation fences before returning snapshots.
	for boundary := 1; boundary <= 6; boundary++ {
		for _, persisted := range []bool{false, true} {
			t.Run(fmt.Sprintf("boundary=%d/persisted=%v", boundary, persisted), func(t *testing.T) {
				ctx := context.Background()
				base, project, source := newPlannerSettlementFixture(t)
				writes := 0
				c := interceptor.NewClient(base, interceptor.Funcs{
					SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						writes++
						if writes == boundary {
							if persisted {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("fixture interrupted write %d", boundary)
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					},
				})
				usage := pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true}
				id := "tide-plan-source-uid-1"
				if err := RollUpPlannerUsage(ctx, c, project, source, usage, id); err == nil || writes != boundary {
					t.Fatalf("boundary not exercised: writes=%d err=%v", writes, err)
				}
				for range 3 {
					if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
						t.Fatal(err)
					}
					if err := RollUpPlannerUsage(ctx, base, project, source, usage, id); err != nil {
						t.Fatal(err)
					}
				}
				if b := project.Status.Budget; b.PendingUsage != nil || b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 {
					t.Fatalf("interrupted dispatch did not settle once: %+v", b)
				}
				if source.Status.PlanRolledUpUID != id {
					t.Fatalf("source was not acknowledged: %+v", source.Status)
				}
			})
		}
	}
}

func TestPlannerSettlementRejectsCachedMarkerAfterClear(t *testing.T) {
	ctx := context.Background()
	base, project, source := newPlannerSettlementFixture(t)
	stale := source.DeepCopy()
	usage := pkgdispatch.Usage{EstimatedCostCents: 10}
	id := "tide-plan-source-uid-1"
	if err := RollUpPlannerUsage(ctx, base, project, source, usage, id); err != nil {
		t.Fatal(err)
	}
	c := interceptor.NewClient(base, interceptor.Funcs{
		Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if plan, ok := obj.(*tidev1alpha3.Plan); ok {
				stale.DeepCopyInto(plan)
				return nil
			}
			return cl.Get(ctx, key, obj, opts...)
		},
	})
	if err := RollUpPlannerUsage(ctx, c, project, stale, usage, id); !apierrors.IsConflict(err) {
		t.Fatalf("stale source must fail its API fence: %v", err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.CostSpentCents != 10 || project.Status.Budget.PendingUsage != nil {
		t.Fatalf("stale marker authorized another charge: %+v", project.Status.Budget)
	}
}

func TestPlannerSettlementRejectsCachedProjectAfterClear(t *testing.T) {
	ctx := context.Background()
	base, project, source := newPlannerSettlementFixture(t)
	if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	stale := project.DeepCopy()
	usage := pkgdispatch.Usage{EstimatedCostCents: 10}
	id := "tide-plan-source-uid-1"
	if err := RollUpPlannerUsage(ctx, base, project, source, usage, id); err != nil {
		t.Fatal(err)
	}
	c := interceptor.NewClient(base, interceptor.Funcs{
		Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if p, ok := obj.(*tidev1alpha3.Project); ok {
				stale.DeepCopyInto(p)
				return nil
			}
			return cl.Get(ctx, key, obj, opts...)
		},
	})
	if err := RollUpPlannerUsage(ctx, c, project, source, usage, id); !apierrors.IsConflict(err) {
		t.Fatalf("stale Project must not replace caller's settled tally: budget=%+v err=%v", project.Status.Budget, err)
	}
	if project.Status.Budget.CostSpentCents != 10 {
		t.Fatalf("failed read-validation changed caller budget: %+v", project.Status.Budget)
	}
}

func interruptPlannerAcknowledgement(t *testing.T, base client.WithWatch, project *tidev1alpha3.Project, source *tidev1alpha3.Plan) {
	t.Helper()
	c := interceptor.NewClient(base, interceptor.Funcs{
		SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if p, ok := obj.(*tidev1alpha3.Plan); ok && p.Status.PlanRolledUpUID != "" {
				return fmt.Errorf("fixture source acknowledgement unavailable")
			}
			return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})
	if err := RollUpPlannerUsage(context.Background(), c, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, "tide-plan-source-uid-1"); err == nil {
		t.Fatal("expected acknowledgement failure")
	}
	if err := base.Get(context.Background(), client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.PendingUsage == nil || project.Status.Budget.CostSpentCents != 10 {
		t.Fatalf("charge lacks recovery evidence: %+v", project.Status.Budget)
	}
}

func TestPlannerSettlementCachedAbsenceCannotClearPending(t *testing.T) {
	ctx := context.Background()
	base, project, source := newPlannerSettlementFixture(t)
	interruptPlannerAcknowledgement(t, base, project, source)
	c := interceptor.NewClient(base, interceptor.Funcs{
		Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if _, ok := obj.(*tidev1alpha3.Plan); ok {
				return apierrors.NewNotFound(schema.GroupResource{Group: "tideproject.k8s", Resource: "plans"}, key.Name)
			}
			return cl.Get(ctx, key, obj, opts...)
		},
	})
	if err := RollUpPlannerUsage(ctx, c, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, "tide-plan-source-uid-1"); err == nil {
		t.Fatal("cached absence must retain pending recovery")
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.PendingUsage == nil {
		t.Fatal("cached absence discarded unacknowledged charge")
	}
	if err := FinishPendingUsage(ctx, c, base, project); err != nil {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
		t.Fatal(err)
	}
	if source.Status.PlanRolledUpUID != "tide-plan-source-uid-1" || project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents != 10 {
		t.Fatalf("authoritative recovery failed: source=%+v budget=%+v", source.Status, project.Status.Budget)
	}
}

func TestPlannerSettlementSourceDeletionAndReplacement(t *testing.T) {
	for _, replace := range []bool{false, true} {
		t.Run(fmt.Sprintf("replacement=%v", replace), func(t *testing.T) {
			ctx := context.Background()
			base, project, source := newPlannerSettlementFixture(t)
			interruptPlannerAcknowledgement(t, base, project, source)
			if err := base.Delete(ctx, source); err != nil {
				t.Fatal(err)
			}
			if replace {
				replacement := source.DeepCopy()
				replacement.UID = "replacement-uid"
				replacement.ResourceVersion = ""
				if err := base.Create(ctx, replacement); err != nil {
					t.Fatal(err)
				}
			}
			if err := FinishPendingUsage(ctx, base, base, project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents != 10 {
				t.Fatalf("deleted source charge lost: %+v", project.Status.Budget)
			}
			if err := RollUpPlannerUsage(ctx, base, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, "tide-plan-source-uid-1"); err == nil {
				t.Fatal("deleted source authorized another charge")
			}
			if replace {
				var replacement tidev1alpha3.Plan
				if err := base.Get(ctx, client.ObjectKeyFromObject(source), &replacement); err != nil {
					t.Fatal(err)
				}
				if replacement.Status.PlanRolledUpUID != "" {
					t.Fatal("replacement source acknowledged predecessor's usage")
				}
			}
		})
	}
}

func TestPlannerSettlementRejectsEarlierAttempt(t *testing.T) {
	ctx := context.Background()
	base, project, source := newPlannerSettlementFixture(t)
	stale := source.DeepCopy()
	usage := pkgdispatch.Usage{EstimatedCostCents: 10}
	if err := RollUpPlannerUsage(ctx, base, project, source, usage, "tide-plan-source-uid-1"); err != nil {
		t.Fatal(err)
	}
	source.Status.LoopStatus.Iteration = 1
	if err := base.Status().Update(ctx, source); err != nil {
		t.Fatal(err)
	}
	if err := RollUpPlannerUsage(ctx, base, project, source, usage, "tide-plan-source-uid-2"); err != nil {
		t.Fatal(err)
	}
	if err := RollUpPlannerUsage(ctx, base, project, stale, usage, "tide-plan-source-uid-1"); err == nil {
		t.Fatal("earlier attempt re-entered after next settlement")
	}
	if project.Status.Budget.CostSpentCents != 20 {
		t.Fatalf("incorrect two-attempt tally: %+v", project.Status.Budget)
	}
}

func TestPlannerSettlementDistinguishesSpecFromBookkeeping(t *testing.T) {
	for _, specChanged := range []bool{false, true} {
		t.Run(fmt.Sprintf("spec-changed=%v", specChanged), func(t *testing.T) {
			ctx := context.Background()
			base, project, source := newPlannerSettlementFixture(t)
			current := source.DeepCopy()
			if specChanged {
				current.Spec.PhaseRef = "different-parent"
				if err := base.Update(ctx, current); err != nil {
					t.Fatal(err)
				}
			} else {
				current.Status.Phase = "Running"
				if err := base.Status().Update(ctx, current); err != nil {
					t.Fatal(err)
				}
			}
			err := RollUpPlannerUsage(ctx, base, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, "tide-plan-source-uid-1")
			if (err != nil) != specChanged {
				t.Fatalf("spec change must stop settlement; bookkeeping must not: %v", err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			want := int64(10)
			if specChanged {
				want = 0
			} else if source.Status.Phase != "Running" {
				t.Fatalf("caller lost independent status update: %+v", source.Status)
			}
			if project.Status.Budget.CostSpentCents != want || project.Status.Budget.PendingUsage != nil {
				t.Fatalf("incorrect spec-fenced accounting: %+v", project.Status.Budget)
			}
		})
	}
}

func TestPlannerSettlementRecoveryAcrossWindowReset(t *testing.T) {
	ctx := context.Background()
	base, project, source := newPlannerSettlementFixture(t)
	project.Spec.Budget.RollingWindowCapCents = 100
	if err := base.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	interruptPlannerAcknowledgement(t, base, project, source)
	now := project.Status.Budget.WindowStart.Add(48 * time.Hour)
	if reset, err := MaybeResetWindow(ctx, base, project, now); err != nil || !reset {
		t.Fatalf("reset=%v err=%v", reset, err)
	}
	if project.Status.Budget.PendingUsage == nil {
		t.Fatal("window reset discarded pending acknowledgement")
	}
	if err := FinishPendingUsage(ctx, base, base, project); err != nil {
		t.Fatal(err)
	}
	if err := RollUpPlannerUsage(ctx, base, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, "tide-plan-source-uid-1"); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.CostSpentCents != 0 || project.Status.Budget.PendingUsage != nil {
		t.Fatalf("old-window settlement recharged in new window: %+v", project.Status.Budget)
	}
}

func TestPlannerSettlementConcurrentCompletions(t *testing.T) {
	for _, sameSource := range []bool{false, true} {
		t.Run(fmt.Sprintf("same-source=%v", sameSource), func(t *testing.T) {
			ctx := context.Background()
			base, project, source := newPlannerSettlementFixture(t)
			const completions = 4
			sources := make([]*tidev1alpha3.Plan, completions)
			for i := range completions {
				sources[i] = source.DeepCopy()
				if !sameSource && i > 0 {
					sources[i].Name = fmt.Sprintf("source-%d", i)
					sources[i].UID = types.UID(fmt.Sprintf("source-uid-%d", i))
					sources[i].ResourceVersion = ""
					if err := base.Create(ctx, sources[i]); err != nil {
						t.Fatal(err)
					}
				}
			}
			start := make(chan struct{})
			results := make(chan error, completions)
			for _, input := range sources {
				go func() {
					<-start
					var err error
					for range 10 {
						if err = base.Get(ctx, client.ObjectKeyFromObject(input), input); err != nil {
							break
						}
						p := project.DeepCopy()
						err = RollUpPlannerUsage(ctx, base, p, input, pkgdispatch.Usage{
							InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true,
						}, fmt.Sprintf("tide-plan-%s-1", input.UID))
						if err == nil {
							break
						}
					}
					results <- err
				}()
			}
			close(start)
			for range completions {
				if err := <-results; err != nil {
					t.Error(err)
				}
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			want := int64(completions)
			if sameSource {
				want = 1
			}
			if b := project.Status.Budget; b.CostSpentCents != 10*want || b.TokensSpent != 10*want || b.UnknownCostDispatches != want || b.PendingUsage != nil {
				t.Fatalf("concurrent completions lost or duplicated usage: %+v", b)
			}
		})
	}
}
