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

// cull_refund.go — cullRefund (Phase 62 OVR-01/OVR-03): the RefundFn seam
// 62-04 left as opts.RefundFn nil. For each direct cull seed, releases every
// culled Task's reservation and returns its allocated-minus-spent to the
// nearest ancestor envelope exactly once, recording what actually moved on
// an oversight span (D-16). See runCullCascade's own doc comment
// (cull_cascade.go) for how this fits into the five-pass cascade.
//
// Every step below that patches a live object re-Gets it fresh IMMEDIATELY
// before mutating and patching, rather than reusing a pointer captured
// earlier in the same call — an intervening Status().Patch on the same
// object can replace its Spec.Budget pointer, staling any field pointer
// captured before that patch (a real bug caught by this plan's own tests:
// the seed's own envelope retire silently no-op'd when it reused a pointer
// captured before the CullRefundKey stamp).
package controller

import (
	"context"
	"fmt"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
)

// cullRefund constructs the cullCascadeOpts.RefundFn seam bound to store
// (the manager's single production ReservationStore, mirroring how
// TaskReconciler receives it) via closure — cullRefundFunc's contract (see
// cull_cascade.go) carries no store parameter of its own.
//
// For each seed in res.Seeds — the operator's DIRECT cull targets, never
// every transitively-culled dependent in res.MarkedNodes, since only a
// direct seed can carry its own Spec.Budget envelope to retire (D-62-07d):
//
//  1. skip when Status.CullRefundKey already matches this cull's
//     idempotency key ("<seedUID>-<Spec.Culled.RequestedAt RFC3339>")
//  2. measure committed = settled + reserved BEFORE releasing anything
//     (T-62-07-02 — releasing first would inflate the refund by the
//     in-flight amount)
//  3. stamp the durable CullRefundKey marker FIRST, under an optimistic
//     lock, before any side effect (T-62-07-01 — mirrors the
//     TidepoolWinnerSettledUID idiom that fixed the live Phase-57
//     double-count)
//  4. release every culled Task's reservation, including when this seed
//     carries no envelope at all (T-62-07-04)
//  5. move allocated-minus-spent (floored at zero, T-62-07-03) to the
//     nearest ancestor envelope, and retire the seed's own envelope to
//     committed so it can never authorize more spend
//  6. emit exactly one oversight span per seed recording the amount that
//     actually moved — never a notional amount (T-62-07-06)
func cullRefund(store *budget.ReservationStore) cullRefundFunc {
	return func(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, res *cullCascadeResult) (int64, error) {
		var totalMoved int64
		for _, seed := range res.Seeds {
			moved, err := refundSeed(ctx, c, store, project, seed, res.CulledTaskUIDs)
			if err != nil {
				return totalMoved, fmt.Errorf("cull refund %s/%s: %w", seed.Kind, seed.Name, err)
			}
			totalMoved += moved
		}
		return totalMoved, nil
	}
}

// refundNode is the minimal per-Kind VALUE snapshot refundSeed needs,
// fetched once via fetchRefundNode's type switch. Deliberately holds plain
// values, never a live field pointer into the fetched object — every later
// write (stampCullRefundKey, retireOwnEnvelope) re-Gets its own fresh copy
// instead, so no write here can go stale from an earlier patch (see the
// file-level doc comment).
type refundNode struct {
	hasEnvelope    bool
	allocatedCents int64
	cullRefundKey  string
	requestedAt    time.Time
}

// fetchRefundNode Gets the live object for seed and snapshots the fields
// refundSeed needs.
func fetchRefundNode(ctx context.Context, c client.Client, ns string, seed cullSeed) (*refundNode, error) {
	switch seed.Kind {
	case "Milestone":
		var obj tideprojectv1alpha3.Milestone
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return nil, err
		}
		n := &refundNode{cullRefundKey: obj.Status.CullRefundKey}
		if obj.Spec.Budget != nil {
			n.hasEnvelope = true
			n.allocatedCents = obj.Spec.Budget.AllocatedCents
		}
		if obj.Spec.Culled != nil {
			n.requestedAt = obj.Spec.Culled.RequestedAt.Time
		}
		return n, nil
	case "Phase":
		var obj tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return nil, err
		}
		n := &refundNode{cullRefundKey: obj.Status.CullRefundKey}
		if obj.Spec.Budget != nil {
			n.hasEnvelope = true
			n.allocatedCents = obj.Spec.Budget.AllocatedCents
		}
		if obj.Spec.Culled != nil {
			n.requestedAt = obj.Spec.Culled.RequestedAt.Time
		}
		return n, nil
	case "Plan":
		var obj tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return nil, err
		}
		n := &refundNode{cullRefundKey: obj.Status.CullRefundKey} // Plan never carries Spec.Budget
		if obj.Spec.Culled != nil {
			n.requestedAt = obj.Spec.Culled.RequestedAt.Time
		}
		return n, nil
	case "Task":
		var obj tideprojectv1alpha3.Task
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return nil, err
		}
		n := &refundNode{cullRefundKey: obj.Status.CullRefundKey} // Task never carries Spec.Budget
		if obj.Spec.Culled != nil {
			n.requestedAt = obj.Spec.Culled.RequestedAt.Time
		}
		return n, nil
	default:
		return nil, fmt.Errorf("cullRefund: unknown seed kind %q", seed.Kind)
	}
}

