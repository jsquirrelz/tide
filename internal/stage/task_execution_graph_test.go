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
	"errors"
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dag"
)

func taskExecutionGraphFixture() (tidev1.ScopeRef, []ProjectGraphScope) {
	p := tidev1.ScopeRef{Kind: "Project", Name: "project", UID: "project-uid"}
	root := tidev1.ScopeRef{Kind: "Stage", Name: "root", UID: "root-uid"}
	first := tidev1.ScopeRef{Kind: "Stage", Name: "first", UID: "first-uid"}
	second := tidev1.ScopeRef{Kind: "Stage", Name: "second", UID: "second-uid"}
	third := tidev1.ScopeRef{Kind: "Stage", Name: "independent", UID: "third-uid"}
	return p, []ProjectGraphScope{
		{Scope: root, Parent: p, Revision: 1},
		{Scope: first, Parent: root, Revision: 3},
		{Scope: second, Parent: root, Revision: 2, Execution: []tidev1.StagePrerequisite{{Target: first, Revision: 3, Evidence: "accepted"}}},
		{Scope: third, Parent: root, Revision: 1},
		{Scope: tidev1.ScopeRef{Kind: "Task", Name: "a", UID: "a-uid"}, Parent: first, Revision: 3},
		{Scope: tidev1.ScopeRef{Kind: "Task", Name: "b", UID: "b-uid"}, Parent: second, Revision: 2},
		{Scope: tidev1.ScopeRef{Kind: "Task", Name: "c", UID: "c-uid"}, Parent: third, Revision: 1},
	}
}

func TestTaskExecutionGraphExpandsStageDependenciesAndPreservesParallelWork(t *testing.T) {
	t.Parallel()
	p, scopes := taskExecutionGraphFixture()
	g, err := ReadTaskExecutionGraph(p, scopes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(g.Edges, []dag.Edge{{From: "a-uid", To: "b-uid"}}) || !reflect.DeepEqual(g.Waves, [][]string{{"a-uid", "c-uid"}, {"b-uid"}}) {
		t.Fatalf("native Stage completion barrier lost: %+v", g)
	}
}

func TestTaskExecutionGraphDoesNotTurnPlanReadinessIntoTaskCompletion(t *testing.T) {
	t.Parallel()
	p, scopes := taskExecutionGraphFixture()
	scopes[2].Planning = scopes[2].Execution
	scopes[2].Execution = nil
	scopes[2].Planning[0].Evidence = "plan"
	g, err := ReadTaskExecutionGraph(p, scopes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Edges) != 0 || !reflect.DeepEqual(g.Waves, [][]string{{"a-uid", "b-uid", "c-uid"}}) {
		t.Fatalf("plan readiness incorrectly serialized executors: %+v", g)
	}
}

func TestTaskExecutionGraphRetainsEmptyScopeIdentity(t *testing.T) {
	t.Parallel()
	p, scopes := taskExecutionGraphFixture()
	scopes = append(scopes[:4], scopes[5:]...)
	g, err := ReadTaskExecutionGraph(p, scopes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Edges) != 0 || !reflect.DeepEqual(g.EmptyReferences, []string{"Stage/first (UID first-uid)"}) {
		t.Fatalf("empty scope became an invented Task: %+v", g)
	}
}

func TestTaskExecutionGraphRejectsMismatchedRevisionAndExpandedLimits(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"revision", "expanded edges"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			p, scopes := taskExecutionGraphFixture()
			var limits *tidev1.StageLimits
			if mutation == "revision" {
				scopes[2].Execution[0].Revision++
			} else {
				other := scopes[4]
				other.Scope.Name, other.Scope.UID = "extra", "extra-uid"
				scopes = append(scopes, other)
				limits = &tidev1.StageLimits{MaxExpandedEdges: new(int32(1))}
			}
			if g, err := ReadTaskExecutionGraph(p, scopes, limits); g != nil || err == nil {
				t.Fatalf("invalid native execution topology accepted: %+v %v", g, err)
			}
		})
	}
}

func TestSupersededDependencyCannotMoveToReplacementTasks(t *testing.T) {
	t.Parallel()
	project, scopes := taskExecutionGraphFixture()
	scopes[1].Revision = 4
	scopes[4].Revision = 4
	scopes[1].superseded = map[int64]bool{3: true}
	graph := CurrentProjectGraph{Scopes: scopes}
	if err := graph.CheckCurrentPins("third-uid"); err != nil {
		t.Fatal(err)
	}
	if err := graph.CheckCurrentPins("second-uid"); !errors.Is(err, ErrPrerequisiteRevisionChanged) {
		t.Fatalf("stale join was not held: %v", err)
	}
	rendered, err := ReadTaskExecutionGraph(project, scopes, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(rendered.Edges) != 0 || !reflect.DeepEqual(rendered.EmptyReferences, []string{"Stage/first (UID first-uid, superseded revision 3)"}) {
		t.Fatalf("withdrawn edge bound to replacement: %+v", rendered)
	}
	scopes[2].Execution[0].Revision = 2
	if _, err := ReadTaskExecutionGraph(project, scopes, nil); err == nil {
		t.Fatal("arbitrary historical revision accepted")
	}
	scopes[2].Execution[0].Revision = 3
	scopes[2].Execution[0].Target.Name = "foreign"
	if _, err := ReadTaskExecutionGraph(project, scopes, nil); err == nil {
		t.Fatal("wrong target identity accepted")
	}
	scopes[2].Execution[0].Target = scopes[1].Scope
	scopes[1].Execution = []tidev1.StagePrerequisite{graphRef(scopes[2], "accepted")}
	if _, err := ReadTaskExecutionGraph(project, scopes, nil); err == nil {
		t.Fatal("historical pin masked a dependency cycle")
	}
}
