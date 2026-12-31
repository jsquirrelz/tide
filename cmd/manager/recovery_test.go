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

package main

import (
	"context"
	"testing"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/budget"
	"github.com/jsquirrelz/tide/internal/pool"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestExecutorPreChargeBeforeCacheStartup(t *testing.T) {
	job := func(namespace, name, role string, active int32) *batchv1.Job {
		return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
			Namespace: namespace, Name: name, Labels: map[string]string{"tideproject.k8s/role": role},
		}, Status: batchv1.JobStatus{Active: active}}
	}
	// Only a direct Reader is available before the manager starts.
	var direct client.Reader = fake.NewClientBuilder().WithObjects(
		job("inside", "active", "executor", 1),
		job("inside", "suspended", "executor", 0),
		job("inside", "review", "verifier", 1),
		job("outside", "foreign", "executor", 1),
	).Build()
	for _, tc := range []struct {
		namespace string
		slots     int
	}{{"inside", 1}, {"", 2}} {
		p := pool.New(tc.slots, "executor")
		reader := managerRecoveryReader(direct, tc.namespace)
		if err := p.PreCharge(t.Context(), reader, "tideproject.k8s/role=executor"); err != nil {
			t.Fatalf("installation %q counted extra Jobs: %v", tc.namespace, err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 25*time.Millisecond)
		err := p.Acquire(ctx)
		cancel()
		if err == nil {
			t.Fatalf("installation %q missed an active executor", tc.namespace)
		}
	}
}

func TestManagerRecoveryUsesInstallationNamespace(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	if err := tidev1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	if err := batchv1.AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Name: "project", Namespace: "inside", UID: "project-uid"}}
	task := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", Namespace: "inside", UID: "task-uid"}, Status: tidev1.TaskStatus{Attempt: 1}}
	job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "tide-task-task-uid-1", Namespace: "inside", UID: "job-uid",
		Labels:          map[string]string{"tideproject.k8s/role": "executor", "tideproject.k8s/attempt": "1", "tideproject.k8s/task-uid": "task-uid", "tideproject.k8s/project-uid": "project-uid", "tideproject.k8s/estimated-cost": "250"},
		OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(task, tidev1.GroupVersion.WithKind("Task"))}}, Spec: batchv1.JobSpec{TTLSecondsAfterFinished: new(int32(600))}}
	foreign := job.DeepCopy()
	foreign.Name, foreign.Namespace, foreign.UID = "foreign-unattributed", "outside", "foreign-job"
	// Invalid foreign Stage/Task receipts must not enter this installation's
	// durable reservation scan, including work with no surviving Job.
	foreignTask := &tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "foreign-task", Namespace: "outside"}, Status: tidev1.TaskStatus{StageExecution: &tidev1.StageTaskExecution{Reservation: &tidev1.StagePlannerReservation{Cents: 1}}}}
	foreignStage := &tidev1.Stage{ObjectMeta: metav1.ObjectMeta{Name: "foreign-stage", Namespace: "outside"}, Status: tidev1.StageStatus{PlannerExecution: &tidev1.StagePlannerExecution{Reservation: &tidev1.StagePlannerReservation{Cents: 1}}}}
	c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(project, task, job, foreign, foreignTask, foreignStage).Build()
	reader := managerRecoveryReader(c, "inside")
	store := budget.NewReservationStore()
	if err := budget.RecoverRetainedReservations(ctx, c, reader, store); err != nil {
		t.Fatal(err)
	}
	if !store.RecoveryReady() || store.TotalReserved() != 250 {
		t.Fatal("scoped recovery lost its original executor reservation")
	}
	if err := c.Get(ctx, client.ObjectKeyFromObject(foreign), foreign); err != nil {
		t.Fatal(err)
	}
	if foreign.Spec.TTLSecondsAfterFinished == nil || *foreign.Spec.TTLSecondsAfterFinished != 600 {
		t.Fatal("scoped recovery mutated foreign evidence")
	}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(foreign), &batchv1.Job{}); err == nil {
		t.Fatal("scoped recovery allowed a foreign lookup")
	}
	if err := reader.List(ctx, &batchv1.JobList{}, client.InNamespace("outside")); err == nil {
		t.Fatal("scoped recovery allowed a foreign list")
	}
	cluster := budget.NewReservationStore()
	if err := budget.RecoverRetainedReservations(ctx, c, managerRecoveryReader(c, ""), cluster); err == nil || cluster.RecoveryReady() {
		t.Fatal("cluster recovery ignored unattributed foreign obligations")
	}
}
