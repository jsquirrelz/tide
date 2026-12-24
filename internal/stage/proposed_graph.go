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
	"fmt"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// ValidateProposedGraph overlays the complete proposed batch on a copied
// authoritative inventory, then validates Project-wide barriers and structural
// limits before writes. Existing children retain their observed UIDs, allowing
// interrupted batches to recover. Missing children use private hypothetical
// identities, never returned or persisted. This does not validate capabilities,
// artifact hashes, approval or establish admission ownership.
func (i *ProjectInventory) ValidateProposedGraph(proposals []PendingChildProposal) error {
	if i == nil || i.Project == nil {
		return fmt.Errorf("project inventory is required")
	}
	if err := preflightPendingProposals(proposals); err != nil {
		return err
	}
	// Validate all observed identities, including history, before replacing any
	// dependency fields in the private hypothetical snapshot.
	if _, err := i.indexGraphMembers(); err != nil {
		return err
	}
	objects, uids, err := i.proposalObjects()
	if err != nil {
		return err
	}
	overlay := &ProjectInventory{Project: i.Project.DeepCopy()}
	bindings := make([]ChildBinding, len(proposals))
	for n, proposal := range proposals {
		identity, binding := pendingIntentIdentity(PendingChildIntent{Pending: proposal.Pending})
		if identity.Project != projectScope(i.Project) || identity.Namespace != i.Project.Namespace {
			return fmt.Errorf("proposal is outside inventory Project or namespace")
		}
		name := binding.Scope.Kind + "/" + binding.Scope.Name
		current := objects[name]
		if current != nil {
			if err := matchPendingChild(proposal.Pending, current); err != nil {
				return err
			}
		} else {
			current = proposal.Pending.DeepCopyObject().(client.Object)
			uid := fmt.Sprintf("hypothetical-child-%d", n)
			if uids[uid] {
				return fmt.Errorf("hypothetical identity collides with inventory")
			}
			if proposalReferencesUID(proposals, uid) {
				return fmt.Errorf("external reference requires an observed identity")
			}
			current.SetUID(types.UID(uid))
			current.SetResourceVersion("hypothetical")
			objects[name] = current
			uids[uid] = true
		}
		binding.Scope.UID = string(current.GetUID())
		bindings[n] = binding
	}
	for n, proposal := range proposals {
		planning, err := ResolvePrerequisites(bindings[n].Scope, proposal.Planning, bindings, false)
		if err != nil {
			return err
		}
		execution, err := ResolvePrerequisites(bindings[n].Scope, proposal.Execution, bindings, true)
		if err != nil {
			return err
		}
		switch obj := objects[bindings[n].Scope.Kind+"/"+bindings[n].Scope.Name].(type) {
		case *tidev1alpha3.Stage:
			obj.Spec.PlanningPrerequisites = planning
			obj.Spec.ExecutionDependencies = execution
		case *tidev1alpha3.Task:
			obj.Spec.ExecutionDependencies = execution
		}
	}
	for _, object := range objects {
		switch obj := object.(type) {
		case *tidev1alpha3.Stage:
			overlay.Stages = append(overlay.Stages, *obj)
		case *tidev1alpha3.Task:
			overlay.Tasks = append(overlay.Tasks, *obj)
		}
	}
	graph, err := overlay.CurrentGraph()
	if err != nil {
		return err
	}
	if err := overlay.validateActiveCapacity(graph); err != nil {
		return err
	}
	owners := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		if graph.ResourceVersions[binding.Scope.UID] == "" {
			return fmt.Errorf("proposal is outside current reachable revision")
		}
		owners = append(owners, binding.Scope.UID)
	}
	return graph.CheckCurrentPins(owners...)
}

func proposalReferencesUID(proposals []PendingChildProposal, uid string) bool {
	for _, p := range proposals {
		for _, refs := range [][]ProposalPrerequisite{p.Planning, p.Execution} {
			for _, ref := range refs {
				if ref.Target != nil && ref.Target.UID == uid {
					return true
				}
			}
		}
	}
	return false
}

func (i *ProjectInventory) proposalObjects() (map[string]client.Object, map[string]bool, error) {
	objects := make(map[string]client.Object, len(i.Stages)+len(i.Tasks))
	uids := map[string]bool{string(i.Project.UID): true}
	add := func(kind string, object client.Object, refs ...[]tidev1alpha3.StagePrerequisite) error {
		key := kind + "/" + object.GetName()
		if objects[key] != nil {
			return fmt.Errorf("duplicate inventory member name")
		}
		objects[key] = object
		uids[string(object.GetUID())] = true
		for _, list := range refs {
			for _, ref := range list {
				uids[ref.Target.UID] = true
			}
		}
		return nil
	}
	for n := range i.Stages {
		obj := i.Stages[n].DeepCopy()
		if err := add(kindStage, obj, obj.Spec.PlanningPrerequisites, obj.Spec.ExecutionDependencies); err != nil {
			return nil, nil, err
		}
	}
	for n := range i.Tasks {
		obj := i.Tasks[n].DeepCopy()
		if err := add(kindTask, obj, obj.Spec.ExecutionDependencies); err != nil {
			return nil, nil, err
		}
	}
	return objects, uids, nil
}
