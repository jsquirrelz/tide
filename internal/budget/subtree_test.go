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

// Package budget unit tests for subtree.go: DescendantTaskUIDs,
// SubtreeSettledCents, SubtreeCommittedCents, SubtreeReservedFromJobs.
// Uses controller-runtime's fake client to simulate a Milestone/Phase/Plan/
// Task hierarchy and Job set without a real cluster.
package budget

import (
	"context"
	"errors"
	"sort"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// newSubtreeFakeClient builds a fake controller-runtime client pre-loaded
// with the provided objects, with both the core and TIDE schemes registered.
func newSubtreeFakeClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
}

func makeMilestoneForSubtreeTest(name string) *tidev1alpha3.Milestone {
	return &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.MilestoneSpec{ProjectRef: "proj"},
	}
}

func makePhaseForSubtreeTest(name, msRef string) *tidev1alpha3.Phase {
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.PhaseSpec{MilestoneRef: msRef},
	}
}

func makePlanForSubtreeTest(name, phaseRef string) *tidev1alpha3.Plan {
	return &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.PlanSpec{PhaseRef: phaseRef},
	}
}

func makeTaskForSubtreeTest(name, planRef string, uid types.UID, costCents int64) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: uid},
		Spec: tidev1alpha3.TaskSpec{
			PlanRef:    planRef,
			PromptPath: "envelopes/test/children/" + name + ".json",
		},
		Status: tidev1alpha3.TaskStatus{
			LoopStatus: tidev1alpha3.LoopStatus{CostCents: costCents},
		},
	}
}

func sortedStrings(ss []string) []string {
	out := append([]string(nil), ss...)
	sort.Strings(out)
	return out
}

func equalStringSets(t *testing.T, got []string, want []string) {
	t.Helper()
	g, w := sortedStrings(got), sortedStrings(want)
	if len(g) != len(w) {
		t.Fatalf("got %v (len %d); want %v (len %d)", g, len(g), w, len(w))
	}
	for i := range g {
		if g[i] != w[i] {
			t.Fatalf("got %v; want %v", g, w)
		}
	}
}

// TestDescendantTaskUIDs_AllFourLevels proves the ownership walk resolves
// correctly from every kind: a Milestone/Phase returns every descendant
// Task, a Plan returns its own Tasks, and a Task returns its own UID.
func TestDescendantTaskUIDs_AllFourLevels(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("ms1")
	ph := makePhaseForSubtreeTest("ph1", "ms1")
	pl := makePlanForSubtreeTest("pl1", "ph1")
	t1 := makeTaskForSubtreeTest("t1", "pl1", "uid-t1", 0)
	t2 := makeTaskForSubtreeTest("t2", "pl1", "uid-t2", 0)
	c := newSubtreeFakeClient(t, ms, ph, pl, t1, t2)
	ctx := context.Background()

	want := []string{"uid-t1", "uid-t2"}

	gotMS, err := DescendantTaskUIDs(ctx, c, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("Milestone: %v", err)
	}
	equalStringSets(t, gotMS, want)

	gotPhase, err := DescendantTaskUIDs(ctx, c, "default", "Phase", "ph1")
	if err != nil {
		t.Fatalf("Phase: %v", err)
	}
	equalStringSets(t, gotPhase, want)

	gotPlan, err := DescendantTaskUIDs(ctx, c, "default", "Plan", "pl1")
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	equalStringSets(t, gotPlan, want)

	gotTask, err := DescendantTaskUIDs(ctx, c, "default", "Task", "t1")
	if err != nil {
		t.Fatalf("Task: %v", err)
	}
	equalStringSets(t, gotTask, []string{"uid-t1"})
}

// TestDescendantTaskUIDs_MilestoneWithNoPhases_ReturnsEmpty proves a
// Milestone with no member Phases returns an empty slice and no error.
func TestDescendantTaskUIDs_MilestoneWithNoPhases_ReturnsEmpty(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("lonely-ms")
	c := newSubtreeFakeClient(t, ms)

	got, err := DescendantTaskUIDs(context.Background(), c, "default", "Milestone", "lonely-ms")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v; want empty", got)
	}
}

