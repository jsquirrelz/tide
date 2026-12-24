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

package podjob

import (
	"context"
	"errors"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A Job owns one executor slot throughout suspension, deletion and active work.
// Its nonterminal Pods retain that same slot after Job deletion or TTL cleanup.
// Do not collapse different Job incarnations that happen to reuse one name.
type executorSlot struct {
	namespace, name string
	uid             types.UID
}

const executorSlotOwnerKind = "Job"

func (a *EndpointAdmission) executorOccupiedSlots(ctx context.Context, jobs []batchv1.Job) (int, error) {
	occupied := make(map[executorSlot]bool, len(jobs))
	for i := range jobs {
		job := &jobs[i]
		if !isJobTerminal(job) || job.Status.Active > 0 {
			occupied[executorSlot{job.Namespace, job.Name, job.UID}] = true
		}
	}
	var pods corev1.PodList
	opts := []client.ListOption{client.MatchingLabels{"tideproject.k8s/role": "executor"}, client.Limit(4097)}
	if a.WatchNamespace != "" {
		opts = append(opts, client.InNamespace(a.WatchNamespace))
	}
	if err := a.Reader.List(ctx, &pods, opts...); err != nil {
		return 0, err
	}
	if len(pods.Items) > 4096 || pods.Continue != "" {
		return 0, errors.New("executor capacity Pod scan exceeded bound")
	}
	for i := range pods.Items {
		pod := &pods.Items[i]
		if pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed {
			continue
		}
		owner := metav1.GetControllerOf(pod)
		if owner == nil || owner.APIVersion != batchv1.SchemeGroupVersion.String() || owner.Kind != executorSlotOwnerKind || owner.Name == "" || owner.UID == "" {
			return 0, errors.New("executor capacity Pod lacks original Job identity")
		}
		if err := checkExecutorPodSlot(pod, owner, jobs); err != nil {
			return 0, err
		}
		occupied[executorSlot{pod.Namespace, owner.Name, owner.UID}] = true
	}
	return len(occupied), nil
}

func checkExecutorPodSlot(pod *corev1.Pod, owner *metav1.OwnerReference, jobs []batchv1.Job) error {
	for _, key := range []string{"batch.kubernetes.io/controller-uid", "controller-uid"} {
		if value := pod.Labels[key]; value != "" && value != string(owner.UID) {
			return errors.New("executor capacity Pod has conflicting Job UID labels")
		}
	}
	for i := range jobs {
		job := &jobs[i]
		if job.Namespace == pod.Namespace && job.UID == owner.UID && job.Name != owner.Name {
			return errors.New("executor capacity Pod has conflicting Job owner name")
		}
	}
	return nil
}
