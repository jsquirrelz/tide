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
	k8slabels "k8s.io/apimachinery/pkg/labels"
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
	return fake.NewClientBuilder().WithScheme(s).WithObjects(reservationFixtureObjects(objs...)...).Build()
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

// Both enforcement and cull measurement include derived Task reservations.
func TestSubtreeCommittedCentsIncludingDerived_IncludesDerivedReserved(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("ms1")
	ph := makePhaseForSubtreeTest("ph1", "ms1")
	pl := makePlanForSubtreeTest("pl1", "ph1")
	t1 := makeTaskForSubtreeTest("t1", "pl1", "uid-t1", 500) // settled
	t2 := makeTaskForSubtreeTest("t2", "pl1", "uid-t2", 0)   // still in-flight
	c := newSubtreeFakeClient(t, ms, ph, pl, t1, t2)

	store := NewReservationStore()
	store.Reserve("uid-t2", 300)
	store.Reserve("uid-t2-filter", 100)

	exactSettled, exactReserved, err := SubtreeCommittedCents(context.Background(), c, store, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("SubtreeCommittedCents: %v", err)
	}
	if exactSettled != 500 || exactReserved != 400 {
		t.Fatalf("SubtreeCommittedCents: settled=%d reserved=%d; want 500/400 (derived verifier included)", exactSettled, exactReserved)
	}

	derivedSettled, derivedReserved, err := SubtreeCommittedCentsIncludingDerived(context.Background(), c, store, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("SubtreeCommittedCentsIncludingDerived: %v", err)
	}
	if derivedSettled != 500 {
		t.Errorf("SubtreeCommittedCentsIncludingDerived: settled=%d; want 500 (same settled derivation as SubtreeCommittedCents)", derivedSettled)
	}
	if derivedReserved != 400 {
		t.Errorf("SubtreeCommittedCentsIncludingDerived: reserved=%d; want 400 (300 bare + 100 derived)", derivedReserved)
	}
}

