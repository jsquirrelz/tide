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
	"fmt"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	ctrl "sigs.k8s.io/controller-runtime"
)

// reconcileStagePlanChanges starts one planner for an operator's request to
// change the plan that waits for approval. Dispatch, settlement and publication
// then follow the path of every planner, so this reports whether it did
// anything. An admitted revision is outside its reach.
func (r *StageReconciler) reconcileStagePlanChanges(ctx context.Context, scope *tidev1.Stage) (bool, ctrl.Result, error) {
	e := scope.Status.PlannerExecution
	if !stageadmission.PlanChangesPending(scope) || scope.Status.AdmittedRevision != nil || e == nil || !e.Settled {
		return false, ctrl.Result{}, nil
	}
	repo, err := r.stageRepository(scope)
	if err != nil {
		return true, ctrl.Result{}, err
	}
	retained, err := stageadmission.ReadPlannerExecutionInput(ctx, repo, scope)
	if err != nil {
		return true, ctrl.Result{}, err
	}
	if stageadmission.AnswersPlanChanges(scope, retained) {
		return false, ctrl.Result{}, nil
	}
	request := scope.Spec.PlanChanges
	if !r.StageAdmissionEnabled || !r.PlannerDispatchEnabled {
		return true, ctrl.Result{RequeueAfter: 30 * time.Second}, r.recordStagePublicationHold(ctx, scope, "StageDispatchDisabled",
			fmt.Sprintf("%s sent revision %d back. New Stage work is disabled in this manager", request.Actor, request.Target.Revision))
	}
	// Said before the planner is prepared: a budget, capacity or Lease hold can
	// delay it, and until then the Stage must not ask for an approval that is void.
	if err := r.recordStagePublicationHold(ctx, scope, stageadmission.PlanChangesRequestedReason,
		fmt.Sprintf("%s sent revision %d back. A planner writes revision %d, which needs its own approval", request.Actor, request.Target.Revision, request.Target.Revision+1)); err != nil {
		return true, ctrl.Result{}, err
	}
	if _, err := r.prepareStagePlannerIntent(ctx, scope); err != nil {
		result, err := stagePlannerIntentResult(err)
		return true, result, err
	}
	return true, ctrl.Result{RequeueAfter: time.Second}, nil
}
