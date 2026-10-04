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

// Plan 62-09 Task 2 — RED tests for `tide budget set|unset|move`.
package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// reservedCostLabel/taskUIDLabel mirror the unexported label keys internal/budget
// stamps on dispatch Jobs (internal/budget/reservation.go) — duplicated here
// as literal strings since they are unexported across the package boundary.
const (
	budgetTestReservedCostLabel = "tideproject.k8s/estimated-cost"
	budgetTestTaskUIDLabel      = "tideproject.k8s/task-uid"
)

func budgetFixtureMilestone(name string, allocatedCents int64) *tidev1alpha3.Milestone {
	var env *tidev1alpha3.BudgetEnvelope
	if allocatedCents >= 0 {
		env = &tidev1alpha3.BudgetEnvelope{AllocatedCents: allocatedCents}
	}
	return &tidev1alpha3.Milestone{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.MilestoneSpec{Budget: env},
	}
}

func budgetFixturePhase(name string, allocatedCents int64) *tidev1alpha3.Phase {
	var env *tidev1alpha3.BudgetEnvelope
	if allocatedCents >= 0 {
		env = &tidev1alpha3.BudgetEnvelope{AllocatedCents: allocatedCents}
	}
	return &tidev1alpha3.Phase{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "default"},
		Spec:       tidev1alpha3.PhaseSpec{Budget: env},
	}
}

// ---------- budget set ----------

func TestBudgetSet_CreatesEnvelope(t *testing.T) {
	ph := budgetFixturePhase("ph-a", -1) // no envelope yet
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(ph).Build()

	var out bytes.Buffer
	if err := budgetSetRun(context.Background(), c, "default", "phase/ph-a", 5000, &out); err != nil {
		t.Fatalf("budgetSetRun: %v", err)
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Budget == nil || got.Spec.Budget.AllocatedCents != 5000 {
		t.Errorf("expected AllocatedCents=5000; got %+v", got.Spec.Budget)
	}
	if !strings.Contains(out.String(), "$50.00") {
		t.Errorf("expected USD rendering in output; got %q", out.String())
	}
}

func TestBudgetSet_ZeroIsAcceptedNotUnset(t *testing.T) {
	ph := budgetFixturePhase("ph-a", 1000)
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(ph).Build()

	if err := budgetSetRun(context.Background(), c, "default", "phase/ph-a", 0, io.Discard); err != nil {
		t.Fatalf("budgetSetRun with --amount 0: %v", err)
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Budget == nil {
		t.Fatal("expected the envelope to remain SET (not nil) after --amount 0")
	}
	if got.Spec.Budget.AllocatedCents != 0 {
		t.Errorf("AllocatedCents = %d, want 0", got.Spec.Budget.AllocatedCents)
	}
}

func TestBudgetSet_NegativeAmountRejected(t *testing.T) {
	ph := budgetFixturePhase("ph-a", -1)
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(ph).Build()

	err := budgetSetRun(context.Background(), c, "default", "phase/ph-a", -100, io.Discard)
	if err == nil {
		t.Fatal("expected a negative --amount to be rejected")
	}
}

func TestBudgetSet_PlanAndTaskExcluded(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).Build()

	for _, target := range []string{"plan/pl-a", "task/t-a"} {
		if err := budgetSetRun(context.Background(), c, "default", target, 100, io.Discard); err == nil {
			t.Errorf("expected %q to be rejected — envelopes are Milestone/Phase only", target)
		}
	}
}

// ---------- budget unset ----------

func TestBudgetUnset_RemovesEnvelope(t *testing.T) {
	ph := budgetFixturePhase("ph-a", 1000)
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(ph).Build()

	if err := budgetUnsetRun(context.Background(), c, "default", "phase/ph-a", io.Discard); err != nil {
		t.Fatalf("budgetUnsetRun: %v", err)
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Budget != nil {
		t.Errorf("expected Spec.Budget to be nil after unset; got %+v", got.Spec.Budget)
	}
}

// ---------- budget move ----------

func TestBudgetMove_ShrinksFromThenGrowsTo(t *testing.T) {
	msA := budgetFixtureMilestone("ms-a", 10_000)
	phB := budgetFixturePhase("ph-b", 2_000)
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(msA, phB).Build()

	var out bytes.Buffer
	err := budgetMoveRun(context.Background(), c, "default", "milestone/ms-a", "phase/ph-b", 1_000, &out)
	if err != nil {
		t.Fatalf("budgetMoveRun: %v", err)
	}

	var gotFrom tidev1alpha3.Milestone
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-a"}, &gotFrom); gerr != nil {
		t.Fatalf("get milestone: %v", gerr)
	}
	if gotFrom.Spec.Budget.AllocatedCents != 9_000 {
		t.Errorf("--from AllocatedCents = %d, want 9000", gotFrom.Spec.Budget.AllocatedCents)
	}

	var gotTo tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-b"}, &gotTo); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if gotTo.Spec.Budget.AllocatedCents != 3_000 {
		t.Errorf("--to AllocatedCents = %d, want 3000", gotTo.Spec.Budget.AllocatedCents)
	}
}

