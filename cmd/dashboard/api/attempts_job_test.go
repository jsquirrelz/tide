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

package api

import (
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/taskattempts"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
)

func TestAttemptsProjectJobStarts(t *testing.T) {
	task := tidev1.Task{ObjectMeta: metav1.ObjectMeta{Name: "task", UID: "owner", Namespace: "test"}}
	task.Status.StageExecution = &tidev1.StageTaskExecution{ID: "job", JobName: "job", JobUID: "original", State: "Running"}
	for _, test := range []struct {
		uid, want        string
		suspend, started bool
	}{
		{"original", "Suspended", true, false}, {"original", "Starting", false, false}, {"original", "Running", false, true}, {"other", "Bound", false, true},
	} {
		job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: "job", Namespace: "test", OwnerReferences: []metav1.OwnerReference{{UID: "owner", Controller: new(true)}}}}
		job.SetUID("original")
		if test.uid == "other" {
			job.SetUID("other")
		}
		job.Spec.Suspend = &test.suspend
		if test.started {
			job.Status.StartTime = new(metav1.Now())
		}
		history := &taskattempts.History{Tasks: []taskattempts.Task{{Name: "task", Attempts: []taskattempts.Attempt{{ID: "job", State: "Running"}}}}}
		projectJobStarts(t.Context(), fake.NewClientBuilder().WithObjects(job).Build(), "test", []tidev1.Task{task}, history)
		if history.Tasks[0].Attempts[0].State != test.want {
			t.Fatal(test.want)
		}
	}
}
