package budget

import (
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageOutcomeJobPrefix = "tide-stage-outcome-"

// Select the original role's receipt without replacing another status slot.
func stageLaneExecution(scope *tidev1.Stage, lane string) *tidev1.StagePlannerExecution {
	if lane == "" {
		return scope.Status.PlannerExecution
	}
	if lane == "verifier" && scope.Status.VerificationExecution != nil {
		return &scope.Status.VerificationExecution.StagePlannerExecution
	}
	return nil
}

func validateStageOutcomeAccounting(scope *tidev1.Stage, lane string) error {
	if lane == "" {
		return nil
	}
	if lane != "verifier" || scope.Status.VerificationExecution == nil {
		return fmt.Errorf("stage accounting requires its original role receipt")
	}
	return stage.ValidateOutcomeExecutionReceipt(scope, scope.Status.VerificationExecution)
}

func stageOutcomeChargedCost(scope *tidev1.Stage, lane string) *int64 {
	if execution := stageLaneExecution(scope, lane); execution != nil {
		return execution.SettledCostCents
	}
	return nil
}

// Validate the committed transaction before acknowledging its selected source.
func validatePendingNativeCharge(source client.Object, pending *tidev1.PendingUsageSettlement) error {
	var cost *int64
	switch v := source.(type) {
	case *tidev1.Stage:
		if pending.Lane == "" && !pending.SourceCostRecorded {
			return fmt.Errorf("budget: pending Stage planner charged cost was not retained")
		}
		if pending.SourceCostCents < 0 {
			return fmt.Errorf("budget: pending Stage charged cost is negative")
		}
		cost = stageOutcomeChargedCost(v, pending.Lane)
	case *tidev1.Task:
		if !isStageTaskSettlement(v) {
			return nil
		}
		cost = stageTaskChargedCost(v, pending.Lane)
	}
	if cost != nil && *cost != pending.SourceCostCents {
		return fmt.Errorf("budget: pending native charged cost changed")
	}
	return nil
}
