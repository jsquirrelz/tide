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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type stageTaskCapacityRaceReader struct {
	client.Reader
	sibling string
}

func (r stageTaskCapacityRaceReader) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if err := r.Reader.Get(ctx, key, obj, opts...); err != nil {
		return err
	}
	if task, ok := obj.(*tidev1.Task); ok && string(task.UID) == r.sibling {
		task.ResourceVersion += "-changed"
	}
	return nil
}

func assertStageTaskCapacityObservation(ctx context.Context, parent *tidev1.Stage, children []*tidev1.Task, tr *TaskReconciler) {
	original := parent.Spec.Concurrency.DeepCopy()
	observe := func(task *tidev1.Task, ready bool) {
		_, err := tr.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(task)})
		Expect(err).NotTo(HaveOccurred())
		Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(task), task)).To(Succeed())
		Expect(meta.IsStatusConditionTrue(task.Status.Conditions, "ExecutorCapacityReady")).To(Equal(ready))
		Expect(meta.IsStatusConditionFalse(task.Status.Conditions, "StageReady")).To(BeTrue())
	}
	Expect(k8sClient.Get(ctx, client.ObjectKeyFromObject(parent), parent)).To(Succeed())
	parent.Spec.Concurrency = &tidev1.StageConcurrency{Executor: new(int32(1))}
	Expect(k8sClient.Update(ctx, parent)).To(Succeed())
	// The first child already has a durable Requested execution. It must not
	// count twice, and the next candidate must not pass the same single slot.
	observe(children[0], true)
	observe(children[1], false)
	tr.Deps.CompletionReader = stageTaskCapacityRaceReader{Reader: k8sClient, sibling: string(children[1].UID)}
	observe(children[0], false)
	tr.Deps.CompletionReader = k8sClient
	parent.Spec.Concurrency = original
	Expect(k8sClient.Update(ctx, parent)).To(Succeed())
	observe(children[0], true)
	observe(children[1], true)
}
