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

package controller

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Real Git storage and production input publication exercise original ancestry.
// API identity, worker absence and accounting authority remain synthetic.
func missingPlannerArchiveFixture(t *testing.T) (*StageReconciler, *tidev1.Project, *tidev1.Stage) {
	t.Helper()
	api, repo, project, scope, _, root := stageOutcomePreparationFixture(t)
	ctx := context.Background()
	previous, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		t.Fatal(err)
	}
	project.Finalizers = []string{budget.ProjectAccountingFinalizer}
	scope.Finalizers = []string{budget.StageAccountingFinalizer}
	scope.Spec.Plan = nil
	for _, obj := range []client.Object{project, scope} {
		if err := api.Update(ctx, obj); err != nil {
			t.Fatal(err)
		}
	}
	scope.Status.PlannerExecution = nil
	scope.Status.VerificationExecution = nil
	scope.Status.AdmittedRevision = nil
	project.Status.Budget = tidev1.BudgetStatus{}
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	if err := api.Status().Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.NewPlannerInput(scope, project, previous.Policy, previous.Provider, previous.Image, previous.BaseCommit, previous.TargetRevision, previous.Caps)
	if err != nil {
		t.Fatal(err)
	}
	writer := stageadmission.PlannerIntentWriter{Reader: api, Status: api.Status(), Repository: repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Stage, *stageadmission.PlannerInput) error { return nil }}
	scope, err = writer.Ensure(ctx, scope, input, 1, metav1.Now())
	if err != nil {
		t.Fatal(err)
	}
	e := scope.Status.PlannerExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
	e.DispatchStartedAt = &e.RequestedAt
	if err := api.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	project.Annotations = map[string]string{budget.StageBypassClaimAnnotation: string(project.UID) + "/" + string(scope.UID) + "/" + e.ID}
	if err := api.Update(ctx, project); err != nil {
		t.Fatal(err)
	}
	store := budget.NewReservationStore()
	store.ReserveForProject(project, e.ID, 250)
	return &StageReconciler{Client: api, APIReader: api, WorkspaceRoot: root, Deps: PlannerReconcilerDeps{Reservations: store}}, project, scope
}

