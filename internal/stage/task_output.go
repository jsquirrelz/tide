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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrTaskOutputMissing is absence of the initial direct retained reference.
// Other repository failures must not be treated as missing usage evidence.
var ErrTaskOutputMissing = errors.New("task output receipt absent")

// TaskOutputWriter retains terminal transport before Task status/settlement.
// CheckCurrent owns original stopped Job/Pod evidence and the Project Lease.
// Persistence does not establish accepted work, integration or usage settlement.
type TaskOutputWriter struct {
	Repository              *gogit.Repository
	Task                    *tidev1.Task
	AuthorName, AuthorEmail string
	CheckCurrent            func(context.Context) error
}

func taskOutputScope(task *tidev1.Task) (*retainedOutputScope, error) {
	if task == nil || task.Status.StageExecution == nil {
		return nil, fmt.Errorf("task output requires execution identity")
	}
	if err := validateTaskExecution(task, task.Status.StageExecution); err != nil {
		return nil, err
	}
	return &retainedOutputScope{ObjectMeta: task.ObjectMeta, Execution: taskExecutionReceipt(task.Status.StageExecution), Kind: "Task", ReferenceNamespace: "task-outputs"}, nil
}

func (w TaskOutputWriter) Persist(ctx context.Context, out dispatch.EnvelopeOut) (*tidev1.StageArtifactRef, error) {
	if err := validateTaskOutputOutcome(out); err != nil {
		return nil, err
	}
	scope, err := taskOutputScope(w.Task)
	if err != nil {
		return nil, err
	}
	return (retainedOutputWriter{Repository: w.Repository, Scope: scope, AuthorName: w.AuthorName, AuthorEmail: w.AuthorEmail, CheckCurrent: w.CheckCurrent}).Persist(ctx, out)
}

// ReadTaskOutput verifies immutable identity, input lineage and receipt bytes.
func ReadTaskOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, ref tidev1.StageArtifactRef) (dispatch.EnvelopeOut, error) {
	scope, err := taskOutputScope(task)
	if err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	out, err := readRetainedOutput(ctx, repo, scope, ref)
	if err == nil {
		err = validateTaskOutputOutcome(out)
	}
	return out, err
}

// RecoverTaskOutput needs no remaining Job, Pod or mutable work branch.
func RecoverTaskOutput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (*tidev1.StageArtifactRef, dispatch.EnvelopeOut, error) {
	scope, err := taskOutputScope(task)
	if err != nil {
		return nil, dispatch.EnvelopeOut{}, err
	}
	ref, out, err := recoverRetainedOutput(ctx, repo, scope)
	if errors.Is(err, errRetainedOutputMissing) {
		err = ErrTaskOutputMissing
	}
	if err == nil {
		err = validateTaskOutputOutcome(out)
	}
	return ref, out, err
}

func validateTaskOutputOutcome(out dispatch.EnvelopeOut) error {
	if !out.TerminalReason.Valid() || out.ExitCode == 0 && out.TerminalReason != dispatch.TerminalReasonCompleted {
		return fmt.Errorf("task output has inconsistent terminal reason")
	}
	return nil
}
