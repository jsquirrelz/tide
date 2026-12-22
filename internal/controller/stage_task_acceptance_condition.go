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

	gogit "github.com/go-git/go-git/v5"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"github.com/jsquirrelz/tide/pkg/dispatch"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
)

const stageTaskAcceptedReason = stageadmission.TaskAcceptedReason

func (r *TaskReconciler) refreshAcceptedTaskCheck(ctx context.Context, repo *gogit.Repository, task *tidev1.Task) error {
	if err := retryNativeObservation(ctx, func() error {
		return r.observeStageTaskAcceptedCondition(ctx, repo, task)
	}); err != nil {
		return err
	}
	// A Project billing hold can change independently of accepted work.
	// Refresh the observations without republishing acceptance.
	current := task.DeepCopy()
	markStageTaskCheckObserved(current, dispatch.VerdictApproved)
	meta.SetStatusCondition(&current.Status.Conditions, r.stageTaskHoldsCondition(ctx, task))
	if reflect.DeepEqual(task.Status, current.Status) {
		return nil
	}
	return r.Status().Patch(ctx, current, client.MergeFromWithOptions(task, client.MergeFromWithOptimisticLock{}))
}

func markStageTaskCheckObserved(task *tidev1.Task, verdict dispatch.Verdict) {
	meta.SetStatusCondition(&task.Status.Conditions, metav1.Condition{
		Type: "StageCheckReady", Status: metav1.ConditionTrue, Reason: "StageCheckObserved",
		Message: fmt.Sprintf("Independent check settled with verdict %s", verdict), ObservedGeneration: task.Generation,
	})
}

func (r *TaskReconciler) recordStageTaskAcceptance(ctx context.Context, expected *tidev1.Task, lease *stageadmission.AdmissionLease) error {
	var current tidev1.Task
	if err := r.Deps.CompletionReader.Get(ctx, client.ObjectKeyFromObject(expected), &current); err != nil {
		return err
	}
	if current.UID != expected.UID || current.ResourceVersion != expected.ResourceVersion || !current.DeletionTimestamp.IsZero() {
		return fmt.Errorf("task changed before accepted condition publication")
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, current.Spec.ProjectRef.UID)
	if err != nil {
		return err
	}
	if _, _, err := stageadmission.VerifyAcceptedTask(ctx, r.Deps.CompletionReader, repo, &current); err != nil {
		return err
	}
	holds := r.stageTaskHoldsCondition(ctx, &current)
	if err := lease.Check(ctx); err != nil {
		return err
	}
	before := current.DeepCopy()
	markStageTaskCheckObserved(&current, dispatch.VerdictApproved)
	meta.SetStatusCondition(&current.Status.Conditions, holds)
	meta.SetStatusCondition(&current.Status.Conditions, metav1.Condition{Type: "StageReady", Status: metav1.ConditionTrue, Reason: stageTaskAcceptedReason, Message: "Current Task integration, complete independent checks, artifacts and exact settlement are accepted", ObservedGeneration: current.Generation})
	if reflect.DeepEqual(before.Status, current.Status) {
		return nil
	}
	return r.Status().Patch(ctx, &current, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{}))
}

func currentTaskAcceptedCondition(task *tidev1.Task) *metav1.Condition {
	accepted := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	if accepted == nil || accepted.Status != metav1.ConditionTrue || accepted.Reason != stageTaskAcceptedReason || accepted.ObservedGeneration != task.Generation {
		return nil
	}
	return accepted
}

// Cleanup and dispatch conditions observe their own operation, not acceptance.
// A prior accepted condition only selects the read path: current native proof
// must still validate membership, approvals, holds and integration. This read
// grants no admission or acceptance-publication authority; the caller's status
// patch fences the original Task version with an optimistic lock.
//
// A read race alone is inconclusive: another writer moved an object or a
// native Git object the proof reads, which neither confirms nor contradicts
// the retained acceptance. The accepted condition stands and the race
// returns, so the caller's reconcile polls the observation again instead of
// publishing a revocation. Any other failure publishes pending, fail closed,
// and is logged.
func (r *TaskReconciler) stageTaskReadyObservation(ctx context.Context, current *tidev1.Task, pending metav1.Condition) (metav1.Condition, error) {
	if ready := blockedVerificationReadiness(current.Status.Conditions, pending); ready.Reason == stageadmission.VerificationBlocked {
		return ready, nil
	}
	accepted := currentTaskAcceptedCondition(current)
	if accepted == nil || r.Deps.CompletionReader == nil || current.Spec.ProjectRef == nil {
		return pending, nil
	}
	repo, err := openStageRepository(r.StageWorkspaceRoot, current.Spec.ProjectRef.UID)
	if err != nil {
		return pending, nil
	}
	err = retryNativeObservation(ctx, func() error {
		_, _, err := stageadmission.ObserveAcceptedTask(ctx, r.Deps.CompletionReader, repo, current)
		return err
	})
	if onlyObservationRace(err) {
		return *accepted, err
	}
	if err != nil {
		log.FromContext(ctx).Info("Retained Task acceptance no longer verifies; publishing it as pending", "task", current.Name, "reason", err.Error())
		return pending, nil
	}
	return *accepted, nil
}

// An optimistic read race, through single-cause wraps and joins, is the whole
// failure. Joined with any other cause it is a failure like any other.
func onlyObservationRace(err error) bool {
	o, ok := stageadmission.OutcomeOf(err)
	return ok && o.Reason == "ObservationChanged" && errors.Is(err, stageadmission.ErrObservationChanged)
}

// An operation observation that ended only in a read race says nothing new
// about the operation: its last conclusive condition stands.
func retainOnObservationRace(conditions []metav1.Condition, observed metav1.Condition, workErr error) metav1.Condition {
	if !onlyObservationRace(workErr) {
		return observed
	}
	if previous := meta.FindStatusCondition(conditions, observed.Type); previous != nil && previous.ObservedGeneration == observed.ObservedGeneration {
		return *previous
	}
	return observed
}