func TestBudgetMove_CrossKindAllowed(t *testing.T) {
	// D-12b: moving between a Milestone and a Phase (different kinds) is
	// allowed — envelopes are independent ceilings with no cross-object sum
	// validation.
	msA := budgetFixtureMilestone("ms-a", 500)
	phB := budgetFixturePhase("ph-b", -1) // no envelope yet
	c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(msA, phB).Build()

	if err := budgetMoveRun(context.Background(), c, "default", "milestone/ms-a", "phase/ph-b", 200, io.Discard); err != nil {
		t.Fatalf("budgetMoveRun cross-kind: %v", err)
	}

	var gotTo tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-b"}, &gotTo); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if gotTo.Spec.Budget == nil || gotTo.Spec.Budget.AllocatedCents != 200 {
		t.Errorf("expected --to envelope created with 200 cents; got %+v", gotTo.Spec.Budget)
	}
}

func TestBudgetMove_FailedValidationIssuesZeroPatches(t *testing.T) {
	msA := budgetFixtureMilestone("ms-a", 100) // only 100 available
	phB := budgetFixturePhase("ph-b", 0)
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(msA, phB).Build()

	var patchCalls atomic.Int32
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			patchCalls.Add(1)
			return cl.Patch(ctx, obj, patch, opts...)
		},
	})

	// Request moving 500 cents when only 100 are allocated (0 committed) —
	// validation must fail before any patch.
	err := budgetMoveRun(context.Background(), c, "default", "milestone/ms-a", "phase/ph-b", 500, io.Discard)
	if err == nil {
		t.Fatal("expected validation failure for a move exceeding remaining headroom")
	}
	if n := patchCalls.Load(); n != 0 {
		t.Errorf("expected 0 Patch calls on a failed validation; got %d", n)
	}
}

func TestBudgetMove_SecondPatchFailureReportsLandedPatchAndCompletingCommand(t *testing.T) {
	msA := budgetFixtureMilestone("ms-a", 5_000)
	phB := budgetFixturePhase("ph-b", 1_000)
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(msA, phB).Build()

	const failMsg = "injected second-patch failure"
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if _, ok := obj.(*tidev1alpha3.Phase); ok {
				return errors.New(failMsg)
			}
			return cl.Patch(ctx, obj, patch, opts...)
		},
	})

	err := budgetMoveRun(context.Background(), c, "default", "milestone/ms-a", "phase/ph-b", 1_000, io.Discard)
	if err == nil {
		t.Fatal("expected the injected second-patch failure to surface")
	}
	if !strings.Contains(err.Error(), failMsg) {
		t.Errorf("expected the underlying failure message; got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "SMALLER") {
		t.Errorf("expected the error to state total allocation is now smaller; got %q", err.Error())
	}
	if !strings.Contains(err.Error(), "tide budget set") {
		t.Errorf("expected the completing command to be printed; got %q", err.Error())
	}

	// The --from shrink DID land (fail-safe direction, D-11).
	var gotFrom tidev1alpha3.Milestone
	if gerr := base.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-a"}, &gotFrom); gerr != nil {
		t.Fatalf("get milestone: %v", gerr)
	}
	if gotFrom.Spec.Budget.AllocatedCents != 4_000 {
		t.Errorf("--from AllocatedCents = %d, want 4000 (shrink landed despite --to failure)", gotFrom.Spec.Budget.AllocatedCents)
	}
}

