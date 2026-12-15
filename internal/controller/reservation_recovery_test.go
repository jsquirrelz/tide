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

	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	"github.com/jsquirrelz/tide/internal/budget"
)

func TestReconcileWaitsForReservationRecovery(t *testing.T) {
	for _, tc := range []struct {
		name string
		make func(client.Client, *budget.ReservationStore) reconcile.Reconciler
	}{
		{"task", func(c client.Client, s *budget.ReservationStore) reconcile.Reconciler {
			return &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{Reservations: s}}
		}},
		{"plan", func(c client.Client, s *budget.ReservationStore) reconcile.Reconciler {
			return &PlanReconciler{Client: c, Deps: PlannerReconcilerDeps{Reservations: s}}
		}},
		{"phase", func(c client.Client, s *budget.ReservationStore) reconcile.Reconciler {
			return &PhaseReconciler{Client: c, Deps: PlannerReconcilerDeps{Reservations: s}}
		}},
		{"milestone", func(c client.Client, s *budget.ReservationStore) reconcile.Reconciler {
			return &MilestoneReconciler{Client: c, Deps: PlannerReconcilerDeps{Reservations: s}}
		}},
		{"project", func(c client.Client, s *budget.ReservationStore) reconcile.Reconciler {
			return &ProjectReconciler{Client: c, Deps: PlannerReconcilerDeps{Reservations: s}}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := fake.NewClientBuilder().WithScheme(fakeSchemeWithAll(t)).Build()
			gets := 0
			c := interceptor.NewClient(base, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				gets++
				return c.Get(ctx, key, obj, opts...)
			}})
			store := budget.NewRecoveringReservationStore()
			r := tc.make(c, store)
			request := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "default", Name: "held"}}
			result, err := r.Reconcile(context.Background(), request)
			if err != nil || result.RequeueAfter <= 0 || gets != 0 {
				t.Errorf("controller ran during recovery: result=%+v gets=%d err=%v", result, gets, err)
			}
			if err := budget.RederiveReservations(context.Background(), base, store); err != nil {
				t.Fatal(err)
			}
			gets = 0
			result, err = r.Reconcile(context.Background(), request)
			if err != nil || result.RequeueAfter != 0 || gets != 1 || !store.RecoveryReady() {
				t.Errorf("successful recovery did not release the controller: result=%+v gets=%d err=%v", result, gets, err)
			}
		})
	}
}
