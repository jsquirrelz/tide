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
	"encoding/json"
	"fmt"
	"math"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func newStageSettlementFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	project := makeProject("stage-settlement")
	project.UID = "project-uid"
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	source := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: project.Namespace, UID: "stage-uid", Finalizers: []string{StageAccountingFinalizer}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: "execution-id", OwnerUID: "stage-uid", State: "Unknown", RequestedAt: metav1.NewTime(time.Unix(1000, 0)), FinishedAt: &metav1.Time{Time: time.Unix(1002, 0)}, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}}}
	base := newTallyFakeClient(t, project, source)
	if err := base.Get(context.Background(), client.ObjectKeyFromObject(source), source); err != nil {
		t.Fatal(err)
	}
	return base, project, source
}

func TestStageSettlementEveryWriteBoundary(t *testing.T) {
	for boundary := 1; boundary <= 6; boundary++ {
		for _, persisted := range []bool{false, true} {
			t.Run(fmt.Sprintf("boundary=%d/persisted=%v", boundary, persisted), func(t *testing.T) {
				ctx := context.Background()
				base, project, source := newStageSettlementFixture(t)
				writes := 0
				c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					writes++
					if writes == boundary {
						if persisted {
							if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
								return err
							}
						}
						return fmt.Errorf("interrupted write")
					}
					return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
				}})
				usage := pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, CostUnknown: true}
				if err := RollUpPlannerUsage(ctx, c, project, source, usage, "execution-id"); err == nil || writes != boundary {
					t.Fatalf("boundary not exercised: writes=%d err=%v", writes, err)
				}
				if err := FinishPendingUsage(ctx, base, base, project); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
						t.Fatal(err)
					}
					if err := RollUpPlannerUsage(ctx, base, project, source, usage, "execution-id"); err != nil {
						t.Fatal(err)
					}
				}
				b := project.Status.Budget
				if b.PendingUsage != nil || b.CostSpentCents != 250 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 || !source.Status.PlannerExecution.Settled {
					t.Fatalf("lost or duplicated settlement: %+v", b)
				}
				assertPlannerChargedCost(t, source, 250)
				store := NewRecoveringReservationStore()
				if err := RederiveReservations(ctx, base, store); err != nil {
					t.Fatal(err)
				}
				if store.TotalReserved() != 0 {
					t.Fatal("settled receipt reserved again")
				}
			})
		}
	}
}

func assertPlannerChargedCost(t *testing.T, source *tidev1.Stage, expected int64) {
	t.Helper()
	raw, err := json.Marshal(source.Status.PlannerExecution)
	if err != nil {
		t.Fatal(err)
	}
	var receipt map[string]json.RawMessage
	if err := json.Unmarshal(raw, &receipt); err != nil {
		t.Fatal(err)
	}
	var actual int64
	if receipt["settledCostCents"] == nil || json.Unmarshal(receipt["settledCostCents"], &actual) != nil || actual != expected {
		t.Fatal("planner acknowledgement lost the exact original charge")
	}
}

func TestStagePlannerSettlementRetainsPricedAndZeroCharges(t *testing.T) {
	for _, cost := range []int64{0, 37} {
		t.Run(fmt.Sprint(cost), func(t *testing.T) {
			ctx := context.Background()
			base, project, source := newStageSettlementFixture(t)
			source.Status.PlannerExecution.State = "Failed"
			if err := base.Status().Update(ctx, source); err != nil {
				t.Fatal(err)
			}
			usage := pkgdispatch.Usage{EstimatedCostCents: cost}
			if err := RollUpPlannerUsage(ctx, base, project, source, usage, "execution-id"); err != nil {
				t.Fatal(err)
			}
			assertPlannerChargedCost(t, source, cost)
			usage.EstimatedCostCents = 999
			if err := RollUpPlannerUsage(ctx, base, project, source, usage, "execution-id"); err != nil {
				t.Fatal(err)
			}
			assertPlannerChargedCost(t, source, cost)
			if project.Status.Budget.CostSpentCents != cost {
				t.Fatal("retry changed original planner charge")
			}
		})
	}
}

func TestStagePlannerPendingRecoveryHoldsMissingHistoricalCharge(t *testing.T) {
	ctx := context.Background()
	base, project, source := newStageSettlementFixture(t)
	project.Status.Budget.CostSpentCents = 250
	project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{SourceKind: "Stage", SourceName: source.Name, SourceUID: string(source.UID), DispatchID: source.Status.PlannerExecution.ID}
	if err := base.Status().Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	if err := FinishPendingUsage(ctx, base, base, project); err == nil {
		t.Fatal("historical missing planner charge was acknowledged as known zero")
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if source.Status.PlannerExecution.Settled || project.Status.Budget.PendingUsage == nil || project.Status.Budget.CostSpentCents != 250 {
		t.Fatal("historical charge gap advanced or cleared its original transaction")
	}
}

func TestStageSettlementRejectsInvalidInputs(t *testing.T) {
	for _, fault := range []string{"project", "dispatch", "unreserved", "unprotected", "active", "negative", "token overflow", "cost overflow"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, source := newStageSettlementFixture(t)
			usage := pkgdispatch.Usage{EstimatedCostCents: 10}
			id := "execution-id"
			switch fault {
			case "project":
				source.Spec.ProjectRef.UID = "wrong"
			case "dispatch":
				id = "wrong"
			case "unreserved":
				source.Status.PlannerExecution.Reservation = nil
			case "unprotected":
				source.Finalizers = nil
			case "active":
				source.Status.PlannerExecution.State = "Running"
			case "negative":
				usage.EstimatedCostCents = -1
			case "token overflow":
				usage.InputTokens = math.MaxInt64
				usage.OutputTokens = 1
			case "cost overflow":
				project.Status.Budget.CostSpentCents = math.MaxInt64
			}
			spec, finalizers := source.Spec, source.Finalizers
			if err := base.Status().Update(ctx, source); err != nil {
				t.Fatal(err)
			}
			source.Spec, source.Finalizers = spec, finalizers
			if err := base.Update(ctx, source); err != nil {
				t.Fatal(err)
			}
			if err := base.Status().Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			before := project.Status.Budget.CostSpentCents
			if err := RollUpPlannerUsage(ctx, base, project, source, usage, id); err == nil {
				t.Fatal("unsafe settlement accepted")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents != before {
				t.Fatal("invalid settlement changed Project accounting")
			}
		})
	}
}
