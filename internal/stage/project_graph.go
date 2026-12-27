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
)

// ProjectGraphScope is one current-revision member of an authoritative Project
// topology snapshot. The caller must supply complete current containment and
// every referenced target, under Project admission serialization. This is not
// a persisted schedule, an active inventory count, or evidence of acceptance.
type ProjectGraphScope struct {
	Scope, Parent       tidev1alpha3.ScopeRef
	Revision            int64
	Planning, Execution []tidev1alpha3.StagePrerequisite
	// planPins of a Stage. Zero answers only the exact Revision.
	// Only an existing pin to the same Stage UID may outlive a withdrawal.
	// Keep that edge for cycle checks. It can never provide current evidence.
	answered, withdrawn int64
}

// answersPin reports whether the current revision is the work that a pin to
// revision waits for.
func (s *ProjectGraphScope) answersPin(revision int64) bool {
	return revision == s.Revision || s.answered > 0 && s.answered <= revision && revision < s.Revision
}

type projectGraph struct {
	limits   EffectiveLimits
	scopes   map[string]ProjectGraphScope
	children map[string][]string
	nodes    []string
	edges    []dag.Edge
}

// ValidateProjectDependencies checks pinned identities/revisions and dependency
// deadlocks including containment and completion barriers. It also checks cycles
// spanning planning and execution declarations. Namespace/Project membership
// must already be verified by the authoritative snapshot reader. At most 4096
// supplied scopes are inspected; active limits remain a separate admission check.
// Expanded dependency edges are independently bounded to 4096 in each graph.
func ValidateProjectDependencies(project tidev1alpha3.ScopeRef, scopes []ProjectGraphScope) error {
	return ValidateProjectDependenciesWithLimits(project, scopes, nil)
}

// ValidateProjectDependenciesWithLimits applies the Project's structural graph
// limits as well as the qualified ceilings. Active counts and manifest sizes
// require separate runtime evidence and transport checks.
func ValidateProjectDependenciesWithLimits(project tidev1alpha3.ScopeRef, scopes []ProjectGraphScope, overrides *tidev1alpha3.StageLimits) error {
	limits, err := ResolveLimits(overrides)
	if err != nil {
		return err
	}

	if project.Kind != kindProject || !boundedText(project.UID, 128) || project.Name == "" {
		return fmt.Errorf("invalid graph Project identity")
	}
	if len(scopes) > 4096 {
		return fmt.Errorf("project graph inventory exceeds read bound")
	}
	g := projectGraph{limits: limits, scopes: make(map[string]ProjectGraphScope, len(scopes)), children: make(map[string][]string)}
	names := make(map[string]bool, len(scopes))
	for _, scope := range scopes {
		if !validBoundScope(scope.Scope) || scope.Revision < 1 || scope.Scope.UID == project.UID {
			return fmt.Errorf("invalid graph scope identity or revision")
		}
		name := scope.Scope.Kind + "/" + scope.Scope.Name
		if _, exists := g.scopes[scope.Scope.UID]; exists || names[name] {
			return fmt.Errorf("duplicate graph scope identity")
		}
		names[name] = true
		g.scopes[scope.Scope.UID] = scope
		g.children[scope.Parent.UID] = append(g.children[scope.Parent.UID], scope.Scope.UID)
	}
	for _, children := range g.children {
		if len(children) > limits.MaxChildren {
			return fmt.Errorf("project child count exceeds configured limit")
		}
	}
	for _, scope := range scopes {
		if err := g.addContainment(project, scope); err != nil {
			return err
		}
		if err := g.addReferences(scope); err != nil {
			return err
		}
	}
	if _, err := dag.ComputeWaves(g.nodes, g.edges); err != nil {
		return fmt.Errorf("project dependency barrier cycle: %w", err)
	}
	return g.checkExpandedLimits()
}

func graphEvent(uid, phase string) string { return uid + "/" + phase }

