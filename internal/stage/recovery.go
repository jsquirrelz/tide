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

import (
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// TaskRecoveryAdvice describes the observed state. A recommendation grants
// no dispatch authority. Only receipt validation can establish eligibility.
func TaskRecoveryAdvice(t *tidev1.Task, reason string, limit int32) (string, string) {
	e, c := t.Status.StageExecution, CurrentTaskCheck(t)
	var next string
	switch {
	case t.Spec.Culled != nil || reason == tidev1.ConditionCulled:
		reason, next = tidev1.ConditionCulled, "Permanent stop. Keep this Task as history."
	case reason == "TaskRevisionSuperseded" || reason == TaskAcceptedReason:
		next = "Retain the settled work and inspect the current Stage."
	case reason == "TaskActivationUncertain" || reason == "ExecutionHeld":
		next = "Confirm settlement and inspect the holding scope before any action."
	case e != nil && e.ActivationExpired:
		reason = "ActivationExpired"
		next = "Confirm the original Job never started and inspect the retained input before replacement"
	case reason == TaskRepairStalledReason:
		next = "Repeated identical repair stopped. Review the last two receipts and preview a replacement of the owning Stage."
	case reason == VerificationResolved && canRequestDisputeRepair(e, c, limit):
		next = "The hold is released. For a confirmed in-scope requirement dispute, review the check and preview tide repair-task with --dry-run."
	case reason == VerificationBlocked || reason == "RepairEvidenceHeld":
		next = "Review the disputed requirement with its owner before authorizing changes"
	case c != nil && c.Settled && c.Output == nil || e != nil && e.Settled && e.Output == nil:
		reason = "MissingEvidence"
		next = "Inspect the stopped Job and recover its original output before retrying"
	case strings.HasSuffix(reason, "Exhausted") || exhaustedTaskAttempt(e, reason, limit):
		reason += " (attempts exhausted)"
		next = "Inspect the last receipt and preview a rescope of the owning Stage"
	case reason == TaskCheckUnknownReason || reason == TaskExecutorUnknownReason:
		next = "Inspect the original Job and retained evidence. Unknown execution does not authorize another attempt."
	case reason == "JobSuspended" || reason == "JobStartPending":
		next = "Waiting for activation. Check capacity before retrying"
	}
	return reason, next
}

func canRequestDisputeRepair(e *tidev1.StageTaskExecution, c *tidev1.StageTaskCheckExecution, limit int32) bool {
	return e != nil && e.Settled && e.Attempt < limit && c != nil && c.Settled && c.Output != nil
}

func exhaustedTaskAttempt(e *tidev1.StageTaskExecution, reason string, limit int32) bool {
	return e != nil && e.Settled && e.Attempt >= limit &&
		(e.State == plannerFailed || reason == TaskCheckRepairableReason || reason == VerificationResolved)
}
