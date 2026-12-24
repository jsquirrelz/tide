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
	"strings"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apiequality "k8s.io/apimachinery/pkg/api/equality"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type nativeVerifierInventory struct {
	project  *tidev1.Project
	members  map[types.UID]bool
	names    map[string]bool
	jobs     map[types.UID]*batchv1.Job
	observed []client.Object
}

// Current native receipts already occupy verifier capacity. Authenticate live
// workers against those receipts without counting them twice. Orphan Pods and
// work after settlement hold admission until cleanup proves they have stopped.
// These bounded observations are repeated under the original Project Lease;
// they do not establish absence of future external writes or permit repair.
func verifyNativeVerifierWorkers(ctx context.Context, reader client.Reader, project *tidev1.Project) error {
	if reader == nil || project == nil || project.UID == "" || project.ResourceVersion == "" {
		return fmt.Errorf("native verifier inventory requires authoritative Project identity")
	}
	return observeNativeVerifierWorkers(ctx, reader, project, true)
}

func observeNativeVerifierWorkers(ctx context.Context, reader client.Reader, project *tidev1.Project, allowRefresh bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	inventory, err := readNativeVerifierMembers(ctx, reader, project)
	if err != nil {
		return err
	}
	if err := inventory.readJobs(ctx, reader); err != nil {
		return err
	}
	if err := inventory.readPods(ctx, reader); err != nil {
		return err
	}
	for _, object := range inventory.observed {
		var fresh client.Object
		switch worker := object.(type) {
		case *batchv1.Job:
			// Stopped work cannot become live again: TTL deletion and late
			// status writes on it never change this capacity observation.
			if isJobTerminal(worker) && worker.Status.Active == 0 {
				continue
			}
			fresh = &batchv1.Job{}
		case *corev1.Pod:
			if worker.Status.Phase == corev1.PodSucceeded || worker.Status.Phase == corev1.PodFailed {
				continue
			}
			fresh = &corev1.Pod{}
		default:
			fresh = object.DeepCopyObject().(client.Object)
		}
		if err := reader.Get(ctx, client.ObjectKeyFromObject(object), fresh); err != nil {
			return err
		}
		if fresh.GetUID() != object.GetUID() || fresh.GetResourceVersion() != object.GetResourceVersion() {
			// A worker can report progress between List and Get. Never
			// splice its new status into the old capacity observation.
			// Relist members, obligations, Jobs and Pods once under this Lease.
			if allowRefresh && workerStatusOnlyChanged(object, fresh) {
				return observeNativeVerifierWorkers(ctx, reader, project, false)
			}
			if fresh.GetUID() != object.GetUID() {
				return fmt.Errorf("native verifier inventory changed during observation: %T", object)
			}
			return stageadmission.ObservationChanged(fmt.Sprintf("native verifier inventory changed during observation: %T", object))
		}
	}
	return ctx.Err()
}

func workerStatusOnlyChanged(observed, current client.Object) bool {
	if observed.GetUID() == "" || current.GetUID() != observed.GetUID() || current.GetResourceVersion() == "" ||
		current.GetResourceVersion() == observed.GetResourceVersion() || !current.GetDeletionTimestamp().IsZero() {
		return false
	}
	expected := observed.DeepCopyObject().(client.Object)
	expected.SetResourceVersion(current.GetResourceVersion())
	expected.SetManagedFields(current.GetManagedFields())
	switch worker := expected.(type) {
	case *batchv1.Job:
		worker.Status = current.(*batchv1.Job).Status
	case *corev1.Pod:
		worker.Status = current.(*corev1.Pod).Status
	default:
		return false
	}
	return apiequality.Semantic.DeepEqual(expected, current)
}

