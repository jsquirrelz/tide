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
	"strconv"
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
			moved, err := refundSeed(ctx, c, store, project, seed, res.CulledTaskUIDs, cullSeedSpanReason(res, seed))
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

// cullRefundPlanSep separates a seed's durable exactly-once key from the
// PENDING money-movement plan encoded after it (WR-02). A key with no
// separator is the terminal, fully-settled form "<uid>-<requestedAt>" —
// byte-identical to the pre-WR-02 marker, so a node stamped by an older
// manager still no-ops.
const cullRefundPlanSep = "|pending:"

// cullRefundPlan is the money movement recorded in the pending marker BEFORE
// any of it is applied (WR-02). Every amount is an ABSOLUTE target, never a
// delta, so re-applying the plan converges on the same state however many
// times it runs — that is what makes the post-marker steps retryable without
// ever double-crediting an ancestor envelope.
//
// The pre-WR-02 code stamped one marker and then performed a DELTA credit
// plus a retirement. Any ordinary failure after the stamp — a plain Conflict
// from patchAllocatedCents, a momentary apiserver error in
// nearestAncestorEnvelope's Gets or retireOwnEnvelope — returned an error
// with the marker already down, and the requeued pass then no-op'd on
// "key already matches". The money movement was at-most-once against ANY
// transient error, not just the documented crash window: the refund vanished
// and the seed's envelope stayed un-retired, still able to authorize spend.
type cullRefundPlan struct {
	// AncestorKind/AncestorName name the envelope receiving the refund.
	// Empty when nothing is being credited.
	AncestorKind string
	AncestorName string
	// AncestorCents is the ABSOLUTE AllocatedCents to write on the ancestor.
	AncestorCents int64
	// RetireOwn / RetireCents retire the seed's own envelope to committed.
	RetireOwn   bool
	RetireCents int64
	// MovedCents is what the span reports (T-62-07-06).
	MovedCents int64
}

// hasSideEffects reports whether the plan involves any fallible write beyond
// the (idempotent) reservation release. A plan with none can collapse
// straight to the terminal marker in a single patch — the common Task/Plan
// seed case, which carries no envelope and credits nothing.
func (p cullRefundPlan) hasSideEffects() bool {
	return p.RetireOwn || p.AncestorName != ""
}

func (p cullRefundPlan) encode() string {
	return fmt.Sprintf("v1;%s;%s;%d;%s;%d;%d",
		p.AncestorKind, p.AncestorName, p.AncestorCents,
		map[bool]string{true: "1", false: "0"}[p.RetireOwn], p.RetireCents, p.MovedCents)
}

// decodeCullRefundPlan parses a pending marker's plan. A malformed plan is an
// ERROR, never a silent recompute: recomputing could re-credit an ancestor
// that already received the refund. Fail closed and surface it.
func decodeCullRefundPlan(s string) (cullRefundPlan, error) {
	var p cullRefundPlan
	parts := strings.Split(s, ";")
	if len(parts) != 7 || parts[0] != "v1" {
		return p, fmt.Errorf("malformed pending cull-refund plan %q", s)
	}
	var err error
	p.AncestorKind, p.AncestorName = parts[1], parts[2]
	if p.AncestorCents, err = strconv.ParseInt(parts[3], 10, 64); err != nil {
		return p, fmt.Errorf("malformed pending cull-refund plan %q: ancestor cents: %w", s, err)
	}
	p.RetireOwn = parts[4] == "1"
	if p.RetireCents, err = strconv.ParseInt(parts[5], 10, 64); err != nil {
		return p, fmt.Errorf("malformed pending cull-refund plan %q: retire cents: %w", s, err)
	}
	if p.MovedCents, err = strconv.ParseInt(parts[6], 10, 64); err != nil {
		return p, fmt.Errorf("malformed pending cull-refund plan %q: moved cents: %w", s, err)
	}
	return p, nil
}

