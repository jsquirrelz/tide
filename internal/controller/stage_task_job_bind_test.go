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

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func suspendedStageTaskTestJob(task *tidev1.Task) *batchv1.Job {
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: task.Status.StageExecution.ID, Namespace: task.Namespace, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}, Labels: map[string]string{"tideproject.k8s/project-uid": task.Spec.ProjectRef.UID, "tideproject.k8s/task-uid": string(task.UID), "tideproject.k8s/role": "executor", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "250"}}, Spec: batchv1.JobSpec{Suspend: new(true), Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, Containers: []corev1.Container{{Name: "fixture", Image: "busybox:stable", Command: []string{"true"}}}}}}}
}

func stageTaskBindFixture(t *testing.T) (stageTaskJobBinder, client.WithWatch, *tidev1.Task) {
	t.Helper()
	ctx := context.Background()
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{tidev1.AddToScheme, batchv1.AddToScheme, corev1.AddToScheme} {
		if err := add(scheme); err != nil {
			t.Fatal(err)
		}
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "default", UID: "project-uid", Finalizers: []string{budget.ProjectAccountingFinalizer}}, Spec: tidev1.ProjectSpec{TopologyMode: tidev1.TopologyModeStages}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: project.Namespace, UID: "task-uid", Finalizers: []string{budget.StageTaskAccountingFinalizer}}, Spec: tidev1.TaskSpec{ProjectRef: &tidev1.ScopeRef{Kind: "Project", Name: project.Name, UID: string(project.UID)}, StageRef: &tidev1.TaskStageRef{Name: "stage", UID: "stage-uid", Revision: 1, PlanDigest: strings.Repeat("a", 64), ChildKey: "work"}}}
	input := tidev1.StageArtifactRef{Path: "task-input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(task.UID)}
	record, err := stageadmission.NewTaskExecution(task, input, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: record.RequestedAt}
	task.Status.StageExecution = record
	c := fake.NewClientBuilder().WithScheme(scheme).WithStatusSubresource(task, project).WithObjects(task, project).Build()
	if err := c.Get(ctx, client.ObjectKeyFromObject(task), task); err != nil {
		t.Fatal(err)
	}
	return stageTaskJobBinder{Reader: c, Client: c,
		Build: func(_ context.Context, task *tidev1.Task, _ *tidev1.Project) (*batchv1.Job, error) {
			return suspendedStageTaskTestJob(task), nil
		},
		Create: func(ctx context.Context, j *batchv1.Job) error { j.UID = "observed-job"; return c.Create(ctx, j) },
		Check:  func(context.Context, *tidev1.Task, *tidev1.Project, *batchv1.Job) error { return nil },
	}, c, task
}

