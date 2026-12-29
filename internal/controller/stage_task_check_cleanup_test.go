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
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

func TestStageTaskCheckDeletionClearsArchivedStoppedReceipts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckDeletionFixture(t)
	taskScope := tidev1.ScopeRef{Kind: "Task", Name: f.task.Name, UID: string(f.task.UID)}
	checkID := f.task.Status.StageCheckExecution.ID
	result, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)})
	if err != nil || result.RequeueAfter != 0 {
		t.Fatal("archived stopped check stranded deleting Task", result, err)
	}
	var current tidev1.Task
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); !apierrors.IsNotFound(err) {
		t.Fatal("protected Task was not removed after retained settlement", err)
	}
	_, check, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, f.task.Namespace, *f.task.Spec.ProjectRef, taskScope, checkID)
	if err != nil || !check.Execution.Settled || *check.Execution.SettledCostCents != 100 {
		t.Fatal("Task deletion lost its original independent charge", err)
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 137 || f.project.Status.Budget.PendingUsage != nil {
		t.Fatal("Task cleanup changed acknowledged Project spend", err)
	}
}

func TestStageTaskCheckDeletionSettlesIndependentAttempt(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unreserved", "unstarted", "running", "retained output", "published output", "runtime output", "unbound runtime output"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newStageTaskCheckDeletionFixture(t, mode)
			e := f.task.Status.StageCheckExecution.DeepCopy()
			if _, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)}); err != nil {
				t.Fatal("independent attempt cleanup failed", err)
			}
			var current tidev1.Task
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); !apierrors.IsNotFound(err) {
				t.Fatal("independent attempt remained stranded", err)
			}
			want := int64(0)
			if mode == "running" {
				want = 100
			}
			if mode == "retained output" || mode == "published output" || mode == "runtime output" || mode == "unbound runtime output" {
				want = 13
			}
			if mode != "unreserved" {
				_, record, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, f.task.Namespace, *f.task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: f.task.Name, UID: string(f.task.UID)}, e.ID)
				if err != nil || record.Execution.SettledCostCents == nil || *record.Execution.SettledCostCents != want {
					t.Fatal("independent attempt lost its exact archive", err)
				}
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 37+want || f.project.Status.Budget.PendingUsage != nil {
				t.Fatal("cleanup lost exact Project accounting", f.project.Status.Budget, err)
			}
		})
	}
}

func TestStageTaskCheckDeletionStopsLateWorkBeforeReleasingOwner(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"late Job", "late Pod", "deleting Job", "unstarted Job", "unstarted Pod", "wrong Job owner", "wrong attempt", "wrong estimate", "unrelated Pod"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			fixtureMode := "archived"
			if mode == "unstarted Job" || mode == "unstarted Pod" {
				fixtureMode = "unstarted"
			}
			f := newStageTaskCheckDeletionFixture(t, fixtureMode)
			job := suspendedStageTaskCheckTestJob(f.task)
			job.UID = "late-check-fixture"
			job.Spec.Suspend = new(false)
			job.Labels["tideproject.k8s/estimated-cost"] = "100"
			if mode == "wrong Job owner" {
				job.OwnerReferences[0].UID = "other-Task"
			}
			if mode == "wrong attempt" {
				job.Labels["tideproject.k8s/attempt"] = "2"
			}
			if mode == "wrong estimate" {
				job.Labels["tideproject.k8s/estimated-cost"] = "250"
			}
			if mode == "deleting Job" {
				job.Finalizers = []string{"fixture/retain-job"}
			}
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "check-pod", Namespace: f.task.Namespace, UID: "late-check-pod", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			podOnly := mode == "late Pod" || mode == "unstarted Pod" || mode == "unrelated Pod"
			if mode == "unrelated Pod" {
				pod.OwnerReferences[0].Name, pod.OwnerReferences[0].UID = "another-job", "another-job-uid"
			}
			if podOnly {
				if err := f.api.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := f.api.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
				if mode == "deleting Job" {
					if err := f.api.Delete(ctx, job); err != nil {
						t.Fatal(err)
					}
				}
			}
			result, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)})
			hold := mode == "unstarted Job" || mode == "unstarted Pod" || mode == "wrong Job owner" || mode == "wrong attempt" || mode == "wrong estimate"
			if hold {
				if err == nil {
					t.Fatal("conflicting check evidence released deleting owner")
				}
			} else if err != nil || mode != "unrelated Pod" && result.RequeueAfter == 0 {
				t.Fatal("late work was not held for cleanup", result, err)
			}
			if mode == "unrelated Pod" {
				if err := f.api.Get(ctx, client.ObjectKeyFromObject(pod), pod); err != nil {
					t.Fatal("cleanup touched unrelated workload", err)
				}
				return
			}
			var current tidev1.Task
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); err != nil {
				t.Fatal("deletion released owner before stop was observed", err)
			}
			if hold || mode == "deleting Job" {
				return
			}
			if _, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)}); err != nil {
				t.Fatal("stopped late work stranded cleanup", err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); !apierrors.IsNotFound(err) {
				t.Fatal("stopped late work retained deleting owner", err)
			}
		})
	}
}

