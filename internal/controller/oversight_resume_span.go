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

// oversight_resume_span.go implements the D-16 gap-closure emitter for the
// fourth Oversight verb, `tide resume` (Phase 62 Plan 16). Unlike cull,
// rescope and budget breach, a scoped budget-park resume happens entirely
// CLI-side: cmd/tide/resume.go's resumeNodeScoped clears
// ConditionBudgetExhausted via a status patch, then stamps
// AnnotationBudgetEnvelopeResumedAt as a SEPARATE metadata patch — the
// manager never observes a transition, only a steady state. D-62-16a rules
// out giving the CLI its own OTel exporter (a short-lived process exporting
// spans is a different reliability and credential surface); the manager
// already runs the retroactive create-and-close emitter this verb needs
// (synthesizeOversightSpan, oversight_span.go). This file detects the edge
// the manager CAN observe — the node carries the resume annotation AND
// ConditionBudgetExhausted is no longer True — and mints exactly one span
// per resume instant, gated by the durable BudgetResumeSpanKey marker
// (D-62-16b/D-62-16c). See 62-14 RESULT.md §6 (the resume gap this plan
// closes) and its Operator verdict item 2 (this file's recommended shape).
package controller

import (
	"context"
	"fmt"
	"time"

	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// emitBudgetResumeSpanIfNeeded detects a completed `tide resume <kind>/<name>`
// against node (Milestone or Phase — D-62-10e, envelopes and their parks
// exist only at those two kinds) and mints exactly one oversight.resume span
// for it via synthesizeOversightSpan. Mark-then-emit (D-62-16c, mirrors the
// PhaseSpanEmittedUID idiom in phase_controller.go's handleJobCompletion):
// the durable BudgetResumeSpanKey marker is stamped under an
// optimistic-lock status patch BEFORE the span is exported, so a crash
// between the two loses at most one span rather than duplicating it. Every
// error path here is non-fatal and log-and-continue — telemetry bookkeeping
// is subordinate to the reconcile loop this is called from (42-REVIEW WR-03
// precedent).
func emitBudgetResumeSpanIfNeeded(ctx context.Context, c client.Client, node client.Object) {
	logger := logf.FromContext(ctx)

	acc := resolveBudgetEnvelopeAccessor(node)
	if acc == nil {
		return // unsupported kind — envelopes and their parks only exist at Milestone/Phase
	}

	resumedAt, ok := node.GetAnnotations()[tideprojectv1alpha3.AnnotationBudgetEnvelopeResumedAt]
	if !ok || resumedAt == "" {
		return // never resumed
	}

	if checkBudgetExhausted(node) {
		return // parked again (an interleaved re-park) — not a resume
	}

	key := string(node.GetUID()) + "-" + resumedAt
	if acc.resumeSpanKey != nil && *acc.resumeSpanKey == key {
		return // already emitted for this exact resume instant
	}

	project := resolveProjectForOversightSpan(ctx, c, node)
	if project == nil {
		// Span loss over an unanchored span (synthesizeOversightSpan's own
		// policy) — the marker stays unset, so a later reconcile with a
		// resolvable Project can still emit.
		return
	}

	stamped := false
	if mErr := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		// Re-Get into a fresh copy of node's own concrete type (Milestone or
		// Phase) — DeepCopyObject gives us that type without a second
		// parallel switch; the Get call below fully overwrites its fields
		// with the latest server state, so the copy's pre-Get contents don't
		// matter.
		fresh, fOK := node.DeepCopyObject().(client.Object)
		if !fOK {
			return fmt.Errorf("emitBudgetResumeSpanIfNeeded: unexpected DeepCopyObject type %T", node)
		}
		if err := c.Get(ctx, client.ObjectKeyFromObject(node), fresh); err != nil {
			return err
		}
		freshAcc := resolveBudgetEnvelopeAccessor(fresh)
		if freshAcc == nil || freshAcc.resumeSpanKey == nil {
			return nil // defensive: node's kind is stable across a Get, should be unreachable
		}
		if *freshAcc.resumeSpanKey == key {
			return nil // already stamped by a concurrent reconcile — its stamper emits
		}
		base, bOK := fresh.DeepCopyObject().(client.Object)
		if !bOK {
			return fmt.Errorf("emitBudgetResumeSpanIfNeeded: unexpected DeepCopyObject type %T", fresh)
		}
		markerPatch := client.MergeFromWithOptions(base, client.MergeFromWithOptimisticLock{})
		*freshAcc.resumeSpanKey = key
		if err := c.Status().Patch(ctx, fresh, markerPatch); err != nil {
			return err
		}
		stamped = true
		return nil
	}); mErr != nil {
		// The marker stays unset, so the next watch-driven reconcile retries
		// the stamp (mark-then-emit guarantees this degrade path accrues no
		// duplicate span).
		logger.Error(mErr, "BudgetResumeSpanKey marker patch failed (non-fatal); span deferred to a later reconcile", "kind", acc.level, "name", node.GetName())
		return
	}
	if !stamped {
		return
	}

	synthesizeOversightSpan(ctx, project, oversightEvent{
		Verb:     "resume",
		NodeKind: acc.level,
		NodeName: node.GetName(),
		Reason:   tideprojectv1alpha3.ReasonSubtreeBudgetExhausted,
		At:       time.Now(),
	})
}