// TestDescendantTaskUIDs_UnknownNameReturnsEmpty proves a name matching no
// object of the given kind returns empty, never an invented edge.
func TestDescendantTaskUIDs_UnknownNameReturnsEmpty(t *testing.T) {
	c := newSubtreeFakeClient(t)
	got, err := DescendantTaskUIDs(context.Background(), c, "default", "Phase", "does-not-exist")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(got) != 0 {
		t.Fatalf("got %v; want empty", got)
	}
}

// TestDescendantTaskUIDs_OrphanPlanExcludedFromAncestors proves an orphan
// Plan whose PhaseRef names no existing Phase is excluded from every
// Phase's/Milestone's subtree (it belongs to nothing) rather than silently
// attributed to all of them — while still resolving correctly when queried
// directly by its own name.
func TestDescendantTaskUIDs_OrphanPlanExcludedFromAncestors(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("ms1")
	ph := makePhaseForSubtreeTest("ph1", "ms1")
	// A real, non-orphan plan under ph1, so ph1/ms1 are non-trivially populated.
	realPlan := makePlanForSubtreeTest("real-pl", "ph1")
	realTask := makeTaskForSubtreeTest("real-t", "real-pl", "uid-real", 0)
	// The orphan: PhaseRef names a Phase that does not exist anywhere.
	orphanPlan := makePlanForSubtreeTest("orphan-pl", "nonexistent-phase")
	orphanTask := makeTaskForSubtreeTest("orphan-t", "orphan-pl", "uid-orphan", 0)

	c := newSubtreeFakeClient(t, ms, ph, realPlan, realTask, orphanPlan, orphanTask)
	ctx := context.Background()

	gotMS, err := DescendantTaskUIDs(ctx, c, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("Milestone: %v", err)
	}
	equalStringSets(t, gotMS, []string{"uid-real"})

	gotPhase, err := DescendantTaskUIDs(ctx, c, "default", "Phase", "ph1")
	if err != nil {
		t.Fatalf("Phase: %v", err)
	}
	equalStringSets(t, gotPhase, []string{"uid-real"})

	// Querying the orphan Plan directly still returns its own Task — it
	// belongs to nothing else, but it is not itself invalid.
	gotOrphan, err := DescendantTaskUIDs(ctx, c, "default", "Plan", "orphan-pl")
	if err != nil {
		t.Fatalf("orphan Plan: %v", err)
	}
	equalStringSets(t, gotOrphan, []string{"uid-orphan"})
}

// TestDescendantTaskUIDs_ListErrorPropagates proves a List failure is
// returned, never swallowed into a partial (silently under-counted) result.
func TestDescendantTaskUIDs_ListErrorPropagates(t *testing.T) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	wantErr := errors.New("boom: phase list failed")
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*tidev1alpha3.PhaseList); ok {
					return wantErr
				}
				return cl.List(ctx, list, opts...)
			},
		}).
		Build()

	_, err := DescendantTaskUIDs(context.Background(), c, "default", "Milestone", "ms1")
	if err == nil {
		t.Fatal("expected an error to propagate, got nil")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped %v; got %v", wantErr, err)
	}
}

