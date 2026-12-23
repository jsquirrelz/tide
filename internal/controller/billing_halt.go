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

// billing_halt.go — BillingHalt condition helpers for HALT-01 (Phase 13).
//
// D-04: checkDispatchHolds calls checkBillingHalt before dispatching; while
// the Project carries BillingHalt=True it parks with a 30s requeue.
//
// D-05: No Job is killed. The halt prevents NEW dispatch; in-flight sessions
// complete (or fail) naturally.
//
// D-06: Recovery is via `tide resume` (cmd/tide/resume.go), which removes the
// condition and stamps AnnotationBillingResumedAt (RFC3339) on the Project
// metadata. No auto-probe of provider balance.
//
// No Stage path stamps BillingHalt today; a Project that still carries it is
// released by `tide resume`.
package controller

import (
	"k8s.io/apimachinery/pkg/api/meta"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// checkBillingHalt returns true if the Project has a BillingHalt=True condition,
// indicating that all new dispatch should be parked until the operator refills
// credits and runs `tide resume`.
//
// Nil-safe: a nil project returns false (no halt — the reconciler handles the
// missing-project case separately).
func checkBillingHalt(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionBillingHalt)
}
