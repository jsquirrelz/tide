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
	"github.com/jsquirrelz/tide/pkg/dag"
	"k8s.io/apimachinery/pkg/util/validation"
)

// ChildBinding records an observed child identity for resolving a manifest.
// Revision is the child's own plan revision for a Stage, or its owning Stage's
// plan revision for a Task. Callers verify these values through authoritative
// reads; this in-memory table is not a persisted child inventory or seal.
type ChildBinding struct {
	ChildKey string
	Scope    tidev1alpha3.ScopeRef
	Revision int64
}

// ResolvePrerequisites replaces symbolic keys with immutable identity/revision
// references, rejecting aliases and self edges. It returns no partial result.
// External references still require authoritative same-Project/namespace and
// revision validation. Resolving names does not authorize dispatch.
func ResolvePrerequisites(owner tidev1alpha3.ScopeRef, refs []ProposalPrerequisite, bindings []ChildBinding, execution bool) ([]tidev1alpha3.StagePrerequisite, error) {
	if !validBoundScope(owner) {
		return nil, fmt.Errorf("invalid prerequisite owner")
	}
	byKey, byUID, err := indexChildBindings(bindings)
	if err != nil {
		return nil, err
	}
	if err = validateProposalPrerequisites(refs, execution); err != nil {
		return nil, err
	}
	out := make([]tidev1alpha3.StagePrerequisite, 0, len(refs))
	seen := make(map[string]bool, len(refs))
	for _, ref := range refs {
		target := tidev1alpha3.StagePrerequisite{Revision: ref.Revision, Evidence: ref.Evidence}
		if ref.ChildKey != "" {
			binding, ok := byKey[ref.ChildKey]
			if !ok {
				return nil, fmt.Errorf("unresolved manifest child key %q", ref.ChildKey)
			}
			target.Target = binding.Scope
			target.Revision = binding.Revision
		} else {
			target.Target = *ref.Target
		}
		if target.Target.UID == owner.UID {
			return nil, fmt.Errorf("child cannot depend on itself")
		}
		if target.Evidence == "plan" && target.Target.Kind != kindStage {
			return nil, fmt.Errorf("plan evidence requires a Stage target")
		}
		if binding, ok := byUID[target.Target.UID]; ok && (binding.Scope != target.Target || binding.Revision != target.Revision) {
			return nil, fmt.Errorf("dependency contradicts observed child binding")
		}
		if seen[target.Target.UID] {
			return nil, fmt.Errorf("duplicate or conflicting dependency target")
		}
		seen[target.Target.UID] = true
		out = append(out, target)
	}
	return sortedPrerequisites(out)
}

func validBoundScope(ref tidev1alpha3.ScopeRef) bool {
	return (ref.Kind == kindStage || ref.Kind == kindTask) && boundedText(ref.UID, 128) && len(validation.IsDNS1123Subdomain(ref.Name)) == 0
}

func indexChildBindings(bindings []ChildBinding) (map[string]ChildBinding, map[string]ChildBinding, error) {
	if len(bindings) > 16 {
		return nil, nil, fmt.Errorf("child binding limit exceeded")
	}
	byKey := make(map[string]ChildBinding, len(bindings))
	byUID := make(map[string]ChildBinding, len(bindings))
	names := make(map[string]bool, len(bindings))
	for _, binding := range bindings {
		if !boundedText(binding.ChildKey, 64) || !validBoundScope(binding.Scope) || binding.Revision < 1 {
			return nil, nil, fmt.Errorf("invalid child identity or revision binding")
		}
		if _, ok := byKey[binding.ChildKey]; ok {
			return nil, nil, fmt.Errorf("duplicate bound child key")
		}
		if _, ok := byUID[binding.Scope.UID]; ok {
			return nil, nil, fmt.Errorf("duplicate bound child UID")
		}
		name := binding.Scope.Kind + "/" + binding.Scope.Name
		if names[name] {
			return nil, nil, fmt.Errorf("duplicate bound child name")
		}
		names[name] = true
		byKey[binding.ChildKey] = binding
		byUID[binding.Scope.UID] = binding
	}
	return byKey, byUID, nil
}

// ValidateChildGraph rejects cycles in one resolved direct-child graph using the
// shared DAG implementation. Invoke separately for planning and execution.
// It cannot detect cycles through external scopes or expansion/completion
// barriers; admission must also validate both complete Project graphs.
func ValidateChildGraph(bindings []ChildBinding, prerequisites map[string][]tidev1alpha3.StagePrerequisite) error {
	_, byUID, err := indexChildBindings(bindings)
	if err != nil {
		return err
	}
	if len(prerequisites) > len(bindings) {
		return fmt.Errorf("dependency owners exceed child inventory")
	}
	nodes := make([]string, 0, len(bindings))
	for _, binding := range bindings {
		nodes = append(nodes, binding.Scope.UID)
	}
	edges := make([]dag.Edge, 0)
	for owner, refs := range prerequisites {
		if _, ok := byUID[owner]; !ok {
			return fmt.Errorf("unknown child dependency owner")
		}
		if len(refs) > 32 {
			return fmt.Errorf("child dependency limit exceeded")
		}
		for _, ref := range refs {
			if target, ok := byUID[ref.Target.UID]; ok {
				if target.Scope != ref.Target || target.Revision != ref.Revision {
					return fmt.Errorf("graph reference contradicts observed child binding")
				}
				edges = append(edges, dag.Edge{From: ref.Target.UID, To: owner})
			}
		}
	}
	_, err = dag.ComputeWaves(nodes, edges)
	return err
}
