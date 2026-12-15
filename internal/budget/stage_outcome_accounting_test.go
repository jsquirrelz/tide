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
	"math"
	"reflect"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	pkgdispatch "github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

// Accounting fixture only: these input/output references do not constitute
// retained Git evidence, dispatch authority, or Stage acceptance.
func stageOutcomeAccountingFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	base, project, scope := newStageSettlementFixture(t)
	scope.Status.PlannerExecution.Settled = true
	input := tidev1.StageArtifactRef{SourceUID: string(scope.UID), Path: "stage-outcome-input.json", Commit: strings.Repeat("a", 40), SHA256: strings.Repeat("b", 64)}
	e, err := stage.NewOutcomeExecution(scope, input, tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("c", 64)}, 1, metav1.NewTime(time.Unix(1003, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e.State, e.JobUID = stageCompletedState, "outcome-job-uid"
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(1004, 0))}
	e.DispatchStartedAt = &metav1.Time{Time: time.Unix(1005, 0)}
	e.FinishedAt = &metav1.Time{Time: time.Unix(1006, 0)}
	e.Output = &tidev1.StageArtifactRef{SourceUID: string(scope.UID), ExecutionID: e.ID, Path: "out.json", Commit: strings.Repeat("d", 40), SHA256: strings.Repeat("e", 64)}
	scope.Status.VerificationExecution = e
	if err := base.Status().Update(context.Background(), scope); err != nil {
		t.Fatal(err)
	}
	return base, project, scope
}

func stageOutcomeAccountingJob(scope *tidev1.Stage) *batchv1.Job {
	e := scope.Status.VerificationExecution
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, Namespace: scope.Namespace, UID: "outcome-job-uid", Labels: map[string]string{projectUIDLabel: scope.Spec.ProjectRef.UID, taskUIDLabel: string(scope.UID), reservedCostLabel: "100", "tideproject.k8s/attempt": "1", "tideproject.k8s/role": "verifier"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(scope, tidev1.GroupVersion.WithKind("Stage"))}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}}}
}

func TestStageOutcomeReservationRecovery(t *testing.T) {
	for _, state := range []string{stageRequestedState, "Running", stageCompletedState, stageFailedState, stageUnknownState} {
		for _, withJob := range []bool{false, true} {
			t.Run(fmt.Sprintf("state=%s/Job=%v", state, withJob), func(t *testing.T) {
				ctx := context.Background()
				base, project, scope := stageOutcomeAccountingFixture(t)
				e := scope.Status.VerificationExecution
				e.State = state
				if state == stageRequestedState {
					e.JobUID = ""
				}
				if state == stageRequestedState || state == "Running" {
					e.Output, e.FinishedAt = nil, nil
				}
				// Financial recovery must retain both independent roles even
				// after deletion/rescope holds new admission.
				scope.Status.PlannerExecution.Settled = false
				if err := base.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if withJob {
					job := stageOutcomeAccountingJob(scope)
					if state == stageRequestedState || state == "Running" {
						job.Status.Conditions = nil
					}
					if err := base.Create(ctx, job); err != nil {
						t.Fatal(err)
					}
				}
				store := NewRecoveringReservationStore()
				if err := RederiveReservations(ctx, base, store); err != nil || store.TotalReservedForProject(project) != 350 || store.ReservedFor(e.ID) != 100 || !store.nonExecutor[e.ID] {
					t.Fatal("outcome receipt lost, duplicated or classified as executor spend", err, store.TotalReservedForProject(project))
				}
				obligations, err := ReadProjectObligations(ctx, base, project, nil)
				if err != nil || len(obligations) != 2 {
					t.Fatal("Project inventory omitted an independent Stage role", err, obligations)
				}
			})
		}
	}
}

