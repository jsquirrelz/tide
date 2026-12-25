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

package controller

import (
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
)

// checkStageTaskProposalConfiguration checks resolved provider identities and
// per-group configured shape limits. It does not reserve endpoint slots, enforce
// aggregate dispatch capacity or establish Stage Task runtime availability.
func (r *StageReconciler) checkStageTaskProposalConfiguration(project *tidev1.Project, proposal *stageadmission.PlannerProposal) error {
	if project == nil || proposal == nil {
		return fmt.Errorf("task proposal configuration requires Project and proposal")
	}
	if proposal.Tasks == nil {
		return nil
	}
	rails := ResolveTidepoolRails(project, "task", r.Deps.FanoutDefaults)
	for _, child := range proposal.Tasks.Children {
		if child.Spec == nil {
			return fmt.Errorf("task proposal is incomplete")
		}
		task := &tidev1.Task{Spec: tidev1.TaskSpec{DispatchOverride: child.Spec.DispatchOverride}}
		if err := r.checkStageTaskProvider(project, task); err != nil {
			return err
		}
		if pool := child.Spec.Tidepool; pool != nil {
			if pool.N < 2 || int64(pool.N) > int64(rails.MaxShape) {
				return fmt.Errorf("task proposal tidepool exceeds configured shape bounds")
			}
			for n := range pool.SiblingOverrides {
				sibling := task.DeepCopy()
				sibling.Spec.DispatchOverride = &pool.SiblingOverrides[n]
				if err := r.checkStageTaskProvider(project, sibling); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (r *StageReconciler) checkStageTaskProvider(project *tidev1.Project, task *tidev1.Task) error {
	provider := resolveTaskProvider(project, task, r.Deps.HelmProviderDefaults)
	if err := stageadmission.ValidateProvider(project.Namespace, provider); err != nil {
		return fmt.Errorf("task provider: %w", err)
	}
	override := task.Spec.DispatchOverride
	if override != nil && override.Model != "" {
		return nil
	}
	if !vendorOverrideModelSatisfied(project, "task", provider.Vendor, r.Deps.HelmProviderDefaults) {
		return fmt.Errorf("task proposal vendor override requires an explicit model")
	}
	return nil
}
