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
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
)

const stageSourceKind = "Stage"

func stageJobIdentity(job *batchv1.Job, o Obligation, lane string) (Obligation, string, error) {
	prefix, requiredLane := "tide-stage-plan-", ""
	if strings.HasPrefix(job.Name, stageOutcomeJobPrefix) {
		prefix, requiredLane = stageOutcomeJobPrefix, "verifier"
	}
	suffix := strings.TrimPrefix(job.Name, prefix)
	raw, err := hex.DecodeString(suffix)
	if lane != requiredLane || job.Labels["tideproject.k8s/verify-seat"] != "" || !strings.HasPrefix(job.Name, prefix) || err != nil || len(raw) != 20 || strings.ToLower(suffix) != suffix {
		return Obligation{}, "", fmt.Errorf("invalid Stage Job identity")
	}
	o.Key, o.DispatchID = job.Name, job.Name
	return o, lane, nil
}

func classifyStageJob(job *batchv1.Job, scope *tidev1.Stage, project *tidev1.Project, o Obligation, proposed bool) (Obligation, bool, error) {
	if err := validateStageSettlementProject(scope, project); err != nil {
		return Obligation{}, false, err
	}
	lane := ""
	if job.Labels["tideproject.k8s/role"] == "verifier" {
		lane = "verifier"
	}
	if err := validateStageOutcomeAccounting(scope, lane); err != nil {
		return Obligation{}, false, err
	}
	e := stageLaneExecution(scope, lane)
	if e == nil || e.Reservation == nil || e.DispatchStartedAt == nil && !prospectiveStageJob(job, scope, project, e, proposed) || e.OwnerUID != string(scope.UID) || e.ID != o.DispatchID || e.JobName != job.Name || strconv.FormatInt(int64(e.Attempt), 10) != job.Labels["tideproject.k8s/attempt"] || e.JobUID != "" && e.JobUID != string(job.UID) || !slices.Contains(scope.Finalizers, StageAccountingFinalizer) {
		return Obligation{}, false, fmt.Errorf("stage Job does not match protected dispatch receipt")
	}
	cents, err := strconv.ParseInt(job.Labels[reservedCostLabel], 10, 64)
	if err != nil || cents < 1 || strconv.FormatInt(cents, 10) != job.Labels[reservedCostLabel] || cents != e.Reservation.Cents {
		return Obligation{}, false, fmt.Errorf("stage Job reservation estimate disagrees with receipt")
	}
	if e.Settled {
		if !terminalObligationJob(job) {
			return Obligation{}, false, fmt.Errorf("nonterminal Stage Job claims settlement")
		}
		return Obligation{}, true, nil
	}
	o.Cents = cents
	return o, false, nil
}

// A proposed Job is classified inside endpoint admission, before its creation
// intent is written. Only an unstarted suspended candidate of an unsettled
// requested attempt qualifies; a retained Job still needs the original intent.
func prospectiveStageJob(job *batchv1.Job, scope *tidev1.Stage, project *tidev1.Project, e *tidev1.StagePlannerExecution, proposed bool) bool {
	if v := scope.Status.VerificationExecution; v != nil && e == &v.StagePlannerExecution && v.Output != nil {
		return false
	}
	return proposed && job.UID == "" && job.ResourceVersion == "" && job.DeletionTimestamp.IsZero() && scope.DeletionTimestamp.IsZero() && project.DeletionTimestamp.IsZero() && slices.Contains(project.Finalizers, ProjectAccountingFinalizer) && project.Status.Budget.PendingUsage == nil && job.Spec.Suspend != nil && *job.Spec.Suspend && job.Annotations["tideproject.k8s/stage-activated-job"] == "" && e.State == stageRequestedState && e.JobUID == "" && !e.Settled && e.FinishedAt == nil && job.Status.StartTime == nil && job.Status.CompletionTime == nil && len(job.Status.Conditions) == 0 && job.Status.Active == 0 && job.Status.Succeeded == 0 && job.Status.Failed == 0
}
