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
	"reflect"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

// Protected retained-input fixture, without current parent/admission or worker.
func stageTaskExpiryFixture(t *testing.T) (*TaskReconciler, client.WithWatch, *tidev1.Task, *tidev1.Project, *batchv1.Job, *gogit.Repository) {
	t.Helper()
	_, c, task := stageTaskBindFixture(t)
	if err := coordinationv1.AddToScheme(c.Scheme()); err != nil {
		t.Fatal(err)
	}
	root, repo, ref := stageTaskCleanupInput(t, task)
	e, err := stageadmission.NewTaskExecution(task, ref, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: e.RequestedAt}
	e.DispatchStartedAt = new(metav1.NewTime(time.Unix(1001, 0)))
	e.State, e.JobUID = stageExecutionRunning, "original-expired-executor"
	task.Status.StageExecution = e
	project := &tidev1.Project{}
	if err := c.Get(context.Background(), client.ObjectKey{Namespace: task.Namespace, Name: task.Spec.ProjectRef.Name}, project); err != nil {
		t.Fatal(err)
	}
	api := fake.NewClientBuilder().WithScheme(c.Scheme()).WithInterceptorFuncs(stageDeletionTestInterceptors()).WithStatusSubresource(task, project, &batchv1.Job{}).WithObjects(task, project).Build()
	job := suspendedStageTaskTestJob(task)
	job.UID = types.UID(e.JobUID)
	if err := api.Create(context.Background(), job); err != nil {
		t.Fatal(err)
	}
	if err := api.Get(context.Background(), client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	store := budget.NewReservationStore()
	store.ReserveForProject(project, e.ID, 250)
	r := &TaskReconciler{Client: api, StageWorkspaceRoot: root, Deps: TaskReconcilerDeps{CompletionReader: api, Reservations: store}}
	return r, api, task, project, job, repo
}

func reconcileTaskExpiry(t *testing.T, r *TaskReconciler, api client.Client, task *tidev1.Task, n int) {
	t.Helper()
	for range n {
		if _, _, err := r.reconcileStageTaskCompletion(context.Background(), task); err != nil {
			t.Fatal(err)
		}
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
	}
}

func TestStageTaskActivationExpirySettlesOriginalOnce(t *testing.T) {
	t.Parallel()
	r, api, task, project, job, repo := stageTaskExpiryFixture(t)
	ctx := context.Background()
	original := task.Status.StageExecution.DeepCopy()
	reconcileTaskExpiry(t, r, api, task, 4)
	e := task.Status.StageExecution
	if e.State != stageExecutionUnknown || !e.Settled || e.FinishedAt == nil || e.Output != nil || e.SettledCostCents == nil || *e.SettledCostCents != 250 {
		t.Fatal("expired suspended executor remains stranded instead of conservatively settled Unknown")
	}
	if e.ID != original.ID || e.JobUID != original.JobUID || e.Input != original.Input || e.Parent != original.Parent || e.Attempt != original.Attempt || !e.RequestedAt.Equal(&original.RequestedAt) || !e.DispatchStartedAt.Equal(original.DispatchStartedAt) || !reflect.DeepEqual(e.Reservation, original.Reservation) {
		t.Fatal("expiry changed original identity or clocks")
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(job), job); !apierrors.IsNotFound(err) {
		t.Fatal("expired original Job not stopped", err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 250 || project.Status.Budget.PendingUsage != nil || project.Status.Budget.UnknownCostDispatches != 1 {
		t.Fatal("expiry lost unique conservative debit", err)
	}
	_, record, err := stageadmission.ReadTaskSettlement(ctx, repo, task.Namespace, *task.Spec.ProjectRef, tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}, e.ID)
	if err != nil || !reflect.DeepEqual(record.Execution, *e) {
		t.Fatal("expiry lost immutable original archive", err)
	}
	if r.Deps.Reservations.ReservedFor(e.ID) != 0 || task.Status.Phase != "" {
		t.Fatal("expiry accepted work or retained completed accounting")
	}
}

func TestStageTaskActivationExpiryRoutesBeforeNewAdmission(t *testing.T) {
	t.Parallel()
	r, api, task, _, _, _ := stageTaskExpiryFixture(t)
	r.StageTaskDispatchEnabled = true
	// Deliberately unavailable new-worker configuration must not consume cleanup.
	for range 4 {
		if _, err := r.reconcileStageTaskAdmission(context.Background(), task); err != nil {
			t.Fatal("expired cleanup reached new-admission gate", err)
		}
		if err := api.Get(context.Background(), client.ObjectKeyFromObject(task), task); err != nil {
			t.Fatal(err)
		}
	}
	if task.Status.StageExecution.State != stageExecutionUnknown || !task.Status.StageExecution.Settled {
		t.Fatal("expired admission did not complete original accounting")
	}
}

func TestStageTaskActivationExpiryPreservesOtherAuthority(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"current window", "activated", "resuspended activated", "controlling Pod", "retained output", "changed input", "changed parent", "start evidence", "active evidence", "terminal evidence", "wrong owner", "wrong estimate", "wrong UID", "ambiguous Pod"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			r, api, task, project, job, _ := stageTaskExpiryFixture(t)
			ctx := context.Background()
			switch mode {
			case "current window":
				task.Status.StageExecution.DispatchStartedAt = new(metav1.Now())
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "changed input":
				task.Status.StageExecution.Input.SHA256 = strings.Repeat("e", 64)
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "changed parent":
				task.Spec.StageRef.UID = "changed-parent"
				if err := api.Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "retained output":
				out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: task.Status.StageExecution.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 37}}
				repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out); err != nil {
					t.Fatal(err)
				}
			case "controlling Pod":
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "original-pod", Namespace: task.Namespace, UID: "pod", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
				if err := api.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			case "activated":
				job.Spec.Suspend = new(false)
				job.Annotations = map[string]string{stageJobActivatedAnnotation: string(job.UID)}
			case "resuspended activated":
				job.Annotations = map[string]string{stageJobActivatedAnnotation: string(job.UID)}
			case "start evidence":
				job.Status.StartTime = new(metav1.Now())
			case "active evidence":
				job.Status.Active = 1
			case "terminal evidence":
				job.Status.Succeeded = 1
			case "wrong owner":
				job.OwnerReferences[0].UID = "different"
			case "wrong estimate":
				job.Labels["tideproject.k8s/estimated-cost"] = "251"
			case "wrong UID":
				task.Status.StageExecution.JobUID = "other"
				if err := api.Status().Update(ctx, task); err != nil {
					t.Fatal(err)
				}
			case "ambiguous Pod":
				pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "ambiguous", Namespace: task.Namespace, UID: "pod", Labels: map[string]string{"job-name": job.Name}}}
				if err := api.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			}
			status := job.Status.DeepCopy()
			if err := api.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			job.Status = *status
			if err := api.Status().Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			original := task.Status.StageExecution.DeepCopy()
			_, _, _ = r.reconcileStageTaskCompletion(ctx, task)
			if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil || !reflect.DeepEqual(original, task.Status.StageExecution) {
				t.Fatal("expiry overrode protected work", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || !job.DeletionTimestamp.IsZero() {
				t.Fatal("expiry stopped work without authority", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 0 {
				t.Fatal("held work charged", err)
			}
		})
	}
}

