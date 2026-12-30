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
	"fmt"
	"os"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errStageOutputJobMissing = errors.New("stage output fallback Job absent")

func (r *StageReconciler) readStageCompletionOutput(ctx context.Context, scope *tidev1.Stage) (dispatch.EnvelopeOut, error) {
	out, err := stageadmission.ReadRuntimePlannerOutput(ctx, r.WorkspaceRoot, scope)
	if err == nil && (!out.TerminalReason.Valid() || out.ExitCode == 0 && out.TerminalReason != dispatch.TerminalReasonCompleted) {
		err = stageadmission.ErrRuntimePlannerOutputInvalid
	}
	if err == nil {
		return out, nil
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, stageadmission.ErrRuntimePlannerOutputInvalid) {
		return dispatch.EnvelopeOut{}, err
	}
	return r.unknownStageTerminalOutput(ctx, scope)
}

// Unknown terminal output is a conservative failure receipt. It never guesses
// success from an unusable runtime file. Only pinned zero rates prove zero cost.
func (r *StageReconciler) unknownStageTerminalOutput(ctx context.Context, scope *tidev1.Stage) (dispatch.EnvelopeOut, error) {
	var out dispatch.EnvelopeOut
	e := scope.Status.PlannerExecution
	var job batchv1.Job
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return out, errStageOutputJobMissing
		}
		return out, err
	}
	if err := r.checkStageOutputStopped(ctx, scope); err != nil {
		return out, err
	}
	usage, err := podjob.UnknownCompletionUsage([]*batchv1.Job{&job})
	if err != nil {
		return out, err
	}
	if string(job.UID) != e.JobUID || usage.CostUnknown && usage.EstimatedCostCents < e.Reservation.Cents {
		return out, fmt.Errorf("stage terminal fallback identity or estimate changed")
	}
	finished := time.Now().UTC().Truncate(time.Second)
	for _, stamp := range []time.Time{e.RequestedAt.Time, e.Reservation.ReservedAt.Time, e.DispatchStartedAt.Time} {
		if finished.Before(stamp) {
			finished = stamp
		}
	}
	out = dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), AttemptID: e.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: finished, Reason: "terminal Stage planner has no usable output", Usage: usage}
	return out, nil
}
