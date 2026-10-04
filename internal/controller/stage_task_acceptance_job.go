package controller

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Stopped accounting can acknowledge failed work. New acceptance additionally
// requires a successful original Job and exact retained checker transport. A
// missing Job is covered by the retained output/settlement and stopped Pod scan.
func (r *TaskReconciler) checkStageTaskAcceptedJob(ctx context.Context, task *tidev1.Task, input *stageadmission.TaskCheckInput) error {
	e := task.Status.StageCheckExecution
	var job batchv1.Job
	err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)
	if apierrors.IsNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if string(job.UID) != e.JobUID || !job.DeletionTimestamp.IsZero() || !isJobSucceeded(&job) || isJobFailed(&job) || job.Spec.Suspend == nil || *job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != e.JobUID {
		return fmt.Errorf("task acceptance requires original successful activated check Job")
	}
	expected, err := input.Envelope(e)
	if err != nil {
		return err
	}
	actual, err := stageJobEnvelope(&job)
	if err != nil {
		return err
	}
	// Completed-work recovery never renews or requires future token validity.
	expected.SignedToken, expected.ProxyEndpoint = actual.SignedToken, credproxyEndpoint
	want, err := json.Marshal(expected)
	if err != nil {
		return err
	}
	got, err := json.Marshal(actual)
	if err != nil {
		return err
	}
	container, err := stageJobContainer(job.Spec.Template.Spec.Containers, podjob.ContainerNameSubagent)
	if err != nil {
		return err
	}
	if !bytes.Equal(want, got) || container.Image != input.Image {
		return fmt.Errorf("task acceptance Job differs from retained checker input")
	}
	return r.fenceStageTaskRecoveryJob(ctx, &job)
}
