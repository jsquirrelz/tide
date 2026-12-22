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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation"
)

func pendingObjectFixture(t *testing.T, mode string) (*tidev1alpha3.Project, *tidev1alpha3.Stage, tidev1alpha3.StageRevisionKey) {
	t.Helper()
	project, stages := ancestryFixture(t, 1)
	parent := stages[0]
	key := tidev1alpha3.StageRevisionKey{Revision: 7, PlanDigest: strings.Repeat("a", 64)}
	parent.Spec.Plan = &tidev1alpha3.StagePlanBinding{Revision: key.Revision, Digest: key.PlanDigest, ChildMode: mode}
	parent.Status.PendingRevision = &tidev1alpha3.StageAdmissionRecord{Key: key, ChildMode: mode}
	return project, parent, key
}

func TestBuildPendingTaskDerivesMembershipAndOwnsValues(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, "tasks")
	child := ManifestChild[TaskProposal]{ChildKey: "work", Spec: &TaskProposal{PromptPath: "envelopes/work.json", FilesTouched: []string{"src/main.go"}, DeclaredOutputPaths: []string{"out/result.txt"}, Gate: "approve", Caps: &tidev1alpha3.Caps{InputTokens: 900}, ExecutionDependencies: []ProposalPrerequisite{{ChildKey: "other", Evidence: "accepted"}}}}
	got, err := BuildPendingTask(project, parent, key, child)
	if err != nil {
		t.Fatal(err)
	}
	if got.Spec.PlanRef != "" || got.Spec.StageRef == nil || got.Spec.StageRef.UID != string(parent.UID) || got.Spec.StageRef.Revision != 7 || got.Spec.StageRef.PlanDigest != key.PlanDigest || got.Spec.StageRef.ChildKey != "work" || *got.Spec.ProjectRef != projectScope(project) {
		t.Fatalf("incorrect membership: %+v", got.Spec)
	}
	owner := metav1.GetControllerOf(got)
	if owner == nil || owner.UID != parent.UID || owner.Kind != "Stage" || owner.Name != parent.Name || owner.BlockOwnerDeletion == nil || !*owner.BlockOwnerDeletion {
		t.Fatalf("incorrect owner: %+v", owner)
	}
	if got.UID != "" || len(got.Spec.ExecutionDependencies) != 0 || len(got.Spec.DependsOn) != 0 || got.Spec.Gates.Task != "approve" {
		t.Fatal("pending object acquired server identity or premature dependencies")
	}
	got.Spec.FilesTouched[0] = "changed"
	got.Spec.Caps.InputTokens = 1
	if child.Spec.FilesTouched[0] != "src/main.go" || child.Spec.Caps.InputTokens != 900 {
		t.Fatal("built Task aliases authored proposal")
	}
	again, err := BuildPendingTask(project, parent, key, child)
	if err != nil || again.Name != got.Name || len(validation.IsDNS1123Label(got.Name)) != 0 {
		t.Fatalf("unstable or invalid name %q: %v", got.Name, err)
	}
}

func TestBuildPendingStageSupportsRootAndNestedParents(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, "stages")
	project.Status.StageRootPending = parent.Status.PendingRevision.DeepCopy()
	child := ManifestChild[StageProposal]{ChildKey: "work", Spec: &StageProposal{Title: "Ship outcome", Goal: "Verify result", Policy: &tidev1alpha3.StagePolicy{Verification: &tidev1alpha3.StageVerificationPolicy{Enabled: new(false)}}, PlanningPrerequisites: []ProposalPrerequisite{{ChildKey: "other", Evidence: "plan"}}}}
	nested, err := BuildPendingStage(project, parent, key, child)
	if err != nil {
		t.Fatal(err)
	}
	root, err := BuildPendingStage(project, project, key, child)
	if err != nil {
		t.Fatal(err)
	}
	if nested.Spec.ParentRef.Kind != "Stage" || root.Spec.ParentRef != projectScope(project) || nested.Name == root.Name {
		t.Fatal("root and nested membership collapsed")
	}
	if root.Spec.ParentAdmission.Revision != key.Revision || root.Spec.ParentAdmission.PlanDigest != key.PlanDigest || root.Spec.ParentAdmission.ChildKey != "work" {
		t.Fatal("root omitted parent revision binding")
	}
	child.Spec.Title = "Renamed display"
	renamed, err := BuildPendingStage(project, parent, key, child)
	if err != nil || renamed.Name != nested.Name {
		t.Fatal("display rename changed deterministic identity")
	}
	*nested.Spec.Policy.Verification.Enabled = true
	if *child.Spec.Policy.Verification.Enabled {
		t.Fatal("Stage policy aliases authored proposal")
	}
	if len(nested.Spec.PlanningPrerequisites) != 0 || nested.Status.AdmittedRevision != nil {
		t.Fatal("pending Stage pretended to resolve dependencies or admission")
	}
	if _, err := BuildPendingTask(project, project, key, ManifestChild[TaskProposal]{ChildKey: "task", Spec: &TaskProposal{}}); err == nil {
		t.Fatal("Project directly owns Task")
	}
}

