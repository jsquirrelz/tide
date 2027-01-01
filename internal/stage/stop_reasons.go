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

package stage

import tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"

// Readiness and Waiting reasons that stop a scope at its current revision until
// a person acts. The controller publishes them and readers classify them with
// StopOf, so work that has stopped is never presented as pending.
const (
	TaskRepairStalledReason               = "TaskRepairStalled"
	TaskExecutorFailedReason              = "TaskExecutorFailed"
	TaskExecutorUnknownReason             = "TaskExecutorUnknown"
	TaskCheckFailedReason                 = "TaskCheckFailed"
	TaskCheckRepairableReason             = "TaskCheckRepairable"
	TaskCheckUnknownReason                = "TaskCheckUnknown"
	TaskIntegrationIncompleteReason       = "TaskIntegrationIncomplete"
	TaskIntegrationRecheckExhaustedReason = "TaskIntegrationRecheckExhausted"
	TaskInfrastructureExhaustedReason     = "TaskInfrastructureExhausted"
	StagePlannerFailedReason              = "StagePlannerFailed"
	StagePlannerUnknownReason             = "StagePlannerUnknown"
	StageOutcomeFailedReason              = "StageOutcomeFailed"
	StageOutcomeUnknownReason             = "StageOutcomeUnknown"
	StageRepairExhaustedReason            = "StageRepairExhausted"
	PlanRefusedReason                     = "PlanRefused"
	NoApprovedProposalReason              = "NoApprovedProposal"
	RootManifestRefusedReason             = "RootManifestRefused"
	VerificationLoopExhaustedReason       = "VerificationLoopExhausted"

	ApprovalRequiredReason = "ApprovalRequired"
	// PlanOutdatedReason marks a waiting plan whose prerequisite was replaced.
	PlanOutdatedReason                = "PlanOutdated"
	StageRepairApprovalRequiredReason = "StageRepairApprovalRequired"
)

// Stop says what a stopped scope needs.
type Stop int

const (
	// NotStopped covers progress, ordinary waits and reasons StopOf does not know.
	NotStopped Stop = iota
	// StopFailed ended without acceptance. Only a replacement recovers it.
	StopFailed
	// StopHeld keeps intact work waiting for a decision or a changed limit.
	StopHeld
)

// StopOf classifies a published reason. Add a reason here when the controller
// starts to publish one that time cannot clear.
func StopOf(reason string) Stop {
	switch reason {
	case TaskExecutorFailedReason, TaskExecutorUnknownReason, TaskCheckFailedReason, TaskCheckRepairableReason, TaskCheckUnknownReason,
		TaskIntegrationIncompleteReason, TaskIntegrationRecheckExhaustedReason, TaskInfrastructureExhaustedReason,
		StagePlannerFailedReason, StagePlannerUnknownReason, StageOutcomeFailedReason, StageOutcomeUnknownReason, StageRepairExhaustedReason,
		PlanRefusedReason, NoApprovedProposalReason, RootManifestRefusedReason, VerificationLoopExhaustedReason:
		return StopFailed
	case TaskRepairStalledReason, "StageRepairHeld", "RepairEvidenceHeld", ApprovalRequiredReason, PlanOutdatedReason, StageRepairApprovalRequiredReason, VerificationBlocked, tidev1.ConditionCulled,
		ProjectCapacityExceeded, ProjectGraphEdgeLimitExceeded, PendingChildCollisionReason, PlanInputsChangedReason:
		return StopHeld
	}
	return NotStopped
}
