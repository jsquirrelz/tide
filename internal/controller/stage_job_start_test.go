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
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	. "github.com/onsi/gomega"
	batchv1 "k8s.io/api/batch/v1"
	coordinationv1 "k8s.io/api/coordination/v1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func suspendedStageTestJob(scope *tidev1.Stage) *batchv1.Job {
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: scope.Status.PlannerExecution.ID, Namespace: scope.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(scope, tidev1.GroupVersion.WithKind("Stage"))}, Labels: map[string]string{"tideproject.k8s/project-uid": scope.Spec.ProjectRef.UID, "tideproject.k8s/task-uid": string(scope.UID), "tideproject.k8s/role": "planner", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "250"}}, Spec: batchv1.JobSpec{Suspend: new(true), Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{{Name: "fixture", Image: "busybox:stable", Command: []string{"true"}}}}}}}
}

func stageStartFixture(t *testing.T) (stagePlannerJobStarter, client.WithWatch, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, coordinationv1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	p := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid", Finalizers: []string{budget.ProjectAccountingFinalizer}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	scope := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "stage", Namespace: "default", UID: "stage-uid", Finalizers: []string{budget.StageAccountingFinalizer}}, Spec: tidev1.StageSpec{ProjectRef: tidev1.ScopeRef{Kind: "Project", Name: p.Name, UID: string(p.UID)}}}
	id := "tide-stage-plan-" + strings.Repeat("a", 40)
	stamp := metav1.NewTime(time.Unix(1000, 0))
	scope.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: id, JobName: id, OwnerUID: string(scope.UID), Attempt: 1, State: stageExecutionRunning, JobUID: "job-uid", RequestedAt: stamp, DispatchStartedAt: &stamp, Reservation: &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: stamp}}
	job := suspendedStageTestJob(scope)
	job.UID = "job-uid"
	c := fake.NewClientBuilder().WithScheme(scheme).WithInterceptorFuncs(stageDeletionTestInterceptors()).WithStatusSubresource(scope, p).WithObjects(scope, p, job).Build()
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if err := c.Get(context.Background(), client.ObjectKeyFromObject(job), job); err != nil {
		t.Fatal(err)
	}
	return stagePlannerJobStarter{Reader: c, Writer: c, Check: func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error { return nil }}, c, scope, job
}

func TestStageJobStartRejectsUnboundAndStaleWork(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"unbound", "hold", "stale Stage", "stale Job", "deleting Stage", "missing Job", "wrong Project", "missing reservation", "unmarked active"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			starter, c, scope, job := stageStartFixture(t)
			switch scenario {
			case "unbound":
				scope.Status.PlannerExecution.JobUID = ""
				if err := c.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "unmarked active":
				job.Spec.Suspend = new(false)
				if err := c.Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "hold":
				starter.Check = func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error { return errors.New("held") }
			case "stale Stage":
				scope.ResourceVersion = "stale"
			case "stale Job":
				job.ResourceVersion = "stale"
			case "deleting Stage":
				if err := c.Delete(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "missing Job":
				if err := c.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "wrong Project":
				scope.Spec.ProjectRef.UID = "other"
				if err := c.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "missing reservation":
				scope.Status.PlannerExecution.Reservation = nil
				if err := c.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := starter.Start(ctx, scope, job); err == nil {
				t.Fatal("unsafe activation accepted")
			}
			var actual batchv1.Job
			if err := c.Get(ctx, client.ObjectKeyFromObject(job), &actual); err == nil {
				if (actual.Spec.Suspend == nil || !*actual.Spec.Suspend) && scenario != "unmarked active" {
					t.Fatal("unsafe Job started")
				}
			} else if !apierrors.IsNotFound(err) {
				t.Fatal(err)
			}
		})
	}
}

type stageStartFaultWriter struct {
	client.Client
	after   bool
	failure error
	patches int
	before  func() error
}

func (w *stageStartFaultWriter) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	w.patches++
	if w.before != nil {
		if err := w.before(); err != nil {
			return err
		}
	}
	if w.after || w.failure == nil {
		if err := w.Client.Patch(ctx, obj, patch, opts...); err != nil {
			return err
		}
	}
	return w.failure
}