// TestSubtreeCommittedCentsIncludingDerived_AgreesWhenNoDerivedKeys proves
// the two functions return identical values when the store holds no derived
// keys — the derived-inclusive form must be a no-op in the common case.
func TestSubtreeCommittedCentsIncludingDerived_AgreesWhenNoDerivedKeys(t *testing.T) {
	ms := makeMilestoneForSubtreeTest("ms1")
	ph := makePhaseForSubtreeTest("ph1", "ms1")
	pl := makePlanForSubtreeTest("pl1", "ph1")
	t1 := makeTaskForSubtreeTest("t1", "pl1", "uid-t1", 1200)
	c := newSubtreeFakeClient(t, ms, ph, pl, t1)

	store := NewReservationStore() // no reservations at all — the common terminal-task case

	exactSettled, exactReserved, err := SubtreeCommittedCents(context.Background(), c, store, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("SubtreeCommittedCents: %v", err)
	}
	derivedSettled, derivedReserved, err := SubtreeCommittedCentsIncludingDerived(context.Background(), c, store, "default", "Milestone", "ms1")
	if err != nil {
		t.Fatalf("SubtreeCommittedCentsIncludingDerived: %v", err)
	}
	if exactSettled != derivedSettled || exactReserved != derivedReserved {
		t.Errorf("SubtreeCommittedCents(%d,%d) != SubtreeCommittedCentsIncludingDerived(%d,%d); want equal when no derived keys exist",
			exactSettled, exactReserved, derivedSettled, derivedReserved)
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
// from: only outstanding, non-system Jobs for a wanted source UID
// are counted.
func TestSubtreeReservedFromJobs_MirrorsRederiveReservationsSkipRules(t *testing.T) {
	active := makeReservedJob("j-active", "uid-t1", "task", 1, "600")
	inactive := makeReservedJob("j-done", "uid-done", "task", 0, "999")    // terminal and acknowledged by the fixture
	systemJob := makeReservedJob("j-system", "uid-t1", "system", 1, "888") // system level — skipped
	malformed := makeReservedJob("j-malformed", "uid-t1", "task", 1, "not-a-number")
	zero := makeReservedJob("j-zero", "uid-zero", "task", 1, "0")
	notWanted := makeReservedJob("j-other-task", "uid-not-in-set", "task", 1, "777")

	c := newSubtreeFakeClient(t, active, inactive, systemJob, zero, notWanted)
	invalid := newSubtreeFakeClient(t, malformed)
	if _, err := SubtreeReservedFromJobs(context.Background(), invalid, "default", []string{"uid-t1"}); err == nil {
		t.Fatal("malformed estimate opened headroom")
	}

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

// --- SubtreeSpendIndex (Task 1, Phase 62-11) ---

// spendIndexFixtureObjects assembles a two-level hierarchy (2 Milestones, one
// with 2 Phases, one with none; an orphan Plan; in-flight reserved Jobs
// mirroring the exact label shape SubtreeReservedFromJobs/RederiveReservations
// read) shared by the equivalence test and the direct-behavior tests below.
// Exposed as an object list so the split-reader test (WR-01) can load the
// same fixture into two independent fake clients.
func spendIndexFixtureObjects() []client.Object {
	ms1 := makeMilestoneForSubtreeTest("ms1")
	lonelyMS := makeMilestoneForSubtreeTest("lonely-ms")
	ph1 := makePhaseForSubtreeTest("ph1", "ms1")
	ph2 := makePhaseForSubtreeTest("ph2", "ms1")
	pl1 := makePlanForSubtreeTest("pl1", "ph1")
	pl2 := makePlanForSubtreeTest("pl2", "ph2")
	orphanPlan := makePlanForSubtreeTest("orphan-pl", "nonexistent-phase")

	t1 := makeTaskForSubtreeTest("t1", "pl1", "uid-t1", 700)
	t2 := makeTaskForSubtreeTest("t2", "pl1", "uid-t2", 300)
	t3 := makeTaskForSubtreeTest("t3", "pl2", "uid-t3", 1500)
	orphanTask := makeTaskForSubtreeTest("orphan-t", "orphan-pl", "uid-orphan", 50)

	jActive := makeReservedJob("j-active-t1", "uid-t1", "task", 1, "200")
	jDone := makeReservedJob("j-done-t2", "uid-t2", "task", 0, "999")       // terminal and acknowledged by the fixture
	jSystem := makeReservedJob("j-system-t3", "uid-t3", "system", 1, "888") // system level — skipped
	jOrphan := makeReservedJob("j-active-orphan", "uid-orphan", "task", 1, "25")

	return []client.Object{
		ms1, lonelyMS, ph1, ph2, pl1, pl2, orphanPlan,
		t1, t2, t3, orphanTask,
		jActive, jDone, jSystem, jOrphan,
	}
}

func buildSpendIndexFixture(t *testing.T) client.Client {
	t.Helper()
	return newSubtreeFakeClient(t, spendIndexFixtureObjects()...)
}

// TestSubtreeSpendIndex_AgreesWithPerNodeFunctions is the plan's required
// equivalence case: for every kind/name in the fixture, the index's For()
// output must equal what SubtreeSettledCents + SubtreeReservedFromJobs
// (composed via DescendantTaskUIDs, the same as SubtreeCommittedCents does)
// would independently compute.
func TestSubtreeSpendIndex_AgreesWithPerNodeFunctions(t *testing.T) {
	c := buildSpendIndexFixture(t)
	ctx := context.Background()

	idx, err := SubtreeSpendIndex(ctx, c, nil, "default")
	if err != nil {
		t.Fatalf("SubtreeSpendIndex: %v", err)
	}

	cases := []struct {
		kind, name string
	}{
		{"Milestone", "ms1"},
		{"Milestone", "lonely-ms"},
		{"Phase", "ph1"},
		{"Phase", "ph2"},
		{"Plan", "pl1"},
		{"Plan", "pl2"},
		{"Plan", "orphan-pl"},
		{"Task", "t1"},
		{"Task", "t2"},
		{"Task", "t3"},
		{"Task", "orphan-t"},
	}
	for _, tc := range cases {
		t.Run(tc.kind+"/"+tc.name, func(t *testing.T) {
			uids, err := DescendantTaskUIDs(ctx, c, "default", tc.kind, tc.name)
			if err != nil {
				t.Fatalf("DescendantTaskUIDs: %v", err)
			}
			wantSettled, err := settledCentsForUIDs(ctx, c, "default", uids)
			if err != nil {
				t.Fatalf("settledCentsForUIDs: %v", err)
			}
			wantReserved, err := SubtreeReservedFromJobs(ctx, c, "default", uids)
			if err != nil {
				t.Fatalf("SubtreeReservedFromJobs: %v", err)
			}

			gotSettled, gotReserved := idx.For(tc.kind, tc.name)
			if gotSettled != wantSettled {
				t.Errorf("settled: index=%d per-node=%d", gotSettled, wantSettled)
			}
			if gotReserved != wantReserved {
				t.Errorf("reserved: index=%d per-node=%d", gotReserved, wantReserved)
			}
		})
	}
}

// TestSubtreeSpendIndex_MilestoneTotalsSumPhases proves a Milestone's totals
// equal the sum of its Phases' totals (ph1: 700+300 settled, 200 reserved;
// ph2: 1500 settled, 0 reserved [its Job is system-level, skipped]).
func TestSubtreeSpendIndex_MilestoneTotalsSumPhases(t *testing.T) {
	c := buildSpendIndexFixture(t)
	idx, err := SubtreeSpendIndex(context.Background(), c, nil, "default")
	if err != nil {
		t.Fatalf("SubtreeSpendIndex: %v", err)
	}

	ph1Settled, ph1Reserved := idx.For("phase", "ph1")
	ph2Settled, ph2Reserved := idx.For("phase", "ph2")
	msSettled, msReserved := idx.For("milestone", "ms1")

	if msSettled != ph1Settled+ph2Settled {
		t.Errorf("milestone settled=%d, want sum of phases %d+%d=%d", msSettled, ph1Settled, ph2Settled, ph1Settled+ph2Settled)
	}
	if msReserved != ph1Reserved+ph2Reserved {
		t.Errorf("milestone reserved=%d, want sum of phases %d+%d=%d", msReserved, ph1Reserved, ph2Reserved, ph1Reserved+ph2Reserved)
	}
	if ph1Settled != 1000 || ph1Reserved != 200 {
		t.Errorf("ph1 settled=%d reserved=%d, want 1000/200", ph1Settled, ph1Reserved)
	}
	if ph2Settled != 1500 || ph2Reserved != 0 {
		t.Errorf("ph2 settled=%d reserved=%d, want 1500/0 (system-level Job excluded)", ph2Settled, ph2Reserved)
	}
}

// TestSubtreeSpendIndex_PhaseTotalsSumPlanTasks proves a Phase's totals
// equal the sum of its Plans' Tasks (ph1 owns pl1, which owns t1+t2).
func TestSubtreeSpendIndex_PhaseTotalsSumPlanTasks(t *testing.T) {
	c := buildSpendIndexFixture(t)
	idx, err := SubtreeSpendIndex(context.Background(), c, nil, "default")
	if err != nil {
		t.Fatalf("SubtreeSpendIndex: %v", err)
	}

	pl1Settled, pl1Reserved := idx.For("plan", "pl1")
	ph1Settled, ph1Reserved := idx.For("phase", "ph1")
	if ph1Settled != pl1Settled || ph1Reserved != pl1Reserved {
		t.Errorf("ph1 (settled=%d reserved=%d) != its sole plan pl1 (settled=%d reserved=%d)",
			ph1Settled, ph1Reserved, pl1Settled, pl1Reserved)
	}
	if pl1Settled != 1000 || pl1Reserved != 200 {
		t.Errorf("pl1 settled=%d reserved=%d, want 1000/200 (t1=700+200 reserved, t2=300+0)", pl1Settled, pl1Reserved)
	}
}

// TestSubtreeSpendIndex_OrphanPlanAttributedToNoAncestor proves an orphan
// Plan's spend is excluded from every ancestor's totals, matching
// DescendantTaskUIDs, while remaining independently queryable by name.
func TestSubtreeSpendIndex_OrphanPlanAttributedToNoAncestor(t *testing.T) {
	c := buildSpendIndexFixture(t)
	idx, err := SubtreeSpendIndex(context.Background(), c, nil, "default")
	if err != nil {
		t.Fatalf("SubtreeSpendIndex: %v", err)
	}

	orphanSettled, orphanReserved := idx.For("plan", "orphan-pl")
	if orphanSettled != 50 || orphanReserved != 25 {
		t.Errorf("orphan-pl settled=%d reserved=%d, want 50/25 (queried directly)", orphanSettled, orphanReserved)
	}

	// Neither ms1 nor lonely-ms (nor any Phase) should include the orphan's
	// spend — ms1's total is exactly ph1+ph2 (asserted above), which by
	// construction excludes the orphan since orphan-pl's PhaseRef names no
	// real Phase.
	msSettled, msReserved := idx.For("milestone", "ms1")
	if msSettled != 2500 || msReserved != 200 {
		t.Errorf("ms1 settled=%d reserved=%d, want 2500/200 (orphan's 50/25 excluded)", msSettled, msReserved)
	}
}

// TestSubtreeSpendIndex_UnknownNameReturnsZeros proves For on an unknown
// kind or name returns (0, 0) rather than an error — a display path must
// not fail on a stale name.
func TestSubtreeSpendIndex_UnknownNameReturnsZeros(t *testing.T) {
	c := buildSpendIndexFixture(t)
	idx, err := SubtreeSpendIndex(context.Background(), c, nil, "default")
	if err != nil {
		t.Fatalf("SubtreeSpendIndex: %v", err)
	}

	settled, reserved := idx.For("phase", "does-not-exist")
	if settled != 0 || reserved != 0 {
		t.Errorf("unknown name: settled=%d reserved=%d, want 0/0", settled, reserved)
	}
	settled, reserved = idx.For("bogus-kind", "ms1")
	if settled != 0 || reserved != 0 {
		t.Errorf("unknown kind: settled=%d reserved=%d, want 0/0", settled, reserved)
	}
}

// TestSubtreeSpendIndex_ListErrorPropagates proves a List failure during
// index construction is returned, never swallowed into a partial index.
func TestSubtreeSpendIndex_ListErrorPropagates(t *testing.T) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	wantErr := errors.New("boom: task list failed")
	c := fake.NewClientBuilder().
		WithScheme(s).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*tidev1alpha3.TaskList); ok {
					return wantErr
				}
				return cl.List(ctx, list, opts...)
			},
		}).
		Build()

	_, err := SubtreeSpendIndex(context.Background(), c, nil, "default")
	if err == nil {
		t.Fatal("expected an error to propagate, got nil")
	}
	if !errors.Is(err, wantErr) {
		t.Fatalf("expected wrapped %v; got %v", wantErr, err)
	}
}

