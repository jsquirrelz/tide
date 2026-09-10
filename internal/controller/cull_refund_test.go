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

// Plan 62-07 Task 3 — pure Go tests (fake controller-runtime client, no
// envtest/Ginkgo — mirrors cull_cascade_test.go's conventions, reusing its
// newCull* fixture builders) for cullRefund's arithmetic, ordering, and
// exactly-once guarantees.
package controller

import (
	"context"
	"errors"
	"testing"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/owner"
)

var cullRefundFixedRequestedAt = metav1.NewTime(time.Date(2026, 8, 6, 10, 0, 0, 0, time.UTC))

// TestCullRefund_ArithmeticAndAncestorCredit proves the core arithmetic
// (D-62-07d): a culled Phase with a 5000-cent envelope and 1200 cents
// committed refunds 3800 cents to its Milestone's envelope and retires its
// own envelope to 1200.
func TestCullRefund_ArithmeticAndAncestorCredit(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Status.LoopStatus.CostCents = 1200

	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	moved, err := cullRefund(store)(ctx, c, project, res)
	if err != nil {
		t.Fatalf("cullRefund: %v", err)
	}
	if moved != 3800 {
		t.Errorf("moved = %d; want 3800", moved)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, cullObjKey("ph"), &gotPh); err != nil {
		t.Fatalf("get ph: %v", err)
	}
	if gotPh.Spec.Budget.AllocatedCents != 1200 {
		t.Errorf("ph.Spec.Budget.AllocatedCents = %d; want 1200 (retired to committed)", gotPh.Spec.Budget.AllocatedCents)
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, cullObjKey("ms"), &gotMS); err != nil {
		t.Fatalf("get ms: %v", err)
	}
	if gotMS.Spec.Budget.AllocatedCents != 5800 {
		t.Errorf("ms.Spec.Budget.AllocatedCents = %d; want 5800 (2000 + 3800 refund)", gotMS.Spec.Budget.AllocatedCents)
	}
}

// TestCullRefund_MeasureBeforeRelease proves committed is measured BEFORE
// releasing any reservation (T-62-07-02): a live in-flight reservation for
// one of the culled Tasks must still be counted in the refund arithmetic.
// If release happened first, the refund would be inflated by the
// in-flight amount (3800 instead of the correct 3500).
func TestCullRefund_MeasureBeforeRelease(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 0}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl") // terminal, already settled
	t1.Status.LoopStatus.CostCents = 1200
	t2 := newCullTask("t2", "pl") // still in-flight when culled — never settled

	c := newCullFakeClient(t, project, ms, ph, pl, t1, t2)
	store := budget.NewReservationStore()
	store.Reserve(string(t2.UID), 300) // the in-flight reservation

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID), string(t2.UID)},
	}
	moved, err := cullRefund(store)(ctx, c, project, res)
	if err != nil {
		t.Fatalf("cullRefund: %v", err)
	}
	// committed = settled(1200) + reserved(300) = 1500; refund = 5000-1500 = 3500.
	if moved != 3500 {
		t.Errorf("moved = %d; want 3500 (measured BEFORE release — a wrong post-release order would yield 3800)", moved)
	}
	if got := store.ReservedFor(string(t2.UID)); got != 0 {
		t.Errorf("t2's reservation = %d after cullRefund; want 0 (released)", got)
	}
}

// TestCullRefund_NoEnvelopeStillReleases proves a seed with no envelope at
// all (a Task, which never carries Spec.Budget) refunds 0 and STILL
// releases every culled Task's reservation (T-62-07-04).
func TestCullRefund_NoEnvelopeStillReleases(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ph := newCullPhase("ph", "ms")
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}

	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()
	store.Reserve(string(t1.UID), 400)

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Task", Name: "t1", UID: t1.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	moved, err := cullRefund(store)(ctx, c, project, res)
	if err != nil {
		t.Fatalf("cullRefund: %v", err)
	}
	if moved != 0 {
		t.Errorf("moved = %d; want 0 (Task seeds never carry an envelope)", moved)
	}
	if got := store.ReservedFor(string(t1.UID)); got != 0 {
		t.Errorf("t1's reservation = %d after cullRefund; want 0 (released even with no envelope)", got)
	}
}

