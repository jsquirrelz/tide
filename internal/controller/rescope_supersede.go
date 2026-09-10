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

// rescope_supersede.go — the D-01 supersede-on-approval composition (Phase
// 62 OVR-02): approving a rescope-parked node's re-planned artifact
// atomically culls the old, superseded subtree through the SAME cascade
// cull uses (cull_cascade.go's SupersedeSeeds seam), then releases
// ConditionRescopeHold — strictly in that order, so dispatch provably
// cannot resume on a half-killed old subtree.
package controller

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/gates"
	"github.com/jsquirrelz/tide/internal/owner"
)

// rescopeSupersedeOnApproval is called from each reconciler's
// approve-handling path BEFORE consumeApproveAndResume (never reimplementing
// or bypassing it). Returns done=true when the caller may proceed straight
// to the ordinary consume-and-resume step — either because there was
// nothing to do (no pending rescope, already superseded, or the approve
// annotation is not yet present), or because the supersede cascade just
// completed successfully this call. Returns done=false when the caller
// should requeue and NOT consume the approve annotation yet: a cascade
// error leaves both the annotation and ConditionRescopeHold in place, so
// dispatch never resumes on a half-killed subtree and the next reconcile
// retries the whole (idempotent) cascade.
// store is the manager's single production ReservationStore — the SAME
// instance CullReconciler and TaskReconciler receive (D-10, one ledger).
// Nil-receiver-safe, so a test may pass nil.
func rescopeSupersedeOnApproval(
	ctx context.Context,
	c client.Client,
	store *budget.ReservationStore,
	project *tideprojectv1alpha3.Project,
	node client.Object,
	level string,
) (done bool, err error) {
	acc := resolveRescopeAccessor(node)
	if acc == nil || acc.marker == nil {
		return true, nil // not rescopable, or no rescope ever requested.
	}
	if acc.marker.Revision <= *acc.supersededRevision {
		return true, nil // already superseded for this revision — no-op.
	}
	if !gates.CheckApprove(node, level) {
		return true, nil // not an approve event; nothing for this hook to do.
	}
	if project == nil {
		return false, nil // project not yet resolvable — requeue and retry.
	}

	revision := acc.marker.Revision
	revStr := strconv.FormatInt(revision, 10)

	seeds, sErr := rescopeSupersededSeeds(ctx, c, node, revStr)
	if sErr != nil {
		return false, sErr
	}

	// Sequence, strictly ordered (D-62-08a): cull the old subtree through
	// the SAME cascade cull uses — reused, not reimplemented (no second
	// Job-delete loop in this file) — BEFORE the hold is ever released.
	//
	// SupersedeSeeds, not ExtraSeeds (62-15): these seeds are the old,
	// rescope-superseded children — pass 4's roll-up must never read their
	// death as evidence that THIS node (the one just approved) is also
	// dead. Plain ExtraSeeds carries no such exclusion (see cull_cascade.go's
	// cullCascadeOpts doc) and would let the roll-up cull the anchor itself
	// whenever the fresh re-plan's own children have not materialized yet
	// (62-14 RESULT.md §2c).
	result, cErr := runCullCascade(ctx, c, project, cullCascadeOpts{
		SupersedeSeeds: seeds,
		Reason:         tideprojectv1alpha3.ReasonSupersededByRescope,
		// CR-03: the SAME production ReservationStore CullReconciler wires
		// (cull_controller.go) — D-10's one ledger. This call site used to
		// pass RefundFn: nil behind a comment claiming the 62-07 seam had not
		// landed; it had, and only the CullReconciler was updated. Two
		// consequences, both live:
		//
		//   1. Reservation leak. A Task in-flight when the rescope killed its
		//      Job kept its ReservationStore entry forever — the only release
		//      paths are Task deletion, this refund, and normal completion,
		//      and a superseded-then-culled Task never carries spec.culled so
		//      CullReconciler can never seed it. The phantom cents inflate
		//      `committed` at the project-wide HasHeadroom gate AND at every
		//      enclosing envelope, producing a ConditionBudgetExhausted that
		//      re-parks after every `tide resume` until a manager restart.
		//   2. No refund, no envelope retirement — while rescopeParkMessage,
		//      ApproveStrip, and OversightSection all promise the operator
		//      "its unspent budget refunded".
		//
		// refundSeed is already safe for a seed with no spec.culled: its
		// idempotency key falls back to the zero time, which is stable across
		// retries, so the exactly-once marker still holds.
		RefundFn: cullRefund(store),
	})
	if cErr != nil {
		// Cascade error: leave the hold (and the approve annotation) in
		// place. Dispatch never resumes on a half-killed old subtree.
		return false, fmt.Errorf("rescope supersede cull cascade: %w", cErr)
	}

	// Re-read node before the optimistic-locked status patch: the refund's
	// ancestor credit (cull_refund.go's patchAllocatedCents) targets the
	// nearest ancestor envelope of each superseded SEED, which is very often
	// this very node — its parent. That spec patch advances node's
	// resourceVersion, so a base captured before the cascade would collide
	// with itself on every refunding supersede. acc's field pointers address
	// slots inside node and stay valid across a decode into the same pointer.
	if gErr := c.Get(ctx, client.ObjectKeyFromObject(node), node); gErr != nil {
		return false, fmt.Errorf("rescopeSupersedeOnApproval: re-get %s after cascade: %w", node.GetName(), gErr)
	}

	base, ok := node.DeepCopyObject().(client.Object)
	if !ok {
		return false, fmt.Errorf("rescopeSupersedeOnApproval: unexpected DeepCopyObject type %T", node)
	}
	patch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
	*acc.supersededRevision = revision
	meta.RemoveStatusCondition(acc.conditions, tideprojectv1alpha3.ConditionRescopeHold)
	if pErr := c.Status().Patch(ctx, node, patch); pErr != nil {
		return false, pErr
	}

	synthesizeOversightSpan(ctx, project, oversightEvent{
		Verb:        "rescope",
		NodeKind:    level,
		NodeName:    node.GetName(),
		RefundCents: result.RefundedCents,
		Reason:      tideprojectv1alpha3.ReasonSupersededByRescope,
		At:          time.Now(),
	})

	return true, nil
}