// TestSubtreeSpendIndex_JobsListedViaJobsReader pins the WR-01 split-reader
// contract: when a dedicated jobsReader is supplied, the Jobs List rides it
// exclusively — the primary reader (production: the dashboard's cache-backed
// client, whose lazily-started Jobs informer is the Phase 62 UAT failure
// mode) is never asked for Jobs. The primary reader here FAILS any JobList,
// so a regression routing the Jobs read back through it turns this test red.
func TestSubtreeSpendIndex_JobsListedViaJobsReader(t *testing.T) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	primary := fake.NewClientBuilder().
		WithScheme(s).
		WithObjects(spendIndexFixtureObjects()...).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				if _, ok := list.(*batchv1.JobList); ok {
					return errors.New("boom: Jobs List rode the primary reader, want jobsReader")
				}
				return cl.List(ctx, list, opts...)
			},
		}).
		Build()
	jobsReader := newSubtreeFakeClient(t, spendIndexFixtureObjects()...)

	idx, err := SubtreeSpendIndex(context.Background(), primary, jobsReader, "default")
	if err != nil {
		t.Fatalf("SubtreeSpendIndex: %v", err)
	}

	// Reserved figures can only have come from jobsReader's Jobs.
	settled, reserved := idx.For("plan", "pl1")
	if settled != 1000 || reserved != 200 {
		t.Errorf("pl1 settled=%d reserved=%d, want 1000/200 (reserved via jobsReader)", settled, reserved)
	}
}

