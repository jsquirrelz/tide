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
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errStageOutcomeOutputJobMissing = errors.New("outcome fallback Job absent")

func outcomeCompletionTime(e *tidev1.StageOutcomeExecution) metav1.Time {
	finished := metav1.NewTime(time.Now().UTC().Truncate(time.Second))
	for _, lower := range []*metav1.Time{&e.RequestedAt, &e.Reservation.ReservedAt, e.DispatchStartedAt} {
		if lower != nil && finished.Before(lower) {
			finished = *lower
		}
	}
	return finished
}

func (r *StageReconciler) readStageOutcomeCompletionOutput(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage) (dispatch.EnvelopeOut, error) {
	var empty dispatch.EnvelopeOut
	if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
		return empty, err
	}
	out, err := stageadmission.ReadRuntimeOutcomeOutput(ctx, r.WorkspaceRoot, repo, scope)
	if err == nil {
		return out, r.checkStageOutcomeOutputStopped(ctx, scope)
	}
	if !errors.Is(err, os.ErrNotExist) && !errors.Is(err, stageadmission.ErrRuntimeOutcomeOutputInvalid) {
		return empty, err
	}
	e := scope.Status.VerificationExecution
	var job batchv1.Job
	if err := r.APIReader.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}, &job); err != nil {
		if apierrors.IsNotFound(err) {
			return empty, errStageOutcomeOutputJobMissing
		}
		return empty, err
	}
	if err := r.checkStageOutcomeOutputStopped(ctx, scope); err != nil {
		return empty, err
	}
	if err := r.fenceStageOutcomeObject(ctx, &job); err != nil {
		return empty, err
	}
	usage, err := podjob.UnknownCompletionUsage([]*batchv1.Job{&job})
	if err != nil {
		return empty, err
	}
	if string(job.UID) != e.JobUID || usage.CostUnknown && usage.EstimatedCostCents < e.Reservation.Cents {
		return empty, fmt.Errorf("outcome fallback changed reservation or original Job")
	}
	return dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(scope.UID), LoopRunID: string(scope.UID), AttemptID: e.ID, ExitCode: 1, TerminalReason: dispatch.TerminalReasonInvalidOutput, CompletedAt: outcomeCompletionTime(e).Time, Reason: "terminal Stage outcome has no usable output", Usage: usage}, nil
}
