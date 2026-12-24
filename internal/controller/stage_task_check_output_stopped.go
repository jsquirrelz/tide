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
	"slices"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var errStageTaskCheckExecutionActive = stageadmission.Wait("ExecutionActive", stageBoundJobBackstop, errors.New("task check execution remains active"))

// checkStageTaskCheckOutputStopped proves the original bound execution is stopped.
// Missing Job storage alone is insufficient: remaining Pods must also stop.
// The caller owns Project serialization and output/settlement authority.
func (r *TaskReconciler) checkStageTaskCheckOutputStopped(ctx context.Context, expected *tidev1.Task) error {
	current, err := r.stageTaskCheckOutputIdentity(ctx, expected)
	if err != nil {
		return err
	}
	reader := r.Deps.CompletionReader
	e := current.Status.StageCheckExecution
	var job batchv1.Job
	key := client.ObjectKey{Namespace: current.Namespace, Name: e.JobName}
	err = reader.Get(ctx, key, &job)
	missing := apierrors.IsNotFound(err)
	if err != nil && !missing {
		return err
	}
	if !missing {
		if err := r.checkStageTaskCheckTerminalJob(ctx, current, &job); err != nil {
			return err
		}
	}
	if err := r.checkStageTaskCheckOutputPodsStopped(ctx, current); err != nil {
		return err
	}
	if err := (stagePlannerJobStarter{Reader: reader}).fence(ctx, current); err != nil {
		return err
	}
	if !missing {
		return r.fenceStageTaskRecoveryJob(ctx, &job)
	}
	if err := reader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return err
		}
		return fmt.Errorf("task Job appeared during stopped execution observation")
	}
	return nil
}

func (r *TaskReconciler) stageTaskCheckOutputIdentity(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, error) {
	current, err := r.stageTaskCheckDispatchedIdentity(ctx, expected)
	if err != nil {
		return nil, err
	}
	if current.Status.StageCheckExecution.JobUID == "" || current.Status.StageCheckExecution.State == stageExecutionRequested {
		return nil, fmt.Errorf("task check output requires a protected bound dispatch")
	}
	return current, nil
}

func (r *TaskReconciler) stageTaskCheckDispatchedIdentity(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, error) {
	current, err := r.stageTaskCheckAccountingIdentity(ctx, expected)
	if err != nil {
		return nil, err
	}
	if !current.DeletionTimestamp.IsZero() {
		return nil, fmt.Errorf("task changed before stopped execution observation")
	}
	return current, nil
}

// Accounting cleanup retains the original identity while an owner is deleting.
// Admission/activation use stageTaskCheckDispatchedIdentity and still reject deletion.
func (r *TaskReconciler) stageTaskCheckAccountingIdentity(ctx context.Context, expected *tidev1.Task) (*tidev1.Task, error) {
	reader := r.Deps.CompletionReader
	if reader == nil || expected == nil || expected.UID == "" || expected.ResourceVersion == "" {
		return nil, fmt.Errorf("task check output requires authoritative execution identity")
	}
	var current tidev1.Task
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return nil, err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || !apiequality.Semantic.DeepEqual(current.Status.StageCheckExecution, expected.Status.StageCheckExecution) || !slices.Contains(current.Finalizers, budget.StageTaskAccountingFinalizer) {
		return nil, fmt.Errorf("task changed before stopped execution observation")
	}
	e := current.Status.StageCheckExecution
	if e == nil || e.DispatchStartedAt == nil || e.Reservation == nil || e.Reservation.Cents < 1 || e.OwnerUID != string(current.UID) || current.Spec.StageRef == nil || e.Parent != *current.Spec.StageRef {
		return nil, fmt.Errorf("task check output requires a protected bound dispatch")
	}
	canonical, err := stageadmission.NewTaskCheckExecution(&current, e.Input, e.Attempt, e.RequestedAt)
	if err != nil {
		return nil, err
	}
	if canonical.ID != e.ID || canonical.JobName != e.JobName {
		return nil, fmt.Errorf("task check output execution identity changed")
	}
	return &current, nil
}

func (r *TaskReconciler) checkStageTaskCheckTerminalJob(ctx context.Context, task *tidev1.Task, job *batchv1.Job) error {
	owner := metav1.GetControllerOf(job)
	if string(job.UID) != task.Status.StageCheckExecution.JobUID || owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != "Task" || owner.Name != task.Name || owner.UID != task.UID {
		return fmt.Errorf("task check output Job identity changed")
	}
	terminal := false
	for _, condition := range job.Status.Conditions {
		if condition.Status == corev1.ConditionTrue && (condition.Type == batchv1.JobComplete || condition.Type == batchv1.JobFailed) {
			terminal = true
		}
	}
	if !terminal || job.Status.Active != 0 {
		return fmt.Errorf("%w: task check output waits for terminal Job", errStageTaskCheckExecutionActive)
	}
	_, err := budget.OutstandingObligations(ctx, r.Deps.CompletionReader, []batchv1.Job{*job})
	return err
}

func (r *TaskReconciler) checkStageTaskCheckOutputPodsStopped(ctx context.Context, task *tidev1.Task) error {
	e := task.Status.StageCheckExecution
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(task.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return fmt.Errorf("task check output Pod scan exceeds bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		matchesOwner := owner != nil && (owner.Name == e.JobName || string(owner.UID) == e.JobUID)
		matchesLabel := pod.Labels["batch.kubernetes.io/controller-uid"] == e.JobUID || pod.Labels["controller-uid"] == e.JobUID
		if !matchesOwner && !matchesLabel {
			continue
		}
		if owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != stageAccountingJobKind || owner.Name != e.JobName || string(owner.UID) != e.JobUID {
			return fmt.Errorf("task check output Pod ownership is ambiguous")
		}
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			return fmt.Errorf("%w: task check output waits for remaining verifier Pod", errStageTaskCheckExecutionActive)
		}
	}
	return nil
}