// stampCullRefundKey re-Gets seed's live object fresh and patches its
// Status.CullRefundKey to key under an optimistic lock (T-62-07-01) — the
// durable exactly-once marker, stamped BEFORE any side effect. A concurrent
// write surfaces as a Conflict error the caller (CullReconciler) requeues
// on, exactly like the cascade's own marking pass.
func stampCullRefundKey(ctx context.Context, c client.Client, ns string, seed cullSeed, key string) error {
	switch seed.Kind {
	case "Milestone":
		var obj tideprojectv1alpha3.Milestone
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return err
		}
		base := obj.DeepCopy()
		obj.Status.CullRefundKey = key
		return c.Status().Patch(ctx, &obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
	case "Phase":
		var obj tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return err
		}
		base := obj.DeepCopy()
		obj.Status.CullRefundKey = key
		return c.Status().Patch(ctx, &obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
	case "Plan":
		var obj tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return err
		}
		base := obj.DeepCopy()
		obj.Status.CullRefundKey = key
		return c.Status().Patch(ctx, &obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
	case "Task":
		var obj tideprojectv1alpha3.Task
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return err
		}
		base := obj.DeepCopy()
		obj.Status.CullRefundKey = key
		return c.Status().Patch(ctx, &obj, client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{}))
	default:
		return fmt.Errorf("stampCullRefundKey: unknown seed kind %q", seed.Kind)
	}
}

// retireOwnEnvelope re-Gets seed's live object fresh and, when it carries
// its own Spec.Budget, patches AllocatedCents to committed via a plain
// client.MergeFrom Spec patch that must not disturb any other spec field —
// closing the retired envelope so it can never authorize more spend
// (D-62-07d). A no-op for Plan/Task (never carry Spec.Budget) or a
// Milestone/Phase with no envelope set.
//
// The 62-01 cull-marker CEL rule ("!has(oldSelf.culled) || self.culled ==
// oldSelf.culled") guards only spec.culled — a spec.budget-only diff leaves
// spec.culled byte-identical, so this patch is admissible on an
// already-culled node (confirmed while reading
// oversight_types.go/milestone_types.go/phase_types.go; recorded in the
// Task 3 SUMMARY per the plan's verification instruction).
func retireOwnEnvelope(ctx context.Context, c client.Client, ns string, seed cullSeed, committed int64) error {
	switch seed.Kind {
	case "Milestone":
		var obj tideprojectv1alpha3.Milestone
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return err
		}
		if obj.Spec.Budget == nil {
			return nil
		}
		base := obj.DeepCopy()
		obj.Spec.Budget.AllocatedCents = committed
		return c.Patch(ctx, &obj, client.MergeFrom(base))
	case "Phase":
		var obj tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: seed.Name}, &obj); err != nil {
			return err
		}
		if obj.Spec.Budget == nil {
			return nil
		}
		base := obj.DeepCopy()
		obj.Spec.Budget.AllocatedCents = committed
		return c.Patch(ctx, &obj, client.MergeFrom(base))
	case "Plan", "Task":
		return nil // never carry Spec.Budget
	default:
		return fmt.Errorf("retireOwnEnvelope: unknown seed kind %q", seed.Kind)
	}
}

// patchAllocatedCents patches obj's own Spec.Budget.AllocatedCents (already
// pointed to by allocated) to newCents via a plain client.MergeFrom Spec
// patch. Used only for the ANCESTOR credit below, where obj/allocated are
// captured and used within the same, single immediate call with no
// intervening patch on the same object — safe from the staleness class
// retireOwnEnvelope's fresh-Get avoids for the seed's own object.
func patchAllocatedCents(ctx context.Context, c client.Client, obj client.Object, allocated *int64, newCents int64) error {
	base, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("patchAllocatedCents: unexpected DeepCopyObject type %T", obj)
	}
	*allocated = newCents
	return c.Patch(ctx, obj, client.MergeFrom(base))
}

