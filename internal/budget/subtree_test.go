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

// Package budget unit tests for subtree.go.
package budget

import (
	"context"
	"errors"
	"sort"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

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

func subtreeTask(name, planRef string, uid types.UID, costCents int64) *tidev1alpha3.Task {
	return &tidev1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default", UID: uid},
		Spec:       tidev1alpha3.TaskSpec{PlanRef: planRef},
		Status: tidev1alpha3.TaskStatus{
			LoopStatus: tidev1alpha3.LoopStatus{CostCents: costCents},
		},
	}
}

func subtreePlan(name, phaseRef string) *tidev1alpha3.Plan {
	return &tidev1alpha3.Plan{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.PlanSpec{PhaseRef: phaseRef},
	}
}

func subtreePhase(name, milestoneRef string) *tidev1alpha3.Phase {
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.PhaseSpec{MilestoneRef: milestoneRef},
	}
}

func sortedStrings(ss []string) []string {
	got := append([]string(nil), ss...)
	sort.Strings(got)
	return got
}

func TestDescendantTaskUIDs_Milestone(t *testing.T) {
	ph1 := subtreePhase("ph-1", "ms-a")
	ph2 := subtreePhase("ph-2", "ms-a")
	phOther := subtreePhase("ph-other", "ms-b")
	pl1 := subtreePlan("pl-1", "ph-1")
	pl2 := subtreePlan("pl-2", "ph-2")
	plOther := subtreePlan("pl-other", "ph-other")
	t1 := subtreeTask("t-1", "pl-1", "uid-1", 100)
	t2 := subtreeTask("t-2", "pl-2", "uid-2", 200)
	tOther := subtreeTask("t-other", "pl-other", "uid-other", 300)

	c := newSubtreeFakeClient(t, ph1, ph2, phOther, pl1, pl2, plOther, t1, t2, tOther)

	uids, err := DescendantTaskUIDs(context.Background(), c, "default", "milestone", "ms-a")
	if err != nil {
		t.Fatalf("DescendantTaskUIDs: %v", err)
	}
	want := []string{"uid-1", "uid-2"}
	got := sortedStrings(uids)
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("DescendantTaskUIDs(milestone) = %v, want %v", got, want)
	}
}

func TestDescendantTaskUIDs_Phase(t *testing.T) {
	pl1 := subtreePlan("pl-1", "ph-a")
	pl2 := subtreePlan("pl-2", "ph-b")
	t1 := subtreeTask("t-1", "pl-1", "uid-1", 0)
	t2 := subtreeTask("t-2", "pl-2", "uid-2", 0)
	c := newSubtreeFakeClient(t, pl1, pl2, t1, t2)

	uids, err := DescendantTaskUIDs(context.Background(), c, "default", "phase", "ph-a")
	if err != nil {
		t.Fatalf("DescendantTaskUIDs: %v", err)
	}
	if len(uids) != 1 || uids[0] != "uid-1" {
		t.Errorf("DescendantTaskUIDs(phase) = %v, want [uid-1]", uids)
	}
}

func TestDescendantTaskUIDs_Plan(t *testing.T) {
	t1 := subtreeTask("t-1", "pl-a", "uid-1", 0)
	t2 := subtreeTask("t-2", "pl-b", "uid-2", 0)
	c := newSubtreeFakeClient(t, t1, t2)

	uids, err := DescendantTaskUIDs(context.Background(), c, "default", "plan", "pl-a")
	if err != nil {
		t.Fatalf("DescendantTaskUIDs: %v", err)
	}
	if len(uids) != 1 || uids[0] != "uid-1" {
		t.Errorf("DescendantTaskUIDs(plan) = %v, want [uid-1]", uids)
	}
}

func TestDescendantTaskUIDs_Task(t *testing.T) {
	t1 := subtreeTask("t-1", "pl-a", "uid-1", 0)
	c := newSubtreeFakeClient(t, t1)

	uids, err := DescendantTaskUIDs(context.Background(), c, "default", "task", "t-1")
	if err != nil {
		t.Fatalf("DescendantTaskUIDs: %v", err)
	}
	if len(uids) != 1 || uids[0] != "uid-1" {
		t.Errorf("DescendantTaskUIDs(task) = %v, want [uid-1]", uids)
	}
}

func TestDescendantTaskUIDs_MilestoneWithNoPhasesReturnsEmpty(t *testing.T) {
	c := newSubtreeFakeClient(t)
	uids, err := DescendantTaskUIDs(context.Background(), c, "default", "milestone", "ms-lonely")
	if err != nil {
		t.Fatalf("DescendantTaskUIDs: %v", err)
	}
	if len(uids) != 0 {
		t.Errorf("expected empty slice for a Milestone with no Phases; got %v", uids)
	}
}

