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
	"maps"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskDispatchInput(ctx context.Context, repo *gogit.Repository, task *tidev1.Task, defaults ProviderDefaults, lease *stageadmission.AdmissionLease) *stageadmission.TaskInput {
	r := &TaskReconciler{Deps: TaskReconcilerDeps{Reservations: budget.NewReservationStore(), CompletionReader: k8sClient, HelmProviderDefaults: defaults}}
	var project tidev1.Project
	key := client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.ProjectRef.Name}
	Expect(k8sClient.Get(ctx, key, &project)).To(Succeed())
	_, err := r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).To(HaveOccurred(), "the planner-only fixture budget must not fund another Task")
	Expect(err.Error()).To(ContainSubstring("Project headroom"))
	originalProjectBudget := project.Spec.Budget
	defer func() {
		Expect(k8sClient.Get(ctx, key, &project)).To(Succeed())
		project.Spec.Budget = originalProjectBudget
		Expect(k8sClient.Update(ctx, &project)).To(Succeed())
	}()
	project.Spec.Budget.AbsoluteCapCents = 10000
	project.Spec.Budget.RollingWindowCapCents = 10000
	Expect(k8sClient.Update(ctx, &project)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).NotTo(HaveOccurred())

	var parent tidev1.Stage
	Expect(k8sClient.Get(ctx, client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.StageRef.Name}, &parent)).To(Succeed())
	savedBudget := parent.Spec.Budget
	parent.Spec.Budget = &tidev1.BudgetEnvelope{AllocatedCents: 249}
	Expect(k8sClient.Update(ctx, &parent)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("executor budget has insufficient headroom"))
	parent.Spec.Budget.AllocatedCents = 250
	Expect(k8sClient.Update(ctx, &parent)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).NotTo(HaveOccurred())

	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 251)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("executor budget has insufficient headroom"))
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 0)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("counted exactly once"))
	parent.Spec.Budget = savedBudget
	Expect(k8sClient.Update(ctx, &parent)).To(Succeed())

	r.Deps.Reservations.ReserveNonExecutorForProject(&project, "planner-fixture", 10000)
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("Project headroom"))
	r.Deps.Reservations.Release("planner-fixture")
	savedProjectBudget := project.Spec.Budget
	project.Spec.Budget.AbsoluteCapCents = 1
	Expect(k8sClient.Update(ctx, &project)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).To(HaveOccurred(), "Project total cap must bind even when ancestor envelopes have headroom")
	Expect(err.Error()).To(ContainSubstring("Project headroom"))
	savedAnnotations := maps.Clone(project.Annotations)
	if project.Annotations == nil {
		project.Annotations = map[string]string{}
	}
	project.Annotations["tideproject.k8s/bypass-budget"] = "true"
	Expect(k8sClient.Update(ctx, &project)).To(Succeed())
	bypassVersion := project.ResourceVersion
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).NotTo(HaveOccurred())
	Expect(k8sClient.Get(ctx, key, &project)).To(Succeed())
	Expect(project.ResourceVersion).To(Equal(bypassVersion), "read-only validation must not consume bypass")
	parent.Spec.Budget = &tidev1.BudgetEnvelope{AllocatedCents: 249}
	Expect(k8sClient.Update(ctx, &parent)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("executor budget has insufficient headroom"))
	parent.Spec.Budget = savedBudget
	Expect(k8sClient.Update(ctx, &parent)).To(Succeed())
	project.Annotations = savedAnnotations
	project.Spec.Budget = savedProjectBudget
	Expect(k8sClient.Update(ctx, &project)).To(Succeed())
	other := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: project.Name + "-lease-other", Namespace: project.Namespace, Labels: map[string]string{"test.tideproject.k8s/schema-only": "true"}}, Spec: *project.Spec.DeepCopy()}
	Expect(k8sClient.Create(ctx, other)).To(Succeed())
	otherLease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, other, "wrong-project-fixture")
	Expect(err).NotTo(HaveOccurred())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, otherLease, 250)
	Expect(err).To(HaveOccurred(), "another Project's live Lease must not authorize this Task")
	Expect(otherLease.Release(ctx)).To(Succeed())
	Expect(k8sClient.Delete(ctx, other)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, nil, 250)
	Expect(err).To(HaveOccurred())
	stale := project.DeepCopy()
	stale.ResourceVersion = "outdated"
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, stale, lease, 250)
	Expect(err).To(HaveOccurred())
	before := project.DeepCopy()
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{Type: tidev1.ConditionBillingHalt, Status: metav1.ConditionTrue, Reason: "Fixture", Message: "hold", ObservedGeneration: project.Generation})
	Expect(k8sClient.Status().Update(ctx, &project)).To(Succeed())
	_, err = r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring(tidev1.ConditionBillingHalt))
	Expect(k8sClient.Get(ctx, key, &project)).To(Succeed())
	project.Status.Conditions = before.Status.Conditions
	Expect(k8sClient.Status().Update(ctx, &project)).To(Succeed())
	verified, err := r.verifyStageTaskDispatchInput(ctx, repo, task, &project, lease, 250)
	Expect(err).NotTo(HaveOccurred())
	return verified
}
