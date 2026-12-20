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
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	logf "sigs.k8s.io/controller-runtime/pkg/log"
)

const (
	stageWaitingCondition = "Waiting"
	stageWaitingCleared   = "Proceeding"
	// Shorter waits (Lease contention, recovery) clear before anyone could act on them.
	waitingVisibleAfter = 10 * time.Second
)

// waitingObservation carries the Waiting condition a reconcile read with its
// object, so publishing an unchanged outcome or progress costs no extra read.
type waitingObservation struct {
	observed bool
	current  *metav1.Condition
}

type waitingObservationKey struct{}

func observeWaiting(ctx context.Context) (context.Context, *waitingObservation) {
	seen := &waitingObservation{}
	return context.WithValue(ctx, waitingObservationKey{}, seen), seen
}

// noteWaiting records the Waiting condition of the object a reconcile just read.
func noteWaiting(ctx context.Context, conditions []metav1.Condition) {
	seen, ok := ctx.Value(waitingObservationKey{}).(*waitingObservation)
	if !ok {
		return
	}
	seen.observed = true
	seen.current = nil
	if c := meta.FindStatusCondition(conditions, stageWaitingCondition); c != nil {
		copied := *c
		seen.current = &copied
	}
}

// publishWaiting records the declared outcome a Stage, Task or Stage Project is waiting on as
// its Waiting condition, and clears it once a reconcile proceeds. Failures and
// transient waits leave the last published outcome in place. It writes only on
// change; a lost write is retried by the next reconcile, never failed.
func publishStageWaiting(ctx context.Context, c client.Client, key types.NamespacedName, err error, seen *waitingObservation) {
	var scope tidev1.Stage
	publishWaiting(ctx, c, key, err, seen, &scope, &scope.Status.Conditions)
}

func publishTaskWaiting(ctx context.Context, c client.Client, key types.NamespacedName, err error, seen *waitingObservation) {
	var task tidev1.Task
	publishWaiting(ctx, c, key, err, seen, &task, &task.Status.Conditions)
}

func publishProjectWaiting(ctx context.Context, c client.Client, key types.NamespacedName, err error, seen *waitingObservation) {
	var project tidev1.Project
	publishWaiting(ctx, c, key, err, seen, &project, &project.Status.Conditions)
}

func publishWaiting(ctx context.Context, c client.Client, key types.NamespacedName, err error, seen *waitingObservation, obj client.Object, conditions *[]metav1.Condition) {
	want, ok := waitingFor(err)
	if !ok || !seen.differs(want) {
		return
	}
	if err := c.Get(ctx, key, obj); err != nil || !obj.GetDeletionTimestamp().IsZero() {
		return
	}
	current := meta.FindStatusCondition(*conditions, stageWaitingCondition)
	if want.Status == metav1.ConditionFalse && (current == nil || current.Status == metav1.ConditionFalse) {
		return
	}
	before, ok := obj.DeepCopyObject().(client.Object)
	if !ok {
		return
	}
	want.ObservedGeneration = obj.GetGeneration()
	if !meta.SetStatusCondition(conditions, want) {
		return
	}
	if err := c.Status().Patch(ctx, obj, client.MergeFromWithOptions(before, client.MergeFromWithOptimisticLock{})); err != nil {
		logf.FromContext(ctx).V(1).Info("waiting condition not published", "reason", want.Reason, "error", err.Error())
	}
}

// differs reports whether want could change what the reconcile observed. An
// object the reconcile never read is not cleared.
func (seen *waitingObservation) differs(want metav1.Condition) bool {
	if seen == nil || !seen.observed {
		return want.Status == metav1.ConditionTrue
	}
	cur := seen.current
	if want.Status == metav1.ConditionFalse {
		return cur != nil && cur.Status != metav1.ConditionFalse
	}
	return cur == nil || cur.Status != metav1.ConditionTrue || cur.Reason != want.Reason || cur.Message != want.Message
}

func waitingFor(err error) (metav1.Condition, bool) {
	if err == nil {
		return metav1.Condition{Type: stageWaitingCondition, Status: metav1.ConditionFalse, Reason: stageWaitingCleared, Message: "No declared hold"}, true
	}
	o, ok := stageadmission.OutcomeOf(err)
	if !ok || o.After != 0 && o.After < waitingVisibleAfter {
		return metav1.Condition{}, false
	}
	return metav1.Condition{Type: stageWaitingCondition, Status: metav1.ConditionTrue, Reason: o.Reason, Message: err.Error()}, true
}
