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

// budget_envelope.go — ConditionBudgetExhausted condition helpers for OVR-03
// (Phase 62 Plan 10): the fourth halt-class member, but PER-OBJECT scoped
// (Milestone/Phase only, D-62-10a) rather than project-wide.
//
// D-62-10a: each level stamps its OWN condition. A dispatching Task cannot
// patch its Phase's status (TaskReconciler has no phases/status RBAC, and
// granting it would widen the blast radius for one condition); instead
// MilestoneReconciler and PhaseReconciler evaluate their own envelope each
// reconcile and stamp their own condition. Every dispatch site READS the
// node's and its ancestors' conditions via checkOversightHolds
// (oversight_holds.go) — the writer of a condition stays the owner of the
// object.
//
// D-12a / D-62-10b — sticky, never auto-clearing. budget_blocked.go's
// bidirectional auto-clear-on-headroom shape is DELIBERATELY NOT copied
// here: raising the envelope is necessary but not sufficient to resume
// dispatch — the operator must run `tide resume <kind>/<name>`
// (cmd/tide/resume.go). This setter therefore mirrors billing_halt.go's
// one-way shape (set + resume time-fence), never budget_blocked.go's
// auto-clear half. A future reader must not "fix" this back toward the
// auto-clear sibling — the sticky behavior is deliberate, not an oversight.
package controller

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// budgetEnvelopeAccessor exposes the level-specific Spec.Budget envelope
// plus the Status.Conditions slice through one uniform surface, resolved via
// a type switch over the two envelope-bearing kinds (D-62-10e: envelopes
// only exist at Milestone and Phase). Mirrors rescopeAccessor's shape
// (rescope_hold.go).
type budgetEnvelopeAccessor struct {
	envelope   *tideprojectv1alpha3.BudgetEnvelope
	conditions *[]metav1.Condition
	level      string
	// resumeSpanKey points at the node's own BudgetResumeSpanKey status
	// field (Phase 62 D-16 gap closure) — the durable exactly-once marker
	// gating emitBudgetResumeSpanIfNeeded's resume span
	// (oversight_resume_span.go). Reached through this accessor's own type
	// switch rather than a second parallel switch in the emitter.
	resumeSpanKey *string
}

// resolveBudgetEnvelopeAccessor returns node's budgetEnvelopeAccessor, or nil
// for any kind that cannot carry a BudgetEnvelope (Plan, Task, Project, or a
// nil node) — matching resolveRescopeAccessor's nil-for-unsupported-kind
// shape.
func resolveBudgetEnvelopeAccessor(node client.Object) *budgetEnvelopeAccessor {
	switch v := node.(type) {
	case *tideprojectv1alpha3.Milestone:
		return &budgetEnvelopeAccessor{envelope: v.Spec.Budget, conditions: &v.Status.Conditions, level: "milestone", resumeSpanKey: &v.Status.BudgetResumeSpanKey}
	case *tideprojectv1alpha3.Phase:
		return &budgetEnvelopeAccessor{envelope: v.Spec.Budget, conditions: &v.Status.Conditions, level: "phase", resumeSpanKey: &v.Status.BudgetResumeSpanKey}
	default:
		return nil
	}
}