// TestReservedCostJobSelectorMatchesLabelFilter pins ReservedCostJobSelector
// (Phase 62-17, the dashboard's cache-level informer scope) to the SAME Job
// set client.HasLabels{reservedCostLabel} already selects for
// SubtreeReservedFromJobs/SubtreeSpendIndex above — a cache selector any
// looser than "the label is present" would let the two channels drift.
func TestReservedCostJobSelectorMatchesLabelFilter(t *testing.T) {
	sel := ReservedCostJobSelector()

	withLabel := makeReservedJob("j-with-label", "uid-t1", "task", 1, "600")
	if !sel.Matches(k8slabels.Set(withLabel.Labels)) {
		t.Errorf("selector does not match a Job carrying %s, want match", reservedCostLabel)
	}

	withoutLabel := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "j-no-label", Namespace: "default"}}
	if sel.Matches(k8slabels.Set(withoutLabel.Labels)) {
		t.Errorf("selector matched a Job without %s, want no match", reservedCostLabel)
	}

	// Exists, not a value comparison — a malformed value is still a match at
	// the cache-scope layer; eligibleReservedJob is what rejects it at read
	// time, and that read-time contract must not change here.
	arbitraryValue := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
		Name: "j-arbitrary", Namespace: "default",
		Labels: map[string]string{reservedCostLabel: "not-a-number"},
	}}
	if !sel.Matches(k8slabels.Set(arbitraryValue.Labels)) {
		t.Errorf("selector did not match a Job with an arbitrary label value, want Exists-only match")
	}
}

