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

// Plan 25-01 Task 2 — RED tests for FailureHalt condition vocabulary + shared helpers.
// Tests: checkFailureHalt, setFailureHaltIfNeeded.
// These tests are RED until 25-03 Task 1 implements failure_halt.go.
package controller

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- checkFailureHalt ----------

func TestCheckFailureHalt_TrueWhenConditionPresent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionFailureHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonTaskFailedHalt,
		LastTransitionTime: metav1.Now(),
	})
	if !checkFailureHalt(project) {
		t.Error("expected checkFailureHalt=true when FailureHalt=True condition present")
	}
}

func TestCheckFailureHalt_FalseWhenConditionAbsent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	if checkFailureHalt(project) {
		t.Error("expected checkFailureHalt=false when no conditions")
	}
}

func TestCheckFailureHalt_FalseForNilProject(t *testing.T) {
	if checkFailureHalt(nil) {
		t.Error("expected checkFailureHalt=false for nil project")
	}
}

// ---------- setFailureHaltIfNeeded ----------

// ---------- Phase 61 Plan 61-11 WR-03 regression ----------
