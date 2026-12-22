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

// Plan 14-02 Task 3 — unit tests for BudgetBlocked condition helpers.
// Tests: checkBudgetBlocked, setBudgetBlockedIfNeeded (set, idempotent, clear, nil).
package controller

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- checkBudgetBlocked ----------

func TestCheckBudgetBlocked_TrueWhenConditionPresent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetBlocked,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonBudgetCapReached,
		LastTransitionTime: metav1.Now(),
	})
	if !checkBudgetBlocked(project) {
		t.Error("expected checkBudgetBlocked=true when BudgetBlocked=True condition present")
	}
}

func TestCheckBudgetBlocked_FalseWhenConditionAbsent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	if checkBudgetBlocked(project) {
		t.Error("expected checkBudgetBlocked=false when no conditions")
	}
}

func TestCheckBudgetBlocked_FalseWhenConditionFalse(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBudgetBlocked,
		Status:             metav1.ConditionFalse,
		Reason:             tideprojectv1alpha3.ReasonBudgetCapCleared,
		LastTransitionTime: metav1.Now(),
	})
	if checkBudgetBlocked(project) {
		t.Error("expected checkBudgetBlocked=false when BudgetBlocked=False")
	}
}

func TestCheckBudgetBlocked_FalseForNilProject(t *testing.T) {
	if checkBudgetBlocked(nil) {
		t.Error("expected checkBudgetBlocked=false for nil project")
	}
}

// ---------- setBudgetBlockedIfNeeded ----------
