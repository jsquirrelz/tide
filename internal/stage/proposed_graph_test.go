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

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func graphProposals(t *testing.T) (*ProjectInventory, []PendingChildProposal) {
	t.Helper()
	inventory := currentGraphFixture(t)
	first := inventory.Tasks[0].DeepCopy()
	first.UID, first.ResourceVersion = "", ""
	second := first.DeepCopy()
	second.Name += "-second"
	second.Spec.StageRef.ChildKey = "second"
	return inventory, []PendingChildProposal{{Pending: first}, {Pending: second, Execution: []ProposalPrerequisite{{ChildKey: "work", Evidence: "accepted"}}}}
}

func TestProposedGraphCompletesPartialBatchWithoutMutatingInventory(t *testing.T) {
	t.Parallel()
	inventory, proposals := graphProposals(t)
	before := inventory.Tasks[0].DeepCopy()
	if err := inventory.ValidateProposedGraph(proposals); err != nil {
		t.Fatal(err)
	}
	if len(inventory.Tasks) != 1 || !reflect.DeepEqual(before, &inventory.Tasks[0]) || proposals[1].Pending.GetUID() != "" {
		t.Fatal("hypothetical graph changed inputs")
	}
}

func TestProposedGraphRejectsInvalidWholeProjectBeforeWrites(t *testing.T) {
	t.Parallel()
	for _, failure := range []string{"ancestor accepted", "missing external", "project", "namespace", "old revision", "fanout", "collision", "invented UID", "duplicate name"} {
		t.Run(failure, func(t *testing.T) {
			t.Parallel()
			inventory, proposals := graphProposals(t)
			task := proposals[1].Pending.(*tidev1alpha3.Task)
			root := inventory.Stages[0]
			switch failure {
			case "ancestor accepted":
				proposals[1].Execution = []ProposalPrerequisite{{Target: &tidev1alpha3.ScopeRef{Kind: "Stage", Name: root.Name, UID: string(root.UID)}, Revision: root.Spec.Plan.Revision, Evidence: "accepted"}}
			case "missing external":
				proposals[1].Execution = []ProposalPrerequisite{{Target: &tidev1alpha3.ScopeRef{Kind: "Task", Name: "missing", UID: "missing"}, Revision: root.Spec.Plan.Revision, Evidence: "accepted"}}
			case "project":
				task.Spec.ProjectRef.UID = "other"
			case "namespace":
				task.Namespace = "other"
			case "old revision":
				for _, p := range proposals {
					p.Pending.(*tidev1alpha3.Task).Spec.StageRef.Revision--
				}
				inventory.Tasks = nil
			case "fanout":
				inventory.Project.Spec.StageLimits = &tidev1alpha3.StageLimits{MaxChildren: new(int32(1))}
			case "collision":
				inventory.Tasks[0].Spec.PromptPath = "different.json"
			case "invented UID":
				proposals[1].Execution = []ProposalPrerequisite{{Target: &tidev1alpha3.ScopeRef{Kind: "Task", Name: task.Name, UID: "hypothetical-child-1"}, Revision: root.Spec.Plan.Revision, Evidence: "accepted"}}
			case "duplicate name":
				other := inventory.Tasks[0]
				other.UID = "different"
				inventory.Tasks = append(inventory.Tasks, other)
			}
			if err := inventory.ValidateProposedGraph(proposals); err == nil {
				t.Fatal("invalid proposal accepted")
			}
		})
	}
}

func TestProposedGraphPreservesObservedTargetsDuringRetry(t *testing.T) {
	t.Parallel()
	inventory, proposals := graphProposals(t)
	first := inventory.Tasks[0]
	proposals[1].Execution = []ProposalPrerequisite{{Target: &tidev1alpha3.ScopeRef{Kind: "Task", Name: first.Name, UID: string(first.UID)}, Revision: first.Spec.StageRef.Revision, Evidence: "accepted"}}
	if err := inventory.ValidateProposedGraph(proposals); err != nil {
		t.Fatal(err)
	}
	proposals[1].Execution[0].Revision++
	if err := inventory.ValidateProposedGraph(proposals); err == nil {
		t.Fatal("stale pinned revision accepted")
	}
}

func TestProposedGraphCombinesPlanningAndExecutionBarriers(t *testing.T) {
	t.Parallel()
	inventory := currentGraphFixture(t)
	inventory.Tasks = nil
	root := &inventory.Stages[0]
	root.Spec.Plan.ChildMode = "stages"
	root.Status.PendingRevision.ChildMode = "stages"
	key := root.Status.PendingRevision.Key
	proposals := make([]PendingChildProposal, 0, 2)
	for _, childKey := range []string{"a", "b"} {
		child, err := BuildPendingStage(inventory.Project, root, key, ManifestChild[StageProposal]{ChildKey: childKey, Spec: &StageProposal{Title: childKey, Goal: "Deliver"}})
		if err != nil {
			t.Fatal(err)
		}
		proposals = append(proposals, PendingChildProposal{Pending: child})
	}
	proposals[0].Planning = []ProposalPrerequisite{{ChildKey: "b", Evidence: "accepted"}}
	proposals[1].Execution = []ProposalPrerequisite{{ChildKey: "a", Evidence: "accepted"}}
	if err := preflightPendingProposals(proposals); err != nil {
		t.Fatalf("each local graph should be acyclic: %v", err)
	}
	if err := inventory.ValidateProposedGraph(proposals); err == nil {
		t.Fatal("combined barrier deadlock accepted")
	}
	proposals[0].Planning[0].Evidence = "plan"
	if err := inventory.ValidateProposedGraph(proposals); err != nil {
		t.Fatalf("nondeadlocking plan barrier rejected: %v", err)
	}
}
