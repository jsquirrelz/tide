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
	"sort"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dag"
)

// TaskExecutionGraph describes dependency layers of observed current Tasks.
// It does not authorize dispatch or prove complete materialization/acceptance.
type TaskExecutionGraph struct {
	Nodes           []string
	Edges           []dag.Edge
	Waves           [][]string
	EmptyReferences []string
}

// ReadTaskExecutionGraph expands accepted execution prerequisites through native
// containment. Plan evidence gates planning/readiness, not completion of its
// descendant Tasks, so it cannot create an executor-to-executor completion edge.
func ReadTaskExecutionGraph(project tidev1.ScopeRef, scopes []ProjectGraphScope, limits *tidev1.StageLimits) (*TaskExecutionGraph, error) {
	if err := ValidateProjectDependenciesWithLimits(project, scopes, limits); err != nil {
		return nil, err
	}
	g := projectGraph{scopes: make(map[string]ProjectGraphScope), children: make(map[string][]string)}
	out := &TaskExecutionGraph{Nodes: []string{}, Edges: []dag.Edge{}, Waves: [][]string{}, EmptyReferences: []string{}}
	for _, scope := range scopes {
		g.scopes[scope.Scope.UID] = scope
		g.children[scope.Parent.UID] = append(g.children[scope.Parent.UID], scope.Scope.UID)
		if scope.Scope.Kind == kindTask {
			out.Nodes = append(out.Nodes, scope.Scope.UID)
		}
	}
	empty := make(map[string]bool)
	tasks := func(ref tidev1.ScopeRef) []string {
		var found []string
		for _, uid := range g.leaves(ref.UID) {
			if g.scopes[uid].Scope.Kind == kindTask {
				found = append(found, uid)
			}
		}
		if len(found) == 0 {
			empty[fmt.Sprintf("%s/%s (UID %s)", ref.Kind, ref.Name, ref.UID)] = true
		}
		return found
	}
	edges := make(map[dag.Edge]bool)
	for _, scope := range scopes {
		for _, ref := range scope.Execution {
			if ref.Evidence != evidenceAccepted {
				continue
			}
			if target := g.scopes[ref.Target.UID]; !target.answersPin(ref.Revision) {
				empty[fmt.Sprintf("%s/%s (UID %s, superseded revision %d)", ref.Target.Kind, ref.Target.Name, ref.Target.UID, ref.Revision)] = true
				continue
			}
			sources, targets := tasks(ref.Target), tasks(scope.Scope)
			for _, source := range sources {
				for _, target := range targets {
					edges[dag.Edge{From: source, To: target}] = true
				}
			}
		}
	}
	for edge := range edges {
		out.Edges = append(out.Edges, edge)
	}
	for ref := range empty {
		out.EmptyReferences = append(out.EmptyReferences, ref)
	}
	sort.Strings(out.Nodes)
	sort.Strings(out.EmptyReferences)
	sort.Slice(out.Edges, func(i, j int) bool {
		a, b := out.Edges[i], out.Edges[j]
		return a.From < b.From || a.From == b.From && a.To < b.To
	})
	waves, err := dag.ComputeWaves(out.Nodes, out.Edges)
	if err != nil {
		return nil, err
	}
	if waves != nil {
		out.Waves = waves
	}
	return out, nil
}