func TestStageTaskCheckDeletionRecoversCommittedCharge(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"unstarted", "running", "retained output", "published output"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newStageTaskCheckDeletionFixture(t, mode)
			lost := errors.New("lost committed independent deletion charge")
			fault := &stageTaskCleanupFaultClient{Client: f.api, lost: lost}
			f.r.Client = fault
			e := f.task.Status.StageCheckExecution
			f.r.Deps.Reservations.ReserveNonExecutorForProject(f.project, e.ID, 100)
			req := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)}
			if _, err := f.r.Reconcile(ctx, req); !errors.Is(err, lost) {
				t.Fatal("write-boundary interruption did not retain original Project charge", err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.PendingUsage == nil {
				t.Fatal("interrupted charge has no recovery evidence", err)
			}
			f.r.Client = f.api
			if _, err := f.r.Reconcile(ctx, req); err != nil {
				t.Fatal("committed check charge recovery stranded deleting Task", err)
			}
			var current tidev1.Task
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); !apierrors.IsNotFound(err) {
				t.Fatal("recovered check charge did not release deleting owner", err)
			}
			want := int64(0)
			if mode == "running" {
				want = 100
			}
			if mode == "retained output" || mode == "published output" {
				want = 13
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || f.project.Status.Budget.CostSpentCents != 37+want || f.project.Status.Budget.PendingUsage != nil || f.r.Deps.Reservations.TotalReservedForProject(f.project) != 0 {
				t.Fatal("recovery duplicated check spend or left a reservation", f.project.Status.Budget, err)
			}
		})
	}
}

func TestStageTaskCheckDeletionFencesTerminalWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckDeletionFixture(t, "running")
	observations := 0
	f.r.Deps.CompletionReader = interceptor.NewClient(f.api, interceptor.Funcs{List: func(ctx context.Context, actual client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if err := actual.List(ctx, list, opts...); err != nil {
			return err
		}
		if _, ok := list.(*corev1.PodList); !ok {
			return nil
		}
		observations++
		if observations != 2 {
			return nil
		}
		var leases coordinationv1.LeaseList
		if err := actual.List(ctx, &leases, client.InNamespace(f.task.Namespace)); err != nil {
			return err
		}
		if len(leases.Items) != 1 {
			return errors.New("fixture did not observe original Project Lease")
		}
		lease := &leases.Items[0]
		lease.Spec.HolderIdentity = new("replacement-holder")
		return actual.Update(ctx, lease)
	}})
	_, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)})
	if !errors.Is(err, stageadmission.ErrAdmissionLeaseLost) || observations != 2 {
		t.Fatal("Project Lease replacement was not detected", observations, err)
	}
	var current tidev1.Task
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); err != nil {
		t.Fatal(err)
	}
	if current.Status.StageCheckExecution.State != stageExecutionRequested || current.Status.StageCheckExecution.FinishedAt != nil || current.Status.StageCheckExecution.Settled {
		t.Fatal("terminal check receipt was written after Project authority was lost")
	}
}

