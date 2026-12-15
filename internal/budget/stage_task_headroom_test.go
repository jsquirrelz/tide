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
	"math"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageTaskReservedHeadroom(t *testing.T) {
	for _, scenario := range []string{"durable only", "memory duplicate", "larger memory", "sibling", "bypass", "bypass overflow", "recovering", "stale Task", "stale Project", "deleted Project", "scan failure", "changed during scan", "durable sibling", "pending usage", "settled", "missing receipt", "running", "terminal", "changed Task during scan", "Task protection"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := newStageTaskAdmissionFixture(t)
			store := NewReservationStore()
			admission := StageTaskReservationAdmission{Reader: c, Client: c, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			var err error
			s, err = admission.Reserve(ctx, s, 600)
			if err != nil {
				t.Fatal(err)
			}
			store.Release(s.Status.StageExecution.ID)
			wantError := scenario != "durable only" && scenario != "memory duplicate" && scenario != "bypass" && scenario != "running"
			switch scenario {
			case "durable sibling":
				other := s.DeepCopy()
				other.Name = "other"
				other.UID = "other-uid"
				other.ResourceVersion = ""
				other.Status.StageExecution.ID = "other-execution"
				other.Status.StageExecution.OwnerUID = string(other.UID)
				other.Status.StageExecution.Reservation.Cents = 400
				if err := c.Create(ctx, other); err != nil {
					t.Fatal(err)
				}
			case "running", "terminal":
				if scenario == "running" {
					s.Status.StageExecution.State = "Running"
				} else {
					s.Status.StageExecution.State = "Unknown"
				}
				if err := c.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "Task protection":
				s.Finalizers = nil
				if err := c.Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "pending usage":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
				if err := c.Status().Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "settled", "missing receipt":
				if scenario == "settled" {
					s.Status.StageExecution.Settled = true
				} else {
					s.Status.StageExecution.Reservation = nil
				}
				if err := c.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "memory duplicate":
				store.ReserveForProject(p, s.Status.StageExecution.ID, 600)
			case "larger memory":
				store.ReserveForProject(p, s.Status.StageExecution.ID, 1000)
			case "sibling", "bypass", "bypass overflow":
				cents := int64(400)
				if scenario == "bypass overflow" {
					cents = math.MaxInt64
				}
				store.ReserveForProject(p, "other", cents)
				if scenario != "sibling" {
					p.Annotations = map[string]string{"tideproject.k8s/bypass-budget": "true"}
					if err := c.Update(ctx, p); err != nil {
						t.Fatal(err)
					}
				}
			case "recovering":
				admission.Store = NewRecoveringReservationStore()
			case "stale Task":
				s.ResourceVersion = "stale"
			case "stale Project":
				p.ResourceVersion = "stale"
			case "deleted Project":
				if err := c.Delete(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "scan failure":
				admission.Reader = interceptor.NewClient(c, interceptor.Funcs{List: func(context.Context, client.WithWatch, client.ObjectList, ...client.ListOption) error {
					return context.DeadlineExceeded
				}})
			case "changed during scan", "changed Task during scan":
				changed := false
				admission.Reader = interceptor.NewClient(c, interceptor.Funcs{List: func(ctx context.Context, cl client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
					if !changed {
						changed = true
						var fresh client.Object = p.DeepCopy()
						if scenario == "changed Task during scan" {
							fresh = s.DeepCopy()
						}
						fresh.SetAnnotations(map[string]string{"fixture": "changed"})
						if err := cl.Update(ctx, fresh); err != nil {
							return err
						}
					}
					return cl.List(ctx, list, opts...)
				}})
			}
			err = admission.CheckReservedHeadroom(ctx, s, p)
			if (err != nil) != wantError {
				t.Fatalf("headroom error=%v, want error=%v", err, wantError)
			}
		})
	}
}
