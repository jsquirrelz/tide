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
	"slices"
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

func newStageJobFixture(t *testing.T) (client.WithWatch, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	ctx := context.Background()
	base, project, scope := newStageSettlementFixture(t)
	id := "tide-stage-plan-" + strings.Repeat("a", 40)
	e := scope.Status.PlannerExecution
	e.ID = id
	e.JobName = id
	e.Attempt = 1
	e.JobUID = "job-uid"
	e.DispatchStartedAt = &metav1.Time{Time: time.Unix(1001, 0)}
	if err := base.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: scope.Namespace, UID: "job-uid", Labels: map[string]string{projectUIDLabel: string(project.UID), taskUIDLabel: string(scope.UID), reservedCostLabel: "250", "tideproject.k8s/attempt": "1", "tideproject.k8s/role": "planner"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(scope, tidev1.GroupVersion.WithKind("Stage"))}}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}}}
	if err := base.Create(ctx, job); err != nil {
		t.Fatal(err)
	}

	return base, project, scope, job
}

func TestStageJobAndReceiptAccounting(t *testing.T) {
	ctx := context.Background()
	base, project, scope, job := newStageJobFixture(t)
	id := job.Name
	store := NewRecoveringReservationStore()
	if err := RederiveReservations(ctx, base, store); err != nil {
		t.Fatal(err)
	}
	if store.TotalReservedForProject(project) != 250 {
		t.Fatal("Job and source receipt counted more than once")
	}
	obligations, err := ReadProjectObligations(ctx, base, project, []batchv1.Job{*job})
	if err != nil || len(obligations) != 1 || obligations[0].Cents != 250 {
		t.Fatal("Project read duplicated the native Job and receipt", obligations, err)
	}
	if err := RollUpPlannerUsage(ctx, base, project, scope, pkgdispatch.Usage{CostUnknown: true}, id); err != nil {
		t.Fatal(err)
	}
	if err := base.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
		t.Fatal(err)
	}
	if job.Annotations[usageAcknowledgementAnnotation] != jobAcknowledgement(job, id) {
		t.Fatal("Job did not retain settlement proof")
	}
	scope.Finalizers = nil
	if err := base.Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := base.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := RederiveReservations(ctx, base, store); err != nil {
		t.Fatal("retained paid Job failed recovery after source deletion", err)
	}
	if store.TotalReserved() != 0 || project.Status.Budget.CostSpentCents != 250 {
		t.Fatal("paid Job reserved or charged again")
	}
	obligations, err = ReadProjectObligations(ctx, base, project, []batchv1.Job{*job})
	if err != nil || len(obligations) != 0 {
		t.Fatal("Project read reserved a retained paid Job after source deletion", obligations, err)
	}
}

func TestStageJobRejectsAmbiguousReceipts(t *testing.T) {
	for _, fault := range []string{"estimate", "attempt", "role", "source", "job UID", "dispatch not started", "forged acknowledgement"} {
		t.Run(fault, func(t *testing.T) {
			ctx := context.Background()
			base, _, scope, job := newStageJobFixture(t)
			switch fault {
			case "estimate":
				job.Labels[reservedCostLabel] = "249"
			case "attempt":
				job.Labels["tideproject.k8s/attempt"] = "2"
			case "role":
				job.Labels["tideproject.k8s/role"] = "verifier"
			case "source":
				job.Labels[taskUIDLabel] = "other"
			case "job UID":
				scope.Status.PlannerExecution.JobUID = "other"
			case "dispatch not started":
				scope.Status.PlannerExecution.DispatchStartedAt = nil
			case "forged acknowledgement":
				job.Annotations = map[string]string{usageAcknowledgementAnnotation: "forged"}
			}
			if err := base.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			if err := base.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			store := NewRecoveringReservationStore()
			store.Reserve("prior", 7)
			if err := RederiveReservations(ctx, base, store); err == nil || store.RecoveryReady() || store.TotalReserved() != 7 {
				t.Fatalf("ambiguous recovery opened admission: %v", err)
			}
		})
	}
}