func TestStageMissingJobRetainsOriginalSettlement(t *testing.T) {
	t.Parallel()
	for _, unavailable := range []bool{false, true} {
		t.Run(fmt.Sprintf("archive unavailable=%v", unavailable), func(t *testing.T) {
			t.Parallel()
			r, project, scope := missingPlannerArchiveFixture(t)
			ctx := context.Background()
			spent := project.Status.Budget.CostSpentCents
			repoPath := filepath.Join(r.WorkspaceRoot, string(project.UID), "workspace", "repo.git")
			if unavailable {
				if err := os.Rename(repoPath, repoPath+".unavailable"); err != nil {
					t.Fatal(err)
				}
			}
			_, err := r.recoverMissingStageJob(ctx, scope)
			if unavailable != (err != nil) {
				t.Fatalf("archive failure was not propagated: %v", err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if unavailable {
				if !scope.Status.PlannerExecution.Settled || project.Status.Budget.CostSpentCents != spent+250 || project.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(project) != 250 || project.Annotations[budget.StageBypassClaimAnnotation] == "" {
					t.Fatal("failed archive lost settled charge or released protection")
				}
				if err := os.Rename(repoPath+".unavailable", repoPath); err != nil {
					t.Fatal(err)
				}
			}
			var original *tidev1.StageArtifactRef
			var receipt *tidev1.StagePlannerExecution
			for range 3 {
				if _, err := r.recoverMissingStageJob(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
				repo, err := r.stageRepository(scope)
				if err != nil {
					t.Fatal(err)
				}
				ref, saved, err := stageadmission.ReadPlannerExecutionSettlement(ctx, repo, scope)
				if err != nil {
					t.Fatal("missing original Unknown archive", err)
				}
				if original != nil && (!reflect.DeepEqual(original, ref) || !reflect.DeepEqual(receipt, scope.Status.PlannerExecution)) {
					t.Fatal("retry rewrote original archive or receipt")
				}
				original, receipt = ref, scope.Status.PlannerExecution.DeepCopy()
				if saved.Execution.JobUID != "" || saved.Execution.Output != nil || saved.Execution.State != stageExecutionUnknown || !reflect.DeepEqual(saved.Execution, *receipt) || *saved.Execution.SettledCostCents != 250 {
					t.Fatal("archive invented execution evidence or lost charge")
				}
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Status.Budget.CostSpentCents != spent+250 || project.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(project) != 0 || project.Annotations[budget.StageBypassClaimAnnotation] != "" {
				t.Fatal("retry duplicated charge or retained completed protection")
			}
		})
	}
}

func TestStageMissingJobWriteCuts(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"terminal", "pending", "settlement", "clear", "release"} {
		for _, after := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s after=%v", boundary, after), func(t *testing.T) {
				t.Parallel()
				r, project, scope := missingPlannerArchiveFixture(t)
				ctx := context.Background()
				fault := &outcomeCompletionFault{Client: r.Client, planner: true, boundary: boundary, after: after, failure: errors.New("lost missing planner recovery response")}
				r.Client, r.APIReader = fault, fault
				if _, err := r.recoverMissingStageJob(ctx, scope); !errors.Is(err, fault.failure) || !fault.fired {
					t.Fatalf("write boundary was not interrupted: %v", err)
				}
				for range 3 {
					if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
						t.Fatal(err)
					}
					if _, err := r.recoverMissingStageJob(ctx, scope); err != nil {
						t.Fatal(err)
					}
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
				if err := r.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
					t.Fatal(err)
				}
				repo, err := r.stageRepository(scope)
				if err != nil {
					t.Fatal(err)
				}
				_, saved, err := stageadmission.ReadPlannerExecutionSettlement(ctx, repo, scope)
				if err != nil {
					t.Fatal(err)
				}
				if project.Status.Budget.CostSpentCents != 250 || project.Status.Budget.UnknownCostDispatches != 1 || project.Status.Budget.PendingUsage != nil || r.Deps.Reservations.TotalReservedForProject(project) != 0 || project.Annotations[budget.StageBypassClaimAnnotation] != "" || !reflect.DeepEqual(saved.Execution, *scope.Status.PlannerExecution) {
					t.Fatal("interrupted recovery duplicated charge or lost original archive")
				}
			})
		}
	}
}

