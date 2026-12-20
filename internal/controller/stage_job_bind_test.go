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
	"strconv"
	"strings"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func stageBindFixture(t *testing.T) (stagePlannerJobBinder, client.WithWatch, *tidev1.Stage) {
	t.Helper()
	ctx := context.Background()
	_, c, scope, oldJob := stageStartFixture(t)
	if err := c.Delete(ctx, oldJob); err != nil {
		t.Fatal(err)
	}
	input := tidev1.StageArtifactRef{Path: "input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64), SourceUID: string(scope.UID)}
	record, err := stageadmission.NewPlannerExecution(scope, input, 1, 1, metav1.NewTime(time.Unix(1000, 0)))
	if err != nil {
		t.Fatal(err)
	}
	record.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: record.RequestedAt}
	scope.Status.PlannerExecution = record
	if err := c.Status().Update(ctx, scope); err != nil {
		t.Fatal(err)
	}
	return stagePlannerJobBinder{Reader: c, Client: c,
		Build: func(_ context.Context, s *tidev1.Stage, _ *tidev1.Project) (*batchv1.Job, error) {
			return suspendedStageTestJob(s), nil
		},
		Create: func(ctx context.Context, j *batchv1.Job) error { j.UID = "observed-job"; return c.Create(ctx, j) },
		Check:  func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error { return nil },
	}, c, scope
}

type stageBindFaultClient struct {
	client.Client
	updates, target int
	after           bool
	failure         error
}

func (c *stageBindFaultClient) Status() client.SubResourceWriter {
	return stageBindFaultStatus{SubResourceWriter: c.Client.Status(), owner: c}
}

type stageBindFaultStatus struct {
	client.SubResourceWriter
	owner *stageBindFaultClient
}

func (w stageBindFaultStatus) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	w.owner.updates++
	if w.owner.updates != w.owner.target {
		return w.SubResourceWriter.Update(ctx, obj, opts...)
	}
	if w.owner.after {
		if err := w.SubResourceWriter.Update(ctx, obj, opts...); err != nil {
			return err
		}
	}
	return w.owner.failure
}

