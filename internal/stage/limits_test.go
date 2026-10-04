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
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestResolveLimitsPreservesDefaultsAndExplicitOverrides(t *testing.T) {
	defaults, err := ResolveLimits(nil)
	if err != nil {
		t.Fatal(err)
	}
	if defaults != (EffectiveLimits{4, 16, 64, 256, 32, 4096, 262144}) {
		t.Fatalf("unexpected qualified limits: %+v", defaults)
	}
	input := &tidev1alpha3.StageLimits{MaxDepth: new(int32(2)), MaxExpandedEdges: new(int32(100))}
	got, err := ResolveLimits(input)
	if err != nil {
		t.Fatal(err)
	}
	if got.MaxDepth != 2 || got.MaxExpandedEdges != 100 || got.MaxChildren != 16 || *input.MaxDepth != 2 {
		t.Fatalf("incorrect tightened limits: %+v", got)
	}
}

func TestResolveLimitsRejectsInvalidValues(t *testing.T) {
	for _, field := range []string{"depth", "children", "stages", "tasks", "dependencies", "edges", "bytes"} {
		for _, value := range []int32{0, 262145} {
			input := &tidev1alpha3.StageLimits{}
			switch field {
			case "depth":
				input.MaxDepth = &value
			case "children":
				input.MaxChildren = &value
			case "stages":
				input.MaxActiveStages = &value
			case "tasks":
				input.MaxActiveTasks = &value
			case "dependencies":
				input.MaxDependencies = &value
			case "edges":
				input.MaxExpandedEdges = &value
			case "bytes":
				input.MaxManifestBytes = &value
			}
			if got, err := ResolveLimits(input); err == nil || got != (EffectiveLimits{}) {
				t.Fatalf("invalid %s %d was silently accepted: %+v %v", field, value, got, err)
			}
		}
	}
}

func TestProjectDependenciesHonorConfiguredStructuralLimits(t *testing.T) {
	root := graphScope("root", "Stage", graphProject())
	child := graphScope("child", "Stage", root.Scope)
	if err := ValidateProjectDependenciesWithLimits(graphProject(), []ProjectGraphScope{root, child}, &tidev1alpha3.StageLimits{MaxDepth: new(int32(1))}); err == nil {
		t.Fatal("tighter depth ignored")
	}
	a, b := graphScope("a", "Stage", graphProject()), graphScope("b", "Stage", graphProject())
	root.Execution = []tidev1alpha3.StagePrerequisite{graphRef(a, "accepted"), graphRef(b, "accepted")}
	if err := ValidateProjectDependenciesWithLimits(graphProject(), []ProjectGraphScope{root, a, b}, &tidev1alpha3.StageLimits{MaxDependencies: new(int32(1))}); err == nil {
		t.Fatal("tighter declaration limit ignored")
	}
	left, right := graphBranch("left", 2), graphBranch("right", 2)
	right[0].Execution = []tidev1alpha3.StagePrerequisite{graphRef(left[0], "accepted")}
	scopes := append(left, right...)
	for _, limit := range []int32{3, 4} {
		err := ValidateProjectDependenciesWithLimits(graphProject(), scopes, &tidev1alpha3.StageLimits{MaxExpandedEdges: &limit})
		if (err != nil) != (limit == 3) {
			t.Fatalf("four expanded edges with limit %d: %v", limit, err)
		}
	}
}