// checkBudgetExhausted returns true if node has a ConditionBudgetExhausted=True
// condition. Nil-safe: a nil node, or a node kind that cannot carry a
// BudgetEnvelope (Plan, Task, Project), returns false — mirrors
// checkRescopeHold's nil-safe reader shape (rescope_hold.go).
func checkBudgetExhausted(node client.Object) bool {
	if node == nil {
		return false
	}
	acc := resolveBudgetEnvelopeAccessor(node)
	if acc == nil {
		return false
	}
	return meta.IsStatusConditionTrue(*acc.conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
}

// setBudgetExhaustedIfNeeded evaluates node's own resolved budget envelope
// against committed spend and stamps ConditionBudgetExhausted=True (Reason=
// SubtreeBudgetExhausted) when committed >= allocated — the SAME
// strict-less-than boundary framing budget.ReservationStore.HasHeadroom uses
// (blocks when committed+estimate >= cap), so the inner envelope ring and the
// outer project-wide cap never disagree at the boundary.
//
// committed is LEAF EXECUTOR spend only (WR-03) — the verify/panel/reduce
// tier and level planner spend are structurally invisible to
// budget.SubtreeCommittedCents, so an envelope always meters a subset of
// what the project-wide cap sees. The condition message says "executor
// spend" so an operator comparing the two figures is not left guessing why
// they disagree; v1alpha3.BudgetEnvelope's SCOPE note carries the full
// derivation and why it is recorded rather than closed.
//
// Nil-safe / no-op paths: a nil node, an unsupported kind (Plan/Task/
// Project), or a node with no Spec.Budget configured (acc.envelope == nil)
// all return nil without patching — an unconfigured node never gets the
// condition, whatever its spend.
//
// STICKY (D-12a / D-62-10b): if the condition is ALREADY True, this is an
// unconditional no-op — regardless of the current committed/allocated math.
// This file contains no condition-clearing call at all: only `tide resume`
// (cmd/tide/resume.go) ever clears this condition. Raising the envelope
// above committed must never silently re-open dispatch on its own; this
// early return is what makes that true. NEVER copy budget_blocked.go's
// bidirectional auto-clear shape into this function.
//
// Resume time-fence (mirrors billing_halt.go's WR-03 fence, scoped to THIS
// node's own AnnotationBudgetEnvelopeResumedAt annotation rather than a
// project-wide one — cmd/tide/resume.go stamps it directly on the resumed
// node): observedAt is the caller's own reconcile-time evidence timestamp.
// When the node carries the resume annotation and observedAt is non-zero and
// predates the resumed-at timestamp, the evidence is a stale pre-resume
// straggler and the condition is NOT re-stamped. Fail-closed: a zero
// observedAt or an unparseable annotation both fall through to stamping —
// never fail open toward letting spend through unparked.
func setBudgetExhaustedIfNeeded(ctx context.Context, c client.Client, node client.Object, committed, allocated int64, observedAt time.Time) error {
	if node == nil {
		return nil
	}
	acc := resolveBudgetEnvelopeAccessor(node)
	if acc == nil {
		return nil // unsupported kind — envelopes only exist at Milestone/Phase
	}
	if acc.envelope == nil {
		return nil // no envelope configured — never gets the condition, whatever the spend
	}

	// Sticky: already True is an unconditional no-op. See the file-level and
	// function-level doc comments above — this is what makes raising the
	// envelope NOT auto-clear the park (D-12a).
	existing := meta.FindStatusCondition(*acc.conditions, tideprojectv1alpha3.ConditionBudgetExhausted)
	if existing != nil && existing.Status == metav1.ConditionTrue {
		return nil
	}

	blocked := committed >= allocated
	if !blocked {
		return nil
	}

	if !observedAt.IsZero() {
		if resumeVal, ok := node.GetAnnotations()[tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt]; ok {
			if resumedAt, perr := time.Parse(time.RFC3339, resumeVal); perr == nil {
				if observedAt.Before(resumedAt) {
					return nil // stale pre-resume evidence; no-op
				}
			}
			// unparseable annotation -> fall through (fail-closed: stamp)
		}
	}

	base, ok := node.DeepCopyObject().(client.Object)
	if !ok {
		return fmt.Errorf("setBudgetExhaustedIfNeeded: unexpected DeepCopyObject type %T", node)
	}
	patch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
	meta.SetStatusCondition(acc.conditions, metav1.Condition{
		Type:   tideprojectv1alpha3.ConditionBudgetExhausted,
		Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
		Message: fmt.Sprintf(
			"Budget envelope exhausted: %d cents of executor spend committed against a %d cent allocation. "+
				"Dispatch under this subtree is parked; siblings elsewhere keep flowing. "+
				"Run `tide budget set %s/%s --amount <cents>` to raise the ceiling, then "+
				"`tide resume %s/%s` to lift the park.",
			committed, allocated, acc.level, node.GetName(), acc.level, node.GetName(),
		),
		LastTransitionTime: metav1.Now(),
	})
	if err := c.Status().Patch(ctx, node, patch); err != nil {
		return err
	}

	// One oversight span per breach transition (false->true), not once per
	// reconcile — this call site is only reached on the patch above, which
	// only fires once per breach because of the sticky idempotent check.
	if project := resolveProjectForOversightSpan(ctx, c, node); project != nil {
		synthesizeOversightSpan(ctx, project, oversightEvent{
			Verb:     "budget",
			NodeKind: acc.level,
			NodeName: node.GetName(),
			Reason:   tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
			At:       time.Now(),
		})
	}

	return nil
}

// resolveProjectForOversightSpan is a best-effort Project lookup for span
// emission only — keyed off node's own owner.LabelProject label (the same
// label Milestone/Phase already carry, backfilled by their own reconcilers).
// Returns nil on any failure (missing label, Get error, NotFound); the
// status patch above has already succeeded regardless, and span loss is
// preferred over a failed dispatch-gate write (mirrors
// synthesizeOversightSpan's own "span loss over incorrect data" policy).
func resolveProjectForOversightSpan(ctx context.Context, c client.Client, node client.Object) *tideprojectv1alpha3.Project {
	projectName := node.GetLabels()[owner.LabelProject]
	if projectName == "" {
		return nil
	}
	var project tideprojectv1alpha3.Project
	if err := c.Get(ctx, client.ObjectKey{Namespace: node.GetNamespace(), Name: projectName}, &project); err != nil {
		return nil
	}
	if projectIdentityMismatch(node, &project) {
		return nil
	}
	return &project
}
