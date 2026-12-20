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
	"errors"
	"fmt"
	"time"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VerifyTaskExecutorCapacity observes all ancestor executor ceilings. The caller
// must hold the Project admission Lease while using this check to publish intent
// or dispatch. An observation alone reserves no slot and authorizes no work.
func VerifyTaskExecutorCapacity(ctx context.Context, reader client.Reader, task *tidev1.Task) error {
	return verifyTaskCapacity(ctx, reader, task, checkTaskExecutorCapacity)
}

func verifyTaskCapacity(ctx context.Context, reader client.Reader, task *tidev1.Task, check func(*tidev1.Task, *Ancestry, *ProjectInventory) error) error {
	ancestry, err := ReadTaskAncestry(ctx, reader, task)
	if err != nil {
		return err
	}
	inventory, err := ReadProjectInventory(ctx, reader, ancestry.Project)
	if err != nil {
		return err
	}
	graph, err := inventory.CurrentGraph()
	if err != nil {
		return err
	}
	if graph.ResourceVersions[string(task.UID)] != task.ResourceVersion || task.ResourceVersion == "" {
		return fmt.Errorf("executor capacity requires current Task membership")
	}
	for _, scope := range ancestry.Stages {
		if graph.ResourceVersions[string(scope.UID)] != scope.ResourceVersion {
			return fmt.Errorf("executor capacity ancestry changed")
		}
	}
	if err := check(task, ancestry, inventory); err != nil {
		return err
	}
	if err := fenceCapacityInventory(ctx, reader, inventory); err != nil {
		return err
	}
	return fenceTaskApprovalAncestry(ctx, reader, task, ancestry)
}

func checkTaskExecutorCapacity(task *tidev1.Task, ancestry *Ancestry, inventory *ProjectInventory) error {
	parents := make(map[string]tidev1.ScopeRef, len(inventory.Stages))
	for _, scope := range inventory.Stages {
		parents[string(scope.UID)] = scope.Spec.ParentRef
	}
	counts := make(map[string]int)
	candidate := false
	for _, member := range inventory.Tasks {
		occupied, err := taskExecutorOccupied(&member)
		if err != nil {
			return err
		}
		if !occupied {
			continue
		}
		if member.UID == task.UID {
			candidate = true
		}
		if err := countTaskExecutor(member.Spec.StageRef, string(ancestry.Project.UID), parents, counts); err != nil {
			return err
		}
	}
	if !candidate {
		if err := countTaskExecutor(task.Spec.StageRef, string(ancestry.Project.UID), parents, counts); err != nil {
			return err
		}
	}
	for _, ancestor := range ancestry.Stages {
		limits := ancestor.Spec.Concurrency
		if limits != nil && limits.Executor != nil && counts[string(ancestor.UID)] > int(*limits.Executor) {
			return fmt.Errorf("ancestor Stage %s %w", ancestor.Name, ErrStageExecutorCapacityFull)
		}
	}
	return nil
}

// ErrStageExecutorCapacityFull holds executor admission until an occupant's
// receipt settles under an ancestor Stage's executor limit. Settlement wakes the
// Project's waiting work; the delay is a backstop.
var ErrStageExecutorCapacityFull = Wait("StageExecutorCapacityFull", 5*time.Second, errors.New("executor concurrency is full"))

// Terminal status alone does not prove that work stopped. Settlement is the
// receipt that releases occupancy, including for superseded/deleting Tasks.
func taskExecutorOccupied(task *tidev1.Task) (bool, error) {
	e := task.Status.StageExecution
	if e == nil {
		return false, nil
	}
	if task.Spec.StageRef == nil || e.Parent != *task.Spec.StageRef || e.OwnerUID != string(task.UID) {
		return false, fmt.Errorf("executor occupancy identity changed")
	}
	switch e.State {
	case plannerRequested, plannerRunning:
		if e.Settled {
			return false, fmt.Errorf("active executor claims settlement")
		}
		return true, nil
	case plannerCompleted, plannerFailed, plannerUnknown:
		return !e.Settled, nil
	default:
		return false, fmt.Errorf("executor occupancy has invalid state")
	}
}

func countTaskExecutor(ref *tidev1.TaskStageRef, projectUID string, parents map[string]tidev1.ScopeRef, counts map[string]int) error {
	if ref == nil {
		return fmt.Errorf("executor occupancy lacks Stage membership")
	}
	uid := ref.UID
	seen := make(map[string]bool)
	for range 4 {
		if uid == "" || seen[uid] {
			return fmt.Errorf("executor occupancy ancestry is invalid")
		}
		seen[uid] = true
		counts[uid]++
		parent, ok := parents[uid]
		if !ok {
			return fmt.Errorf("executor occupancy ancestor is unavailable")
		}
		if parent.Kind == kindProject && parent.UID == projectUID {
			return nil
		}
		if parent.Kind != kindStage {
			return fmt.Errorf("executor occupancy Project changed")
		}
		uid = parent.UID
	}
	return fmt.Errorf("executor occupancy ancestry exceeds depth limit")
}
