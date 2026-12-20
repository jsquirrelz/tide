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
	"maps"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// Retained accepted-child evidence and original-Lease composition use the
// explicitly synthetic API adapter. No live Job, worker or inference is claimed.
func stageOutcomeJobFixture(t *testing.T) (*StageReconciler, *tidev1.Stage, *tidev1.Project, *stageadmission.OutcomeCheckInput) {
	t.Helper()
	r, repo, p, s, _ := configuredOutcomePreparation(t)
	configureSyntheticOutcomeTransport(t, r, p)
	ctx := context.Background()
	lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, p, "outcome-job-fixture")
	if err != nil {
		t.Fatal(err)
	}
	// Keep the same acquisition through all native reads and the reservation,
	// including production renewal, cancellation and release checks.
	var input *stageadmission.OutcomeCheckInput
	err = lease.Run(ctx, func(work context.Context) error {
		prepared, err := r.prepareStageOutcomeWithLease(work, repo, s, lease)
		if err != nil {
			return err
		}
		admission := budget.StageOutcomeReservationAdmission{
			Reader: r.APIReader, Client: r.Client, Store: r.Deps.Reservations,
			Check: func(ctx context.Context, project *tidev1.Project, _ *tidev1.Stage) error {
				return lease.CheckProject(ctx, project)
			},
		}
		s, err = admission.Reserve(work, prepared, 10)
		if err != nil {
			return err
		}
		input, err = stageadmission.ReadOutcomeExecutionInput(work, repo, s)
		if err != nil {
			return err
		}
		return r.Get(work, client.ObjectKeyFromObject(p), p)
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, s, p, input
}

func TestStageOutcomeJobUsesOwnReservedReadonlyTransport(t *testing.T) {
	t.Parallel()
	r, s, p, input := stageOutcomeJobFixture(t)
	planner := s.Status.PlannerExecution.DeepCopy()
	job, err := r.buildStageOutcomeJobWithCredentials(context.Background(), s, p, input, r.SharedPVCName)
	if err != nil {
		t.Fatal(err)
	}
	if job.Name != s.Status.VerificationExecution.ID || job.Spec.Suspend == nil || !*job.Spec.Suspend || job.Labels["tideproject.k8s/role"] != "verifier" || job.Labels["tideproject.k8s/level"] != "stage" {
		t.Fatal("outcome Job borrowed planner identity or started before binding")
	}
	in, err := stageJobEnvelope(job)
	if err != nil {
		t.Fatal(err)
	}
	if in.StageOutcomeCheck == nil || in.StageTaskCheck != nil || in.AttemptID != s.Status.VerificationExecution.ID || !reflect.DeepEqual(in.Provider, input.Provider) {
		t.Fatal("outcome Job lost native retained transport")
	}
	if err := r.checkStageOutcomeJobSpec(context.Background(), s, p, input, r.SharedPVCName, job); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Status.PlannerExecution, planner) {
		t.Fatal("outcome transport changed planner receipt")
	}
	var jobs batchv1.JobList
	if err := r.List(context.Background(), &jobs); err != nil || len(jobs.Items) != 0 {
		t.Fatal("pure outcome construction created Job", err)
	}
}

func TestStageOutcomeJobRejectsChangedTransport(t *testing.T) {
	t.Parallel()
	r, s, p, input := stageOutcomeJobFixture(t)
	job, err := r.buildStageOutcomeJobWithCredentials(context.Background(), s, p, input, r.SharedPVCName)
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range []string{"writable workspace", "checkout commit", "worker image", "role", "planner token", "foreign owner", "unmarked active", "caps"} {
		t.Run(scenario, func(t *testing.T) {
			bad := job.DeepCopy()
			switch scenario {
			case "writable workspace":
				for i := range bad.Spec.Template.Spec.Containers {
					for j := range bad.Spec.Template.Spec.Containers[i].VolumeMounts {
						bad.Spec.Template.Spec.Containers[i].VolumeMounts[j].ReadOnly = false
					}
				}
			case "checkout commit":
				for i := range bad.Spec.Template.Spec.InitContainers {
					if bad.Spec.Template.Spec.InitContainers[i].Name == "worktree-checkout" {
						bad.Spec.Template.Spec.InitContainers[i].Args = append(bad.Spec.Template.Spec.InitContainers[i].Args, "--branch="+strings.Repeat("f", 40))
					}
				}
			case "worker image":
				bad.Spec.Template.Spec.Containers[0].Image = "foreign:latest"
			case "role":
				bad.Labels["tideproject.k8s/role"] = "planner"
			case "planner token":
				bad.Spec.Template.Spec.Containers[0].Env = append(bad.Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: "TIDE_TASK_UID", Value: "foreign"})
			case "foreign owner":
				bad.OwnerReferences[0].UID = "foreign"
			case "unmarked active":
				bad.Spec.Suspend = new(false)
			case "caps":
				bad.Spec.ActiveDeadlineSeconds = new(int64(1))
			}
			if err := r.checkStageOutcomeJobSpec(context.Background(), s, p, input, r.SharedPVCName, bad); err == nil {
				t.Fatal("changed outcome transport accepted")
			}
		})
	}
}

