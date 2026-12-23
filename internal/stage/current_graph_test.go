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
	"strings"
	"testing"

	tidev1alpha3 "github.com/jsquirrelz/tide/api/v1alpha3"
)

func currentGraphFixture(t *testing.T) *ProjectInventory {
	t.Helper()
	project, template, key := pendingObjectFixture(t, "tasks")
	project.ResourceVersion = "10"
	project.Status.StageRootPending = &tidev1alpha3.StageAdmissionRecord{Key: key, ChildMode: "stages"}
	root, err := BuildPendingStage(project, project, key, ManifestChild[StageProposal]{ChildKey: "root", Spec: &StageProposal{Title: "Root", Goal: "Deliver", Plan: template.Spec.Plan}})
	if err != nil {
		t.Fatal(err)
	}
	root.UID, root.ResourceVersion = "root-uid", "11"
	root.Status.PendingRevision = template.Status.PendingRevision.DeepCopy()
	task, err := BuildPendingTask(project, root, key, ManifestChild[TaskProposal]{ChildKey: "work", Spec: &TaskProposal{PromptPath: "work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"out/result.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	task.UID, task.ResourceVersion = "task-uid", "12"
	return &ProjectInventory{Project: project, Stages: []tidev1alpha3.Stage{*root}, Tasks: []tidev1alpha3.Task{*task}}
}

func TestCurrentGraphSelectsRevisionAndRetainsHistory(t *testing.T) {
	t.Parallel()
	inventory := currentGraphFixture(t)
	old := inventory.Tasks[0].DeepCopy()
	old.Name, old.UID = "historical", "historical-uid"
	old.Spec.StageRef.Revision--
	inventory.Tasks = append(inventory.Tasks, *old)
	got, err := inventory.CurrentGraph()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Scopes) != 2 || len(got.ResourceVersions) != 2 || got.ResourceVersions["task-uid"] != "12" || got.ResourceVersions["historical-uid"] != "" || len(inventory.Tasks) != 2 {
		t.Fatalf("incorrect current projection: %+v", got)
	}
}

func TestCurrentGraphRejectsCurrentMembershipCollisions(t *testing.T) {
	t.Parallel()
	for _, mutation := range []string{"digest", "future revision", "parent name", "owner UID", "unowned", "duplicate key", "mode", "root conflict", "missing root binding"} {
		t.Run(mutation, func(t *testing.T) {
			t.Parallel()
			inventory := currentGraphFixture(t)
			switch mutation {
			case "digest":
				inventory.Tasks[0].Spec.StageRef.PlanDigest = strings.Repeat("b", 64)
			case "future revision":
				inventory.Tasks[0].Spec.StageRef.Revision++
			case "parent name":
				inventory.Tasks[0].Spec.StageRef.Name = "replaced"
			case "owner UID":
				inventory.Tasks[0].OwnerReferences[0].UID = "replaced"
			case "unowned":
				inventory.Tasks[0].OwnerReferences = nil
			case "duplicate key":
				other := inventory.Tasks[0].DeepCopy()
				other.Name, other.UID = "other", "other-uid"
				inventory.Tasks = append(inventory.Tasks, *other)
			case "mode":
				inventory.Stages[0].Spec.Plan.ChildMode = "stages"
			case "root conflict":
				inventory.Project.Status.StageRootAdmission = inventory.Project.Status.StageRootPending.DeepCopy()
				inventory.Project.Status.StageRootAdmission.Key.Revision++
			case "missing root binding":
				inventory.Project.Status.StageRootPending = nil
			}
			got, err := inventory.CurrentGraph()
			if got != nil || err == nil {
				t.Fatalf("invalid current membership accepted: %+v %v", got, err)
			}
			// A member claiming current membership without the parent's
			// controller ownership parks under one reason naming both objects.
			if mutation == "owner UID" || mutation == "unowned" {
				assertPendingChildCollision(t, err, "Task "+inventory.Tasks[0].Name+" UID task-uid", "Stage "+inventory.Stages[0].Name+" UID root-uid")
			}
		})
	}
}

func TestCurrentGraphValidatesDependenciesAfterProjection(t *testing.T) {
	t.Parallel()
	inventory := currentGraphFixture(t)
	old := inventory.Tasks[0].DeepCopy()
	old.Name, old.UID = "old", "old-uid"
	old.Spec.StageRef.Revision--
	inventory.Tasks = append(inventory.Tasks, *old)
	inventory.Tasks[0].Spec.ExecutionDependencies = []tidev1alpha3.StagePrerequisite{{Target: tidev1alpha3.ScopeRef{Kind: "Task", Name: old.Name, UID: string(old.UID)}, Revision: old.Spec.StageRef.Revision, Evidence: "accepted"}}
	if got, err := inventory.CurrentGraph(); got != nil || err == nil {
		t.Fatalf("reference to excluded revision accepted: %+v %v", got, err)
	}
}

func TestCurrentGraphSeparatesStageOwnRevision(t *testing.T) {
	t.Parallel()
	inventory := currentGraphFixture(t)
	inventory.Stages[0].Spec.Plan = nil
	inventory.Tasks = nil
	got, err := inventory.CurrentGraph()
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Scopes) != 1 || got.Scopes[0].Revision != 1 || inventory.Stages[0].Spec.ParentAdmission.Revision != 7 {
		t.Fatalf("own Stage plan confused with parent: %+v", got)
	}
}

func TestCurrentGraphHonorsTighterProjectFanout(t *testing.T) {
	t.Parallel()
	inventory := currentGraphFixture(t)
	inventory.Project.Spec.StageLimits = &tidev1alpha3.StageLimits{MaxChildren: new(int32(1))}
	second := inventory.Tasks[0].DeepCopy()
	second.Name, second.UID, second.Spec.StageRef.ChildKey = "second", "second-uid", "second"
	inventory.Tasks = append(inventory.Tasks, *second)
	if got, err := inventory.CurrentGraph(); got != nil || err == nil {
		t.Fatalf("Project maxChildren=1 admitted two Tasks: %+v %v", got, err)
	}
}
