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

package stage

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyTaskCheckCapacity counts durable independent intents, including
// unreserved and deleting work, against Project and every ancestor ceiling.
// The caller must hold the original Project Lease through the following write.
func VerifyTaskCheckCapacity(ctx context.Context, reader client.Reader, task *tidev1.Task, projectLimit int, now time.Time) error {
	if projectLimit < 1 {
		return fmt.Errorf("task check requires a positive Project verifier ceiling")
	}
	return verifyTaskCapacity(ctx, reader, task, func(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory) error {
		return checkTaskVerifierCapacity(task, ancestry, inventory, projectLimit, now)
	})
}

// Beside the ceilings, a Project checks one Task at a time. Every check integrates
// its Task into the run branch, so the first of several to finish outdates the
// others, and they are checked again. A check that has begun goes on.
func checkTaskVerifierCapacity(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory, projectLimit int, now time.Time) error {
	candidate := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
	if err := checkVerifierCapacity(candidate, ancestry, inventory, projectLimit); err != nil {
		return err
	}
	_, occupied, err := readVerifierOccupancy(ancestry.Project, inventory)
	if err != nil || occupied[candidate] {
		return err
	}
	for owner := range occupied {
		if owner.Kind == kindTask {
			return fmt.Errorf("check of Task %s integrates first: %w", owner.Name, ErrVerifierCapacityFull)
		}
	}
	for i := range inventory.Tasks {
		if sibling := &inventory.Tasks[i]; sibling.UID != task.UID && awaitsMerge(sibling, now) {
			return fmt.Errorf("task %s is merged first: %w", sibling.Name, ErrVerifierCapacityFull)
		}
	}
	if first := checkedBefore(task, inventory, now); first != nil {
		return fmt.Errorf("task %s finished first: %w", first.Name, ErrVerifierCapacityFull)
	}
	return nil
}

// checkedBefore returns the Task that waits longest for its check, if it finished
// before this one. Every waiting Task asks on its own, so without an order the turn
// goes to whichever asks first when a check ends.
//
// It is an order and never a lock: when nothing was checked for taskTurnGrace,
// that Task is held by something unseen here, and this one goes ahead.
func checkedBefore(task *tidev1.Task, inventory *ProjectInventory, now time.Time) *tidev1.Task {
	first, idleSince := task, time.Time{}
	for i := range inventory.Tasks {
		sibling := &inventory.Tasks[i]
		if e := sibling.Status.StageCheckExecution; e != nil && e.FinishedAt != nil && e.FinishedAt.After(idleSince) {
			idleSince = e.FinishedAt.Time
		}
		if sibling.UID != task.UID && waitsForItsTurn(sibling, inventory) && finishedBefore(sibling, first) {
			first = sibling
		}
	}
	if first == task {
		return nil
	}
	if at := first.Status.StageExecution.FinishedAt; at.After(idleSince) {
		idleSince = at.Time
	}
	if now.Sub(idleSince) >= taskTurnGrace {
		return nil
	}
	return first
}

// taskTurnGrace is well above the minute or two that the admission of a check takes.
const taskTurnGrace = 5 * time.Minute

func finishedBefore(left, right *tidev1.Task) bool {
	l, r := left.Status.StageExecution, right.Status.StageExecution
	if r == nil || r.FinishedAt == nil {
		return true
	}
	return cmp.Or(l.FinishedAt.Compare(r.FinishedAt.Time), cmp.Compare(left.UID, right.UID)) < 0
}

// waitsForItsTurn reports finished work of a current revision that nothing else
// holds. A lasting hold is published as the Waiting condition; this one is too short.
func waitsForItsTurn(task *tidev1.Task, inventory *ProjectInventory) bool {
	if !AwaitsTaskCheck(task) || !task.DeletionTimestamp.IsZero() || task.Spec.Culled != nil || meta.IsStatusConditionTrue(task.Status.Conditions, "Waiting") {
		return false
	}
	ref := task.Spec.StageRef
	return ref != nil && slices.ContainsFunc(inventory.Stages, func(scope tidev1.Stage) bool {
		plan := scope.Spec.Plan
		return string(scope.UID) == ref.UID && plan != nil && plan.Revision == ref.Revision && plan.Digest == ref.PlanDigest
	})
}

// awaitsMerge reports a Task whose check has just completed and is neither merged
// nor sent back yet. The merge follows the check by some seconds, and a check that
// begins in between runs on the old run branch.
func awaitsMerge(task *tidev1.Task, now time.Time) bool {
	e := CurrentTaskCheck(task)
	if e == nil || !e.Settled || e.State != plannerCompleted || e.FinishedAt == nil || now.Sub(e.FinishedAt.Time) >= taskMergeGrace {
		return false
	}
	ready := meta.FindStatusCondition(task.Status.Conditions, "StageReady")
	return ready == nil || ready.Status != metav1.ConditionTrue && ready.Reason == "TaskAcceptancePending"
}

// taskMergeGrace bounds how long the next check waits for the merge of a checked
// Task, so that one which an operator holds does not hold up the others.
const taskMergeGrace = 2 * time.Minute

func taskCheckOccupied(task *tidev1.Task) (bool, error) {
	e := task.Status.StageCheckExecution
	if e == nil || e.Settled && CurrentTaskCheck(task) == nil {
		return false, nil
	}
	if err := validateTaskCheckExecution(task, e); err != nil {
		return false, err
	}
	return !e.Settled, nil
}
