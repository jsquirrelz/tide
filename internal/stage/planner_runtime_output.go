package stage

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
)

// ErrRuntimePlannerOutputInvalid identifies readable but unusable terminal data.
// Filesystem access, identity races and unsafe paths do not use this sentinel.
var ErrRuntimePlannerOutputInvalid = errors.New("invalid runtime planner output")

// ReadRuntimePlannerOutput reads only bounded regular attempt output.
// Caller must first prove the original Job and Pods can no longer write output.
func ReadRuntimePlannerOutput(ctx context.Context, workspace string, scope *tidev1.Stage) (dispatch.EnvelopeOut, error) {
	if scope == nil || scope.Status.PlannerExecution == nil {
		return dispatch.EnvelopeOut{}, fmt.Errorf("runtime output requires execution identity")
	}
	if err := checkRuntimeOutputIdentity(scope); err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	e := scope.Status.PlannerExecution
	parts := []string{scope.Spec.ProjectRef.UID, "workspace", "envelopes", string(scope.UID) + "-" + e.ID, retainedOutputPath}
	return readRuntimeExecutionOutput(ctx, workspace, parts, ErrRuntimePlannerOutputInvalid, func(raw []byte) (dispatch.EnvelopeOut, error) { return decodePlannerOutput(raw, scope) })
}

func checkRuntimeOutputIdentity(scope *tidev1.Stage) error {
	e := scope.Status.PlannerExecution
	for _, part := range []string{scope.Spec.ProjectRef.UID, string(scope.UID), e.ID} {
		if part == "" || part == "." || part == ".." || strings.ContainsAny(part, "/\\") {
			return fmt.Errorf("invalid runtime output path identity")
		}
	}
	return nil
}
