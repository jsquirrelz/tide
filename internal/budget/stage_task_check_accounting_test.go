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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageTaskCheckSettlementEveryWriteBoundary(t *testing.T) {
	for boundary := 1; boundary <= 6; boundary++ {
		for _, persisted := range []bool{false, true} {
			for _, unknown := range []bool{false, true} {
				t.Run(fmt.Sprintf("boundary=%d/persisted=%v/unknown=%v", boundary, persisted, unknown), func(t *testing.T) {
					ctx := context.Background()
					base, project, task, id := stageTaskIndependentCheckFixture(t)
					executor := task.Status.StageExecution.DeepCopy()
					writes := 0
					c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						writes++
						if writes == boundary {
							if persisted {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("interrupted check accounting write")
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					}})
					usage := pkgdispatch.Usage{InputTokens: 3, OutputTokens: 2, EstimatedCostCents: 13, CostUnknown: unknown}
					if err := RollUpTaskVerifierUsage(ctx, c, project, task, usage, id); err == nil || writes != boundary {
						t.Fatalf("write boundary not exercised: writes=%d error=%v", writes, err)
					}
					if err := FinishPendingUsage(ctx, base, base, project); err != nil {
						t.Fatal(err)
					}
					for range 3 {
						if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
							t.Fatal(err)
						}
						if err := RollUpTaskVerifierUsage(ctx, base, project, task, usage, id); err != nil {
							t.Fatal(err)
						}
					}
					charge, unknownCount := int64(13), int64(0)
					if unknown {
						charge, unknownCount = 100, 1
					}
					check, b := task.Status.StageCheckExecution, project.Status.Budget
					if b.PendingUsage != nil || b.CostSpentCents != 37+charge || b.TokensSpent != 5 || b.UnknownCostDispatches != unknownCount || task.Status.LoopStatus.CostCents != 37+charge || !check.Settled || check.SettledCostCents == nil || *check.SettledCostCents != charge {
						t.Fatalf("check accounting lost or duplicated: %+v", b)
					}
					if !reflect.DeepEqual(executor, task.Status.StageExecution) || task.Status.VerifierRolledUpUID != "" {
						t.Fatal("check settlement rewrote another lane's ledger")
					}
					store := NewRecoveringReservationStore()
					if err := RederiveReservations(ctx, base, store); err != nil || store.TotalReserved() != 0 {
						t.Fatal("settled check reserved after recovery", err)
					}
				})
			}
		}
	}
}

func stageTaskCheckJob(task *tidev1.Task) *batchv1.Job {
	e := task.Status.StageCheckExecution
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, Namespace: task.Namespace, UID: "independent-check-job", Labels: map[string]string{projectUIDLabel: task.Spec.ProjectRef.UID, taskUIDLabel: string(task.UID), reservedCostLabel: "100", "tideproject.k8s/attempt": "1", "tideproject.k8s/role": "verifier"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}}}
}

func TestStageTaskCheckReservationRecovery(t *testing.T) {
	for _, state := range []string{stageRequestedState, "Running", stageCompletedState, stageUnknownState} {
		for _, withJob := range []bool{false, true} {
			t.Run(fmt.Sprintf("state=%s/Job=%v", state, withJob), func(t *testing.T) {
				ctx := context.Background()
				base, project, task, id := stageTaskIndependentCheckFixture(t)
				e := task.Status.StageCheckExecution
				e.State = state
				if state == stageRequestedState {
					e.JobUID = ""
				}
				if state == stageRequestedState || state == "Running" {
					e.FinishedAt, e.Output = nil, nil
				}
				if err := base.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
				if withJob {
					job := stageTaskCheckJob(task)
					if state == stageRequestedState || state == "Running" {
						job.Status.Conditions = nil
					}
					if err := base.Create(ctx, job); err != nil {
						t.Fatal(err)
					}
				}
				store := NewRecoveringReservationStore()
				for range 2 {
					if err := RederiveReservations(ctx, base, store); err != nil || store.TotalReservedForProject(project) != 100 || !store.nonExecutor[id] {
						t.Fatal("independent check lost, doubled or entered the executor envelope", err)
					}
				}
			})
		}
	}
}