func TestStageTaskActivationExpiryWaitsForStoppingAndLatePod(t *testing.T) {
	t.Parallel()
	r, api, task, project, job, _ := stageTaskExpiryFixture(t)
	ctx := context.Background()
	job.Finalizers = []string{"fixture/retain"}
	if err := api.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	reconcileTaskExpiry(t, r, api, task, 2)
	if task.Status.StageExecution.State != stageExecutionUnknown || task.Status.StageExecution.Settled {
		t.Fatal("expiry failed to retain unsettled Unknown while deletion waits")
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.DeletionTimestamp.IsZero() {
		t.Fatal("original deletion not requested", err)
	}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "late", Namespace: task.Namespace, UID: "late-pod", Finalizers: []string{"fixture/retain"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	if err := api.Create(ctx, pod); err != nil {
		t.Fatal(err)
	}
	job.Finalizers = nil
	if err := api.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	r.Deps.Reservations = budget.NewReservationStore() // restart local accounting
	reconcileTaskExpiry(t, r, api, task, 2)
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 0 || task.Status.StageExecution.Settled {
		t.Fatal("late deleting Pod released accounting", err)
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(pod), pod); err != nil || pod.DeletionTimestamp.IsZero() {
		t.Fatal("late original Pod not stopped", err)
	}
	pod.Finalizers = nil
	if err := api.Update(ctx, pod); err != nil {
		t.Fatal(err)
	}
	reconcileTaskExpiry(t, r, api, task, 4)
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 250 || !task.Status.StageExecution.Settled {
		t.Fatal("stopped original not settled", err)
	}
	if stageTaskRepairSource(task) != nil {
		t.Fatal("deleting a late executor Pod must not restore retry eligibility")
	}
}

func TestStageTaskActivationExpiryLostWrites(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"unknown before", "unknown after", "delete", "charge", "acknowledgement"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			r, api, task, project, job, _ := stageTaskExpiryFixture(t)
			ctx := context.Background()
			lost := errors.New("lost expiry response")
			switch boundary {
			case "unknown before", "unknown after":
				r.Client = &stageBindFaultClient{Client: api, target: 1, after: boundary == "unknown after", failure: lost}
			case "delete":
				r.Client = &stageTaskCheckExpiryDeleteFault{Client: api, lost: lost}
			default:
				reconcileTaskExpiry(t, r, api, task, 1)
				if boundary == "charge" {
					r.Client = &stageTaskCleanupFaultClient{Client: api, lost: lost}
				} else {
					r.Client = &stageTaskPendingClearFault{Client: api, lost: lost}
				}
			}
			if _, _, err := r.reconcileStageTaskCompletion(ctx, task); !errors.Is(err, lost) {
				t.Fatal("required write cut did not execute", err)
			}
			if err := api.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
				t.Fatal(err)
			}
			if boundary == "unknown before" || boundary == "unknown after" {
				if err := api.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || !job.DeletionTimestamp.IsZero() {
					t.Fatal("failed Unknown response continued stopping", err)
				}
			}
			r.Client = api
			r.Deps.Reservations = budget.NewReservationStore()
			reconcileTaskExpiry(t, r, api, task, 5)
			if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 250 || project.Status.Budget.UnknownCostDispatches != 1 || project.Status.Budget.PendingUsage != nil {
				t.Fatal("interrupted expiry changed charge uniqueness", err)
			}
		})
	}
}