// setAncestorAllocated writes an ABSOLUTE AllocatedCents onto the named
// ancestor envelope — the idempotent replacement for the old delta credit.
// Returns applied=false (no error) when the ancestor has vanished or its
// envelope was unset since the plan was recorded, so the span keeps
// reporting what actually MOVED (T-62-07-06).
func setAncestorAllocated(ctx context.Context, c client.Client, ns, kind, name string, cents int64) (bool, error) {
	switch kind {
	case "Milestone":
		var obj tideprojectv1alpha3.Milestone
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &obj); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		if obj.Spec.Budget == nil {
			return false, nil
		}
		if obj.Spec.Budget.AllocatedCents == cents {
			return true, nil // already at the recorded target — nothing to write
		}
		return true, patchAllocatedCents(ctx, c, &obj, &obj.Spec.Budget.AllocatedCents, cents)
	case "Phase":
		var obj tideprojectv1alpha3.Phase
		if err := c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &obj); err != nil {
			if apierrors.IsNotFound(err) {
				return false, nil
			}
			return false, err
		}
		if obj.Spec.Budget == nil {
			return false, nil
		}
		if obj.Spec.Budget.AllocatedCents == cents {
			return true, nil
		}
		return true, patchAllocatedCents(ctx, c, &obj, &obj.Spec.Budget.AllocatedCents, cents)
	default:
		return false, fmt.Errorf("setAncestorAllocated: unknown ancestor kind %q", kind)
	}
}

// ancestorEnvelopeKind names the concrete kind nearestAncestorEnvelope
// returned — only Milestone and Phase carry a BudgetEnvelope.
func ancestorEnvelopeKind(obj client.Object) string {
	switch obj.(type) {
	case *tideprojectv1alpha3.Milestone:
		return "Milestone"
	case *tideprojectv1alpha3.Phase:
		return "Phase"
	default:
		return ""
	}
}

// refundSeed processes ONE cull seed's refund (D-62-07d) — see cullRefund's
// doc comment for the full step ordering and its T-62-07-01..06 threat
// mitigations. Returns the amount that actually moved to an ancestor
// envelope — 0 when the seed carries no envelope, when the computed refund
// floors to zero, or when no ancestor in its chain has an envelope either.
//
// Two-phase marker (WR-02): a PENDING marker recording the plan's absolute
// targets is stamped before any side effect (preserving T-62-07-01's
// no-double-refund guarantee), the plan is applied, and only then is the
// marker collapsed to its terminal form. A failure anywhere in between
// leaves the pending marker, and the next pass re-applies the SAME absolute
// targets instead of no-opping the refund away.
func refundSeed(ctx context.Context, c client.Client, store *budget.ReservationStore, project *tideprojectv1alpha3.Project, seed cullSeed, culledTaskUIDs []string, spanReason string) (int64, error) {
	ns := project.Namespace
	node, err := fetchRefundNode(ctx, c, ns, seed)
	if err != nil {
		return 0, err
	}

	doneKey := fmt.Sprintf("%s-%s", seed.UID, node.requestedAt.Format(time.RFC3339))
	if node.cullRefundKey == doneKey {
		return 0, nil // already fully refunded for this cull marker — no-op
	}

	var plan cullRefundPlan
	if pending, found := strings.CutPrefix(node.cullRefundKey, doneKey+cullRefundPlanSep); found {
		// Resume: a previous pass recorded the plan but never confirmed it
		// landed. Re-apply the SAME absolute targets — never recompute, which
		// would re-credit an ancestor that may already hold the refund.
		if plan, err = decodeCullRefundPlan(pending); err != nil {
			return 0, fmt.Errorf("resume cull refund for %s/%s: %w", seed.Kind, seed.Name, err)
		}
	} else {
		if plan, err = buildCullRefundPlan(ctx, c, store, ns, seed, node); err != nil {
			return 0, err
		}
		markerKey := doneKey
		if plan.hasSideEffects() {
			markerKey = doneKey + cullRefundPlanSep + plan.encode()
		}
		// Stamp the durable marker FIRST, under an optimistic lock, before any
		// side effect (T-62-07-01).
		if err := stampCullRefundKey(ctx, c, ns, seed, markerKey); err != nil {
			return 0, err
		}
	}

	// Release every culled Task's reservation — including when this seed
	// carries no envelope at all (T-62-07-04). Idempotent: Release on a
	// missing key is a no-op, so a resumed pass may safely repeat it.
	//
	// F2: also sweep each UID's DERIVED reservation keys (the tidepool
	// filter/tournament-seat slots — <uid>-filter, <uid>-filter-seat<i>) via
	// ReleaseDerived, so a culled tidepool sibling's verifier-slot headroom
	// returns immediately instead of stranding in the store until manager
	// restart (T-64-09). The sweep is idempotent — ReleaseDerived on an
	// already-swept UID is a no-op — so a resumed pass may safely repeat it
	// alongside the bare-key Release above. The derived key suffixes
	// themselves stay owned by internal/controller/tidepool_rails.go
	// (filterVerifierReservationKey and its "-seat<i>" extension); this loop
	// only sweeps taskUID's own key namespace, never re-derives a suffix.
	for _, uid := range culledTaskUIDs {
		store.Release(uid)
		store.ReleaseDerived(uid)
	}

	moved := plan.MovedCents
	if plan.AncestorName != "" {
		applied, aErr := setAncestorAllocated(ctx, c, ns, plan.AncestorKind, plan.AncestorName, plan.AncestorCents)
		if aErr != nil {
			return 0, aErr
		}
		if !applied {
			moved = 0 // the receiving envelope is gone — report what MOVED (T-62-07-06)
		}
	}
	if plan.RetireOwn {
		if err := retireOwnEnvelope(ctx, c, ns, seed, plan.RetireCents); err != nil {
			return 0, err
		}
	}
	if plan.hasSideEffects() {
		// Everything landed — collapse the marker to its terminal form so a
		// later pass no-ops instead of re-applying the plan (which would
		// clobber a subsequent legitimate `tide budget set`).
		if err := stampCullRefundKey(ctx, c, ns, seed, doneKey); err != nil {
			return 0, err
		}
	}

	synthesizeOversightSpan(ctx, project, oversightEvent{
		Verb:        "cull",
		NodeKind:    strings.ToLower(seed.Kind),
		NodeName:    seed.Name,
		RefundCents: moved,
		Reason:      spanReason,
		At:          time.Now(),
	})

	return moved, nil
}

