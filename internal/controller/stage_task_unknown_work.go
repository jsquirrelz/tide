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
	"fmt"
	"strconv"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Unknown is an immutable accounting decision. Later work cannot change it or
// gain activation authority. This inventory authenticates only cleanup targets;
// an inferred Pod owner UID is never published into the terminal receipt.
func (r *TaskReconciler) stageTaskUnknownWork(ctx context.Context, expected *tidev1.Task) ([]client.Object, error) {
	task, err := r.stageTaskAccountingIdentity(ctx, expected)
	if err != nil {
		return nil, err
	}
	e := task.Status.StageExecution
	if e.State != stageExecutionUnknown {
		return nil, fmt.Errorf("late Task cleanup requires an Unknown receipt")
	}
	var work []client.Object
	uid := e.JobUID
	var job batchv1.Job
	err = r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)
	missing := apierrors.IsNotFound(err)
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		if err := checkStageTaskAccountingJobIdentity(task, &job); err != nil {
			return nil, err
		}
		uid = string(job.UID)
		if !isJobSucceeded(&job) && !isJobFailed(&job) || job.Status.Active != 0 {
			work = append(work, &job)
		}
	}
	pods, err := r.stageTaskUnknownPods(ctx, task, uid)
	if err != nil {
		return nil, err
	}
	work = append(work, pods...)
	if _, err := r.stageTaskAccountingIdentity(ctx, task); err != nil {
		return nil, err
	}
	if !missing {
		if err := r.fenceStageTaskRecoveryJob(ctx, &job); err != nil {
			return nil, err
		}
	} else {
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job); !apierrors.IsNotFound(err) {
			if err != nil {
				return nil, err
			}
			return nil, fmt.Errorf("late Task Job appeared during observation")
		}
	}
	return work, nil
}

func (r *TaskReconciler) checkStageTaskUnknownStopped(ctx context.Context, task *tidev1.Task) error {
	work, err := r.stageTaskUnknownWork(ctx, task)
	if err != nil {
		return err
	}
	if len(work) != 0 {
		return errStageTaskExecutionActive
	}
	return nil
}

func checkStageTaskAccountingJobIdentity(task *tidev1.Task, job *batchv1.Job) error {
	e := task.Status.StageExecution
	owner := metav1.GetControllerOf(job)
	if e == nil || e.Reservation == nil || task.Spec.ProjectRef == nil || job.UID == "" || job.ResourceVersion == "" || job.Namespace != task.Namespace || job.Name != e.JobName || owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != "Task" || owner.Name != task.Name || owner.UID != task.UID || e.JobUID != "" && e.JobUID != string(job.UID) {
		return fmt.Errorf("unbound Task Job recovery identity changed")
	}
	labels := job.Labels
	if labels["tideproject.k8s/project-uid"] != task.Spec.ProjectRef.UID || labels["tideproject.k8s/task-uid"] != string(task.UID) || labels["tideproject.k8s/role"] != roleExecutor || labels["tideproject.k8s/attempt"] != strconv.FormatInt(int64(e.Attempt), 10) || labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) || labels["tideproject.k8s/verify-seat"] != "" {
		return fmt.Errorf("unbound Task Job accounting provenance changed")
	}
	if activated := job.Annotations[stageJobActivatedAnnotation]; activated != "" && activated != string(job.UID) {
		return fmt.Errorf("unbound Task Job activation receipt changed")
	}
	return nil
}