func TestStageTaskJobBindLostResponses(t *testing.T) {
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
				b, c, scope := stageTaskBindFixture(t)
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
					if actual.Status.StageExecution.DispatchStartedAt == nil {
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
				b.CreateWithIntent = func(ctx context.Context, job *batchv1.Job, intent func(context.Context, *batchv1.Job) error) error {
					if err := intent(ctx, job); err != nil {
						return err
					}
					return b.Create(ctx, job)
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
				if bound.Status.StageExecution.State != stageExecutionRunning || bound.Status.StageExecution.JobUID != string(job.UID) || job.UID != "observed-job" || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "" {
					t.Fatal("binding did not retain one suspended observed Job")
				}
				if (step == "binding" || step == "create" && after) && (builds != firstBuilds || creates != firstCreates) {
					t.Fatal("recovery rebuilt or recreated committed Job")
				}
				again, _, err := b.Ensure(ctx, scope)
				if err != nil {
					t.Fatal(err)
				}
				if again.ResourceVersion != bound.ResourceVersion || !again.Status.StageExecution.DispatchStartedAt.Equal(bound.Status.StageExecution.DispatchStartedAt) {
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

func TestStageTaskJobBindRejectsUnsafeCreation(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"hold", "unsuspended", "wrong owner", "noncanonical attempt", "parent receipt", "missing protection", "late deletion"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			b, c, scope := stageTaskBindFixture(t)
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
					j := suspendedStageTaskTestJob(s)
					if scenario == "unsuspended" {
						j.Spec.Suspend = new(false)
					} else {
						j.OwnerReferences[0].UID = "other"
					}
					return j, nil
				}
			case "parent receipt":
				scope.Status.StageExecution.Parent.Revision++
				if err := c.Status().Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "missing protection":
				scope.Finalizers = nil
				if err := c.Update(ctx, scope); err != nil {
					t.Fatal(err)
				}
			case "noncanonical attempt":
				scope.Status.StageExecution.ID = "other"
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

func TestStageTaskJobBindNeverReplacesBoundJob(t *testing.T) {
	t.Parallel()
	for _, replacement := range []bool{false, true} {
		name := "missing"
		if replacement {
			name = "replacement"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			b, c, scope := stageTaskBindFixture(t)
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

func TestStageTaskJobBindFencesObservedJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, c, scope := stageTaskBindFixture(t)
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
	if scope.Status.StageExecution.JobUID != "" {
		t.Fatal("replacement acquired execution binding")
	}
}

func TestStageTaskJobBindMissingUnboundJobNeverRecreates(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, c, scope := stageTaskBindFixture(t)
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
	if current.Status.StageExecution.JobUID != "" || current.Status.StageExecution.DispatchStartedAt == nil {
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

func TestStageTaskJobBindRecoversActivatedJob(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	b, c, scope := stageTaskBindFixture(t)
	bound, job, err := b.Ensure(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	starter := stageTaskJobStarter{Reader: c, Writer: c, Check: b.Check}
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

// A worker can publish retained refs, and a sibling reservation can write the
// Project, while creation is validated. Every check and fence runs before the
// dispatch start is recorded, so a failure leaves the attempt unstarted and the
// next reconciliation creates the one Job; the receipt never precedes a check.
func TestStageTaskJobBindFailedCheckLeavesAttemptUnstarted(t *testing.T) {
	t.Parallel()
	retry := func(t *testing.T, b stageTaskJobBinder, c client.Client, task *tidev1.Task, failure error) {
		t.Helper()
		ctx := context.Background()
		var current tidev1.Task
		if err := c.Get(ctx, client.ObjectKeyFromObject(task), &current); err != nil {
			t.Fatal(err)
		}
		if e := current.Status.StageExecution; e.DispatchStartedAt != nil || e.JobUID != "" || e.State != stageExecutionRequested {
			t.Fatalf("failed check recorded a dispatch receipt without a Job: %v", failure)
		}
		bound, job, err := b.Ensure(ctx, task)
		if err != nil {
			t.Fatal(err)
		}
		if e := bound.Status.StageExecution; e.DispatchStartedAt == nil || e.JobUID != string(job.UID) || job.Spec.Suspend == nil || !*job.Spec.Suspend {
			t.Fatal("retry did not record and bind exactly one suspended Job")
		}
	}
	t.Run("native reference change", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		b, c, scope := stageTaskBindFixture(t)
		repo, err := gogit.PlainInit(t.TempDir(), true)
		if err != nil {
			t.Fatal(err)
		}
		changes, creates := 0, 0
		create := b.Create
		b.Create = func(ctx context.Context, job *batchv1.Job) error {
			creates++
			return create(ctx, job)
		}
		b.Check = func(ctx context.Context, task *tidev1.Task, _ *tidev1.Project, job *batchv1.Job) error {
			_, err := stageadmission.ObserveNativeRead(ctx, repo, func(*gogit.Repository) (bool, error) {
				if job.UID == "" && changes == 0 {
					changes++
					name := plumbing.ReferenceName("refs/tide/fixture/" + strings.Repeat("a", changes))
					if err := repo.Storer.SetReference(plumbing.NewHashReference(name, plumbing.NewHash(strings.Repeat("b", 40)))); err != nil {
						return false, err
					}
				}
				return true, nil
			})
			return err
		}
		_, _, err = b.Ensure(ctx, scope)
		if !errors.Is(err, stageadmission.ErrNativeReferencesChanged) || creates != 0 {
			t.Fatalf("native reference change did not hold creation: creates=%d err=%v", creates, err)
		}
		retry(t, b, c, scope, err)
		if creates != 1 {
			t.Fatalf("got %d creates", creates)
		}
	})
	sweepStageJobBindFaults(t, "executor", func(t *testing.T, fault *stageJobBindFault) {
		b, c, scope := stageTaskBindFixture(t)
		fault.client = c
		b.Check = func(ctx context.Context, _ *tidev1.Task, p *tidev1.Project, j *batchv1.Job) error {
			return fault.inject(ctx, p, j)
		}
		_, _, err := b.Ensure(context.Background(), scope)
		if !fault.fired {
			if err != nil {
				t.Fatal(err)
			}
			return
		}
		if err == nil {
			t.Fatal("pre-create fault did not refuse creation")
		}
		fault.kind = ""
		retry(t, b, c, scope, err)
	})
}

// The executor lane runs through production endpoint admission.
func TestStageTaskJobBindCompletesCommittedCreateDespiteShutdown(t *testing.T) {
	t.Parallel()
	sweepStageJobBindShutdown(t, "executor", func(t *testing.T, shutdown *stageShutdown) stageShutdownLane {
		b, c, task := stageTaskBindFixture(t)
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
				e := current.Status.StageExecution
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
