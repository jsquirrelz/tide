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
// D-04: When a reconciler observes a billing-failure class Job envelope, it
// calls setBillingHaltIfNeeded to stamp BillingHalt=True on the Project. All
// five dispatch gates (milestone/phase/plan/project/task reconcilers) call
// checkBillingHalt before dispatching; if halted they park with a 30s requeue.
//
// D-05: No Job is killed; the running session exits non-zero on its own. The
// halt prevents NEW dispatch; in-flight sessions complete (or fail) naturally.
//
// D-06: Recovery is via `tide resume` (cmd/tide/resume.go), which calls
// meta.RemoveStatusCondition unconditionally and stamps AnnotationBillingResumedAt
// (RFC3339) on the Project metadata. No auto-probe of provider balance.
// setBillingHaltIfNeeded checks this annotation: if the failing Job's
// CreationTimestamp predates the resume timestamp the evidence is stale and the
// halt is not re-stamped. Zero or unparseable annotation values are fail-closed
// (BillingHalt is stamped) to avoid burning credits on a bad annotation. Only a
// fresh post-resume 400 from a Job created AFTER the resume may initiate a halt.
//
// Provider-firewall note: isBillingFailureReason performs pure string ops with
// no SDK import. The Anthropic-specific classification at the HTTP boundary
// lives in internal/credproxy/server.go (isCreditExhaustion). This file
// classifies at the envelope/reason level and is legal in package controller.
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
