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
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A delayed Job-create response can become visible after missing-work recovery
// has already archived Unknown. Stop that original attempt without revising its
// immutable receipt, accepting output or charging the Project a second time.
func assertStageTaskLateUnknownRecovery(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project) {
	e := task.Status.StageExecution.DeepCopy()
	Expect(e.State).To(Equal(stageExecutionUnknown))
	Expect(e.JobUID).To(BeEmpty())
	Expect(e.Settled).To(BeTrue())
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	Expect(err).NotTo(HaveOccurred())
	archive, _, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, e.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	beforeCost := project.Status.Budget.CostSpentCents
	beforeUnknown := project.Status.Budget.UnknownCostDispatches
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold"})
	Expect(k8sClient.Status().Update(ctx, project)).To(Succeed())
	late := suspendedStageTaskTestJob(task)
	late.Spec.Suspend = new(false)
	Expect(k8sClient.Create(ctx, late)).To(Succeed())
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "late-unknown-", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(late, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Spec: *late.Spec.Template.Spec.DeepCopy()}
	Expect(k8sClient.Create(ctx, pod)).To(Succeed())
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)}
	for range 3 {
		_, err := r.Reconcile(ctx, req)
		Expect(err).NotTo(HaveOccurred())
	}
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(late), &batchv1.Job{}))).To(BeTrue(), "late active Job must stop after immutable Unknown settlement")
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}))).To(BeTrue(), "remaining original executor Pod must stop")
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	Expect(task.Status.StageExecution).To(Equal(e))
	again, retained, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, e.ID)
	Expect(err).NotTo(HaveOccurred())
	Expect(again).To(Equal(archive))
	Expect(retained.Execution).To(Equal(*e))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(beforeCost))
	Expect(project.Status.Budget.UnknownCostDispatches).To(Equal(beforeUnknown))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(r.Deps.Reservations.ReservedFor(e.ID)).To(BeZero())
	Expect(task.Finalizers).To(ContainElement(budget.StageTaskAccountingFinalizer))
	retainStageTaskRecoveryEvidence("late Unknown cleanup", task, project, late, pod, again)
	assertDeletedStageTaskLateUnknownRecovery(ctx, r, task, project, e.ID, again)
}

func assertDeletedStageTaskLateUnknownRecovery(ctx context.Context, r *TaskReconciler, task *tidev1.Task, project *tidev1.Project, attempt string, archive *tidev1.StageArtifactRef) {
	late := suspendedStageTaskTestJob(task)
	late.Spec.Suspend = new(false)
	Expect(k8sClient.Create(ctx, late)).To(Succeed())
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{GenerateName: "deleted-late-unknown-", Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(late, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Spec: *late.Spec.Template.Spec.DeepCopy()}
	Expect(k8sClient.Create(ctx, pod)).To(Succeed())
	Expect(k8sClient.Delete(ctx, task)).To(Succeed())
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
	beforeCost := project.Status.Budget.CostSpentCents
	for range 4 {
		_, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred(), "Task deletion must stop late work without changing its terminal UID binding or charge")
	}
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), &tidev1.Task{}))).To(BeTrue())
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(late), &batchv1.Job{}))).To(BeTrue())
	Expect(apierrors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}))).To(BeTrue())
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	Expect(err).NotTo(HaveOccurred())
	again, retained, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, attempt)
	Expect(err).NotTo(HaveOccurred())
	Expect(again).To(Equal(archive))
	Expect(retained.Execution).To(Equal(*task.Status.StageExecution))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(beforeCost))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	retainStageTaskRecoveryEvidence("deleted owner late Unknown cleanup", task, project, late, pod, again)
}