// Check owns the original Project Lease and retained input. Each destructive
// write fences both the Task receipt and target incarnation. Deleting objects
// remain occupied until a subsequent authoritative observation proves stopping.
func (r *TaskReconciler) stopStageTaskUnknownWork(ctx context.Context, task *tidev1.Task, check func(context.Context) error) error {
	if check == nil {
		return fmt.Errorf("late Task cleanup requires Project authority")
	}
	work, err := r.stageTaskUnknownWork(ctx, task)
	if err != nil {
		return err
	}
	// Persist late activity before cleanup can erase the last sign of a
	// running executor. Never rewrite an archived accounting receipt.
	if task.Status.StageExecution.ActivationExpired && !meta.IsStatusConditionTrue(task.Status.Conditions, taskActivationUncertain) {
		for _, observed := range work {
			if job, ok := observed.(*batchv1.Job); ok && stageTaskExecutorNeverActivated(job) {
				continue
			}
			if err := check(ctx); err != nil {
				return err
			}
			before := task.DeepCopy()
			meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
				Type: taskActivationUncertain, Status: metav1.ConditionTrue, Reason: "LateActivity",
				ObservedGeneration: task.Generation,
				Message:            "Work appeared after activation expired. Automatic replacement is unsafe.",
			})
			if err := r.Status().Patch(ctx, task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
				return err
			}
			return errStageTaskExecutionActive
		}
	}
	for _, observed := range work {
		if err := check(ctx); err != nil {
			return err
		}
		if _, err := r.stageTaskAccountingIdentity(ctx, task); err != nil {
			return err
		}
		fresh := observed.DeepCopyObject().(client.Object)
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(observed), fresh); apierrors.IsNotFound(err) {
			continue
		} else if err != nil {
			return err
		}
		if fresh.GetUID() != observed.GetUID() || fresh.GetResourceVersion() != observed.GetResourceVersion() {
			return fmt.Errorf("late Task cleanup target changed")
		}
		if !fresh.GetDeletionTimestamp().IsZero() {
			continue
		}
		uid, version := fresh.GetUID(), fresh.GetResourceVersion()
		if err := r.Delete(ctx, fresh, client.Preconditions{UID: &uid, ResourceVersion: &version}, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	if len(work) != 0 {
		return errStageTaskExecutionActive
	}
	return nil
}

func (r *TaskReconciler) stageTaskUnknownPods(ctx context.Context, task *tidev1.Task, uid string) ([]client.Object, error) {
	var work []client.Object
	var pods corev1.PodList
	if err := r.Deps.CompletionReader.List(ctx, &pods, client.InNamespace(task.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return nil, fmt.Errorf("late Task Pod scan exceeds bound")
	}
	for n := range pods.Items {
		pod := &pods.Items[n]
		nextUID, candidate, err := stageTaskUnknownPodIdentity(task, pod, uid)
		if err != nil {
			return nil, err
		}
		if !candidate {
			continue
		}
		uid = nextUID
		if pod.Status.Phase != corev1.PodSucceeded && pod.Status.Phase != corev1.PodFailed {
			work = append(work, pod)
		}
		var fresh corev1.Pod
		if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(pod), &fresh); err != nil {
			return nil, err
		}
		if err := stageadmission.FenceVersion("late Task Pod changed during observation", pod, &fresh, true); err != nil {
			return nil, err
		}
	}
	return work, nil
}

func stageTaskUnknownPodIdentity(task *tidev1.Task, pod *corev1.Pod, uid string) (string, bool, error) {
	e := task.Status.StageExecution
	owner := metav1.GetControllerOf(pod)
	named := owner != nil && (owner.Name == e.JobName || uid != "" && string(owner.UID) == uid)
	labels := pod.Labels
	candidate := named || labels["batch.kubernetes.io/job-name"] == e.JobName || labels["job-name"] == e.JobName || labels["tideproject.k8s/task-uid"] == string(task.UID) && (labels["tideproject.k8s/attempt"] == "" || labels["tideproject.k8s/attempt"] == strconv.FormatInt(int64(e.Attempt), 10))
	if !candidate || podOfAnotherRun(pod, e.JobName, uid) {
		return uid, false, nil
	}
	if pod.UID == "" || pod.ResourceVersion == "" || owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != stageAccountingJobKind || owner.Name != e.JobName || owner.UID == "" || uid != "" && string(owner.UID) != uid {
		return uid, true, fmt.Errorf("late Task Pod ownership is ambiguous")
	}
	uid = string(owner.UID)
	for _, key := range []string{"batch.kubernetes.io/controller-uid", "controller-uid"} {
		if labels[key] != "" && labels[key] != uid {
			return uid, true, fmt.Errorf("late Task Pod labels disagree with ownership")
		}
	}
	return uid, true, nil
}
