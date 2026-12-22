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
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type outcomeTerminalPatchFault struct {
	client.Client
	after, fired bool
	failure      error
}

func (f *outcomeTerminalPatchFault) Status() client.SubResourceWriter {
	return outcomeTerminalPatchStatus{SubResourceWriter: f.Client.Status(), fault: f}
}

type outcomeTerminalPatchStatus struct {
	client.SubResourceWriter
	fault *outcomeTerminalPatchFault
}

func (w outcomeTerminalPatchStatus) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	f := w.fault
	scope, ok := obj.(*tidev1.Stage)
	if !ok || f.fired || !meta.IsStatusConditionTrue(scope.Status.Conditions, "OutcomeSettlementReady") {
		return w.SubResourceWriter.Patch(ctx, obj, patch, opts...)
	}
	f.fired = true
	if f.after {
		if err := w.SubResourceWriter.Patch(ctx, obj, patch, opts...); err != nil {
			return err
		}
	}
	return f.failure
}

func TestStageOutcomeTerminalObservationLostResponse(t *testing.T) {
	t.Parallel()
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before write", true: "after write"}[after], func(t *testing.T) {
			t.Parallel()
			r, p, s, _ := terminalSyntheticOutcome(t)
			ctx := context.Background()
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, request); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, request.NamespacedName, s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			receipt, spent := s.Status.VerificationExecution.DeepCopy(), p.Status.Budget.CostSpentCents
			fault := &outcomeTerminalPatchFault{Client: r.Client, after: after, failure: errors.New("synthetic lost terminal observation response")}
			r.Client, r.APIReader = fault, fault
			if _, err := r.Reconcile(ctx, request); !errors.Is(err, fault.failure) || !fault.fired {
				t.Fatalf("terminal observation cut was not reached: %v", err)
			}
			for range 2 {
				if _, err := r.Reconcile(ctx, request); err != nil {
					t.Fatal(err)
				}
			}
			if err := r.Get(ctx, request.NamespacedName, s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !meta.IsStatusConditionTrue(s.Status.Conditions, "OutcomeSettlementReady") || !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || p.Status.Budget.CostSpentCents != spent {
				t.Fatal("terminal retry lost observation or changed the original charge")
			}
		})
	}
}

func TestStageOutcomeSettledAttemptDoesNotReadmit(t *testing.T) {
	t.Parallel()
	for _, unknown := range []bool{false, true} {
		t.Run(map[bool]string{false: "failed", true: "unknown"}[unknown], func(t *testing.T) {
			t.Parallel()
			r, p, s, job := terminalSyntheticOutcome(t)
			ctx := context.Background()
			if unknown {
				if err := r.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
				if err := os.Remove(filepath.Join(r.WorkspaceRoot, string(p.UID), "workspace", "envelopes", s.Status.VerificationExecution.ID, "out.json")); err != nil {
					t.Fatal(err)
				}
			}
			request := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}
			if _, err := r.Reconcile(ctx, request); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, request.NamespacedName, s); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			receipt, spent := s.Status.VerificationExecution.DeepCopy(), p.Status.Budget.CostSpentCents
			admissions := 0
			r.Deps.EndpointAdmission.ReadyForDispatch = func() bool { admissions++; return false }
			for range 3 {
				result, err := r.Reconcile(ctx, request)
				if err != nil {
					t.Fatal(err)
				}
				if unknown && result.RequeueAfter != parkedBackstop {
					t.Fatalf("stopped outcome was not parked: %+v", result)
				}
				if err := r.Get(ctx, request.NamespacedName, s); err != nil {
					t.Fatal(err)
				}
			}
			if admissions != 0 {
				t.Fatalf("settled outcome re-entered endpoint admission %d times", admissions)
			}
			condition := meta.FindStatusCondition(s.Status.Conditions, "OutcomeDispatchReady")
			want := "OutcomeAttemptFailed"
			if unknown {
				want = "OutcomeAttemptUnknown"
			}
			if condition == nil || condition.Reason != want || condition.ObservedGeneration != s.Generation || meta.IsStatusConditionTrue(s.Status.Conditions, "Ready") {
				t.Fatal("settled failed or unknown attempt lacks truthful terminal observation", condition)
			}
			// A stopped outcome names its attempt and the reviewed replacement
			// as a parked hold, never a pending acceptance.
			if ready, waiting := meta.FindStatusCondition(s.Status.Conditions, "Ready"), meta.FindStatusCondition(s.Status.Conditions, stageWaitingCondition); unknown &&
				(ready == nil || ready.Reason != "StageOutcomeUnknown" || !strings.Contains(ready.Message, receipt.ID) || !strings.Contains(ready.Message, "tide rescope stage/"+s.Name) ||
					waiting == nil || waiting.Status != metav1.ConditionTrue || waiting.Reason != ready.Reason || waiting.Message != ready.Message) {
				t.Fatalf("stopped outcome published no parked hold: %+v %+v", ready, waiting)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(receipt, s.Status.VerificationExecution) || p.Status.Budget.CostSpentCents != spent || r.Deps.Reservations.TotalReservedForProject(p) != 0 {
				t.Fatal("terminal observation rewrote execution, charged twice or reserved work")
			}
		})
	}
}