func TestStageOutcomeSettlementEveryWriteBoundary(t *testing.T) {
	for boundary := 1; boundary <= 6; boundary++ {
		for _, persisted := range []bool{false, true} {
			for _, unknown := range []bool{false, true} {
				t.Run(fmt.Sprintf("boundary=%d/persisted=%v/unknown=%v", boundary, persisted, unknown), func(t *testing.T) {
					ctx := context.Background()
					base, project, scope := stageOutcomeAccountingFixture(t)
					planner := scope.Status.PlannerExecution.DeepCopy()
					id := scope.Status.VerificationExecution.ID
					writes := 0
					c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
						writes++
						if writes == boundary {
							if persisted {
								if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
									return err
								}
							}
							return fmt.Errorf("interrupted outcome accounting write")
						}
						return cl.SubResource(sub).Patch(ctx, obj, patch, opts...)
					}})
					usage := pkgdispatch.Usage{InputTokens: 3, OutputTokens: 2, EstimatedCostCents: 13, CostUnknown: unknown}
					if err := RollUpVerifierUsage(ctx, c, project, scope, usage, id); err == nil || writes != boundary {
						t.Fatalf("write boundary not exercised: %d %v", writes, err)
					}
					if err := FinishPendingUsage(ctx, base, base, project); err != nil {
						t.Fatal(err)
					}
					for range 3 {
						if err := base.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
							t.Fatal(err)
						}
						if err := RollUpVerifierUsage(ctx, base, project, scope, usage, id); err != nil {
							t.Fatal(err)
						}
					}
					charge, unknownCount := int64(13), int64(0)
					if unknown {
						charge, unknownCount = 100, 1
					}
					e, b := scope.Status.VerificationExecution, project.Status.Budget
					if b.PendingUsage != nil || b.CostSpentCents != charge || b.TokensSpent != 5 || b.UnknownCostDispatches != unknownCount || !e.Settled || e.SettledCostCents == nil || *e.SettledCostCents != charge || !reflect.DeepEqual(planner, scope.Status.PlannerExecution) {
						t.Fatalf("outcome charge lost, duplicated or rewrote authoring: %+v", b)
					}
				})
			}
		}
	}
}

func TestStageOutcomeRetainedJobAcknowledgement(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(fmt.Sprintf("persisted=%v", persisted), func(t *testing.T) {
			ctx := context.Background()
			base, project, scope := stageOutcomeAccountingFixture(t)
			job := stageOutcomeAccountingJob(scope)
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
				return fmt.Errorf("lost outcome Job acknowledgement response")
			}})
			usage := pkgdispatch.Usage{EstimatedCostCents: 13}
			if err := RollUpVerifierUsage(ctx, c, project, scope, usage, job.Name); err == nil || writes != 1 {
				t.Fatal("Job acknowledgement interruption not exercised", err, writes)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.Annotations[usageAcknowledgementAnnotation] != jobAcknowledgement(job, job.Name) || project.Status.Budget.CostSpentCents != 13 {
				t.Fatal("Job acknowledgement lost or charged twice", err)
			}
			// Simulate separately authorized source TTL after charge archival;
			// this test qualifies retained Job accounting, not archive authority.
			if err := base.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			scope.Finalizers = nil
			if err := base.Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if err := base.Delete(ctx, scope); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			if err := RederiveReservations(ctx, base, store); err != nil || store.TotalReserved() != 0 {
				t.Fatal("paid outcome Job reserved after owner deletion", err)
			}
		})
	}
}

func TestStageOutcomeAccountingRejectsAmbiguousReceipts(t *testing.T) {
	for _, fault := range []string{"identity", "owner", "input", "revision", "cost without settlement", "settled without cost", "negative charge", "active settlement", "negative receipt", "receipt chronology", "dispatch chronology", "missing finish", "missing output", "missing protection", "Project replacement", "duplicate roles"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, scope := stageOutcomeAccountingFixture(t)
			e := scope.Status.VerificationExecution
			switch fault {
			case "identity":
				e.ID = stageOutcomeJobPrefix + strings.Repeat("f", 40)
			case "owner":
				e.OwnerUID = "replacement"
			case "input":
				e.Input.Commit = strings.Repeat("f", 40)
			case "revision":
				e.Revision.Revision++
			case "cost without settlement":
				e.SettledCostCents = new(int64(13))
			case "settled without cost":
				e.Settled = true
			case "negative charge":
				e.Settled, e.SettledCostCents = true, new(int64(-1))
			case "active settlement":
				e.Settled, e.SettledCostCents, e.State = true, new(int64(13)), "Running"
			case "negative receipt":
				e.Reservation.Cents = -1
			case "receipt chronology":
				e.Reservation.ReservedAt = metav1.NewTime(time.Unix(999, 0))
			case "dispatch chronology":
				e.DispatchStartedAt = &e.RequestedAt
			case "missing finish":
				e.FinishedAt = nil
			case "missing output":
				e.Output = nil
			case "missing protection":
				scope.Finalizers = nil
			case "Project replacement":
				project.UID = "replacement"
				if err := base.Update(ctx, project); err != nil {
					t.Fatal(err)
				}
			case "duplicate roles":
				scope.Status.PlannerExecution = e.StagePlannerExecution.DeepCopy()
			}
			finalizers := scope.Finalizers
			if err := base.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			scope.Finalizers = finalizers
			if err := base.Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			store.Reserve("prior", 7)
			if err := RederiveReservations(ctx, base, store); err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
				t.Fatal("ambiguous outcome published partial financial recovery", err)
			}
			// A recreated Project has its own empty inventory; old receipts
			// must hold global recovery rather than leak into the new UID.
			if fault == "Project replacement" {
				return
			}
			if obligations, err := ReadProjectObligations(ctx, base, project, nil); err == nil || obligations != nil {
				t.Fatal("ambiguous outcome published Project inventory", err, obligations)
			}
		})
	}
}

