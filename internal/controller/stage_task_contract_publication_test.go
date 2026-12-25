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
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// expectPlanRefused reconciles scope and requires its completed plan to be held,
// unpublished, with the refusal in Ready.
func expectPlanRefused(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, refusal string) {
	GinkgoHelper()
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
	Expect(err).NotTo(HaveOccurred())
	Expect(result.RequeueAfter).To(Equal(parkedBackstop))
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), scope)).To(Succeed())
	ready := meta.FindStatusCondition(scope.Status.Conditions, "Ready")
	Expect(ready).NotTo(BeNil())
	Expect(ready.Reason).To(Equal(planRefusedReason))
	Expect(ready.Message).To(ContainSubstring(refusal))
	Expect(scope.Spec.Plan).To(BeNil())
}

// An unusable second child must hold the whole batch before publishing a plan
// or creating the otherwise usable first Task. Original planner accounting must
// still settle; acceptance validation cannot strand its stopped execution.
func assertStageTaskContractPublicationHeld(ctx context.Context, r *StageReconciler, scope *tidev1.Stage, project *tidev1.Project, fault *stageDispatchLostCreate) {
	var version string
	for attempt := range 2 {
		expectPlanRefused(ctx, r, scope, "task acceptance requires")
		if attempt > 0 {
			Expect(scope.ResourceVersion).To(Equal(version), "an unchanged refusal was written again")
		}
		version = scope.ResourceVersion
		Expect(scope.Status.PendingRevision).To(BeNil())
		Expect(scope.Status.AdmittedRevision).To(BeNil())
		Expect(scope.Status.PlannerExecution.State).To(Equal(stageExecutionCompleted))
		Expect(scope.Status.PlannerExecution.Settled).To(BeTrue())
	}
	Expect(fault.planPatches).To(BeZero())
	Expect(fault.childCreates).To(BeZero())
	var tasks tidev1.TaskList
	Expect(k8sClient.List(ctx, &tasks, client.InNamespace(scope.Namespace))).To(Succeed())
	for _, task := range tasks.Items {
		Expect(task.Spec.StageRef == nil || task.Spec.StageRef.UID != string(scope.UID)).To(BeTrue(), "batch rejection must not create any Task")
	}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(project), project)).To(Succeed())
	Expect(project.Status.Budget.CostSpentCents).To(Equal(int64(37)))
	Expect(project.Status.Budget.PendingUsage).To(BeNil())
	Expect(project.Annotations[budget.StageBypassClaimAnnotation]).To(BeEmpty())
	Expect(r.Deps.Reservations.TotalReservedForProject(project)).To(BeZero())
}