func TestStageTaskCheckAccountingHoldsAmbiguousExecutor(t *testing.T) {
	for _, fault := range []string{"executor ID", "executor Job", "executor input", "executor charge", "unsettled executor", "failed executor", "parent", "reused Job", "request before executor completion"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, task, id := stageTaskIndependentCheckFixture(t)
			e, check := task.Status.StageExecution, task.Status.StageCheckExecution
			switch fault {
			case "executor ID":
				check.ExecutorID = "replacement"
			case "executor Job":
				check.ExecutorJobUID = "replacement"
			case "executor input":
				check.ExecutorInput.SHA256 = "replacement"
			case "executor charge":
				e.SettledCostCents = nil
			case "unsettled executor":
				e.Settled = false
			case "failed executor":
				e.State = stageFailedState
			case "parent":
				check.Parent.Revision++
			case "reused Job":
				check.JobUID = e.JobUID
			case "request before executor completion":
				check.RequestedAt = e.RequestedAt
			}
			if err := base.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := RollUpTaskVerifierUsage(ctx, base, project, task, pkgdispatch.Usage{EstimatedCostCents: 13}, id); err == nil {
				t.Fatal("ambiguous independent check charged the Project")
			}
			store := NewRecoveringReservationStore()
			store.Reserve("prior", 7)
			if err := RederiveReservations(ctx, base, store); err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
				t.Fatal("ambiguous check opened reservation recovery", err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents != 37 {
				t.Fatal("ambiguous check mutated Project accounting")
			}
		})
	}
}

func TestStageTaskCheckRetainedJobAcknowledgement(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", persisted), func(t *testing.T) {
			ctx := context.Background()
			base, project, task, id := stageTaskIndependentCheckFixture(t)
			job := stageTaskCheckJob(task)
			if err := base.Create(ctx, job); err != nil {
				t.Fatal(err)
			}
			writes := 0
			c := interceptor.NewClient(base, interceptor.Funcs{Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*batchv1.Job); !ok {
					return cl.Patch(ctx, obj, patch, opts...)
				}
				writes++
				if persisted {
					if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
						return err
					}
				}
				return fmt.Errorf("lost check Job acknowledgement response")
			}})
			usage := pkgdispatch.Usage{EstimatedCostCents: 13}
			if err := RollUpTaskVerifierUsage(ctx, c, project, task, usage, id); err == nil || writes != 1 {
				t.Fatal("Job acknowledgement interruption not exercised", err, writes)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			if err := RollUpTaskVerifierUsage(ctx, base, project, task, usage, id); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			if job.Annotations[usageAcknowledgementAnnotation] != jobAcknowledgement(job, id) || project.Status.Budget.CostSpentCents != 50 || project.Status.Budget.PendingUsage != nil {
				t.Fatal("lost or duplicated the retained check charge")
			}
			// Model source TTL cleanup after its separate immutable archive has
			// authorized finalizer removal. This qualifies Job recovery only.
			task.Finalizers = nil
			if err := base.Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := base.Delete(ctx, task); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			if err := RederiveReservations(ctx, base, store); err != nil || store.TotalReserved() != 0 {
				t.Fatal("retained check acknowledgement failed after source TTL", err)
			}
		})
	}
}

func TestStageTaskCheckPendingRecoveryHoldsConflictingEvidence(t *testing.T) {
	for _, fault := range []string{"missing check", "changed executor", "wrong lane", "conflicting charge"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, task, id := stageTaskIndependentCheckFixture(t)
			writes := 0
			c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
					return err
				}
				writes++
				if writes == 2 {
					return fmt.Errorf("lost committed Project charge response")
				}
				return nil
			}})
			if err := RollUpTaskVerifierUsage(ctx, c, project, task, pkgdispatch.Usage{EstimatedCostCents: 13}, id); err == nil || writes != 2 {
				t.Fatal("pending check transaction not exercised", err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage == nil {
				t.Fatal("Project charge did not retain its pending acknowledgement")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing check":
				task.Status.StageCheckExecution = nil
			case "changed executor":
				task.Status.StageExecution.JobUID = "replacement"
			case "wrong lane":
				project.Status.Budget.PendingUsage.Lane = "executor"
			case "conflicting charge":
				task.Status.StageCheckExecution.Settled = true
				task.Status.StageCheckExecution.SettledCostCents = new(int64(14))
			}
			if err := base.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if err := base.Status().Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err == nil {
				t.Fatal("conflicting pending check was acknowledged")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage == nil || project.Status.Budget.CostSpentCents != 50 || task.Status.LoopStatus.CostCents != 37 {
				t.Fatal("conflict rewrote or cleared the retained charge")
			}
		})
	}
}
