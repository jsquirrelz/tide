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
	"context"
	"errors"
	"fmt"
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrTaskOutputUsageMismatch identifies untrusted runtime endpoint attribution.
// It permits conservative original-Job fallback, never replacement of retained
// output or treating an unreadable input artifact as absent evidence.
var ErrTaskOutputUsageMismatch = errors.New("task output usage differs from retained provider")

// ReadTaskExecutionInput reads dispatch-time authority without requiring today's
// policy, approval or ancestry to authorize work that has already executed.
func ReadTaskExecutionInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (*TaskInput, error) {
	if task == nil || task.Status.StageExecution == nil {
		return nil, fmt.Errorf("task input requires an execution receipt")
	}
	input, err := ReadTaskInputArtifact(ctx, repo, tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}, task.Status.StageExecution.Input)
	if err != nil {
		return nil, err
	}
	if err := checkTaskExecutionInput(input, task); err != nil {
		return nil, err
	}
	return input, nil
}

func checkTaskExecutionInput(input *TaskInput, task *tidev1.Task) error {
	if input == nil || task == nil || task.Status.StageExecution == nil || task.Spec.PlanRef != "" || input.Namespace != task.Namespace || input.Task != (tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}) || !reflect.DeepEqual(input.Spec.ProjectRef, task.Spec.ProjectRef) || !reflect.DeepEqual(input.Spec.StageRef, task.Spec.StageRef) {
		return fmt.Errorf("task output input membership changed")
	}
	_, err := input.Envelope(task.Status.StageExecution)
	return err
}

// ValidateTaskOutputInput binds already-decoded terminal transport to the exact
// dispatch snapshot. Current Job/Pod state and Project serialization are separate.
func ValidateTaskOutputInput(input *TaskInput, task *tidev1.Task, out dispatch.EnvelopeOut) error {
	if err := checkTaskExecutionInput(input, task); err != nil {
		return err
	}
	if out.TaskUID != string(task.UID) || out.AttemptID != task.Status.StageExecution.ID {
		return fmt.Errorf("task output attempt differs from retained input")
	}
	endpoint := input.Provider.Endpoint
	if endpoint == nil {
		if out.Usage.EndpointName != "" || out.Usage.EndpointDigest != "" {
			return ErrTaskOutputUsageMismatch
		}
		return nil
	}
	if out.Usage.EndpointName != endpoint.Name || out.Usage.EndpointDigest != endpoint.Digest || out.Usage.CostSource == "" {
		return ErrTaskOutputUsageMismatch
	}
	return nil
}
