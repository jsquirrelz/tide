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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func TestProposedCapacityIncludesPendingBatchOnce(t *testing.T) {
	t.Parallel()
	for _, scenario := range []string{"at limit", "over limit", "history", "recovered batch", "lowered limit"} {
		t.Run(scenario, func(t *testing.T) {
			t.Parallel()
			inventory, proposals := graphProposals(t)
			inventory.Project.Spec.StageLimits = &tidev1.StageLimits{MaxActiveTasks: new(int32(2)), MaxActiveStages: new(int32(1))}
			if scenario == "over limit" || scenario == "lowered limit" {
				inventory.Project.Spec.StageLimits.MaxActiveTasks = new(int32(1))
			}
			if scenario == "recovered batch" || scenario == "lowered limit" {
				second := proposals[1].Pending.(*tidev1.Task).DeepCopy()
				second.UID, second.ResourceVersion = "second-uid", "13"
				inventory.Tasks = append(inventory.Tasks, *second)
			}
			if scenario == "history" {
				old := inventory.Tasks[0].DeepCopy()
				old.Name, old.UID = "old", "old-uid"
				old.Spec.StageRef.Revision--
				inventory.Tasks = append(inventory.Tasks, *old)
			}
			before := make([]tidev1.Task, len(inventory.Tasks))
			for n := range inventory.Tasks {
				before[n] = *inventory.Tasks[n].DeepCopy()
			}
			err := inventory.ValidateProposedGraph(proposals)
			reject := scenario == "over limit" || scenario == "lowered limit"
			if reject {
				if err == nil || !strings.Contains(err.Error(), "active capacity exceeded") {
					t.Fatalf("capacity rejection missing: %v", err)
				}
				if o, ok := OutcomeOf(err); !ok || o.Reason != "ProjectCapacityExceeded" || o.After != 0 {
					t.Fatalf("exhausted capacity is not parked: %#v", err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(before, inventory.Tasks) {
				t.Fatal("capacity preview mutated inventory")
			}
		})
	}
}

func TestPlannerStageCapacityIncludesParent(t *testing.T) {
	t.Parallel()
	inventory := currentGraphFixture(t)
	inventory.Tasks = nil
	inventory.Stages[0].Spec.Plan = nil
	inventory.Stages[0].Status.PendingRevision = nil
	proposal := &PlannerProposal{Acceptance: []tidev1.StageAcceptanceCriterion{{ID: "done", Description: "Deliver"}}, Stages: &ChildManifest[StageProposal]{ManifestVersion: 1, ChildMode: "stages", Children: []ManifestChild[StageProposal]{{ChildKey: "child", Spec: &StageProposal{Title: "Child", Goal: "Deliver"}}}}}
	for _, limit := range []int32{1, 2} {
		inventory.Project.Spec.StageLimits = &tidev1.StageLimits{MaxActiveStages: &limit}
		err := inventory.ValidatePlannerProposalGraph(&inventory.Stages[0], 1, ResolvePolicy(), proposal)
		if limit == 1 {
			if err == nil || !strings.Contains(err.Error(), "active capacity exceeded") {
				t.Fatalf("parent capacity was omitted: %v", err)
			}
		} else if err != nil {
			t.Fatal(err)
		}
	}
}
