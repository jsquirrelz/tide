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
	"strings"
	"testing"

	tidev1 "github.com/jsquirrelz/tide/api/v1alpha3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// A dependent pins its producer before the producer has a plan. When the
// producer replaces that plan itself, the pin follows. A plan that somebody
// else supplied names its own revision, and a pin to another one is an error.
func TestReplacedPlanKeepsItsDependents(t *testing.T) {
	t.Parallel()
	const planner = "planner-execution"
	fixture := func(t *testing.T) (*ProjectInventory, *PlannerProposal) {
		t.Helper()
		inventory := currentGraphFixture(t)
		inventory.Tasks = nil
		producer := &inventory.Stages[0]
		producer.Spec.Plan.Revision, producer.Spec.Plan.Artifact.ExecutionID = 1, planner
		producer.Status.PlannerExecution = &tidev1.StagePlannerExecution{ID: planner}
		consumer, err := BuildPendingStage(inventory.Project, inventory.Project, inventory.Project.Status.StageRootPending.Key, ManifestChild[StageProposal]{ChildKey: "consumer", Spec: &StageProposal{Title: "Consumer", Goal: "Use the result"}})
		if err != nil {
			t.Fatal(err)
		}
		consumer.UID, consumer.ResourceVersion = "consumer-uid", "13"
		pins := []tidev1.StagePrerequisite{{Target: tidev1.ScopeRef{Kind: kindStage, Name: producer.Name, UID: string(producer.UID)}, Revision: 1, Evidence: evidenceAccepted}}
		consumer.Spec.PlanningPrerequisites, consumer.Spec.ExecutionDependencies = pins, pins
		inventory.Stages = append(inventory.Stages, *consumer)
		proposal, err := DecodePlannerEnvelope(plannerEnvelopeFixture(t), nil, func(*PlannerProposal) error { return nil })
		if err != nil {
			t.Fatal(err)
		}
		return inventory, proposal
	}
	t.Run("preview", func(t *testing.T) {
		t.Parallel()
		inventory, proposal := fixture(t)
		producer := inventory.Stages[0].DeepCopy()
		if err := inventory.ValidatePlannerProposalGraph(producer, 2, ResolvePolicy(), proposal); err != nil {
			t.Fatal("a dependent refused its producer's next plan:", err)
		}
	})
	rescoped := func(from, to int64) tidev1.SupersededStageRevision {
		key := tidev1.StageRevisionKey{Revision: from, PlanDigest: strings.Repeat("a", 64)}
		return tidev1.SupersededStageRevision{Request: tidev1.StageRescope{From: key, ToRevision: to}, Admission: tidev1.StageAdmissionRecord{Key: key, Seal: strings.Repeat("b", 64), AdmittedAt: new(metav1.Now())}}
	}
	for _, tc := range []struct {
		name         string
		change       func(producer *tidev1.Stage, pin *tidev1.StagePrerequisite)
		valid, stale bool
	}{
		{"first plan", func(*tidev1.Stage, *tidev1.StagePrerequisite) {}, true, false},
		{"replaced twice by its planner", func(s *tidev1.Stage, _ *tidev1.StagePrerequisite) { s.Spec.Plan.Revision = 3 }, true, false},
		{"future revision", func(_ *tidev1.Stage, pin *tidev1.StagePrerequisite) { pin.Revision = 2 }, false, false},
		{"supplied plan with another revision", func(s *tidev1.Stage, _ *tidev1.StagePrerequisite) {
			s.Spec.Plan.Revision, s.Spec.Plan.Artifact.ExecutionID = 2, ""
		}, false, false},
		{"rescoped", func(s *tidev1.Stage, _ *tidev1.StagePrerequisite) {
			s.Spec.Plan.Revision, s.Spec.Plan.Artifact.ExecutionID = 2, ""
			s.Status.Superseded = []tidev1.SupersededStageRevision{rescoped(1, 2)}
		}, true, true},
		{"sent back, then rescoped", func(s *tidev1.Stage, _ *tidev1.StagePrerequisite) {
			s.Spec.Plan.Revision, s.Spec.Plan.Artifact.ExecutionID = 3, ""
			s.Status.Superseded = []tidev1.SupersededStageRevision{rescoped(2, 3)}
		}, true, true},
		{"rescope still draining", func(s *tidev1.Stage, _ *tidev1.StagePrerequisite) {
			s.Status.Superseded = []tidev1.SupersededStageRevision{rescoped(1, 2)}
		}, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inventory, _ := fixture(t)
			consumer := &inventory.Stages[1]
			consumer.Spec.PlanningPrerequisites = nil
			tc.change(&inventory.Stages[0], &consumer.Spec.ExecutionDependencies[0])
			graph, err := inventory.CurrentGraph()
			if tc.valid != (err == nil) {
				t.Fatalf("graph valid %t, want %t: %v", err == nil, tc.valid, err)
			}
			if !tc.valid {
				return
			}
			if err := graph.CheckCurrentPins(string(consumer.UID)); tc.stale != errors.Is(err, ErrPrerequisiteRevisionChanged) || !tc.stale && err != nil {
				t.Fatalf("stale pin %t: %v", tc.stale, err)
			}
			// The live read and the graph decide alike.
			producer := inventory.Stages[0].DeepCopy()
			reader := outcomeSubjectClient(t, []client.Object{producer})
			_, err = readPrerequisiteStage(t.Context(), reader, client.ObjectKeyFromObject(producer), producer.Spec.ProjectRef, consumer.Spec.ExecutionDependencies[0])
			if tc.stale != errors.Is(err, ErrPrerequisiteRevisionChanged) || !tc.stale && err != nil {
				t.Fatalf("live read of a stale pin %t: %v", tc.stale, err)
			}
		})
	}
}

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
