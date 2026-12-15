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
	"strconv"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// A failed read is not evidence that a receipt is absent. Preserve both the
// completion and its reservation until the API can answer authoritatively.
// ErrCompletionJobGone IS that authoritative answer — the original Job is
// verifiably absent, so it must be checked before the apierrors arm (the
// wrapped NotFound would otherwise re-classify permanent absence as
// retryable and wedge the level's ascent behind exponential backoff).
func retryableReceiptRead(err error) bool {
	if errors.Is(err, podjob.ErrCompletionJobGone) {
		return false
	}
	return errors.Is(err, podjob.ErrEnvelopeReadUnavailable) || errors.Is(err, podjob.ErrPanelSeatsUnreadable) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		apierrors.ReasonForError(err) != metav1.StatusReasonUnknown
}

func (r *TaskReconciler) handleMissingVerifierReceipt(ctx context.Context, task *tidev1.Task, project *tidev1.Project, job *batchv1.Job, seats int, readErr error) (ctrl.Result, error) {
	if retryableReceiptRead(readErr) {
		return ctrl.Result{}, readErr
	}
	if job == nil && errors.Is(readErr, podjob.ErrPanelSeatsIncomplete) {
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}
	out := synthesizeNoEnvelopeOut(task, job)
	var err error
	out.Usage, err = r.missingTaskCompletionUsage(ctx, task, project, job, true, seats)
	if errors.Is(err, podjob.ErrPanelSeatsIncomplete) {
		return ctrl.Result{RequeueAfter: 10 * time.Second}, nil
	}
	if err != nil {
		return ctrl.Result{}, err
	}
	if err := r.settleVerifierSpend(ctx, task, project, out); err != nil {
		return ctrl.Result{}, err
	}
	if task.Status.Phase != tidev1.LevelPhaseVerifying {
		return ctrl.Result{}, nil
	}
	r.emitEvaluatorSpanForVerifier(ctx, task, project, job, out, false)
	return r.haltVerify(ctx, task, project, out, readErr.Error(), "VerifierEnvelopeUnreadable", tidev1.ExitEscalated)
}

func (r *TaskReconciler) missingTaskCompletionUsage(ctx context.Context, task *tidev1.Task, project *tidev1.Project, job *batchv1.Job, verifier bool, seats int) (dispatch.Usage, error) {
	if job == nil {
		// Legacy in-process readers may not supply Job metadata. This cannot
		// recover an estimate, but must never imply known zero usage.
		return podjob.UnknownCompletionUsage(nil)
	}
	jobs, err := r.taskCompletionJobs(ctx, task, project, job, verifier, seats)
	if errors.Is(err, podjob.ErrCompletionJobGone) {
		// The caller handed us a cached Job the API no longer has. That is the
		// same authoritative absence readBoundReceipt already classified as
		// terminal — re-Getting it can never succeed, so propagating the error
		// would re-wedge the very ascent 260912-jgn unblocked. Degrade exactly
		// as the nil-Job arm does: unknown debit, never zero, and never from
		// the stale cached estimated-cost label.
		return podjob.UnknownCompletionUsage(nil)
	}
	if err != nil {
		return dispatch.Usage{}, err
	}
	return podjob.UnknownCompletionUsage(jobs)
}

