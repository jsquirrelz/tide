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
	"testing"
	"time"

	. "github.com/onsi/gomega"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

// stubDispatcher satisfies dispatch.Dispatcher so the reconciler's Dispatcher
// field is non-nil, enabling the Phase 2 dispatch seam.
type stubDispatcher struct{}

func (s *stubDispatcher) Run(_ context.Context, in pkgdispatch.EnvelopeIn) (pkgdispatch.EnvelopeOut, error) {
	return pkgdispatch.EnvelopeOut{TaskUID: in.TaskUID}, nil
}

var _ dispatch.Dispatcher = (*stubDispatcher)(nil)

// waitForCacheSync waits for the mgrClient cache to reflect an object by name.
// This is required when tests write via k8sClient (direct) but reconcilers
// read via mgrClient (cached), since there is a brief sync delay.
func waitForCacheSync(name, namespace string, obj client.Object) {
	key := types.NamespacedName{Name: name, Namespace: namespace}
	Eventually(func() error {
		return mgrClient.Get(context.Background(), key, obj)
	}, 5*time.Second, 50*time.Millisecond).Should(Succeed(),
		"timed out waiting for cache to sync object %s/%s", namespace, name)
}

// A Task without a Stage reference belongs to the removed hierarchy. One stored
// before the upgrade is refused once, never dispatched, and not rewritten.
func TestTaskReconcilerRefusesTaskWithoutStageRef(t *testing.T) {
	scheme := fakeSchemeWithAll(t)
	legacy := &tideprojectv1alpha3.Task{
		ObjectMeta: metav1.ObjectMeta{Name: "legacy", Namespace: "ns"},
		Spec:       tideprojectv1alpha3.TaskSpec{PlanRef: "plan", PromptPath: "envelopes/legacy.json", FilesTouched: []string{"src/main.go"}},
	}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(legacy).WithStatusSubresource(&tideprojectv1alpha3.Task{}).Build()
	r := &TaskReconciler{Client: c, Scheme: scheme, StageTaskDispatchEnabled: true, Deps: TaskReconcilerDeps{Reservations: budget.NewReservationStore()}}
	key := client.ObjectKeyFromObject(legacy)
	var version string
	for range 2 {
		result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: key})
		if err != nil || result != (ctrl.Result{}) {
			t.Fatalf("legacy Task reconcile = %+v, %v", result, err)
		}
		var got tideprojectv1alpha3.Task
		if err := c.Get(context.Background(), key, &got); err != nil {
			t.Fatal(err)
		}
		ready := meta.FindStatusCondition(got.Status.Conditions, tideprojectv1alpha3.ConditionReady)
		if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != tideprojectv1alpha3.ReasonLegacyTopologyUnsupported || ready.ObservedGeneration != got.Generation {
			t.Fatalf("legacy Task Ready = %+v", ready)
		}
		if got.Status.Phase != "" || got.Status.StageExecution != nil || len(got.Finalizers) != 0 {
			t.Fatalf("legacy Task gained execution state: %+v", got.Status)
		}
		if version != "" && got.ResourceVersion != version {
			t.Fatal("an unchanged refusal rewrote status")
		}
		version = got.ResourceVersion
	}
	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil || len(jobs.Items) != 0 {
		t.Fatalf("legacy Task created Jobs: %d, %v", len(jobs.Items), err)
	}
}

// fakeSchemeWithAll returns a runtime.Scheme with TIDE types + k8s batch/core registered.
func fakeSchemeWithAll(t *testing.T) *runtime.Scheme {
	t.Helper()
	s := runtime.NewScheme()
	if err := tideprojectv1alpha3.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme: %v", err)
	}
	if err := batchv1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme batchv1: %v", err)
	}
	if err := corev1.AddToScheme(s); err != nil {
		t.Fatalf("AddToScheme corev1: %v", err)
	}
	return s
}