// rescopeSupersededSeeds lists node's EXISTING direct children carrying
// LabelSupersededByRescope equal to revStr and converts them into
// []cullSeed — the SupersedeSeeds runCullCascade walks transitively outward
// from, exactly like an operator-direct spec.culled seed, with the added
// roll-up-evidence exclusion SupersedeSeeds carries (cull_cascade.go).
func rescopeSupersededSeeds(ctx context.Context, c client.Client, node client.Object, revStr string) ([]cullSeed, error) {
	var seeds []cullSeed

	switch v := node.(type) {
	case *tideprojectv1alpha3.Milestone:
		var phases tideprojectv1alpha3.PhaseList
		if err := c.List(ctx, &phases, client.InNamespace(v.Namespace)); err != nil {
			return nil, fmt.Errorf("list phases: %w", err)
		}
		for i := range phases.Items {
			p := &phases.Items[i]
			if p.Spec.MilestoneRef == v.Name && p.Labels[owner.LabelSupersededByRescope] == revStr {
				seeds = append(seeds, cullSeed{Kind: "Phase", Name: p.Name, UID: p.UID})
			}
		}
	case *tideprojectv1alpha3.Phase:
		var plans tideprojectv1alpha3.PlanList
		if err := c.List(ctx, &plans, client.InNamespace(v.Namespace)); err != nil {
			return nil, fmt.Errorf("list plans: %w", err)
		}
		for i := range plans.Items {
			p := &plans.Items[i]
			if p.Spec.PhaseRef == v.Name && p.Labels[owner.LabelSupersededByRescope] == revStr {
				seeds = append(seeds, cullSeed{Kind: "Plan", Name: p.Name, UID: p.UID})
			}
		}
	case *tideprojectv1alpha3.Plan:
		var tasks tideprojectv1alpha3.TaskList
		if err := c.List(ctx, &tasks, client.InNamespace(v.Namespace)); err != nil {
			return nil, fmt.Errorf("list tasks: %w", err)
		}
		for i := range tasks.Items {
			task := &tasks.Items[i]
			if task.Spec.PlanRef == v.Name && task.Labels[owner.LabelSupersededByRescope] == revStr {
				seeds = append(seeds, cullSeed{Kind: "Task", Name: task.Name, UID: task.UID})
			}
		}
	case *tideprojectv1alpha3.Project:
		var milestones tideprojectv1alpha3.MilestoneList
		if err := c.List(ctx, &milestones, client.InNamespace(v.Namespace)); err != nil {
			return nil, fmt.Errorf("list milestones: %w", err)
		}
		for i := range milestones.Items {
			m := &milestones.Items[i]
			if m.Spec.ProjectRef == v.Name && m.Labels[owner.LabelSupersededByRescope] == revStr {
				seeds = append(seeds, cullSeed{Kind: "Milestone", Name: m.Name, UID: m.UID})
			}
		}
	}
	return seeds, nil
}
