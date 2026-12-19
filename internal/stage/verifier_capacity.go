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

// VerifyOutcomeCapacity counts both native verifier roles, including unreserved,
// terminal-unsettled, superseded and deleting intents. The caller owns the
// original Project admission Lease and must prove all other current authority.
// This read grants no reservation, stopped-work proof or Job permission.
func VerifyOutcomeCapacity(ctx context.Context, reader client.Reader, scope *tidev1.Stage, projectLimit int) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if reader == nil || scope == nil || scope.UID == "" || scope.ResourceVersion == "" || projectLimit < 1 {
		return fmt.Errorf("outcome capacity requires current Stage identity and positive Project verifier ceiling")
	}
	ancestry, err := ReadAncestry(ctx, reader, scope)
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
	for _, member := range ancestry.Stages {
		if graph.ResourceVersions[string(member.UID)] != member.ResourceVersion {
			return fmt.Errorf("outcome capacity requires current Stage ancestry membership")
		}
	}
	if err := checkOutcomeVerifierCapacity(scope, ancestry, inventory, projectLimit); err != nil {
		return err
	}
	if err := fenceCapacityInventory(ctx, reader, inventory); err != nil {
		return err
	}
	for _, member := range ancestry.Stages {
		var fresh tidev1.Stage
		if err := reader.Get(ctx, client.ObjectKeyFromObject(member), &fresh); err != nil {
			return err
		}
		if fresh.UID != member.UID || fresh.ResourceVersion != member.ResourceVersion || !fresh.DeletionTimestamp.IsZero() {
			return fmt.Errorf("outcome capacity ancestry changed")
		}
	}
	return nil
}

// ErrVerifierCapacityFull holds verifier admission until a sibling's receipt
// settles. Settlement wakes the Project's waiting work; the delay is a backstop.
var ErrVerifierCapacityFull = Wait("VerifierCapacityFull", 5*time.Second, errors.New("verifier concurrency is full"))

func checkOutcomeVerifierCapacity(scope *tidev1.Stage, ancestry *Ancestry, inventory *ProjectInventory, projectLimit int) error {
	if scope == nil {
		return fmt.Errorf("outcome capacity requires Stage identity")
	}
	return checkVerifierCapacity(tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}, ancestry, inventory, projectLimit)
}

func checkVerifierCapacity(candidate tidev1.ScopeRef, ancestry *Ancestry, inventory *ProjectInventory, projectLimit int) error {
	if ancestry == nil || ancestry.Project == nil || inventory == nil || candidate.UID == "" || projectLimit < 1 {
		return fmt.Errorf("verifier capacity requires original Project inventory and positive ceiling")
	}
	counts, occupied, err := readVerifierOccupancy(ancestry.Project, inventory)
	if err != nil {
		return err
	}
	if !occupied[candidate] {
		if err := counts.add(candidate.UID, string(ancestry.Project.UID)); err != nil {
			return err
		}
	}
	if counts.total > projectLimit {
		return fmt.Errorf("project %w", ErrVerifierCapacityFull)
	}
	for _, scope := range ancestry.Stages {
		if scope == nil {
			return fmt.Errorf("verifier capacity ancestry is incomplete")
		}
		limits := scope.Spec.Concurrency
		if limits != nil && limits.Verifier != nil && counts.stages[string(scope.UID)] > int(*limits.Verifier) {
			return fmt.Errorf("ancestor Stage %s %w", scope.Name, ErrVerifierCapacityFull)
		}
	}
	return nil
}

type verifierOccupancy struct {
	total   int
	stages  map[string]int
	parents map[string]tidev1.ScopeRef
	owners  map[string]string
}

