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
	"encoding/json"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskJobSpecification(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, input *stageadmission.TaskInput, pvc string, job *batchv1.Job) {
	Expect(r.checkStageTaskJobSpec(ctx, task, project, input, pvc, job)).To(Succeed())
	Expect(k8sClient.Create(ctx, job)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
	})
	Expect(r.checkStageTaskJobSpec(ctx, task, project, input, pvc, job)).To(Succeed())
	before, err := json.Marshal(job)
	Expect(err).NotTo(HaveOccurred())
	for _, scenario := range []string{"image", "command", "environment", "mount", "volume", "service account", "privilege", "host network", "Pod labels", "Job labels", "owner", "checkout", "unsuspended", "selector"} {
		changed := job.DeepCopy()
		switch scenario {
		case "image":
			changed.Spec.Template.Spec.Containers[0].Image = "changed:test"
		case "command":
			changed.Spec.Template.Spec.Containers[0].Command = []string{"changed"}
		case "environment":
			changed.Spec.Template.Spec.Containers[0].Env = append(changed.Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "UNEXPECTED", Value: "changed"})
		case "mount":
			changed.Spec.Template.Spec.Containers[0].VolumeMounts[0].SubPath = "other/workspace"
		case "volume":
			changed.Spec.Template.Spec.Volumes = append(changed.Spec.Template.Spec.Volumes, corev1.Volume{Name: "unexpected", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}})
		case "service account":
			changed.Spec.Template.Spec.ServiceAccountName = "other"
		case "privilege":
			changed.Spec.Template.Spec.HostPID = true
		case "host network":
			changed.Spec.Template.Spec.HostNetwork = true
		case "Pod labels":
			changed.Spec.Template.Labels["unexpected"] = "changed"
		case "Job labels":
			changed.Labels["unexpected"] = "changed"
		case "owner":
			changed.OwnerReferences[0].UID = "replaced"
		case "checkout":
			for i := range changed.Spec.Template.Spec.InitContainers {
				if changed.Spec.Template.Spec.InitContainers[i].Name == "worktree-checkout" {
					changed.Spec.Template.Spec.InitContainers[i].Args = []string{"--mode=push"}
				}
			}
		case "unsuspended":
			changed.Spec.Suspend = new(false)
		case "selector":
			changed.Spec.Selector.MatchLabels["batch.kubernetes.io/controller-uid"] = "replaced"
		}
		Expect(r.checkStageTaskJobSpec(ctx, task, project, input, pvc, changed)).NotTo(Succeed(), scenario)
	}
	after, err := json.Marshal(job)
	Expect(err).NotTo(HaveOccurred())
	Expect(string(after)).To(Equal(string(before)), "validation must preserve the observed Job")
	bound := task.DeepCopy()
	bound.Status.StageExecution.JobUID = string(job.UID)
	bound.Status.StageExecution.State = stageExecutionRunning
	bound.Status.StageExecution.DispatchStartedAt = &bound.Status.StageExecution.Reservation.ReservedAt
	Expect(r.checkStageTaskJobSpec(ctx, bound, project, input, pvc, job)).To(Succeed())
	bound.Status.StageExecution.JobUID = "replacement"
	Expect(r.checkStageTaskJobSpec(ctx, bound, project, input, pvc, job)).NotTo(Succeed())
	// Release the suspended fixture before later accounting observations.
	Expect(k8sClient.Delete(ctx, job, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
}
