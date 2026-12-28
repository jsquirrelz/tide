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

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyTaskCheckCapacity counts durable independent intents, including
// unreserved and deleting work, against Project and every ancestor ceiling.
// The caller must hold the original Project Lease through the following write.
func VerifyTaskCheckCapacity(ctx context.Context, reader client.Reader, task *tidev1.Task, projectLimit int) error {
	if projectLimit < 1 {
		return fmt.Errorf("task check requires a positive Project verifier ceiling")
	}
	return verifyTaskCapacity(ctx, reader, task, func(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory) error {
		return checkTaskVerifierCapacity(task, ancestry, inventory, projectLimit)
	})
}

// Beside the ceilings, a Project checks one Task at a time. Every check integrates
// its Task into the run branch, so the first of several to finish outdates the
// others, and they are checked again. A check that has begun goes on.
func checkTaskVerifierCapacity(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory, projectLimit int) error {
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
	return nil
}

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
