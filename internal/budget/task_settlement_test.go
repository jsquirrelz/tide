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

	batchv1 "k8s.io/api/batch/v1"
	"k8s.io/apimachinery/pkg/types"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
)

func TestSettlementRetainsHistoricalJobAcknowledgement(t *testing.T) {
	ctx := context.Background()
	c, project, task := newTaskSettlementFixture(t)
	for attempt := 1; attempt <= 2; attempt++ {
		task.Status.Attempt = attempt
		if err := c.Status().Update(ctx, task); err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("tide-task-%s-%d", task.UID, attempt)
		job := makeJobWithCostLabel(id, string(task.UID), 250, 0)
		job.Namespace, job.UID = project.Namespace, types.UID(fmt.Sprintf("job-%d", attempt))
		job.Labels["tideproject.k8s/project-uid"] = string(project.UID)
		job.Labels["tideproject.k8s/role"] = "executor"
		job.Labels["tideproject.k8s/attempt"] = fmt.Sprint(attempt)
		job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1alpha3.GroupVersion.WithKind("Task"))}
		job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
		if err := c.Create(ctx, job); err != nil {
			t.Fatal(err)
		}
		if err := RollUpExecutorUsage(ctx, c, project, task, pkgdispatch.Usage{EstimatedCostCents: 200}, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.Delete(ctx, task); err != nil {
		t.Fatal(err)
	}
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(ctx, c, store); err != nil {
		t.Fatalf("paid historical Job blocked recovery: %v", err)
	}
	if store.TotalReserved() != 0 || project.Status.Budget.CostSpentCents != 400 {
		t.Fatalf("paid Jobs reserved again: reserved=%d spent=%d", store.TotalReserved(), project.Status.Budget.CostSpentCents)
	}
}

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

func TestJobAcknowledgementInterruptedWrite(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", persisted), func(t *testing.T) {
			ctx := context.Background()
			base, project, task := newTaskSettlementFixture(t)
			id := fmt.Sprintf("tide-task-%s-1", task.UID)
			job := makeJobWithCostLabel(id, string(task.UID), 250, 0)
			job.Namespace, job.UID = project.Namespace, "job-uid"
			job.Labels[projectUIDLabel] = string(project.UID)
			job.Labels["tideproject.k8s/role"] = "executor"
			job.Labels["tideproject.k8s/attempt"] = "1"
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1alpha3.GroupVersion.WithKind("Task"))}
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
			if err := base.Create(ctx, job); err != nil {
				t.Fatal(err)
			}
			interrupted := false
			c := interceptor.NewClient(base, interceptor.Funcs{Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*batchv1.Job); ok && !interrupted {
					interrupted = true
					if persisted {
						if err := c.Patch(ctx, obj, patch, opts...); err != nil {
							return err
						}
					}
					return fmt.Errorf("fixture lost acknowledgement response")
				}
				return c.Patch(ctx, obj, patch, opts...)
			}})
			if err := RollUpExecutorUsage(ctx, c, project, task, pkgdispatch.Usage{EstimatedCostCents: 200}, id); err == nil || !interrupted {
				t.Fatalf("write boundary not observed: %v", err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage == nil || project.Status.Budget.CostSpentCents != 200 {
				t.Fatalf("lost pending charge: %+v", project.Status.Budget)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			if job.Annotations[usageAcknowledgementAnnotation] != jobAcknowledgement(job, id) || project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents != 200 {
				t.Fatal("retry did not retain exactly one charge and Job acknowledgement")
			}
		})
	}
}

func TestJobAcknowledgementUsesWrittenSource(t *testing.T) {
	ctx := context.Background()
	base, project, task := newTaskSettlementFixture(t)
	stale := task.DeepCopy()
	id := fmt.Sprintf("tide-task-%s-1", task.UID)
	task.Status.ExecutorRolledUpUID = id
	if err := base.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	job := makeJobWithCostLabel(id, string(task.UID), 250, 0)
	job.Namespace, job.UID = project.Namespace, "job-uid"
	job.Labels[projectUIDLabel] = string(project.UID)
	job.Labels["tideproject.k8s/role"] = "executor"
	job.Labels["tideproject.k8s/attempt"] = "1"
	job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1alpha3.GroupVersion.WithKind("Task"))}
	job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
	if err := base.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	reader := interceptor.NewClient(base, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
		if v, ok := obj.(*tidev1alpha3.Task); ok {
			stale.DeepCopyInto(v)
			return nil
		}
		return c.Get(ctx, key, obj, opts...)
	}})
	if err := retainJobAcknowledgements(ctx, base, reader, project, task, "executor", id); err != nil {
		t.Fatalf("successful source write was contradicted by stale cache: %v", err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
		t.Fatal(err)
	}
	if job.Annotations[usageAcknowledgementAnnotation] != jobAcknowledgement(job, id) {
		t.Fatal("Job acknowledgement missing")
	}
}
