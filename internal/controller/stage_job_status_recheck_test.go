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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageTaskJobBindingRechecksStatusRace(t *testing.T) {
	t.Parallel()
	for _, lane := range []string{"executor", "check"} {
		for _, fault := range []string{"suspension", "repeated", "held", "changed spec"} {
			t.Run(lane+"/"+fault, func(t *testing.T) {
				ctx := context.Background()
				var c client.WithWatch
				var task *tidev1.Task
				checks := 0
				changed := errors.New("endpoint Job changed or is no longer active")
				held := errors.New("dispatch held on recheck")
				check := func(ctx context.Context, _ *tidev1.Task, _ *tidev1.Project, j *batchv1.Job) error {
					if j.UID == "" {
						return nil
					}
					checks++
					if checks == 1 || fault == "repeated" {
						if fault == "changed spec" {
							j.Spec.Template.Spec.Containers[0].Image = "changed"
							if err := c.Update(ctx, j); err != nil {
								return err
							}
						}
						j.Status.Ready = new(int32(checks))
						j.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuspended, Status: corev1.ConditionTrue}}
						if err := c.Status().Update(ctx, j); err != nil {
							return err
						}
						return changed
					}
					if fault == "held" {
						return held
					}
					if j.Status.Ready == nil || *j.Status.Ready != 1 {
						t.Fatal("authority did not receive the fresh suspended Job")
					}
					return nil
				}
				var ensure func(context.Context, *tidev1.Task) (*tidev1.Task, *batchv1.Job, error)
				if lane == "executor" {
					var b stageTaskJobBinder
					b, c, task = stageTaskBindFixture(t)
					b.Check = check
					ensure = b.Ensure
				} else {
					var b stageTaskCheckJobBinder
					b, c, task = stageTaskCheckBindFixture(t)
					b.Check = check
					ensure = b.Ensure
				}
				_, _, err := ensure(ctx, task)
				var jobs batchv1.JobList
				if err := c.List(ctx, &jobs); err != nil {
					t.Fatal(err)
				}
				if len(jobs.Items) != 1 || jobs.Items[0].Spec.Suspend == nil || !*jobs.Items[0].Spec.Suspend {
					t.Fatal("binding replaced or activated the original suspended Job")
				}
				if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
					t.Fatal(err)
				}
				var uid string
				if lane == "executor" {
					uid = task.Status.StageExecution.JobUID
				} else {
					uid = task.Status.StageCheckExecution.JobUID
				}
				if fault == "suspension" {
					if err != nil || checks < 2 || uid == "" || uid != string(jobs.Items[0].UID) {
						t.Fatalf("status change prevented original binding: uid=%q checks=%d err=%v", uid, checks, err)
					}
					return
				}
				want, count := changed, 2
				if fault == "held" {
					want = held
				}
				if fault == "changed spec" {
					count = 1
				}
				if !errors.Is(err, want) || uid != "" || checks != count {
					t.Fatalf("unsafe or unbounded status retry: uid=%q checks=%d err=%v", uid, checks, err)
				}
			})
		}
	}
}

func TestStageJobBindingRechecksStatusRace(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"status", "repeated status", "held", "transport", "labels", "annotations", "ownership", "terminal", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			b, c, scope := stageBindFixture(t)
			creates, checks := 0, 0
			create := b.Create
			b.Create = func(ctx context.Context, j *batchv1.Job) error { creates++; return create(ctx, j) }
			changed := errors.New("endpoint Job changed or is no longer active")
			b.Check = func(ctx context.Context, _ *tidev1.Stage, _ *tidev1.Project, observed *batchv1.Job) error {
				if observed.UID == "" {
					return nil
				}
				checks++
				var current batchv1.Job
				if err := c.Get(ctx, client.ObjectKeyFromObject(observed), &current); err != nil {
					return err
				}
				if checks == 1 || scenario == "repeated status" {
					switch scenario {
					case "transport":
						current.Spec.Template.Spec.Containers[0].Image = "unauthorized"
					case "labels":
						current.Labels["unexpected"] = "changed"
					case "annotations":
						current.Annotations = map[string]string{"unexpected": "changed"}
					case "ownership":
						current.OwnerReferences[0].UID = "foreign"
					}
					if scenario == "transport" || scenario == "labels" || scenario == "annotations" || scenario == "ownership" {
						if err := c.Update(ctx, &current); err != nil {
							return err
						}
					}
					current.Status.Ready = new(int32(checks))
					current.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobSuspended, Status: corev1.ConditionTrue, Reason: "JobSuspended"}}
					if scenario == "terminal" {
						current.Status.Conditions = append(current.Status.Conditions, batchv1.JobCondition{Type: batchv1.JobComplete, Status: corev1.ConditionTrue})
					}
					if err := c.Status().Update(ctx, &current); err != nil {
						return err
					}
					var written batchv1.Job
					if err := c.Get(ctx, client.ObjectKeyFromObject(observed), &written); err != nil {
						return err
					}
					if written.Status.Ready == nil || *written.Status.Ready != int32(checks) {
						t.Fatal("fixture did not publish actual Job status")
					}
					if scenario == "cancelled" {
						cancel()
						return ctx.Err()
					}
				}
				if current.ResourceVersion != observed.ResourceVersion {
					return changed
				}
				if scenario == "held" {
					return errors.New("current admission held")
				}
				return nil
			}
			bound, job, err := b.Ensure(ctx, scope)
			if scenario == "status" {
				if err != nil {
					t.Fatalf("ordinary Job controller status update prevented original binding: %v", err)
				}
				if bound.Status.PlannerExecution.JobUID != string(job.UID) || job.Spec.Suspend == nil || !*job.Spec.Suspend || checks < 2 {
					t.Fatal("original suspended incarnation was not rechecked and bound")
				}
			} else {
				if err == nil {
					t.Fatal("changed or held authority acquired binding")
				}
				if err := c.Get(context.Background(), client.ObjectKeyFromObject(scope), scope); err != nil {
					t.Fatal(err)
				}
				if scope.Status.PlannerExecution.JobUID != "" {
					t.Fatal("failed check left a binding")
				}
				if scenario == "repeated status" && checks != 2 {
					t.Fatalf("status retry was not bounded: %d", checks)
				}
			}
			if creates != 1 {
				t.Fatalf("recheck created %d Jobs", creates)
			}
			var jobs batchv1.JobList
			if err := c.List(context.Background(), &jobs); err != nil {
				t.Fatal(err)
			}
			if len(jobs.Items) != 1 || jobs.Items[0].Spec.Suspend == nil || !*jobs.Items[0].Spec.Suspend {
				t.Fatal("binding recheck activated or duplicated work")
			}
		})
	}
}