// Simulates only API identity/defaults, explicitly outside live Job evidence.
func createSyntheticOutcomeJob(ctx context.Context, c client.Client, j *batchv1.Job) error {
	j.UID = "synthetic-outcome-job"
	j.Spec.Selector = &metav1.LabelSelector{MatchLabels: map[string]string{"batch.kubernetes.io/controller-uid": string(j.UID)}}
	maps.Copy(j.Spec.Template.Labels, map[string]string{"controller-uid": string(j.UID), "batch.kubernetes.io/controller-uid": string(j.UID), "job-name": j.Name, "batch.kubernetes.io/job-name": j.Name})
	return c.Create(ctx, j)
}

func TestStageOutcomeJobBindStartPreservesPlanner(t *testing.T) {
	t.Parallel()
	r, s, p, input := stageOutcomeJobFixture(t)
	ctx := context.Background()
	planner := s.Status.PlannerExecution.DeepCopy()
	check := func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project, j *batchv1.Job) error {
		return r.checkStageOutcomeJobSpec(ctx, s, p, input, r.SharedPVCName, j)
	}
	b := stageOutcomeJobBinder{Reader: r.APIReader, Client: r.Client, Check: check,
		Build: func(ctx context.Context, s *tidev1.Stage, p *tidev1.Project) (*batchv1.Job, error) {
			return r.buildStageOutcomeJobWithCredentials(ctx, s, p, input, r.SharedPVCName)
		},
		Create: func(ctx context.Context, j *batchv1.Job) error { return createSyntheticOutcomeJob(ctx, r.Client, j) }}
	bound, job, err := b.Ensure(ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	if bound.Status.VerificationExecution.JobUID != string(job.UID) || bound.Status.VerificationExecution.State != stageExecutionRunning || !reflect.DeepEqual(bound.Status.PlannerExecution, planner) {
		t.Fatal("outcome binding changed planner or lost own observed UID")
	}
	starter := stageOutcomeJobStarter{Reader: r.APIReader, Writer: r.Client, Check: check}
	started, err := starter.Start(ctx, bound, job)
	if err != nil {
		t.Fatal(err)
	}
	if started.Spec.Suspend == nil || *started.Spec.Suspend || started.Annotations[stageJobActivatedAnnotation] != string(job.UID) {
		t.Fatal("outcome Job did not start own bound incarnation")
	}
	// Recovery observes consumed activation even when new work admission is held.
	b.Build = func(context.Context, *tidev1.Stage, *tidev1.Project) (*batchv1.Job, error) {
		t.Fatal("recovery rebuilt Job")
		return nil, nil
	}
	b.Create = func(context.Context, *batchv1.Job) error { t.Fatal("recovery created Job"); return nil }
	b.Check = func(context.Context, *tidev1.Stage, *tidev1.Project, *batchv1.Job) error {
		return errors.New("new admission held")
	}
	again, retained, err := b.Ensure(ctx, bound)
	if err != nil {
		t.Fatal(err)
	}
	starter.Check = b.Check
	if _, err := starter.Start(ctx, again, retained); err != nil {
		t.Fatal(err)
	}
	if again.ResourceVersion != bound.ResourceVersion || !reflect.DeepEqual(again.Status.PlannerExecution, planner) {
		t.Fatal("observational retry wrote outcome or planner")
	}
	_ = p
}

func configureSyntheticOutcomeTransport(t *testing.T, r *StageReconciler, p *tidev1.Project) {
	t.Helper()
	r.Scheme = r.Client.Scheme()
	r.Deps.CredproxyImage = "proxy:fixture"
	r.Deps.TidePushImage = "push:fixture"
	ctx := context.Background()
	endpoint := r.Deps.HelmProviderDefaults.Endpoints["fixture-two"]
	var providerSecret corev1.Secret
	if err := r.Get(ctx, client.ObjectKey{Namespace: p.Namespace, Name: endpoint.SecretName}, &providerSecret); err != nil {
		t.Fatal(err)
	}
	providerSecret.Data = map[string][]byte{endpoint.SecretKey: []byte("synthetic-endpoint-key")}
	if err := r.Update(ctx, &providerSecret); err != nil {
		t.Fatal(err)
	}
}
