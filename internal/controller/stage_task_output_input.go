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
	"context"
	"errors"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// Bind runtime accounting to retained dispatch input before Git publication.
// Input corruption never authorizes fallback. A mismatched runtime attribution
// can only become conservative failure usage from the original terminal Job.
func (r *TaskReconciler) readStageTaskBoundCompletionOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (dispatch.EnvelopeOut, error) {
	var empty dispatch.EnvelopeOut
	input, err := stageadmission.ReadTaskExecutionInput(ctx, repo, task)
	if err != nil {
		return empty, err
	}
	out, err := r.readStageTaskCompletionOutput(ctx, task)
	if err != nil {
		return empty, err
	}
	err = stageadmission.ValidateTaskOutputInput(input, task, out)
	if errors.Is(err, stageadmission.ErrTaskOutputUsageMismatch) {
		out, err = r.unknownStageTaskTerminalOutput(ctx, task)
		if err != nil {
			return empty, err
		}
		err = stageadmission.ValidateTaskOutputInput(input, task, out)
	}
	if err != nil {
		return empty, err
	}
	return out, r.checkStageTaskOutputStopped(ctx, task)
}
