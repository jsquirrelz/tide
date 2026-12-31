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
func (r *TaskReconciler) stageTaskCheckUnknownWork(ctx context.Context, expected *tidev1.Task) ([]client.Object, error) {
	if expected == nil || expected.Status.StageCheckExecution == nil || expected.Status.StageCheckExecution.State != stageExecutionUnknown {
		return nil, fmt.Errorf("late Task cleanup requires an Unknown receipt")
	}
	return r.stageTaskCheckAccountingWork(ctx, expected)
}

// Deletion shares this inventory without granting admission or rewriting an
// Unknown receipt. It authenticates the original attempt before stopping work.
func (r *TaskReconciler) stageTaskCheckAccountingWork(ctx context.Context, expected *tidev1.Task) ([]client.Object, error) {
	return r.stageTaskCheckAccountingWorkWithIdentity(ctx, expected, r.stageTaskCheckAccountingIdentity)
}

func (r *TaskReconciler) stageTaskCheckAccountingWorkWithIdentity(ctx context.Context, expected *tidev1.Task, identity func(context.Context, *tidev1.Task) (*tidev1.Task, error)) ([]client.Object, error) {
	task, err := identity(ctx, expected)
	if err != nil {
		return nil, err
	}
	e := task.Status.StageCheckExecution
	var work []client.Object
	uid := e.JobUID
	var job batchv1.Job
	err = r.Deps.CompletionReader.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: e.JobName}, &job)
	missing := apierrors.IsNotFound(err)
	if err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		if err := checkStageTaskCheckAccountingJobIdentity(task, &job); err != nil {
			return nil, err
		}
		uid = string(job.UID)
		if !isJobSucceeded(&job) && !isJobFailed(&job) || job.Status.Active != 0 {
			work = append(work, &job)
		}
	}
	pods, err := r.stageTaskCheckUnknownPods(ctx, task, uid)
	if err != nil {
		return nil, err
	}
	work = append(work, pods...)
	if _, err := identity(ctx, task); err != nil {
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
			return nil, fmt.Errorf("late Task check Job appeared during observation")
		}
	}
	return work, nil
}

func (r *TaskReconciler) checkStageTaskCheckUnknownStopped(ctx context.Context, task *tidev1.Task) error {
	work, err := r.stageTaskCheckUnknownWork(ctx, task)
	if err != nil {
		return err
	}
	if len(work) != 0 {
		return errStageTaskCheckExecutionActive
	}
	return nil
}

func checkStageTaskCheckAccountingJobIdentity(task *tidev1.Task, job *batchv1.Job) error {
	e := task.Status.StageCheckExecution
	owner := metav1.GetControllerOf(job)
	if e == nil || e.Reservation == nil || task.Spec.ProjectRef == nil || job.UID == "" || job.ResourceVersion == "" || job.Namespace != task.Namespace || job.Name != e.JobName || owner == nil || owner.APIVersion != tidev1.GroupVersion.String() || owner.Kind != "Task" || owner.Name != task.Name || owner.UID != task.UID || e.JobUID != "" && e.JobUID != string(job.UID) {
		return fmt.Errorf("unbound Task check Job recovery identity changed")
	}
	labels := job.Labels
	if labels["tideproject.k8s/project-uid"] != task.Spec.ProjectRef.UID || labels["tideproject.k8s/task-uid"] != string(task.UID) || labels["tideproject.k8s/role"] != "verifier" || labels["tideproject.k8s/attempt"] != strconv.FormatInt(int64(e.Attempt), 10) || labels["tideproject.k8s/estimated-cost"] != strconv.FormatInt(e.Reservation.Cents, 10) || labels["tideproject.k8s/verify-seat"] != "" {
		return fmt.Errorf("unbound Task check Job accounting provenance changed")
	}
	if activated := job.Annotations[stageJobActivatedAnnotation]; activated != "" && activated != string(job.UID) {
		return fmt.Errorf("unbound Task check Job activation receipt changed")
	}
	return nil
}

// Check owns the original Project Lease and retained input. Each destructive
// write fences both the Task receipt and target incarnation. Deleting objects
// remain occupied until a subsequent authoritative observation proves stopping.
func (r *TaskReconciler) stopStageTaskCheckUnknownWork(ctx context.Context, task *tidev1.Task, check func(context.Context) error) error {
	if check == nil {
		return fmt.Errorf("late Task cleanup requires Project authority")
	}
	work, err := r.stageTaskCheckUnknownWork(ctx, task)
	if err != nil {
		return err
	}
	if meta.IsStatusConditionTrue(task.Status.Conditions, "CheckActivationExpired") {
		for _, o := range work {
			if j, ok := o.(*batchv1.Job); !ok || !stageTaskCheckNeverActivated(j) {
				if err := check(ctx); err != nil {
					return err
				}
				before := task.DeepCopy()
				meta.RemoveStatusCondition(&task.Status.Conditions, "CheckActivationExpired")
				if err := r.Status().Patch(ctx, task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
					return err
				}
				return errStageTaskCheckExecutionActive
			}
		}
	}
	return r.deleteStageTaskCheckWork(ctx, task, check, work)
}

func (r *TaskReconciler) deleteStageTaskCheckWork(ctx context.Context, task *tidev1.Task, check func(context.Context) error, work []client.Object) error {
	return r.deleteStageTaskCheckWorkWithIdentity(ctx, task, check, r.stageTaskCheckAccountingIdentity, work)
}

func (r *TaskReconciler) deleteStageTaskCheckWorkWithIdentity(ctx context.Context, task *tidev1.Task, check func(context.Context) error, identity func(context.Context, *tidev1.Task) (*tidev1.Task, error), work []client.Object) error {
	for _, observed := range work {
		if err := check(ctx); err != nil {
			return err
		}
		if _, err := identity(ctx, task); err != nil {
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
		// Identity reads may consult retained Git evidence. Recheck after the
		// target read and immediately before deleting, including Lease loss or
		// owner/archive changes during observation.
		if _, err := identity(ctx, task); err != nil {
			return err
		}
		if err := check(ctx); err != nil {
			return err
		}
		uid, version := fresh.GetUID(), fresh.GetResourceVersion()
		if err := r.Delete(ctx, fresh, client.Preconditions{UID: &uid, ResourceVersion: &version}, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	if len(work) != 0 {
		return errStageTaskCheckExecutionActive
	}
	return nil
}

func (r *TaskReconciler) stageTaskCheckUnknownPods(ctx context.Context, task *tidev1.Task, uid string) ([]client.Object, error) {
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
		nextUID, candidate, err := stageTaskCheckUnknownPodIdentity(task, pod, uid)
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

func stageTaskCheckUnknownPodIdentity(task *tidev1.Task, pod *corev1.Pod, uid string) (string, bool, error) {
	e := task.Status.StageCheckExecution
	owner := metav1.GetControllerOf(pod)
	named := owner != nil && (owner.Name == e.JobName || uid != "" && string(owner.UID) == uid)
	labels := pod.Labels
	candidate := named || labels["batch.kubernetes.io/job-name"] == e.JobName || labels["job-name"] == e.JobName || labels["tideproject.k8s/task-uid"] == string(task.UID) && labels["tideproject.k8s/role"] != "executor" && (labels["tideproject.k8s/attempt"] == "" || labels["tideproject.k8s/attempt"] == strconv.FormatInt(int64(e.Attempt), 10))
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
