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

package budget

import (
	"context"
	"errors"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func newStageTaskAdmissionFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Task) {
	t.Helper()
	ctx := context.Background()
	c, p, s := newStageTaskSettlementFixture(t)
	if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
		t.Fatal(err)
	}
	p.Finalizers = []string{ProjectAccountingFinalizer}
	p.Spec.Budget.AbsoluteCapCents = 1000
	if err := c.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	s.Status.StageExecution.State = stageRequestedState
	s.Status.StageExecution.Reservation = nil
	s.Status.StageExecution.FinishedAt = nil
	if err := c.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	return c, p, s
}

func TestStageTaskReservationAdmission(t *testing.T) {
	for _, scenario := range []string{"admit", "small sibling", "durable sibling", "memory reservation", "unscoped reservation", "hold", "Project protection", "Stage protection", "recovery", "bypass"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := newStageTaskAdmissionFixture(t)
			store := NewReservationStore()
			wantError := scenario != "admit" && scenario != "small sibling" && scenario != "bypass"
			check := func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }
			switch scenario {
			case "durable sibling":
				other := s.DeepCopy()
				other.Name = "other"
				other.UID = "other-uid"
				other.ResourceVersion = ""
				other.Status.StageExecution.ID = "other-execution"
				other.Status.StageExecution.OwnerUID = "other-uid"
				other.Status.StageExecution.Reservation = &tidev1.StagePlannerReservation{Cents: 500, ReservedAt: other.Status.StageExecution.RequestedAt}
				if err := c.Create(ctx, other); err != nil {
					t.Fatal(err)
				}
			case "small sibling":
				store.ReserveForProject(p, "other", 150)
			case "memory reservation":
				store.ReserveForProject(p, "other", 500)
			case "unscoped reservation":
				store.Reserve("other", 500)
			case "hold":
				check = func(context.Context, *tidev1.Project, *tidev1.Task) error { return errors.New("held") }
			case "Project protection":
				p.Finalizers = nil
				if err := c.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "Stage protection":
				s.Finalizers = nil
				if err := c.Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "recovery":
				store = NewRecoveringReservationStore()
			case "bypass":
				store.ReserveForProject(p, "other", 500)
				p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
				if err := c.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			}
			admission := StageTaskReservationAdmission{Reader: c, Client: c, Store: store, Check: check}
			got, err := admission.Reserve(ctx, s, 600)
			if wantError {
				if err == nil {
					t.Fatal("unsafe reservation admitted")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			// The worker may spend what others leave. A bypass lifts the limit, and a
			// retry keeps the first one.
			wantLimit := map[string]int64{"admit": p.Spec.Budget.AbsoluteCapCents, "small sibling": p.Spec.Budget.AbsoluteCapCents - 150}[scenario]
			expectLimit := func() {
				t.Helper()
				if limit := got.Status.StageExecution.Reservation.LimitCents; (limit == nil) != (wantLimit == 0) || limit != nil && *limit != wantLimit {
					t.Fatal("spending limit", limit, wantLimit)
				}
			}
			expectLimit()
			if got.Status.StageExecution.Reservation.Cents != 600 || store.ReservedFor("execution-id") != 600 || store.nonExecutor["execution-id"] {
				t.Fatal("reservation missing or excluded from executor spend")
			}
			stamp := got.Status.StageExecution.Reservation.ReservedAt
			// A retry recovers the original receipt, including after process-local loss.
			store.Release("execution-id")
			got, err = admission.Reserve(ctx, s, 900)
			if err != nil || got.Status.StageExecution.Reservation.Cents != 600 || !got.Status.StageExecution.Reservation.ReservedAt.Equal(&stamp) || store.ReservedFor("execution-id") != 600 {
				t.Fatal("retry replaced or double-counted receipt", err)
			}
			expectLimit()
		})
	}
}

func TestStageTaskReservationAdmissionLostResponse(t *testing.T) {
	for _, after := range []bool{false, true} {
		t.Run(map[bool]string{false: "before commit", true: "after commit"}[after], func(t *testing.T) {
			ctx := context.Background()
			c, p, s := newStageTaskAdmissionFixture(t)
			store := NewReservationStore()
			lost := errors.New("reservation response lost")
			admission := StageTaskReservationAdmission{Reader: c, Client: &lostStageReservationClient{Client: c, after: after, failure: lost}, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			if _, err := admission.Reserve(ctx, s, 600); !errors.Is(err, lost) {
				t.Fatal("lost response not exercised", err)
			}
			admission.Client = c
			if after {
				other := s.DeepCopy()
				other.Name = "other"
				other.UID = "other-uid"
				other.ResourceVersion = ""
				other.Status.StageExecution.ID = "other-execution"
				other.Status.StageExecution.OwnerUID = "other-uid"
				if err := c.Create(ctx, other); err != nil {
					t.Fatal(err)
				}
				if _, err := admission.Reserve(ctx, other, 500); err == nil {
					t.Fatal("lost response released durable headroom")
				}
			}
			got, err := admission.Reserve(ctx, s, 600)
			if err != nil || got.Status.StageExecution.Reservation.Cents != 600 || store.TotalReservedForProject(p) != 600 {
				t.Fatal("reservation recovery failed", err)
			}
		})
	}
}
