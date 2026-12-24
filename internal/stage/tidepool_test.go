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
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/internal/owner"
)

func TestTidepoolMaterialization(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, childModeTasks)
	pool := &tidev1.TidepoolSpec{N: 2, Reduce: &tidev1.ReduceSpec{Strategy: "quorum", MinSuccess: 1}, SiblingOverrides: []tidev1.DispatchOverride{{Vendor: "openai", Model: "a"}, {Vendor: "anthropic", Model: "b"}}}
	plan := &ChildManifest[TaskProposal]{ManifestVersion: 1, ChildMode: childModeTasks, Children: []ManifestChild[TaskProposal]{
		{ChildKey: "work", Spec: &TaskProposal{PromptPath: "work.json", Tidepool: pool, FilesTouched: []string{"result"}, DeclaredOutputPaths: []string{"result"}, ExecutionDependencies: []ProposalPrerequisite{{ChildKey: "setup", Evidence: "accepted"}}}},
		{ChildKey: "setup", Spec: &TaskProposal{PromptPath: "prepare.json", FilesTouched: []string{"prepare"}, DeclaredOutputPaths: []string{"prepare"}}},
		{ChildKey: "join", Spec: &TaskProposal{PromptPath: "combine.json", FilesTouched: []string{"combine"}, DeclaredOutputPaths: []string{"combine"}, ExecutionDependencies: []ProposalPrerequisite{{ChildKey: "work", Evidence: "accepted"}}}},
	}}
	prepare := func() ([]PendingChildProposal, error) {
		raw, err := json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
		return plannerGraphChildren(project, parent, &PlannerProposal{Tasks: plan}, raw)
	}
	children, err := prepare()
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != 5 {
		t.Fatalf("expected two independent candidates, reducer, setup and join, got %d", len(children))
	}
	again, err := prepare()
	if err != nil || !reflect.DeepEqual(children, again) {
		t.Fatal("non-deterministic Tidepool replay", err)
	}
	reducer := children[2].Pending.(*tidev1.Task)
	if reducer.Spec.StageRef.ChildKey != "work" || reducer.Labels[owner.LabelTidepoolRole] != "reduce" || reducer.Spec.Tidepool.Reduce.Strategy != "quorum" || reducer.Spec.DispatchOverride != nil || len(children[2].Execution) != 2 {
		t.Fatalf("invalid reducer %+v", reducer.Spec)
	}
	var bindings []ChildBinding
	for i, member := range children {
		task := member.Pending.(*tidev1.Task)
		bindings = append(bindings, ChildBinding{ChildKey: task.Spec.StageRef.ChildKey, Scope: tidev1.ScopeRef{Kind: kindTask, Name: task.Name, UID: "uid-" + task.Name}, Revision: key.Revision})
		if i >= 2 {
			continue
		}
		if task.Spec.Tidepool != nil || task.Spec.DispatchOverride == nil || *task.Spec.DispatchOverride != pool.SiblingOverrides[i] || task.Labels[owner.LabelTidepoolRole] != "sibling" || task.Labels[owner.LabelTidepoolGroup] != reducer.Name || task.Spec.StageRef.ChildKey != children[2].Execution[i].ChildKey || len(member.Execution) != 1 || member.Execution[0].ChildKey != "setup" {
			t.Fatalf("invalid candidate %d: %+v", i, task.Spec)
		}
	}
	edge, err := ResolvePrerequisites(bindings[4].Scope, children[4].Execution, bindings, true)
	if err != nil || len(edge) != 1 || edge[0].Target != bindings[2].Scope {
		t.Fatal("join bypassed reducer", edge, err)
	}
	parentRef := tidev1.ScopeRef{Kind: kindStage, Name: parent.Name, UID: string(parent.UID)}
	seal, err := MaterializationSeal(projectScope(project), parentRef, key, plan, bindings)
	if err != nil {
		t.Fatal(err)
	}
	bindings[0].Scope.UID = "replaced"
	if next, err := MaterializationSeal(projectScope(project), parentRef, key, plan, bindings); err != nil || next == seal {
		t.Fatal("sibling UID not covered by seal", err)
	}
	if _, err := MaterializationSeal(projectScope(project), parentRef, key, plan, bindings[1:]); err == nil {
		t.Fatal("sealed incomplete group")
	}
	plan.Children[2].ChildKey = bindings[0].ChildKey
	if _, err := prepare(); err == nil {
		t.Fatal("accepted collision with a generated child key")
	}
	plan.Children[2].ChildKey = "join"
	pool.SiblingOverrides = nil
	pool.N = 2147483647
	if _, err := prepare(); err == nil {
		t.Fatal("unbounded expansion")
	}
	pool.N = 2
	pool.Reduce = nil
	if _, err := prepare(); err == nil {
		t.Fatal("logical Tidepool without reducer")
	}
	pool.Reduce = &tidev1.ReduceSpec{Strategy: "quorum", MinSuccess: 1}
	plan.Children[0].ChildKey = strings.Repeat("z", 64)
	if _, err := prepare(); err == nil {
		t.Fatal("accepted unresolved join target")
	}
	plan.Children[2].Spec.ExecutionDependencies[0].ChildKey = bindings[0].ChildKey
	plan.Children[0].ChildKey = "work"
	if _, err := prepare(); err == nil {
		t.Fatal("join may not address private candidate keys")
	}
	plan.Children[0].ChildKey = strings.Repeat("z", 64)
	plan.Children[2].Spec.ExecutionDependencies[0].ChildKey = plan.Children[0].ChildKey
	if _, err := prepare(); err != nil {
		t.Fatal(err)
	}
}
