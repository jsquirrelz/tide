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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrRuntimeTaskOutputInvalid identifies readable but unusable Task output.
// Access errors, unsafe paths and identity races remain distinct failures.
var ErrRuntimeTaskOutputInvalid = errors.New("invalid runtime Task output")

// ReadRuntimeTaskOutput reads the attempt-specific transport directory.
// Caller must prove the original Job and Pods stopped before reading.
func ReadRuntimeTaskOutput(ctx context.Context, workspace string, task *tidev1.Task) (dispatch.EnvelopeOut, error) {
	scope, err := taskOutputScope(task)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	parts := []string{task.Spec.ProjectRef.UID, "workspace", "envelopes", task.Status.StageExecution.ID, retainedOutputPath}
	return readRuntimeExecutionOutput(ctx, workspace, parts, ErrRuntimeTaskOutputInvalid, func(raw []byte) (dispatch.EnvelopeOut, error) {
		out, err := decodeRetainedOutput(raw, scope)
		if err == nil {
			err = validateTaskOutputOutcome(out)
		}
		return out, err
	})
}
