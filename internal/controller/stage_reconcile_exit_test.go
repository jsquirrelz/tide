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
	"fmt"
	"testing"
	"time"

	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/types"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestReconcileExitPollsDeclaredOutcomesWithoutError(t *testing.T) {
	busy := stageadmission.ErrAdmissionLeaseBusy
	failure := errors.New("release failed")
	held := fmt.Errorf("%w: Project has VerifyHalt", stageadmission.ErrExecutionHeld)
	exhausted := fmt.Errorf("%w: original duration cannot contain worker and Job grace", errStageTaskCheckWindowExhausted)
	for _, tc := range []struct {
		name  string
		in    ctrl.Result
		err   error
		want  ctrl.Result
		fails bool
	}{
		{"bare contention", ctrl.Result{RequeueAfter: 30 * time.Second}, busy, ctrl.Result{RequeueAfter: time.Second}, false},
		{"wrapped contention", ctrl.Result{}, fmt.Errorf("repair planner: %w", busy), ctrl.Result{RequeueAfter: time.Second}, false},
		{"contention joined alone", ctrl.Result{RequeueAfter: 30 * time.Second}, errors.Join(busy, nil), ctrl.Result{RequeueAfter: time.Second}, false},
		{"declared hold", ctrl.Result{RequeueAfter: time.Second}, held, ctrl.Result{RequeueAfter: 30 * time.Second}, false},
		{"verification halt", ctrl.Result{}, errProjectVerificationHeld, ctrl.Result{RequeueAfter: 30 * time.Second}, false},
		{"executor capacity", ctrl.Result{RequeueAfter: time.Second}, fmt.Errorf("dispatch: %w", podjob.ErrExecutorCapacityFull), ctrl.Result{RequeueAfter: 10 * time.Second}, false},
		// The Task check path returns capacity through the Lease session and
		// the condition-write join, each a single-cause wrap.
		{"verifier capacity", ctrl.Result{RequeueAfter: time.Second}, errors.Join(prerequisiteOutcome(errors.Join(fmt.Errorf("project %w", stageadmission.ErrVerifierCapacityFull), nil, nil)), nil), ctrl.Result{RequeueAfter: 5 * time.Second}, false},
		{"parked window", ctrl.Result{}, exhausted, ctrl.Result{RequeueAfter: parkedBackstop}, false},
		// An optimistic read race keeps its text and polls one fresh read later.
		{"observation race", ctrl.Result{RequeueAfter: 30 * time.Second}, fmt.Errorf("observe Task acceptance: %w", stageadmission.ErrNativeReferencesChanged), ctrl.Result{RequeueAfter: time.Second}, false},
		{"observation race joined with a failure", ctrl.Result{}, errors.Join(stageadmission.ErrInventoryVersionChanged, failure), ctrl.Result{}, true},
		// controller-runtime ignores a result returned with an error and warns;
		// a failure requeues only through the error backoff.
		{"contention joined with a failure", ctrl.Result{RequeueAfter: time.Second}, errors.Join(busy, failure), ctrl.Result{}, true},
		{"other failure", ctrl.Result{}, failure, ctrl.Result{}, true},
		{"failure with a poll", ctrl.Result{RequeueAfter: 30 * time.Second}, failure, ctrl.Result{}, true},
		{"success", ctrl.Result{RequeueAfter: 30 * time.Second}, nil, ctrl.Result{RequeueAfter: 30 * time.Second}, false},
		{"lookalike text", ctrl.Result{}, errors.New(busy.Error()), ctrl.Result{}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := reconcileExit(tc.in, tc.err)
			if (err != nil) != tc.fails || got != tc.want {
				t.Fatalf("got %+v, %v", got, err)
			}
		})
	}
}

func TestReconcilersRetryLeaseContentionWithoutErrorBackoff(t *testing.T) {
	// Contention and an optimistic read race both reach the exit as one cause.
	for hold, cause := range map[string]error{"contention": stageadmission.ErrAdmissionLeaseBusy, "observation race": stageadmission.ErrInventoryVersionChanged} {
		base := fake.NewClientBuilder().WithScheme(fakeSchemeWithAll(t)).Build()
		scheme := base.Scheme()
		held := interceptor.NewClient(base.(client.WithWatch), interceptor.Funcs{
			Get: func(context.Context, client.WithWatch, client.ObjectKey, client.Object, ...client.GetOption) error {
				return fmt.Errorf("read: %w", cause)
			},
		})
		req := ctrl.Request{NamespacedName: types.NamespacedName{Namespace: "ns", Name: "contended"}}
		stage := &StageReconciler{Client: held, APIReader: held, Scheme: scheme}
		task := &TaskReconciler{Client: held, Scheme: scheme, Deps: TaskReconcilerDeps{Reservations: budget.NewReservationStore()}}
		for name, reconcile := range map[string]func(context.Context, ctrl.Request) (ctrl.Result, error){"stage": stage.Reconcile, "task": task.Reconcile} {
			result, err := reconcile(context.Background(), req)
			if err != nil || result.RequeueAfter != time.Second {
				t.Fatalf("%s reconciler returned %+v, %v for %s", name, result, err, hold)
			}
		}
	}
}
