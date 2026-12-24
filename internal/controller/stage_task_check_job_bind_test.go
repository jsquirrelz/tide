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
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageTaskCheckBindTaskFixture(t *testing.T) (client.WithWatch, *tidev1.Task) {
	t.Helper()
	_, api, task := stageTaskBindFixture(t)
	e := task.Status.StageExecution
	e.DispatchStartedAt = &metav1.Time{Time: time.Unix(1001, 0)}
	e.FinishedAt = &metav1.Time{Time: time.Unix(1002, 0)}
	e.State, e.JobUID = stageExecutionCompleted, "original-executor-job"
	output := e.Input
	output.Path, output.ExecutionID = "task-output.json", e.ID
	e.Output, e.Settled, e.SettledCostCents = &output, true, new(int64(37))
	input := e.Input
	input.Path = "task-check-input.json"
	check, err := stageadmission.NewTaskCheckExecution(task, input, 1, metav1.NewTime(time.Unix(1003, 0)))
	if err != nil {
		t.Fatal(err)
	}
	check.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: check.RequestedAt}
	task.Status.StageCheckExecution = check
	if err := api.Status().Update(context.Background(), task); err != nil {
		t.Fatal(err)
	}
	return api, task
}

func suspendedStageTaskCheckTestJob(task *tidev1.Task) *batchv1.Job {
	job := suspendedStageTaskTestJob(task)
	e := task.Status.StageCheckExecution
	job.Name = e.ID
	job.Labels["tideproject.k8s/role"] = "verifier"
	return job
}

func TestStageTaskCheckJobBindingKeepsExecutor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	api, task := stageTaskCheckBindTaskFixture(t)
	executor := task.Status.StageExecution.DeepCopy()
	binder := stageTaskCheckJobBinder{Reader: api, Client: api,
		Build: func(_ context.Context, task *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
			return suspendedStageTaskCheckTestJob(task), nil
		},
		Create: func(ctx context.Context, job *batchv1.Job) error {
			job.UID = "observed-independent-job"
			return api.Create(ctx, job)
		},
		Check: func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error { return nil },
	}
	bound, job, err := binder.Ensure(ctx, task)
	if err != nil {
		t.Fatal("independent check could not bind its suspended Job", err)
	}
	if bound.Status.StageCheckExecution.JobUID != string(job.UID) || bound.Status.StageCheckExecution.State != stageExecutionRunning || job.Name != bound.Status.StageCheckExecution.ID || job.Spec.Suspend == nil || !*job.Spec.Suspend {
		t.Fatal("independent check did not retain its own suspended Job identity")
	}
	if !reflect.DeepEqual(bound.Status.StageExecution, executor) {
		t.Fatal("independent Job binding replaced executor evidence")
	}
}