// TestCullRefund_NoAncestorEnvelope_RecordsZero proves a seed whose
// ancestors carry no envelope moves nothing (T-62-07-06 — the span/return
// records what MOVED, never a notional amount) while still retiring the
// seed's own envelope to committed.
func TestCullRefund_NoAncestorEnvelope_RecordsZero(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms") // no Spec.Budget set
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Status.LoopStatus.CostCents = 1200

	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	moved, err := cullRefund(store)(ctx, c, project, res)
	if err != nil {
		t.Fatalf("cullRefund: %v", err)
	}
	if moved != 0 {
		t.Errorf("moved = %d; want 0 (Milestone ancestor has no envelope to receive it)", moved)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, cullObjKey("ph"), &gotPh); err != nil {
		t.Fatalf("get ph: %v", err)
	}
	if gotPh.Spec.Budget.AllocatedCents != 1200 {
		t.Errorf("ph.Spec.Budget.AllocatedCents = %d; want 1200 (still retires to committed even though nothing moved)", gotPh.Spec.Budget.AllocatedCents)
	}
}

// TestCullRefund_NegativeFlooredToZero proves committed exceeding allocated
// floors the refund at 0 (T-62-07-03) — never a negative ancestor patch
// that would silently raise its ceiling — while the seed's own envelope
// still retires to the (higher) committed value.
func TestCullRefund_NegativeFlooredToZero(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 500}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 1000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Status.LoopStatus.CostCents = 1500 // overspent relative to the 1000 envelope

	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	moved, err := cullRefund(store)(ctx, c, project, res)
	if err != nil {
		t.Fatalf("cullRefund: %v", err)
	}
	if moved != 0 {
		t.Errorf("moved = %d; want 0 (committed 1500 > allocated 1000 must floor, never go negative)", moved)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, cullObjKey("ph"), &gotPh); err != nil {
		t.Fatalf("get ph: %v", err)
	}
	if gotPh.Spec.Budget.AllocatedCents != 1500 {
		t.Errorf("ph.Spec.Budget.AllocatedCents = %d; want 1500 (retires to the true committed spend)", gotPh.Spec.Budget.AllocatedCents)
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, cullObjKey("ms"), &gotMS); err != nil {
		t.Fatalf("get ms: %v", err)
	}
	if gotMS.Spec.Budget.AllocatedCents != 500 {
		t.Errorf("ms.Spec.Budget.AllocatedCents = %d; want unchanged 500 (a floored-to-zero refund must not patch the ancestor at all)", gotMS.Spec.Budget.AllocatedCents)
	}
}

// TestCullRefund_SecondRunIsNoOp proves re-running the refund for the same
// seed (same Spec.Culled.RequestedAt) is a no-op: Status.CullRefundKey
// already matches, so no second Release and no second ancestor/self patch —
// the ancestor's envelope must not double-credit.
func TestCullRefund_SecondRunIsNoOp(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Status.LoopStatus.CostCents = 1200

	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	refundFn := cullRefund(store)

	firstMoved, err := refundFn(ctx, c, project, res)
	if err != nil {
		t.Fatalf("first cullRefund: %v", err)
	}
	if firstMoved != 3800 {
		t.Fatalf("first run moved = %d; want 3800", firstMoved)
	}

	secondMoved, err := refundFn(ctx, c, project, res)
	if err != nil {
		t.Fatalf("second cullRefund: %v", err)
	}
	if secondMoved != 0 {
		t.Errorf("second run moved = %d; want 0 (CullRefundKey already matches — no-op)", secondMoved)
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, cullObjKey("ms"), &gotMS); err != nil {
		t.Fatalf("get ms: %v", err)
	}
	if gotMS.Spec.Budget.AllocatedCents != 5800 {
		t.Errorf("ms.Spec.Budget.AllocatedCents = %d after two runs; want 5800 (unchanged from the first run — no double-credit)", gotMS.Spec.Budget.AllocatedCents)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, cullObjKey("ph"), &gotPh); err != nil {
		t.Fatalf("get ph: %v", err)
	}
	if gotPh.Spec.Budget.AllocatedCents != 1200 {
		t.Errorf("ph.Spec.Budget.AllocatedCents = %d after two runs; want unchanged 1200", gotPh.Spec.Budget.AllocatedCents)
	}
}