func TestStageTaskCheckDeletionOutputRetentionRequiresCleanupAuthority(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"normal output", "missing cleanup authority", "lost cleanup authority"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			f := newStageTaskCheckDeletionFixture(t, "runtime output")
			out, err := stageadmission.ReadRuntimeTaskCheckOutput(ctx, f.r.StageWorkspaceRoot, f.repo, f.task)
			if err != nil {
				t.Fatal(err)
			}
			writer := stageadmission.TaskCheckOutputWriter{Repository: f.repo, Task: f.task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}
			if mode != "normal output" {
				writer.AllowDeleting = true
			}
			if mode == "missing cleanup authority" {
				writer.CheckCurrent = nil
			}
			if mode == "lost cleanup authority" {
				writer.CheckCurrent = func(context.Context) error { return stageadmission.ErrAdmissionLeaseLost }
			}
			if _, err := writer.Persist(ctx, out); err == nil {
				t.Fatal("deleting owner retained output without authorized cleanup")
			}
			if _, _, err := stageadmission.RecoverTaskCheckOutput(ctx, f.repo, f.task); !errors.Is(err, stageadmission.ErrTaskCheckOutputMissing) {
				t.Fatal("held output write changed retained evidence", err)
			}
		})
	}
}

// An independent check receipt must survive until its own charge is retained.
// There is no executor reservation here: cleanup must inspect both lanes.
func TestStageTaskCheckDeletionRetainsAccounting(t *testing.T) {
	t.Parallel()
	for _, settled := range []bool{false, true} {
		t.Run(map[bool]string{false: "unsettled", true: "unarchived settled"}[settled], func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()
			if err := tidev1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "default", UID: "task-uid", Finalizers: []string{budget.StageTaskAccountingFinalizer}, DeletionTimestamp: &metav1.Time{Time: time.Now()}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}, StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid"}}, Status: tidev1.TaskStatus{StageCheckExecution: &tidev1.StageTaskCheckExecution{ID: "check-fixture", Settled: settled, SettledCostCents: new(int64(13)), Reservation: &tidev1.StagePlannerReservation{Cents: 100}}}}
			c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(task).WithObjects(task).Build()
			if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			r := &TaskReconciler{Client: c, Deps: TaskReconcilerDeps{CompletionReader: c}}
			if err := r.removeStageTaskAccountingProtection(ctx, task, nil); err == nil {
				t.Fatal("cleanup discarded independent check accounting")
			}
			var retained tidev1.Task
			if err := c.Get(ctx, client.ObjectKeyFromObject(task), &retained); err != nil {
				t.Fatal("check receipt was removed", err)
			}
		})
	}
}

func TestStageProjectDeletionHoldsUnprotectedCheck(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "default", UID: "task-uid"}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}, StageRef: &tidev1.TaskStageRef{Name: "parent", UID: "parent-uid"}}, Status: tidev1.TaskStatus{StageCheckExecution: &tidev1.StageTaskCheckExecution{Reservation: &tidev1.StagePlannerReservation{Cents: 100}}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task).Build()
	r := &ProjectReconciler{Client: c, SettlementReader: c}
	if _, err := r.stageProjectDeletionChildren(ctx, project); err == nil {
		t.Fatal("Project deletion discarded unprotected independent check work")
	}
}