func stageTaskCheckBindFixture(t *testing.T) (stageTaskCheckJobBinder, client.WithWatch, *tidev1.Task) {
	t.Helper()
	api, task := stageTaskCheckBindTaskFixture(t)
	return stageTaskCheckJobBinder{Reader: api, Client: api,
		Build: func(_ context.Context, task *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
			return suspendedStageTaskCheckTestJob(task), nil
		},
		Create: func(ctx context.Context, job *batchv1.Job) error {
			job.UID = "observed-job"
			return api.Create(ctx, job)
		},
		Check: func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error { return nil },
	}, api, task
}
func TestStageTaskCheckJobBindLostResponses(t *testing.T) {
	t.Parallel()
	for _, step := range []string{"intent", "create", "binding"} {
		for _, after := range []bool{false, true} {
			name := step + " before commit"
			if after {
				name = step + " after commit"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				ctx := context.Background()
				b, c, scope := stageTaskCheckBindFixture(t)
				lost := errors.New("lost response")
				fault := &stageBindFaultClient{Client: c, after: after, failure: lost}
				if step == "intent" {
					fault.target = 1
				}
				if step == "binding" {
					fault.target = 2
				}
				b.Client = fault
				builds, creates := 0, 0
				build, create := b.Build, b.Create
				b.Build = func(ctx context.Context, s *tidev1.Task, p *tidev1.Project) (*batchv1.Job, error) {
					builds++
					return build(ctx, s, p)
				}
				b.Create = func(ctx context.Context, j *batchv1.Job) error {
					creates++
					var actual tidev1.Task
					if err := c.Get(ctx, client.ObjectKeyFromObject(scope), &actual); err != nil {
						return err
					}
					if actual.Status.StageCheckExecution.DispatchStartedAt == nil {
						t.Fatal("Job created before durable dispatch receipt")
					}
					if step == "create" && creates == 1 {
						if after {
							if err := create(ctx, j); err != nil {
								return err
							}
						}
						return lost
					}
					return create(ctx, j)
				}
				if _, _, err := b.Ensure(ctx, scope); !errors.Is(err, lost) {
					t.Fatalf("expected injected response failure, got %v", err)
				}
				if step == "intent" && creates != 0 {
					t.Fatal("create followed failed intent write")
				}
				firstBuilds, firstCreates := builds, creates
				bound, job, err := b.Ensure(ctx, scope)
				if step == "intent" && after || step == "create" && !after {
					if err == nil || builds != firstBuilds || creates != firstCreates {
						t.Fatal("missing Job after durable creation intent authorized recreation")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
				if bound.Status.StageCheckExecution.State != stageExecutionRunning || bound.Status.StageCheckExecution.JobUID != string(job.UID) || job.UID != "observed-job" || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "" {
					t.Fatal("binding did not retain one suspended observed Job")
				}
				if (step == "binding" || step == "create" && after) && (builds != firstBuilds || creates != firstCreates) {
					t.Fatal("recovery rebuilt or recreated committed Job")
				}
				again, _, err := b.Ensure(ctx, scope)
				if err != nil {
					t.Fatal(err)
				}
				if again.ResourceVersion != bound.ResourceVersion || !again.Status.StageCheckExecution.DispatchStartedAt.Equal(bound.Status.StageCheckExecution.DispatchStartedAt) {
					t.Fatal("retry rewrote receipt")
				}
				var jobs batchv1.JobList
				if err := c.List(ctx, &jobs); err != nil {
					t.Fatal(err)
				}
				if len(jobs.Items) != 1 {
					t.Fatalf("got %d Jobs", len(jobs.Items))
				}
			})
		}
	}
}

func TestStageTaskCheckJobBindRejectsUnsafeCreation(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"hold", "unsuspended", "wrong owner", "noncanonical attempt", "parent receipt", "missing protection", "late deletion"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			b, c, scope := stageTaskCheckBindFixture(t)
			create := b.Create
			creates := 0
			b.Create = func(ctx context.Context, j *batchv1.Job) error {
				creates++
				if scenario == "late deletion" {
					if err := c.Delete(ctx, scope); err != nil {
						return err
					}
				}
				return create(ctx, j)
			}
			switch scenario {
			case "hold":
				b.Check = func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error { return errors.New("held") }
			case "unsuspended", "wrong owner":
				b.Build = func(_ context.Context, s *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
					j := suspendedStageTaskCheckTestJob(s)
					if scenario == "unsuspended" {
						j.Spec.Suspend = new(false)
					} else {
						j.OwnerReferences[0].UID = "other"
					}
					return j, nil
				}
			case "parent receipt":
				scope.Status.StageCheckExecution.Parent.Revision++
				if err := c.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "missing protection":
				scope.Finalizers = nil
				if err := c.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "noncanonical attempt":
				scope.Status.StageCheckExecution.ID = "other"
				if err := c.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			}
			if _, _, err := b.Ensure(ctx, scope); err == nil {
				t.Fatal("unsafe creation/binding accepted")
			}
			var jobs batchv1.JobList
			if err := c.List(ctx, &jobs); err != nil {
				t.Fatal(err)
			}
			if scenario == "late deletion" {
				if len(jobs.Items) != 1 || jobs.Items[0].Spec.Suspend == nil || !*jobs.Items[0].Spec.Suspend {
					t.Fatal("late Job must remain suspended")
				}
			} else if creates != 0 || len(jobs.Items) != 0 {
				t.Fatal("rejected admission created a Job")
			}
		})
	}
}

