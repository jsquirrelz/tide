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
	"crypto/sha256"
	"fmt"
	"math"
	"reflect"
	"slices"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

// TaskCheckSettlementInventory is a bounded observation of acknowledged independent check
// receipts only. It excludes live reservations and pending/unarchived charges.
// A caller must reconcile those sources, hold the Project Lease and Check again
// before using a projection for admission. This object never changes a tally.
type TaskCheckSettlementInventory struct {
	entries    []TaskCheckSettlement
	references map[plumbing.ReferenceName]plumbing.Hash
	limit      int
	owner      string
}

// ReadTaskCheckSettlementInventory returns no partial inventory on any error. The
// limit is 1..4096 receipts. Native reference scans bound directory entries,
// packed file bytes and lines without invoking the Git reference iterator.
func ReadTaskCheckSettlementInventory(ctx context.Context, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, limit int) (*TaskCheckSettlementInventory, error) {
	return readTaskCheckSettlementInventory(ctx, repo, namespace, project, nil, limit)
}

// ReadTaskCheckSettlementInventoryForTask retains the same immutable receipt
// validation while bounding loose reads to one Task's original UID directory.
func ReadTaskCheckSettlementInventoryForTask(ctx context.Context, repo *gogit.Repository, namespace string, project, task tidev1.ScopeRef, limit int) (*TaskCheckSettlementInventory, error) {
	if task.Kind != kindTask || !boundedText(task.Name, 253) || !boundedText(task.UID, 128) {
		return nil, fmt.Errorf("invalid Task check history owner")
	}
	return readTaskCheckSettlementInventory(ctx, repo, namespace, project, &task, limit)
}

func readTaskCheckSettlementInventory(ctx context.Context, repo *gogit.Repository, namespace string, project tidev1.ScopeRef, task *tidev1.ScopeRef, limit int) (*TaskCheckSettlementInventory, error) {
	if repo == nil || !boundedText(namespace, 63) || project.Kind != kindProject || !boundedText(project.Name, 253) || !boundedText(project.UID, 128) || limit < 1 || limit > taskSettlementInventoryMax {
		return nil, fmt.Errorf("invalid Task settlement inventory scope or bound")
	}
	owner := ""
	if task != nil {
		owner = fmt.Sprintf("%x", sha256.Sum256([]byte(task.UID)))
	}
	refs, err := scanSettlementOwnerReferences(ctx, repo, limit, taskCheckSettlementReferencePrefix, owner)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(refs))
	for name := range refs {
		names = append(names, name.String())
	}
	slices.Sort(names)
	inventory := &TaskCheckSettlementInventory{references: refs, limit: limit, owner: owner, entries: make([]TaskCheckSettlement, 0, len(names))}
	for _, name := range names {
		reference := plumbing.NewHashReference(plumbing.ReferenceName(name), refs[plumbing.ReferenceName(name)])
		_, record, err := readTaskCheckSettlementReference(ctx, repo, reference)
		if err != nil {
			return nil, err
		}
		if record.Namespace != namespace || record.Project != project || task != nil && record.Task != *task {
			return nil, fmt.Errorf("task settlement inventory contains a different Project or namespace")
		}
		inventory.entries = append(inventory.entries, *record)
	}
	if err := inventory.Check(ctx, repo); err != nil {
		return nil, err
	}
	return inventory, nil
}

// Check detects additions, removals and changes since observation. The caller's
// Project Lease must serialize legitimate publishers across the entire action.
func (i *TaskCheckSettlementInventory) Check(ctx context.Context, repo *gogit.Repository) error {
	if i == nil || repo == nil || i.references == nil || i.limit < 1 || i.limit > taskSettlementInventoryMax {
		return fmt.Errorf("task settlement inventory is not initialized")
	}
	current, err := scanSettlementOwnerReferences(ctx, repo, i.limit, taskCheckSettlementReferencePrefix, i.owner)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, i.references) {
		return fmt.Errorf("task settlement inventory changed")
	}
	return nil
}

// Settlements returns detached receipts in stable reference-name order.
func (i *TaskCheckSettlementInventory) Settlements() []TaskCheckSettlement {
	if i == nil {
		return nil
	}
	result := make([]TaskCheckSettlement, len(i.entries))
	for n, entry := range i.entries {
		result[n] = entry
		result[n].Execution = *entry.Execution.DeepCopy()
		result[n].Ancestry = append([]TaskInputAncestor(nil), entry.Ancestry...)
	}
	return result
}

// CheckCost projects each acknowledged attempt once into a Stage's original
// ancestor membership. Views for multiple ancestors overlap; never add them to
// Project spend or to each other. Missing ancestry and overflow are errors.
func (i *TaskCheckSettlementInventory) CheckCost(scope tidev1.ScopeRef) (int64, error) {
	if i == nil || i.references == nil || scope.Kind != kindStage || !boundedText(scope.Name, 253) || !boundedText(scope.UID, 128) {
		return 0, fmt.Errorf("invalid Task settlement cost scope")
	}
	var total int64
	for _, record := range i.entries {
		if len(record.Ancestry) == 0 {
			return 0, ErrTaskSettlementAncestryUnknown
		}
		for _, entry := range record.Ancestry {
			if entry.Stage.UID != scope.UID {
				continue
			}
			if entry.Stage != scope {
				return 0, fmt.Errorf("task settlement Stage identity changed")
			}
			cost := *record.Execution.SettledCostCents
			if cost > math.MaxInt64-total {
				return 0, fmt.Errorf("task settlement cost projection would overflow")
			}
			total += cost
			break
		}
	}
	return total, nil
}
