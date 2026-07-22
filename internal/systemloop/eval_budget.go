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

package systemloop

import (
	"context"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

// reasonEvalBudgetHeadroomRestored is the Reason stamped when
// ClearEvalBudgetHalt clears a previously-True ConditionEvalBudgetHalt.
// Scoped to this package — the halt/exceeded/not-configured reasons are the
// exported api/v1alpha3 vocabulary (shared_types.go); the "cleared" reason
// has no other consumer today, mirroring budget_blocked.go's
// ReasonBudgetCapCleared precedent without adding a new api-package export
// ahead of one (D-06).
const reasonEvalBudgetHeadroomRestored = "EvalBudgetHeadroomRestored"

// EvalHeadroom reports whether dispatching a candidate-vs-baseline eval
// costing estimateCents would leave headroom under capCents, given
// spentCents already settled and reservedCents currently in flight:
// spent+reserved+estimate < cap (strict less-than, mirroring
// budget.ReservationStore.HasHeadroom's D-05 doctrine).
//
// Divergence from budget.ReservationStore.HasHeadroom: HasHeadroom is
// PERMISSIVE when no cap is configured (an unset/zero/negative production
// cap returns true — unlimited budget by default). EvalHeadroom is the
// INVERSE — capCents <= 0 fail-closes to false. Per D-D, the operator must
// explicitly allocate eval budget via Project.Spec.Budget.EvalCapCents; an
// unconfigured eval pool means System-loop experiments never dispatch,
// never "unlimited by default."
func EvalHeadroom(capCents, spentCents, reservedCents, estimateCents int64) bool {
	if capCents <= 0 {
		return false
	}
	return spentCents+reservedCents+estimateCents < capCents
}

// SumSettledEvalSpend lists SystemExperiments in namespace and sums
// Status.CostCents across those labeled to projectName via
// owner.LabelProject — the derived eval-pool tally. Pool spend is DERIVED
// per reconcile, never persisted anywhere as a running aggregate
// (PERSIST-02): this function is the sole source of truth for "how much has
// the eval pool spent so far." Experiments belonging to other projects (or
// missing the label) are ignored.
func SumSettledEvalSpend(ctx context.Context, c client.Client, namespace, projectName string) (int64, error) {
	var experiments tideprojectv1alpha3.SystemExperimentList
	if err := c.List(ctx, &experiments, client.InNamespace(namespace)); err != nil {
		return 0, err
	}
	var total int64
	for _, exp := range experiments.Items {
		if exp.Labels[owner.LabelProject] != projectName {
			continue
		}
		total += exp.Status.CostCents
	}
	return total, nil
}

// CheckEvalBudgetHalt reports whether exp carries
// ConditionEvalBudgetHalt=True. Nil-safe: a nil exp returns false.
func CheckEvalBudgetHalt(exp *tideprojectv1alpha3.SystemExperiment) bool {
	if exp == nil {
		return false
	}
	return meta.IsStatusConditionTrue(exp.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
}

// SetEvalBudgetHalt stamps ConditionEvalBudgetHalt=True on exp — NEVER on
// Project — with reason and message, via a status-subresource MergeFrom
// patch (mirrors internal/controller/billing_halt.go's
// setBillingHaltIfNeeded shape). Stamping on the experiment rather than the
// Project is what keeps this halt structurally invisible to
// internal/controller/dispatch_helpers.go's checkDispatchHolds, which only
// ever reads Project conditions (RESEARCH.md Pitfall 1's concrete
// mechanism). Nil exp is a safe no-op.
func SetEvalBudgetHalt(ctx context.Context, c client.Client, exp *tideprojectv1alpha3.SystemExperiment, reason, message string) error {
	if exp == nil {
		return nil
	}
	patch := client.MergeFrom(exp.DeepCopy())
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionEvalBudgetHalt,
		Status:             metav1.ConditionTrue,
		Reason:             reason,
		Message:            message,
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, exp, patch)
}

// ClearEvalBudgetHalt sets ConditionEvalBudgetHalt=False on exp once
// headroom is restored — the SystemExperiment controller drives this
// directly on re-check, unlike BillingHalt's `tide resume`-driven condition
// removal. A no-op when the condition is absent or already False. Nil exp
// is a safe no-op.
func ClearEvalBudgetHalt(ctx context.Context, c client.Client, exp *tideprojectv1alpha3.SystemExperiment) error {
	if exp == nil {
		return nil
	}
	existing := meta.FindStatusCondition(exp.Status.Conditions, tideprojectv1alpha3.ConditionEvalBudgetHalt)
	if existing == nil || existing.Status != metav1.ConditionTrue {
		return nil
	}
	patch := client.MergeFrom(exp.DeepCopy())
	meta.SetStatusCondition(&exp.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionEvalBudgetHalt,
		Status:             metav1.ConditionFalse,
		Reason:             reasonEvalBudgetHeadroomRestored,
		Message:            "Eval-budget headroom restored; System-loop dispatch may resume.",
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, exp, patch)
}
