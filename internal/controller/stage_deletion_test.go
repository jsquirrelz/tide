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
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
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

func TestStageDeletionSettlesBeforeRemovingProtection(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"prepared", "unknown reservation", "unstarted"} {
		t.Run(scenario, func(t *testing.T) {
			reserved := scenario != "prepared"
			ctx := context.Background()
			scheme := runtime.NewScheme()
			for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme, coordinationv1.AddToScheme} {
				if err := add(scheme); err != nil {
					t.Fatal(err)
				}
			}
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid"}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
			scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid", Finalizers: []string{budget.StageAccountingFinalizer}, DeletionTimestamp: &metav1.Time{Time: time.Now()}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}}
			store := budget.NewReservationStore()
			if reserved {
				scope.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: "execution-id", JobName: "execution-id", OwnerUID: string(scope.UID), State: "Unknown", RequestedAt: metav1.NewTime(time.Unix(1000, 0)), FinishedAt: &metav1.Time{Time: time.Unix(1002, 0)}, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}
				if scenario == "unstarted" {
					scope.Status.PlannerExecution.State = "Requested"
					scope.Status.PlannerExecution.FinishedAt = nil
				}
				store.ReserveForProject(project, "execution-id", 250)
				project.Finalizers = []string{budget.ProjectAccountingFinalizer}
				project.Annotations = map[string]string{budget.StageBypassClaimAnnotation: string(project.UID) + "/" + string(scope.UID) + "/execution-id"}
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(stageDeletionTestInterceptors()).WithStatusSubresource(project, scope).WithObjects(project, scope).Build()
			r := &StageReconciler{Client: c, APIReader: c, Deps: PlannerReconcilerDeps{Reservations: store}}
			if scenario == "unknown reservation" {
				lease, err := (stageadmission.AdmissionLeaseStore{Reader: c, Writer: c}).Acquire(ctx, project, "in-flight-admission")
				if err != nil {
					t.Fatal(err)
				}
				// Contention is a prompt retry, not an error backoff.
				if result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err != nil || result.RequeueAfter != time.Second {
					t.Fatalf("deletion bypassed active admission: %+v, %v", result, err)
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal("deletion removed protected Stage", err)
				}
				if err := lease.Release(ctx); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}); err != nil {
				t.Fatal(err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); !apierrors.IsNotFound(err) {
				t.Fatalf("settled deletion retained finalizer: %v", err)
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(project), project); err != nil {
				t.Fatal(err)
			}
			if project.Annotations[budget.StageBypassClaimAnnotation] != "" {
				t.Fatal("settled Stage deletion retained its bypass claim")
			}
			want := int64(0)
			if reserved && scenario != "unstarted" {
				want = 250
			}
			if project.Status.Budget.CostSpentCents != want || project.Status.Budget.PendingUsage != nil || store.TotalReserved() != 0 {
				t.Fatalf("deletion lost accounting: %+v", project.Status.Budget)
			}
		})
	}
}

func TestStageProjectDeletionWaitsForPlannerAndPods(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme, coordinationv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid", Finalizers: []string{projectFinalizer}, DeletionTimestamp: &metav1.Time{Time: time.Now()}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	id := "tide-stage-plan-" + strings.Repeat("a", 40)
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid", Finalizers: []string{budget.StageAccountingFinalizer}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{ID: id, JobName: id, JobUID: "job-uid", Attempt: 1, OwnerUID: "stage-uid", State: "Running", RequestedAt: metav1.NewTime(time.Unix(1000, 0)), DispatchStartedAt: &metav1.Time{Time: time.Unix(1001, 0)}, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: metav1.NewTime(time.Unix(1001, 0))}}}}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: id, Namespace: scope.Namespace, UID: "job-uid", Labels: map[string]string{"tideproject.k8s/project-uid": string(project.UID), "tideproject.k8s/task-uid": string(scope.UID), "tideproject.k8s/role": "planner", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "250"}, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(scope, tidev1.GroupVersion.WithKind("Stage"))}}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "planner-pod", Namespace: scope.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(stageDeletionTestInterceptors()).WithStatusSubresource(project, scope).WithObjects(project, scope, job, pod).Build()
	pr := &ProjectReconciler{Client: c, SettlementReader: c}
	sr := &StageReconciler{Client: c, APIReader: c}
	preq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(project)}
	sreq := ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)}
	if result, err := pr.Reconcile(ctx, preq); err != nil || result.RequeueAfter == 0 {
		t.Fatalf("Project did not wait for Stages: %v", err)
	}
	if _, err := sr.Reconcile(ctx, sreq); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(job), job); !apierrors.IsNotFound(err) {
		t.Fatal("planner Job was not cancelled", err)
	}
	if result, err := sr.Reconcile(ctx, sreq); err != nil || result.RequeueAfter == 0 {
		t.Fatalf("Stage did not wait for active Pod: %v", err)
	}
	if err := c.Get(ctx, preq.NamespacedName, project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.CostSpentCents != 0 {
		t.Fatal("settled before active Pod stopped")
	}
	if err := c.Delete(ctx, pod); err != nil {
		t.Fatal(err)
	}
	if _, err := sr.Reconcile(ctx, sreq); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, preq.NamespacedName, project); err != nil {
		t.Fatal(err)
	}
	if project.Status.Budget.CostSpentCents != 250 || project.Status.Budget.PendingUsage != nil {
		t.Fatal("Project lost cancelled attempt cost")
	}
	if _, err := pr.Reconcile(ctx, preq); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(ctx, preq.NamespacedName, project); !apierrors.IsNotFound(err) {
		t.Fatal("settled Project cleanup did not finish", err)
	}
}

func stageDeletionTestInterceptors() interceptor.Funcs {
	return interceptor.Funcs{Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
		if _, ok := obj.(*coordinationv1.Lease); ok && obj.GetUID() == "" {
			obj.SetUID("fixture-lease-uid")
		}
		return c.Create(ctx, obj, opts...)
	}}
}

type stageDeleteCountClient struct {
	client.Client
	deletes int
}

func (c *stageDeleteCountClient) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	c.deletes++
	return c.Client.Delete(ctx, obj, opts...)
}

func TestStageDeletionWaitsForAlreadyDeletingJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	_, c, scope, job := stageStartFixture(t)
	job.Finalizers = []string{"fixture-retention"}
	if err := c.Update(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, job); err != nil {
		t.Fatal(err)
	}
	if err := c.Delete(ctx, scope); err != nil {
		t.Fatal(err)
	}
	writer := &stageDeleteCountClient{Client: c}
	r := &StageReconciler{Client: writer, APIReader: c}
	result, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(scope)})
	if err != nil || result.RequeueAfter == 0 || writer.deletes != 0 {
		t.Fatalf("cleanup changed an in-progress deletion: %v, deletes=%d", err, writer.deletes)
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if scope.Status.PlannerExecution.Settled {
		t.Fatal("settled before Job deletion completed")
	}
}
