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
	"reflect"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TaskAcknowledgedCosts combines archived and currently acknowledged executor
// receipts. It is a read-only cost view, not financial admission: outstanding
// reservations and unavailable historical charges still require reconciliation.
// Callers must hold the Project Lease throughout observation and final Check.
type TaskAcknowledgedCosts struct {
	archive         *TaskSettlementInventory
	projection      *TaskSettlementInventory
	observed        *ProjectInventory
	checkArchive    *TaskCheckSettlementInventory
	checkProjection *TaskCheckSettlementInventory
}

// ReadTaskAcknowledgedCosts refuses pending money transactions and conflicts.
// The receipt limit applies to the union, including unarchived acknowledgments.
// Deleting Tasks remain included until their retained archive replaces them.
func ReadTaskAcknowledgedCosts(ctx context.Context, reader client.Reader, repo *gogit.Repository, project *tidev1.Project, limit int) (*TaskAcknowledgedCosts, error) {
	observed, err := ReadProjectInventory(ctx, reader, project)
	if err != nil {
		return nil, err
	}
	if observed.Project.Status.Budget.PendingUsage != nil {
		return nil, fmt.Errorf("acknowledged Task costs require cleared pending usage")
	}
	archive, err := ReadTaskSettlementInventory(ctx, repo, project.Namespace, projectScope(project), limit)
	if err != nil {
		return nil, err
	}
	projection := &TaskSettlementInventory{entries: archive.Settlements(), references: map[plumbing.ReferenceName]plumbing.Hash{}}
	byAttempt := make(map[plumbing.ReferenceName]TaskSettlement, len(projection.entries))
	for _, record := range projection.entries {
		byAttempt[taskSettlementReference(record.Task.UID, record.Execution.ID)] = record
	}
	for n := range observed.Tasks {
		task := &observed.Tasks[n]
		e := task.Status.StageExecution
		if e == nil {
			continue
		}
		prior, archived := byAttempt[taskSettlementReference(string(task.UID), e.ID)]
		if !e.Settled {
			if archived {
				return nil, fmt.Errorf("archived Task attempt is no longer acknowledged")
			}
			continue
		}
		// The inventory just authenticated this exact input and its ancestry.
		// Only reuse that proof for a byte-equivalent live receipt and the
		// same membership in this pass. The archive and object fences below
		// still run, including for every unarchived live acknowledgment.
		if archived && prior.Namespace == task.Namespace && task.Spec.ProjectRef != nil && *task.Spec.ProjectRef == prior.Project &&
			task.Spec.StageRef != nil && *task.Spec.StageRef == e.Parent && task.Spec.PlanRef == "" &&
			prior.Task == (tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: string(task.UID)}) && reflect.DeepEqual(prior.Execution, *e) {
			continue
		}
		input, err := ReadTaskExecutionInput(ctx, repo, task)
		if err != nil {
			return nil, err
		}
		record := TaskSettlement{Version: 1, Namespace: task.Namespace, Project: *task.Spec.ProjectRef, Task: input.Task, Ancestry: input.Ancestry, Execution: *e.DeepCopy()}
		if err := validateTaskSettlement(ctx, repo, &record); err != nil {
			return nil, err
		}
		if archived {
			if !reflect.DeepEqual(prior, record) {
				return nil, fmt.Errorf("live and archived Task acknowledgments conflict")
			}
			continue
		}
		if len(projection.entries) >= limit {
			return nil, fmt.Errorf("acknowledged Task receipt union exceeds bound")
		}
		projection.entries = append(projection.entries, record)
	}
	view := &TaskAcknowledgedCosts{archive: archive, projection: projection, observed: observed}
	if err := view.readCheckCosts(ctx, repo, project, limit); err != nil {
		return nil, err
	}
	if err := view.Check(ctx, reader, repo); err != nil {
		return nil, err
	}
	return view, nil
}

// ExecutorCost counts each attempt once for an original ancestor. Ancestor
// views overlap and must never be summed into the Project money ledger.
func (v *TaskAcknowledgedCosts) ExecutorCost(scope tidev1.ScopeRef) (int64, error) {
	if v == nil || v.projection == nil {
		return 0, fmt.Errorf("uninitialized acknowledged Task cost view")
	}
	return v.projection.ExecutorCost(scope)
}

// Check rechecks complete membership as well as observed object versions,
// detecting added/deleted Tasks even when Project status has not changed.
func (v *TaskAcknowledgedCosts) Check(ctx context.Context, reader client.Reader, repo *gogit.Repository) error {
	if v == nil || v.observed == nil || v.archive == nil {
		return fmt.Errorf("uninitialized acknowledged Task cost view")
	}
	fresh, err := ReadProjectInventory(ctx, reader, v.observed.Project)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(acknowledgedCostMembers(fresh), acknowledgedCostMembers(v.observed)) {
		return fmt.Errorf("acknowledged Task cost membership or versions changed")
	}
	if err := v.archive.Check(ctx, repo); err != nil {
		return err
	}
	if v.checkArchive == nil {
		return fmt.Errorf("uninitialized independent check archive")
	}
	return v.checkArchive.Check(ctx, repo)
}

func acknowledgedCostMembers(inventory *ProjectInventory) map[string][2]string {
	result := make(map[string][2]string, len(inventory.Tasks)+len(inventory.Stages))
	for _, task := range inventory.Tasks {
		result[string(task.UID)] = [2]string{task.Name, task.ResourceVersion}
	}
	for _, stage := range inventory.Stages {
		result[string(stage.UID)] = [2]string{stage.Name, stage.ResourceVersion}
	}
	return result
}
