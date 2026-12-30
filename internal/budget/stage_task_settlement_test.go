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
	"os"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// Decode the proposed wire receipt so the pre-schema reproducer executes rather
// than failing compilation. The old API drops it and rejects the verifier lane.
func stageTaskIndependentCheckFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Task, string) {
	t.Helper()
	ctx := context.Background()
	base, project, task := newStageTaskSettlementFixture(t)
	e := task.Status.StageExecution
	e.State, e.JobUID = stageCompletedState, "executor-original-job"
	e.ID = "tide-stage-task-" + strings.Repeat("f", 40)
	e.JobName, e.Attempt = e.ID, 1
	e.Input = tidev1.StageArtifactRef{Path: "task-input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(task.UID)}
	if err := base.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	if err := RollUpExecutorUsage(ctx, base, project, task, pkgdispatch.Usage{EstimatedCostCents: 37}, e.ID); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(task)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	id := "tide-stage-check-" + strings.Repeat("a", 40)
	wire["status"].(map[string]any)["stageCheckExecution"] = map[string]any{
		"executorID": e.ID, "executorJobUID": e.JobUID,
		"executorInput": map[string]any{"path": "task-input.json", "commit": strings.Repeat("b", 40), "sha256": strings.Repeat("c", 64), "sourceUID": string(task.UID)},
		"id":            id, "jobName": id, "jobUID": "independent-check-job", "ownerUID": string(task.UID),
		"parent": task.Spec.StageRef, "attempt": 1, "state": "Completed",
		"output":      map[string]any{"path": "task-check-output.json", "commit": strings.Repeat("d", 40), "sha256": strings.Repeat("e", 64), "sourceUID": string(task.UID), "executionID": id},
		"input":       map[string]any{"path": "task-check-input.json", "commit": strings.Repeat("d", 40), "sha256": strings.Repeat("e", 64), "sourceUID": string(task.UID)},
		"requestedAt": "1970-01-01T00:16:43Z", "finishedAt": "1970-01-01T00:16:46Z",
		"reservation":       map[string]any{"cents": 100, "reservedAt": "1970-01-01T00:16:44Z"},
		"dispatchStartedAt": "1970-01-01T00:16:45Z",
	}
	raw, err = json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, task); err != nil {
		t.Fatal(err)
	}
	if err := base.Status().Update(ctx, task); err != nil {
		t.Fatal(err)
	}
	return base, project, task, id
}

func TestStageTaskVerifierSettlementUsesIndependentReceipt(t *testing.T) {
	ctx := context.Background()
	base, project, task, id := stageTaskIndependentCheckFixture(t)
	executor := task.Status.StageExecution.DeepCopy()
	for range 3 {
		if err := RollUpTaskVerifierUsage(ctx, base, project, task, pkgdispatch.Usage{InputTokens: 3, OutputTokens: 2, EstimatedCostCents: 13}, id); err != nil {
			t.Fatal("independent Stage Task check could not settle", err)
		}
	}
	if project.Status.Budget.CostSpentCents != 50 || project.Status.Budget.TokensSpent != 5 || project.Status.Budget.PendingUsage != nil || task.Status.LoopStatus.CostCents != 50 {
		t.Fatal("independent check lost or duplicated Project/Task accounting")
	}
	old, err := json.Marshal(executor)
	if err != nil {
		t.Fatal(err)
	}
	current, err := json.Marshal(task.Status.StageExecution)
	if err != nil {
		t.Fatal(err)
	}
	if !task.Status.StageCheckExecution.Settled || task.Status.StageCheckExecution.SettledCostCents == nil || *task.Status.StageCheckExecution.SettledCostCents != 13 {
		t.Fatal("independent check lost its exact charge")
	}
	if string(old) != string(current) {
		t.Fatal("verifier settlement rewrote the original executor receipt")
	}
}

func newStageTaskSettlementFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Task) {
	t.Helper()
	project := makeProject("stage-settlement")
	project.UID = "project-uid"
	project.Spec.TopologyMode = tidev1.TopologyModeStages
	source := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: project.Namespace, UID: "stage-uid", Finalizers: []string{StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: "digest", ChildKey: "work"}, ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{Parent: tidev1.TaskStageRef{Name: "parent", UID: "parent-uid", Revision: 1, PlanDigest: "digest", ChildKey: "work"}, ID: "execution-id", OwnerUID: "stage-uid", State: "Unknown", RequestedAt: metav1.NewTime(time.Unix(1000, 0)), FinishedAt: &metav1.Time{Time: time.Unix(1002, 0)}, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}}}
	base := newTallyFakeClient(t, project, source)
	if err := base.Get(context.Background(), client.ObjectKeyFromObject(source), source); err != nil {
		t.Fatal(err)
	}
	return base, project, source
}