func TestSubtreeIncludesPlannerLevelObligations(t *testing.T) {
	objects := reservationFixtureObjects(spendIndexFixtureObjects()...)
	var plan *tidev1alpha3.Plan
	for _, obj := range objects {
		if p, ok := obj.(*tidev1alpha3.Plan); ok && p.Name == "pl1" {
			plan = p
		}
	}
	plan.UID = "plan-uid"
	job := makeReservedJob("tide-verifier-plan-plan-uid-1", "plan-uid", "plan", 1, "30")
	job.UID = "plan-verifier-job"
	job.Labels["tideproject.k8s/role"] = "verifier"
	job.Labels["tideproject.k8s/attempt"] = "1"
	job.Labels[projectUIDLabel] = "reservation-project-uid"
	job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(plan, tidev1alpha3.GroupVersion.WithKind("Plan"))}
	objects = append(objects, job)
	c := newSubtreeFakeClient(t, objects...)
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(context.Background(), c, store); err != nil {
		t.Fatal(err)
	}
	idx, err := SubtreeSpendIndex(context.Background(), c, nil, "default")
	if err != nil {
		t.Fatal(err)
	}
	for _, node := range [][2]string{{"Plan", "pl1"}, {"Phase", "ph1"}, {"Milestone", "ms1"}} {
		_, reserved, err := SubtreeCommittedCents(context.Background(), c, store, "default", node[0], node[1])
		if err != nil || reserved != 230 {
			t.Errorf("live %v reserved=%d err=%v, want230", node, reserved, err)
		}
		_, reserved = idx.For(node[0], node[1])
		if reserved != 230 {
			t.Errorf("index %v reserved=%d want230", node, reserved)
		}
	}
}
