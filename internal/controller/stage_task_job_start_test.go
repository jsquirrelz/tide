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
	"testing"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageTaskStartFixture(t *testing.T) (stageTaskJobStarter, client.WithWatch, *tidev1.Task, *batchv1.Job) {
	t.Helper()
	binder, c, task := stageTaskBindFixture(t)
	bound, job, err := binder.Ensure(context.Background(), task)
	if err != nil {
		t.Fatal(err)
	}
	return stageTaskJobStarter{Reader: c, Writer: c, Check: binder.Check}, c, bound, job
}

func TestStageTaskJobStartRejectsUnboundAndStaleWork(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"unbound", "hold", "stale Stage", "stale Job", "deleting Stage", "missing Job", "wrong Project", "missing reservation", "unmarked active"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			starter, c, scope, job := stageTaskStartFixture(t)
			switch scenario {
			case "unbound":
				scope.Status.StageExecution.JobUID = ""
				if err := c.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "unmarked active":
				job.Spec.Suspend = new(false)
				if err := c.Update(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "hold":
				starter.Check = func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error { return errors.New("held") }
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
				scope.Status.StageExecution.Reservation = nil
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

func TestStageTaskJobStartLostResponseAndDeletionFence(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"before commit", "after commit", "deleted at patch", "replaced at patch"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			starter, c, scope, job := stageTaskStartFixture(t)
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

func TestStageTaskJobStartDoesNotResumeStartedJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	starter, c, scope, job := stageTaskStartFixture(t)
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

func TestStageTaskJobStartOriginalActivationDeadline(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"expired", "crosses during Check", "valid"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			starter, c, task, job := stageTaskStartFixture(t)
			checks := 0
			if mode == "expired" {
				task.Status.StageExecution.DispatchStartedAt = new(metav1.NewTime(time.Now().Add(-stageJobActivationWindow - time.Second)))
			}
			if mode == "crosses during Check" {
				task.Status.StageExecution.DispatchStartedAt = new(metav1.NewTime(time.Now().UTC().Truncate(time.Second).Add(-stageJobActivationWindow + 2*time.Second)))
			}
			if err := c.Status().Update(ctx, task); err != nil {
				t.Fatal(err)
			}
			starter.Check = func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error {
				checks++
				if mode == "crosses during Check" {
					<-time.After(time.Until(task.Status.StageExecution.DispatchStartedAt.Add(stageJobActivationWindow)) + time.Millisecond)
				}
				return nil
			}
			_, err := starter.Start(ctx, task, job)
			if mode == "valid" {
				if err != nil || checks != 1 {
					t.Fatal("valid original refused", err)
				}
				return
			}
			if err == nil {
				t.Fatal("expired original activation clock was ignored")
			}
			if mode == "expired" && checks != 0 {
				t.Fatal("expired work consumed new admission callback")
			}
			if mode == "crosses during Check" && checks != 1 {
				t.Fatal("final deadline control did not reach Check")
			}
			if err := c.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil || job.Spec.Suspend == nil || !*job.Spec.Suspend {
				t.Fatal("expired original unsuspended", err)
			}
		})
	}
}
