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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	coordinationv1 "k8s.io/api/coordination/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStagePlannerRecoveryRetriesLeaseContention(t *testing.T) {
	t.Parallel()
	r, _, project, scope, _ := configuredOutcomePreparation(t)
	ctx := context.Background()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, project, "task-settlement")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = lease.Release(ctx) }()
	before := scope.DeepCopy()
	req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
	for range 3 {
		result, err := r.Reconcile(ctx, req)
		if err != nil || result.RequeueAfter <= 0 || result.RequeueAfter > time.Second {
			t.Fatalf("expected bounded contention retry without failure backoff; result=%+v error=%v", result, err)
		}
	}
	if err := r.Get(ctx, req.NamespacedName, scope); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(before.Status, scope.Status) || r.Deps.Reservations.TotalReserved() != 0 {
		t.Fatal("contending parent changed native evidence or reserved new work")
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
	if scope.Status.VerificationExecution == nil || !meta.IsStatusConditionTrue(scope.Status.Conditions, "OutcomeIntentReady") || meta.IsStatusConditionTrue(scope.Status.Conditions, "Ready") {
		t.Fatal("released Lease did not allow independent outcome preparation without false acceptance", scope.Status.Conditions)
	}
}

type stageContentionReadFailure struct {
	client.Reader
	cause error
}

func (r stageContentionReadFailure) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	if _, ok := obj.(*coordinationv1.Lease); ok {
		return r.cause
	}
	return r.Reader.Get(ctx, key, obj, opts...)
}

func TestStagePlannerRecoveryPreservesJoinedContentionFailure(t *testing.T) {
	t.Parallel()
	r, _, _, scope, _ := configuredOutcomePreparation(t)
	failure := errors.New("retained cleanup read failed")
	r.APIReader = stageContentionReadFailure{Reader: r.APIReader, cause: errors.Join(stageadmission.ErrAdmissionLeaseBusy, failure)}
	result, err := r.Reconcile(context.Background(), ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
	if !errors.Is(err, failure) || result.RequeueAfter != 0 {
		t.Fatalf("joined recovery failure was hidden as contention; result=%+v error=%v", result, err)
	}
	var current tidev1.Stage
	if err := r.Get(context.Background(), client.ObjectKeyFromObject(scope), &current); err != nil {
		t.Fatal(err)
	}
	if current.Status.VerificationExecution != nil || r.Deps.Reservations.TotalReserved() != 0 {
		t.Fatal("failed recovery created new outcome authority")
	}
}
