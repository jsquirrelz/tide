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

// Package gates — see doc.go for package overview.
package gates

import (
	"context"
	"fmt"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// phaseSucceeded is the canonical Status.Phase value the four reconcilers
// patch on terminal success. Kept as a private constant so the boundary
// check is a single point of comparison if the vocabulary ever shifts.
const phaseSucceeded = "Succeeded"

// phaseCulled is the Phase 62 OVR-01 human-decided terminal.
const phaseCulled = "Culled"

// boundarySatisfiedBy reports whether a child in this Status.Phase no longer
// blocks its parent's succession (WR-09).
//
// DECISION — a Culled child is SATISFIED-BY-OPERATOR-DECISION, not pending.
// Before this, every parent's ChildCount-gated succession required all
// children Succeeded, and a Culled child is never Succeeded and never Failed:
// the parent of a culled node could neither succeed nor fail, idling at
// Running forever, and so could every ancestor up to the Project. That made
// the documented cull use case — "kill the redundant Plan, let the rest
// complete" — impossible to complete without ALSO rescoping the parent, which
// re-plans (and culls) the surviving siblings too.
//
// Treating Culled as satisfied is the reading consistent with the rest of the
// contract: the cascade already killed that subtree's pods, its dependents
// are culled too, its ledger settled via the refund, and "siblings and
// non-dependents keep flowing" is the wave-boundary contract this must not
// amend. The alternative — surfacing a permanent "rescope the parent to
// complete" condition — was rejected as making an operator-visible verb
// unusable on its own primary use case.
//
// An ALL-Culled child set still satisfies the boundary. In practice the
// cascade's pass-4 roll-up (cull_cascade.go) has already marked such a parent
// Culled itself, so succession never runs; the residual case is a culled
// child with zero member Tasks, where succeeding is the operator's decision
// carried upward rather than an eternal Running.
func boundarySatisfiedBy(phase string) bool {
	return phase == phaseSucceeded || phase == phaseCulled
}

// BoundaryDetected returns true iff every child CRD of childKind under
// parent has reached a boundary-satisfying Status.Phase — Succeeded, or
// Culled (WR-09; see boundarySatisfiedBy for the decision and its rationale).
// The shared seam consumed by BOTH the up-stack gate hooks (D-G2) and the W-2
// mid-stack push triggers.
//
// childKind ∈ {"Milestone", "Phase", "Plan", "Task"}. Any other value
// returns (false, error) so a typo in a downstream caller surfaces loudly
// rather than silently passing through.
//
// Filtering: the function lists all children of childKind in parent's
// namespace, then filters by controller-style OwnerRef (metav1.IsControlledBy
// — matches the controllerutil.SetControllerReference convention used by
// MaterializeChildCRDs in internal/reporter/materialize.go). Label-based
// pre-filtering is intentionally NOT used here: BoundaryDetected must work for
// any child regardless of whether its project label is present.
//
// Label stamping note (Phase 15, CUTS-01/D-01): as of Phase 15 every child CR
// create site stamps tideproject.k8s/project via owner.StampProjectLabel, so
// new CRs carry the label from birth. The OwnerRef-based filter below is
// retained as a defensive fallback for pre-Phase-15 CRs that have not yet
// been backfilled by the reconciler (D-03). Once a CR is reconciled and the
// backfill applied (milestone_controller.go / phase_controller.go step 4b),
// it will carry the label for all future label-filtered lookups.
//
// Childless contract: returns (false, nil) when the filtered child set is
// empty. "All children Succeeded" is vacuously true on an empty set, but a
// vacuous boundary is NOT a real boundary — at least one child must have
// existed for the level transition to be meaningful. Threat T-04-W2
// mitigation: this prevents an empty-projection loop in the caller.
//
// The function performs no writes; calling it twice on the same state
// returns the same value (idempotent, pure-over-state).
func BoundaryDetected(ctx context.Context, c client.Client, parent client.Object, childKind string) (bool, error) {
	if parent == nil {
		return false, fmt.Errorf("BoundaryDetected: parent is nil")
	}
	if c == nil {
		return false, fmt.Errorf("BoundaryDetected: client is nil")
	}

	switch childKind {
	case "Milestone":
		var list tideprojectv1alpha3.MilestoneList
		if err := c.List(ctx, &list, client.InNamespace(parent.GetNamespace())); err != nil {
			return false, fmt.Errorf("BoundaryDetected: list Milestones: %w", err)
		}
		matched := 0
		for i := range list.Items {
			child := &list.Items[i]
			if !metav1.IsControlledBy(child, parent) {
				continue
			}
			matched++
			if !boundarySatisfiedBy(child.Status.Phase) {
				return false, nil
			}
		}
		return matched > 0, nil

	case "Phase":
		var list tideprojectv1alpha3.PhaseList
		if err := c.List(ctx, &list, client.InNamespace(parent.GetNamespace())); err != nil {
			return false, fmt.Errorf("BoundaryDetected: list Phases: %w", err)
		}
		matched := 0
		for i := range list.Items {
			child := &list.Items[i]
			if !metav1.IsControlledBy(child, parent) {
				continue
			}
			matched++
			if !boundarySatisfiedBy(child.Status.Phase) {
				return false, nil
			}
		}
		return matched > 0, nil

	case "Plan":
		var list tideprojectv1alpha3.PlanList
		if err := c.List(ctx, &list, client.InNamespace(parent.GetNamespace())); err != nil {
			return false, fmt.Errorf("BoundaryDetected: list Plans: %w", err)
		}
		matched := 0
		for i := range list.Items {
			child := &list.Items[i]
			if !metav1.IsControlledBy(child, parent) {
				continue
			}
			matched++
			if !boundarySatisfiedBy(child.Status.Phase) {
				return false, nil
			}
		}
		return matched > 0, nil

	case "Task":
		var list tideprojectv1alpha3.TaskList
		if err := c.List(ctx, &list, client.InNamespace(parent.GetNamespace())); err != nil {
			return false, fmt.Errorf("BoundaryDetected: list Tasks: %w", err)
		}
		matched := 0
		for i := range list.Items {
			child := &list.Items[i]
			if !metav1.IsControlledBy(child, parent) {
				continue
			}
			matched++
			if !boundarySatisfiedBy(child.Status.Phase) {
				return false, nil
			}
		}
		return matched > 0, nil

	default:
		return false, fmt.Errorf("BoundaryDetected: unsupported childKind %q (allowed: Milestone, Phase, Plan, Task)", childKind)
	}
}
