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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func stageTaskBypassReleaseFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Task) {
	t.Helper()
	ctx := context.Background()
	c, p, s := newStageTaskAdmissionFixture(t)
	s.Status.StageExecution.Reservation = &tidev1.StagePlannerReservation{Cents: 600, ReservedAt: s.Status.StageExecution.RequestedAt}
	s.Status.StageExecution.State = stageUnknownState
	s.Status.StageExecution.Settled = true
	s.Status.StageExecution.SettledCostCents = new(int64(600))
	stamp := metav1.NewTime(s.Status.StageExecution.RequestedAt.Add(time.Second))
	s.Status.StageExecution.FinishedAt = &stamp
	if err := c.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	p.Annotations = map[string]string{StageBypassClaimAnnotation: string(p.UID) + "/" + string(s.UID) + "/" + s.Status.StageExecution.ID, "tideproject.k8s/bypass-budget": "true", "preserved": "value"}
	if err := c.Update(ctx, p); err != nil {
		t.Fatal(err)
	}
	return c, p, s
}

func TestStageTaskBypassReleaseLostResponse(t *testing.T) {
	for _, after := range []bool{false, true} {
		name := "before commit"
		if after {
			name = "after commit"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := stageTaskBypassReleaseFixture(t)
			lost := errors.New("lost release response")
			fault := &stageBypassFaultClient{Client: c, after: after, failure: lost}
			if err := ReleaseStageTaskBypassClaim(ctx, c, fault, s); !errors.Is(err, lost) {
				t.Fatal("missing injected release failure", err)
			}
			fault.failure = nil
			if err := ReleaseStageTaskBypassClaim(ctx, c, fault, s); err != nil {
				t.Fatal(err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if p.Annotations[StageBypassClaimAnnotation] != "" || p.Annotations["tideproject.k8s/bypass-budget"] != "true" || p.Annotations["preserved"] != "value" {
				t.Fatal("release altered another grant or annotation")
			}
			want := 2
			if after {
				want = 1
			}
			if fault.patches != want {
				t.Fatal("retry repeated committed release")
			}
			p.Annotations[StageBypassClaimAnnotation] = "new-grant"
			if err := c.Update(ctx, p); err != nil {
				t.Fatal(err)
			}
			if err := ReleaseStageTaskBypassClaim(ctx, c, fault, s); err != nil {
				t.Fatal(err)
			}
			if fault.patches != want {
				t.Fatal("stale release touched another grant")
			}
		})
	}
}

func TestStageTaskBypassReleaseRequiresSettlement(t *testing.T) {
	for _, scenario := range []string{"unsettled", "active", "missing charge", "negative charge", "pending usage", "Stage protection", "Project protection", "changed Stage", "changed Project grant"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			c, p, s := stageTaskBypassReleaseFixture(t)
			var reader client.Reader = c
			var writer client.Writer = c
			switch scenario {
			case "unsettled", "active", "missing charge", "negative charge":
				switch scenario {
				case "unsettled":
					s.Status.StageExecution.Settled = false
				case "active":
					s.Status.StageExecution.State = stageRequestedState
				case "missing charge":
					s.Status.StageExecution.SettledCostCents = nil
				case "negative charge":
					s.Status.StageExecution.SettledCostCents = new(int64(-1))
				}
				if err := c.Status().Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "pending usage":
				p.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{}
				if err := c.Status().Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "Stage protection":
				s.Finalizers = nil
				if err := c.Update(ctx, s); err != nil {
					t.Fatal(err)
				}
			case "Project protection":
				p.Finalizers = nil
				if err := c.Update(ctx, p); err != nil {
					t.Fatal(err)
				}
			case "changed Stage":
				reads := 0
				reader = interceptor.NewClient(c, interceptor.Funcs{Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if _, ok := obj.(*tidev1.Task); ok {
						reads++
						if reads == 2 {
							s.Labels = map[string]string{"changed": "true"}
							if err := cl.Update(ctx, s); err != nil {
								return err
							}
						}
					}
					return cl.Get(ctx, key, obj, opts...)
				}})
			case "changed Project grant":
				writer = interceptor.NewClient(c, interceptor.Funcs{Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					p.Annotations[StageBypassClaimAnnotation] = "new-grant"
					if err := cl.Update(ctx, p); err != nil {
						return err
					}
					return cl.Patch(ctx, obj, patch, opts...)
				}})
			}
			if err := ReleaseStageTaskBypassClaim(ctx, reader, writer, s); err == nil {
				t.Fatal("unsafe release accepted")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
				t.Fatal(err)
			}
			if p.Annotations[StageBypassClaimAnnotation] == "" {
				t.Fatal("unsafe release cleared grant")
			}
		})
	}
}

func TestStageTaskBypassTurnoverAfterSettlement(t *testing.T) {
	for _, revoke := range []bool{false, true} {
		name := "new grant"
		if revoke {
			name = "operator revoked grant"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			c, p, old := stageTaskBypassReleaseFixture(t)
			next := old.DeepCopy()
			next.Name = "next"
			next.UID = "next"
			next.ResourceVersion = ""
			next.Status.StageExecution.ID = "next-attempt"
			next.Status.StageExecution.OwnerUID = "next"
			next.Status.StageExecution.State = stageRequestedState
			next.Status.StageExecution.Settled = false
			next.Status.StageExecution.FinishedAt = nil
			if err := c.Create(ctx, next); err != nil {
				t.Fatal(err)
			}
			a := StageTaskReservationAdmission{Reader: c, Client: c, Store: NewReservationStore(), Check: func(context.Context, *tidev1.Project, *tidev1.Task) error { return nil }}
			if revoke {
				a.Client = interceptor.NewClient(c, interceptor.Funcs{Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
					if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
						return err
					}
					var fresh tidev1.Project
					if err := cl.Get(ctx, client.ObjectKeyFromObject(p), &fresh); err != nil {
						return err
					}
					delete(fresh.Annotations, "tideproject.k8s/bypass-budget")
					return cl.Update(ctx, &fresh)
				}})
			}
			claimed, err := a.ClaimBypass(ctx, next)
			if revoke {
				if err == nil {
					t.Fatal("revoked one-shot grant was claimed")
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(p), p); err != nil {
					t.Fatal(err)
				}
				if p.Annotations[StageBypassClaimAnnotation] != "" {
					t.Fatal("turnover fabricated a new grant")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if claimed.Annotations[StageBypassClaimAnnotation] != string(p.UID)+"/next/next-attempt" || claimed.Annotations["tideproject.k8s/bypass-budget"] != "" {
				t.Fatal("settled claim prevented or corrupted next grant")
			}
		})
	}
}
