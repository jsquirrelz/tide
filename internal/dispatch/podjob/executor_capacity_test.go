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

package podjob

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func capacityJob(name string) *batchv1.Job {
	return &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: "test", Labels: map[string]string{"tideproject.k8s/role": "executor", "tideproject.k8s/project-uid": name}}, Spec: batchv1.JobSpec{Suspend: new(true)}}
}

func TestExecutorCapacityPrecedesCreationIntent(t *testing.T) {
	ctx := context.Background()
	scheme := runtime.NewScheme()
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	a := &EndpointAdmission{Reader: c, ExecutorCapacity: 1}
	start := make(chan struct{})
	results := make(chan error, 2)
	var intents atomic.Int32
	var workers sync.WaitGroup
	for _, name := range []string{"native", "legacy"} {
		workers.Go(func() {
			<-start
			results <- a.CreateWithIntent(ctx, c, capacityJob(name), func(context.Context) error {
				intents.Add(1)
				return nil
			})
		})
	}
	close(start)
	workers.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if o, ok := stageadmission.OutcomeOf(err); !ok || o.Reason != "ExecutorCapacityFull" {
			t.Errorf("capacity refusal is not a capacity wait: %v", err)
		}
	}
	var jobs batchv1.JobList
	if err := c.List(ctx, &jobs); err != nil || accepted != 1 || intents.Load() != 1 || len(jobs.Items) != 1 {
		t.Fatalf("capacity refusal recorded creation intent: accepted=%d intents=%d Jobs=%d err=%v", accepted, intents.Load(), len(jobs.Items), err)
	}
	if err := c.Delete(ctx, &jobs.Items[0]); err != nil {
		t.Fatal(err)
	}
	lost := errors.New("lost intent response")
	if err := a.CreateWithIntent(ctx, c, capacityJob("retry"), func(context.Context) error { return lost }); !errors.Is(err, lost) {
		t.Fatalf("lost intent response not retained: %v", err)
	}
	if err := c.List(ctx, &jobs); err != nil || len(jobs.Items) != 0 {
		t.Fatalf("failed intent created a Job: %v", err)
	}
	if err := a.CreateWithIntent(ctx, c, capacityJob("retry"), func(context.Context) error {
		intents.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if intents.Load() != 2 {
		t.Fatal("released capacity did not admit exactly one new intent")
	}
}

func TestExecutorCapacitySerializesProjects(t *testing.T) {
	scheme := runtime.NewScheme()
	_ = batchv1.AddToScheme(scheme)
	_ = corev1.AddToScheme(scheme)
	c := fake.NewClientBuilder().WithScheme(scheme).Build()
	a := &EndpointAdmission{Reader: c, ExecutorCapacity: 1}
	start := make(chan struct{})
	results := make(chan error, 2)
	var workers sync.WaitGroup
	for _, name := range []string{"stage-project", "legacy-project"} {
		workers.Go(func() {
			<-start
			results <- a.Create(context.Background(), c, capacityJob(name))
		})
	}
	close(start)
	workers.Wait()
	close(results)
	accepted := 0
	for err := range results {
		if err == nil {
			accepted++
		} else if o, ok := stageadmission.OutcomeOf(err); !ok || o.Reason != "ExecutorCapacityFull" {
			t.Errorf("capacity refusal is not a capacity wait: %v", err)
		}
	}
	var jobs batchv1.JobList
	if err := c.List(context.Background(), &jobs); err != nil || accepted != 1 || len(jobs.Items) != 1 {
		t.Fatalf("shared executor admission exceeded one slot: accepted=%d Jobs=%d err=%v", accepted, len(jobs.Items), err)
	}
}

func TestExecutorCapacityRetainedOccupancy(t *testing.T) {
	for _, scenario := range []string{"suspended", "deleting", "terminal active", "terminal stopped", "other role", "existing equality", "existing overflow"} {
		t.Run(scenario, func(t *testing.T) {
			job := capacityJob("original")
			job.UID = "original-uid"
			job.ResourceVersion = "1"
			denied := scenario != "terminal stopped" && scenario != "other role" && scenario != "existing equality"
			switch scenario {
			case "deleting":
				job.DeletionTimestamp, job.Finalizers = new(metav1.Now()), []string{"retain"}
			case "terminal active", "terminal stopped":
				job.Status.Conditions = []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}
				if scenario == "terminal active" {
					job.Status.Active = 1
				}
			case "other role":
				job.Labels["tideproject.k8s/role"] = "planner"
			}
			scheme := runtime.NewScheme()
			_ = batchv1.AddToScheme(scheme)
			_ = corev1.AddToScheme(scheme)
			objects := []client.Object{job}
			if scenario == "existing overflow" {
				objects = append(objects, capacityJob("other-project"))
			}
			c := fake.NewClientBuilder().WithScheme(scheme).WithObjects(objects...).Build()
			a := &EndpointAdmission{Reader: c, ExecutorCapacity: 1}
			var err error
			if scenario == "existing equality" || scenario == "existing overflow" {
				err = a.CheckExisting(context.Background(), job)
			} else {
				err = a.Create(context.Background(), c, capacityJob("candidate"))
			}
			if denied != (err != nil) {
				t.Fatalf("%s: denied=%v err=%v", scenario, denied, err)
			}
		})
	}
}
