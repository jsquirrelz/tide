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
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomePreparationRejectsLateWorkers(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"settled child late Job", "late Job missing Project label", "late Job missing role", "orphan active Pod", "orphan Pod missing labels", "terminal Job with active Pod", "deleting late Job"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			r, repo, p, s, tasks := configuredOutcomePreparation(t)
			ctx := context.Background()
			e := tasks[0].Status.StageCheckExecution
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, Namespace: p.Namespace, UID: "late-job-uid"}}
			// All identities below are explicitly synthetic observations.
			job.UID = "late-job-uid"
			job.Labels = map[string]string{"tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/role": "verifier"}
			job.OwnerReferences = []metav1.OwnerReference{*metav1.NewControllerRef(tasks[0], tidev1.GroupVersion.WithKind("Task"))}
			job.Spec.Suspend = new(false)
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "late-pod", Namespace: p.Namespace, UID: "late-pod-uid", Labels: job.Labels, OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			switch scenario {
			case "settled child late Job", "late Job missing Project label", "late Job missing role":
				if scenario == "late Job missing Project label" {
					delete(job.Labels, "tideproject.k8s/project-uid")
				}
				if scenario == "late Job missing role" {
					delete(job.Labels, "tideproject.k8s/role")
				}
				if err := r.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
			case "orphan active Pod", "orphan Pod missing labels":
				if scenario == "orphan Pod missing labels" {
					pod.Labels = nil
				}
				if err := r.Create(ctx, pod); err != nil {
					t.Fatal(err)
				}
			case "terminal Job with active Pod":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				for _, obj := range []client.Object{job, pod} {
					if err := r.Create(ctx, obj); err != nil {
						t.Fatal(err)
					}
				}
			case "deleting late Job":
				job.Finalizers = []string{"fixture-keep"}
				if err := r.Create(ctx, job); err != nil {
					t.Fatal(err)
				}
				if err := r.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			lease, err := (stageadmission.AdmissionLeaseStore{Reader: r.APIReader, Writer: r.Client}).Acquire(ctx, p, "late-worker-test")
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = lease.Release(ctx) }()
			if _, err := r.prepareStageOutcomeWithLease(ctx, repo, s, lease); err == nil {
				t.Fatal("late verifier work was ignored before outcome intent")
			}
			var observed tidev1.Stage
			if err := r.Get(ctx, client.ObjectKeyFromObject(s), &observed); err != nil {
				t.Fatal(err)
			}
			if observed.Status.VerificationExecution != nil {
				t.Fatal("late work acquired a new outcome intent")
			}
		})
	}
}

type nativeVerifierRaceReader struct {
	client.Reader
	afterPods func() error
}

func (r nativeVerifierRaceReader) List(ctx context.Context, out client.ObjectList, opts ...client.ListOption) error {
	if err := r.Reader.List(ctx, out, opts...); err != nil {
		return err
	}
	if _, ok := out.(*corev1.PodList); ok && r.afterPods != nil {
		return r.afterPods()
	}
	return nil
}

func TestNativeVerifierWorkerInventoryRechecksWorkerStatus(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"once", "twice", "late orphan", "pod", "pod labels"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			api, project, _, job := nativeVerifierWorkerInventoryFixture(t)
			ctx := context.Background()
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
				Name: "worker", UID: "worker", Namespace: project.Namespace,
				OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))},
			}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			if err := api.Create(ctx, pod); err != nil {
				t.Fatal(err)
			}
			lists := 0
			reader := nativeVerifierRaceReader{Reader: api, afterPods: func() error {
				lists++
				if lists != 1 && scenario != "twice" {
					return nil
				}
				switch scenario {
				case "pod":
					pod.Status.Message = "progress"
					return api.Status().Update(ctx, pod)
				case "pod labels":
					pod.Labels = map[string]string{"observed": "changed"}
					return api.Update(ctx, pod)
				}
				job.Status.Ready = new(int32(lists))
				if err := api.Status().Update(ctx, job); err != nil {
					return err
				}
				if scenario == "late orphan" {
					return api.Create(ctx, &corev1.Pod{ObjectMeta: metav1.ObjectMeta{
						Name: "orphan", UID: "late", Namespace: project.Namespace,
						Labels: map[string]string{"tideproject.k8s/project-uid": string(project.UID), "tideproject.k8s/role": "verifier"},
					}, Status: corev1.PodStatus{Phase: corev1.PodRunning}})
				}
				return nil
			}}
			err := verifyNativeVerifierWorkers(ctx, reader, project)
			wantLists := 2
			if scenario == "pod labels" {
				wantLists = 1
			}
			if lists != wantLists || (err == nil) != (scenario == "once" || scenario == "pod") {
				t.Fatalf("expected one fresh inventory and no bypass: lists=%d err=%v", lists, err)
			}
		})
	}
}