func TestStageTaskSettlementEveryWriteBoundary(t *testing.T) {
	for boundary := 1; boundary <= 6; boundary++ {
		for _, persisted := range []bool{false, true} {
			t.Run(fmt.Sprintf("boundary=%d/persisted=%v", boundary, persisted), func(t *testing.T) {
				ctx := context.Background()
				base, project, source := newStageTaskSettlementFixture(t)
				source.Status.LoopStatus.CostCents = 100
				if err := base.Status().Update(ctx, source); err != nil {
					t.Fatal(err)
				}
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
				if err := RollUpExecutorUsage(ctx, c, project, source, usage, "execution-id"); err == nil || writes != boundary {
					t.Fatalf("boundary not exercised: writes=%d err=%v", writes, err)
				}
				if err := FinishPendingUsage(ctx, base, base, project); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
						t.Fatal(err)
					}
					if err := RollUpExecutorUsage(ctx, base, project, source, usage, "execution-id"); err != nil {
						t.Fatal(err)
					}
				}
				b := project.Status.Budget
				if b.PendingUsage != nil || b.CostSpentCents != 250 || b.TokensSpent != 10 || b.UnknownCostDispatches != 1 || !source.Status.StageExecution.Settled || source.Status.LoopStatus.CostCents != 350 || source.Status.ExecutorRolledUpUID != "" {
					t.Fatalf("lost or duplicated settlement: %+v", b)
				}

				if source.Status.StageExecution.SettledCostCents == nil || *source.Status.StageExecution.SettledCostCents != 250 {
					t.Fatal("settled attempt lost exact charged cost")
				}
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

func TestStageTaskSettlementRejectsInvalidInputs(t *testing.T) {
	for _, fault := range []string{"project", "dispatch", "unreserved", "unprotected", "active", "negative", "token overflow", "cost overflow", "Task cost overflow", "parent"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, source := newStageTaskSettlementFixture(t)
			usage := pkgdispatch.Usage{EstimatedCostCents: 10}
			id := "execution-id"
			switch fault {
			case "project":
				source.Spec.ProjectRef.UID = "wrong"
			case "dispatch":
				id = "wrong"
			case "unreserved":
				source.Status.StageExecution.Reservation = nil
			case "unprotected":
				source.Finalizers = nil
			case "active":
				source.Status.StageExecution.State = "Running"
			case "negative":
				usage.EstimatedCostCents = -1
			case "token overflow":
				usage.InputTokens = math.MaxInt64
				usage.OutputTokens = 1
			case "Task cost overflow":
				source.Status.LoopStatus.CostCents = math.MaxInt64
			case "parent":
				source.Status.StageExecution.Parent.Revision++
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
			if err := RollUpExecutorUsage(ctx, base, project, source, usage, id); err == nil {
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

func TestStageTaskSettlementRetainsJobAcknowledgement(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", persisted), func(t *testing.T) {
			ctx := context.Background()
			base, project, source, job := newStageTaskJobFixture(t)
			if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
				t.Fatal(err)
			}
			source.Status.StageExecution.State = stageUnknownState
			source.Status.StageExecution.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
			if err := base.Status().Update(ctx, source); err != nil {
				t.Fatal(err)
			}
			job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: "True"}}
			if err := base.Status().Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			writes := 0
			c := interceptor.NewClient(base, interceptor.Funcs{Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				writes++
				if persisted {
					if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
						return err
					}
				}
				return fmt.Errorf("lost Job acknowledgement response")
			}})
			usage := pkgdispatch.Usage{InputTokens: 8, OutputTokens: 2}
			if err := RollUpExecutorUsage(ctx, c, project, source, usage, job.Name); err == nil || writes != 1 {
				t.Fatalf("Job failure not exercised: %v writes=%d", err, writes)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := base.Get(ctx, client.ObjectKeyFromObject(source), source); err != nil {
					t.Fatal(err)
				}
				if err := RollUpExecutorUsage(ctx, base, project, source, usage, job.Name); err != nil {
					t.Fatal(err)
				}
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			if job.Annotations[usageAcknowledgementAnnotation] != jobAcknowledgement(job, job.Name) || project.Status.Budget.CostSpentCents != 250 || project.Status.Budget.UnknownCostDispatches != 1 || source.Status.LoopStatus.CostCents != 250 || !source.Status.StageExecution.Settled {
				t.Fatal("lost or duplicated Task/Job settlement")
			}
			source.Finalizers = nil
			if err := base.Update(ctx, source); err != nil {
				t.Fatal(err)
			}
			if err := base.Delete(ctx, source); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			if err := RederiveReservations(ctx, base, store); err != nil || store.TotalReserved() != 0 {
				t.Fatal("settled Job reserved after source deletion", err)
			}
		})
	}
}

