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