func TestStageOutcomePendingRecoveryRejectsConflicts(t *testing.T) {
	for _, fault := range []string{"missing outcome", "changed input", "wrong lane", "conflicting charge", "negative charge"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, scope := stageOutcomeAccountingFixture(t)
			writes := 0
			c := interceptor.NewClient(base, interceptor.Funcs{SubResourcePatch: func(ctx context.Context, cl client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				if err := cl.SubResource(sub).Patch(ctx, obj, patch, opts...); err != nil {
					return err
				}
				writes++
				if writes == 2 {
					return fmt.Errorf("lost committed Project outcome charge response")
				}
				return nil
			}})
			if err := RollUpVerifierUsage(ctx, c, project, scope, pkgdispatch.Usage{EstimatedCostCents: 13}, scope.Status.VerificationExecution.ID); err == nil || writes != 2 {
				t.Fatal("pending charge boundary was not exercised", err, writes)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage == nil || project.Status.Budget.PendingUsage.SourceCostCents != 13 {
				t.Fatal("exact pending outcome charge was not retained")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			switch fault {
			case "missing outcome":
				scope.Status.VerificationExecution = nil
			case "changed input":
				scope.Status.VerificationExecution.Input.SHA256 = strings.Repeat("f", 64)
			case "wrong lane":
				project.Status.Budget.PendingUsage.Lane = ""
			case "conflicting charge":
				scope.Status.VerificationExecution.Settled = true
				scope.Status.VerificationExecution.SettledCostCents = new(int64(14))
			case "negative charge":
				project.Status.Budget.PendingUsage.SourceCostCents = -1
			}
			if err := base.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if err := base.Status().Update(ctx, project); err != nil {
				t.Fatal(err)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err == nil {
				t.Fatal("conflicting outcome charge was acknowledged")
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage == nil || project.Status.Budget.CostSpentCents != 13 {
				t.Fatal("conflict cleared or rewrote committed charge")
			}
		})
	}
}

func TestStageOutcomeRecoveryAfterRescopeOrDeletion(t *testing.T) {
	for _, scenario := range []string{"rescope", "deleting", "unknown larger charge", "overflow", "late active Job", "retained local maximum"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			base, project, scope := stageOutcomeAccountingFixture(t)
			e := scope.Status.VerificationExecution
			usage := pkgdispatch.Usage{EstimatedCostCents: 13}
			switch scenario {
			case "rescope":
				scope.Spec.Goal = "changed authored goal"
			case "deleting":
				if err := base.Delete(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if err := base.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			case "unknown larger charge", "late active Job":
				e.State, usage.EstimatedCostCents = stageUnknownState, 150
			case "overflow":
				project.Status.Budget.CostSpentCents = math.MaxInt64
				if err := base.Status().Update(ctx, project); err != nil {
					t.Fatal(err)
				}
			case "retained local maximum":
				store := NewReservationStore()
				store.ReserveForProject(project, e.ID, 150)
				projected, err := projectReservations(ctx, base, store, project)
				if err != nil || projected.ReservedFor(e.ID) != 150 || !projected.nonExecutor[e.ID] {
					t.Fatal("durable verifier receipt lowered conservative coverage", err)
				}
				return
			}
			if err := base.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if err := base.Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			err := RollUpVerifierUsage(ctx, base, project, scope, usage, scope.Status.VerificationExecution.ID)
			if scenario == "overflow" {
				if err == nil {
					t.Fatal("overflowing outcome charge was committed")
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "unknown larger charge" || scenario == "late active Job" {
				if project.Status.Budget.CostSpentCents != 150 || project.Status.Budget.UnknownCostDispatches != 1 || *scope.Status.VerificationExecution.SettledCostCents != 150 {
					t.Fatal("Unknown settlement did not retain the larger conservative charge")
				}
			}
			if scenario == "late active Job" {
				job := stageOutcomeAccountingJob(scope)
				job.Status.Conditions = nil
				if err := base.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
				store := NewRecoveringReservationStore()
				store.Reserve("prior", 7)
				if err := RederiveReservations(ctx, base, store); err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
					t.Fatal("late active outcome Job opened recovery after Unknown settlement", err)
				}
			}
		})
	}
}

func TestStageOutcomeJobAccountingRejectsAmbiguousIdentity(t *testing.T) {
	for _, fault := range []string{"role", "planner prefix", "malformed name", "seat", "attempt", "source", "owner", "Project", "estimate", "Job UID", "dispatch not started", "forged acknowledgement"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, project, scope := stageOutcomeAccountingFixture(t)
			job := stageOutcomeAccountingJob(scope)
			switch fault {
			case "role":
				job.Labels["tideproject.k8s/role"] = "planner"
			case "planner prefix":
				job.Name = "tide-stage-plan-" + strings.Repeat("a", 40)
			case "malformed name":
				job.Name = stageOutcomeJobPrefix + strings.Repeat("a", 39)
			case "seat":
				job.Labels["tideproject.k8s/verify-seat"] = "0"
			case "attempt":
				job.Labels["tideproject.k8s/attempt"] = "2"
			case "source":
				job.Labels[taskUIDLabel] = "replacement"
			case "owner":
				job.OwnerReferences[0].UID = "replacement"
			case "Project":
				job.Labels[projectUIDLabel] = "replacement"
			case "estimate":
				job.Labels[reservedCostLabel] = "99"
			case "Job UID":
				scope.Status.VerificationExecution.JobUID = "replacement"
			case "dispatch not started":
				scope.Status.VerificationExecution.DispatchStartedAt = nil
			case "forged acknowledgement":
				job.Annotations = map[string]string{usageAcknowledgementAnnotation: "forged"}
			}
			if err := base.Create(ctx, job); err != nil {
				t.Fatal(err)
			}
			if err := base.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			store.Reserve("prior", 7)
			if err := RederiveReservations(ctx, base, store); err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
				t.Fatal("ambiguous outcome Job opened financial recovery", err)
			}
			if obligations, err := ReadProjectObligations(ctx, base, project, []batchv1.Job{*job}); err == nil || obligations != nil {
				t.Fatal("ambiguous outcome Job published a partial Project inventory", err)
			}
		})
	}
}