func (g *projectGraph) addContainment(project tidev1alpha3.ScopeRef, scope ProjectGraphScope) error {
	uid := scope.Scope.UID
	start, accepted := graphEvent(uid, "start"), graphEvent(uid, evidenceAccepted)
	g.nodes = append(g.nodes, start, accepted)
	g.edges = append(g.edges, dag.Edge{From: start, To: accepted})
	if scope.Scope.Kind == kindStage {
		plan := graphEvent(uid, "plan")
		g.nodes = append(g.nodes, plan)
		g.edges = append(g.edges, dag.Edge{From: plan, To: start})
	}
	if scope.Parent == project {
		if scope.Scope.Kind != kindStage {
			return fmt.Errorf("task cannot be a Project root")
		}
		return nil
	}
	parent, exists := g.scopes[scope.Parent.UID]
	if !exists || parent.Scope != scope.Parent || parent.Scope.Kind != kindStage {
		return fmt.Errorf("missing or mismatched graph parent")
	}
	if scope.Scope.Kind == kindTask && scope.Revision != parent.Revision {
		return fmt.Errorf("task graph revision differs from owning Stage")
	}
	// Check hierarchy separately: parent plan/start edges alone could otherwise
	// obscure invalid containment as a generic dependency cycle.
	current := scope
	maxParents := g.limits.MaxDepth - 1
	if scope.Scope.Kind == kindTask {
		maxParents = g.limits.MaxDepth
	}
	for depth := 0; current.Parent != project; depth++ {
		if depth >= maxParents {
			return fmt.Errorf("graph containment is cyclic or exceeds Stage depth")
		}
		next, ok := g.scopes[current.Parent.UID]
		if !ok || next.Scope != current.Parent || next.Scope.Kind != kindStage {
			return fmt.Errorf("missing or mismatched graph ancestor")
		}
		current = next
	}
	ownPlan := start
	if scope.Scope.Kind == kindStage {
		ownPlan = graphEvent(uid, "plan")
	}
	g.edges = append(g.edges,
		dag.Edge{From: graphEvent(parent.Scope.UID, "plan"), To: ownPlan},
		dag.Edge{From: graphEvent(parent.Scope.UID, "start"), To: start},
		dag.Edge{From: accepted, To: graphEvent(parent.Scope.UID, evidenceAccepted)})
	return nil
}

func (g *projectGraph) addReferences(scope ProjectGraphScope) error {
	if scope.Scope.Kind == kindTask && len(scope.Planning) != 0 {
		return fmt.Errorf("task cannot have planning prerequisites")
	}
	for _, execution := range []bool{false, true} {
		refs, phase := scope.Planning, "plan"
		if execution {
			refs, phase = scope.Execution, "start"
		}
		if len(refs) > g.limits.MaxDependencies {
			return fmt.Errorf("project dependency declarations exceed configured limit")
		}
		normalized, err := normalizeFinalReferences(scope.Scope, refs, execution)
		if err != nil {
			return err
		}
		for _, ref := range normalized {
			target, exists := g.scopes[ref.Target.UID]
			if !exists || target.Scope != ref.Target || !target.answersPin(ref.Revision) && ref.Revision > target.withdrawn {
				return fmt.Errorf("dependency target identity or revision is absent or mismatched")
			}
			if ref.Evidence == evidenceAccepted && (g.isAncestor(scope.Scope.UID, target.Scope.UID) || g.isAncestor(target.Scope.UID, scope.Scope.UID)) {
				return fmt.Errorf("completion dependency cannot join ancestors and descendants")
			}
			g.edges = append(g.edges, dag.Edge{From: graphEvent(ref.Target.UID, ref.Evidence), To: graphEvent(scope.Scope.UID, phase)})
		}
	}
	return nil
}

func (g *projectGraph) isAncestor(ancestor, uid string) bool {
	for range 5 {
		scope, ok := g.scopes[uid]
		if !ok {
			return false
		}
		if scope.Parent.UID == ancestor {
			return true
		}
		uid = scope.Parent.UID
	}
	return false
}

// Leaves preserve an unexpanded Stage as a barrier. A later decomposition must
// validate again; a current unplanned Stage cannot conceal future excess edges.
func (g *projectGraph) leaves(uid string) []string {
	out := make([]string, 0)
	stack := []string{uid}
	for len(stack) > 0 {
		current := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		children := g.children[current]
		if len(children) == 0 {
			out = append(out, current)
		} else {
			stack = append(stack, children...)
		}
	}
	return out
}

func (g *projectGraph) checkExpandedLimits() error {
	for _, execution := range []bool{false, true} {
		seen := make(map[dag.Edge]bool)
		for _, scope := range g.scopes {
			refs := scope.Planning
			owners := []string{graphEvent(scope.Scope.UID, "plan")}
			if execution {
				refs = scope.Execution
				owners = g.leaves(scope.Scope.UID)
			}
			for _, ref := range refs {
				targets := []string{graphEvent(ref.Target.UID, "plan")}
				if ref.Evidence == evidenceAccepted {
					targets = g.leaves(ref.Target.UID)
				}
				for _, target := range targets {
					for _, owner := range owners {
						seen[dag.Edge{From: target, To: owner}] = true
						if len(seen) > g.limits.MaxExpandedEdges {
							return Park(ProjectGraphEdgeLimitExceeded, fmt.Errorf("expanded Project dependency graph exceeds configured edge limit"))
						}
					}
				}
			}
		}
	}
	return nil
}