func TestStageJobAcknowledgementLostResponse(t *testing.T) {
	for _, persisted := range []bool{false, true} {
		t.Run(map[bool]string{false: "before commit", true: "after commit"}[persisted], func(t *testing.T) {
			ctx := context.Background()
			base, project, scope, job := newStageJobFixture(t)
			lost := errors.New("Job acknowledgement response lost")
			c := interceptor.NewClient(base, interceptor.Funcs{Patch: func(ctx context.Context, cl client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
				if _, ok := obj.(*batchv1.Job); ok {
					if persisted {
						if err := cl.Patch(ctx, obj, patch, opts...); err != nil {
							return err
						}
					}
					return lost
				}
				return cl.Patch(ctx, obj, patch, opts...)
			}})
			if err := RollUpPlannerUsage(ctx, c, project, scope, pkgdispatch.Usage{CostUnknown: true}, job.Name); !errors.Is(err, lost) {
				t.Fatal("acknowledgement failure not exercised", err)
			}
			if err := FinishPendingUsage(ctx, base, base, project); err != nil {
				t.Fatal(err)
			}
			if err := base.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			if err := RollUpPlannerUsage(ctx, base, project, scope, pkgdispatch.Usage{CostUnknown: true}, job.Name); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.PendingUsage != nil || project.Status.Budget.CostSpentCents != 250 {
				t.Fatal("Job acknowledgement recovery duplicated charge")
			}
		})
	}
}

// Every Stage lane records creation intent inside endpoint admission, after
// capacity is granted. Admission must count the prospective Job's protected
// reservation before that intent exists; retained Jobs still need it.
func TestStageProspectiveJobsCountReservationBeforeCreationIntent(t *testing.T) {
	type unstarted struct {
		c       client.WithWatch
		project *tidev1.Project
		job     *batchv1.Job
		cents   int64
	}
	lanes := map[string]func(*testing.T) unstarted{
		"planner": func(t *testing.T) unstarted {
			c, project, scope, job := newStageJobFixture(t)
			e := scope.Status.PlannerExecution
			e.State, e.JobUID, e.DispatchStartedAt, e.FinishedAt = stageRequestedState, "", nil, nil
			if err := c.Status().Update(context.Background(), scope); err != nil {
				t.Fatal(err)
			}
			return unstarted{c, project, job, 250}
		},
		"stage outcome": func(t *testing.T) unstarted {
			c, project, scope := stageOutcomeAccountingFixture(t)
			e := scope.Status.VerificationExecution
			e.State, e.JobUID, e.DispatchStartedAt, e.FinishedAt, e.Output = stageRequestedState, "", nil, nil, nil
			if err := c.Status().Update(context.Background(), scope); err != nil {
				t.Fatal(err)
			}
			return unstarted{c, project, stageOutcomeAccountingJob(scope), 100}
		},
		"task check": func(t *testing.T) unstarted {
			c, project, task, _ := stageTaskIndependentCheckFixture(t)
			e := task.Status.StageCheckExecution
			e.State, e.JobUID, e.DispatchStartedAt, e.FinishedAt, e.Output = stageRequestedState, "", nil, nil, nil
			if err := c.Status().Update(context.Background(), task); err != nil {
				t.Fatal(err)
			}
			return unstarted{c, project, stageTaskCheckJob(task), 100}
		},
	}
	for name, fixture := range lanes {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			f := fixture(t)
			if err := f.c.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(f.project.Finalizers, ProjectAccountingFinalizer) {
				f.project.Finalizers = append(f.project.Finalizers, ProjectAccountingFinalizer)
				if err := f.c.Update(ctx, f.project); err != nil {
					t.Fatal(err)
				}
			}
			candidate := f.job.DeepCopy()
			candidate.UID, candidate.ResourceVersion, candidate.Status = "", "", batchv1.JobStatus{}
			candidate.Spec.Suspend = new(true)
			for _, fault := range []string{"unsuspended", "activation", "completed", "estimate"} {
				unsafe := candidate.DeepCopy()
				switch fault {
				case "unsuspended":
					unsafe.Spec.Suspend = new(false)
				case "activation":
					unsafe.Annotations = map[string]string{"tideproject.k8s/stage-activated-job": "retained"}
				case "completed":
					unsafe.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: "True"}}
				case "estimate":
					unsafe.Labels[reservedCostLabel] = "1"
				}
				if _, err := ProjectedObligations(ctx, f.c, nil, unsafe); err == nil {
					t.Fatalf("unsafe prospective Job accepted: %s", fault)
				}
			}
			obligations, err := ProjectedObligations(ctx, f.c, nil, candidate)
			if err != nil || len(obligations) != 1 || obligations[0].Cents != f.cents {
				t.Fatalf("prospective Job lost its protected reservation: obligations=%v err=%v", obligations, err)
			}
			retained := candidate.DeepCopy()
			retained.UID, retained.ResourceVersion = "forged-retained-job", "1"
			if _, err := OutstandingObligations(ctx, f.c, []batchv1.Job{*retained}); err == nil {
				t.Fatal("retained Job without creation intent was accepted")
			}
		})
	}
}