func TestBudgetMove_ValidationAccountsForReservedFromJobs(t *testing.T) {
	for _, kind := range []string{"Task", "Plan"} {
		t.Run(kind, func(t *testing.T) {
			// A 1000-cent envelope with a 400-cent in-flight Job reservation (owned
			// by a real descendant Task under the Milestone's ownership chain) leaves
			// only 600 remaining — a move of 700 must be refused even though the
			// envelope's own AllocatedCents (1000) would otherwise appear to cover it.
			msA := budgetFixtureMilestone("ms-a", 1_000)
			phA := &tidev1alpha3.Phase{
				ObjectMeta: metav1.ObjectMeta{Name: "ph-a", Namespace: "default"},
				Spec:       tidev1alpha3.PhaseSpec{MilestoneRef: "ms-a"},
			}
			plA := &tidev1alpha3.Plan{
				ObjectMeta: metav1.ObjectMeta{Name: "pl-a", Namespace: "default"},
				Spec:       tidev1alpha3.PlanSpec{PhaseRef: "ph-a"},
			}
			tkX := &tidev1alpha3.Task{
				ObjectMeta: metav1.ObjectMeta{Name: "tk-x", Namespace: "default", UID: types.UID("task-uid-x")},
				Spec:       tidev1alpha3.TaskSpec{PlanRef: "pl-a"},
			}
			phB := budgetFixturePhase("ph-b", 0)
			inFlightJob := &batchv1.Job{
				ObjectMeta: metav1.ObjectMeta{
					Name:      "tide-task-task-uid-x-1",
					UID:       "reserved-job",
					Namespace: "default",
					Labels: map[string]string{
						budgetTestReservedCostLabel: strconv.Itoa(400),
						budgetTestTaskUIDLabel:      "task-uid-x",
					},
				},
				Status: batchv1.JobStatus{Active: 1},
			}
			project := projectFixture("project", 10000, 0, 0)
			project.UID = "project-uid"
			tkX.Status.Attempt = 1
			inFlightJob.Labels["tideproject.k8s/project-uid"] = string(project.UID)
			inFlightJob.Labels["tideproject.k8s/attempt"] = "1"
			inFlightJob.Labels["tideproject.k8s/role"] = "executor"
			inFlightJob.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(tkX, tidev1alpha3.GroupVersion.WithKind("Task"))}
			if kind == "Plan" {
				plA.UID = "plan-uid"
				inFlightJob.Name = "tide-plan-plan-uid-1"
				inFlightJob.Labels[budgetTestTaskUIDLabel] = string(plA.UID)
				inFlightJob.Labels["tideproject.k8s/role"] = "planner"
				inFlightJob.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(plA, tidev1alpha3.GroupVersion.WithKind("Plan"))}
			}
			c := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(project, msA, phA, plA, tkX, phB, inFlightJob).Build()

			err := budgetMoveRun(context.Background(), c, "default", "milestone/ms-a", "phase/ph-b", 700, io.Discard)
			if kind == "Plan" {
				if err != nil {
					t.Fatalf("planner reservation consumed executor allocation: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "has only $6.00 remaining") {
				t.Fatalf("expected reservation-based refusal with 600 cents remaining, got %v", err)
			}
		})
	}
}

// ---------- WR-07: same-target guard + concurrent-write safety ----------

