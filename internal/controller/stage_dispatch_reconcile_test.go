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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestStageDispatchRoutingPreservesRecovery(t *testing.T) {
	for _, scenario := range []string{"disabled", "missing", "completed", "failed", "unknown", "captured", "successful Job", "failed Job", "live Job"} {
		t.Run(scenario, func(t *testing.T) {
			_, c, scope := stageBindFixture(t)
			e := scope.Status.PlannerExecution
			e.DispatchStartedAt = &e.Reservation.ReservedAt
			r := &StageReconciler{Client: c, APIReader: c, PlannerDispatchEnabled: scenario != "disabled"}
			switch scenario {
			case "completed":
				e.State = stageExecutionCompleted
			case "failed":
				e.State = stageExecutionFailed
			case "unknown":
				e.State = stageExecutionUnknown
			case "captured":
				e.Output = &tidev1.StageArtifactRef{}
			case "successful Job", "failed Job", "live Job":
				job := suspendedStageTestJob(scope)
				job.UID = "original-job"
				if scenario != "live Job" {
					condition := batchv1.JobComplete
					if scenario == "failed Job" {
						condition = batchv1.JobFailed
					}
					job.Status.Conditions = []batchv1.JobCondition{{Type: condition, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now()}}
				}
				if err := c.Create(context.Background(), job); err != nil {
					t.Fatal(err)
				}
			}
			before := scope.DeepCopy()
			handled, _, err := r.reconcileStagePlannerDispatch(context.Background(), scope)
			if scenario == "live Job" {
				if !handled || err == nil {
					t.Fatal("live attempt did not require recovered dispatch dependencies")
				}
			} else if handled || err != nil {
				t.Fatalf("dispatch intercepted recovery: handled=%v err=%v", handled, err)
			}
			if !reflect.DeepEqual(before, scope) {
				t.Fatal("routing mutated attempt")
			}
		})
	}
}
