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

func TestStageJobBindingRechecksStatusRace(t *testing.T) {
	for _, scenario := range []string{"status", "repeated status", "held", "transport", "labels", "annotations", "ownership", "terminal", "cancelled"} {
		t.Run(scenario, func(t *testing.T) {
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
