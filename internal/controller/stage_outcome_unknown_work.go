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
	"strings"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Unknown remains immutable. A late worker is a cleanup target, never new
// activation or output authority. Inferred Pod UIDs stay out of the receipt.
func (r *StageReconciler) stageOutcomeAccountingWork(ctx context.Context, expected *tidev1.Stage) ([]client.Object, error) {
	scope, err := r.stageOutcomeAccountingIdentity(ctx, expected)
	if err != nil {
		return nil, err
	}
	e := scope.Status.VerificationExecution
	uid := e.JobUID
	var work []client.Object
	var job batchv1.Job
	key := client.ObjectKey{Namespace: scope.Namespace, Name: e.JobName}
	err = r.APIReader.Get(ctx, key, &job)
	missing := apierrors.IsNotFound(err)
	if err != nil && !missing {
		return nil, err
	}
	if !missing {
		if err := checkStageOutcomeAccountingJob(scope, &job); err != nil {
			return nil, err
		}
		uid = string(job.UID)
		if !isJobTerminal(&job) || job.Status.Active != 0 {
			work = append(work, &job)
		}
	}
	var pods corev1.PodList
	if err := r.APIReader.List(ctx, &pods, client.InNamespace(scope.Namespace), client.Limit(4097)); err != nil {
		return nil, err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return nil, fmt.Errorf("outcome cleanup Pod inventory is incomplete or exceeds bound")
	}
	for n := range pods.Items {
		pod := &pods.Items[n]
		nextUID, candidate, err := stageOutcomeAccountingPod(scope, pod, uid)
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
		if err := r.fenceStageOutcomeObject(ctx, pod); err != nil {
			return nil, err
		}
	}
	if err := r.fenceStageOutcomeObject(ctx, scope); err != nil {
		return nil, err
	}
	if err := r.fenceStageOutcomePodInventory(ctx, scope, &pods, uid); err != nil {
		return nil, err
	}
	if !missing {
		if err := r.fenceStageOutcomeObject(ctx, &job); err != nil {
			return nil, err
		}
	} else if err := r.APIReader.Get(ctx, key, &job); !apierrors.IsNotFound(err) {
		if err != nil {
			return nil, err
		}
		return nil, fmt.Errorf("outcome Job appeared during cleanup observation")
	}
	return work, ctx.Err()
}

func stageOutcomeAccountingPod(scope *tidev1.Stage, pod *corev1.Pod, uid string) (string, bool, error) {
	return stageAccountingPod(scope, &scope.Status.VerificationExecution.StagePlannerExecution, pod, uid, "planner")
}

// stageRunPrefix starts the name of every Job that runs a Stage or Task attempt. The
// rest of the name is a digest of the attempt's own input.
const stageRunPrefix = "tide-stage-"

// podOfAnotherRun reports a Pod that another attempt's Job controls by every mark
// that the Job controller gives it. TIDE's labels do not tell attempts apart: a new
// revision counts them from 1 again while the Pods of the replaced one remain. A Pod
// with one mark missing, or one that names this run, is not another run's.
func podOfAnotherRun(pod *corev1.Pod, jobName, jobUID string) bool {
	owner := metav1.GetControllerOf(pod)
	if owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != stageAccountingJobKind || owner.UID == "" ||
		owner.Name == jobName || string(owner.UID) == jobUID || !strings.HasPrefix(owner.Name, stageRunPrefix) {
		return false
	}
	return pod.Labels["job-name"] == owner.Name && pod.Labels["batch.kubernetes.io/job-name"] == owner.Name &&
		pod.Labels["controller-uid"] == string(owner.UID) && pod.Labels["batch.kubernetes.io/controller-uid"] == string(owner.UID)
}

func stageAccountingPod(scope *tidev1.Stage, e *tidev1.StagePlannerExecution, pod *corev1.Pod, uid, excludedRole string) (string, bool, error) {
	owner := metav1.GetControllerOf(pod)
	labels := pod.Labels
	named := owner != nil && (owner.Name == e.JobName || uid != "" && string(owner.UID) == uid)
	attempt := (labels["tideproject.k8s/stage-uid"] == string(scope.UID) || labels["tideproject.k8s/task-uid"] == string(scope.UID)) && labels["tideproject.k8s/role"] != excludedRole && (labels["tideproject.k8s/attempt"] == "" || labels["tideproject.k8s/attempt"] == strconv.FormatInt(int64(e.Attempt), 10))
	candidate := named || attempt || labels["batch.kubernetes.io/job-name"] == e.JobName || labels["job-name"] == e.JobName || uid != "" && (labels["controller-uid"] == uid || labels["batch.kubernetes.io/controller-uid"] == uid)
	if !candidate || podOfAnotherRun(pod, e.JobName, uid) {
		return uid, false, nil
	}
	if pod.UID == "" || pod.ResourceVersion == "" || pod.Namespace != scope.Namespace || owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != stageAccountingJobKind || owner.Name != e.JobName || owner.UID == "" || uid != "" && string(owner.UID) != uid {
		return uid, true, fmt.Errorf("outcome cleanup Pod ownership is ambiguous")
	}
	uid = string(owner.UID)
	for _, label := range []string{"controller-uid", "batch.kubernetes.io/controller-uid"} {
		if labels[label] != "" && labels[label] != uid {
			return uid, true, fmt.Errorf("outcome cleanup Pod identity labels conflict")
		}
	}
	return uid, true, nil
}

// Every deletion checks the original Lease, retained input, source receipt and
// target UID/RV. A later observation must prove stopping before money advances.
func (r *StageReconciler) stopStageOutcomeAccountingWork(ctx context.Context, repo *gogit.Repository, scope *tidev1.Stage, lease *stageadmission.AdmissionLease) error {
	work, err := r.stageOutcomeAccountingWork(ctx, scope)
	if err != nil {
		return err
	}
	for _, observed := range work {
		project, err := r.stageOutcomeCompletionProject(ctx, scope)
		if err != nil {
			return err
		}
		if err := lease.CheckProject(ctx, project); err != nil {
			return err
		}
		if _, err := stageadmission.ReadOutcomeExecutionInput(ctx, repo, scope); err != nil {
			return err
		}
		if _, err := r.stageOutcomeAccountingIdentity(ctx, scope); err != nil {
			return err
		}
		if err := r.fenceStageOutcomeObject(ctx, observed); err != nil {
			return err
		}
		if !observed.GetDeletionTimestamp().IsZero() {
			continue
		}
		uid, version := observed.GetUID(), observed.GetResourceVersion()
		if err := r.Delete(ctx, observed, client.Preconditions{UID: &uid, ResourceVersion: &version}, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	if len(work) != 0 {
		return errStageOutcomeExecutionActive
	}
	return nil
}