// TestCullRefund_TransientAncestorPatchIsRetried is WR-02's regression lock.
// The durable marker was stamped before the ancestor credit and the envelope
// retirement, which closed the double-refund window but made the money
// movement at-most-once against ANY transient error — a plain Conflict or a
// momentary apiserver blip on patchAllocatedCents / retireOwnEnvelope
// returned an error with the marker already down, and the requeued pass
// no-op'd on "key already matches". The refund vanished and the seed's
// envelope stayed un-retired, still able to authorize spend.
func TestCullRefund_TransientAncestorPatchIsRetried(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Status.LoopStatus.CostCents = 1200

	failAncestorPatch := true
	c := newCullFakeClientWithInterceptor(t, interceptor.Funcs{
		Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if _, isMS := obj.(*tideprojectv1alpha3.Milestone); isMS && failAncestorPatch {
				return apierrors.NewConflict(
					schema.GroupResource{Group: "tideproject.k8s", Resource: "milestones"}, obj.GetName(),
					errors.New("simulated transient conflict on the ancestor credit"))
			}
			return cl.Patch(ctx, obj, patch, opts...)
		},
	}, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	refundFn := cullRefund(store)

	if _, err := refundFn(ctx, c, project, res); err == nil {
		t.Fatal("expected the injected ancestor-credit failure to surface as an error")
	}

	// The transient failure clears; the requeued pass must complete the SAME
	// money movement rather than no-opping it away.
	failAncestorPatch = false
	moved, err := refundFn(ctx, c, project, res)
	if err != nil {
		t.Fatalf("retry cullRefund: %v", err)
	}
	if moved != 3800 {
		t.Errorf("retry moved = %d; want 3800 — a transient error must not permanently drop the refund", moved)
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, cullObjKey("ms"), &gotMS); err != nil {
		t.Fatalf("get ms: %v", err)
	}
	if gotMS.Spec.Budget.AllocatedCents != 5800 {
		t.Errorf("ms.Spec.Budget.AllocatedCents = %d; want 5800 (2000 + the 3800 refund the retry completed)", gotMS.Spec.Budget.AllocatedCents)
	}

	var gotPh tideprojectv1alpha3.Phase
	if err := c.Get(ctx, cullObjKey("ph"), &gotPh); err != nil {
		t.Fatalf("get ph: %v", err)
	}
	if gotPh.Spec.Budget.AllocatedCents != 1200 {
		t.Errorf("ph.Spec.Budget.AllocatedCents = %d; want 1200 — the seed's envelope must still be retired", gotPh.Spec.Budget.AllocatedCents)
	}

	// And a THIRD pass, now fully settled, must not double-credit.
	thirdMoved, err := refundFn(ctx, c, project, res)
	if err != nil {
		t.Fatalf("third cullRefund: %v", err)
	}
	if thirdMoved != 0 {
		t.Errorf("third run moved = %d; want 0 (terminal marker)", thirdMoved)
	}
	if err := c.Get(ctx, cullObjKey("ms"), &gotMS); err != nil {
		t.Fatalf("re-get ms: %v", err)
	}
	if gotMS.Spec.Budget.AllocatedCents != 5800 {
		t.Errorf("ms.Spec.Budget.AllocatedCents = %d after three passes; want 5800 — no double-credit", gotMS.Spec.Budget.AllocatedCents)
	}
}

