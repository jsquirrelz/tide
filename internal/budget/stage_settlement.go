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

package budget

import (
	"fmt"
	"math"
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageUnknownState = "Unknown"

func stageSettlementSource(scope *tidev1.Stage, lane string) (string, *string, string, error) {
	if err := validateStageOutcomeAccounting(scope, lane); err != nil {
		return "", nil, "", err
	}
	e := stageLaneExecution(scope, lane)
	if e == nil || e.ID == "" || e.OwnerUID != string(scope.UID) || e.Reservation == nil || e.Reservation.Cents < 1 || e.FinishedAt == nil || (e.State != stageCompletedState && e.State != stageFailedState && e.State != stageUnknownState) || !slices.Contains(scope.Finalizers, StageAccountingFinalizer) {
		return "", nil, "", fmt.Errorf("budget: Stage settlement requires a protected terminal role receipt")
	}
	// Legacy sources store a string marker. Stage stores an immutable execution
	// plus a boolean acknowledgement; only acknowledgeSettlementSource writes it.
	marker := ""
	if e.Settled {
		marker = e.ID
	}
	return stageSourceKind, &marker, e.ID, nil
}

func validateStageSettlementProject(source client.Object, project *tidev1.Project) error {
	var ref tidev1.ScopeRef
	switch v := source.(type) {
	case *tidev1.Stage:
		ref = v.Spec.ProjectRef
	case *tidev1.Task:
		if !isStageTaskSettlement(v) {
			return nil
		}
		if v.Spec.ProjectRef == nil {
			return fmt.Errorf("budget: Stage Task lacks Project identity")
		}
		ref = *v.Spec.ProjectRef
	default:
		return nil
	}
	if source.GetNamespace() != project.Namespace || ref.Kind != "Project" || ref.Name != project.Name || ref.UID != string(project.UID) || project.Spec.TopologyMode.Effective() != tidev1.TopologyModeStages {
		return fmt.Errorf("budget: Stage settlement Project identity changed")
	}
	return nil
}

func stageSettlementUsage(source client.Object, usage pkgdispatch.Usage, lane string, pin *pkgdispatch.InferenceEndpoint) (pkgdispatch.Usage, error) {
	state, cents, ok := stageSettlementReceipt(source, lane)
	if !ok {
		return usage, nil
	}
	if usage.EstimatedCostCents < 0 || usage.InputTokens < 0 || usage.OutputTokens < 0 || usage.OutputTokens > math.MaxInt64-usage.InputTokens {
		return usage, fmt.Errorf("budget: invalid Stage usage")
	}
	if state == stageUnknownState {
		usage.CostUnknown = true
	}
	if usage.CostUnknown {
		if pin != nil {
			if err := pin.ValidateResolved(source.GetNamespace()); err != nil {
				return usage, err
			}
			if pin.FixedZeroRate() {
				usage.CostUnknown, usage.EstimatedCostCents, usage.CostSource = false, 0, "endpoint-fixed-rate"
				return usage, nil
			}
			cents = max(cents, pin.ReserveCents)
		}
		usage.EstimatedCostCents = max(usage.EstimatedCostCents, cents)
	}
	return usage, nil
}

func validateStageSettlementTotals(source client.Object, project *tidev1.Project, usage pkgdispatch.Usage, lane string) error {
	if _, _, ok := stageSettlementReceipt(source, lane); !ok {
		return nil
	}
	if task, ok := source.(*tidev1.Task); ok {
		if err := validateStageTaskCost(task, usage.EstimatedCostCents); err != nil {
			return err
		}
	}
	b := project.Status.Budget
	if b.CostSpentCents < 0 || b.TokensSpent < 0 || b.UnknownCostDispatches < 0 || usage.EstimatedCostCents > math.MaxInt64-b.CostSpentCents || usage.InputTokens+usage.OutputTokens > math.MaxInt64-b.TokensSpent || usage.CostUnknown && b.UnknownCostDispatches == math.MaxInt64 {
		return fmt.Errorf("budget: Stage settlement tally would overflow")
	}
	return nil
}

func acknowledgeSettlementSource(source client.Object, marker *string, id, lane string) {
	if scope, ok := source.(*tidev1.Stage); ok {
		stageLaneExecution(scope, lane).Settled = true
		return
	}
	if task, ok := source.(*tidev1.Task); ok && isStageTaskSettlement(task) {
		if lane == "verifier" {
			task.Status.StageCheckExecution.Settled = true
		} else {
			task.Status.StageExecution.Settled = true
		}
		return
	}
	*marker = id
}