func TestStageJobStartLostResponseAndDeletionFence(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"before commit", "after commit", "deleted at patch", "replaced at patch"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			starter, c, scope, job := stageStartFixture(t)
			lost := errors.New("lost response")
			writer := &stageStartFaultWriter{Client: c, failure: lost, after: scenario == "after commit"}
			starter.Writer = writer
			if scenario == "deleted at patch" || scenario == "replaced at patch" {
				writer.failure = nil
				writer.before = func() error {
					if err := c.Delete(ctx, job); err != nil {
						return err
					}
					if scenario == "replaced at patch" {
						replacement := job.DeepCopy()
						replacement.UID = "replacement"
						replacement.ResourceVersion = ""
						return c.Create(ctx, replacement)
					}
					return nil
				}
			}
			if _, err := starter.Start(ctx, scope, job); err == nil {
				t.Fatal("fault did not interrupt activation")
			}
			if scenario == "deleted at patch" || scenario == "replaced at patch" {
				var actual batchv1.Job
				err := c.Get(ctx, client.ObjectKeyFromObject(job), &actual)
				if scenario == "deleted at patch" {
					if !apierrors.IsNotFound(err) {
						t.Fatal("activation recreated deleted Job", err)
					}
				} else if err != nil || actual.UID != "replacement" || actual.Spec.Suspend == nil || !*actual.Spec.Suspend {
					t.Fatal("activation touched replacement", err)
				}
				return
			}
			writer.failure = nil
			actual, err := starter.Start(ctx, scope, job)
			if err != nil {
				t.Fatal(err)
			}
			if actual.Spec.Suspend == nil || *actual.Spec.Suspend {
				t.Fatal("retry failed to recover activation")
			}
			want := 2
			if scenario == "after commit" {
				want = 1
			}
			if writer.patches != want {
				t.Fatal("retry repeated committed activation")
			}
		})
	}
}

func assertStageJobStartAPI(ctx context.Context, scope *tidev1.Stage, project *tidev1.Project) {
	job := suspendedStageTestJob(scope)
	defer func() {
		if job.UID != "" {
			Expect(client.IgnoreNotFound(k8sClient.Delete(ctx, job, client.Preconditions{UID: &job.UID}, client.PropagationPolicy(metav1.DeletePropagationBackground)))).To(Succeed())
		}
	}()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: k8sClient, Writer: k8sClient}).Acquire(ctx, project, "job-start-fixture")
	Expect(err).NotTo(HaveOccurred())
	Expect(lease.Run(ctx, func(workCtx context.Context) error {
		starter := stagePlannerJobStarter{Reader: k8sClient, Writer: k8sClient, Check: func(ctx context.Context, _ *tidev1.Stage, _ *tidev1.Project, _ *batchv1.Job) error {
			return lease.Check(ctx)
		}}
		lost := errors.New("lost create response")
		builds, creates := 0, 0
		binder := stagePlannerJobBinder{Reader: k8sClient, Client: k8sClient, Check: starter.Check,
			Build: func(_ context.Context, current *tidev1.Stage, _ *tidev1.Project) (*batchv1.Job, error) {
				builds++
				return suspendedStageTestJob(current), nil
			},
			Create: func(ctx context.Context, candidate *batchv1.Job) error {
				creates++
				var current tidev1.Stage
				if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
					return err
				}
				Expect(current.Status.PlannerExecution.DispatchStartedAt).NotTo(BeNil())
				if err := k8sClient.Create(ctx, candidate); err != nil {
					return err
				}
				job = candidate
				_, err := starter.Start(ctx, &current, candidate)
				Expect(err).To(HaveOccurred())
				return lost
			},
		}
		_, _, err := binder.Ensure(workCtx, scope)
		Expect(errors.Is(err, lost)).To(BeTrue())
		bound, recoveredJob, err := binder.Ensure(workCtx, scope)
		if err != nil {
			return err
		}
		Expect(builds).To(Equal(1))
		Expect(creates).To(Equal(1))
		Expect(recoveredJob.UID).To(Equal(job.UID))
		Expect(*recoveredJob.Spec.Suspend).To(BeTrue())
		Expect(bound.Status.PlannerExecution.JobUID).To(Equal(string(job.UID)))
		*scope = *bound
		observed, err := starter.Start(workCtx, scope, job)
		if err != nil {
			return err
		}
		Expect(*observed.Spec.Suspend).To(BeFalse())
		recovered, err := starter.Start(workCtx, scope, job)
		if err != nil {
			return err
		}
		Expect(recovered.ResourceVersion).To(Equal(observed.ResourceVersion))
		return nil
	})).To(Succeed())
}

func TestStageJobStartDoesNotResumeStartedJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	starter, c, scope, job := stageStartFixture(t)
	started, err := starter.Start(ctx, scope, job)
	if err != nil {
		t.Fatal(err)
	}
	started.Spec.Suspend = new(true)
	if err := c.Update(ctx, started); err != nil {
		t.Fatal(err)
	}
	if _, err := starter.Start(ctx, scope, started); err == nil {
		t.Fatal("started Job was activated again after suspension")
	}
}
