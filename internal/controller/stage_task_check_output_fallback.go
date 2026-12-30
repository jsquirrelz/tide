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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errStageTaskCheckOutputJobMissing = errors.New("task check output fallback Job absent")

func (r *TaskReconciler) readStageTaskCheckCompletionOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Task) (dispatch.EnvelopeOut, error) {
	if err := r.checkStageTaskCheckOutputStopped(ctx, scope); err != nil {
		return dispatch.EnvelopeOut{}, err
	}
	out, err := stageadmission.ReadRuntimeTaskCheckOutput(ctx, r.StageWorkspaceRoot, repo, scope)
	if err == nil && (!out.TerminalReason.Valid() || out.ExitCode == 0 && out.TerminalReason != dispatch.TerminalReasonCompleted) {
		err = stageadmission.ErrRuntimeTaskCheckOutputInvalid
	}
	if err == nil {
		return out, r.checkStageTaskCheckOutputStopped(ctx, scope)
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, stageadmission.ErrRuntimeTaskCheckOutputInvalid) {
		return dispatch.EnvelopeOut{}, err
	}
	return r.unknownStageTaskCheckTerminalOutput(ctx, scope)
}

// Unknown terminal output is a conservative failure receipt. It never guesses
// success from an unusable runtime file. Only pinned zero rates prove zero cost.
func (r *TaskReconciler) unknownStageTaskCheckTerminalOutput(ctx context.Context, scope *tidev1.Task) (dispatch.EnvelopeOut, error) {
	var out dispatch.EnvelopeOut
	e := scope.Status.StageCheckExecution
	var job batchv1.Job
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return out, errStageTaskCheckOutputJobMissing
		}
		return out, err
	}
	if err := r.checkStageTaskCheckOutputStopped(ctx, scope); err != nil {
		return out, err
	}
	if err := (stagePlannerJobStarter{Reader: r.Deps.CompletionReader}).fence(ctx, &job); err != nil {
		return out, err
	}
	usage, err := podjob.UnknownCompletionUsage([]*batchv1.Job{&job})
	if err != nil {
		return out, err
	}
	if string(job.UID) != e.JobUID || usage.CostUnknown && usage.EstimatedCostCents < e.Reservation.Cents {
		return out, fmt.Errorf("task terminal fallback identity or estimate changed")
	}
	finished := time.Now().UTC().Truncate(time.Second)
	for _, stamp := range []time.Time{e.RequestedAt.Time, e.Reservation.ReservedAt.Time, e.DispatchStartedAt.Time} {
		if finished.Before(stamp) {
			finished = stamp
		}
	}
	out = dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: finished, Reason: "terminal Stage Task has no usable output", Usage: usage}
	return out, nil
}
