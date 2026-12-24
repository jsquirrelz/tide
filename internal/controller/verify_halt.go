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

// verify_halt.go — VerifyHalt condition helpers for ESC-02/ESC-03 (Phase 51).
//
// A Project whose status phase is VerifyHalted finishes the cross-object write
// through recoverLevelVerifyHalt, which stamps VerifyHalt=True on the Project.
// checkDispatchHolds parks dispatch with a 30s requeue while it is set: a
// BLOCKED verify means the artifact tree the next dispatch would build on is
// suspect, at every level, so planning is gated too.
//
// VerifyHalt is cleared by `tide resume`. CR-02 (Phase 25 review, carried
// forward): the clear is NOT self-fencing — a straggler can reconcile after
// the clear and re-stamp the halt, re-freezing the project.
// setVerifyHaltIfNeeded therefore applies a resume time-fence: `tide resume`
// stamps AnnotationVerifyResumedAt when it clears the halt, and this helper
// refuses to re-stamp for an evaluation whose completion timestamp predates
// that fence.
package controller

import (
	"context"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// checkVerifyHalt returns true if the Project has a VerifyHalt=True condition,
// indicating a verification loop exhausted LoopPolicy.MaxIterations without
// an APPROVED evaluator verdict and all new dispatch should be parked until
// the operator runs `tide resume`.
//
// Nil-safe: a nil project returns false.
func checkVerifyHalt(project *tideprojectv1alpha3.Project) bool {
	if project == nil {
		return false
	}
	return meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt)
}

// setVerifyHaltIfNeeded stamps VerifyHalt=True on project when VerifyHalt is
// not already set. Idempotent: a second call when halt is already True is a
// no-op (avoids patch churn on repeated reconciles).
//
// The exhaustion trigger lives at the call site (recoverLevelVerifyHalt), not
// inside this helper.
//
// taskCompletedAt is the exhausted evaluation's completion time (passed by the
// call site; zero when not yet set). CR-02 resume time-fence: when the
// project carries AnnotationVerifyResumedAt and taskCompletedAt is non-zero
// and predates that resume timestamp, the exhaustion is a pre-resume
// straggler and the halt is NOT re-stamped. A zero taskCompletedAt or
// unparseable annotation falls through to stamping (fail-closed toward
// halting).
//
// Nil project is a safe no-op.
func setVerifyHaltIfNeeded(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, taskCompletedAt time.Time) error {
	if project == nil {
		return nil
	}
	// Already halted: idempotent no-op.
	if meta.IsStatusConditionTrue(project.Status.Conditions, tideprojectv1alpha3.ConditionVerifyHalt) {
		return nil
	}
	// CR-02 resume time-fence: refuse to re-stamp a halt for an exhaustion that
	// predates the operator's `tide resume`. Fail-closed on zero timestamp
	// or unparseable annotation → fall through and stamp.
	if !taskCompletedAt.IsZero() {
		if resumeVal, ok := project.Annotations[tideprojectv1alpha3.AnnotationVerifyResumedAt]; ok {
			if resumedAt, err := time.Parse(time.RFC3339, resumeVal); err == nil {
				if taskCompletedAt.Before(resumedAt) {
					return nil // stale pre-resume straggler; no-op
				}
			}
			// unparseable annotation → fall through (fail-closed: stamp halt)
		}
	}
	patch := client.MergeFrom(project.DeepCopy())
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:   tideprojectv1alpha3.ConditionVerifyHalt,
		Status: metav1.ConditionTrue,
		Reason: tideprojectv1alpha3.ReasonVerifyExhausted,
		Message: "A task's verification loop exhausted MaxIterations without an APPROVED " +
			"evaluator verdict. New dispatch halted project-wide. Run `tide resume` after " +
			"reviewing the verification findings.",
		LastTransitionTime: metav1.Now(),
	})
	return c.Status().Patch(ctx, project, patch)
}

// recoverLevelVerifyHalt finishes the cross-object write from a durable halted
// verdict. Call before child-exists and dispatch guards: neither a lost write
// nor a manager restart may strand the hold behind those early returns.
func recoverLevelVerifyHalt(ctx context.Context, c client.Client, project *tideprojectv1alpha3.Project, loop *tideprojectv1alpha3.LoopStatus) (ctrl.Result, error) {
	if project == nil {
		// Parent resolution can fail transiently; a terminal object has no other
		// work left that would guarantee a subsequent reconcile.
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}
	var completedAt time.Time
	if loop != nil && loop.LastEvaluation != nil && loop.LastEvaluation.CompletedAt != nil {
		completedAt = loop.LastEvaluation.CompletedAt.Time
	}
	return ctrl.Result{}, setVerifyHaltIfNeeded(ctx, c, project, completedAt)
}
