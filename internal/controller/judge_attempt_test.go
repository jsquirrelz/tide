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
	"testing"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/dispatch/podjob"
	"github.com/jsquirrelz/tide/internal/owner"
)

// dispatchTidepoolJudge was the only raw nextAttempt call outside
// resolveDispatchAttempt — the resolver that exists because a fresh Job List
// "over-counts the Job this dispatch just created." nextAttempt returns
// max+1, so once the judge patched Status.Attempt=N and created the attempt-N
// Job, any re-entry computed N+1 and would create a SECOND judge Job on the
// same reduce input: two concurrent billable LLM calls, the first orphaned.
// A lost or conflicted Phase=Running write after the Create is enough.
func TestJudgeDispatchReadoptsInFlightAttempt(t *testing.T) {
	for _, tc := range []struct {
		name        string
		jobFailed   bool
		wantAttempt int
	}{
		{name: "in_flight_job_is_readopted", wantAttempt: 1},
		// Max-attempts enforcement must survive: a genuinely failed attempt
		// still advances, exactly as resolveDispatchAttempt documents.
		{name: "failed_job_still_advances", jobFailed: true, wantAttempt: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			scheme := runtime.NewScheme()
			if err := tideprojectv1alpha3.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			if err := batchv1.AddToScheme(scheme); err != nil {
				t.Fatal(err)
			}
			task := &tideprojectv1alpha3.Task{ObjectMeta: metav1.ObjectMeta{
				Name: "reduce", Namespace: "fixture", UID: "reduce-uid"}}
			task.Status.Attempt = 1
			job := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
				Name:      podjob.JobName(task.UID, 1),
				Namespace: task.Namespace,
				Labels: map[string]string{
					"tideproject.k8s/task-uid": string(task.UID),
					owner.LabelAttempt:         "1",
				}}}
			if tc.jobFailed {
				job.Status.Conditions = []batchv1.JobCondition{{
					Type: batchv1.JobFailed, Status: "True"}}
			}
			c := fake.NewClientBuilder().WithScheme(scheme).
				WithObjects(task, job).WithStatusSubresource(task).Build()
			r := &TaskReconciler{Client: c, Scheme: scheme}

			got, err := r.resolveJudgeAttempt(ctx, task)
			if err != nil {
				t.Fatalf("resolve judge attempt: %v", err)
			}
			if got != tc.wantAttempt {
				t.Errorf("attempt = %d, want %d (a new attempt here means a second billable judge Job on the same input)",
					got, tc.wantAttempt)
			}
		})
	}
}