func TestStageTaskCheckJobBindNeverReplacesBoundJob(t *testing.T) {
	t.Parallel()
	for _, replacement := range []bool{false, true} {
		name := "missing"
		if replacement {
			name = "replacement"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			b, c, scope := stageTaskCheckBindFixture(t)
			bound, job, err := b.Ensure(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			if err := c.Delete(ctx, job); err != nil {
				t.Fatal(err)
			}
			if replacement {
				job.UID = "replacement"
				job.ResourceVersion = ""
				if err := c.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			b.Build = func(context.Context, *tidev1.Task, *tidev1.Project) (*batchv1.Job, error) {
				t.Fatal("recreated bound Job")
				return nil, nil
			}
			if _, _, err := b.Ensure(ctx, bound); err == nil {
				t.Fatal("missing/replaced bound Job accepted")
			}
		})
	}
}

func TestStageTaskCheckJobBindFencesObservedJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, c, scope := stageTaskCheckBindFixture(t)
	create := b.Create
	lost := errors.New("lost response")
	b.Create = func(ctx context.Context, j *batchv1.Job) error {
		if err := create(ctx, j); err != nil {
			return err
		}
		return lost
	}
	if _, _, err := b.Ensure(ctx, scope); !errors.Is(err, lost) {
		t.Fatal(err)
	}
	changed := false
	b.Check = func(ctx context.Context, _ *tidev1.Task, _ *tidev1.Project, j *batchv1.Job) error {
		if changed {
			return nil
		}
		changed = true
		if err := c.Delete(ctx, j); err != nil {
			return err
		}
		j.UID = "replacement"
		j.ResourceVersion = ""
		return c.Create(ctx, j)
	}
	if _, _, err := b.Ensure(ctx, scope); err == nil {
		t.Fatal("bound Job replaced during validation")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), scope); err != nil {
		t.Fatal(err)
	}
	if scope.Status.StageCheckExecution.JobUID != "" {
		t.Fatal("replacement acquired execution binding")
	}
}

func TestStageTaskCheckJobBindMissingUnboundJobNeverRecreates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, c, scope := stageTaskCheckBindFixture(t)
	create := b.Create
	b.Create = func(ctx context.Context, job *batchv1.Job) error {
		if err := create(ctx, job); err != nil {
			return err
		}
		// Model an original Job disappearing before its UID could be acknowledged.
		if err := c.Delete(ctx, job); err != nil {
			return err
		}
		return errors.New("lost response after removed original Job")
	}
	if _, _, err := b.Ensure(ctx, scope); err == nil {
		t.Fatal("expected lost create response")
	}
	var current tidev1.Task
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
		t.Fatal(err)
	}
	if current.Status.StageCheckExecution.JobUID != "" || current.Status.StageCheckExecution.DispatchStartedAt == nil {
		t.Fatal("fixture did not retain unbound dispatch intent")
	}
	before := current.DeepCopy()
	b.Build = func(context.Context, *tidev1.Task, *tidev1.Project) (*batchv1.Job, error) {
		t.Fatal("uncertain attempt rebuilt credentials")
		return nil, nil
	}
	b.Create = func(context.Context, *batchv1.Job) error { t.Fatal("uncertain attempt recreated Job"); return nil }
	for range 2 {
		if _, _, err := b.Ensure(ctx, scope); err == nil {
			t.Fatal("missing original Job accepted")
		}
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
		t.Fatal(err)
	}
	if current.ResourceVersion != before.ResourceVersion {
		t.Fatal("uncertain receipt changed")
	}
}

