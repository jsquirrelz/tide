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
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/jsquirrelz/tide/internal/budget"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestStageControllerReportsUnsealedParent(t *testing.T) {
	t.Parallel()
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

// Observe both status transports, including intermediate writes whose final
// values cancel out. This wrapper is used only by isolated test reconcilers.
type heldConditionClient struct {
	client.Client
	writes []heldConditionWrite
}

type heldConditionWrite struct {
	Method        string
	Before, After client.Object
}

func (c *heldConditionClient) Status() client.SubResourceWriter {
	return heldConditionStatus{SubResourceWriter: c.Client.Status(), owner: c}
}

type heldConditionStatus struct {
	client.SubResourceWriter
	owner *heldConditionClient
}

func (w heldConditionStatus) observe(ctx context.Context, method string, obj client.Object, write func() error) error {
	switch obj.(type) {
	case *tidev1.Stage, *tidev1.Task:
	default:
		return write()
	}
	before := obj.DeepCopyObject().(client.Object)
	if err := w.owner.Get(ctx, client.ObjectKeyFromObject(obj), before); err != nil {
		return err
	}
	err := write()
	after := obj.DeepCopyObject().(client.Object)
	if readErr := w.owner.Get(ctx, client.ObjectKeyFromObject(obj), after); readErr != nil {
		return readErr
	}
	w.owner.writes = append(w.owner.writes, heldConditionWrite{Method: method, Before: before, After: after})
	return err
}

func (w heldConditionStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	return w.observe(ctx, "Update", obj, func() error { return w.SubResourceWriter.Update(ctx, obj, opts...) })
}

func (w heldConditionStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	return w.observe(ctx, "Patch", obj, func() error { return w.SubResourceWriter.Patch(ctx, obj, patch, opts...) })
}

func TestStageHeldConditionChurn(t *testing.T) {
	t.Parallel()
	for _, recovery := range []bool{false, true} {
		t.Run(map[bool]string{false: "public admission and outcome", true: "recovery first"}[recovery], func(t *testing.T) {
			t.Parallel()
			r, _, _, scope, _ := configuredOutcomePreparation(t)
			ctx := context.Background()
			// Remove the fixture planner receipt only in the no-recovery case.
			// Project root membership remains sealed; no native acceptance is forged.
			if !recovery {
				scope.Status.PlannerExecution = nil
				if err := r.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			r.OutcomeDispatchEnabled = false
			observed := &heldConditionClient{Client: r.Client}
			r.Client = observed
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
			for range 3 {
				if _, err := r.Reconcile(ctx, req); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
				t.Fatal(err)
			}
			if meta.FindStatusCondition(scope.Status.Conditions, "OutcomeIntentReady") == nil || meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
				t.Fatal("full route omitted explicit held outcome")
			}
			before := scope.DeepCopy()
			observed.writes = nil
			for range 3 {
				if _, err := r.Reconcile(ctx, req); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
				t.Fatal(err)
			}
			for _, write := range observed.writes {
				t.Logf("status %s UID=%s generation=%d RV=%s -> %s conditions=%+v -> %+v", write.Method, write.Before.GetUID(), write.Before.GetGeneration(), write.Before.GetResourceVersion(), write.After.GetResourceVersion(), write.Before.(*tidev1.Stage).Status.Conditions, write.After.(*tidev1.Stage).Status.Conditions)
				if recovery && !reflect.DeepEqual(write.Before.(*tidev1.Stage).Status.Conditions, write.After.(*tidev1.Stage).Status.Conditions) {
					t.Fatal("recovery-first path changed held conditions")
				}
			}
			if recovery {
				return
			} // Historical receipt-store writes are outside condition-owner scope.
			if len(observed.writes) != 0 || !reflect.DeepEqual(before.Status, scope.Status) || before.ResourceVersion != scope.ResourceVersion {
				t.Fatalf("unchanged held Stage churned: %d status writes, RV %s -> %s", len(observed.writes), before.ResourceVersion, scope.ResourceVersion)
			}
		})
	}
	t.Run("outcome substantive hold and contention", func(t *testing.T) {
		t.Parallel()
		r, _, project, scope, _ := configuredOutcomePreparation(t)
		ctx := context.Background()
		scope.Status.PlannerExecution = nil
		if err := r.Status().Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		r.Deps.ReserveEstimateCents = 0 // Genuine admission configuration hold; no acceptance fixture is changed.
		observed := &heldConditionClient{Client: r.Client}
		r.Client = observed
		req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
			t.Fatal(err)
		}
		hold := meta.FindStatusCondition(scope.Status.Conditions, "OutcomeIntentReady")
		if hold == nil || hold.Reason != "OutcomeIntentHeld" || hold.Message == stageadmission.ErrAdmissionLeaseBusy.Error() {
			t.Fatal("substantive outcome hold was not reached")
		}
		before := scope.DeepCopy()
		observed.writes = nil
		lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "held-outcome-competitor")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = lease.Release(ctx) }()
		for range 3 {
			if _, err := r.Reconcile(ctx, req); err != nil {
				t.Fatal(err)
			}
		}
		if err := lease.Release(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := r.Reconcile(ctx, req); err != nil {
			t.Fatal(err)
		}
		if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
			t.Fatal(err)
		}
		if len(observed.writes) != 0 || !reflect.DeepEqual(before.Status, scope.Status) || before.ResourceVersion != scope.ResourceVersion {
			t.Fatalf("unchanged outcome hold/BUSY/hold churned: %d status writes", len(observed.writes))
		}
	})
	t.Run("outcome joined contention failure", func(t *testing.T) {
		t.Parallel()
		r, _, _, scope, _ := configuredOutcomePreparation(t)
		ctx := context.Background()
		scope.Status.PlannerExecution = nil
		if err := r.Status().Update(ctx, scope); err != nil {
			t.Fatal(err)
		}
		failure := errors.New("independent outcome Lease read failure")
		r.APIReader = stageContentionReadFailure{Reader: r.APIReader, cause: errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure)}
		result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
		if !errors.Is(err, failure) || result.RequeueAfter != 0 {
			t.Fatalf("joined outcome admission failure was hidden: result=%+v error=%v", result, err)
		}
	})
}
