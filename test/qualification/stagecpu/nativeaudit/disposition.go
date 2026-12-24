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

package nativeaudit

import (
	"reflect"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// terminalDisposition proves stopped, materialized original work independently
// of acceptance or overlap success. Missing slots remain potentially admissible
// work, even when no Job happens to be running between admission phases.
func (a *auditState) terminalDisposition() bool {
	if !a.history || !a.finance || a.ctx.Err() != nil ||
		unresolvedAdmission(a.project.Status.StageRootPending, a.project.Status.StageRootAdmission) {
		return false
	}
	inventory, err := stage.ReadProjectInventory(a.ctx, a.reader, a.project)
	if err != nil {
		return false
	}
	if _, err := inventory.CurrentGraph(); err != nil {
		return false
	}
	for i := range inventory.Stages {
		v := &inventory.Stages[i]
		if !terminalStageSlots(v) {
			return false
		}
		if _, _, err := stage.VerifyStageMaterialization(a.ctx, a.reader, a.repo, v); err != nil {
			return false
		}
	}
	for i := range inventory.Tasks {
		v := &inventory.Tasks[i]
		if v.Status.StageExecution == nil || v.Status.StageCheckExecution == nil {
			return false
		}
		e, check := v.Status.StageExecution, v.Status.StageCheckExecution
		if !terminalState(e.State, e.Settled, e.SettledCostCents, e.FinishedAt) ||
			!terminalState(check.State, check.Settled, check.SettledCostCents, check.FinishedAt) {
			return false
		}
		if err := stage.VerifyTaskContainingAdmission(a.ctx, a.reader, a.repo, v); err != nil {
			return false
		}
	}
	return stoppedJobsAndPods(a.snapshot.Jobs, a.snapshot.Pods)
}

func terminalStageSlots(v *tide.Stage) bool {
	if unresolvedAdmission(v.Status.PendingRevision, v.Status.AdmittedRevision) || v.Status.AdmittedRevision == nil ||
		v.Status.AdmittedRevision.Seal == "" || v.Status.VerificationExecution == nil {
		return false
	}
	return terminalSlot(v.Status.PlannerExecution) &&
		terminalSlot(&v.Status.VerificationExecution.StagePlannerExecution)
}

// The canonical writer retains the original unsealed pending record after
// admission. Only an exact already-sealed counterpart closes that pending work.
func unresolvedAdmission(pending, admitted *tide.StageAdmissionRecord) bool {
	if pending == nil {
		return false
	}
	if admitted == nil || admitted.Seal == "" || admitted.AdmittedAt == nil {
		return true
	}
	sealed := *admitted
	sealed.Seal, sealed.AdmittedAt = "", nil
	return !reflect.DeepEqual(*pending, sealed)
}

func terminalSlot(e *tide.StagePlannerExecution) bool {
	return e != nil && terminalState(e.State, e.Settled, e.SettledCostCents, e.FinishedAt)
}

func terminalState(state string, settled bool, cost *int64, finished *metav1.Time) bool {
	return (state == "Completed" || state == "Failed") && settled && cost != nil && finished != nil
}

func stoppedJobsAndPods(jobs []batch.Job, pods []core.Pod) bool {
	for _, job := range jobs {
		terminal := false
		for _, c := range job.Status.Conditions {
			terminal = terminal || ((c.Type == batch.JobComplete || c.Type == batch.JobFailed) &&
				c.Status == core.ConditionTrue)
		}
		if !terminal {
			return false
		}
	}
	for _, pod := range pods {
		for _, owner := range pod.OwnerReferences {
			if owner.Kind == "Job" && pod.Status.Phase != core.PodSucceeded && pod.Status.Phase != core.PodFailed {
				return false
			}
		}
	}
	return true
}