func TestStageTaskCheckJobBindRecoversActivatedJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, c, scope := stageTaskCheckBindFixture(t)
	bound, job, err := b.Ensure(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	starter := stageTaskCheckJobStarter{Reader: c, Writer: c, Check: b.Check}
	started, err := starter.Start(ctx, bound, job)
	if err != nil {
		t.Fatal(err)
	}
	b.Check = func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error {
		t.Fatal("observational recovery requested new admission")
		return nil
	}
	recovered, observed, err := b.Ensure(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	if recovered.ResourceVersion != bound.ResourceVersion || observed.ResourceVersion != started.ResourceVersion {
		t.Fatal("activation recovery mutated execution")
	}
}

// A refused admission must leave the check attempt unstarted, as it does the
// executor's: a durable receipt without a Job is settled Unknown at full cost.
func TestStageTaskCheckJobBindRefusedAdmissionLeavesAttemptUnstarted(t *testing.T) {
	t.Parallel()
	fixture := func(t *testing.T) (stageTaskCheckJobBinder, client.WithWatch, *tidev1.Task, *podjob.EndpointAdmission) {
		b, c, task := stageTaskCheckBindFixture(t)
		admission := &podjob.EndpointAdmission{Reader: c}
		r := &TaskReconciler{Client: syntheticJobCreates{Client: c, create: func(ctx context.Context, c client.Client, j *batchv1.Job) error {
			j.UID = "observed-job"
			return c.Create(ctx, j)
		}}, Deps: TaskReconcilerDeps{EndpointAdmission: admission}}
		b.Create, b.CreateWithIntent = nil, r.createStageTaskJob
		return b, c, task, admission
	}
	retry := func(t *testing.T, b stageTaskCheckJobBinder, c client.Client, task *tidev1.Task, failure error) {
		t.Helper()
		ctx := context.Background()
		var current tidev1.Task
		if err := c.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
			t.Fatal(err)
		}
		if e := current.Status.StageCheckExecution; e.DispatchStartedAt != nil || e.JobUID != "" {
			t.Fatalf("refused admission recorded a check dispatch receipt without a Job: %v", failure)
		}
		bound, job, err := b.Ensure(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		if e := bound.Status.StageCheckExecution; e.DispatchStartedAt == nil || e.JobUID != string(job.UID) {
			t.Fatal("admitted retry did not record and bind its one check Job")
		}
	}
	t.Run("recovery pending", func(t *testing.T) {
		t.Parallel()
		b, c, task, admission := fixture(t)
		ready := false
		admission.ReadyForDispatch = func() bool { return ready }
		_, _, err := b.Ensure(context.Background(), task)
		if !errors.Is(err, podjob.ErrReservationRecoveryPending) {
			t.Fatalf("expected the refused admission, got %v", err)
		}
		ready = true
		retry(t, b, c, task, err)
	})
	sweepStageJobBindFaults(t, "check", func(t *testing.T, fault *stageJobBindFault) {
		b, c, task, _ := fixture(t)
		fault.client = c
		check := b.Check
		b.Check = func(ctx context.Context, s *tidev1.Task, p *tidev1.Project, j *batchv1.Job) error {
			if err := check(ctx, s, p, j); err != nil {
				return err
			}
			return fault.inject(ctx, p, j)
		}
		_, _, err := b.Ensure(context.Background(), task)
		if !fault.fired {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		if err == nil {
			t.Fatal("pre-create fault did not refuse admission")
		}
		fault.kind = ""
		retry(t, b, c, task, err)
	})
}

// The check lane runs through production endpoint admission.
func TestStageTaskCheckJobBindCompletesCommittedCreateDespiteShutdown(t *testing.T) {
	t.Parallel()
	sweepStageJobBindShutdown(t, "check", func(t *testing.T, shutdown *stageShutdown) stageShutdownLane {
		b, c, task := stageTaskCheckBindFixture(t)
		b.Reader, b.Client = shutdown.reader(c), shutdown.client(c)
		r := &TaskReconciler{Client: syntheticJobCreates{Client: shutdown.client(c), create: func(ctx context.Context, c client.Client, j *batchv1.Job) error {
			j.UID = "observed-job"
			return c.Create(ctx, j)
		}}, Deps: TaskReconcilerDeps{EndpointAdmission: &podjob.EndpointAdmission{Reader: b.Reader}}}
		b.Create, b.CreateWithIntent = nil, r.createStageTaskJob
		return stageShutdownLane{
			ensure: func(ctx context.Context) error { _, _, err := b.Ensure(ctx, task); return err },
			execution: func(t *testing.T) (string, bool, string, string) {
				var current tidev1.Task
				if err := c.Get(context.Background(), client.ObjectKeyFromObject(task), &current); err != nil {
					t.Fatal(err)
				}
				e := current.Status.StageCheckExecution
				return current.ResourceVersion, e.DispatchStartedAt != nil, e.State, e.JobUID
			},
			jobs: func(t *testing.T) []batchv1.Job {
				var jobs batchv1.JobList
				if err := c.List(context.Background(), &jobs, client.InNamespace(task.Namespace)); err != nil {
					t.Fatal(err)
				}
				return jobs.Items
			},
		}
	})
}