// The manager supplies an uncached reader. Receipt selection and fallback both
// use this one current Job/cohort identity check before acknowledging spend.
func (r *TaskReconciler) taskCompletionJobs(ctx context.Context, task *tidev1.Task, project *tidev1.Project, job *batchv1.Job, verifier bool, seats int) ([]*batchv1.Job, error) {
	name := podjob.JobName(task.UID, task.Status.Attempt)
	if verifier {
		name = podjob.VerifierJobName("task", string(task.UID), task.Status.Attempt)
	}
	reader := r.Deps.CompletionReader
	if reader == nil {
		reader = r.Client
	}
	jobs := []*batchv1.Job{job}
	if seats > 1 {
		jobs = make([]*batchv1.Job, seats)
		for i := range seats {
			seat := &batchv1.Job{}
			if err := reader.Get(ctx, client.ObjectKey{Namespace: job.Namespace, Name: fmt.Sprintf("%s-seat%d", name, i)}, seat); err != nil {
				if apierrors.IsNotFound(err) {
					return nil, fmt.Errorf("%w: read completed verifier cohort: %w", podjob.ErrCompletionJobGone, err)
				}
				return nil, fmt.Errorf("read completed verifier cohort: %w", err)
			}
			jobs[i] = seat
		}
	} else {
		fresh := &batchv1.Job{}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(job), fresh); err != nil {
			if apierrors.IsNotFound(err) {
				return nil, fmt.Errorf("%w: read completed Job reservation: %w", podjob.ErrCompletionJobGone, err)
			}
			return nil, fmt.Errorf("read completed Job reservation: %w", err)
		}
		jobs[0] = fresh
	}
	representativeFound := false
	for i, j := range jobs {
		if j.Name == job.Name && j.UID == job.UID {
			representativeFound = true
		}
		expectedName := name
		if seats > 1 {
			expectedName = fmt.Sprintf("%s-seat%d", name, i)
		}
		seat := ""
		if seats > 1 {
			seat = strconv.Itoa(i)
		}
		if !taskCompletionJobMatches(j, task, project, expectedName, verifier, seat) {
			return nil, errors.New("completion Job does not match Task dispatch")
		}
		if !isJobTerminal(j) {
			return nil, podjob.ErrPanelSeatsIncomplete
		}
	}
	if !representativeFound {
		return nil, errors.New("completion Job was replaced or belongs to another dispatch")
	}
	return jobs, nil
}

func taskCompletionJobMatches(job *batchv1.Job, task *tidev1.Task, project *tidev1.Project, name string, verifier bool, seat string) bool {
	role := "executor"
	if verifier {
		role = "verifier"
	}
	ref := metav1.GetControllerOf(job)
	return job.UID != "" && task.UID != "" && project.UID != "" && job.Namespace == task.Namespace && job.Name == name &&
		job.Labels["tideproject.k8s/task-uid"] == string(task.UID) && job.Labels["tideproject.k8s/project-uid"] == string(project.UID) &&
		job.Labels[owner.LabelAttempt] == strconv.Itoa(task.Status.Attempt) && job.Labels["tideproject.k8s/role"] == role &&
		job.Labels[owner.LabelVerifySeat] == seat && job.Labels["tideproject.k8s/estimated-cost"] != "" &&
		ref != nil && ref.APIVersion == tidev1.GroupVersion.String() && ref.Kind == "Task" && ref.Name == task.Name && ref.UID == task.UID
}

func (r *TaskReconciler) readTaskVerifierPanel(ctx context.Context, task *tidev1.Task, project *tidev1.Project, job *batchv1.Job, seats int) ([]podjob.PanelSeatResult, error) {
	reader, bound := r.Deps.EnvReader.(interface {
		ReadCompletedVerifierPanelOut(context.Context, []*batchv1.Job) ([]podjob.PanelSeatResult, error)
	})
	if !bound {
		return readVerifierPanelEnvelopes(ctx, r.Deps.EnvReader, string(project.UID), string(task.UID), seats)
	}
	if job == nil {
		// Authoritative absence (TTL-GC'd before completion handling): terminal,
		// not retryable — handleMissingVerifierReceipt synthesizes the unknown
		// debit and halts fail-closed instead of wedging the Verifying Task.
		return nil, fmt.Errorf("%w: missing original panel Job", podjob.ErrCompletionJobGone)
	}
	jobs, err := r.taskCompletionJobs(ctx, task, project, job, true, seats)
	if errors.Is(err, podjob.ErrPanelSeatsIncomplete) {
		return nil, err
	}
	if err == nil {
		var results []podjob.PanelSeatResult
		results, err = reader.ReadCompletedVerifierPanelOut(ctx, jobs)
		if err == nil {
			return results, nil
		}
	}
	// A failed authoritative read or ambiguous ownership must not fall back
	// to an unbound cohort estimate and discard receipt evidence.
	return nil, fmt.Errorf("%w: completed verifier panel: %w", podjob.ErrPanelSeatsUnreadable, err)
}