func readNativeVerifierMembers(ctx context.Context, reader client.Reader, project *tidev1.Project) (*nativeVerifierInventory, error) {
	members, err := stageadmission.ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return nil, err
	}
	out := &nativeVerifierInventory{project: members.Project, members: make(map[types.UID]bool), names: make(map[string]bool), jobs: make(map[types.UID]*batchv1.Job), observed: []client.Object{members.Project}}
	for i := range members.Stages {
		scope := &members.Stages[i]
		out.members[scope.UID] = true
		out.observed = append(out.observed, scope)
		if e := scope.Status.VerificationExecution; e != nil {
			out.names[e.JobName] = true
		}
	}
	for i := range members.Tasks {
		task := &members.Tasks[i]
		out.members[task.UID] = true
		out.observed = append(out.observed, task)
		if e := task.Status.StageCheckExecution; e != nil {
			out.names[e.JobName] = true
		}
	}
	delete(out.names, "")
	return out, nil
}
func (v *nativeVerifierInventory) matchesJob(job *batchv1.Job) bool {
	if v.names[job.Name] {
		return true
	}
	verifier := job.Labels["tideproject.k8s/role"] == "verifier" || strings.HasPrefix(job.Name, "tide-stage-outcome-") || strings.HasPrefix(job.Name, "tide-stage-check-")
	owner := metav1.GetControllerOf(job)
	member := owner != nil && v.members[owner.UID]
	return verifier && (member || job.Labels["tideproject.k8s/project-uid"] == string(v.project.UID))
}
func (v *nativeVerifierInventory) readJobs(ctx context.Context, reader client.Reader) error {
	var jobs batchv1.JobList
	// Mutable labels cannot hide work controlled by an original Project member.
	if err := reader.List(ctx, &jobs, client.InNamespace(v.project.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if jobs.ResourceVersion == "" || jobs.Continue != "" || len(jobs.Items) > 4096 {
		return fmt.Errorf("native verifier Job inventory is incomplete or exceeds bound")
	}
	for i := range jobs.Items {
		j := &jobs.Items[i]
		if !v.matchesJob(j) {
			continue
		}
		if j.UID == "" || j.ResourceVersion == "" || j.Namespace != v.project.Namespace || v.jobs[j.UID] != nil {
			return fmt.Errorf("native verifier Job inventory has ambiguous identity")
		}
		v.jobs[j.UID] = j
		v.observed = append(v.observed, j)
		if isJobTerminal(j) && j.Status.Active == 0 {
			continue
		}
		obligations, err := budget.OutstandingObligations(ctx, reader, []batchv1.Job{*j})
		if err != nil {
			return err
		}
		if len(obligations) != 1 || obligations[0].ProjectUID != string(v.project.UID) {
			return fmt.Errorf("native verifier worker lacks its current protected obligation")
		}
	}
	return nil
}
func (v *nativeVerifierInventory) readPods(ctx context.Context, reader client.Reader) error {
	var pods corev1.PodList
	if err := reader.List(ctx, &pods, client.InNamespace(v.project.Namespace), client.Limit(4097)); err != nil {
		return err
	}
	if pods.ResourceVersion == "" || pods.Continue != "" || len(pods.Items) > 4096 {
		return fmt.Errorf("native verifier Pod inventory is incomplete or exceeds bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		owner := metav1.GetControllerOf(pod)
		var job *batchv1.Job
		if owner != nil {
			job = v.jobs[owner.UID]
		}
		belongs := pod.Labels["tideproject.k8s/project-uid"] == string(v.project.UID) && pod.Labels["tideproject.k8s/role"] == "verifier"
		retained := owner != nil && v.names[owner.Name]
		if job == nil && !belongs && !retained {
			continue
		}
		if pod.UID == "" || pod.ResourceVersion == "" || pod.Namespace != v.project.Namespace {
			return fmt.Errorf("native verifier Pod inventory has ambiguous identity")
		}
		v.observed = append(v.observed, pod)
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		if err := checkNativeVerifierPodJob(pod, owner, job); err != nil {
			return err
		}
	}
	return nil
}
func checkNativeVerifierPodJob(pod *corev1.Pod, owner *metav1.OwnerReference, job *batchv1.Job) error {
	if job == nil || owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != stageAccountingJobKind || owner.Name != job.Name || isJobTerminal(job) {
		return fmt.Errorf("native verifier Pod retains orphaned or terminal Job work")
	}
	for _, key := range []string{"controller-uid", "batch.kubernetes.io/controller-uid"} {
		if value := pod.Labels[key]; value != "" && value != string(job.UID) {
			return fmt.Errorf("native verifier Pod conflicts with its observed Job UID")
		}
	}
	return nil
}