// A settled Unknown remains cleanup-authoritative after the current receipt is
// replaced. New admission is disabled and the original parent is absent here.
func TestStageTaskCheckArchivedUnknownCleanupAfterReplacement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckCompletionFixture(t, false, "archived")
	original := f.task.DeepCopy()
	originalCheck := original.Status.StageCheckExecution.DeepCopy()
	owner := tidev1.ScopeRef{Kind: "Task", Name: original.Name, UID: string(original.UID)}
	archive, record, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, original.Namespace, *original.Spec.ProjectRef, owner, originalCheck.ID)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, f.repo, original)
	if err != nil {
		t.Fatal(err)
	}
	f.task, err = (stageadmission.TaskCheckIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil }}).Ensure(ctx, f.task, input, 2, metav1.NewTime(time.Unix(1010, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	replacement := f.task.Status.StageCheckExecution.DeepCopy()
	budgetBefore := f.project.DeepCopy().Status.Budget
	job := suspendedStageTaskCheckTestJob(original)
	job.UID = "late-original-check"
	job.Spec.Suspend = new(false)
	job.Labels["tideproject.k8s/estimated-cost"] = "100"
	if err := f.api.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	if _, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)}); err != nil {
		t.Fatal("original cleanup was stranded behind current admission", err)
	}
	var retainedJob batchv1.Job
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(job), &retainedJob); !apierrors.IsNotFound(err) {
		t.Fatal("replacement lost cleanup authority for the original Unknown Job", err)
	}
	var current tidev1.Task
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(current.Status.StageCheckExecution, replacement) || !reflect.DeepEqual(current.Status.StageExecution, original.Status.StageExecution) || current.Status.LoopStatus.CostCents != 137 {
		t.Fatal("historical cleanup rewrote current execution or original charges")
	}
	if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || !reflect.DeepEqual(f.project.Status.Budget, budgetBefore) {
		t.Fatal("historical cleanup changed Project accounting", err)
	}
	afterRef, after, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, original.Namespace, *original.Spec.ProjectRef, owner, originalCheck.ID)
	if err != nil || !reflect.DeepEqual(afterRef, archive) || !reflect.DeepEqual(after, record) {
		t.Fatal("historical cleanup rewrote original immutable settlement", err)
	}
}

// Incident: every pass of a repaired Task took the Project's admission Lease to look
// for old check work, accepted and superseded Tasks included. It was held for this
// half of the time, and the next check of the Project waited minutes for its turn.
func TestStageTaskCheckFinishedHistoryNeedsNoLease(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	f := newStageTaskCheckCompletionFixture(t, false, "published output")
	check := f.task.Status.StageCheckExecution
	check.Settled, check.SettledCostCents = true, new(int64(13))
	f.task.Status.LoopStatus.CostCents = 50
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	if _, err := (stageadmission.TaskCheckSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, f.repo, f.task)
	if err != nil {
		t.Fatal(err)
	}
	f.task, err = (stageadmission.TaskCheckIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil }}).Ensure(ctx, f.task, input, 2, metav1.NewTime(time.Unix(1010, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	if handled, _, err := f.r.reconcileStageTaskCheckHistoryCleanup(ctx, f.task); handled || err != nil {
		t.Fatalf("a finished history held up its Task: handled=%v err=%v", handled, err)
	}
	var leases coordinationv1.LeaseList
	if err := f.api.List(ctx, &leases); err != nil || len(leases.Items) != 0 {
		t.Fatalf("looking at a finished history took the Project's Lease: %d %v", len(leases.Items), err)
	}
	// A history with a gap still stops the Task.
	f.task.Status.StageCheckExecution.Attempt = 3
	if handled, _, err := f.r.reconcileStageTaskCheckHistoryCleanup(ctx, f.task); !handled || err == nil {
		t.Fatalf("a missing predecessor was accepted: handled=%v err=%v", handled, err)
	}
}

// Only the immutable setup is shared. The fence cases can delete Git
// references, replace owners and lose Leases, so each needs private state.
func (seed *stageTaskCheckDeletionFixture) copyForArchivedCleanup(t *testing.T) *stageTaskCheckDeletionFixture {
	t.Helper()
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS(seed.r.StageWorkspaceRoot)); err != nil {
		t.Fatal(err)
	}
	task, project := seed.task.DeepCopy(), seed.project.DeepCopy()
	repo, err := stageadmission.OpenStageRepository(root, string(project.UID))
	if err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(seed.api.Scheme()).WithInterceptorFuncs(stageDeletionTestInterceptors()).
		WithStatusSubresource(task, project, &batchv1.Job{}).WithObjects(task, project).Build()
	r := &TaskReconciler{Client: api, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: api, Reservations: budget.NewReservationStore()}}
	return &stageTaskCheckDeletionFixture{api: api, repo: repo, task: task, project: project, r: r}
}