// TestCullRefund_EmitsOversightSpanWithMovedAmount proves exactly one
// oversight span is emitted per seed, carrying verb "cull" and the amount
// that actually moved (not a notional computed refund).
func TestCullRefund_EmitsOversightSpanWithMovedAmount(t *testing.T) {
	exp := setupSpanExporter(t)

	ctx := context.Background()
	project := newCullProject("proj")
	project.UID = types.UID(testProjectUID)
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTask("t1", "pl")
	t1.Status.LoopStatus.CostCents = 1200

	c := newCullFakeClient(t, project, ms, ph, pl, t1)
	store := budget.NewReservationStore()

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)},
	}
	if _, err := cullRefund(store)(ctx, c, project, res); err != nil {
		t.Fatalf("cullRefund: %v", err)
	}

	spans := exp.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("recorded %d spans; want exactly 1", len(spans))
	}
	span := spans[0]
	verb, ok := attrValue(span.Attributes, "tide.oversight.verb")
	if !ok || verb.AsString() != "cull" {
		t.Errorf("tide.oversight.verb = %v (found=%v); want \"cull\"", verb, ok)
	}
	node, ok := attrValue(span.Attributes, "tide.oversight.node")
	if !ok || node.AsString() != "phase/ph" {
		t.Errorf("tide.oversight.node = %v (found=%v); want \"phase/ph\"", node, ok)
	}
	refund, ok := attrValue(span.Attributes, "tide.oversight.refund_cents")
	if !ok || refund.AsInt64() != 3800 {
		t.Errorf("tide.oversight.refund_cents = %v (found=%v); want 3800", refund, ok)
	}
	// IN-01: the machine reason is emitted, not just node/verb/refund —
	// without it a cull span cannot distinguish an operator-direct cull from
	// a rescope supersede, and spans are the only record of the decision.
	reason, ok := attrValue(span.Attributes, "tide.oversight.reason")
	if !ok || reason.AsString() != tideprojectv1alpha3.ReasonCulledByOperator {
		t.Errorf("tide.oversight.reason = %v (found=%v); want %q", reason, ok, tideprojectv1alpha3.ReasonCulledByOperator)
	}
}

// newCullTidepoolSibling builds a newCullTask fixture additionally labeled
// as a tidepool sibling (owner.LabelTidepoolGroup/LabelTidepoolRole) — the
// first test in the repo intersecting the cull cascade with tidepool
// reservation keys. Nothing here exercises a real reduce dispatch; the
// labels only need to be present for realism.
func newCullTidepoolSibling(name, planRef, groupName string) *tideprojectv1alpha3.Task {
	task := newCullTask(name, planRef)
	task.Labels[owner.LabelTidepoolGroup] = groupName
	task.Labels[owner.LabelTidepoolRole] = "sibling"
	return task
}

// TestCullRefund_TidepoolDerivedKeys_ReleasedAndMeasured is F2's core
// regression: a culled Phase whose Plan owns two tidepool siblings. t1 is
// terminal/settled at 1200; t2 is still in-flight, holding a bare
// reservation of 300 PLUS derived filter/tournament-seat reservations of 100
// and 50 (the literal key strings are used directly here — not the
// filterVerifierReservationKey helper — so this test pins the wire-visible
// key shape rather than importing the derivation helper, which stays
// sole-sourced in tidepool_rails.go).
//
// After cullRefund: every one of t2's three keys must report ReservedFor ==
// 0 (T-64-09 — the derived sweep), and the moved amount must equal the phase
// envelope minus (settled + bare + derived) — proving the derived
// reservations were counted as COMMITTED before release, never refunded
// away (T-64-10).
func TestCullRefund_TidepoolDerivedKeys_ReleasedAndMeasured(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ms.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 2000}
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTidepoolSibling("t1", "pl", "reduce-x")
	t1.Status.LoopStatus.CostCents = 1200 // terminal — already settled
	t2 := newCullTidepoolSibling("t2", "pl", "reduce-x")

	c := newCullFakeClient(t, project, ms, ph, pl, t1, t2)
	store := budget.NewReservationStore()
	t2UID := string(t2.UID)
	store.Reserve(t2UID, 300)
	store.Reserve(t2UID+"-filter", 100)
	store.Reserve(t2UID+"-filter-seat0", 50)

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID), t2UID},
	}
	refundFn := cullRefund(store)

	moved, err := refundFn(ctx, c, project, res)
	if err != nil {
		t.Fatalf("cullRefund: %v", err)
	}
	// committed = settled(1200) + bare(300) + derived(100+50) = 1650;
	// refund = 5000 - 1650 = 3350.
	if moved != 3350 {
		t.Errorf("moved = %d; want 3350 (derived reservations counted as committed, not refunded away)", moved)
	}
	for _, key := range []string{t2UID, t2UID + "-filter", t2UID + "-filter-seat0"} {
		if got := store.ReservedFor(key); got != 0 {
			t.Errorf("%s = %d after cullRefund; want 0 (released — T-64-09)", key, got)
		}
	}

	var gotMS tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, cullObjKey("ms"), &gotMS); err != nil {
		t.Fatalf("get ms: %v", err)
	}
	if gotMS.Spec.Budget.AllocatedCents != 5350 {
		t.Errorf("ms.Spec.Budget.AllocatedCents = %d; want 5350 (2000 + 3350 refund)", gotMS.Spec.Budget.AllocatedCents)
	}

	// Idempotence: a resumed/repeated pass must no-op, including the derived
	// sweep on an already-swept store (releases nothing, errors on nothing).
	secondMoved, err := refundFn(ctx, c, project, res)
	if err != nil {
		t.Fatalf("second cullRefund: %v", err)
	}
	if secondMoved != 0 {
		t.Errorf("second run moved = %d; want 0 (CullRefundKey already matches — no-op)", secondMoved)
	}
	for _, key := range []string{t2UID, t2UID + "-filter", t2UID + "-filter-seat0"} {
		if got := store.ReservedFor(key); got != 0 {
			t.Errorf("%s = %d after second cullRefund; want 0 (repeated sweep stays idempotent)", key, got)
		}
	}
}

