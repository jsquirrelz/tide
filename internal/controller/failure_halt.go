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

// failure_halt.go — FailureHalt condition check for DISP-02 (Phase 25).
//
// checkDispatchHolds parks dispatch with a 30s requeue while the Project
// carries FailureHalt=True. No Stage path stamps the condition today; a
// Project that still carries it is released by `tide resume --retry-failed`.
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
