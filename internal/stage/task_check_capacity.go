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
	"context"
	"fmt"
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
	return nil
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