func TestBuildPendingChildrenRequireCurrentUnsealedParent(t *testing.T) {
	t.Parallel()
	child := ManifestChild[TaskProposal]{ChildKey: "work", Spec: &TaskProposal{PromptPath: "envelopes/work.json"}}
	cases := []struct {
		name   string
		change func(*tidev1alpha3.Project, *tidev1alpha3.Stage)
	}{
		{"missing pending", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) { p.Status.PendingRevision = nil }},
		{"stale pending", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) { p.Status.PendingRevision.Key.Revision++ }},
		{"changed proposal", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) { p.Spec.Plan.Digest = strings.Repeat("b", 64) }},
		{"wrong mode", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) { p.Status.PendingRevision.ChildMode = "stages" }},
		{"sealed", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) {
			p.Status.PendingRevision.Seal = strings.Repeat("b", 64)
		}},
		{"already admitted", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) {
			p.Status.AdmittedRevision = p.Status.PendingRevision.DeepCopy()
		}},
		{"foreign Project", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) { p.Spec.ProjectRef.UID = "foreign" }},
		{"deleting parent", func(_ *tidev1alpha3.Project, p *tidev1alpha3.Stage) { p.DeletionTimestamp = new(metav1.Now()) }},
		{"legacy Project", func(p *tidev1alpha3.Project, _ *tidev1alpha3.Stage) { p.Spec.TopologyMode = "" }},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			project, parent, key := pendingObjectFixture(t, "tasks")
			tc.change(project, parent)
			if got, err := BuildPendingTask(project, parent, key, child); got != nil || err == nil {
				t.Fatalf("built invalid child %+v, %v", got, err)
			}
		})
	}
}

func TestPendingNameFencesIdentityAndRevision(t *testing.T) {
	t.Parallel()
	project, parent, key := pendingObjectFixture(t, "tasks")
	child := ManifestChild[TaskProposal]{ChildKey: "work", Spec: &TaskProposal{PromptPath: "envelopes/work.json"}}
	original, err := BuildPendingTask(project, parent, key, child)
	if err != nil {
		t.Fatal(err)
	}
	if original.Name != "task-3dfaa1a1e15929c951ef63f642f78d909ee448af3cfb1c3b5f5c" {
		t.Fatalf("deterministic naming format changed: %s", original.Name)
	}
	for _, field := range []string{"Project", "parent", "revision", "child key"} {
		t.Run(field, func(t *testing.T) {
			p, s, k := pendingObjectFixture(t, "tasks")
			c := child
			switch field {
			case "Project":
				p.UID = "different-project"
				s.Spec.ProjectRef = projectScope(p)
			case "parent":
				s.UID = "different-parent"
			case "revision":
				k.Revision++
				s.Spec.Plan.Revision = k.Revision
				s.Status.PendingRevision.Key = k
			case "child key":
				c.ChildKey = "other"
			}
			got, err := BuildPendingTask(p, s, k, c)
			if err != nil {
				t.Fatal(err)
			}
			if got.Name == original.Name {
				t.Fatalf("%s changed without changing child identity", field)
			}
		})
	}
	// Changing material content under the same revision must reuse the name so
	// materialization can reject a collision instead of silently adding work.
	child.Spec.PromptPath = "envelopes/replaced.json"
	got, err := BuildPendingTask(project, parent, key, child)
	if err != nil || got.Name != original.Name {
		t.Fatal("material edit created another identity under the same revision")
	}
}