func TestStageTaskActivationExpiryBoundary(t *testing.T) {
	t.Parallel()
	stamp := metav1.NewTime(time.Unix(1000, 0))
	e := &tidev1.StageTaskExecution{DispatchStartedAt: &stamp}
	for _, tc := range []struct {
		name string
		now  time.Time
		want bool
	}{{"before", stamp.Add(stageJobActivationWindow - time.Nanosecond), false}, {"exact", stamp.Add(stageJobActivationWindow), true}, {"after", stamp.Add(stageJobActivationWindow + time.Nanosecond), true}} {
		t.Run(tc.name, func(t *testing.T) {
			if got := stageTaskActivationExpired(e, tc.now); got != tc.want {
				t.Fatal("original five-minute boundary differs", got)
			}
		})
	}
	if stageTaskActivationExpired(nil, time.Now()) || stageTaskActivationExpired(&tidev1.StageTaskExecution{}, time.Now()) {
		t.Fatal("absent original clock fabricated expiry")
	}
}

func TestStageTaskActivationExpiryLateOutputCannotRevokeUnknown(t *testing.T) {
	t.Parallel()
	r, api, task, project, _, repo := stageTaskExpiryFixture(t)
	ctx := context.Background()
	reconcileTaskExpiry(t, r, api, task, 1)
	if task.Status.StageExecution.State != stageExecutionUnknown {
		t.Fatal("expiry did not commit Unknown")
	}
	original := task.Status.StageExecution.DeepCopy()
	out := dispatch.EnvelopeOut{APIVersion: dispatch.APIVersionV1Alpha1, Kind: dispatch.KindTaskEnvelopeOut, TaskUID: string(task.UID), AttemptID: task.Status.StageExecution.ID, TerminalReason: dispatch.TerminalReasonCompleted, CompletedAt: time.Now().UTC(), Usage: dispatch.Usage{EstimatedCostCents: 1}}
	if _, err := (stageadmission.TaskOutputWriter{Repository: repo, Task: task, AuthorName: "Fixture", AuthorEmail: "fixture@example.invalid", CheckCurrent: func(context.Context) error { return nil }}).Persist(ctx, out); err != nil {
		t.Fatal(err)
	}
	reconcileTaskExpiry(t, r, api, task, 4)
	e := task.Status.StageExecution
	if e.State != stageExecutionUnknown || e.Output != nil || !e.FinishedAt.Equal(original.FinishedAt) || e.SettledCostCents == nil || *e.SettledCostCents != 250 {
		t.Fatal("late output revoked immutable conservative decision")
	}
	if err := api.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil || project.Status.Budget.CostSpentCents != 250 {
		t.Fatal("late output fabricated refund", err)
	}
	if err := r.checkExpiredTaskRetry(ctx, repo, task); err == nil {
		t.Fatal("late output must prevent replacement")
	}
}

func TestStageTaskActivationExpiryRetainsRetryEvidence(t *testing.T) {
	r, api, task, _, _, repo := stageTaskExpiryFixture(t)
	if stageTaskRepairSource(task) != nil {
		t.Fatal("a running attempt may not be replaced")
	}
	reconcileTaskExpiry(t, r, api, task, 4)
	source := stageTaskRepairSource(task)
	if source == nil {
		t.Fatal("no retry for a settled executor whose original Job never activated")
	}
	if err := r.checkExpiredTaskRetry(t.Context(), repo, task); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"settled", "expiry"} {
		unsafe := task.DeepCopy()
		if field == "settled" {
			unsafe.Status.StageExecution.Settled = false
		} else {
			unsafe.Status.StageExecution.ActivationExpired = false
		}
		if stageTaskRepairSource(unsafe) != nil {
			t.Fatalf("allowed retry without %s", field)
		}
	}
	repair, err := stageadmission.ReadTaskRepair(context.Background(), repo, task, *source)
	if err != nil {
		t.Fatal(err)
	}
	input, err := stageadmission.ReadTaskExecutionInput(context.Background(), repo, task)
	if err != nil || repair.StartCommit != input.StartCommit() || repair.ExecutorID != task.Status.StageExecution.ID ||
		repair.CheckID != "" || len(repair.Findings) == 0 {
		t.Fatalf("unsafe retry source: %+v, %v", repair, err)
	}
}