func TestStageTaskCheckArchivedCleanupFences(t *testing.T) {
	t.Parallel()
	archived := newStageTaskCheckCompletionFixture(t, false, "archived")
	replacement := archived.copyForArchivedCleanup(t)
	ctx := context.Background()
	input, err := stageadmission.ReadTaskCheckExecutionInput(ctx, replacement.repo, replacement.task)
	if err != nil {
		t.Fatal(err)
	}
	writer := stageadmission.TaskCheckIntentWriter{
		Reader: replacement.api, Status: replacement.api.Status(), Repository: replacement.repo,
		AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid",
		Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil },
	}
	replacement.task, err = writer.Ensure(ctx, replacement.task, input, 2, metav1.NewTime(time.Unix(1010, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"late Pod", "deleting Job", "deleting Task", "wrong owner", "wrong attempt", "wrong estimate", "missing protection", "missing reader", "missing archive", "archive changed before delete", "owner changed before delete", "Lease lost before delete", "lost deletion response", "replaced executor", "replaced executor with check", "current check work"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			seed := replacement
			if mode == "replaced executor" || mode == "replaced executor with check" {
				seed = archived
			}
			f := seed.copyForArchivedCleanup(t)
			original := archived.task.DeepCopy()
			job := suspendedStageTaskCheckTestJob(original)
			job.UID, job.Spec.Suspend = "late-original-check", new(false)
			job.Labels["tideproject.k8s/estimated-cost"] = "100"
			if err := f.api.Create(ctx, job); err != nil {
				t.Fatal(err)
			}
			owner := tidev1.ScopeRef{Kind: "Task", Name: original.Name, UID: string(original.UID)}
			archive, receipt, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, original.Namespace, *original.Spec.ProjectRef, owner, original.Status.StageCheckExecution.ID)
			if err != nil {
				t.Fatal(err)
			}
			name := plumbing.ReferenceName(fmt.Sprintf("refs/tide/task-check-settlements/%x/%x", sha256.Sum256([]byte(owner.UID)), sha256.Sum256([]byte(receipt.Execution.ID))))
			retained, err := f.repo.Reference(name, false)
			if err != nil {
				t.Fatal(err)
			}
			var pod *corev1.Pod
			var currentJob *batchv1.Job
			wantError := false
			switch mode {
			case "late Pod":
				pod = &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "late-original-pod", Namespace: job.Namespace, UID: "late-original-pod", OwnerReferences: []metav1.OwnerReference{{APIVersion: batchv1.SchemeGroupVersion.String(), Kind: "Job", Name: job.Name, UID: job.UID, Controller: new(true)}}}}
				if err := f.api.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			case "deleting Job":
				job.Finalizers = []string{"fixture/retained"}
				if err := f.api.Update(ctx, job); err != nil {
					t.Fatal(err)
				}
				if err := f.api.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "deleting Task":
				if err := f.api.Delete(ctx, f.task); err != nil {
					t.Fatal(err)
				}
			case "wrong owner", "wrong attempt", "wrong estimate":
				switch mode {
				case "wrong owner":
					job.OwnerReferences[0].UID = "another-Task"
				case "wrong attempt":
					job.Labels["tideproject.k8s/attempt"] = "2"
				default:
					job.Labels["tideproject.k8s/estimated-cost"] = "99"
				}
				if err := f.api.Update(ctx, job); err != nil {
					t.Fatal(err)
				}
				wantError = true
			case "missing protection":
				f.task.Finalizers = nil
				if err := f.api.Update(ctx, f.task); err != nil {
					t.Fatal(err)
				}
				wantError = true
			case "missing reader":
				f.r.Deps.CompletionReader, wantError = nil, true
			case "missing archive":
				if err := f.repo.Storer.RemoveReference(name); err != nil {
					t.Fatal(err)
				}
				wantError = true
			case "archive changed before delete", "owner changed before delete", "Lease lost before delete":
				reads := 0
				f.r.Deps.CompletionReader = interceptor.NewClient(f.api, interceptor.Funcs{Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
					if err := c.Get(ctx, key, obj, opts...); err != nil {
						return err
					}
					if _, ok := obj.(*batchv1.Job); !ok || key != client.ObjectKeyFromObject(job) {
						return nil
					}
					reads++
					if reads != 3 {
						return nil
					}
					switch mode {
					case "archive changed before delete":
						return f.repo.Storer.RemoveReference(name)
					case "owner changed before delete":
						var task tidev1.Task
						if err := c.Get(ctx, client.ObjectKeyFromObject(f.task), &task); err != nil {
							return err
						}
						task.Annotations = map[string]string{"fixture/change": "observed"}
						return c.Update(ctx, &task)
					default:
						var leases coordinationv1.LeaseList
						if err := c.List(ctx, &leases, client.InNamespace(f.project.Namespace)); err != nil {
							return err
						}
						if len(leases.Items) != 1 {
							return fmt.Errorf("fixture expected its original cleanup Lease")
						}
						leases.Items[0].Spec.HolderIdentity = new("replacement-holder")
						return c.Update(ctx, &leases.Items[0])
					}
				}})
				wantError = true
			case "lost deletion response":
				lost := false
				f.r.Client = interceptor.NewClient(f.api, interceptor.Funcs{Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
					if err := c.Delete(ctx, obj, opts...); err != nil {
						return err
					}
					if obj.GetUID() == job.UID && !lost {
						lost = true
						return errors.New("lost committed historical deletion response")
					}
					return nil
				}})
				wantError = true
			case "replaced executor", "replaced executor with check":
				e, err := stageadmission.NewTaskExecution(f.task, original.Status.StageExecution.Input, 2, metav1.NewTime(time.Unix(1011, 0).UTC()))
				if err != nil {
					t.Fatal(err)
				}
				f.task, err = (stageadmission.TaskExecutionStore{Reader: f.api, Status: f.api.Status(), Repository: f.repo, Check: func(context.Context, *tidev1.Task, *tidev1.StageTaskExecution) error { return nil }}).Write(ctx, f.task, e)
				if err != nil {
					t.Fatal(err)
				}
				if mode == "replaced executor with check" {
					prepareReplacementExecutorCheckForCleanup(t, f)
				}
			case "current check work":
				e := f.task.Status.StageCheckExecution
				e.Reservation = &tidev1.StagePlannerReservation{Cents: 10, ReservedAt: metav1.NewTime(time.Unix(1011, 0).UTC())}
				e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1012, 0).UTC()))
				if err := f.api.Status().Update(ctx, f.task); err != nil {
					t.Fatal(err)
				}
				currentJob = suspendedStageTaskCheckTestJob(f.task)
				currentJob.UID = "current-check"
				if err := f.api.Create(ctx, currentJob); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), f.task); err != nil {
				t.Fatal(err)
			}
			before := f.task.DeepCopy()
			budgetBefore := f.project.DeepCopy().Status.Budget
			if f.r.Deps.CompletionReader != nil {
				if _, err := f.r.stageTaskCheckAccountingIdentity(ctx, original); err == nil {
					t.Fatal("current-attempt identity accepted a replaced receipt")
				}
			}
			result, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)})
			rejected := err != nil
			if mode == "owner changed before delete" {
				// A new owner version is an observation race: it polls one
				// fresh read later and never deletes on the stale observation.
				rejected = err == nil && result.RequeueAfter == time.Second
			}
			if wantError != rejected {
				t.Fatal("cleanup fence or authorized recovery differed", result, err)
			}
			var remaining batchv1.Job
			getErr := f.api.Get(ctx, client.ObjectKeyFromObject(job), &remaining)
			retainedWork := wantError && mode != "lost deletion response" || mode == "deleting Job"
			if retainedWork && getErr != nil || !retainedWork && !apierrors.IsNotFound(getErr) {
				t.Fatal("historical cleanup changed an unauthenticated target or left original work", getErr)
			}
			if mode == "deleting Job" && result.RequeueAfter == 0 {
				t.Fatal("deleting work was treated as stopped")
			}
			if pod != nil {
				if err := f.api.Get(ctx, client.ObjectKeyFromObject(pod), &corev1.Pod{}); !apierrors.IsNotFound(err) {
					t.Fatal("historical verifier Pod remained active", err)
				}
			}
			if currentJob != nil {
				if err := f.api.Get(ctx, client.ObjectKeyFromObject(currentJob), &batchv1.Job{}); err != nil {
					t.Fatal("historical cleanup removed current verifier work", err)
				}
			}
			var current tidev1.Task
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); err != nil || !reflect.DeepEqual(current.Status.StageExecution, before.Status.StageExecution) || !reflect.DeepEqual(current.Status.StageCheckExecution, before.Status.StageCheckExecution) || current.Status.LoopStatus.CostCents != before.Status.LoopStatus.CostCents {
				t.Fatal("historical cleanup changed current receipts or charges", err)
			}
			if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.project), f.project); err != nil || !reflect.DeepEqual(f.project.Status.Budget, budgetBefore) {
				t.Fatal("historical cleanup changed the Project ledger", err)
			}
			if mode == "missing archive" || mode == "archive changed before delete" {
				if err := f.repo.Storer.SetReference(retained); err != nil {
					t.Fatal(err)
				}
			}
			afterRef, after, err := stageadmission.ReadTaskCheckSettlement(ctx, f.repo, original.Namespace, *original.Spec.ProjectRef, owner, receipt.Execution.ID)
			if err != nil || !reflect.DeepEqual(archive, afterRef) || !reflect.DeepEqual(receipt, after) {
				t.Fatal("historical cleanup rewrote immutable original evidence", err)
			}
			if mode == "lost deletion response" || mode == "deleting Task" {
				if _, err := f.r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(f.task)}); err != nil {
					t.Fatal("cleanup could not recover the committed deletion", err)
				}
				if mode == "deleting Task" {
					if err := f.api.Get(ctx, client.ObjectKeyFromObject(f.task), &current); !apierrors.IsNotFound(err) {
						t.Fatal("stopped archived work stranded its deleting owner", err)
					}
				}
			}
		})
	}
}

