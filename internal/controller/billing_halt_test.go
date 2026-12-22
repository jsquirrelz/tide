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

// Plan 13-02 Task 1 — RED tests for BillingHalt condition vocabulary + shared helpers.
// Tests: isBillingFailureReason, checkBillingHalt, setBillingHaltIfNeeded.
package controller

import (
	"testing"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// ---------- isBillingFailureReason ----------

// ---------- checkBillingHalt ----------

func TestCheckBillingHalt_TrueWhenConditionPresent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBillingHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonCreditBalanceTooLow,
		LastTransitionTime: metav1.Now(),
	})
	if !checkBillingHalt(project) {
		t.Error("expected checkBillingHalt=true when BillingHalt=True condition present")
	}
}

func TestCheckBillingHalt_FalseWhenConditionAbsent(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	if checkBillingHalt(project) {
		t.Error("expected checkBillingHalt=false when no conditions")
	}
}

func TestCheckBillingHalt_FalseWhenConditionFalse(t *testing.T) {
	project := &tideprojectv1alpha3.Project{}
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBillingHalt,
		Status:             metav1.ConditionFalse,
		Reason:             "cleared",
		LastTransitionTime: metav1.Now(),
	})
	if checkBillingHalt(project) {
		t.Error("expected checkBillingHalt=false when BillingHalt=False")
	}
}

func TestCheckBillingHalt_FalseForNilProject(t *testing.T) {
	if checkBillingHalt(nil) {
		t.Error("expected checkBillingHalt=false for nil project")
	}
}

// ---------- setBillingHaltIfNeeded ----------

// ---------------------------------------------------------------------------
// Plan 13-05 Task 2 — WR-03 time-fence: jobStart guard in setBillingHaltIfNeeded
// Tests for the new setBillingHaltIfNeeded(ctx, c, project, reason, jobStart) signature.
// ---------------------------------------------------------------------------

// ---------------------------------------------------------------------------
// Phase 63 D-11 — provider-neutral BillingHalt: any provider's billing
// exhaustion sets the SAME single project-wide condition, never a
// per-provider-scoped variant.
// ---------------------------------------------------------------------------