// TestSubtreeSettledCents_SumsLoopStatusCostCents proves the settled sum
// includes every descendant Task's LoopStatus.CostCents, and that a
// zero-cost Task (never dispatched) contributes zero, not an error.
func TestSubtreeSettledCents_SumsLoopStatusCostCents(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("ms1")
	ph := makePhaseForSubtreeTest("ph1", "ms1")
	pl := makePlanForSubtreeTest("pl1", "ph1")
	t1 := makeTaskForSubtreeTest("t1", "pl1", "uid-t1", 700)
	t2 := makeTaskForSubtreeTest("t2", "pl1", "uid-t2", 300)
	t3 := makeTaskForSubtreeTest("t3-never-dispatched", "pl1", "uid-t3", 0)
	c := newSubtreeFakeClient(t, ms, ph, pl, t1, t2, t3)

	got, err := SubtreeSettledCents(context.Background(), c, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 1000 {
		t.Fatalf("got %d; want 1000", got)
	}
}

// TestSubtreeSettledCents_NoDescendants_ReturnsZero proves a subtree with no
// Tasks returns zero and no error (never a nil-slice panic).
func TestSubtreeSettledCents_NoDescendants_ReturnsZero(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("lonely-ms")
	c := newSubtreeFakeClient(t, ms)

	got, err := SubtreeSettledCents(context.Background(), c, "default", "Milestone", "lonely-ms")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 0 {
		t.Fatalf("got %d; want 0", got)
	}
}

// TestSubtreeCommittedCents_ReturnsSettledAndReservedSeparately proves
// SubtreeCommittedCents composes SubtreeSettledCents with the live
// ReservationStore's TotalReservedFor, returning both distinctly.
func TestSubtreeCommittedCents_ReturnsSettledAndReservedSeparately(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("ms1")
	ph := makePhaseForSubtreeTest("ph1", "ms1")
	pl := makePlanForSubtreeTest("pl1", "ph1")
	t1 := makeTaskForSubtreeTest("t1", "pl1", "uid-t1", 500) // settled
	t2 := makeTaskForSubtreeTest("t2", "pl1", "uid-t2", 0)   // still in-flight
	c := newSubtreeFakeClient(t, ms, ph, pl, t1, t2)

	store := NewReservationStore()
	store.Reserve("uid-t2", 250)

	settled, reserved, err := SubtreeCommittedCents(context.Background(), c, store, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if settled != 500 {
		t.Fatalf("settled: got %d; want 500", settled)
	}
	if reserved != 250 {
		t.Fatalf("reserved: got %d; want 250", reserved)
	}
}

// makeReservedJob builds a batchv1.Job carrying the reservedCostLabel/
// taskUIDLabel/levelLabel labels SubtreeReservedFromJobs and
// RederiveReservations both read.
func makeReservedJob(name, taskUID, level string, active int32, reservedCents string) *batchv1.Job {
	labels := map[string]string{}
	if reservedCents != "" {
		labels[reservedCostLabel] = reservedCents
	}
	if taskUID != "" {
		labels[taskUIDLabel] = taskUID
	}
	if level != "" {
		labels[levelLabel] = level
	}
	return &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", Labels: labels},
		Status:     batchv1.JobStatus{Active: active},
	}
}

// TestSubtreeReservedFromJobs_MirrorsRederiveReservationsSkipRules proves
// this is the SAME source of truth RederiveReservations rebuilds the store
// from: only active, non-system, well-labeled Jobs for a wanted task UID
// are counted.
func TestSubtreeReservedFromJobs_MirrorsRederiveReservationsSkipRules(t *testing.T) {
	active := makeReservedJob("j-active", "uid-t1", "task", 1, "600")
	inactive := makeReservedJob("j-done", "uid-t1", "task", 0, "999")      // Active=0 — skipped
	systemJob := makeReservedJob("j-system", "uid-t1", "system", 1, "888") // system level — skipped
	malformed := makeReservedJob("j-malformed", "uid-t1", "task", 1, "not-a-number")
	zero := makeReservedJob("j-zero", "uid-t1", "task", 1, "0")
	notWanted := makeReservedJob("j-other-task", "uid-not-in-set", "task", 1, "777")

	c := newSubtreeFakeClient(t, active, inactive, systemJob, malformed, zero, notWanted)

	got, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"uid-t1"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 600 {
		t.Fatalf("got %d; want 600 (only the active, well-labeled, wanted-UID Job)", got)
	}
}

// TestSubtreeReservedFromJobs_EmptyUIDSet_ReturnsZero proves an empty
// taskUIDs slice short-circuits to zero without listing anything.
func TestSubtreeReservedFromJobs_EmptyUIDSet_ReturnsZero(t *testing.T) {
	c := newSubtreeFakeClient(t)
	got, err := SubtreeReservedFromJobs(context.Background(), c, "default", nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != 0 {
		t.Fatalf("got %d; want 0", got)
	}
}

// TestSubtreeReservedFromJobs_ListErrorPropagates proves a Job List failure
// is returned, never swallowed into a low number that would silently
// authorize more spend.
func TestSubtreeReservedFromJobs_ListErrorPropagates(t *testing.T) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	wantErr := errors.New("boom: job list failed")
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*batchv1.JobList); ok {
					return wantErr
				}
				return cl.List(ctx, list, opts...)
			},
		}).
		Build()

	_, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"uid-t1"})
	if err == nil {
		t.Fatal("expected an error to propagate, got nil")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped %v; got %v", wantErr, err)
	}
}
