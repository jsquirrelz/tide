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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskOutputStoppedAPI(ctx context.Context, task *tidev1.Task, job *batchv1.Job) {
	r := &TaskReconciler{Deps: TaskReconcilerDeps{CompletionReader: k8sClient}}
	Expect(r.checkStageTaskOutputStopped(ctx, task)).NotTo(Succeed())
	finished := metav1.Now()
	job.Status.StartTime = task.Status.StageExecution.DispatchStartedAt.DeepCopy()
	job.Status.CompletionTime = &finished
	job.Status.Succeeded = 1
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuccessCriteriaMet, Status: corev1.ConditionTrue, LastTransitionTime: finished}, {Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: finished}}
	Expect(k8sClient.Status().Update(ctx, job)).To(Succeed())
	Expect(r.checkStageTaskOutputStopped(ctx, task)).To(Succeed())
	assertStageTaskRuntimeOutputAPI(ctx, task)
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "remaining-task-", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Spec: *job.Spec.Template.Spec.DeepCopy()}
	Expect(k8sClient.Create(ctx, pod)).To(Succeed())
	DeferCleanup(func() {
		Expect(client.IgnoreNotFound(k8sClient.Delete(context.Background(), pod))).To(Succeed())
	})
	Expect(r.checkStageTaskOutputStopped(ctx, task)).NotTo(Succeed())
	Expect(k8sClient.Delete(ctx, job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground))).To(Succeed())
	Expect(r.checkStageTaskOutputStopped(ctx, task)).NotTo(Succeed(), "missing Job must not hide its remaining Pod")
	Expect(k8sClient.Delete(ctx, pod)).To(Succeed())
	Expect(r.checkStageTaskOutputStopped(ctx, task)).To(Succeed())
}
