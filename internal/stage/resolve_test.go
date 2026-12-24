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

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
	"github.com/jsquirrelz/tide/pkg/dag"
)

func TestResolvePrerequisitesPinsTargetRevision(t *testing.T) {
	t.Parallel()
	owner := tidev1alpha3.ScopeRef{Kind: "Stage", Name: "owner", UID: "owner-uid"}
	for _, tc := range []struct {
		kind     string
		revision int64
	}{{"Stage", 3}, {"Task", 7}} {
		t.Run(tc.kind, func(t *testing.T) {
			t.Parallel()
			binding := ChildBinding{ChildKey: "target", Scope: tidev1alpha3.ScopeRef{Kind: tc.kind, Name: "target", UID: "target-uid"}, Revision: tc.revision}
			refs := []ProposalPrerequisite{{ChildKey: "target", Evidence: "accepted"}}
			got, err := ResolvePrerequisites(owner, refs, []ChildBinding{binding}, true)
			if err != nil {
				t.Fatal(err)
			}
			want := []tidev1alpha3.StagePrerequisite{{Target: binding.Scope, Revision: tc.revision, Evidence: "accepted"}}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %+v, want %+v", got, want)
			}
			if refs[0].Target != nil || refs[0].Revision != 0 {
				t.Fatal("resolution mutated authored symbolic reference")
			}
		})
	}
}

func TestResolvePrerequisitesRejectsAmbiguousBindings(t *testing.T) {
	t.Parallel()
	owner := tidev1alpha3.ScopeRef{Kind: "Task", Name: "owner", UID: "owner-uid"}
	target := ChildBinding{ChildKey: "target", Scope: tidev1alpha3.ScopeRef{Kind: "Task", Name: "target", UID: "target-uid"}, Revision: 7}
	for _, tc := range []struct {
		name     string
		refs     []ProposalPrerequisite
		bindings []ChildBinding
	}{
		{"missing child", []ProposalPrerequisite{{ChildKey: "missing", Evidence: "accepted"}}, []ChildBinding{target}},
		{"self edge", []ProposalPrerequisite{{Target: &owner, Revision: 7, Evidence: "accepted"}}, []ChildBinding{target}},
		{"plan on Task", []ProposalPrerequisite{{ChildKey: "target", Evidence: "plan"}}, []ChildBinding{target}},
		{"alias duplicate", []ProposalPrerequisite{{ChildKey: "target", Evidence: "accepted"}, {Target: &target.Scope, Revision: 7, Evidence: "accepted"}}, []ChildBinding{target}},
		{"wrong target revision", []ProposalPrerequisite{{Target: &target.Scope, Revision: 8, Evidence: "accepted"}}, []ChildBinding{target}},
		{"duplicate key", nil, []ChildBinding{target, target}},
		{"duplicate UID", nil, []ChildBinding{target, {ChildKey: "other", Scope: target.Scope, Revision: 7}}},
		{"missing UID", nil, []ChildBinding{{ChildKey: "target", Scope: tidev1alpha3.ScopeRef{Kind: "Task", Name: "target"}, Revision: 7}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := ResolvePrerequisites(owner, tc.refs, tc.bindings, false)
			if got != nil || err == nil {
				t.Fatalf("invalid resolution returned %+v, %v", got, err)
			}
		})
	}
}

func TestValidateChildGraphRejectsLocalCycle(t *testing.T) {
	t.Parallel()
	bindings := []ChildBinding{
		{ChildKey: "a", Scope: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "a", UID: "a-uid"}, Revision: 1},
		{ChildKey: "b", Scope: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "b", UID: "b-uid"}, Revision: 2},
		{ChildKey: "c", Scope: tidev1alpha3.ScopeRef{Kind: "Stage", Name: "c", UID: "c-uid"}, Revision: 3},
	}
	edge := func(index int) tidev1alpha3.StagePrerequisite {
		return tidev1alpha3.StagePrerequisite{Target: bindings[index].Scope, Revision: bindings[index].Revision, Evidence: "accepted"}
	}
	refs := map[string][]tidev1alpha3.StagePrerequisite{"b-uid": {edge(0)}, "c-uid": {edge(0), edge(1)}}
	if err := ValidateChildGraph(bindings, refs); err != nil {
		t.Fatal(err)
	}
	refs["a-uid"] = []tidev1alpha3.StagePrerequisite{edge(2)}
	var cycle *dag.CycleError
	if err := ValidateChildGraph(bindings, refs); !errors.As(err, &cycle) {
		t.Fatalf("expected shared DAG cycle error, got %v", err)
	}
	delete(refs, "a-uid")
	refs["b-uid"][0].Revision = 9
	if ValidateChildGraph(bindings, refs) == nil {
		t.Fatal("graph accepted stale target revision")
	}
	delete(refs, "b-uid")
	refs["unknown-uid"] = nil
	if ValidateChildGraph(bindings, refs) == nil {
		t.Fatal("graph accepted unknown owner")
	}
}
