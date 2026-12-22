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
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func graphProject() tidev1alpha3.ScopeRef {
	return tidev1alpha3.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}
}
func graphScope(name, kind string, parent tidev1alpha3.ScopeRef) ProjectGraphScope {
	return ProjectGraphScope{Scope: tidev1alpha3.ScopeRef{Kind: kind, Name: name, UID: name + "-uid"}, Parent: parent, Revision: 1}
}
func graphRef(scope ProjectGraphScope, evidence string) tidev1alpha3.StagePrerequisite {
	return tidev1alpha3.StagePrerequisite{Target: scope.Scope, Revision: scope.Revision, Evidence: evidence}
}

func TestProjectDependenciesAcceptIndependentNestedWork(t *testing.T) {
	t.Parallel()
	root := graphScope("root", "Stage", graphProject())
	left := graphScope("left", "Stage", root.Scope)
	right := graphScope("right", "Stage", root.Scope)
	task := graphScope("work", "Task", right.Scope)
	right.Planning = []tidev1alpha3.StagePrerequisite{graphRef(root, "plan")}
	right.Execution = []tidev1alpha3.StagePrerequisite{graphRef(left, "accepted")}
	if err := ValidateProjectDependencies(graphProject(), []ProjectGraphScope{task, right, root, left}); err != nil {
		t.Fatal(err)
	}
}

func TestProjectDependenciesRejectCompletionAcrossAncestry(t *testing.T) {
	t.Parallel()
	for _, direction := range []string{"child awaits parent", "parent awaits child"} {
		t.Run(direction, func(t *testing.T) {
			t.Parallel()
			root := graphScope("root", "Stage", graphProject())
			child := graphScope("child", "Stage", root.Scope)
			if direction == "child awaits parent" {
				child.Execution = []tidev1alpha3.StagePrerequisite{graphRef(root, "accepted")}
			} else {
				root.Planning = []tidev1alpha3.StagePrerequisite{graphRef(child, "accepted")}
			}
			if err := ValidateProjectDependencies(graphProject(), []ProjectGraphScope{root, child}); err == nil {
				t.Fatal("deadlocking ancestor completion accepted")
			}
		})
	}
}

func TestProjectDependenciesDetectCrossGraphBarrierCycle(t *testing.T) {
	t.Parallel()
	a := graphScope("a", "Stage", graphProject())
	b := graphScope("b", "Stage", graphProject())
	// Each declaration graph alone is acyclic. Together, a cannot plan until b
	// finishes, while b cannot execute until a finishes.
	a.Planning = []tidev1alpha3.StagePrerequisite{graphRef(b, "accepted")}
	b.Execution = []tidev1alpha3.StagePrerequisite{graphRef(a, "accepted")}
	if err := ValidateProjectDependencies(graphProject(), []ProjectGraphScope{a, b}); err == nil {
		t.Fatal("cross-graph deadlock accepted")
	}
}

func TestProjectDependenciesDetectNestedCompletionBarrierCycle(t *testing.T) {
	t.Parallel()
	a := graphScope("a", "Stage", graphProject())
	b := graphScope("b", "Stage", graphProject())
	at := graphScope("at", "Task", a.Scope)
	bt := graphScope("bt", "Task", b.Scope)
	a.Execution = []tidev1alpha3.StagePrerequisite{graphRef(b, "accepted")}
	bt.Execution = []tidev1alpha3.StagePrerequisite{graphRef(at, "accepted")}
	if err := ValidateProjectDependencies(graphProject(), []ProjectGraphScope{a, b, at, bt}); err == nil {
		t.Fatal("nested completion deadlock accepted")
	}
}

func TestProjectDependenciesRejectInvalidIdentity(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"missing target", "target UID", "target name", "revision", "foreign parent", "duplicate", "Task revision", "Task planning", "Project UID collision"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			a := graphScope("a", "Stage", graphProject())
			b := graphScope("b", "Stage", graphProject())
			task := graphScope("task", "Task", a.Scope)
			a.Execution = []tidev1alpha3.StagePrerequisite{graphRef(b, "accepted")}
			scopes := make([]ProjectGraphScope, 3, 4)
			scopes[0], scopes[1], scopes[2] = a, b, task
			switch mutation {
			case "missing target":
				scopes = scopes[:1]
			case "target UID":
				scopes[0].Execution[0].Target.UID = "replacement"
			case "target name":
				scopes[0].Execution[0].Target.Name = "replacement"
			case "revision":
				scopes[0].Execution[0].Revision++
			case "foreign parent":
				scopes[0].Parent.UID = "foreign-project"
			case "duplicate":
				scopes = append(scopes, b)
			case "Task revision":
				scopes[2].Revision++
			case "Project UID collision":
				scopes[1].Scope.UID = graphProject().UID
			case "Task planning":
				scopes[2].Planning = []tidev1alpha3.StagePrerequisite{graphRef(b, "plan")}
			}
			if err := ValidateProjectDependencies(graphProject(), scopes); err == nil {
				t.Fatal("invalid graph accepted")
			}
		})
	}
}

func TestProjectDependenciesEnforceDepth(t *testing.T) {
	t.Parallel()
	scopes := make([]ProjectGraphScope, 0, 5)
	parent := graphProject()
	for i := range 4 {
		scope := graphScope(fmt.Sprintf("stage-%d", i), "Stage", parent)
		scopes = append(scopes, scope)
		parent = scope.Scope
	}
	task := graphScope("leaf", "Task", parent)
	if err := ValidateProjectDependencies(graphProject(), append(scopes, task)); err != nil {
		t.Fatalf("depth four rejected: %v", err)
	}
	fifth := graphScope("fifth", "Stage", parent)
	if err := ValidateProjectDependencies(graphProject(), append(scopes, fifth)); err == nil {
		t.Fatal("depth five accepted")
	}
}

func graphBranch(name string, count int) []ProjectGraphScope {
	root := graphScope(name, "Stage", graphProject())
	scopes := []ProjectGraphScope{root}
	var parent ProjectGraphScope
	for i := range count {
		if i%16 == 0 {
			parent = graphScope(fmt.Sprintf("%s-group-%d", name, i/16), "Stage", root.Scope)
			scopes = append(scopes, parent)
		}
		scopes = append(scopes, graphScope(fmt.Sprintf("%s-task-%d", name, i), "Task", parent.Scope))
	}
	return scopes
}

func TestProjectDependenciesBoundExpandedEdges(t *testing.T) {
	t.Parallel()
	for _, count := range []int{64, 65} {
		a, b := graphBranch("a", count), graphBranch("b", count)
		b[0].Execution = []tidev1alpha3.StagePrerequisite{graphRef(a[0], "accepted")}
		err := ValidateProjectDependencies(graphProject(), append(a, b...))
		if (err != nil) != (count == 65) {
			t.Fatalf("%d squared expanded edges: %v", count, err)
		}
	}
}
