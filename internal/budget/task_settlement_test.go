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
	"fmt"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func newTaskSettlementFixture(t *testing.T) (client.WithWatch, *tidev1alpha3.Project, *tidev1alpha3.Task) {
	t.Helper()
	project := makeProject("task-settlement-project")
	project.UID = "task-settlement-project-uid"
	task := &tidev1alpha3.Task{ObjectMeta: metav1.ObjectMeta{Name: "source", Namespace: project.Namespace, UID: "source-uid"},
		Status: tidev1alpha3.TaskStatus{Attempt: 1, Phase: tidev1alpha3.LevelPhaseRunning}}
	base := newTallyFakeClient(t, project, task)
	if err := base.Get(context.Background(), client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	return base, project, task
}

func TestTaskSettlementEveryWriteBoundary(t *testing.T) {
	for _, lane := range []string{"executor", "verifier"} {
		for boundary := 1; boundary <= 6; boundary++ {
			for _, persisted := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/boundary=%d/persisted=%v", lane, boundary, persisted), func(t *testing.T) {
					ctx := context.Background()
					base, project, source := newTaskSettlementFixture(t)
					writes := 0
					c := interceptor.NewClient(base, interceptor.Funcs{
						SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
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
						},
					})
					_, _, id, err := settlementSource(source, lane)
					if err != nil {
						t.Fatal(err)
					}
					usage := pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2, EstimatedCostCents: 10, CostUnknown: true}
					if err := rollUpSourceUsage(ctx, c, project, source, usage, id, lane); err == nil || writes != boundary {
						t.Fatalf("boundary not exercised: writes=%d err=%v", writes, err)
					}
					// Restart recovery has no envelope: the pending record must
					// contain everything needed for the source cost acknowledgement.
					if err := FinishPendingUsage(ctx, base, base, project); err != nil {
						t.Fatal(err)
					}
					for range 3 {
						if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
							t.Fatal(err)
						}
						if err := rollUpSourceUsage(ctx, base, project, source, usage, id, lane); err != nil {
							t.Fatal(err)
						}
					}
					b := project.Status.Budget
					_, marker, _, _ := settlementSource(source, lane)
					if b.PendingUsage != nil || b.CostSpentCents != 10 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 || source.Status.LoopStatus.CostCents != 10 || *marker != id {
						t.Fatalf("interruption lost or duplicated cost: budget=%+v source=%+v", b, source.Status)
					}
				})
			}
		}
	}
}

func TestTaskSettlementLanesAndAttempts(t *testing.T) {
	ctx := context.Background()
	base, project, source := newTaskSettlementFixture(t)
	old := source.DeepCopy()
	for attempt := 1; attempt <= 2; attempt++ {
		patch := client.MergeFrom(source.DeepCopy())
		source.Status.Attempt = attempt
		if err := base.Status().Patch(ctx, source, patch); err != nil {
			t.Fatal(err)
		}
		for _, lane := range []string{"executor", "verifier"} {
			_, _, id, err := settlementSource(source, lane)
			if err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := rollUpSourceUsage(ctx, base, project, source, pkgdispatch.Usage{EstimatedCostCents: 10}, id, lane); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	for _, lane := range []string{"executor", "verifier"} {
		_, _, id, _ := settlementSource(old, lane)
		if err := rollUpSourceUsage(ctx, base, project, old, pkgdispatch.Usage{EstimatedCostCents: 10}, id, lane); err == nil {
			t.Fatal("earlier attempt accepted after both lane markers advanced")
		}
	}
	if project.Status.Budget.CostSpentCents != 40 || source.Status.LoopStatus.CostCents != 40 {
		t.Fatalf("two lanes and two attempts must settle four times: project=%d task=%d", project.Status.Budget.CostSpentCents, source.Status.LoopStatus.CostCents)
	}
}

func TestTaskSettlementRejectsCachedLeafAfterClear(t *testing.T) {
	ctx := context.Background()
	base, project, source := newTaskSettlementFixture(t)
	stale := source.DeepCopy()
	id := "tide-task-source-uid-1"
	usage := pkgdispatch.Usage{EstimatedCostCents: 10}
	if err := RollUpExecutorUsage(ctx, base, project, source, usage, id); err != nil {
		t.Fatal(err)
	}
	c := interceptor.NewClient(base, interceptor.Funcs{
		Get: func(ctx context.Context, cl client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if v, ok := obj.(*tidev1alpha3.Task); ok {
				stale.DeepCopyInto(v)
				return nil
			}
			return cl.Get(ctx, key, obj, opts...)
		},
	})
	if err := RollUpExecutorUsage(ctx, c, project, stale, usage, id); err == nil {
		t.Fatal("stale leaf snapshot accepted after pending clear")
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.CostSpentCents != 10 || source.Status.LoopStatus.CostCents != 10 {
		t.Fatal("stale cache changed durable cost")
	}
}