// TestDescendantTaskUIDs_OrphanPlanExcluded pins D-62-07c: a Plan whose
// PhaseRef names no existing Phase must be excluded from EVERY ancestor's
// subtree, never silently attributed to one.
func TestDescendantTaskUIDs_OrphanPlanExcluded(t *testing.T) {
	ph1 := subtreePhase("ph-1", "ms-a")
	orphanPlan := subtreePlan("pl-orphan", "ph-does-not-exist")
	orphanTask := subtreeTask("t-orphan", "pl-orphan", "uid-orphan", 999)
	c := newSubtreeFakeClient(t, ph1, orphanPlan, orphanTask)

	uids, err := DescendantTaskUIDs(context.Background(), c, "default", "milestone", "ms-a")
	if err != nil {
		t.Fatalf("DescendantTaskUIDs: %v", err)
	}
	for _, u := range uids {
		if u == "uid-orphan" {
			t.Errorf("orphan Plan's Task must be excluded from the Milestone subtree; got %v", uids)
		}
	}

	settled, err := SubtreeSettledCents(context.Background(), c, "default", "milestone", "ms-a")
	if err != nil {
		t.Fatalf("SubtreeSettledCents: %v", err)
	}
	if settled != 0 {
		t.Errorf("orphan Plan's spend must not be attributed to an unrelated Milestone; settled = %d", settled)
	}
}

func TestDescendantTaskUIDs_ListErrorPropagates(t *testing.T) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := tidev1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme tidev1alpha3: %v", err)
	}
	base := fake.NewClientBuilder().WithScheme(s).Build()
	injected := errors.New("injected list failure")
	c := interceptor.NewClient(base, interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*tidev1alpha3.PhaseList); ok {
				return injected
			}
			return cl.List(ctx, list, opts...)
		},
	})

	_, err := DescendantTaskUIDs(context.Background(), c, "default", "milestone", "ms-a")
	if err == nil {
		t.Fatal("expected the injected List error to propagate, not be silently swallowed")
	}
}

func TestSubtreeSettledCents_SumsAcrossDescendants(t *testing.T) {
	ph1 := subtreePhase("ph-1", "ms-a")
	pl1 := subtreePlan("pl-1", "ph-1")
	t1 := subtreeTask("t-1", "pl-1", "uid-1", 150)
	t2 := subtreeTask("t-2", "pl-1", "uid-2", 250)
	t3zero := subtreeTask("t-3", "pl-1", "uid-3", 0)
	c := newSubtreeFakeClient(t, ph1, pl1, t1, t2, t3zero)

	settled, err := SubtreeSettledCents(context.Background(), c, "default", "milestone", "ms-a")
	if err != nil {
		t.Fatalf("SubtreeSettledCents: %v", err)
	}
	if settled != 400 {
		t.Errorf("SubtreeSettledCents = %d, want 400 (150+250+0)", settled)
	}
}

func TestSubtreeCommittedCents_UsesLiveStore(t *testing.T) {
	t1 := subtreeTask("t-1", "pl-a", "uid-1", 100)
	c := newSubtreeFakeClient(t, t1)
	store := NewReservationStore()
	store.Reserve("uid-1", 75)

	settled, reserved, err := SubtreeCommittedCents(context.Background(), c, store, "default", "plan", "pl-a")
	if err != nil {
		t.Fatalf("SubtreeCommittedCents: %v", err)
	}
	if settled != 100 {
		t.Errorf("settled = %d, want 100", settled)
	}
	if reserved != 75 {
		t.Errorf("reserved = %d, want 75", reserved)
	}
}

func TestSubtreeReservedFromJobs_MirrorsRederiveReservations(t *testing.T) {
	prodJob := makeJobWithCostLabel("job-prod", "uid-1", 250, 1)
	prodJob.Namespace = "default"
	prodJob.Labels[levelLabel] = "task"

	terminatedJob := makeJobWithCostLabel("job-done", "uid-2", 500, 0) // Active=0
	terminatedJob.Namespace = "default"

	evalJob := makeJobWithCostLabel("job-eval", "uid-3", 999, 1)
	evalJob.Namespace = "default"
	evalJob.Labels[levelLabel] = systemLevel

	notInSubtree := makeJobWithCostLabel("job-elsewhere", "uid-not-wanted", 1000, 1)
	notInSubtree.Namespace = "default"

	c := newBudgetFakeClient(t, prodJob, terminatedJob, evalJob, notInSubtree)

	got, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"uid-1", "uid-2", "uid-3"})
	if err != nil {
		t.Fatalf("SubtreeReservedFromJobs: %v", err)
	}
	if got != 250 {
		t.Errorf("SubtreeReservedFromJobs = %d, want 250 (only the active, non-system, in-subtree Job)", got)
	}
}

func TestSubtreeReservedFromJobs_EmptyUIDsReturnsZero(t *testing.T) {
	c := newBudgetFakeClient(t)
	got, err := SubtreeReservedFromJobs(context.Background(), c, "default", nil)
	if err != nil {
		t.Fatalf("SubtreeReservedFromJobs: %v", err)
	}
	if got != 0 {
		t.Errorf("SubtreeReservedFromJobs(nil) = %d, want 0", got)
	}
}

func TestSubtreeReservedFromJobs_ListErrorPropagates(t *testing.T) {
	s := runtime.NewScheme()
	if err := clientgoscheme.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	base := fake.NewClientBuilder().WithScheme(s).Build()
	injected := errors.New("injected job list failure")
	c := interceptor.NewClient(base, interceptor.Funcs{
		List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			return injected
		},
	})

	_, err := SubtreeReservedFromJobs(context.Background(), c, "default", []string{"uid-1"})
	if err == nil {
		t.Fatal("expected the injected List error to propagate, not be silently swallowed into 0")
	}
}
