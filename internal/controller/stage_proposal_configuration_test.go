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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	stageadmission "github.com/jsquirrelz/tide/internal/stage"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestStageTaskProposalConfiguration(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"inherited", "override", "missing model", "unknown vendor", "over shape", "raised shape", "level shape", "sibling vendor", "sibling override"} {
		t.Run(scenario, func(t *testing.T) {
			project := &tidev1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "default"}, Spec: tidev1.ProjectSpec{Subagent: tidev1.SubagentConfig{Vendor: "anthropic", Model: "fixture"}}}
			child := &stageadmission.TaskProposal{}
			switch scenario {
			case "override":
				child.DispatchOverride = &tidev1.DispatchOverride{Vendor: "openai", Model: "other"}
			case "missing model":
				project.Spec.Subagent.Model = ""
			case "unknown vendor":
				child.DispatchOverride = &tidev1.DispatchOverride{Vendor: "unknown", Model: "other"}
			case "over shape", "raised shape", "level shape":
				child.Tidepool = &tidev1.TidepoolSpec{N: 6}
				if scenario == "raised shape" {
					project.Spec.Fanout = &tidev1.FanoutConfig{MaxShape: new(int32(6))}
				}
				if scenario == "level shape" {
					project.Spec.Fanout = &tidev1.FanoutConfig{MaxShape: new(int32(6)), Levels: &tidev1.FanoutLevelOverrides{Task: &tidev1.FanoutLevelConfig{MaxShape: new(int32(4))}}}
				}
			case "sibling vendor", "sibling override":
				child.Tidepool = &tidev1.TidepoolSpec{N: 2, SiblingOverrides: []tidev1.DispatchOverride{{Vendor: "unknown", Model: "other"}, {}}}
				if scenario == "sibling override" {
					child.Tidepool.SiblingOverrides[0].Vendor = "openai"
				}
			}
			before := project.DeepCopy()
			proposal := &stageadmission.PlannerProposal{Tasks: &stageadmission.ChildManifest[stageadmission.TaskProposal]{Children: []stageadmission.ManifestChild[stageadmission.TaskProposal]{{ChildKey: "work", Spec: child}}}}
			r := &StageReconciler{}
			err := r.checkStageTaskProposalConfiguration(project, proposal)
			valid := scenario == "inherited" || scenario == "override" || scenario == "raised shape" || scenario == "sibling override"
			if valid != (err == nil) {
				t.Fatalf("configuration: %v", err)
			}
			if !reflect.DeepEqual(before, project) {
				t.Fatal("configuration was mutated")
			}
			if child.Tidepool != nil && (scenario == "over shape" || scenario == "level shape") && child.Tidepool.N != 6 {
				t.Fatal("shape was clamped")
			}
		})
	}
}
