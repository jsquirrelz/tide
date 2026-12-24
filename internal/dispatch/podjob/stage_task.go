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

package podjob

import (
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/jsquirrelz/tide/pkg/dispatch"
)

const stageTransportLevel = "stage"
const worktreeCheckoutMode = "worktree-checkout"

var stageTaskTransportName = regexp.MustCompile(`^tide-stage-task-[a-f0-9]{40}$`)
var stageTaskTransportCommit = regexp.MustCompile(`^[a-f0-9]{40}$`)

func stageTaskTransportID(opts BuildOptions) string {
	if opts.StageOutcomeCheck != nil {
		return opts.StageOutcomeCheck.ID
	}
	if opts.Task == nil || opts.Task.Spec.StageRef == nil || opts.Task.Status.StageExecution == nil {
		return ""
	}
	if opts.Kind == JobKindVerifier && opts.StageTaskCheck != nil {
		return opts.StageTaskCheck.ID
	}
	if opts.Kind != JobKindExecutor {
		return ""
	}
	return opts.Task.Status.StageExecution.ID
}

// Transport validation grants no dispatch authority. The caller still binds the
// saved input, reservation, credentials, workspace and current admission gates.
func validateStageTaskTransport(opts BuildOptions) error {
	if opts.StageOutcomeCheck != nil {
		return validateStageOutcomeTransport(opts)
	}
	if opts.StageTaskCheck != nil {
		return validateStageTaskCheckTransport(opts)
	}
	if opts.Task == nil || opts.Task.Spec.StageRef == nil && opts.Task.Status.StageExecution == nil {
		return nil
	}
	return validateStageTaskExecutorTransport(opts)
}

func validateStageTaskExecutorTransport(opts BuildOptions) error {
	if opts.Kind != JobKindExecutor {
		return fmt.Errorf("stage Task transport requires explicit executor kind")
	}
	e := opts.Task.Status.StageExecution
	if e == nil || opts.Task.Spec.StageRef == nil || opts.Task.Spec.PlanRef != "" || e.Parent != *opts.Task.Spec.StageRef || e.OwnerUID != string(opts.Task.UID) || !stageTaskTransportName.MatchString(e.ID) || e.JobName != e.ID || int(e.Attempt) != opts.Attempt {
		return fmt.Errorf("stage Task transport execution identity changed")
	}
	if opts.ReadOnly || opts.EnvelopeSeatSuffix != "" || opts.Level != "task" || opts.WorktreeCheckoutImage == "" || !stageTaskTransportCommit.MatchString(opts.WorktreeBranch) {
		return fmt.Errorf("stage Task transport requires pinned writable attempt checkout")
	}
	var in dispatch.EnvelopeIn
	if err := json.Unmarshal(opts.EnvelopeInJSON, &in); err != nil {
		return err
	}
	if in.APIVersion != dispatch.APIVersionV1Alpha1 || in.Kind != dispatch.KindTaskEnvelopeIn || in.TaskUID != string(opts.Task.UID) || in.LoopRunID != string(opts.Task.UID) || in.AttemptID != e.ID || in.Role != "executor" || in.Level != "task" || in.Prompt == "" || in.PromptPath != "" || in.SignedToken != opts.SignedToken {
		return fmt.Errorf("stage Task envelope does not bind execution transport")
	}
	return nil
}

func stageTaskTransportPath(opts BuildOptions, fallback string) string {
	if id := stageTaskTransportID(opts); id != "" {
		return id
	}
	return fallback
}