func TestNativeVerifierWorkerInventoryFencesAndStoppedHistory(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"current Job and Pod", "terminal inactive history", "Job changed after Pod list", "Project changed after Pod list", "cancelled after Pod list", "missing list version", "conflicting Pod UID label", "current Job disappeared", "terminal history deleted after Pod list", "terminal Pod deleted after Pod list"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			api, p, bound, job := nativeVerifierWorkerInventoryFixture(t)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "current-pod", Namespace: p.Namespace, UID: "current-pod-uid", OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job"))}}, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
			if scenario == "conflicting Pod UID label" {
				pod.Labels = map[string]string{"controller-uid": "foreign"}
			}
			if err := api.Create(ctx, pod); err != nil {
				t.Fatal(err)
			}
			reader := nativeVerifierRaceReader{Reader: api}
			// Stopped history cannot become live again; its TTL deletion between
			// observation and fence leaves the capacity observation intact.
			stopped := map[string]bool{"current Job and Pod": true, "terminal inactive history": true, "terminal history deleted after Pod list": true, "terminal Pod deleted after Pod list": true}
			wantErr := !stopped[scenario]
			historyLabels := map[string]string{"tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/role": "verifier"}
			switch scenario {
			case "terminal inactive history", "terminal history deleted after Pod list":
				old := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "historical-job", Namespace: p.Namespace, UID: "historical-job-uid", Labels: historyLabels}, Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
				if err := api.Create(ctx, old); err != nil {
					t.Fatal(err)
				}
				if scenario == "terminal history deleted after Pod list" {
					reader.afterPods = func() error { return api.Delete(ctx, old) }
				}
			case "terminal Pod deleted after Pod list":
				old := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "historical-pod", Namespace: p.Namespace, UID: "historical-pod-uid", Labels: historyLabels}, Status: corev1.PodStatus{Phase: corev1.PodSucceeded}}
				if err := api.Create(ctx, old); err != nil {
					t.Fatal(err)
				}
				reader.afterPods = func() error { return api.Delete(ctx, old) }
			case "Job changed after Pod list":
				reader.afterPods = func() error { job.Labels["fixture-observation"] = "changed"; return api.Update(ctx, job) }
			case "Project changed after Pod list":
				reader.afterPods = func() error {
					p.Labels = map[string]string{"fixture-observation": "changed"}
					return api.Update(ctx, p)
				}
			case "cancelled after Pod list":
				reader.afterPods = func() error { cancel(); return nil }
			case "missing list version":
				reader.Reader = api.Client
			case "current Job disappeared":
				if err := api.Delete(ctx, job); err != nil {
					t.Fatal(err)
				}
			}
			err := verifyNativeVerifierWorkers(ctx, reader, p)
			if (err != nil) != wantErr {
				t.Fatal("worker inventory observation result differs", err)
			}
			if !wantErr && bound.Status.VerificationExecution.Reservation.Cents != 250 {
				t.Fatal("worker inventory changed capacity or financial receipt")
			}
		})
	}
}

// Worker-inventory qualification uses an explicit synthetic bound native
// receipt. Full retained-input/Lease dispatch is covered separately above.
func nativeVerifierWorkerInventoryFixture(t *testing.T) (*outcomePreparationAPI, *tidev1.Project, *tidev1.Stage, *batchv1.Job) {
	t.Helper()
	_, c, s := stageBindFixture(t)
	if err := corev1.AddToScheme(c.Scheme()); err != nil {
		t.Fatal(err)
	}
	api := &outcomePreparationAPI{Client: c}
	ctx := context.Background()
	var p tidev1.Project
	if err := api.Get(ctx, client.ObjectKey{Namespace: s.Namespace, Name: s.Spec.ProjectRef.Name}, &p); err != nil {
		t.Fatal(err)
	}
	stamp := metav1.NewTime(time.Unix(1000, 0))
	e, err := stageadmission.NewOutcomeExecution(s, tidev1.StageArtifactRef{SourceUID: string(s.UID), Path: "stage-outcome-input.json", Commit: strings.Repeat("b", 40), SHA256: strings.Repeat("c", 64)}, tidev1.StageRevisionKey{Revision: 1, PlanDigest: strings.Repeat("d", 64)}, 1, stamp)
	if err != nil {
		t.Fatal(err)
	}
	e.Reservation = &tidev1.StagePlannerReservation{Cents: 250, ReservedAt: stamp}
	e.DispatchStartedAt = &stamp
	e.JobUID = "inventory-outcome-job"
	e.State = stageExecutionRunning
	s.Status.VerificationExecution = e
	if err := api.Status().Update(ctx, s); err != nil {
		t.Fatal(err)
	}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: e.JobName, Namespace: s.Namespace, UID: types.UID(e.JobUID), OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(s, tidev1.GroupVersion.WithKind("Stage"))}, Labels: map[string]string{"tideproject.k8s/project-uid": string(p.UID), "tideproject.k8s/task-uid": string(s.UID), "tideproject.k8s/role": "verifier", "tideproject.k8s/attempt": "1", "tideproject.k8s/estimated-cost": "250"}}, Spec: batchv1.JobSpec{Suspend: new(true)}}
	if err := api.Create(ctx, job); err != nil {
		t.Fatal(err)
	}
	return api, &p, s, job
}