// TestBudgetMove_SameTargetRejected is WR-07's regression lock. With no
// same-target guard, `--from X --to X` passed validation, shrank the envelope
// to alloc-N, then grew from the STALE pre-shrink snapshot (toObj was fetched
// before the shrink) to alloc+N — the operator's envelope netted +N out of
// thin air, violating the command's own fail-safe framing ("can only
// under-allocate").
func TestBudgetMove_SameTargetRejected(t *testing.T) {
	phA := budgetFixturePhase("ph-a", 1_000)
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(phA).Build()

	var patchCalls atomic.Int32
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			patchCalls.Add(1)
			return cl.Patch(ctx, obj, patch, opts...)
		},
	})

	err := budgetMoveRun(context.Background(), c, "default", "phase/ph-a", "phase/ph-a", 400, io.Discard)
	if err == nil {
		t.Fatal("expected --from == --to to be rejected: it mints allocation out of thin air")
	}
	if !strings.Contains(err.Error(), "same envelope") {
		t.Errorf("error = %v; want it to name the same-envelope rejection", err)
	}
	if n := patchCalls.Load(); n != 0 {
		t.Errorf("expected 0 Patch calls on a same-target move; got %d", n)
	}

	var got tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-a"}, &got); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if got.Spec.Budget.AllocatedCents != 1_000 {
		t.Errorf("AllocatedCents = %d; want an untouched 1000 — a same-target move must never net +N",
			got.Spec.Budget.AllocatedCents)
	}
}

// TestBudgetMove_ConcurrentEnvelopeWriteSurfacesConflict is WR-07's second
// half. Both patches were plain client.MergeFrom absolute-value writes
// computed from pre-read snapshots, so a concurrent envelope write (another
// `move`, a cull refund's ancestor credit) landing in the read-to-patch
// window was silently overwritten — a lost update on money. Optimistic-locked
// patches surface it as a Conflict instead.
func TestBudgetMove_ConcurrentEnvelopeWriteSurfacesConflict(t *testing.T) {
	msA := budgetFixtureMilestone("ms-a", 10_000)
	phB := budgetFixturePhase("ph-b", 2_000)
	base := fake.NewClientBuilder().WithScheme(testScheme(t)).WithObjects(msA, phB).Build()

	// Simulate a concurrent writer landing on --from between the CLI's Get and
	// its own patch.
	raced := false
	c := interceptor.NewClient(base, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if _, isMS := obj.(*tidev1alpha3.Milestone); isMS && !raced {
				raced = true
				var live tidev1alpha3.Milestone
				if err := cl.Get(ctx, types.NamespacedName{Namespace: "default", Name: "ms-a"}, &live); err != nil {
					return err
				}
				live.Spec.Budget.AllocatedCents = 7_777 // somebody else's write
				if err := cl.Update(ctx, &live); err != nil {
					return err
				}
			}
			return cl.Patch(ctx, obj, patch, opts...)
		},
	})

	err := budgetMoveRun(context.Background(), c, "default", "milestone/ms-a", "phase/ph-b", 1_000, io.Discard)
	if err == nil {
		t.Fatal("expected a Conflict when a concurrent envelope write lands in the read-to-patch window")
	}

	var gotFrom tidev1alpha3.Milestone
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ms-a"}, &gotFrom); gerr != nil {
		t.Fatalf("get milestone: %v", gerr)
	}
	if gotFrom.Spec.Budget.AllocatedCents != 7_777 {
		t.Errorf("--from AllocatedCents = %d; want the concurrent writer's 7777 preserved, not clobbered by the CLI's stale 9000",
			gotFrom.Spec.Budget.AllocatedCents)
	}

	var gotTo tidev1alpha3.Phase
	if gerr := c.Get(context.Background(), types.NamespacedName{Namespace: "default", Name: "ph-b"}, &gotTo); gerr != nil {
		t.Fatalf("get phase: %v", gerr)
	}
	if gotTo.Spec.Budget.AllocatedCents != 2_000 {
		t.Errorf("--to AllocatedCents = %d; want an untouched 2000 — the grow must never run after a failed shrink",
			gotTo.Spec.Budget.AllocatedCents)
	}
}