func TestStageMissingJobRecovery(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"missing unbound", "missing bound", "active Pod", "terminal Pod", "wrong Pod UID", "existing Job", "unstarted", "lost terminal response", "late terminal Job", "late active Job", "late replaced Job"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, _, scope := missingPlannerArchiveFixture(t)
			c := r.Client
			if err := corev1.AddToScheme(c.Scheme()); err != nil {
				t.Fatal(err)
			}
			e := scope.Status.PlannerExecution
			e.DispatchStartedAt = &e.Reservation.ReservedAt
			if scenario != "missing unbound" && scenario != "unstarted" {
				e.JobUID = "original-job"
				e.State = stageExecutionRunning
			}
			if scenario == "unstarted" {
				e.DispatchStartedAt = nil
			}
			if err := c.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			var p tidev1.Project
			if err := c.Get(ctx, client.ObjectKey{Namespace: scope.Namespace, Name: scope.Spec.ProjectRef.Name}, &p); err != nil {
				t.Fatal(err)
			}
			p.Annotations = map[string]string{budget.StageBypassClaimAnnotation: string(p.UID) + "/" + string(scope.UID) + "/" + e.ID}
			if err := c.Update(ctx, &p); err != nil {
				t.Fatal(err)
			}
			if scenario == "active Pod" || scenario == "terminal Pod" || scenario == "wrong Pod UID" {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, UID: "original-job"}}
				if scenario == "wrong Pod UID" {
					job.UID = "replacement"
				}
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "remaining", Namespace: scope.Namespace, UID: "remaining-pod", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if scenario == "terminal Pod" {
					pod.Status.Phase = corev1.PodSucceeded
				}
				if err := c.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "existing Job" {
				job := suspendedStageTestJob(scope)
				job.UID = "original-job"
				if err := c.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			store := budget.NewReservationStore()
			store.ReserveForProject(&p, e.ID, 250)
			r.Deps.Reservations = store
			late := scenario == "late terminal Job" || scenario == "late active Job" || scenario == "late replaced Job"
			if scenario == "lost terminal response" || late {
				r.Client = &stageBindFaultClient{Client: c, target: 1, after: true, failure: fmt.Errorf("lost terminal response")}
				if _, err := r.recoverMissingStageJob(ctx, scope); err == nil {
					t.Fatal("expected interrupted terminal write")
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
				if scope.Status.PlannerExecution.State != stageExecutionUnknown || scope.Status.PlannerExecution.Settled || store.TotalReserved() != 250 {
					t.Fatal("interrupted terminal write lost obligation")
				}
				r.Client = c
			}
			var finished *metav1.Time
			if late {
				finished = scope.Status.PlannerExecution.FinishedAt.DeepCopy()
				job := suspendedStageTestJob(scope)
				job.UID = "original-job"
				if scenario == "late replaced Job" {
					job.UID = "replacement"
				}
				if scenario != "late active Job" {
					job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				}
				if err := c.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
				if handled, err := r.recoverStagePlannerOutput(ctx, scope); handled || err != nil {
					t.Fatalf("Unknown receipt entered output capture: handled=%v error=%v", handled, err)
				}
				// A late active Job is an expected wait that its Job watch ends.
				result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
				if (scenario == "late replaced Job") != (err != nil) || scenario == "late active Job" && result.RequeueAfter != stageBoundJobBackstop {
					t.Fatalf("late Job reconcile: result=%+v err=%v", result, err)
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			}
			if scenario == "missing bound" {
				workspace := r.WorkspaceRoot
				r.WorkspaceRoot = ""
				if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err == nil {
					t.Fatal("missing repository cannot prove retained output absent")
				}
				r.WorkspaceRoot = workspace
				if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			}
			handled, err := r.recoverMissingStageJob(ctx, scope)
			held := scenario == "active Pod" || scenario == "wrong Pod UID" || scenario == "late active Job" || scenario == "late replaced Job"
			skipped := scenario == "existing Job" || scenario == "unstarted"
			if held != (err != nil) || handled == skipped {
				t.Fatalf("handled=%v error=%v", handled, err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(&p), &p); err != nil {
				t.Fatal(err)
			}
			if late && (scope.Status.PlannerExecution.State != stageExecutionUnknown || scope.Status.PlannerExecution.Output != nil || !scope.Status.PlannerExecution.FinishedAt.Equal(finished)) {
				t.Fatal("late Job changed immutable Unknown receipt")
			}
			if held || skipped {
				if scope.Status.PlannerExecution.Settled || p.Status.Budget.CostSpentCents != 0 || store.TotalReserved() != 250 {
					t.Fatal("incomplete recovery released obligation")
				}
				return
			}
			if !scope.Status.PlannerExecution.Settled || scope.Status.PlannerExecution.State != stageExecutionUnknown || p.Status.Budget.CostSpentCents != 250 || store.TotalReserved() != 0 || p.Annotations[budget.StageBypassClaimAnnotation] != "" {
				t.Fatal("missing Job was not conservatively settled")
			}
			for range 2 {
				if _, err := r.recoverMissingStageJob(ctx, scope); err != nil {
					t.Fatal(err)
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(&p), &p); err != nil {
				t.Fatal(err)
			}
			if p.Status.Budget.CostSpentCents != 250 || p.Status.Budget.PendingUsage != nil {
				t.Fatal("recovery charged twice")
			}
			// A settled Unknown planner never redispatches. Live a07-repair sat at
			// StagePlanPending with no Waiting condition; the Stage must instead
			// park on the stopped attempt and name its reviewed replacement.
			result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
			if err != nil || result.RequeueAfter != parkedBackstop {
				t.Fatalf("stopped planner was not parked: %+v %v", result, err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			ready, waiting := meta.FindStatusCondition(scope.Status.Conditions, "Ready"), meta.FindStatusCondition(scope.Status.Conditions, stageWaitingCondition)
			if ready == nil || ready.Status != metav1.ConditionFalse || ready.Reason != "StagePlannerUnknown" || !strings.Contains(ready.Message, e.ID) {
				t.Fatalf("stopped planner looks pending: %+v", ready)
			}
			if waiting == nil || waiting.Status != metav1.ConditionTrue || waiting.Reason != ready.Reason || waiting.Message != ready.Message {
				t.Fatalf("stopped planner published no parked hold: %+v", waiting)
			}
			child := scope.DeepCopy()
			child.Spec.ParentRef = tidev1.ScopeRef{Kind: "Stage", Name: "parent", UID: "parent-uid"}
			child.Spec.ParentAdmission.Revision = 3
			if !strings.Contains(stagePlannerStopped(child), "replace revision 3 with tide rescope stage/parent") {
				t.Fatalf("stopped child planner names no replacement: %s", stagePlannerStopped(child))
			}
		})
	}
}

// A planner whose original Job or Pod is still running can only wait. Its stop
// arrives through the Stage's Owns(Job) watch, so neither output capture nor
// missing Job recovery takes the Project admission Lease to rediscover it: a
// running planner must not starve a sibling's acceptance or an operator.
func TestStagePlannerRecoveryWaitsOnRunningWorkWithoutLease(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"capture active Job", "Unknown active Job", "missing Job remaining Pod"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			r, _, scope := missingPlannerArchiveFixture(t)
			c := r.Client
			if err := corev1.AddToScheme(c.Scheme()); err != nil {
				t.Fatal(err)
			}
			e := scope.Status.PlannerExecution
			e.JobUID, e.State = "original-job", stageExecutionRunning
			if scenario == "Unknown active Job" {
				finished := metav1.Now()
				e.State, e.FinishedAt = stageExecutionUnknown, &finished
			}
			if err := c.Status().Update(ctx, scope); err != nil {
				t.Fatal(err)
			}
			if scenario == "missing Job remaining Pod" {
				job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, UID: "original-job"}}
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "remaining", Namespace: scope.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if err := c.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			} else {
				job := suspendedStageTestJob(scope)
				job.UID, job.Spec.Suspend, job.Status.Active = "original-job", new(false), 1
				if err := c.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			before, receipt := stageLeaseVersions(t, c, scope.Namespace), scope.Status.PlannerExecution.DeepCopy()
			recover := r.recoverMissingStageJob
			if scenario == "capture active Job" {
				recover = r.recoverStagePlannerOutput
			}
			handled, err := recover(ctx, scope)
			if o, ok := stageadmission.OutcomeOf(err); !handled || !ok || o.Reason != "ExecutionActive" {
				t.Fatalf("running planner work: handled=%v err=%v, want the ExecutionActive wait", handled, err)
			}
			if !reflect.DeepEqual(stageLeaseVersions(t, c, scope.Namespace), before) {
				t.Fatal("waiting on running planner work wrote the Project Lease")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(scope.Status.PlannerExecution, receipt) {
				t.Fatal("waiting on running planner work changed its attempt")
			}
		})
	}
}

// stageLeaseVersions identifies every Lease write in a namespace.
func stageLeaseVersions(t testing.TB, c client.Reader, namespace string) map[string]string {
	t.Helper()
	var list coordinationv1.LeaseList
	if err := c.List(context.Background(), &list, client.InNamespace(namespace)); err != nil {
		t.Fatal(err)
	}
	versions := map[string]string{}
	for _, lease := range list.Items {
		versions[lease.Name] = lease.ResourceVersion
	}
	return versions
}
