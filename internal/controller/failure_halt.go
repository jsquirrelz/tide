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

// failure_halt.go — FailureHalt condition helpers for DISP-02 (Phase 25).
//
// D-02b: When TaskReconciler observes a task execution failure under a
// conservative FailureProfile, it calls setFailureHaltIfNeeded to stamp
// FailureHalt=True on the Project. All four EXECUTION dispatch gates call
// checkFailureHalt before dispatching; if halted they park with a 30s requeue.
//
// Conservative halt is cleared by `tide resume --retry-failed` (same verb that
// resets Failed Task phases). CR-02 (Phase 25 review): the clear is NOT
// self-fencing — a Failed Task can reconcile between the clear and its own phase
// reset (or an unrelated straggler reconciles after the clear) and re-stamp the
// halt, re-freezing the project. setFailureHaltIfNeeded therefore mirrors
// setBillingHaltIfNeeded's resume time-fence: `tide resume --retry-failed`
// stamps AnnotationFailureResumedAt when it clears the halt, and this helper
// refuses to re-stamp for a task whose completion timestamp predates that fence.
//
// NOTE: checkFailureHalt is added to the four EXECUTION dispatch sites
// (task/plan/phase/milestone controllers). It is NOT added to the
// project_controller.go planner dispatch site — conservative failure halt is
// execution-only (D-03); gating planning would wrongly freeze authoring of
// already-approved scopes.
package controller

import (
	"k8s.io/apimachinery/pkg/api/meta"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// checkFailureHalt returns true if the Project has a FailureHalt=True condition,
// indicating that a task failed under conservative FailureProfile and all new
// dispatch should be parked until the operator runs `tide resume --retry-failed`.
//
// Nil-safe: a nil project returns false.
func checkFailureHalt(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionFailureHalt)
}
