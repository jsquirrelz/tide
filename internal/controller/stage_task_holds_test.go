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
	. "github.com/onsi/gomega"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func assertStageTaskHoldObservation(ctx context.Context, project *tidev1.Project, parent *tidev1.Stage, task *tidev1.Task, tr *TaskReconciler) {
	observe := func(clear bool) {
		_, err := tr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ExecutionHoldsClear")).To(Equal(clear))
		Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue())
	}
	for _, test := range []struct {
		object client.Object
		hold   string
	}{{project, tidev1.ConditionBillingHalt}, {parent, tidev1.ConditionVerifyHalt}, {task, tidev1.ConditionCulled}} {
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(test.object), test.object)).To(Succeed())
		conditions := taskHoldFixtureConditions(test.object)
		original := append([]metav1.Condition(nil), (*conditions)...)
		meta.SetStatusCondition(conditions, metav1.Condition{Type: test.hold, Status: metav1.ConditionTrue, Reason: "FixtureHold", Message: "hold qualification", ObservedGeneration: test.object.GetGeneration()})
		Expect(k8sClient.Status().Update(ctx, test.object)).To(Succeed())
		observe(false)
		Expect(meta.FindStatusCondition(task.Status.Conditions, "ExecutionHoldsClear").Message).To(ContainSubstring(test.hold))
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(test.object), test.object)).To(Succeed())
		*taskHoldFixtureConditions(test.object) = original
		Expect(k8sClient.Status().Update(ctx, test.object)).To(Succeed())
		observe(true)
	}
}

func taskHoldFixtureConditions(object client.Object) *[]metav1.Condition {
	switch v := object.(type) {
	case *tidev1.Project:
		return &v.Status.Conditions
	case *tidev1.Stage:
		return &v.Status.Conditions
	case *tidev1.Task:
		return &v.Status.Conditions
	default:
		panic("unsupported hold fixture")
	}
}