func TestStageJobBindLostResponses(t *testing.T) {
	for _, step := range []string{"intent", "create", "binding"} {
		for _, after := range []bool{false, true} {
			name := step + " before commit"
			if after {
				name = step + " after commit"
			}
			t.Run(name, func(t *testing.T) {
				ctx := context.Background()
				b, c, scope := stageBindFixture(t)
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
				b.Build = func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project) (*batchv1.Job, error) {
					builds++
					return build(ctx, s, p)
				}
				b.Create = func(ctx context.Context, j *batchv1.Job) error {
					creates++
					var actual tidev1.Stage
					if err := c.Get(ctx, client.ObjectKeyFromObject(scope), &actual); err != nil {
						return err
					}
					if actual.Status.PlannerExecution.DispatchStartedAt == nil {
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
				if bound.Status.PlannerExecution.State != stageExecutionRunning || bound.Status.PlannerExecution.JobUID != string(job.UID) || job.UID != "observed-job" || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "" {
					t.Fatal("binding did not retain one suspended observed Job")
				}
				if (step == "binding" || step == "create" && after) && (builds != firstBuilds || creates != firstCreates) {
					t.Fatal("recovery rebuilt or recreated committed Job")
				}
				again, _, err := b.Ensure(ctx, scope)
				if err != nil {
					t.Fatal(err)
				}
				if again.ResourceVersion != bound.ResourceVersion || !again.Status.PlannerExecution.DispatchStartedAt.Equal(bound.Status.PlannerExecution.DispatchStartedAt) {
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

func TestStageJobBindRejectsUnsafeCreation(t *testing.T) {
	for _, scenario := range []string{"hold", "unsuspended", "wrong owner", "noncanonical attempt", "late deletion"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			b, c, scope := stageBindFixture(t)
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
				b.Check = func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error { return errors.New("held") }
			case "unsuspended", "wrong owner":
				b.Build = func(_ context.Context, s *tidev1.Stage, _ *tidev1.Project) (*batchv1.Job, error) {
					j := suspendedStageTestJob(s)
					if scenario == "unsuspended" {
						j.Spec.Suspend = new(false)
					} else {
						j.OwnerReferences[0].UID = "other"
					}
					return j, nil
				}
			case "noncanonical attempt":
				scope.Status.PlannerExecution.ID = "other"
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

func TestStageJobBindNeverReplacesBoundJob(t *testing.T) {
	for _, replacement := range []bool{false, true} {
		name := "missing"
		if replacement {
			name = "replacement"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			b, c, scope := stageBindFixture(t)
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
			b.Build = func(context.Context, *tidev1.Stage, *tidev1.Project) (*batchv1.Job, error) {
				t.Fatal("recreated bound Job")
				return nil, nil
			}
			if _, _, err := b.Ensure(ctx, bound); err == nil {
				t.Fatal("missing/replaced bound Job accepted")
			}
		})
	}
}

func TestStageJobBindFencesObservedJob(t *testing.T) {
	ctx := context.Background()
	b, c, scope := stageBindFixture(t)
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
	b.Check = func(ctx context.Context, _ *tidev1.Stage, _ *tidev1.Project, j *batchv1.Job) error {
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
	if scope.Status.PlannerExecution.JobUID != "" {
		t.Fatal("replacement acquired execution binding")
	}
}

func TestStageJobBindRecoversActivatedJob(t *testing.T) {
	ctx := context.Background()
	b, c, scope := stageBindFixture(t)
	bound, job, err := b.Ensure(ctx, scope)
	if err != nil {
		t.Fatal(err)
	}
	starter := stagePlannerJobStarter{Reader: c, Writer: c, Check: b.Check}
	started, err := starter.Start(ctx, bound, job)
	if err != nil {
		t.Fatal(err)
	}
	b.Check = func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error {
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

func TestStageJobBindMissingUnboundJobNeverRecreates(t *testing.T) {
	ctx := context.Background()
	b, c, scope := stageBindFixture(t)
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
	var current tidev1.Stage
	if err := c.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
		t.Fatal(err)
	}
	if current.Status.PlannerExecution.JobUID != "" || current.Status.PlannerExecution.DispatchStartedAt == nil {
		t.Fatal("fixture did not retain unbound dispatch intent")
	}
	before := current.DeepCopy()
	b.Build = func(context.Context, *tidev1.Stage, *tidev1.Project) (*batchv1.Job, error) {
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

// syntheticJobCreates gives created Jobs the observed identity fixtures expect.
type syntheticJobCreates struct {
	client.Client
	create func(context.Context, client.Client, *batchv1.Job) error
}

func (c syntheticJobCreates) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	if job, ok := obj.(*batchv1.Job); ok {
		return c.create(ctx, c.Client, job)
	}
	return c.Client.Create(ctx, obj, opts...)
}

// A refused admission (recovery pending, executor or endpoint capacity) or a
// failed pre-create check (a typed hold, a sibling's Project write seen by the
// start fence) must leave the attempt unstarted. A durable dispatch receipt
// without a Job is a lost attempt that completion settles as Unknown at the
// full reservation, so the receipt is the commit point immediately before Create.
func TestStageJobBindRefusedAdmissionLeavesAttemptUnstarted(t *testing.T) {
	for _, lane := range []stageNativeJobLane{stageNativePlannerJob, stageNativeOutcomeJob} {
		fixture := func(t *testing.T) (stagePlannerJobBinder, *tidev1.Stage, *podjob.EndpointAdmission) {
			admission := &podjob.EndpointAdmission{}
			var b stagePlannerJobBinder
			var scope *tidev1.Stage
			var r *StageReconciler
			if lane == stageNativePlannerJob {
				fixture, c, s := stageBindFixture(t)
				b, scope = fixture, s
				r = &StageReconciler{Client: syntheticJobCreates{Client: c, create: func(ctx context.Context, c client.Client, j *batchv1.Job) error {
					j.UID = "observed-job"
					return c.Create(ctx, j)
				}}}
			} else {
				outcome, s, _, input := stageOutcomeJobFixture(t)
				b = stagePlannerJobBinder{lane: stageNativeOutcomeJob, Reader: outcome.APIReader, Client: outcome.Client,
					Build: func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project) (*batchv1.Job, error) {
						return outcome.buildStageOutcomeJobWithCredentials(ctx, s, p, input, outcome.SharedPVCName)
					},
					Check: func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project, j *batchv1.Job) error {
						return outcome.checkStageOutcomeJobSpec(ctx, s, p, input, outcome.SharedPVCName, j)
					}}
				scope = s
				r = &StageReconciler{Client: syntheticJobCreates{Client: outcome.Client, create: createSyntheticOutcomeJob}}
			}
			admission.Reader = b.Reader
			r.Deps.EndpointAdmission = admission
			b.Create, b.CreateWithIntent = nil, r.createStageJob
			return b, scope, admission
		}
		retry := func(t *testing.T, b stagePlannerJobBinder, scope *tidev1.Stage, failure error) {
			t.Helper()
			ctx := context.Background()
			var current tidev1.Stage
			if err := b.Reader.Get(ctx, client.ObjectKeyFromObject(scope), &current); err != nil {
				t.Fatal(err)
			}
			if e := b.lane.execution(&current); e.DispatchStartedAt != nil || e.JobUID != "" {
				t.Fatalf("refused admission recorded a dispatch receipt without a Job: %v", failure)
			}
			bound, job, err := b.Ensure(ctx, scope)
			if err != nil {
				t.Fatal(err)
			}
			if e := b.lane.execution(bound); e.DispatchStartedAt == nil || e.JobUID != string(job.UID) {
				t.Fatal("admitted retry did not record and bind its one Job")
			}
		}
		t.Run(lane.role()+"/recovery pending", func(t *testing.T) {
			b, scope, admission := fixture(t)
			ready := false
			admission.ReadyForDispatch = func() bool { return ready }
			_, _, err := b.Ensure(context.Background(), scope)
			if !errors.Is(err, podjob.ErrReservationRecoveryPending) {
				t.Fatalf("expected the refused admission, got %v", err)
			}
			ready = true
			retry(t, b, scope, err)
		})
		sweepStageJobBindFaults(t, lane.role(), func(t *testing.T, fault *stageJobBindFault) {
			b, scope, _ := fixture(t)
			fault.client = b.Client
			check := b.Check
			b.Check = func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project, j *batchv1.Job) error {
				if err := check(ctx, s, p, j); err != nil {
					return err
				}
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
				t.Fatal("pre-create fault did not refuse admission")
			}
			fault.kind = ""
			retry(t, b, scope, err)
		})
	}
}

// stageJobBindFault fails the at-th check of an uncreated candidate Job, once:
// "hold" returns a typed observation hold, "Project change" models a sibling
// reservation writing the Project the start fence compares.
type stageJobBindFault struct {
	kind      string
	at, calls int
	fired     bool
	client    client.Client
}

func (f *stageJobBindFault) inject(ctx context.Context, project *tidev1.Project, job *batchv1.Job) error {
	if job.UID != "" || f.kind == "" {
		return nil
	}
	if f.calls++; f.calls != f.at {
		return nil
	}
	f.fired = true
	if f.kind == "hold" {
		return stageadmission.ObservationChanged("fixture observation changed")
	}
	var current tidev1.Project
	if err := f.client.Get(ctx, client.ObjectKeyFromObject(project), &current); err != nil {
		return err
	}
	current.Annotations = map[string]string{"tideproject.k8s/fixture-sibling": strconv.Itoa(f.at)}
	return f.client.Update(ctx, &current)
}

// sweepStageJobBindFaults places each fault at every pre-create check in turn,
// so a check or fence left between the start record and Create is exercised.
func sweepStageJobBindFaults(t *testing.T, prefix string, run func(*testing.T, *stageJobBindFault)) {
	t.Helper()
	for _, kind := range []string{"hold", "Project change"} {
		for at := 1; ; at++ {
			fault := &stageJobBindFault{kind: kind, at: at}
			t.Run(fmt.Sprintf("%s/%s at check %d", prefix, kind, at), func(t *testing.T) { run(t, fault) })
			if !fault.fired {
				break
			}
			if at == 16 {
				t.Fatal("pre-create checks did not terminate")
			}
		}
	}
}
