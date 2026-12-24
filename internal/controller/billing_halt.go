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
// D-06: Recovery is via `tide resume <project> --namespace <namespace> --billing --project-uid <uid>`
// (cmd/tide/resume.go), which stamps AnnotationBillingResumedAt (RFC3339) on
// the Project metadata and sets the condition False. No auto-probe of provider
// balance.
//
// Every Stage dispatch role (planner, Task executor, Task check, Stage
// outcome) stamps the halt from its authenticated output through
// haltProjectOnBillingExhaustion.
package controller

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	tideprojectv1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dispatch"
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

// haltProjectOnBillingExhaustion stamps BillingHalt=True on the exact Project
// incarnation when authenticated dispatch output carries the worker's billing
// marker (dispatch.IsBillingExhaustion). Callers pass output only after their
// stopped-execution and retained-input checks, so a forged or replaced output
// never reaches here. The Project is re-read and UID-checked; a replaced
// Project fails closed.
//
// Evidence from a dispatch that started before the operator's last resume is
// stale and ignored. A missing dispatch time or an unparseable resume
// annotation stamps the halt: the conservative side spends no more credit.
func haltProjectOnBillingExhaustion(ctx context.Context, reader client.Reader, status client.SubResourceWriter, namespace string, ref tideprojectv1alpha3.ScopeRef, executionID string, dispatchedAt *metav1.Time, out dispatch.EnvelopeOut) error {
	if !dispatch.IsBillingExhaustion(out) {
		return nil
	}
	var project tideprojectv1alpha3.Project
	if err := reader.Get(ctx, client.ObjectKey{Namespace: namespace, Name: ref.Name}, &project); err != nil {
		return err
	}
	if ref.Kind != "Project" || ref.UID == "" || string(project.UID) != ref.UID {
		return fmt.Errorf("billing halt Project identity changed")
	}
	if resumed, err := time.Parse(time.RFC3339, project.Annotations[tideprojectv1alpha3.AnnotationBillingResumedAt]); err == nil && dispatchedAt != nil && dispatchedAt.Time.Before(resumed) {
		return nil
	}
	if checkBillingHalt(&project) {
		return nil
	}
	before := project.DeepCopy()
	meta.SetStatusCondition(&project.Status.Conditions, metav1.Condition{
		Type:               tideprojectv1alpha3.ConditionBillingHalt,
		Status:             metav1.ConditionTrue,
		Reason:             tideprojectv1alpha3.ReasonCreditBalanceTooLow,
		ObservedGeneration: project.Generation,
		Message: fmt.Sprintf("The provider reported exhausted credit or quota in execution %s. New dispatch is held project-wide; running work settles. "+
			"Refill the provider account, then run: tide resume %s --namespace %s --billing --project-uid %s", executionID, project.Name, project.Namespace, project.UID),
	})
	return status.Patch(ctx, &project, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}
