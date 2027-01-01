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

// Package podreceipt preserves termination evidence on the original Stage Job.
// The Job remains the accounting anchor. The archive grants no dispatch authority.
package podreceipt

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jsquirrelz/tide/internal/budget"
)

const Key = "tideproject.k8s/worker-receipt-v1"
const maxReceipt = 64 << 10
const roleLabel = "tideproject.k8s/role"

type archive struct {
	Acknowledgement string     `json:"acknowledgement"`
	Pod             corev1.Pod `json:"pod"`
}

// Keep termination records, not the Pod spec, env, arbitrary annotations or logs.
func terminations(in []corev1.ContainerStatus) []corev1.ContainerStatus {
	out := make([]corev1.ContainerStatus, 0, len(in))
	for i := range in {
		c := &in[i]
		out = append(out, corev1.ContainerStatus{Name: c.Name, Image: c.Image, ImageID: c.ImageID, RestartCount: c.RestartCount,
			State: corev1.ContainerState{Terminated: c.State.Terminated}, LastTerminationState: corev1.ContainerState{Terminated: c.LastTerminationState.Terminated}})
	}
	return out
}

func encode(job *batchv1.Job, p *corev1.Pod) (string, error) {
	a := archive{Acknowledgement: job.Annotations["tideproject.k8s/usage-acknowledgement"], Pod: corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: p.Name, Namespace: p.Namespace, UID: p.UID, CreationTimestamp: p.CreationTimestamp,
			OwnerReferences: []metav1.OwnerReference{*metav1.GetControllerOf(p)}},
		Status: corev1.PodStatus{Phase: p.Status.Phase, Reason: p.Status.Reason, StartTime: p.Status.StartTime,
			InitContainerStatuses: terminations(p.Status.InitContainerStatuses), ContainerStatuses: terminations(p.Status.ContainerStatuses)},
	}}
	raw, err := json.Marshal(a)
	if err != nil || len(raw) > maxReceipt {
		return "", fmt.Errorf("invalid or oversized worker receipt")
	}
	return fmt.Sprintf("%x:%s", sha256.Sum256(raw), raw), nil
}

// Read validates the original Job binding, canonical payload and digest.
// Absence means the live Pod reader remains authoritative.
func Read(job *batchv1.Job) (*corev1.Pod, error) {
	raw, ok := job.Annotations[Key]
	if !ok {
		return nil, nil
	}
	bad := fmt.Errorf("invalid archived worker receipt")
	_, payload, found := strings.Cut(raw, ":")
	if !found || len(payload) > maxReceipt || !budget.AcknowledgedStageJob(job) {
		return nil, bad
	}
	var a archive
	if json.Unmarshal([]byte(payload), &a) != nil || !belongs(job, &a.Pod) {
		return nil, bad
	}
	expected, err := encode(job, &a.Pod)
	if err != nil || raw != expected {
		return nil, bad
	}
	return &a.Pod, nil
}

func belongs(j *batchv1.Job, p *corev1.Pod) bool {
	ref := metav1.GetControllerOf(p)
	return ref != nil && ref.APIVersion == "batch/v1" && ref.Kind == "Job" && ref.UID == j.UID && ref.Name == j.Name &&
		p.Name != "" && p.UID != "" && p.Namespace == j.Namespace &&
		(p.Status.Phase == corev1.PodSucceeded || p.Status.Phase == corev1.PodFailed)
}