func TestStageOutcomeReservationPreservesStrictProjectCap(t *testing.T) {
	for _, estimate := range []int64{899, 900} {
		for _, withJob := range []bool{false, true} {
			t.Run(fmt.Sprintf("plannerEstimate=%d/Job=%v", estimate, withJob), func(t *testing.T) {
				ctx := context.Background()
				base, project, scope := stageOutcomeAccountingFixture(t)
				if err := base.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
					t.Fatal(err)
				}
				project.Finalizers = []string{ProjectAccountingFinalizer}
				project.Spec.Budget.AbsoluteCapCents = 1000
				if err := base.Update(ctx, project); err != nil {
					t.Fatal(err)
				}
				planner := scope.Status.PlannerExecution
				planner.State, planner.Settled, planner.Reservation, planner.FinishedAt = stageRequestedState, false, nil, nil
				if err := base.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if withJob {
					if err := base.Create(ctx, stageOutcomeAccountingJob(scope)); err != nil {
						t.Fatal(err)
					}
				}
				store := NewReservationStore()
				a := StageReservationAdmission{Reader: base, Client: base, Store: store, Check: func(context.Context, *tidev1.Project, *tidev1.Stage) error { return nil }}
				_, err := a.Reserve(ctx, scope, estimate)
				if estimate == 900 {
					if err == nil || store.ReservedFor(planner.ID) != 0 {
						t.Fatal("outcome verifier reservation was omitted from the strict Project cap", err)
					}
				} else if err != nil || store.ReservedFor(planner.ID) != estimate {
					t.Fatal("outcome Job and receipt were counted twice", err)
				}
			})
		}
	}
}
