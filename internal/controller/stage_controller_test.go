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
	"slices"
	"testing"

	"github.com/jsquirrelz/tide/internal/budget"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStageControllerReportsUnsealedParent(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "test", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	ref := tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}
	child := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "root", Namespace: project.Namespace, UID: "root-uid", Generation: 1}, Spec: tidev1.StageSpec{ProjectRef: ref, ParentRef: ref}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(child).WithObjects(project, child).Build()
	r := &StageReconciler{Client: c, APIReader: c, Scheme: scheme}
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(child)}
	if _, err := r.Reconcile(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), req.NamespacedName, child); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(child.Finalizers, budget.StageAccountingFinalizer) {
		t.Fatal("Stage lacks accounting deletion protection")
	}
	condition := meta.FindStatusCondition(child.Status.Conditions, "ContainingAdmissionReady")
	if condition == nil || condition.Status != metav1.ConditionFalse {
		t.Fatalf("unsealed Stage lacks explicit hold: %+v", child.Status)
	}
}