// TestCullRefund_NonCulledSiblingDerivedKeysSurvive proves a sibling NOT
// named in CulledTaskUIDs keeps both its bare and derived reservations after
// cullRefund — the ReleaseDerived sweep is bounded to exactly the culled
// UIDs' own key namespaces (T-64-11).
func TestCullRefund_NonCulledSiblingDerivedKeysSurvive(t *testing.T) {
	ctx := context.Background()
	project := newCullProject("proj")
	ms := newCullMilestone("ms")
	ph := newCullPhase("ph", "ms")
	ph.Spec.Budget = &tideprojectv1alpha3.BudgetEnvelope{AllocatedCents: 5000}
	ph.Spec.Culled = &tideprojectv1alpha3.CullMarker{RequestedAt: cullRefundFixedRequestedAt}
	pl := newCullPlan("pl", "ph")
	t1 := newCullTidepoolSibling("t1", "pl", "reduce-x")
	t1.Status.LoopStatus.CostCents = 1200
	// t3 belongs to a different, NON-culled group and is deliberately left
	// out of res.CulledTaskUIDs below.
	t3 := newCullTidepoolSibling("t3", "pl", "reduce-y")

	c := newCullFakeClient(t, project, ms, ph, pl, t1, t3)
	store := budget.NewReservationStore()
	t3UID := string(t3.UID)
	store.Reserve(t3UID, 200)
	store.Reserve(t3UID+"-filter", 80)

	res := &cullCascadeResult{
		Seeds:          []cullSeed{{Kind: "Phase", Name: "ph", UID: ph.UID}},
		CulledTaskUIDs: []string{string(t1.UID)}, // t3 NOT included
	}
	if _, err := cullRefund(store)(ctx, c, project, res); err != nil {
		t.Fatalf("cullRefund: %v", err)
	}

	if got := store.ReservedFor(t3UID); got != 200 {
		t.Errorf("t3 bare reservation = %d after cullRefund; want 200 (untouched — not a culled UID)", got)
	}
	if got := store.ReservedFor(t3UID + "-filter"); got != 80 {
		t.Errorf("t3 derived reservation = %d after cullRefund; want 80 (untouched — not a culled UID)", got)
	}
}

// cullObjKey builds a namespaced-name key in the "default" namespace all
// newCull* fixtures share.
func cullObjKey(name string) client.ObjectKey {
	return client.ObjectKey{Namespace: "default", Name: name}
}
