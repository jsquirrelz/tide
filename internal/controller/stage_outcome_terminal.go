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

package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const stageOutcomeUnknownReason = stageadmission.StageOutcomeUnknownReason

// Called only after exact native settlement, cleared Project accounting and
// stopped original work are verified. Observations confer no Stage acceptance.
func (r *StageReconciler) observeSettledStageOutcome(ctx context.Context, expected *tidev1.Stage, project *tidev1.Project) (ctrl.Result, error) {
	current, err := r.stageOutcomeObservedIdentity(ctx, expected)
	if err != nil {
		return ctrl.Result{}, err
	}
	e := current.Status.VerificationExecution
	if !current.DeletionTimestamp.IsZero() || !e.Settled {
		return ctrl.Result{}, fmt.Errorf("terminal outcome observation requires a settled current Stage")
	}
	dispatchStatus := metav1.ConditionFalse
	dispatchReason, readyReason := "", ""
	readyMessage := "Terminal outcome evidence does not independently establish Stage acceptance"
	switch e.State {
	case stageExecutionCompleted:
		dispatchStatus = metav1.ConditionTrue
		dispatchReason, readyReason = "OutcomeAttemptCompleted", stageAcceptancePendingReason
	case stageExecutionFailed:
		dispatchReason, readyReason = "OutcomeAttemptFailed", stageadmission.StageOutcomeFailedReason
	case stageExecutionUnknown:
		dispatchReason, readyReason = "OutcomeAttemptUnknown", stageOutcomeUnknownReason
		// An Unknown outcome has no verdict and never redispatches, so this
		// revision can never be accepted. Name the attempt and its replacement.
		readyMessage = fmt.Sprintf("Outcome %s stopped without a result and keeps its reserved charge. %s", e.ID, stageTaskReplacement(tidev1.TaskStageRef{Name: current.Name, UID: string(current.UID), Revision: e.Revision.Revision}))
	default:
		return ctrl.Result{}, fmt.Errorf("settled outcome observation requires a terminal attempt")
	}
	before := current.DeepCopy()
	conditions := []metav1.Condition{
		{Type: "OutcomeIntentReady", Status: metav1.ConditionTrue, Reason: "OutcomeIntentRecorded", Message: "Original independent outcome input and attempt are retained"},
		{Type: "OutcomeDispatchReady", Status: dispatchStatus, Reason: dispatchReason, Message: "Original outcome attempt is terminal; its exact charge is archived and its work has stopped"},
		{Type: "OutcomeSettlementReady", Status: metav1.ConditionTrue, Reason: "OutcomeChargeArchived", Message: "Native charge matches the settled receipt and the Project has no pending usage"},
		{Type: "Ready", Status: metav1.ConditionFalse, Reason: readyReason, Message: readyMessage},
	}
	var ready metav1.Condition
	for _, condition := range conditions {
		condition.ObservedGeneration = current.Generation
		if condition.Type == "Ready" {
			condition = blockedVerificationReadiness(current.Status.Conditions, condition)
			ready = condition
		}
		meta.SetStatusCondition(&current.Status.Conditions, condition)
	}
	current.Status.ObservedGeneration = current.Generation
	if err := r.fenceStageOutcomeObject(ctx, project); err != nil {
		return ctrl.Result{}, err
	}
	if !reflect.DeepEqual(before.Status, current.Status) {
		if err := r.Status().Patch(ctx, current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
			return ctrl.Result{}, err
		}
	}
	if ready.Reason == stageOutcomeUnknownReason {
		// A late worker is a Job event; the parked backstop still polls.
		return ctrl.Result{}, stageadmission.Park(ready.Reason, errors.New(ready.Message))
	}
	// Watch notifications and polling still run settlement/late-work recovery.
	return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
}