// cullSeedSpanReason picks the oversight-span Reason matching a seed's
// ORIGIN (WR-04): a rescope-supersede seed reports SupersededByRescope, an
// operator marker seed reports CulledByOperator. Spans and conditions are the
// only record of an oversight decision (D-16), so the two must agree.
func cullSeedSpanReason(res *cullCascadeResult, seed cullSeed) string {
	if _, superseded := res.SupersedeSeedKeys[seed.Kind+"\x00"+seed.Name]; superseded {
		return res.SupersedeReason
	}
	return tideprojectv1alpha3.ReasonCulledByOperator
}

// buildCullRefundPlan computes one seed's money movement as absolute
// targets. Committed is measured BEFORE any reservation is released
// (T-62-07-02) — releasing first would inflate the refund by the in-flight
// amount.
//
// F2: uses budget.SubtreeCommittedCentsIncludingDerived, not the exact-match
// SubtreeCommittedCents — committed now includes the subtree's derived
// tidepool filter/tournament-seat reservations, so the refund never hands an
// ancestor envelope headroom that a live filter or tournament round still
// holds (T-64-10). This measurement must agree with what refundSeed's
// ReleaseDerived sweep above is about to release, or the two would drift.
func buildCullRefundPlan(
	ctx context.Context, c client.Client, store *budget.ReservationStore,
	ns string, seed cullSeed, node *refundNode,
) (cullRefundPlan, error) {
	var plan cullRefundPlan

	settled, reserved, err := budget.SubtreeCommittedCentsIncludingDerived(ctx, c, store, ns, seed.Kind, seed.Name)
	if err != nil {
		return plan, err
	}
	committed := settled + reserved

	if !node.hasEnvelope {
		return plan, nil // nothing to retire, nothing to refund
	}
	plan.RetireOwn = true
	plan.RetireCents = committed

	// Floored at zero — never a negative patch that raises the ceiling (T-62-07-03).
	refund := max(node.allocatedCents-committed, 0)
	if refund == 0 {
		return plan, nil
	}

	ancestorObj, ancestorAllocated, aErr := nearestAncestorEnvelope(ctx, c, ns, seed.Kind, seed.Name)
	if aErr != nil {
		return plan, aErr
	}
	if ancestorObj == nil {
		// Nothing in the chain can receive the refund — MovedCents stays 0
		// (T-62-07-06: the span reports what MOVED, never a notional amount).
		return plan, nil
	}
	plan.AncestorKind = ancestorEnvelopeKind(ancestorObj)
	if plan.AncestorKind == "" {
		return plan, fmt.Errorf("buildCullRefundPlan: unexpected ancestor envelope type %T", ancestorObj)
	}
	plan.AncestorName = ancestorObj.GetName()
	plan.AncestorCents = *ancestorAllocated + refund
	plan.MovedCents = refund
	return plan, nil
}
