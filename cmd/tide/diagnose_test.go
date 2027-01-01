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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestDiagnoseTask(t *testing.T) {
	for _, tc := range []struct {
		name         string
		exec         tidev1.StageTaskExecution
		reason, want string
	}{
		{"expired", tidev1.StageTaskExecution{ActivationExpired: true}, "", "ActivationExpired"},
		{"disputed", tidev1.StageTaskExecution{}, stage.VerificationBlocked, "disputed"},
		{"missing", tidev1.StageTaskExecution{Settled: true}, "", "MissingEvidence"},
		{"exhausted", tidev1.StageTaskExecution{Settled: true, Output: &tidev1.StageArtifactRef{}, Attempt: 3, State: "Failed"}, stage.TaskExecutorFailedReason, "attempts exhausted"},
		{"waiting", tidev1.StageTaskExecution{State: "Running"}, "JobSuspended", "Waiting for activation"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			task := &tidev1.Task{}
			task.Status.StageExecution = &tc.exec
			task.Status.Conditions = []metav1.Condition{{Type: "StageReady", Reason: tc.reason, Status: metav1.ConditionFalse}}
			d := diagnoseTask(task, 3)
			if !strings.Contains(d.Current+" "+d.Next, tc.want) || d.Next == "" || len(d.Evidence) != 1 {
				t.Fatalf("%+v", d)
			}
		})
	}
}

func TestDiagnoseCullWinsOverExhaustion(t *testing.T) {
	task := &tidev1.Task{}
	task.Spec.Culled = &tidev1.CullMarker{}
	task.Status.StageExecution = &tidev1.StageTaskExecution{State: "Failed", Settled: true, Attempt: 3, Output: &tidev1.StageArtifactRef{}}
	if d := diagnoseTask(task, 3); d.Current != tidev1.ConditionCulled || strings.Contains(d.Next, "retry") {
		t.Fatalf("%+v", d)
	}
}

func TestBoundedRecoveryPreview(t *testing.T) {
	parent := &tidev1.Stage{}
	parent.Name, parent.UID, parent.Generation = "build", "owner", 9
	parent.Status.AdmittedRevision = &tidev1.StageAdmissionRecord{Key: tidev1.StageRevisionKey{Revision: 3, PlanDigest: strings.Repeat("a", 64)}}
	task := &tidev1.Task{}
	task.Spec.StageRef = &tidev1.TaskStageRef{UID: "owner", Name: "build", Revision: 3, PlanDigest: parent.Status.AdmittedRevision.Key.PlanDigest}
	d := diagnosis{Current: stage.TaskRepairStalledReason}
	d.planRecovery(task, parent)
	if !strings.Contains(d.Next, "--generation 9 --revision 3") || !strings.HasSuffix(d.Next, "--dry-run") {
		t.Fatal(d.Next)
	}
	parent.Status.AdmittedRevision.Key.Revision++
	d.Next = ""
	d.planRecovery(task, parent)
	if d.Next != "" {
		t.Fatal("offered stale preview")
	}
}

func TestResolvedTaskDisputeAdvice(t *testing.T) {
	task := &tidev1.Task{}
	task.Status.StageExecution = &tidev1.StageTaskExecution{ID: "executor", Attempt: 1, Settled: true, Output: &tidev1.StageArtifactRef{}}
	task.Status.StageCheckExecution = &tidev1.StageTaskCheckExecution{ExecutorID: "executor", Settled: true, Output: &tidev1.StageArtifactRef{}}
	task.Status.Conditions = []metav1.Condition{{Type: "StageReady", Reason: stage.VerificationResolved, Status: metav1.ConditionFalse}}
	if d := diagnoseTask(task, 3); !strings.Contains(d.Next, "repair-task") || !strings.Contains(d.Next, "--dry-run") {
		t.Fatal(d)
	}
	if d := diagnoseTask(task, 1); strings.Contains(d.Next, "repair-task") || !strings.Contains(d.Current, "attempts exhausted") {
		t.Fatal(d)
	}
}
