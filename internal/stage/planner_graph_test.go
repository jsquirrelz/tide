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
	"reflect"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestPlannerProposalGraphPreview(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"tasks", "stages", "self dependency", "ancestor accepted", "missing target", "stale parent", "missing parent", "fanout", "depth", "unexpected child"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			inventory := currentGraphFixture(t)
			inventory.Tasks = nil
			inventory.Stages[0].Spec.Plan = nil
			inventory.Stages[0].Status.PendingRevision = nil
			parent := inventory.Stages[0].DeepCopy()
			proposal, err := DecodePlannerEnvelope(plannerEnvelopeFixture(t), nil, func(*PlannerProposal) error { return nil })
			if err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "stages", "depth":
				proposal.Tasks = nil
				proposal.TaskPrompts = nil
				proposal.Stages = &ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []ManifestChild[StageProposal]{{ChildKey: "child", Spec: &StageProposal{Title: "Child", Goal: "Deliver child"}}}}
				if scenario == "depth" {
					inventory.Project.Spec.StageLimits = &tidev1.StageLimits{MaxDepth: new(int32(1))}
				}
			case "self dependency":
				proposal.Tasks.Children[0].Spec.ExecutionDependencies = []ProposalPrerequisite{{ChildKey: proposal.Tasks.Children[0].ChildKey, Evidence: "accepted"}}
			case "ancestor accepted":
				proposal.Tasks.Children[0].Spec.ExecutionDependencies = []ProposalPrerequisite{{Target: &tidev1.ScopeRef{Kind: "Stage", Name: parent.Name, UID: string(parent.UID)}, Revision: 1, Evidence: "accepted"}}
			case "missing target":
				proposal.Tasks.Children[0].Spec.ExecutionDependencies = []ProposalPrerequisite{{Target: &tidev1.ScopeRef{Kind: "Task", Name: "absent", UID: "absent"}, Revision: 1, Evidence: "accepted"}}
			case "stale parent":
				parent.ResourceVersion = "outdated"
			case "missing parent":
				parent.UID = "absent-uid"
			case "fanout":
				inventory.Project.Spec.StageLimits = &tidev1.StageLimits{MaxChildren: new(int32(1))}
				second := proposal.Tasks.Children[0]
				second.ChildKey = "second"
				proposal.Tasks.Children = append(proposal.Tasks.Children, second)
			}
			if scenario == "unexpected child" {
				raw, _, mode, err := plannerArtifactManifest(proposal)
				if err != nil {
					t.Fatal(err)
				}
				preview, err := plannerArtifactPlan(parent, 1, ResolvePolicy(), proposal, raw, mode)
				if err != nil {
					t.Fatal(err)
				}
				key := tidev1.StageRevisionKey{Revision: 1, PlanDigest: preview.Spec.Plan.Digest}
				preview.Status.PendingRevision = &tidev1.StageAdmissionRecord{Key: key, ChildMode: mode}
				obj, err := BuildPendingTask(inventory.Project, preview, key, ManifestChild[TaskProposal]{ChildKey: "unexpected", Spec: proposal.Tasks.Children[0].Spec})
				if err != nil {
					t.Fatal(err)
				}
				obj.UID, obj.ResourceVersion = "unexpected-uid", "12"
				inventory.Tasks = append(inventory.Tasks, *obj)
			}
			before := &ProjectInventory{Project: inventory.Project.DeepCopy()}
			for n := range inventory.Stages {
				before.Stages = append(before.Stages, *inventory.Stages[n].DeepCopy())
			}
			for n := range inventory.Tasks {
				before.Tasks = append(before.Tasks, *inventory.Tasks[n].DeepCopy())
			}
			err = inventory.ValidatePlannerProposalGraph(parent, 1, ResolvePolicy(), proposal)
			success := scenario == "tasks" || scenario == "stages"
			if success != (err == nil) {
				t.Fatalf("graph preview: %v", err)
			}
			if !success {
				requireObservationRace(t, err, scenario == "stale parent")
			}
			if !reflect.DeepEqual(before, inventory) || parent.Spec.Plan != nil {
				t.Fatal("preview mutated authoritative inputs")
			}
		})
	}
}
