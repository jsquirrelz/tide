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

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ErrInventoryVersionChanged indicates a concurrent write to the same live
// Project, or to a live member a Project-wide read fences: a race a fresh read
// resolves. Identity changes, deletion and failed reads are separate errors.
var ErrInventoryVersionChanged = ObservationChanged("project version changed during inventory read")

const inventoryReadLimit = 4096
const inventoryPageSize = 128

// ProjectInventory retains all observed Project members, including old revisions.
// Current graph projection must select immutable manifest memberships rather
// than treating retained work as active. It is an in-memory snapshot only.
type ProjectInventory struct {
	Project *tidev1alpha3.Project
	Stages  []tidev1alpha3.Stage
	Tasks   []tidev1alpha3.Task
}

// ReadProjectInventory uses a direct API reader and bounded namespace pagination.
// Stage objects have no established complete Project label index, so filtering
// happens after reads; unrelated records count against the namespace scan bound.
// Each kind scan permits at most 4096 records/pages. Partial or inconsistent
// results are errors, never an incomplete successful inventory. Project identity
// and resourceVersion are rechecked after all lists. Callers still own Project
// admission serialization and final per-object fences; lists are not one atomic
// cross-kind snapshot. No historical records are deleted or counted as active.
func ReadProjectInventory(ctx context.Context, reader client.Reader, expected *tidev1alpha3.Project) (*ProjectInventory, error) {
	if reader == nil || expected == nil || expected.Name == "" || expected.Namespace == "" || expected.UID == "" {
		return nil, fmt.Errorf("project identity and authoritative reader are required")
	}
	if shared, ok := reader.(*currentObservation); ok && shared.active && !shared.freshInventory {
		return shared.projectInventory(ctx, expected)
	}
	return readProjectInventory(ctx, reader, expected)
}

func readProjectInventory(ctx context.Context, reader client.Reader, expected *tidev1alpha3.Project) (*ProjectInventory, error) {
	var project tidev1alpha3.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &project); err != nil {
		return nil, err
	}
	if project.UID != expected.UID || project.Name != expected.Name || project.Namespace != expected.Namespace {
		return nil, fmt.Errorf("project identity or resourceVersion changed")
	}
	if project.ResourceVersion == "" || !project.DeletionTimestamp.IsZero() || project.Spec.TopologyMode.Effective() != tidev1alpha3.TopologyModeStages {
		return nil, fmt.Errorf("inventory requires an active Stage-mode Project")
	}
	if expected.ResourceVersion != "" && expected.ResourceVersion != project.ResourceVersion {
		return nil, ErrInventoryVersionChanged
	}
	inventory := &ProjectInventory{Project: &project}
	seen := make(map[string]bool)
	if err := inventory.readStages(ctx, reader, seen); err != nil {
		return nil, err
	}
	if err := inventory.readTasks(ctx, reader, seen); err != nil {
		return nil, err
	}
	var final tidev1alpha3.Project
	if err := reader.Get(ctx, client.ObjectKeyFromObject(expected), &final); err != nil {
		return nil, err
	}
	if final.UID != project.UID || final.Name != project.Name || final.Namespace != project.Namespace || final.ResourceVersion == "" || !final.DeletionTimestamp.IsZero() || final.Spec.TopologyMode.Effective() != tidev1alpha3.TopologyModeStages {
		return nil, fmt.Errorf("project changed during inventory read")
	}
	if final.ResourceVersion != project.ResourceVersion {
		return nil, ErrInventoryVersionChanged
	}
	return inventory, nil
}

type inventoryPagination struct {
	token, version string
	count, pages   int
	seen           map[string]bool
}

func (p *inventoryPagination) next(version, token string, count int) error {
	p.pages++
	p.count += count
	if p.count > inventoryReadLimit || p.pages > inventoryReadLimit {
		return fmt.Errorf("namespace inventory scan exceeds 4096 records or pages")
	}
	if version == "" {
		return fmt.Errorf("inventory list has no resourceVersion")
	}
	if p.version != "" && version != p.version {
		return fmt.Errorf("inventory list snapshot changed between pages")
	}
	p.version = version
	if token != "" {
		if p.seen == nil {
			p.seen = make(map[string]bool)
		}
		if p.seen[token] {
			return fmt.Errorf("inventory pagination repeated a continuation token")
		}
		p.seen[token] = true
	}
	p.token = token
	return nil
}

func (i *ProjectInventory) readStages(ctx context.Context, reader client.Reader, seen map[string]bool) error {
	var pagination inventoryPagination
	for {
		var page tidev1alpha3.StageList
		if err := reader.List(ctx, &page, client.InNamespace(i.Project.Namespace), client.Limit(inventoryPageSize), client.Continue(pagination.token)); err != nil {
			return fmt.Errorf("list Project Stages: %w", err)
		}
		if err := pagination.next(page.ResourceVersion, page.Continue, len(page.Items)); err != nil {
			return err
		}
		for _, scope := range page.Items {
			if scope.Spec.ProjectRef.UID != string(i.Project.UID) {
				continue
			}
			if err := i.validateMember(&scope, scope.Spec.ProjectRef, seen); err != nil {
				return err
			}
			i.Stages = append(i.Stages, scope)
		}
		if pagination.token == "" {
			return nil
		}
	}
}

func (i *ProjectInventory) readTasks(ctx context.Context, reader client.Reader, seen map[string]bool) error {
	var pagination inventoryPagination
	for {
		var page tidev1alpha3.TaskList
		if err := reader.List(ctx, &page, client.InNamespace(i.Project.Namespace), client.Limit(inventoryPageSize), client.Continue(pagination.token)); err != nil {
			return fmt.Errorf("list Project Tasks: %w", err)
		}
		if err := pagination.next(page.ResourceVersion, page.Continue, len(page.Items)); err != nil {
			return err
		}
		for _, scope := range page.Items {
			if scope.Spec.ProjectRef == nil || scope.Spec.ProjectRef.UID != string(i.Project.UID) {
				continue
			}
			if scope.Spec.StageRef == nil || scope.Spec.PlanRef != "" {
				return fmt.Errorf("project inventory Task has conflicting ownership")
			}
			if err := i.validateMember(&scope, *scope.Spec.ProjectRef, seen); err != nil {
				return err
			}
			i.Tasks = append(i.Tasks, scope)
		}
		if pagination.token == "" {
			return nil
		}
	}
}

func (i *ProjectInventory) validateMember(object client.Object, project tidev1alpha3.ScopeRef, seen map[string]bool) error {
	if project != projectScope(i.Project) || object.GetNamespace() != i.Project.Namespace || object.GetUID() == "" || object.GetUID() == i.Project.UID || object.GetName() == "" || object.GetResourceVersion() == "" {
		return fmt.Errorf("inventory member identity or Project binding is inconsistent")
	}
	uid := string(object.GetUID())
	if seen[uid] {
		return fmt.Errorf("duplicate inventory member UID")
	}
	seen[uid] = true
	return nil
}