func prepareReplacementExecutorCheckForCleanup(t *testing.T, f *stageTaskCheckDeletionFixture) {
	t.Helper()
	ctx := context.Background()
	e := f.task.Status.StageExecution
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 100, ReservedAt: metav1.NewTime(time.Unix(1012, 0).UTC())}
	e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1013, 0).UTC()))
	e.JobUID, e.State = "replacement-executor", stageExecutionRunning
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	e = f.task.Status.StageExecution
	input, err := stageadmission.ReadTaskExecutionInput(ctx, f.repo, f.task)
	if err != nil {
		t.Fatal(err)
	}
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(f.task.UID), AttemptID: e.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Unix(1014, 0).UTC(), Git: &dispatch.GitOutput{HeadSHA: input.BaseCommit}, Usage: dispatch.Usage{EstimatedCostCents: 37}}
	output, err := (stageadmission.TaskOutputWriter{Repository: f.repo, Task: f.task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out)
	if err != nil {
		t.Fatal(err)
	}
	e.Output, e.State, e.FinishedAt = output, stageExecutionCompleted, new(metav1.NewTime(out.CompletedAt))
	e.Settled, e.SettledCostCents = true, new(int64(37))
	f.task.Status.LoopStatus.CostCents = 174
	if err := f.api.Status().Update(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	if _, err := (stageadmission.TaskSettlementWriter{Reader: f.api, Repository: f.repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task) error { return nil }}).Persist(ctx, f.task); err != nil {
		t.Fatal(err)
	}
	f.project.Status.Budget.CostSpentCents = 174
	if err := f.api.Status().Update(ctx, f.project); err != nil {
		t.Fatal(err)
	}
	checkInput, err := stageadmission.NewTaskCheckInput(ctx, f.repo, f.task, input.BaseCommit, input.Provider, input.Image, input.Caps)
	if err != nil {
		t.Fatal(err)
	}
	f.task, err = (stageadmission.TaskCheckIntentWriter{Reader: f.api, Status: f.api.Status(), Repository: f.repo, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", Check: func(context.Context, *tidev1.Task, *stageadmission.TaskCheckInput) error { return nil }}).Ensure(ctx, f.task, checkInput, 2, metav1.NewTime(time.Unix(1015, 0).UTC()))
	if err != nil {
		t.Fatal(err)
	}
}
