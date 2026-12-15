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

package controller

import (
	"errors"
	"sort"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dag"
)

// ErrExecutionReadBound rejects a partial graph before it can imply readiness.
var ErrExecutionReadBound = errors.New("execution read exceeds 4096 references/edges or 65536 expansion visits")

// ExecutionReadGraph is a read-time projection, never persisted as a schedule.
type ExecutionReadGraph struct {
	Edges           []dag.Edge
	Waves           [][]string
	EmptyReferences []string
	CollidingNames  []string
	Cycle           []string
}

// ReadExecutionGraph shares the dispatcher/wave assembler's native expansion.
// The caller supplies current Project members; bounds stop dense fan-out early.
// Waves express topology, not dispatch permission, holds or observed Wave CRs.
func ReadExecutionGraph(tasks []tidev1.Task, plans []tidev1.Plan, phases []tidev1.Phase, milestones []tidev1.Milestone) (ExecutionReadGraph, error) {
	result := ExecutionReadGraph{Edges: []dag.Edge{}, Waves: [][]string{}, EmptyReferences: []string{}, CollidingNames: []string{}, Cycle: []string{}}
	if len(tasks)+len(plans)+len(phases)+len(milestones) > 4096 {
		return result, ErrExecutionReadBound
	}
	refs := []string{}
	appendRefs := func(values []string) bool {
		if len(refs)+len(values) > 4096 {
			return false
		}
		refs = append(refs, values...)
		return true
	}
	for _, t := range tasks {
		if !appendRefs(t.Spec.DependsOn) {
			return result, ErrExecutionReadBound
		}
	}
	for _, p := range plans {
		if !appendRefs(p.Spec.DependsOn) {
			return result, ErrExecutionReadBound
		}
	}
	for _, p := range phases {
		if !appendRefs(p.Spec.DependsOn) {
			return result, ErrExecutionReadBound
		}
	}
	resolver := buildScopeResolver(tasks, plans, phases, milestones)
	empty := map[string]bool{}
	for _, ref := range refs {
		if len(resolver.resolveScope(ref)) == 0 {
			empty[ref] = true
		}
	}
	for ref := range empty {
		result.EmptyReferences = append(result.EmptyReferences, ref)
	}
	sort.Strings(result.EmptyReferences)
	seen := map[dag.Edge]bool{}
	visits := 0
	err := walkGlobalEdges(resolver, tasks, plans, phases, func(from, to string) error {
		visits++
		if visits > 65536 {
			return ErrExecutionReadBound
		}
		edge := dag.Edge{From: from, To: to}
		if seen[edge] {
			return nil
		}
		if len(result.Edges) >= 4096 {
			return ErrExecutionReadBound
		}
		seen[edge] = true
		result.Edges = append(result.Edges, edge)
		return nil
	})
	if err != nil {
		return ExecutionReadGraph{}, err
	}
	sort.Slice(result.Edges, func(i, j int) bool {
		a, b := result.Edges[i], result.Edges[j]
		if a.From != b.From {
			return a.From < b.From
		}
		return a.To < b.To
	})
	result.CollidingNames = resolver.collisionNames()
	sort.Strings(result.CollidingNames)
	nodes := make([]string, 0, len(tasks))
	for _, t := range tasks {
		nodes = append(nodes, t.Name)
	}
	waves, err := dag.ComputeWaves(nodes, result.Edges)
	if err != nil {
		var cycle *dag.CycleError
		if errors.As(err, &cycle) {
			result.Cycle = cycle.InvolvedNodes
			return result, nil
		}
		return ExecutionReadGraph{}, err
	}
	if waves != nil {
		result.Waves = waves
	}
	return result, nil
}