func readVerifierOccupancy(project *tidev1.Project, inventory *ProjectInventory) (*verifierOccupancy, map[tidev1.ScopeRef]bool, error) {
	counts := &verifierOccupancy{stages: map[string]int{}, parents: map[string]tidev1.ScopeRef{}, owners: map[string]string{}}
	for _, scope := range inventory.Stages {
		uid := string(scope.UID)
		if uid == "" {
			return nil, nil, fmt.Errorf("verifier capacity Stage identity is incomplete")
		}
		if _, exists := counts.parents[uid]; exists {
			return nil, nil, fmt.Errorf("duplicate verifier capacity Stage identity")
		}
		counts.parents[uid] = scope.Spec.ParentRef
		counts.owners[uid] = uid
	}
	for _, task := range inventory.Tasks {
		if task.Spec.StageRef == nil {
			return nil, nil, fmt.Errorf("verifier capacity Task lacks original Stage membership")
		}
		uid := string(task.UID)
		if uid == "" || counts.owners[uid] != "" {
			return nil, nil, fmt.Errorf("duplicate or incomplete verifier capacity identity")
		}
		counts.owners[uid] = task.Spec.StageRef.UID
	}
	occupied := map[tidev1.ScopeRef]bool{}
	for _, scope := range inventory.Stages {
		active, err := outcomeOccupied(&scope)
		if err != nil {
			return nil, nil, err
		}
		if !active {
			continue
		}
		owner := tidev1.ScopeRef{Kind: kindStage, Name: scope.Name, UID: string(scope.UID)}
		if err := counts.add(owner.UID, string(project.UID)); err != nil {
			return nil, nil, err
		}
		occupied[owner] = true
	}
	for _, task := range inventory.Tasks {
		active, err := taskCheckOccupied(&task)
		if err != nil {
			return nil, nil, err
		}
		if !active {
			continue
		}
		owner := tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}
		if err := counts.add(owner.UID, string(project.UID)); err != nil {
			return nil, nil, err
		}
		occupied[owner] = true
	}
	return counts, occupied, nil
}

func (c *verifierOccupancy) add(owner, projectUID string) error {
	uid := c.owners[owner]
	seen := map[string]bool{}
	for range 4 {
		if uid == "" || seen[uid] {
			return fmt.Errorf("verifier occupancy ancestry is invalid")
		}
		seen[uid] = true
		c.stages[uid]++
		parent, ok := c.parents[uid]
		if !ok {
			return fmt.Errorf("verifier occupancy ancestor is unavailable")
		}
		if parent.Kind == kindProject && parent.UID == projectUID {
			c.total++
			return nil
		}
		if parent.Kind != kindStage {
			return fmt.Errorf("verifier occupancy Project changed")
		}
		uid = parent.UID
	}
	return fmt.Errorf("verifier occupancy ancestry exceeds depth limit")
}

func outcomeOccupied(scope *tidev1.Stage) (bool, error) {
	e := scope.Status.VerificationExecution
	if e == nil {
		return false, nil
	}
	if err := validateOutcomeExecution(scope, e); err != nil {
		return false, err
	}
	return !e.Settled, nil
}

// Fence historical inventory too: terminal or deleting receipts occupy capacity
// until their settlement acknowledgement. New writes remain Lease-serialized.
func fenceCapacityInventory(ctx context.Context, reader client.Reader, inventory *ProjectInventory) error {
	for _, scope := range inventory.Stages {
		if err := ctx.Err(); err != nil {
			return err
		}
		var fresh tidev1.Stage
		if err := reader.Get(ctx, client.ObjectKeyFromObject(&scope), &fresh); err != nil {
			return err
		}
		if fresh.UID != scope.UID || fresh.ResourceVersion != scope.ResourceVersion || fresh.DeletionTimestamp.IsZero() != scope.DeletionTimestamp.IsZero() {
			return fmt.Errorf("executor capacity Stage changed")
		}
	}
	for _, member := range inventory.Tasks {
		if err := ctx.Err(); err != nil {
			return err
		}
		var fresh tidev1.Task
		if err := reader.Get(ctx, client.ObjectKeyFromObject(&member), &fresh); err != nil {
			return err
		}
		if fresh.UID != member.UID || fresh.ResourceVersion != member.ResourceVersion || fresh.DeletionTimestamp.IsZero() != member.DeletionTimestamp.IsZero() {
			return fmt.Errorf("executor capacity Task changed")
		}
	}
	var project tidev1.Project
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := reader.Get(ctx, client.ObjectKeyFromObject(inventory.Project), &project); err != nil {
		return err
	}
	if project.UID != inventory.Project.UID || project.ResourceVersion != inventory.Project.ResourceVersion || !project.DeletionTimestamp.IsZero() {
		return fmt.Errorf("capacity Project changed")
	}
	return ctx.Err()
}
