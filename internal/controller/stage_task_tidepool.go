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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// An approved candidate stays private until all siblings settle.
// The publisher revalidates the decision under the Project Lease.
func (r *TaskReconciler) observeStageTidepoolCandidate(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) (held bool, err error) {
	decision, err := stageadmission.TaskTidepoolDecision(ctx, r.Deps.CompletionReader, repo, task)
	if stageTaskPrerequisitePending(err) {
		return true, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "TidepoolPending", "Waiting for independent sibling checks and settlement")
	}
	if err != nil {
		return true, err
	}
	if decision != nil && decision.Winner.UID != string(task.UID) {
		return true, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "TidepoolNotSelected", "Quorum selected Task UID "+decision.Winner.UID)
	}
	return false, nil
}

// Quorum selection never runs an executor for the reducer. This condition
// observes the same immutable winner receipt a downstream Task must read.
// The condition itself never releases a dependency or advances a branch.
func (r *TaskReconciler) observeStageTidepool(ctx context.Context, task *tidev1.Task) (ctrl.Result, error) {
	result := ctrl.Result{RequeueAfter: 30 * time.Second}
	if r.Deps.CompletionReader == nil || task.Spec.ProjectRef == nil || task.Spec.StageRef == nil {
		return result, fmt.Errorf("stage Tidepool observation requires authoritative membership")
	}
	if task.Spec.Tidepool.Reduce == nil || task.Spec.Tidepool.Reduce.Strategy != reduceStrategyQuorum {
		return result, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "CapabilityUnavailable", "Requested Stage reducer is unavailable")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, task.Spec.ProjectRef.UID)
	if err != nil {
		return result, err
	}
	target := tidev1.ScopeRef{Kind: "Task", Name: task.Name, UID: string(task.UID)}
	dep := tidev1.StagePrerequisite{Target: target, Revision: task.Spec.StageRef.Revision, Evidence: "accepted"}
	ref, commit, err := stageadmission.ReadAcceptedPrerequisite(ctx, r.Deps.CompletionReader, repo, task.Namespace, *task.Spec.ProjectRef, dep)
	if stageTaskPrerequisitePending(err) {
		return result, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "TidepoolPending", "Waiting for settled sibling checks and the accepted winner")
	}
	if err != nil {
		return result, r.recordTidepoolObservation(ctx, task, metav1.ConditionFalse, "TidepoolHeld", err.Error())
	}
	return result, r.recordTidepoolObservation(ctx, task, metav1.ConditionTrue, "TidepoolWinnerAccepted", fmt.Sprintf("Accepted Task UID %s at commit %s", ref.SourceUID, commit))
}

func (r *TaskReconciler) recordTidepoolObservation(ctx context.Context, task *tidev1.Task, status metav1.ConditionStatus, reason, message string) error {
	before := task.DeepCopy()
	if !meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{Type: "StageReady", Status: status, Reason: reason, Message: message, ObservedGeneration: task.Generation}) {
		return nil
	}
	return r.Status().Patch(ctx, task, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}
