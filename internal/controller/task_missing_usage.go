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
func retryableReceiptRead(err error) bool {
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
				return dispatch.Usage{}, fmt.Errorf("read completed verifier cohort: %w", err)
			}
			jobs[i] = seat
		}
	} else {
		fresh := &batchv1.Job{}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(job), fresh); err != nil {
			return dispatch.Usage{}, fmt.Errorf("read completed Job reservation: %w", err)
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
		if j.Namespace != task.Namespace || j.Name != expectedName ||
			(j.Labels["tideproject.k8s/task-uid"] != "" && j.Labels["tideproject.k8s/task-uid"] != string(task.UID)) ||
			(j.Labels["tideproject.k8s/project-uid"] != "" && j.Labels["tideproject.k8s/project-uid"] != string(project.UID)) ||
			(j.Labels[owner.LabelAttempt] != "" && j.Labels[owner.LabelAttempt] != strconv.Itoa(task.Status.Attempt)) {
			return dispatch.Usage{}, errors.New("completion Job does not match Task dispatch")
		}
		if !isJobTerminal(j) {
			return dispatch.Usage{}, podjob.ErrPanelSeatsIncomplete
		}
	}
	if !representativeFound {
		return dispatch.Usage{}, errors.New("completion Job was replaced or belongs to another dispatch")
	}
	return podjob.UnknownCompletionUsage(jobs)
}