// nearestAncestorEnvelope walks UP from the seed's own Kind/Name — Plan ->
// Phase -> Milestone (Plan/Task never carry their own Spec.Budget) — and
// returns the first ancestor object whose OWN Spec.Budget is set, together
// with a pointer to its AllocatedCents field. Returns (nil, nil, nil) when
// no ancestor in the chain has an envelope set, OR when a ref in the chain
// is dangling (an orphan Plan/Phase) — the caller records that nothing
// moved (T-62-07-06), never treats either case as an error.
func nearestAncestorEnvelope(ctx context.Context, c client.Client, ns, kind, name string) (client.Object, *int64, error) {
	phaseName := ""
	switch kind {
	case "Milestone":
		return nil, nil, nil
	case "Phase":
		var ph tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &ph); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, nil, nil
			}
			return nil, nil, err
		}
		return ancestorEnvelopeFromMilestone(ctx, c, ns, ph.Spec.MilestoneRef)
	case "Plan":
		var pl tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &pl); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, nil, nil
			}
			return nil, nil, err
		}
		phaseName = pl.Spec.PhaseRef
	case "Task":
		var t tideprojectv1alpha3.Task
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &t); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, nil, nil
			}
			return nil, nil, err
		}
		var pl tideprojectv1alpha3.Plan
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: t.Spec.PlanRef}, &pl); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, nil, nil
			}
			return nil, nil, err
		}
		phaseName = pl.Spec.PhaseRef
	default:
		return nil, nil, fmt.Errorf("nearestAncestorEnvelope: unknown seed kind %q", kind)
	}

	if phaseName == "" {
		return nil, nil, nil
	}
	var ph tideprojectv1alpha3.Phase
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: phaseName}, &ph); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if ph.Spec.Budget != nil {
		return &ph, &ph.Spec.Budget.AllocatedCents, nil
	}
	return ancestorEnvelopeFromMilestone(ctx, c, ns, ph.Spec.MilestoneRef)
}

// ancestorEnvelopeFromMilestone is nearestAncestorEnvelope's final hop.
func ancestorEnvelopeFromMilestone(ctx context.Context, c client.Client, ns, msName string) (client.Object, *int64, error) {
	if msName == "" {
		return nil, nil, nil
	}
	var ms tideprojectv1alpha3.Milestone
	if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: msName}, &ms); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil, nil
		}
		return nil, nil, err
	}
	if ms.Spec.Budget != nil {
		return &ms, &ms.Spec.Budget.AllocatedCents, nil
	}
	return nil, nil, nil
}

// refundSeed processes ONE cull seed's refund (D-62-07d) — see cullRefund's
// doc comment for the full step ordering and its T-62-07-01..06 threat
// mitigations. Returns the amount that actually moved to an ancestor
// envelope — 0 when the seed carries no envelope, when the computed refund
// floors to zero, or when no ancestor in its chain has an envelope either.
func refundSeed(ctx context.Context, c client.Client, store *budget.ReservationStore, project *tideprojectv1alpha3.Project, seed cullSeed, culledTaskUIDs []string) (int64, error) {
	ns := project.Namespace
	node, err := fetchRefundNode(ctx, c, ns, seed)
	if err != nil {
		return 0, err
	}

	expectedKey := fmt.Sprintf("%s-%s", seed.UID, node.requestedAt.Format(time.RFC3339))
	if node.cullRefundKey == expectedKey {
		return 0, nil // already refunded for this cull marker — no-op
	}

	// Committed is measured BEFORE releasing any reservation (T-62-07-02) —
	// releasing first would inflate the refund by the in-flight amount.
	settled, reserved, err := budget.SubtreeCommittedCents(ctx, c, store, ns, seed.Kind, seed.Name)
	if err != nil {
		return 0, err
	}
	committed := settled + reserved

	var refund int64
	if node.hasEnvelope {
		// Floored at zero — never a negative patch that raises the ceiling (T-62-07-03).
		refund = max(node.allocatedCents-committed, 0)
	}

	// Stamp the durable marker FIRST, under an optimistic lock, before any
	// side effect (T-62-07-01).
	if err := stampCullRefundKey(ctx, c, ns, seed, expectedKey); err != nil {
		return 0, err
	}

	// Release every culled Task's reservation — including when this seed
	// carries no envelope at all (T-62-07-04).
	for _, uid := range culledTaskUIDs {
		store.Release(uid)
	}

	var moved int64
	if refund > 0 {
		ancestorObj, ancestorAllocated, aErr := nearestAncestorEnvelope(ctx, c, ns, seed.Kind, seed.Name)
		if aErr != nil {
			return 0, aErr
		}
		if ancestorObj != nil {
			if pErr := patchAllocatedCents(ctx, c, ancestorObj, ancestorAllocated, *ancestorAllocated+refund); pErr != nil {
				return 0, pErr
			}
			moved = refund
		}
		// ancestorObj == nil: nothing to receive the refund — moved stays 0
		// (T-62-07-06: the span reports what MOVED, never a notional amount).
	}

	if node.hasEnvelope {
		if err := retireOwnEnvelope(ctx, c, ns, seed, committed); err != nil {
			return 0, err
		}
	}

	synthesizeOversightSpan(ctx, project, oversightEvent{
		Verb:        "cull",
		NodeKind:    strings.ToLower(seed.Kind),
		NodeName:    seed.Name,
		RefundCents: moved,
		Reason:      tideprojectv1alpha3.ReasonCulledByOperator,
		At:          time.Now(),
	})

	return moved, nil
}