func TestStageTaskSettledCostRecovery(t *testing.T) {
	for _, scenario := range []string{"zero charge", "historical receipt", "conflicting pending charge"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			base, project, task := newStageTaskSettlementFixture(t)
			e := task.Status.StageExecution
			if scenario == "zero charge" {
				e.State = stageFailedState
			} else {
				e.Settled = true
				if scenario == "conflicting pending charge" {
					e.SettledCostCents = new(int64(250))
				}
			}
			if err := base.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			if scenario == "conflicting pending charge" {
				project.Status.Budget.CostSpentCents = 251
				project.Status.Budget.PendingUsage = &tidev1.PendingUsageSettlement{SourceKind: "Task", SourceName: task.Name, SourceUID: string(task.UID), DispatchID: e.ID, Lane: "executor", SourceCostCents: 251}
				if err := base.Status().Update(ctx, project); err != nil {
					t.Fatal(err)
				}
				if err := FinishPendingUsage(ctx, base, base, project); err == nil {
					t.Fatal("conflicting charged amount accepted")
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
					t.Fatal(err)
				}
				if project.Status.Budget.PendingUsage == nil || project.Status.Budget.CostSpentCents != 251 {
					t.Fatal("conflicting transaction was cleared or changed")
				}
				return
			}
			if err := RollUpExecutorUsage(ctx, base, project, task, pkgdispatch.Usage{}, e.ID); err != nil {
				t.Fatal(err)
			}
			cost := task.Status.StageExecution.SettledCostCents
			if scenario == "zero charge" && (cost == nil || *cost != 0) {
				t.Fatal("zero charge must be distinguishable from missing attribution")
			}
			if scenario == "historical receipt" && cost != nil {
				t.Fatal("historical receipt acquired invented attribution")
			}
		})
	}
}

func TestUnknownStageSettlementRequiresPinnedZeroRates(t *testing.T) {
	raw, err := os.ReadFile("../../pkg/dispatch/testdata/inference_endpoint_golden.json")
	if err != nil {
		t.Fatal(err)
	}
	var provider pkgdispatch.ProviderSpec
	if err := json.Unmarshal(raw, &provider); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []string{"fixed zero", "paid", "legacy", "tampered"} {
		t.Run(tc, func(t *testing.T) {
			base, project, task := newStageTaskSettlementFixture(t)
			e := task.Status.StageExecution
			ep := *provider.Endpoint
			ep.Namespaces = []string{project.Namespace}
			ep.InputCentsPerMillion = new(int64(0))
			if tc == "fixed zero" {
				ep.OutputCentsPerMillion = new(int64(0))
			}
			ep = ep.WithDigest()
			pin := &ep
			if tc == "legacy" {
				pin = nil
			}
			if tc == "tampered" {
				ep.OutputCentsPerMillion = new(int64(0))
			}
			usage := pkgdispatch.Usage{CostUnknown: true, CostSource: "endpoint-fixed-rate", InputTokens: 5, EstimatedCostCents: 250}
			for range 2 {
				err := RollUpStageUsage(t.Context(), base, project, task, usage, e.ID, "executor", pin)
				if tc == "tampered" {
					if err == nil || task.Status.StageExecution.Settled {
						t.Fatal("accepted unverified pricing")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			cents, unknown := int64(250), int64(1)
			if tc == "fixed zero" {
				cents, unknown = 0, 0
			}
			b := project.Status.Budget
			if b.PendingUsage != nil || !task.Status.StageExecution.Settled || b.TokensSpent != 5 || b.CostSpentCents != cents || b.UnknownCostDispatches != unknown {
				t.Fatalf("incorrect settlement: %+v", b)
			}
		})
	}
}
