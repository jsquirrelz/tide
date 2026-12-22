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
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestStageOutcomeCompletionPreservesPendingActivation(t *testing.T) {
	t.Parallel()
	for _, enabled := range []bool{true, false} {
		t.Run(map[bool]string{true: "enabled", false: "disabled"}[enabled], func(t *testing.T) {
			t.Parallel()
			// Reactivation needs a newly dispatched Job inside its original grace period.
			r, _, s, job := dispatchTerminalSyntheticOutcome(t)
			ctx := context.Background()
			job.Status = batchv1.JobStatus{}
			if err := r.Status().Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			delete(job.Annotations, stageJobActivatedAnnotation)
			job.Spec.Suspend = new(true)
			if err := r.Update(ctx, job); err != nil {
				t.Fatal(err)
			}
			r.OutcomeDispatchEnabled = enabled
			if _, err := r.Reconcile(ctx, ctrl.Request{NamespacedName: client.ObjectKeyFromObject(s)}); err != nil {
				t.Fatal(err)
			}
			if err := r.Get(ctx, client.ObjectKeyFromObject(job), job); err != nil {
				t.Fatal(err)
			}
			if enabled && (*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != string(job.UID)) {
				t.Fatal("completion stranded pending original activation")
			}
			if !enabled && (!*job.Spec.Suspend || job.Annotations[stageJobActivatedAnnotation] != "") {
				t.Fatal("completion activated held work")
			}
		})
	}
}
