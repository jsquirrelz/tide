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
	"fmt"
	"testing"

	tide "github.com/jsquirrelz/tide/api/v1alpha3"
	dispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestReduceSettlementEveryWriteBoundary(t *testing.T) {
	for boundary := 1; boundary <= 6; boundary++ {
		for _, persisted := range []bool{false, true} {
			t.Run(fmt.Sprintf("write=%d/persisted=%v", boundary, persisted), func(t *testing.T) {
				ctx := context.Background()
				base, project, task := newTaskSettlementFixture(t)
				writes := 0
				c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
					writes++
					if writes == boundary {
						if persisted {
							if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
								return err
							}
						}
						return fmt.Errorf("fixture interrupted write %d", boundary)
					}
					return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
				}})
				usage := dispatch.Usage{EstimatedCostCents: 10, InputTokens: 8, OutputTokens: 2, CostUnknown: true}
				if err := RollUpReduceUsage(ctx, c, project, task, usage); err == nil || writes != boundary {
					t.Fatalf("write not exercised: writes=%d err=%v", writes, err)
				}
				if err := FinishPendingUsage(ctx, base, base, project); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					if err := RollUpReduceUsage(ctx, base, project, task, usage); err != nil {
						t.Fatal(err)
					}
				}
				if b := project.Status.Budget; b.PendingUsage != nil || b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 || task.Status.LoopStatus.CostCents != 10 || task.Status.ReduceRolledUpUID != ReduceDispatchID(task) {
					t.Fatalf("lost or duplicated aggregate: budget=%+v task=%+v", b, task.Status)
				}
				// A merge executor's own charge is independent of the paid panel.
				id := fmt.Sprintf("tide-task-%s-%d", task.UID, task.Status.Attempt)
				for range 2 {
					if err := RollUpExecutorUsage(ctx, base, project, task, dispatch.Usage{EstimatedCostCents: 20}, id); err != nil {
						t.Fatal(err)
					}
				}
				if project.Status.Budget.CostSpentCents != 30 || task.Status.LoopStatus.CostCents != 30 {
					t.Fatal("aggregate charge conflated with executor usage")
				}
			})
		}
	}
}

func TestLegacyReduceSettlementRequiresReconciliation(t *testing.T) {
	for _, strategy := range []string{"judge", "filter", "tournament"} {
		t.Run(strategy, func(t *testing.T) {
			ctx := context.Background()
			base, project, task := newTaskSettlementFixture(t)
			task.Spec.Tidepool = &tide.TidepoolSpec{Reduce: &tide.ReduceSpec{Strategy: strategy}}
			if err := base.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			task.Status.TidepoolWinnerSettledUID = fmt.Sprintf("%s-%d", task.UID, task.Status.Attempt)
			if err := base.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			var err error
			if strategy == "judge" {
				err = RollUpExecutorUsage(ctx, base, project, task, dispatch.Usage{EstimatedCostCents: 10}, fmt.Sprintf("tide-task-%s-%d", task.UID, task.Status.Attempt))
			} else {
				err = RollUpReduceUsage(ctx, base, project, task, dispatch.Usage{EstimatedCostCents: 10})
			}
			if !errors.Is(err, ErrLegacyReduceSettlement) {
				t.Fatalf("ambiguous historical charge accepted: %v", err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.CostSpentCents != 0 || project.Status.Budget.PendingUsage != nil {
				t.Fatal("invented a historical charge")
			}
		})
	}
}

func TestReduceSettlementRejectsEarlierAttempt(t *testing.T) {
	ctx := context.Background()
	base, project, task := newTaskSettlementFixture(t)
	old := task.DeepCopy()
	if err := RollUpReduceUsage(ctx, base, project, task, dispatch.Usage{EstimatedCostCents: 10}); err != nil {
		t.Fatal(err)
	}
	task.Status.Attempt++
	if err := base.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := RollUpReduceUsage(ctx, base, project, old, dispatch.Usage{EstimatedCostCents: 10}); err == nil {
		t.Fatal("old attempt was accepted")
	}
	if err := RollUpReduceUsage(ctx, base, project, task, dispatch.Usage{EstimatedCostCents: 20}); err != nil {
		t.Fatal(err)
	}
	if b := project.Status.Budget; b.CostSpentCents != 30 || task.Status.LoopStatus.CostCents != 30 || task.Status.ReduceRolledUpUID != ReduceDispatchID(task) {
		t.Fatalf("incorrect attempt settlement: budget=%+v task=%+v", b, task.Status)
	}
}
