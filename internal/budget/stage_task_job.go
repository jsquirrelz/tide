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
	"context"
	"encoding/hex"
	"fmt"
	"slices"
	"strconv"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageTaskJobPrefix = "tide-stage-task-"
const stageTaskCheckJobPrefix = "tide-stage-check-"

func stageTaskJobIdentity(job *batchv1.Job, o Obligation, lane string) (Obligation, string, error) {
	prefix, requiredLane := stageTaskJobPrefix, "executor"
	if strings.HasPrefix(job.Name, stageTaskCheckJobPrefix) {
		prefix, requiredLane = stageTaskCheckJobPrefix, "verifier"
	}
	suffix := strings.TrimPrefix(job.Name, prefix)
	raw, err := hex.DecodeString(suffix)
	if lane != requiredLane || job.Labels["tideproject.k8s/verify-seat"] != "" || err != nil || len(raw) != 20 || strings.ToLower(suffix) != suffix {
		return Obligation{}, "", fmt.Errorf("invalid Stage Task Job identity")
	}
	o.Key, o.DispatchID = job.Name, job.Name
	return o, lane, nil
}

// Classify against the original receipt, not current parent graph membership.
// This is accounting provenance only; it does not authorize Job execution.
func classifyStageTaskJob(ctx context.Context, reader client.Reader, job *batchv1.Job, task *tidev1.Task, project *tidev1.Project, o Obligation, proposed bool) (Obligation, bool, error) {
	ref := task.Spec.ProjectRef
	if ref == nil || ref.Kind != "Project" || ref.Name != project.Name || ref.UID != string(project.UID) || task.Namespace != project.Namespace || project.Spec.TopologyMode.Effective() != tidev1.TopologyModeStages {
		return Obligation{}, false, fmt.Errorf("stage Task Job Project identity changed")
	}
	lane := job.Labels["tideproject.k8s/role"]
	e := stageTaskLaneExecution(task, lane)
	if task.Spec.StageRef == nil || task.Spec.PlanRef != "" || e == nil || e.Parent != *task.Spec.StageRef || e.Reservation == nil || e.DispatchStartedAt == nil && !prospectiveStageTaskExecutor(job, task, project, e, proposed) || e.OwnerUID != string(task.UID) || e.ID != o.DispatchID || e.JobName != job.Name || strconv.FormatInt(int64(e.Attempt), 10) != job.Labels["tideproject.k8s/attempt"] || e.JobUID != "" && e.JobUID != string(job.UID) || !slices.Contains(task.Finalizers, StageTaskAccountingFinalizer) {
		return Obligation{}, false, fmt.Errorf("stage Task Job does not match protected dispatch receipt")
	}
	cents, err := strconv.ParseInt(job.Labels[reservedCostLabel], 10, 64)
	if err != nil || cents < 1 || strconv.FormatInt(cents, 10) != job.Labels[reservedCostLabel] || cents != e.Reservation.Cents {
		return Obligation{}, false, fmt.Errorf("stage Task Job estimate disagrees with receipt")
	}
	receipt, err := stageTaskLaneReservation(ctx, reader, task, map[client.ObjectKey]*tidev1.Project{client.ObjectKeyFromObject(project): project}, lane)
	if err != nil {
		return Obligation{}, false, err
	}
	if e.Settled {
		if !terminalObligationJob(job) {
			return Obligation{}, false, fmt.Errorf("nonterminal Stage Task Job claims settlement")
		}
		return Obligation{}, true, nil
	}
	if receipt == nil {
		return Obligation{}, false, fmt.Errorf("stage Task Job lacks outstanding reservation")
	}
	return *receipt, false, nil
}

// Only financial projection may count a never-created executor candidate.
// This grants no dispatch authority; retained Jobs and acknowledgements still
// require creation intent. The protected reservation supplies the exact debit.
func prospectiveStageTaskExecutor(job *batchv1.Job, task *tidev1.Task, project *tidev1.Project, e *tidev1.StageTaskExecution, proposed bool) bool {
	return proposed && job.Labels["tideproject.k8s/role"] == "executor" && job.UID == "" && job.ResourceVersion == "" && job.DeletionTimestamp.IsZero() && task.DeletionTimestamp.IsZero() && project.DeletionTimestamp.IsZero() && slices.Contains(project.Finalizers, ProjectAccountingFinalizer) && project.Status.Budget.PendingUsage == nil && job.Spec.Suspend != nil && *job.Spec.Suspend && job.Annotations["tideproject.k8s/stage-activated-job"] == "" && e.State == stageRequestedState && e.JobUID == "" && !e.Settled && e.Output == nil && e.FinishedAt == nil && job.Status.StartTime == nil && job.Status.CompletionTime == nil && len(job.Status.Conditions) == 0 && job.Status.Active == 0 && job.Status.Succeeded == 0 && job.Status.Failed == 0
}
